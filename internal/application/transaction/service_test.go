package transaction

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/agnathor/finances-go/internal/domain"
	"github.com/agnathor/finances-go/pkg/logger"
	"github.com/agnathor/finances-go/pkg/requestcontext"
)

type logTestRepository struct {
	domain.TransactionRepository
	existing *domain.Transaction
	err      error
}

func (r *logTestRepository) Create(_ context.Context, tx *domain.Transaction) error {
	tx.ID = "movement-id"
	return r.err
}
func (r *logTestRepository) GetByID(context.Context, string) (*domain.Transaction, error) {
	return r.existing, r.err
}
func (r *logTestRepository) Update(context.Context, *domain.Transaction) error { return r.err }
func (r *logTestRepository) Delete(context.Context, string) error              { return r.err }

func captureLogs(t *testing.T, run func()) string {
	t.Helper()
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
	run()
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return string(output)
}

func TestMovementLogsSuccessfulWritesWithoutPrivateContent(t *testing.T) {
	notes := "private-notes"
	repo := &logTestRepository{existing: &domain.Transaction{ID: "movement-id", UserID: "user-id", Type: domain.TransactionTypeExpense}}
	svc := NewService(repo)
	tx := &domain.Transaction{ID: "movement-id", Type: domain.TransactionTypeExpense, Amount: 87123.54, Description: "private-description", Notes: &notes}
	ctx := requestcontext.WithUserID(context.Background(), "different-user")
	output := captureLogs(t, func() {
		if err := svc.Create(ctx, "user-id", tx); err != nil {
			t.Fatal(err)
		}
		if err := svc.Update(ctx, "user-id", tx); err != nil {
			t.Fatal(err)
		}
		if err := svc.Delete(ctx, "user-id", tx.ID); err != nil {
			t.Fatal(err)
		}
	})
	for _, want := range []string{"transaction.created", "transaction.updated", "transaction.deleted", `"user.id":"user-id"`, `"movement.id":"movement-id"`, `"movement.type":"expense"`, `"movement.source":"manual"`} {
		if !strings.Contains(output, want) {
			t.Errorf("missing %q in logs: %s", want, output)
		}
	}
	if strings.Count(output, "\n") != 3 {
		t.Errorf("expected three events: %s", output)
	}
	for _, secret := range []string{"87123.54", "private-description", "private-notes", "different-user"} {
		if strings.Contains(output, secret) {
			t.Errorf("unexpected private data %q", secret)
		}
	}
}

func TestMovementLogsDoNotEchoUnknownTypes(t *testing.T) {
	svc := NewService(&logTestRepository{})
	output := captureLogs(t, func() {
		tx := &domain.Transaction{Type: "private-user-input", Amount: 1}
		if err := svc.Create(context.Background(), "user-id", tx); err != nil {
			t.Fatal(err)
		}
	})
	if strings.Contains(output, "private-user-input") || !strings.Contains(output, `"movement.type":"unknown"`) {
		t.Fatalf("unknown type was not sanitized: %s", output)
	}
}

func TestMovementLogsDoNotClaimFailedOrUnauthorizedWrites(t *testing.T) {
	repo := &logTestRepository{existing: &domain.Transaction{ID: "movement-id", UserID: "owner", Type: domain.TransactionTypeExpense}}
	svc := NewService(repo)
	output := captureLogs(t, func() {
		if err := svc.Delete(context.Background(), "other", "movement-id"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("unexpected error: %v", err)
		}
		repo.err = errors.New("private repository error")
		if err := svc.Create(context.Background(), "owner", &domain.Transaction{Type: domain.TransactionTypeExpense, Amount: 1}); err == nil {
			t.Fatal("expected create failure")
		}
	})
	if output != "" {
		t.Fatalf("unexpected success event or private error: %s", output)
	}
}
