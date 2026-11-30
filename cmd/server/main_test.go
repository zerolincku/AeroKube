package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRunCommandLine(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		args         []string
		wantStatus   int
		wantInStdout string
		wantInStderr string
	}{
		{name: "help flag", args: []string{"server", "--help"}, wantStatus: 0, wantInStdout: "Usage:"},
		{name: "short help flag", args: []string{"server", "-h"}, wantStatus: 0, wantInStdout: "Usage:"},
		{name: "help subcommand", args: []string{"server", "help"}, wantStatus: 0, wantInStdout: "Usage:"},
		{name: "start help", args: []string{"server", "start", "--help"}, wantStatus: 0, wantInStdout: "Usage:"},
		{name: "version command", args: []string{"server", "version"}, wantStatus: 0, wantInStdout: "Version:"},
		{name: "version flag -v", args: []string{"server", "-v"}, wantStatus: 0, wantInStdout: "Version:"},
		{name: "version flag --version", args: []string{"server", "--version"}, wantStatus: 0, wantInStdout: "Version:"},
		{name: "missing command", args: []string{"server"}, wantStatus: 2, wantInStdout: "Usage:"},
		{name: "unknown command", args: []string{"server", "serve"}, wantStatus: 2, wantInStdout: "Usage:"},
		{name: "unexpected argument", args: []string{"server", "start", "extra"}, wantStatus: 2, wantInStdout: "Usage:"},
		{name: "start invalid config file", args: []string{"server", "start", "-c", "nonexistent-config.yaml"}, wantStatus: 1, wantInStderr: "load config failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var stdout bytes.Buffer
			var stderr bytes.Buffer
			if got := run(tt.args, &stdout, &stderr); got != tt.wantStatus {
				t.Fatalf("run() status = %d, want %d; stdout = %q, stderr = %q", got, tt.wantStatus, stdout.String(), stderr.String())
			}
			if tt.wantInStdout != "" && !strings.Contains(stdout.String(), tt.wantInStdout) {
				t.Fatalf("run() stdout = %q, want containing %q", stdout.String(), tt.wantInStdout)
			}
			if tt.wantInStderr != "" && !strings.Contains(stderr.String(), tt.wantInStderr) {
				t.Fatalf("run() stderr = %q, want containing %q", stderr.String(), tt.wantInStderr)
			}
		})
	}
}
