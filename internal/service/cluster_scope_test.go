package service

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"aero-kube/internal/model"
	"aero-kube/pkg/kubeclient"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestBuildUserDataScope_UnrestrictedAndFailClosed(t *testing.T) {
	superScope := BuildUserDataScope(true, []model.RoleClusterScope{
		{ClusterID: "c1", Namespace: "default", AccessLevel: "read"},
	})
	if !superScope.Unrestricted {
		t.Fatalf("expected unrestricted scope when unrestricted=true")
	}
	if !superScope.CanWriteCluster("any-cluster") || !superScope.CanWriteNamespace("any-cluster", "kube-system") {
		t.Fatalf("expected unrestricted scope to have full cluster/namespace access")
	}

	// 受限角色关联集群全部软删除（或无启用角色）时：unrestricted=false 且 rules 为空 -> 必须 fail-closed 拒绝所有访问
	failClosedScope := BuildUserDataScope(false, nil)
	if failClosedScope.Unrestricted {
		t.Fatalf("expected restricted scope with empty active rules to fail-closed")
	}
	if failClosedScope.CanReadCluster("c1") || failClosedScope.CanWriteCluster("c1") || failClosedScope.CanReadNamespace("c1", "default") {
		t.Fatalf("expected fail-closed scope to deny all cluster/namespace access")
	}
}

func TestBuildUserDataScope_StrictWhitelistAndUnion(t *testing.T) {
	scope := BuildUserDataScope(false, []model.RoleClusterScope{
		{ClusterID: "c1", Namespace: "dev", AccessLevel: "write"},
		{ClusterID: "c1", Namespace: "staging", AccessLevel: "read"},
		{ClusterID: "c2", Namespace: model.ScopeAllNamespaces, AccessLevel: "read"},
		{ClusterID: "c3", Namespace: model.ScopeAllNamespaces, AccessLevel: "write"},
	})

	if scope.Unrestricted {
		t.Fatalf("expected restricted scope when rules exist")
	}

	// Cluster c1: specific namespaces only
	if !scope.CanReadCluster("c1") {
		t.Fatalf("expected c1 read allowed")
	}
	if scope.CanWriteCluster("c1") {
		t.Fatalf("expected c1 cluster-level write denied without namespace=*")
	}
	if !scope.CanReadNamespace("c1", "dev") || !scope.CanWriteNamespace("c1", "dev") {
		t.Fatalf("expected c1/dev read and write allowed (write implies read)")
	}
	if !scope.CanReadNamespace("c1", "staging") || scope.CanWriteNamespace("c1", "staging") {
		t.Fatalf("expected c1/staging read-only")
	}
	if scope.CanReadNamespace("c1", "prod") || scope.CanWriteNamespace("c1", "prod") {
		t.Fatalf("expected c1/prod denied")
	}
	if !scope.CanReadNamespace("c1", kubeclient.AllNamespaces) {
		t.Fatalf("expected _all entry allowed on c1 (list will filter by AllowedReadNamespaces)")
	}
	if scope.CanWriteNamespace("c1", kubeclient.AllNamespaces) {
		t.Fatalf("expected _all write denied on c1")
	}
	allC1, nsSetC1 := scope.AllowedReadNamespaces("c1")
	if allC1 || !nsSetC1["dev"] || !nsSetC1["staging"] || nsSetC1["prod"] {
		t.Fatalf("unexpected AllowedReadNamespaces for c1: all=%v set=%v", allC1, nsSetC1)
	}

	// Cluster c2: all namespaces read-only
	if !scope.CanReadCluster("c2") || scope.CanWriteCluster("c2") {
		t.Fatalf("expected c2 read-only at cluster level")
	}
	if !scope.CanReadNamespace("c2", "anything") || scope.CanWriteNamespace("c2", "anything") {
		t.Fatalf("expected c2 all namespaces read-only")
	}
	allC2, _ := scope.AllowedReadNamespaces("c2")
	if !allC2 {
		t.Fatalf("expected AllowedReadNamespaces(c2) to return all=true")
	}

	// Cluster c3: all namespaces read+write
	if !scope.CanReadCluster("c3") || !scope.CanWriteCluster("c3") {
		t.Fatalf("expected c3 full cluster read+write")
	}
	if !scope.CanWriteNamespace("c3", "kube-system") {
		t.Fatalf("expected c3 write allowed on any namespace")
	}

	// Cluster c4: unlisted cluster
	if scope.CanReadCluster("c4") || scope.CanWriteCluster("c4") || scope.CanReadNamespace("c4", "default") {
		t.Fatalf("expected unlisted cluster c4 to be denied")
	}
}

type stubScopeStore struct {
	ClusterStore
	unrestricted bool
	userRules    []model.RoleClusterScope
	replaced     []model.RoleClusterScopeRuleInput
}

func (s *stubScopeStore) ListRoleClusterScopes(_ context.Context, _ string) ([]model.RoleClusterScope, error) {
	return nil, nil
}

func (s *stubScopeStore) ReplaceRoleClusterScopes(_ context.Context, _ string, rules []model.RoleClusterScopeRuleInput, _ map[string]any) ([]model.RoleClusterScope, error) {
	s.replaced = rules
	return nil, nil
}

func (s *stubScopeStore) ListUserClusterScopes(_ context.Context, _ string) (bool, []model.RoleClusterScope, error) {
	return s.unrestricted, s.userRules, nil
}

func TestReplaceRoleClusterScopes_PreventsPrivilegeEscalation(t *testing.T) {
	store := &stubScopeStore{
		unrestricted: false,
		userRules: []model.RoleClusterScope{
			{ClusterID: "c1", Namespace: "dev", AccessLevel: "write"},
		},
	}
	svc := &ClusterService{store: store}
	ctx := model.WithUser(context.Background(), model.UserContext{UserID: "u-restricted", Role: "operator"})

	// 1. 受限管理员试图清空规则（提权为不受限）必须被拒
	if _, err := svc.ReplaceRoleClusterScopes(ctx, "role-1", model.RoleClusterScopesUpdateInput{Items: nil}); err == nil {
		t.Fatalf("expected clearing scopes by restricted admin to be rejected")
	}

	// 2. 受限管理员试图分配超出自身范围的集群/命名空间必须被拒
	if _, err := svc.ReplaceRoleClusterScopes(ctx, "role-1", model.RoleClusterScopesUpdateInput{
		Items: []model.RoleClusterScopeRuleInput{{ClusterID: "c1", Namespace: "*", AccessLevel: "write"}},
	}); err == nil {
		t.Fatalf("expected assigning cluster-wide write by namespace-restricted admin to be rejected")
	}
	if _, err := svc.ReplaceRoleClusterScopes(ctx, "role-1", model.RoleClusterScopesUpdateInput{
		Items: []model.RoleClusterScopeRuleInput{{ClusterID: "c2", Namespace: "prod", AccessLevel: "read"}},
	}); err == nil {
		t.Fatalf("expected assigning unauthorized cluster by restricted admin to be rejected")
	}

	// 3. 在自身范围子集内允许分配
	if _, err := svc.ReplaceRoleClusterScopes(ctx, "role-1", model.RoleClusterScopesUpdateInput{
		Items: []model.RoleClusterScopeRuleInput{{ClusterID: "c1", Namespace: "dev", AccessLevel: "read"}},
	}); err != nil {
		t.Fatalf("expected subset scope assignment to succeed, got %v", err)
	}
}

func TestRequiredApplyPermission(t *testing.T) {
	cases := []struct {
		gvk           schema.GroupVersionKind
		clusterScoped bool
		want          string
	}{
		{schema.GroupVersionKind{Group: "", Version: "v1", Kind: "Secret"}, false, "resources.secrets.write"},
		{schema.GroupVersionKind{Group: "", Version: "v1", Kind: "Namespace"}, true, "namespaces.write"},
		{schema.GroupVersionKind{Group: "apps", Version: "v1", Kind: "Deployment"}, false, "workloads.write"},
		{schema.GroupVersionKind{Group: "admissionregistration.k8s.io", Version: "v1", Kind: "MutatingWebhookConfiguration"}, true, "clusters.write"},
		{schema.GroupVersionKind{Group: "storage.k8s.io", Version: "v1", Kind: "StorageClass"}, true, "resources.write"},
		{schema.GroupVersionKind{Group: "example.io", Version: "v1", Kind: "ClusterPolicy"}, true, "clusters.write"},
		{schema.GroupVersionKind{Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "Role"}, false, "clusters.write"},
		{schema.GroupVersionKind{Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "RoleBinding"}, false, "clusters.write"},
		{schema.GroupVersionKind{Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "ClusterRole"}, true, "clusters.write"},
		{schema.GroupVersionKind{Group: "rbac.authorization.k8s.io", Version: "v1", Kind: "ClusterRoleBinding"}, true, "clusters.write"},
		{schema.GroupVersionKind{Group: "", Version: "v1", Kind: "ServiceAccount"}, false, "clusters.write"},
	}
	for _, tc := range cases {
		if got := requiredApplyPermission(tc.gvk, tc.clusterScoped); got != tc.want {
			t.Fatalf("requiredApplyPermission(%v, clusterScoped=%v) = %q, want %q", tc.gvk, tc.clusterScoped, got, tc.want)
		}
	}
}

func TestFilterTopologyByScope(t *testing.T) {
	scope := BuildUserDataScope(false, []model.RoleClusterScope{
		{ClusterID: "c1", Namespace: "dev", AccessLevel: "read"},
	})
	topo := model.WorkloadTopology{
		RootID: "Deployment/dev/web",
		Nodes: []model.TopologyNode{
			{ID: "Deployment/dev/web", Namespace: "dev"},
			{ID: "Pod/dev/web-1", Namespace: "dev"},
			{ID: "Service/prod/secret-svc", Namespace: "prod"},
			{ID: "Node/worker-1", Namespace: ""},
		},
		Edges: []model.TopologyEdge{
			{Source: "Deployment/dev/web", Target: "Pod/dev/web-1"},
			{Source: "Pod/dev/web-1", Target: "Service/prod/secret-svc"},
			{Source: "Pod/dev/web-1", Target: "Node/worker-1"},
		},
	}
	filtered := filterTopologyByScope(topo, "c1", scope)
	if len(filtered.Nodes) != 3 {
		t.Fatalf("expected 3 allowed nodes, got %+v", filtered.Nodes)
	}
	if len(filtered.Edges) != 2 {
		t.Fatalf("expected 2 allowed edges, got %+v", filtered.Edges)
	}
	for _, n := range filtered.Nodes {
		if n.Namespace == "prod" {
			t.Fatalf("unauthorized namespace node leaked: %+v", n)
		}
	}
}

func TestGetCachedCRDsEnforcesClusterScopeBeforeCacheHit(t *testing.T) {
	store := &stubScopeStore{
		unrestricted: false,
		userRules: []model.RoleClusterScope{
			{ClusterID: "c1", Namespace: "dev", AccessLevel: "read"},
		},
	}
	svc := &ClusterService{
		store: store,
		crdCache: map[string]crdListCacheEntry{
			"c2": {
				items:     []kubeclient.CRDSummary{{Name: "secrets.example.io"}},
				expiresAt: time.Now().Add(time.Minute),
			},
		},
	}
	ctx := model.WithUser(context.Background(), model.UserContext{UserID: "u-restricted"})
	if _, err := svc.getCachedCRDs(ctx, "c2"); err == nil {
		t.Fatalf("expected getCachedCRDs to reject unauthorized cluster even when cache is warm")
	}
}

type pagedScopeClusterStore struct {
	stubScopeStore
	all       []model.Cluster
	scoped    bool
	lastQuery model.ClusterQuery
}

func (s *pagedScopeClusterStore) SupportsScopedList() bool {
	return s.scoped
}

func (s *pagedScopeClusterStore) List(_ context.Context, q model.ClusterQuery) (model.ClusterListResult, error) {
	s.lastQuery = q
	filtered := make([]model.Cluster, 0, len(s.all))
	allowedSet := make(map[string]bool, len(q.AllowedClusterIDs))
	for _, id := range q.AllowedClusterIDs {
		allowedSet[id] = true
	}
	for _, c := range s.all {
		if q.FilterAllowedIDs && !allowedSet[c.ID] {
			continue
		}
		filtered = append(filtered, c)
	}
	page := max(q.Page, 1)
	pageSize := q.PageSize
	if pageSize <= 0 {
		pageSize = 20
	} else if pageSize > 100 {
		pageSize = 100
	}
	start := (page - 1) * pageSize
	var items []model.Cluster
	if start < len(filtered) {
		end := min(start+pageSize, len(filtered))
		items = append(items, filtered[start:end]...)
	}
	return model.ClusterListResult{
		Items:    items,
		Total:    int64(len(filtered)),
		Page:     page,
		PageSize: pageSize,
		Summary:  model.ClusterOverviewSummary{TotalClusters: int64(len(filtered))},
	}, nil
}

func TestClusterServiceList_RestrictedOver100ClustersNoTruncation(t *testing.T) {
	var all []model.Cluster
	var rules []model.RoleClusterScope
	for i := range 125 {
		id := fmt.Sprintf("c-%03d", i)
		all = append(all, model.Cluster{ID: id, Code: id, Enabled: true, Status: "ready", NodeCount: 1})
		if i%2 == 0 {
			rules = append(rules, model.RoleClusterScope{ClusterID: id, Namespace: "dev", AccessLevel: "read"})
		}
	}

	// 1. Non-scoped fallback store loops past 100-item repo cap without truncating.
	fallbackStore := &pagedScopeClusterStore{
		stubScopeStore: stubScopeStore{unrestricted: false, userRules: rules},
		all:            all,
		scoped:         false,
	}
	fallbackSvc := &ClusterService{store: fallbackStore}
	ctx := model.WithUser(context.Background(), model.UserContext{UserID: "u-restricted"})
	res, err := fallbackSvc.List(ctx, model.ClusterQuery{Page: 4, PageSize: 20})
	if err != nil {
		t.Fatalf("fallbackSvc.List failed: %v", err)
	}
	if res.Total != 63 || res.Summary.TotalClusters != 63 || len(res.Items) != 3 {
		t.Fatalf("expected all 63 allowed clusters with 3 items on page 4, got total=%d summary=%d len=%d", res.Total, res.Summary.TotalClusters, len(res.Items))
	}

	// 2. Scoped DB store receives AllowedClusterIDs pushdown directly.
	scopedStore := &pagedScopeClusterStore{
		stubScopeStore: stubScopeStore{unrestricted: false, userRules: rules},
		all:            all,
		scoped:         true,
	}
	scopedSvc := &ClusterService{store: scopedStore}
	res2, err := scopedSvc.List(ctx, model.ClusterQuery{Page: 4, PageSize: 20})
	if err != nil {
		t.Fatalf("scopedSvc.List failed: %v", err)
	}
	if !scopedStore.lastQuery.FilterAllowedIDs || len(scopedStore.lastQuery.AllowedClusterIDs) != 63 || !slices.Contains(scopedStore.lastQuery.AllowedClusterIDs, "c-124") {
		t.Fatalf("expected FilterAllowedIDs pushdown with 63 cluster IDs, got %+v", scopedStore.lastQuery)
	}
	if res2.Total != 63 || len(res2.Items) != 3 {
		t.Fatalf("expected 63 total and 3 items on page 4 from scoped pushdown, got total=%d len=%d", res2.Total, len(res2.Items))
	}
}
