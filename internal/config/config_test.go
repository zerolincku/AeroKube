package config

import (
	"testing"
	"time"
)

func TestConfigValidateProviders(t *testing.T) {
	base := Config{
		Server: ServerConfig{
			Addr:              ":8080",
			Mode:              "debug",
			ReadHeaderTimeout: mustDuration(t, "5s"),
			ShutdownTimeout:   mustDuration(t, "10s"),
		},
		Database: DatabaseConfig{
			DSN:                    "postgres://postgres:postgres@localhost:55432/go_template?sslmode=disable",
			MigrationsDir:          "",
			MaxOpenConns:           20,
			MinOpenConns:           2,
			BackgroundMaxOpenConns: 10,
			BackgroundMinOpenConns: 2,
			MaxConnLifetime:        mustDuration(t, "1h"),
			MaxConnIdleTime:        mustDuration(t, "30m"),
		},
		Cache: CacheConfig{
			Provider:        "pg",
			CleanupInterval: mustDuration(t, "1m"),
		},
		Lock: LockConfig{
			DefaultTTL: mustDuration(t, "30s"),
		},
	}

	if err := base.Validate(); err != nil {
		t.Fatalf("validate postgres + pg cache providers: %v", err)
	}

	sqliteConfig := base
	sqliteConfig.Database.Driver = ""
	sqliteConfig.Database.DSN = "./data/aero-kube.db"
	sqliteConfig.Cache.Provider = "memory"
	if sqliteConfig.Database.EffectiveDriver() != "sqlite" {
		t.Fatalf("EffectiveDriver() = %s, want sqlite", sqliteConfig.Database.EffectiveDriver())
	}
	if err := sqliteConfig.Validate(); err != nil {
		t.Fatalf("validate sqlite + memory cache providers: %v", err)
	}

	sqliteWithPGCache := sqliteConfig
	sqliteWithPGCache.Cache.Provider = "pg"
	if err := sqliteWithPGCache.Validate(); err == nil {
		t.Fatal("expected error for sqlite driver with cache.provider=pg")
	}

	redisCacheConfig := base
	redisCacheConfig.Cache.Provider = "redis"
	redisCacheConfig.Cache.Redis.Addr = "localhost:56379"
	if err := redisCacheConfig.Validate(); err != nil {
		t.Fatalf("validate redis cache provider: %v", err)
	}

	invalidDriver := base
	invalidDriver.Database.Driver = "mysql"
	if err := invalidDriver.Validate(); err == nil {
		t.Fatal("expected invalid database driver error")
	}

	invalidCache := base
	invalidCache.Cache.Provider = "memcached"
	if err := invalidCache.Validate(); err == nil {
		t.Fatal("expected invalid cache provider error")
	}

	sqliteWithPGDSN := sqliteConfig
	sqliteWithPGDSN.Database.Driver = "sqlite"
	sqliteWithPGDSN.Database.DSN = "postgres://postgres:postgres@localhost:55432/aero_kube?sslmode=disable"
	if err := sqliteWithPGDSN.Validate(); err == nil {
		t.Fatal("expected error for driver=sqlite with postgres DSN")
	}

	for _, sqDSN := range []string{"sqlite://./data/app.db", "file:memdb1?mode=memory&cache=shared", ":memory:"} {
		pgWithSQLiteDSN := base
		pgWithSQLiteDSN.Database.Driver = "postgres"
		pgWithSQLiteDSN.Database.DSN = sqDSN
		if err := pgWithSQLiteDSN.Validate(); err == nil {
			t.Fatalf("expected error for driver=postgres with sqlite DSN %q", sqDSN)
		}
	}
}

func TestLoadZeroConfigDefaultsToSQLite(t *testing.T) {
	t.Setenv("APP_CONFIG_PATH", "")
	t.Setenv("APP_DATABASE_DRIVER", "")
	t.Setenv("APP_DATABASE_DSN", "")
	t.Setenv("APP_CACHE_PROVIDER", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() without config file failed: %v", err)
	}
	if cfg.Database.EffectiveDriver() != "sqlite" {
		t.Fatalf("default driver = %s, want sqlite", cfg.Database.EffectiveDriver())
	}
	if cfg.Database.DSN != "./data/aero-kube.db" {
		t.Fatalf("default dsn = %s, want ./data/aero-kube.db", cfg.Database.DSN)
	}
	if cfg.Database.MigrationsDir != "" {
		t.Fatalf("default migrations_dir = %q, want empty (embedded)", cfg.Database.MigrationsDir)
	}
	if cfg.Cache.Provider != "memory" {
		t.Fatalf("default cache provider = %s, want memory", cfg.Cache.Provider)
	}
}

func TestLoadPostgresAutoDetectionFromDSN(t *testing.T) {
	t.Setenv("APP_CONFIG_PATH", "")
	t.Setenv("APP_DATABASE_DRIVER", "")
	t.Setenv("APP_DATABASE_DSN", "postgres://user:pass@localhost:5432/db?sslmode=disable")
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() with postgres DSN failed: %v", err)
	}
	if cfg.Database.EffectiveDriver() != "postgres" {
		t.Fatalf("EffectiveDriver() = %s, want postgres", cfg.Database.EffectiveDriver())
	}
}

func TestLoadExplicitNonexistentConfig(t *testing.T) {
	// 即便设置了数据库环境变量，显式指定的不存在配置文件必须报错，禁止静默回退
	t.Setenv("APP_DATABASE_DSN", "postgres://user:pass@localhost:5432/db?sslmode=disable")
	_, err := Load("nonexistent-config-file.yaml")
	if err == nil {
		t.Fatal("expected error when explicit config file does not exist")
	}

	t.Setenv("APP_CONFIG_PATH", "nonexistent-from-env.yaml")
	_, err = Load()
	if err == nil {
		t.Fatal("expected error when APP_CONFIG_PATH file does not exist")
	}
}

func TestLoadYamlExampleConfig(t *testing.T) {
	// configs/config.yaml.example 应该被成功识别为 yaml 并解析（默认 sqlite + memory）
	cfg, err := Load("../../configs/config.yaml.example")
	if err != nil {
		t.Fatalf("failed to load configs/config.yaml.example: %v", err)
	}
	if cfg.Server.Addr != ":8090" {
		t.Fatalf("cfg.Server.Addr = %s, want :8090", cfg.Server.Addr)
	}
	if cfg.Database.EffectiveDriver() != "sqlite" || cfg.Cache.Provider != "memory" {
		t.Fatalf("unexpected example db/cache defaults: driver=%s cache=%s", cfg.Database.EffectiveDriver(), cfg.Cache.Provider)
	}
	if cfg.Auth.SessionTTL != 12*time.Hour || cfg.Auth.MaxSessions != 10 {
		t.Fatalf("unexpected auth defaults: %+v", cfg.Auth)
	}
}

func TestAuthPolicyConfig(t *testing.T) {
	t.Setenv("APP_DATABASE_DSN", "postgres://user:pass@localhost:5432/db?sslmode=disable")
	t.Setenv("APP_AUTH_SESSION_TTL", "30m")
	t.Setenv("APP_AUTH_MAX_SESSIONS", "3")
	cfg, err := Load("../../configs/config.yaml.example")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database.EffectiveDriver() != "postgres" {
		t.Fatalf("EffectiveDriver() = %s, want postgres", cfg.Database.EffectiveDriver())
	}
	if cfg.Auth.SessionTTL != 30*time.Minute || cfg.Auth.MaxSessions != 3 {
		t.Fatalf("env policy=%+v", cfg.Auth)
	}
	for _, policy := range []AuthConfig{{SessionTTL: time.Minute}, {SessionTTL: 31 * 24 * time.Hour}, {MaxSessions: -1}, {MaxSessions: 101}} {
		invalid := *cfg
		invalid.Auth = policy
		if invalid.Validate() == nil {
			t.Errorf("invalid auth policy accepted: %+v", policy)
		}
	}
}

func mustDuration(t *testing.T, value string) time.Duration {
	t.Helper()
	duration, err := time.ParseDuration(value)
	if err != nil {
		t.Fatalf("parse duration %q: %v", value, err)
	}
	return duration
}
