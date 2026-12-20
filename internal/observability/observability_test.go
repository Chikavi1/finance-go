package observability

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/agnathor/finances-go/internal/config"
)

func testProviders(t *testing.T) (*tracetest.SpanRecorder, *sdkmetric.ManualReader) {
	t.Helper()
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
	return recorder, reader
}

func TestPostgresInstrumentationDoesNotRecordSQLOrErrors(t *testing.T) {
	recorder, reader := testProviders(t)
	tracer, err := NewPostgresTracer()
	if err != nil {
		t.Fatal(err)
	}
	ctx, parent := otel.Tracer("test").Start(context.Background(), "parent")
	ctx = WithUser(ctx, "opaque-user-id")
	ctx = tracer.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{
		SQL:  "-- name: test\nSELECT * FROM users WHERE email = 'private-sql'",
		Args: []any{"private-argument"},
	})
	tracer.TraceQueryEnd(ctx, nil, pgx.TraceQueryEndData{Err: errors.New("private-database-error")})
	parent.End()
	spans := recorder.Ended()
	if len(spans) != 2 || spans[0].Name() != "postgresql SELECT" ||
		spans[0].Parent().SpanID() != spans[1].SpanContext().SpanID() || spans[0].Status().Code != codes.Error {
		t.Fatal("database span did not preserve operation, parent, or error status")
	}
	assertSpanExcludes(t, spans[0], "private-sql", "private-argument", "private-database-error")
	var data metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	counts := make(map[string]int64)
	var durations uint64
	for _, scope := range data.ScopeMetrics {
		for _, metric := range scope.Metrics {
			switch points := metric.Data.(type) {
			case metricdata.Sum[int64]:
				for _, point := range points.DataPoints {
					counts[metric.Name] += point.Value
					for _, attr := range point.Attributes.ToSlice() {
						if strings.Contains(attr.Value.Emit(), "opaque-user-id") {
							t.Fatal("user ID appeared in database metric labels")
						}
					}
				}
			case metricdata.Histogram[float64]:
				for _, point := range points.DataPoints {
					if metric.Name == "db.client.operation.duration" {
						durations += point.Count
					}
				}
			}
		}
	}
	if counts["db.client.operations"] != 1 || counts["db.client.errors"] != 1 || durations != 1 {
		t.Fatal("database metrics do not reflect the failed operation")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestHTTPTransportPropagatesTraceWithoutRecordingObjectDetails(t *testing.T) {
	recorder, _ := testProviders(t)
	ctx, parent := otel.Tracer("test").Start(context.Background(), "parent")
	var forwarded *http.Request
	transport := HTTPTransport(roundTripFunc(func(req *http.Request) (*http.Response, error) {
		forwarded = req
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("ok"))}, nil
	}))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://storage.test/private-object?token=private-query", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "private-authorization")
	resp, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	parent.End()
	if forwarded == nil || forwarded.URL.Path != "/private-object" || forwarded.URL.RawQuery != "token=private-query" ||
		forwarded.Header.Get("Authorization") != "private-authorization" || forwarded.Header.Get("traceparent") == "" {
		t.Fatal("outbound request was changed or trace context was not propagated")
	}
	spans := recorder.Ended()
	if len(spans) != 2 || spans[0].Parent().SpanID() != spans[1].SpanContext().SpanID() {
		t.Fatal("outbound span did not preserve parent")
	}
	assertSpanExcludes(t, spans[0], "private-object", "private-query", "private-authorization")
}

func TestHTTPTransportSanitizesErrorButReturnsOriginal(t *testing.T) {
	recorder, _ := testProviders(t)
	original := errors.New("private-outbound-error")
	transport := HTTPTransport(roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, original }))
	req := &http.Request{Method: http.MethodGet, URL: &url.URL{Scheme: "http", Host: "storage.test", Path: "/private"}}
	_, err := transport.RoundTrip(req)
	if !errors.Is(err, original) {
		t.Fatal("original transport error was not returned")
	}
	spans := recorder.Ended()
	if len(spans) != 1 || spans[0].Status().Code != codes.Error {
		t.Fatal("outbound error was not recorded")
	}
	assertSpanExcludes(t, spans[0], "private-outbound-error", "/private")
}

type failingResponseBody struct{ err error }

func (b failingResponseBody) Read([]byte) (int, error) { return 0, b.err }
func (b failingResponseBody) Close() error             { return nil }

func TestHTTPTransportSanitizesResponseBodyError(t *testing.T) {
	recorder, _ := testProviders(t)
	original := errors.New("private-body-error")
	transport := HTTPTransport(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: failingResponseBody{err: original}}, nil
	}))
	req, err := http.NewRequest(http.MethodGet, "http://storage.test/private", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.ReadAll(resp.Body)
	if !errors.Is(err, original) {
		t.Fatal("original response body error was not returned")
	}
	_ = resp.Body.Close()
	spans := recorder.Ended()
	if len(spans) != 1 || spans[0].Status().Code != codes.Error {
		t.Fatal("response body error was not recorded")
	}
	assertSpanExcludes(t, spans[0], "private-body-error", "/private")
}

func assertSpanExcludes(t *testing.T, span sdktrace.ReadOnlySpan, secrets ...string) {
	t.Helper()
	values := []string{span.Name(), span.Status().Description}
	for _, attr := range span.Attributes() {
		values = append(values, attr.Value.Emit())
	}
	for _, event := range span.Events() {
		values = append(values, event.Name)
		for _, attr := range event.Attributes {
			values = append(values, attr.Value.Emit())
		}
	}
	for _, value := range values {
		for _, secret := range secrets {
			if strings.Contains(value, secret) {
				t.Fatal("sensitive value appeared in telemetry")
			}
		}
	}
}

func TestSamplerAndShutdownWithoutCollector(t *testing.T) {
	cfg := config.TelemetryConfig{Sampler: "parentbased_traceidratio", SamplingRatio: 0}
	decision := sampler(cfg).ShouldSample(sdktrace.SamplingParameters{ParentContext: context.Background()})
	if decision.Decision != sdktrace.Drop {
		t.Fatal("zero sampling ratio must drop root spans")
	}

	remote := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{1}, SpanID: trace.SpanID{1}, TraceFlags: trace.FlagsSampled, Remote: true,
	})
	decision = sampler(cfg).ShouldSample(sdktrace.SamplingParameters{ParentContext: trace.ContextWithRemoteSpanContext(context.Background(), remote)})
	if decision.Decision != sdktrace.RecordAndSample {
		t.Fatal("sampled remote parent must be respected")
	}
	cfg = config.TelemetryConfig{
		ServiceName: "test", ServiceNamespace: "test", ServiceVersion: "test", Environment: "test",
		Endpoint: "127.0.0.1:1", Insecure: true, TracingEnabled: true, MetricsEnabled: true,
		Sampler: "always_on", ExportTimeout: 100 * time.Millisecond, MetricInterval: time.Hour,
		BatchDelay: time.Hour, BatchQueueSize: 8, BatchSize: 4,
	}
	oldTracer, oldMeter, oldPropagator := otel.GetTracerProvider(), otel.GetMeterProvider(), otel.GetTextMapPropagator()
	defer func() {
		otel.SetTracerProvider(oldTracer)
		otel.SetMeterProvider(oldMeter)
		otel.SetTextMapPropagator(oldPropagator)
	}()
	start := time.Now()
	providers, err := Init(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("collector unavailability blocked initialization")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := providers.Shutdown(ctx); err == nil {
		t.Fatal("collector export failure was not surfaced during shutdown")
	}
}

func TestTelemetryResourceAttributes(t *testing.T) {
	cfg := config.TelemetryConfig{
		ServiceName: "api", ServiceNamespace: "finance", ServiceVersion: "1",
		Environment: "development", ResourceAttributes: "deployment.environment=production,region=us%2Deast",
	}
	res, err := telemetryResource(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if resourceString(res, "service.name") != "api" ||
		resourceString(res, "deployment.environment") != "production" ||
		resourceString(res, "region") != "us-east" {
		t.Fatal("resource attributes were not applied")
	}
	cfg.ResourceAttributes = "region=%invalid"
	if _, err := telemetryResource(cfg); err == nil {
		t.Fatal("invalid resource encoding was accepted")
	}
}
