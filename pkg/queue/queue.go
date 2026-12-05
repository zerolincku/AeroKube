package queue

import (
	"context"
	"time"
)

// Message 表示从任务队列或 topic 订阅中读取到的消息。
type Message struct {
	ID         string
	Queue      string
	Topic      string
	Subscriber string
	Payload    []byte
}

// TaskQueue 定义任务队列能力。
type TaskQueue interface {
	Enqueue(ctx context.Context, queueName string, payload any, opts ...EnqueueOption) (string, error)
	Receive(ctx context.Context, queueName string, visibilityTimeout time.Duration, limit int32) ([]Message, error)
	Ack(ctx context.Context, queueName string, messageID string) error
}

// TopicBus 定义 topic 广播能力。
type TopicBus interface {
	Publish(ctx context.Context, topic string, payload any) (string, error)
	Subscribe(ctx context.Context, topic string, subscriber string) error
	ReceiveTopic(ctx context.Context, topic string, subscriber string, visibilityTimeout time.Duration, limit int32) ([]Message, error)
	AckTopic(ctx context.Context, topic string, subscriber string, messageID string) error
}

// VisibilityExtender 定义队列消息可见性超时续租能力（用于在长任务处理期间保活防重投）。
type VisibilityExtender interface {
	Extend(ctx context.Context, queueName string, messageID string, visibilityTimeout time.Duration) error
}

// TopicVisibilityExtender 定义 Topic 订阅消息可见性超时续租能力。
type TopicVisibilityExtender interface {
	ExtendTopic(ctx context.Context, topic string, subscriber string, messageID string, visibilityTimeout time.Duration) error
}
