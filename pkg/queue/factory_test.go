package queue

import (
	"testing"

	"aero-kube/internal/config"

	"github.com/jackc/pgx/v5/pgxpool"
)

func TestQueueNewRuntimePG(t *testing.T) {
	cfg := config.QueueConfig{
		Provider: "pg",
	}
	rt, err := NewRuntime(cfg, &pgxpool.Pool{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rt == nil || rt.Tasks == nil || rt.Topics == nil {
		t.Fatal("expected non-nil Tasks and Topics")
	}
	rt.Close()
}

func TestQueueNewRuntimePGRequiresPool(t *testing.T) {
	t.Parallel()

	_, err := NewRuntime(config.QueueConfig{Provider: "pg"}, nil)
	if err == nil || err.Error() != "postgres queue pool is required" {
		t.Fatalf("NewRuntime() error = %v, want postgres queue pool is required", err)
	}
}

func TestQueueNewRuntimeRabbitMQError(t *testing.T) {
	cfg := config.QueueConfig{
		Provider: "rabbitmq",
		RabbitMQ: config.RabbitMQConfig{
			URL: "://",
		},
	}
	_, err := NewRuntime(cfg, nil)
	if err == nil {
		t.Fatal("expected connection error")
	}
}

func TestQueueNewRuntimeUnsupported(t *testing.T) {
	cfg := config.QueueConfig{
		Provider: "invalid",
	}
	_, err := NewRuntime(cfg, nil)
	if err == nil {
		t.Fatal("expected error with unsupported provider")
	}
}

func TestQueueRuntimeCloseNil(_ *testing.T) {
	var rt *Runtime
	// should not panic
	rt.Close()

	rt = &Runtime{}
	rt.Close()
}
