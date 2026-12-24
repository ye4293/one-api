# 更新记录 (CHANGELOG)

所有通过 Claude Code 辅助完成的代码变更必须记录在此文件中。

格式要求：每条记录包含日期、分支、变更类型、涉及文件和简要说明。

---

## 2026-12-24

### feat(security): 渠道模型测试免 MFA step-up，编辑仍要求二次验证
- **分支**: `main`
- **类型**: feat
- **涉及文件**: `router/api-router.go`、`controller/channel-test.go`、`router/channel_stepup_test.go`、`controller/channel_test_key_redaction_test.go`
- **说明**: 将 `/api/channel` 拆为两组：查看（全部 GET）与模型测试（`POST /test/:id`、`POST /model_channel_test`）只要求 `AdminAuth`，不再要求 MFA step-up；新增、修改、删除、启停、多 key 管理、复制、拉取上游模型（`POST /fetch_models`）等写操作仍经 `RequireStepUpForWrite`。查看接口继续不返回明文 key（`MarshalJSON` + `Omit("key")` 不变）。`testChannelWithObservation` 对测试错误统一调用 `redactChannelKeyError`，防止 Vertex/Gemini 把 `?key=` 拼进 URL 的错误文本在免 MFA 后回传明文密钥。
- **验证**: `go build ./... && go vet ./...` 通过；新增 `TestChannelTestRoutesDoNotRequireStepUpButEditsDo`（测试/查看接口无 step-up 可用，写接口仍 403 `reauth_needed`）与 `TestChannelTestErrorRedactsKey`（接口响应不含明文 key 且保留 `***REDACTED***` 与错误原因）；`go test ./router ./middleware` 通过；controller 相关回归测试通过。
- **关联计划**: `docs/plans/2026-12-24-channel-test-without-mfa.md`

## 2026-12-23

### fix(auth): 后端会话过期时前端统一跳转登录页并提示（ezlinkai-web）
- **分支**: `main`
- **类型**: fix
- **涉及文件**: `ezlinkai-web`：`app/lib/session-expired.ts`、`app/lib/clientFetch.ts`、`app/lib/stepup.ts`、`app/dashboard/layout.tsx`、`sections/auth/user-auth-form.tsx`、`tests/session-expired.test.cjs`
- **说明**: 后端服务端会话空闲超时（管理员 30 分钟 / 普通用户 2 小时，绝对 8 小时 / 24 小时）后，NextAuth JWT 仍有效，页面看似已登录但接口全部返回 401 且无提示。新增 `handleSessionExpired`：清除 NextAuth 会话（`signOut({ redirect: false })`）后跳转 `/sign-in?reason=session_expired&callbackUrl=<当前路径>`，跳过 `/api/auth/`、登录/注册等认证接口，并发多个 401 只处理一次。`clientFetch` 响应拦截器与 `stepup.ts` 全局 `window.fetch` 拦截器统一处理 401；dashboard 布局在服务端探测 `/api/user/self`，401 时直接 redirect 登录页；登录页读取 `reason=session_expired` 显示「登录已过期，请重新登录」，该场景下不自动跳回 dashboard。后端会话时长配置未改。
- **验证**: `ezlinkai-web` 的 `npx tsc --noEmit` 通过；`node --test tests/*.test.cjs` 11 项全部通过（含新增的 `tests/session-expired.test.cjs`：正常跳转与 callbackUrl、并发去重、认证接口跳过、已在登录页不跳转）。
- **提交**: `ezlinkai-web` `5a065de`

### feat(auth): `/v1/responses` 兼容 `x-api-key` 鉴权头
- **分支**: `main`
- **类型**: feat
- **涉及文件**: `middleware/auth.go`、`middleware/auth_test.go`
- **说明**: `TokenAuth` 原先仅在 `/v1/messages` 前缀路径读取 `x-api-key`，客户端以 `x-api-key` 头调用 `/v1/responses` 会被当作空 key 返回 `Token not provided`。本次为 `/v1/responses` 增加兼容：仅当未提供 `Authorization` 时回退到 `x-api-key`，已有 `Authorization` 时优先级不变；`/v1/messages` 及其他路径行为不变。
- **验证**: `go build ./...`、`go vet ./...`、`go test ./middleware/` 通过；新增 `TestTokenAuthXApiKeyOnResponses` 覆盖 responses 的 x-api-key/Bearer/优先级/无回退、messages 兼容与 chat completions 不受影响。

## 2026-12-22

### feat(auth): 长期管理访问密钥（scope + IP 白名单），供脚本创建渠道与拉取用量
- **分支**: `feat/api-access-key`
- **类型**: feat
- **涉及文件**: `model/api_access_key.go`、`model/main.go`、`model/user.go`、`middleware/api_key.go`、`middleware/trusted_ip.go`、`middleware/auth.go`、`middleware/stepup.go`、`controller/api_key.go`、`router/api-router.go`、`common/config/config.go`、`middleware/api_key_test.go`、`controller/api_key_test.go`、`router/api_key_routes_test.go`
- **说明**: 管理令牌是 30 分钟空闲超时的会话，无法用于无人值守脚本。新增 `ezk_` 前缀的访问密钥（库中只存 SHA-256，明文仅创建时返回一次），必须绑定 IP 白名单（拒绝过宽网段）、scope（`channel:read` / `channel:write` / `usage:read`）与 1–365 天有效期；按「方法 + 路由」白名单默认拒绝，只开放渠道查询、创建、修改、手动禁用、测试与全站日志 / 用量统计，不开放删除与用户、选项、凭据管理。每次请求实时校验所属用户启用且仍为管理员，禁用或删除用户时吊销其全部密钥；访问密钥请求以 IP 白名单替代逐次二次验证，审计记录带密钥 id、前缀与可信来源 IP。签发（`POST /api/user/api_keys`）要求管理员登录会话 + 二次验证，访问密钥不能管理访问密钥。新增 `TRUSTED_PROXIES`，提供不可伪造的客户端 IP 解析（仅用于访问密钥，不改变全局 `c.ClientIP()`）。
- **基础设施（2026-12-22 已完成）**: Global Accelerator `ezlink`、`jsy` 的 80/443 终端节点组（ALB）均已开启客户端 IP 保留，跨组实测 6 台实例日志记录真实来源 IP；变更前配置备份于操作机 `~/ga-backup-20261222/`。ezlink（ezlink-3/4/5/6，`/www/wwwroot/ezlinkai-2`）与 jsy（jsy-1/2，`/www/wwwroot/jsyapi`）共 6 台的 `docker-compose.yml` 已加入 `TRUSTED_PROXIES=172.31.0.0/16`（备份 `*.bak-trustedproxies-*`），未重启容器，随下次部署生效。注意：开启 IP 保留后全局 `c.ClientIP()`（限流、日志）改为按真实客户端 IP 计，不再按 GA 边缘地址共享。
- **验证**: `go build ./... && go vet ./...` 通过；新增访问密钥测试（白名单放行、白名单外拒绝、XFF 伪造、可信代理解析、scope 与路由白名单、篡改 / Cookie / 降级 / 过期 / 吊销 / 禁用用户、签发需二次验证、密钥不能签发密钥、列表不泄露明文）全部通过。`common/image` 的 `TestDecode` 与 controller 的 `TestEvaluateUsageBasedChannelDisable_*`、`TestFluxVideoUpscaleLifecycle` 在改动前基线同样失败。
- **关联计划**: `docs/plans/2026-12-22-long-lived-api-access-key.md`

## 2026-12-20

### fix(security): 登录即开 step-up 窗口，修复登录后首个敏感操作 403
- **分支**: `main`
- **类型**: fix
- **涉及文件**: `controller/user.go`、`controller/login_stepup_test.go`、`app/lib/stepup.ts`、`app/lib/clientFetch.ts`、`components/layout/reauth-dialog.tsx`、`components/layout/providers.tsx`
- **说明**: `setupLogin` 创建会话时 `stepUp` 硬编码为 `false`，管理员用密码 + TOTP 完成强认证后 `step_up_at` 仍为 0，登录后第一个敏感写操作（如删除 API Key）立即 403 `reauth_needed`。改为 `stepUp := !pendingMFA && c.GetBool("mfa_verified")`，已完成 MFA 校验的正式会话登录即开启 5 分钟窗口；pending 会话与 OAuth 补验会话行为不变。前端 ezlinkai-web 新增全局 reauth 弹窗（密码 + TOTP），`clientFetch` 拦截器与 `window.fetch` 拦截器统一识别 step-up 403，验证通过后自动重放原请求，覆盖删除 key 等直接调用 `fetch` 的操作。
- **验证**: `go build ./... && go vet ./...` 通过；新增 `controller/login_stepup_test.go` 3 个用例通过；`go test ./middleware/ ./common/` 通过；前端 `tsc --noEmit` 通过。
- **关联计划**: `docs/plans/2026-12-20-stepup-login-window-and-reauth-dialog.md`

### fix(security): 服务端会话、MFA 与敏感操作 step-up 加固
- **分支**: `fix/session-reauth-mfa-hardening`
- **类型**: fix
- **涉及文件**: `model/user_session.go`、`model/user.go`、`model/main.go`、`common/totp.go`、`common/init.go`、`controller/security.go`、`controller/user.go`、`controller/github.go`、`controller/google.go`、`middleware/auth.go`、`middleware/stepup.go`、`middleware/security.go`、`middleware/cors.go`、`middleware/auth_test.go`、`main.go`、`router/api-router.go`、`controller/social_login_security_test.go`
- **说明**: 管理认证迁移到服务端可吊销会话（`user_sessions` 表，Cookie `oneapi_sid` 或 Bearer session token），管理员空闲 30 分钟 / 绝对 8 小时，普通用户空闲 2 小时 / 绝对 24 小时；停用永久 AccessToken 管理认证，登录与 `/api/user/self` 不再下发 `access_token`，`/api/user/token` 改为 POST 且需 step-up；新增 TOTP MFA（管理员强制绑定）与 5 分钟 step-up 窗口，覆盖改密、生成管理 Token、API Key 创建/修改、管理员写操作；改密需旧密码 + step-up，改密/重置/禁用/删除时吊销会话并轮换 access_token；Cookie 加 HttpOnly + SameSite=Lax（生产 `COOKIE_SECURE=true` 启用 Secure），CORS 改白名单、Cookie 会话校验 Origin/Referer、补安全响应头，弱 `SESSION_SECRET` 启动即退出。前端 ezlinkai-web 同步改为保存 `session_token`、登录页 TOTP 输入、MFA 拦截页、改密旧密码 + reauth、新增 `/api/user/reauth` 与 `/api/user/mfa/*` 代理。
- **遗留**: 前端 NextAuth JWT 仍为 30 天，后端会话失效后前端收到 401 不会自动登出，需后续补全局 401 处理。
- **验证**: `go build ./... && go vet ./...` 通过；`go test ./middleware` 通过（含静态 AccessToken 拒绝、会话吊销、step-up 测试）；前端 `tsc --noEmit` 通过。`go test ./model` 的 `WindowConfigurable` 与 controller 的 `TestEvaluateUsageBasedChannelDisable_SingleChannelTriggered`、`TestFluxVideoUpscaleLifecycle` 在干净基线同样失败，属既有时间敏感测试问题。
- **关联计划**: `docs/plans/2026-12-20-session-reauth-mfa-hardening.md`

### fix(security): 会话凭据指纹、SSRF 防护与遗留登录入口下线（入侵事件后续加固）
- **分支**: `fix/security-hardening`
- **类型**: fix
- **涉及文件**: `router/api-router.go`、`middleware/auth.go`、`middleware/auth_test.go`、`controller/user.go`、`model/user.go`、`common/helper/outbound.go`、`common/helper/outbound_test.go`、`controller/channel.go`、`controller/channel-test.go`、`controller/channel_upstream_fetch_providers.go`、`controller/option.go`、`controller/notification.go`、`controller/relay.go`、`controller/replicate.go`、`controller/github.go`、`controller/google.go`、`common/message/email.go`、`relay/util/init.go`
- **说明**: 删除遗留 `/api/github/login`、`/api/google/login` 路由；管理会话签发时写入密码+access_token 指纹，鉴权时从数据库比对，改密或换令牌后旧会话立即失效；新增 `helper.ValidateOutboundURL` / `SafeDialContext` / `NewSafeHTTPClient`，对渠道 `base_url`、模型拉取、渠道测试、SMTP、飞书 Webhook 及 relay 出站做内网/回环/云元数据地址拦截（`ALLOW_PRIVATE_UPSTREAM=true` 可放行）；OAuth state 一次性消费并在失败时记录审计；SMTP 服务器配置增加地址校验。
- **验证**: `go build ./... && go vet ./...` 通过；`go test ./common/helper/ ./middleware/ ./router/ ./model/ ./common ./relay/util/` 通过；新增 outbound 与会话凭据失效测试通过；controller 中 `TestEvaluateUsageBasedChannelDisable_*` 与 `TestFluxVideoUpscaleLifecycle` 失败已在 main 基线复现，属既有问题。
- **关联计划**: `docs/plans/2026-12-20-security-hardening.md`


### fix(auth): 封堵第三方资料直登并统一自主注册校验
- **分支**: `main`
- **类型**: fix
- **涉及文件**: `controller/github.go`、`controller/google.go`、`controller/user.go`、`controller/wechat.go`、`controller/registration_policy.go`、`controller/social_login_security_test.go`、`common/config/config.go`
- **说明**: 两个仅凭客户端姓名邮箱建立会话的旧接口返回 410，保留服务端标准 OAuth；所有自主注册入口实时读取数据库开关，缺失或数据库错误时关闭，默认禁止注册；补充第三方响应有效性校验及明确的拒绝审计。旧前端 NextAuth 快捷登录需迁移；已有凭证不会自动撤销。
- **验证**: 伪造资料、全部自主注册入口、数据库异常、已有账号标准 OAuth 登录、禁用/删除账号和第三方无效响应的定向测试通过；`go build ./... && go vet ./...` 通过。
- **关联计划**: `docs/plans/2026-12-20-oauth-login-lockdown.md`


### fix(auth): 删除或禁用账号后拒绝旧管理令牌与会话
- **分支**: `main`
- **类型**: fix
- **涉及文件**: `middleware/auth.go`、`middleware/auth_test.go`、`model/user.go`、`docs/plans/2026-12-20-management-auth-revocation.md`
- **说明**: 管理会话每次读取数据库最新状态与权限，管理令牌只接受启用账号；必选及可选认证统一校验，失效会话清理，避免跨实例依赖进程内封禁名单。无数据库迁移，需部署到所有实例后生效。
- **验证**: 中间件测试、`go build ./...`、`go vet ./...` 通过。model 整包中的既有渠道用量时间窗口测试失败，已在修改前代码复现，详见计划。
- **关联计划**: `docs/plans/2026-12-20-management-auth-revocation.md`

## 2026-12-19

### feat(audit): 用户行为审计日志（登录/渠道/AccessToken/用户管理）
- **分支**: `main`
- **类型**: feat
- **涉及文件**: `model/audit_log.go`、`model/main.go`、`common/auditlog/auditlog.go`、`middleware/behavior_audit.go`、`router/api-router.go`、`controller/user.go`、`controller/token.go`、`controller/channel.go`、`controller/misc.go`、`controller/audit_log.go`
- **说明**: 新增 `user_audit_logs` 表与 `/api` 行为审计兜底中间件（仅记录写操作与登录/登出），并在登录、OAuth、注册、重置密码、渠道增删改/启停/多 Key/复制/清额度、AccessToken 增删改、用户管理等 handler 写入语义化 action；敏感字段（password、key、token 等）统一脱敏/Mask。新增 `/api/audit/events`（管理员）与 `/api/audit/events/self`（本人）查询接口。
- **验证**: `go build ./... && go vet ./...` 通过。
- **关联计划**: `docs/plans/2026-12-19-user-behavior-audit-log.md`

## 2026-12-18

### fix(channel): 禁止管理接口和审计详情回带渠道密钥

- **分支**: `codex/aes256-gcm`
- **类型**: fix
- **涉及文件**: `model/channel.go`、`model/channel_key_response_test.go`、`controller/channel.go`、`controller/channel_key_response_test.go`、`controller/channel-billing.go`、`controller/channel_upstream_fetch_providers.go`、`controller/channel_key_error.go`、`controller/channel_key_error_test.go`、`common/audit/redact.go`、`common/audit/query.go`、`common/audit/redact_test.go`、`common/audit/assemble_test.go`、`common/audit/query_key_response_test.go`、`web/default/src/pages/Channel/EditChannel.js`、`web/berry/src/views/Channel/component/EditModal.js`。
- **说明**: 渠道列表、详情、更新及多密钥管理响应不再输出 key，编辑时省略或留空密钥保留已有值；仓库内置前端编辑页同步适配。Gemini 审计请求头在写入和读取历史记录时脱敏，Vertex 模型查询与 OpenAISB 余额查询的请求错误移除密钥原文及 URL 编码形式，保留上游鉴权和错误链。独立前端 `ezlinkai-web` 未修改，无数据库迁移。
- **验证**: 模型整包测试、渠道定向回归、审计整包测试及 `go build ./...`、`go vet ./...` 通过；两个内置前端编辑页通过 JSX 语法检查，未执行完整前端构建。控制器整包的两项用量禁用测试和 Flux 视频放大测试失败均已在修改前基线复现，详见计划。
- **关联计划**: `docs/plans/2026-12-18-channel-key-response.md`

## 2026-12-01

### fix(billing): 未配置价格模型的兜底倍率由 30 改为 1
- **分支**: `fix/chat-mapped-model-pricing-fallback`
- **类型**: fix
- **涉及文件**: `common/model-ratio.go`、`common/pricing_concurrency_test.go`、`controller/channel_upstream_probe.go`、`relay/controller/helper.go`、`relay/controller/pricing_model_fallback_test.go`
- **说明**: `GetModelRatio` 对未配置模型兜底返回 30（$60/1M），未配置时会按高价多计费。改为常量 `DefaultUnknownModelRatio = 1`（$2/1M）。影响所有经 `GetModelRatio` 计费/展示的入口（chat、Claude 原生、Responses、Gemini、音频、图片、渠道测试、模型广场与指标页展示价），仅针对未配置倍率且无固定价格的模型。
- **验证**: `go build ./... && go vet ./...`、`go test ./common/ ./relay/controller/` 通过。

### fix(billing): chat 重定向模型未配置价格时回退按原始模型计费
- **分支**: `fix/chat-mapped-model-pricing-fallback`
- **类型**: fix
- **涉及文件**: `common/model-ratio.go`、`relay/util/relay_meta.go`、`relay/controller/helper.go`、`relay/controller/text.go`、`relay/controller/pricing_model_fallback_test.go`
- **说明**: `dd44390b` 起 `/v1/chat/completions` 按重定向后的模型查价，重定向到 `global.anthropic.claude-opus-5-5` 等未配置价格的上游 ID 时落到兜底倍率 30（$60/1M）、补全倍率 1。新增 `common.HasModelPricing` 与 `RelayMeta.PricingModelName`：实际模型无固定价格也无倍率、而原始模型已配置时，预扣与结算均回退按原始模型查价，输出 `mapped_model_pricing_fallback` 告警（渠道、原始/实际模型、request ID），并在 `billingDetails.pricing_model_name` 记录；重定向到已配置价格的模型仍按实际模型计费。
- **验证**: 新增 `resolvePricingModelName` 分支单测与回退结算单测；`go build ./... && go vet ./...`、`go test ./relay/controller/` 通过。
- **关联计划**: `docs/plans/2026-12-01-chat-mapped-model-pricing-fallback.md`

## 2026-11-30

### feat(channel): 模型详情页单个/批量测试渠道并联动动态优先级
- **分支**: `feat/model-channel-test`
- **类型**: 新功能
- **涉及文件**: `controller/model_channel_probe.go`、`controller/model_channel_probe_handler_test.go`、`model/ability.go`、`router/api-router.go`；前端 `ezlinkai-web`：`sections/model/model-channels-table.tsx`、`sections/model/types.ts`、`app/api/channel/model_channel_test/route.ts`
- **说明**: 新增 `POST /api/channel/model_channel_test`。测试通过会恢复模型自动禁用并写入动态优先级；命中自动禁用规则（单 key、渠道允许自动禁用）会模型级禁用并清空动态优先级；超时、429 等临时错误只记失败样本，不禁用；渠道级禁用只测试、不改状态。前端模型详情页新增单行测试、勾选批量测试（并发 3）和测试结果列。
- **关联计划**: `docs/plans/2026-11-30-model-channel-test.md`

### perf(channel): filter 精准巡检改为并发 worker 池

- **分支**: `filter-check-worker-pool`
- **类型**: perf
- **涉及文件**: `common/config/config.go`、`controller/channel-test.go`、`controller/channel_filter_workers_test.go`、`docs/plans/2026-11-30-filter-check-worker-pool.md`
- **说明**: `scope=filter` 巡检原为单 goroutine 串行，3.6 万渠道需 30h+。新增 `FILTER_CHECK_CONCURRENCY`（默认 8），filter 走 jobs channel + WaitGroup worker 池；其他 scope 并发保持 1，行为不变。单飞闸在全部 worker 结束后释放，并新增 `filter check round done` 汇总日志。
- **验证**: 新增 `runChannelWorkers` 单测（每渠道恰好一次、峰值并发不超限、非法并发退化为 1、空列表）；`go build ./... && go vet ./...`、`go test ./controller/ -run 'Filter|ChannelWorkers' -race` 通过。
- **关联计划**: `docs/plans/2026-11-30-filter-check-worker-pool.md`

## 2026-11-10

### fix(gemini): 流式 tool call 输出补齐 index 字段

- **分支**: `fix/stream-tool-call-index`
- **类型**: fix（OpenAI 兼容流式响应）
- **涉及文件**: `relay/model/tool.go`、`relay/channel/gemini/main.go`、`relay/channel/gemini/stream_tool_call_test.go`、`docs/plans/2026-11-10-stream-tool-call-index.md`
- **说明**: Gemini 流式 tool call 转 OpenAI chunk 时只输出了外层 `choices[].index`，内层 `choices[].delta.tool_calls[].index` 缺失，导致 OpenAI Java SDK 严格解析报 `index is not set`。为通用 tool call 增加可选 `index` 字段，并仅在 Gemini 流式 tool call 输出时写入序号，非流式响应保持原形状。
- **验证**: 新增回归测试覆盖结构体与 JSON 输出中的 `tool_calls[0].index`；已执行 `go test ./relay/channel/gemini ./relay/model ./relay/channel/openai`、`go build ./... && go vet ./...` 通过。全量 `go test ./...` 仍有既有失败：JPEG 解码、usage-based disable、Flux upscale、Anthropic beta、Kling 模型解析。
- **关联计划**: `docs/plans/2026-11-10-stream-tool-call-index.md`

## 2026-10-27

### fix(models): 对外模型目录返回用户分组下实际可用的渠道模型

- **分支**: `fix/dynamic-model-discovery`
- **类型**: fix（模型发现）
- **涉及文件**: `controller/model.go`、`model/ability.go`、`router/model_discovery_test.go`、`docs/plans/2026-10-27-dynamic-model-discovery.md`。
- **说明**: `/v1/models` 原先仅返回适配器静态目录，遗漏渠道中新配置的 Gemini、Argon 和自定义别名。改为按鉴权用户分组查询启用渠道及能力，过滤禁用/孤立/空能力并去重排序；单模型详情使用相同目录，保留已知模型元数据。查询失败返回 500，响应设置 `private, no-store`，后台编辑器的内置推荐目录保持原有行为。
- **验证**: 使用原始源码 overlay 复现三组回归失败；修复后 `go test ./router -run '^TestModelDiscovery' -count=1`、`go build ./...`、`go vet ./...` 通过。测试经过生产路由与 TokenAuth，覆盖新模型、映射别名、分组隔离、禁用状态、动态增删、空数组、元数据、无效鉴权及数据库故障。
- **完整测试**: 已执行 `go test ./...`，`model`、`middleware`、`router` 等包通过。6 项既有失败为 `TestDecode`、`TestEvaluateUsageBasedChannelDisable_SingleChannelTriggered`、`TestEvaluateUsageBasedChannelDisable_MixedChannels`、`TestFluxVideoUpscaleLifecycle`、`TestFilterBetaFlags`、`TestGetModelNameFromRequest`；用修改前 `789a61d` 的源码 overlay 复跑 4 个失败包，失败项完全一致，与本次改动无关。
- **边界**: 无数据库迁移；线上部署新镜像后生效。Gemini 兼容入口仍由 linkinfra 已有的 404 回退机制转向 `/v1/models`。用户已授权测试后创建 tag 并推送 GitHub，沿用 `alphaas-MMDDHHmm` 命名及仓库现有镜像构建流程。
- **关联计划**: `docs/plans/2026-10-27-dynamic-model-discovery.md`

## 2026-10-22

### fix(pricing): 修复价格配置热更新与请求并发访问导致的进程崩溃

- **分支**: `main`
- **类型**: fix（价格配置并发安全）
- **涉及文件**: `common/model-ratio.go`、`common/group-ratio.go`、`controller/pricing.go`、`controller/group_config.go`、`controller/group.go`、`controller/model_plaza.go`、`controller/channel_upstream_probe.go`、`model/group_config.go`、`relay/channel/openai/token.go`、`relay/channel/kling/billing.go`、`relay/controller/openai_pricing.go`，以及三处并发回归测试、`CLAUDE.md` 和计划文档。
- **说明**: 后台刷新价格时先发布空 map 再反序列化，请求或管理端同时访问可触发 `concurrent map read and map write`，使进程退出。为价格和分组配置统一增加读写保护，JSON 解析成功后替换完整配置，解析失败保留旧值；管理端修改、精确查价、序列化及列表遍历均改用受保护入口。显式零值、缺失项回退和计费公式保持原语义。
- **验证**: 原始崩溃脚本修复后退出码为 0；新增 11 组配置的并发刷新、单项修改与非法 JSON 回归，覆盖副本隔离、分组删除、价格展示和 OpenAI 档位零值。相关专项 `go test -race`、`go build ./...`、`go vet ./...` 通过。全量测试的 JPEG 解码、用量禁用、Flux upscale、Anthropic beta、Kling 模型解析失败均在修改前隔离基线复现，失败条目一致。
- **边界**: 已确认代码缺陷并修复；线上 2026-10-22 重启紧随配置同步，但原生崩溃堆栈已轮转，事故归因仍未完全闭环。本次仅本地修复，不涉及生产部署、启动耗时优化或日志采集改造。
- **关联计划**: `docs/plans/2026-10-22-pricing-map-concurrency.md`

## 2026-10-19

### fix(dynamic-priority): 429 实时反馈参与分档与溢出选路

- **分支**: `codex/channel-retry-feedback`
- **类型**: fix（渠道分发与重试）
- **涉及文件**: `model/cache.go`、`model/cache_dynamic_priority_test.go`、`docs/CHANGELOG.md`
- **说明**: 将模型级 60 秒 429 反馈从档内抽签前移到全部候选的实时排名，沿用 `dp × 0.7^N` 衰减，使限流高分渠道能向健康低分渠道分流；未评分渠道以基准 1 在已评分渠道持续拥塞时承接首选及重试。探索避开近期 429，并避免与主档重复；反馈缺失时维持原评分偏好，反馈过期后自动恢复。
- **验证**: 新增覆盖跨档分流、重试、未知渠道溢出、探索避让、模型隔离、反馈降级和恢复的回归测试；旧实现可复现选路错误。选路专项竞态测试、`go build ./...`、`go vet ./...` 通过。全量测试存在图片解码、用量禁用、Flux upscale、Anthropic beta、Kling 请求模型解析等失败，均已在原始代码基线复现；本次仅修改选路逻辑，尚未部署生产验证。
- **性能影响**: 429 查询仍为一次 Redis pipeline，但读取范围从当前档扩展到全部候选，命令数量随候选渠道数增加。

## 2026-10-12

### feat(openai): 按响应档位结算并扩展 GPT-6+ 长上下文计费

- **分支**: `codex/openai-service-tier`
- **类型**: feat（档位计费）
- **涉及文件**: `common/model-ratio.go`、`relay/controller/openai_pricing.go`、`relay/controller/helper.go`、`relay/controller/opeai_response.go` 及对应回归测试、设计/实施文档和本地验证记录。
- **说明**: Chat/Completions 和 Responses 按上游实际返回的 `service_tier` 精确查询 `模型_档位`，逐项回退基础模型，保留原计费公式、折扣与扣费流程；命中时日志沿用实际计算倍率。GPT-6 及后续主版本在没有精确阈值时使用 `272000`，总输入严格超过阈值后整次输入/缓存 ×2、输出 ×1.5，包括默认或缺失档位的请求。
- **验证**: 相关包测试、专项 race、`go build ./...`、`go vet ./...` 和 diff 检查通过；全量测试仍有在改动前基线复现的存量断言失败，以及 DNS/本地监听权限限制，未完成真实上游或生产验收。
- **已知限制**: 部分档位倍率缺失时，管理价格接口的回退与结算不同；仅配置输出或缓存倍率的档位也可能不显示。经本次审查确认暂不修复；显式配置档位输入、输出及缓存读取倍率可规避已复现的 token 价格展示差异。
- **关联计划**: `docs/plans/2026-10-10-openai-service-tier-pricing-design.md`、`docs/plans/2026-10-11-openai-service-tier-pricing-implementation.md`

## 2026-09-23

### feat(claude): Claude 缓存倍率支持前端配置，优先级 配置 > 默认

- **分支**: `feat/claude-cache-ratio-config`
- **类型**: feat（计费配置）
- **涉及文件**: `common/model-ratio.go`、`model/option.go`、`controller/pricing.go`、`relay/controller/claude.go`
- **说明**: 将 `relay/controller/claude.go` 中写死的缓存倍率常量（5m=1.25、1h=2.0、read=0.1）改为可在定价页面配置，取值优先级 前端配置 > 默认常量。`common/model-ratio.go` 新增独立的 `ClaudeCacheCreation5m/1hRatio` map 及 JSON/Update/AddNewMissing 辅助函数，并新增 `GetClaudeCacheReadRatio`（未命中固定回退 0.1，刻意不 fallback 到 `GetCompletionRatio`，否则 `claude-` 前缀会按 3~5 倍误计缓存读）、`GetClaudeCacheCreation5m/1hRatio`。两个新 map 独立于 OpenAI 的 `CacheWriteRatio`，不影响其它模型。`model/option.go` 接入 InitOptionMap/updateOptionMap/loadOptionsFromDatabase 支持持久化与热加载；`controller/pricing.go` 单个/批量更新接口新增 `claude_cache_5m/1h_ratio` 字段（>0 校验），列表回显对齐 Claude 缓存读展示口径；`relay/controller/claude.go` 移除常量，计费与 billingDetails 统一走 common 取值函数。前端改动在 ezlinkai-web 仓库（`pricingPage.tsx`，仅 Claude 模型显示、价格↔倍率联动）。
- **关联计划**: `docs/plans/2026-09-23-claude-cache-ratio-config.md`

### revert(responses): 紧急回滚 Provider 状态绑定，止血 /v1/responses 大面积 503

- **分支**: `main`
- **类型**: revert（生产止血）
- **涉及文件**: `git revert -m 1 413abc23` 撤销该 merge 引入的全部 28 个文件改动（含 `service/responses_state*.go`、`middleware/responses_binding.go`、`model/responses_binding.go`、`model/channel_provider.go`、`relay/controller/responses_stream.go`、`relay/controller/azure_responses.go` 等，及对 `opeai_response.go`、`distributor.go`、`controller/relay.go`、`model/cache.go` 的回退）
- **说明**: 上线 Provider 状态绑定后，生产（多副本 + 有 Redis）`/v1/responses` 大面积报 503「状态索引暂时不可用」，同用户同渠道成功/失败交替反复。根因为 `responses_binding` 中间件对每个请求强制状态索引校验且 fail-closed、无开关，状态查不到/查失败即拒绝请求。整体 revert 止血，退回无 Provider 约束的旧路由行为。**代价**：Azure 加密历史修复（`a308b5a0`）一并回退；后续重合并需先 revert the revert。根因深挖与重做见关联计划。
- **关联计划**: `docs/plans/2026-09-23-revert-responses-state-binding.md`

## 2026-09-22

### feat(flux-video): flux-3-video 提交响应对齐 BFL 原生 usage 形状

- **分支**: `flux-video`
- **类型**: feat（对外 API 形状变更）
- **涉及文件**: `relay/channel/flux/video_model.go`、`relay/channel/interface.go`、`relay/channel/flux/video_adaptor.go`、`relay/channel/flux/video_upscale.go`、`relay/controller/video.go`、（测试）`relay/channel/flux/video_model_test.go`
- **说明**: `/v1/flux-3-video` 提交响应由 `GeneralVideoResponse` 改为与 upscale 一致的 BFL 原生形状 `{id, polling_url, cost, input_mp, output_mp}`。官方 key 实测确认 BFL create 响应 `cost/input_mp/output_mp` 恒为 `null`（提交时上游尚未下载/分析素材算不出），故三字段用 `*float64` 忠实透传 `null`，不退化为 `0`。真实 cost 仅在完成态 get_result Ready 顶层返回（flux-3-video=30、upscale=452 美分实测），走既有完成结算（`HandleVideoResult`→`ApplyVideoSuccess` 按官方 cost 差额），客户端轮询 get_result 时经 `buildFluxVideoResult` 用已结算 quota 反算出真实 cost。同时移除 upscale 提交路径中恒不触发的 `submitResp.Cost>0` 死分支。
- **关联计划**: `docs/plans/2026-09-22-flux-video-submit-usage-shape.md`

### fix(flux-video): 404 宽限期防误判失败 + 成功结果复活失败任务并正确计费

- **分支**: `flux-video`
- **类型**: fix（计费关键路径）
- **背景**: 高清 upscale 任务 `bf110e64-...` 复现严重 bug：任务创建后 18s，reconciler 轮询 BFL `get_result` 拿到**瞬时 404 "Task not found"**（新建任务早期集群路由未就绪的最终一致性现象），`HandleVideoResult` 把**任意 404 一律判失败**并退款；26s 后上游 `Ready` 回调（真实 36.76s mp4）到达，却因任务已 `failed`、回调首行终态短路 + `ApplyVideoSuccess` 的 CAS 要求 `processing`，**成功结果被静默丢弃，任务永久 failed**。
- **涉及文件**:
  - `relay/channel/flux/video_adaptor.go` — 新增 `fluxVideoNotFoundGraceSecs`（默认 600s，env `FLUX_VIDEO_NOTFOUND_GRACE_SECS` 可覆盖）/`withinNotFoundGrace`；BFL 与 Replicate 两处 404 分支改为：宽限期内返回 `processing` 且**不落库 404 body**，宽限期外才判失败退款。reconciler 与 get 两条路径共用此入口，一处改动同时生效
  - `relay/channel/flux/video_billing.go` — `ApplyVideoSuccess` 改两段 CAS：`processing→succeed`（正常差额结算）失败后尝试 `failed→succeed` 复活（撤销失败退款回到预扣基线，再复用 `settleVideoQuotaDiff`）；新增 `reloadVideoTask`；`ApplyVideoProgress` 加空 `rawResult` 守卫，避免宽限期内空 body 覆盖已有 processing 结果
  - `model/user.go` — 新增 `ChargeVideoTaskQuota`（`CompensateVideoTaskQuota` 的精确逆操作：余额-Q、used+Q、req+1，不动 token），用于复活时撤销失败退款
  - `relay/channel/flux/video_callback.go` — `handleVideoCallback` / `handleReplicateVideoCallback` 终态短路由 `succeed || failed` 收窄为**仅 `succeed`**，放行迟到的成功回调复活失败任务
  - `relay/channel/flux/video_billing_test.go` — 替换旧「失败不可覆盖」测试为复活并断言五项账务（余额/used/req/channel/token）逐项对齐「从未失败的成功路径」+ 复活幂等；新增 404 宽限期内/外行为测试
- **账务结论**: 复活终态与从未失败的成功路径逐项一致（含 token）。Q_final==Q0 时退化为仅撤销退款
- **影响范围**: 无 schema 变更（复用 `created_at`/`status`/`quota`）；前向修复，不主动回捞历史 failed 记录
- **验证**: `go build ./... && go vet ./... && go test ./relay/channel/flux` 通过
- **关联计划**: `docs/plans/2026-09-22-flux-video-404-grace-and-revive.md`

## 2026-09-18

### feat(flux-video): 提交前统一参数校验 + 按实际输出时长结算 + 成功结算统一入口

- **分支**: `flux-video`
- **类型**: 新功能 + 重构
- **背景**: (1) 提交前对 mode/resolution/duration/keyframes 无统一校验：小数秒被静默截断、越界时长被钳到 5–20、Replicate 收到不支持的定时关键帧会丢弃素材退化成 t2v、draft_enhance 会把空 prompt 等多余字段发给严格校验的上游。(2) 标准 Replicate 无顶层 cost，任务完成只能保持按 5 秒估算的预扣，与实际输出时长不符。(3) 客户端轮询与后台对账的成功结算逻辑分散在两处，易漂移。
- **涉及文件**:
  - `relay/channel/flux/video_model.go` — 新增 `normalizeVideoRequest` 提交前统一校验（mode 别名归一、resolution 档位校验、duration 只接受 5–20 整数或 auto 不截断不钳制、keyframes 按模式互斥校验、draft_enhance 独立字段集）；`keyframesToReplicateImages` 定时关键帧返回 400 而非丢素材；新增 `buildBFLVideoInput`；`buildReplicateVideoInput` 返回 error
  - `relay/channel/flux/video_billing.go`（新增）— `fillReplicateVideoBilling` 按 `metrics.video_output_duration_seconds` 实际小数秒结算（predict_time 是计算耗时不当作时长，分辨率优先 `resolution_target`）；`ApplyVideoSuccess` 客户端轮询/后台对账共用的成功结算入口，CAS 赢家补退、败者读 DB 终态
  - `common/video-pricing.go` — 新增 `CalculateVideoQuotaForActualDuration` 按实际秒数（可含小数）结算；配额换算改 `math.Round` 消除浮点少计
  - `relay/channel/flux/billing.go` — 抽出 `settleVideoQuotaDiff` 差额结算供 cost/实际时长两来源复用，支持零费用退回全部预扣
  - `relay/channel/flux/video_adaptor.go` — 提交前调 `normalizeVideoRequest`；Replicate 结果经 `fillReplicateVideoBilling` 填费用；`durationToString` 保留小数不截断
  - `relay/controller/video.go`、`controller/flux_video_reconciler.go` — 成功路径统一走 `ApplyVideoSuccess`，响应统一由 `BuildTerminalResultFromDB` 从 DB 组装，删除两处重复 CAS 代码
  - `relay/model/general.go` — `GeneralFinalVideoResponse` 加内部字段 `FluxActualQuota *int64`（指针区分零费用与未知）
- **计费口径**: 上游顶层 cost > 0 优先；否则标准 Replicate 按实际输出时长 × 配置价格结算（沿用请求参数选规则、按实际秒数计价，固定价只收一次）；两者均缺失保持预扣。实际时长写入 `videos.duration`
- **影响范围**: 无 schema 变更。原"静默截断/钳制/丢字段"改为提交前 400 报错，属预期收紧；已有正确请求不受影响
- **验证**: `go build ./... && go vet ./... && go test -race ./relay/channel/flux ./common ./relay/controller` 通过
- **关联文档**: `docs/flux3-video-compatibility.md`

## 2026-09-14

### feat(flux-video): get_result 增加 DB 优先返回 + 修已成功任务被误退款

- **分支**: `flux-video`
- **类型**: 新功能 + 修复
- **背景**: `/flux/v1/get_result` 命中视频任务时每次都回源 BFL/Replicate，无 DB 优先；且 `HandleVideoResult` 对上游 404 一律判 `failed`，导致已 `succeed`（已计费）任务因结果 URL 过期返回 404 被翻成 `failed` 并退款。
- **涉及文件**:
  - `relay/channel/flux/adaptor.go` — 新增导出 `IsReplicate(baseURL)`
  - `relay/channel/flux/video_adaptor.go` — 新增 `BuildTerminalResultFromDB`（+ `fillFromBFLRaw`/`fillFromReplicateRaw`），从 DB 组装终态 BFL 原生响应
  - `relay/controller/video.go` — `invokeVideoAdaptorResult` 顶部加 flux 终态 DB 优先短路；`UpdateVideoTaskStatus` 退款门控 `oldStatus != "failed"` → `oldStatus == "processing"`
- **说明**: flux-3-video 任务已 succeed/failed 时直接由 DB 组装返回、不回源（succeed 无 sample 回退 store_url，failed 无 details 回退 fail_reason）；TaskStatus 以 DB 为权威，避免 404/error body 被误判 processing。退款仅允许 `processing→failed`，与对账器 CAS 语义对齐。对账器只喂 processing 任务、未经该短路，行为不变。
- **关联计划**: `docs/plans/2026-09-14-flux-video-get-result-db-first.md`


### feat(flux-video): get_result 响应返回 cost（美分）计费结果

- **分支**: `flux-video`
- **类型**: 新功能
- **背景**: `/flux/v1/get_result` 命中视频任务返回的 `GeneralFinalVideoResponse` 从不返回费用——`UpstreamCost` 是 `json:"-"`，`Usage.cost_in_usd` 从未赋值。客户端拿不到本次任务的实际花费。
- **涉及文件**:
  - `relay/model/general.go` — `GeneralFinalVideoResponse` 加顶层 `Cost float64 json:"cost,omitempty"`（美分，如 85.0=$0.85）
  - `relay/controller/video.go` — 新增 `videoCostCents(quota)` 换算助手；`invokeVideoAdaptorResult` 两处成功路径填 `result.Cost`（import 加 `math`）
- **计费口径**: `cost美分 = 最终实际计费 quota ÷ QuotaPerUnit × 100`，四舍五入 2 位。上游有 cost 分支用 CAS 后的 `newQuota`；无 cost（标准 Replicate/存量）分支用预扣 `videoTask.Quota`。二者统一，避免直接透传上游 cost 导致 `UpstreamCost==0` 任务显示 0 但实际扣费。
- **返回时机**: 仅 `succeed` 返回 cost；`processing`（未定）与 `failed`（已退款）经 `omitempty` 省略
- **范围**: 仅 flux VideoAdaptor 成功路径；gemini-omni（按 token 计费）早返回分支不动
- **影响范围**: 无 schema 变更；仅新增响应字段，向后兼容
- **验证**: `go build ./... && go vet ./...` 通过

---

- **分支**: `flux-video`
- **类型**: 新功能 / 修复
- **背景**: (1) flux-3-video 提交时按秒预扣、成功不结算，`duration:"auto"`/浮动时长下预估与上游权威 cost 有差额永不修正；上游 get_result 已返回权威 `cost`（BFL 顶层美分）。(2) `FluxVideoPollingResponse.Detail` 用 `json:"detail"`（单数），上游实际返回 `details`（复数），导致审核原因（`Moderation Reasons`）丢失、message 显示 `<nil>`。
- **涉及文件**:
  - `relay/channel/flux/video_model.go` — `FluxVideoPollingResponse` 加 `Cost`（美分）+ `Details`
  - `relay/channel/flux/model.go` — `ReplicateResponse` 加 `Cost`（标准 replicate.com 无此字段→0）
  - `relay/model/general.go` — `GeneralFinalVideoResponse` 加内部字段 `UpstreamCost float64 json:"-"`
  - `relay/channel/flux/video_adaptor.go` — succeed 分支填 `UpstreamCost`；失败分支 message 优先取非空 `Details` 回退 `Detail`
  - `relay/channel/flux/billing.go` — 新增 `VideoQuotaFromUpstreamCost` + `SettleVideoCostDiff`（多退少补，记 ±diff 差额日志）
  - `relay/controller/video.go` — 客户端查询成功路径 CAS 化并结算差额；logContent 按实际 quota 反算展示价（不再写死 `DefaultModelPrice`）
  - `controller/flux_video_reconciler.go` — `succeedFluxVideoTask` 加 `upstreamCost` 形参，CAS 并入 `quota=newQuota`、赢家调 `SettleVideoCostDiff`
  - `model/user.go` — 导出 `UpdateUserUsedQuota`（支持负数、不改 request_count）供差额结算
  - `model/log.go` — `recordVideoConsumeLog` 的 `x_request_id` 改为从 ctx 的 `RequestIdKey` 读取
- **计费口径**: `UpstreamCost>0` 才多退少补，`==0`（标准 Replicate/存量任务）保持提交预扣；换算不乘 groupRatio，与预扣口径对齐
- **幂等**: 差额结算绑定「赢得 processing→succeed 的 CAS 转换」（`RowsAffected==1`），客户端查询/对账器双路径只结算一次
- **日志可检索**: flux 提交预扣（仅 `GetProviderName()=="flux"`）与完成差额在调 log 前用 `context.WithValue` 把 task id 覆盖进 ctx `RequestIdKey`，使 `x_request_id=task id`，按 task id 可一并搜出
- **影响范围**: 无 schema 变更；`log.go` 改从通用 `RequestIdKey` 读后，走通用视频预扣入口且 ctx 带真实 HTTP request id 的其余 VideoAdaptor provider，预扣日志 `x_request_id` 由空变为真实 request id（正向补齐，不改计费/状态）；`context.Background` 路径保持空
- **验证**: `go build ./... && go vet ./...` 通过
- **关联计划**: `docs/plans/2026-09-06-flux-video-cost-billing.md`

---

### feat(flux-video): 持久化上游 get_result 完整原始 JSON 到 videos.result 列

- **分支**: `dev`
- **类型**: 新功能
- **背景**: flux-3-video 成功时只把视频 URL 存进 `videos.store_url`，上游 get_result 的完整原始响应被丢弃（`videos.result` 列始终为空）。上游 BFL get_result 实际带 `cost`（美分，图片侧 `FluxPollingResponse.Cost` 已证实同端点返回），视频侧既不解析也不留存，事后无法核对上游真实费用、无法还原上游返回排障；且与 gemini/kling（均把上游原文写 `result` 列）口径不一致。
- **涉及文件**:
  - `relay/channel/flux/video_adaptor.go` — `HandleVideoResult`（BFL）与 `handleReplicateVideoResult`（Replicate）在拿到 body 的 4 个返回点设 `generalResponse.RawResult = string(body)`（各自 404 早返回分支 + `json.Unmarshal` 成功后），覆盖 succeed/failed 两种终态
  - `relay/controller/video.go` — 客户端查询路径 `invokeVideoAdaptorResult` 存 `store_url` 后，`result.RawResult != ""` 时调 `dbmodel.UpdateVideoResult` 落库
  - `controller/flux_video_reconciler.go` — 对账器路径 `succeedFluxVideoTask`/`failFluxVideoTask` 增加 `rawResult` 形参，并入 CAS `Updates(map)` 原子落库（超时段无上游查询传 `""`）
- **复用**: `GeneralFinalVideoResponse.RawResult`（gemini 已用）+ `dbmodel.UpdateVideoResult`（已存在），零新增基础设施
- **影响范围**: 无 schema 变更（`videos.result` text 列已存在）；不触碰 `quota`/`store_url`/`status` 逻辑；通用查询路径仅对带 `RawResult` 的响应生效，其它 provider 不受影响；存量任务 `result` 仍空，仅对改动后新完成任务生效
- **后续（未做）**: 拿到上游原文后可评估"视频计费优先上游 `cost`、缺失回退按秒表"，与图片侧统一——本次仅留存，不改计费口径
- **验证**: `go build ./... && go vet ./...` 通过
- **关联计划**: `docs/plans/2026-09-06-flux-video-result-raw-json.md`

---

### feat(flux-video): 创建响应返回 polling_url + 服务端兜底对账器（4h 超时判失败退款）

- **分支**: `flux-video`
- **类型**: 新功能
- **背景**: (1) `/v1/flux-3-video` 创建成功后客户端缺少标准轮询地址；(2) flux video 状态推进原本 100% 依赖客户端主动查询，若客户端提交后不再查询，任务永远卡 processing、不结算、不退款（图片侧 `StartFluxReconciler` 只扫 images 表，覆盖不到 videos）。
- **涉及文件**:
  - `relay/model/general.go` — `GeneralVideoResponse` 增加 `PollingUrl string` (`json:"polling_url,omitempty"`)
  - `relay/channel/interface.go` — `VideoTaskResult` 增加 `PollingUrl`（客户端代理端点，与承载 BFL 上游 polling_url 的 `Credentials` 严格区分）
  - `relay/channel/flux/video_adaptor.go` — `HandleVideoRequest` 用 `config.ServerAddress` 拼 `{ServerAddress}/flux/v1/get_result?id={taskId}` 填 `PollingUrl`（BFL/Replicate 通用）
  - `relay/controller/video.go` — 提交响应把 `taskResult.PollingUrl` 带进 `GeneralVideoResponse`
  - `controller/flux_video_reconciler.go`（新增）— 仿 `flux_reconciler.go` 的服务端兜底对账器
  - `main.go` — 紧邻 `StartFluxReconciler` 注册 `StartFluxVideoReconciler`
- **对账器设计**（对齐 `StartFluxReconciler`）: 复用 `ENABLE_VIDEO_TASK_POLLER` 开关（`isFluxReconcilerEnabled`）；30s 间隔；`sync.Mutex` `TryLock` 防重入；50 并发信号量；两段式——① 超 4 小时（`fluxVideoExpireSecs`）仍 processing 直接判失败退款，② 4h 内查上游对账（复用 `flux.VideoAdaptor.HandleVideoResult(nil,...)`，内部区分 BFL/Replicate，BFL 用落库 polling_url 命中集群）。
- **退款幂等**: `succeed`/`failed` 均以 `Where(status="processing").Updates(...)` 做 CAS，失败退款以 `RowsAffected>0` 门控，仅赢得终态转换的一次退款——规避 gemini poller 失败段无门控的重复退款隐患。
- **兼容性**: `polling_url` 为 omitempty，其他 provider 响应不变；对账器未开启 `ENABLE_VIDEO_TASK_POLLER` 时零影响；无 schema 变更。
- **验证**: `go build ./... && go vet ./...` 通过。
- **关联计划**: `docs/plans/2026-09-06-flux-video-polling-url-and-poller.md`

---

### fix(flux-video): 轮询改用上游 polling_url，修复 BFL 多集群路由导致的 "Task not found"

- **分支**: `flux-video`
- **类型**: 修复
- **背景**: flux-3-video BFL 原生任务提交成功（拿到 id）后，轮询立即返回 HTTP 404 `{"status":"Task not found"}`。根因：`HandleVideoResult` 丢弃上游返回的 `polling_url`，改用 `id` 自拼 `api.bfl.ai/v1/get_result?id=`。BFL 官方文档明确要求查询**必须**用响应返回的 `polling_url`——全局/区域端点做多集群路由，任务只在被分配到的集群可查，自拼全局 URL 打错集群即 404。直接后果：BFL 原生 flux-3-video 结构性几乎全挂；上一提交（404→判失败→退款）掩盖根因，把上游已正常生成的视频误判 failed 扔掉并退款。
- **涉及文件**:
  - `relay/channel/flux/video_adaptor.go` — `submitBFLVideo`/`submitReplicateVideo` 返回值增加 `pollingURL`（BFL 捕获 `submitResp.PollingURL`，Replicate 恒空）；`HandleVideoRequest` 把 pollingURL 塞进 `VideoTaskResult.Credentials`（复用现有 `UpdateVideoCredentials` 保存路径）；`HandleVideoResult` BFL 分支：`videoTask.Credentials` 以 `http` 开头即作 queryURL，否则回退自拼 URL
  - `relay/channel/flux/video_model.go` — 更新 `FluxVideoSubmitResponse.PollingURL` 注释
- **兼容性**: 复用 `videos.credentials` 字段，无 schema 变更；Replicate 分支 credentials 空→走原逻辑不受影响；存量卡死任务 credentials 空→回退自拼→404 时现有退款兜底照常
- **保留**: 404→退款逻辑保留，作为真失败（任务过期/无效 id）兜底
- **仍未闭口**: 图片侧同类自拼 URL（`adaptor.go:369、859`）为间歇性 "Task not found" 隐患，本次未处理仅标记
- **验证**: `go build ./... && go vet ./relay/channel/flux/...` 通过
- **关联计划**: `docs/plans/2026-09-06-flux-video-polling-url.md`

## 2026-09-06

### fix(flux-video): 上游 404/"Task not found" 判失败触发退款，修复视频永久卡 processing

- **分支**: `flux-video`
- **类型**: 修复
- **背景**: 测试环境一条 flux-3-video 任务（task_id `10bbd52a...`）一直 processing。排查确认：任务提交成功并扣费后，客户端从未查询过结果（Loki `job=one-api-test` 全天对该 id 仅命中人工测试 1 行），而 flux 视频**无服务端兜底轮询**（`flux_reconciler.go` 只扫 images 表），状态推进 100% 依赖客户端查询。更致命的是——即便补查，BFL 对过期任务返回 HTTP 404 `{"status":"Task not found"}`，而 `SendVideoResultQuery` 不校验状态码、`HandleVideoResult` 的 switch 把 "Task not found" 落 default 分支误判为 `processing`，导致永远不转 failed、永不退款。
- **涉及文件**:
  - `relay/channel/flux/video_model.go` — 新增常量 `UpstreamStatusTaskNotFound = "Task not found"`
  - `relay/channel/flux/video_adaptor.go` — `HandleVideoResult`（BFL）与 `handleReplicateVideoResult`（Replicate）均接收 `resp` 并按状态码分类：HTTP 404 → `failed`（触发退款）；其余非 2xx（401/403/429/5xx）→ 返回错误交上层重试（不判失败、不退款）；BFL switch 追加 `UpstreamStatusTaskNotFound` 归入失败
- **退款安全性**: 复用现有 `UpdateVideoTaskStatus` → `CompensateVideoTask` 链路，`needRefund=(oldStatus!="failed" && status=="failed")` 幂等，重复查询已 failed 任务不会重复退款
- **未改动**: 不动 `SendVideoResultQuery` 签名（8 个调用方，改动波及 keling/gemini/luma/doubao/pixverse/ali），状态码判断收敛在 flux 适配器内
- **仍未闭口（P1，另行排期）**: flux 视频缺服务端兜底 poller + 成功结果未转存 R2（signed URL 短时有效，客户端错过就绪窗口仍会丢视频）；processing 超时自动退款机制。本次仅修"补查时能正确终结并退款"的正确性缺陷
- **验证**: `go build ./... && go vet ./relay/channel/flux/...` 通过；直连 BFL 复核该 task_id 确为 404「Task not found」

## 2026-09-04

### fix(flux-video): Replicate flux-3 按实测 schema 修 duration 422 与 resolution 计费口径

- **分支**: `flux-video`
- **类型**: 修复
- **背景**: 用真实 `REPLICATE_API_KEY` 跑通 `black-forest-labs/flux-3` 完整流程（提交→轮询→输出），核对官方 Input/Output schema 后发现两处真实缺陷。
- **涉及文件**:
  - `relay/channel/flux/video_model.go` — 新增 `normalizeReplicateDuration`（duration 归一为字符串枚举 `auto`/`5`~`20`，越界钳边）、`normalizeBillingResolution`（`720p→hd`/`1080p→fhd`）；`buildReplicateVideoInput` 的 duration 改用字符串化输出
  - `relay/channel/flux/video_adaptor.go` — `HandleVideoRequest` 计费入口改用 `normalizeBillingResolution`
- **修复点**:
  - **duration 422**：Replicate `duration` 是字符串枚举，客户端按 BFL 习惯传 JSON 数字 `5` 会被上游 Pydantic 校验拒绝（422）。强制字符串化下发。
  - **resolution 计费口径**：Replicate 原生 `720p`/`1080p` 匹配不到计费规则的 `hd`/`fhd`，直传 `1080p` 会落兜底通配价（0.17）少收一半。计费前归一到 hd/fhd。
- **实测确认**: 字段名 BFL/Replicate 同源全对（无未知字段 422 风险）；Output 为单个 mp4 URL；`metrics.video_output_duration_seconds` 提供上游真实时长
- **已知未闭口**: `duration=auto`/缺省仍按 5 秒估算计费（资损口子），正解为"按 metrics 真实时长结算"，已排期为下一轮（C），因涉及 BFL/Replicate 计费机制分叉与 videos 表补扣流转
- **关联计划**: `docs/plans/2026-09-04-replicate-flux-video.md`（含实测 schema 与流程记录）
- **验证**: `go build ./... && go vet ./relay/channel/flux/...` 通过；gofmt 无差异

### feat(flux-video): flux-3-video 增加 Replicate 上游（baseURL 分支，同名共价）

- **分支**: `flux-video`
- **类型**: 新功能
- **背景**: Replicate 上线 `black-forest-labs/flux-3` 视频生成。让 `flux-3-video` 既能走 BFL 原生，也能走 Replicate，由渠道 baseURL 决定（与 flux 图片同构）。
- **涉及文件**:
  - `relay/channel/flux/video_model.go` — 新增 `ReplicateVideoModelMap`、`buildReplicateVideoInput`（hd→720p/fhd→1080p、keyframes→images、去掉 mode 交由上游推断）、分辨率/keyframes 转换 helper；轮询响应复用现有 `ReplicateResponse`
  - `relay/channel/flux/video_adaptor.go` — `HandleVideoRequest`/`HandleVideoResult` 各加 `isReplicate(baseURL)` 分支：Replicate 用 Bearer + `POST /v1/models/{id}/predictions` 提交、`GET /v1/predictions/{id}` 轮询；提交逻辑拆为 `submitBFLVideo`/`submitReplicateVideo`，计费在提交后共用一段（方案 A）
- **计费**: 方案 A 同名共价——BFL/Replicate 共用现有 `flux-3-video` 按秒规则，视频计费链路不吃渠道折扣，两家计费一致
- **影响范围**: 不影响 BFL flux-3-video（分支互斥）与 flux 图片 Replicate 链路（图片走 Adaptor、视频走 VideoAdaptor）；无 schema 变更；路由/distributor/helper/计费规则均无需改
- **已知限制**: keyframes 的 [秒,图] 对形态不支持（仅 string/[]string）；输出直接透传 Replicate 签名 mp4 URL（不转存 R2）；Replicate flux-3 真实按秒单价待核，暂与 BFL 同价
- **关联计划**: `docs/plans/2026-09-04-replicate-flux-video.md`
- **验证**: `go build ./... && go vet ./...` 通过；gofmt 无差异

### feat(flux-video): flux-3-video 专用路由（BFL 原生形态）

- **分支**: `flux-video`
- **类型**: 新功能
- **背景**: 让客户端可用与 BFL 一致的专用路径调用 flux-3-video，而非仅通用 `/v1/video/generations` + `model` 字段。
- **涉及文件**:
  - `middleware/distributor.go` — `getModelRequest` 加 `/v1/flux-3-video` 分支，按路径硬编码注入 `model="flux-3-video"`（BFL 原生 body 无 model，参照 kling/ali 做法）
  - `router/relay-router.go` — 新增提交路由 `POST /v1/flux-3-video`→`RelayVideoGenerate`（挂 Distribute 段）
  - `controller/flux.go` — 改造 `GetFlux` 为图片/视频统一分发：图片 taskId 未命中时回退查 videos 表，命中走 `relaycontroller.GetVideoResult`；查询复用现有 `GET /flux/v1/get_result?id=`（避免与图片路由重复注册 panic）
- **影响范围**: 通用 `/v1/video/generations` 与图片查询逻辑均不变；完全复用已实现的 flux VideoAdaptor / 计费 / videos 表；无 schema 变更
- **已知不一致**: 提交走 `/v1/flux-3-video`、查询走 `/flux/v1/get_result`（提交不能进 `/flux/v1/*model` 通配，否则被当图片模型）
- **关联计划**: `docs/plans/2026-09-04-flux3-video-dedicated-route.md`
- **验证**: `go build ./... && go vet ./...` 通过；gofmt 无差异

### feat(flux-video): 对接 BFL FLUX 3 Video 模型

- **分支**: `flux-video`
- **类型**: 新功能
- **背景**: 在既有 Flux 渠道（`ChannelTypeFlux=46`，BaseURL 已是 `https://api.bfl.ai`）上新增 `flux-3-video` 视频生成的 `VideoAdaptor`，异步「POST 提交 → 拿 id → GET 轮询到 Ready」，结构对齐 luma；认证用 `x-key` header。
- **涉及文件**:
  - `relay/channel/flux/video_model.go`（新增）— `FluxVideoRequest`（mode/prompt/keyframes/start_video/draft_cache/resolution/duration/aspect_ratio/generate_audio/safety_tolerance/draft/version）、`FluxVideoSubmitResponse`、`FluxVideoPollingResponse`、审核失败状态常量
  - `relay/channel/flux/video_adaptor.go`（新增）— 实现 `channel.VideoAdaptor`，provider=`flux`；`HandleVideoRequest` 提交并算 quota，`HandleVideoResult` 轮询映射 `Ready→succeed / Error·Moderated→failed / 其余→processing`
  - `relay/channel/video_helper.go` — 新增 `XKeyAuthHeaders`
  - `relay/helper/main.go` — `GetVideoAdaptor` 加 `flux-3-video` 前缀 case；`GetVideoAdaptorByProvider` 加 `"flux"` case
  - `common/video-pricing.go` — `DefaultVideoPricingRules` 加 flux-3-video 按秒计费（HD=$0.17/s；FHD=$0.34/s ⚠️占位；兜底 $0.17/s，USD）
  - `common/model-ratio.go` — `DefaultModelPrice` 加 `"flux-3-video": 0.85` 兜底
- **影响范围**: 不影响 flux 图像生成（分发链路独立）；无数据库 schema 变更（复用 `Video` 表字段）
- **待核对**: ⚠️ FHD 单价 $0.34/s 为占位估算、draft 折扣未知——上线前需去 bfl.ai/pricing 计算器逐档核对；BFL 价格档实为「每帧 MP」定义的 hd/fhd 分档
- **关联计划**: `docs/plans/2026-09-04-flux3-video.md`
- **验证**: `go build ./... && go vet ./...` 通过；gofmt 无差异

## 2026-09-02

### feat(auto-disable): abilities 持久化模型级禁用原因 + 整渠道禁用文案拼接真实上游错误

- **分支**: `feat/ability-disable-reason`
- **类型**: 新功能（含 schema 变更）
- **背景**: 模型级自动禁用只落 `auto_disabled` / `auto_disabled_time`，上游真实错误只进系统日志；「最近使用的模型全部被自动禁用」升级为整渠道禁用时，`channels.auto_disabled_reason` 只能写通用文案，最后被禁模型的真实上游错误已丢失，排查需翻日志
- **涉及文件**:
  - `model/ability.go` — `Ability` 新增 `AutoDisabledReason varchar(1024)` 列（AutoMigrate 自动加列）；`AutoDisableModelOnChannel` 落库按 rune 截断的原因；`EnableModelOnChannel` 恢复时清空防残留；新增 `GetLatestAutoDisabledModelReason`（按 time DESC 取最新一条，走 channel_id 索引）
  - `monitor/channel.go` — `DisableChannelByRecentUsage` 取最后被禁模型的 (model, reason) 拼接 `最近使用中的 N 个模型全部被自动禁用，最后模型禁用原因：<上游错误>（模型：<model>）`；reason 拼接抽为 `composeUsageDisableReason` 纯函数；模型名传入 `channels.auto_disabled_model`（原为空）。查询失败或存量空值回退通用文案，不引入新失败路径
  - `model/ability_disable_reason_test.go`、`monitor/channel_test.go` — 单测（写入/截断/清空/DESC 查询/文案拼接回退）
- **影响范围**: 前端零改动（仍读 `auto_disabled_reason`），飞书/邮件通知自动受益；多 Key、metric、filter 巡检等原因来源不变
- **数据迁移**: 无需手工 SQL；保守起见可由用户决策提前执行 `ALTER TABLE abilities ADD COLUMN auto_disabled_reason varchar(1024) NOT NULL DEFAULT '';`
- **关联计划**: `docs/plans/2026-08-31-ability-disable-reason.md`
- **验证**: `go build ./... && go vet ./...` 通过；`go test ./model/ ./monitor/` 相关用例全绿

### feat(auto-disable): 整渠道自动禁用改为「模型被禁即刻触发 + 可配置窗口 + 去抖动」

- **分支**: `dynamic-priority`
- **类型**: 新功能（让真实流量能即时下线「账户级故障但冷模型无流量」的渠道，不再依赖手动巡检兜底）
- **涉及文件**:
  - `common/config/config.go` — 新增 `ChannelUsageWindowMinutes = 60`（「最近使用模型」窗口，分钟，可运营配置）
  - `model/option.go` — OptionMap 注册 + `updateOptionMap` case（用 `setPositiveIntOption` 带校验，<=0 保持默认）
  - `model/channel_disable_by_usage.go` — 抽内部 `shouldDisableByRecentUsage(channelId, extraUsed)`：①窗口改用 `config.ChannelUsageWindowMinutes` ②删除 stabilizeCutoff 抖动窗口（刚禁即计入）③渠道已非 enabled 时短路 ④支持并入额外模型。新增即刻入口 `ShouldDisableChannelByRecentUsageImmediate(channelId, triggerModel)`，保留周期入口 `ShouldDisableChannelByRecentUsage(channelId)`
  - `monitor/channel.go` — `DisableModelOnChannelWithStatusCode` 在模型级禁用成功后同步调用即刻判定并触发 `DisableChannelByRecentUsage`（本函数已在 `processChannelRelayError` 异步协程内，不阻塞用户请求）
  - `model/channel_disable_by_usage_test.go` — 重写：删除抖动相关用例，新增去抖动/窗口可配置/triggerModel 并入/渠道已禁短路等用例
  - **前端**（独立仓库 `~/code/ezlinkai-web`，main 分支）— `sections/setting/view/settingPage.tsx` 运营设置加「渠道最近使用窗口（分钟）」整型配置项（state + options 读取 + 提交 payload + 输入框渲染）
- **问题根因**: 真实流量的自动禁用是「被动 + 模型级」——只禁被真实请求打到的 (渠道,模型) ability，整渠道禁用要等「最近使用模型全禁」。旧判定窗口硬编码 24h、由恢复探针周期兜底触发（随 `AutoTestChannelFrequency`）、且有 20min 抖动窗口，导致账户欠费但冷模型无流量的渠道长期潜伏，必须手动 `test-channels` 才下线
- **风险与安全网**: 去抖动后上游瞬时抖动可能连锁禁整渠道；安全网 = 恢复探针 `recoverAutoDisabledModels` 逐模型探测救回。model_metrics 每 5 分钟聚合，即刻判定靠 triggerModel 显式并入兜底聚合滞后，周期入口继续兜底漏判
- **已知限制（待修 #1）**: model_metrics 为小时桶，判定查询 `hour_timestamp >= windowStart` 在窗口 <60 分钟时会把当前小时桶整个排除，导致 `used=0`、整渠道禁用静默失效。默认 60 分钟不触发（窗口长度=桶粒度使当前桶恒被包含），但前端已开放 min=1。修复方向：`windowStart` 下取整到整点桶 `FloorHour(now-窗口秒数)`
- **验证**: `go build ./... && go vet ./...` 通过；`go test ./model/... ./monitor/...` 全绿；前端 `tsc --noEmit` 无 settingPage 相关错误
- **关联计划**: `docs/plans/2026-09-02-immediate-channel-disable.md`

## 2026-08-27

### refactor(auto-disable): 恢复探针改 DESC 排序 + 并发全量 + 僵尸退避

- **分支**: `auto-disable-refactor`
- **类型**: 重构（生产事故驱动）
- **背景**: jsy 站点渠道 62395 的 gpt-5.5 反复被 401 误禁后**从不自动恢复**，只能人工救回。Loki 日志坐实：恢复探针每轮 `candidates=877 processed=100 recovered=0`——`recoverModelsMaxPerRound=100` 硬顶 + `auto_disabled_time ASC` 排序，导致测不通的老僵尸永占前 100 名额，最近被禁的活跃渠道排队尾、**从未被探测**（死锁）
- **涉及文件**:
  - `model/ability.go` — `GetAutoDisabledAbilities` 排序 `ASC` → `DESC`（优先探测最近被禁、最可能自愈的）
  - `controller/channel-test.go` — 新增进程内僵尸退避表（失败指数退避 5m~6h，成功清除，每轮 prune 防泄漏）；`recoverAutoDisabledModels` 串行 for → worker pool 并发；`recoverModelsMaxPerRound` 100 → 2000（纯兜底）
  - `common/config/config.go` — 新增 `RecoverConcurrency = env.Int("RECOVER_CONCURRENCY", 16)`
  - `model/ability_test.go`、`controller/channel_recover_backoff_test.go` — 单测（DESC 排序 + 退避表，含 -race）
- **效果**: 僵尸进退避期后被排除，候选骤降到「新禁 + 退避到期」小集合，16 路并发一轮跑完；62395 这类被误禁的渠道可自动恢复，无需人工介入
- **未处理**: 禁用侧号池瞬时 401 即禁的敏感问题（后续可加抖动窗口）
- **关联计划**: `docs/plans/2026-08-27-recover-probe-desc-concurrent.md`
- **验证**: `go build ./... && go vet ./...` 通过；`go test ./controller/ ./model/` 通过

### fix(channel-test): 默认测试模型改为 channel.Models 列表末尾

- **分支**: `auto-disable-refactor`
- **类型**: 小改进
- **背景**: testChannel 无 specifiedModel + 无 channel.TestModel 时，之前 fallback 到 `channel.Models split(",")[0]`。生产实测：因上游同步 (`channel_upstream_update`) 返回的 Models 列表第一个常是**已下线的老模型**（如 gemini-1.5-flash），触发 404 误判。约定新 model 追加到末尾，取末尾能大幅降低选到老模型的概率
- **涉及文件**:
  - `controller/channel-test.go:352` — `modelNames[0]` → `modelNames[len(modelNames)-1]`
- **优先级链保持不变**:
  1. handler 传入的 model 参数（如 skill `--model`）
  2. `channel.TestModel` 字段（每个渠道自配）
  3. `channel.Models` **末尾** ← 本次变更（原为首个）
- **局限**: "末尾 = 最新" 只是约定不是保证。真正精准的做法是让运维填 `channel.TestModel`，或未来加 Options 里 per-type 的 default test model
- **验证**: `go build && go vet` 通过

### fix(channel-test): filter 分派只按"命中自动禁用规则"判定，修复 model_not_found 404 误判

- **分支**: `auto-disable-refactor`
- **类型**: Bug 修复（生产事故驱动）
- **根因**: filter scope 之前的分派逻辑 `failed = (err != nil) || ShouldDisableChannel || timeout` 过度激进，把 404 model_not_found、临时网络错误、响应超时全当"渠道失效"。生产实测：JSY 站点跑 `--prefix gemini` 时服务端 testChannel 自选到已下线的 `gemini-1.5-flash`，返回 404 `not found for API version v1beta`，本来正常的渠道被大规模误禁到 auto_disabled=3
- **涉及文件**:
  - `relay/util/common.go` — 抽 `MatchesDisableRule` 纯规则函数（不受 `AutomaticDisableChannelEnabled` 全局开关门控）；`ShouldDisableChannel` 变成 `MatchesDisableRule` + 全局开关的包装（业务请求路径行为完全不变）
  - `controller/channel-test.go` — filter 分派逻辑重构：只按 `MatchesDisableRule` 命中判定禁用；恢复用严格 `err==nil && openaiErr==nil`；测失败但未命中规则的**打 warning 但不禁用**
- **新分派语义**:
  ```
  filter 循环:
    命中规则 (关键词/401/特定 Type/Code) && enabled → 禁用为 auto_disabled
    严格测通 (err=nil && openaiErr=nil) && !enabled → 恢复为 enabled
    测失败但未命中规则 → 打 warning 日志跳过（避免 model_not_found 类 404 误判）
    其他 → no-op
  ```
- **移除的过度激进条件**:
  - `err != nil` 单独作为禁用理由 → 移除（404/网络错误/HTTP 层错误不该视为失效）
  - `milliseconds > disableThreshold` 超时禁用 → 移除（filter 是主动巡检，不做超时禁用）
- **业务请求路径行为保持不变**: `ShouldDisableChannel` 语义与门控完全一致，`controller/relay.go` 等 caller 不受影响
- **验证**: `go build && go vet` 通过；handler/filter SQL 测试全绿
- **关联计划**: `docs/plans/2026-08-27-channel-filter-healthcheck.md`

### feat(channel-test): scope=filter 加 model 参数支持，避免服务端选老模型被 404 误判

- **分支**: `auto-disable-refactor`
- **类型**: 增强（生产事故驱动）
- **触发**: 生产环境跑 `/test-channels --site JSY --prefix gemini` 触发大量 404 `models/gemini-1.5-flash is not found for API version v1beta`——服务端 testChannel 内部自选到已被 Google 下线的老模型，导致本来正常的渠道被误判为失效并禁到 auto_disabled=3
- **涉及文件**:
  - `controller/channel-test.go` — `TestChannels` handler 加 `model` query param 解析（filter scope 生效，可选）；`testChannels` 签名扩展 `specifiedModel string`；循环内 `testChannel(channel, specifiedModel, true)` 传入；两处 startup/tick caller 更新为 `""`
  - `.claude/skills/test-channels/scripts/batch_test.sh` — 加 `--model` 参数，透传到 API
  - `.claude/skills/test-channels/SKILL.md` — 参数说明 + 示例（含"救回被老模型误判"用例）
- **API 契约扩展**:
  ```
  GET /api/channel/test?scope=filter&keyword=<>&type=<>&status=<>&model=<name>
  ```
  - `model` 可选：传了强制用此 model 测试，不传保持现状（服务端 testChannel 内部自选）
  - 只在 filter scope 生效（避免影响 scope=all/disabled/auto_disabled 现有行为）
- **使用**:
  ```bash
  # 指定测试模型
  /test-channels --site JSY --prefix gemini --model gemini-2.0-flash-exp

  # 救回被老模型误判禁的
  /test-channels --site JSY --prefix gemini --status 3 --model gemini-2.0-flash-exp
  ```
- **skill 侧新增**: `--site <NAME>` 多站点支持（同一 .env 内多套 `${SITE}_URL` / `${SITE}_API_KEY`）
- **验证**: `go build && go vet` 通过；handler 测试 4 个全绿
- **关联计划**: `docs/plans/2026-08-27-channel-filter-healthcheck.md`

### feat(channel-test): 新增 scope=filter 精准巡检 —— 按 keyword/type/status 筛选 + 测通恢复 + 测失败禁用

- **分支**: `auto-disable-refactor`
- **类型**: 新功能（补齐"精准范围 × auto_disabled 语义 × 恢复能力"三者交集）
- **涉及文件**:
  - `model/channel.go` — `GetAllChannelsForTest` 签名扩展（新增 keyword/channelType/statusList 参数）+ 新增 `case "filter"` 分支
  - `controller/channel-test.go` — `TestChannels` handler 解析 filter 参数（keyword/type/status CSV）+ 参数校验（keyword 或 type 至少一个、status 值域 1-3）；`testChannels` 内部签名扩展 + 独立 `filterCheckLock` + 循环内 filter 分派逻辑；两处 startup/tick caller 更新
  - `model/channel_filter_test.go` — 新增。7 个测试覆盖 SQL filter 分支（keyword-only、type-only、默认 status、CSV 多状态、keyword+type 联合、只测 manually_disabled、backward-compat）
  - `controller/channel_filter_handler_test.go` — 新增。4 个测试覆盖 handler 参数校验层（缺 keyword/type、非法 type、status 越界、status 含非数字）
  - `docs/plans/2026-08-27-channel-filter-healthcheck.md` — 新增。方案 + 决策
- **API 契约**:
  ```
  GET /api/channel/test?scope=filter&keyword=<>&type=<>&status=<csv>
  ```
  - keyword 或 type 至少一个（否则 400）
  - status 逗号分隔多状态（默认 `1`）
- **分派语义**（status 参数即用户意图声明）:
  - 测失败 && status=1（enabled）→ `DisableChannelSafelyWithStatusCode` → auto_disabled=3
  - 测通 && status ∈ {2, 3} → `UpdateChannelStatusById(id, enabled)` → status=1
  - 其他组合 no-op
- **门控策略**（与现有 scope=all 不同）:
  - 禁用**不受** `AutomaticDisableChannelEnabled` 门控
  - 恢复**不受** `AutomaticEnableChannelEnabled` 门控
  - 理由：主动调 API = 运维意图明确
  - `channel.AutoEnabled=false` 熔断锁死的渠道**跳过**巡检（尊重熔断决策）
- **并发**: 独立 `filterCheckLock`，与 `testAllChannelsRunning` 分离。filter 巡检和 scope=all 全量测试可并发运行
- **向后兼容**: `scope=all/disabled/auto_disabled` 语义完全不变；`GetAllChannelsForTest` 现有 caller 统一升级到新签名（`""`/`nil`/`nil`）
- **使用场景**:
  1. 批次事件清算：`?scope=filter&keyword=mi-tl-oai&type=1` 精准清 mi-tl-oai openai
  2. 主动恢复批次：`?scope=filter&keyword=mi-tl-oai&type=1&status=3` 巡检自动禁用的看能否救回
  3. 混合巡检：`?scope=filter&type=24&status=1,3` 一次禁失效救复活
- **验证**:
  - `go build ./... && go vet ./...` 通过
  - `go test ./model/ ./controller/ -run "Filter|filter"` 全绿（11 个新增测试）
- **关联计划**: `docs/plans/2026-08-27-channel-filter-healthcheck.md`

### refactor(auto-disable): 收尾判定从恢复探针尾部剥离为独立 goroutine（P1）

- **分支**: `auto-disable-refactor`
- **类型**: 重构（解耦调度依赖，修复线上"漏禁"根因之一）
- **涉及文件**:
  - `controller/channel-test.go` — 新增 `evaluateUsageBasedChannelDisable`（独立收尾判定，不看 `AutomaticEnableChannelEnabled`、不受 `recoverModelsMaxPerRound=100` 截断）+ `StartUsageBasedDisableEvaluator` 主循环（周期同 `AutoTestChannelFrequency`）+ 包变量 hook `disableChannelByRecentUsageFn`（测试注入用）；移除 `recoverAutoDisabledModels` 尾部 718-739 的收尾循环，替换为指向新函数的注释
  - `model/ability.go` — 新增 `GetChannelsWithAutoDisabledAbilities`：`SELECT DISTINCT a.channel_id FROM abilities a JOIN channels c ON c.id = a.channel_id WHERE a.auto_disabled=1 AND c.status = ChannelStatusEnabled`。**主动过滤 manually_disabled**，规避 `AutoDisableChannelById` pre-existing 未防御 status=2 会覆盖为 status=3 的 bug（下游修复留 P2）
  - `main.go` — 新增 `go controller.StartUsageBasedDisableEvaluator()`，紧跟 `AutomaticallyTestChannels` 拉起
  - `model/ability_test.go` — 追加 `TestGetChannelsWithAutoDisabledAbilities` 覆盖 4 种渠道状态过滤（enabled+auto_disabled abilities / manually_disabled / auto_disabled / enabled 无 auto_disabled abilities）
  - `controller/evaluate_usage_disable_test.go` — 新增测试文件，5 个场景：全局开关关 / 非 master / 单渠道触发 / 多渠道混合 / 候选查询失败安全退出。用 sqlite 起 abilities+channels+model_metrics 三表跑集成，hook `disableChannelByRecentUsageFn` 观察调用
  - `docs/plans/2026-08-27-auto-disable-refactor.md` — 新增。P1/P2/P3 三阶段完整方案 + 历史数据处理脚本
- **解决的问题（P1 定位）**:
  1. **收尾判定被 100 上限截断**：线上实测 18020 待恢复候选，`recoverModelsMaxPerRound=100` 每轮只取 top 100，`ShouldDisableChannelByRecentUsage` 尾部收尾只能覆盖被截断后的候选集。若某渠道所有模型都排在 100 之后（如 channel 80919 排第 15385 位），永久轮不到评估
  2. **依赖"启用"开关**：收尾判定挂在 `recoverAutoDisabledModels` 头部 `if !config.AutomaticEnableChannelEnabled return` 之后。运维出于安全考虑关掉自动启用时，自动禁用的收尾判定被间接阉割 —— 语义耦合、名字有欺骗性
- **未处理（留 P2/P3）**:
  - AutoDisableChannelById 未防御 status=manually_disabled（本 PR 只在 SELECT 端规避，未在 UPDATE 端根治）
  - evaluator 未检查 channel.AutoEnabled（熔断锁死后运维手动 re-enable 会被立刻覆盖）
  - startup run 与 AutomaticallyTestChannels 并发无序（老僵尸 abilities 可能未获恢复探针机会就被禁）
  - 720 渠道同轮触发时飞书/邮件通知无 rate limit
  - 恢复队列僵尸退火 + 死亡机制（P2）
  - Prometheus 观测四指标（P3）
  - 9-angle 代码审计发现的 P0 findings 已记入 plan doc，本次上线前不修，待 P1 上线观察后决策
- **历史数据处理**（P1 上线之前必须完成）:
  - 分档 SQL 直改 720 个漏禁渠道：`>3d` 不消耗熔断额度、`1h-3d` 消耗 1 次、`<1h` 不动交给 P1 处理
  - 备份 → 分档 UPDATE → 重启节点刷缓存 → 飞书发运维通报（非告警）
  - 具体脚本见 plan doc "历史数据处理脚本" 章节
- **兼容性**:
  - `AutomaticDisableChannelEnabled=false`：evaluator 入口 return，与现状一致
  - `AutoTestChannelFrequency=0`：主循环 sleep 1min 轮询等待
  - Multi-key 渠道：`disableChannelInternalWithStatusCode` 前置退出，天然跳过
  - 无 schema 变更，无迁移风险
- **验证**: `go build ./... && go vet ./...` 通过；单元测试见新增 5+1 个用例
- **关联计划**: `docs/plans/2026-08-27-auto-disable-refactor.md`

---

## 2026-08-26

### fix(auto-disable): UpdateChannel 保存时重读熔断内部字段，避免 lost-update 静默回滚锁死

- **分支**: `dynamic-priority`
- **类型**: Bug 修复（代码审计发现）
- **涉及文件**:
  - `controller/channel.go` — `UpdateChannel` handler 在 `channel.Update()` 之前从 DB 重读 `auto_disable_count`、`auto_disable_window_start`、`auto_disabled_reason/time/model` 覆盖到 channel 结构；对 `auto_enabled` / `auto_disabled` 仅当 rawBody 未显式提供时才用 DB 最新值
- **问题根因**: `existingChannel := *model.GetChannelById(id)` 是打开编辑页时读的快照，管理员在页面停留期间 `AutoDisableChannelById` 可能已经把 count 加到 3 并锁死 `auto_enabled=false`；保存时 `channel.Update()` 内部 `Updates(channel struct)` 会用陈旧的 count 值覆盖 DB（非零 int 不被跳过），而 `Select("auto_enabled").Updates(map)` 更是强制写陈旧的 `auto_enabled=true`——熔断锁死被静默回滚且无告警
- **修复策略**: 保存前一次 SELECT 重读 5 个内部字段 + 条件性重读 2 个可编辑字段。窗口极窄（毫秒级），实际并发场景基本消除；若并发极高仍有残留 TOCTOU，属于可接受的最后一毫秒竞态
- **验证**: `go build && go vet` 通过；`go test ./model/...` 全绿（无回归）
- **关联审计**: 本次改动前的 9-angle 代码审计（`superpowers:code-review` skill）发现，B 类 finding

### feat(auto-disable): 整渠道自动禁用引入 24h 熔断计数 + 达阈锁死 auto_enabled

- **分支**: `dynamic-priority`
- **类型**: 新功能（防止误判反复救火，为持续故障渠道设终止条件）
- **涉及文件**:
  - `common/constants.go` — 新增 `ChannelAutoDisableCircuitThreshold=3`、`ChannelAutoDisableCircuitWindowSeconds=86400`、`ChannelAutoDisableProbeBackoff=[15m,30m,60m]`
  - `model/channel.go` — Channel struct 加 `AutoDisableCount int` + `AutoDisableWindowStart int64`；`AutoDisableChannelById` 事务内累加计数、跨窗口重置、达阈单独 `Select("auto_enabled").Updates` 锁死；`UpdateChannelStatusById` + `BatchUpdateChannelStatus` 手动启用时清零 count/window（不动 auto_enabled）
  - `controller/channel-test.go` — `recoverAutoDisabledModels` 在 `!AutoEnabled` 检查后加退避跳过：`AutoDisableCount>0` 且距 `AutoDisabledTime` 不足 backoff[count-1] 就 skip
  - `model/channel_auto_disable_count_test.go` — 新增。覆盖首次触发/达阈锁死/窗口过期重置/AutoDisabled=false 前置退出/MultiKey 前置退出/已 auto_disabled 幂等/手动启用清零/批量启用清零 8 个场景
  - `docs/plans/2026-08-26-auto-disable-circuit-breaker.md` — 新增。方案与决策
- **解决的问题**:
  1. **反复救火**：整渠道被自动禁用后，恢复探针可能刚救起就再挂，运维疲于奔命。加入 15/30/60min 指数退避，让探针不再高频重试。
  2. **持续故障无终止条件**：key 长期失效或上游长期不可用的渠道被一救再救。24h 内触发 3 次整渠道禁用直接 `auto_enabled=false` 锁死，管理员必须显式介入。
- **保留的现有机制**（不改）:
  - 模型级隔离 `AutoDisableModelOnChannel`：一个渠道 60 个模型中只有 vision 挂，仍只禁 vision
  - 只有升级到整渠道禁用（`AutoDisableChannelById` 的 4 条调用路径）才触发计数 +1
  - Multi-key / AutoDisabled=false 的渠道天然不进计数逻辑（前置退出继承）
- **兼容性**: 新字段 default=0，历史数据无迁移风险；GORM AutoMigrate 启动即生效；手动启用只清零计数不动 auto_enabled —— 锁死后必须在 UI 显式打开 auto_enabled 才能重新参与自动救援
- **验证**: `go build && go vet` 通过；`go test ./model/... -run "AutoDisable|UpdateChannelStatus|BatchUpdateChannelStatus"` 8 个新增子测试全绿
- **关联计划**: `docs/plans/2026-08-26-auto-disable-circuit-breaker.md`

### fix(dynamic-priority): hotfix —— context 泄漏 + 同分排序 + 存量兜底探索

- **分支**: `dynamic-priority`
- **类型**: 生产 hotfix（上一轮 dp-fixes 部署后 Grafana + DB + Redis 交叉验证发现的三个问题）
- **涉及文件**:
  - `common/helper/context.go` — 新增。导出 `DetachCancel(ctx)`，返回 `context.WithoutCancel(ctx)`，用于异步 goroutine 断开 gin request 的 cancel 信号但保留 request-id 等 value
  - `controller/relay.go` — imports 加 `common/helper`；30 处 `go processChannelRelayError(ctx, ...)` 统一改为 `go processChannelRelayError(helper.DetachCancel(ctx), ...)`
  - `relay/controller/claude.go` — imports 加别名 `commonhelper`；`go recordClaudeConsumption(ctx, ...)` → `go recordClaudeConsumption(commonhelper.DetachCancel(ctx), ...)`
  - `common/config/config.go` — `DynamicPriorityExplorationTTLHours` 默认 24 → 720（30 天）；新增 `DynamicPriorityExploreRatio = 5`（概率化兜底探索百分比，0 关闭）
  - `model/option.go` — OptionMap 注册 + LoadOption case 分支 `DynamicPriorityExploreRatio`
  - `model/cache.go` — `selectByDynamicPriority` mainTier 分支 topCount 切分后加"同分向后扫"逻辑；tier 组装完成后加 `ExploreRatio%` 概率**直接 return** unscored 渠道（bypass 加权与 tier 抽奖）
- **修的三个问题**:
  1. **context canceled 打点丢失**：`go recordClaudeConsumption(ctx, ...)` / `go processChannelRelayError(ctx, ...)` 用的是 `c.Request.Context()`，HTTP 响应后 gin cancel ctx → 异步 goroutine 内 `pipe.Exec(ctx)` 报 "context canceled" → Redis 打点失败。Grafana Loki 观察到大量 `ability metric ZAdd/Expire error: context canceled` 和 `record rate limit ZAdd/Expire error: context canceled`。改用 `context.WithoutCancel`（Go 1.21+）后异步链路不受主 request 生命周期影响。
  2. **top X% 硬切分裂 dp 同分并列渠道**：Beta-Binomial 平滑后大量渠道同分（如生产 `claude-opus-4-8` 8 个 dp=25），`created_time DESC` 决胜负导致老 VIP 渠道被挤出 top 档。改为切分后向后扫，把与 boundary 同分的一起纳入 tier —— dp 平局全部保留，加权公式（normW × dp）自然让 VIP weight=100 拿到应有比例。
  3. **存量 dp=0 老渠道死锁**：24h TTL + K 硬 slot 让部署前 >24h 的老 dp=0 渠道拿不到探索资格 → 无流量 → 无 metrics → dp 永远 0。生产观察部署后活跃 channel 从 108 → 73（-32%）。改为 TTL 默认拉到 30 天 + 加 5% 概率化探索：ExploreRatio% 概率**直接返回一个随机 unscored 渠道**（bypass tier 加权抽奖 —— 若走加权，dp=0 渠道 w=1~10 vs dp>0 渠道 w=25~1000，实际打到探索位仅 ~0.05%，达不到设计目标）。K slot 覆盖冷启动，概率化直接 return 覆盖存量兜底，两者互补。
- **验证**:
  - Grafana Loki：部署后 `{job="ezlinkai"} |= "context canceled"` 报错量应趋近 0
  - Redis：`ability_metrics:79741:*` 从 ZCARD=0 → 有数据
  - DB：活跃 channel 数 73 → 恢复到 90+
  - `claude-opus-4-8` 上 14417 流量占比从 17% 恢复接近理论 58%
- **回滚**: (c) 通过 option API 关闭：`DynamicPriorityExploreRatio=0` 或 `DynamicPriorityExplorationTTLHours=24`，无需重新部署；(a)(b) revert 相关文件
- **关联计划**: `docs/plans/2026-08-26-dp-hotfix.md`

### refactor(dynamic-priority): 加权公式精细化 —— 归一化 weight × dp + 429 指数衰减

- **分支**: `dynamic-priority`
- **类型**: 加权算法优化（code review 发现的两处过激设计）
- **涉及文件**:
  - `model/cache.go` — `selectByDynamicPriority` 档内加权计算重写；导入 `math`
  - `docs/plans/2026-08-25-dp-fixes.md` — 第十章追加"加权公式精细化"段
- **修的问题**:
  1. **`weight × dp` 让 weight 稀释 dp**：weight 差 100x 会让 dp 差 2x 变成 w 差 50x，dp 信号被吞。改成先把 tier 内 weight 归一化到 [1, 10]，再乘 dp —— 保留 weight 相对比例（VIP 仍占主导），压平绝对差距（dp 有话语权）。weight 全等场景（运维默认）normW 全为 1，退化为纯 dp 加权，行为不变。
  2. **3 次 429 断崖式降到 w=1 太极端**：高 QPS 场景偶发 3 次 429（错误率可能 <0.1%）就把主力秒变陪衬。改成指数衰减 `w × pow(0.7, N)`：1 次 429 降 30%，3 次降到 1/3，10 次降到 3%，无阈值断层，自然区分偶发/频发/严重。长期严重问题交给 `auto_disabled` 熔断。
- **兼容**: weight 全等场景行为不变；weight 差异化场景下 dp 信号明显增强
- **关联计划**: `docs/plans/2026-08-25-dp-fixes.md` 第十章"加权公式精细化"段

### fix(dynamic-priority): 429 计数按 (channel, model) 分维度

- **分支**: `dynamic-priority`
- **类型**: Bug 修复（code review 发现）
- **涉及文件**:
  - `common/metrics/rate_limit.go` — `RecordRateLimit` / `GetRecentRateLimits` 加 model 参数，key 从 `channel_recent_429:{id}` 改为 `channel_recent_429:{id}:{model}`；`model==""` 静默返回
  - `controller/relay.go` — 打点时传 `modelName`
  - `model/cache.go` — `selectByDynamicPriority` 已有 `model` 参数，透传给 `GetRecentRateLimits`
- **修的问题**: 初版只按 channel 存储 429 计数，跨 model 误伤。上游 429 有两种语义：账号/key 级全局限流（多 model 共享）和 model 级独立配额（各 model 独立）。只按 channel 存储在 model 级限流场景下 A model 触发会误降权 B model。按 `(channel, model)` 复合 key 后，全局限流场景等价效果，model 级限流场景不误伤。
- **关联计划**: `docs/plans/2026-08-25-dp-fixes.md` 第十章"审计修正"段

### feat(dynamic-priority): 档内 dp 加权随机 + 429 秒级降权

- **分支**: `dynamic-priority`
- **类型**: 负载均衡机制 + 秒级故障反馈
- **涉及文件**:
  - `common/metrics/rate_limit.go` — 新增。`RecordRateLimit` / `GetRecentRateLimits`（批量 pipeline）
  - `controller/relay.go` — 失败路径 `err.StatusCode==429` 时调 `RecordRateLimit`
  - `model/cache.go` — `selectByDynamicPriority` 档内加权公式改为 `weight × dp`（dp>0 时）；tier 组成后一次 pipeline 读所有渠道的最近 60s 429 计数，命中 ≥3 阈值时权重降到 1
- **修的问题**:
  1. **档内负载集中**（生产观察）：`top X%` 档内按 `channel.weight` 等权分流，高分渠道拿远超其容量的流量，被瞬时打满触发 429。改成 `weight × dp` 后，dp=90 vs dp=50 流量比 1.8:1 而不是 1:1，负载自然分散。
  2. **429 反馈延迟**：dp 是 10 分钟窗口 + 每分钟评分的慢变信号，某渠道刚开始被打爆时评分要 1~2 分钟才反应，客户端体验间歇性 429。新增独立的 60 秒短窗口 Redis 计数，选渠道时一次 pipeline 批量读，命中阈值秒级降权。60s 后自动恢复。
- **架构分工**：
  - **动态优先级评分**：稳态健康度信号（10 分钟窗口）
  - **档内 dp 加权**：稳态按分数比例分流，避免高分垄断
  - **429 反馈层**：异常时秒级避让，dp 评分周期外的兜底
- **性能开销**：选渠道热路径新增 1 次 Redis pipeline（batch ZCount），tier 通常 1~10 个渠道，单次 <2ms
- **降级路径**：Redis 未启用/断开时 `GetRecentRateLimits` 返回空 map，等价关闭本机制，不影响选渠道
- **关联计划**: `docs/plans/2026-08-25-dp-fixes.md` 第十章

## 2026-08-25

### perf(dynamic-priority): 批量拉 UnitPrice + 展示层排序对齐选渠道

- **分支**: `dynamic-priority`
- **类型**: 性能修复 + 前后端一致性修复
- **涉及文件**:
  - `controller/dynamic_priority.go` — `runDynamicPriorityCalcOnce` 顶层一次批量 SELECT 全部 enabled 渠道的 UnitPrice；`buildStatsForModel` 签名新增 `priceCache map[int]float64` 参数，删掉内部 `GetChannelById` 调用
  - `controller/dynamic_priority_view.go` — `ListModelChannels` ORDER BY 与 `selectByDynamicPriority` 对齐（COALESCE + `(dp>0) DESC` 分层）；SELECT 加 `c.created_time`；`ModelChannelItem` 新增 `CreatedTime` 字段
  - `docs/plans/2026-08-25-dp-fixes.md` — 追加第九章"上线后性能与前后端一致性修复"
- **修的两个问题**:
  1. **priceCache 作用域错了**（性能坑）：`buildStatsForModel` 的 `priceCache` 是每个 model 建一份的局部变量，同一 channel 在 N 个 model 下会被 `GetChannelById` 单条 DB 查询 N 次。生产 62K 渠道 × 544 model × 平均 300 channel/model ≈ **163K 次单查询 × 2ms RTT ≈ 322s**，正是观察到的单轮耗时。改成一次批量 SELECT 后，预期单轮从 322s 降到 10~30s，1 分钟评分周期能真正生效。
  2. **展示层 ORDER BY 与选渠道不一致**：`ListModelChannels` 用的还是 `COALESCE(NULLIF(dp,0), priority) DESC` —— 修法 A 修掉的那个 Bug 的孪生版。管理页面看到"A 排第一"，实际选渠道按 `(dp>0) DESC` 打给 B。ORDER BY 对齐后前后端一致。
- **观测**: 上线后 `grep "dynamic priority calc done"` 观察 `cost=xxx`，稳态应 <30s
- **兼容**: `ModelChannelItem` 新增 `created_time` JSON 字段，前端可选消费（不消费不影响现有页面）
- **关联计划**: `docs/plans/2026-08-25-dp-fixes.md` 第九章

### fix(dynamic-priority): 修复选渠道信号反向 + 加探索位 + 成功率 Beta-Binomial 平滑

- **分支**: `dynamic-priority`
- **类型**: Bug 修复 + 新功能（三个改动合并落地）
- **涉及文件**:
  - `common/config/config.go` — 新增 `DynamicPriorityExploreSlots`（默认 2）、`DynamicPriorityExplorationTTLHours`（默认 24）两个配置项
  - `model/option.go` — OptionMap 注册 + `LoadOption` 分支加载两个新配置
  - `model/cache.go` — `selectByDynamicPriority` 重写：修 SQL 兜底方向（修法 A）+ 拆 scored/unscored 池 + 加 K 个探索位 + 新加渠道优待
  - `common/dynamicprio/score.go` — `scoreSuccess` 改用 Beta-Binomial 平滑（`priorAlpha=priorBeta=2.5`）；`hasEnoughData` 放宽（有任何样本即视为有信号）
  - `common/dynamicprio/score_test.go` — 更新 `SmallSampleFallback` / `SingleChannel` 断言以匹配新平滑值；新增 3 个用例覆盖 Beta 边界行为
- **修的 3 个问题**:
  1. **Bug A（SQL 兜底方向反了）**：`COALESCE(NULLIF(dp,0), priority) DESC` 让 static priority=100 兜底压过所有真实评分。全库 735 条 dp>0 记录进入选渠道 top 10% 的 0 条（0.0%），评分对选渠道**完全无影响**。改成 `(dp>0) DESC, dp DESC, ...` 后，评分渠道永远优先。
  2. **冷启动无探索机制**：修法 A 会让 dp=0 拿不到流量 → 永远评不上分。加 K 个探索位塞进 top 档，按 `channels.created_time DESC` 优先选新加的（24h TTL）。首选生效，重试关闭。
  3. **Bug B（持续 429 但 dp=0）**：`hasEnoughData` 要求 20 样本 + 失败样本无 duration，导致 15 次全 429 的渠道判为无数据 → dp=0 → 兜底 100 → 又被首选 → 恶性循环。改用 Beta-Binomial 平滑后，0/5 全失败给 25 分，0/20 全失败给 10 分，纯负面信号可被识别。
- **验证**:
  - 生产 DB 抽样：全库 437 模型评分覆盖率 10.3%，735 条 dp>0 记录进 top 10% 的**为 0**；修复后模拟排序（纯 dp DESC）top 10% 里能有 611 个真评分渠道进入
  - 单元测试全绿：`go test ./common/dynamicprio/...` + `go test ./model/...`
  - `go build ./... && go vet ./...` 通过
- **回滚**: 三改动都在应用层，无 schema 变动。探索位可通过 `DynamicPriorityExploreSlots=0` 关闭；其他改动 `git revert` 单独回滚。
- **关联计划**: `docs/plans/2026-08-25-dp-fixes.md`
- **待实现（进 backlog）**: 重试链梯度参数化（可变 N 自适应扩档序列）—— 需要 controller 层配合传递 `(retryIndex, maxRetry)`，本次稳定后单独 PR

### fix(dynamic-priority): 修正 32dc1c4 —— 用 dbModelName 打点，不删 log.go 公共埋点

- **分支**: `dynamic-priority`
- **类型**: Bug 修复（前一 commit 的错误修正）
- **涉及文件**:
  - `model/log.go` — 恢复被 32dc1c4 误删的 `RecordAbilityMetric` 调用（在 `ObserveConsume` 之后），但把 `Model` 字段从原来的 `modelName` 改为 `dbModelName`；补充详细注释说明 dbModelName 的来源
  - `relay/controller/helper.go` — 删掉 32dc1c4 加错的 `RecordAbilityMetric` 段（`textRequest.Model` 在 `relay/controller/text.go:51` 早已被 `GetMappedModelName` 覆写为映射后名，跟原 log.go 里的 `BillingModelName()` 完全等价，等于什么都没修）；同时删除只为该段而加的 `common/metrics` 包 import
- **32dc1c4 的错误**（代码审计发现，未上线，本 commit 修复）:
  1. **修错了地方**：以为 `textRequest.Model` 是原始名，实际它在 `text.go:51` 已被 `GetMappedModelName` 覆写为映射后名，跟 `BillingModelName()` 等价——dp=0 的根源根本没治
  2. **误删公共埋点造成大面积回归**：`log.go` 里的 `RecordAbilityMetric` 被所有 `RecordConsumeLog*` 调用点覆盖，claude/gemini/audio/image/midjourney/video 等入口传入的 `modelName` 本来就是 `c.GetString("original_model")` 原始名，本来是对的；32dc1c4 把这段公共埋点删掉、只在 helper.go 单点重加，等于把 6 类入口的成功样本打点全废
- **真正的修法（本 commit）**: 项目里已经有一整套 pattern:
  - `helper.go:324` 早就在拼 `otherInfo` 时调 `appendModelMappingInfo` 塞 `origin_model_name:{OriginModelName}`
  - `log.go:97-113` 解析 `other` 里的 `origin_model_name:` 前缀，把原始名赋给 `dbModelName`
  - 只需把 `RecordAbilityMetric` 里那个 `modelName`（可能映射后）改成 `dbModelName`（一定是原始名，因为有兜底机制），全部对齐
- **保留 32dc1c4 里正确的部分**（未回退）:
  - `common/metrics/ability_window.go` ZAdd → pipeline + 自适应 `EXPIRE` 兜底（默认 30 分钟；长窗口时按窗口长度 + 10 分钟）
  - `RecordAbilityMetric` / `ScanAbilityWindow` / `ScanAbilityWindowBatch` / `DeleteAbilityMetrics` 加 ctx 首参数
  - `logger.SysError` → `logger.Error(ctx, ...)` / `logger.Errorf(ctx, ...)`
  - `controller/dynamic_priority.go` ctx 传递 + `context.Background()` 兜底
  - `controller/relay.go` 失败路径 ctx 透传
- **教训**: 未验证 `textRequest.Model` 在 `postConsumeQuota` 调用时的实际值，仅凭字段名直觉推断为"原始名"，是这次事故的根本原因。**字段名 ≠ 变量赋值状态，改动前必须 grep 中途赋值路径**
- **关联计划**: `docs/plans/2026-08-25-fix-model-mapping-metric.md`（已同步更新方案描述）

### fix(dynamic-priority): 修复 model_mapping 渠道成功样本打点 model 名错配导致 dp=0

- **分支**: `dynamic-priority`
- **类型**: Bug 修复（生产观察发现）
- **涉及文件**:
  - `relay/controller/helper.go` — 在成功路径 `postConsumeQuota` 中显式调用 `metrics.RecordAbilityMetric`，`Model` 字段用 `textRequest.Model`（原始名），与 abilities.model 及失败路径 `originalModel` 对齐；新增 `common/metrics` 包 import
  - `model/log.go` — 删除原来放在此处的 `RecordAbilityMetric` 调用及其误导性注释（原来传的 `modelName` 是 `helper.go` 里的 `logModelName` = `BillingModelName()` = 映射后名，与 abilities.model 存的原始名对不上）
  - `common/metrics/ability_window.go` — `RecordAbilityMetric` 里 `ZAdd` 改为 pipeline，追加自适应 `EXPIRE`（默认 30 分钟；长窗口时按窗口长度 + 10 分钟），让停止写入的历史脏 key（如映射后名遗留数据）自动过期，无需手动 DEL；同时 `RecordAbilityMetric` / `ScanAbilityWindow` / `ScanAbilityWindowBatch` / `DeleteAbilityMetrics` 全部新增 `ctx context.Context` 首参数，内部原有 `logger.SysError`（无 ctx 全局 log）改为 `logger.Error(ctx, ...)` / `logger.Errorf(ctx, ...)`，让打点异常日志能带上调用方 request-id 便于排查
  - `controller/dynamic_priority.go` — `runDynamicPriorityCalcOnce` 内部创建 `ctx := context.Background()`（Master 定时任务无请求 ctx，用 Background 只是给 log 接口一个非 nil ctx）；`buildStatsForModel` 加 ctx 参数并传给 `ScanAbilityWindowBatch`；内部 `SysError` 改为 `Error(ctx, ...)` / `Errorf(ctx, ...)`
  - `controller/relay.go` — `processChannelRelayError` 里 `RecordAbilityMetric` 调用补 ctx 参数（该函数本身已有 ctx 入参）
- **说明**: AWS Bedrock/Vertex 等配置了 `model_mapping` 的渠道，成功路径打点用映射后名（如 `global.anthropic.claude-opus-4-7`），失败路径打点用原始名，abilities 表 + 评分链路用原始名——同一渠道成功/失败样本进不同 Redis key，评分只能读到失败样本或空，`HasData=false` → `dp=0`。生产 ElastiCache 实测确认了两套 key 并存的现象。修复后，经 `RecordConsumeLog*` 公共消费日志入口且携带 `origin_model_name` 的 model_mapping 成功请求会按原始名写入动态优先级窗口。
- **验证证据**: 
  - Redis 实测：`79726` 同时有 `claude-opus-4-7` 和 `global.anthropic.claude-opus-4-7` 两个 key；`79866` 只有映射后名 key
  - 代码证据：`model/ability.go:130` 存原始名，`relay/util/relay_meta.go:92-97` `BillingModelName` 返回映射后名
- **影响范围**: 覆盖 `RecordConsumeLog*` / `RecordConsumeLogWithOtherAndRequestID` 公共消费日志入口；独立 `RecordVideoConsumeLog` 入口仍不写动态优先级成功样本，异步视频任务如需参与评分要另行设计
- **遗留脏数据（重要，需运维一次性处理）**: TTL 只对新 ZADD 生效，**部署前已存在的老 key 没有 TTL，不会自动消失**。需在部署后执行一次「给所有 ability_metrics:* 打 TTL」的运维操作；下面命令适用于默认 10 分钟窗口，长窗口配置详见 plan doc：
  ```
  $RCLI --scan --pattern 'ability_metrics:*' | awk '{print "EXPIRE", $0, 1800}' | $RCLI --pipe
  ```
  执行后：正常渠道下一次 ZADD 会自动刷新 TTL，不影响；映射后名脏 key 和已下线渠道 key 会在 TTL 到期后自动消失
- **关联计划**: `docs/plans/2026-08-25-fix-model-mapping-metric.md`

---

## 2026-08-21

### fix(auto-disable): 抖动窗口加 10 分钟地板值，防低 freq 下退化

- **分支**: `feat/model-level-disable-dynamic-priority`
- **类型**: Bug 修复（审计发现）
- **涉及文件**:
  - `model/channel_disable_by_usage.go` — 新增常量 `channelDisableStabilizeFloorSeconds = 10*60`，`stabilizeSeconds = max(2*freq*60, 600)`
  - `model/channel_disable_by_usage_test.go` — 新增 `TestShouldDisableChannelByRecentUsage_StabilizeFloor`：freq=1 分钟时验证 300s/700s 两侧行为
- **说明**: 上一 commit 引入的 `2 × AutoTestChannelFrequency` 抖动窗口在 `AutoTestChannelFrequency=1` 时退化为 120s——比恢复探针跑完一整轮还快，等于「上游 2 分钟抖动就禁整渠道」。加地板值确保任何 freq 配置下都至少给 10 分钟恢复窗口。
- **关联审计**: `docs/plans/2026-08-21-channel-disable-by-recent-usage.md` 后置审计 B1

### feat(auto-disable): 渠道级自动禁用改按「最近使用模型集」判定

- **分支**: `feat/model-level-disable-dynamic-priority`
- **类型**: 新功能 + API 签名变更
- **涉及文件**:
  - `model/channel_disable_by_usage.go`（新增）— `ShouldDisableChannelByRecentUsage(channelId)`：读 `model_metrics`（最近 1 天 `total_requests>0`）拿使用模型集，再读 `abilities`（`auto_disabled=1` 且 `auto_disabled_time` 超过 `2 × AutoTestChannelFrequency` 分钟抖动窗口）判定禁用数，全禁触发。分两次查询避免 `LOG_DB`/`DB` 分库时跨库 JOIN。
  - `model/channel_disable_by_usage_test.go`(新增)— 8 个子测试覆盖：无流量 / 有流量无禁用 / 抖动窗口内 / 超窗口全禁 / 部分禁用 / 多 group 同模型 / 窗口外流量 / 跨渠道隔离。
  - `model/ability.go` — `AutoDisableModelOnChannel` 签名从 `(bool, error)` 简化为 `error`，移除内部 `remaining==0` 判定和事务（改单次 UPDATE）。「是否禁整个渠道」的决策权交给统一恢复链路。
  - `model/ability_test.go` — 更新 `TestAutoDisableModelOnChannel` 及 `TestEnableModelOnChannel_*` 测试的调用点适配新签名。
  - `monitor/channel.go` — `DisableModelOnChannelWithStatusCode` 去掉「拿 channelDisabled 就 disableChannelInternal」的分支；新增导出函数 `DisableChannelByRecentUsage(channelId, usedModels)` 供恢复链路调用（复用 `disableChannelInternalWithStatusCode` 骨架，reason 描述使用中模型数、statusCode=0）。
  - `controller/channel-test.go` — `recoverAutoDisabledModels()` 收尾对本轮涉及的 `channel_id` 去重后逐个调 `ShouldDisableChannelByRecentUsage`，命中则调 `monitor.DisableChannelByRecentUsage`。
- **说明**: 原判定分母是「渠道 abilities 表中所有 enabled=true 的行」——渠道配 60 个模型只用 5 个时，`remaining>0` 永远达不到禁渠道条件，观感上「渠道已废但系统仍在派单」。新判定分母改为「最近 1 天真实调用过的模型集」，且引入 2 倍探针周期的抖动窗口，避免瞬时上游抖动误禁。判定挂到恢复链路 tick 末尾，天然带过恢复窗口——这一轮能救回来的模型不算分子。
- **⚠️ API 签名变更**: `model.AutoDisableModelOnChannel` 现返回 `error`；`monitor.DisableModelOnChannelWithStatusCode` 内部行为变化但签名不变（`statusCode` 参数保留以兼容 relay 层调用点）。
- **关联计划**: `docs/plans/2026-08-21-channel-disable-by-recent-usage.md`

---

## 2026-08-20

### feat(recovery): 恢复链路统一 · 方案 A（纯测试恢复 + 人工兜底）
- **分支**: `feat/model-level-disable-dynamic-priority`
- **类型**: 新功能 + 行为破坏性变更
- **涉及文件（后端）**:
  - `model/channel.go` — `UpdateChannelStatusById`/`BatchUpdateChannelStatus` 启用分支：`WHERE auto_disabled=false` 才 enable，不再乐观清零 auto_disabled
  - `model/ability.go` — `EnableModelOnChannel` 改为事务 + `channelStatusLock`，事务内：enable 模型的所有 group 行 + 若渠道 `status=auto_disabled` 则条件 UPDATE 提升为 enabled（manually_disabled 不动）；`GetAutoDisabledAbilities` 放宽范围为 `status != manually_disabled`，加 `ORDER BY MIN(auto_disabled_time) ASC` 优先恢复最久的
  - `controller/channel-test.go` — 删除 `testChannels("auto_disabled")` 中的 `monitor.EnableChannel` 分支（不再"测通洗全部"）；`recoverAutoDisabledModels` 加每轮上限 100（`recoverModelsMaxPerRound`）+ 预过滤 `isUnsupportedTestChannel/isUnsupportedTestModel`（image/embedding/video 等在发请求前跳过，只能人工恢复）+ 结果日志
  - `controller/dynamic_priority_view.go` — 新增 `BatchEnableModelChannel`：`POST /api/channel/model_channel_enable`，批量走 `EnableModelOnChannel`，返回 affected/failed
  - `router/api-router.go` — 注册 `POST /api/channel/model_channel_enable`
  - `model/ability_test.go` — 新增 `TestEnableModelOnChannel_PromotesAutoDisabledStatus` 与 `TestEnableModelOnChannel_DoesNotPromoteManuallyDisabled`；`setupAbilityTestDB` 增建 channels 表
- **涉及文件（前端 ezlinkai-web）**:
  - `sections/model/model-channels-table.tsx` — 新增多选列（仅 auto_disabled 行可勾）+ "批量启用 (N)" 按钮 + 当前页可选行数提示
  - `app/api/channel/model_channel_enable/route.ts`（新增）— API 代理
- **说明**: 上一次方案里"渠道级恢复测通即整渠道洗白"会连带清零 `auto_disabled`，导致永久坏模型被反复复活抖动。本次统一：所有恢复都走模型级 `EnableModelOnChannel`（单模型粒度 + 顺带提升渠道 status），删除渠道级"测一个洗全部"。不可 chat 探测的模型（image/embedding/video）改为通过前端「模型自动禁用」筛选 + 批量启用手工救火。核心不变式仍是 `enabled=(渠道启用)AND(NOT auto_disabled)`，恢复只在测通/人工确认后单点生效。
- **⚠️ 行为破坏性变更（不可回滚）**: `ModelScopeAutoDisableEnabled=false` 只回退禁用侧；恢复侧的老"洗全部"逻辑一旦删除需 revert commit。运维需知悉：image/embedding/video 类模型被模型级禁用后**不会**自动恢复。
- **关联计划**: `docs/plans/2026-08-20-unified-recovery.md`

---

## 2026-08-20

### perf(dynamic-priority): 评分窗口读取去重 + pipeline，缓解多渠道模型瓶颈
- **分支**: `feat/model-level-disable-dynamic-priority`
- **类型**: 性能优化
- **涉及文件**:
  - `common/metrics/ability_window.go` — 新增 `ScanAbilityWindowBatch`：channelId 去重 + 一次 pipeline 批量 ZRANGEBYSCORE、一次 pipeline 批量 ZREMRANGEBYSCORE
  - `controller/dynamic_priority.go` — `buildStatsForModel` 改用批量扫描替代 per-(channel,group) 逐个 `ScanAbilityWindow`
- **说明**: 原评分对每个 `(channel, model, group)` 候选各调一次 `ScanAbilityWindow`，而窗口数据只与 `(channel, model)` 有关——N 个 group 就是 N× 重复 Redis 往返，且全程串行。改为按 model 内 unique channel 去重、pipeline 合并往返，把「三元组数×2 次串行 RTT」降到「2 次 RTT」，remote Redis 下收益显著。纯性能优化，评分结果与落库语义不变。

### feat(model-view): 模型详情页展示「模型自动禁用」状态
- **分支**: `feat/model-level-disable-dynamic-priority`
- **类型**: 新功能
- **涉及文件（后端）**:
  - `controller/dynamic_priority_view.go` — `ListModelChannels` 聚合新增 `MAX(a.auto_disabled) AS auto_disabled`，`ModelChannelItem`/row 加 `AutoDisabled` 字段；`status_filter` 新增 `4=模型级自动禁用`（`c.status=启用 AND a.auto_disabled=true`）
- **涉及文件（前端 ezlinkai-web）**:
  - `sections/model/types.ts` — `ModelChannelItem` 加 `auto_disabled: boolean`
  - `sections/model/model-channels-table.tsx` — `statusBadge` 新增「模型自动禁用」徽章（琥珀色，区别于整渠道禁用）；状态筛选下拉加「模型自动禁用」，并把 `3` 文案改为「渠道自动禁用」
- **说明**: 配合模型级自动禁用后端改动，详情页可直观区分「渠道启用但该模型被自动禁用」与「整渠道禁用」，并支持按模型级禁用状态筛选。

### feat(auto-disable): 自动禁用改为模型级，全模型禁用才禁渠道
- **分支**: `feat/model-level-disable-dynamic-priority`
- **类型**: 新功能
- **涉及文件**:
  - `common/config/config.go` — 新增灰度开关 `ModelScopeAutoDisableEnabled`（默认 true），false 回退旧的整渠道禁用
  - `model/ability.go` — `Ability` 加 `AutoDisabled`/`AutoDisabledTime` 两列；新增 `AutoDisableModelOnChannel`（禁模型 + 统计剩余）、`GetAutoDisabledAbilities`、`EnableModelOnChannel`；按新不变式 `enabled=(渠道启用)AND(NOT auto_disabled)` 重写 `CheckDataConsistency`、`SyncChannelAbilities`
  - `model/channel.go` — `UpdateChannelStatusById`/`BatchUpdateChannelStatus`：渠道启用时乐观清零 `auto_disabled`，禁用时保留
  - `monitor/channel.go` — 新增 `DisableModelOnChannelWithStatusCode`：仅禁单模型，全模型禁用时回落 `disableChannelInternalWithStatusCode` 走完整通知
  - `controller/relay.go` — 单 Key 渠道失败路径受开关切换到模型级禁用
  - `controller/channel-test.go` — 新增 `recoverAutoDisabledModels` 并接入 `AutomaticallyTestChannels` 周期，测试被禁模型成功则重新启用
  - `model/ability_test.go` — 新增 `TestAutoDisableModelOnChannel` 覆盖禁用/全禁判定/恢复
- **说明**: 原自动禁用命中关键词/401 就禁整渠道，会连累同渠道正常模型。改为只禁「该渠道上的该模型」（abilities 行 `auto_disabled=true`），渠道保持启用；某渠道所有模型都被禁时才禁整渠道。配套模型级自动恢复测试。仅作用于单 Key 渠道，多 Key 维持既有 key 级逻辑。核心不变式 `enabled=(渠道启用)AND(NOT auto_disabled)` 贯穿一致性检查与状态联动，避免模型级禁用被静默撤销。
- **关联计划**: `docs/plans/2026-08-20-model-scope-auto-disable.md`

---

## 2026-08-14

### feat(model-view): 模型详情页按渠道聚合 + 优先级同步编辑
- **分支**: `feat/model-level-disable-dynamic-priority`
- **类型**: 新功能
- **涉及文件（后端）**:
  - `controller/dynamic_priority_view.go` — `ListModelChannels` 改为按 channel 聚合（GROUP BY channel_id，GROUP_CONCAT 合并 groups），同渠道不同 group 合并为一行；新增 `UpdateModelChannelPriority` 同步更新某渠道某模型所有 group 行的 priority
  - `model/option.go`(无) / `router/api-router.go` — 注册 `PUT /api/channel/model_channel_priority`
- **涉及文件（前端 ezlinkai-web）**:
  - `sections/model/types.ts` — `ModelChannelItem.group` → `groups: string[]` + `group_count`
  - `sections/model/model-channels-table.tsx` — 分组列改为 Badge 列表展示聚合 groups；静态优先级列改为 inline 可编辑（点击编辑，回车提交，调 PUT 同步所有分组）
  - `app/api/channel/model_channel_priority/route.ts`(新增) — API 代理
- **说明**: 详情页从「每 group 一行」改为「每渠道一行」聚合展示，分组用 Badge 列表。业务约束：渠道+模型是逻辑实体，priority/enabled 对各 group 同步——编辑优先级一次性 UPDATE 该 (channel_id,model) 全部行。不改 abilities 表结构（保持 (group,model,channel_id) 主键），聚合在查询层完成。注意 abilities.priority 是 (channel,model) 级副本，编辑渠道重建 abilities 时会被 channel.priority 覆盖（既有特性）。
- **关联计划**: `docs/plans/2026-08-13-model-level-disable-and-dynamic-priority.md`

### refactor(model-view): Model 页改为渠道列表样式——模型列表分页 + 模型详情页
- **分支**: `feat/model-level-disable-dynamic-priority`
- **类型**: 重构
- **涉及文件（后端）**:
  - `controller/dynamic_priority_view.go` — 拆 API：`ListModelsOverview`（模型汇总分页，按 model GROUP BY 聚合渠道数/启用数/最高动态优先级）+ `ListModelChannels`（单模型渠道详情，跨 group 扁平列表）
  - `router/api-router.go` — 新增 `GET /api/channel/models_overview`
- **涉及文件（前端 ezlinkai-web）**:
  - `app/dashboard/model/page.tsx` — 改为壳页面，渲染 ModelOverviewTable
  - `app/dashboard/model/[model]/page.tsx`(新增) — 模型详情页路由
  - `sections/model/model-overview-table.tsx`(新增) — 模型列表表格（DataTable + nuqs 分页/筛选），一行一模型，点击进入详情
  - `sections/model/model-channels-table.tsx`(新增) — 模型详情渠道表格（扁平，含动态优先级/权重/状态/单价）
  - `sections/model/types.ts`(新增) — 共享类型
  - `app/api/channel/models_overview/route.ts`(新增) — API 代理
  - 删除 `sections/model/model-view.tsx`（旧手风琴折叠实现）
- **说明**: Model 页从手风琴分组改为渠道列表样式：列表页一行一模型（model 唯一），展示挂载渠道数/启用数/最高动态优先级，支持模型前缀 + 渠道类型筛选 + 分页；点击模型进入详情页看该模型下所有渠道（跨 group）。模型↔渠道一对多关系复用 abilities 表，不新建表。同时修复前端响应解析 bug（clientFetch 拦截器改响应结构，改用原生 fetch）。
- **关联计划**: `docs/plans/2026-08-13-model-level-disable-and-dynamic-priority.md`

## 2026-08-13

### refactor(dynamic-priority): 旁路观察模式——拆分「计算落库」与「切换分发」开关 + 修并发安全
- **分支**: `feat/model-level-disable-dynamic-priority`
- **类型**: 重构 / 安全
- **涉及文件（后端）**:
  - `common/config/config.go` — 新增 `DynamicPriorityApplyEnabled`（控制是否切换选渠道分发），与 `DynamicPriorityEnabled`（控制计算落库）解耦
  - `model/option.go` — 注册并 apply `DynamicPriorityApplyEnabled`
  - `model/cache.go` — 选渠道热路径改用 `DynamicPriorityApplyEnabled`（主函数 + WithCapability 两处）
  - `common/metrics/ability_window.go` — member 编码加进程级唯一标识（pid+启动纳秒戳），修复多 worker 节点 member 冲突导致 ZSet 覆盖丢数据
  - `controller/dynamic_priority.go` — 计算器加 Redis 分布式锁，防多 Master 重复计算
- **涉及文件（前端）**:
  - `sections/setting/view/dynamic-priority-setting.tsx` — 新增「切换分发」开关（橙色警示），Apply 开关在计算未开时禁用；说明旁路观察用法
- **说明**: 代码审计发现原 `DynamicPriorityEnabled` 单开关同时控制计算与分发，无法旁路观察。拆成两开关后可先开计算在 Model 页观察分数，确认可行后再开切换。同时修复两个并发安全问题：多进程 member 冲突、多 Master 重复计算。默认两开关都关。
- **审计结论**: 打点 modelName 与 abilities.model 一致（均为映射前）；延迟只统计成功样本；索引命中正确；无数据全链路降级。详见对话审计过程。
- **关联计划**: `docs/plans/2026-08-13-model-level-disable-and-dynamic-priority.md`

### feat(model-view): Model 菜单页——模型→渠道挂载视图 + 动态优先级实时展示 + 表结构索引评估
- **分支**: `feat/model-level-disable-dynamic-priority`
- **类型**: 新功能
- **涉及文件（后端）**:
  - `model/ability.go` — `Model` 字段加 `idx_ability_model` 单列索引（修复主键以 group 打头导致 model 前缀筛选全表扫描的问题）
  - `controller/dynamic_priority_view.go`(新增) — `ListModelChannels` API：abilities JOIN channels，按 model 前缀 + 渠道类型筛选，返回 dynamic_priority/weight/status/unit_price，组内按有效分 DESC 排序
  - `router/api-router.go` — 注册 `GET /api/channel/model_channels`（AdminAuth）
- **涉及文件（前端 ezlinkai-web）**:
  - `components/icons.tsx` — 新增 `Boxes` 图标作为 Model 菜单 icon
  - `constants/data.ts` — navItems 新增 Model 菜单项（管理员可见）
  - `app/dashboard/model/page.tsx`(新增) — Model 页面入口
  - `sections/model/model-view.tsx`(新增) — 客户端组件：模型前缀筛选 + 渠道类型下拉 + 自动刷新（30s），模型分组折叠，展开看渠道表（动态优先级/权重/状态/单价）
  - `app/api/channel/model_channels/route.ts`(新增) — API 代理 route
  - `sections/setting/view/dynamic-priority-setting.tsx`(新增) — 设置页动态优先级配置 Card（开关/权重/周期/阈值/窗口，自包含保存）
  - `sections/setting/view/settingPage.tsx` — 插入动态优先级配置 Card
- **说明**: 实现计划文档要求的 Model 视图 + 动态优先级配置 UI。表结构评估结论：abilities 主键 (group,model,channel_id) 以 group 打头，跨 group 的 model 筛选走不到主键最左前缀，故新增 model 单列索引，前缀筛选从全表扫描变索引范围扫。前端用客户端组件 + 30s 自动刷新保证动态优先级实时性。
- **关联计划**: `docs/plans/2026-08-13-model-level-disable-and-dynamic-priority.md`

### feat(dynamic-priority): 动态优先级评分——基于实时成功率/延迟/价格自动优化渠道选择
- **分支**: `feat/model-level-disable-dynamic-priority`
- **类型**: 新功能
- **涉及文件**:
  - `common/dynamicprio/score.go`(新增)、`score_test.go`(新增) — 纯评分函数（成功率绝对值+最小样本门槛、延迟中位数+MAD 分位数归一化、价格绝对比例固定偏置），区分流式/非流式延迟
  - `common/metrics/ability_window.go`(新增)、`ability_window_test.go`(新增) — Redis 滑动窗口数据源（ZADD 写入 / ZRANGEBYSCORE 读取聚合 / ZREMRANGEBYSCORE 清理），失败样本不计延迟
  - `controller/dynamic_priority.go`(新增) — Master 节点定时计算器（SCAN 候选→按 model 分组→聚合→评分→落库）
  - `model/ability.go` — 新增 `DynamicPriority` 字段 + `BatchUpdateDynamicPriority`
  - `model/channel.go` — 新增 `UnitPrice` 字段
  - `model/cache.go` — `CacheGetRandomSatisfiedChannel` / `WithCapability` 加 `DynamicPriorityEnabled` 分支，按 dynamic_priority DESC + top X% 同档加权随机
  - `model/log.go`、`controller/relay.go` — 请求完成（成功/失败）打点 `RecordAbilityMetric`
  - `common/config/config.go`、`model/option.go` — 注册 `DynamicPriority*` 配置项
  - `controller/channel.go`、`main.go` — UnitPrice 透传、定时任务启动
- **说明**: 实现计划文档特性二。算法用线上 logs 真实数据验证过反抖动、小样本门槛、流式首字延迟等关键行为。默认关闭（opt-in），开启后完全替代静态 priority 体系；无 Redis/无数据时退回默认优先级，不影响选渠道。
- **关联计划**: `docs/plans/2026-08-13-model-level-disable-and-dynamic-priority.md`

## 2026-08-14

### feat(billship): 消费日志异步投递到 AWS SQS
- **分支**: `billship-sqs`
- **类型**: 新功能
- **涉及文件**: `go.mod`、`go.sum`、`Dockerfile`、`.dockerignore`、`third_party/charge-shipper-v0.1.0`、`docker-compose.yml`、`docs/billship-production-deployment.md`、`common/config/config.go`、`common/shipper/shipper.go`(新)、`common/shipper/shipper_test.go`(新)、`model/log.go`、`main.go`
- **说明**: 新增 `common/shipper` 适配层封装 billship SDK；消费/视频日志写库成功后把该行 JSON 非阻塞投递到 SQS。默认关闭（`BILL_SHIP_ENABLED`），多站点靠 `BILL_SHIP_SITE_ID` 区分。生产构建固定 `require github.com/changshiaos/charge/server/shipper v0.1.0` 并 `replace` 到仓库内 `third_party/charge-shipper-v0.1.0` 快照，仅 shipper 随源码保存，其他依赖仍由 Go Modules 下载；CI 不再需要 charge 私库 Token。buffer、批量、等待、并发、超时和重试参数均可通过 `BILL_SHIP_*` 环境变量配置并在启动时严格校验。
- **关联计划**: `docs/plans/2026-08-14-sqs-shipper-integration.md`、`docs/superpowers/plans/2026-08-14-sqs-shipper-integration.md`

## 2026-08-10

### fix(aws-claude): 修复 Bedrock 4.7+ 模型 `temperature is deprecated` 400，并将 no-sampling 判定规则化
- **分支**: `main`
- **类型**: Bug 修复
- **涉及文件**: `relay/channel/anthropic/constants.go`, `relay/channel/anthropic/constants_test.go`(新增), `relay/channel/aws/claude/main.go`, `relay/channel/aws/claude/sampling_test.go`(新增)
- **说明**: 探针/测试请求探测 AWS Bedrock 上的 Claude 4.7+ 模型（如 opus-4-8）时报 400 `temperature is deprecated for this model`。根因：OpenAI 格式请求走 `Handler`/`StreamHandler` 的 copier 指针路径，`anthropic.Request.Temperature`（值类型 `float64`，零值靠 omitempty 省略）经 `copier.Copy` 复制到 `aws Request.Temperature`（`*float64`）时，零值被复活成非 nil 指针，omitempty 失效，`"temperature":0` 被发出。仅 4.7+ 会 400（其他模型接受 temperature 故无害），故报错只出现在探测 4.7+ 时。修复：①`IsNoSamplingModel` 从硬编码 map 改为版本解析规则（解析 `(major,minor)`，`major>4 || (major==4 && minor>=7)` 即 no-sampling，覆盖所有系列及未来 5.x）；正确处理整数比较（4-10>4-7）、8 位日期段冒充 minor（`claude-opus-4-20250514`=4.0）、旧格式 `claude-3-7-sonnet`（major=3 排除）、AWS 原生 ID / 区域前缀 / -thinking 后缀。②AWS 指针路径抽出 `stripNoSamplingParams`，copier 后对 no-sampling 模型显式清 `Temperature=nil`、`TopP=0`、`TopK=0`。
- **备注**: 既有失败测试 `TestFilterBetaFlags/vertex_allows_files-api` 与本次改动无关（干净 HEAD 上已失败）。

### fix(migration): logs 表移出 AutoMigrate，消除启动期大表 rebuild 锁全库的死循环
- **分支**: `main`
- **类型**: Bug 修复
- **涉及文件**: `model/main.go`
- **说明**: 线上 logs 表约 7400 万行。GORM 对该表列定义存在幂等误判（如 `is_stream`：DB 列允许 NULL，而非指针 `bool` 期望 `NOT NULL`），每次容器启动都触发 rebuild 级 `MODIFY COLUMN`。在共享 PolarDB 上该操作长时间持有表级 MDL 锁（实测约 266 秒），阻塞全集群对 logs 的写入（每个 API 请求都要写日志），并因抢不到锁超时（Error 8007）失败 → `FatalLog` 退出 → 容器重启 → 再次迁移的死循环，最终拖垮整个 API。删除 `db.AutoMigrate(&Log{})` 一段，其余 15 张表照常自动迁移。列与数据均已存在，摘除无 `Unknown column` 风险。
- **遗留**: 未根治。（1）其他表若长到千万级会重演同一机制；（2）迁移失败仍是 `FatalLog` 而非降级告警；（3）无 `MIGRATE_ON_START` 开关。后续应将大表 DDL 与容器启动解耦。logs 表今后新增/变更字段须走人工在线 DDL，禁止依赖自动迁移。

## 2026-08-07

### fix(upstream): Bedrock 渠道 diff 归一化，消除短名与原生 ID 的虚假增删配对
- **分支**: `upstream-model-probe`
- **类型**: Bug 修复
- **涉及文件**: `relay/channel/aws/claude/canonical.go`(新增), `relay/channel/aws/claude/canonical_test.go`(新增), `controller/channel_upstream_update.go`, `controller/channel_upstream_update_test.go`
- **关联计划**: `docs/plans/2026-08-07-bedrock-model-name-canonicalization.md`
- **说明**: ListFoundationModels 返回 Bedrock 原生 ID（如 `anthropic.claude-opus-4-6-v1`），本地用短名（`claude-opus-4-6`）。diff 做裸字符串比较导致同一模型同时标新增和待删。通过 AwsModelIDMap 正/反向表归一化到同一比较域；pendingAdd 用本地短名上报；附带修复 Vertex AI 渠道 claude-* 模型误删风险（上游只拉 Google 发布者）。

### perf(upstream): 上游巡检并行化（跨渠道 + 渠道内模型）
- **分支**: `upstream-model-probe`
- **类型**: 性能
- **涉及文件**: `controller/channel_upstream_update.go`, `controller/channel_upstream_probe.go`, `controller/channel_upstream_probe_manual.go`, `controller/channel_upstream_probe_manual_test.go`, `common/config/config.go`, `model/option.go`, `go.mod`；前端 `~/code/ezlinkai-web/sections/setting/view/settingPage.tsx`
- **关联计划**: `docs/plans/2026-08-07-手动模型探针入口.md`（并行化在同分支延续）
- **说明**: 定时巡检 `runUpstreamUpdateTaskOnce` 原为三层全串行（跨渠道、渠道内模型、单次探测阻塞），渠道多+模型多时一轮耗时以十分钟计。改为两级可配置并行。
- **两个并发配置项（默认 5，开箱即用）**: `UpstreamModelUpdateChannelConcurrency`（同时巡检的渠道数）、`UpstreamModelProbeModelConcurrency`（单渠道内同时探测的模型数，含手动探针）。可在系统设置「上游模型巡检」卡片调整；设为 1 即退回串行。
- **跨渠道并行**: 批内 `errgroup.SetLimit(N)`，游标分页不变；6 个统计 int + refreshNeeded 收进 `upstreamRoundAgg`（mutex 保护）；worker `recover()` 防单渠道 panic 崩整轮；`RequestInterval` 节流仅在并发=1 时保留。
- **渠道内模型并行**: `probeChannelModels` 改 `errgroup.SetLimit(N)`，`probeRunOptions` 加 `modelConcurrency`。
- **🔴 修 data race**: 渠道内并行暴露了 `probeBudget.channelRemaining--` / `manualBudget.remaining--` 的并发写竞争，两个 budget 各加 `sync.Mutex`，`take()` 全程持锁。`results` map 写入加锁；`taskProbeStats` 与全局 `upstreamProbeRoundBudget` 本就是 atomic，安全。
- **推翻的原设计**: `channel_upstream_probe.go` 原注释「刻意串行防同 key 429」—— 因用户明确上游为亿级并发聚合站、可承受，改为可配置并发并更新注释；上游承受力弱的部署把 `UpstreamModelProbeModelConcurrency` 设 1 即恢复旧行为。
- **影响**: 默认 5×5 → 一轮最多 25 个并发上游请求。DB 连接池需容纳并发 worker（`SQL_MAX_OPEN_CONNS` 默认足够）。`go.mod` 的 `golang.org/x/sync` 从 indirect 转 direct。
- **验证**: 新增 `-race` 并发测试 `TestManualBudgetConcurrentTake` / `TestProbeBudgetConcurrentTake`（300 goroutine 抢，断言成功次数恰好=额度，不超发不丢失）。`go build`、`go vet`、`go test -race ./controller/... ./model/...` 全绿；前端 `tsc` 无新增错误。

### feat(upstream): 渠道列表新增手动模型探针入口
- **分支**: `upstream-model-probe`
- **类型**: 新功能
- **涉及文件**: `controller/channel_upstream_probe.go`, `controller/channel_upstream_probe_manual.go`(新增), `controller/channel_upstream_probe_manual_test.go`(新增), `controller/channel_upstream_update.go`, `router/api-router.go`；前端 `~/code/ezlinkai-web`：`sections/channel/tables/probe-modal.tsx`(新增)、`cell-action.tsx`、`app/api/channel/upstream_updates/probe/route.ts`(新增)
- **关联计划**: `docs/plans/2026-08-07-手动模型探针入口.md`
- **说明**: 渠道列表 Actions 菜单 View Models 下方新增「模型探针」入口。管理员可对上游差异模型（pendingAdd ∪ pendingRemove）发起真实请求做只读诊断，弹框内勾选后走现有 apply 接口应用增删。新增 `POST /api/channel/upstream_updates/probe`。
- **三个产品决策**（用户确认）: 只探上游 diff（不探渠道全部 models）；弹框内可直接勾选应用；**不受全局 `UpstreamModelProbeEnabled` 与渠道级 `UpstreamModelProbeDisabled` 控制**（手动=显式管理员意图）。
- **🔴 修掉设计审查发现的最危险 bug（E）**: `probeUnsupportedReason` 第一个判断是渠道级 `isUnsupportedTestChannel`，而 skipped 分支在 `budget.take()` **之前** continue、不消耗预算、无停止机制，叠加 `probeVerdictApproves(skipped,*)=true` → 不支持的渠道类型（Midjourney/Flux/Replicate 等 8 种）会把全部模型标成「建议应用」而一次请求都没发。抽出渠道级判定 `probeChannelUnsupportedReason`，handler 入口短路返回 `{supported:false}`。
- **成本/注入安全边界（G）**: `req.Models` 与 settings 里 pending 列表**求交**（`splitManualProbeTargets`），交集外一律 `rejected` 不探；外加单请求 50 个硬上限。防止「以管理员身份向上游发任意模型名付费请求」。
- **预算/统计解耦（A/B）**: 手动探针用独立 `manualBudget`（纯本次请求计数），绝不触碰定时任务的全局每轮余额 `upstreamProbeRoundBudget`；6 个包级统计计数器收进 `probeStatSink`，手动路径传 nil 不污染定时任务轮末统计。`probeChannelModels` 签名改为接收 `probeRunOptions{scene,source,budget,stats,ctx}`、返回 `map[string]probeResult`。定时任务路径行为完全不变（现有 216 用例全绿 + `TestProbeBudgetTouchesRoundBudget` 回归保护）。
- **定时任务避让（I）**: 渠道有活跃手动探测（Redis 标记）时，定时任务把 `allowAutoApply` 整个置 false，而非只跳过探针 —— 后者会导致「不经探针直接自动增删」，更危险。用现成 `common/redis.go` 的 `RedisSet/RedisGet` 做 90s 软租约标记，任意节点可处理、抗重启；Redis 未启用时降级为不阻塞。
- **只读**: handler 绝不调 `saveChannelUpstreamSettings`，避免与定时任务抢写同一 settings JSON blob（lost-update）。
- **前端**: 关弹框即重来（不做服务端 session 续跑，用户确认）；`AbortController` 中止在途请求；结果表默认勾选用 `shouldPreselect` —— 比后端 `probeVerdictApproves` 更严格，skipped/rate_limited/inconclusive 一律不勾；503 文案中性化为「上游不可服务(503)」避免误导；apply 后与提交值做差集，pending 被定时任务改动导致的静默丢弃会 toast 告警。
- **验证**: 新增 6 组纯函数单测（split 注入防线 / manualBudget 不碰 round budget / probeBudget 仍碰 round budget 回归 / statSink nil 安全 / buildProbeLogOther 的 source 标记 / 渠道级短路）。`go build`、`go vet`、`go test ./controller/... ./model/...` 全绿；前端 `tsc --noEmit` 探针文件零错误。**端到端需重新部署后端镜像**（新接口尚未上线）后在 test2 渠道 57 实测。

### fix(upstream): 探针耗时恒为 0 —— defer 写入了无名返回值
- **分支**: `upstream-model-probe`
- **类型**: 修复
- **涉及文件**: `controller/channel_upstream_probe.go`, `controller/channel_upstream_probe_duration_test.go`
- **说明**: `doProbeChannelModel` 用 `defer func(){ res.Duration = time.Since(start).Seconds() }()` 记录耗时，但函数签名是无名返回值 `probeResult`。Go 的求值顺序是 **`return res` 先把值拷进返回槽、之后才执行 defer** —— defer 改的是已无人使用的局部副本，写入完全丢失。除超时分支（`probeChannelModel:635` 显式设 `Duration: timeout.Seconds()`）外，**所有探针日志的耗时字段恒为 0**。修法：签名改为命名返回值 `(res probeResult)`。
- **影响**: `Duration` 是判断「是否需要调大 `UpstreamModelProbeTimeoutSeconds`」的唯一依据（灰度验证清单里明确要观察的指标之一），此前完全失效。不影响任何判定逻辑与增删行为。
- **🔴 这个 bug 是测试环境实测暴露的，单元测试抓不到** —— 已有 216 个用例都在纯函数层（分类器 / 预算 / 处置表），不覆盖 `doProbeChannelModel` 的 IO 路径。教训：**纯函数测试覆盖率再高，也不能替代一次真实链路的端到端跑通**。
- **验证**: 新增 `TestDoProbeChannelModelRecordsDuration`，走 `skipped` 分支断言（在 `probeUnsupportedReason` 处即 return，不发网络请求、无外部依赖，但同样经过那个 defer）。**先确认 FAIL**（报 `Duration = 0`）再修，修后 PASS。`go build ./...`、`go vet ./...`（退出码 0）、`go test ./controller/... ./model/...` 全绿。

### 测试环境端到端验证记录（无代码变更，仅记录结论与遗留）
- **环境**: `test2.ezlinkai.com`，渠道 57 `test-auto-sync`，上游 `api.ezlinkai.com`
- **已验证通过**: 探针实际执行并写日志（`type=LogTypeSystem`、`token_name=model-probe`、`user_id=0`、`quota=0`）；`skipped` 分支正确且**同样写 DB 日志**（`:747` 的 `!= verdictSkipped` 只控制 SysLog，不控制 DB 日志）；`unavailable`(503) 在 pendingRemove 场景准予删除；比例保护按约束 C 在本地模型数 < `UpstreamRemoveGuardMinLocalModels` 时正确地不启用。
- **🔴 遗留待决策 —— 级联 one-api 时 503 的语义盲区**: 上游 `api.ezlinkai.com` 本身是 one-api 实例，探测不存在的模型返回的不是 404 `model_not_found`，而是 `503 There are no channels available for model X under the current group Lv1`。这条 503 有两种成因：(a) 模型压根不存在 → 该删；(b) **模型存在但上游该分组下所有渠道临时全挂 / 被 `AutoDisableChannelById` 禁用 → 不该删**。而 (b) 在级联拓扑下是常态（上游渠道自动禁用后还会自动恢复），会导致本地批量误删；误删后需靠 pendingAdd 加回，若 `auto_sync_enabled=false` 则**加不回来**。可选收紧：503 的 Message 命中 `no channels available` 时降级为 `inconclusive` —— 但这会削弱既定的「503 准删」决策，**未擅自改动，待决策**。
- **🔴 `alive` 分支仍零验证**: 它是防误删真实可用模型的最重要防线，本轮未覆盖 —— 测试用的 `gpt-4o-mini` / `text-embedding-3-small` 上游都存在、属于 covered，压根不进 diff。要验证只能走 pendingAdd 方向（开 `auto_sync_enabled`）。
- **测试用例设计的教训**: 首次设计的用例（用 `text-embedding-3-small` 验证 `skipped` 分支）是无效的 —— 该模型上游存在，是 covered，探针根本不会看它。**要让模型进 pendingRemove，本地填的名字必须是上游没有的**。设计探针测试用例前必须先核对上游真实列表。
- **顺带发现的信息泄露点（未修）**: `PUT /api/channel/` 的响应体回显完整渠道 key 明文（`controller/channel.go:574` `UpdateChannel`）。仅 admin 可调，但会留痕于浏览器 devtools / 代理 / 日志。建议单独立项。

---

## 2026-08-06

### fix(test/probe): GPT 与 Claude 的新旧模型 max_tokens 兼容
- **分支**: `upstream-model-probe`
- **类型**: 修复
- **涉及文件**: `controller/channel-test.go`, `controller/channel_upstream_probe.go`, `controller/channel_upstream_probe_test.go`, `common/config/config.go`, `model/option.go`
- **说明**: `buildTestRequest` 原本对所有模型发同一份请求，探针又固定 `max_tokens=16`。这在两类模型上**必然 400**，而且失败原因与「模型是否可用」无关。新增 `testRequestMaxTokensFor(modelName)` 按模型能力给值，测活（弹框 / 自动巡检）与探针共用。
- **🔴 修掉一个既有 bug（不是探针引入的）**: Claude 的 `MaxTokens` 字段是 `json:"max_tokens"`，**没有 omitempty**（`anthropic/model.go:309`）。而 `buildTestRequest` 从不设置它 → 发给 Anthropic 的是 `"max_tokens": 0` → API 直接拒绝。**这意味着弹框测试 Claude 模型、以及自动巡检测活 Claude 渠道，一直都是失败的**。这很可能就是「新旧模型兼容错误」的主要来源之一。
- **我引入的同类风险也一并修掉**: 探针的 `max_tokens=16` 经 `openai/adaptor.go:86-88` 转成 `max_completion_tokens: 16`。对 Claude thinking 模型，thinking budget 有 1024 下限（`anthropic/main.go:133-136`）且 Anthropic 要求 `max_tokens > budget_tokens`，16 必然 400；对 OpenAI 推理模型，16 不够覆盖 reasoning tokens，会导致空内容或报错。
- **取值**: Claude thinking → 1200（大于 budget 下限 1024 并留出可见输出余量）；OpenAI 推理模型（o1/o3/o4/gpt-5）→ 1000；其余 → 16。
- **范围限定 GPT + Claude**：其他厂商的参数兼容暂不处理。项目对 Claude 的 `temperature` 兼容**早已完善**，无需改动 —— `IsThinkingModel` 强制 `temperature=1` 并清空 `top_p`/`top_k`（`anthropic/main.go:143-146`）、`IsNoSamplingModel` 处理 Opus 4.7+ 的「temperature is deprecated for this model」（`:160-164`）。OpenAI 侧因 `Temperature` 带 `omitempty`、`buildTestRequest` 不设值，零值不会被发出，本就安全。
- **移除配置项** `UpstreamModelProbeMaxTokens`（改为按模型自适应，固定值已无意义）。功能未上线，options 表无此 key，无迁移成本。
- **前缀匹配的边界**: `isOpenAIReasoningModel` 用 `lower == p || HasPrefix(lower, p+"-")` 而非裸 `HasPrefix`，否则 `gpt-51-turbo` 会被 `gpt-5` 误匹配、`openai-custom` 会被 `o1` 误匹配。单测里专门固化了 5 条误匹配边界。
- **验证**: 新增 `TestTestRequestMaxTokensFor`（18 组，含 thinking / 推理模型 / 普通模型 / 5 条前缀误匹配边界 / 「任何模型都必须 >= 1」）与 `TestIsOpenAIReasoningModel`（9 命中 + 10 不命中）。**实测有效性**：临时退回一刀切 → thinking 与推理模型用例立刻 FAIL 并报出 `= 16, want 1200`。`go build ./...`、`go vet ./...`（退出码 0）、`go test ./controller/ ./model/` 全绿。
- **尚未处理**: `temperature` 类参数错误目前仍归为 `inconclusive`。按同构逻辑（上游能对参数报错说明它认识这个模型）本应判模型可用，但需要真实错误样本才能准确匹配各家格式，留待后续。

### fix(upstream): 429 / 503 改为模型级判定，不再中止渠道探测
- **分支**: `upstream-model-probe`
- **类型**: 修复
- **涉及文件**: `controller/channel_upstream_probe.go`, `controller/channel_upstream_probe_test.go`, `controller/channel_upstream_update.go`, `common/config/config.go`, `model/option.go`
- **说明**: 原实现把 429 归为「上游整体不可用」，连续 2 次就中止**整个渠道**的剩余探测；503 则完全没处理。这两个判断都错了 —— 它们是**模型级**信号，渠道本身是好的，不该拖累同渠道其他模型的探测。
- **新增两个 verdict**:
  - `rate_limited`(429) —— 上游能对这个模型做限流，说明它认识该模型并愿意服务，**是模型可用的证据**
  - `unavailable`(503) —— 该模型当前无可用后端，模型级信号，渠道正常
- **处置**：
  - `429` 两个方向都「不动」。pendingRemove 不删是因为模型可用，删了是误伤；pendingAdd 不加是因为 —— **很多网关的限流检查发生在模型路由之前，对不存在的模型也会返回 429**，直接当 alive 会把不存在的模型加进列表，不加的代价只是延迟一轮。
  - `503` **pendingRemove 准予删除**，pendingAdd 不加。准删的依据是双重信号：能进 pendingRemove 就意味着上游 `/v1/models` 已不返回它，503 是第二个独立证据，两者都指向「这个模型没了」。留着反而更糟 —— 请求会路由到它然后失败；删掉后路由能找到其他仍提供该模型的渠道。**「503 只是临时抖动会导致误删」的担心不成立**：临时抖动时 models 接口通常仍列着该模型，根本不会进 pendingRemove，探针也就不会被触发。批量误删仍有比例保护（>50% 且本地 ≥5 个模型）兜底。
- **为什么 unavailable 不并入 not_found（处置相同）/ rate_limited 不并入 inconclusive（处置相同）**: 运维含义完全不同 —— 「模型下架了」和「模型还在但后端全挂了」需要的动作不一样，后者通常意味着要联系上游。上线看日志时「限流 45 个 + 无结论 5 个」和「无结论 50 个」是两回事，前者说明该渠道正被限流、探测结果基本有效，后者说明探针真的没拿到信息。轮末统计日志已加上这两个计数。
- **彻底移除「渠道级中止」机制**: 原实现对连续 429 中止，中途改为对 401/403/402 中止，最终**全部删掉**。确立的原则是：**探针只回答「这个模型怎么样」，不从单个模型的失败去推断「整个渠道都完了」**。逐条否掉中止理由 ——
  - `403` 经常是**模型级权限**（OpenAI 部分模型需组织验证、Azure deployment 权限、中转站按套餐分组），中止会误伤同渠道其他完全正常的模型
  - `402` 语义各家网关不统一，有些平台按模型分配额度
  - `401` 虽是 key 级，但探针只用了一个 key（`GetNextAvailableKey`），**多 key 渠道下不能代表其他 key** —— 这一点在 `classifyProbeError` 里已为 `not_found` 做了降级，中止逻辑却漏了
  - 收益也比预估的小：这几类都是**立即返回**，只消耗次数配额、不占用时长预算
  
  资源控制全部交给预算：单渠道次数（30）、单渠道时长（120s）、全局每轮次数（200）。代价是 key 整体失效的渠道会吃掉 30 次全局配额，可接受。`probeBudget` 因此简化掉 `aborted` / `abortReason` 两个字段和整个 `noteResult` 方法。
- **原实现的两个缺陷随之消失**: (1) 超时路径 `StatusCode=0` 会让 `note429(false)` **重置连续计数**，而超时恰恰是限流最常见的表现形式，导致 `429 → 超时 → 429` 永远触发不了中止；(2)「连续」定义过严，`429 → 成功 → 429` 这种限流边缘状态永远累计不到阈值。既然中止机制整个删掉，这两个缺陷不复存在。
- **移除配置项** `UpstreamModelProbeConsecutive429`（连续 429 中止阈值已无意义）。该功能尚未上线，options 表中不存在此 key，无迁移成本。
- **顺带修正一处测试断言**: `TestRelayErrorHandlerFallbackMessagesNeverCauseNotFound` 原本断言 `== inconclusive`，但它的真实意图是「不得判为 not_found」。断言写窄会在新增 verdict 时误报，已改为 `!= verdictNotFound`。
- **验证**: `controller` + `model` 两包 **216 个用例全绿、0 失败**。新增 429/503 各 2 组判定用例；中止相关用例改为锁死「任何状态码都不中止渠道」这条不变式（覆盖 401/403/402/429/503/500/502/504/404/超时共 10 个码）+「预算耗尽是唯一停止条件」。**实测有效性**：临时去掉 429 判定分支 → 相关用例立刻 FAIL。`go build ./...`、`go vet ./...`（退出码 0）通过。

### fix(stats): Dashboard 与曲线图统一按可计费日志类型过滤
- **分支**: `upstream-model-probe`
- **类型**: 修复
- **涉及文件**: `model/log.go`
- **说明**: `GetAllGraph`（`:451`）、`GetUserGraph`（`:500`）、`getDashboardMetrics` 的三条查询（`:603/616/626`）此前对 logs 表**不做任何 type 过滤**，`COUNT(*)` / `SUM(quota)` / `SUM(prompt_tokens+completion_tokens)` 会把非用户流量的日志行一并算进去。新增 `applyBillableLogTypes` helper（`type IN (LogTypeConsume, LogTypeError)`），口径与 `model_metrics.go:200` 的 `AggregateLogsForHour` 对齐 —— 此前同一个仓库里两套统计口径并存。
- **发现方式**: 代码审计。这是我在 commit `8957594` 引入探针日志时**声称已验证、实际漏掉**的问题。当时只查了 `SumUsedQuota`（它确实按 `LogTypeConsume` 过滤）就下了「不会污染统计」的结论，没有穷举所有聚合路径。教训：验证「新数据不污染统计」时必须枚举**所有**读取路径，单点验证不足以支撑全称结论。
- **为什么探针触发了这个既有缺陷**: 既有的 `LogTypeSystem` 行只有注册赠送日志，经 `RecordLog` 写入且**不设 `Quota`/`PromptTokens`/`CompletionTokens`**（`log.go:62-77`），金额全为 0，只贡献 `count`。探针日志是**第一批带非零金额的 system 行**，会同时污染请求数、token 数、quota 消耗和 Top-5 模型榜。所以缺陷是既有的，探针是把它暴露出来的触发条件。
- **顺带修正的既有偏差**: 注册赠送日志此前会被计入 Dashboard 的请求数与曲线图的 count（虽不贡献金额）。修复后这部分也被正确排除 —— 统计口径更准，但**已部署实例升级后 Dashboard 的历史请求数会略微下降**，属预期内。
- **影响面**: 修复前，探针开启时污染管理员 Dashboard 的 RPM/TPM/QuotaPM/今日请求数/今日消耗/Top-5 模型榜。营收统计（`SumUsedQuota`/`SumUsedToken`）与模型性能指标（`AggregateLogsForHour`）本就有正确过滤，未受影响。
- **验证**: `go build ./...`、`go vet ./...`（退出码 0）、`go test ./model/ ./controller/` 全绿。

### fix(upstream): 探针改为套用 model_mapping，与真实请求路径对齐
- **分支**: `upstream-model-probe`
- **类型**: 修复
- **涉及文件**: `controller/channel_upstream_probe.go`, `docs/plans/2026-08-05-上游模型同步真实请求探针.md`
- **说明**: 探针原本刻意跳过 `util.GetMappedModelName`，用上游原名请求。这是设计上的错误 —— 它只回答了「上游有没有这个名字」，而探针真正要回答的是「**这个模型加进本地列表后，用户请求它能不能成功**」。用户请求走的就是映射后的名字，探针不走同一条链路，就可能出现「探针报 alive、用户实际调用失败」，比不探更糟。另一层理由：管理员显式配置 `model_mapping` 已经表达了「该模型要用映射名调上游」，这个显式意图应优先于 `/v1/models` 的自动发现结果。现与 `testChannel`（`channel-test.go:325-327`）保持一致。
- **不会双重映射**: `GetRelayMeta`（`relay_meta.go:164-170`）内部也会应用映射，但它基于 `meta.OriginModelName`，而探针给 `SetupContextForSelectedChannel` 传的是空字符串，那里是空转。已确认。
- **日志新增映射信息**: `probeResult` 加 `MappedModel` 字段，仅在与原名不同时写入日志 `映射后=xxx`。否则排查时会困惑「我探的是 gpt-4，为什么错误里说 gpt-4-turbo 不存在」。
- **计费口径不变**: `calcProbeQuota` 仍用原名而非映射名，与 `recordChannelTestConsumeLog`（`channel-test.go:361` 传的也是原名）的既有惯例一致 —— 按请求的模型名计费，而非上游实际用的名字。
- **验证**: `go build ./...`、`go vet ./...`（退出码 0）、`go test ./controller/ ./model/` 全绿。映射逻辑复用 `util.GetMappedModelName`（对不在映射表中的模型是恒等变换），未新增单测。

### fix(model): AddAbilities 对 models / groups 去重，从源头消除主键冲突
- **分支**: `upstream-model-probe`
- **类型**: 修复
- **涉及文件**: `model/ability.go`, `model/ability_test.go`
- **说明**: 新增 `normalizeAbilityKeys`（trim + 丢空项 + 保序去重），`addAbilitiesTx` 改为先规范化再做笛卡尔积。此前 `AddAbilities` 直接 `strings.Split` 后逐项 trim，重复模型名会构造出主键 `(group, model, channel_id)` 相同的记录，导致整批插入失败。管理员从 UI 手工编辑模型列表时没有任何去重保护，一次手滑就会让该渠道的 abilities 无法重建。
- **与上一条的关系是互补而非重复**: 事务保证「失败时不损坏已有数据」，去重保证「不失败」。两者都要 —— 事务是安全网，去重是治本。
- **行为变更**: 重复输入从「报主键冲突错误」变为「静默去重后正常工作」。这与上游同步路径（`upstreamNormalizeModelNames` 早就在去重）的行为一致，也比报错对管理员更友好。副作用是 UI 上填重复模型名不再有任何提示，保存后列表里仍是原样字符串、只有 abilities 被去重。
- **顺带简化**: 内层循环不再需要 trim 和空值判断，规范化统一在入口完成。
- **测试改造**: 去重后「重复模型名」不再是有效的插入失败源，上一条的事务回归测试会失效。改用 SQLite 触发器（`RAISE(ABORT)`）制造插入失败 —— 这样回归测试只验证「INSERT 失败就回滚」这一个属性，不再耦合任何具体失败原因。注意 SQLite 触发器体内不允许绑定变量（`trigger cannot use variables`），只能拼字符串。
- **验证**: 新增 `TestAddAbilitiesDeduplicates`（7 组：模型重复/带空格重复/分组重复/两者都重复/混入空项/无重复不受影响）与 `TestNormalizeAbilityKeys`（7 组含保序、空串、全分隔符）。改造后重新验证事务回归测试仍然有效：临时去掉事务 → 立刻 FAIL 并报 `失败前 3 条 ability，失败后 0 条`。`model` 包 **24 个用例全绿**，`go build ./...`、`go vet ./...`（退出码 0）通过。

### fix(model): UpdateAbilities 的先删后插改为事务，防止渠道模型被静默清空
- **分支**: `upstream-model-probe`
- **类型**: 修复
- **涉及文件**: `model/ability.go`, `model/ability_test.go`(新增)
- **说明**: `UpdateAbilities` 一直是「先 `DeleteAbilities` 全删、再 `AddAbilities` 全建」且**没有事务包裹**。INSERT 失败时 DELETE 已经提交，该渠道的 abilities 变成 **0 条 —— 等价于所有模型不可路由**，且调用方只看到一个主键冲突错误，完全联想不到"模型已经全没了"。抽出 `addAbilitiesTx` / `deleteAbilitiesTx` 接受 `*gorm.DB`，`UpdateAbilities` 用 `DB.Transaction` 包裹；`AddAbilities` / `DeleteAbilities` 的公开签名保持不变（`model/channel.go:494/558/649` 三处独立调用不受影响）。已确认 `channel.Update()`（`channel.go:619`）用的是全局 `DB` 而非事务句柄，不会产生嵌套事务。
- **影响面比看起来大**: `UpdateAbilities` 在**任何** `channel.Update()` 时都会执行 —— 管理员在 UI 编辑渠道（哪怕只改个备注）、批量导入 Key、上游同步 apply，全都走这条路。
- **触发条件在生产中很可能已经发生过**: `AddAbilities` 对 `channel.Models` **不做去重**，重复模型名会构造出主键 `(group, model, channel_id)` 相同的记录导致插入失败。而管理员从 UI 手工编辑模型列表时没有任何去重保护。表现为「编辑渠道后该渠道所有模型突然不可用」，排查时只会看到一条主键冲突报错。
- **验证**: 新增 `model` 包的**第一个测试文件**（此前该包零测试），用 SQLite 内存库。核心用例 `TestUpdateAbilitiesRollsBackOnInsertFailure` 用重复模型名触发真实的插入失败。**实测有效性**：临时去掉事务后该测试立刻 FAIL，且报出 `失败前 3 条 ability，失败后 0 条` —— 直接复现了"所有模型不可路由"。另有跨渠道隔离、Enabled 跟随渠道状态、清空模型列表三组用例。`go build ./...`、`go vet ./...`（退出码 0）、`go test ./model/ ./controller/` 全绿。
- **未做（待确认）**: ~~`AddAbilities` 仍不对 models/groups 去重~~ → 已在下一条补上。

### chore(upstream): 探针单次超时默认值 20s → 10s
- **分支**: `upstream-model-probe`
- **类型**: 优化
- **涉及文件**: `common/config/config.go`
- **说明**: 探针发的是 `max_tokens=16` 的最小请求，正常 1-3s 返回；超过 10s 基本是模型有问题或上游过载，继续等没有信息量。20s 超时会让单个卡住的模型白白吃掉 1/6 的单渠道时长预算（默认 120s）。按实测口径：平均响应 ≤4s 时瓶颈是 `MaxPerChannel=30` 而非时长预算；调低超时主要是压缩异常样本的尾部开销。该项可后台热改，无需发版。
- **关联计划**: `docs/plans/2026-08-05-上游模型同步真实请求探针.md`

---

## 2026-08-05

### feat(upstream): 上游模型同步接入真实请求探针
- **分支**: `upstream-model-probe`
- **类型**: 新功能
- **涉及文件**: `controller/channel_upstream_probe.go`, `controller/channel_upstream_probe_test.go`, `controller/channel_upstream_update.go`, `model/log.go`, `model/option.go`, `common/config/config.go`, `common/config/channel_other_settings.go`
- **说明**: 给巡检的 diff 结果加一道真实请求验证门 —— pendingAdd 探测通过才加入、pendingRemove 探测确认「上游明确说不存在」才删除。`UpstreamModelProbeEnabled` 默认关闭。探测量等于 diff 大小，平时接近 0，只在上游列表变动时产生调用。**手动 apply 路径不走探针**，管理员保留最终决定权（否则渠道持续限流时探测全是 `inconclusive`，管理员会被锁死）。只在「该方向真的会被自动应用」时才探 —— 结果只进人工队列的话探测是白花钱。
- **🔴 实现中发现并修掉的一个致命缺陷**: 原设计打算用 `util.RelayErrorHandler` 拿上游错误。读代码发现它在 body 解析失败时会**编造兜底文案**（`relay/util/common.go:182-202`），其中 404 那条是 `"资源未找到 (404): 请求的端点或模型不存在"` —— **含「模型不存在」四字，正好命中关键词白名单**，且同时命中「404 + Message 非空」信号，属双重命中。真实后果：base_url 配错或上游反代挂掉 → 所有模型返回 404 + 该文案 → 全部判 `not_found` → 一轮删光整个渠道。实测 8 条兜底文案里只有 404 那条会命中，而 404 恰恰是配置出错时最典型的返回。**修法有两层**：(1) 探针改为自己解析上游 body（`parseProbeUpstreamError`），不经过会编造文案的 `RelayErrorHandler`；(2) 恢复 `bodyParsed` 参数作为 `not_found` 的硬前置条件，拿不到上游原话时一律 `inconclusive`。
- **教训（值得记住）**: 这个缺陷我的单测原本抓不到 —— 因为测试里手动构造了 `apiErr = nil`，而真实调用路径下 `RelayErrorHandler` 永远返回非 nil 且 Message 永远非空。**纯函数的测试用例必须来自真实调用路径的可能输入，而不是想象的输入。** 现已加 `TestRelayErrorHandlerFallbackMessagesNeverCauseNotFound` 把全部 8 条兜底文案钉死，并做了反向断言（若 404 文案不再命中白名单则测试主动失败并提示重新评估门禁必要性）。实测有效性：临时去掉 `bodyParsed` 门禁后该测试立刻 FAIL。
- **超时必须外层自己包**: `relay/channel/common.go:36-38` 明确「不绑定客户端 context」，超时只由全局 `HTTPClient.Timeout` 控制（默认 **5 分钟**）。串行探 30 个模型最坏 2.5 小时，而巡检本身是串行遍历所有渠道的。解法是 `goroutine + buffered chan + select`。`done` 必须带 buffer，否则超时返回后发送方永久阻塞、goroutine 泄漏；带 buffer 时泄漏的 goroutine 会在 HTTPClient 超时后自行退出，同时存在上限等于探测预算。
- **日志复用 logs 表，零前端改动**: 新增 `model.RecordModelProbeLog`（`Type=LogTypeSystem`、`TokenName=model-probe`）。**不能复用** `RecordConsumeLogWithOtherAndRequestID` —— 它在 `LogConsumeEnabled` 早退之前无条件调用 `metrics.ObserveConsume`（该埋点位置是 P1 时有意为之），复用会让探针流量污染 `oneapi_llm_*` 指标；且它硬编码 `LogTypeConsume`。quota 仅记录不扣费；`SumUsedQuota`/`SumUsedToken` 都按 `LogTypeConsume` 过滤，`LogTypeSystem` 不进营收统计。前端日志页筛「类型=系统」+「令牌名称=model-probe」即可按渠道/模型检索。**⚠️ 此处的验证不完整 —— 只查了 `SumUsedQuota` 就下了结论，遗漏了 `GetAllGraph` / `GetUserGraph` / `getDashboardMetrics` 三条不过滤 type 的聚合路径。已由 2026-08-06 的审计发现并修复，见下方条目。**
- **不能复用 `testChannel`**: `channel-test.go:294` 有 `strings.Contains(channel.Models, specifiedModel)` 白名单检查，而 pendingAdd 的模型压根不在 `channel.Models` 里，必然返回 `not supported by this channel`。故新写 `doProbeChannelModel`，`channel-test.go` **零改动**（它挂着管理员测活和自动启停渠道两条命脉）。另刻意不套 `util.GetMappedModelName`：pendingAdd 是上游真名（映射会反向搞错），pendingRemove 已排除 redirect source（映射对它是恒等变换），两者用原名都正确。
- **settings 回填以原始 pending 为基准**: 被探针暂缓的模型必须留在 `LastDetectedModels`/`LastRemovedModels` 里，管理员才能在 UI 上看到并手动决策。`approved == pending` 时等价于原来的清空行为。
- **成本控制**: 每渠道 30 次 + 全局每轮 200 次 + 单渠道 120s 时长预算 + 单次 20s 超时 + 连续 2 次 429 中止本渠道（限流下结果全是 `inconclusive`，继续探纯烧钱）。刻意保持串行不引入渠道内并发 —— 同一个 key 并发打上游更容易触发 429，而 429 恰恰是中止条件。全局预算用包级 `atomic.Int64`，安全前提是 `upstreamUpdateTaskRunning` 的 CAS 已保证同一时刻只有一轮巡检；因此 `checkAndPersistUpstreamChanges` **签名完全不变**，三个 HTTP handler 调用点无需改动。
- **配置解析**: 新增 `setPositiveIntOption` helper。超时/预算/上限这类项取 0 的语义是"立即失败/永不执行"，沿用 `config.X, _ = strconv.Atoi(value)` 会让一次脏数据静默瘫痪功能。每渠道逃生舱 `UpstreamModelProbeDisabled` 用**负极性 + omitempty**，现有渠道的 settings JSON 一个字节都不变，零迁移风险。
- **未做（有意）**: 僵尸模型（上游列表虚报、两边都有 → diff 为空 → 探针不触发）探不到；`not_found` 的 pendingAdd 每轮会重探（上游一直虚报就一直有成本，可选缓解是进程内 `sync.Map` 缓存 + TTH，待观察真实成本后再定）；Codex 模型判 `skipped`（复用 `testChannelViaResponses` 会连带写 `LogTypeConsume` 污染渠道测试记录）。
- **验证**: `controller` 包累计 **183 个用例全绿、0 失败**。新增 `parseProbeUpstreamError` 的 20 个用例（HTML/纯文本/截断 JSON/空对象一律 false，标准 OpenAI 与顶层平铺形态一律 true）、`probeBudget` 的 6 个用例（单渠道上限、全局跨渠道共享、时间预算、连续 429、非 429 重置计数、中止后一律失败）、`truncateProbeMessage` 的多字节安全、`upstreamProbeEnabledFor` 与 `probeUnsupportedReason` 的矩阵。`go build ./...` 与 `go vet ./...`（退出码 0）通过。
- **尚未验证（需真实上游）**: 各 adaptor 的 alive 判定准确性、探测 quota 数值、429 中止的实际触发、单轮巡检总耗时、`oneapi_llm_*` 指标未被污染。上线须按计划文档的灰度步骤逐项核对。
- **关联计划**: `docs/plans/2026-08-05-上游模型同步真实请求探针.md`

### feat(upstream): 模型探针的结论分类器（纯函数层，尚未接入）
- **分支**: `upstream-model-probe`
- **类型**: 新功能
- **涉及文件**: `controller/channel_upstream_probe.go`(新增), `controller/channel_upstream_probe_test.go`(新增)
- **说明**: 上游模型探针的第一层 —— 四态结论（`alive` / `not_found` / `inconclusive` / `skipped`）与判定规则，全部为纯函数、零 IO、无运行时副作用，本 commit 尚无调用方。核心设计是**只有上游明确说「这个模型不存在」才是 `not_found`，其余一切失败都是 `inconclusive`**：把 `inconclusive` 误判成 `not_found` 的后果是批量误删模型，比漏删严重得多。`not_found` 需命中三个明确信号之一：404 且带非空错误消息、`error.code`/`error.type` 命中封闭枚举、错误消息命中关键词白名单。
- **两条最容易翻车的边界（已用单测固化）**: (1) `"You do not have access to this model"` —— 无权限不等于不存在；(2) `"This model's maximum context length is 4096"` —— 含 `model` 字样但模型确实存在。用关键词白名单而非"400 就算不存在"正是为了挡住这两类。反过来，OpenAI 的 `"The model 'x' does not exist or you do not have access to it"` 会命中 `does not exist` 判为 `not_found` —— 对单 key 渠道这是**正确**的（这个 key 服务不了它），多 key 渠道则降级为 `inconclusive`。
- **数字类 code 自动排除**: `error.code` 在 JSON 里可能是 string / number / null。`normalizeErrCode` 归一化后 `float64(404)` 变成 `"404"`，不在封闭枚举里，等于自动被排除 —— 数字 code 不构成「模型不存在」的明确信号。
- **对计划的一处偏离**: `classifyProbeError` 去掉了原计划的 `bodyParsed` 参数，改用 `apiErr == nil` 表达"没解析出上游错误体"。一个参数能表达的事不用两个，否则调用方可能传出 `apiErr != nil && bodyParsed == false` 这种自相矛盾的组合。
- **`skipped` 的语义是「探针无能力」而非「探测失败」**: 因此它在两个场景下都批准执行（信任上游）。这保证对 embedding/tts/视频类模型完全不改变现有行为，上线不引入回归。而 `inconclusive` 在两个场景下都暂缓 —— 保持现状最安全，且下轮 diff 从零重算会自然重试。
- **验证**: 新增 `channel_upstream_probe_test.go`，含 `classifyProbeError` 的 28 个用例、`isModelNotFoundMessage` 的命中/不命中各 10+ 项、`normalizeErrCode` 的类型矩阵、`filterByProbeVerdicts` 处置表的全部 8 格 + 缺失键/未知 scene/空输入/顺序保持。`controller` 包累计 127 个用例全绿、0 失败。`go build ./...` 与 `go vet ./...`（退出码 0）通过。
- **关联计划**: `docs/plans/2026-08-05-上游模型同步真实请求探针.md`

### feat(upstream): 自动删除模型加比例保护，防上游返回不相干列表导致一轮删光
- **分支**: `upstream-model-probe`
- **类型**: 新功能
- **涉及文件**: `controller/channel_upstream_update.go`, `controller/channel_upstream_update_test.go`, `common/config/config.go`, `model/option.go`
- **说明**: 巡检自动删除此前的防误删保护只有两道 —— "上游返回空列表则拒绝整轮"和"ModelMapping 的 redirect source 豁免"。前者只挡得住 `len(upstream)==0`，**挡不住上游返回一个无关模型**（换了 API 版本、路径语义变化、返回空壳列表如 `{"data":[{"id":"default"}]}`）。这种情况下 `len(upstream)=1` 通过检查，本地全部模型被判 pendingRemove，一轮删光，进而触发 `allModelsRemoved` → `AutoDisableChannelById` → **整个渠道被自动禁用**。新增 `shouldBlockBulkRemove` 纯函数 + 两个可后台热改的配置项：`UpstreamRemoveGuardPercent`(默认 50) 与 `UpstreamRemoveGuardMinLocalModels`(默认 5)。触发时不删，转 `LastRemovedModels` 供人工审核并打 `upstreamError`。
- **MinLocalModels 是必需的，不是可选项**: 本地只有 1-3 个模型的渠道，任何删除都 ≥50%。若无下限，比例保护会把现有的"模型全删 → 自动禁用渠道 → 上游恢复后自动重启用"整条链路**静默关掉**（功能看起来还在，实际永不触发）。测试里为此专门写了 4 个回归用例。
- **配置解析上的一个刻意偏离**: 这两项没沿用仓库里 `config.X, _ = strconv.Atoi(value)` 的惯例。那个写法在解析失败时静默得 0，而这里 0 的语义是"关闭保护"/"对所有渠道启用" —— 一次脏数据就会让保护消失或误伤小渠道。改为解析失败或负数时保持默认值。
- **代价**: 比例保护是"宁可漏删不可误删"的取舍。上游真的大批量下线模型时（比如一次下线 60%），自动删除会被拦下、需要人工在 UI 确认。这是有意的 —— 大批量删除本就该有人看一眼。
- **说明**: `shouldBlockBulkRemove` 放在 `channel_upstream_update.go` 而非计划里写的 probe 文件 —— 它完全独立于探针（探针关闭时也生效），代码位置也应独立。
- **验证**: 15 个表驱动用例，覆盖阈值严格大于语义、约束下限的 4 个回归用例、percent=0/负数关闭、local=0/remove=0 边界。`go build ./...`、`go vet ./...`（退出码 0）、`go test ./controller/` 全绿。
- **关联计划**: `docs/plans/2026-08-05-上游模型同步真实请求探针.md`

### fix(upstream): 忽略列表（IgnoredModels）现在同时拦截自动删除
- **分支**: `upstream-model-probe`
- **类型**: 修复
- **涉及文件**: `controller/channel_upstream_update.go`, `controller/channel_upstream_update_test.go`(新增)
- **说明**: `upstreamCollectPendingChangesFromModels` 里 pendingAdd 有 `isIgnored` 过滤，pendingRemove 没有 —— 导致 `IgnoredModels` 只拦新增、不拦删除。翻车场景很实际：上游 `/v1/models` 不暴露但实际可调用的模型（相当常见），管理员手动加进渠道并写入忽略列表以为受保护，结果每轮 diff 它都进 pendingRemove，开了 AutoDelete 就被删掉。从 `ignored` 的字面语义看应该是"巡检别碰这个模型"，而非"别新增但可以删"。现给 pendingRemove 补上同一个 `isIgnored` 闭包。
- **行为变更（必须知道）**: `regex:` 规则从此同时具备"永不自动删除"语义。用宽规则（如 `regex:.*`）的用户会感知 —— 这些模型将不再被自动同步删除。这是本次有意选择的方向：忽略列表本就是"保护手工维护模型"的天然机制。
- **顺带**: 这是 `controller/` 包的**第一个测试文件**。此前该包零测试覆盖，`upstreamCollectPendingChangesFromModels` 这个纯函数一直没有任何保护。新增 18 个表驱动用例，覆盖基础 diff、去重/trim、ModelMapping 的 redirect target/source 语义、忽略列表对两个方向的作用、非法 regex 不 panic（`:241` 的 err 被吞掉）。
- **验证**: 按 TDD 先写测试 —— 改动前 3 个 pendingRemove 忽略用例 FAIL、其余 15 个 PASS，改动后全绿。`go build ./...` 与 `go vet ./...` 通过。
- **关联计划**: `docs/plans/2026-08-05-上游模型同步真实请求探针.md`

### fix(vet): 修复 11 处非常量格式串导致的二次格式化
- **分支**: `upstream-model-probe`
- **类型**: 修复
- **涉及文件**: `controller/relay.go`(9 处), `relay/controller/image.go`(2 处)
- **说明**: `go vet ./...` 在 main 分支即失败 11 处，意味着 CLAUDE.md 要求的"提交前必跑 `go vet`"实际从未通过；且 `go test` 默认执行 vet 子集（含 printf 检查），导致 `controller` 包根本无法运行测试 —— 这也是该包长期零测试覆盖的一个隐性原因。两类问题都是真实缺陷：(1) `controller/relay.go` 的 `retryLog` 已是 `formatRetryLog` 的产物，再传给 `logger.Infof` 会走 `fmt.Sprintf(retryLog)` 二次格式化，而 `retryLog` 内含 `retryReason`（上游错误原因），一旦含 `%` 就输出 `%!q(MISSING)` 类垃圾 → 改为 `logger.Info`；(2) `relay/controller/image.go` 的 `fmt.Errorf(errorMsg)`，其 `errorMsg` 拼了 `fluxError.Detail[0].Msg`，**直接来自上游 API 响应体且该错误会返回给最终用户** → 改为 `fmt.Errorf("%s", errorMsg)`，刻意不新增 `errors` import 以缩小改动面。
- **发现方式**: 为上游探针功能给 `controller` 包写第一个测试时被 `go test` 挡住而暴露。
- **验证**: `go build ./...` 通过；`go vet ./...` 退出码 0、零输出。
- **注意**: `go test ./...` 全量仍有一处失败 —— `common/image/image_test.go` 的 `TestDecode` 从 Wikipedia `http.Get` 下载图片，下载失败后 `img` 为 nil 直接 panic。这是预先存在的外网依赖测试，与本次改动无关，未处理。

---

## 2026-07-31

### refactor(observability): 指标链路改为推送式，告警规则移交 monitor 仓库
- **分支**: `prometheus-p0`
- **类型**: 重构
- **涉及文件**: `deploy/prometheus/run-local.sh`, `deploy/prometheus/docker-compose.agent.yml`(原 `docker-compose.monitoring.yml` 改名), `deploy/prometheus/README.md`, `.github/workflows/guard-metrics-rules.yml`(新增)；**删除** `deploy/prometheus/{alerts,rules,alerts_test,prometheus}.yml`
- **说明**: 把 Prometheus 接入 `~/code/monitor`（监控服务器侧的 Loki+Grafana+Nginx 栈）时确定的分工落地。核心决定：**指标改用推送式**（业务服务器跑 Prometheus agent 抓本机后 `remote_write` 到 nginx 网关 → 监控服务器的 Prometheus），与现有 Loki 日志链路同构，业务服务器只需出站连接、不必开入站端口改安全组。**告警与 recording 规则按部署位置划归 monitor 仓库**（它们在接收端评估）—— 本仓库物理删除副本，`run-local.sh` 改为从 monitor 发布的镜像 `docker cp` 取规则，物理上无法漂移；新增 `guard-metrics-rules.yml` 把这条约定变成 CI 门禁（检测规则文件重现、检测从本地 cp 规则，正则排除 `docker cp`）。`docker-compose.monitoring.yml` 改名为 `docker-compose.agent.yml` 并把 prometheus service 改成 **agent 模式**（`--agent` + `--storage.agent.path`，去掉 retention flag —— 已实测 agent 模式带 `--storage.tsdb.retention.time` 会启动失败）。
- **代价（必须知道）**: 本仓库失去"改指标代码时同一个 PR 里改告警规则"的能力。加一个 `oneapi_llm_*` 指标要开两个 PR、两次发布，且**有顺序依赖：先发指标，后发规则**（反了会让告警引用不存在的指标）。
- **monitor 侧同期改动**: 新增 `prometheus/` 目录（第 5 个镜像）+ nginx `/api/v1/write` 入口（独立 `PROM_BEARER_TOKEN` 与限流 zone）+ Grafana Prometheus 数据源与两个 dashboard + `validate-rules.yml`（PR 阶段跑 promtool）。规则迁移时做了 5 处 remote_write 适配：severity 归一到 `critical/high/medium/low`、补 `category`、新增 `MetricsAgentGone`、`container` label 改 `name`、全局聚合加 `site` 维度。
- **验证**: `go build ./...` 与 `go test -race`（metrics + middleware）通过；守卫断言双向验证（正常通过 + 插入违规能拦住）。monitor 侧 `make prom-check` 全绿（34 告警 + 15 recording rule + promtool 单测 SUCCESS），nginx 路由实测 401/415/400/403 四态正确且 Loki 链路无回归，Grafana provisioning 零错误加载。
- **关联计划**: `docs/plans/2026-07-31-prometheus-p1-业务与主机指标.md`

### feat(observability): AI 业务指标 + 主机指标（Prometheus P1）
- **分支**: `prometheus-p0`
- **类型**: 新功能
- **涉及文件**: `common/metrics/{llm,channel,classify,cardinality}.go`(新增), `common/metrics/metrics_test.go`(新增), `middleware/metrics.go`(新增), `middleware/metrics_test.go`(新增), `common/metrics/registry.go`, `common/config/config.go`, `main.go`, `model/log.go`, `middleware/distributor.go`, `controller/relay.go`, `controller/retry_log.go`, `router/relay-router.go`, `deploy/prometheus/{rules.yml,alerts.yml,prometheus.yml,docker-compose.monitoring.yml,alerts_test.yml,README.md}`
- **说明**: 覆盖用户提出的 12 项监控需求。其中 7 项主机指标（CPU/内存/磁盘/IO/网络/Load/文件系统）由 node_exporter + cAdvisor 提供，**one-api 零代码**；TPM/RPM 不建独立指标，用 `rate(counter[5m])*60` 派生。业务侧 8 处埋点全部"加一行"，`relay/controller/text.go` 零改动、12 个重试循环一行不动。三个关键设计决定：(1) **Group A（模型维度）与 Group B（渠道维度）严格不交叉** —— `model`(388) × `channel_id`(百级) × 直方图 14 序列 ≈ 110 万条会打爆 Prometheus，`model_metrics` 表能承受三元组是因为有小时聚合和唯一索引，不能照搬 DB 的维度设计；(2) **两种错误率的指标名前缀彻底分开并用 recording rule 固化公式** —— `oneapi_llm_*` 是用户请求级（SLO，重试不计）、`oneapi_channel_*` 是渠道调用级（含重试），一次请求重试 3 次全失败前者记 1 次后者记 3 次，规则是任何除法的分子分母不得跨前缀；(3) **埋点在 `LogConsumeEnabled` 早退之前** —— 那是可后台动态关闭的开关，运维关掉它的场景（DB 压力大）恰好最需要监控，放在后面则 tokens 曲线掉零与"真的没流量"完全无法区分。渠道失败埋在 `processChannelRelayError` **函数体内**而非调用点：该文件有 12 个独立重试循环、30 个调用点，在调用点埋只能覆盖 1/12。处理了 **SSE 流式 200 陷阱**（响应头写出后中途失败状态码仍是 200，只看状态码会系统性低估错误率），解法是 `recordFinalErrorLog` 写 context 标记、中间件优先读它 —— 副产品是 Prometheus 失败计数与 `logs` 表 `LogTypeError` 行数由构造保证一致。`Error.Type` 不能当 label（`relay/util/common.go` 会用上游 JSON 整体覆盖它，基数无界），改为以状态码为主键的 9 值封闭枚举并有单测守住封闭性。延迟桶前 7 个与 `model.LatencyBoundaries` 逐值对齐（有单测），后 4 个扩到 600s（生产 `STREAMING_TIMEOUT=600`，DB 侧上界 30s 使 40s 与 25 分钟的请求同桶，P95 失真）。新增 31 条告警 + 14 条 recording rule。序列数实测 ~1780（含 P0 的 108）。
- **验证**: `go build ./...`、改动范围 `go vet`、`go test -race`（metrics + middleware）全部通过；`promtool check rules` 31+14 条合法；`promtool test rules` SUCCESS（专门为 `LLMTrafficDroppedToZero` 与 `ChannelDegraded` 流量下限写了单测，前者是最容易写成永不触发的规则）。运行时实测：503 无渠道路径三个指标齐全；基数守卫在上限 50 + 并发 200 个随机模型名下 distinct label 精确停在 51（50+`__other__`）、`label_overflow_total`=302；关掉两个开关后业务指标序列数归零而 P0 的 15 条完好。
- **单测抓到并修复的两个真实缺陷**: (1) 基数守卫原用"先 Load 检查再 Add"，两步间有窗口，50 goroutine 并发下上限 100 冲到 113 —— 改为用 `LoadOrStore` + `Add` 返回值做原子闸门（超限回退），硬上限成立；(2) 503 请求原本完全不进 `llm_requests_total`（distributor 在 `c.Set("model")` 之前 abort 且不走 `recordFinalErrorLog`），后果是"某模型丢光全部渠道"在 SLO 上显示零影响 —— 已补 `CtxModelKey` 兜底键。
- **未验证项**: token 精确性、独立于 `LogConsumeEnabled`、两种错误率的 1:3:1 不变式、长请求落桶、与 DB 对账、主机/容器指标 —— 需 mock 上游或 Linux 环境（本地渠道指向真实外部 API，不能压测）。
- **关联计划**: `docs/plans/2026-07-31-prometheus-p1-业务与主机指标.md`

### feat(observability): 引入 Prometheus 指标导出与 pprof（P0：进程与依赖健康度）
- **分支**: `prometheus-p0`
- **类型**: 新功能
- **涉及文件**: `common/metrics/registry.go`(新增), `common/metrics/collectors.go`(新增), `common/metrics/server.go`(新增), `common/config/config.go`, `main.go`, `go.mod`, `go.sum`, `deploy/prometheus/{prometheus.yml,alerts.yml,servicemonitor.yaml,README.md}`(新增)
- **说明**: 补齐三块此前完全观测不到的盲区：Go runtime（goroutine/GC/内存/fd/调度延迟）、DB 连接池（生产 `SQL_MAX_OPEN_CONNS=300` 跨公网连 RDS，`wait_count` 此前无任何观测手段）、Redis 连接池（AWS serverless ElastiCache 有 scale 抖动）。新增 leaf 包 `common/metrics`（只依赖 config/env/logger，禁止 import model 等以避免未来循环依赖），私有 Registry 不用 `DefaultRegisterer`；DB 指标复用官方 `collectors.NewDBStatsCollector`（导出 `go_sql_*`，带 `db_name` label），Redis 因 go-redis v8 无官方实现故自写 collector。`/metrics` 与 `/debug/pprof/*` 挂在**独立端口** + Bearer token（常量时间比较），刻意不复用 `middleware.RootAuth()`——它每次 scrape 打一次 DB，且 DB 挂掉时监控端点会一起挂。pprof 五个 handler 显式注册而非 `import _ "net/http/pprof"`，避免污染 `http.DefaultServeMux`。`LOG_DB == DB` 时只注册一次，避免导出两份相同数字误导告警。顺带移除 `monitorGoroutines()` 里每 30s 一次的 `runtime.ReadMemStats`（stop-the-world 操作，GoCollector 已基于 `runtime/metrics` 覆盖）。约 110 条固定小基数序列，无基数爆炸风险。**零业务代码侵入**，未改动 `relay/`、`controller/`、`model/`、`middleware/`；`METRICS_ENABLED=false`（默认）即完全消失。附 11 条告警规则与 K8s ServiceMonitor/NetworkPolicy 清单。业务指标（请求量/延迟/tokens/quota）继续由 `model_metrics` 与 `logs` 表承担，本次刻意不复制，避免两套数字对不上。
- **验证**: `go build ./...` 通过；改动范围内 `go vet` 通过。本地实测：401/200 鉴权正确；`SQL_MAX_OPEN_CONNS=1` + 60 并发下 `go_sql_wait_count_total` 0→120、`wait_duration_seconds_total` 0→1.29s（证明 collector 在 `Collect()` 时实时取快照而非注册时定格）；Redis `pool_hits_total` 1→354、`pool_connections` 1→8；主端口 `/metrics` 与 `/debug/pprof/` 均返回 404，证明 `DefaultServeMux` 未被污染。
- **注意**: `go get` 顺带升级了 5 个 `golang.org/x/*` 包（crypto/net/sync/sys/text），已验证编译通过。`docker-compose.yml` 未改动——启用需手动加 `METRICS_*` 环境变量（token 建议走 `.env` 引用，不要写入该文件）。
- **关联计划**: `docs/plans/2026-07-31-prometheus-p0-可观测性.md`

---

## 2026-07-13

### feat(billing): 接入 gpt-5.6-sol/terra/luna，支持 cache_write 与 long-context 计费
- **分支**: `dev-gpt-5.6`
- **类型**: 新功能
- **涉及文件**: `relay/model/misc.go`, `relay/channel/openai/model.go`, `common/model-ratio.go`, `relay/channel/openai/constants.go`, `relay/controller/helper.go`, `relay/controller/opeai_response.go`, `common/model_ratio_gpt56_test.go`
- **说明**: 新增三个 OpenAI 兼容模型。为 `Usage.PromptTokensDetails` 与 `InputTokensDetails` 增加 `cache_write_tokens` 字段；`model-ratio.go` 配置三模型的 Model/Completion/Cache 倍率，并新增 `CacheWriteRatio`（写入 1.25x）+ `GetCacheWriteRatio` 与 `LongContextThreshold`（>272000 触发）+ `GetLongContextMultiplier`（2x）。chat 与 responses 两条计费链路均加入 cache_write 分项计费与 long-context 乘子。long 档全列 2x 通过翻倍 modelRatio 实现，无需第二套价格表。附单测覆盖倍率表、阈值边界与真实样本 quota。
- **关联计划**: `docs/plans/2026-07-13-gpt-5.6-sol-luna-terra.md`

### fix(billing): 修正 gpt-5.6 long-context 输出倍率错误（×1.5 而非 ×2）
- **分支**: `dev-gpt-5.6`
- **类型**: 修复
- **涉及文件**: `common/model-ratio.go`, `relay/controller/helper.go`, `relay/controller/opeai_response.go`, `common/model_ratio_gpt56_test.go`
- **说明**: 官方定价截图确认：long 档输出 ×1.5（而非统一 ×2），输入×2。首次实现统一翻倍 `modelRatio` 导致 output 超收 33%。修正为 `GetLongContextMultipliers` 返回结构体，chat 与 responses 计费分别应用 InputMultiplier（2.0）与 OutputMultiplier（1.5）。单测验证新倍率。
---

## 2026-07-01

### feat(audit): 为 /v1/messages (Claude 原生) 添加 audit 埋点
- **分支**: `AthenaQuery`
- **类型**: 新功能
- **涉及文件**: `relay/controller/claude.go`
- **说明**: 引入 `common/audit` 包，在 `RelayClaudeNative` 中调用 `SetMeta`（记录 isStream 和实际模型名）和 `SetConvertedBody`（记录转发给上游的请求体）；非流式路径在 `doNativeClaudeResponse` 中调用 `SetUpstreamResponse`；流式路径在 `doNativeClaudeStreamResponse` 中调用 `WrapUpstreamBody`，通过 TeeReader 透明捕获上游 SSE 数据。

---

## 2026-06-29

### feat(audit): 审计配置热重载，保存后无需重启服务
- **分支**: `AthenaQuery`
- **类型**: 新功能
- **涉及文件**: `common/audit/manager.go`, `model/option.go`, `common/audit/worker_test.go`
- **说明**: `manager.go` 用 mutex+`hasStarted` 替换 `sync.Once`，提取 `doStart`/`doStop`，新增 `Reload()`。`model/option.go` 在 `updateOptionMap` 里对 key `auditConfig` 触发 `go audit.Reload()`（goroutine 避免锁重入）。保存配置后审计模块自动停止旧实例并以新配置重启，无需重启进程。

### feat(audit): 将 9 个性能配置字段纳入 auditConfig JSON，支持前端覆盖
- **分支**: `AthenaQuery`
- **类型**: 新功能
- **涉及文件**: `common/audit/config.go`, `d:/my/ezlinkai-web/sections/setting/view/settingPage.tsx`
- **说明**: `loadConfig()` 新增解析 `channelSize`、`maxBufferMB`、`diskBufferDir`、`diskBufferMaxGB`、`batchSize`、`flushIntervalSec`、`maxBodyKB`、`maxRespKB`、`retentionDays` 9 个字段；整数 > 0 / 字符串非空时覆盖环境变量默认值。前端新增"高级性能配置"区块，留空则沿用默认值。



### fix(audit): 修复代码审查发现的 7 项数据完整性、竞态和性能问题
- **分支**: `AthenaQuery`
- **类型**: 修复
- **涉及文件**: `common/audit/awsclient.go`, `common/audit/compaction.go`, `common/audit/config.go`, `common/audit/query.go`, `common/audit/spill.go`, `common/audit/worker.go`, `main.go`
- **说明**: 代码审查后集中修复：(1) putRecordBatch 部分成功时只 spill 未发送记录防重复写入；(2) compaction goroutine 改用可取消 context；(3) XRequestID 正则放宽兼容非十六进制 ID；(4) spillStore 加 mutex + 原子 rename 防竞态；(5) AthenaDatabase/Table 标识符校验防 SQL 注入；(6) QueryLogs 用 COUNT(*) OVER() 合并为单次查询减半延迟；(7) 新增 AUDIT_RETENTION_DAYS 数据留存策略。

### fix(audit): 修复审计中间件吞没 panic 及 compaction 30 秒超时必败
- **分支**: `AthenaQuery`
- **类型**: 修复
- **涉及文件**: `middleware/audit.go`, `common/audit/athena.go`
- **说明**: (1) 审计中间件 defer 中捕获 panic 后未 re-panic，导致 Gin 的 RelayPanicRecover 无法触发——改为先完成审计采集再 re-panic；(2) compaction OPTIMIZE 查询需数分钟但 Athena 硬编码 30s 超时——改为从 context deadline 取值，compaction 传入 15 分钟超时。

### refactor(audit): compaction 从进程内定时器改为外部调度
- **分支**: `AthenaQuery`
- **类型**: 重构
- **涉及文件**: `common/audit/compaction.go`, `common/audit/manager.go`, `common/audit/config.go`, `main.go`
- **说明**: 将 Iceberg BIN_PACK compaction 从 audit 模块内部 goroutine 剥离，改为在 main.go 中由 `ENABLE_VIDEO_TASK_POLLER` 环境变量守卫的独立定时任务。保证多实例部署时只在一台机器上执行，消除 `AUDIT_COMPACTION_ENABLED` 配置项。
- **关联计划**: `docs/plans/2026-06-23-audit-compaction-externalize.md`

## 2026-06-22

### refactor(audit): 写入/查询层从 BigQuery 迁移到 Firehose + Iceberg + Athena
- **分支**: `AthenaQuery`
- **类型**: 重构
- **涉及文件**: `common/audit/config.go`、`common/audit/awsclient.go`（新）、`common/audit/athena.go`（新）、`common/audit/compaction.go`（新）、`common/audit/query.go`、`common/audit/serialize.go`、`common/audit/worker.go`、`common/audit/manager.go`、`go.mod`、`go.sum`；删除 `bqclient.go`、`bqclient_test.go`
- **说明**: 将审计模块整体从 GCP BigQuery 迁移到 AWS 原生栈（Firehose PutRecordBatch → Iceberg Table → S3 → Athena），消除跨云 egress 费用（~$184-368/月）。写入改用 JSON + Firehose PutRecordBatch（自动分片 500 条/4MB，部分失败重试）；查询改用 Athena 异步轮询（500ms 间隔，30s 超时）；SQL 注入防护用严格白名单正则校验；新增 Glue 自动建表（Iceberg 格式，day 分区 + x_request_id 排序）；新增每日 OPTIMIZE compaction。移除全部 GCP/BigQuery/protobuf 依赖。
- **关联计划**: `docs/plans/2026-06-22-audit-athena-migration.md`

### perf(audit): Clustering 首列改为 x_request_id
- **分支**: `bigQuery`
- **类型**: 性能优化
- **涉及文件**: `common/audit/bqclient.go`
- **说明**: 将 BigQuery 表 Clustering 字段顺序调整为 `[x_request_id, actual_model, channel_id, user_id]`，x_request_id 排首位以优化按请求 ID 精确查询的性能。

### feat(audit): 新增 BigQuery 审计查看器（后端 API + 前端页面）
- **分支**: `bigQuery`
- **类型**: 新功能
- **涉及文件**: `common/audit/query.go`、`controller/audit_viewer.go`、`router/api-router.go`、前端 `~/code/ezlinkai-web` 下 `app/dashboard/bigquery/`、`sections/bigquery/`、`constants/data.ts`、`components/icons.tsx`、`lib/searchparams.ts`
- **说明**: 新增管理后台审计查看页面。后端提供 `GET /api/audit/logs`（分页列表）和 `GET /api/audit/detail`（完整详情）两个 API，通过 BigQuery 参数化查询实现，强制日期范围（≤31天）确保分区裁剪控制成本。前端新增 Audit 页面（仅管理员可见），支持按 x_request_id 精确搜索、按日期范围分页浏览、查看完整请求/响应详情。
- **关联计划**: `docs/plans/2026-06-22-audit-bigquery-viewer.md`

### refactor(audit): 写入层从 GCS Load Job 迁移到 Storage Write API
- **分支**: `bigQuery`
- **类型**: 重构
- **涉及文件**: `common/audit/bqclient.go`、`common/audit/worker.go`、`common/audit/config.go`、`common/audit/manager.go`、`common/audit/bqclient_test.go`、`common/audit/worker_test.go`、`go.mod`、`go.sum`、`docs/plans/2026-06-10-audit-bigquery-design.md`、`docs/plans/2026-06-10-audit-bigquery-implementation.md`
- **说明**: 将审计数据写入通道从 GCS 上传 + BigQuery Load Job 替换为 BigQuery Storage Write API（`managedwriter` 包 DefaultStream + `EnableWriteRetries`），消除 Load Job 1,500 次/天/表的硬性配额限制和 `job.Wait()` 同步阻塞瓶颈。新增 protobuf 序列化（`dynamicpb` + `adapt` 包，无需 .proto codegen）；spill 落盘仍为 gzip NDJSON（调试友好），重放时转 proto→AppendRows。移除 GCS 直接依赖（`cloud.google.com/go/storage` 降级为 indirect）。建表新增 Clustering（`actual_model`、`channel_id`、`user_id`）免费优化查询。新增 4 个测试覆盖 proto 序列化和 spill 重放。
- **关联计划**: `docs/plans/2026-06-10-audit-bigquery-design.md`

## 2026-06-11

### fix(audit): Shutdown 等待 flush + 透传埋点改用 bytes 缓冲
- **分支**: `bigQuery`
- **类型**: fix
- **涉及文件**: `common/audit/manager.go`、`common/audit/worker_test.go`、`relay/controller/text.go`
- **说明**: 集成层评审遗留项收口。`Shutdown()` 关闭 `recordChan` 后阻塞等待 `ingestLoop` flush 完成（新增 `ingestDone` 信号），避免将来真有 graceful shutdown 时丢失内存尾批。经评估，审计为 best-effort 旁路功能，未引入进程级 SIGTERM 处理（blast radius 过大，与收益不匹配）——重启丢失最多 ~10s（默认 FlushInterval）内存尾批属可接受。`text.go` 透传分支改为仅在 `audit.Enabled()` 时读取原始体并用 `bytes.NewBuffer(raw)` 下发，保持审计关闭时零开销，且不依赖 `c.Request.Body` 读取后的状态。
- **关联计划**: `docs/plans/2026-06-10-audit-bigquery-implementation.md`

## 2026-06-10

### feat(audit): 模型调用全链路审计 → BigQuery
- **分支**: `bigQuery`
- **类型**: 新功能
- **涉及文件**: `common/audit/*`（config.go、record.go、redact.go、truncate.go、context.go、serialize.go、spill.go、bqclient.go、manager.go、worker.go、assemble.go 及对应测试）、`middleware/audit.go`、`middleware/recover.go`、`relay/controller/text.go`、`relay/channel/common.go`、`main.go`、`router/relay-router.go`
- **说明**: 新增与主业务解耦的审计模块，记录模型调用 6 类全链路数据（原始请求头/体、转换后请求头/体、上游响应、返回客户端响应），经脱敏（Authorization/Api-Key 等凭证）、截断（请求 10MB/响应 4MB）后批量写入 BigQuery。两级缓冲：内存（默认 1GB）满则落盘 NDJSON gzip（默认 40GB）经 GCS load job 入库。全程非阻塞 channel 投递 + 哑操作埋点，审计未启用（`AUDIT_ENABLED` 默认关闭）时零开销，任何初始化/运行失败自动降级，绝不阻断主请求。一期仅覆盖 `/completions`、`/chat/completions`。顺带修复 `middleware/recover.go` 既有的 non-constant format string vet 报错。
- **关联计划**: `docs/plans/2026-06-10-audit-bigquery-design.md`、`docs/plans/2026-06-10-audit-bigquery-implementation.md`

## 2026-07-01

### feat(gemini): Omni 视频结果接口透传上游 usage

- **分支**: `gemini-omini`
- **类型**: feat
- **涉及文件**:
  - `relay/model/general.go`
  - `relay/channel/gemini/video_adaptor.go`
- **说明**: `/v1/video/generations/result` 对 gemini-omni 的响应新增 `usage` 字段，透传上游 Interactions API 返回的完整 token 用量（total_tokens / input / output / cached / thought / tool_use 及按模态拆分明细）。扩展 `VideoUsage` 结构承载 token 字段；`HandleVideoResult` 成功路径与缓存命中路径（`buildCachedVideoResponse`）均从 `result` JSON 还原 usage，保持响应格式一致。

### feat(gemini): Omni 视频改为按真实 token 用量计费

- **分支**: `gemini-omini`
- **类型**: feat
- **涉及文件**:
  - `common/video-pricing.go`
  - `relay/channel/gemini/video_adaptor.go`
  - `relay/channel/gemini/billing.go`（新增）
  - `relay/model/general.go`
  - `model/video.go`
  - `relay/controller/video.go`
  - `controller/gemini_video_poller.go`
- **说明**: 废弃创建时固定扣 $0.20 的占位计费，改为按 Gemini 官方 token 定价（输入 $1.50/M、输出文本 $9/M、输出视频 $17.50/M）。创建任务不扣费不记消费 log，任务成功完成后从上游 `usage` 解析真实 token 计数、计算 quota 并异步扣费记 log。并发安全参考 flux：`Video.UpdateIfNotTerminal` CAS（`WHERE status NOT IN ('succeed','failed')`）保证后台 poller 与用户主动查询两条路径只扣一次；CAS 赢得竞争后 goroutine 异步执行 `PostConsumeTokenQuota` 扣费（记入 Token 维度，token_id 来自 `videos.token_id`，创建时落库）并记消费 log（真实 PromptTokens/CompletionTokens）。`videos.quota` 记总费用、`videos.result` 记完整上游 JSON。失败任务不扣不退。创建时保留 $0.2 最低余额门槛（`GetPrePaymentQuota` 返回 $0.2 用于余额校验但不实际预扣）防透支；无 TokenId 时降级为只扣用户余额。
- **关联计划**: `docs/plans/2026-07-01-gemini-omni-usage-based-billing.md`
- **运维提示**: 已部署实例 DB 中旧的 `gemini-omni-flash-preview` fixed $0.20 定价规则不会自动删除（虽不再生效），建议在管理后台清理。

### fix(gemini): Omni 视频任务正确保存 prompt 至 videos 表
- **分支**: `gemini-omini`
- **类型**: fix
- **涉及文件**:
  - `relay/channel/interface.go`
  - `relay/channel/gemini/video_adaptor.go`
  - `relay/controller/video.go`
  - `relay/controller/directvideo.go`
  - `relay/controller/directvideo_xai.go`
- **说明**: `VideoTaskResult` 新增 `Prompt` 字段，Gemini adaptor 提交任务时回填 `req.Prompt`，`invokeVideoAdaptorRequest` 将其透传给 `CreateVideoLog`，使 `videos.prompt` 列记录真实用户输入（此前硬编码为字面量 `"prompt"`）。其余 9 处非 adaptor 调用点补 `""` 占位以修复因 `CreateVideoLog` 签名变更导致的编译失败。
- **关联计划**: `docs/plans/2026-07-01-gemini-prompt-persist.md`

### feat(gemini): Omni 视频查询结果落库到 videos.result 字段
- **分支**: `gemini-omini`
- **类型**: feat
- **涉及文件**:
  - `model/video.go`
  - `relay/channel/gemini/video_adaptor.go`
  - `controller/gemini_video_poller.go`
- **说明**: `FetchAndStoreVideoResult` 增加返回上游完整响应体 `rawJSON`；用户主动查询（`HandleVideoResult`）与后台 poller 各自将其写入 `videos.result` 字段。新增 `model.UpdateVideoResult` 方法。每次查询覆盖为最新一次上游响应。
- **关联计划**: `docs/plans/2026-07-01-gemini-prompt-persist.md`

---

## 2026-06-25

### fix(stream): 修复 wg.Add 竞态、跳过空 EndReason、补充 None 测试
- **分支**: `stream-status-port`
- **类型**: fix
- **涉及文件**:
  - `relay/helper/stream_scanner.go`
  - `relay/util/stream_status.go`
  - `relay/util/stream_status_test.go`
- **说明**: 将 `wg.Add(1)` 移至 `RelayCtxGo` 调用前，消除调度延迟导致的竞态；
  `AppendStreamStatusOther` 在 `EndReason == ""` 时提前返回，避免写入误导性 `"status":"error"` 记录；
  测试新增 `StreamEndReasonNone` 用例及 `TestAppendStreamStatusOther_NoneReasonSkipped`。

### feat(stream): 移植 StreamStatus 机制，持久化流式结束原因
- **分支**: `stream-status-port`
- **类型**: 新功能
- **涉及文件**:
  - `relay/util/stream_status.go`（新建）
  - `relay/util/stream_status_test.go`（新建）
  - `relay/util/relay_meta.go`
  - `relay/helper/stream_scanner.go`
  - `relay/controller/helper.go`
- **说明**: 从 new-api 完整移植 StreamStatus 机制。流式请求的 `logs.Other` 字段现在包含
  `streamStatus:{status, end_reason, end_error, errors}` 段，支持 done/timeout/client_gone/
  scanner_error/handler_stop/eof/panic/ping_fail 共 8 种结束原因。
- **关联计划**: `docs/superpowers/plans/2026-06-25-stream-status-port.md`

## 2026-06-11

### fix(anthropic): 更新 Vertex AI beta flags 白名单
- **分支**: `main`
- **类型**: fix
- **涉及文件**: `relay/channel/anthropic/beta.go`
- **说明**: 移除 Vertex 白名单中 5 个对应功能在 Vertex 上不支持的 flag（`mcp-client` x2、`files-api`、`code-execution`、`skills`），新增 3 个已验证支持的 flag（`compaction`、`context-editing`、`fallback-credit`）。经官方文档交叉验证。
- **关联计划**: 无

## 2026-06-09

### fix(streaming): SSE ping 格式改为 Claude 官方格式
- **分支**: `main`
- **类型**: fix
- **涉及文件**: `relay/channel/common.go`, `relay/helper/common.go`, `relay/helper/stream_scanner.go`
- **说明**: 将 ping 心跳从 SSE 注释格式 (`: PING`) 改为 Claude 官方格式 (`event: ping\ndata: {"type": "ping"}`)，与上游 Claude API 透传的 ping 保持一致。同时将 stream_scanner 中部分 println 调试日志改为 logger 正式日志。
- **关联计划**: 无

### feat(streaming): 等待上游响应期间发送 SSE ping 保活
- **分支**: `stream-ping`
- **类型**: 新功能
- **涉及文件**: `relay/channel/common.go`
- **说明**: 借鉴 new-api 实现，在 `DoRequest` 中增加 pre-request ping 机制。当流式请求等待上游（如 Claude thinking）响应时，定期发送 SSE 注释 (`: PING`) 防止中间代理层（ALB/nginx）误判连接空闲并断开。stop 函数同步等待 goroutine 退出，避免与后续 StreamScannerHandler 产生并发写入竞态。
- **关联计划**: 无（小功能，直接实现）

### refactor(logging): 改用原始 JSON 记录 message_delta 事件
- **分支**: `main`
- **类型**: 重构
- **涉及文件**: `relay/controller/claude.go`
- **说明**: 将 Claude 流式响应中 `message_delta` 的日志从仅记录 `stop_reason` 改为打印完整原始 JSON，便于排查 usage、output_tokens_details 等信息。

### feat(logging): Claude 流式响应增加 stop_reason 日志
- **分支**: `main`
- **类型**: 新功能
- **涉及文件**: `relay/controller/claude.go`
- **说明**: 在流式处理中记录 Claude 响应的 stop_reason 和 OutputTokens，用于排查客户反馈的 output_token 异常问题。
