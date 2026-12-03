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

	"aero-kube/internal/app"
	"aero-kube/internal/config"
	"aero-kube/internal/database"
	"aero-kube/internal/logger"
)

var (
	// Version 表示服务版本号，通常在编译期通过 -ldflags 注入。
	Version = "dev"
	// Commit 表示 Git commit SHA。
	Commit = "none"
	// BuildTime 表示编译时间。
	BuildTime = "unknown"
)

func main() {
	os.Exit(run(os.Args, os.Stdout, os.Stderr))
}

func run(args []string, stdout io.Writer, stderr io.Writer) int {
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

	if args[1] == "version" || args[1] == "-v" || args[1] == "--version" {
		_, _ = fmt.Fprintf(stdout, "Version:    %s\nGit Commit: %s\nBuild Time: %s\nGo Version: %s\nOS/Arch:    %s/%s\n",
			Version, Commit, BuildTime, runtime.Version(), runtime.GOOS, runtime.GOARCH)
		return 0
	}

	if args[1] != "start" {
		if args[1] == "bootstrap-admin" {
			return runBootstrap(args[2:], stdout, stderr)
		}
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

	pool, err := database.OpenPool(context.Background(), cfg.Database)
	if err != nil {
		slog.Error("open database failed", "err", err)
		return 1
	}
	defer pool.Close()

	bgPool, err := database.OpenBackgroundPool(context.Background(), cfg.Database)
	if err != nil {
		slog.Error("open background database failed", "err", err)
		return 1
	}
	defer bgPool.Close()

	if err := database.RunMigrations(cfg.Database.MigrationsDir, cfg.Database.DSN); err != nil {
		slog.Error("run migrations failed", "err", err)
		return 1
	}

	application, err := app.New(context.Background(), cfg, pool, bgPool)
	if err != nil {
		slog.Error("wire application failed", "err", err)
		return 1
	}
	defer application.Close()
	server := &http.Server{
		Addr:              cfg.Server.Addr,
		Handler:           application.Router(),
		ReadHeaderTimeout: cfg.Server.ReadHeaderTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("server started", "addr", cfg.Server.Addr)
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
