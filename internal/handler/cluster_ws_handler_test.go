package handler

import (
	"strings"
	"sync"
	"testing"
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
