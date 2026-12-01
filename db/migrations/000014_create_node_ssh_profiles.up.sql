CREATE TABLE IF NOT EXISTS cluster_node_ssh_profiles (
    cluster_id UUID NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
    node_name TEXT NOT NULL,
    host TEXT NOT NULL DEFAULT '',
    port INTEGER NOT NULL DEFAULT 22,
    username TEXT NOT NULL DEFAULT 'root',
    auth_type TEXT NOT NULL DEFAULT 'password',
    secret_encrypted TEXT NOT NULL DEFAULT '',
    passphrase_encrypted TEXT NOT NULL DEFAULT '',
    updated_by UUID NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (cluster_id, node_name)
);

CREATE INDEX IF NOT EXISTS idx_cluster_node_ssh_profiles_cluster
    ON cluster_node_ssh_profiles (cluster_id);
