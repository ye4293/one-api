package controller

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/model"
	"github.com/songquanpeng/one-api/relay/util"
)

func TestRedactChannelKeyError(t *testing.T) {
	const key = "synthetic+/=&% key"
	cause := errors.New("simulated transport failure")
	for _, value := range []string{key, url.QueryEscape(key), url.PathEscape(key)} {
		original := fmt.Errorf("请求失败: %w", &url.Error{Op: "Get", URL: "https://example.com/models?key=" + value, Err: cause})
		got := redactChannelKeyError(original, key)
		if strings.Contains(got.Error(), value) || !strings.Contains(got.Error(), "***REDACTED***") {
			t.Fatal("错误信息中的密钥原文或 URL 编码未被脱敏")
		}
		var urlErr *url.Error
		if !errors.Is(got, cause) || !errors.As(got, &urlErr) {
			t.Fatal("脱敏必须保留错误链")
		}
		if !strings.Contains(got.Error(), "example.com/models") || !strings.Contains(got.Error(), cause.Error()) {
			t.Fatal("脱敏应保留地址和错误原因")
		}
	}
	if redactChannelKeyError(nil, key) != nil || redactChannelKeyError(cause, key) != cause || redactChannelKeyError(cause, "") != cause {
		t.Fatal("无密钥的错误应保持不变")
	}
}

func TestChannelKeyQueryAPIResponses(t *testing.T) {
	for _, key := range []string{"synthetic-channel-secret", "synthetic+/=&% key"} {
		for _, endpoint := range []struct {
			name, method, path string
			channelType        int
		}{
			{"余额查询", http.MethodGet, "/api/channel/update_balance/1", common.ChannelTypeOpenAISB},
			{"已有渠道模型", http.MethodGet, "/api/channel/fetch_models/1", common.ChannelTypeVertexAI},
			{"新渠道模型", http.MethodPost, "/api/channel/fetch_models", common.ChannelTypeVertexAI},
		} {
			for _, failure := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%d/failure=%t", endpoint.name, len(key), failure), func(t *testing.T) {
					r := channelKeyTestRouter(t)
					r.GET("/api/channel/update_balance/:id", UpdateChannelBalance)
					r.GET("/api/channel/fetch_models/:id", FetchUpstreamModels)
					r.POST("/api/channel/fetch_models", FetchModels)
					channel := model.Channel{Id: 1, Type: endpoint.channelType, Key: key, Config: `{"vertex_key_type":"api_key"}`}
					if err := model.DB.Create(&channel).Error; err != nil {
						t.Fatal(err)
					}
					calls := 0
					transport := responseStreamTransport(func(req *http.Request) (*http.Response, error) {
						calls++
						var body string
						if endpoint.channelType == common.ChannelTypeOpenAISB {
							if req.URL.Query().Get("api_key") != key || req.Header.Get("Authorization") != "Bearer "+key {
								t.Fatal("余额查询必须携带完整鉴权密钥")
							}
							body = `{"data":{"credit":"12.5"}}`
						} else {
							if req.URL.Query().Get("key") != key {
								t.Fatal("模型查询及分页必须携带完整鉴权密钥")
							}
							if calls == 1 {
								body = `{"models":[{"name":"models/gemini-first"}],"nextPageToken":"next-page"}`
							} else {
								if req.URL.Query().Get("pageToken") != "next-page" {
									t.Fatal("分页参数未保留")
								}
								body = `{"models":[{"name":"models/gemini-second"}]}`
							}
						}
						if failure {
							return nil, errors.New("simulated transport failure")
						}
						return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
					})
					oldTransport, oldClient := http.DefaultTransport, util.HTTPClient
					http.DefaultTransport, util.HTTPClient = transport, &http.Client{Transport: transport}
					t.Cleanup(func() { http.DefaultTransport, util.HTTPClient = oldTransport, oldClient })
					requestBody, err := json.Marshal(map[string]any{"type": endpoint.channelType, "key": key, "config": channel.Config})
					if err != nil {
						t.Fatal(err)
					}
					req := httptest.NewRequest(endpoint.method, endpoint.path, strings.NewReader(string(requestBody)))
					req.Header.Set("Content-Type", "application/json")
					w := httptest.NewRecorder()
					r.ServeHTTP(w, req)
					var response struct {
						Success bool     `json:"success"`
						Message string   `json:"message"`
						Balance float64  `json:"balance"`
						Data    []string `json:"data"`
					}
					if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
						t.Fatal(err)
					}
					if w.Code != http.StatusOK || response.Success == failure || calls == 0 {
						t.Fatalf("接口结果不符合预期: status=%d, success=%t, calls=%d", w.Code, response.Success, calls)
					}
					if failure {
						for _, value := range []string{key, url.QueryEscape(key), url.PathEscape(key)} {
							if strings.Contains(response.Message, value) {
								t.Fatal("接口错误响应仍回带 API key")
							}
						}
						if !strings.Contains(response.Message, "simulated transport failure") || !strings.Contains(response.Message, "***REDACTED***") {
							t.Fatal("错误响应应保留原因并移除密钥")
						}
					} else if endpoint.channelType == common.ChannelTypeOpenAISB {
						if response.Balance != 12.5 {
							t.Fatal("余额返回不正确")
						}
					} else if calls != 2 || strings.Join(response.Data, ",") != "gemini-first,gemini-second" {
						t.Fatal("模型查询分页结果不正确")
					}
					saved, err := model.GetChannelById(1, true)
					if err != nil || saved.Key != key {
						t.Fatal("查询不能更改数据库中的密钥")
					}
				})
			}
		}
	}
}
