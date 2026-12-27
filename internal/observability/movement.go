package observability

import (
	"context"

	"github.com/agnathor/finances-go/internal/domain"
	"github.com/agnathor/finances-go/pkg/logger"
	"github.com/agnathor/finances-go/pkg/requestcontext"
	"go.uber.org/zap"
)

// LogMovement records only an allowlisted set of non-content fields after a write succeeds.
func LogMovement(ctx context.Context, userID, id string, movementType domain.TransactionType, event, source string) {
	typeName := "unknown"
	switch movementType {
	case domain.TransactionTypeIncome, domain.TransactionTypeExpense, domain.TransactionTypeTransfer, domain.TransactionTypeInformational:
		typeName = string(movementType)
	}

	message := "Movimiento financiero procesado"
	switch event {
	case "transaction.created":
		message = "Movimiento creado"
	case "transaction.updated":
		message = "Movimiento actualizado"
	case "transaction.deleted":
		message = "Movimiento eliminado"
	case "scheduled_movement.created":
		message = "Movimiento programado creado"
	case "scheduled_movement.updated":
		message = "Movimiento programado actualizado"
	case "scheduled_movement.deleted":
		message = "Movimiento programado eliminado"
	}

	// The service's authenticated user ID is authoritative even outside HTTP requests.
	ctx = requestcontext.WithUserID(ctx, userID)
	logger.ForContext(ctx).Info(message,
		zap.String("event.name", event),
		zap.String("event.outcome", "success"),
		zap.String("movement.id", id),
		zap.String("movement.type", typeName),
		zap.String("movement.source", source),
	)
}
