# 安全加固：2026-12-20 入侵事件后续修复

## 1. 背景与目标

2026-12-20 线上 main 被入侵，根因与残余风险：

1. **已修但路由仍存在**：`POST /api/github/login`、`POST /api/google/login` 旧接口直接按客户端提交的 email 查用户并建立会话，攻击者用 `{"email":"browseyy@163.com"}` 直登 root。`21c8927c` 已让 handler 返回 410，但路由仍注册在 `router/api-router.go`。
2. **会话不可吊销（正在被利用）**：`middleware/auth.go:resolveManagementUser` 只查数据库 status/role，不校验密码是否变更。root 于 15:03 改密后，攻击者旧 session cookie 仍可继续以 root 操作（15:20 仍有 `channel.update`）。
3. **SSRF**：渠道 `base_url` 无任何地址校验，攻击者创建 `http://169.254.169.254/latest/api/token#`、`http://172.31.8.28:30370`、`http://127.0.0.1:30370` 等渠道并通过测试/模型拉取发起内网请求；SMTP 配置也被指向 `172.31.25.x` 内网地址做探测。
4. **OAuth state 可重放**：`GithubOAuthCallback` / `GoogleOAuthCallback` 校验 state 后未清除 session 中的 `oauth_state`。
5. **审计 success 误判**：`middleware/behavior_audit.go` 仅以 HTTP 状态码 <400 判成功，handler 返回 200 + `success:false` 会被记为成功，掩盖攻击频次。

目标：封堵上述可复发路径，并在改密/凭据变更后立即失效全部旧会话。

## 2. 方案设计

1. **移除遗留路由**：`router/api-router.go` 删除 `/github/login`、`/google/login` 两条路由（handler 保留 410 作兜底）。
2. **会话绑定凭据指纹**：
   - `controller/user.go` 的 `setupLogin` / `setLoginSession` 写入 `session.Set("cred_sig", credentialSig(user))`。
   - `credentialSig(user) = sha256(user.Password + "|" + user.AccessToken)[:16]`。
   - `middleware/auth.go:resolveManagementUser` 取到 user 后比对指纹，不一致则清 session 并拒绝。
   - `UpdateSelf` 修改密码或 access_token 成功后刷新当前会话指纹（或要求重新登录）。
   - 效果：改密码 / 换 access_token 立即踢掉所有旧 cookie（包括被窃取的）。
3. **SSRF 防护**：
   - 新增 `common/helper/outbound.go`：`ValidateOutboundURL(raw string, allowPrivate bool) error`，阻断 `127.0.0.0/8`、`10/8`、`172.16/12`、`192.168/16`、`169.254/16`（含 `169.254.169.254`）、`::1`、`fc00::/7`、`fe80::/10`、`0.0.0.0/8`、多播/未指定地址；`SafeDialContext` 在 DNS 解析后逐个 IP 校验，防 DNS rebinding。
   - 应用于：`AddChannel` / `UpdateChannel` 校验 `BaseURL`；`FetchModels` 请求前校验；`controller/channel-test.go` 改用带 `SafeDialContext` 的 HTTP client 并禁用重定向到受限地址；`relay/util` 默认阻断 link-local/metadata（内网是否放行由配置开关控制）。
   - `UpdateOption` 对 `SMTPServer` 做同样校验，`TestSMTP` 使用安全 dialer。
   - 提供配置项 `AllowPrivateUpstream`（默认 false），业务确有自建内网代理时显式放行。
4. **OAuth state 一次性**：两个回调函数校验通过后 `session.Delete("oauth_state"); session.Save()`。
5. **审计成功判定**：认证类 handler 失败分支补齐 `auditlog.SetSuccess(c, false)`；`BehaviorAudit` 保持无副作用。
6. **测试**：`outbound_test.go` 覆盖 loopback/IMDS/RFC1918/IPv6；会话指纹失效测试；路由不存在测试。

## 3. 影响范围

- 所有管理 API：每次请求已读 DB 获取 user，增加一次内存 hash 比对，无额外查询。
- 渠道管理：默认拒绝内网/回环/元数据地址作为 base_url，可能影响自建内网上游，需按需打开配置开关。
- 普通用户登录/中转不受影响。
- 无数据库 schema 变更；数据清理另行走运维 SQL（禁用恶意渠道/账号/令牌）。

## 4. 验证方式

```bash
go build ./... && go vet ./... && go test ./...
```

手工验证：
- `POST /api/github/login` 返回 404/410；
- 修改 root 密码后，旧 cookie 访问 `/api/user/self` 返回 401；
- 创建 `base_url=http://169.254.169.254/latest/api/token#` 的渠道被拒绝；
- OAuth 回调同一 state 第二次使用被拒绝。
