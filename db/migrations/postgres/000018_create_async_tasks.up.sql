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
