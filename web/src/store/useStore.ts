import { create } from 'zustand';
import type { StateCreator } from 'zustand';
import { createJSONStorage, persist } from 'zustand/middleware';



import { createAuthSlice } from './slices/authSlice';
import type { AuthSlice, User } from './slices/authSlice';

import { createUiSlice } from './slices/uiSlice';
import type { UiSlice, Toast, Theme } from './slices/uiSlice';
import { createAISlice } from './slices/aiSlice';
import type { AISlice, AIAssistantViewMode, AIQuickLaunchRequest } from './slices/aiSlice';

export type { User, Toast, Theme, AIAssistantViewMode, AIQuickLaunchRequest };

type AppState = AuthSlice & UiSlice & AISlice;

const createStore: StateCreator<AppState, [], [], AppState> = (set, get, api) => ({
  ...createAuthSlice(set, get, api),
  ...createUiSlice(set, get, api),
  ...createAISlice(set, get, api),
});

export const useStore = create<AppState>()(
  persist(createStore, {
    name: 'aero-kube-ui',
    version: 3,
    storage: createJSONStorage(() => localStorage),
    migrate: (persisted, version) => {
      const state = (persisted as Record<string, unknown> | null) ?? {};
      if (version < 3 && state.themeColor === 'zinc') {
        return { ...state, themeColor: 'blue' };
      }
      return state;
    },
    partialize: (state) => ({
      theme: state.theme,
      themeColor: state.themeColor,
      density: state.density,
      activeClusterId: state.activeClusterId,
      activeNamespace: state.activeNamespace,
    }),
  }),
);
