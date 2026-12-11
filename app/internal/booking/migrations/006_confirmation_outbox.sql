CREATE TABLE confirmation_outbox (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    booking_id uuid NOT NULL REFERENCES reservations(id),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    published_at timestamptz,
    UNIQUE (booking_id)
);

CREATE INDEX confirmation_outbox_unpublished ON confirmation_outbox (id)
    WHERE published_at IS NULL;
