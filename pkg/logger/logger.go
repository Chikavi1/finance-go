package logger

import (
	"context"
	"os"

	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/agnathor/finances-go/pkg/requestcontext"
)

var log *zap.Logger

func Init(level string) {
	InitWithFormat(level, os.Getenv("LOG_FORMAT"), os.Getenv("APP_ENV"))
}

func InitWithFormat(level, format, environment string) {
	atomicLevel := zap.NewAtomicLevel()
	switch level {
	case "debug":
		atomicLevel.SetLevel(zapcore.DebugLevel)
	case "info":
		atomicLevel.SetLevel(zapcore.InfoLevel)
	case "warn":
		atomicLevel.SetLevel(zapcore.WarnLevel)
	case "error":
		atomicLevel.SetLevel(zapcore.ErrorLevel)
	default:
		atomicLevel.SetLevel(zapcore.InfoLevel)
	}

	encoder := newEncoder(format, environment)

	writer := zapcore.AddSync(os.Stdout)
	core := zapcore.NewCore(encoder, writer, atomicLevel)

	log = zap.New(core, zap.AddCaller(), zap.AddStacktrace(zapcore.ErrorLevel))
}

func newEncoder(format, environment string) zapcore.Encoder {
	encoderConfig := zapcore.EncoderConfig{
		TimeKey:        "timestamp",
		LevelKey:       "level",
		CallerKey:      "caller",
		MessageKey:     "message",
		StacktraceKey:  "stacktrace",
		LineEnding:     zapcore.DefaultLineEnding,
		EncodeLevel:    zapcore.LowercaseColorLevelEncoder,
		EncodeTime:     zapcore.ISO8601TimeEncoder,
		EncodeDuration: zapcore.StringDurationEncoder,
		EncodeCaller:   zapcore.ShortCallerEncoder,
	}

	switch format {
	case "json":
		encoderConfig.EncodeLevel = zapcore.LowercaseLevelEncoder
		return zapcore.NewJSONEncoder(encoderConfig)
	case "console":
		return zapcore.NewConsoleEncoder(encoderConfig)
	}
	if environment == "production" {
		encoderConfig.EncodeLevel = zapcore.LowercaseLevelEncoder
		return zapcore.NewJSONEncoder(encoderConfig)
	}
	return zapcore.NewConsoleEncoder(encoderConfig)
}

func Get() *zap.Logger {
	if log == nil {
		Init("info")
	}
	return log
}

func SetResource(service, version, environment string) {
	log = Get().With(
		zap.String("service.name", service),
		zap.String("service.version", version),
		zap.String("deployment.environment", environment),
	)
}

func ForContext(ctx context.Context) *zap.Logger {
	fields := make([]zap.Field, 0, 4)
	if span := trace.SpanContextFromContext(ctx); span.IsValid() {
		fields = append(fields, zap.String("trace_id", span.TraceID().String()), zap.String("span_id", span.SpanID().String()))
	}
	if id := requestcontext.RequestID(ctx); id != "" {
		fields = append(fields, zap.String("request_id", id))
	}
	if id := requestcontext.UserID(ctx); id != "" {
		fields = append(fields, zap.String("user.id", id))
	}
	return Get().With(fields...)
}

func Sync() {
	if log != nil {
		_ = log.Sync()
	}
}
