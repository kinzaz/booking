package main

import (
	"context"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"tickets/internal/telemetry"
	"time"

	"tickets/internal/booking"
)

var version = "dev"

func main() {
	environment := os.Getenv("APP_ENV")
	if environment == "" {
		environment = "local"
	}

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With(
		"service", "tickets-worker",
		"environment", environment,
		"version", version,
	)
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := booking.Open()
	if err != nil {
		slog.Error("worker setup failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	provider, err := telemetry.NewTracerProvider(ctx, environment, version)
	if err != nil {
		slog.Error("worker tracing setup failed", "error", err)
		os.Exit(1)
	}
	otel.SetTracerProvider(provider)

	defer func() {
		flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		if err := provider.Shutdown(flushCtx); err != nil {
			slog.Error("worker tracing shutdown failed", "error", err)
		}
	}()

	tracer := otel.Tracer("tickets/worker")

	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		batch, cancel := context.WithTimeout(ctx, 5*time.Second)
		batchCtx, span := tracer.Start(batch, "worker.process_batch")
		expired, confirmed, err := booking.Process(batchCtx, db)
		traceID := span.SpanContext().TraceID().String()
		span.SetAttributes(
			attribute.Int64("tickets.batch.expired", expired),
			attribute.Int64("tickets.batch.simulated_confirmations", confirmed),
		)
		span.End()
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Error("worker batch failed", "error", err, "trace_id", traceID)
		}
		if expired+confirmed > 0 {
			slog.Info("worker batch processed",
				"expired", expired,
				"simulated_confirmations", confirmed,
				"trace_id", traceID)
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}
