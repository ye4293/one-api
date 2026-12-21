# MFA 日志完全脱敏

## 原因

用户行为审计未识别 `totp_code` 等 MFA 字段，前端登录表单还会打印完整提交数据。SQL 调试日志、认证异常和框架请求头转储也可能暴露 MFA 凭据。

## 修改

- MFA 验证码、TOTP 密钥、恢复码和绑定地址统一完整打码为 `***`，不保留首尾字符；支持 snake_case、camelCase、大小写、请求头与嵌套结构。
- 应用日志、访问日志、框架异常日志和用户行为审计使用统一脱敏。嵌套 JSON 字符串和 `otpauth://` 绑定地址同样处理；无法可靠解析的损坏或截断 JSON 整体隐藏。
- SQL 日志启用 `ParameterizedQueries`，包括调试模式在内仅输出语句结构、耗时及结果，不打印绑定参数。
- 请求与响应审计在入队、上传 S3 和最终序列化前处理 MFA；脱敏不修改实际请求、响应或认证数据。
- 用户行为审计在最终写入边界再次脱敏，历史列表和详情返回前也执行脱敏；保留操作状态、用户名和大整数标识符。
- ezlinkai-web 删除登录表单、认证回调和请求 URL 的完整对象调试输出。NextAuth 在所有环境禁用详细调试，仅保留固定错误/警告事件；代理异常不输出原始错误或堆栈。

## 验证范围

测试覆盖验证码、密钥、恢复码、绑定地址、数字与嵌套 JSON、损坏数据、重复脱敏、SQL 调试、登录成功和失败、历史审计、框架异常及前端开发/生产日志。另运行相关 Go 回归、构建与 vet，以及前端类型、lint 和格式检查。

已通过：

- `go test ./common/auditlog ./common/logger ./common/audit ./middleware -count=1`。
- `go test ./model ./controller -run 'Test.*MFA|TestDatabaseDebugLogger|TestManagementToken|TestActivatePendingSession|TestLogin' -count=1`。
- `go build ./...` 与相关 Go 包的 `go vet`。
- ezlinkai-web 的 7 项 Node 回归测试、TypeScript 类型检查、修改文件的 Next lint 与 Prettier 检查。

## 发布范围

需要同时更新 one-api 与 ezlinkai-web。此变更保护新写入的日志及历史行为审计的查询输出；未改写生产环境既有数据库、日志文件或对象存储。
