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

// DatabaseConfig 保存数据库（SQLite 或 PostgreSQL）连接和迁移配置。
type DatabaseConfig struct {
	Driver                 string        `mapstructure:"driver"`
	DSN                    string        `mapstructure:"dsn"`
	MigrationsDir          string        `mapstructure:"migrations_dir"`
	MaxOpenConns           int32         `mapstructure:"max_open_conns"`
	MinOpenConns           int32         `mapstructure:"min_open_conns"`
	MaxConnLifetime        time.Duration `mapstructure:"max_conn_lifetime"`
	MaxConnIdleTime        time.Duration `mapstructure:"max_conn_idle_time"`
	BackgroundMaxOpenConns int32         `mapstructure:"background_max_open_conns"`
	BackgroundMinOpenConns int32         `mapstructure:"background_min_open_conns"`
}

func looksLikePostgresDSN(dsn string) bool {
	lower := strings.ToLower(strings.TrimSpace(dsn))
	return strings.HasPrefix(lower, "postgres://") || strings.HasPrefix(lower, "postgresql://") ||
		(strings.Contains(lower, "host=") && strings.Contains(lower, "dbname="))
}

func looksLikeSQLiteDSN(dsn string) bool {
	lower := strings.ToLower(strings.TrimSpace(dsn))
	return strings.HasPrefix(lower, "sqlite://") || strings.HasPrefix(lower, "file:") || lower == ":memory:"
}

// EffectiveDriver 返回规范化后的数据库驱动名（sqlite / postgres）；driver 留空时按 dsn 自动识别。
func (c DatabaseConfig) EffectiveDriver() string {
	switch strings.ToLower(strings.TrimSpace(c.Driver)) {
	case "postgres", "postgresql", "pg":
		return "postgres"
	case "sqlite", "sqlite3":
		return "sqlite"
	case "":
		if looksLikePostgresDSN(c.DSN) {
			return "postgres"
		}
		return "sqlite"
	default:
		return strings.ToLower(strings.TrimSpace(c.Driver))
	}
}

// CacheConfig 保存缓存 provider 配置。
type CacheConfig struct {
	Provider        string        `mapstructure:"provider"`
	CleanupInterval time.Duration `mapstructure:"cleanup_interval"`
	Redis           RedisConfig   `mapstructure:"redis"`
}

// RedisConfig 保存 Redis 缓存连接配置。
type RedisConfig struct {
	Addr      string `mapstructure:"addr"`
	Username  string `mapstructure:"username"`
	Password  string `mapstructure:"password"`
	DB        int    `mapstructure:"db"`
	KeyPrefix string `mapstructure:"key_prefix"`
}

// LockConfig 保存分布式锁默认配置。
type LockConfig struct {
	DefaultTTL time.Duration `mapstructure:"default_ttl"`
}

// LogConfig 保存日志配置。
type LogConfig struct {
	Level string `mapstructure:"level"`
}

var defaultConfigValues = map[string]any{
	"server.addr": ":8080", "server.mode": "debug", "server.read_header_timeout": "5s",
	"server.shutdown_timeout": "10s", "server.trusted_proxies": []string{},
	"database.driver": "", "database.dsn": "./data/aero-kube.db", "database.migrations_dir": "",
	"database.max_open_conns": 20, "database.min_open_conns": 2,
	"database.background_max_open_conns": 10, "database.background_min_open_conns": 2,
	"database.max_conn_lifetime": "1h", "database.max_conn_idle_time": "30m",
	"cache.provider": "memory", "cache.cleanup_interval": "1m",
	"cache.redis.addr": "localhost:56379", "cache.redis.db": 0, "cache.redis.key_prefix": "aero-kube:",
	"lock.default_ttl": "30s", "log.level": "info", "auth.session_ttl": "12h", "auth.max_sessions": 10,
	"cluster.encryption_key": "", "cluster.sync_interval": "30s", "cluster.request_timeout": "10s",
	"cluster.idle_cluster_ttl": "30m", "cluster.max_cached_clusters": 64,
	"ai.encryption_key": "", "ai.shared_secret": "",
}

var envBindings = [][2]string{
	{"database.driver", "APP_DATABASE_DRIVER"},
	{"database.dsn", "APP_DATABASE_DSN"},
	{"database.migrations_dir", "APP_DATABASE_MIGRATIONS_DIR"},
	{"cache.provider", "APP_CACHE_PROVIDER"},
	{"cluster.encryption_key", "APP_CLUSTER_ENCRYPTION_KEY"},
	{"ai.encryption_key", "APP_AI_ENCRYPTION_KEY"},
	{"ai.shared_secret", "APP_AI_SHARED_SECRET"},
}

// Load 从配置文件和环境变量加载配置。
func Load(configPaths ...string) (*Config, error) {
	v := viper.New()
	targetFile, explicit := "config.yaml", false
	if len(configPaths) > 0 && strings.TrimSpace(configPaths[0]) != "" {
		targetFile, explicit = strings.TrimSpace(configPaths[0]), true
	} else if envPath := strings.TrimSpace(os.Getenv("APP_CONFIG_PATH")); envPath != "" {
		targetFile, explicit = envPath, true
	}
	if explicit {
		if _, err := os.Stat(targetFile); err != nil {
			return nil, fmt.Errorf("config file not found: %w", err)
		}
	}
	for _, suf := range []string{".yaml", ".yml", ".yaml.example", ".yml.example"} {
		if strings.HasSuffix(targetFile, suf) {
			v.SetConfigType("yaml")
			break
		}
	}
	v.SetConfigFile(targetFile)
	v.SetEnvPrefix("APP")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()
	for k, val := range defaultConfigValues {
		v.SetDefault(k, val)
	}
	for _, pair := range envBindings {
		if err := v.BindEnv(pair[0], pair[1]); err != nil {
			return nil, fmt.Errorf("bind env failed: %w", err)
		}
	}
	if err := v.ReadInConfig(); err != nil {
		var notFound viper.ConfigFileNotFoundError
		if explicit || (!errors.As(err, &notFound) && !os.IsNotExist(err)) {
			return nil, fmt.Errorf("read config failed: %w", err)
		}
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return nil, fmt.Errorf("unmarshal config failed: %w", err)
	}
	cfg.Database.Driver = v.GetString("database.driver")
	cfg.Database.DSN = v.GetString("database.dsn")
	cfg.Database.MigrationsDir = v.GetString("database.migrations_dir")
	cfg.Database.BackgroundMaxOpenConns = int32(v.GetInt("database.background_max_open_conns"))
	cfg.Database.BackgroundMinOpenConns = int32(v.GetInt("database.background_min_open_conns"))
	cfg.Cache.Provider = v.GetString("cache.provider")
	cfg.Cache.CleanupInterval = v.GetDuration("cache.cleanup_interval")
	cfg.Cache.Redis = RedisConfig{
		Addr: v.GetString("cache.redis.addr"), Username: v.GetString("cache.redis.username"),
		Password: v.GetString("cache.redis.password"), DB: v.GetInt("cache.redis.db"), KeyPrefix: v.GetString("cache.redis.key_prefix"),
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// Validate 校验配置是否满足应用启动要求。
func (c Config) Validate() error {
	driver := c.Database.EffectiveDriver()
	checks := []struct {
		bad bool
		msg string
	}{
		{c.Auth.SessionTTL != 0 && (c.Auth.SessionTTL < 5*time.Minute || c.Auth.SessionTTL > 30*24*time.Hour), "auth.session_ttl must be between 5m and 720h"},
		{c.Auth.MaxSessions < 0 || c.Auth.MaxSessions > 100, "auth.max_sessions must be between 1 and 100, or 0 for default"},
		{strings.TrimSpace(c.Server.Addr) == "", "server.addr is required"},
		{!slices.Contains([]string{"debug", "release", "test"}, c.Server.Mode), "server.mode is invalid: " + c.Server.Mode},
		{c.Server.ReadHeaderTimeout <= 0, "server.read_header_timeout must be greater than 0"},
		{c.Server.ShutdownTimeout <= 0, "server.shutdown_timeout must be greater than 0"},
		{!slices.Contains([]string{"sqlite", "postgres"}, driver), "database.driver is invalid: " + driver},
		{strings.TrimSpace(c.Database.DSN) == "", "database.dsn is required"},
		{driver == "sqlite" && looksLikePostgresDSN(c.Database.DSN), "database.driver=sqlite conflicts with postgres dsn"},
		{driver == "postgres" && looksLikeSQLiteDSN(c.Database.DSN), "database.driver=postgres conflicts with sqlite dsn"},
		{c.Database.MaxOpenConns <= 0, "database.max_open_conns must be greater than 0"},
		{c.Database.MinOpenConns < 0 || c.Database.MinOpenConns > c.Database.MaxOpenConns, "database.min_open_conns must be between 0 and max_open_conns"},
		{c.Database.BackgroundMaxOpenConns <= 0, "database.background_max_open_conns must be greater than 0"},
		{c.Database.BackgroundMinOpenConns < 0 || c.Database.BackgroundMinOpenConns > c.Database.BackgroundMaxOpenConns, "database.background_min_open_conns must be between 0 and background_max_open_conns"},
		{c.Database.MaxConnLifetime <= 0, "database.max_conn_lifetime must be greater than 0"},
		{c.Database.MaxConnIdleTime <= 0, "database.max_conn_idle_time must be greater than 0"},
		{c.Cache.CleanupInterval <= 0, "cache.cleanup_interval must be greater than 0"},
		{!slices.Contains([]string{"memory", "pg", "redis"}, c.Cache.Provider), "cache.provider is invalid: " + c.Cache.Provider},
		{c.Cache.Provider == "pg" && driver != "postgres", "cache.provider=pg requires postgres database driver"},
		{c.Cache.Provider == "redis" && strings.TrimSpace(c.Cache.Redis.Addr) == "", "cache.redis.addr is required when cache.provider=redis"},
		{c.Lock.DefaultTTL <= 0, "lock.default_ttl must be greater than 0"},
		{c.Cluster.SyncInterval < 0, "cluster.sync_interval must not be negative"},
		{c.Cluster.RequestTimeout < 0, "cluster.request_timeout must not be negative"},
		{c.Server.Mode == "release" && strings.TrimSpace(c.Cluster.EncryptionKey) == "", "cluster.encryption_key is required when server.mode=release"},
	}
	for _, chk := range checks {
		if chk.bad {
			return errors.New(chk.msg)
		}
	}
	return nil
}
