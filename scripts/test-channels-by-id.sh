#!/usr/bin/env bash
#
# test-channels-by-id.sh — 按渠道 ID 文件批量测试指定模型，测通即启用并恢复动态优先级。
#
# 为什么需要它：动态优先级定时计算只认 10 分钟窗口内的样本，
# 「渠道启用 + 模型启用 + dp=0」的渠道不在任何定时任务的覆盖范围内
# （AutomaticallyTestChannels 只测 status=3 的渠道，recoverAutoDisabledModels 只测 auto_disabled 的行）。
# 本脚本复用现有管理接口补上这块，并支持断点续跑。
#
# 单个渠道的处理流程：
#   0. GET /api/channel/:id 读 status；手动禁用（status=2）的直接跳过，
#      不测试、不启用、不改优先级——手动禁用是运维决策，脚本不碰
#   1. POST /api/channel/model_channel_test 测 (channel, model)
#   2. 测通但渠道自动禁用（category=skipped）→ DELETE /api/channel/disabled 启用
#      （启用前二次确认仍是 status=3，避免误改手动禁用）
#   3. 启用后再测一次：启用前那次命中「渠道禁用只测不变更」分支，不评分；
#      启用后重测才会把本次样本写进评分窗口并落库动态优先级
#   4. 动态优先级 > 0 → 记入成功文件
#
# 断点续跑与限额：
#   - 每轮只从待处理文件取一批（默认 100 个）
#   - 达到 --limit 个恢复成功后立即停止；本批还没来得及测的 ID 留在文件里，下次接着跑
#   - 已处理过的 ID 从待处理文件移除；失败项写入 .failed.txt 供人工复核，不自动重试
#   - 恢复成功的 ID 追加到 <待处理文件>.success.txt
#
# 注意：动态优先级窗口是 DynamicPriorityWindowMinutes（默认 10 分钟）。
# 同一模型下若有其他渠道持续产生流量，刚测通的渠道在下一次定时计算时会因为没有窗口样本
# 又被写回 0。要长期保持就得周期跑（cron/launchd），或调大窗口配置。
#
# 依赖：bash 3.2+ / curl / jq

set -uo pipefail

# =============================== 配置区 ===============================
# 直接改下面的值，然后 `./test-channels-by-id.sh` 就能跑，不用传任何参数。
#
# 优先级：命令行参数 > 环境变量 ONEAPI_BASE_URL / ONEAPI_TOKEN > 这里的值。
# 也就是说这里的值只是默认值，命令行传了同名的就会覆盖。

# 待处理渠道 ID 文件：一行一个 ID，支持 # 开头的注释行。
# 默认取脚本同目录下的 gemini-channels.txt，按脚本自身位置定位，
# 所以在任何工作目录下执行都能找到同一个文件。
PENDING_FILE="$(cd "$(dirname "$0")" && pwd)/gemini-channels.txt"

# 测试用的模型名，必须和渠道 Models 字段里的写法完全一致
MODEL="gemini-3.1-flash-image"

# one-api 地址，例如 http://127.0.0.1:3000 或正式域名
BASE_URL="https://api.ezlinkai.com"

# 管理员 access token（账号角色需为 admin 或 root）。
# 建议留空，运行时用环境变量 ONEAPI_TOKEN 传：
#   ONEAPI_TOKEN=sk-xxx ./test-channels-by-id.sh
# 这样 token 不会跟着脚本被提交进 git。
TOKEN=""

# 恢复成功多少个渠道的动态优先级后停止本轮（0 表示不限制）
LIMIT=100

# 并发测试数
CONCURRENCY=5

# 每次从待处理文件读取多少个渠道
BATCH=2000

# 单个接口请求超时（秒）
TIMEOUT=120
# =====================================================================

DRY_RUN=0

# 环境变量覆盖上面的默认值，便于 cron / CI 注入 token 而不写进脚本
[[ -n "${ONEAPI_BASE_URL:-}" ]] && BASE_URL=$ONEAPI_BASE_URL
[[ -n "${ONEAPI_TOKEN:-}" ]] && TOKEN=$ONEAPI_TOKEN

die() { printf '错误：%s\n' "$*" >&2; exit 1; }
log() { printf '%s\n' "$*"; }

usage() {
  cat <<'EOF'
用法：
  1. 改脚本顶部的「配置区」，然后直接运行，不带任何参数：
       ./test-channels-by-id.sh

  2. 或者用命令行参数临时覆盖配置区的值：
       ./test-channels-by-id.sh -f <渠道ID文件> -m <模型名> [选项]

  优先级：命令行参数 > 环境变量 > 配置区。

参数（全部都在脚本顶部「配置区」有对应的默认值）：
  -f, --file <路径>        待处理渠道 ID 文件（配置区：PENDING_FILE）
  -m, --model <模型名>     测试用的模型名，必须精确匹配渠道 Models 里的写法（配置区：MODEL）
  -u, --base-url <URL>     one-api 地址，如 http://127.0.0.1:3000（配置区：BASE_URL）
  -t, --token <token>      管理员 access token（配置区：TOKEN）

可选（配置区同样可改）：
  -l, --limit <N>          恢复成功 N 个就停止，0 表示不限制（配置区：LIMIT，默认 10）
  -c, --concurrency <N>    并发测试数（配置区：CONCURRENCY，默认 3）
  -b, --batch <N>          每次从文件读取的渠道数（配置区：BATCH，默认 100）
  -n, --dry-run            只打印本批将测试哪些渠道，不调用接口、不改动文件
  -h, --help               显示本帮助

环境变量（优先于配置区，方便 cron 注入）：
  ONEAPI_BASE_URL          等价于 --base-url
  ONEAPI_TOKEN             等价于 --token

输出文件（都放在待处理文件旁边）：
  <文件>.success.txt       恢复成功的渠道 ID，一行一个，按时间顺序追加
  <文件>.failed.txt        处理失败的渠道 ID，供人工复核
  <文件>.log               每轮详细记录（状态、渠道 ID、接口返回的说明）
  <文件>.bak               首次运行前的原始文件备份，只备份一次

示例：
  # 改好配置区后直接跑
  ./test-channels-by-id.sh

  # 临时换目标文件和成功上限，token 用环境变量传
  ONEAPI_TOKEN=sk-xxx ./test-channels-by-id.sh \
      -f ~/gemini-channels.txt -m gemini-2.0-flash-exp -l 20

  # 先看本批会测哪些渠道
  ./test-channels-by-id.sh --dry-run

退出码：正常结束为 0（含「无待处理渠道」「达到上限提前停止」）；参数或环境错误为 1。
EOF
}

while (( $# )); do
  case $1 in
    -f|--file)        PENDING_FILE=$2; shift 2 ;;
    -m|--model)       MODEL=$2; shift 2 ;;
    -l|--limit)       LIMIT=$2; shift 2 ;;
    -c|--concurrency) CONCURRENCY=$2; shift 2 ;;
    -b|--batch)       BATCH=$2; shift 2 ;;
    -u|--base-url)    BASE_URL=$2; shift 2 ;;
    -t|--token)       TOKEN=$2; shift 2 ;;
    -n|--dry-run)     DRY_RUN=1; shift ;;
    -h|--help)        usage; exit 0 ;;
    *)                die "未知参数：$1（-h 查看用法）" ;;
  esac
done

BASE_URL=${BASE_URL%/}
[[ -n $BASE_URL ]] || die "缺少 one-api 地址：改脚本顶部配置区的 BASE_URL，或用 --base-url 指定"
[[ -n $TOKEN ]] || die "缺少管理员 token：改脚本顶部配置区的 TOKEN，或用环境变量 ONEAPI_TOKEN 传入"
[[ -n $PENDING_FILE ]] || die "缺少待处理文件：改脚本顶部配置区的 PENDING_FILE，或用 --file 指定"
[[ -n $MODEL ]] || die "缺少模型名：改脚本顶部配置区的 MODEL，或用 --model 指定"
[[ -f $PENDING_FILE ]] || die "文件不存在：$PENDING_FILE"
[[ $LIMIT =~ ^[0-9]+$ ]] || die "LIMIT / --limit 必须是非负整数"
[[ $CONCURRENCY =~ ^[0-9]+$ ]] || die "CONCURRENCY / --concurrency 必须是非负整数"
[[ $BATCH =~ ^[0-9]+$ ]] || die "BATCH / --batch 必须是非负整数"
(( CONCURRENCY >= 1 )) || die "CONCURRENCY / --concurrency 至少为 1"
(( BATCH >= 1 )) || die "BATCH / --batch 至少为 1"
command -v curl >/dev/null 2>&1 || die "缺少 curl"
command -v jq >/dev/null 2>&1 || die "缺少 jq"

SUCCESS_FILE="${PENDING_FILE}.success.txt"
FAILED_FILE="${PENDING_FILE}.failed.txt"
LOG_FILE="${PENDING_FILE}.log"
WORK=$(mktemp -d "${TMPDIR:-/tmp}/test-channels.XXXXXX") || die "创建临时目录失败"
trap 'rm -rf "$WORK"' EXIT

# 调用管理接口。access_token 头部带不带 Bearer 都可以（服务端会剥掉前缀）。
http() {
  local method=$1 path=$2 data=${3-}
  if [[ -n $data ]]; then
    curl -sS --max-time "$TIMEOUT" -X "$method" \
      -H "Authorization: $TOKEN" -H 'Content-Type: application/json' \
      -d "$data" "${BASE_URL}${path}"
  else
    curl -sS --max-time "$TIMEOUT" -X "$method" \
      -H "Authorization: $TOKEN" "${BASE_URL}${path}"
  fi
}

# probe <channel_id>
# 输出一行 "<状态>|<说明>"：
#   SUCCESS 动态优先级已恢复（dp > 0）
#   ENABLE  测通但渠道处于禁用态，需要先启用再重测
#   FAIL    测试失败 / 接口报错 / 测通但没落分
#   SKIP    渠道类型或模型不支持对话测试
probe() {
  local cid=$1 body resp ok category passed dpu dp msg

  body=$(jq -nc --argjson id "$cid" --arg m "$MODEL" '{channel_id:$id, model:$m}') \
    || { printf 'FAIL|构造请求体失败'; return; }

  if ! resp=$(http POST /api/channel/model_channel_test "$body"); then
    printf 'FAIL|请求失败（网络或超时）'
    return
  fi

  # 该接口不变式是恒返回 HTTP 200，成败只能看 body.success
  ok=$(jq -r 'if .success == true then 1 else 0 end' <<<"$resp" 2>/dev/null)
  if [[ $ok != 1 ]]; then
    msg=$(jq -r '.message // "接口返回非 JSON"' <<<"$resp" 2>/dev/null | tr '\n\r' '  ')
    printf 'FAIL|%s' "$msg"
    return
  fi

  category=$(jq -r '.data.category // ""' <<<"$resp" 2>/dev/null)
  passed=$(jq -r 'if .data.test_passed == true then 1 else 0 end' <<<"$resp" 2>/dev/null)
  dpu=$(jq -r 'if .data.dynamic_priority_updated == true then 1 else 0 end' <<<"$resp" 2>/dev/null)
  dp=$(jq -r '.data.dynamic_priority // 0' <<<"$resp" 2>/dev/null)
  msg=$(jq -r '.data.message // ""' <<<"$resp" 2>/dev/null | tr '\n\r' '  ')

  if [[ $category == unsupported ]]; then
    printf 'SKIP|%s' "$msg"
    return
  fi

  if [[ $passed != 1 ]]; then
    printf 'FAIL|%s' "$msg"
    return
  fi

  # dp 是 int64，但用 awk 做数值比较，避免 jq 输出格式差异
  if [[ $dpu == 1 ]] && awk -v v="$dp" 'BEGIN { exit !(v + 0 > 0) }'; then
    printf 'SUCCESS|dp=%s %s' "$dp" "$msg"
    return
  fi

  if [[ $category == skipped ]]; then
    printf 'ENABLE|%s' "$msg"
    return
  fi

  # 测通了却没落分：通常是动态优先级计算未开启，或窗口内没读到本次样本
  printf 'FAIL|测试通过但未恢复优先级：%s' "$msg"
}

# channel_status <channel_id> — 读取渠道当前 status（1 启用 / 2 手动禁用 / 3 自动禁用）。
# 读取失败输出空串，调用方按「状态未知」处理：照常测试，但不做启用动作。
channel_status() {
  local cid=$1 resp
  resp=$(http GET "/api/channel/$cid") || return 1
  [[ -n $resp ]] || return 1
  jq -r 'if .success == true then (.data.status // "") else "" end' <<<"$resp" 2>/dev/null || true
}

# enable_channel <channel_id>，成功返回 0。
# 注意：该接口会把 status 从 2（手动禁用）和 3（自动禁用）都改成 1，
# 所以调用前必须先确认是 status=3；手动禁用的渠道由调用方拦掉。
enable_channel() {
  local cid=$1 resp
  resp=$(http DELETE /api/channel/disabled "{\"ids\":[$cid]}") || return 1
  [[ $(jq -r 'if .success == true then 1 else 0 end' <<<"$resp" 2>/dev/null) == 1 ]] || return 1
  return 0
}

# handle_channel <channel_id>，输出一行 "<状态>|<渠道ID>|<说明>"
handle_channel() {
  local cid=$1 result status detail ch_status

  # 手动禁用（status=2）的渠道一律不碰：不测试（省上游费用）、不启用、不改优先级。
  # 手动禁用是运维的明确决策，脚本不应覆盖。
  ch_status=$(channel_status "$cid")
  if [[ $ch_status == 2 ]]; then
    printf 'MANUAL|%s|手动禁用，跳过（不改状态、不测试）' "$cid"
    return
  fi

  result=$(probe "$cid")
  status=${result%%|*}
  detail=${result#*|}

  if [[ $status == ENABLE ]]; then
    # 二次确认：测试与启用之间状态可能变化，只有仍为自动禁用（3）才启用
    ch_status=$(channel_status "$cid")
    if [[ $ch_status == 2 ]]; then
      printf 'MANUAL|%s|手动禁用，跳过（不改状态、不测试）' "$cid"
      return
    fi
    if ! enable_channel "$cid"; then
      printf 'FAIL|%s|测通但启用失败' "$cid"
      return
    fi
    # 启用后重测：启用前那次没评分，只有这次的结果会计入动态优先级
    result=$(probe "$cid")
    status=${result%%|*}
    detail=${result#*|}
    detail="启用后：$detail"
    if [[ $status == SKIP ]]; then
      status=FAIL
      detail="启用后仍不支持测试：$detail"
    fi
  fi

  printf '%s|%s|%s' "$status" "$cid" "$detail"
}

# 读取待处理 ID：跳过注释与空行、行内注释截断、去重、取前 BATCH 个
ids_raw=$(grep -vE '^[[:space:]]*(#|$)' "$PENDING_FILE" 2>/dev/null \
  | sed 's/#.*//' \
  | tr -d ' \t\r' \
  | grep -E '^[0-9]+$' \
  | awk '!seen[$0]++' \
  | head -n "$BATCH")

if [[ -z $ids_raw ]]; then
  log "待处理文件里没有可用渠道 ID：$PENDING_FILE"
  exit 0
fi

# bash 3.2 没有 mapfile，逐行转数组
ids=()
while IFS= read -r line; do
  [[ -n $line ]] && ids+=("$line")
done <<< "$ids_raw"

if (( DRY_RUN )); then
  log "dry-run：模型 ${MODEL}，本批将测试 ${#ids[@]} 个渠道（达到 $LIMIT 个恢复成功后停止；不调用接口、不改动文件）"
  for cid in "${ids[@]}"; do
    log "  #$cid"
  done
  exit 0
fi

log "开始：模型 ${MODEL}，本批 ${#ids[@]} 个渠道，并发 ${CONCURRENCY}，成功上限 ${LIMIT:-0}（0 表示不限）"

: > "$WORK/results"
total=${#ids[@]}
idx=0
successes=0

while (( idx < total )); do
  if (( LIMIT > 0 && successes >= LIMIT )); then
    log "已恢复 $successes 个渠道的动态优先级，达到上限 ${LIMIT}，停止本轮"
    break
  fi

  # 取一轮并发任务
  round=()
  while (( idx < total && ${#round[@]} < CONCURRENCY )); do
    round+=("${ids[$idx]}")
    idx=$((idx + 1))
  done

  pids=()
  for cid in "${round[@]}"; do
    handle_channel "$cid" > "$WORK/out.$cid" 2> "$WORK/err.$cid" &
    pids+=("$!")
  done
  for p in "${pids[@]}"; do
    wait "$p" 2>/dev/null || true
  done

  for cid in "${round[@]}"; do
    if [[ -s $WORK/out.$cid ]]; then
      cat "$WORK/out.$cid" >> "$WORK/results"
      printf '\n' >> "$WORK/results"
    else
      printf 'FAIL|%s|无输出（可能被信号中断）\n' "$cid" >> "$WORK/results"
    fi
    if [[ -s $WORK/err.$cid ]]; then
      sed "s/^/  #$cid /" "$WORK/err.$cid" >> "$WORK/stderr.log"
    fi
    rm -f "$WORK/out.$cid" "$WORK/err.$cid"
  done

  successes=$(grep -c '^SUCCESS|' "$WORK/results" 2>/dev/null || true)
done

n_success=$(grep -c '^SUCCESS|' "$WORK/results" 2>/dev/null || true)
n_fail=$(grep -c '^FAIL|' "$WORK/results" 2>/dev/null || true)
n_skip=$(grep -c '^SKIP|' "$WORK/results" 2>/dev/null || true)
n_manual=$(grep -c '^MANUAL|' "$WORK/results" 2>/dev/null || true)

# 已处理的 ID：从结果行第二列取
awk -F'|' 'NF >= 2 { print $2 }' "$WORK/results" | sort -u > "$WORK/processed.txt"

# 从待处理文件移除已处理的 ID。按「去注释、去空白后的 ID」匹配，保留注释和空行原样。
# 没来得及测的 ID（达到上限提前停止）不会被移除，下次运行接着从它们开始。
if [[ -s $WORK/processed.txt ]]; then
  [[ -f "${PENDING_FILE}.bak" ]] || cp "$PENDING_FILE" "${PENDING_FILE}.bak"
  awk -v delf="$WORK/processed.txt" '
    BEGIN { while ((getline l < delf) > 0) del[l] = 1 }
    {
      id = $0
      sub(/#.*/, "", id)
      gsub(/[ \t\r]/, "", id)
      if (id != "" && (id in del)) next
      print
    }
  ' "$PENDING_FILE" > "$WORK/pending.new" && mv "$WORK/pending.new" "$PENDING_FILE"
fi

# 恢复成功的 ID 追加到成功文件（已存在的不重复写，保留时间顺序）
awk -F'|' '$1 == "SUCCESS" { print $2 }' "$WORK/results" > "$WORK/success.txt"
if [[ -s $WORK/success.txt ]]; then
  touch "$SUCCESS_FILE"
  while IFS= read -r cid; do
    grep -qxF "$cid" "$SUCCESS_FILE" || printf '%s\n' "$cid" >> "$SUCCESS_FILE"
  done < "$WORK/success.txt"
fi

# 失败项写失败文件，供人工复核；脚本不会自动重试
awk -F'|' '$1 == "FAIL" { print $2 }' "$WORK/results" > "$WORK/failed.txt"
if [[ -s $WORK/failed.txt ]]; then
  touch "$FAILED_FILE"
  while IFS= read -r cid; do
    grep -qxF "$cid" "$FAILED_FILE" || printf '%s\n' "$cid" >> "$FAILED_FILE"
  done < "$WORK/failed.txt"
fi

remaining=$(grep -vE '^[[:space:]]*(#|$)' "$PENDING_FILE" 2>/dev/null \
  | sed 's/#.*//' | tr -d ' \t\r' | grep -cE '^[0-9]+$' || true)

# 详细记录追加到日志
processed_count=$(wc -l < "$WORK/processed.txt" | tr -d ' ')
{
  printf '=== %s model=%s processed=%s success=%s failed=%s skipped=%s manual=%s remaining=%s ===\n' \
    "$(date '+%Y-%m-%d %H:%M:%S')" "$MODEL" "$processed_count" \
    "$n_success" "$n_fail" "$n_skip" "$n_manual" "$remaining"
  awk -F'|' '{ printf "  %-8s #%-8s %s\n", $1, $2, $3 }' "$WORK/results"
} >> "$LOG_FILE"

log "本轮完成：成功 ${n_success}，失败 ${n_fail}，跳过 ${n_skip}，手动禁用跳过 ${n_manual}"
log "成功渠道记录：$SUCCESS_FILE"
log "失败渠道记录：$FAILED_FILE"
log "详细日志：$LOG_FILE"
log "待处理文件剩余：$remaining 个（${PENDING_FILE}）"
