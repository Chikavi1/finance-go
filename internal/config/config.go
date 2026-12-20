package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/viper"
)

type Config struct {
	Server        ServerConfig
	Database      DatabaseConfig
	Redis         RedisConfig
	JWT           JWTConfig
	Asynq         AsynqConfig
	Email         EmailConfig
	App           AppConfig
	Telemetry     TelemetryConfig
	EncryptionKey string
}

type ServerConfig struct {
	Port string
	Host string
}

type DatabaseConfig struct {
	AutoMigrate bool
	Host        string
	Port        string
	User        string
	Password    string
	Name        string
	SSLMode     string
	MaxConns    int
	MinConns    int
}

type RedisConfig struct {
	URL      string
	Host     string
	Port     string
	Password string
	DB       int
}

type JWTConfig struct {
	Secret            string
	AccessExpiration  time.Duration
	RefreshExpiration time.Duration
	ResetExpiration   time.Duration
}

type AsynqConfig struct {
	RedisURL string
}

type EmailConfig struct {
	SMTPHost                string
	SMTPPort                string
	SMTPUser                string
	SMTPPass                string
	SMTPFrom                string
	ReportNotificationEmail string
}

type AppConfig struct {
	Name               string
	Env                string
	LogLevel           string
	LogFormat          string
	CORSAllowedOrigins string
	FrontendURL        string
}

type TelemetryConfig struct {
	ServiceName        string
	ServiceNamespace   string
	ServiceVersion     string
	ResourceAttributes string
	Environment        string
	Endpoint           string
	Protocol           string
	Insecure           bool
	TracingEnabled     bool
	MetricsEnabled     bool
	Sampler            string
	SamplingRatio      float64
	ExportTimeout      time.Duration
	MetricInterval     time.Duration
	BatchDelay         time.Duration
	BatchQueueSize     int
	BatchSize          int
}

func Load() (*Config, error) {
	v := viper.New()

	v.SetConfigFile(".env")
	v.SetConfigType("env")
	v.AddConfigPath(".")
	v.AddConfigPath("..")

	v.AutomaticEnv()

	v.SetDefault("SERVER_PORT", "8080")
	v.SetDefault("SERVER_HOST", "0.0.0.0")
	v.SetDefault("DATABASE_HOST", "localhost")
	v.SetDefault("DATABASE_PORT", "5432")
	v.SetDefault("DATABASE_USER", "finances")
	v.SetDefault("DATABASE_PASSWORD", "finances")
	v.SetDefault("DATABASE_NAME", "finances")
	v.SetDefault("DATABASE_SSLMODE", "disable")
	v.SetDefault("DATABASE_AUTO_MIGRATE", true)
	v.SetDefault("DATABASE_MAX_CONNS", 25)
	v.SetDefault("DATABASE_MIN_CONNS", 5)
	v.SetDefault("REDIS_URL", "redis://localhost:6379/0")
	v.SetDefault("REDIS_HOST", "localhost")
	v.SetDefault("REDIS_PORT", "6379")
	v.SetDefault("REDIS_PASSWORD", "")
	v.SetDefault("REDIS_DB", 0)
	v.SetDefault("JWT_SECRET", "change-this-to-a-secure-random-string-at-least-32-chars")
	v.SetDefault("JWT_ACCESS_EXPIRATION", "15m")
	v.SetDefault("JWT_REFRESH_EXPIRATION", "168h")
	v.SetDefault("JWT_RESET_EXPIRATION", "30m")

	v.SetDefault("ASYNC_REDIS_URL", "redis://localhost:6379/1")
	v.SetDefault("SMTP_HOST", "")
	v.SetDefault("SMTP_PORT", "587")
	v.SetDefault("SMTP_USER", "")
	v.SetDefault("SMTP_PASS", "")
	v.SetDefault("SMTP_FROM", "")
	v.SetDefault("REPORT_NOTIFICATION_EMAIL", "")
	v.SetDefault("APP_NAME", "Finances API")
	v.SetDefault("APP_ENV", "development")
	v.SetDefault("LOG_LEVEL", "debug")
	v.SetDefault("LOG_FORMAT", "auto")
	v.SetDefault("CORS_ALLOWED_ORIGINS", "*")
	v.SetDefault("FRONTEND_URL", "http://localhost:5173")
	v.SetDefault("OTEL_SERVICE_NAME", "finances-api")
	v.SetDefault("OTEL_SERVICE_NAMESPACE", "finances")
	v.SetDefault("OTEL_SERVICE_VERSION", "unknown")
	v.SetDefault("OTEL_RESOURCE_ATTRIBUTES", "")
	v.SetDefault("OTEL_EXPORTER_OTLP_ENDPOINT", "localhost:4317")
	v.SetDefault("OTEL_EXPORTER_OTLP_PROTOCOL", "grpc")
	v.SetDefault("OTEL_EXPORTER_OTLP_INSECURE", false)
	v.SetDefault("OTEL_TRACES_ENABLED", false)
	v.SetDefault("OTEL_METRICS_ENABLED", false)
	v.SetDefault("OTEL_TRACES_SAMPLER", "parentbased_traceidratio")
	v.SetDefault("OTEL_TRACES_SAMPLER_ARG", "0.1")
	v.SetDefault("OTEL_EXPORTER_OTLP_TIMEOUT", "10000")
	v.SetDefault("OTEL_METRICS_EXPORT_INTERVAL", "60000")
	v.SetDefault("OTEL_BSP_SCHEDULE_DELAY", "5000")
	v.SetDefault("OTEL_BSP_MAX_QUEUE_SIZE", "2048")
	v.SetDefault("OTEL_BSP_MAX_EXPORT_BATCH_SIZE", "512")
	v.SetDefault("ENCRYPTION_KEY", "")

	if _, err := os.Stat(".env"); err == nil {
		if err := v.ReadInConfig(); err != nil {
			return nil, fmt.Errorf("error reading config file: %w", err)
		}
	}

	if v.GetString("APP_ENV") == "production" {
		if _, set := os.LookupEnv("DATABASE_AUTO_MIGRATE"); !set && !v.InConfig("DATABASE_AUTO_MIGRATE") {
			v.SetDefault("DATABASE_AUTO_MIGRATE", false)
		}
	}

	if v.GetString("APP_ENV") == "production" && os.Getenv("FINAI_CONFIG_ROLE") != "mcp" {
		for _, key := range []string{
			"DATABASE_HOST", "DATABASE_PORT", "DATABASE_USER",
			"DATABASE_PASSWORD", "DATABASE_NAME", "DATABASE_SSLMODE",
		} {
			value, set := os.LookupEnv(key)
			if !set && v.InConfig(key) {
				value, set = v.GetString(key), true
			}
			if !set || value == "" {
				return nil, fmt.Errorf("%s must be set in production", key)
			}
		}
	}

	accessExp, err := time.ParseDuration(v.GetString("JWT_ACCESS_EXPIRATION"))
	if err != nil {
		return nil, fmt.Errorf("invalid JWT_ACCESS_EXPIRATION: %w", err)
	}

	refreshExp, err := time.ParseDuration(v.GetString("JWT_REFRESH_EXPIRATION"))
	if err != nil {
		return nil, fmt.Errorf("invalid JWT_REFRESH_EXPIRATION: %w", err)
	}

	resetExp, err := time.ParseDuration(v.GetString("JWT_RESET_EXPIRATION"))
	if err != nil {
		return nil, fmt.Errorf("invalid JWT_RESET_EXPIRATION: %w", err)
	}

	telemetry, err := loadTelemetry(v)
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		EncryptionKey: v.GetString("ENCRYPTION_KEY"),
		Server: ServerConfig{
			Port: v.GetString("SERVER_PORT"),
			Host: v.GetString("SERVER_HOST"),
		},
		Database: DatabaseConfig{
			AutoMigrate: v.GetBool("DATABASE_AUTO_MIGRATE"),
			Host:        v.GetString("DATABASE_HOST"),
			Port:        v.GetString("DATABASE_PORT"),
			User:        v.GetString("DATABASE_USER"),
			Password:    v.GetString("DATABASE_PASSWORD"),
			Name:        v.GetString("DATABASE_NAME"),
			SSLMode:     v.GetString("DATABASE_SSLMODE"),
			MaxConns:    v.GetInt("DATABASE_MAX_CONNS"),
			MinConns:    v.GetInt("DATABASE_MIN_CONNS"),
		},
		Redis: RedisConfig{
			URL:      v.GetString("REDIS_URL"),
			Host:     v.GetString("REDIS_HOST"),
			Port:     v.GetString("REDIS_PORT"),
			Password: v.GetString("REDIS_PASSWORD"),
			DB:       v.GetInt("REDIS_DB"),
		},
		JWT: JWTConfig{
			Secret:            v.GetString("JWT_SECRET"),
			AccessExpiration:  accessExp,
			RefreshExpiration: refreshExp,
			ResetExpiration:   resetExp,
		},
		Asynq: AsynqConfig{
			RedisURL: v.GetString("ASYNC_REDIS_URL"),
		},
		Email: EmailConfig{
			SMTPHost:                v.GetString("SMTP_HOST"),
			SMTPPort:                v.GetString("SMTP_PORT"),
			SMTPUser:                v.GetString("SMTP_USER"),
			SMTPPass:                v.GetString("SMTP_PASS"),
			SMTPFrom:                v.GetString("SMTP_FROM"),
			ReportNotificationEmail: v.GetString("REPORT_NOTIFICATION_EMAIL"),
		},
		App: AppConfig{
			Name:               v.GetString("APP_NAME"),
			Env:                v.GetString("APP_ENV"),
			LogLevel:           v.GetString("LOG_LEVEL"),
			LogFormat:          v.GetString("LOG_FORMAT"),
			CORSAllowedOrigins: v.GetString("CORS_ALLOWED_ORIGINS"),
			FrontendURL:        v.GetString("FRONTEND_URL"),
		},
		Telemetry: telemetry,
	}

	// Production must never silently start with development credentials or an
	// unrestricted browser origin. Fail fast so a misconfigured deployment is
	// visible before it can accept user data.
	if cfg.App.Env == "production" {
		if cfg.JWT.Secret == "" || cfg.JWT.Secret == "change-this-to-a-secure-random-string-at-least-32-chars" || len(cfg.JWT.Secret) < 32 {
			return nil, fmt.Errorf("JWT_SECRET must be a unique value of at least 32 characters in production")
		}
		if os.Getenv("FINAI_CONFIG_ROLE") != "mcp" && strings.TrimSpace(cfg.EncryptionKey) == "" {
			return nil, fmt.Errorf("ENCRYPTION_KEY is required in production")
		}
		if cfg.App.CORSAllowedOrigins == "" || cfg.App.CORSAllowedOrigins == "*" {
			return nil, fmt.Errorf("CORS_ALLOWED_ORIGINS must list the production frontend origin in production")
		}
	}

	return cfg, nil
}

func loadTelemetry(v *viper.Viper) (TelemetryConfig, error) {
	boolValue := func(key string) (bool, error) {
		value, err := strconv.ParseBool(v.GetString(key))
		if err != nil {
			return false, fmt.Errorf("invalid %s: expected true or false", key)
		}
		return value, nil
	}
	positiveInt := func(key string) (int, error) {
		value, err := strconv.Atoi(v.GetString(key))
		if err != nil || value <= 0 {
			return 0, fmt.Errorf("invalid %s: expected a positive integer", key)
		}
		return value, nil
	}

	cfg := TelemetryConfig{
		ServiceName:        v.GetString("OTEL_SERVICE_NAME"),
		ServiceNamespace:   v.GetString("OTEL_SERVICE_NAMESPACE"),
		ServiceVersion:     v.GetString("OTEL_SERVICE_VERSION"),
		ResourceAttributes: v.GetString("OTEL_RESOURCE_ATTRIBUTES"),
		Environment:        v.GetString("APP_ENV"),
		Endpoint:           v.GetString("OTEL_EXPORTER_OTLP_ENDPOINT"),
		Protocol:           v.GetString("OTEL_EXPORTER_OTLP_PROTOCOL"),
		Sampler:            v.GetString("OTEL_TRACES_SAMPLER"),
	}
	var err error
	if cfg.Insecure, err = boolValue("OTEL_EXPORTER_OTLP_INSECURE"); err != nil {
		return cfg, err
	}
	if cfg.TracingEnabled, err = boolValue("OTEL_TRACES_ENABLED"); err != nil {
		return cfg, err
	}
	if cfg.MetricsEnabled, err = boolValue("OTEL_METRICS_ENABLED"); err != nil {
		return cfg, err
	}
	if cfg.ServiceName == "" || cfg.Protocol != "grpc" {
		return cfg, fmt.Errorf("OTEL_SERVICE_NAME must not be empty and OTEL_EXPORTER_OTLP_PROTOCOL must be grpc")
	}
	if _, _, err := net.SplitHostPort(cfg.Endpoint); err != nil {
		return cfg, fmt.Errorf("OTEL_EXPORTER_OTLP_ENDPOINT must use host:port")
	}
	switch cfg.Sampler {
	case "always_on", "always_off", "traceidratio", "parentbased_traceidratio", "parentbased_always_on", "parentbased_always_off":
	default:
		return cfg, fmt.Errorf("unsupported OTEL_TRACES_SAMPLER")
	}
	cfg.SamplingRatio, err = strconv.ParseFloat(v.GetString("OTEL_TRACES_SAMPLER_ARG"), 64)
	if err != nil || cfg.SamplingRatio < 0 || cfg.SamplingRatio > 1 || cfg.SamplingRatio != cfg.SamplingRatio {
		return cfg, fmt.Errorf("OTEL_TRACES_SAMPLER_ARG must be between 0 and 1")
	}
	timeout, err := positiveInt("OTEL_EXPORTER_OTLP_TIMEOUT")
	if err != nil {
		return cfg, err
	}
	interval, err := positiveInt("OTEL_METRICS_EXPORT_INTERVAL")
	if err != nil {
		return cfg, err
	}
	delay, err := positiveInt("OTEL_BSP_SCHEDULE_DELAY")
	if err != nil {
		return cfg, err
	}
	if cfg.BatchQueueSize, err = positiveInt("OTEL_BSP_MAX_QUEUE_SIZE"); err != nil {
		return cfg, err
	}
	if cfg.BatchSize, err = positiveInt("OTEL_BSP_MAX_EXPORT_BATCH_SIZE"); err != nil {
		return cfg, err
	}
	if cfg.BatchSize > cfg.BatchQueueSize {
		return cfg, fmt.Errorf("OTEL_BSP_MAX_EXPORT_BATCH_SIZE exceeds OTEL_BSP_MAX_QUEUE_SIZE")
	}
	cfg.ExportTimeout = time.Duration(timeout) * time.Millisecond
	cfg.MetricInterval = time.Duration(interval) * time.Millisecond
	cfg.BatchDelay = time.Duration(delay) * time.Millisecond
	if cfg.ExportTimeout <= 0 || cfg.MetricInterval <= 0 || cfg.BatchDelay <= 0 {
		return cfg, fmt.Errorf("telemetry duration is out of range")
	}
	return cfg, nil
}
