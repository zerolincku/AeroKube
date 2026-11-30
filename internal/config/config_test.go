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
			MigrationsDir:          "db/migrations",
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
		Queue: QueueConfig{
			Provider:          "pg",
			DefaultQueue:      "default",
			VisibilityTimeout: mustDuration(t, "30s"),
		},
		Lock: LockConfig{
			DefaultTTL: mustDuration(t, "30s"),
		},
	}

	if err := base.Validate(); err != nil {
		t.Fatalf("validate default pg providers: %v", err)
	}

	redisCacheConfig := base
	redisCacheConfig.Cache.Provider = "redis"
	redisCacheConfig.Cache.Redis.Addr = "localhost:56379"
	if err := redisCacheConfig.Validate(); err != nil {
		t.Fatalf("validate redis cache provider: %v", err)
	}

	rabbitConfig := base
	rabbitConfig.Queue.Provider = "rabbitmq"
	rabbitConfig.Queue.RabbitMQ.URL = "amqp://guest:guest@localhost:55672/"
	if err := rabbitConfig.Validate(); err != nil {
		t.Fatalf("validate rabbitmq provider: %v", err)
	}

	invalidCache := base
	invalidCache.Cache.Provider = "memory"
	if err := invalidCache.Validate(); err == nil {
		t.Fatal("expected invalid cache provider error")
	}

	invalidQueue := base
	invalidQueue.Queue.Provider = "kafka"
	if err := invalidQueue.Validate(); err == nil {
		t.Fatal("expected invalid queue provider error")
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
	t.Setenv("APP_DATABASE_DSN", "postgres://user:pass@localhost:5432/db?sslmode=disable")
	// configs/config.yaml.example 应该被成功识别为 yaml 并解析
	cfg, err := Load("../../configs/config.yaml.example")
	if err != nil {
		t.Fatalf("failed to load configs/config.yaml.example: %v", err)
	}
	if cfg.Server.Addr != ":8090" {
		t.Fatalf("cfg.Server.Addr = %s, want :8090", cfg.Server.Addr)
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
