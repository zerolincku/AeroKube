// Package model 定义请求、响应和业务数据结构。
package model

// PageQuery 表示分页查询参数。
type PageQuery struct {
	PageNum  int32 `form:"page_num,default=1" binding:"gte=1"`
	PageSize int32 `form:"page_size,default=20" binding:"gte=1,lte=1000"`
}

// PageResponse 表示分页响应结构。
type PageResponse[T any] struct {
	Total    int64 `json:"total"`
	PageNum  int32 `json:"page_num"`
	PageSize int32 `json:"page_size"`
	Data     []T   `json:"data"`
}
