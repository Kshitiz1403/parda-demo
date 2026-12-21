package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"go.opentelemetry.io/contrib/bridges/otelslog"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlplog/otlploghttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// setupTelemetry sends slog records and spans to the address in
// OTEL_EXPORTER_OTLP_ENDPOINT. This is ordinary OpenTelemetry setup: the
// service knows nothing about Parda.
func setupTelemetry(ctx context.Context, service string) (shutdown func(), err error) {
	res := resource.NewSchemaless(attribute.String("service.name", service))

	logExporter, err := otlploghttp.New(ctx)
	if err != nil {
		return nil, err
	}
	logs := sdklog.NewLoggerProvider(sdklog.WithResource(res),
		sdklog.WithProcessor(sdklog.NewBatchProcessor(logExporter, sdklog.WithExportInterval(time.Second))))
	slog.SetDefault(otelslog.NewLogger(service, otelslog.WithLoggerProvider(logs)))

	spanExporter, err := otlptracehttp.New(ctx)
	if err != nil {
		return nil, err
	}
	spans := sdktrace.NewTracerProvider(sdktrace.WithResource(res),
		sdktrace.WithBatcher(spanExporter, sdktrace.WithBatchTimeout(time.Second)))
	otel.SetTracerProvider(spans)
	otel.SetTextMapPropagator(propagation.TraceContext{})

	return func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = errors.Join(logs.Shutdown(ctx), spans.Shutdown(ctx))
	}, nil
}

// client records a span for every request, with the full URL.
var client = &http.Client{
	Timeout:   5 * time.Second,
	Transport: otelhttp.NewTransport(http.DefaultTransport, otelhttp.WithSpanNameFormatter(spanName)),
}
