ALTER TABLE clusters
  ADD COLUMN IF NOT EXISTS insecure_skip_tls_verify boolean NOT NULL DEFAULT false;

ALTER TABLE clusters
  DROP CONSTRAINT IF EXISTS clusters_code_check;

ALTER TABLE clusters
  ADD CONSTRAINT clusters_code_check
  CHECK (code ~ '^[a-z][a-z0-9-]{0,62}[a-z0-9]$');
