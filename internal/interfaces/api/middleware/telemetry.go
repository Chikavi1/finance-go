package middleware

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"

	"github.com/agnathor/finances-go/internal/interfaces/api/validator"
	"github.com/agnathor/finances-go/pkg/logger"
	"github.com/agnathor/finances-go/pkg/requestcontext"
)

var routeParameter = regexp.MustCompile(`:([A-Za-z0-9_]+)`)

func RequestTelemetry() (fiber.Handler, error) {
	meter := otel.Meter("finances/http")
	requests, err := meter.Int64Counter("http.server.requests", metric.WithDescription("Completed HTTP requests"))
	if err != nil {
		return nil, fmt.Errorf("create HTTP request counter: %w", err)
	}
	failures, err := meter.Int64Counter("http.server.errors", metric.WithDescription("HTTP server errors"))
	if err != nil {
		return nil, fmt.Errorf("create HTTP error counter: %w", err)
	}
	duration, err := meter.Float64Histogram("http.server.request.duration", metric.WithUnit("s"))
	if err != nil {
		return nil, fmt.Errorf("create HTTP duration histogram: %w", err)
	}
	active, err := meter.Int64UpDownCounter("http.server.active_requests")
	if err != nil {
		return nil, fmt.Errorf("create HTTP active request counter: %w", err)
	}
	tracer := otel.Tracer("finances/http")

	return func(c *fiber.Ctx) error {
		if c.Path() == "/health" || c.Path() == "/api/v1/health" || c.Path() == "/metrics" {
			return c.Next()
		}
		method := safeMethod(c.Method())
		carrier := propagation.MapCarrier{}
		for _, key := range []string{"traceparent", "tracestate"} {
			if value := c.Get(key); value != "" {
				carrier[key] = value
			}
		}
		ctx := otel.GetTextMapPropagator().Extract(c.Context(), carrier)
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		id, _ := c.Locals("requestid").(string)
		if _, err := uuid.Parse(id); err != nil {
			id = uuid.NewString()
			c.Set(fiber.HeaderXRequestID, id)
			c.Locals("requestid", id)
		}
		ctx = requestcontext.WithRequestID(ctx, id)
		ctx, span := tracer.Start(ctx, method, trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(attribute.String("http.request.method", method), attribute.String("request.id", id)))
		defer span.End()
		c.SetUserContext(ctx)
		start := time.Now()
		active.Add(ctx, 1, metric.WithAttributes(attribute.String("http.request.method", method)))
		defer active.Add(ctx, -1, metric.WithAttributes(attribute.String("http.request.method", method)))

		err := c.Next()
		if err != nil {
			err = c.App().Config().ErrorHandler(c, err)
		}
		status := c.Response().StatusCode()
		route := normalizedRoute(c)
		attrs := []attribute.KeyValue{
			attribute.String("http.request.method", method),
			attribute.String("http.route", route),
			attribute.Int("http.response.status_code", status),
		}
		span.SetName(method + " " + route)
		span.SetAttributes(attrs...)
		span.SetAttributes(attribute.String("url.path", route))
		elapsed := time.Since(start)
		requests.Add(ctx, 1, metric.WithAttributes(attrs...))
		duration.Record(ctx, elapsed.Seconds(), metric.WithAttributes(attrs...))
		fields := []zap.Field{
			zap.String("http.request.method", method),
			zap.String("url.path", route),
			zap.Int("http.response.status_code", status),
			zap.Duration("duration", elapsed),
		}
		if reason, ok := c.Locals(validator.TelemetryReason).(string); ok {
			span.SetAttributes(attribute.String("failure.reason", reason))
			fields = append(fields, zap.String("failure.reason", reason))
		}
		if validationFailures, ok := c.Locals(validator.TelemetryFailures).([]string); ok {
			span.SetAttributes(attribute.StringSlice("validation.failures", validationFailures))
			fields = append(fields, zap.Strings("validation.failures", validationFailures))
		}
		log := logger.ForContext(c.UserContext())
		switch {
		case status >= 500 || err != nil:
			errorType := "http.server_error"
			if c.Locals("telemetry.panic") == true {
				errorType = "panic"
			}
			span.SetAttributes(attribute.String("error.type", errorType))
			span.RecordError(errors.New(errorType))
			span.SetStatus(codes.Error, "HTTP server error")
			failures.Add(ctx, 1, metric.WithAttributes(attrs...))
			log.Error("request failed", append(fields, zap.String("error.type", errorType))...)
		case status >= 400:
			log.Warn("request rejected", fields...)
		default:
			log.Info("request completed", fields...)
		}
		return err
	}, nil
}

func normalizedRoute(c *fiber.Ctx) string {
	route := c.Route()
	if route == nil || route.Path == "" || (route.Path == "/" && c.Path() != "/") {
		return "unmatched"
	}
	return routeParameter.ReplaceAllString(route.Path, "{$1}")
}

func safeMethod(method string) string {
	switch method {
	case fiber.MethodGet, fiber.MethodPost, fiber.MethodPut, fiber.MethodDelete,
		fiber.MethodPatch, fiber.MethodHead, fiber.MethodOptions, fiber.MethodConnect, fiber.MethodTrace:
		return method
	default:
		return "_OTHER"
	}
}
