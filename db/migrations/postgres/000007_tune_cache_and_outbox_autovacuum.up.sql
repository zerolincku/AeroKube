ALTER TABLE app_runtime.cache_entries SET (
  autovacuum_vacuum_scale_factor = 0.05,
  autovacuum_vacuum_cost_limit = 1000
);

ALTER TABLE outbox_events SET (
  autovacuum_vacuum_scale_factor = 0.05,
  autovacuum_vacuum_cost_limit = 1000
);

CREATE INDEX IF NOT EXISTS idx_outbox_events_published
  ON outbox_events (published_at)
  WHERE status = 'published';
