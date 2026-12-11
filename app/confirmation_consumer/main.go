package main

import (
	"context"
	"database/sql"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"tickets/internal/booking"
	"tickets/internal/taskqueue"
)

const maxDeliveries = 3
const reclaimIdle = 30 * time.Second

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)).With("service", "tickets-confirmation-consumer"))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	db, err := booking.Open()
	if err != nil {
		slog.Error("consumer setup failed", "error", err)
		os.Exit(1)
	}
	defer db.Close()
	client, err := taskqueue.Open(ctx, taskqueue.Config{
		Addr: os.Getenv("REDIS_ADDR"), Password: os.Getenv("REDIS_PASSWORD"),
		CAFile: os.Getenv("REDIS_CA_FILE"),
	})
	if err != nil {
		slog.Error("consumer Redis setup failed", "error", err)
		os.Exit(1)
	}
	defer client.Close()
	queue := taskqueue.NewConfirmationQueue(client)
	if err := queue.EnsureGroup(ctx); err != nil {
		slog.Error("consumer group setup failed", "error", err)
		os.Exit(1)
	}
	consumer, err := os.Hostname()
	if err != nil {
		slog.Error("consumer name setup failed", "error", err)
		os.Exit(1)
	}
	cursor := "0-0"
	for ctx.Err() == nil {
		task, next, err := queue.ClaimOne(ctx, consumer, cursor, reclaimIdle)
		cursor = next
		if task == nil && err == nil && cursor == "0-0" {
			task, err = queue.ReadOne(ctx, consumer)
		}
		if task != nil {
			handleTask(ctx, db, queue, task, err)
			continue
		}
		if err != nil && ctx.Err() == nil {
			slog.Error("read confirmation task failed", "error", err)
		}
		if err != nil || cursor != "0-0" {
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
		}
	}
}

func handleTask(ctx context.Context, db *sql.DB, queue taskqueue.ConfirmationQueue, task *taskqueue.ConfirmationTask, parseErr error) {
	lookupCtx, lookupCancel := context.WithTimeout(ctx, 5*time.Second)
	attempts, err := queue.DeliveryCount(lookupCtx, task.ID)
	lookupCancel()
	if err != nil {
		slog.Error("read delivery count failed", "task_id", task.ID, "error", err)
		return
	}
	if parseErr != nil {
		moveToDLQ(ctx, queue, task, attempts, "invalid_payload")
		return
	}
	dbCtx, dbCancel := context.WithTimeout(ctx, 5*time.Second)
	outcome, err := booking.ConfirmOne(dbCtx, db, task.BookingID)
	dbCancel()
	if err != nil {
		slog.Error("confirmation failed", "task_id", task.ID, "booking_id", task.BookingID, "attempts", attempts, "error", err)
		if attempts >= maxDeliveries {
			moveToDLQ(ctx, queue, task, attempts, "processing_error")
		}
		return
	}
	if outcome == booking.ConfirmationMissing {
		moveToDLQ(ctx, queue, task, attempts, "missing_booking")
		return
	}
	ackCtx, ackCancel := context.WithTimeout(ctx, 5*time.Second)
	acked, err := queue.Ack(ackCtx, task.ID)
	ackCancel()
	if err != nil {
		slog.Error("confirmation ack failed", "task_id", task.ID, "booking_id", task.BookingID, "outcome", outcome, "error", err)
		return
	}
	if acked != 1 {
		slog.Error("confirmation ack count unexpected", "task_id", task.ID, "acked", acked)
		return
	}
	slog.Info("confirmation processed", "task_id", task.ID, "booking_id", task.BookingID, "outcome", outcome, "attempts", attempts, "acked", acked)
}

func moveToDLQ(ctx context.Context, queue taskqueue.ConfirmationQueue, task *taskqueue.ConfirmationTask, attempts int64, reason string) {
	dlqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := queue.DeadLetter(dlqCtx, task, attempts, reason); err != nil {
		slog.Error("move to DLQ failed", "task_id", task.ID, "reason", reason, "error", err)
		return
	}
	slog.Error("confirmation moved to DLQ", "task_id", task.ID, "booking_id", task.BookingID, "attempts", attempts, "reason", reason)
}
