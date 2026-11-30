-- name: CreateOutboxEvent :one
INSERT INTO outbox_events (topic, payload)
VALUES (sqlc.arg('topic'), sqlc.arg('payload')::jsonb)
RETURNING id::text, topic, payload, status, attempts, next_attempt_at, last_error, created_at, updated_at, published_at;


