ALTER TABLE clusters
  DROP CONSTRAINT IF EXISTS clusters_code_check;

ALTER TABLE clusters
  ADD CONSTRAINT clusters_code_check
  CHECK (code ~ '^[a-z][a-z0-9-]{1,62}[a-z0-9]$');

ALTER TABLE clusters
  DROP COLUMN IF EXISTS insecure_skip_tls_verify;
