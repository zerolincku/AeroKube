package sshclient

import "testing"

func TestShellQuote(t *testing.T) {
	if got := ShellQuote("/tmp/hello world.txt"); got != "'/tmp/hello world.txt'" {
		t.Fatalf("unexpected ShellQuote result: %s", got)
	}
	if got := ShellQuote("a'b"); got != `'a'\''b'` {
		t.Fatalf("expected single quote escaping, got: %s", got)
	}
}

func TestCleanRemotePath(t *testing.T) {
	cases := map[string]string{
		"":                "/",
		"   ":             "/",
		"/":               "/",
		"var/log":         "/var/log",
		"/var/log/../etc": "/var/etc",
		"/../../etc":      "/etc",
	}
	for input, want := range cases {
		if got := CleanRemotePath(input); got != want {
			t.Fatalf("CleanRemotePath(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestValidateFileName(t *testing.T) {
	if name, err := ValidateFileName("app.tar.gz"); err != nil || name != "app.tar.gz" {
		t.Fatalf("expected valid filename, got (%q, %v)", name, err)
	}
	invalid := []string{"", " ", ".", "..", "a/b", `a\b`, "a\x00b"}
	for _, s := range invalid {
		if _, err := ValidateFileName(s); err == nil {
			t.Fatalf("expected error for invalid filename %q", s)
		}
	}
}

func TestParseLSOutput(t *testing.T) {
	raw := `total 24
drwxr-xr-x 2 root root 4096 2026-12-01 10:20 .
drwxr-xr-x 4 root root 4096 2026-12-01 10:20 ..
-rw-r--r-- 1 root root 1024 2026-12-01 11:30 app log.txt
drwxr-xr-x 3 root root 4096 2026-12-01 09:00 conf
lrwxrwxrwx 1 root root   11 2026-12-01 08:15 current -> /opt/v1
-rwxr-xr-x 1 root root  512 Dec  2 14:00 run.sh
`
	entries := ParseLSOutput("/opt", raw)
	if len(entries) != 4 {
		t.Fatalf("expected 4 entries (excluding . and ..), got %d: %+v", len(entries), entries)
	}
	// 目录排在最前
	if !entries[0].IsDir || entries[0].Name != "conf" || entries[0].Path != "/opt/conf" {
		t.Fatalf("expected directory 'conf' first, got %+v", entries[0])
	}
	// 文件按名称排序：app log.txt, current, run.sh
	if entries[1].Name != "app log.txt" || entries[1].Size != 1024 || entries[1].ModTime != "2026-12-01 11:30" {
		t.Fatalf("unexpected entry[1]: %+v", entries[1])
	}
	if !entries[2].IsSymlink || entries[2].Name != "current" || entries[2].Path != "/opt/current" {
		t.Fatalf("expected symlink 'current', got %+v", entries[2])
	}
	if entries[3].Name != "run.sh" || entries[3].Size != 512 || entries[3].ModTime != "Dec 2 14:00" {
		t.Fatalf("unexpected entry[3]: %+v", entries[3])
	}
}
