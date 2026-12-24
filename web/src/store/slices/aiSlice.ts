import type { StateCreator } from 'zustand';
import type { AIExecutionMode } from '@/api/modules/ai';

export type AIAssistantViewMode = 'minimized' | 'drawer' | 'fullscreen';

export interface AIQuickLaunchRequest {
  id: number;
  prompt: string;
  title?: string;
  mode?: AIExecutionMode;
  clusterId?: string;
  namespace?: string;
  newSession?: boolean;
}

export interface AISlice {
  aiViewMode: AIAssistantViewMode;
  aiActiveSessionId: string | null;
  aiSelectedMode: AIExecutionMode;
  aiPendingLaunch: AIQuickLaunchRequest | null;
  aiOpenSeq: number;
  setAiViewMode: (mode: AIAssistantViewMode) => void;
  setAiActiveSessionId: (id: string | null) => void;
  setAiSelectedMode: (mode: AIExecutionMode) => void;
  launchAiPrompt: (req: Omit<AIQuickLaunchRequest, 'id'>) => void;
  clearAiPendingLaunch: () => void;
}

let nextLaunchSeq = 1;

export const createAISlice: StateCreator<AISlice, [], [], AISlice> = (set) => ({
  aiViewMode: 'minimized',
  aiActiveSessionId: null,
  aiSelectedMode: 'approval',
  aiPendingLaunch: null,
  aiOpenSeq: 0,
  setAiViewMode: (aiViewMode) => set((state) => ({
    aiViewMode,
    aiOpenSeq: aiViewMode === 'minimized' ? state.aiOpenSeq : state.aiOpenSeq + 1,
  })),
  setAiActiveSessionId: (aiActiveSessionId) => set({ aiActiveSessionId }),
  setAiSelectedMode: (aiSelectedMode) => set({ aiSelectedMode }),
  launchAiPrompt: (req) => set((state) => ({
    aiViewMode: 'drawer',
    aiSelectedMode: req.mode ?? 'read_only',
    aiPendingLaunch: { ...req, id: nextLaunchSeq++ },
    aiOpenSeq: state.aiOpenSeq + 1,
  })),
  clearAiPendingLaunch: () => set({ aiPendingLaunch: null }),
});
