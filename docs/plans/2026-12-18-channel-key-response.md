# 渠道密钥返回收敛

## 背景与目标

本仓库表名为 `channels`，后端位于 `controller/`、`model/`。按本次需求收敛渠道 `key` 的 HTTP 返回，不改数据库存储方式或上游鉴权行为。

渠道路由统一经过 `AdminAuth`，但管理员查询也不应收到已保存的渠道密钥。

| 接口 | 用途 | 修改前的泄露路径 | 处理方式 |
| --- | --- | --- | --- |
| `GET /api/channel/` | 分页渠道列表 | `data.list[].key` 包含完整密钥 | 查询排除 key，JSON 不输出 key |
| `GET /api/channel/search` | 按关键词、状态、类型搜索 | `data.list[].key` 包含完整密钥 | 查询排除 key，JSON 不输出 key |
| `GET /api/channel/:id` | 读取渠道配置用于编辑 | `data.key` 包含完整密钥 | 查询排除 key，JSON 不输出 key |
| `PUT /api/channel/` | 更新配置并返回更新后的渠道 | `data.key` 包含完整密钥，即使请求未提供 key | JSON 不输出 key |
| `GET /api/channel/:id/keys/details` | 按状态分页查看各密钥统计、禁用原因 | `data.keys[].key` 为掩码；长度不超过 8 时为原文 | 删除 key 字段，保留索引和管理元数据 |
| `GET /api/channel/:id/keys/health` | 查看多密钥健康状态和可用比例 | `data.keys_health[].key` 为掩码；长度不超过 8 时为原文 | 删除 key 字段，保留索引和健康指标 |

新增、批量导入、启停、重试、修复状态、删除禁用密钥、复制、清空配额、统计接口没有直接返回完整 `Channel.Key`。复制接口仅返回新渠道 ID 和名称。模型列表、模型概览和模型广场返回组装后的模型信息。

## 方案设计

1. `model/channel.go`：保留请求 JSON 中的 key 绑定和 GORM 字段，通过 `MarshalJSON` 在输出时统一排除 key；列表与搜索查询增加 `Omit("key")`。
2. `controller/channel.go`：详情读取使用不含 key 的查询，删除密钥详情和健康状态的 key 输出；更新时省略或留空 key 保留已有值。
3. `web/default`、`web/berry` 的渠道编辑页：密钥输入初始化为空；编辑时留空不提交 key，并展示保留原密钥的提示。
4. 增加模型层和 HTTP handler 回归测试，验证 key 字段缺失、请求仍能写入密钥、普通编辑保留密钥，以及服务端仍能读取密钥用于上游鉴权。

## 影响范围

- 密钥不再回显；依赖上述返回字段的客户端需改为仅提交新密钥，通过 key 索引管理已有密钥。
- 保留转发、渠道测试、上游模型拉取、余额查询的内部密钥读取。
- 保留多密钥计数、状态维护、导入和复制的内部密钥读取，它们不向客户端输出密钥。
- 不涉及数据库 schema 或数据迁移；数据库中的 key 仍按原方式存储。
- 本次针对 `channels.key` 的直接返回；不扩展到配置中的其他凭据、上游错误文本或日志的全量脱敏。
- 仓库说明提及独立前端 `~/code/ezlinkai-web`；本次修改当前仓库内的两个编辑页，接口保护由后端统一生效。

## 验证方式

- 模型 JSON 序列化、管理查询与内部密钥读取回归。
- 六个相关 handler 响应不含 key 字段；新增、更新、复制和多密钥追加/覆盖保持正确。
- `go test ./model ./controller`、`go build ./...`、`go vet ./...`。
- 当前仓库前端按本地可用依赖验证修改文件。

## 验证结果

- 本次新增的模型与 handler 定向回归全部通过，覆盖短/长密钥、单/多密钥、六个响应入口、留空保留、替换、追加和复制。
- `go test ./model` 通过（包含在 `go test ./model ./controller` 中）。
- `go build ./...`、`go vet ./...`、`git diff --check` 通过。
- 两个编辑页通过 Babel JSX 语法解析。当前仓库两个前端均未安装 `node_modules`，未执行完整前端构建；语法检查复用本机已安装的 Babel parser。
- 控制器整包测试未全通过：`TestEvaluateUsageBasedChannelDisable_SingleChannelTriggered`、`TestEvaluateUsageBasedChannelDisable_MixedChannels` 和 `TestFluxVideoUpscaleLifecycle` 失败。用 `git show HEAD` 导出的修改前后端文件和 Go 只读 overlay、排除本次新增测试后复跑，三项失败及其断言均复现，未修改相关功能。

## 补充：三个已确认的 API key 回带入口

用户确认修复以下三处直接回带渠道密钥的问题，不扩大到上游响应体的脱敏。

1. `GET /api/audit/detail`：`common/audit/redact.go` 强制按大小写不敏感方式脱敏 `x-goog-api-key`，不受自定义脱敏列表遗漏影响；`query.go` 在读取历史审计记录时再次脱敏请求头，无法解析的头字段返回空对象。原始上游请求头保持不变。
2. `GET /api/channel/fetch_models/:id`：Vertex API key 模式对查询参数编码，并在返回错误前移除密钥的原文及 URL 编码形式。
3. `GET /api/channel/update_balance/:id`：OpenAISB 余额查询采用相同的参数编码和请求错误脱敏。两处复用局部错误包装，保留错误链以及操作、主机和失败原因。

涉及文件：`common/audit/redact.go`、`common/audit/query.go`、`controller/channel_upstream_fetch_providers.go`、`controller/channel-billing.go`、新增渠道错误脱敏辅助文件及对应测试。

验证覆盖新审计写入、历史记录查询、自定义脱敏列表遗漏、两处 handler 网络失败响应以及成功请求仍携带正确鉴权信息；使用合成密钥和本地模拟 HTTP，不请求真实上游或 AWS。执行审计整包与渠道定向回归，以及 `go build ./...`、`go vet ./...`。无需数据库迁移，历史审计存储不改写。

### 补充修复验证结果

- `go test ./common/audit -count=1` 通过，覆盖新审计写入及模拟 Athena 历史详情查询；大小写变化、自定义列表遗漏、无效历史请求头均不会回带 Gemini key。
- 本次渠道错误脱敏与此前渠道 key 返回的定向回归通过；覆盖两个 GET 入口和共用 Vertex 逻辑的 `POST /api/channel/fetch_models`，普通/特殊字符密钥的失败响应、成功鉴权、模型分页，以及数据库密钥保持不变。
- `go build ./...`、`go vet ./...` 通过。错误脱敏保留 `errors.Is/As` 的错误链及诊断信息。
- 本轮未重复执行已确认有既有失败的控制器整包测试，前述三项基线失败记录仍保留。
