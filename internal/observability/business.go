package observability

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

func StartOperation(ctx context.Context, name string) (context.Context, trace.Span) {
	ctx, span := otel.Tracer("finances/business").Start(ctx, name)
	if id := UserID(ctx); id != "" {
		span.SetAttributes(attribute.String("user.id", id))
	}
	return ctx, span
}

func RecordFailure(span trace.Span, kind string) {
	span.SetAttributes(attribute.String("error.type", kind))
	span.RecordError(errors.New(kind))
	span.SetStatus(codes.Error, kind)
}
