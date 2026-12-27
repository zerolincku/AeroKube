CREATE TABLE rbac_role_cluster_scopes (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  role_id uuid NOT NULL REFERENCES rbac_roles(id) ON DELETE CASCADE,
  cluster_id uuid NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
  namespace varchar(64) NOT NULL DEFAULT '*',
  access_level varchar(16) NOT NULL CHECK (access_level IN ('read', 'write')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (role_id, cluster_id, namespace)
);

CREATE INDEX idx_rbac_role_cluster_scopes_role_id ON rbac_role_cluster_scopes (role_id);
CREATE INDEX idx_rbac_role_cluster_scopes_cluster_id ON rbac_role_cluster_scopes (cluster_id);
