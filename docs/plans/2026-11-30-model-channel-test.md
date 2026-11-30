# 模型详情页：单个/批量测试渠道可用性并更新动态优先级

## 1. 背景与目标

模型详情页 `/dashboard/model/:model`（前端 `ezlinkai-web/sections/model/model-channels-table.tsx`）列出某模型挂载的全部渠道，可以看动态优先级，但没有测试入口。运维要确认渠道的 key 是否可用，只能去渠道列表逐个测，测完也不会联动模型级禁用。

目标：
- 在模型详情页支持单个和批量（当前页勾选）测试「渠道 × 当前模型」。
- 测试通过：按成功率、延迟、单价给出动态优先级。若该行处于「模型自动禁用」，则自动恢复。
- 确认不可用（命中自动禁用规则）：模型级禁用，并清空动态优先级，让它退出分发。

## 2. 方案设计

### 2.1 后端（one-api）

新增 `POST /api/channel/model_channel_test`（AdminAuth），请求 `{channel_id, model}`。

不复用 `POST /api/channel/test/:id`：渠道列表页也在调它，给它加「失败即禁用」会改变那边的行为。

实现位于 `controller/model_channel_probe.go`。文件名刻意不用 `*_test.go`，以免被当成测试文件。

1. 校验：渠道存在，且 abilities 中有 `(channel_id, model)` 行。
2. 渠道类型不支持对话测试（`isUnsupportedTestChannel`）：返回 `unsupported`，不动任何数据。
3. 调用 `testChannelWithObservation(channel, model, false, &obs)`，更新渠道响应时间。
4. 分支处理由纯函数 `decideModelChannelTestAction` 决定（可单测）：

| 条件 | 动作 | category |
|---|---|---|
| 渠道 status≠启用（手动或渠道级自动禁用） | 只测试，不改状态、不评分 | `skipped` |
| 测试通过 | 若有 auto_disabled 行，先调 `EnableModelOnChannel` 恢复；再调 `updateTestDynamicPriority` 评分 | `passed` |
| 失败 + `MatchesDisableRule` + 单 key + 渠道允许自动禁用 | 调 `monitor.DisableModelOnChannelWithStatusCode` 做模型级禁用（含整渠道级联判定），再调 `model.ClearModelDynamicPriority` 把 dp 清为 0 | `disabled` |
| 失败 + 命中规则 + 多 key 渠道 | 不做模型级禁用（一次只测一个 key），记失败样本并评分 | `failed` |
| 失败 + 命中规则 + 渠道关闭了自动禁用 | 尊重渠道设置，记失败样本并评分 | `failed` |
| 失败 + 未命中规则（超时、429、5xx、404 等） | 不禁用；该行已是模型自动禁用的保持原状、不评分；否则记失败样本并评分 | `failed` |

渠道级禁用不参与恢复：`EnableModelOnChannel` 会把 status=3 的渠道提升为启用，但该渠道其他模型的 ability 仍是 `enabled=false`，这会违反 `CheckDataConsistency` 维护的不变式。渠道级恢复交给渠道页和恢复探针。

禁用规则用 `util.MatchesDisableRule(openaiErr, -1)`，与精准巡检（scope=filter）口径一致，不受全局自动禁用开关门控，避免把临时抖动误判为 key 失效。

dp=0 在 `selectByDynamicPriority` 中表示「未评分」，新渠道会进探索池。所以只在模型已经禁用（不参与分发）时才清零，不对仍在分发的行清零。

返回值：`{success, message, data: {channel_id, model, category, test_passed, message, time, key_index, recovered, dynamic_priority, dynamic_priority_updated}}`。

### 2.2 前端（ezlinkai-web）

修改 `sections/model/model-channels-table.tsx`（类型放在 `sections/model/types.ts`）：
- 复选框改为所有行可选。「批量启用」仍只作用于勾选行中的 auto_disabled 行。
- 新增「操作」列，含单行「测试」按钮。
- 工具栏新增「测试所选（N）」，前端并发上限为 3。
- 新增「测试结果」列，显示测试中、通过（耗时）、已禁用、失败、跳过，悬停可看完整信息。结果只保存在页面状态里。
- 批量测完后刷新一次列表，并弹出汇总提示。

## 3. 影响范围

- 只新增接口，不改现有测试接口、定时评分、选渠道热路径。
- 无数据库 schema 变更，无数据迁移。
- 新增 `model.ClearModelDynamicPriority`：只更新指定 `(channel_id, model)` 的 `dynamic_priority`。
- 批量测试会真实请求上游并产生少量消耗。并发上限 3，降低触发 429 的概率。

## 4. 验证方式

- 后端单测 `controller/model_channel_probe_handler_test.go`：覆盖通过并评分、通过并恢复、命中规则后禁用并清零、未命中规则不禁用、多 key 不禁用、渠道禁用时跳过、渠道关闭自动禁用时不禁用。
- `go build ./... && go vet ./...`，`go test ./controller/ ./model/`。
- 前端：`pnpm exec tsc --noEmit`、lint；在 `/dashboard/model/gemini-3.8-flash` 上手动测正常渠道和 key 失效渠道。
