package controller

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/middleware"
	"github.com/songquanpeng/one-api/model"
)

func TestChannelAPIEncryptedStorageAndSearch(t *testing.T) {
	r := channelKeyTestRouter(t)
	const plaintext = "demo+key/with=padding&query"
	id := addChannelForKeyResponseTest(t, r, plaintext)
	var stored struct{ Key string }
	if err := model.DB.Table("channels").Select("key").Where("id = ?", id).Take(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Key == plaintext || !strings.HasPrefix(stored.Key, "enc:aesgcm:v1:") {
		t.Fatal("新增接口必须加密落库")
	}
	for _, keyword := range []string{plaintext, stored.Key} {
		response := requestChannelWithoutKeyResponse(t, r, http.MethodGet, "/api/channel/search?keyword="+url.QueryEscape(keyword), nil)
		data := response["data"].(map[string]any)
		list := data["list"].([]any)
		if data["total"] != float64(1) || len(list) != 1 || list[0].(map[string]any)["id"] != float64(id) {
			t.Fatal("输入明文或存储密文都应搜索到渠道，特殊字符必须完整传递")
		}
	}
	response := requestChannelWithoutKeyResponse(t, r, http.MethodPost, "/api/channel/copy/"+strconv.Itoa(id), nil)
	copyID := int(response["data"].(map[string]any)["id"].(float64))
	var copied struct{ Key string }
	if err := model.DB.Table("channels").Select("key").Where("id = ?", copyID).Take(&copied).Error; err != nil {
		t.Fatal(err)
	}
	if copied.Key == plaintext || copied.Key == stored.Key || !strings.HasPrefix(copied.Key, "enc:aesgcm:v1:") {
		t.Fatal("复制渠道必须重新加密，不能持久化明文或复用 nonce")
	}
}

func TestEncryptedChannelRelayAuthorization(t *testing.T) {
	for _, plaintext := range []string{"demo-upstream-key", "demo-upstream-key\ndemo-second-key"} {
		t.Run(strconv.Itoa(len(plaintext)), func(t *testing.T) {
			r := channelKeyTestRouter(t)
			id := addChannelForKeyResponseTest(t, r, plaintext)
			channel, err := model.GetChannelById(id, true)
			if err != nil {
				t.Fatal(err)
			}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			middleware.SetupContextForSelectedChannel(c, channel, "test-model")
			actual := c.GetString("actual_key")
			if actual != "demo-upstream-key" && actual != "demo-second-key" {
				t.Fatal("转发必须选择解密后的明文 Key")
			}
			if c.Request.Header.Get("Authorization") != "Bearer "+actual {
				t.Fatal("上游 Authorization 必须使用明文 Key")
			}
		})
	}
}
