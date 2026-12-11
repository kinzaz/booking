package booking

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

type ConfirmationPublisher interface {
	Publish(context.Context, string, time.Time) (string, error)
}

type PublishedConfirmation struct {
	OutboxID  int64
	BookingID string
	TaskID    string
}

// BackfillMissingOutbox covers bookings created by an old API replica during
// the staged cutover. It can safely run again after a restart.
func BackfillMissingOutbox(ctx context.Context, db *sql.DB) (int64, error) {
	result, err := db.ExecContext(ctx, `INSERT INTO confirmation_outbox (booking_id)
		SELECT id FROM reservations
		WHERE status='active' AND confirmation_at IS NULL AND expires_at > clock_timestamp()
		ON CONFLICT (booking_id) DO NOTHING`)
	if err != nil {
		return 0, fmt.Errorf("backfill confirmation outbox: %w", err)
	}
	return result.RowsAffected()
}

// PublishOne holds one outbox row lock until Redis accepted the task and the
// published marker was committed. A crash between XADD and COMMIT can publish
// the same booking twice; the consumer must be idempotent.
func PublishOne(ctx context.Context, db *sql.DB, publisher ConfirmationPublisher) (*PublishedConfirmation, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var id int64
	var bookingID string
	var createdAt time.Time
	err = tx.QueryRowContext(ctx, `SELECT id, booking_id::text, created_at
		FROM confirmation_outbox WHERE published_at IS NULL
		ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`).Scan(&id, &bookingID, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("select outbox: %w", err)
	}
	taskID, err := publisher.Publish(ctx, bookingID, createdAt)
	if err != nil {
		return nil, fmt.Errorf("publish outbox %d: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE confirmation_outbox
		SET published_at=clock_timestamp() WHERE id=$1`, id); err != nil {
		return nil, fmt.Errorf("mark outbox %d published: %w", id, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit outbox %d: %w", id, err)
	}
	return &PublishedConfirmation{OutboxID: id, BookingID: bookingID, TaskID: taskID}, nil
}
