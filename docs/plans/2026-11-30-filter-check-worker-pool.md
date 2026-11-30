# 计划：filter 巡检串行循环改为 worker 池

## Context（背景与目标）
`/test-channels` 触发的 `scope=filter` 巡检在 `testChannels`（`controller/channel-test.go:610`）里用**单个 goroutine 串行** for 循环逐个测渠道（`:641-710`），每个之间还 `time.Sleep(config.RequestInterval)`。
实测：EZLINKAI 上 36,412 个 auto_disabled gemini 渠道，几分钟只处理十几个，预计耗时 30h+。
目标：filter 巡检改为可配置并发的 worker 池，吞吐提升约 N 倍；其他 scope（all/disabled/auto_disabled）行为保持不变。

## 方案设计

### 1. 新增配置 `common/config/config.go`
紧挨 `RecoverConcurrency`（`:265`）新增，沿用 `env.Int` 惯例：
```go
var FilterCheckConcurrency = env.Int("FILTER_CHECK_CONCURRENCY", 8)
```
默认 8（比恢复探针的 16 保守：filter 可能一次几万个，且图像模型更重；运维可按需调大）。

### 2. 改造 `controller/channel-test.go` 的 `testChannels`
- 把循环体（`:643-709`，含 AutoEnabled 跳过、testChannel、filter 分派禁/救、非 filter 分支的超时/关键词禁用、`UpdateResponseTime`、`RequestInterval` sleep）**原样抽成闭包** `processOne(channel *model.Channel)`，逻辑零改动。
- 新增小 helper（同文件）：
  ```go
  func runChannelWorkers(channels []*model.Channel, concurrency int, fn func(*model.Channel))
  ```
  完全照抄 `recoverAutoDisabledModels`（`:921-1006`）范式：`concurrency<1→1`、无缓冲 `jobs` channel、`sync.WaitGroup` 启 N 个 worker `for ch := range jobs { fn(ch) }`、生产者喂完 `close(jobs)` → `wg.Wait()`。
- 并发度：`scope=="filter"` 用 `config.FilterCheckConcurrency`，其他 scope 传 `1`（保持原串行语义与全局节流）。
- `go func()` 内：`runChannelWorkers(...)` 返回后再执行原 `:711-719` 的 `*running=false` 与通知——保证单飞闸在**所有 worker 结束后**才释放。
- filter 分支增加 atomic 计数（processed / disabled / enabled / skipped），结束打一条汇总日志，对齐 `model recovery round done:` 风格：
  `filter check round done: candidates=%d processed=%d disabled=%d enabled=%d skipped=%d concurrency=%d`
  （顺带解决"异步跑完看不到汇总"的痛点，日志 grep `filter check round done` 即可）。
- `RequestInterval` sleep 留在 worker 内（与恢复探针一致，变成"每 worker 间隔"）。
- 无需新 import（`sync`、`sync/atomic` 已有）。

### 3. 并发安全（调研已确认，无需加锁）
- `testChannel` 对 channel 只读，每次新建 gin ctx / adaptor。
- `DisableChannelSafelyWithStatusCode`、`UpdateChannelStatusById`（per-channel 锁 + 事务）、`UpdateResponseTime`（按主键更新单行）均为独立 DB 操作。
- jobs channel 每个 `*Channel` 只分发给一个 worker，无指针共享。

### 4. 文档
- `docs/plans/2026-11-30-filter-check-worker-pool.md`（本计划落盘，项目规范要求）
- `docs/CHANGELOG.md` 追加条目
- skill 文档 `.claude/skills/test-channels/SKILL.md` 补一句 `FILTER_CHECK_CONCURRENCY` 与汇总日志 grep 方式

## 影响范围
- 仅改 filter 路径吞吐；all/disabled/auto_disabled 并发=1，行为不变。无 DB schema 变更。
- **上游压力**：8 个并发同时打上游。每个渠道 key 不同，单 key 限流不受影响；但若多个渠道共用同一代理/出口 IP，可能触发 IP 级限流——可用 `FILTER_CHECK_CONCURRENCY` 回调。
- **DB 压力**：每渠道 1~2 次单行写，8 并发远低于连接池上限。
- **部署副作用**：上线需重启容器，**当前正在跑的 36k 全量巡检会中断**（已恢复的不受影响），重启后需重新触发 `/test-channels --type 24 --status 3`。
- 分支：当前在 `main`，新建分支 `filter-check-worker-pool` 开发。

## 验证方式
1. 单测 `controller/channel_filter_workers_test.go`：对 `runChannelWorkers` 传 100 个假 channel + 计数/sleep 的 fn，断言 ①全部处理且各一次 ②峰值并发 ≤ N ③concurrency=0 退化为 1 ④空切片立即返回。
2. `go build ./... && go vet ./...`，`go test ./controller/ -run 'Filter|ChannelWorkers' -race`。
3. 部署后：`FILTER_CHECK_CONCURRENCY=8` 触发 `/test-channels --type 24 --status 3`，间隔几分钟两次 dry-run 对比候选数下降速率（应约为原来 8 倍）；日志 grep `filter check round done` 看汇总。
