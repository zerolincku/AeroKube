package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestWSOutputWriterBuffersSplitUTF8Sequences(t *testing.T) {
	var (
		mu       sync.Mutex
		received []string
	)
	writer := &wsOutputWriter{
		mu: &mu,
		send: func(frame wsExecOutbound) error {
			received = append(received, frame.Data)
			return nil
		},
	}

	// "hi你好🚀!" in UTF-8:
	// '你' = E4 BD A0 (3 bytes), '好' = E5 A5 BD (3 bytes), '🚀' = F0 9F 9A 80 (4 bytes)
	raw := []byte("hi你好🚀!")
	chunks := [][]byte{
		raw[:3],   // "hi" + first byte of '你'
		raw[3:6],  // rest of '你' + first byte of '好'
		raw[6:10], // rest of '好' + first 2 bytes of '🚀'
		raw[10:],  // rest of '🚀' + "!"
	}
	for _, ch := range chunks {
		n, err := writer.Write(ch)
		if err != nil || n != len(ch) {
			t.Fatalf("Write(%x) = (%d, %v)", ch, n, err)
		}
	}
	writer.Flush()

	combined := strings.Join(received, "")
	if combined != "hi你好🚀!" {
		t.Fatalf("expected %q, got %q (frames=%v)", "hi你好🚀!", combined, received)
	}
	if strings.Contains(combined, "\uFFFD") {
		t.Fatalf("output contains UTF-8 replacement char: %q", combined)
	}
}

func TestSanitizeDownloadFilename(t *testing.T) {
	cases := map[string]string{
		"app.log":            "app.log",
		"/var/log/app.log":   "app.log",
		"evil\r\nheader.txt": "evilheader.txt",
		`bad"quote.txt`:      "bad_quote.txt",
		"..":                 "download",
		"":                   "download",
		"中文报告.tar.gz":        "中文报告.tar.gz",
	}
	for in, want := range cases {
		if got := sanitizeDownloadFilename(in); got != want {
			t.Fatalf("sanitizeDownloadFilename(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCheckWebSocketOrigin(t *testing.T) {
	origMode := gin.Mode()
	defer gin.SetMode(origMode)

	newReq := func(host, origin string) *http.Request {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "https://"+host+"/api/v1/clusters/c1/pods/ns/p/exec", nil)
		req.Host = host
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		return req
	}

	gin.SetMode(gin.DebugMode)
	if !checkWebSocketOrigin(newReq("panel.example.com", "http://localhost:5173")) {
		t.Fatal("expected localhost origin allowed in debug mode")
	}
	if !checkWebSocketOrigin(newReq("panel.example.com", "https://panel.example.com")) {
		t.Fatal("expected same-host origin allowed")
	}
	if checkWebSocketOrigin(newReq("panel.example.com", "https://evil.example.com")) {
		t.Fatal("expected cross-origin evil domain rejected")
	}

	gin.SetMode(gin.ReleaseMode)
	if checkWebSocketOrigin(newReq("panel.example.com", "http://localhost:5173")) {
		t.Fatal("expected cross-origin localhost rejected in release mode")
	}
	if checkWebSocketOrigin(newReq("panel.example.com", "http://127.0.0.1:5173")) {
		t.Fatal("expected cross-origin 127.0.0.1 rejected in release mode")
	}
	if !checkWebSocketOrigin(newReq("panel.example.com", "https://panel.example.com")) {
		t.Fatal("expected same-host origin allowed in release mode")
	}
	if !checkWebSocketOrigin(newReq("localhost:8080", "http://localhost:8080")) {
		t.Fatal("expected same-host localhost allowed in release mode")
	}
	if !checkWebSocketOrigin(newReq("panel.example.com", "")) {
		t.Fatal("expected empty Origin allowed for non-browser clients")
	}
	if checkWebSocketOrigin(newReq("panel.example.com", "null")) {
		t.Fatal("expected null Origin rejected")
	}
	if checkWebSocketOrigin(newReq("panel.example.com", "javascript:alert(1)")) {
		t.Fatal("expected non-http(s) scheme rejected")
	}
}
