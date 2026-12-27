package repository_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"aero-kube/internal/config"
	"aero-kube/internal/database"
	"aero-kube/internal/model"
	"aero-kube/internal/repository"
)

func openTestSQLiteDB(t *testing.T) *database.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := database.Open(t.Context(), config.DatabaseConfig{Driver: "sqlite", DSN: dbPath})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := database.RunMigrationsOnDB(db, ""); err != nil {
		_ = db.Close()
		t.Fatalf("migrate sqlite: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func boolPtr(v bool) *bool { return &v }

func TestSQLiteRBACRepositoryLifecycleAndAuditSearch(t *testing.T) {
	ctx := t.Context()
	db := openTestSQLiteDB(t)
	repo := repository.NewRBACRepository(db)

	admin, err := repo.Bootstrap(ctx, model.RBACUserInput{
		Username: "admin", DisplayName: "Root Admin", Enabled: boolPtr(true), MustChangePassword: boolPtr(false),
	}, "hash-admin")
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	if _, err := repo.Bootstrap(ctx, model.RBACUserInput{
		Username: "admin2", Enabled: boolPtr(true), MustChangePassword: boolPtr(false),
	}, "hash-admin2"); !errors.Is(err, repository.ErrRBACConflict) {
		t.Fatalf("second Bootstrap err = %v, want ErrRBACConflict", err)
	}

	// 用户与角色创建、绑定、RESTRICT 保护
	var user model.RBACUser
	var role model.RBACEntry
	if err := repo.Write(ctx, func(txRepo *repository.RBACRepository) error {
		var wErr error
		user, wErr = txRepo.CreateUser(ctx, model.RBACUserInput{
			Username: "alice", DisplayName: "Alice Ops", Enabled: boolPtr(true), MustChangePassword: boolPtr(false),
		}, "hash-alice")
		if wErr != nil {
			return wErr
		}
		role, wErr = txRepo.SaveEntry(ctx, "roles", "", model.RBACEntryInput{
			Code: "ops.viewer", Name: "Ops Viewer", Description: "read-only", Enabled: boolPtr(true),
		})
		if wErr != nil {
			return wErr
		}
		if wErr = txRepo.ReplaceBindings(ctx, "users", user.ID, []string{role.ID}); wErr != nil {
			return wErr
		}
		return txRepo.Audit(ctx, admin.ID, "users.bindings.replace", user.ID, map[string]any{
			"before": map[string]any{"user": user},
			"after":  map[string]any{"user": user, "roles": []model.RBACEntry{role}},
		})
	}); err != nil {
		t.Fatalf("Write user/role/binding/audit: %v", err)
	}

	// 已被用户绑定的角色删除应返回 ErrRBACConflict (FK RESTRICT)
	if err := repo.DeleteEntry(ctx, "roles", role.ID); !errors.Is(err, repository.ErrRBACConflict) {
		t.Fatalf("delete assigned role err = %v, want ErrRBACConflict", err)
	}

	// 登录节流与锁定状态
	for range 5 {
		_, err := repo.Login(ctx, "missing-user", "h", time.Hour, 2, func(string) bool { return false })
		if !errors.Is(err, repository.ErrRBACUnauthorized) {
			t.Fatalf("bad login err = %v, want ErrRBACUnauthorized", err)
		}
	}
	if _, err := repo.Login(ctx, "missing-user", "h", time.Hour, 2, func(string) bool { return true }); !errors.Is(err, repository.ErrRBACThrottled) {
		t.Fatalf("throttled login err = %v, want ErrRBACThrottled", err)
	}
	state, err := repo.LoginState(ctx, "missing-user")
	if err != nil || state.Failures != 5 || state.LockedUntil == nil {
		t.Fatalf("unexpected LoginState: %+v err=%v", state, err)
	}

	// 会话上限淘汰（测试 SQLite LIMIT -1 OFFSET ?）
	var hashes []string
	for i := range 3 {
		sum := sha256.Sum256([]byte(fmt.Sprintf("tok-%d", i)))
		h := hex.EncodeToString(sum[:])
		hashes = append(hashes, h)
		if _, err := repo.Login(ctx, "alice", h, time.Hour, 2, func(string) bool { return true }); err != nil {
			t.Fatalf("login %d: %v", i, err)
		}
	}
	sessions, err := repo.Sessions(ctx, user.ID, hashes[2])
	if err != nil || len(sessions) != 2 {
		t.Fatalf("sessions=%+v err=%v, want 2", sessions, err)
	}
	if _, _, err := repo.SessionUserWithRole(ctx, hashes[0]); !errors.Is(err, repository.ErrRBACNotFound) {
		t.Fatalf("evicted session should be not found, got %v", err)
	}
	if _, roleCode, err := repo.SessionUserWithRole(ctx, hashes[2]); err != nil || roleCode != "ops.viewer" {
		t.Fatalf("active session role=%q err=%v", roleCode, err)
	}
	// RevokeSessions 在 SQLite 下应直接清除全部会话
	if err := repo.RevokeSessions(ctx, user.ID); err != nil {
		t.Fatalf("RevokeSessions: %v", err)
	}
	if sessionsAfter, err := repo.Sessions(ctx, user.ID, ""); err != nil || len(sessionsAfter) != 0 {
		t.Fatalf("expected 0 sessions after RevokeSessions, got %+v err=%v", sessionsAfter, err)
	}

	// Audits 嵌套 JSON 检索（json_tree）：应匹配嵌套值，不得匹配键名或通配符
	for _, kw := range []string{"Alice Ops", "ops.viewer", "Root Admin"} {
		page, err := repo.Audits(ctx, model.RBACQuery{Search: kw, Page: 1, PageSize: 20})
		if err != nil || page.Total == 0 {
			t.Fatalf("audit search %q got total=%d err=%v", kw, page.Total, err)
		}
	}
	for _, kw := range []string{"display_name", "actor_snapshot", "%", "_"} {
		page, err := repo.Audits(ctx, model.RBACQuery{Search: kw, Page: 1, PageSize: 20})
		if err != nil || page.Total != 0 {
			t.Fatalf("audit search %q should not match keys/wildcards, got total=%d err=%v", kw, page.Total, err)
		}
	}

	// 大批量权限 ID 分批 IN 查询（>500 项）
	permIDs := make([]string, 510)
	if err := repo.Write(ctx, func(txRepo *repository.RBACRepository) error {
		for i := range permIDs {
			e, err := txRepo.SaveEntry(ctx, "permissions", "", model.RBACEntryInput{
				Code: fmt.Sprintf("bulk.p.%04d", i), Name: "Bulk", Enabled: boolPtr(true),
			})
			if err != nil {
				return err
			}
			permIDs[i] = e.ID
		}
		return txRepo.ReplaceBindings(ctx, "roles", role.ID, permIDs)
	}); err != nil {
		t.Fatalf("bulk bindings: %v", err)
	}
	entries, err := repo.EntriesByIDs(ctx, "permissions", permIDs)
	if err != nil || len(entries) != 510 {
		t.Fatalf("EntriesByIDs len=%d err=%v", len(entries), err)
	}
	codes, err := repo.AssignedPermissionCodes(ctx, []string{role.ID})
	if err != nil || len(codes) != 510 {
		t.Fatalf("AssignedPermissionCodes len=%d err=%v", len(codes), err)
	}
}

func TestSQLiteClusterAndScopeAndSSHRepository(t *testing.T) {
	ctx := t.Context()
	db := openTestSQLiteDB(t)
	rbacRepo := repository.NewRBACRepository(db)
	clusterRepo := repository.NewClusterRepository(db)

	admin, err := rbacRepo.Bootstrap(ctx, model.RBACUserInput{
		Username: "admin", DisplayName: "Admin", Enabled: boolPtr(true), MustChangePassword: boolPtr(false),
	}, "h")
	if err != nil {
		t.Fatal(err)
	}
	ctx = model.WithUser(ctx, model.UserContext{UserID: admin.ID, Username: admin.Username, Role: "superadmin"})

	c1, err := clusterRepo.Create(ctx, model.Cluster{
		Code: "prod-east", Name: "Prod East", Environment: "prod", Region: "ap-northeast-1",
		Labels: map[string]string{"tier": "core"}, ConnectionMode: "direct",
		APIServerURL: "https://k8s.example.com:6443", KubeconfigEncrypted: []byte("cipher-1"),
		ClusterUID: "uid-1", Enabled: true, Status: "ready", NodeCount: 3, NodeReadyCount: 3, PodCount: 40,
		CreatedBy: &admin.ID,
	}, map[string]any{"op": "create"})
	if err != nil {
		t.Fatalf("Create cluster: %v", err)
	}
	// 无效 cluster code CHECK 约束
	if _, err := clusterRepo.Create(ctx, model.Cluster{
		Code: "BAD_CODE", Name: "Bad", Environment: "dev", ConnectionMode: "direct",
		APIServerURL: "https://bad", KubeconfigEncrypted: []byte("x"), Enabled: true, Status: "unknown",
	}, nil); !errors.Is(err, repository.ErrClusterInvalid) {
		t.Fatalf("bad code err = %v, want ErrClusterInvalid", err)
	}
	// 乐观锁冲突（验证事务内 resolveMissingOrVersionConflict 无自死锁！）
	if _, err := clusterRepo.UpdateMetadata(ctx, model.Cluster{
		ID: c1.ID, Name: "New Name", Environment: "prod", Enabled: true, Status: "ready",
	}, 99, nil); !errors.Is(err, repository.ErrClusterConflict) {
		t.Fatalf("stale version err = %v, want ErrClusterConflict", err)
	}

	listed, err := clusterRepo.List(ctx, model.ClusterQuery{Search: "EAST", SortBy: "last_synced_at", SortOrder: "asc"})
	if err != nil || listed.Total != 1 || listed.Summary.ReadyClusters != 1 || listed.Summary.TotalNodes != 3 {
		t.Fatalf("List=%+v err=%v", listed, err)
	}

	// ReplaceRoleClusterScopes（验证修复后的 builtin 列名）
	var customRole model.RBACEntry
	if err := rbacRepo.Write(ctx, func(txRepo *repository.RBACRepository) error {
		var wErr error
		customRole, wErr = txRepo.SaveEntry(ctx, "roles", "", model.RBACEntryInput{
			Code: "dev.scoped", Name: "Scoped", Enabled: boolPtr(true),
		})
		return wErr
	}); err != nil {
		t.Fatal(err)
	}
	scopes, err := clusterRepo.ReplaceRoleClusterScopes(ctx, customRole.ID, []model.RoleClusterScopeRuleInput{
		{ClusterID: c1.ID, Namespace: "payments", AccessLevel: "read"},
		{ClusterID: c1.ID, Namespace: "payments", AccessLevel: "write"},
	}, map[string]any{"role": customRole.Code})
	if err != nil || len(scopes) != 1 || scopes[0].AccessLevel != "write" {
		t.Fatalf("ReplaceRoleClusterScopes scopes=%+v err=%v", scopes, err)
	}

	// SSH profile upsert / get / cascade delete on SoftDelete
	if err := clusterRepo.UpsertNodeSSHProfile(ctx, model.NodeSSHProfileRecord{
		ClusterID: c1.ID, NodeName: "node-1", Host: "10.0.0.1", Port: 22, Username: "root",
		AuthType: "password", SecretEncrypted: "enc", HostKeyFingerprint: "SHA256:abc",
	}); err != nil {
		t.Fatal(err)
	}
	prof, err := clusterRepo.GetNodeSSHProfile(ctx, c1.ID, "node-1")
	if err != nil || prof.HostKeyFingerprint != "SHA256:abc" {
		t.Fatalf("GetNodeSSHProfile=%+v err=%v", prof, err)
	}
	if err := clusterRepo.SoftDelete(ctx, c1.ID, c1.Version, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := clusterRepo.GetNodeSSHProfile(ctx, c1.ID, "node-1"); !errors.Is(err, repository.ErrNodeSSHProfileNotFound) {
		t.Fatalf("expected SSH profile removed on soft delete, got %v", err)
	}
}

func TestSQLiteAIRepositoryAndResourceCatalog(t *testing.T) {
	ctx := t.Context()
	db := openTestSQLiteDB(t)
	aiRepo := repository.NewAIRepository(db)
	catRepo := repository.NewResourceCatalogRepository(db)

	// AI 模型单默认唯一约束 + 更新切换默认
	m1, err := aiRepo.CreateModelConfig(ctx, model.AIModelConfig{
		Name: "m1", BaseURL: "https://api.example.com/v1", ModelName: "gpt-4o-mini",
		APIKeyEncrypted: []byte("k1"), Temperature: 0.2, ContextWindow: 128000, IsDefault: true, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	m2, err := aiRepo.CreateModelConfig(ctx, model.AIModelConfig{
		Name: "m2", BaseURL: "https://api.example.com/v1", ModelName: "gpt-4o",
		APIKeyEncrypted: []byte("k2"), Temperature: 0.2, ContextWindow: 128000, IsDefault: true, Enabled: true,
	})
	if err != nil || !m2.IsDefault {
		t.Fatalf("CreateModelConfig m2=%+v err=%v", m2, err)
	}
	gotM1, _ := aiRepo.GetModelConfig(ctx, m1.ID)
	if gotM1.IsDefault {
		t.Fatal("expected m1 default flag cleared")
	}

	// AI Policy + Session + Message + Run + Event + Approval
	pol, err := aiRepo.GetPolicyConfig(ctx)
	if err != nil || pol.ID != "default" {
		t.Fatalf("GetPolicyConfig=%+v err=%v", pol, err)
	}
	sess, err := aiRepo.CreateSession(ctx, model.AISession{
		UserID: "00000000-0000-4000-8000-000000000001", Username: "admin", Title: "Check Pods",
		ExecutionMode: model.AIModeApproval, ModelConfigID: m2.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := aiRepo.AppendMessage(ctx, model.AIMessage{
		SessionID: sess.ID, Role: "user", Content: "status?", ToolCalls: json.RawMessage(`[{"id":"1"}]`),
	}); err != nil {
		t.Fatal(err)
	}
	run, err := aiRepo.CreateRun(ctx, sess.ID, sess.UserID, model.AIModeApproval)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := aiRepo.CreateRun(ctx, sess.ID, sess.UserID, model.AIModeApproval); !errors.Is(err, repository.ErrAIConflict) {
		t.Fatalf("concurrent run err = %v, want ErrAIConflict", err)
	}
	if _, err := aiRepo.AppendRunEvent(ctx, run.ID, 1, "delta", map[string]any{"text": "hi"}); err != nil {
		t.Fatal(err)
	}
	evs, err := aiRepo.ListRunEventsAfter(ctx, run.ID, 0)
	if err != nil || len(evs) != 1 {
		t.Fatalf("ListRunEventsAfter=%+v err=%v", evs, err)
	}
	past := time.Now().UTC().Add(-time.Minute)
	if _, err := aiRepo.CreateApproval(ctx, model.AIApproval{
		SessionID: sess.ID, RunID: run.ID, UserID: sess.UserID, ToolCallID: "tc-1", ToolName: "delete_pod",
		RiskLevel: "destructive", Args: json.RawMessage(`{"pod":"a"}`), ArgsHash: "h1", ExpiresAt: &past,
	}); err != nil {
		t.Fatal(err)
	}
	emptyApproval, err := aiRepo.CreateApproval(ctx, model.AIApproval{
		SessionID: sess.ID, RunID: run.ID, UserID: sess.UserID, ToolCallID: "tc-2", ToolName: "restart_deploy",
		RiskLevel: "write", Args: nil, ArgsHash: "h2",
	})
	if err != nil {
		t.Fatalf("CreateApproval nil Args: %v", err)
	}
	gotApproval, err := aiRepo.GetApproval(ctx, emptyApproval.ID, sess.UserID)
	if err != nil || string(gotApproval.Args) != "{}" {
		t.Fatalf("GetApproval empty Args=%q err=%v, want {}", string(gotApproval.Args), err)
	}
	pending, err := aiRepo.ListPendingApprovals(ctx, sess.UserID)
	if err != nil || len(pending) != 1 || pending[0].ID != emptyApproval.ID {
		t.Fatalf("expired approval should be swept leaving tc-2, got %+v err=%v", pending, err)
	}
	recovered, err := aiRepo.FailOrphanedRunningRuns(ctx)
	if err != nil || recovered != 1 {
		t.Fatalf("FailOrphanedRunningRuns=%d err=%v, want 1", recovered, err)
	}

	// ResourceCatalog：内置 48 条 + 自定义 CRUD + node_label_keys JSON 往返
	defs, err := catRepo.List(ctx, model.ExtendedResourceQuery{})
	if err != nil || len(defs) != 48 {
		t.Fatalf("expected 48 seeded resource defs, got %d err=%v", len(defs), err)
	}
	custom, err := catRepo.Create(ctx, model.ExtendedResourceDefinition{
		ID: "custom-npu", ResourceKey: "example.com/npu", MatchType: "exact",
		DisplayName: "Custom NPU", Category: "accelerator", ValueFormat: "count", DisplayMode: "slot",
		ColorTone: "violet", NodeLabelKeys: []string{"example.com/npu.model", "accelerator"},
		SortOrder: 500, Builtin: false, Enabled: true,
	}, nil)
	if err != nil {
		t.Fatalf("Create resource def: %v", err)
	}
	if !reflect.DeepEqual(custom.NodeLabelKeys, []string{"example.com/npu.model", "accelerator"}) {
		t.Fatalf("unexpected NodeLabelKeys=%#v", custom.NodeLabelKeys)
	}
	if err := catRepo.Delete(ctx, "builtin-nvidia-gpu", nil); !errors.Is(err, repository.ErrResourceCatalogNotFound) {
		t.Fatalf("expected builtin delete rejected, got %v", err)
	}
	if err := catRepo.Delete(ctx, custom.ID, nil); err != nil {
		t.Fatalf("Delete custom resource def: %v", err)
	}
}
