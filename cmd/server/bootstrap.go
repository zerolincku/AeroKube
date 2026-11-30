package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"aero-kube/internal/config"
	"aero-kube/internal/database"
	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/service"
)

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
	pool, err := database.OpenPool(ctx, cfg.Database)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "open database: %v\n", err)
		return 1
	}
	defer pool.Close()
	if err := database.RunMigrations(cfg.Database.MigrationsDir, cfg.Database.DSN); err != nil {
		_, _ = fmt.Fprintf(stderr, "migrate: %v\n", err)
		return 1
	}
	rbac := service.NewRBACService(repository.NewRBACRepository(pool))
	user, err := rbac.Bootstrap(ctx, model.RBACUserInput{Username: username, DisplayName: "Administrator", Password: password})
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "bootstrap: %v\n", err)
		return 1
	}
	_, _ = fmt.Fprintf(stdout, "Administrator created: %s (%s)\n", user.Username, user.ID)
	return 0
}
