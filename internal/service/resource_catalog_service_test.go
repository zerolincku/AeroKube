package service

import (
	"context"
	"slices"
	"strings"
	"testing"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
)

type memoryResourceCatalogStore struct {
	items map[string]model.ExtendedResourceDefinition
}

func newMemoryResourceCatalogStore() *memoryResourceCatalogStore {
	m := &memoryResourceCatalogStore{items: make(map[string]model.ExtendedResourceDefinition)}
	for _, d := range model.BuiltinExtendedResourceDefinitions() {
		m.items[d.ID] = d
	}
	return m
}

func (m *memoryResourceCatalogStore) List(_ context.Context, q model.ExtendedResourceQuery) ([]model.ExtendedResourceDefinition, error) {
	out := make([]model.ExtendedResourceDefinition, 0, len(m.items))
	for _, d := range m.items {
		if q.Category != "" && d.Category != q.Category {
			continue
		}
		if q.Enabled != nil && d.Enabled != *q.Enabled {
			continue
		}
		if q.Search != "" {
			s := strings.ToLower(q.Search)
			if !strings.Contains(strings.ToLower(d.ResourceKey), s) &&
				!strings.Contains(strings.ToLower(d.DisplayName), s) &&
				!strings.Contains(strings.ToLower(d.DisplayNameZh), s) {
				continue
			}
		}
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b model.ExtendedResourceDefinition) int {
		if a.SortOrder != b.SortOrder {
			return a.SortOrder - b.SortOrder
		}
		return strings.Compare(a.ResourceKey, b.ResourceKey)
	})
	return out, nil
}

func (m *memoryResourceCatalogStore) GetByID(_ context.Context, id string) (model.ExtendedResourceDefinition, error) {
	d, ok := m.items[id]
	if !ok {
		return model.ExtendedResourceDefinition{}, repository.ErrResourceCatalogNotFound
	}
	return d, nil
}

func (m *memoryResourceCatalogStore) Create(_ context.Context, def model.ExtendedResourceDefinition, _ map[string]any) (model.ExtendedResourceDefinition, error) {
	for _, cur := range m.items {
		if cur.ResourceKey == def.ResourceKey {
			return model.ExtendedResourceDefinition{}, repository.ErrResourceCatalogConflict
		}
	}
	def.Version = 1
	m.items[def.ID] = def
	return def, nil
}

func (m *memoryResourceCatalogStore) Update(_ context.Context, def model.ExtendedResourceDefinition, expectedVersion int, _ map[string]any) (model.ExtendedResourceDefinition, error) {
	cur, ok := m.items[def.ID]
	if !ok {
		return model.ExtendedResourceDefinition{}, repository.ErrResourceCatalogNotFound
	}
	if cur.Version != expectedVersion {
		return model.ExtendedResourceDefinition{}, repository.ErrResourceCatalogConflict
	}
	for id, other := range m.items {
		if id != def.ID && other.ResourceKey == def.ResourceKey {
			return model.ExtendedResourceDefinition{}, repository.ErrResourceCatalogConflict
		}
	}
	def.Version = cur.Version + 1
	m.items[def.ID] = def
	return def, nil
}

func (m *memoryResourceCatalogStore) Delete(_ context.Context, id string, _ map[string]any) error {
	cur, ok := m.items[id]
	if !ok || cur.Builtin {
		return repository.ErrResourceCatalogNotFound
	}
	delete(m.items, id)
	return nil
}

func (m *memoryResourceCatalogStore) UpsertBuiltins(_ context.Context, defs []model.ExtendedResourceDefinition, _ map[string]any) (int, error) {
	for _, d := range defs {
		cur, exists := m.items[d.ID]
		if exists {
			d.Version = cur.Version + 1
		}
		m.items[d.ID] = d
	}
	return len(defs), nil
}

func TestResourceCatalogServiceCRUDAndProtection(t *testing.T) {
	ctx := context.Background()
	svc := NewResourceCatalogService(newMemoryResourceCatalogStore())

	// Builtin seeds should be comprehensive across categories.
	all, err := svc.List(ctx, model.ExtendedResourceQuery{})
	if err != nil {
		t.Fatalf("List failed: %v", err)
	}
	if len(all) < 40 {
		t.Fatalf("expected >=40 builtin definitions, got %d", len(all))
	}

	// Category filter
	nets, err := svc.List(ctx, model.ExtendedResourceQuery{Category: model.ExtResourceCategoryNetwork})
	if err != nil || len(nets) < 10 {
		t.Fatalf("expected >=10 network definitions, got %d (err=%v)", len(nets), err)
	}

	// Create custom resource
	created, err := svc.Create(ctx, model.CreateExtendedResourceInput{
		ResourceKey:   "example.com/npu",
		DisplayName:   "Example NPU",
		DisplayNameZh: "示例 NPU",
		Category:      model.ExtResourceCategoryAccelerator,
		Vendor:        "example",
		Unit:          "Card",
		NodeLabelKeys: []string{"example.com/npu.model", "example.com/npu.model"},
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if created.QuotaKey != "requests.example.com/npu" || created.ShortName != "npu" || len(created.NodeLabelKeys) != 1 {
		t.Fatalf("unexpected defaults: %+v", created)
	}

	// Duplicate key rejected
	if _, err := svc.Create(ctx, model.CreateExtendedResourceInput{
		ResourceKey: "example.com/npu",
		DisplayName: "Dup",
		Category:    model.ExtResourceCategoryAccelerator,
	}); err == nil {
		t.Fatal("expected duplicate resource_key conflict")
	}

	// Update with optimistic lock
	newName := "Example NPU v2"
	updated, err := svc.Update(ctx, created.ID, model.UpdateExtendedResourceInput{
		DisplayName: &newName,
		Version:     created.Version,
	})
	if err != nil || updated.DisplayName != newName || updated.Version != 2 {
		t.Fatalf("Update failed: updated=%+v err=%v", updated, err)
	}

	// Stale version conflict
	if _, err := svc.Update(ctx, created.ID, model.UpdateExtendedResourceInput{
		DisplayName: &newName,
		Version:     1,
	}); err == nil {
		t.Fatal("expected version conflict")
	}

	// Builtin cannot be deleted or have resource_key changed
	if err := svc.Delete(ctx, "builtin-nvidia-gpu"); err == nil {
		t.Fatal("expected builtin delete to be rejected")
	}
	otherKey := "nvidia.com/other"
	if _, err := svc.Update(ctx, "builtin-nvidia-gpu", model.UpdateExtendedResourceInput{
		ResourceKey: &otherKey,
		Version:     1,
	}); err == nil {
		t.Fatal("expected builtin resource_key change to be rejected")
	}

	// Builtin CAN be disabled and restored via ResetBuiltins
	disabled := false
	patchedBuiltin, err := svc.Update(ctx, "builtin-nvidia-gpu", model.UpdateExtendedResourceInput{
		Enabled: &disabled,
		Version: 1,
	})
	if err != nil || patchedBuiltin.Enabled {
		t.Fatalf("expected builtin disable to succeed, got %+v err=%v", patchedBuiltin, err)
	}
	resetRes, err := svc.ResetBuiltins(ctx)
	if err != nil || resetRes.RestoredCount < 40 {
		t.Fatalf("ResetBuiltins failed: %+v err=%v", resetRes, err)
	}
	restoredGPU, err := svc.Get(ctx, "builtin-nvidia-gpu")
	if err != nil || !restoredGPU.Enabled {
		t.Fatalf("expected builtin-nvidia-gpu to be re-enabled after reset: %+v err=%v", restoredGPU, err)
	}

	// Delete custom record succeeds
	if err := svc.Delete(ctx, created.ID); err != nil {
		t.Fatalf("Delete custom failed: %v", err)
	}
}
