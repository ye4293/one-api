package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/model"
)

func channelKeyTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	setupRetryPolicyDB(t, false)
	r := gin.New()
	r.GET("/api/channel/", GetAllChannels)
	r.GET("/api/channel/search", SearchChannels)
	r.GET("/api/channel/:id", GetChannel)
	r.GET("/api/channel/:id/keys/details", GetChannelKeyDetails)
	r.GET("/api/channel/:id/keys/health", GetChannelKeyHealthStatus)
	r.POST("/api/channel/", AddChannel)
	r.PUT("/api/channel/", UpdateChannel)
	r.POST("/api/channel/copy/:id", CopyChannel)
	return r
}

func assertChannelResponseHasNoKey(t *testing.T, value any) {
	t.Helper()
	switch v := value.(type) {
	case map[string]any:
		for name, child := range v {
			if name == "key" {
				t.Fatal("响应不应包含 key 字段，包括空值和掩码")
			}
			assertChannelResponseHasNoKey(t, child)
		}
	case []any:
		for _, child := range v {
			assertChannelResponseHasNoKey(t, child)
		}
	}
}

func requestChannelWithoutKeyResponse(t *testing.T, r http.Handler, method, path string, body map[string]any) map[string]any {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(string(data)))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var response map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("响应不是 JSON: %v", err)
	}
	if w.Code != http.StatusOK || response["success"] != true {
		t.Fatalf("接口调用失败: status=%d, message=%v", w.Code, response["message"])
	}
	assertChannelResponseHasNoKey(t, response)
	return response
}

func addChannelForKeyResponseTest(t *testing.T, r http.Handler, key string) int {
	t.Helper()
	response := requestChannelWithoutKeyResponse(t, r, http.MethodPost, "/api/channel/", map[string]any{
		"name": "测试渠道", "type": common.ChannelTypeOpenAI, "key": key,
		"models": "test-model", "group": "default", "key_selection_mode": 1,
	})
	id := int(response["channel_id"].(float64))
	channel, err := model.GetChannelById(id, true)
	if err != nil || channel.Key != key {
		t.Fatalf("新增接口必须正常保存密钥: %v", err)
	}
	if channel.MultiKeyInfo.IsMultiKey && channel.MultiKeyInfo.KeySelectionMode != model.KeySelectionRandom {
		t.Fatal("新增接口必须正常绑定外层多密钥配置")
	}
	return id
}

func TestChannelAPIResponsesDoNotExposeKeys(t *testing.T) {
	for _, key := range []string{"shortkey", "private-channel-secret-long", "shortkey\nprivate-channel-secret-long"} {
		t.Run(strconv.Itoa(len(key)), func(t *testing.T) {
			r := channelKeyTestRouter(t)
			id := addChannelForKeyResponseTest(t, r, key)
			path := "/api/channel/" + strconv.Itoa(id)
			for _, request := range []struct {
				method string
				path   string
				body   map[string]any
			}{
				{http.MethodGet, "/api/channel/?page=1&pagesize=10", nil},
				{http.MethodGet, "/api/channel/search?keyword=" + strconv.Itoa(id), nil},
				{http.MethodGet, path, nil},
				{http.MethodPut, "/api/channel/", map[string]any{"id": id, "name": "修改名称"}},
				{http.MethodGet, path + "/keys/details", nil},
				{http.MethodGet, path + "/keys/health", nil},
			} {
				t.Run(request.method+request.path, func(t *testing.T) {
					response := requestChannelWithoutKeyResponse(t, r, request.method, request.path, request.body)
					data, err := json.Marshal(response)
					if err != nil {
						t.Fatal(err)
					}
					for _, secret := range strings.Split(key, "\n") {
						if strings.Contains(string(data), secret) {
							t.Fatal("响应仍包含明文密钥")
						}
					}
					if strings.HasSuffix(request.path, "/keys/details") {
						details := response["data"].(map[string]any)
						keys := details["keys"].([]any)
						if len(keys) != len(strings.Split(key, "\n")) || keys[0].(map[string]any)["index"] != float64(0) {
							t.Fatal("密钥管理应保留数量和索引")
						}
					}
				})
			}
			response := requestChannelWithoutKeyResponse(t, r, http.MethodPost, "/api/channel/copy/"+strconv.Itoa(id), nil)
			copyID := int(response["data"].(map[string]any)["id"].(float64))
			for _, channelID := range []int{id, copyID} {
				channel, err := model.GetChannelById(channelID, true)
				if err != nil || channel.Key != key {
					t.Fatalf("查询、普通更新和复制必须保留内部密钥: %v", err)
				}
			}
		})
	}
}

func TestChannelUpdateKeyWithoutReadback(t *testing.T) {
	for _, original := range []string{"private-original-key", "private-original-key\nshortkey"} {
		for _, update := range []struct {
			name    string
			key     any
			include bool
			want    string
		}{
			{name: "省略", want: original},
			{name: "空字符串", key: "", include: true, want: original},
			{name: "空白", key: " \n\t", include: true, want: original},
			{name: "null", key: nil, include: true, want: original},
			{name: "替换", key: "private-new-key", include: true, want: "private-new-key"},
		} {
			t.Run(strconv.Itoa(len(original))+update.name, func(t *testing.T) {
				r := channelKeyTestRouter(t)
				id := addChannelForKeyResponseTest(t, r, original)
				body := map[string]any{"id": id, "name": "更新后的名称"}
				if update.include {
					body["key"] = update.key
				}
				requestChannelWithoutKeyResponse(t, r, http.MethodPut, "/api/channel/", body)
				channel, err := model.GetChannelById(id, true)
				if err != nil || channel.Key != update.want || channel.Name != "更新后的名称" {
					t.Fatalf("无密钥回显时的配置更新不符合预期: %v", err)
				}
			})
		}
	}
	t.Run("多密钥追加", func(t *testing.T) {
		r := channelKeyTestRouter(t)
		original := "private-original-key\nshortkey"
		id := addChannelForKeyResponseTest(t, r, original)
		requestChannelWithoutKeyResponse(t, r, http.MethodPut, "/api/channel/", map[string]any{
			"id": id, "key": "private-appended-key", "batch_import_mode": 1,
		})
		channel, err := model.GetChannelById(id, true)
		if err != nil || channel.Key != original+"\nprivate-appended-key" || channel.MultiKeyInfo.KeyCount != 3 {
			t.Fatalf("多密钥追加必须继续工作: %v", err)
		}
	})
}
