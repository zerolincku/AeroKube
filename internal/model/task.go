package model

import (
	"encoding/json"
	"time"
)

// 异步任务状态与任务类型常量。
const (
	TaskStatusPending   = "pending"
	TaskStatusRunning   = "running"
	TaskStatusSucceeded = "succeeded"
	TaskStatusFailed    = "failed"

	TaskTypeNodeDrain   = "cluster.node.drain"
	TaskTypeApplyYAML   = "cluster.apply_yaml"
	TaskTypeClusterSync = "cluster.sync"
)

// AsyncTask 表示平台持久化与可追踪的异步运维任务。
type AsyncTask struct {
	ID            string          `json:"id"`
	TaskID        string          `json:"task_id"`
	Type          string          `json:"type"`
	Status        string          `json:"status"`
	ClusterID     string          `json:"cluster_id,omitempty"`
	Target        string          `json:"target"`
	Payload       json.RawMessage `json:"payload,omitempty"`
	Result        json.RawMessage `json:"result,omitempty"`
	ErrorMessage  string          `json:"error_message,omitempty"`
	Progress      int             `json:"progress"`
	CreatedBy     string          `json:"created_by,omitempty"`
	CreatedByName string          `json:"created_by_name,omitempty"`
	StartedAt     *time.Time      `json:"started_at,omitempty"`
	FinishedAt    *time.Time      `json:"finished_at,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}

// AsyncTaskQuery 表示异步任务分页筛选参数。
type AsyncTaskQuery struct {
	Page      int    `form:"page"`
	PageSize  int    `form:"page_size"`
	Status    string `form:"status"`
	Type      string `form:"type"`
	ClusterID string `form:"cluster_id"`
	Search    string `form:"search"`

	// 以下内部字段由 Service 数据范围校验注入，禁止从外部请求参数绑定。
	FilterScope            bool     `form:"-" json:"-"`
	ViewerUserID           string   `form:"-" json:"-"`
	AllowedClusterIDs      []string `form:"-" json:"-"`
	AllowedAllNSClusterIDs []string `form:"-" json:"-"`
}

// AsyncTaskQueueMessage 表示投递到 PGMQ/RabbitMQ 队列的任务载荷。
type AsyncTaskQueueMessage struct {
	TaskID   string      `json:"task_id"`
	Operator UserContext `json:"operator"`
}

// AsyncNodeDrainRequest 表示异步节点驱逐任务提交参数。
type AsyncNodeDrainRequest struct {
	ClusterID          string `json:"cluster_id" binding:"required,uuid"`
	NodeName           string `json:"node_name" binding:"required,max=253"`
	IgnoreDaemonSets   bool   `json:"ignore_daemonsets"`
	DeleteEmptyDirData bool   `json:"delete_emptydir_data"`
	Force              bool   `json:"force"`
	GracePeriodSeconds *int64 `json:"grace_period_seconds"`
	TimeoutSeconds     int    `json:"timeout_seconds"`
}

// AsyncApplyYAMLRequest 表示异步多文档 Apply YAML 任务提交参数。
type AsyncApplyYAMLRequest struct {
	ClusterID        string `json:"cluster_id" binding:"required,uuid"`
	YAML             string `json:"yaml" binding:"required"`
	DefaultNamespace string `json:"default_namespace"`
	DryRun           bool   `json:"dry_run"`
}

// AsyncClusterSyncRequest 表示异步集群同步任务提交参数。
type AsyncClusterSyncRequest struct {
	ClusterID string `json:"cluster_id" binding:"required,uuid"`
}
