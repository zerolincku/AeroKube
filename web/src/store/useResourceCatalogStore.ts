import { useEffect } from 'react';
import { create } from 'zustand';
import { resourceCatalogApi, type ExtendedResourceDefinition } from '@/api/modules/resourceCatalog';
import { BUILTIN_EXTENDED_RESOURCES } from '@/lib/extended-resources';

interface ResourceCatalogState {
  items: ExtendedResourceDefinition[];
  loaded: boolean;
  loading: boolean;
  ensureLoaded: () => Promise<void>;
  refresh: () => Promise<ExtendedResourceDefinition[]>;
  setItems: (items: ExtendedResourceDefinition[]) => void;
}

let inflight: Promise<ExtendedResourceDefinition[]> | null = null;

export const useResourceCatalogStore = create<ResourceCatalogState>((set, get) => ({
  items: BUILTIN_EXTENDED_RESOURCES,
  loaded: false,
  loading: false,
  setItems: (items) => set({ items, loaded: true, loading: false }),
  ensureLoaded: async () => {
    if (get().loaded) return;
    await get().refresh();
  },
  refresh: async () => {
    if (inflight) return inflight;
    set({ loading: true });
    inflight = resourceCatalogApi
      .list()
      .then((res) => {
        const next = res.items?.length ? res.items : BUILTIN_EXTENDED_RESOURCES;
        set({ items: next, loaded: true, loading: false });
        return next;
      })
      .catch(() => {
        set({ loaded: true, loading: false });
        return get().items;
      })
      .finally(() => {
        inflight = null;
      });
    return inflight;
  },
}));

/**
 * Convenience hook: ensures the persisted extended resource catalog is fetched once and returns the live definitions.
 */
export function useResourceCatalog(): ExtendedResourceDefinition[] {
  const items = useResourceCatalogStore((s) => s.items);
  const loaded = useResourceCatalogStore((s) => s.loaded);
  const ensureLoaded = useResourceCatalogStore((s) => s.ensureLoaded);

  useEffect(() => {
    if (!loaded) {
      void ensureLoaded();
    }
  }, [loaded, ensureLoaded]);

  return items;
}
