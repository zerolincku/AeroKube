package sshclient

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestSSHFileOpsValidation(t *testing.T) {
	ctx := context.Background()
	cfg := Config{Host: "192.168.1.113", Port: 22, Username: "root", Password: "secret"}

	if _, err := Mkdir(ctx, cfg, ""); err == nil {
		t.Fatal("expected Mkdir empty path to fail")
	}
	if _, err := Mkdir(ctx, cfg, "/tmp/bad\x00dir"); err == nil {
		t.Fatal("expected Mkdir null byte to fail")
	}
	if got, err := Mkdir(ctx, cfg, "/"); err != nil || got != "/" {
		t.Fatalf("expected Mkdir('/') to return '/', got (%q, %v)", got, err)
	}

	if err := DeleteFile(ctx, cfg, ""); err == nil {
		t.Fatal("expected DeleteFile empty path to fail")
	}
	if err := DeleteFile(ctx, cfg, "/"); err == nil {
		t.Fatal("expected DeleteFile('/') to be rejected")
	}
	if err := DeleteFile(ctx, cfg, "/var/../"); err == nil {
		t.Fatal("expected DeleteFile('/var/../') resolving to '/' to be rejected")
	}

	if _, err := RenameFile(ctx, cfg, "", "/tmp/b"); err == nil {
		t.Fatal("expected RenameFile empty old path to fail")
	}
	if _, err := RenameFile(ctx, cfg, "/tmp/a", "/"); err == nil {
		t.Fatal("expected RenameFile to '/' to fail")
	}

	if _, err := ReadFile(ctx, cfg, "/"); err == nil {
		t.Fatal("expected ReadFile('/') to fail")
	}
	if _, err := WriteFile(ctx, cfg, "/tmp/big.txt", strings.Repeat("a", maxTextFileBytes+1)); err == nil {
		t.Fatal("expected WriteFile >1MiB to fail")
	}
	if _, err := WriteFile(ctx, cfg, "/", "hello"); err == nil {
		t.Fatal("expected WriteFile('/') to fail")
	}
	if _, err := ArchiveDir(ctx, cfg, "", &bytes.Buffer{}); err == nil {
		t.Fatal("expected ArchiveDir empty path to fail")
	}
}

func TestDecodeTextFileContent(t *testing.T) {
	fc, err := decodeTextFileContent("/etc/hosts", []byte("127.0.0.1 localhost\n"), false)
	if err != nil {
		t.Fatalf("expected valid text file, got %v", err)
	}
	if fc.Path != "/etc/hosts" || fc.Size != 20 || fc.Content != "127.0.0.1 localhost\n" {
		t.Fatalf("unexpected FileContent: %+v", fc)
	}

	if _, err := decodeTextFileContent("/etc/huge", []byte("abc"), true); err == nil {
		t.Fatal("expected truncated file to fail")
	}
	if _, err := decodeTextFileContent("/bin/ls", []byte{0x7f, 'E', 'L', 'F', 0x00}, false); err == nil {
		t.Fatal("expected binary file with null byte to fail")
	}
	if _, err := decodeTextFileContent("/tmp/invalid.utf8", []byte{0xff, 0xfe, 0xfd}, false); err == nil {
		t.Fatal("expected invalid UTF-8 to fail")
	}
}
