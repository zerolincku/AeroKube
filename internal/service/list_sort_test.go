package service

import (
	"testing"
	"time"

	"aero-kube/internal/model"
)

func TestSortAndPaginateGlobalOrder(t *testing.T) {
	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)

	pods := []model.PodItem{
		{Name: "web-10", Restarts: 1, CreatedAt: t2},
		{Name: "web-2", Restarts: 50, CreatedAt: t1},
		{Name: "web-1", Restarts: 5, CreatedAt: t3},
	}

	// Cross-page global sort by restarts desc: page 1 (size 1) must return web-2 (restarts=50)
	p1 := paginateSortedItems(append([]model.PodItem(nil), pods...), 1, 1, 20, "restarts", "desc")
	if len(p1.Items) != 1 || p1.Items[0].Name != "web-2" || p1.Items[0].Restarts != 50 {
		t.Fatalf("expected web-2 on page 1 sorted by restarts desc, got %+v", p1.Items)
	}

	// Natural numeric sort by name asc: web-1 < web-2 < web-10
	byName := paginateSortedItems(append([]model.PodItem(nil), pods...), 1, 10, 20, "name", "asc")
	if byName.Items[0].Name != "web-1" || byName.Items[1].Name != "web-2" || byName.Items[2].Name != "web-10" {
		t.Fatalf("expected natural name order, got %+v", byName.Items)
	}

	// Time sort desc: t3 > t2 > t1
	byTime := paginateSortedItems(append([]model.PodItem(nil), pods...), 1, 10, 20, "created_at", "desc")
	if byTime.Items[0].Name != "web-1" || byTime.Items[2].Name != "web-2" {
		t.Fatalf("expected created_at desc order, got %+v", byTime.Items)
	}

	// Quantity sort on PVC capacity: 500Mi < 2Gi < 10Gi
	pvcs := []model.PVCItem{
		{Name: "pvc-c", Capacity: "10Gi"},
		{Name: "pvc-a", Capacity: "500Mi"},
		{Name: "pvc-b", Capacity: "2Gi"},
	}
	byCap := paginateSortedItems(pvcs, 1, 10, 20, "capacity", "asc")
	if byCap.Items[0].Capacity != "500Mi" || byCap.Items[1].Capacity != "2Gi" || byCap.Items[2].Capacity != "10Gi" {
		t.Fatalf("expected quantity capacity sort, got %+v", byCap.Items)
	}

	// Unknown/invalid field is a safe no-op
	noop := paginateSortedItems(append([]model.PodItem(nil), pods...), 1, 10, 20, "nonexistent_field", "desc")
	if noop.Items[0].Name != "web-10" {
		t.Fatalf("expected unknown sort key to preserve order, got %+v", noop.Items)
	}
}
