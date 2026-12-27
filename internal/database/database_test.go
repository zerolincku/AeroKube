package database_test

import (
	"testing"

	"aero-kube/internal/config"
	"aero-kube/internal/database"
)

func TestRunMigrationsValidation(t *testing.T) {
	if err := database.RunMigrations(config.DatabaseConfig{DSN: ""}); err == nil {
		t.Fatal("expected error when dsn is empty")
	}
	if err := database.RunMigrations(config.DatabaseConfig{Driver: "postgres", DSN: "invalid-dsn://"}); err == nil {
		t.Fatal("expected error when postgres dsn is invalid")
	}
	if err := database.RunMigrationsOnDB(nil, ""); err == nil {
		t.Fatal("expected error when db is nil")
	}
}

func TestOpenValidation(t *testing.T) {
	if _, err := database.Open(t.Context(), config.DatabaseConfig{}); err == nil {
		t.Fatal("expected error when dsn is empty")
	}
	if _, err := database.Open(t.Context(), config.DatabaseConfig{Driver: "mysql", DSN: "foo"}); err == nil {
		t.Fatal("expected error for unsupported driver")
	}
	if _, err := database.OpenBackground(t.Context(), config.DatabaseConfig{Driver: "sqlite", DSN: ":memory:"}); err == nil {
		t.Fatal("expected error when opening background pool for sqlite")
	}
}
