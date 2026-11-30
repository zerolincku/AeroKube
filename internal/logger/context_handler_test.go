package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"

	"aero-kube/internal/model"
)

func TestContextHandlerAppendsRequestAndUser(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	baseHandler := slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelInfo})
	l := slog.New(NewContextHandler(baseHandler))

	ctx := context.Background()
	ctx = model.WithRequestID(ctx, "req-xyz-123")
	ctx = model.WithUser(ctx, model.UserContext{UserID: "usr-456"})

	l.InfoContext(ctx, "test log message")

	var output map[string]any
	if err := json.Unmarshal(buf.Bytes(), &output); err != nil {
		t.Fatalf("unmarshal log output: %v", err)
	}

	if output["request_id"] != "req-xyz-123" {
		t.Fatalf("expected request_id req-xyz-123, got %v", output["request_id"])
	}
	if output["user_id"] != "usr-456" {
		t.Fatalf("expected user_id usr-456, got %v", output["user_id"])
	}
}
