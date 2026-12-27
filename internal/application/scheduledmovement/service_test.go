package scheduledmovement

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/agnathor/finances-go/internal/domain"
	"github.com/agnathor/finances-go/pkg/logger"
)

type logMovementRepository struct {
	domain.ScheduledMovementRepository
	movement *domain.ScheduledMovement
}

func (r *logMovementRepository) Create(_ context.Context, movement *domain.ScheduledMovement) error {
	movement.ID = "schedule-id"
	return nil
}
func (r *logMovementRepository) GetByID(context.Context, string) (*domain.ScheduledMovement, error) {
	return r.movement, nil
}
func (r *logMovementRepository) Update(context.Context, *domain.ScheduledMovement) error { return nil }
func (r *logMovementRepository) Delete(context.Context, string) error                    { return nil }
func (r *logMovementRepository) GetDueByUserID(context.Context, string, time.Time) ([]*domain.ScheduledMovement, error) {
	return []*domain.ScheduledMovement{r.movement}, nil
}

type logTransactionRepository struct{ domain.TransactionRepository }

func (logTransactionRepository) Create(_ context.Context, tx *domain.Transaction) error {
	tx.ID = "generated-id"
	return nil
}

func TestScheduledMovementEventsIncludeGeneratedTransactions(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = writer
	logger.InitWithFormat("info", "json", "test")
	t.Cleanup(func() {
		os.Stdout = old
		logger.InitWithFormat("info", "json", "test")
		_ = reader.Close()
		_ = writer.Close()
	})
	today := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	movement := &domain.ScheduledMovement{ID: "schedule-id", UserID: "user-id", Type: domain.TransactionTypeIncome, Amount: 87123.54, Description: "private-description", StartDate: today, NextRunDate: today, Frequency: domain.ScheduledMovementMonthly}
	repo := &logMovementRepository{movement: movement}
	svc := NewService(repo, logTransactionRepository{})
	ctx := context.Background()
	if err := svc.Create(ctx, "user-id", movement); err != nil {
		t.Fatal(err)
	}
	if err := svc.Update(ctx, "user-id", movement); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GenerateDue(ctx, "user-id", today); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, "user-id", movement.ID); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"scheduled_movement.created", "scheduled_movement.updated", "scheduled_movement.deleted", "transaction.created", `"movement.id":"generated-id"`, `"user.id":"user-id"`, `"movement.type":"income"`, `"movement.source":"scheduled"`} {
		if !strings.Contains(string(output), want) {
			t.Errorf("missing %q in logs: %s", want, output)
		}
	}
	if strings.Count(string(output), "\n") != 4 {
		t.Errorf("expected four events: %s", output)
	}
	for _, secret := range []string{"87123.54", "private-description"} {
		if strings.Contains(string(output), secret) {
			t.Errorf("unexpected private data %q", secret)
		}
	}
}
