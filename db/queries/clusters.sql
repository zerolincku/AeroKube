-- name: InsertCluster :one
INSERT INTO clusters (
  code, name, description, environment, region, labels,
  connection_mode, api_server_url, kubeconfig_encrypted, key_version, proxy_url,
  cluster_uid, enabled, status, status_message,
  kubernetes_version, node_count, node_ready_count, namespace_count, pod_count,
  cpu_capacity_milli, cpu_allocatable_milli, cpu_requested_milli,
  memory_capacity_bytes, memory_allocatable_bytes, memory_requested_bytes,
  api_latency_ms, last_synced_at, created_by
) VALUES (
  @code, @name, @description, @environment, @region, @labels,
  @connection_mode, @api_server_url, @kubeconfig_encrypted, @key_version, @proxy_url,
  @cluster_uid, @enabled, @status, @status_message,
  @kubernetes_version, @node_count, @node_ready_count, @namespace_count, @pod_count,
  @cpu_capacity_milli, @cpu_allocatable_milli, @cpu_requested_milli,
  @memory_capacity_bytes, @memory_allocatable_bytes, @memory_requested_bytes,
  @api_latency_ms, @last_synced_at, @created_by
)
RETURNING *;

-- name: GetActiveClusterByID :one
SELECT * FROM clusters
WHERE id = @id AND deleted_at IS NULL;

-- name: GetActiveClusterByCode :one
SELECT * FROM clusters
WHERE code = @code AND deleted_at IS NULL;

-- name: GetActiveClusterByUID :one
SELECT * FROM clusters
WHERE cluster_uid = @cluster_uid AND cluster_uid <> '' AND deleted_at IS NULL;

-- name: ListEnabledClusters :many
SELECT * FROM clusters
WHERE enabled = true AND deleted_at IS NULL
ORDER BY created_at ASC;

-- name: UpdateClusterSnapshot :exec
UPDATE clusters
SET
  status = @status,
  status_message = @status_message,
  cluster_uid = CASE WHEN @cluster_uid::varchar <> '' THEN @cluster_uid ELSE cluster_uid END,
  kubernetes_version = CASE WHEN @kubernetes_version::varchar <> '' THEN @kubernetes_version ELSE kubernetes_version END,
  node_count = @node_count,
  node_ready_count = @node_ready_count,
  namespace_count = @namespace_count,
  pod_count = @pod_count,
  cpu_capacity_milli = @cpu_capacity_milli,
  cpu_allocatable_milli = @cpu_allocatable_milli,
  cpu_requested_milli = @cpu_requested_milli,
  memory_capacity_bytes = @memory_capacity_bytes,
  memory_allocatable_bytes = @memory_allocatable_bytes,
  memory_requested_bytes = @memory_requested_bytes,
  api_latency_ms = @api_latency_ms,
  last_synced_at = @last_synced_at,
  updated_at = now()
WHERE id = @id AND deleted_at IS NULL AND enabled = true;

-- name: SoftDeleteCluster :execrows
UPDATE clusters
SET deleted_at = now(), updated_at = now(), version = version + 1
WHERE id = @id AND version = @version AND deleted_at IS NULL;
