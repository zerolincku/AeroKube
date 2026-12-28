import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router-dom';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { aiApi, type AIRunSSEEvent } from '@/api/modules/ai';
import { clustersApi } from '@/api/modules/clusters';
import { useStore } from '@/store/useStore';
import { AiAssistantRoot } from './AiAssistantRoot';

let sseHandler: ((ev: AIRunSSEEvent) => void) | null = null;
let resolveStream: (() => void) | null = null;

vi.mock('@/api/modules/ai', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@/api/modules/ai')>();
  return {
    ...actual,
    streamAIRunEvents: vi.fn(
      async (
        _runId: string,
        _afterSeq: number,
        onEvent: (ev: AIRunSSEEvent) => void,
      ) => {
        sseHandler = onEvent;
        await new Promise<void>((resolve) => {
          resolveStream = resolve;
        });
      },
    ),
  };
});

describe('AiAssistantRoot streaming scroll behavior', () => {
  beforeEach(() => {
    sseHandler = null;
    resolveStream = null;
    useStore.setState({
      identity: {
        user: {
          id: '1',
          username: 'admin',
          display_name: 'Admin',
          enabled: true,
          must_change_password: false,
          version: 1,
          created_at: new Date().toISOString(),
          updated_at: new Date().toISOString(),
        },
        roles: [],
        permissions: ['ai.use'],
      },
      aiViewMode: 'drawer',
      aiActiveSessionId: 'sess-1',
      aiSelectedMode: 'read_only',
    });

    vi.spyOn(aiApi, 'runtime').mockResolvedValue({
      model_ready: true,
      can_configure: false,
      policy: {
        id: 'default',
        default_mode: 'read_only',
        max_allowed_mode: 'full',
        prod_max_mode: 'approval',
        require_approval_for_destructive: true,
        max_steps_per_run: 20,
        max_writes_per_run: 5,
        approval_ttl_seconds: 600,
      },
      active_runs: [
        {
          id: 'run-1',
          session_id: 'sess-1',
          user_id: '1',
          status: 'running',
          execution_mode: 'read_only',
          step_count: 1,
          write_count: 0,
          started_at: new Date().toISOString(),
        },
      ],
      pending_approvals: [],
    });
    vi.spyOn(aiApi, 'listSessions').mockResolvedValue({ items: [] });
    vi.spyOn(aiApi, 'getSession').mockResolvedValue({
      session: {
        id: 'sess-1',
        user_id: '1',
        username: 'admin',
        title: 'Test',
        execution_mode: 'read_only',
        last_run_status: 'running',
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      },
      messages: [
        {
          id: 1,
          session_id: 'sess-1',
          role: 'user',
          content: 'Check cluster',
          created_at: new Date().toISOString(),
        },
      ],
      approvals: [],
    });
    vi.spyOn(clustersApi, 'list').mockResolvedValue({
      items: [],
      total: 0,
      page: 1,
      page_size: 100,
      summary: {
        total_clusters: 0,
        ready_clusters: 0,
        abnormal_clusters: 0,
        disabled_clusters: 0,
        total_nodes: 0,
        ready_nodes: 0,
        total_pods: 0,
        cpu_capacity_milli: 0,
        cpu_allocatable_milli: 0,
        cpu_requested_milli: 0,
        memory_capacity_bytes: 0,
        memory_allocatable_bytes: 0,
        memory_requested_bytes: 0,
      },
    });
  });

  afterEach(() => {
    resolveStream?.();
    vi.restoreAllMocks();
  });

  it('stops auto-scrolling when the user scrolls up during streaming and resumes when clicking jump-to-bottom', async () => {
    render(
      <MemoryRouter>
        <AiAssistantRoot />
      </MemoryRouter>,
    );

    const scrollBox = await screen.findByTestId('ai-messages-scroll');
    await waitFor(() => {
      expect(sseHandler).not.toBeNull();
    });

    let scrollHeight = 1000;
    Object.defineProperty(scrollBox, 'clientHeight', {
      configurable: true,
      get: () => 400,
    });
    Object.defineProperty(scrollBox, 'scrollHeight', {
      configurable: true,
      get: () => scrollHeight,
    });

    // 1. User is at the bottom: streaming delta auto-scrolls to bottom.
    act(() => {
      sseHandler?.({ seq: 1, event: 'text_delta', data: { delta: 'First chunk\n' } });
    });
    expect(scrollBox.scrollTop).toBe(1000);

    // 2. User scrolls up to read earlier output.
    fireEvent.wheel(scrollBox, { deltaY: -120 });
    scrollBox.scrollTop = 200;
    fireEvent.scroll(scrollBox);

    // Floating scroll-to-bottom button should appear.
    const jumpBtn = await screen.findByRole('button', { name: /回到底部|Scroll to bottom/i });
    expect(jumpBtn).toBeInTheDocument();

    // 3. New streaming tokens arrive and expand scrollHeight: scrollTop must NOT be pulled down.
    scrollHeight = 1400;
    act(() => {
      sseHandler?.({ seq: 2, event: 'text_delta', data: { delta: 'Second chunk\n' } });
    });
    expect(scrollBox.scrollTop).toBe(200);

    // 4. Clicking jump-to-bottom returns to bottom and re-enables auto-scroll.
    fireEvent.click(jumpBtn);
    expect(scrollBox.scrollTop).toBe(1400);

    scrollHeight = 1800;
    act(() => {
      sseHandler?.({ seq: 3, event: 'text_delta', data: { delta: 'Third chunk\n' } });
    });
    expect(scrollBox.scrollTop).toBe(1800);
  });

  it('opens drawer in read_only mode and launches diagnosis run via launchAiPrompt', async () => {
    useStore.setState({
      aiViewMode: 'minimized',
      aiActiveSessionId: null,
      aiSelectedMode: 'approval',
      aiPendingLaunch: null,
    });

    const createSessionSpy = vi.spyOn(aiApi, 'createSession').mockResolvedValue({
      id: 'sess-diag',
      user_id: '1',
      username: 'admin',
      title: 'AI Diagnose · prod',
      execution_mode: 'read_only',
      context_cluster_id: 'cluster-prod',
      context_namespace: '',
      last_run_status: '',
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString(),
    });
    const startRunSpy = vi.spyOn(aiApi, 'startRun').mockResolvedValue({
      id: 'run-diag',
      session_id: 'sess-diag',
      user_id: '1',
      status: 'running',
      execution_mode: 'read_only',
      step_count: 0,
      write_count: 0,
      started_at: new Date().toISOString(),
    });

    render(
      <MemoryRouter>
        <AiAssistantRoot />
      </MemoryRouter>,
    );

    act(() => {
      useStore.getState().launchAiPrompt({
        title: 'AI Diagnose · prod',
        mode: 'read_only',
        clusterId: 'cluster-prod',
        namespace: '',
        newSession: true,
        prompt: 'Run read-only diagnosis on prod',
      });
    });

    await waitFor(() => {
      expect(createSessionSpy).toHaveBeenCalledWith(expect.objectContaining({
        title: 'AI Diagnose · prod',
        execution_mode: 'read_only',
        context_cluster_id: 'cluster-prod',
        context_namespace: '',
      }));
    });
    await waitFor(() => {
      expect(startRunSpy).toHaveBeenCalledWith('sess-diag', expect.objectContaining({
        message: 'Run read-only diagnosis on prod',
        execution_mode: 'read_only',
        context_cluster_id: 'cluster-prod',
        context_namespace: '',
      }));
    });
    expect(useStore.getState().aiViewMode).toBe('drawer');
    expect(useStore.getState().aiSelectedMode).toBe('read_only');
  });

  it('reconnects on clean EOF without terminal event and keeps stop button active after retries exhaust', async () => {
    const streamMock = vi.mocked(await import('@/api/modules/ai').then((m) => m.streamAIRunEvents));
    streamMock.mockClear();

    const runtimeRunning = {
      model_ready: true,
      can_configure: false,
      policy: {
        id: 'default',
        default_mode: 'read_only' as const,
        max_allowed_mode: 'full' as const,
        prod_max_mode: 'approval' as const,
        require_approval_for_destructive: true,
        max_steps_per_run: 20,
        max_writes_per_run: 5,
        approval_ttl_seconds: 600,
      },
      active_runs: [
        {
          id: 'run-1',
          session_id: 'sess-1',
          user_id: '1',
          status: 'running' as const,
          execution_mode: 'read_only' as const,
          step_count: 1,
          write_count: 0,
          started_at: new Date().toISOString(),
        },
      ],
      pending_approvals: [],
    };
    const runtimeSpy = vi.spyOn(aiApi, 'runtime').mockResolvedValue(runtimeRunning);
    const cancelSpy = vi.spyOn(aiApi, 'cancelRun').mockResolvedValue({ cancelled: true });

    let callCount = 0;
    streamMock.mockImplementation(async (_runId, afterSeq, onEvent) => {
      callCount += 1;
      if (callCount === 1) {
        onEvent({ seq: 1, event: 'text_delta', data: { delta: 'Checking clusters' } });
        onEvent({ seq: 2, event: 'tool_call', data: { tool_call_id: 'tc-1', tool: 'list_clusters', title: 'List clusters' } });
        // Simulate abrupt clean EOF without terminal event.
        return;
      }
      if (callCount === 2) {
        expect(afterSeq).toBe(2);
        onEvent({ seq: 3, event: 'tool_result', data: { tool: 'list_clusters', ok: true, summary: '6 clusters' } });
        onEvent({ seq: 4, event: 'text_delta', data: { delta: 'Final report' } });
        // Return EOF again until retries exhaust to verify stop button remains visible.
        return;
      }
      // Subsequent retries also hit EOF.
    });

    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      render(
        <MemoryRouter>
          <AiAssistantRoot />
        </MemoryRouter>,
      );

      await waitFor(() => {
        expect(callCount).toBeGreaterThanOrEqual(1);
      });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(15000);
      });

      await waitFor(() => {
        expect(callCount).toBeGreaterThanOrEqual(2);
      });

      // The transition remark before tool_call should be tucked inside the tool trace card, not duplicated below.
      expect(screen.getByText('Checking clusters')).toBeInTheDocument();
      expect(screen.getByText('Final report')).toBeInTheDocument();

      // Even after SSE retries exhaust, runtime still shows run-1 running, so Stop button must stay available.
      const stopBtn = await screen.findByTitle(/停止执行|Stop/i);
      fireEvent.click(stopBtn);
      await waitFor(() => {
        expect(cancelSpy).toHaveBeenCalledWith('run-1');
      });
      expect(runtimeSpy).toHaveBeenCalled();
    } finally {
      vi.useRealTimers();
    }
  });
});
