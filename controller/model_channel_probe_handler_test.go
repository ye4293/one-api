package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/model"
)

func TestDecideModelChannelTestAction(t *testing.T) {
	base := modelChannelTestInput{ChannelEnabled: true, AutoDisableAllowed: true}
	for _, tc := range []struct {
		name string
		edit func(*modelChannelTestInput)
		want modelChannelTestAction
	}{
		{"通过", func(in *modelChannelTestInput) { in.Passed = true }, modelChannelTestScore},
		{"通过且模型已禁用", func(in *modelChannelTestInput) { in.Passed, in.ModelAutoDisabled = true, true }, modelChannelTestScore},
		{"命中规则", func(in *modelChannelTestInput) { in.MatchesRule = true }, modelChannelTestDisable},
		{"命中规则且模型已禁用", func(in *modelChannelTestInput) { in.MatchesRule, in.ModelAutoDisabled = true, true }, modelChannelTestDisable},
		{"命中规则但多key", func(in *modelChannelTestInput) { in.MatchesRule, in.MultiKey = true, true }, modelChannelTestRecordFailure},
		{"命中规则但关闭自动禁用", func(in *modelChannelTestInput) { in.MatchesRule, in.AutoDisableAllowed = true, false }, modelChannelTestRecordFailure},
		{"未命中规则", func(in *modelChannelTestInput) {}, modelChannelTestRecordFailure},
		{"未命中规则且模型已禁用", func(in *modelChannelTestInput) { in.ModelAutoDisabled = true }, modelChannelTestKeepDisabled},
		{"渠道禁用时通过", func(in *modelChannelTestInput) { in.ChannelEnabled, in.Passed = false, true }, modelChannelTestSkip},
		{"渠道禁用时命中规则", func(in *modelChannelTestInput) { in.ChannelEnabled, in.MatchesRule = false, true }, modelChannelTestSkip},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := base
			tc.edit(&in)
			if got := decideModelChannelTestAction(in); got != tc.want {
				t.Fatalf("动作不符合预期：got=%d want=%d", got, tc.want)
			}
		})
	}
}

const (
	probeOKBody      = `{"choices":[{"message":{"role":"assistant","content":"ok"}}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`
	probeBadKeyBody  = `{"error":{"message":"Incorrect API key provided","type":"invalid_request_error","code":"invalid_api_key"}}`
	probeUpstreamErr = `{"error":{"message":"upstream unavailable","type":"server_error"}}`
)

// setupModelChannelProbe 在评分环境之上补齐 LOG_DB：模型级禁用会即刻做整渠道级联判定，需读 model_metrics。
func setupModelChannelProbe(t *testing.T) {
	t.Helper()
	setupTestPriority(t)
	oldLog := model.LOG_DB
	model.LOG_DB = model.DB
	t.Cleanup(func() { model.LOG_DB = oldLog })
	if err := model.DB.AutoMigrate(&model.ModelMetrics{}); err != nil {
		t.Fatal(err)
	}
}

func runModelChannelTestHandler(t *testing.T, modelName string) modelChannelTestResult {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/channel/model_channel_test",
		strings.NewReader(`{"channel_id":1,"model":"`+modelName+`"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	TestModelChannel(c)
	var resp struct {
		Success bool                   `json:"success"`
		Message string                 `json:"message"`
		Data    modelChannelTestResult `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil || !resp.Success {
		t.Fatalf("接口响应异常：%s，错误：%v", w.Body.String(), err)
	}
	return resp.Data
}

func loadProbeAbility(t *testing.T, modelName string) model.Ability {
	t.Helper()
	var ability model.Ability
	if err := model.DB.Where("channel_id = ? AND model = ?", 1, modelName).First(&ability).Error; err != nil {
		t.Fatal(err)
	}
	return ability
}

func TestModelChannelTestHandler(t *testing.T) {
	const modelName = "gpt-test"
	for _, tc := range []struct {
		name   string
		status int
		body   string
		// 测试前对渠道/能力的额外设置
		prepare func(t *testing.T)
		check   func(t *testing.T, result modelChannelTestResult, ability model.Ability)
	}{
		{
			name: "通过并评分", status: 200, body: probeOKBody,
			check: func(t *testing.T, r modelChannelTestResult, a model.Ability) {
				if r.Category != "passed" || !r.TestPassed || r.Recovered || !r.DynamicPriorityUpdated || r.DynamicPriority == nil || *r.DynamicPriority <= 0 {
					t.Fatalf("结果不符合预期：%+v", r)
				}
				if a.DynamicPriority == nil || *a.DynamicPriority != *r.DynamicPriority {
					t.Fatalf("动态优先级未落库：%+v", a)
				}
			},
		},
		{
			name: "通过并恢复模型自动禁用", status: 200, body: probeOKBody,
			prepare: func(t *testing.T) {
				if err := model.AutoDisableModelOnChannel(1, modelName, "旧故障"); err != nil {
					t.Fatal(err)
				}
			},
			check: func(t *testing.T, r modelChannelTestResult, a model.Ability) {
				if r.Category != "passed" || !r.Recovered || !r.DynamicPriorityUpdated {
					t.Fatalf("结果不符合预期：%+v", r)
				}
				if !a.Enabled || a.AutoDisabled || a.DynamicPriority == nil || *a.DynamicPriority <= 0 {
					t.Fatalf("模型未恢复或未评分：%+v", a)
				}
			},
		},
		{
			name: "命中禁用规则则禁用并清空动态优先级", status: 401, body: probeBadKeyBody,
			check: func(t *testing.T, r modelChannelTestResult, a model.Ability) {
				if r.Category != "disabled" || r.TestPassed || r.DynamicPriority == nil || *r.DynamicPriority != 0 {
					t.Fatalf("结果不符合预期：%+v", r)
				}
				if a.Enabled || !a.AutoDisabled || a.DynamicPriority == nil || *a.DynamicPriority != 0 {
					t.Fatalf("模型未被禁用或动态优先级未清空：%+v", a)
				}
			},
		},
		{
			name: "未命中规则只记失败不禁用", status: 503, body: probeUpstreamErr,
			check: func(t *testing.T, r modelChannelTestResult, a model.Ability) {
				if r.Category != "failed" || r.TestPassed || !r.DynamicPriorityUpdated {
					t.Fatalf("结果不符合预期：%+v", r)
				}
				if !a.Enabled || a.AutoDisabled {
					t.Fatalf("临时故障不应禁用模型：%+v", a)
				}
			},
		},
		{
			name: "渠道关闭自动禁用时不禁用", status: 401, body: probeBadKeyBody,
			prepare: func(t *testing.T) {
				if err := model.DB.Model(&model.Channel{}).Where("id = ?", 1).Update("auto_disabled", false).Error; err != nil {
					t.Fatal(err)
				}
			},
			check: func(t *testing.T, r modelChannelTestResult, a model.Ability) {
				if r.Category != "failed" || !strings.Contains(r.Message, "关闭了自动禁用") {
					t.Fatalf("结果不符合预期：%+v", r)
				}
				if !a.Enabled || a.AutoDisabled {
					t.Fatalf("不应禁用模型：%+v", a)
				}
			},
		},
		{
			name: "渠道手动禁用时只测不改", status: 401, body: probeBadKeyBody,
			prepare: func(t *testing.T) {
				if err := model.DB.Model(&model.Channel{}).Where("id = ?", 1).Update("status", common.ChannelStatusManuallyDisabled).Error; err != nil {
					t.Fatal(err)
				}
				if err := model.DB.Model(&model.Ability{}).Where("channel_id = ?", 1).Update("enabled", false).Error; err != nil {
					t.Fatal(err)
				}
			},
			check: func(t *testing.T, r modelChannelTestResult, a model.Ability) {
				if r.Category != "skipped" || r.DynamicPriorityUpdated {
					t.Fatalf("结果不符合预期：%+v", r)
				}
				if a.AutoDisabled || a.DynamicPriority == nil || *a.DynamicPriority != 50 {
					t.Fatalf("渠道禁用时不应改动模型状态：%+v", a)
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupModelChannelProbe(t)
			seedTestPriorityChannel(t, modelName, func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			if err := model.DB.Model(&model.Ability{}).Where("channel_id = ?", 1).Update("dynamic_priority", 50).Error; err != nil {
				t.Fatal(err)
			}
			if tc.prepare != nil {
				tc.prepare(t)
			}
			result := runModelChannelTestHandler(t, modelName)
			tc.check(t, result, loadProbeAbility(t, modelName))
		})
	}
}

func TestModelChannelTestRejectsUnknownModel(t *testing.T) {
	setupModelChannelProbe(t)
	seedTestPriorityChannel(t, "gpt-test", func(w http.ResponseWriter, _ *http.Request) {
		t.Error("未配置的模型不应请求上游")
	})
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/channel/model_channel_test",
		strings.NewReader(`{"channel_id":1,"model":"not-exist"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	TestModelChannel(c)
	if !strings.Contains(w.Body.String(), `"success":false`) {
		t.Fatalf("未配置模型应返回失败：%s", w.Body.String())
	}
}
