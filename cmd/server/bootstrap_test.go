package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBootstrapCommandValidation(t *testing.T) {
	t.Setenv("APP_BOOTSTRAP_PASSWORD", "")
	var stdout, stderr bytes.Buffer
	if status := run([]string{"server", "bootstrap-admin"}, &stdout, &stderr); status != 2 || !strings.Contains(stderr.String(), "APP_BOOTSTRAP_PASSWORD") {
		t.Fatalf("status=%d stdout=%s stderr=%s", status, &stdout, &stderr)
	}
	for _, args := range [][]string{{"--help"}, {"--unknown"}, {"extra"}} {
		stdout.Reset()
		stderr.Reset()
		want := 2
		if args[0] == "--help" {
			want = 0
		}
		if status := runBootstrap(args, &stdout, &stderr); status != want {
			t.Fatalf("args=%v status=%d", args, status)
		}
	}
}

func TestBootstrapSQLiteZeroConfig(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "data", "aero-kube.db")
	t.Setenv("APP_CONFIG_PATH", "")
	t.Setenv("APP_DATABASE_DRIVER", "")
	t.Setenv("APP_DATABASE_DSN", dbPath)
	t.Setenv("APP_BOOTSTRAP_PASSWORD", "Bootstrap-password-2026!")

	var stdout, stderr bytes.Buffer
	if status := run([]string{"server", "bootstrap-admin", "-username", "admin"}, &stdout, &stderr); status != 0 {
		t.Fatalf("bootstrap failed status=%d stdout=%s stderr=%s", status, &stdout, &stderr)
	}
	if !strings.Contains(stdout.String(), "Administrator created: admin") {
		t.Fatalf("unexpected stdout: %s", stdout.String())
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("expected sqlite file %s created: %v", dbPath, err)
	}
}
