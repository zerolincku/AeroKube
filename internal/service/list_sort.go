package service

import (
	"cmp"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"aero-kube/internal/model"

	"k8s.io/apimachinery/pkg/api/resource"
)

type fieldIndexKey struct {
	typ     reflect.Type
	jsonKey string
}

var (
	sortFieldCache sync.Map // map[fieldIndexKey][]int (nil slice means not found)
	timeType       = reflect.TypeOf(time.Time{})
	timePtrType    = reflect.TypeOf((*time.Time)(nil))
	quantityKeys   = map[string]bool{"capacity": true, "restore_size": true}
)

// paginateSortedItems 先按 sortBy/sortOrder 全局稳定排序，再执行分页切片。
func paginateSortedItems[T any](filtered []T, reqPage, reqPageSize, defaultSize int, sortBy, sortOrder string) model.RBACPage[T] {
	sortItems(filtered, sortBy, sortOrder)
	return paginateItems(filtered, reqPage, reqPageSize, defaultSize)
}

// sortItems 按 DTO 的 json 标签名对任意切片执行全局稳定排序（仅允许匹配已导出的 json 字段，防非法字段注入）。
func sortItems[T any](items []T, sortBy, sortOrder string) {
	key := strings.TrimSpace(sortBy)
	if key == "" || len(items) < 2 {
		return
	}
	dir := 1
	if strings.EqualFold(strings.TrimSpace(sortOrder), "desc") {
		dir = -1
	}

	var zero T
	typ := reflect.TypeOf(zero)
	if typ == nil {
		return
	}
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct {
		return
	}

	// 特殊语义键处理（例如 Cluster 禁用态状态排序）
	if typ == reflect.TypeOf(model.Cluster{}) && key == "status" {
		slices.SortStableFunc(items, func(a, b T) int {
			ca := any(a).(model.Cluster)
			cb := any(b).(model.Cluster)
			sa, sb := ca.Status, cb.Status
			if !ca.Enabled {
				sa = "disabled"
			}
			if !cb.Enabled {
				sb = "disabled"
			}
			return compareNatural(sa, sb) * dir
		})
		return
	}

	idx := lookupJSONFieldIndex(typ, key)
	if len(idx) == 0 {
		return
	}
	isQty := quantityKeys[key]

	slices.SortStableFunc(items, func(a, b T) int {
		va := reflect.ValueOf(a)
		vb := reflect.ValueOf(b)
		if va.Kind() == reflect.Pointer {
			if va.IsNil() && vb.IsNil() {
				return 0
			}
			if va.IsNil() {
				return -dir
			}
			if vb.IsNil() {
				return dir
			}
			va, vb = va.Elem(), vb.Elem()
		}
		fa, okA := fieldByIndexSafe(va, idx)
		fb, okB := fieldByIndexSafe(vb, idx)
		if !okA && !okB {
			return 0
		}
		if !okA {
			return -dir
		}
		if !okB {
			return dir
		}
		return compareReflectValues(fa, fb, isQty) * dir
	})
}

func lookupJSONFieldIndex(typ reflect.Type, jsonKey string) []int {
	cacheKey := fieldIndexKey{typ: typ, jsonKey: jsonKey}
	if cached, ok := sortFieldCache.Load(cacheKey); ok {
		return cached.([]int)
	}
	idx := findJSONFieldIndex(typ, jsonKey, nil)
	sortFieldCache.Store(cacheKey, idx)
	return idx
}

func findJSONFieldIndex(typ reflect.Type, jsonKey string, prefix []int) []int {
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if !f.IsExported() {
			continue
		}
		tag := f.Tag.Get("json")
		name := strings.Split(tag, ",")[0]
		path := append(slices.Clone(prefix), i)
		if name != "" && name != "-" && name == jsonKey {
			return path
		}
		if f.Anonymous {
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct {
				if sub := findJSONFieldIndex(ft, jsonKey, path); len(sub) > 0 {
					return sub
				}
			}
		}
	}
	return nil
}

func fieldByIndexSafe(v reflect.Value, index []int) (reflect.Value, bool) {
	cur := v
	for _, i := range index {
		if cur.Kind() == reflect.Pointer {
			if cur.IsNil() {
				return reflect.Value{}, false
			}
			cur = cur.Elem()
		}
		if cur.Kind() != reflect.Struct || i >= cur.NumField() {
			return reflect.Value{}, false
		}
		cur = cur.Field(i)
	}
	return cur, true
}

func compareReflectValues(a, b reflect.Value, isQuantity bool) int {
	t := a.Type()
	switch {
	case t == timeType:
		ta := a.Interface().(time.Time)
		tb := b.Interface().(time.Time)
		return ta.Compare(tb)
	case t == timePtrType:
		pa := a.Interface().(*time.Time)
		pb := b.Interface().(*time.Time)
		if pa == nil && pb == nil {
			return 0
		}
		if pa == nil {
			return -1
		}
		if pb == nil {
			return 1
		}
		return pa.Compare(*pb)
	}

	if a.Kind() == reflect.Pointer {
		if a.IsNil() && b.IsNil() {
			return 0
		}
		if a.IsNil() {
			return -1
		}
		if b.IsNil() {
			return 1
		}
		return compareReflectValues(a.Elem(), b.Elem(), isQuantity)
	}

	switch a.Kind() {
	case reflect.String:
		sa, sb := a.String(), b.String()
		if isQuantity {
			qa, errA := resource.ParseQuantity(strings.TrimSpace(sa))
			qb, errB := resource.ParseQuantity(strings.TrimSpace(sb))
			if errA == nil && errB == nil {
				return qa.Cmp(qb)
			}
		}
		return compareNatural(sa, sb)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return cmp.Compare(a.Int(), b.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return cmp.Compare(a.Uint(), b.Uint())
	case reflect.Float32, reflect.Float64:
		return cmp.Compare(a.Float(), b.Float())
	case reflect.Bool:
		ba, bb := a.Bool(), b.Bool()
		if ba == bb {
			return 0
		}
		if !ba {
			return -1
		}
		return 1
	case reflect.Slice:
		return cmp.Compare(a.Len(), b.Len())
	default:
		return 0
	}
}

// compareNatural 执行大小写不敏感、带自然数字序的字符串比较（例如 pod-2 < pod-10）。
func compareNatural(a, b string) int {
	ia, ib := 0, 0
	la, lb := len(a), len(b)
	for ia < la && ib < lb {
		ca, cb := a[ia], b[ib]
		if isASCIIDigit(ca) && isASCIIDigit(cb) {
			ja := ia
			for ja < la && isASCIIDigit(a[ja]) {
				ja++
			}
			jb := ib
			for jb < lb && isASCIIDigit(b[jb]) {
				jb++
			}
			na, errA := strconv.ParseUint(a[ia:ja], 10, 64)
			nb, errB := strconv.ParseUint(b[ib:jb], 10, 64)
			if errA == nil && errB == nil && na != nb {
				return cmp.Compare(na, nb)
			}
			if d := cmp.Compare(ja-ia, jb-ib); d != 0 {
				return d
			}
			ia, ib = ja, jb
			continue
		}
		laCh := toLowerASCII(ca)
		lbCh := toLowerASCII(cb)
		if laCh != lbCh {
			return cmp.Compare(laCh, lbCh)
		}
		ia++
		ib++
	}
	return cmp.Compare(la-ia, lb-ib)
}

func isASCIIDigit(b byte) bool { return b >= '0' && b <= '9' }
func toLowerASCII(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}
