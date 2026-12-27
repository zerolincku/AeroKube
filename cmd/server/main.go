// Package main 提供服务启动入口。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"
	"time"

	"aero-kube/internal/app"
	"aero-kube/internal/config"
	"aero-kube/internal/database"
	"aero-kube/internal/logger"
	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/service"
)

var (
	// Version 表示服务版本号，通常在编译期通过 -ldflags 注入。
	Version = "dev"
	// Commit 表示 Git commit SHA。
	Commit = "none"
	// BuildTime 表示编译时间。
	BuildTime = "unknown"
)

func main() { os.Exit(run(os.Args, os.Stdout, os.Stderr)) }

func run(args []string, stdout, stderr io.Writer) int {
	usage := func() {
		_, _ = fmt.Fprintf(stdout, "Usage:\n  %s start [-c <config_path>]\n  %s bootstrap-admin [-c <config_path>] [-username admin]\n  %s version [-v|--version]\n  %s -h|--help|help\n", args[0], args[0], args[0], args[0])
	}
	if len(args) > 1 && (args[1] == "-h" || args[1] == "--help" || args[1] == "help") {
		usage()
		return 0
	}
	if len(args) == 1 {
		usage()
		return 2
	}
	switch args[1] {
	case "version", "-v", "--version":
		_, _ = fmt.Fprintf(stdout, "Version:    %s\nGit Commit: %s\nBuild Time: %s\nGo Version: %s\nOS/Arch:    %s/%s\n",
			Version, Commit, BuildTime, runtime.Version(), runtime.GOOS, runtime.GOARCH)
		return 0
	case "bootstrap-admin":
		return runBootstrap(args[2:], stdout, stderr)
	case "start":
	default:
		usage()
		return 2
	}

	var configPath string
	startFS := flag.NewFlagSet("start", flag.ContinueOnError)
	startFS.SetOutput(stdout)
	startFS.Usage = usage
	startFS.StringVar(&configPath, "c", "", "path to config file")
	startFS.StringVar(&configPath, "config", "", "path to config file")
	if err := startFS.Parse(args[2:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if startFS.NArg() != 0 {
		usage()
		return 2
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "load config failed: %v\n", err)
		return 1
	}
	logFormat := "text"
	if strings.EqualFold(cfg.Server.Mode, "release") {
		logFormat = "json"
	}
	if err := logger.InitWithFormat(cfg.Log.Level, logFormat); err != nil {
		_, _ = fmt.Fprintf(stderr, "init logger failed: %v\n", err)
		return 1
	}
	db, err := database.Open(context.Background(), cfg.Database)
	if err != nil {
		slog.Error("open database failed", "err", err)
		return 1
	}
	defer func() { _ = db.Close() }()
	var bgDB *database.DB
	if db.Dialect().IsPostgres() {
		bgDB, err = database.OpenBackground(context.Background(), cfg.Database)
		if err != nil {
			slog.Error("open background database failed", "err", err)
			return 1
		}
		defer func() { _ = bgDB.Close() }()
	}
	if err := database.RunMigrationsOnDB(db, cfg.Database.MigrationsDir); err != nil {
		slog.Error("run migrations failed", "err", err)
		return 1
	}
	application, err := app.New(context.Background(), cfg, db, bgDB)
	if err != nil {
		slog.Error("wire application failed", "err", err)
		return 1
	}
	defer application.Close()

	server := &http.Server{Addr: cfg.Server.Addr, Handler: application.Router(), ReadHeaderTimeout: cfg.Server.ReadHeaderTimeout}
	errCh := make(chan error, 1)
	go func() {
		slog.Info("server started", "addr", cfg.Server.Addr, "driver", db.Driver())
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	defer signal.Stop(quit)
	select {
	case sig := <-quit:
		slog.Info("received shutdown signal", "signal", sig.String())
	case err := <-errCh:
		slog.Error("server failed", "err", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		slog.Error("server shutdown failed", "err", err)
		return 1
	}
	slog.Info("server stopped gracefully")
	return 0
}

func runBootstrap(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("bootstrap-admin", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var configPath, username string
	flags.StringVar(&configPath, "c", "", "config path")
	flags.StringVar(&username, "username", "admin", "initial administrator username")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		return 2
	}
	password := os.Getenv("APP_BOOTSTRAP_PASSWORD")
	if password == "" {
		_, _ = fmt.Fprintln(stderr, "APP_BOOTSTRAP_PASSWORD is required; no default password is provided")
		return 2
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "load config: %v\n", err)
		return 1
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := database.Open(ctx, cfg.Database)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "open database: %v\n", err)
		return 1
	}
	defer func() { _ = db.Close() }()
	if err := database.RunMigrationsOnDB(db, cfg.Database.MigrationsDir); err != nil {
		_, _ = fmt.Fprintf(stderr, "migrate: %v\n", err)
		return 1
	}
	user, err := service.NewRBACService(repository.NewRBACRepository(db)).Bootstrap(ctx, model.RBACUserInput{Username: username, DisplayName: "Administrator", Password: password})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "bootstrap: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Administrator created: %s (%s)\n", user.Username, user.ID)
	return 0
}
