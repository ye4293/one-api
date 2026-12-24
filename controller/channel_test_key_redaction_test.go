package controller

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/metrics"
	"github.com/songquanpeng/one-api/model"
	"github.com/songquanpeng/one-api/relay/util"
)

type failingRoundTrip func(*http.Request) (*http.Response, error)

func (f failingRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

// 渠道测试接口免 step-up 后，错误文本中的 key（Vertex API key 模式拼在 URL 查询参数里）必须脱敏。
func TestChannelTestErrorRedactsKey(t *testing.T) {
	setupTestPriority(t)
	const key = "synthetic-vertex-test-key"
	baseURL := "https://vertex.example.com"
	channel := model.Channel{
		Id:      1,
		Type:    common.ChannelTypeVertexAI,
		Key:     key,
		Models:  "gemini-test",
		Config:  `{"vertex_key_type":"api_key"}`,
		BaseURL: &baseURL,
	}
	if err := model.DB.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	oldClient := util.HTTPClient
	util.HTTPClient = &http.Client{Transport: failingRoundTrip(func(req *http.Request) (*http.Response, error) {
		return nil, &url.Error{Op: req.Method, URL: req.URL.String(), Err: errors.New("simulated transport failure")}
	})}
	t.Cleanup(func() { util.HTTPClient = oldClient })

	var observation metrics.AbilityMetric
	err, _, _, _ := testChannelWithObservation(&channel, "gemini-test", false, &observation)
	if err == nil {
		t.Fatal("模拟传输失败应返回错误")
	}
	for _, value := range []string{key, url.QueryEscape(key)} {
		if strings.Contains(err.Error(), value) {
			t.Fatalf("测试错误 - 仍包含明文 key: %s", err.Error())
		}
	}
	if !strings.Contains(err.Error(), "***REDACTED***") || !strings.Contains(err.Error(), "simulated transport failure") {
		t.Fatalf("错误应保留原因并脱敏 key，实际: %s", err.Error())
	}

	// 通过 HTTP handler 返回给前端的 message 同样不得包含 key。
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/channel/test/1", strings.NewReader(`{"model":"gemini-test"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Params = gin.Params{{Key: "id", Value: "1"}}
	TestChannel(c)
	if strings.Contains(w.Body.String(), key) || !strings.Contains(w.Body.String(), "***REDACTED***") {
		t.Fatalf("接口响应不得回带明文 key，实际: %s", w.Body.String())
	}
}
