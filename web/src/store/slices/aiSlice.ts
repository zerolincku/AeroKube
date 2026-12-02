import type { StateCreator } from 'zustand';
import type { AIExecutionMode } from '@/api/modules/ai';

export type AIAssistantViewMode = 'minimized' | 'drawer' | 'fullscreen';

export interface AISlice {
  aiViewMode: AIAssistantViewMode;
  aiActiveSessionId: string | null;
  aiSelectedMode: AIExecutionMode;
  setAiViewMode: (mode: AIAssistantViewMode) => void;
  setAiActiveSessionId: (id: string | null) => void;
  setAiSelectedMode: (mode: AIExecutionMode) => void;
}

export const createAISlice: StateCreator<AISlice, [], [], AISlice> = (set) => ({
  aiViewMode: 'minimized',
  aiActiveSessionId: null,
  aiSelectedMode: 'approval',
  setAiViewMode: (aiViewMode) => set({ aiViewMode }),
  setAiActiveSessionId: (aiActiveSessionId) => set({ aiActiveSessionId }),
  setAiSelectedMode: (aiSelectedMode) => set({ aiSelectedMode }),
});
