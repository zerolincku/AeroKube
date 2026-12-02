package service

import (
	"testing"

	"aero-kube/internal/model"
	"aero-kube/pkg/kubeclient"
)

func TestBuildUserDataScope_SuperAdminAndEmptyUnrestricted(t *testing.T) {
	superScope := BuildUserDataScope(true, []model.RoleClusterScope{
		{ClusterID: "c1", Namespace: "default", AccessLevel: "read"},
	})
	if !superScope.Unrestricted {
		t.Fatalf("expected superadmin scope to be unrestricted")
	}
	if !superScope.CanWriteCluster("any-cluster") || !superScope.CanWriteNamespace("any-cluster", "kube-system") {
		t.Fatalf("expected superadmin to have full cluster/namespace access")
	}

	emptyScope := BuildUserDataScope(false, nil)
	if !emptyScope.Unrestricted {
		t.Fatalf("expected user with no scope rules to remain unrestricted for backward compatibility")
	}
	if !emptyScope.CanReadCluster("c1") || !emptyScope.CanWriteCluster("c1") {
		t.Fatalf("expected unrestricted scope to allow cluster read/write")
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
