package config

import (
	"strings"
	"testing"
)

func TestProductionRequiresDatabaseComponents(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("APP_ENV", "production")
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
