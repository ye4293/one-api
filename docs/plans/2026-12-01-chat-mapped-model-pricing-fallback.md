# /v1/chat/completions 重定向模型未配价格时回退原始模型计费

## 1. 背景与目标

`dd44390b`（2026-06-08）把 `/v1/chat/completions` 的计费模型名从 `OriginModelName` 改为 `BillingModelName()`（重定向后的实际模型）。当渠道把 `claude-opus-5-5` 重定向到 `global.anthropic.claude-opus-5-5` 这类上游 ID，而该 ID 未配置价格时：

- `GetModelRatio` 兜底返回 30（$60 / 1M tokens）；
- `GetCompletionRatio` 因不以 `claude-` 开头返回 1；
- 全程无告警，用户被按错误价格扣费。

`/v1/messages`、`/v1/responses` 始终按原始模型计费，不受影响。

目标：重定向后的模型**既无固定价格也无模型倍率**时，回退按用户请求的原始模型计费，并输出告警；重定向到另一个已配置价格的模型时，仍按实际模型计费（保留 `dd44390b` 本意）。

## 2. 方案设计

| 文件 | 改动 |
|---|---|
| `common/model-ratio.go` | 新增 `HasModelPricing(name)`：`ModelPrice`、`ModelRatio`、`DefaultModelPrice` 任一命中即视为已配置；`-internet` 后缀与 `GetModelRatio` 同口径归一 |
| `relay/util/relay_meta.go` | `RelayMeta` 新增 `PricingModelName` 字段与 `PricingModel()` 方法，未设置时回落 `BillingModelName()` |
| `relay/controller/helper.go` | 新增 `resolvePricingModelName`：实际模型未配价格、原始模型已配价格时返回原始模型并打告警（渠道、原始/实际模型、request ID）；两者均未配置时仅告警。`preConsumeQuota` / `postConsumeQuota` 查价改用 `meta.PricingModel()`；回退时 `billingDetails` 记 `pricing_model_name` |
| `relay/controller/text.go` | 在取模型倍率前调用 `resolvePricingModelName` 写入 `meta.PricingModelName` |

不改：日志 `model_name`、审计、`selectOpenAIPrices` 中按实际模型判断自动档位适用范围的逻辑。

## 3. 影响范围

- 仅影响 `/v1/chat/completions`（`RelayTextHelper`）且存在模型重定向、实际模型未配置价格的请求。
- 无重定向、或实际模型已配置价格的请求行为不变。
- 无数据库 schema 变更，无数据迁移。历史多扣费用需另行按日志核算。

## 4. 验证方式

- 单测覆盖 `resolvePricingModelName`：无重定向、实际已配（倍率 / 固定价格）、实际未配原始已配、两者均未配。
- 单测覆盖 `postConsumeQuota`：回退场景按原始模型倍率结算，且 `billingDetails.pricing_model_name` 为原始模型。
- `go build ./... && go vet ./...`、`go test ./relay/... ./common/...`。
