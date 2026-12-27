package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"

	"aero-kube/internal/database"
)

type auditTestDB struct {
	lookups  int
	payloads []json.RawMessage
}

type auditTestRow struct{}

func (auditTestRow) Scan(values ...any) error {
	*values[0].(*string) = "11111111-1111-4111-8111-111111111111"
	*values[1].(*string) = "operator"
	*values[2].(*string) = "Operator"
	return nil
}

type auditTestResult struct{}

func (auditTestResult) LastInsertId() (int64, error) { return 1, nil }
func (auditTestResult) RowsAffected() (int64, error) { return 1, nil }

func (db *auditTestDB) Dialect() database.Dialect {
	return database.NewDialect(database.DriverSQLite)
}

func (db *auditTestDB) QueryRowContext(context.Context, string, ...any) database.Row {
	db.lookups++
	return auditTestRow{}
}

func (db *auditTestDB) ExecContext(_ context.Context, _ string, args ...any) (sql.Result, error) {
	db.payloads = append(db.payloads, json.RawMessage(args[5].(string)))
	return auditTestResult{}, nil
}

func (*auditTestDB) QueryContext(context.Context, string, ...any) (*sql.Rows, error) {
	return nil, errors.New("unexpected query")
}

func TestAuditBatchReusesActorWithoutReplacingSelfSnapshot(t *testing.T) {
	db := &auditTestDB{}
	repo := &RBACRepository{db: db}
	actor := "11111111-1111-4111-8111-111111111111"
	targets := []string{actor, "22222222-2222-4222-8222-222222222222"}
	details := make([]map[string]any, len(targets))
	for index, target := range targets {
		details[index] = map[string]any{"before": map[string]any{"id": target, "username": "historical"}}
	}
	if err := repo.AuditBatch(t.Context(), actor, "users.bindings.replace", targets, details); err != nil {
		t.Fatal(err)
	}
	if db.lookups != 1 || len(db.payloads) != 2 {
		t.Fatalf("lookups=%d writes=%d", db.lookups, len(db.payloads))
	}
	for index, payload := range db.payloads {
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
	db := &auditTestDB{}
	repo := &RBACRepository{db: db}
	for _, identifier := range []string{"", "not-a-user-id"} {
		snapshot, err := repo.auditUser(t.Context(), identifier)
		if err != nil || snapshot != nil {
			t.Fatalf("snapshot=%s err=%v", snapshot, err)
		}
	}
	if db.lookups != 0 {
		t.Fatal("invalid identifiers reached database")
	}
}
