package database

import (
	"net/url"
	"strings"
	"testing"
)

func TestParseAndBuildSQLiteDSN(t *testing.T) {
	// 普通文件路径：写连接设置 WAL/NORMAL/immediate，读连接剥离写参数并置 _query_only=1
	spec, err := parseSQLiteDSN("./data/aero-kube.db")
	if err != nil {
		t.Fatalf("parse plain path: %v", err)
	}
	if spec.isFileURI || spec.isMemory || spec.fsPath != "./data/aero-kube.db" {
		t.Fatalf("unexpected spec: %+v", spec)
	}
	writeDSN := buildSQLiteDSN(spec, false)
	_, writeRawQuery, _ := strings.Cut(writeDSN, "?")
	wq, err := url.ParseQuery(writeRawQuery)
	if err != nil {
		t.Fatal(err)
	}
	if wq.Get("_journal_mode") != "WAL" || wq.Get("_synchronous") != "NORMAL" || wq.Get("_busy_timeout") != "5000" || wq.Get("_foreign_keys") != "1" || wq.Get("_txlock") != "immediate" {
		t.Fatalf("unexpected write DSN query: %s", writeDSN)
	}
	if wq.Get("_query_only") != "" {
		t.Fatalf("write DSN must not set _query_only: %s", writeDSN)
	}

	readDSN := buildSQLiteDSN(spec, true)
	_, readRawQuery, _ := strings.Cut(readDSN, "?")
	rq, err := url.ParseQuery(readRawQuery)
	if err != nil {
		t.Fatal(err)
	}
	if rq.Get("_query_only") != "1" || rq.Get("_busy_timeout") != "5000" || rq.Get("_foreign_keys") != "1" {
		t.Fatalf("unexpected read DSN query: %s", readDSN)
	}
	for _, forbidden := range []string{"_txlock", "_journal_mode", "_journal", "_synchronous", "_sync"} {
		if rq.Get(forbidden) != "" {
			t.Fatalf("read DSN must strip %s: %s", forbidden, readDSN)
		}
	}

	// 用户自定义参数与 _pragma 覆盖：写连接保留，读连接剥离 journal_mode / synchronous
	custom, err := parseSQLiteDSN("file:///tmp/my%20dir/app.db?_busy_timeout=12000&_pragma=journal_mode(DELETE)&_pragma=synchronous(FULL)&_pragma=busy_timeout(9000)&_pragma=foreign_keys(0)&_pragma=cache_size(-8000)&_pragma=temp_store(FILE)")
	if err != nil {
		t.Fatalf("parse file URI: %v", err)
	}
	if !custom.isFileURI || custom.fsPath != "/tmp/my dir/app.db" {
		t.Fatalf("unexpected custom spec: %+v", custom)
	}
	cwDSN := buildSQLiteDSN(custom, false)
	if !strings.HasPrefix(cwDSN, "file:///tmp/my%20dir/app.db?") {
		t.Fatalf("expected file: prefix preserved in write DSN: %s", cwDSN)
	}
	_, cwRaw, _ := strings.Cut(cwDSN, "?")
	cwq, _ := url.ParseQuery(cwRaw)
	if cwq.Get("_busy_timeout") != "12000" || cwq.Get("_journal_mode") != "" || cwq.Get("_synchronous") != "" || cwq.Get("_foreign_keys") != "" {
		t.Fatalf("expected user overrides preserved without duplicate defaults: %s", cwDSN)
	}
	if len(cwq["_pragma"]) != 6 {
		t.Fatalf("expected 6 original _pragma entries preserved without duplicates, got %v", cwq["_pragma"])
	}

	crDSN := buildSQLiteDSN(custom, true)
	if !strings.HasPrefix(crDSN, "file:///tmp/my%20dir/app.db?") {
		t.Fatalf("expected file: prefix preserved in read DSN: %s", crDSN)
	}
	_, crRaw, _ := strings.Cut(crDSN, "?")
	crq, _ := url.ParseQuery(crRaw)
	if crq.Get("_query_only") != "1" || hasPragma(crq, "journal_mode") || hasPragma(crq, "synchronous") {
		t.Fatalf("read DSN should strip journal_mode/synchronous pragmas and set _query_only=1: %s", crDSN)
	}
	if !hasPragma(crq, "busy_timeout") || !hasPragma(crq, "foreign_keys") {
		t.Fatalf("read DSN should keep non-write pragmas: %s", crDSN)
	}

	// 命名内存库保留 file: 前缀以启用 SQLITE_OPEN_URI
	memSpec, err := parseSQLiteDSN("file:memdb_audit?mode=memory&cache=shared")
	if err != nil {
		t.Fatalf("parse named memory URI: %v", err)
	}
	if !memSpec.isMemory || !memSpec.isFileURI {
		t.Fatalf("unexpected memory spec: %+v", memSpec)
	}
	memDSN := buildSQLiteDSN(memSpec, false)
	if !strings.HasPrefix(memDSN, "file:memdb_audit?") || !strings.Contains(memDSN, "mode=memory") || !strings.Contains(memDSN, "cache=shared") {
		t.Fatalf("expected file:memdb_audit URI preserved: %s", memDSN)
	}

	// file://localhost/ 路径解析
	lhSpec, err := parseSQLiteDSN("file://localhost/var/lib/aero/app.db")
	if err != nil {
		t.Fatalf("parse localhost file URI: %v", err)
	}
	if lhSpec.fsPath != "/var/lib/aero/app.db" {
		t.Fatalf("lhSpec.fsPath=%q, want /var/lib/aero/app.db", lhSpec.fsPath)
	}

	// 非法 DSN 应返回明确错误
	for _, bad := range []string{"sqlite://", "file:", "data.db?%zz"} {
		if _, err := parseSQLiteDSN(bad); err == nil {
			t.Fatalf("expected error for invalid sqlite DSN %q", bad)
		}
	}
}
