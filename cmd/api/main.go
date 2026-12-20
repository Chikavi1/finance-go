package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"

	_ "github.com/agnathor/finances-go/docs"
	reminderNotification "github.com/agnathor/finances-go/internal/application/remindernotification"
	"github.com/agnathor/finances-go/internal/config"
	"github.com/agnathor/finances-go/internal/infrastructure/cache"
	"github.com/agnathor/finances-go/internal/infrastructure/database"
	emailInfra "github.com/agnathor/finances-go/internal/infrastructure/email"
	api "github.com/agnathor/finances-go/internal/interfaces/api"
	"github.com/agnathor/finances-go/internal/observability"
	"github.com/agnathor/finances-go/internal/security/encryption"
	"github.com/agnathor/finances-go/pkg/logger"
)

func main() {
	if err := run(); err != nil {
		logger.Get().Error("server stopped with error", zap.Error(err))
		os.Exit(1)
	}
}

func run() (runErr error) {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	logger.InitWithFormat(cfg.App.LogLevel, "json", cfg.App.Env)
	defer logger.Sync()

	log := logger.Get()
	initCtx, cancelInit := context.WithTimeout(context.Background(), 5*time.Second)
	providers, err := observability.Init(initCtx, cfg.Telemetry)
	cancelInit()
	if err != nil {
		return fmt.Errorf("initialize observability: %w", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := providers.Shutdown(ctx); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("shutdown observability: %w", err))
		}
	}()
	log = logger.Get()
	log.Info("starting server", zap.String("env", cfg.App.Env))

	crypt, err := encryption.NewFromString(cfg.EncryptionKey)
	if err != nil {
		return fmt.Errorf("failed to initialize financial data encryption: %w", err)
	}

	db, err := database.NewPostgresPool(cfg.Database)
	if err != nil {
		return fmt.Errorf("failed to connect to database: %w", err)
	}
	defer db.Close()

	if cfg.Database.AutoMigrate {
		if err := database.RunMigrations(db, "migrations"); err != nil {
			return fmt.Errorf("failed to run migrations: %w", err)
		}
		database.EnsureReminderSchema(context.Background(), db, log)
	}
	if cfg.Database.AutoMigrate {
		if err := database.BackfillEncryptedFinancialData(context.Background(), db, crypt); err != nil {
			return fmt.Errorf("failed to encrypt existing financial data: %w", err)
		}
	}

	rdb, err := cache.NewRedisClient(cfg.Redis)
	if err != nil {
		log.Warn("redis not available, continuing without cache", zap.Error(err))
	}
	if rdb != nil {
		defer rdb.Close()
	}

	reminderRepo := database.NewReminderRepository(db)
	emailSender := emailInfra.NewSMTPSender(cfg.Email)
	workerCtx, stopReminderWorker := context.WithCancel(context.Background())
	notificationService := reminderNotification.NewService(reminderRepo, emailSender, cfg.Email.ReportNotificationEmail)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		reminderNotification.StartWorker(workerCtx, notificationService, time.Minute, "America/Mexico_City")
	}()
	defer func() {
		stopReminderWorker()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		select {
		case <-workerDone:
		case <-ctx.Done():
			runErr = errors.Join(runErr, fmt.Errorf("shutdown reminder worker: %w", ctx.Err()))
		}
	}()
	log.Info("reminder notification worker started",
		zap.Bool("smtp_configured", emailSender.IsConfigured()),
		zap.String("smtp_host", cfg.Email.SMTPHost),
		zap.String("smtp_port", cfg.Email.SMTPPort),
		zap.Bool("smtp_user_configured", cfg.Email.SMTPUser != ""),
		zap.Bool("smtp_pass_configured", cfg.Email.SMTPPass != ""),
		zap.Bool("smtp_from_configured", cfg.Email.SMTPFrom != ""),
		zap.Bool("fallback_recipient_configured", cfg.Email.ReportNotificationEmail != ""),
		zap.String("timezone", "America/Mexico_City"),
		zap.Duration("interval", time.Minute),
	)
	if !emailSender.IsConfigured() {
		log.Warn("reminder notification emails will fail until smtp config is complete",
			zap.Bool("smtp_host_configured", cfg.Email.SMTPHost != ""),
			zap.Bool("smtp_port_configured", cfg.Email.SMTPPort != ""),
			zap.Bool("smtp_user_configured", cfg.Email.SMTPUser != ""),
			zap.Bool("smtp_pass_configured", cfg.Email.SMTPPass != ""),
			zap.Bool("smtp_from_configured", cfg.Email.SMTPFrom != ""),
		)
	}

	deps := api.Dependencies{
		DB:  db,
		Cfg: *cfg,
	}

	app, err := api.NewRouter(deps)
	if err != nil {
		return fmt.Errorf("initialize router: %w", err)
	}

	serverErr := make(chan error, 1)
	go func() {
		addr := fmt.Sprintf("%s:%s", cfg.Server.Host, cfg.Server.Port)
		log.Info("server listening", zap.String("address", addr))
		serverErr <- app.Listen(addr)
	}()

	signalCtx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()
	select {
	case err := <-serverErr:
		if err != nil {
			return fmt.Errorf("server failed: %w", err)
		}
		return nil
	case <-signalCtx.Done():
	}

	log.Info("shutting down server...")
	stopReminderWorker()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := app.ShutdownWithContext(ctx); err != nil {
		return fmt.Errorf("server forced to shutdown: %w", err)
	}

	log.Info("server exited")
	return nil
}
