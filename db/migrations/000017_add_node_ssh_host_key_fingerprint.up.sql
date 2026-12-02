ALTER TABLE cluster_node_ssh_profiles
    ADD COLUMN IF NOT EXISTS host_key_fingerprint TEXT NOT NULL DEFAULT '';
