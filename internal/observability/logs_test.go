package observability

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"
	collectorlogs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"

	"github.com/agnathor/finances-go/internal/config"
	"github.com/agnathor/finances-go/pkg/logger"
)

func TestLogsExportToCollectorWithResourceAndTrace(t *testing.T) {
	received := make(chan *collectorlogs.ExportLogsServiceRequest, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/logs" || r.Method != http.MethodPost {
			t.Errorf("unexpected OTLP request: %s %s", r.Method, r.URL.Path)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var request collectorlogs.ExportLogsServiceRequest
		if err := proto.Unmarshal(body, &request); err != nil {
			t.Error(err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		received <- &request
		w.Header().Set("Content-Type", "application/x-protobuf")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	oldStdout := os.Stdout
	readEnd, writeEnd, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writeEnd
	t.Cleanup(func() {
		os.Stdout = oldStdout
		readEnd.Close()
		writeEnd.Close()
		logger.InitWithFormat("info", "json", "test")
	})
	logger.InitWithFormat("info", "json", "test")
	providers, err := Init(context.Background(), config.TelemetryConfig{
		ServiceName: "finai", ServiceNamespace: "finai", ServiceVersion: "test", Environment: "test",
		ResourceAttributes: "project=finai", LogsEnabled: true, LogsEndpoint: server.URL + "/v1/logs", ExportTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	traceID, _ := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	spanID, _ := trace.SpanIDFromHex("00f067aa0ba902b7")
	ctx := trace.ContextWithSpanContext(context.Background(), trace.NewSpanContext(trace.SpanContextConfig{TraceID: traceID, SpanID: spanID}))
	logger.ForContext(ctx).Info("request rejected", zap.String("failure.reason", "validation_failed"))
	logger.ForContext(ctx).Debug("debug filtered")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := providers.Shutdown(shutdownCtx); err != nil {
		t.Fatal(err)
	}
	writeEnd.Close()
	stdout, err := io.ReadAll(readEnd)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stdout), "request rejected") || strings.Contains(string(stdout), "otel.context") {
		t.Fatalf("stdout missing message or leaking context: %s", stdout)
	}
	select {
	case req := <-received:
		if len(req.ResourceLogs) != 1 {
			t.Fatalf("expected one resource: %v", req)
		}
		resource := req.ResourceLogs[0]
		foundProject := false
		for _, attr := range resource.Resource.Attributes {
			if attr.Key == "project" && attr.Value.GetStringValue() == "finai" {
				foundProject = true
			}
		}
		if !foundProject {
			t.Fatal("project=finai resource attribute missing")
		}
		if len(resource.ScopeLogs) != 1 || len(resource.ScopeLogs[0].LogRecords) != 1 {
			t.Fatalf("expected one info-level log: %v", resource.ScopeLogs)
		}
		record := resource.ScopeLogs[0].LogRecords[0]
		if record.Body.GetStringValue() != "request rejected" || string(record.TraceId) != string(traceID[:]) || string(record.SpanId) != string(spanID[:]) {
			t.Fatalf("missing message or native trace correlation: %v", record)
		}
	default:
		t.Fatal("collector did not receive logs")
	}
}
