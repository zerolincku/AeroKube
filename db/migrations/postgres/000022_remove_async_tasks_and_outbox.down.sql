CREATE TABLE IF NOT EXISTS outbox_events (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  topic text NOT NULL,
  payload jsonb NOT NULL,
  status text NOT NULL DEFAULT 'pending',
  attempts integer NOT NULL DEFAULT 0,
  next_attempt_at timestamptz NOT NULL DEFAULT now(),
  last_error text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  published_at timestamptz,
  CONSTRAINT chk_outbox_events_status CHECK (status IN ('pending', 'processing', 'published'))
);

CREATE INDEX IF NOT EXISTS idx_outbox_events_pending
  ON outbox_events (next_attempt_at, created_at, id)
  WHERE status = 'pending';

CREATE INDEX IF NOT EXISTS idx_outbox_events_published
  ON outbox_events (published_at)
  WHERE status = 'published';

CREATE TABLE IF NOT EXISTS async_tasks (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  type TEXT NOT NULL,
  status TEXT NOT NULL DEFAULT 'pending',
  cluster_id UUID NULL REFERENCES clusters(id) ON DELETE SET NULL,
  target TEXT NOT NULL DEFAULT '',
  payload JSONB NOT NULL DEFAULT '{}'::jsonb,
  result JSONB NULL,
  error_message TEXT NOT NULL DEFAULT '',
  progress SMALLINT NOT NULL DEFAULT 0,
  created_by UUID NULL,
  created_by_name TEXT NOT NULL DEFAULT '',
  started_at TIMESTAMPTZ NULL,
  finished_at TIMESTAMPTZ NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_async_tasks_created_at
  ON async_tasks (created_at DESC);

CREATE INDEX IF NOT EXISTS idx_async_tasks_status_created_at
  ON async_tasks (status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_async_tasks_cluster_created_at
  ON async_tasks (cluster_id, created_at DESC);
