package controller

// model_channel_probe.go — 模型详情页「测试渠道 × 模型」入口。
//
// 与 POST /api/channel/test/:id 的区别：本接口测试后按结果联动模型级状态——
// 通过则恢复被模型级自动禁用的行并评分；命中自动禁用规则则模型级禁用并清空动态优先级。
// 文件名刻意不用 *_test.go，避免被 go test 当作测试文件。
// 参见 docs/plans/2026-11-30-model-channel-test.md

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/config"
	"github.com/songquanpeng/one-api/common/logger"
	"github.com/songquanpeng/one-api/common/metrics"
	"github.com/songquanpeng/one-api/model"
	"github.com/songquanpeng/one-api/monitor"
	"github.com/songquanpeng/one-api/relay/util"
)

type modelChannelTestAction int

const (
	// 渠道级禁用（手动或自动）：只测试，不改状态、不评分
	modelChannelTestSkip modelChannelTestAction = iota
	// 测试通过：必要时恢复模型级禁用，再评分
	modelChannelTestScore
	// 命中禁用规则：模型级禁用并清空动态优先级
	modelChannelTestDisable
	// 失败但不禁用：记失败样本并评分
	modelChannelTestRecordFailure
	// 失败且该模型已被模型级自动禁用：保持原状
	modelChannelTestKeepDisabled
)

type modelChannelTestInput struct {
	ChannelEnabled     bool // channels.status == enabled
	MultiKey           bool
	AutoDisableAllowed bool // channels.auto_disabled：渠道是否允许被自动禁用
	ModelAutoDisabled  bool // 该 (channel, model) 是否存在 auto_disabled 行
	Passed             bool
	MatchesRule        bool // util.MatchesDisableRule
}

// decideModelChannelTestAction 根据测试结果与渠道状态决定后续动作。
//
// 只有「命中禁用规则」才禁用：超时、429、5xx、404 model_not_found 等不代表 key 失效，
// 与精准巡检（scope=filter）口径一致。多 key 渠道一次只测一个 key，不能据此禁用整个模型。
func decideModelChannelTestAction(in modelChannelTestInput) modelChannelTestAction {
	if !in.ChannelEnabled {
		return modelChannelTestSkip
	}
	if in.Passed {
		return modelChannelTestScore
	}
	if in.MatchesRule && !in.MultiKey && in.AutoDisableAllowed {
		return modelChannelTestDisable
	}
	if in.ModelAutoDisabled {
		return modelChannelTestKeepDisabled
	}
	return modelChannelTestRecordFailure
}

type modelChannelTestResult struct {
	ChannelId              int     `json:"channel_id"`
	Model                  string  `json:"model"`
	Category               string  `json:"category"` // passed / disabled / failed / unsupported / skipped
	TestPassed             bool    `json:"test_passed"`
	Message                string  `json:"message"`
	Time                   float64 `json:"time"`
	KeyIndex               int     `json:"key_index"`
	Recovered              bool    `json:"recovered"`
	DynamicPriority        *int64  `json:"dynamic_priority,omitempty"`
	DynamicPriorityUpdated bool    `json:"dynamic_priority_updated"`
}

// TestModelChannel 测试某渠道上的某模型，并按结果联动模型级禁用/恢复与动态优先级。
func TestModelChannel(c *gin.Context) {
	var req struct {
		ChannelId int    `json:"channel_id" binding:"required"`
		Model     string `json:"model" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "参数错误: " + err.Error()})
		return
	}
	modelName := strings.TrimSpace(req.Model)
	if modelName == "" {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "model 不能为空"})
		return
	}

	channel, err := model.GetChannelById(req.ChannelId, true)
	if err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error()})
		return
	}

	var abilities []model.Ability
	if err := model.DB.Where("channel_id = ? AND model = ?", channel.Id, modelName).Find(&abilities).Error; err != nil {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "读取模型渠道失败: " + err.Error()})
		return
	}
	if len(abilities) == 0 {
		c.JSON(http.StatusOK, gin.H{"success": false, "message": "该渠道未配置此模型"})
		return
	}
	modelAutoDisabled := false
	for _, ability := range abilities {
		modelAutoDisabled = modelAutoDisabled || ability.AutoDisabled
	}

	result := modelChannelTestResult{ChannelId: channel.Id, Model: modelName, KeyIndex: -1}
	if isUnsupportedTestChannel(channel.Type) || isUnsupportedTestModel(modelName) {
		result.Category = "unsupported"
		result.Message = "该渠道类型或模型不支持对话测试，未做任何变更"
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": result})
		return
	}

	tik := time.Now()
	var observation metrics.AbilityMetric
	testErr, openaiErr, _, keyIndex := testChannelWithObservation(channel, modelName, false, &observation)
	milliseconds := time.Since(tik).Milliseconds()
	// 先保存测试耗时，再执行评分写入，避免 SQLite 下异步写入竞争。
	channel.UpdateResponseTime(milliseconds)

	result.Time = float64(milliseconds) / 1000.0
	result.KeyIndex = keyIndex
	result.TestPassed = testErr == nil && openaiErr == nil
	errMessage := ""
	if testErr != nil {
		errMessage = testErr.Error()
	} else if openaiErr != nil {
		errMessage = openaiErr.Message
	}

	action := decideModelChannelTestAction(modelChannelTestInput{
		ChannelEnabled:     channel.Status == common.ChannelStatusEnabled,
		MultiKey:           channel.MultiKeyInfo.IsMultiKey,
		AutoDisableAllowed: channel.AutoDisabled,
		ModelAutoDisabled:  modelAutoDisabled,
		Passed:             result.TestPassed,
		MatchesRule:        util.MatchesDisableRule(openaiErr, -1),
	})

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	switch action {
	case modelChannelTestSkip:
		result.Category = "skipped"
		result.Message = "渠道当前处于禁用状态，仅测试不变更状态"
		if result.TestPassed {
			result.Message = fmt.Sprintf("测试通过（%.2fs）；%s", result.Time, result.Message)
		} else {
			result.Message = fmt.Sprintf("测试失败：%s；%s", errMessage, result.Message)
		}
	case modelChannelTestScore:
		result.Category = "passed"
		result.Message = fmt.Sprintf("测试通过（%.2fs）", result.Time)
		if modelAutoDisabled {
			if err := model.EnableModelOnChannel(channel.Id, modelName); err != nil {
				result.Message += "；恢复模型失败：" + err.Error()
			} else {
				result.Recovered = true
				result.Message += "；已恢复模型自动禁用"
			}
		}
		applyModelChannelTestScore(ctx, observation, &result)
	case modelChannelTestDisable:
		reason := errMessage
		if reason == "" {
			reason = "命中自动禁用规则"
		}
		monitor.DisableModelOnChannelWithStatusCode(channel.Id, channel.Name, reason, modelName, -1)
		// monitor 不返回结果，以落库状态为准，避免禁用失败时误报
		var disabledCount int64
		if err := model.DB.Model(&model.Ability{}).
			Where("channel_id = ? AND model = ? AND auto_disabled = ?", channel.Id, modelName, true).
			Count(&disabledCount).Error; err != nil || disabledCount == 0 {
			result.Category = "failed"
			result.Message = fmt.Sprintf("测试失败：%s；命中禁用规则但模型级禁用未生效", errMessage)
			break
		}
		result.Category = "disabled"
		result.Message = fmt.Sprintf("测试失败：%s；已模型级禁用", errMessage)
		if err := model.ClearModelDynamicPriority(channel.Id, modelName); err != nil {
			result.Message += "；清空动态优先级失败：" + err.Error()
		} else {
			cleared := int64(0)
			result.DynamicPriority = &cleared
			result.DynamicPriorityUpdated = true
		}
	case modelChannelTestKeepDisabled:
		result.Category = "failed"
		result.Message = fmt.Sprintf("测试失败：%s；保持模型自动禁用", errMessage)
	case modelChannelTestRecordFailure:
		result.Category = "failed"
		result.Message = "测试失败：" + errMessage
		switch {
		case util.MatchesDisableRule(openaiErr, -1) && channel.MultiKeyInfo.IsMultiKey:
			result.Message += fmt.Sprintf("；命中禁用规则，但多 key 渠道本次只测了 key #%d，不做模型级禁用", keyIndex)
		case util.MatchesDisableRule(openaiErr, -1):
			result.Message += "；命中禁用规则，但该渠道关闭了自动禁用"
		}
		applyModelChannelTestScore(ctx, observation, &result)
	}

	logger.Info(c.Request.Context(), fmt.Sprintf("model channel test: channel #%d (%s) model %s category=%s: %s",
		channel.Id, channel.Name, modelName, result.Category, result.Message))
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": result})
}

// applyModelChannelTestScore 把测试样本纳入评分窗口并写回动态优先级。
// 评分失败只追加提示，不改变测试结论。
func applyModelChannelTestScore(ctx context.Context, observation metrics.AbilityMetric, result *modelChannelTestResult) {
	if observation.ChannelId == 0 {
		// 未实际发出请求（如无可用 key），没有样本可评
		return
	}
	if !config.DynamicPriorityEnabled {
		if observation.Success {
			metrics.RecordAbilityMetric(ctx, observation)
		}
		result.Message += "；未启用动态优先级计算"
		return
	}
	priority, err := updateTestDynamicPriority(ctx, observation)
	if err != nil {
		result.Message += "；动态优先级未更新：" + err.Error()
		logger.Warnf(ctx, "model channel test dynamic priority failed: channel=%d model=%s err=%v",
			observation.ChannelId, observation.Model, err)
		return
	}
	result.DynamicPriority = &priority
	result.DynamicPriorityUpdated = true
	result.Message += fmt.Sprintf("；动态优先级 %d", priority)
	if !config.DynamicPriorityApplyEnabled {
		result.Message += "（尚未启用动态分发）"
	}
}
