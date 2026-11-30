package repository

import "context"

// ChangeRoleMembers 在 Write 事务中增减指定角色成员，并更新角色及用户版本。
func (repo *RBACRepository) ChangeRoleMembers(ctx context.Context, id string, users []string, add bool) error {
	statement := "DELETE FROM rbac_user_roles WHERE role_id=$1 AND user_id=ANY($2::text[]::uuid[])"
	if add {
		statement = "INSERT INTO rbac_user_roles(role_id,user_id) SELECT $1,unnest($2::text[]::uuid[])"
	}
	if _, err := repo.db.Exec(ctx, statement, id, users); err != nil {
		return rbacError(err)
	}
	if _, err := repo.db.Exec(ctx,
		"UPDATE rbac_users SET version=version+1,updated_at=now() WHERE id=ANY($1::text[]::uuid[])", users); err != nil {
		return err
	}
	_, err := repo.db.Exec(ctx, "UPDATE rbac_roles SET version=version+1,updated_at=now() WHERE id=$1", id)
	return err
}
