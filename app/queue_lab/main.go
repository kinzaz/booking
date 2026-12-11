package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"tickets/internal/taskqueue"
)

type input struct {
	Addr     string `json:"addr"`
	Password string `json:"password"`
	CAFile   string `json:"ca_file"`
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	var in input
	if err := json.NewDecoder(os.Stdin).Decode(&in); err != nil {
		return fmt.Errorf("read configuration: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, err := taskqueue.Open(ctx, taskqueue.Config{Addr: in.Addr, Password: in.Password, CAFile: in.CAFile})
	if err != nil {
		return err
	}
	defer client.Close()
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	stream := "tickets:week17:go-lab:" + hex.EncodeToString(random[:])
	dlq := stream + ":dlq"
	q := taskqueue.ConfirmationQueue{Client: client, Stream: stream, Group: "week17-go-lab", DLQ: dlq}
	defer func() {
		if err := client.Del(context.Background(), stream, dlq).Err(); err != nil {
			fmt.Fprintln(os.Stderr, "cleanup failed:", err)
		}
	}()
	if err := q.EnsureGroup(ctx); err != nil {
		return fmt.Errorf("create group: %w", err)
	}
	created := time.Now().UTC()
	id, err := q.Publish(ctx, "demo-booking-do-not-process", created)
	if err != nil {
		return fmt.Errorf("publish: %w", err)
	}
	fmt.Println("XADD task_id=" + id)
	task, err := q.ReadOne(ctx, "go-lab-worker")
	if err != nil {
		return fmt.Errorf("read: %w", err)
	}
	if task == nil || task.ID != id || task.BookingID != "demo-booking-do-not-process" || !task.CreatedAt.Equal(created) {
		return fmt.Errorf("unexpected delivered task: %+v", task)
	}
	fmt.Println("XREADGROUP delivered=" + task.ID)
	pending, err := client.XPending(ctx, stream, q.Group).Result()
	if err != nil {
		return err
	}
	fmt.Printf("pending_before_ack=%d\n", pending.Count)
	acked, err := q.Ack(ctx, id)
	if err != nil {
		return err
	}
	fmt.Printf("XACK count=%d\n", acked)
	pending, err = client.XPending(ctx, stream, q.Group).Result()
	if err != nil {
		return err
	}
	fmt.Printf("pending_after_ack=%d\n", pending.Count)
	if acked != 1 || pending.Count != 0 {
		return fmt.Errorf("ack did not clear pending")
	}
	secondID, err := q.Publish(ctx, "demo-booking-for-recovery", time.Now().UTC())
	if err != nil {
		return err
	}
	second, err := q.ReadOne(ctx, "first-worker")
	if err != nil || second == nil || second.ID != secondID {
		return fmt.Errorf("second delivery failed: task=%+v err=%v", second, err)
	}
	reclaimed, _, err := q.ClaimOne(ctx, "replacement-worker", "0-0", 0)
	if err != nil || reclaimed == nil || reclaimed.ID != secondID {
		return fmt.Errorf("reclaim failed: task=%+v err=%v", reclaimed, err)
	}
	attempts, err := q.DeliveryCount(ctx, secondID)
	if err != nil || attempts != 2 {
		return fmt.Errorf("expected two deliveries, got %d: %v", attempts, err)
	}
	fmt.Printf("XAUTOCLAIM task_id=%s deliveries=%d\n", reclaimed.ID, attempts)
	if err := q.DeadLetter(ctx, reclaimed, attempts, "lab_failure"); err != nil {
		return err
	}
	pending, err = client.XPending(ctx, stream, q.Group).Result()
	if err != nil || pending.Count != 0 {
		return fmt.Errorf("pending after DLQ=%+v: %v", pending, err)
	}
	dead, err := client.XRange(ctx, dlq, "-", "+").Result()
	if err != nil || len(dead) != 1 || dead[0].Values["original_id"] != secondID {
		return fmt.Errorf("DLQ entry invalid: %+v: %v", dead, err)
	}
	fmt.Printf("DLQ entries=%d pending_after_dlq=%d\n", len(dead), pending.Count)
	return nil
}
