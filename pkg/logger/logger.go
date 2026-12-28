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
var otelContextEnabled bool

const otelContextKey = "otel.context"

// stdoutCore keeps the context passed to the OTLP bridge out of JSON logs.
type stdoutCore struct{ zapcore.Core }

func withoutContext(fields []zapcore.Field) []zapcore.Field {
	filtered := make([]zapcore.Field, 0, len(fields))
	for _, field := range fields {
		if field.Key != otelContextKey {
			filtered = append(filtered, field)
		}
	}
	return filtered
}

func (c stdoutCore) With(fields []zapcore.Field) zapcore.Core {
	return stdoutCore{c.Core.With(withoutContext(fields))}
}

func (c stdoutCore) Check(entry zapcore.Entry, checked *zapcore.CheckedEntry) *zapcore.CheckedEntry {
	if c.Enabled(entry.Level) {
		return checked.AddCore(entry, c)
	}
	return checked
}

func (c stdoutCore) Write(entry zapcore.Entry, fields []zapcore.Field) error {
	return c.Core.Write(entry, withoutContext(fields))
}

// AddOTelCore preserves stdout while adding an independent OTLP destination.
// This must be called during startup before any goroutines use the logger.
func AddOTelCore(otelCore zapcore.Core) {
	base := Get()
	filtered, err := zapcore.NewIncreaseLevelCore(otelCore, zap.LevelEnablerFunc(base.Core().Enabled))
	if err != nil {
		panic(err) // The new core accepts every Zap level; the filter can only increase it.
	}
	log = base.WithOptions(zap.WrapCore(func(core zapcore.Core) zapcore.Core {
		return zapcore.NewTee(stdoutCore{core}, filtered)
	}))
	otelContextEnabled = true
}

func Init(level string) {
	InitWithFormat(level, os.Getenv("LOG_FORMAT"), os.Getenv("APP_ENV"))
}

func InitWithFormat(level, format, environment string) {
	otelContextEnabled = false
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
	fields := make([]zap.Field, 0, 5)
	if otelContextEnabled {
		fields = append(fields, zap.Any(otelContextKey, ctx))
	}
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
