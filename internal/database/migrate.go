package database

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"aero-kube/db/migrations"
	"aero-kube/internal/config"

	"github.com/golang-migrate/migrate/v4"
	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/database/sqlite"
	"github.com/golang-migrate/migrate/v4/source"
	_ "github.com/golang-migrate/migrate/v4/source/file" // 支持显式外部 migrations_dir 覆盖。
	"github.com/golang-migrate/migrate/v4/source/iofs"
)

// RunMigrations 打开临时连接并按配置执行数据库迁移（留空 migrations_dir 时使用二进制内嵌迁移）。
func RunMigrations(cfg config.DatabaseConfig) error {
	if strings.TrimSpace(cfg.DSN) == "" {
		return fmt.Errorf("database dsn is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := Open(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	return RunMigrationsOnDB(db, cfg.MigrationsDir)
}

// RunMigrationsOnDB 在现有 *DB 连接上执行 up 迁移，不会关闭传入的 *DB 连接池。
func RunMigrationsOnDB(db *DB, migrationsDir string) error {
	if db == nil || db.writeDB == nil {
		return fmt.Errorf("database instance is required")
	}
	srcName, srcDriver, err := openMigrationSource(db.Driver(), migrationsDir)
	if err != nil {
		return err
	}
	defer func() { _ = srcDriver.Close() }()

	var dbDriver database.Driver
	switch db.Driver() {
	case DriverPostgres:
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		conn, connErr := db.writeDB.Conn(ctx)
		if connErr != nil {
			return fmt.Errorf("acquire postgres migration connection failed: %w", connErr)
		}
		defer func() { _ = conn.Close() }()
		dbDriver, err = postgres.WithConnection(ctx, conn, &postgres.Config{})
	case DriverSQLite:
		dbDriver, err = sqlite.WithInstance(db.writeDB, &sqlite.Config{})
	default:
		return fmt.Errorf("unsupported database driver: %s", db.Driver())
	}
	if err != nil {
		return fmt.Errorf("create migration driver failed: %w", err)
	}

	m, err := migrate.NewWithInstance(srcName, srcDriver, string(db.Driver()), dbDriver)
	if err != nil {
		return fmt.Errorf("create migrate instance failed: %w", err)
	}
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("run migration failed: %w", err)
	}
	return nil
}

func openMigrationSource(driver Driver, migrationsDir string) (string, source.Driver, error) {
	if dir := strings.TrimSpace(migrationsDir); dir != "" {
		candidate := filepath.Join(dir, string(driver))
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			dir = candidate
		}
		src, err := source.Open("file://" + filepath.Clean(dir))
		if err != nil {
			return "", nil, fmt.Errorf("open file migration source %q failed: %w", dir, err)
		}
		return "file", src, nil
	}
	src, err := iofs.New(migrations.FS, string(driver))
	if err != nil {
		return "", nil, fmt.Errorf("open embedded migration source %q failed: %w", driver, err)
	}
	return "iofs", src, nil
}
