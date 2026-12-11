package taskqueue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	ConfirmationStream = "tickets:confirm:v1"
	ConfirmationGroup  = "tickets-confirmers"
	ConfirmationDLQ    = "tickets:confirm:dlq:v1"
)

type ConfirmationQueue struct {
	Client *redis.Client
	Stream string
	Group  string
	DLQ    string
}

func NewConfirmationQueue(client *redis.Client) ConfirmationQueue {
	return ConfirmationQueue{Client: client, Stream: ConfirmationStream, Group: ConfirmationGroup, DLQ: ConfirmationDLQ}
}

type ConfirmationTask struct {
	ID        string // Redis Stream entry ID; also the task ID
	BookingID string
	CreatedAt time.Time
	Raw       map[string]any
}

// EnsureConfirmationGroup creates the stream and group once. Starting at 0
// allows a newly created group to receive entries published before it existed.
func (q ConfirmationQueue) EnsureGroup(ctx context.Context) error {
	err := q.Client.XGroupCreateMkStream(ctx, q.Stream, q.Group, "0").Err()
	if redis.HasErrorPrefix(err, "BUSYGROUP") {
		return nil
	}
	return err
}

// PublishConfirmation queues one booking ID. The returned Stream ID is the task ID.
func (q ConfirmationQueue) Publish(ctx context.Context, bookingID string, createdAt time.Time) (string, error) {
	if strings.TrimSpace(bookingID) == "" || createdAt.IsZero() {
		return "", errors.New("booking ID and creation time are required")
	}
	return q.Client.XAdd(ctx, &redis.XAddArgs{
		Stream: q.Stream,
		Values: map[string]any{
			"version":    "1",
			"type":       "confirm_booking",
			"booking_id": bookingID,
			"created_at": createdAt.UTC().Format(time.RFC3339Nano),
		},
	}).Result()
}

// ReadOneConfirmation receives one new entry. A nil task means no entry was
// available during the one-second wait. Pending recovery is handled separately.
func (q ConfirmationQueue) ReadOne(ctx context.Context, consumer string) (*ConfirmationTask, error) {
	if strings.TrimSpace(consumer) == "" {
		return nil, errors.New("consumer name is required")
	}
	streams, err := q.Client.XReadGroup(ctx, &redis.XReadGroupArgs{
		Group:    q.Group,
		Consumer: consumer,
		Streams:  []string{q.Stream, ">"},
		Count:    1,
		Block:    time.Second,
	}).Result()
	if errors.Is(err, redis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(streams) == 0 || len(streams[0].Messages) == 0 {
		return nil, nil
	}
	return parseConfirmation(streams[0].Messages[0])
}

func parseConfirmation(message redis.XMessage) (*ConfirmationTask, error) {
	task := &ConfirmationTask{ID: message.ID, Raw: message.Values}
	field := func(name string) (string, error) {
		value, ok := message.Values[name].(string)
		if !ok || value == "" {
			return "", fmt.Errorf("task %s has missing or invalid %s", message.ID, name)
		}
		return value, nil
	}
	version, err := field("version")
	if err != nil {
		return task, err
	}
	taskType, err := field("type")
	if err != nil {
		return task, err
	}
	if version != "1" || taskType != "confirm_booking" {
		return task, fmt.Errorf("task %s has unsupported version or type", message.ID)
	}
	bookingID, err := field("booking_id")
	if err != nil {
		return task, err
	}
	created, err := field("created_at")
	if err != nil {
		return task, err
	}
	createdAt, err := time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return task, fmt.Errorf("task %s has invalid created_at: %w", message.ID, err)
	}
	task.BookingID = bookingID
	task.CreatedAt = createdAt
	return task, nil
}

// ClaimOne takes over one task that has been pending long enough. The caller
// keeps the returned cursor and starts again at 0-0 when a scan completes.
func (q ConfirmationQueue) ClaimOne(ctx context.Context, consumer, start string, minIdle time.Duration) (*ConfirmationTask, string, error) {
	if start == "" {
		start = "0-0"
	}
	messages, next, err := q.Client.XAutoClaim(ctx, &redis.XAutoClaimArgs{
		Stream: q.Stream, Group: q.Group, Consumer: consumer,
		MinIdle: minIdle, Start: start, Count: 1,
	}).Result()
	if err != nil {
		return nil, start, err
	}
	if len(messages) == 0 {
		return nil, next, nil
	}
	task, err := parseConfirmation(messages[0])
	return task, next, err
}

func (q ConfirmationQueue) DeliveryCount(ctx context.Context, taskID string) (int64, error) {
	entries, err := q.Client.XPendingExt(ctx, &redis.XPendingExtArgs{
		Stream: q.Stream, Group: q.Group, Start: taskID, End: taskID, Count: 1,
	}).Result()
	if err != nil {
		return 0, err
	}
	if len(entries) != 1 || entries[0].ID != taskID {
		return 0, fmt.Errorf("task %s is not pending", taskID)
	}
	return entries[0].RetryCount, nil
}

// DeadLetter stores the failed task before acknowledging it in the main group.
// A crash between XADD and XACK can duplicate the DLQ entry, so original_id
// identifies the source task when an operator reviews it.
func (q ConfirmationQueue) DeadLetter(ctx context.Context, task *ConfirmationTask, attempts int64, reason string) error {
	if q.DLQ == "" {
		return errors.New("DLQ stream is required")
	}
	raw, err := json.Marshal(task.Raw)
	if err != nil {
		return fmt.Errorf("encode failed task: %w", err)
	}
	if _, err := q.Client.XAdd(ctx, &redis.XAddArgs{
		Stream: q.DLQ,
		Values: map[string]any{
			"original_id": task.ID, "source_stream": q.Stream,
			"booking_id": task.BookingID, "raw": string(raw),
			"attempts": attempts, "reason": reason,
			"failed_at": time.Now().UTC().Format(time.RFC3339Nano),
		},
	}).Result(); err != nil {
		return fmt.Errorf("write DLQ: %w", err)
	}
	acked, err := q.Ack(ctx, task.ID)
	if err != nil {
		return fmt.Errorf("ack after DLQ: %w", err)
	}
	if acked != 1 {
		return fmt.Errorf("ack after DLQ returned %d for task %s", acked, task.ID)
	}
	return nil
}

// AckConfirmation removes the entry from this group's pending list. It does
// not delete the Stream entry itself; retention needs its own policy.
func (q ConfirmationQueue) Ack(ctx context.Context, taskID string) (int64, error) {
	if taskID == "" {
		return 0, errors.New("task ID is required")
	}
	return q.Client.XAck(ctx, q.Stream, q.Group, taskID).Result()
}
