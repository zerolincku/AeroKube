package queue

import (
	"testing"
	"time"
)

func TestDelaySecondsRoundsUp(t *testing.T) {
	cases := []struct {
		name  string
		delay time.Duration
		want  int32
	}{
		{name: "zero", delay: 0, want: 0},
		{name: "negative", delay: -time.Second, want: 0},
		{name: "sub second", delay: time.Millisecond, want: 1},
		{name: "exact second", delay: time.Second, want: 1},
		{name: "over second", delay: time.Second + time.Millisecond, want: 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := delaySeconds(tc.delay); got != tc.want {
				t.Fatalf("delaySeconds(%s) = %d, want %d", tc.delay, got, tc.want)
			}
		})
	}
}

func TestDurationSecondsCeil(t *testing.T) {
	cases := []struct {
		name     string
		duration time.Duration
		want     int32
	}{
		{name: "zero", duration: 0, want: 0},
		{name: "negative", duration: -time.Second, want: 0},
		{name: "sub second", duration: 500 * time.Millisecond, want: 1},
		{name: "exact second", duration: time.Second, want: 1},
		{name: "over second", duration: 1500 * time.Millisecond, want: 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := durationSecondsCeil(tc.duration); got != tc.want {
				t.Fatalf("durationSecondsCeil(%s) = %d, want %d", tc.duration, got, tc.want)
			}
		})
	}
}

func TestDelayMillisecondsRoundsUp(t *testing.T) {
	cases := []struct {
		name  string
		delay time.Duration
		want  int64
	}{
		{name: "zero", delay: 0, want: 0},
		{name: "negative", delay: -time.Millisecond, want: 0},
		{name: "sub millisecond", delay: time.Nanosecond, want: 1},
		{name: "exact millisecond", delay: time.Millisecond, want: 1},
		{name: "over millisecond", delay: time.Millisecond + time.Nanosecond, want: 2},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := delayMillisecondsInt64(tc.delay); got != tc.want {
				t.Fatalf("delayMillisecondsInt64(%s) = %d, want %d", tc.delay, got, tc.want)
			}
		})
	}
}

func TestApplyEnqueueOptionsIgnoresNilOptions(t *testing.T) {
	opts := applyEnqueueOptions([]EnqueueOption{nil, WithDelay(2 * time.Second), nil})
	if opts.delay != 2*time.Second {
		t.Fatalf("delay = %s, want %s", opts.delay, 2*time.Second)
	}
}
