package model

import "time"

// EventEnvelope 定义跨组件、跨服务的标准事件信封，承载全链路上下文元数据。
type EventEnvelope[T any] struct {
	EventID   string `json:"event_id,omitempty"`
	EventType string `json:"event_type"`
	Timestamp int64  `json:"timestamp"`
	RequestID string `json:"request_id,omitempty"`
	UserID    string `json:"user_id,omitempty"`
	Data      T      `json:"data"`
}

// NewEventEnvelope 创建一个标准事件信封。
func NewEventEnvelope[T any](eventType string, requestID string, userID string, data T) EventEnvelope[T] {
	return EventEnvelope[T]{
		EventType: eventType,
		Timestamp: time.Now().UnixMilli(),
		RequestID: requestID,
		UserID:    userID,
		Data:      data,
	}
}
