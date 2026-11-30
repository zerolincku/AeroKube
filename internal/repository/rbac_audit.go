package repository

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

func auditIdentity(snapshot json.RawMessage) json.RawMessage {
	var fields map[string]json.RawMessage
	if json.Unmarshal(snapshot, &fields) != nil {
		return nil
	}
	for _, key := range []string{"user", "resource"} {
		if nested := fields[key]; len(nested) > 0 {
			return auditIdentity(nested)
		}
	}
	if len(fields["id"]) == 0 {
		return nil
	}
	identity := map[string]json.RawMessage{}
	for _, key := range []string{"id", "username", "display_name", "code", "name"} {
		if value, ok := fields[key]; ok {
			identity[key] = value
		}
	}
	payload, _ := json.Marshal(identity)
	return payload
}

func (repo *RBACRepository) auditUser(ctx context.Context, id string) (json.RawMessage, error) {
	var identifier pgtype.UUID
	if err := identifier.Scan(id); err != nil || !identifier.Valid {
		return nil, nil
	}
	var snapshot json.RawMessage
	err := repo.db.QueryRow(ctx, "SELECT jsonb_build_object('id',id,'username',username,'display_name',display_name) FROM rbac_users WHERE id=$1::uuid", identifier).Scan(&snapshot)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return snapshot, err
}

func (repo *RBACRepository) auditIdentities(ctx context.Context, actor, action, target string, data map[string]json.RawMessage, actorSnapshot json.RawMessage) error {
	var err error
	targetSnapshot := auditIdentity(data["before"])
	if len(targetSnapshot) == 0 {
		targetSnapshot = auditIdentity(data["after"])
	}
	if len(targetSnapshot) == 0 && (strings.HasPrefix(action, "auth.") || strings.HasPrefix(action, "users.") || action == "bootstrap") {
		targetSnapshot, err = repo.auditUser(ctx, target)
		if err != nil {
			return err
		}
	}
	if actor == target && len(targetSnapshot) > 0 {
		actorSnapshot = targetSnapshot
	}
	data["actor_snapshot"] = actorSnapshot
	data["target_snapshot"] = targetSnapshot
	return nil
}

// AuditBatch 在调用方事务中复用操作人快照，写入每个目标的独立审计。
func (repo *RBACRepository) AuditBatch(ctx context.Context, actor, action string, targets []string, details []map[string]any) error {
	if len(targets) != len(details) {
		return errors.New("audit targets and details must have equal length")
	}
	snapshot, err := repo.auditUser(ctx, actor)
	if err != nil {
		return err
	}
	for index, target := range targets {
		if err := repo.audit(ctx, actor, action, target, snapshot, details[index]); err != nil {
			return err
		}
	}
	return nil
}
