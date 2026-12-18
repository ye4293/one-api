package model

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/config"
)

func TestChannelJSONKeepsKeyWriteOnly(t *testing.T) {
	var request struct {
		Channel
		KeySelectionMode int `json:"key_selection_mode"`
	}
	if err := json.Unmarshal([]byte(`{"id":1,"name":"测试渠道","key":"private-channel-secret","key_selection_mode":1}`), &request); err != nil {
		t.Fatal(err)
	}
	if request.Key != "private-channel-secret" || request.KeySelectionMode != 1 {
		t.Fatal("渠道密钥和外层配置必须仍能绑定到请求")
	}
	channel := request.Channel
	for name, value := range map[string]any{
		"值": channel, "指针": &channel,
		"值列表": []Channel{channel}, "指针列表": []*Channel{&channel},
		"响应": map[string]any{"data": &channel},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), `"key":`) || strings.Contains(string(data), channel.Key) {
				t.Fatal("渠道 JSON 不得包含 key 字段或明文密钥")
			}
			if !strings.Contains(string(data), `"name":"测试渠道"`) {
				t.Fatal("非密钥字段必须正常返回")
			}
		})
	}
	if channel.Key != request.Key {
		t.Fatal("序列化不得修改服务端持有的密钥")
	}
}

func TestChannelManagementQueriesOmitKey(t *testing.T) {
	oldKey := config.ChannelKeyEncryptionKey
	config.ChannelKeyEncryptionKey = "0123456789abcdef0123456789abcdef"
	t.Cleanup(func() { config.ChannelKeyEncryptionKey = oldKey })
	setupChannelFilterDB(t)
	channel := Channel{
		Name: "查询测试", Key: "private-key-one\nprivate-key-two", Type: common.ChannelTypeOpenAI,
		MultiKeyInfo: MultiKeyInfo{
			IsMultiKey:    true,
			KeyStatusList: map[int]int{0: common.ChannelStatusEnabled, 1: common.ChannelStatusManuallyDisabled},
		},
	}
	if err := DB.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	channels, total, err := GetChannelsAndCount(1, 10)
	if err != nil || total != 1 || len(channels) != 1 {
		t.Fatalf("渠道列表查询失败: total=%d, err=%v", total, err)
	}
	if channels[0].Key != "" || channels[0].MultiKeyInfo.KeyCount != 2 || channels[0].MultiKeyInfo.EnabledKeyCount != 1 {
		t.Fatal("列表应排除密钥并保留正确的多密钥统计")
	}
	channels, total, _, err = SearchChannelsAndCount(channel.Name, nil, nil, 1, 10)
	if err != nil || total != 1 || len(channels) != 1 {
		t.Fatalf("渠道搜索失败: total=%d, err=%v", total, err)
	}
	if channels[0].Key != "" || channels[0].MultiKeyInfo.KeyCount != 2 || channels[0].MultiKeyInfo.EnabledKeyCount != 1 {
		t.Fatal("搜索应排除密钥并保留正确的多密钥统计")
	}
	public, err := GetChannelById(channel.Id, false)
	if err != nil || public.Key != "" {
		t.Fatalf("管理详情不应读取密钥: %v", err)
	}
	internal, err := GetChannelById(channel.Id, true)
	if err != nil || internal.Key != channel.Key {
		t.Fatalf("内部鉴权仍应能读取原始密钥: %v", err)
	}
	key, _, err := internal.GetNextAvailableKey()
	if err != nil || key != "private-key-one" {
		t.Fatalf("内部密钥选择必须保留可用的原始密钥: %v", err)
	}
}
