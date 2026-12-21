import { createContext, useContext } from 'react';

/**
 * When Layout renders the global TopNav with unified Cluster / Namespace selectors,
 * page-level ClusterNamespaceSelector / ClusterOnlySelector omit duplicate dropdowns
 * while keeping their Refresh button. Standalone unit tests without Layout default
 * to `false` so page selectors remain testable in isolation.
 */
export const TopNavScopeContext = createContext(false);

export function useHasGlobalScopeBar(): boolean {
  return useContext(TopNavScopeContext);
}
