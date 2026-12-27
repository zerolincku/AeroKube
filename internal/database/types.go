package database

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// UTCFormat 为 30 字符定长 UTC RFC3339Nano 格式，保证 SQLite 文本字典序与时间序完全一致。
const UTCFormat = "2006-01-02T15:04:05.000000000Z"

var sqliteTimeLayouts = []string{
	UTCFormat,
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02 15:04:05.999999999Z07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
}

// TimeArg 将时间参数按当前方言转换为数据库写入格式。
func TimeArg(d Dialect, t time.Time) any {
	utc := t.UTC()
	if d.IsSQLite() {
		return utc.Format(UTCFormat)
	}
	return utc
}

// NullTimeArg 将可空时间指针按当前方言转换为数据库参数。
func NullTimeArg(d Dialect, t *time.Time) any {
	if t == nil {
		return nil
	}
	return TimeArg(d, *t)
}

func parseDBTime(src any) (time.Time, bool, error) {
	if src == nil {
		return time.Time{}, false, nil
	}
	switch v := src.(type) {
	case time.Time:
		return v.UTC(), true, nil
	case string:
		return parseTimeString(v)
	case []byte:
		return parseTimeString(string(v))
	default:
		return time.Time{}, false, fmt.Errorf("unsupported time scan type %T", src)
	}
}

func parseTimeString(raw string) (time.Time, bool, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, false, nil
	}
	for _, layout := range sqliteTimeLayouts {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), true, nil
		}
	}
	return time.Time{}, false, fmt.Errorf("parse database time %q failed", s)
}

type timeScanner struct{ dst *time.Time }

func (s timeScanner) Scan(src any) error {
	t, ok, err := parseDBTime(src)
	if err != nil {
		return err
	}
	if !ok {
		*s.dst = time.Time{}
		return nil
	}
	*s.dst = t
	return nil
}

// ScanTime 返回兼容 time.Time 与 SQLite RFC3339Nano 文本的时间扫描器。
func ScanTime(dst *time.Time) sql.Scanner { return timeScanner{dst: dst} }

type nullTimeScanner struct{ dst **time.Time }

func (s nullTimeScanner) Scan(src any) error {
	t, ok, err := parseDBTime(src)
	if err != nil {
		return err
	}
	if !ok {
		*s.dst = nil
		return nil
	}
	*s.dst = &t
	return nil
}

// ScanNullTime 返回兼容可空时间指针的扫描器。
func ScanNullTime(dst **time.Time) sql.Scanner { return nullTimeScanner{dst: dst} }

type rawJSONScanner struct{ dst *json.RawMessage }

func (s rawJSONScanner) Scan(src any) error {
	if src == nil {
		*s.dst = nil
		return nil
	}
	switch v := src.(type) {
	case []byte:
		if len(v) == 0 {
			*s.dst = nil
			return nil
		}
		buf := make([]byte, len(v))
		copy(buf, v)
		*s.dst = json.RawMessage(buf)
		return nil
	case string:
		if v == "" {
			*s.dst = nil
			return nil
		}
		*s.dst = json.RawMessage(v)
		return nil
	default:
		return fmt.Errorf("unsupported json scan type %T", src)
	}
}

// ScanRawJSON 返回兼容 PG jsonb 与 SQLite TEXT 的 json.RawMessage 扫描器。
func ScanRawJSON(dst *json.RawMessage) sql.Scanner { return rawJSONScanner{dst: dst} }

type nullStringScanner struct{ dst *string }

func (s nullStringScanner) Scan(src any) error {
	if src == nil {
		*s.dst = ""
		return nil
	}
	switch v := src.(type) {
	case string:
		*s.dst = v
		return nil
	case []byte:
		*s.dst = string(v)
		return nil
	default:
		*s.dst = fmt.Sprint(v)
		return nil
	}
}

// ScanNullString 将 NULL 安全扫描为空字符串，避免在 PG UUID 列上使用 COALESCE 回退空串。
func ScanNullString(dst *string) sql.Scanner { return nullStringScanner{dst: dst} }

type stringSliceScanner struct{ dst *[]string }

func (s stringSliceScanner) Scan(src any) error {
	if src == nil {
		*s.dst = []string{}
		return nil
	}
	var raw string
	switch v := src.(type) {
	case string:
		raw = strings.TrimSpace(v)
	case []byte:
		raw = strings.TrimSpace(string(v))
	case []string:
		if v == nil {
			*s.dst = []string{}
		} else {
			*s.dst = append([]string(nil), v...)
		}
		return nil
	default:
		return fmt.Errorf("unsupported string slice scan type %T", src)
	}
	if raw == "" || raw == "[]" || raw == "{}" {
		*s.dst = []string{}
		return nil
	}
	if strings.HasPrefix(raw, "[") {
		var items []string
		if err := json.Unmarshal([]byte(raw), &items); err != nil {
			return fmt.Errorf("parse json string slice: %w", err)
		}
		if items == nil {
			items = []string{}
		}
		*s.dst = items
		return nil
	}
	if strings.HasPrefix(raw, "{") && strings.HasSuffix(raw, "}") {
		items, err := parsePGTextArray(raw)
		if err != nil {
			return err
		}
		*s.dst = items
		return nil
	}
	return fmt.Errorf("unrecognized string slice encoding: %q", raw)
}

// ScanStringSlice 返回兼容 SQLite JSON 数组文本与 PostgreSQL text[] 的扫描器。
func ScanStringSlice(dst *[]string) sql.Scanner { return stringSliceScanner{dst: dst} }

func parsePGTextArray(raw string) ([]string, error) {
	inner := raw[1 : len(raw)-1]
	if inner == "" {
		return []string{}, nil
	}
	out := make([]string, 0)
	for i := 0; i < len(inner); {
		if inner[i] == '"' {
			i++
			var b strings.Builder
			closed := false
			for i < len(inner) {
				ch := inner[i]
				if ch == '\\' && i+1 < len(inner) {
					b.WriteByte(inner[i+1])
					i += 2
					continue
				}
				if ch == '"' {
					i++
					closed = true
					break
				}
				b.WriteByte(ch)
				i++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated quoted element in pg array: %q", raw)
			}
			out = append(out, b.String())
		} else {
			start := i
			for i < len(inner) && inner[i] != ',' {
				i++
			}
			elem := inner[start:i]
			if !strings.EqualFold(elem, "NULL") {
				out = append(out, elem)
			}
		}
		if i < len(inner) {
			if inner[i] != ',' {
				return nil, fmt.Errorf("invalid separator in pg array: %q", raw)
			}
			i++
		}
	}
	return out, nil
}
