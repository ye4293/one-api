# 用户行为审计日志

## 背景与目标
为管理面增加可查询的用户行为审计（登录、渠道、AccessToken、用户管理等），不落敏感明文。

## 方案设计
- `model/audit_log.go`：`user_audit_logs` 表 + `RecordUserAudit` + 查询函数。
- `common/auditlog`：请求内语义事件上下文 + 敏感字段脱敏/Mask。
- `middleware/behavior_audit.go`：`/api` 兜底审计中间件（仅写操作与登录/登出）。
- `controller/*`：登录/OAuth/渠道/令牌/用户管理等 handler 语义化埋点。
- `controller/audit_log.go` + 路由：`/api/audit/events`（管理员）、`/api/audit/events/self`（本人）。

## 影响范围
新增表，不改既有 schema。

## 验证
`go build ./... && go vet ./...`；本地登录/渠道/令牌操作后查询 `/api/audit/events` 确认脱敏与 action 正确。
