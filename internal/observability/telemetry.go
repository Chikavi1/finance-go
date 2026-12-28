package observability

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"go.opentelemetry.io/contrib/bridges/otelzap"
	"go.opentelemetry.io/contrib/instrumentation/runtime"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetricgrpc"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracegrpc"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.uber.org/zap"

	"github.com/agnathor/finances-go/internal/config"
	"github.com/agnathor/finances-go/pkg/logger"
)

type Providers struct {
	traces  *sdktrace.TracerProvider
	metrics *metric.MeterProvider
	logs    *sdklog.LoggerProvider
}

func Init(ctx context.Context, cfg config.TelemetryConfig) (*Providers, error) {
	res, err := telemetryResource(cfg)
	if err != nil {
		return nil, err
	}
	logger.SetResource(resourceString(res, "service.name"), resourceString(res, "service.version"), resourceString(res, "deployment.environment"))
	// Keep exporter errors on stdout only to avoid recursively exporting failures.
	errorLogger := logger.Get()
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) {
		errorLogger.Error("telemetry export failed", zap.Error(err))
	}))
	otel.SetTextMapPropagator(propagation.TraceContext{})

	p := &Providers{}
	if cfg.TracingEnabled {
		options := []otlptracegrpc.Option{
			otlptracegrpc.WithEndpoint(cfg.Endpoint),
			otlptracegrpc.WithTimeout(cfg.ExportTimeout),
		}
		if cfg.Insecure {
			options = append(options, otlptracegrpc.WithInsecure())
		}
		exporter, err := otlptracegrpc.New(ctx, options...)
		if err != nil {
			return nil, fmt.Errorf("initialize trace exporter: %w", err)
		}
		p.traces = sdktrace.NewTracerProvider(
			sdktrace.WithResource(res),
			sdktrace.WithSampler(sampler(cfg)),
			sdktrace.WithBatcher(exporter,
				sdktrace.WithBatchTimeout(cfg.BatchDelay),
				sdktrace.WithMaxQueueSize(cfg.BatchQueueSize),
				sdktrace.WithMaxExportBatchSize(cfg.BatchSize),
				sdktrace.WithExportTimeout(cfg.ExportTimeout)),
		)
	}
	if cfg.MetricsEnabled {
		options := []otlpmetricgrpc.Option{
			otlpmetricgrpc.WithEndpoint(cfg.Endpoint),
			otlpmetricgrpc.WithTimeout(cfg.ExportTimeout),
		}
		if cfg.Insecure {
			options = append(options, otlpmetricgrpc.WithInsecure())
		}
		exporter, err := otlpmetricgrpc.New(ctx, options...)
		if err != nil {
			return nil, errors.Join(fmt.Errorf("initialize metric exporter: %w", err), p.Shutdown(ctx))
		}
		p.metrics = metric.NewMeterProvider(
			metric.WithResource(res),
			metric.WithReader(metric.NewPeriodicReader(exporter,
				metric.WithInterval(cfg.MetricInterval),
				metric.WithTimeout(cfg.ExportTimeout))),
		)
		if err := runtime.Start(runtime.WithMeterProvider(p.metrics)); err != nil {
			return nil, errors.Join(fmt.Errorf("initialize runtime metrics: %w", err), p.Shutdown(ctx))
		}
	}
	if cfg.LogsEnabled {
		exporter, err := otlploghttp.New(ctx, otlploghttp.WithEndpointURL(cfg.LogsEndpoint), otlploghttp.WithTimeout(cfg.ExportTimeout))
		if err != nil {
			return nil, errors.Join(fmt.Errorf("initialize log exporter: %w", err), p.Shutdown(ctx))
		}
		p.logs = sdklog.NewLoggerProvider(sdklog.WithResource(res), sdklog.WithProcessor(sdklog.NewBatchProcessor(exporter)))
		logger.AddOTelCore(otelzap.NewCore("finances/log", otelzap.WithLoggerProvider(p.logs)))
	}
	if p.traces != nil {
		otel.SetTracerProvider(p.traces)
	}
	if p.metrics != nil {
		otel.SetMeterProvider(p.metrics)
	}
	return p, nil
}

func (p *Providers) Shutdown(ctx context.Context) error {
	var errs []error
	if p.logs != nil {
		errs = append(errs, p.logs.Shutdown(ctx))
	}
	if p.metrics != nil {
		errs = append(errs, p.metrics.Shutdown(ctx))
	}
	if p.traces != nil {
		errs = append(errs, p.traces.Shutdown(ctx))
	}
	return errors.Join(errs...)
}

func sampler(cfg config.TelemetryConfig) sdktrace.Sampler {
	switch cfg.Sampler {
	case "always_on":
		return sdktrace.AlwaysSample()
	case "always_off":
		return sdktrace.NeverSample()
	case "traceidratio":
		return sdktrace.TraceIDRatioBased(cfg.SamplingRatio)
	case "parentbased_always_on":
		return sdktrace.ParentBased(sdktrace.AlwaysSample())
	case "parentbased_always_off":
		return sdktrace.ParentBased(sdktrace.NeverSample())
	default:
		return sdktrace.ParentBased(sdktrace.TraceIDRatioBased(cfg.SamplingRatio))
	}
}

func telemetryResource(cfg config.TelemetryConfig) (*resource.Resource, error) {
	values := map[string]string{
		"service.name":           cfg.ServiceName,
		"service.namespace":      cfg.ServiceNamespace,
		"service.version":        cfg.ServiceVersion,
		"deployment.environment": cfg.Environment,
	}
	if cfg.ResourceAttributes != "" {
		for _, pair := range strings.Split(cfg.ResourceAttributes, ",") {
			key, value, found := strings.Cut(pair, "=")
			key = strings.TrimSpace(key)
			if !found || key == "" {
				return nil, fmt.Errorf("invalid OTEL_RESOURCE_ATTRIBUTES")
			}
			decoded, err := url.PathUnescape(strings.TrimSpace(value))
			if err != nil {
				return nil, fmt.Errorf("invalid OTEL_RESOURCE_ATTRIBUTES encoding")
			}
			values[key] = decoded
		}
	}
	attrs := make([]attribute.KeyValue, 0, len(values))
	for key, value := range values {
		attrs = append(attrs, attribute.String(key, value))
	}
	base, err := resource.New(context.Background(), resource.WithTelemetrySDK())
	if err != nil {
		return nil, fmt.Errorf("initialize telemetry resource: %w", err)
	}
	return resource.Merge(base, resource.NewSchemaless(attrs...))
}

func resourceString(res *resource.Resource, key string) string {
	value, _ := res.Set().Value(attribute.Key(key))
	return value.AsString()
}
