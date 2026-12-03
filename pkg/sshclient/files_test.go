package sshclient

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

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

func TestCleanRemotePathRejectsControlChars(t *testing.T) {
	badPaths := []string{
		"/etc/passwd\x00.txt",
		"/tmp/a\nb",
		"/tmp/a\rb",
	}
	for _, p := range badPaths {
		if got := CleanRemotePath(p); got != "" {
			t.Fatalf("expected CleanRemotePath(%q) to return empty string, got %q", p, got)
		}
		if _, err := validateRemotePath(p); err == nil {
			t.Fatalf("expected validateRemotePath(%q) to fail", p)
		}
	}
	for _, name := range []string{"foo\nbar", "foo\rbar"} {
		if _, err := ValidateFileName(name); err == nil {
			t.Fatalf("expected ValidateFileName(%q) to fail", name)
		}
	}
}

func TestLimitedBufferThreadSafe(t *testing.T) {
	lb := &limitedBuffer{limit: 64}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_, _ = lb.Write([]byte("0123456789"))
				_ = lb.String()
				_ = lb.Bytes()
				_ = lb.Truncated()
			}
		}()
	}
	wg.Wait()
	if !lb.Truncated() {
		t.Fatalf("expected limitedBuffer to be truncated")
	}
	if len(lb.Bytes()) != 64 || len(lb.String()) != 64 {
		t.Fatalf("expected length 64, got bytes=%d string=%d", len(lb.Bytes()), len(lb.String()))
	}
}

type fakeCancelSession struct {
	signaled atomic.Bool
	closed   atomic.Bool
	waitDone atomic.Bool
	unblock  chan struct{}
}

func (f *fakeCancelSession) Start(_ string) error { return nil }
func (f *fakeCancelSession) Signal(sig ssh.Signal) error {
	if sig == ssh.SIGTERM {
		f.signaled.Store(true)
	}
	return nil
}
func (f *fakeCancelSession) Close() error {
	if f.closed.CompareAndSwap(false, true) {
		close(f.unblock)
	}
	return nil
}
func (f *fakeCancelSession) Wait() error {
	<-f.unblock
	time.Sleep(15 * time.Millisecond)
	f.waitDone.Store(true)
	return errors.New("session closed")
}

func TestRunSessionWithContextWaitsForCleanup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	sess := &fakeCancelSession{unblock: make(chan struct{})}

	go func() {
		time.Sleep(15 * time.Millisecond)
		cancel()
	}()

	err := runSessionWithContext(ctx, sess, "sleep 10")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if !sess.signaled.Load() {
		t.Fatalf("expected SIGTERM signal to be sent on cancel")
	}
	if !sess.closed.Load() {
		t.Fatalf("expected session to be closed on cancel")
	}
	if !sess.waitDone.Load() {
		t.Fatalf("expected runSessionWithContext to wait for Wait() goroutine completion before returning")
	}
}
