package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config 保存独立 ai-agent 服务的完整配置。
type Config struct {
	Server   ServerConfig   `mapstructure:"server"`
	Database DatabaseConfig `mapstructure:"database"`
	Platform PlatformConfig `mapstructure:"platform"`
	Security SecurityConfig `mapstructure:"security"`
	Log      LogConfig      `mapstructure:"log"`
}

type ServerConfig struct {
	Addr              string        `mapstructure:"addr"`
	Mode              string        `mapstructure:"mode"`
	ReadHeaderTimeout time.Duration `mapstructure:"read_header_timeout"`
	ShutdownTimeout   time.Duration `mapstructure:"shutdown_timeout"`
}

type DatabaseConfig struct {
	DSN           string `mapstructure:"dsn"`
	MigrationsDir string `mapstructure:"migrations_dir"`
	MaxOpenConns  int32  `mapstructure:"max_open_conns"`
	MinOpenConns  int32  `mapstructure:"min_open_conns"`
}

type PlatformConfig struct {
	BaseURL        string        `mapstructure:"base_url"`
	SharedSecret   string        `mapstructure:"shared_secret"`
	RequestTimeout time.Duration `mapstructure:"request_timeout"`
}

type SecurityConfig struct {
	EncryptionKey string `mapstructure:"encryption_key"`
}

type LogConfig struct {
	Level string `mapstructure:"level"`
}

// Load 从配置文件和 AI_AGENT_ 前缀环境变量加载配置。
func Load(configPaths ...string) (*Config, error) {
	v := viper.New()
	targetFile := "config.yaml"
	explicit := false
	if len(configPaths) > 0 && strings.TrimSpace(configPaths[0]) != "" {
		targetFile = strings.TrimSpace(configPaths[0])
		explicit = true
	} else if envPath := strings.TrimSpace(os.Getenv("AI_AGENT_CONFIG_PATH")); envPath != "" {
		targetFile = envPath
		explicit = true
	}
	if explicit {
		if _, err := os.Stat(targetFile); err != nil {
			return nil, fmt.Errorf("config file not found: %w", err)
		}
	}

	if strings.HasSuffix(targetFile, ".yaml") || strings.HasSuffix(targetFile, ".yml") {
		v.SetConfigType("yaml")
	}
	v.SetConfigFile(targetFile)
	v.SetEnvPrefix("AI_AGENT")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	v.SetDefault("server.addr", ":8091")
	v.SetDefault("server.mode", "debug")
	v.SetDefault("server.read_header_timeout", "5s")
	v.SetDefault("server.shutdown_timeout", "10s")
	v.SetDefault("database.dsn", "postgres://postgres:postgres@localhost:55432/aero_kube_ai?sslmode=disable")
	v.SetDefault("database.migrations_dir", "db/migrations")
	v.SetDefault("database.max_open_conns", 20)
	v.SetDefault("database.min_open_conns", 2)
	v.SetDefault("platform.base_url", "http://127.0.0.1:8090")
	v.SetDefault("platform.shared_secret", "")
	v.SetDefault("platform.request_timeout", "30s")
	v.SetDefault("security.encryption_key", "")
	v.SetDefault("log.level", "info")

	_ = v.BindEnv("database.dsn", "AI_AGENT_DATABASE_DSN")
	_ = v.BindEnv("platform.base_url", "AI_AGENT_PLATFORM_BASE_URL")
	_ = v.BindEnv("platform.shared_secret", "AI_AGENT_PLATFORM_SHARED_SECRET")
	_ = v.BindEnv("security.encryption_key", "AI_AGENT_SECURITY_ENCRYPTION_KEY")

	if err := v.ReadInConfig(); err != nil {
		if explicit {
			return nil, fmt.Errorf("read config failed: %w", err)
		}
		var notFound viper.ConfigFileNotFoundError
		if !errors.As(err, &notFound) && !os.IsNotExist(err) {
			return nil, fmt.Errorf("read config failed: %w", err)
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config failed: %w", err)
	}
	cfg.Database.DSN = v.GetString("database.dsn")
	cfg.Platform.BaseURL = strings.TrimRight(v.GetString("platform.base_url"), "/")
	cfg.Platform.SharedSecret = v.GetString("platform.shared_secret")
	cfg.Security.EncryptionKey = v.GetString("security.encryption_key")

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func (c Config) Validate() error {
	if strings.TrimSpace(c.Server.Addr) == "" {
		return errors.New("server.addr is required")
	}
	if strings.TrimSpace(c.Database.DSN) == "" {
		return errors.New("database.dsn is required")
	}
	if strings.TrimSpace(c.Platform.BaseURL) == "" {
		return errors.New("platform.base_url is required")
	}
	if strings.EqualFold(c.Server.Mode, "release") {
		if strings.TrimSpace(c.Security.EncryptionKey) == "" {
			return errors.New("security.encryption_key is required in release mode")
		}
		if strings.TrimSpace(c.Platform.SharedSecret) == "" {
			return errors.New("platform.shared_secret is required in release mode")
		}
	}
	return nil
}
