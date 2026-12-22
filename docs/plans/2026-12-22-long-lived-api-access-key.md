# 长期管理访问密钥（API Access Key）：限定权限 + IP 白名单

## 1. 背景与目标

现有管理令牌（`POST /api/user/token`）本质是服务端会话：管理员空闲 30 分钟、绝对 8 小时失效，写操作需 5 分钟内完成密码 + MFA。无法用于无人值守脚本。

目标：为管理员签发**长期可用**的访问密钥，供脚本**创建渠道**与**拉取用量**；以 **IP 白名单 + 权限范围（scope）+ 可吊销 + 审计** 替代会话期限与逐次 MFA 作为安全边界。

非目标：不放宽现有会话 / 管理令牌的任何规则；访问密钥不能调用 relay（`/v1/*`）接口，也不能管理用户、系统选项或签发其他凭据。

## 2. 风险前提（必须先解决）

### 2.1 当前客户端 IP 可被伪造（阻塞项）

`main.go:262` 使用 `gin.New()` 且未调用 `SetTrustedProxies`，gin 默认**信任任意来源的 `X-Forwarded-For` / `X-Real-IP`**。`c.ClientIP()` 可被请求方任意伪造，基于它的 IP 白名单形同虚设。

处理：新增配置 `TRUSTED_PROXIES`（CIDR 列表），**只用于访问密钥**的 IP 判定（`middleware/trusted_ip.go`），不修改全局 `c.ClientIP()`，避免影响现有限流与日志。解析规则：TCP 对端不在可信代理内时直接使用对端地址并忽略所有转发头；对端可信时从右向左遍历 `X-Forwarded-For`，取第一个不可信地址；存在无法解析的条目时拒绝。

已确认的生产拓扑（2026-12-22，AWS 只读查询）：
`api.ezlinkai.com` → Global Accelerator `ezlink`（TCP 80/443，**ClientIPPreservationEnabled=false**）→ ALB `ezlink`（us-west-1，internet-facing，安全组 443 对 0.0.0.0/0 开放，XFF 模式 append）→ 目标组 4 台 EC2（ezlink-3/4/5/6，VPC 172.31.0.0/16）:5001。

由于 GA 未开启客户端 IP 保留，ALB 看到并写入 XFF 的是 GA 边缘地址（日志中的 `13.248.x`），后端拿不到真实客户端 IP。已于 2026-12-22 处理：
1. GA `ezlink` 与 `jsy`（jsy 组 ALB `jsy`，目标 jsy-1/2，同 VPC）的 80/443 终端节点组均开启客户端 IP 保留，跨组请求实测日志记录真实来源 IP；
2. 6 台实例的 compose 均加入 `TRUSTED_PROXIES=172.31.0.0/16`，随下次部署生效。

附带发现（既有问题，不在本次范围）：全局 `c.ClientIP()` 目前取 XFF 最左侧地址且信任任意来源，可被伪造；同时由于 GA 未保留 IP，按 IP 的限流实际是按 GA 边缘地址分桶。

### 2.2 必须直连后端域名

经 ezlinkai.com（Next.js 代理）转发时，后端看到的是前端服务器 IP，白名单会失效或误放行。访问密钥只支持直连 one-api 后端域名；文档中明确说明，且 Next.js 代理不转发 `ezk_` 前缀的密钥（返回 400），避免出现误用。

### 2.3 渠道写权限 = 流量劫持能力

能创建 / 修改渠道即可把用户请求路由到任意上游，读取全部提示词与响应。因此：
- 渠道写入单独设 scope；**不开放删除**（已确认）；
- 通过访问密钥的每次写操作写入行为审计（带 `api_key_id`、密钥前缀与可信来源 IP）；不推送飞书（已确认）；
- 新建渠道的 `base_url` 继续走现有 `validateChannelBaseURL`（SSRF 校验）。

## 3. 方案设计

### 3.1 数据表 `api_access_keys`（新表，AutoMigrate 创建，无需改旧表）

| 字段 | 说明 |
|---|---|
| `id` | 主键 |
| `user_id` | 所属用户（签发时必须是管理员） |
| `name` | 备注名 |
| `key_hash` | `sha256(明文)`，唯一索引；明文只在创建时返回一次 |
| `key_prefix` | 明文前 12 位，用于列表展示与日志定位 |
| `scopes` | 逗号分隔：`channel:read`、`channel:write`、`usage:read` |
| `ip_allowlist` | 逗号分隔 IP / CIDR，**必填且非空**，最多 20 条；拒绝未指定地址与过宽网段（IPv4 短于 /16、IPv6 短于 /48） |
| `expires_at` | 到期时间，默认 90 天，最长 365 天；不提供永不过期选项 |
| `last_used_at` / `last_used_ip` | 最近使用（按分钟节流写库） |
| `revoked_at` | 吊销时间 |
| `created_at` | 创建时间 |

明文格式：`ezk_` + 32 字节随机数 hex（共 68 字符），前缀便于鉴权分流与泄露扫描。

### 3.2 鉴权（`middleware/auth.go` + 新文件 `middleware/api_key.go`）

`Authorization: Bearer ezk_...` 走访问密钥分支，其他请求维持现有会话逻辑不变：

1. 按哈希查表，校验未吊销、未过期；
2. 实时校验所属用户状态启用、角色 ≥ 管理员、未在黑名单（降级或禁用立即失效）；
3. 校验可信 IP 命中 `ip_allowlist`；
4. 按 `方法 + c.FullPath()` 查**路由白名单表**，要求密钥包含对应 scope；**不在表内的路由一律 403**（默认拒绝）；
5. 设置 `id/role/username` 与 `api_key_id`，不设置 `session_id`。

`RequireStepUp`：若是访问密钥请求，且第 4 步已通过 scope 校验，则放行；会话请求保持原逻辑。

失败统一返回 401/403，不区分“密钥不存在”与“IP 不符”，避免探测；同时在服务端日志记录原因与密钥前缀。

### 3.3 路由白名单（初版）

| scope | 允许接口 |
|---|---|
| `channel:read` | `GET /api/channel/`、`/api/channel/search`、`/api/channel/:id`、`/api/channel/types`、`/api/channel/models` |
| `channel:write` | `POST /api/channel/`（创建）、`PUT /api/channel/`（修改）、`POST /api/channel/disabled`（手动禁用）、`POST /api/channel/test/:id`、`POST /api/channel/fetch_models`、`GET /api/channel/fetch_models/:id` |
| `usage:read` | `GET /api/log/`、`/api/log/search`、`/api/log/stat`、`/api/dashboard/`、`/api/dashboard/graph` |

不开放：删除（`DELETE /api/channel/:id`、`/batchdelete`）、批量启用（`DELETE /api/channel/disabled`）、用户 / 选项 / 凭据管理。`router/api_key_routes_test.go` 校验白名单条目与真实路由一致。

每个渠道的用量（全站）：累计值见 `GET /api/channel/:id`、`/api/channel/search` 返回的 `used_quota`；时间段内用量用 `GET /api/log/stat?channel=<id>&start_timestamp=&end_timestamp=`。

### 3.4 管理接口（`controller/api_key.go`，挂在 `/api/user/api_keys`）

- `POST` 创建：仅接受浏览器会话 / 管理令牌，并要求 `AdminAuth + RequireStepUp`。访问密钥**不能**创建或修改访问密钥。
- `GET` 列表：不返回哈希或明文。
- `DELETE /:id` 吊销：只能吊销自己的密钥；root 可吊销任意用户的密钥。
- 每个用户最多 10 个有效密钥。

### 3.5 联动吊销

用户被禁用或删除时吊销全部访问密钥（复用 `RevokeUserSessions` 调用点）。改密**不**自动吊销，避免误伤脚本；但会在审计和通知里提示。

### 3.6 前端（ezlinkai-web）

个人设置新增「API 访问密钥」卡片：创建（名称、scope 勾选、IP 白名单、有效期）、一次性展示明文、列表与吊销。Next.js 代理遇到 `ezk_` Bearer 返回 400。

## 4. 影响范围

- 新增表 `api_access_keys`，不修改现有表结构，不需要数据迁移。
- 新增 `TRUSTED_PROXIES` 配置，仅影响访问密钥的 IP 判定，不改变全局 `c.ClientIP()`。
- 现有会话、管理令牌、relay 令牌鉴权逻辑不变。

涉及文件（预计）：`main.go`、`common/config/config.go`、`model/api_access_key.go`、`model/main.go`、`middleware/auth.go`、`middleware/api_key.go`、`middleware/stepup.go`、`controller/api_key.go`、`router/api-router.go`、`model/user.go`（联动吊销）、测试文件；前端 `sections/profile/*`、`app/api/user/api_keys/*`、`app/lib/api-handler.ts`。

## 5. 验证方式

单元 / 集成测试：
- 正确密钥 + 白名单 IP 能创建渠道并拉取用量；
- 白名单外 IP、伪造 `X-Forwarded-For`（来自不可信对端）、过期、吊销、用户降级或禁用、scope 不足、路由不在白名单内，均被拒绝；
- 访问密钥不能调用 `/api/user/api_keys`、`/api/user/token`、`/api/option`、`/api/user/*` 管理接口，以及 `/v1/*`；
- 创建要求 step-up；明文只返回一次；数据库中只存哈希；
- 写操作产生带 `api_key_id` 的审计记录。

提交前执行：`go build ./... && go vet ./...`、`go test ./middleware ./controller ./model`。

上线验证：先在 test2 环境确认真实 IP 解析正确，再部署到生产。

## 6. 已确认（2026-12-22）

1. 入口：Global Accelerator `ezlink` → ALB → EC2（见 2.1）。
2. 用量：每个渠道的用量，全站范围。
3. 渠道：只开放创建、修改与手动禁用，不能删除。
4. 写操作不推送飞书通知。
