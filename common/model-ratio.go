package common

import (
	"encoding/json"
	"maps"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/songquanpeng/one-api/common/logger"
)

// pricingMu 统一保护价格和分组配置。业务代码必须通过访问函数读取或修改，
// 遍历使用副本；不能仅在配置同步侧加锁而让请求继续直接访问全局 map。
var pricingMu sync.RWMutex

func lookupPricingValue(values *map[string]float64, name string) (float64, bool) {
	pricingMu.RLock()
	defer pricingMu.RUnlock()
	value, ok := (*values)[name]
	return value, ok
}

func marshalPricingMap(values *map[string]float64) ([]byte, error) {
	pricingMu.RLock()
	defer pricingMu.RUnlock()
	return json.Marshal(*values)
}

func replacePricingMap(values *map[string]float64, jsonStr string) error {
	// 解析成功后才发布完整配置，避免请求读到空表，或解析失败破坏旧配置。
	var next map[string]float64
	if err := json.Unmarshal([]byte(jsonStr), &next); err != nil {
		return err
	}
	pricingMu.Lock()
	*values = next
	pricingMu.Unlock()
	return nil
}

func setPricingValue(values *map[string]float64, name string, value float64) {
	pricingMu.Lock()
	defer pricingMu.Unlock()
	if *values == nil {
		*values = make(map[string]float64)
	}
	(*values)[name] = value
}

func snapshotPricingMap(values *map[string]float64) map[string]float64 {
	pricingMu.RLock()
	defer pricingMu.RUnlock()
	return maps.Clone(*values)
}

const (
	USD2RMB = 7
	USD     = 500 // $0.002 = 1 -> $1 = 500
	RMB     = USD / USD2RMB
)

// ModelRatio
// https://platform.openai.com/docs/models/model-endpoint-compatibility
// https://cloud.baidu.com/doc/WENXINWORKSHOP/s/Blfmc9dlf
// https://openai.com/pricing
// 1 === $0.002 / 1K tokens
// 1 === ￥0.014 / 1k tokens
var ModelRatio = map[string]float64{
	// https://openai.com/pricing
	"gpt-4":                   15,
	"gpt-4-0314":              15,
	"gpt-4-0613":              15,
	"gpt-4-32k":               30,
	"gpt-4-32k-0314":          30,
	"gpt-4-32k-0613":          30,
	"gpt-4-1106-preview":      5,    // $0.01 / 1K tokens
	"gpt-4-0125-preview":      5,    // $0.01 / 1K tokens
	"gpt-4-turbo-preview":     5,    // $0.01 / 1K tokens
	"gpt-4-vision-preview":    5,    // $0.01 / 1K tokens
	"gpt-4o":                  2.5,  // $0.005 / 1K tokens
	"gpt-4o-2024-05-13":       2.5,  // $0.005 / 1K tokens
	"gpt-3.5-turbo":           0.25, // $0.0005 / 1K tokens
	"gpt-3.5-turbo-0301":      0.75,
	"gpt-3.5-turbo-0613":      0.75,
	"gpt-3.5-turbo-16k":       1.5, // $0.003 / 1K tokens
	"gpt-3.5-turbo-16k-0613":  1.5,
	"gpt-3.5-turbo-instruct":  0.75, // $0.0015 / 1K tokens
	"gpt-3.5-turbo-1106":      0.5,  // $0.001 / 1K tokens
	"gpt-3.5-turbo-0125":      0.25, // $0.0005 / 1K tokens
	"davinci-002":             1,    // $0.002 / 1K tokens
	"babbage-002":             0.2,  // $0.0004 / 1K tokens
	"text-ada-001":            0.2,
	"text-babbage-001":        0.25,
	"text-curie-001":          1,
	"text-davinci-002":        10,
	"text-davinci-003":        10,
	"text-davinci-edit-001":   10,
	"code-davinci-edit-001":   10,
	"whisper-1":               15,    // $0.006 / minute -> $0.006 / 150 words -> $0.006 / 200 tokens -> $0.03 / 1k tokens
	"gpt-4o-mini-transcribe":  0.625, // $1.25 / 1M tokens (文字输入基础价格) -> 0.625 * $0.002 = $1.25/1M
	"gpt-4o-mini-tts":         0.3,   // $0.6 / 1M tokens (文字输入价格) -> 0.3 * $0.002 = $0.6/1M tokens
	"tts-1":                   7.5,   // $0.015 / 1K characters
	"tts-1-1106":              7.5,
	"tts-1-hd":                15, // $0.030 / 1K characters
	"tts-1-hd-1106":           15,
	"davinci":                 10,
	"curie":                   10,
	"babbage":                 10,
	"ada":                     10,
	"text-embedding-ada-002":  0.05,
	"text-embedding-3-small":  0.01,
	"text-embedding-3-large":  0.065,
	"text-search-ada-doc-001": 10,
	"text-moderation-stable":  0.1,
	"text-moderation-latest":  0.1,
	"dall-e-2":                8,  // $0.016 - $0.020 / image
	"dall-e-3":                20, // $0.040 - $0.120 / image
	"gpt-4.1":                 1,
	"gpt-4.1-2025-04-14":      1,
	"gpt-4.1-mini-2025-04-14": 0.2,
	"gpt-4.1-mini":            0.2,
	"gpt-4.1-nano-2025-04-14": 0.05,
	"gpt-4.1-nano":            0.05,
	// GPT-5.4/5.5/5.6 系列（short context 输入价格 / 2；long context 由 GetLongContextMultipliers 动态放大）
	"gpt-5.4":                1.25, // 输入 $2.5/1M
	"gpt-5.4-2026-03-05":     1.25,
	"gpt-5.4-pro":            15, // 输入 $30/1M
	"gpt-5.4-pro-2026-03-05": 15,
	"gpt-5.5":                2.5,  // 输入 $5/1M
	"gpt-5.5-pro":            15,   // 输入 $30/1M
	"gpt-5.6-sol":            2.5,  // 输入 $5/1M
	"gpt-5.6-terra":          1.25, // 输入 $2.5/1M
	"gpt-5.6-luna":           0.5,  // 输入 $1/1M
	// https://www.anthropic.com/api#pricing
	"claude-instant-1.2":       0.8 / 1000 * USD,
	"claude-2.0":               8.0 / 1000 * USD,
	"claude-2.1":               8.0 / 1000 * USD,
	"claude-3-haiku-20240307":  0.25 / 1000 * USD,
	"claude-3-sonnet-20240229": 3.0 / 1000 * USD,
	"claude-3-opus-20240229":   15.0 / 1000 * USD,
	// https://cloud.baidu.com/doc/WENXINWORKSHOP/s/hlrk4akp7
	"ERNIE-Bot":       0.8572,     // ￥0.012 / 1k tokens
	"ERNIE-Bot-turbo": 0.5715,     // ￥0.008 / 1k tokens
	"ERNIE-Bot-4":     0.12 * RMB, // ￥0.12 / 1k tokens
	"ERNIE-Bot-8K":    0.024 * RMB,
	"Embedding-V1":    0.1429, // ￥0.002 / 1k tokens
	"bge-large-zh":    0.002 * RMB,
	"bge-large-en":    0.002 * RMB,
	"bge-large-8k":    0.002 * RMB,
	// https://ai.google.dev/pricing
	"gemini-1.5-pro": 1,
	// https://open.bigmodel.cn/pricing
	"glm-4":                     0.1 * RMB,
	"glm-4v":                    0.1 * RMB,
	"glm-3-turbo":               0.005 * RMB,
	"chatglm_turbo":             0.3572, // ￥0.005 / 1k tokens
	"chatglm_pro":               0.7143, // ￥0.01 / 1k tokens
	"chatglm_std":               0.3572, // ￥0.005 / 1k tokens
	"chatglm_lite":              0.1429, // ￥0.002 / 1k tokens
	"qwen-turbo":                0.5715, // ￥0.008 / 1k tokens  // https://help.aliyun.com/zh/dashscope/developer-reference/tongyi-thousand-questions-metering-and-billing
	"qwen-plus":                 1.4286, // ￥0.02 / 1k tokens
	"qwen-max":                  1.4286, // ￥0.02 / 1k tokens
	"qwen-max-longcontext":      1.4286, // ￥0.02 / 1k tokens
	"text-embedding-v1":         0.05,   // ￥0.0007 / 1k tokens
	"SparkDesk":                 1.2858, // ￥0.018 / 1k tokens
	"SparkDesk-v1.1":            1.2858, // ￥0.018 / 1k tokens
	"SparkDesk-v2.1":            1.2858, // ￥0.018 / 1k tokens
	"SparkDesk-v3.1":            1.2858, // ￥0.018 / 1k tokens
	"SparkDesk-v3.5":            1.2858, // ￥0.018 / 1k tokens
	"360GPT_S2_V9":              0.8572, // ¥0.012 / 1k tokens
	"embedding-bert-512-v1":     0.0715, // ¥0.001 / 1k tokens
	"embedding_s1_v1":           0.0715, // ¥0.001 / 1k tokens
	"semantic_similarity_s1_v1": 0.0715, // ¥0.001 / 1k tokens
	"hunyuan":                   7.143,  // ¥0.1 / 1k tokens  // https://cloud.tencent.com/document/product/1729/97731#e0e6be58-60c8-469f-bdeb-6c264ce3b4d0
	"ChatStd":                   0.01 * RMB,
	"ChatPro":                   0.1 * RMB,
	// https://platform.moonshot.cn/pricing
	"moonshot-v1-8k":   0.012 * RMB,
	"moonshot-v1-32k":  0.024 * RMB,
	"moonshot-v1-128k": 0.06 * RMB,
	// https://platform.baichuan-ai.com/price
	"Baichuan2-Turbo":      0.008 * RMB,
	"Baichuan2-Turbo-192k": 0.016 * RMB,
	"Baichuan2-53B":        0.02 * RMB,
	// https://api.minimax.chat/document/price
	"abab6-chat":    0.1 * RMB,
	"abab5.5-chat":  0.015 * RMB,
	"abab5.5s-chat": 0.005 * RMB,
	// https://docs.mistral.ai/platform/pricing/
	"open-mistral-7b":       0.25 / 1000 * USD,
	"open-mixtral-8x7b":     0.7 / 1000 * USD,
	"mistral-small-latest":  2.0 / 1000 * USD,
	"mistral-medium-latest": 2.7 / 1000 * USD,
	"mistral-large-latest":  8.0 / 1000 * USD,
	"mistral-embed":         0.1 / 1000 * USD,
	// https://wow.groq.com/
	"llama2-70b-4096":    0.7 / 1000 * USD,
	"llama2-7b-2048":     0.1 / 1000 * USD,
	"mixtral-8x7b-32768": 0.27 / 1000 * USD,
	"gemma-7b-it":        0.1 / 1000 * USD,
	// https://platform.lingyiwanwu.com/docs#-计费单元
	"yi-34b-chat-0205": 2.5 / 1000 * RMB,
	"yi-34b-chat-200k": 12.0 / 1000 * RMB,
	"yi-vl-plus":       6.0 / 1000 * RMB,
	//https://cohere.com/pricing  command系列没有给出定价 所以采用的openrouter的标准
	"command":               0.5,
	"command-light":         0.5,
	"command-nightly":       0.5,
	"command-light-nightly": 0.5,
	"command-r":             0.25,
	"command-r-plus":        1.5,
	// https://platform.deepseek.com/api-docs/pricing/
	"deepseek-chat":  1.0 / 1000 * RMB,
	"deepseek-coder": 1.0 / 1000 * RMB,
	// 图片模型的token计费 - 基于输入token价格设置基础比率
	"gpt-image-1": 2.5, // 5/1M input tokens转换为配额比率
	"gpt-image-2": 4.0, // 8/1M input tokens转换为配额比率
	// Gemini 专用画图模型
	"gemini-2.5-flash-image-preview": 0.15, // $0.3/1M ÷ $2/1M(基础价格) = 0.15
}

var CompletionRatio = map[string]float64{
	// 图片模型的输出token比率：输出token价格 / 输入token价格
	"gpt-image-1": 8, // 输出token价格是输入token的8倍 (40/5)
	// Gemini 专用画图模型的输出token比率：30/0.3 = 100
	"gemini-2.5-flash-image-preview": 100, // 输出token价格是输入token的100倍
	// 音频转录模型的文字输出token比率：文字输出价格是文字输入的4倍
	"gpt-4o-mini-transcribe": 4, // 文字输出$5/1M, 文字输入$1.25/1M -> 5/1.25 = 4
	// TTS模型的语音输出token比率：语音输出价格相对于文字输入的倍率
	"gpt-4o-mini-tts": 20, // 语音输出$12/1M, 文字输入$0.6/1M -> 12/0.6 = 20
	// GPT-5.4/5.5/5.6 系列：输出价格 / 输入价格 = 6
	"gpt-5.4":                6,
	"gpt-5.4-2026-03-05":     6,
	"gpt-5.4-pro":            6,
	"gpt-5.4-pro-2026-03-05": 6,
	"gpt-5.5":                6,
	"gpt-5.5-pro":            6,
	"gpt-5.6-sol":            6,
	"gpt-5.6-terra":          6,
	"gpt-5.6-luna":           6,
}

// 音频输入token倍率：音频输入token相对于文本输入token的价格倍率
var AudioInputRatio = map[string]float64{
	// 支持音频输入的模型配置，先留空待填充
	// "gpt-4o-audio-preview": 100,  // 示例：音频输入token是文本token的100倍
	"gpt-4o-mini-transcribe": 2.4, // 音频输入$3/1M, 文字输入$1.25/1M -> 3/1.25 = 2.4
	// "gpt-4o-realtime-preview": 100,
}

// 音频输出token倍率：音频输出token相对于文本输出token的价格倍率
var AudioOutputRatio = map[string]float64{
	// 支持音频输出的模型配置，先留空待填充
	// "gpt-4o-audio-preview": 200,  // 示例：音频输出token是文本输出token的200倍
	// "gpt-4o-realtime-preview": 200,
}

// 图片输入token倍率：图片输入token相对于文本输入token的价格倍率
var ImageInputRatio = map[string]float64{
	// 支持图片输入的模型配置
}

// 图片输出token倍率：图片输出token相对于文本输出token的价格倍率
var ImageOutputRatio = map[string]float64{
	// 支持图片输出的模型配置
}

// 缓存token倍率：缓存读取token相对于文本输入token的价格倍率
// Claude 缓存读取价格是输入价格的 0.1 倍 (90% 折扣)
// 缓存写入价格是输入价格的 1.25 倍
var CacheRatio = map[string]float64{
	// Claude 模型的缓存读取倍率
	"claude-3-5-sonnet-20240620": 0.1,
	"claude-3-5-sonnet-20241022": 0.1,
	"claude-3-5-haiku-20241022":  0.1,
	"claude-3-opus-20240229":     0.1,
	"claude-3-sonnet-20240229":   0.1,
	"claude-3-haiku-20240307":    0.1,
	"claude-sonnet-4-20250514":   0.1,
	// Gemini 模型的缓存读取倍率（官方定价：缓存读取为输入价格的 25%）
	"gemini-2.5-pro":        0.25,
	"gemini-2.5-flash":      0.25,
	"gemini-2.0-flash":      0.25,
	"gemini-2.0-flash-lite": 0.25,
	"gemini-1.5-pro":        0.25,
	"gemini-1.5-flash":      0.25,
	// GPT-5.4/5.5 非 pro：缓存读取为输入价格的 0.1 倍（90% 折扣）
	"gpt-5.4":            0.1,
	"gpt-5.4-2026-03-05": 0.1,
	"gpt-5.5":            0.1,
	// GPT-5.4/5.5 pro：无 cached input discount，按普通输入计费
	"gpt-5.4-pro":            1.0,
	"gpt-5.4-pro-2026-03-05": 1.0,
	"gpt-5.5-pro":            1.0,
	// gpt-5.6 系列：缓存读取为输入价格的 0.1 倍（90% 折扣）
	"gpt-5.6-sol":   0.1,
	"gpt-5.6-terra": 0.1,
	"gpt-5.6-luna":  0.1,
}

// CacheWriteRatio 缓存写入token倍率：缓存写入token相对于文本输入token的价格倍率。
// OpenAI/Anthropic 口径下缓存写入价格是输入价格的 1.25 倍。
// 仅当上游在 usage 中返回 cache_write_tokens > 0 时才参与计费，故对未配置模型无副作用。
var CacheWriteRatio = map[string]float64{
	// GPT-5.4/5.5 family：cache write 无额外加价，按普通输入计费
	"gpt-5.4":                1.0,
	"gpt-5.4-2026-03-05":     1.0,
	"gpt-5.4-pro":            1.0,
	"gpt-5.4-pro-2026-03-05": 1.0,
	"gpt-5.5":                1.0,
	"gpt-5.5-pro":            1.0,
	"gpt-5.6-sol":            1.25,
	"gpt-5.6-terra":          1.25,
	"gpt-5.6-luna":           1.25,
}

// ClaudeCacheCreation5mRatio Claude 5 分钟缓存创建（写入）倍率：相对文本输入价格的倍率。
// Claude 官方口径默认 1.25。仅 Claude 原生计费使用，独立于 OpenAI 的 CacheWriteRatio，
// 避免相互影响。未配置的模型由 GetClaudeCacheCreation5mRatio 回退到默认常量 1.25。
var ClaudeCacheCreation5mRatio = map[string]float64{}

// ClaudeCacheCreation1hRatio Claude 1 小时缓存创建（写入）倍率：相对文本输入价格的倍率。
// Claude 官方口径默认 2.0。仅 Claude 原生计费使用。
// 未配置的模型由 GetClaudeCacheCreation1hRatio 回退到默认常量 2.0。
var ClaudeCacheCreation1hRatio = map[string]float64{}

// LongContextThreshold 记录支持 long-context 分层定价的模型及其触发阈值（按总输入 token 计）。
// 只对表内模型生效，不影响其它模型。
var LongContextThreshold = map[string]int{
	"gpt-5.4":                272000,
	"gpt-5.4-2026-03-05":     272000,
	"gpt-5.4-pro":            272000,
	"gpt-5.4-pro-2026-03-05": 272000,
	"gpt-5.5":                272000,
	"gpt-5.5-pro":            272000,
	"gpt-5.6-sol":            272000,
	"gpt-5.6-terra":          272000,
	"gpt-5.6-luna":           272000,
}

// LongContextMultipliers long-context 计费倍率
// gpt-5.6 系列：输入/缓存读取/缓存写入 ×2，输出 ×1.5（官方定价）
type LongContextMultipliers struct {
	InputMultiplier  float64 // 输入、缓存读取、缓存写入的倍率（long 档 2.0）
	OutputMultiplier float64 // 输出的倍率（long 档 1.5）
}

var DefaultModelRatio map[string]float64
var DefaultCompletionRatio map[string]float64
var DefaultAudioInputRatio map[string]float64
var DefaultAudioOutputRatio map[string]float64
var DefaultImageInputRatio map[string]float64
var DefaultImageOutputRatio map[string]float64
var DefaultCacheRatio map[string]float64
var DefaultClaudeCacheCreation5mRatio map[string]float64
var DefaultClaudeCacheCreation1hRatio map[string]float64
var ModelPrice map[string]float64

func init() {
	DefaultModelRatio = make(map[string]float64)
	for k, v := range ModelRatio {
		DefaultModelRatio[k] = v
	}
	DefaultCompletionRatio = make(map[string]float64)
	for k, v := range CompletionRatio {
		DefaultCompletionRatio[k] = v
	}
	DefaultAudioInputRatio = make(map[string]float64)
	for k, v := range AudioInputRatio {
		DefaultAudioInputRatio[k] = v
	}
	DefaultAudioOutputRatio = make(map[string]float64)
	for k, v := range AudioOutputRatio {
		DefaultAudioOutputRatio[k] = v
	}
	DefaultImageInputRatio = make(map[string]float64)
	for k, v := range ImageInputRatio {
		DefaultImageInputRatio[k] = v
	}
	DefaultImageOutputRatio = make(map[string]float64)
	for k, v := range ImageOutputRatio {
		DefaultImageOutputRatio[k] = v
	}
	DefaultCacheRatio = make(map[string]float64)
	for k, v := range CacheRatio {
		DefaultCacheRatio[k] = v
	}
	DefaultClaudeCacheCreation5mRatio = make(map[string]float64)
	for k, v := range ClaudeCacheCreation5mRatio {
		DefaultClaudeCacheCreation5mRatio[k] = v
	}
	DefaultClaudeCacheCreation1hRatio = make(map[string]float64)
	for k, v := range ClaudeCacheCreation1hRatio {
		DefaultClaudeCacheCreation1hRatio[k] = v
	}
	ModelPrice = make(map[string]float64)
	for k, v := range DefaultModelPrice {
		ModelPrice[k] = v
	}
}

func AddNewMissingRatio(oldRatio string) string {
	newRatio := make(map[string]float64)
	err := json.Unmarshal([]byte(oldRatio), &newRatio)
	if err != nil {
		logger.SysError("error unmarshalling old ratio: " + err.Error())
		return oldRatio
	}
	for k, v := range DefaultModelRatio {
		if _, ok := newRatio[k]; !ok {
			newRatio[k] = v
		}
	}
	jsonBytes, err := json.Marshal(newRatio)
	if err != nil {
		logger.SysError("error marshalling new ratio: " + err.Error())
		return oldRatio
	}
	return string(jsonBytes)
}

func AddNewMissingModelPrice(oldPrice string) string {
	newPrice := make(map[string]float64)
	err := json.Unmarshal([]byte(oldPrice), &newPrice)
	if err != nil {
		logger.SysError("error unmarshalling old model price: " + err.Error())
		return oldPrice
	}
	for k, v := range DefaultModelPrice {
		if _, ok := newPrice[k]; !ok {
			newPrice[k] = v
		}
	}
	jsonBytes, err := json.Marshal(newPrice)
	if err != nil {
		logger.SysError("error marshalling new model price: " + err.Error())
		return oldPrice
	}
	return string(jsonBytes)
}

func AddNewMissingCompletionRatio(oldRatio string) string {
	newRatio := make(map[string]float64)
	err := json.Unmarshal([]byte(oldRatio), &newRatio)
	if err != nil {
		logger.SysError("error unmarshalling old completion ratio: " + err.Error())
		return oldRatio
	}
	for k, v := range DefaultCompletionRatio {
		if _, ok := newRatio[k]; !ok {
			newRatio[k] = v
		}
	}
	jsonBytes, err := json.Marshal(newRatio)
	if err != nil {
		logger.SysError("error marshalling new completion ratio: " + err.Error())
		return oldRatio
	}
	return string(jsonBytes)
}

func AddNewMissingAudioInputRatio(oldRatio string) string {
	newRatio := make(map[string]float64)
	err := json.Unmarshal([]byte(oldRatio), &newRatio)
	if err != nil {
		logger.SysError("error unmarshalling old audio input ratio: " + err.Error())
		return oldRatio
	}
	for k, v := range DefaultAudioInputRatio {
		if _, ok := newRatio[k]; !ok {
			newRatio[k] = v
		}
	}
	jsonBytes, err := json.Marshal(newRatio)
	if err != nil {
		logger.SysError("error marshalling new audio input ratio: " + err.Error())
		return oldRatio
	}
	return string(jsonBytes)
}

func AddNewMissingAudioOutputRatio(oldRatio string) string {
	newRatio := make(map[string]float64)
	err := json.Unmarshal([]byte(oldRatio), &newRatio)
	if err != nil {
		logger.SysError("error unmarshalling old audio output ratio: " + err.Error())
		return oldRatio
	}
	for k, v := range DefaultAudioOutputRatio {
		if _, ok := newRatio[k]; !ok {
			newRatio[k] = v
		}
	}
	jsonBytes, err := json.Marshal(newRatio)
	if err != nil {
		logger.SysError("error marshalling new audio output ratio: " + err.Error())
		return oldRatio
	}
	return string(jsonBytes)
}

func ModelRatio2JSONString() string {
	jsonBytes, err := marshalPricingMap(&ModelRatio)
	if err != nil {
		logger.SysError("error marshalling model ratio: " + err.Error())
	}
	return string(jsonBytes)
}

func UpdateModelRatioByJSONString(jsonStr string) error {
	return replacePricingMap(&ModelRatio, jsonStr)
}

// resolveModelRatio 按 GetModelRatio 的口径查模型倍率，不做未知模型兜底。
func resolveModelRatio(name string) (float64, bool) {
	if strings.HasPrefix(name, "qwen-") && strings.HasSuffix(name, "-internet") {
		name = strings.TrimSuffix(name, "-internet")
	}
	if strings.HasPrefix(name, "command-") && strings.HasSuffix(name, "-internet") {
		name = strings.TrimSuffix(name, "-internet")
	}
	ratio, ok := lookupPricingValue(&ModelRatio, name)
	if !ok {
		ratio, ok = DefaultModelPrice[name]
	}
	return ratio, ok
}

// DefaultUnknownModelRatio 未配置价格的模型使用的兜底倍率（1 = $2/1M tokens）。
// 原为 30（$60/1M），上游模型 ID 等未配置名称会被按高价多计费。
const DefaultUnknownModelRatio = 1.0

func GetModelRatio(name string) float64 {
	ratio, ok := resolveModelRatio(name)
	if !ok {
		return DefaultUnknownModelRatio
	}
	return ratio
}

// HasModelPricing 判断模型是否配置了固定价格或模型倍率；
// 为 false 时 GetModelRatio 只能返回兜底值 DefaultUnknownModelRatio。
func HasModelPricing(name string) bool {
	if _, ok := lookupPricingValue(&ModelPrice, name); ok {
		return true
	}
	_, ok := resolveModelRatio(name)
	return ok
}

func CompletionRatio2JSONString() string {
	jsonBytes, err := marshalPricingMap(&CompletionRatio)
	if err != nil {
		logger.SysError("error marshalling completion ratio: " + err.Error())
	}
	return string(jsonBytes)
}

func UpdateCompletionRatioByJSONString(jsonStr string) error {
	return replacePricingMap(&CompletionRatio, jsonStr)
}

func AudioInputRatio2JSONString() string {
	jsonBytes, err := marshalPricingMap(&AudioInputRatio)
	if err != nil {
		logger.SysError("error marshalling audio input ratio: " + err.Error())
	}
	return string(jsonBytes)
}

func UpdateAudioInputRatioByJSONString(jsonStr string) error {
	return replacePricingMap(&AudioInputRatio, jsonStr)
}

func AudioOutputRatio2JSONString() string {
	jsonBytes, err := marshalPricingMap(&AudioOutputRatio)
	if err != nil {
		logger.SysError("error marshalling audio output ratio: " + err.Error())
	}
	return string(jsonBytes)
}

func UpdateAudioOutputRatioByJSONString(jsonStr string) error {
	return replacePricingMap(&AudioOutputRatio, jsonStr)
}

func ImageInputRatio2JSONString() string {
	jsonBytes, err := marshalPricingMap(&ImageInputRatio)
	if err != nil {
		logger.SysError("error marshalling image input ratio: " + err.Error())
	}
	return string(jsonBytes)
}

func UpdateImageInputRatioByJSONString(jsonStr string) error {
	return replacePricingMap(&ImageInputRatio, jsonStr)
}

func ImageOutputRatio2JSONString() string {
	jsonBytes, err := marshalPricingMap(&ImageOutputRatio)
	if err != nil {
		logger.SysError("error marshalling image output ratio: " + err.Error())
	}
	return string(jsonBytes)
}

func UpdateImageOutputRatioByJSONString(jsonStr string) error {
	return replacePricingMap(&ImageOutputRatio, jsonStr)
}

func AddNewMissingImageInputRatio(oldRatio string) string {
	newRatio := make(map[string]float64)
	err := json.Unmarshal([]byte(oldRatio), &newRatio)
	if err != nil {
		logger.SysError("error unmarshalling old image input ratio: " + err.Error())
		return oldRatio
	}
	for k, v := range DefaultImageInputRatio {
		if _, ok := newRatio[k]; !ok {
			newRatio[k] = v
		}
	}
	jsonBytes, err := json.Marshal(newRatio)
	if err != nil {
		logger.SysError("error marshalling new image input ratio: " + err.Error())
		return oldRatio
	}
	return string(jsonBytes)
}

func AddNewMissingImageOutputRatio(oldRatio string) string {
	newRatio := make(map[string]float64)
	err := json.Unmarshal([]byte(oldRatio), &newRatio)
	if err != nil {
		logger.SysError("error unmarshalling old image output ratio: " + err.Error())
		return oldRatio
	}
	for k, v := range DefaultImageOutputRatio {
		if _, ok := newRatio[k]; !ok {
			newRatio[k] = v
		}
	}
	jsonBytes, err := json.Marshal(newRatio)
	if err != nil {
		logger.SysError("error marshalling new image output ratio: " + err.Error())
		return oldRatio
	}
	return string(jsonBytes)
}

func CacheRatio2JSONString() string {
	jsonBytes, err := marshalPricingMap(&CacheRatio)
	if err != nil {
		logger.SysError("error marshalling cache ratio: " + err.Error())
	}
	return string(jsonBytes)
}

func UpdateCacheRatioByJSONString(jsonStr string) error {
	return replacePricingMap(&CacheRatio, jsonStr)
}

func AddNewMissingCacheRatio(oldRatio string) string {
	newRatio := make(map[string]float64)
	err := json.Unmarshal([]byte(oldRatio), &newRatio)
	if err != nil {
		logger.SysError("error unmarshalling old cache ratio: " + err.Error())
		return oldRatio
	}
	for k, v := range DefaultCacheRatio {
		if _, ok := newRatio[k]; !ok {
			newRatio[k] = v
		}
	}
	jsonBytes, err := json.Marshal(newRatio)
	if err != nil {
		logger.SysError("error marshalling new cache ratio: " + err.Error())
		return oldRatio
	}
	return string(jsonBytes)
}

func ClaudeCacheCreation5mRatio2JSONString() string {
	jsonBytes, err := marshalPricingMap(&ClaudeCacheCreation5mRatio)
	if err != nil {
		logger.SysError("error marshalling claude cache 5m ratio: " + err.Error())
	}
	return string(jsonBytes)
}

func UpdateClaudeCacheCreation5mRatioByJSONString(jsonStr string) error {
	return replacePricingMap(&ClaudeCacheCreation5mRatio, jsonStr)
}

func AddNewMissingClaudeCacheCreation5mRatio(oldRatio string) string {
	newRatio := make(map[string]float64)
	err := json.Unmarshal([]byte(oldRatio), &newRatio)
	if err != nil {
		logger.SysError("error unmarshalling old claude cache 5m ratio: " + err.Error())
		return oldRatio
	}
	for k, v := range DefaultClaudeCacheCreation5mRatio {
		if _, ok := newRatio[k]; !ok {
			newRatio[k] = v
		}
	}
	jsonBytes, err := json.Marshal(newRatio)
	if err != nil {
		logger.SysError("error marshalling new claude cache 5m ratio: " + err.Error())
		return oldRatio
	}
	return string(jsonBytes)
}

func ClaudeCacheCreation1hRatio2JSONString() string {
	jsonBytes, err := marshalPricingMap(&ClaudeCacheCreation1hRatio)
	if err != nil {
		logger.SysError("error marshalling claude cache 1h ratio: " + err.Error())
	}
	return string(jsonBytes)
}

func UpdateClaudeCacheCreation1hRatioByJSONString(jsonStr string) error {
	return replacePricingMap(&ClaudeCacheCreation1hRatio, jsonStr)
}

func AddNewMissingClaudeCacheCreation1hRatio(oldRatio string) string {
	newRatio := make(map[string]float64)
	err := json.Unmarshal([]byte(oldRatio), &newRatio)
	if err != nil {
		logger.SysError("error unmarshalling old claude cache 1h ratio: " + err.Error())
		return oldRatio
	}
	for k, v := range DefaultClaudeCacheCreation1hRatio {
		if _, ok := newRatio[k]; !ok {
			newRatio[k] = v
		}
	}
	jsonBytes, err := json.Marshal(newRatio)
	if err != nil {
		logger.SysError("error marshalling new claude cache 1h ratio: " + err.Error())
		return oldRatio
	}
	return string(jsonBytes)
}

// GetCacheRatio 获取缓存token倍率
// 如果找到了缓存倍率就直接使用，如果没找到就默认使用文字补全的倍率（CompletionRatio）
func GetCacheRatio(name string) float64 {
	if ratio, ok := lookupPricingValue(&CacheRatio, name); ok {
		return ratio
	}
	if ratio, ok := DefaultCacheRatio[name]; ok {
		return ratio
	}
	// 没有配置缓存倍率的模型，默认使用补全倍率
	return GetCompletionRatio(name)
}

// GetCacheWriteRatio 获取缓存写入token倍率。
// 未显式配置的模型 fallback 返回 1.25（OpenAI/Anthropic 通用写入口径）。
// 由于只有上游返回 cache_write_tokens > 0 时才会用到该值，fallback 对存量模型无副作用。
func GetCacheWriteRatio(name string) float64 {
	if ratio, ok := lookupPricingValue(&CacheWriteRatio, name); ok {
		return ratio
	}
	return 1.25
}

// GetClaudeCacheReadRatio 获取 Claude 缓存读取倍率。
// 复用可前端配置的 CacheRatio 存储；未命中时固定回退 0.1（Claude 缓存读默认），
// 刻意不 fallback 到 GetCompletionRatio —— 后者对 "claude-" 前缀返回 3~5，
// 会把缓存读按 3~5 倍误计费。优先级：CacheRatio 配置 > DefaultCacheRatio > 0.1。
func GetClaudeCacheReadRatio(name string) float64 {
	if ratio, ok := lookupPricingValue(&CacheRatio, name); ok {
		return ratio
	}
	if ratio, ok := DefaultCacheRatio[name]; ok {
		return ratio
	}
	return 0.1
}

// GetClaudeCacheCreation5mRatio 获取 Claude 5 分钟缓存创建倍率。
// 优先级：前端配置 > 默认 map > 常量 1.25。
func GetClaudeCacheCreation5mRatio(name string) float64 {
	if ratio, ok := lookupPricingValue(&ClaudeCacheCreation5mRatio, name); ok {
		return ratio
	}
	if ratio, ok := DefaultClaudeCacheCreation5mRatio[name]; ok {
		return ratio
	}
	return 1.25
}

// GetClaudeCacheCreation1hRatio 获取 Claude 1 小时缓存创建倍率。
// 优先级：前端配置 > 默认 map > 常量 2.0。
func GetClaudeCacheCreation1hRatio(name string) float64 {
	if ratio, ok := lookupPricingValue(&ClaudeCacheCreation1hRatio, name); ok {
		return ratio
	}
	if ratio, ok := DefaultClaudeCacheCreation1hRatio[name]; ok {
		return ratio
	}
	return 2.0
}

var gptLongContextVersionPattern = regexp.MustCompile(`^gpt-([1-9][0-9]*)(?:\.[0-9]+)?(?:$|-)`)

// GetLongContextMultipliers 优先使用基础模型的精确阈值；GPT-6+ 默认阈值为 272000。
// 总输入超过阈值后，输入（含缓存）×2、输出×1.5；其他模型保持 1 倍。
func GetLongContextMultipliers(name string, inputTokens int) LongContextMultipliers {
	var multipliers LongContextMultipliers
	multipliers.InputMultiplier = 1.0
	multipliers.OutputMultiplier = 1.0

	threshold, ok := LongContextThreshold[name]
	if !ok {
		if match := gptLongContextVersionPattern.FindStringSubmatch(name); match != nil {
			if major, err := strconv.Atoi(match[1]); err == nil && major >= 6 {
				threshold, ok = 272000, true
			}
		}
	}
	if ok && inputTokens > threshold {
		multipliers.InputMultiplier = 2.0
		multipliers.OutputMultiplier = 1.5
	}
	return multipliers
}

func GetCompletionRatio(name string) float64 {
	if ratio, ok := lookupPricingValue(&CompletionRatio, name); ok {
		return ratio
	}
	if ratio, ok := DefaultCompletionRatio[name]; ok {
		return ratio
	}
	if strings.HasPrefix(name, "gpt-3.5") {
		if name == "gpt-3.5-turbo" || strings.HasSuffix(name, "0125") {
			// https://openai.com/blog/new-embedding-models-and-api-updates
			// Updated GPT-3.5 Turbo model and lower pricing
			return 3
		}
		if strings.HasSuffix(name, "1106") {
			return 2
		}
		return 4.0 / 3.0
	}
	if strings.HasPrefix(name, "gpt-4.1") {
		return 4
	}
	if strings.HasPrefix(name, "gpt-4") {
		if strings.HasPrefix(name, "gpt-4-turbo") ||
			strings.HasPrefix(name, "gpt-4o") ||
			strings.HasSuffix(name, "preview") {
			return 3
		}
		return 2
	}
	if strings.HasPrefix(name, "claude-3") {
		return 5
	}
	if strings.HasPrefix(name, "claude-") {
		return 3
	}
	if strings.HasPrefix(name, "mistral-") {
		return 3
	}
	if strings.HasPrefix(name, "gemini-") {
		return 3
	}
	switch name {
	case "llama2-70b-4096":
		return 0.8 / 0.64
	case "llama3-8b-8192":
		return 2
	case "llama3-70b-8192":
		return 0.79 / 0.59
	case "command", "command-light", "command-nightly", "command-light-nightly":
		return 2
	case "command-r":
		return 3
	case "command-r-plus":
		return 5
	}
	return 1
}

var DefaultModelPrice = map[string]float64{
	"gpt-4-gizmo-*":           0.1,
	"mj_imagine":              0.036,
	"mj_variation":            0.036,
	"mj_reroll":               0.036,
	"mj_blend":                0.036,
	"mj_modal":                0.036,
	"mj_zoom":                 0.018,
	"mj_shorten":              0.018,
	"mj_high_variation":       0.036,
	"mj_low_variation":        0.036,
	"mj_pan":                  0.036,
	"mj_inpaint":              0.036,
	"mj_custom_zoom":          0.036,
	"mj_describe":             0.018,
	"mj_upscale":              0.018,
	"swap_face":               0.018,
	"generate_core":           0.03,
	"generate_sd3":            0.065,
	"generate_ultra":          0.08,
	"sd3-turbo":               0.04,
	"upscale_conservative":    0.03,
	"upscale_creative":        0.25,
	"upscale_creative_result": 0.0,
	"edit_erase":              0.03,
	"edit_inpaint":            0.03,
	"edit_outpaint":           0.04,
	"edit_search_replace":     0.04,
	"edit_remove_background":  0.02,
	"control_sketch":          0.03,
	"control_structure":       0.03,
	"image_to_video":          0.2,
	// Flux 模型价格（预估，实际以响应 cost 为准）
	"flux-pro":            0.055,
	"flux-schnell":        0.003,
	"flux-dev":            0.030,
	"flux-2-pro":          0.04,
	"flux-2-flex":         0.025,
	"flux-kontext-pro":    0.06,
	"flux-kontext-max":    0.08,
	"flux-pro-1.1":        0.05,
	"flux-pro-1.1-ultra":  0.06,
	"flux-pro-1.0-fill":   0.04,
	"flux-pro-1.0-expand": 0.045,
	"flux-2-max":          0.09,
	"sd3-large":           0.065,
	"sd3-medium":          0.035,
	"sd3-large-turbo":     0.04,
	"cogvideox":           0.1,
	"video-01":            0.45,
	// Kling 视频模型定价（临时占位值，待官方确认）
	"kling-v1":                   0.14,
	"kling-v1-5":                 0.28,
	"kling-v1-5-std":             50,  // Kling 1.5 标准版
	"kling-v1-5-pro":             100, // Kling 1.5 专业版
	"kling-v1-6-std":             60,  // Kling 1.6 标准版
	"kling-v1-6-pro":             120, // Kling 1.6 专业版
	"gen3a_turbo":                0.25,
	"luma":                       0.4,
	"flux-3-video":               0.85, // 兜底价（≈HD $0.17/s × 5s），正常走 VideoPricingRule
	"dall-e-3":                   0.04,
	"dall-e-2":                   0.02,
	"viggle":                     0.2,
	"v3.5":                       0.45,
	"video-01-live2d":            0.45,
	"S2V-01":                     0.6,
	"image-01":                   0.025,
	"grok-2-image-1212":          0.07,
	"grok-2-image":               0.07,
	"doubao-seedream-4-0-250828": 0.03,
	"doubao-seedream-4-5-251128": 0.04,
	"doubao-seedream-5-0-260128": 0.035, // 豆包图片模型按次计费
}

//后续进行修正

var DefaultModelTypeRatio = map[string]float64{
	"turbo": 1,
	"fast":  1,
	"relax": 1,
}

func ModelPrice2JSONString() string {
	jsonBytes, err := marshalPricingMap(&ModelPrice)
	if err != nil {
		logger.SysError("error marshalling model price: " + err.Error())
	}
	return string(jsonBytes)
}

func UpdateModelPriceByJSONString(jsonStr string) error {
	return replacePricingMap(&ModelPrice, jsonStr)
}

func GetModelPrice(name string, printErr bool) float64 {
	if strings.HasPrefix(name, "gpt-4-gizmo") {
		name = "gpt-4-gizmo-*"
	}
	price, ok := lookupPricingValue(&ModelPrice, name)
	if !ok {
		if printErr {
			logger.SysError("model price not found: " + name)
		}
		return -1
	}
	return price
}

// GetAudioInputRatio 获取音频输入token倍率
// 如果找不到对应模型的音频输入倍率，返回 1.0（与基础输入倍率相同）
func GetAudioInputRatio(name string) float64 {
	if ratio, ok := lookupPricingValue(&AudioInputRatio, name); ok {
		return ratio
	}
	// 找不到时返回 1.0，表示音频输入与文本输入价格相同
	return 1.0
}

// GetAudioOutputRatio 获取音频输出token倍率
// 如果找不到对应模型的音频输出倍率，返回文字输出倍率（CompletionRatio）
func GetAudioOutputRatio(name string) float64 {
	if ratio, ok := lookupPricingValue(&AudioOutputRatio, name); ok {
		return ratio
	}
	// 找不到时返回文字输出倍率
	return GetCompletionRatio(name)
}

// GetImageInputRatio 获取图片输入token倍率
// 如果找不到对应模型的图片输入倍率，返回 1.0（与基础输入倍率相同）
func GetImageInputRatio(name string) float64 {
	if ratio, ok := lookupPricingValue(&ImageInputRatio, name); ok {
		return ratio
	}
	// 找不到时返回 1.0，表示图片输入与文本输入价格相同
	return 1.0
}

// GetImageOutputRatio 获取图片输出token倍率
// 如果找不到对应模型的图片输出倍率，返回文字输出倍率（CompletionRatio）
func GetImageOutputRatio(name string) float64 {
	if ratio, ok := lookupPricingValue(&ImageOutputRatio, name); ok {
		return ratio
	}
	// 找不到时返回文字输出倍率
	return GetCompletionRatio(name)
}

// 以下入口不返回可变的全局引用，避免调用方绕过并发保护。
func SetModelRatio(name string, value float64) {
	setPricingValue(&ModelRatio, name, value)
}

func SetCompletionRatio(name string, value float64) {
	setPricingValue(&CompletionRatio, name, value)
}

func SetAudioInputRatio(name string, value float64) {
	setPricingValue(&AudioInputRatio, name, value)
}

func SetAudioOutputRatio(name string, value float64) {
	setPricingValue(&AudioOutputRatio, name, value)
}

func SetImageInputRatio(name string, value float64) {
	setPricingValue(&ImageInputRatio, name, value)
}

func SetImageOutputRatio(name string, value float64) {
	setPricingValue(&ImageOutputRatio, name, value)
}

func SetCacheRatio(name string, value float64) {
	setPricingValue(&CacheRatio, name, value)
}

func SetClaudeCacheCreation5mRatio(name string, value float64) {
	setPricingValue(&ClaudeCacheCreation5mRatio, name, value)
}

func SetClaudeCacheCreation1hRatio(name string, value float64) {
	setPricingValue(&ClaudeCacheCreation1hRatio, name, value)
}

func SetModelPrice(name string, value float64) {
	setPricingValue(&ModelPrice, name, value)
}

func LookupModelRatio(name string) (float64, bool) {
	return lookupPricingValue(&ModelRatio, name)
}

func LookupCompletionRatio(name string) (float64, bool) {
	return lookupPricingValue(&CompletionRatio, name)
}

func LookupCacheRatio(name string) (float64, bool) {
	return lookupPricingValue(&CacheRatio, name)
}

func LookupCacheWriteRatio(name string) (float64, bool) {
	return lookupPricingValue(&CacheWriteRatio, name)
}

func LookupModelPrice(name string) (float64, bool) {
	return lookupPricingValue(&ModelPrice, name)
}

func ModelRatioSnapshot() map[string]float64 {
	return snapshotPricingMap(&ModelRatio)
}

func ModelPriceSnapshot() map[string]float64 {
	return snapshotPricingMap(&ModelPrice)
}
