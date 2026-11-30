CREATE TABLE clusters (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  code varchar(64) NOT NULL CHECK (code ~ '^[a-z][a-z0-9-]{1,62}[a-z0-9]$'),
  name varchar(128) NOT NULL,
  description varchar(1024) NOT NULL DEFAULT '',
  environment varchar(32) NOT NULL DEFAULT 'dev'
    CHECK (environment IN ('dev', 'test', 'staging', 'prod')),
  region varchar(64) NOT NULL DEFAULT '',
  labels jsonb NOT NULL DEFAULT '{}'::jsonb,

  connection_mode varchar(32) NOT NULL DEFAULT 'direct'
    CHECK (connection_mode IN ('direct', 'agent')),
  api_server_url text NOT NULL,
  kubeconfig_encrypted bytea NOT NULL,
  key_version smallint NOT NULL DEFAULT 1,
  proxy_url text NOT NULL DEFAULT '',

  cluster_uid varchar(128) NOT NULL DEFAULT '',

  enabled boolean NOT NULL DEFAULT true,
  status varchar(32) NOT NULL DEFAULT 'unknown'
    CHECK (status IN ('unknown', 'ready', 'degraded', 'unreachable', 'disabled')),
  status_message text NOT NULL DEFAULT '',

  kubernetes_version varchar(64) NOT NULL DEFAULT '',
  node_count integer NOT NULL DEFAULT 0,
  node_ready_count integer NOT NULL DEFAULT 0,
  namespace_count integer NOT NULL DEFAULT 0,
  pod_count integer NOT NULL DEFAULT 0,
  cpu_capacity_milli bigint NOT NULL DEFAULT 0,
  cpu_allocatable_milli bigint NOT NULL DEFAULT 0,
  cpu_requested_milli bigint NOT NULL DEFAULT 0,
  memory_capacity_bytes bigint NOT NULL DEFAULT 0,
  memory_allocatable_bytes bigint NOT NULL DEFAULT 0,
  memory_requested_bytes bigint NOT NULL DEFAULT 0,
  api_latency_ms integer NOT NULL DEFAULT 0,
  last_synced_at timestamptz,

  created_by uuid REFERENCES rbac_users(id) ON DELETE SET NULL,
  version bigint NOT NULL DEFAULT 1,
  deleted_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX clusters_code_active_uidx
  ON clusters (code) WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX clusters_uid_active_uidx
  ON clusters (cluster_uid) WHERE deleted_at IS NULL AND cluster_uid <> '';

CREATE INDEX clusters_status_env_idx
  ON clusters (status, environment) WHERE deleted_at IS NULL;

CREATE INDEX clusters_created_at_idx
  ON clusters (created_at DESC) WHERE deleted_at IS NULL;

INSERT INTO rbac_permissions (code, name, description, builtin) VALUES
  ('clusters.read', '查看集群与节点', '允许查看集群列表、集群详情、容量水位及节点信息', true),
  ('clusters.write', '管理集群接入与生命周期', '允许测试连接、导入集群、更新凭证、启停及解除纳管', true),
  ('namespaces.read', '查看集群命名空间', '允许查看集群原生命名空间、资源配额与原生 YAML', true),
  ('namespaces.write', '管理集群命名空间与配额', '允许创建、更新、删除原生命名空间及设置资源配额', true)
ON CONFLICT (code) DO NOTHING;

INSERT INTO rbac_role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM rbac_roles r
CROSS JOIN rbac_permissions p
WHERE r.code = 'superadmin'
  AND p.code IN ('clusters.read', 'clusters.write', 'namespaces.read', 'namespaces.write')
ON CONFLICT DO NOTHING;
