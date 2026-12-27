package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"aero-kube/internal/database"
	"aero-kube/internal/model"
)

// 扩展资源目录仓储哨兵错误。
var (
	ErrResourceCatalogNotFound = errors.New("extended resource definition not found")
	ErrResourceCatalogConflict = errors.New("extended resource definition conflict")
)

const resourceCatalogCols = `id, resource_key, match_type, display_name, display_name_zh, short_name, category, vendor, unit, value_format, display_mode, color_tone, quota_key, node_label_keys, description, sort_order, builtin, enabled, version, created_at, updated_at`

// ResourceCatalogRepository 封装 extended_resource_definitions 表的持久化操作。
type ResourceCatalogRepository struct{ pool *database.DB }

// NewResourceCatalogRepository 创建扩展资源目录仓储实例。
func NewResourceCatalogRepository(pool *database.DB) *ResourceCatalogRepository {
	return &ResourceCatalogRepository{pool: pool}
}

func scanResourceDef(row database.Row) (model.ExtendedResourceDefinition, error) {
	var d model.ExtendedResourceDefinition
	err := row.Scan(
		&d.ID, &d.ResourceKey, &d.MatchType, &d.DisplayName, &d.DisplayNameZh, &d.ShortName,
		&d.Category, &d.Vendor, &d.Unit, &d.ValueFormat, &d.DisplayMode, &d.ColorTone,
		&d.QuotaKey, database.ScanStringSlice(&d.NodeLabelKeys), &d.Description, &d.SortOrder, &d.Builtin, &d.Enabled,
		&d.Version, database.ScanTime(&d.CreatedAt), database.ScanTime(&d.UpdatedAt),
	)
	if d.NodeLabelKeys == nil {
		d.NodeLabelKeys = []string{}
	}
	return d, err
}

func mapResourceCatalogErr(err error) error {
	if err == nil {
		return nil
	}
	if database.IsUniqueViolation(err) {
		return ErrResourceCatalogConflict
	}
	return err
}

// List 查询扩展资源配置记录，支持按分类、启用状态与关键词筛选。
func (r *ResourceCatalogRepository) List(ctx context.Context, q model.ExtendedResourceQuery) ([]model.ExtendedResourceDefinition, error) {
	if r == nil || r.pool == nil {
		return nil, errNilPool
	}
	where := make([]string, 0, 3)
	args := make([]any, 0, 3)
	if cat := strings.TrimSpace(q.Category); cat != "" {
		args = append(args, cat)
		where = append(where, fmt.Sprintf("category = $%d", len(args)))
	}
	if q.Enabled != nil {
		args = append(args, *q.Enabled)
		where = append(where, fmt.Sprintf("enabled = $%d", len(args)))
	}
	if s := strings.TrimSpace(q.Search); s != "" {
		args = append(args, "%"+strings.ToLower(s)+"%")
		idx := len(args)
		where = append(where, fmt.Sprintf("(LOWER(resource_key) LIKE $%d OR LOWER(display_name) LIKE $%d OR LOWER(display_name_zh) LIKE $%d OR LOWER(short_name) LIKE $%d OR LOWER(vendor) LIKE $%d)", idx, idx, idx, idx, idx))
	}
	sqlStr := "SELECT " + resourceCatalogCols + " FROM extended_resource_definitions"
	if len(where) > 0 {
		sqlStr += " WHERE " + strings.Join(where, " AND ")
	}
	sqlStr += " ORDER BY sort_order ASC, resource_key ASC"
	return queryRows(ctx, r.pool, sqlStr, scanResourceDef, args...)
}

// GetByID 根据 ID 查询单条扩展资源配置记录。
func (r *ResourceCatalogRepository) GetByID(ctx context.Context, id string) (model.ExtendedResourceDefinition, error) {
	if r == nil || r.pool == nil {
		return model.ExtendedResourceDefinition{}, errNilPool
	}
	return queryOne(ctx, r.pool, "SELECT "+resourceCatalogCols+" FROM extended_resource_definitions WHERE id = $1", scanResourceDef, ErrResourceCatalogNotFound, id)
}

// Create 新增扩展资源配置记录并写入审计日志。
func (r *ResourceCatalogRepository) Create(ctx context.Context, def model.ExtendedResourceDefinition, auditDetails map[string]any) (model.ExtendedResourceDefinition, error) {
	if r == nil || r.pool == nil {
		return model.ExtendedResourceDefinition{}, errNilPool
	}
	return withTx(ctx, r.pool, func(tx *database.Tx) (model.ExtendedResourceDefinition, error) {
		now := dbTime(tx, time.Now().UTC())
		created, err := queryOne(ctx, tx, `
			INSERT INTO extended_resource_definitions (
				id, resource_key, match_type, display_name, display_name_zh, short_name,
				category, vendor, unit, value_format, display_mode, color_tone,
				quota_key, node_label_keys, description, sort_order, builtin, enabled, version, created_at, updated_at
			) VALUES (
				$1, $2, $3, $4, $5, $6,
				$7, $8, $9, $10, $11, $12,
				$13, $14, $15, $16, $17, $18, 1, $19, $19
			) RETURNING `+resourceCatalogCols,
			scanResourceDef, nil,
			def.ID, def.ResourceKey, def.MatchType, def.DisplayName, def.DisplayNameZh, def.ShortName,
			def.Category, def.Vendor, def.Unit, def.ValueFormat, def.DisplayMode, def.ColorTone,
			def.QuotaKey, tx.Dialect().EncodeStringSlice(def.NodeLabelKeys), def.Description, def.SortOrder, def.Builtin, def.Enabled, now,
		)
		if err != nil {
			return model.ExtendedResourceDefinition{}, mapResourceCatalogErr(err)
		}
		if auditDetails != nil {
			_ = insertAuditExec(ctx, tx, "settings.resources.create", created.ResourceKey, auditDetails)
		}
		return created, nil
	})
}

// Update 按乐观锁 version 更新扩展资源配置记录并写入审计日志。
func (r *ResourceCatalogRepository) Update(ctx context.Context, def model.ExtendedResourceDefinition, expectedVersion int, auditDetails map[string]any) (model.ExtendedResourceDefinition, error) {
	if r == nil || r.pool == nil {
		return model.ExtendedResourceDefinition{}, errNilPool
	}
	return withTx(ctx, r.pool, func(tx *database.Tx) (model.ExtendedResourceDefinition, error) {
		now := dbTime(tx, time.Now().UTC())
		updated, err := queryOne(ctx, tx, `
			UPDATE extended_resource_definitions
			SET resource_key = $2,
				match_type = $3,
				display_name = $4,
				display_name_zh = $5,
				short_name = $6,
				category = $7,
				vendor = $8,
				unit = $9,
				value_format = $10,
				display_mode = $11,
				color_tone = $12,
				quota_key = $13,
				node_label_keys = $14,
				description = $15,
				sort_order = $16,
				enabled = $17,
				version = version + 1,
				updated_at = $19
			WHERE id = $1 AND version = $18
			RETURNING `+resourceCatalogCols,
			scanResourceDef, ErrResourceCatalogNotFound,
			def.ID, def.ResourceKey, def.MatchType, def.DisplayName, def.DisplayNameZh, def.ShortName,
			def.Category, def.Vendor, def.Unit, def.ValueFormat, def.DisplayMode, def.ColorTone,
			def.QuotaKey, tx.Dialect().EncodeStringSlice(def.NodeLabelKeys), def.Description, def.SortOrder, def.Enabled, expectedVersion, now,
		)
		if err != nil {
			if errors.Is(err, ErrResourceCatalogNotFound) {
				var exists bool
				if chkErr := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM extended_resource_definitions WHERE id = $1)", def.ID).Scan(&exists); chkErr == nil && exists {
					return model.ExtendedResourceDefinition{}, ErrResourceCatalogConflict
				}
				return model.ExtendedResourceDefinition{}, ErrResourceCatalogNotFound
			}
			return model.ExtendedResourceDefinition{}, mapResourceCatalogErr(err)
		}
		if auditDetails != nil {
			_ = insertAuditExec(ctx, tx, "settings.resources.update", updated.ResourceKey, auditDetails)
		}
		return updated, nil
	})
}

// Delete 删除自定义扩展资源配置记录（内置记录不允许删除）。
func (r *ResourceCatalogRepository) Delete(ctx context.Context, id string, auditDetails map[string]any) error {
	if r == nil || r.pool == nil {
		return errNilPool
	}
	_, err := withTx(ctx, r.pool, func(tx *database.Tx) (struct{}, error) {
		var resourceKey string
		if err := tx.QueryRowContext(ctx, "DELETE FROM extended_resource_definitions WHERE id = $1 AND builtin = false RETURNING resource_key", id).Scan(&resourceKey); err != nil {
			if database.IsNotFound(err) {
				return struct{}{}, ErrResourceCatalogNotFound
			}
			return struct{}{}, err
		}
		if auditDetails != nil {
			_ = insertAuditExec(ctx, tx, "settings.resources.delete", resourceKey, auditDetails)
		}
		return struct{}{}, nil
	})
	return err
}

// UpsertBuiltins 批量恢复或补齐全部内置扩展资源定义。
func (r *ResourceCatalogRepository) UpsertBuiltins(ctx context.Context, defs []model.ExtendedResourceDefinition, auditDetails map[string]any) (int, error) {
	if r == nil || r.pool == nil {
		return 0, errNilPool
	}
	return withTx(ctx, r.pool, func(tx *database.Tx) (int, error) {
		restored := 0
		now := dbTime(tx, time.Now().UTC())
		for _, d := range defs {
			res, err := tx.ExecContext(ctx, `
				INSERT INTO extended_resource_definitions (
					id, resource_key, match_type, display_name, display_name_zh, short_name,
					category, vendor, unit, value_format, display_mode, color_tone,
					quota_key, node_label_keys, description, sort_order, builtin, enabled, version, created_at, updated_at
				) VALUES (
					$1, $2, $3, $4, $5, $6,
					$7, $8, $9, $10, $11, $12,
					$13, $14, $15, $16, true, true, 1, $17, $17
				)
				ON CONFLICT (id) DO UPDATE SET
					resource_key = EXCLUDED.resource_key,
					match_type = EXCLUDED.match_type,
					display_name = EXCLUDED.display_name,
					display_name_zh = EXCLUDED.display_name_zh,
					short_name = EXCLUDED.short_name,
					category = EXCLUDED.category,
					vendor = EXCLUDED.vendor,
					unit = EXCLUDED.unit,
					value_format = EXCLUDED.value_format,
					display_mode = EXCLUDED.display_mode,
					color_tone = EXCLUDED.color_tone,
					quota_key = EXCLUDED.quota_key,
					node_label_keys = EXCLUDED.node_label_keys,
					description = EXCLUDED.description,
					sort_order = EXCLUDED.sort_order,
					builtin = true,
					enabled = true,
					version = extended_resource_definitions.version + 1,
					updated_at = $17`,
				d.ID, d.ResourceKey, d.MatchType, d.DisplayName, d.DisplayNameZh, d.ShortName,
				d.Category, d.Vendor, d.Unit, d.ValueFormat, d.DisplayMode, d.ColorTone,
				d.QuotaKey, tx.Dialect().EncodeStringSlice(d.NodeLabelKeys), d.Description, d.SortOrder, now,
			)
			if err != nil {
				return 0, mapResourceCatalogErr(err)
			}
			if affected, err := res.RowsAffected(); err == nil && affected > 0 {
				restored++
			}
		}
		if auditDetails != nil {
			_ = insertAuditExec(ctx, tx, "settings.resources.reset_builtins", "builtins", auditDetails)
		}
		return restored, nil
	})
}
