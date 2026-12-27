DROP INDEX IF EXISTS idx_outbox_events_published;

ALTER TABLE outbox_events RESET (
  autovacuum_vacuum_scale_factor,
  autovacuum_vacuum_cost_limit
);

ALTER TABLE app_runtime.cache_entries RESET (
  autovacuum_vacuum_scale_factor,
  autovacuum_vacuum_cost_limit
);
