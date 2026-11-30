// Package database 提供 PostgreSQL 连接、迁移和事务能力。
package database

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file" // 注册 file:// migration source。
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// RunMigrations 执行数据库迁移。
func RunMigrations(migrationsDir string, dsn string) error {
	if strings.TrimSpace(migrationsDir) == "" {
		return fmt.Errorf("migrations_dir is required")
	}
	if strings.TrimSpace(dsn) == "" {
		return fmt.Errorf("database dsn is required")
	}

	connCfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("parse database dsn failed: %w", err)
	}
	db := stdlib.OpenDB(*connCfg)
	defer func() {
		_ = db.Close()
	}()

	driver, err := postgres.WithInstance(db, &postgres.Config{})
	if err != nil {
		return fmt.Errorf("create migration driver failed: %w", err)
	}

	sourceURL := "file://" + filepath.Clean(migrationsDir)
	m, err := migrate.NewWithDatabaseInstance(sourceURL, "postgres", driver)
	if err != nil {
		return fmt.Errorf("create migrate instance failed: %w", err)
	}
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("run migration failed: %w", err)
	}
	return nil
}
