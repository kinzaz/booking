// crash_lab is a one-shot exercise: it applies one confirmation, then exits
// before XACK to leave the Redis entry pending for recovery by the real consumer.
package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"tickets/internal/booking"
	"tickets/internal/taskqueue"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(42) // Deliberate crash after the database effect, before XACK.
}

func run() error {
	bookingID := os.Getenv("LAB_BOOKING_ID")
	if bookingID == "" {
		return fmt.Errorf("LAB_BOOKING_ID is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	db, err := booking.Open()
	if err != nil {
		return err
	}
	defer db.Close()
	client, err := taskqueue.Open(ctx, taskqueue.Config{
		Addr: os.Getenv("REDIS_ADDR"), Password: os.Getenv("REDIS_PASSWORD"),
		CAFile: os.Getenv("REDIS_CA_FILE"),
	})
	if err != nil {
		return err
	}
	defer client.Close()
	queue := taskqueue.NewConfirmationQueue(client)
	if err := queue.EnsureGroup(ctx); err != nil {
		return err
	}
	for ctx.Err() == nil {
		task, err := queue.ReadOne(ctx, "week17-crash-lab")
		if err != nil {
			return err
		}
		if task == nil {
			continue
		}
		if task.BookingID != bookingID {
			return fmt.Errorf("received task %s for another booking; left pending", task.ID)
		}
		outcome, err := booking.ConfirmOne(ctx, db, task.BookingID)
		if err != nil {
			return err
		}
		if outcome != booking.ConfirmationApplied {
			return fmt.Errorf("task %s outcome %s, expected applied; left pending", task.ID, outcome)
		}
		fmt.Printf("effect_applied task_id=%s booking_id=%s; exiting before XACK\n", task.ID, task.BookingID)
		return nil
	}
	return ctx.Err()
}
