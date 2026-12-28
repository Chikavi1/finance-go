package config

import (
	"strings"
	"testing"
)

func TestProductionRequiresDatabaseComponents(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("APP_ENV", "production")
	t.Setenv("JWT_SECRET", "test-secret-with-at-least-32-characters")
	t.Setenv("ENCRYPTION_KEY", "test-key")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://example.test")
	for _, key := range []string{
		"DATABASE_HOST", "DATABASE_PORT", "DATABASE_USER",
		"DATABASE_PASSWORD", "DATABASE_NAME", "DATABASE_SSLMODE",
	} {
		t.Setenv(key, "configured")
	}

	t.Setenv("DATABASE_PASSWORD", "")
	if _, err := Load(); err == nil || !strings.Contains(err.Error(), "DATABASE_PASSWORD") {
		t.Fatalf("expected missing password error, got %v", err)
	}
	t.Setenv("DATABASE_PASSWORD", "test-password")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Database.Password != "test-password" {
		t.Fatal("configured password was not loaded")
	}
	if cfg.Database.AutoMigrate {
		t.Fatal("automatic migrations must be disabled by default in production")
	}
	t.Setenv("DATABASE_AUTO_MIGRATE", "true")
	cfg, err = Load()
	if err != nil || !cfg.Database.AutoMigrate {
		t.Fatal("explicitly enabled migrations were not honored")
	}
}

func TestProductionMCPDoesNotRequireDatabaseOrEncryptionKey(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("APP_ENV", "production")
	t.Setenv("FINAI_CONFIG_ROLE", "mcp")
	t.Setenv("JWT_SECRET", "test-secret-with-at-least-32-characters")
	t.Setenv("CORS_ALLOWED_ORIGINS", "https://example.test")
	if _, err := Load(); err != nil {
		t.Fatalf("MCP configuration unexpectedly required database credentials: %v", err)
	}
}

func TestLogsEndpointConfiguration(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("OTEL_LOGS_ENABLED", "true")
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "http://otel-collector:4318/v1/logs")
	cfg, err := Load()
	if err != nil || !cfg.Telemetry.LogsEnabled || cfg.Telemetry.LogsEndpoint != "http://otel-collector:4318/v1/logs" {
		t.Fatalf("logs configuration not loaded: %+v, %v", cfg, err)
	}
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "otel-collector:4318")
	if _, err := Load(); err == nil {
		t.Fatal("expected invalid logs URL to fail")
	}
}

func TestTelemetryConfigurationRejectsInvalidValues(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("APP_ENV", "development")
	for _, tc := range []struct {
		key   string
		value string
	}{
		{"OTEL_TRACES_SAMPLER_ARG", "1.5"},
		{"OTEL_EXPORTER_OTLP_PROTOCOL", "http"},
		{"OTEL_TRACES_ENABLED", "not-a-boolean"},
		{"OTEL_LOGS_ENABLED", "not-a-boolean"},
		{"OTEL_METRICS_EXPORT_INTERVAL", "-1"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			t.Setenv(tc.key, tc.value)
			if _, err := Load(); err == nil {
				t.Fatalf("expected invalid %s to fail", tc.key)
			}
		})
	}
}
