package remindernotification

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

type testReminderRepository struct {
	domain.ReminderRepository
	reminder *domain.Reminder
}

func (r testReminderRepository) GetDueForNotification(context.Context, time.Time) ([]*domain.Reminder, error) {
	if r.reminder == nil {
		return nil, nil
	}
	return []*domain.Reminder{r.reminder}, nil
}

func (testReminderRepository) MarkNotificationSent(context.Context, string, time.Time) error {
	return nil
}

type testSender struct{ message domain.EmailMessage }

func (s *testSender) Send(_ context.Context, message domain.EmailMessage) error {
	s.message = message
	return nil
}

func TestIdleWorkerDoesNotEmitInfoLogs(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStdout := os.Stdout
	os.Stdout = writer
	logger.InitWithFormat("info", "json", "test")
	t.Cleanup(func() {
		os.Stdout = oldStdout
		logger.InitWithFormat("info", "json", "test")
		_ = reader.Close()
		_ = writer.Close()
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	StartWorker(ctx, NewService(testReminderRepository{}, &testSender{}, ""), time.Minute, "UTC")
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if len(output) != 0 {
		t.Fatalf("idle worker emitted logs: %s", output)
	}
}

func TestReminderLogsExcludeRecipientAndContent(t *testing.T) {
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	oldStdout := os.Stdout
	os.Stdout = writer
	logger.InitWithFormat("info", "json", "test")
	t.Cleanup(func() {
		os.Stdout = oldStdout
		logger.InitWithFormat("info", "json", "test")
		_ = reader.Close()
		_ = writer.Close()
	})
	today := time.Now()
	sender := &testSender{}
	service := NewService(testReminderRepository{reminder: &domain.Reminder{
		ID: "reminder-id", UserID: "user-id", UserEmail: "private@example.test",
		Title: "private-title", DueDate: today, ReminderTime: "12:00",
	}}, sender, "")
	sent, err := service.SendDue(context.Background(), today)
	if err != nil || sent != 1 {
		t.Fatalf("sending reminder failed: %v", err)
	}
	if sender.message.To != "private@example.test" || !strings.Contains(sender.message.Subject, "private-title") {
		t.Fatal("email content was not preserved")
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	output, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(output), "\n") != 1 || !strings.Contains(string(output), `"event.name":"reminder_notification.sent"`) || !strings.Contains(string(output), `"user.id":"user-id"`) {
		t.Fatalf("expected one identifiable notification event: %s", output)
	}
	for _, private := range []string{"private@example.test", "private-title"} {
		if strings.Contains(string(output), private) {
			t.Fatal("private reminder data appeared in logs")
		}
	}
}
