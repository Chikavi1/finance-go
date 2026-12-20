package logger

import (
	"context"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"github.com/agnathor/finances-go/pkg/requestcontext"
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

func TestForContextCorrelatesLogs(t *testing.T) {
	core, recorded := observer.New(zapcore.InfoLevel)
	previous := log
	log = zap.New(core)
	t.Cleanup(func() { log = previous })
	span := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{1}, SpanID: trace.SpanID{2}, TraceFlags: trace.FlagsSampled,
	})
	ctx := trace.ContextWithSpanContext(context.Background(), span)
	ctx = requestcontext.WithRequestID(ctx, "request-id")
	ctx = requestcontext.WithUserID(ctx, "user-id")
	ForContext(ctx).Info("request completed")
	entry := recorded.All()[0].ContextMap()
	if entry["trace_id"] != span.TraceID().String() || entry["span_id"] != span.SpanID().String() ||
		entry["request_id"] != "request-id" || entry["user.id"] != "user-id" {
		t.Fatal("log is missing correlation fields")
	}
}
