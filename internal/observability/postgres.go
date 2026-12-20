package observability

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"
)

type postgresTracer struct {
	tracer   trace.Tracer
	requests metric.Int64Counter
	failures metric.Int64Counter
	duration metric.Float64Histogram
}

type postgresSpanKey struct{}

type postgresSpan struct {
	span      trace.Span
	start     time.Time
	operation string
}

func NewPostgresTracer() (pgx.QueryTracer, error) {
	meter := otel.Meter("finances/postgres")
	requests, err := meter.Int64Counter("db.client.operations")
	if err != nil {
		return nil, fmt.Errorf("create database operation counter: %w", err)
	}
	failures, err := meter.Int64Counter("db.client.errors")
	if err != nil {
		return nil, fmt.Errorf("create database error counter: %w", err)
	}
	duration, err := meter.Float64Histogram("db.client.operation.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("create database duration histogram: %w", err)
	}
	return &postgresTracer{
		tracer: otel.Tracer("finances/postgres"), requests: requests, failures: failures, duration: duration,
	}, nil
}

func (t *postgresTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	operation := sqlOperation(data.SQL)
	ctx, span := t.tracer.Start(ctx, "postgresql "+operation,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("db.system.name", "postgresql"), attribute.String("db.operation.name", operation)))
	if id := UserID(ctx); id != "" {
		span.SetAttributes(attribute.String("user.id", id))
	}
	return context.WithValue(ctx, postgresSpanKey{}, postgresSpan{span: span, start: time.Now(), operation: operation})
}

func (t *postgresTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	state, ok := ctx.Value(postgresSpanKey{}).(postgresSpan)
	if !ok {
		otel.Handle(errors.New("database trace context missing"))
		return
	}
	defer state.span.End()
	failed := data.Err != nil && !errors.Is(data.Err, pgx.ErrNoRows)
	result := "success"
	if failed {
		result = "error"
	}
	attrs := []attribute.KeyValue{
		attribute.String("db.system.name", "postgresql"),
		attribute.String("db.operation.name", state.operation),
		attribute.String("db.operation.result", result),
	}
	t.requests.Add(ctx, 1, metric.WithAttributes(attrs...))
	t.duration.Record(ctx, time.Since(state.start).Seconds(), metric.WithAttributes(attrs...))
	if failed {
		state.span.SetAttributes(attribute.String("error.type", "database_error"))
		state.span.RecordError(errors.New("database_error"))
		state.span.SetStatus(codes.Error, "database operation failed")
		t.failures.Add(ctx, 1, metric.WithAttributes(attrs...))
	}
}

func sqlOperation(sql string) string {
	sql = strings.TrimSpace(sql)
	for strings.HasPrefix(sql, "--") {
		_, rest, found := strings.Cut(sql, "\n")
		if !found {
			return "OTHER"
		}
		sql = strings.TrimSpace(rest)
	}
	if index := strings.IndexFunc(sql, unicode.IsSpace); index >= 0 {
		sql = sql[:index]
	}
	switch strings.ToUpper(sql) {
	case "SELECT", "INSERT", "UPDATE", "DELETE", "BEGIN", "COMMIT", "ROLLBACK":
		return strings.ToUpper(sql)
	default:
		return "OTHER"
	}
}
