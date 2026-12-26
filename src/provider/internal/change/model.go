// Package change 定义期望变更与执行结果的记录模型。
//
// desired 更新时由 provider 自动生成「期望变更」（status=pending，含 before/after 与变更字段）；
// cli / CI / agent 执行后通过 PATCH 回写 status 与 result。
package change

import (
	"encoding/json"
	"strings"
	"time"
)

// 集合名。
const Collection = "changes"

// 资源类别。
const (
	KindGatewayRoute = "gateway_route"
	KindCDNDomain    = "cdn_domain"
)

// 动作。
const (
	ActionCreate = "create"
	ActionUpdate = "update"
	ActionDelete = "delete"
)

// 执行状态。
const (
	StatusPending = "pending"
	StatusApplied = "applied"
	StatusFailed  = "failed"
)

// Change 是一条变更记录：期望变更 + 执行结果。
type Change struct {
	ID         string          `json:"id"`
	Kind       string          `json:"kind"`
	ResourceID string          `json:"resource_id"`
	Action     string          `json:"action"`
	Fields     []string        `json:"fields,omitempty"`
	Before     json.RawMessage `json:"before,omitempty"`
	After      json.RawMessage `json:"after,omitempty"`
	Status     string          `json:"status"`
	Result     string          `json:"result,omitempty"`
	ReportedBy string          `json:"reported_by,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

// ValidStatus 判断执行状态是否合法（大小写规范化后）。
func ValidStatus(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case StatusPending, StatusApplied, StatusFailed:
		return true
	}
	return false
}

// ValidKind 判断资源类别是否合法。
func ValidKind(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case KindGatewayRoute, KindCDNDomain:
		return true
	}
	return false
}
