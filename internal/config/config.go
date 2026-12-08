// Package config 负责加载和校验应用配置。
package config

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/spf13/viper"
)

// Config 保存应用的完整配置。
type Config struct {
	Server   ServerConfig   `mapstructure:"server"`
	Database DatabaseConfig `mapstructure:"database"`
	Cache    CacheConfig    `mapstructure:"cache"`
	Queue    QueueConfig    `mapstructure:"queue"`
	Lock     LockConfig     `mapstructure:"lock"`
	Log      LogConfig      `mapstructure:"log"`
	Auth     AuthConfig     `mapstructure:"auth"`
	Cluster  ClusterConfig  `mapstructure:"cluster"`
	AI       AIConfig       `mapstructure:"ai"`
}

// AIConfig 保存内置 AI 运维助手的密钥配置（encryption_key 为空时复用 cluster.encryption_key；shared_secret 可选，供外部受信任 MCP 代理验签）。
type AIConfig struct {
	EncryptionKey string `mapstructure:"encryption_key"`
	SharedSecret  string `mapstructure:"shared_secret"`
}

// ClusterConfig 保存多集群凭证加密、巡检与 Informer 内存治理参数。
type ClusterConfig struct {
	EncryptionKey     string        `mapstructure:"encryption_key"`
	SyncInterval      time.Duration `mapstructure:"sync_interval"`
	RequestTimeout    time.Duration `mapstructure:"request_timeout"`
	IdleClusterTTL    time.Duration `mapstructure:"idle_cluster_ttl"`
	MaxCachedClusters int           `mapstructure:"max_cached_clusters"`
}

// AuthConfig 配置登录会话期限和每用户有效会话上限，零值使用默认值。
type AuthConfig struct {
	SessionTTL  time.Duration `mapstructure:"session_ttl"`
	MaxSessions int           `mapstructure:"max_sessions"`
}

// ServerConfig 保存 HTTP 服务配置。
type ServerConfig struct {
	Addr              string        `mapstructure:"addr"`
	Mode              string        `mapstructure:"mode"`
	ReadHeaderTimeout time.Duration `mapstructure:"read_header_timeout"`
	ShutdownTimeout   time.Duration `mapstructure:"shutdown_timeout"`
	TrustedProxies    []string      `mapstructure:"trusted_proxies"`
}

// DatabaseConfig 保存 PostgreSQL 连接和迁移配置。
type DatabaseConfig struct {
	DSN                    string        `mapstructure:"dsn"`
	MigrationsDir          string        `mapstructure:"migrations_dir"`
	MaxOpenConns           int32         `mapstructure:"max_open_conns"`
	MinOpenConns           int32         `mapstructure:"min_open_conns"`
	MaxConnLifetime        time.Duration `mapstructure:"max_conn_lifetime"`
	MaxConnIdleTime        time.Duration `mapstructure:"max_conn_idle_time"`
	BackgroundMaxOpenConns int32         `mapstructure:"background_max_open_conns"`
	BackgroundMinOpenConns int32         `mapstructure:"background_min_open_conns"`
}

// CacheConfig 保存缓存 provider 配置。
type CacheConfig struct {
	Provider        string        `mapstructure:"provider"`
	CleanupInterval time.Duration `mapstructure:"cleanup_interval"`
	Redis           RedisConfig   `mapstructure:"redis"`
}

// QueueConfig 保存消息队列 provider 配置。
type QueueConfig struct {
	Provider          string         `mapstructure:"provider"`
	DefaultQueue      string         `mapstructure:"default_queue"`
	VisibilityTimeout time.Duration  `mapstructure:"visibility_timeout"`
	RabbitMQ          RabbitMQConfig `mapstructure:"rabbitmq"`
}

// RedisConfig 保存 Redis 缓存连接配置。
type RedisConfig struct {
	Addr      string `mapstructure:"addr"`
	Username  string `mapstructure:"username"`
	Password  string `mapstructure:"password"`
	DB        int    `mapstructure:"db"`
	KeyPrefix string `mapstructure:"key_prefix"`
}

// RabbitMQConfig 保存 RabbitMQ 连接和 exchange 配置。
type RabbitMQConfig struct {
	URL      string `mapstructure:"url"`
	Exchange string `mapstructure:"exchange"`
}

// LockConfig 保存分布式锁默认配置。
type LockConfig struct {
	DefaultTTL time.Duration `mapstructure:"default_ttl"`
}

// LogConfig 保存日志配置。
type LogConfig struct {
	Level string `mapstructure:"level"`
}

// Load 从配置文件和环境变量加载配置。
// 支持显式传入配置文件路径；未传入时优先读取环境变量 APP_CONFIG_PATH，其次默认使用当前目录的 config.yaml。
// 若显式指定的文件不存在则直接报错，仅在未显式指定且默认 config.yaml 缺省时静默降级为默认值。
func Load(configPaths ...string) (*Config, error) {
	v := viper.New()
	targetFile := "config.yaml"
	explicit := false
	if len(configPaths) > 0 && strings.TrimSpace(configPaths[0]) != "" {
		targetFile = strings.TrimSpace(configPaths[0])
		explicit = true
	} else if envPath := strings.TrimSpace(os.Getenv("APP_CONFIG_PATH")); envPath != "" {
		targetFile = envPath
		explicit = true
	}

	if explicit {
		if _, err := os.Stat(targetFile); err != nil {
			return nil, fmt.Errorf("config file not found: %w", err)
		}
	}

	if strings.HasSuffix(targetFile, ".yaml") || strings.HasSuffix(targetFile, ".yml") ||
		strings.HasSuffix(targetFile, ".yaml.example") || strings.HasSuffix(targetFile, ".yml.example") {
		v.SetConfigType("yaml")
	}

	v.SetConfigFile(targetFile)
	v.SetEnvPrefix("APP")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	v.SetDefault("server.addr", ":8080")
	v.SetDefault("server.mode", "debug")
	v.SetDefault("server.read_header_timeout", "5s")
	v.SetDefault("server.shutdown_timeout", "10s")
	v.SetDefault("server.trusted_proxies", []string{})
	v.SetDefault("database.dsn", "")
	v.SetDefault("database.migrations_dir", "db/migrations")
	v.SetDefault("database.max_open_conns", 20)
	v.SetDefault("database.min_open_conns", 2)
	v.SetDefault("database.background_max_open_conns", 10)
	v.SetDefault("database.background_min_open_conns", 2)
	v.SetDefault("database.max_conn_lifetime", "1h")
	v.SetDefault("database.max_conn_idle_time", "30m")
	v.SetDefault("cache.provider", "pg")
	v.SetDefault("cache.cleanup_interval", "1m")
	v.SetDefault("cache.redis.addr", "localhost:56379")
	v.SetDefault("cache.redis.db", 0)
	v.SetDefault("cache.redis.key_prefix", "aero-kube:")
	v.SetDefault("queue.provider", "pg")
	v.SetDefault("queue.default_queue", "default")
	v.SetDefault("queue.visibility_timeout", "30s")
	v.SetDefault("queue.rabbitmq.url", "amqp://guest:guest@localhost:55672/")
	v.SetDefault("queue.rabbitmq.exchange", "app.events")
	v.SetDefault("lock.default_ttl", "30s")
	v.SetDefault("log.level", "info")
	v.SetDefault("auth.session_ttl", "12h")
	v.SetDefault("auth.max_sessions", 10)
	v.SetDefault("cluster.encryption_key", "")
	v.SetDefault("cluster.sync_interval", "30s")
	v.SetDefault("cluster.request_timeout", "10s")
	v.SetDefault("cluster.idle_cluster_ttl", "30m")
	v.SetDefault("cluster.max_cached_clusters", 64)
	v.SetDefault("ai.encryption_key", "")
	v.SetDefault("ai.shared_secret", "")

	if err := v.BindEnv("database.dsn", "APP_DATABASE_DSN"); err != nil {
		return nil, fmt.Errorf("bind env failed: %w", err)
	}
	if err := v.BindEnv("cluster.encryption_key", "APP_CLUSTER_ENCRYPTION_KEY"); err != nil {
		return nil, fmt.Errorf("bind env failed: %w", err)
	}
	if err := v.BindEnv("ai.encryption_key", "APP_AI_ENCRYPTION_KEY"); err != nil {
		return nil, fmt.Errorf("bind env failed: %w", err)
	}
	if err := v.BindEnv("ai.shared_secret", "APP_AI_SHARED_SECRET"); err != nil {
		return nil, fmt.Errorf("bind env failed: %w", err)
	}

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
	cfg.Database.BackgroundMaxOpenConns = int32(v.GetInt("database.background_max_open_conns"))
	cfg.Database.BackgroundMinOpenConns = int32(v.GetInt("database.background_min_open_conns"))
	cfg.Cache.Provider = v.GetString("cache.provider")
	cfg.Cache.CleanupInterval = v.GetDuration("cache.cleanup_interval")
	cfg.Cache.Redis.Addr = v.GetString("cache.redis.addr")
	cfg.Cache.Redis.Username = v.GetString("cache.redis.username")
	cfg.Cache.Redis.Password = v.GetString("cache.redis.password")
	cfg.Cache.Redis.DB = v.GetInt("cache.redis.db")
	cfg.Cache.Redis.KeyPrefix = v.GetString("cache.redis.key_prefix")
	cfg.Queue.Provider = v.GetString("queue.provider")
	cfg.Queue.DefaultQueue = v.GetString("queue.default_queue")
	cfg.Queue.VisibilityTimeout = v.GetDuration("queue.visibility_timeout")
	cfg.Queue.RabbitMQ.URL = v.GetString("queue.rabbitmq.url")
	cfg.Queue.RabbitMQ.Exchange = v.GetString("queue.rabbitmq.exchange")

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Validate 校验配置是否满足应用启动要求。
func (c Config) Validate() error {
	if c.Auth.SessionTTL != 0 && (c.Auth.SessionTTL < 5*time.Minute || c.Auth.SessionTTL > 30*24*time.Hour) {
		return fmt.Errorf("auth.session_ttl must be between 5m and 720h")
	}
	if c.Auth.MaxSessions < 0 || c.Auth.MaxSessions > 100 {
		return fmt.Errorf("auth.max_sessions must be between 1 and 100, or 0 for default")
	}
	if strings.TrimSpace(c.Server.Addr) == "" {
		return fmt.Errorf("server.addr is required")
	}
	switch c.Server.Mode {
	case "debug", "release", "test":
	default:
		return fmt.Errorf("server.mode is invalid: %s", c.Server.Mode)
	}
	if c.Server.ReadHeaderTimeout <= 0 {
		return fmt.Errorf("server.read_header_timeout must be greater than 0")
	}
	if c.Server.ShutdownTimeout <= 0 {
		return fmt.Errorf("server.shutdown_timeout must be greater than 0")
	}
	if strings.TrimSpace(c.Database.DSN) == "" {
		return fmt.Errorf("database.dsn is required")
	}
	if strings.TrimSpace(c.Database.MigrationsDir) == "" {
		return fmt.Errorf("database.migrations_dir is required")
	}
	if c.Database.MaxOpenConns <= 0 {
		return fmt.Errorf("database.max_open_conns must be greater than 0")
	}
	if c.Database.MinOpenConns < 0 || c.Database.MinOpenConns > c.Database.MaxOpenConns {
		return fmt.Errorf("database.min_open_conns must be between 0 and max_open_conns")
	}
	if c.Database.BackgroundMaxOpenConns <= 0 {
		return fmt.Errorf("database.background_max_open_conns must be greater than 0")
	}
	if c.Database.BackgroundMinOpenConns < 0 || c.Database.BackgroundMinOpenConns > c.Database.BackgroundMaxOpenConns {
		return fmt.Errorf("database.background_min_open_conns must be between 0 and background_max_open_conns")
	}
	if c.Database.MaxConnLifetime <= 0 {
		return fmt.Errorf("database.max_conn_lifetime must be greater than 0")
	}
	if c.Database.MaxConnIdleTime <= 0 {
		return fmt.Errorf("database.max_conn_idle_time must be greater than 0")
	}
	if c.Cache.CleanupInterval <= 0 {
		return fmt.Errorf("cache.cleanup_interval must be greater than 0")
	}
	if err := validateProvider("cache.provider", c.Cache.Provider, "pg", "redis"); err != nil {
		return err
	}
	if c.Cache.Provider == "redis" && strings.TrimSpace(c.Cache.Redis.Addr) == "" {
		return fmt.Errorf("cache.redis.addr is required when cache.provider=redis")
	}
	if err := validateProvider("queue.provider", c.Queue.Provider, "pg", "rabbitmq"); err != nil {
		return err
	}
	if strings.TrimSpace(c.Queue.DefaultQueue) == "" {
		return fmt.Errorf("queue.default_queue is required")
	}
	if c.Queue.VisibilityTimeout <= 0 {
		return fmt.Errorf("queue.visibility_timeout must be greater than 0")
	}
	if c.Queue.Provider == "rabbitmq" && strings.TrimSpace(c.Queue.RabbitMQ.URL) == "" {
		return fmt.Errorf("queue.rabbitmq.url is required when queue.provider=rabbitmq")
	}
	if c.Lock.DefaultTTL <= 0 {
		return fmt.Errorf("lock.default_ttl must be greater than 0")
	}
	if c.Cluster.SyncInterval < 0 {
		return fmt.Errorf("cluster.sync_interval must not be negative")
	}
	if c.Cluster.RequestTimeout < 0 {
		return fmt.Errorf("cluster.request_timeout must not be negative")
	}
	if c.Server.Mode == "release" && strings.TrimSpace(c.Cluster.EncryptionKey) == "" {
		return fmt.Errorf("cluster.encryption_key is required when server.mode=release")
	}
	return nil
}

func validateProvider(name string, got string, allowed ...string) error {
	if slices.Contains(allowed, got) {
		return nil
	}
	return fmt.Errorf("%s is invalid: %s", name, got)
}
