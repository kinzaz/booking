package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"tickets/internal/booking"
	"tickets/internal/taskqueue"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "tickets-outbox-publisher")
	slog.SetDefault(logger)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := booking.Open()
	if err != nil {
		slog.Error("publisher setup failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	redisClient, err := taskqueue.Open(ctx, taskqueue.Config{
		Addr: os.Getenv("REDIS_ADDR"), Password: os.Getenv("REDIS_PASSWORD"),
		CAFile: os.Getenv("REDIS_CA_FILE"),
	})
	if err != nil {
		slog.Error("publisher Redis setup failed", "error", err)
		os.Exit(1)
	}
	defer redisClient.Close()
	queue := taskqueue.NewConfirmationQueue(redisClient)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	backfilled := false
	for ctx.Err() == nil {
		batchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		if !backfilled {
			count, err := booking.BackfillMissingOutbox(batchCtx, db)
			if err != nil {
				slog.Error("outbox backfill failed", "error", err)
				cancel()
				select {
				case <-ctx.Done():
				case <-ticker.C:
				}
				continue
			}
			slog.Info("outbox backfill complete", "created", count)
			backfilled = true
		}
		published, err := booking.PublishOne(batchCtx, db, queue)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Error("outbox publish failed", "error", err)
		}
		if published != nil {
			slog.Info("outbox published", "outbox_id", published.OutboxID,
				"booking_id", published.BookingID, "task_id", published.TaskID)
			continue
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
}
