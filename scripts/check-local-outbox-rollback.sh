#!/usr/bin/env bash
set -euo pipefail

repo_dir=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_dir"

compose=(docker compose -f deploy/compose.yaml)
psql=("${compose[@]}" exec -T postgres psql -X -v ON_ERROR_STOP=1 -U tickets -d tickets)
event_id=week17-rollback-lab
request_key=week17-outbox-rollback-lab
constraint=week17_reject_outbox_insert

api_flag=$("${compose[@]}" exec -T api printenv QUEUE_CONFIRMATIONS | tr -d '\r')
if [[ "$api_flag" != true ]]; then
  echo "Local API must run with QUEUE_CONFIRMATIONS=true" >&2
  exit 1
fi

"${psql[@]}" -q -c "INSERT INTO events
  (id, title, category, venue_name, description, starts_at, capacity, remaining)
  VALUES ('$event_id', 'Outbox rollback lab', 'Learning', 'Local',
          'Controlled transaction rollback', now() + interval '1 day', 10, 10)
  ON CONFLICT (id) DO NOTHING;"

"${psql[@]}" -q -c "ALTER TABLE confirmation_outbox
  DROP CONSTRAINT IF EXISTS $constraint;"
"${psql[@]}" -q -c "ALTER TABLE confirmation_outbox
  ADD CONSTRAINT $constraint CHECK (false) NOT VALID;"
cleanup() {
  "${psql[@]}" -q -c "ALTER TABLE confirmation_outbox
    DROP CONSTRAINT IF EXISTS $constraint;"
}
trap cleanup EXIT

status=$(curl -sS -o /dev/null -w '%{http_code}' \
  -X POST http://127.0.0.1:18080/api/bookings \
  -H 'Content-Type: application/json' \
  -H "Idempotency-Key: $request_key" \
  -d "{\"event_id\":\"$event_id\",\"quantity\":1}")
echo "http_status=$status"
if [[ "$status" != 500 ]]; then
  echo "Expected HTTP 500 from the forced outbox insert error" >&2
  exit 1
fi

result=$("${psql[@]}" -A -t -F '|' -c "SELECT
  (SELECT remaining FROM events WHERE id='$event_id'),
  (SELECT count(*) FROM reservations WHERE request_key='$request_key'),
  (SELECT count(*) FROM confirmation_outbox o
    JOIN reservations r ON r.id=o.booking_id WHERE r.request_key='$request_key');")
echo "remaining|reservations|outbox_rows=$result"
if [[ "$result" != '10|0|0' ]]; then
  echo "Transaction rollback did not match expectations" >&2
  exit 1
fi
