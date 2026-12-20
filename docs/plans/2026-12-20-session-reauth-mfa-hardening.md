# 管理端会话、二次验证与 MFA 加固

## 背景与目标
当前管理认证同时接受 30 天无状态 Cookie 与永久有效 AccessToken，改密不校验旧密码，生成管理 Token / 创建 API Key 无需二次验证。目标：
- 服务端可吊销会话；管理员空闲 30 分钟 / 绝对 8 小时，普通用户空闲 2 小时 / 绝对 24 小时。
- 管理员强制 TOTP MFA；敏感操作 5 分钟 step-up：改密、生成管理 Token、创建 API Key、管理员写操作。
- 停止下发并停止接受长期 AccessToken；改密吊销该用户全部其他会话并轮换 AccessToken。

## 方案设计
1. 新表 `user_sessions` 保存会话哈希、用户、时间、IP/UA、step_up_at；Cookie（HttpOnly/Secure/SameSite=Lax，Path=/api）或 `Authorization: Bearer <session_token>` 均可识别。
2. `middleware/auth.go` 改为查库验证会话；删除 `ValidateAccessToken` 管理认证入口。
3. `middleware/stepup.go` 校验 step_up_at 5 分钟窗口；新增 `POST /api/user/reauth` 密码 + TOTP 刷新。
4. 管理员 MFA：新增 TOTP 字段与 setup/enable 流程，登录未启用 MFA 的管理员返回待验证流程。
5. 登录和 `/user/self` 不再返回 `access_token`；登录返回短期 `session_token`；`/api/user/token` 改 POST 且只做旧令牌失效。
6. 前端 NextAuth 改为保存 `session_token` 作为 Bearer。
7. 改密需旧密码 + step-up，吊销其他会话；管理员改密/禁用/删除、密码重置均吊销目标会话。

## 影响范围
数据库新增 `user_sessions` 与用户 MFA 字段（AutoMigrate），现有登录态全部失效需重新登录；前端需适配登录响应与 `/user/token` 方法变更。

## 验证方式
`go build ./... && go vet ./... && go test ./middleware ./controller ./model`；补充会话过期、吊销、step-up、MFA、旧 AccessToken 被拒绝的测试。
