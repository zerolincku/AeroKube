-- AeroKube SQLite 初始基线迁移：合并全部 19 张活跃业务表、索引、约束及内置种子数据。
-- 时间戳统一存储为 30 字符定长 UTC RFC3339Nano，确保字典序比较与时间序完全一致。

-- ==================== RBAC & Audit ====================
CREATE TABLE IF NOT EXISTS rbac_users (
  id                   TEXT PRIMARY KEY,
  username             TEXT NOT NULL UNIQUE
    CHECK (length(username) BETWEEN 3 AND 64
      AND substr(username, 1, 1) GLOB '[a-z0-9]'
      AND username NOT GLOB '*[^a-z0-9_.-]*'),
  display_name         TEXT NOT NULL DEFAULT '',
  password_hash        TEXT NOT NULL,
  enabled              INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  must_change_password INTEGER NOT NULL DEFAULT 0 CHECK (must_change_password IN (0, 1)),
  version              INTEGER NOT NULL DEFAULT 1,
  deleted_at           TEXT,
  created_at           TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  updated_at           TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE TABLE IF NOT EXISTS rbac_roles (
  id          TEXT PRIMARY KEY,
  code        TEXT NOT NULL UNIQUE
    CHECK (length(code) BETWEEN 2 AND 64
      AND substr(code, 1, 1) GLOB '[a-z]'
      AND code NOT GLOB '*[^a-z0-9_.:-]*'),
  name        TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  enabled     INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  builtin     INTEGER NOT NULL DEFAULT 0 CHECK (builtin IN (0, 1)),
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE TABLE IF NOT EXISTS rbac_permissions (
  id          TEXT PRIMARY KEY,
  code        TEXT NOT NULL UNIQUE
    CHECK (length(code) BETWEEN 2 AND 64
      AND substr(code, 1, 1) GLOB '[a-z]'
      AND code NOT GLOB '*[^a-z0-9_.:-]*'),
  name        TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  enabled     INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  builtin     INTEGER NOT NULL DEFAULT 0 CHECK (builtin IN (0, 1)),
  version     INTEGER NOT NULL DEFAULT 1,
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  updated_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE TABLE IF NOT EXISTS rbac_user_roles (
  user_id TEXT NOT NULL REFERENCES rbac_users(id) ON DELETE CASCADE,
  role_id TEXT NOT NULL REFERENCES rbac_roles(id) ON DELETE RESTRICT,
  PRIMARY KEY (user_id, role_id)
);
CREATE INDEX IF NOT EXISTS rbac_user_roles_role_id_idx ON rbac_user_roles (role_id);

CREATE TABLE IF NOT EXISTS rbac_role_permissions (
  role_id       TEXT NOT NULL REFERENCES rbac_roles(id) ON DELETE CASCADE,
  permission_id TEXT NOT NULL REFERENCES rbac_permissions(id) ON DELETE RESTRICT,
  PRIMARY KEY (role_id, permission_id)
);
CREATE INDEX IF NOT EXISTS rbac_role_permissions_permission_id_idx ON rbac_role_permissions (permission_id);

CREATE TABLE IF NOT EXISTS rbac_sessions (
  token_hash TEXT PRIMARY KEY,
  id         TEXT NOT NULL UNIQUE,
  user_id    TEXT NOT NULL REFERENCES rbac_users(id) ON DELETE CASCADE,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);
CREATE INDEX IF NOT EXISTS rbac_sessions_user_id_idx ON rbac_sessions (user_id);
CREATE INDEX IF NOT EXISTS rbac_sessions_expires_at_idx ON rbac_sessions (expires_at);
CREATE INDEX IF NOT EXISTS rbac_sessions_user_created_idx ON rbac_sessions (user_id, created_at DESC, id DESC);

CREATE TABLE IF NOT EXISTS rbac_login_attempts (
  username     TEXT PRIMARY KEY,
  failures     INTEGER NOT NULL DEFAULT 0,
  window_start TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);
CREATE INDEX IF NOT EXISTS rbac_login_attempts_window_idx ON rbac_login_attempts (window_start, username);

CREATE TABLE IF NOT EXISTS rbac_audit_logs (
  id               INTEGER PRIMARY KEY AUTOINCREMENT,
  actor_id         TEXT REFERENCES rbac_users(id),
  action           TEXT NOT NULL,
  target_id        TEXT NOT NULL DEFAULT '',
  execution_source TEXT NOT NULL DEFAULT 'human' CHECK (execution_source IN ('human', 'ai', 'mcp')),
  request_id       TEXT NOT NULL DEFAULT '',
  details          TEXT NOT NULL DEFAULT '{}',
  created_at       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);
CREATE INDEX IF NOT EXISTS rbac_audit_logs_created_idx ON rbac_audit_logs (created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS rbac_audit_actor_idx ON rbac_audit_logs (actor_id, id DESC);
CREATE INDEX IF NOT EXISTS rbac_audit_target_idx ON rbac_audit_logs (target_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_rbac_audit_logs_execution_source ON rbac_audit_logs (execution_source, id DESC);

-- ==================== Clusters & Scopes & Node SSH ====================
CREATE TABLE IF NOT EXISTS clusters (
  id                       TEXT PRIMARY KEY,
  code                     TEXT NOT NULL
    CHECK (length(code) BETWEEN 2 AND 64
      AND substr(code, 1, 1) GLOB '[a-z]'
      AND substr(code, length(code), 1) GLOB '[a-z0-9]'
      AND code NOT GLOB '*[^a-z0-9-]*'),
  name                     TEXT NOT NULL,
  description              TEXT NOT NULL DEFAULT '',
  environment              TEXT NOT NULL DEFAULT 'dev'
    CHECK (environment IN ('dev', 'test', 'staging', 'prod')),
  region                   TEXT NOT NULL DEFAULT '',
  labels                   TEXT NOT NULL DEFAULT '{}',

  connection_mode          TEXT NOT NULL DEFAULT 'direct'
    CHECK (connection_mode IN ('direct', 'agent')),
  api_server_url           TEXT NOT NULL,
  kubeconfig_encrypted     BLOB NOT NULL,
  key_version              INTEGER NOT NULL DEFAULT 1,
  proxy_url                TEXT NOT NULL DEFAULT '',
  insecure_skip_tls_verify INTEGER NOT NULL DEFAULT 0 CHECK (insecure_skip_tls_verify IN (0, 1)),

  cluster_uid              TEXT NOT NULL DEFAULT '',

  enabled                  INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  status                   TEXT NOT NULL DEFAULT 'unknown'
    CHECK (status IN ('unknown', 'ready', 'degraded', 'unreachable', 'disabled')),
  status_message           TEXT NOT NULL DEFAULT '',

  kubernetes_version       TEXT NOT NULL DEFAULT '',
  node_count               INTEGER NOT NULL DEFAULT 0,
  node_ready_count         INTEGER NOT NULL DEFAULT 0,
  namespace_count          INTEGER NOT NULL DEFAULT 0,
  pod_count                INTEGER NOT NULL DEFAULT 0,
  cpu_capacity_milli       INTEGER NOT NULL DEFAULT 0,
  cpu_allocatable_milli    INTEGER NOT NULL DEFAULT 0,
  cpu_requested_milli      INTEGER NOT NULL DEFAULT 0,
  memory_capacity_bytes    INTEGER NOT NULL DEFAULT 0,
  memory_allocatable_bytes INTEGER NOT NULL DEFAULT 0,
  memory_requested_bytes   INTEGER NOT NULL DEFAULT 0,
  api_latency_ms           INTEGER NOT NULL DEFAULT 0,
  last_synced_at           TEXT,

  created_by               TEXT REFERENCES rbac_users(id) ON DELETE SET NULL,
  version                  INTEGER NOT NULL DEFAULT 1,
  deleted_at               TEXT,
  created_at               TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  updated_at               TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE UNIQUE INDEX IF NOT EXISTS clusters_code_active_uidx
  ON clusters (code) WHERE deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS clusters_uid_active_uidx
  ON clusters (cluster_uid) WHERE deleted_at IS NULL AND cluster_uid <> '';

CREATE INDEX IF NOT EXISTS clusters_status_env_idx
  ON clusters (status, environment) WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS clusters_created_at_idx
  ON clusters (created_at DESC) WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS cluster_node_ssh_profiles (
  cluster_id           TEXT NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
  node_name            TEXT NOT NULL,
  host                 TEXT NOT NULL DEFAULT '',
  port                 INTEGER NOT NULL DEFAULT 22,
  username             TEXT NOT NULL DEFAULT 'root',
  auth_type            TEXT NOT NULL DEFAULT 'password',
  secret_encrypted     TEXT NOT NULL DEFAULT '',
  passphrase_encrypted TEXT NOT NULL DEFAULT '',
  host_key_fingerprint TEXT NOT NULL DEFAULT '',
  updated_by           TEXT,
  created_at           TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  updated_at           TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  PRIMARY KEY (cluster_id, node_name)
);

CREATE INDEX IF NOT EXISTS idx_cluster_node_ssh_profiles_cluster
  ON cluster_node_ssh_profiles (cluster_id);

CREATE TABLE IF NOT EXISTS rbac_role_cluster_scopes (
  id           TEXT PRIMARY KEY,
  role_id      TEXT NOT NULL REFERENCES rbac_roles(id) ON DELETE CASCADE,
  cluster_id   TEXT NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
  namespace    TEXT NOT NULL DEFAULT '*',
  access_level TEXT NOT NULL CHECK (access_level IN ('read', 'write')),
  created_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  updated_at   TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  UNIQUE (role_id, cluster_id, namespace)
);

CREATE INDEX IF NOT EXISTS idx_rbac_role_cluster_scopes_role_id ON rbac_role_cluster_scopes (role_id);
CREATE INDEX IF NOT EXISTS idx_rbac_role_cluster_scopes_cluster_id ON rbac_role_cluster_scopes (cluster_id);

-- ==================== AI Assistant ====================
CREATE TABLE IF NOT EXISTS ai_model_configs (
  id                TEXT PRIMARY KEY,
  name              TEXT NOT NULL,
  protocol          TEXT NOT NULL DEFAULT 'openai' CHECK (protocol IN ('openai')),
  base_url          TEXT NOT NULL,
  model_name        TEXT NOT NULL,
  api_key_encrypted BLOB NOT NULL,
  temperature       REAL NOT NULL DEFAULT 0.2,
  context_window    INTEGER NOT NULL DEFAULT 131072,
  max_output_tokens INTEGER NOT NULL DEFAULT 0,
  is_default        INTEGER NOT NULL DEFAULT 0 CHECK (is_default IN (0, 1)),
  enabled           INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  updated_by        TEXT,
  created_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  updated_at        TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE UNIQUE INDEX IF NOT EXISTS ai_model_configs_single_default_uidx
  ON ai_model_configs (is_default) WHERE is_default = 1;

CREATE TABLE IF NOT EXISTS ai_policy_configs (
  id                               TEXT PRIMARY KEY DEFAULT 'default',
  default_mode                     TEXT NOT NULL DEFAULT 'approval'
    CHECK (default_mode IN ('read_only', 'approval', 'full')),
  max_allowed_mode                 TEXT NOT NULL DEFAULT 'full'
    CHECK (max_allowed_mode IN ('read_only', 'approval', 'full')),
  prod_max_mode                    TEXT NOT NULL DEFAULT 'approval'
    CHECK (prod_max_mode IN ('read_only', 'approval', 'full')),
  require_approval_for_destructive INTEGER NOT NULL DEFAULT 1 CHECK (require_approval_for_destructive IN (0, 1)),
  max_steps_per_run                INTEGER NOT NULL DEFAULT 0,
  max_writes_per_run               INTEGER NOT NULL DEFAULT 5,
  approval_ttl_seconds             INTEGER NOT NULL DEFAULT 0,
  updated_by                       TEXT,
  updated_at                       TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE TABLE IF NOT EXISTS ai_sessions (
  id                 TEXT PRIMARY KEY,
  user_id            TEXT NOT NULL,
  username           TEXT NOT NULL,
  title              TEXT NOT NULL DEFAULT '',
  execution_mode     TEXT NOT NULL DEFAULT 'approval'
    CHECK (execution_mode IN ('read_only', 'approval', 'full')),
  model_config_id    TEXT REFERENCES ai_model_configs(id) ON DELETE SET NULL,
  context_cluster_id TEXT NOT NULL DEFAULT '',
  context_namespace  TEXT NOT NULL DEFAULT '',
  last_run_status    TEXT NOT NULL DEFAULT 'idle',
  created_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  updated_at         TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  deleted_at         TEXT
);

CREATE INDEX IF NOT EXISTS idx_ai_sessions_user_updated
  ON ai_sessions (user_id, updated_at DESC) WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS ai_messages (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id  TEXT NOT NULL REFERENCES ai_sessions(id) ON DELETE CASCADE,
  run_id      TEXT,
  role        TEXT NOT NULL CHECK (role IN ('user', 'assistant', 'tool')),
  content     TEXT NOT NULL DEFAULT '',
  tool_calls  TEXT,
  tool_result TEXT,
  created_at  TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_ai_messages_session_id ON ai_messages (session_id, id ASC);

CREATE TABLE IF NOT EXISTS ai_runs (
  id             TEXT PRIMARY KEY,
  session_id     TEXT NOT NULL REFERENCES ai_sessions(id) ON DELETE CASCADE,
  user_id        TEXT NOT NULL,
  execution_mode TEXT NOT NULL,
  status         TEXT NOT NULL DEFAULT 'running'
    CHECK (status IN ('running', 'waiting_approval', 'completed', 'failed', 'cancelled')),
  error_message  TEXT NOT NULL DEFAULT '',
  step_count     INTEGER NOT NULL DEFAULT 0,
  write_count    INTEGER NOT NULL DEFAULT 0,
  started_at     TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  finished_at    TEXT
);

CREATE INDEX IF NOT EXISTS idx_ai_runs_session_started ON ai_runs (session_id, started_at DESC);
CREATE INDEX IF NOT EXISTS idx_ai_runs_user_active
  ON ai_runs (user_id, status) WHERE status IN ('running', 'waiting_approval');

CREATE TABLE IF NOT EXISTS ai_run_events (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  run_id     TEXT NOT NULL REFERENCES ai_runs(id) ON DELETE CASCADE,
  seq        INTEGER NOT NULL,
  event_type TEXT NOT NULL,
  payload    TEXT NOT NULL DEFAULT '{}',
  created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  UNIQUE (run_id, seq)
);

CREATE TABLE IF NOT EXISTS ai_approvals (
  id              TEXT PRIMARY KEY,
  session_id      TEXT NOT NULL REFERENCES ai_sessions(id) ON DELETE CASCADE,
  run_id          TEXT NOT NULL REFERENCES ai_runs(id) ON DELETE CASCADE,
  user_id         TEXT NOT NULL,
  tool_call_id    TEXT NOT NULL,
  tool_name       TEXT NOT NULL,
  risk_level      TEXT NOT NULL CHECK (risk_level IN ('write', 'destructive')),
  cluster_id      TEXT NOT NULL DEFAULT '',
  namespace       TEXT NOT NULL DEFAULT '',
  summary         TEXT NOT NULL DEFAULT '',
  args            TEXT NOT NULL DEFAULT '{}',
  args_hash       TEXT NOT NULL,
  dry_run_preview TEXT NOT NULL DEFAULT '',
  status          TEXT NOT NULL DEFAULT 'pending'
    CHECK (status IN ('pending', 'approved', 'rejected', 'expired', 'executed', 'failed')),
  decision_reason TEXT NOT NULL DEFAULT '',
  decided_at      TEXT,
  expires_at      TEXT,
  created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_ai_approvals_user_pending
  ON ai_approvals (user_id, created_at DESC) WHERE status = 'pending';

-- ==================== Extended Resource Catalog ====================
CREATE TABLE IF NOT EXISTS extended_resource_definitions (
  id              TEXT PRIMARY KEY,
  resource_key    TEXT NOT NULL UNIQUE,
  match_type      TEXT NOT NULL DEFAULT 'exact'
    CHECK (match_type IN ('exact', 'prefix')),
  display_name    TEXT NOT NULL,
  display_name_zh TEXT NOT NULL DEFAULT '',
  short_name      TEXT NOT NULL DEFAULT '',
  category        TEXT NOT NULL DEFAULT 'other'
    CHECK (category IN ('accelerator', 'network', 'memory', 'storage', 'other')),
  vendor          TEXT NOT NULL DEFAULT '',
  unit            TEXT NOT NULL DEFAULT '',
  value_format    TEXT NOT NULL DEFAULT 'count'
    CHECK (value_format IN ('count', 'bytes', 'mib', 'percent', 'bandwidth', 'raw')),
  display_mode    TEXT NOT NULL DEFAULT 'slot'
    CHECK (display_mode IN ('slot', 'bar', 'badge')),
  color_tone      TEXT NOT NULL DEFAULT 'violet'
    CHECK (color_tone IN ('violet', 'emerald', 'sky', 'amber', 'rose', 'indigo', 'cyan', 'slate')),
  quota_key       TEXT NOT NULL DEFAULT '',
  node_label_keys TEXT NOT NULL DEFAULT '[]',
  description     TEXT NOT NULL DEFAULT '',
  sort_order      INTEGER NOT NULL DEFAULT 100,
  builtin         INTEGER NOT NULL DEFAULT 0 CHECK (builtin IN (0, 1)),
  enabled         INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  version         INTEGER NOT NULL DEFAULT 1,
  created_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now')),
  updated_at      TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%f000000Z', 'now'))
);

CREATE INDEX IF NOT EXISTS idx_ext_res_defs_category_sort
  ON extended_resource_definitions (category, sort_order ASC, resource_key ASC);

CREATE INDEX IF NOT EXISTS idx_ext_res_defs_enabled
  ON extended_resource_definitions (enabled, sort_order ASC);

-- ==================== Seeds: RBAC ====================
INSERT INTO rbac_roles (id, code, name, builtin) VALUES
  ('00000000-0000-4000-8000-000000000001', 'superadmin', '超级管理员', 1)
ON CONFLICT (code) DO NOTHING;

INSERT INTO rbac_permissions (id, code, name, description, builtin) VALUES
  ('00000000-0000-4000-8100-000000000001', 'rbac.users.read', '查看用户', '', 1),
  ('00000000-0000-4000-8100-000000000002', 'rbac.users.write', '管理用户及用户角色', '', 1),
  ('00000000-0000-4000-8100-000000000003', 'rbac.roles.read', '查看角色', '', 1),
  ('00000000-0000-4000-8100-000000000004', 'rbac.roles.write', '管理角色及角色权限', '', 1),
  ('00000000-0000-4000-8100-000000000005', 'rbac.permissions.read', '查看权限', '', 1),
  ('00000000-0000-4000-8100-000000000006', 'rbac.permissions.write', '管理权限', '', 1),
  ('00000000-0000-4000-8100-000000000007', 'rbac.audit.read', '查看授权审计', '', 1),
  ('00000000-0000-4000-8100-000000000008', 'clusters.read', '查看集群与节点', '允许查看集群列表、集群详情、容量水位及节点信息', 1),
  ('00000000-0000-4000-8100-000000000009', 'clusters.write', '管理集群接入与生命周期', '允许测试连接、导入集群、更新凭证、启停及解除纳管', 1),
  ('00000000-0000-4000-8100-000000000010', 'namespaces.read', '查看集群命名空间', '允许查看集群原生命名空间、资源配额与原生 YAML', 1),
  ('00000000-0000-4000-8100-000000000011', 'namespaces.write', '管理集群命名空间与配额', '允许创建、更新、删除原生命名空间及设置资源配额', 1),
  ('00000000-0000-4000-8100-000000000012', 'workloads.read', '查看工作负载与容器实例', '允许查看 Deployment、StatefulSet、DaemonSet、Pod 列表、容器日志与事件流', 1),
  ('00000000-0000-4000-8100-000000000013', 'workloads.write', '管理工作负载生命周期', '允许对工作负载执行扩缩容与滚动重启操作', 1),
  ('00000000-0000-4000-8100-000000000014', 'resources.read', '查看网络与配置资源', '允许查看 Service、ConfigMap 与脱敏的 Secret 列表及详情', 1),
  ('00000000-0000-4000-8100-000000000015', 'resources.secrets.read', '查看 Secret 明文配置', '允许按需解码查看 Secret 中的敏感配置键值对并记录审计日志', 1),
  ('00000000-0000-4000-8100-000000000016', 'resources.write', '管理网络、配置、存储与 CRD 资源', '允许创建、编辑或删除 Service、Ingress、ConfigMap、PVC、StorageClass 与自定义资源', 1),
  ('00000000-0000-4000-8100-000000000017', 'resources.secrets.write', '管理 Secret 敏感配置', '允许修改或删除 Secret 配置数据与 YAML', 1),
  ('00000000-0000-4000-8100-000000000018', 'pods.exec', '进入容器终端与管理容器文件', '允许打开 Pod Web Terminal 及浏览/上传/下载容器内文件', 1),
  ('00000000-0000-4000-8100-000000000019', 'nodes.ssh', '节点 WebSSH 与宿主机文件管理', '允许建立节点 WebSSH 会话、保存 SSH 凭证及管理宿主机文件', 1),
  ('00000000-0000-4000-8100-000000000020', 'ai.use', '使用 AI 运维助手', '允许使用平台 AI 运维助手进行多集群排障与受控运维操作', 1),
  ('00000000-0000-4000-8100-000000000021', 'ai.config.write', '管理系统 AI 模型与安全策略', '允许在系统配置中管理 OpenAI 兼容模型与 AI 执行策略上限', 1),
  ('00000000-0000-4000-8100-000000000022', 'settings.resources.write', '管理扩展资源配置目录', '允许在系统配置中新增、编辑、启停及重置 Kubernetes 扩展资源（GPU/NPU/RDMA/网络/大页/存储等）展示与配额定义', 1)
ON CONFLICT (code) DO NOTHING;

INSERT INTO rbac_role_permissions (role_id, permission_id)
SELECT r.id, p.id
FROM rbac_roles r
CROSS JOIN rbac_permissions p
WHERE r.code = 'superadmin'
ON CONFLICT DO NOTHING;

-- ==================== Seeds: AI Default Policy ====================
INSERT INTO ai_policy_configs (id) VALUES ('default') ON CONFLICT (id) DO NOTHING;

-- ==================== Seeds: Extended Resource Definitions ====================
INSERT INTO extended_resource_definitions (
  id, resource_key, match_type, display_name, display_name_zh, short_name,
  category, vendor, unit, value_format, display_mode, color_tone,
  quota_key, node_label_keys, description, sort_order, builtin, enabled
) VALUES
  -- ==================== Accelerators (GPU / NPU / vGPU / AI / FPGA) ====================
  ('builtin-nvidia-gpu', 'nvidia.com/gpu', 'exact', 'NVIDIA GPU', 'NVIDIA GPU 显卡', 'NV-GPU',
   'accelerator', 'nvidia', 'Card', 'count', 'slot', 'violet',
   'requests.nvidia.com/gpu', '["nvidia.com/gpu.product", "nvidia.com/gpu.memory", "nvidia.com/gpu.family", "accelerator"]',
   'NVIDIA CUDA GPU exposed by nvidia-device-plugin / GPU Operator', 10, 1, 1),

  ('builtin-nvidia-mig', 'nvidia.com/mig-', 'prefix', 'NVIDIA MIG Slice', 'NVIDIA MIG 切分实例', 'NV-MIG',
   'accelerator', 'nvidia', 'Slice', 'count', 'slot', 'violet',
   '', '["nvidia.com/gpu.product", "nvidia.com/mig.config"]',
   'NVIDIA Multi-Instance GPU (MIG) hardware-isolated slices (e.g. nvidia.com/mig-1g.10gb)', 12, 1, 1),

  ('builtin-nvidia-vgpu', 'nvidia.com/vgpu', 'exact', 'NVIDIA vGPU (HAMi)', 'NVIDIA vGPU 虚拟卡', 'vGPU',
   'accelerator', 'hami', 'vGPU', 'count', 'slot', 'violet',
   'requests.nvidia.com/vgpu', '["nvidia.com/gpu.product"]',
   'Virtualized GPU device exposed by HAMi / vGPU device plugin', 14, 1, 1),

  ('builtin-nvidia-gpumem', 'nvidia.com/gpumem', 'exact', 'NVIDIA vGPU Memory', 'NVIDIA vGPU 显存', 'vGPU-Mem',
   'accelerator', 'hami', 'MiB', 'mib', 'bar', 'violet',
   'requests.nvidia.com/gpumem', '["nvidia.com/gpu.product"]',
   'Fractional GPU memory allocation in MiB (HAMi / vGPU)', 15, 1, 1),

  ('builtin-nvidia-gpucores', 'nvidia.com/gpucores', 'exact', 'NVIDIA vGPU Cores', 'NVIDIA vGPU 算力占比', 'vGPU-Core',
   'accelerator', 'hami', '%', 'percent', 'bar', 'violet',
   'requests.nvidia.com/gpucores', '["nvidia.com/gpu.product"]',
   'Fractional GPU compute core share in percentage (HAMi / vGPU)', 16, 1, 1),

  ('builtin-amd-gpu', 'amd.com/gpu', 'exact', 'AMD GPU', 'AMD GPU 显卡', 'AMD-GPU',
   'accelerator', 'amd', 'Card', 'count', 'slot', 'rose',
   'requests.amd.com/gpu', '["amd.com/gpu.product-name", "beta.amd.com/gpu.product-name", "accelerator"]',
   'AMD ROCm GPU exposed by amd-gpu-device-plugin', 20, 1, 1),

  ('builtin-intel-gpu', 'intel.com/gpu', 'exact', 'Intel GPU', 'Intel GPU 显卡', 'Intel-GPU',
   'accelerator', 'intel', 'Card', 'count', 'slot', 'sky',
   'requests.intel.com/gpu', '["intel.feature.node.kubernetes.io/gpu", "accelerator"]',
   'Intel GPU exposed by Intel GPU Device Plugin', 25, 1, 1),

  ('builtin-intel-i915', 'gpu.intel.com/i915', 'exact', 'Intel i915 GPU', 'Intel i915 核显/独显', 'i915',
   'accelerator', 'intel', 'Card', 'count', 'slot', 'sky',
   'requests.gpu.intel.com/i915', '["intel.feature.node.kubernetes.io/gpu"]',
   'Intel i915 GPU resource exposed by Intel Device Plugins Operator', 26, 1, 1),

  ('builtin-huawei-ascend', 'huawei.com/Ascend', 'prefix', 'Huawei Ascend NPU', '华为昇腾 NPU', 'Ascend',
   'accelerator', 'huawei', 'Card', 'count', 'slot', 'rose',
   '', '["accelerator/huawei-npu", "huawei.com/npu.product", "host-arch"]',
   'Huawei Ascend AI NPU (e.g. huawei.com/Ascend910, huawei.com/Ascend310P)', 30, 1, 1),

  ('builtin-huawei-ascend-lower', 'huawei.com/ascend', 'prefix', 'Huawei Ascend NPU', '华为昇腾 NPU', 'Ascend',
   'accelerator', 'huawei', 'Card', 'count', 'slot', 'rose',
   '', '["accelerator/huawei-npu", "huawei.com/npu.product"]',
   'Huawei Ascend AI NPU lowercase device plugin prefix', 31, 1, 1),

  ('builtin-cambricon-mlu', 'cambricon.com/mlu', 'prefix', 'Cambricon MLU', '寒武纪 MLU 加速卡', 'MLU',
   'accelerator', 'cambricon', 'Card', 'count', 'slot', 'indigo',
   '', '["cambricon.com/mlu.product"]',
   'Cambricon MLU AI accelerator device plugin resource', 35, 1, 1),

  ('builtin-enflame-gcu', 'enflame.com/gcu', 'prefix', 'Enflame GCU', '燧原 GCU 加速卡', 'GCU',
   'accelerator', 'enflame', 'Card', 'count', 'slot', 'indigo',
   '', '["enflame.com/gcu.product"]',
   'Enflame GCU AI accelerator device plugin resource', 36, 1, 1),

  ('builtin-iluvatar-gpu', 'iluvatar.ai/gpu', 'exact', 'Iluvatar Corex GPU', '天数智芯 GPU', 'Iluvatar',
   'accelerator', 'iluvatar', 'Card', 'count', 'slot', 'indigo',
   'requests.iluvatar.ai/gpu', '["iluvatar.ai/gpu.product"]',
   'Iluvatar Corex GPGPU accelerator', 37, 1, 1),

  ('builtin-mthreads-vgpu', 'mthreads.com/', 'prefix', 'Moore Threads GPU', '摩尔线程 GPU', 'MThreads',
   'accelerator', 'mthreads', 'Card', 'count', 'slot', 'indigo',
   '', '["mthreads.com/gpu.product"]',
   'Moore Threads GPU / vGPU accelerator resources', 38, 1, 1),

  ('builtin-hygon-dcu', 'hygon.com/dcu', 'prefix', 'Hygon DCU', '海光 DCU 加速卡', 'DCU',
   'accelerator', 'hygon', 'Card', 'count', 'slot', 'indigo',
   '', '["hygon.com/dcu.product"]',
   'Hygon DCU accelerator resources', 39, 1, 1),

  ('builtin-metax-gpu', 'metax-tech.com/', 'prefix', 'MetaX GPU', '沐曦 GPU', 'MetaX',
   'accelerator', 'metax', 'Card', 'count', 'slot', 'indigo',
   '', '["metax-tech.com/gpu.product"]',
   'MetaX GPU accelerator resources', 40, 1, 1),

  ('builtin-aliyun-gpu-mem', 'aliyun.com/gpu-mem', 'exact', 'Aliyun Shared GPU Mem', '阿里云共享 GPU 显存', 'ACK-VRAM',
   'accelerator', 'aliyun', 'GiB', 'count', 'bar', 'amber',
   'requests.aliyun.com/gpu-mem', '["alibabacloud.com/gpu-card-model", "nvidia.com/gpu.product"]',
   'Aliyun ACK shared GPU memory allocation (GiB)', 45, 1, 1),

  ('builtin-aliyun-gpu-count', 'aliyun.com/gpu-count', 'exact', 'Aliyun Shared GPU Count', '阿里云共享 GPU 卡数', 'ACK-GPU',
   'accelerator', 'aliyun', 'Card', 'count', 'slot', 'amber',
   'requests.aliyun.com/gpu-count', '["alibabacloud.com/gpu-card-model"]',
   'Aliyun ACK shared GPU device count', 46, 1, 1),

  ('builtin-aliyun-gpu-core', 'aliyun.com/gpu-core.percentage', 'exact', 'Aliyun Shared GPU Core', '阿里云共享 GPU 算力', 'ACK-Core',
   'accelerator', 'aliyun', '%', 'percent', 'bar', 'amber',
   'requests.aliyun.com/gpu-core.percentage', '["alibabacloud.com/gpu-card-model"]',
   'Aliyun ACK shared GPU compute core share (%)', 47, 1, 1),

  ('builtin-tencent-vcuda-core', 'tencent.com/vcuda-core', 'exact', 'Tencent qGPU Core', '腾讯云 qGPU 算力', 'qGPU-Core',
   'accelerator', 'tencent', '%', 'percent', 'bar', 'sky',
   'requests.tencent.com/vcuda-core', '["nvidia.com/gpu.product"]',
   'Tencent TKE qGPU / vCUDA compute core quota (100 = 1 full GPU)', 50, 1, 1),

  ('builtin-tencent-vcuda-memory', 'tencent.com/vcuda-memory', 'exact', 'Tencent qGPU Memory', '腾讯云 qGPU 显存', 'qGPU-Mem',
   'accelerator', 'tencent', '256MiB', 'count', 'bar', 'sky',
   'requests.tencent.com/vcuda-memory', '["nvidia.com/gpu.product"]',
   'Tencent TKE qGPU / vCUDA memory slices (unit: 256MiB)', 51, 1, 1),

  ('builtin-google-tpu', 'google.com/tpu', 'exact', 'Google Cloud TPU', 'Google Cloud TPU', 'TPU',
   'accelerator', 'google', 'Chip', 'count', 'slot', 'emerald',
   'requests.google.com/tpu', '["cloud.google.com/gke-tpu-accelerator", "cloud.google.com/gke-tpu-topology"]',
   'Google Cloud TPU accelerator chips', 55, 1, 1),

  ('builtin-aws-neuron', 'aws.amazon.com/neuron', 'prefix', 'AWS Neuron Accelerator', 'AWS Neuron 加速芯片', 'Neuron',
   'accelerator', 'aws', 'Core', 'count', 'slot', 'amber',
   '', '["node.kubernetes.io/instance-type"]',
   'AWS Inferentia / Trainium Neuron cores & devices', 56, 1, 1),

  ('builtin-habana-gaudi', 'habana.ai/gaudi', 'exact', 'Intel Gaudi Accelerator', 'Intel Gaudi 加速卡', 'Gaudi',
   'accelerator', 'intel', 'Card', 'count', 'slot', 'sky',
   'requests.habana.ai/gaudi', '["habana.ai/gaudi.product"]',
   'Intel Habana Gaudi AI accelerator', 57, 1, 1),

  ('builtin-xilinx-fpga', 'xilinx.com/fpga', 'prefix', 'AMD/Xilinx FPGA', 'Xilinx FPGA 加速卡', 'FPGA',
   'accelerator', 'amd', 'Card', 'count', 'slot', 'indigo',
   '', '["xilinx.com/fpga.product"]',
   'Xilinx FPGA device plugin extended resources', 58, 1, 1),

  -- ==================== Network (RDMA / InfiniBand / SR-IOV / ENI / EFA) ====================
  ('builtin-rdma-hca', 'rdma/hca', 'exact', 'RDMA HCA', 'RDMA 高速网卡 (HCA)', 'RDMA',
   'network', 'rdma', 'Port', 'count', 'slot', 'cyan',
   'requests.rdma/hca', '["feature.node.kubernetes.io/network-rdma.capable", "feature.node.kubernetes.io/network-rdma.available"]',
   'RDMA / InfiniBand Host Channel Adapter exposed by k8s-rdma-shared-dev-plugin', 110, 1, 1),

  ('builtin-rdma-shared', 'rdma/rdma_shared_device', 'prefix', 'RDMA Shared Device', 'RDMA 共享通道', 'RDMA-Shr',
   'network', 'rdma', 'Chan', 'count', 'bar', 'cyan',
   '', '["feature.node.kubernetes.io/network-rdma.capable"]',
   'Shared RDMA device channels for distributed AI training', 112, 1, 1),

  ('builtin-rdma-generic', 'rdma/', 'prefix', 'RDMA Network Device', 'RDMA 网络设备', 'RDMA',
   'network', 'rdma', 'Dev', 'count', 'slot', 'cyan',
   '', '["feature.node.kubernetes.io/network-rdma.capable"]',
   'Generic RDMA device plugin resource prefix', 119, 1, 1),

  ('builtin-mellanox-net', 'mellanox.com/', 'prefix', 'NVIDIA Mellanox NIC', 'Mellanox 高速网卡', 'Mellanox',
   'network', 'mellanox', 'Port', 'count', 'slot', 'cyan',
   '', '["feature.node.kubernetes.io/network-sriov.capable"]',
   'Mellanox InfiniBand / RoCE / SR-IOV NIC resources', 120, 1, 1),

  ('builtin-nvidia-roce', 'nvidia.com/roce', 'prefix', 'NVIDIA RoCE NIC', 'NVIDIA RoCE 网卡', 'RoCE',
   'network', 'nvidia', 'Port', 'count', 'slot', 'cyan',
   '', '["feature.node.kubernetes.io/network-rdma.capable"]',
   'NVIDIA RoCEv2 RDMA network interface resources', 122, 1, 1),

  ('builtin-intel-sriov', 'intel.com/sriov', 'prefix', 'Intel SR-IOV VF', 'Intel SR-IOV 虚拟网卡', 'SR-IOV',
   'network', 'intel', 'VF', 'count', 'slot', 'cyan',
   '', '["feature.node.kubernetes.io/network-sriov.capable"]',
   'Intel SR-IOV network Virtual Functions', 125, 1, 1),

  ('builtin-openshift-sriov', 'openshift.io/sriov', 'prefix', 'SR-IOV Network VF', 'SR-IOV 虚拟网卡', 'SR-IOV',
   'network', 'openshift', 'VF', 'count', 'slot', 'cyan',
   '', '["feature.node.kubernetes.io/network-sriov.capable"]',
   'SR-IOV Network Operator Virtual Functions', 126, 1, 1),

  ('builtin-aliyun-eni-ip', 'aliyun/eni-ip', 'exact', 'Aliyun ENI IP', '阿里云 Terway ENI IP', 'ENI-IP',
   'network', 'aliyun', 'IP', 'count', 'bar', 'sky',
   'requests.aliyun/eni-ip', '["topology.kubernetes.io/zone"]',
   'Aliyun Terway shared ENI Pod IP pool capacity', 130, 1, 1),

  ('builtin-aliyun-erdma', 'aliyun/erdma', 'exact', 'Aliyun eRDMA', '阿里云 eRDMA 网卡', 'eRDMA',
   'network', 'aliyun', 'Dev', 'count', 'slot', 'cyan',
   'requests.aliyun/erdma', '["alibabacloud.com/erdma"]',
   'Aliyun Elastic RDMA (eRDMA) device resource', 131, 1, 1),

  ('builtin-aws-pod-eni', 'vpc.amazonaws.com/pod-eni', 'exact', 'AWS VPC Pod ENI', 'AWS 弹性网卡 (Pod ENI)', 'Pod-ENI',
   'network', 'aws', 'ENI', 'count', 'bar', 'sky',
   'requests.vpc.amazonaws.com/pod-eni', '["vpc.amazonaws.com/has-trunk-attached"]',
   'AWS VPC CNI branch ENI for security-groups-for-pods', 135, 1, 1),

  ('builtin-aws-efa', 'vpc.amazonaws.com/efa', 'exact', 'AWS EFA Adapter', 'AWS EFA 高性能网卡', 'EFA',
   'network', 'aws', 'Dev', 'count', 'slot', 'cyan',
   'requests.vpc.amazonaws.com/efa', '["node.kubernetes.io/instance-type"]',
   'AWS Elastic Fabric Adapter for HPC / ML networking', 136, 1, 1),

  ('builtin-tencent-eni-ip', 'tke.cloud.tencent.com/eni-ip', 'exact', 'Tencent TKE ENI IP', '腾讯云 TKE 弹性网卡 IP', 'ENI-IP',
   'network', 'tencent', 'IP', 'count', 'bar', 'sky',
   'requests.tke.cloud.tencent.com/eni-ip', '["topology.kubernetes.io/zone"]',
   'Tencent TKE VPC-CNI shared ENI IP allocation', 140, 1, 1),

  ('builtin-tencent-direct-eni', 'tke.cloud.tencent.com/direct-eni', 'exact', 'Tencent Direct ENI', '腾讯云独占弹性网卡', 'Direct-ENI',
   'network', 'tencent', 'ENI', 'count', 'slot', 'sky',
   'requests.tke.cloud.tencent.com/direct-eni', '["topology.kubernetes.io/zone"]',
   'Tencent TKE dedicated ENI network interface', 141, 1, 1),

  ('builtin-multus-cni', 'k8s.v1.cni.cncf.io/', 'prefix', 'Multus Network Device', 'Multus 附加网卡设备', 'Multus',
   'network', 'kubernetes', 'Dev', 'count', 'slot', 'cyan',
   '', '[]',
   'Multus CNI NetworkAttachmentDefinition associated device resources', 145, 1, 1),

  -- ==================== Memory (Hugepages) ====================
  ('builtin-hugepages-2mi', 'hugepages-2Mi', 'exact', 'Hugepages 2Mi', '大页内存 (2Mi)', 'HP-2Mi',
   'memory', 'kubernetes', 'Bytes', 'bytes', 'bar', 'emerald',
   'requests.hugepages-2Mi', '[]',
   'Linux 2MiB transparent/explicit Hugepages memory pool', 210, 1, 1),

  ('builtin-hugepages-1gi', 'hugepages-1Gi', 'exact', 'Hugepages 1Gi', '大页内存 (1Gi)', 'HP-1Gi',
   'memory', 'kubernetes', 'Bytes', 'bytes', 'bar', 'emerald',
   'requests.hugepages-1Gi', '[]',
   'Linux 1GiB Hugepages memory pool for databases & DPDK', 211, 1, 1),

  ('builtin-hugepages-generic', 'hugepages-', 'prefix', 'Hugepages', '大页内存', 'Hugepages',
   'memory', 'kubernetes', 'Bytes', 'bytes', 'bar', 'emerald',
   '', '[]',
   'Generic Linux Hugepages memory pool', 219, 1, 1),

  -- ==================== Storage (Ephemeral / Local / Attachable) ====================
  ('builtin-ephemeral-storage', 'ephemeral-storage', 'exact', 'Ephemeral Storage', '节点临时存储', 'Eph-Disk',
   'storage', 'kubernetes', 'Bytes', 'bytes', 'bar', 'amber',
   'requests.ephemeral-storage', '[]',
   'Node local ephemeral storage for container writable layers, logs and emptyDir', 310, 1, 1),

  ('builtin-attachable-volumes', 'attachable-volumes-', 'prefix', 'Attachable Volumes', '可挂载云盘槽位', 'Attach-Vol',
   'storage', 'kubernetes', 'Vol', 'count', 'bar', 'amber',
   '', '[]',
   'Node CSI / cloud provider attachable block volume slot limit', 315, 1, 1),

  ('builtin-topolvm', 'topolvm.io/', 'prefix', 'TopoLVM Local Storage', 'TopoLVM 本地存储池', 'TopoLVM',
   'storage', 'topolvm', 'Bytes', 'bytes', 'bar', 'amber',
   '', '[]',
   'TopoLVM capacity-aware local LVM storage', 320, 1, 1),

  ('builtin-openebs', 'openebs.io/', 'prefix', 'OpenEBS Storage', 'OpenEBS 本地存储', 'OpenEBS',
   'storage', 'openebs', 'Bytes', 'bytes', 'bar', 'amber',
   '', '[]',
   'OpenEBS local storage extended resource', 321, 1, 1),

  -- ==================== Other (Kernel / Virtualization Devices) ====================
  ('builtin-squat-device', 'squat.ai/', 'prefix', 'Generic Host Device', '通用宿主机设备', 'Device',
   'other', 'kubernetes', 'Dev', 'count', 'slot', 'slate',
   '', '[]',
   'Generic device plugin exposed host devices (e.g. /dev/fuse, /dev/tun)', 410, 1, 1),

  ('builtin-kubevirt-device', 'devices.kubevirt.io/', 'prefix', 'KubeVirt Device', 'KubeVirt 虚拟化设备', 'KubeVirt',
   'other', 'kubevirt', 'Dev', 'count', 'slot', 'slate',
   '', '[]',
   'KubeVirt KVM / TUN / vhost-net / PCI passthrough devices', 415, 1, 1)
ON CONFLICT (resource_key) DO NOTHING;
