package repository

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type auditTestDB struct {
	lookups  int
	payloads []json.RawMessage
}

type auditTestRow struct{}

func (auditTestRow) Scan(values ...any) error {
	*values[0].(*json.RawMessage) = json.RawMessage(`{"id":"11111111-1111-4111-8111-111111111111","username":"operator"}`)
	return nil
}

func (database *auditTestDB) QueryRow(context.Context, string, ...any) pgx.Row {
	database.lookups++
	return auditTestRow{}
}

func (database *auditTestDB) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	database.payloads = append(database.payloads, args[4].([]byte))
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func (*auditTestDB) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return nil, errors.New("unexpected query")
}

func TestAuditBatchReusesActorWithoutReplacingSelfSnapshot(t *testing.T) {
	database := &auditTestDB{}
	repo := &RBACRepository{db: database}
	actor := "11111111-1111-4111-8111-111111111111"
	targets := []string{actor, "22222222-2222-4222-8222-222222222222"}
	details := make([]map[string]any, len(targets))
	for index, target := range targets {
		details[index] = map[string]any{"before": map[string]any{"id": target, "username": "historical"}}
	}
	if err := repo.AuditBatch(t.Context(), actor, "users.bindings.replace", targets, details); err != nil {
		t.Fatal(err)
	}
	if database.lookups != 1 || len(database.payloads) != 2 {
		t.Fatalf("lookups=%d writes=%d", database.lookups, len(database.payloads))
	}
	for index, payload := range database.payloads {
		var value struct {
			Actor struct {
				Username string `json:"username"`
			} `json:"actor_snapshot"`
		}
		if err := json.Unmarshal(payload, &value); err != nil {
			t.Fatal(err)
		}
		expected := "operator"
		if index == 0 {
			expected = "historical"
		}
		if value.Actor.Username != expected {
			t.Fatalf("unexpected actor snapshot: %s", payload)
		}
	}
}

func TestAuditUserSkipsNonUserIdentifiers(t *testing.T) {
	database := &auditTestDB{}
	repo := &RBACRepository{db: database}
	for _, identifier := range []string{"", "not-a-user-id"} {
		snapshot, err := repo.auditUser(t.Context(), identifier)
		if err != nil || snapshot != nil {
			t.Fatalf("snapshot=%s err=%v", snapshot, err)
		}
	}
	if database.lookups != 0 {
		t.Fatal("invalid identifiers reached database")
	}
}
