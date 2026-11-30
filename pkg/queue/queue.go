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
