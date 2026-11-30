package queue

import "time"

// EnqueueOption 表示入队时的可选参数。
type EnqueueOption func(*enqueueOptions)

type enqueueOptions struct {
	delay time.Duration
}

// WithDelay 设置任务消息延迟投递时间。
func WithDelay(delay time.Duration) EnqueueOption {
	return func(opts *enqueueOptions) {
		opts.delay = delay
	}
}

func applyEnqueueOptions(options []EnqueueOption) enqueueOptions {
	var opts enqueueOptions
	for _, option := range options {
		if option != nil {
			option(&opts)
		}
	}
	return opts
}

func delaySeconds(delay time.Duration) int32 {
	return durationSecondsCeil(delay)
}

func durationSecondsCeil(duration time.Duration) int32 {
	if duration <= 0 {
		return 0
	}
	return int32((duration + time.Second - 1) / time.Second)
}

func delayMillisecondsInt64(delay time.Duration) int64 {
	if delay <= 0 {
		return 0
	}
	return int64((delay + time.Millisecond - 1) / time.Millisecond)
}
