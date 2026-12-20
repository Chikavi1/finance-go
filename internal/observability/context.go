package observability

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/agnathor/finances-go/pkg/requestcontext"
)

func WithUser(ctx context.Context, userID string) context.Context {
	ctx = requestcontext.WithUserID(ctx, userID)
	trace.SpanFromContext(ctx).SetAttributes(attribute.String("user.id", userID))
	return ctx
}

func UserID(ctx context.Context) string {
	return requestcontext.UserID(ctx)
}
