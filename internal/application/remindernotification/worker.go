package remindernotification

import (
	"context"
	"time"

	"go.uber.org/zap"

	"github.com/agnathor/finances-go/internal/observability"
	"github.com/agnathor/finances-go/pkg/logger"
)

func StartWorker(ctx context.Context, service Service, interval time.Duration, tzName string) {
	log := logger.Get()
	loc, err := time.LoadLocation(tzName)
	if err != nil {
		log.Warn("failed to load reminder timezone, using local time", zap.String("timezone", tzName), zap.Error(err))
		loc = time.Local
	}

	run := func() {
		runCtx, span := observability.StartOperation(ctx, "reminder_notification.send_due")
		defer span.End()
		log := logger.ForContext(runCtx)
		now := time.Now().In(loc)
		log.Info("starting reminder notification worker tick",
			zap.String("timestamp", now.Format(time.RFC3339)),
			zap.String("timezone", loc.String()),
		)
		sent, err := service.SendDue(runCtx, now)
		if err != nil {
			observability.RecordFailure(span, "reminder_notification_failed")
			log.Warn("reminder notification worker tick failed",
				zap.String("timestamp", now.Format(time.RFC3339)),
				zap.String("timezone", loc.String()),
				zap.String("error.type", "reminder_notification_failed"),
			)
			return
		}
		log.Info("finished reminder notification worker tick",
			zap.String("timestamp", now.Format(time.RFC3339)),
			zap.String("timezone", loc.String()),
			zap.Int("sent_count", sent),
		)
	}

	run()

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
