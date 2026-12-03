import { apiClient } from '@/api/client';
import { getAccessToken, handleUnauthorizedSession } from '@/auth/session';
import { ENV } from '@/config/env';

export type AIExecutionMode = 'read_only' | 'approval' | 'full';
export type AIRiskLevel = 'read' | 'write' | 'destructive';
export type AIRunStatus = 'running' | 'waiting_approval' | 'completed' | 'failed' | 'cancelled';
export type AIApprovalStatus = 'pending' | 'approved' | 'rejected' | 'expired' | 'executed' | 'failed';

export type AIModelConfig = {
  id: string;
  name: string;
  protocol: 'openai';
  base_url: string;
  model_name: string;
  api_key_masked?: string;
  has_api_key: boolean;
  temperature: number;
  context_window: number;
  max_output_tokens: number;
  is_default: boolean;
  enabled: boolean;
  updated_by?: string;
  created_at: string;
  updated_at: string;
};

export type AIModelConfigInput = {
  name: string;
  base_url: string;
  model_name: string;
  api_key?: string;
  temperature: number;
  context_window?: number;
  max_output_tokens?: number;
  is_default: boolean;
  enabled: boolean;
};

export type AIPolicyConfig = {
  id: string;
  default_mode: AIExecutionMode;
  max_allowed_mode: AIExecutionMode;
  prod_max_mode: AIExecutionMode;
  require_approval_for_destructive: boolean;
  max_steps_per_run: number;
  max_writes_per_run: number;
  approval_ttl_seconds: number;
  updated_by?: string;
  updated_at?: string;
};

export type AISession = {
  id: string;
  user_id: string;
  username: string;
  title: string;
  execution_mode: AIExecutionMode;
  model_config_id?: string;
  context_cluster_id?: string;
  context_namespace?: string;
  last_run_status: string;
  created_at: string;
  updated_at: string;
};

export type AIMessage = {
  id: number;
  session_id: string;
  run_id?: string;
  role: 'user' | 'assistant' | 'tool';
  content: string;
  tool_calls?: unknown;
  tool_result?: unknown;
  created_at: string;
};

export type AIRun = {
  id: string;
  session_id: string;
  user_id: string;
  execution_mode: AIExecutionMode;
  status: AIRunStatus;
  error_message?: string;
  step_count: number;
  write_count: number;
  started_at: string;
  finished_at?: string;
};

export type AIApproval = {
  id: string;
  session_id: string;
  run_id: string;
  user_id: string;
  tool_call_id: string;
  tool_name: string;
  risk_level: 'write' | 'destructive';
  cluster_id?: string;
  namespace?: string;
  summary: string;
  args: Record<string, unknown>;
  args_hash: string;
  dry_run_preview?: string;
  status: AIApprovalStatus;
  decision_reason?: string;
  decided_at?: string;
  expires_at?: string | null;
  created_at: string;
};

export type AIRuntimeInfo = {
  model_ready: boolean;
  policy: AIPolicyConfig;
  active_runs: AIRun[];
  pending_approvals: AIApproval[];
  can_configure: boolean;
};

export type AISessionDetail = {
  session: AISession;
  messages: AIMessage[];
  approvals: AIApproval[];
};

export type AIModelTestResult = {
  ok: boolean;
  latency_ms: number;
  message: string;
};

export type AIRunSSEEvent = {
  seq: number;
  event: string;
  data: Record<string, unknown>;
};

const opts = { skipGlobalError: true };

export const aiApi = {
  runtime: () => apiClient.get<AIRuntimeInfo>('/ai/runtime', opts),

  listSessions: () => apiClient.get<{ items: AISession[] }>('/ai/sessions', opts),
  createSession: (input: {
    title?: string;
    execution_mode?: AIExecutionMode;
    context_cluster_id?: string;
    context_namespace?: string;
  }) => apiClient.post<AISession>('/ai/sessions', input, opts),
  getSession: (sessionId: string) => apiClient.get<AISessionDetail>(`/ai/sessions/${sessionId}`, opts),
  updateSession: (
    sessionId: string,
    input: {
      title?: string;
      execution_mode?: AIExecutionMode;
      context_cluster_id?: string;
      context_namespace?: string;
    },
  ) => apiClient.patch<AISession>(`/ai/sessions/${sessionId}`, input, opts),
  deleteSession: (sessionId: string) => apiClient.delete(`/ai/sessions/${sessionId}`, opts),

  startRun: (
    sessionId: string,
    input: {
      message: string;
      execution_mode?: AIExecutionMode;
      context_cluster_id?: string;
      context_namespace?: string;
    },
  ) => apiClient.post<AIRun>(`/ai/sessions/${sessionId}/runs`, input, opts),
  cancelRun: (runId: string) => apiClient.post<{ cancelled: boolean }>(`/ai/runs/${runId}/cancel`, {}, opts),

  decideApproval: (approvalId: string, decision: 'approve' | 'reject', reason = '') =>
    apiClient.post<{ approval: AIApproval; resume_run?: AIRun | null }>(
      `/ai/approvals/${approvalId}/decision`,
      { decision, reason },
      opts,
    ),

  getPolicy: () => apiClient.get<AIPolicyConfig>('/ai/config/policy', opts),
  updatePolicy: (input: Omit<AIPolicyConfig, 'id' | 'updated_by' | 'updated_at'>) =>
    apiClient.put<AIPolicyConfig>('/ai/config/policy', input, opts),

  listModels: () => apiClient.get<{ items: AIModelConfig[] }>('/ai/config/models', opts),
  createModel: (input: AIModelConfigInput) => apiClient.post<AIModelConfig>('/ai/config/models', input, opts),
  updateModel: (modelId: string, input: Partial<AIModelConfigInput>) =>
    apiClient.patch<AIModelConfig>(`/ai/config/models/${modelId}`, input, opts),
  deleteModel: (modelId: string) => apiClient.delete(`/ai/config/models/${modelId}`, opts),
  testModel: (modelId: string) => apiClient.post<AIModelTestResult>(`/ai/config/models/${modelId}/test`, {}, opts),
};

/**
 * 订阅指定 Run 的后台 SSE 实时事件流（携带 Bearer Token，支持 after_seq 断线续传）。
 */
export async function streamAIRunEvents(
  runId: string,
  afterSeq: number,
  onEvent: (ev: AIRunSSEEvent) => void,
  signal?: AbortSignal,
): Promise<void> {
  const token = getAccessToken();
  const baseUrl = ENV.API_BASE_URL.replace(/\/$/, '');
  const res = await fetch(`${baseUrl}/ai/runs/${encodeURIComponent(runId)}/events?after_seq=${afterSeq}`, {
    method: 'GET',
    headers: token ? { Authorization: `Bearer ${token}` } : undefined,
    signal,
  });
  if (res.status === 401) {
    handleUnauthorizedSession();
    throw new Error('SSE stream unauthorized (401)');
  }
  if (!res.ok || !res.body) {
    throw new Error(`SSE stream failed (${res.status})`);
  }

  const reader = res.body.getReader();
  const decoder = new TextDecoder();
  let buffer = '';
  let currentId = afterSeq;
  let currentEvent = 'message';
  let dataLines: string[] = [];

  const flush = () => {
    if (dataLines.length === 0) return;
    const raw = dataLines.join('\n');
    dataLines = [];
    try {
      const parsed = JSON.parse(raw) as Record<string, unknown>;
      onEvent({ seq: currentId, event: currentEvent, data: parsed });
    } catch {
      // ignore malformed frame
    }
    currentEvent = 'message';
  };

  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) {
        flush();
        break;
      }
      buffer += decoder.decode(value, { stream: true });
      const lines = buffer.split('\n');
      buffer = lines.pop() ?? '';
      for (const rawLine of lines) {
        const line = rawLine.replace(/\r$/, '');
        if (line === '') {
          flush();
          continue;
        }
        if (line.startsWith(':')) continue;
        if (line.startsWith('id:')) {
          const parsedId = Number.parseInt(line.slice(3).trim(), 10);
          if (!Number.isNaN(parsedId)) currentId = parsedId;
        } else if (line.startsWith('event:')) {
          currentEvent = line.slice(6).trim();
        } else if (line.startsWith('data:')) {
          dataLines.push(line.slice(5).trim());
        }
      }
    }
  } finally {
    await reader.cancel().catch(() => {
      // ignore cancel errors on already-closed or aborted streams
    });
  }
}
