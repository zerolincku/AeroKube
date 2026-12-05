package queue

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type mockFetcher struct {
	mu       sync.Mutex
	messages []Message
	acked    []string
}

func (m *mockFetcher) Fetch(_ context.Context, _ time.Duration, limit int32) ([]Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.messages) == 0 {
		return nil, nil
	}
	n := int(limit)
	if n > len(m.messages) {
		n = len(m.messages)
	}
	out := m.messages[:n]
	m.messages = m.messages[n:]
	return out, nil
}

func (m *mockFetcher) Ack(_ context.Context, msg Message) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.acked = append(m.acked, msg.ID)
	return nil
}

func TestWorkerSuccess(t *testing.T) {
	t.Parallel()

	fetcher := &mockFetcher{
		messages: []Message{
			{ID: "1", Payload: []byte("payload 1")},
			{ID: "2", Payload: []byte("payload 2")},
		},
	}

	var handledCount atomic.Int32
	handler := func(_ context.Context, _ Message) error {
		handledCount.Add(1)
		return nil
	}

	w := newWorker(fetcher, handler, WithConcurrency(1), WithPollInterval(10*time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := w.Start(ctx); err != nil {
		t.Fatalf("start worker: %v", err)
	}

	// Wait until 2 messages are handled
	for i := 0; i < 50; i++ {
		if handledCount.Load() == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	w.Close()

	if handledCount.Load() != 2 {
		t.Fatalf("handled count = %d, want 2", handledCount.Load())
	}

	fetcher.mu.Lock()
	defer fetcher.mu.Unlock()
	if len(fetcher.acked) != 2 {
		t.Fatalf("acked count = %d, want 2", len(fetcher.acked))
	}
}

func TestWorkerPanicRecoveryAndError(t *testing.T) {
	t.Parallel()

	fetcher := &mockFetcher{
		messages: []Message{
			{ID: "panic_msg", Payload: []byte("panic")},
			{ID: "err_msg", Payload: []byte("error")},
		},
	}

	var processed atomic.Int32
	handler := func(_ context.Context, msg Message) error {
		processed.Add(1)
		if msg.ID == "panic_msg" {
			panic("something went wrong")
		}
		return errors.New("business failed")
	}

	w := newWorker(fetcher, handler, WithConcurrency(1), WithPollInterval(10*time.Millisecond))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := w.Start(ctx); err != nil {
		t.Fatalf("start worker: %v", err)
	}

	for i := 0; i < 50; i++ {
		if processed.Load() == 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	w.Close()

	if processed.Load() != 2 {
		t.Fatalf("processed count = %d, want 2", processed.Load())
	}

	fetcher.mu.Lock()
	defer fetcher.mu.Unlock()
	if len(fetcher.acked) != 0 {
		t.Fatalf("acked count = %d, want 0 on errors/panic", len(fetcher.acked))
	}
}

func TestWorkerConcurrentStartClose(t *testing.T) {
	t.Parallel()

	for i := 0; i < 50; i++ {
		fetcher := &mockFetcher{}
		handler := func(_ context.Context, _ Message) error { return nil }
		w := newWorker(fetcher, handler, WithConcurrency(4), WithPollInterval(5*time.Millisecond))

		var startWg sync.WaitGroup
		startWg.Add(2)

		go func() {
			defer startWg.Done()
			_ = w.Start(context.Background())
		}()

		go func() {
			defer startWg.Done()
			w.Close()
		}()

		startWg.Wait()
		w.Close()
	}
}

type mockExtendableFetcher struct {
	mockFetcher
	extended atomic.Int32
}

func (m *mockExtendableFetcher) Extend(_ context.Context, _ Message, _ time.Duration) error {
	m.extended.Add(1)
	return nil
}

func TestWorkerRenewsVisibilityDuringLongHandler(t *testing.T) {
	t.Parallel()

	fetcher := &mockExtendableFetcher{
		mockFetcher: mockFetcher{
			messages: []Message{{ID: "long-1", Payload: []byte("long")}},
		},
	}

	var done atomic.Bool
	w := newWorker(
		fetcher,
		func(_ context.Context, _ Message) error {
			time.Sleep(180 * time.Millisecond)
			done.Store(true)
			return nil
		},
		WithConcurrency(1),
		WithWorkerVisibilityTimeout(120*time.Millisecond),
		WithPollInterval(10*time.Millisecond),
	)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := w.Start(ctx); err != nil {
		t.Fatalf("start worker: %v", err)
	}
	for i := 0; i < 60; i++ {
		fetcher.mu.Lock()
		ackedLen := len(fetcher.acked)
		fetcher.mu.Unlock()
		if ackedLen > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	w.Close()

	if !done.Load() {
		t.Fatal("expected handler to complete")
	}
	if fetcher.extended.Load() < 2 {
		t.Fatalf("expected visibility extension to be called >=2 times, got %d", fetcher.extended.Load())
	}
	fetcher.mu.Lock()
	defer fetcher.mu.Unlock()
	if len(fetcher.acked) != 1 {
		t.Fatalf("expected 1 acked message, got %d", len(fetcher.acked))
	}
}
