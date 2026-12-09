import { apiClient, SKIP_ERR } from '@/api/client';
import type { Page } from '@/api/modules/rbac';

export type AsyncTaskStatus = 'pending' | 'running' | 'succeeded' | 'failed';

export interface AsyncTask {
  id: string; task_id: string; type: string; status: AsyncTaskStatus; cluster_id?: string;
  target: string; payload?: unknown; result?: unknown; error_message?: string; progress: number;
  created_by?: string; created_by_name?: string; started_at?: string; finished_at?: string;
  created_at: string; updated_at: string;
}

export interface AsyncTaskQuery {
  page?: number; page_size?: number; status?: string; type?: string; cluster_id?: string; search?: string;
}

export interface AsyncNodeDrainInput {
  cluster_id: string;
  node_name: string;
  ignore_daemonsets?: boolean;
  delete_emptydir_data?: boolean;
  force?: boolean;
  grace_period_seconds?: number;
  timeout_seconds?: number;
}

export interface AsyncApplyYAMLInput {
  cluster_id: string;
  yaml: string;
  default_namespace?: string;
  dry_run?: boolean;
}

export interface AsyncClusterSyncInput {
  cluster_id: string;
}

export const tasksApi = {
  list: (params: AsyncTaskQuery = {}) =>
    apiClient.get<Page<AsyncTask>>('/tasks', { params }),
  get: (taskId: string) => apiClient.get<AsyncTask>(`/tasks/${encodeURIComponent(taskId)}`),
  submitClusterSync: (clusterId: string) =>
    apiClient.post<AsyncTask>('/tasks/cluster-sync', { cluster_id: clusterId } satisfies AsyncClusterSyncInput, SKIP_ERR),
  submitNodeDrain: (input: AsyncNodeDrainInput) =>
    apiClient.post<AsyncTask>('/tasks/node-drain', input, SKIP_ERR),
  submitApplyYAML: (input: AsyncApplyYAMLInput) =>
    apiClient.post<AsyncTask>('/tasks/apply-yaml', input, SKIP_ERR),
};
