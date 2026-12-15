package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"aero-kube/internal/model"
	"aero-kube/internal/repository"
	"aero-kube/internal/response"

	"github.com/google/uuid"
)

var (
	validResourceKeyRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]{0,190}$`)
	validMatchTypes    = map[string]bool{model.ExtResourceMatchExact: true, model.ExtResourceMatchPrefix: true}
	validCategories    = map[string]bool{
		model.ExtResourceCategoryAccelerator: true,
		model.ExtResourceCategoryNetwork:     true,
		model.ExtResourceCategoryMemory:      true,
		model.ExtResourceCategoryStorage:     true,
		model.ExtResourceCategoryOther:       true,
	}
	validValueFormats = map[string]bool{
		model.ExtResourceFormatCount:     true,
		model.ExtResourceFormatBytes:     true,
		model.ExtResourceFormatMiB:       true,
		model.ExtResourceFormatPercent:   true,
		model.ExtResourceFormatBandwidth: true,
		model.ExtResourceFormatRaw:       true,
	}
	validDisplayModes = map[string]bool{
		model.ExtResourceDisplaySlot:  true,
		model.ExtResourceDisplayBar:   true,
		model.ExtResourceDisplayBadge: true,
	}
	validColorTones = map[string]bool{
		"violet": true, "emerald": true, "sky": true, "amber": true,
		"rose": true, "indigo": true, "cyan": true, "slate": true,
	}
)

// ResourceCatalogStore 定义扩展资源目录服务依赖的仓储接口。
type ResourceCatalogStore interface {
	List(ctx context.Context, q model.ExtendedResourceQuery) ([]model.ExtendedResourceDefinition, error)
	GetByID(ctx context.Context, id string) (model.ExtendedResourceDefinition, error)
	Create(ctx context.Context, def model.ExtendedResourceDefinition, auditDetails map[string]any) (model.ExtendedResourceDefinition, error)
	Update(ctx context.Context, def model.ExtendedResourceDefinition, expectedVersion int, auditDetails map[string]any) (model.ExtendedResourceDefinition, error)
	Delete(ctx context.Context, id string, auditDetails map[string]any) error
	UpsertBuiltins(ctx context.Context, defs []model.ExtendedResourceDefinition, auditDetails map[string]any) (int, error)
}

// ResourceCatalogService 管理平台扩展资源语义与展示配置目录。
type ResourceCatalogService struct {
	store ResourceCatalogStore
}

// NewResourceCatalogService 创建扩展资源目录服务。
func NewResourceCatalogService(store ResourceCatalogStore) *ResourceCatalogService {
	return &ResourceCatalogService{store: store}
}

// List 查询扩展资源配置列表。
func (s *ResourceCatalogService) List(ctx context.Context, q model.ExtendedResourceQuery) ([]model.ExtendedResourceDefinition, error) {
	if cat := strings.TrimSpace(q.Category); cat != "" && !validCategories[cat] {
		return nil, response.BadRequest(fmt.Sprintf("不支持的资源分类: %s", cat), nil)
	}
	if s == nil || s.store == nil {
		return filterBuiltinDefinitions(q), nil
	}
	items, err := s.store.List(ctx, q)
	if err != nil {
		return nil, response.Internal("查询扩展资源目录失败", err)
	}
	return items, nil
}

// Get 获取单条扩展资源配置记录。
func (s *ResourceCatalogService) Get(ctx context.Context, id string) (model.ExtendedResourceDefinition, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return model.ExtendedResourceDefinition{}, response.BadRequest("资源配置 ID 不能为空", nil)
	}
	if s == nil || s.store == nil {
		for _, d := range model.BuiltinExtendedResourceDefinitions() {
			if d.ID == id {
				return d, nil
			}
		}
		return model.ExtendedResourceDefinition{}, response.NotFound("扩展资源配置不存在")
	}
	item, err := s.store.GetByID(ctx, id)
	if err != nil {
		return model.ExtendedResourceDefinition{}, mapResourceCatalogErr(err)
	}
	return item, nil
}

// Create 新增自定义扩展资源配置记录。
func (s *ResourceCatalogService) Create(ctx context.Context, in model.CreateExtendedResourceInput) (model.ExtendedResourceDefinition, error) {
	if s == nil || s.store == nil {
		return model.ExtendedResourceDefinition{}, response.Internal("扩展资源目录存储未初始化", nil)
	}
	def, err := normalizeCreateExtendedResource(in)
	if err != nil {
		return model.ExtendedResourceDefinition{}, err
	}
	def.ID = uuid.NewString()
	def.Builtin = false
	created, err := s.store.Create(ctx, def, map[string]any{
		"resource_key": def.ResourceKey,
		"category":     def.Category,
		"display_name": def.DisplayName,
	})
	if err != nil {
		return model.ExtendedResourceDefinition{}, mapResourceCatalogErr(err)
	}
	return created, nil
}

// Update 更新指定扩展资源配置记录（支持乐观锁 version 校验）。
func (s *ResourceCatalogService) Update(ctx context.Context, id string, in model.UpdateExtendedResourceInput) (model.ExtendedResourceDefinition, error) {
	if s == nil || s.store == nil {
		return model.ExtendedResourceDefinition{}, response.Internal("扩展资源目录存储未初始化", nil)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return model.ExtendedResourceDefinition{}, response.BadRequest("资源配置 ID 不能为空", nil)
	}
	if in.Version < 1 {
		return model.ExtendedResourceDefinition{}, response.BadRequest("version 必须大于 0", nil)
	}
	current, err := s.store.GetByID(ctx, id)
	if err != nil {
		return model.ExtendedResourceDefinition{}, mapResourceCatalogErr(err)
	}
	next := current
	if in.ResourceKey != nil {
		trimmedKey := strings.TrimSpace(*in.ResourceKey)
		if current.Builtin && trimmedKey != current.ResourceKey {
			return model.ExtendedResourceDefinition{}, response.BadRequest("内置扩展资源不允许修改 resource_key", nil)
		}
		next.ResourceKey = trimmedKey
	}
	if in.MatchType != nil {
		trimmed := strings.TrimSpace(*in.MatchType)
		if current.Builtin && trimmed != current.MatchType {
			return model.ExtendedResourceDefinition{}, response.BadRequest("内置扩展资源不允许修改 match_type", nil)
		}
		next.MatchType = trimmed
	}
	if in.DisplayName != nil {
		next.DisplayName = strings.TrimSpace(*in.DisplayName)
	}
	if in.DisplayNameZh != nil {
		next.DisplayNameZh = strings.TrimSpace(*in.DisplayNameZh)
	}
	if in.ShortName != nil {
		next.ShortName = strings.TrimSpace(*in.ShortName)
	}
	if in.Category != nil {
		next.Category = strings.TrimSpace(*in.Category)
	}
	if in.Vendor != nil {
		next.Vendor = strings.TrimSpace(*in.Vendor)
	}
	if in.Unit != nil {
		next.Unit = strings.TrimSpace(*in.Unit)
	}
	if in.ValueFormat != nil {
		next.ValueFormat = strings.TrimSpace(*in.ValueFormat)
	}
	if in.DisplayMode != nil {
		next.DisplayMode = strings.TrimSpace(*in.DisplayMode)
	}
	if in.ColorTone != nil {
		next.ColorTone = strings.TrimSpace(*in.ColorTone)
	}
	if in.QuotaKey != nil {
		next.QuotaKey = strings.TrimSpace(*in.QuotaKey)
	}
	if in.NodeLabelKeys != nil {
		next.NodeLabelKeys = normalizeLabelKeys(in.NodeLabelKeys)
	}
	if in.Description != nil {
		next.Description = strings.TrimSpace(*in.Description)
	}
	if in.SortOrder != nil {
		next.SortOrder = *in.SortOrder
	}
	if in.Enabled != nil {
		next.Enabled = *in.Enabled
	}
	if err := validateExtendedResourceDef(&next); err != nil {
		return model.ExtendedResourceDefinition{}, err
	}
	updated, err := s.store.Update(ctx, next, in.Version, map[string]any{
		"resource_key": next.ResourceKey,
		"category":     next.Category,
		"enabled":      next.Enabled,
	})
	if err != nil {
		return model.ExtendedResourceDefinition{}, mapResourceCatalogErr(err)
	}
	return updated, nil
}

// Delete 删除自定义扩展资源配置记录（内置记录不可删除）。
func (s *ResourceCatalogService) Delete(ctx context.Context, id string) error {
	if s == nil || s.store == nil {
		return response.Internal("扩展资源目录存储未初始化", nil)
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return response.BadRequest("资源配置 ID 不能为空", nil)
	}
	current, err := s.store.GetByID(ctx, id)
	if err != nil {
		return mapResourceCatalogErr(err)
	}
	if current.Builtin {
		return response.BadRequest("内置扩展资源配置不允许删除，可选择禁用", nil)
	}
	if err := s.store.Delete(ctx, id, map[string]any{"resource_key": current.ResourceKey, "display_name": current.DisplayName}); err != nil {
		return mapResourceCatalogErr(err)
	}
	return nil
}

// ResetBuiltins 恢复或补齐全部内置扩展资源配置记录，并返回最新列表。
func (s *ResourceCatalogService) ResetBuiltins(ctx context.Context) (model.ExtendedResourceResetResult, error) {
	if s == nil || s.store == nil {
		defs := model.BuiltinExtendedResourceDefinitions()
		return model.ExtendedResourceResetResult{RestoredCount: len(defs), Items: defs}, nil
	}
	builtins := model.BuiltinExtendedResourceDefinitions()
	restored, err := s.store.UpsertBuiltins(ctx, builtins, map[string]any{"builtin_count": len(builtins)})
	if err != nil {
		return model.ExtendedResourceResetResult{}, mapResourceCatalogErr(err)
	}
	items, err := s.store.List(ctx, model.ExtendedResourceQuery{})
	if err != nil {
		return model.ExtendedResourceResetResult{}, response.Internal("查询扩展资源目录失败", err)
	}
	return model.ExtendedResourceResetResult{RestoredCount: restored, Items: items}, nil
}

func normalizeCreateExtendedResource(in model.CreateExtendedResourceInput) (model.ExtendedResourceDefinition, error) {
	def := model.ExtendedResourceDefinition{
		ResourceKey:   strings.TrimSpace(in.ResourceKey),
		MatchType:     strings.TrimSpace(in.MatchType),
		DisplayName:   strings.TrimSpace(in.DisplayName),
		DisplayNameZh: strings.TrimSpace(in.DisplayNameZh),
		ShortName:     strings.TrimSpace(in.ShortName),
		Category:      strings.TrimSpace(in.Category),
		Vendor:        strings.TrimSpace(in.Vendor),
		Unit:          strings.TrimSpace(in.Unit),
		ValueFormat:   strings.TrimSpace(in.ValueFormat),
		DisplayMode:   strings.TrimSpace(in.DisplayMode),
		ColorTone:     strings.TrimSpace(in.ColorTone),
		QuotaKey:      strings.TrimSpace(in.QuotaKey),
		NodeLabelKeys: normalizeLabelKeys(in.NodeLabelKeys),
		Description:   strings.TrimSpace(in.Description),
		SortOrder:     100,
		Enabled:       true,
	}
	if in.SortOrder != nil {
		def.SortOrder = *in.SortOrder
	}
	if in.Enabled != nil {
		def.Enabled = *in.Enabled
	}
	if def.MatchType == "" {
		if strings.HasSuffix(def.ResourceKey, "/") || strings.HasSuffix(def.ResourceKey, "-") {
			def.MatchType = model.ExtResourceMatchPrefix
		} else {
			def.MatchType = model.ExtResourceMatchExact
		}
	}
	if def.ValueFormat == "" {
		def.ValueFormat = model.ExtResourceFormatCount
	}
	if def.DisplayMode == "" {
		if def.ValueFormat == model.ExtResourceFormatCount {
			def.DisplayMode = model.ExtResourceDisplaySlot
		} else {
			def.DisplayMode = model.ExtResourceDisplayBar
		}
	}
	if def.ColorTone == "" {
		switch def.Category {
		case model.ExtResourceCategoryAccelerator:
			def.ColorTone = "violet"
		case model.ExtResourceCategoryNetwork:
			def.ColorTone = "cyan"
		case model.ExtResourceCategoryMemory:
			def.ColorTone = "emerald"
		case model.ExtResourceCategoryStorage:
			def.ColorTone = "amber"
		default:
			def.ColorTone = "slate"
		}
	}
	if def.ShortName == "" {
		parts := strings.Split(strings.TrimRight(def.ResourceKey, "/-"), "/")
		def.ShortName = parts[len(parts)-1]
		if len(def.ShortName) > 20 {
			def.ShortName = def.ShortName[:20]
		}
	}
	if def.QuotaKey == "" && def.MatchType == model.ExtResourceMatchExact {
		def.QuotaKey = "requests." + def.ResourceKey
	}
	if err := validateExtendedResourceDef(&def); err != nil {
		return model.ExtendedResourceDefinition{}, err
	}
	return def, nil
}

func validateExtendedResourceDef(def *model.ExtendedResourceDefinition) error {
	if def.ResourceKey == "" || !validResourceKeyRe.MatchString(def.ResourceKey) {
		return response.BadRequest("resource_key 格式不合法（仅允许字母、数字及 . _ / -）", nil)
	}
	if def.DisplayName == "" || len(def.DisplayName) > 128 {
		return response.BadRequest("display_name 不能为空且不超过 128 字符", nil)
	}
	if !validMatchTypes[def.MatchType] {
		return response.BadRequest("match_type 仅支持 exact 或 prefix", nil)
	}
	if !validCategories[def.Category] {
		return response.BadRequest("category 仅支持 accelerator、network、memory、storage 或 other", nil)
	}
	if !validValueFormats[def.ValueFormat] {
		return response.BadRequest("value_format 仅支持 count、bytes、mib、percent、bandwidth 或 raw", nil)
	}
	if !validDisplayModes[def.DisplayMode] {
		return response.BadRequest("display_mode 仅支持 slot、bar 或 badge", nil)
	}
	if !validColorTones[def.ColorTone] {
		return response.BadRequest("color_tone 仅支持 violet、emerald、sky、amber、rose、indigo、cyan 或 slate", nil)
	}
	if def.SortOrder < 0 || def.SortOrder > 99999 {
		return response.BadRequest("sort_order 必须在 0 到 99999 之间", nil)
	}
	if def.QuotaKey != "" && !validResourceKeyRe.MatchString(def.QuotaKey) {
		return response.BadRequest("quota_key 格式不合法", nil)
	}
	return nil
}

func normalizeLabelKeys(keys []string) []string {
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		trimmed := strings.TrimSpace(k)
		if trimmed != "" && !slices.Contains(out, trimmed) {
			out = append(out, trimmed)
		}
	}
	return out
}

func filterBuiltinDefinitions(q model.ExtendedResourceQuery) []model.ExtendedResourceDefinition {
	all := model.BuiltinExtendedResourceDefinitions()
	cat := strings.TrimSpace(q.Category)
	search := strings.ToLower(strings.TrimSpace(q.Search))
	out := make([]model.ExtendedResourceDefinition, 0, len(all))
	for _, d := range all {
		if cat != "" && d.Category != cat {
			continue
		}
		if q.Enabled != nil && d.Enabled != *q.Enabled {
			continue
		}
		if search != "" {
			matched := strings.Contains(strings.ToLower(d.ResourceKey), search) ||
				strings.Contains(strings.ToLower(d.DisplayName), search) ||
				strings.Contains(strings.ToLower(d.DisplayNameZh), search) ||
				strings.Contains(strings.ToLower(d.ShortName), search) ||
				strings.Contains(strings.ToLower(d.Vendor), search)
			if !matched {
				continue
			}
		}
		out = append(out, d)
	}
	return out
}

func mapResourceCatalogErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, repository.ErrResourceCatalogNotFound):
		return response.NotFound("扩展资源配置不存在")
	case errors.Is(err, repository.ErrResourceCatalogConflict):
		return response.New(http.StatusConflict, "CONFLICT", "扩展资源配置冲突（resource_key 已存在或版本已过期，请刷新后重试）", err)
	default:
		return response.Internal("扩展资源配置操作失败", err)
	}
}
