import { create } from 'zustand';
import type { StateCreator } from 'zustand';
import { createJSONStorage, persist } from 'zustand/middleware';



import { createAuthSlice } from './slices/authSlice';
import type { AuthSlice, User } from './slices/authSlice';

import { createUiSlice } from './slices/uiSlice';
import type { UiSlice, Toast, Theme } from './slices/uiSlice';

export type { User, Toast, Theme };

type AppState = AuthSlice & UiSlice;

const createStore: StateCreator<AppState, [], [], AppState> = (set, get, api) => ({
  ...createAuthSlice(set, get, api),
  ...createUiSlice(set, get, api),
});

export const useStore = create<AppState>()(
  persist(createStore, {
    name: 'aero-kube-ui',
    storage: createJSONStorage(() => localStorage),
    partialize: (state) => ({
      theme: state.theme,
      themeColor: state.themeColor,
      activeClusterId: state.activeClusterId,
      activeNamespace: state.activeNamespace,
    }),
  }),
);
