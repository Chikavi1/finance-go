package logger

import (
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func TestNewEncoderFormat(t *testing.T) {
	tests := []struct {
		name        string
		format      string
		environment string
		wantJSON    bool
	}{
		{name: "auto development uses console", format: "auto", environment: "development"},
		{name: "auto production uses JSON", format: "auto", environment: "production", wantJSON: true},
		{name: "forced JSON in development", format: "json", environment: "development", wantJSON: true},
		{name: "forced console in production", format: "console", environment: "production"},
		{name: "unknown format falls back to environment default", format: "invalid", environment: "production", wantJSON: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encoder := newEncoder(tt.format, tt.environment)
			encoded, err := encoder.EncodeEntry(zapcore.Entry{Level: zapcore.InfoLevel, Message: "ready"}, []zapcore.Field{zap.String("env", tt.environment)})
			if err != nil {
				t.Fatal(err)
			}

			gotJSON := strings.HasPrefix(encoded.String(), "{")
			if gotJSON != tt.wantJSON {
				t.Fatalf("JSON output = %v, want %v: %s", gotJSON, tt.wantJSON, encoded.String())
			}
		})
	}
}
