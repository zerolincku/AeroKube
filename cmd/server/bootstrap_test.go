package main

import (
	"bytes"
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
