package middleware

import (
	"context"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/requestid"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/agnathor/finances-go/internal/config"
	"github.com/agnathor/finances-go/internal/observability"
	"github.com/agnathor/finances-go/pkg/jwt"
)

func TestRequestTelemetryPropagatesIdentityAndExcludesSensitiveData(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	traces := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	reader := sdkmetric.NewManualReader()
	metrics := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	oldTracer, oldMeter, oldPropagator := otel.GetTracerProvider(), otel.GetMeterProvider(), otel.GetTextMapPropagator()
	otel.SetTracerProvider(traces)
	otel.SetMeterProvider(metrics)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	t.Cleanup(func() {
		otel.SetTracerProvider(oldTracer)
		otel.SetMeterProvider(oldMeter)
		otel.SetTextMapPropagator(oldPropagator)
		_ = traces.Shutdown(context.Background())
		_ = metrics.Shutdown(context.Background())
	})
	checkMetricAttributes := func(attrs []attribute.KeyValue, userID string) {
		t.Helper()
		for _, attr := range attrs {
			key, value := string(attr.Key), attr.Value.Emit()
			if strings.Contains(key, "user") || strings.Contains(key, "request_id") ||
				strings.Contains(value, userID) || strings.Contains(value, "private-") {
				t.Fatal("high-cardinality or sensitive attribute appeared in metrics")
			}
		}
	}

	telemetry, err := RequestTelemetry()
	if err != nil {
		t.Fatal(err)
	}

	app := fiber.New()
	app.Use(requestid.New())
	app.Use(telemetry)
	app.Use(Recovery())
	manager := jwt.NewManager(config.JWTConfig{Secret: "test-secret", AccessExpiration: time.Hour})
	userID := uuid.NewString()
	token, _, err := manager.GenerateAccessToken(userID)
	if err != nil {
		t.Fatal(err)
	}
	var contextUser string
	app.Get("/api/items/:id", AuthRequired(manager), func(c *fiber.Ctx) error {
		contextUser = observability.UserID(c.UserContext())
		return c.SendStatus(fiber.StatusOK)
	})
	app.Get("/error", func(*fiber.Ctx) error { return errors.New("private-error-detail") })
	app.Get("/panic", func(*fiber.Ctx) error { panic("private-panic-detail") })
	app.Get("/health", func(c *fiber.Ctx) error { return c.SendStatus(fiber.StatusOK) })

	req := httptest.NewRequest("GET", "http://example.test/api/items/private-object?token=private-query", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	req.Header.Set("X-Request-ID", "invalid private request id")
	resp, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 200 || contextUser != userID {
		t.Fatalf("unexpected status or authenticated context: %d", resp.StatusCode)
	}
	if _, err := uuid.Parse(resp.Header.Get("X-Request-ID")); err != nil {
		t.Fatal("request ID was not replaced with an opaque UUID")
	}
	spans := recorder.Ended()
	if len(spans) != 1 || spans[0].Name() != "GET /api/items/{id}" {
		t.Fatalf("unexpected HTTP spans: %v", len(spans))
	}
	if spans[0].SpanContext().TraceID().String() != "4bf92f3577b34da6a3ce929d0e0e4736" ||
		spans[0].Parent().SpanID().String() != "00f067aa0ba902b7" {
		t.Fatal("traceparent was not propagated")
	}
	var foundUser bool
	for _, attr := range spans[0].Attributes() {
		if string(attr.Key) == "user.id" && attr.Value.AsString() == userID {
			foundUser = true
		}
		value := attr.Value.Emit()
		for _, secret := range []string{"private-object", "private-query", token} {
			if strings.Contains(value, secret) {
				t.Fatal("sensitive request data appeared in a span")
			}
		}

	}
	if !foundUser {
		t.Fatal("authenticated user was not added to HTTP span")
	}

	failed, err := app.Test(httptest.NewRequest("GET", "http://example.test/error", nil))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, failed.Body)
	_ = failed.Body.Close()
	spans = recorder.Ended()
	if failed.StatusCode != 500 || len(spans) != 2 || spans[1].Status().Code != codes.Error {
		t.Fatal("HTTP failure was not represented as a span error")
	}
	for _, event := range spans[1].Events() {
		for _, attr := range event.Attributes {
			if strings.Contains(attr.Value.Emit(), "private-error-detail") {
				t.Fatal("private error detail appeared in telemetry")
			}
		}
	}
	health, err := app.Test(httptest.NewRequest("GET", "http://example.test/health", nil))
	if err != nil {
		t.Fatal(err)
	}
	_ = health.Body.Close()
	if len(recorder.Ended()) != 2 {
		t.Fatal("health check produced a span")
	}
	unauthorized, err := app.Test(httptest.NewRequest("GET", "http://example.test/api/items/private-object", nil))
	if err != nil {
		t.Fatal(err)
	}
	_ = unauthorized.Body.Close()
	if unauthorized.StatusCode != 401 {
		t.Fatal("unauthenticated request was not rejected")
	}
	for _, attr := range recorder.Ended()[2].Attributes() {
		if string(attr.Key) == "user.id" {
			t.Fatal("unauthenticated request was assigned a user")
		}
	}
	panicResponse, err := app.Test(httptest.NewRequest("GET", "http://example.test/panic", nil))
	if err != nil {
		t.Fatal(err)
	}
	_ = panicResponse.Body.Close()
	panicSpan := recorder.Ended()[3]
	if panicResponse.StatusCode != 500 || panicSpan.Status().Code != codes.Error {
		t.Fatal("panic was not reported as an error")
	}
	for _, event := range panicSpan.Events() {
		for _, attr := range event.Attributes {
			if strings.Contains(attr.Value.Emit(), "private-panic-detail") {
				t.Fatal("panic contents appeared in telemetry")
			}
		}
	}
	missing, err := app.Test(httptest.NewRequest("GET", "http://example.test/missing/private-object?token=private-query", nil))
	if err != nil {
		t.Fatal(err)
	}
	_ = missing.Body.Close()
	missingSpan := recorder.Ended()[4]
	if missing.StatusCode != 404 || strings.Contains(missingSpan.Name(), "private-object") {
		t.Fatal("unmatched route was not normalized")
	}

	var data metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	counts := make(map[string]int64)
	durations := uint64(0)
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			switch points := m.Data.(type) {
			case metricdata.Sum[int64]:
				for _, point := range points.DataPoints {
					checkMetricAttributes(point.Attributes.ToSlice(), userID)
					counts[m.Name] += point.Value
				}
			case metricdata.Histogram[float64]:
				for _, point := range points.DataPoints {
					checkMetricAttributes(point.Attributes.ToSlice(), userID)
					if m.Name == "http.server.request.duration" {
						durations += point.Count
					}
				}
			}
		}
	}
	if counts["http.server.requests"] != 5 || counts["http.server.errors"] != 2 ||
		counts["http.server.active_requests"] != 0 || durations != 5 {
		t.Fatal("HTTP metrics do not reflect completed, failed and active requests")
	}
}
