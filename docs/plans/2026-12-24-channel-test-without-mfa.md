# 渠道模型测试免 MFA，编辑仍需 step-up

## 背景与目标

`RequireStepUpForWrite` 按 HTTP 方法区分只读与写操作：
- 所有 `GET /api/channel/*` 查看接口无需 step-up，key 已通过 `Channel.MarshalJSON` 与查询 `Omit("key")` 隐藏。
- 模型测试接口是 `POST`：`POST /api/channel/test/:id`、`POST /api/channel/model_channel_test`，被 `RequireStepUpForWrite` 拦下，必须 5 分钟内完成密码 + MFA。
- 同组里 `GET /api/channel/test` 批量测试本来就免 step-up，导致同类测试操作行为不一致。

目标：
1. 没有 MFA step-up 也能单渠道/模型级测试（`POST /test/:id`、`POST /model_channel_test`）。
2. 查看渠道继续保持不返回明文 key（现状不变）。
3. 编辑渠道（新增、修改、删除、启停、多 key 管理、复制、上游模型应用）继续要求 MFA step-up。

## 方案设计

1. `router/api-router.go`：`/channel` 拆成两组。
   - `channelReadRoute`（仅 `AdminAuth`）：全部 GET 路由 + `POST /test/:id` + `POST /model_channel_test`。
   - `channelRoute`（`AdminAuth` + `RequireStepUpForWrite`）：其余写路由不变。
   - `POST /fetch_models` 仍留在写组：它携带用户输入的 key，属于新建/编辑表单流程。
2. `controller/channel-test.go`：`testChannelWithObservation` 统一对测试错误做 `redactChannelKeyError` 脱敏，避免 Gemini/Vertex 等把 `?key=` 拼进 URL 的错误文本在免 MFA 后回传明文 key。`testChannel` 包装层同样受益。
3. 测试：
   - 路由级测试验证测试接口无 step-up 可用，写接口无 step-up 仍 403 `reauth_needed`。
   - 测试错误脱敏测试：含 key 的 URL 错误经 `testChannel` 返回时不带明文 key。

## 影响范围

- 仅路由中间件归属与测试错误文本，不改数据库结构与渠道存储。
- 已知副作用：模型测试会更新 `response_time`、动态优先级，且 `model_channel_test` 可触发模型级自动禁用/恢复；与既有 `GET /api/channel/test` 免 step-up 行为一致，由管理员登录会话 + AdminAuth 兜底。

## 验证方式

- `go build ./... && go vet ./...`
- `go test ./router ./middleware ./controller -run 'TestChannelTest|TestStepUp|Test.*Redact'`
- 前端无需改动：step-up 403 拦截器只处理返回 403 的请求，测试接口改为 200 后自然放行。
