package database_test

import (
	"context"
	"testing"

	"aero-kube/internal/database"
)

func TestRunMigrationsValidation(t *testing.T) {
	err := database.RunMigrations("", "dsn")
	if err == nil {
		t.Fatal("expected error when migrations_dir is empty")
	}

	err = database.RunMigrations("db/migrations", "")
	if err == nil {
		t.Fatal("expected error when dsn is empty")
	}

	err = database.RunMigrations("db/migrations", "invalid-dsn://")
	if err == nil {
		t.Fatal("expected error when dsn is invalid")
	}
}

func TestTransactorNilPool(t *testing.T) {
	tx := database.NewPGTransactor(nil)
	if tx == nil {
		t.Fatal("expected transactor instance even if pool is nil")
	}
	err := tx.InTx(context.Background(), nil)
	if err == nil {
		t.Fatal("expected error when inTx is called on nil pool")
	}
}
