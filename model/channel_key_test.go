package model

import (
	"encoding/base64"
	"fmt"
	"strings"
	"testing"

	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/aesgcm"
	"github.com/songquanpeng/one-api/common/config"
)

const channelKeyTestMaster = "0123456789abcdef0123456789abcdef"

func setupChannelKeyDB(t *testing.T) {
	t.Helper()
	setupCircuitDB(t)
	oldKey := config.ChannelKeyEncryptionKey
	config.ChannelKeyEncryptionKey = channelKeyTestMaster
	t.Cleanup(func() { config.ChannelKeyEncryptionKey = oldKey })
}

func storedChannelKey(t *testing.T, id int) string {
	t.Helper()
	var row struct{ Key string }
	if err := DB.Table("channels").Select("key").Where("id = ?", id).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	return row.Key
}

func assertEncryptedChannelKey(t *testing.T, id int, plaintext string) string {
	t.Helper()
	stored := storedChannelKey(t, id)
	if !strings.HasPrefix(stored, channelKeyEncryptionPrefix) || stored == plaintext {
		t.Fatal("数据库必须保存带版本标识的密文")
	}
	decoded, err := aesgcm.Decrypt(strings.TrimPrefix(stored, channelKeyEncryptionPrefix), channelKeyTestMaster)
	if err != nil || decoded != plaintext {
		t.Fatalf("必须使用现有 AES-GCM 工具可解密的格式: %v", err)
	}
	channel, err := GetChannelById(id, true)
	if err != nil || channel.Key != plaintext {
		t.Fatalf("业务层必须读取到原始明文: %v", err)
	}
	return stored
}

func TestChannelKeyEncryptedPersistence(t *testing.T) {
	setupChannelKeyDB(t)
	for _, plaintext := range []string{
		"demo-key+with/special=characters&query",
		"demo-key-one\ndemo-key-two",
		`{"type":"service_account","private_key":"demo\nkey"}`,
		`["demo-key-one","demo-key-two"]`,
		"  测试密钥\r\n ",
		channelKeyEncryptionPrefix + "literal-plaintext",
	} {
		channel := Channel{Key: plaintext, Models: "demo-model", Group: "default"}
		if err := channel.Insert(); err != nil {
			t.Fatal(err)
		}
		if channel.Key != plaintext {
			t.Fatal("插入不应把内存 Key 变成密文")
		}
		first := assertEncryptedChannelKey(t, channel.Id, plaintext)
		if err := channel.Update(); err != nil {
			t.Fatal(err)
		}
		second := assertEncryptedChannelKey(t, channel.Id, plaintext)
		if first == second {
			t.Fatal("重新写入必须使用随机 nonce，不应双重加密")
		}
		// 省略 Key 的结构体更新和状态更新不能清空或重新加密密钥。
		if err := DB.Model(&Channel{Id: channel.Id}).Updates(Channel{Name: "renamed"}).Error; err != nil {
			t.Fatal(err)
		}
		if err := DB.Model(&channel).Update("status", common.ChannelStatusManuallyDisabled).Error; err != nil {
			t.Fatal(err)
		}
		if storedChannelKey(t, channel.Id) != second {
			t.Fatal("无关字段更新不得改写密钥")
		}
		channel.Key = "demo-replacement"
		if err := DB.Save(&channel).Error; err != nil {
			t.Fatal(err)
		}
		assertEncryptedChannelKey(t, channel.Id, channel.Key)
	}
	batch := []Channel{{Key: "batch-one"}, {Key: "batch-two"}}
	if err := BatchInsertChannels(batch); err != nil {
		t.Fatal(err)
	}
	for _, channel := range batch {
		assertEncryptedChannelKey(t, channel.Id, channel.Key)
	}
}

func TestChannelKeyLegacyAndMissingConfiguration(t *testing.T) {
	setupChannelKeyDB(t)
	// 原始 SQL 写入模拟升级前已有的数据。
	if err := DB.Table("channels").Create(map[string]interface{}{"id": 1, "key": "legacy-plaintext"}).Error; err != nil {
		t.Fatal(err)
	}
	config.ChannelKeyEncryptionKey = ""
	channel, err := GetChannelById(1, true)
	if err != nil || channel.Key != "legacy-plaintext" {
		t.Fatalf("没有主密钥时仍应能使用历史明文: %v", err)
	}
	for _, key := range []string{"", "too-short", strings.Repeat("x", 33)} {
		config.ChannelKeyEncryptionKey = key
		if err := channel.Update(); err == nil {
			t.Fatal("主密钥缺失或非法时必须拒绝明文落库")
		}
		if storedChannelKey(t, 1) != "legacy-plaintext" {
			t.Fatal("失败的更新必须保留原值")
		}
		if err := (&Channel{Key: "new-key"}).Insert(); err == nil {
			t.Fatal("主密钥非法时必须拒绝新增带 Key 的渠道")
		}
	}
	config.ChannelKeyEncryptionKey = ""
	empty := Channel{}
	if err := DB.Create(&empty).Error; err != nil || storedChannelKey(t, empty.Id) != "" {
		t.Fatalf("空 Key 应保持为空: %v", err)
	}
	config.ChannelKeyEncryptionKey = channelKeyTestMaster
	if err := channel.Update(); err != nil {
		t.Fatal(err)
	}
	assertEncryptedChannelKey(t, 1, "legacy-plaintext")
}

func TestChannelKeyRejectsInvalidCiphertext(t *testing.T) {
	setupChannelKeyDB(t)
	channel := Channel{Key: "demo-secret"}
	if err := DB.Create(&channel).Error; err != nil {
		t.Fatal(err)
	}
	valid := storedChannelKey(t, channel.Id)
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(valid, channelKeyEncryptionPrefix))
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 1
	for name, tc := range map[string]struct{ stored, master string }{
		"篡改":    {channelKeyEncryptionPrefix + base64.StdEncoding.EncodeToString(raw), channelKeyTestMaster},
		"损坏":    {channelKeyEncryptionPrefix + "invalid!", channelKeyTestMaster},
		"空密文":   {channelKeyEncryptionPrefix, channelKeyTestMaster},
		"未知版本":  {channelKeyEncryptionMarker + "v2:data", channelKeyTestMaster},
		"错误主密钥": {valid, strings.Repeat("x", 32)},
		"缺少主密钥": {valid, ""},
	} {
		t.Run(name, func(t *testing.T) {
			config.ChannelKeyEncryptionKey = tc.master
			if err := DB.Table("channels").Where("id = ?", channel.Id).Update("key", tc.stored).Error; err != nil {
				t.Fatal(err)
			}
			loaded := Channel{Id: channel.Id, Key: "stale-key"}
			err := DB.First(&loaded).Error
			if err == nil || loaded.Key != "" {
				t.Fatal("读取失败必须报错且清空 Key，不得回退使用密文")
			}
			if !strings.Contains(err.Error(), fmt.Sprintf("channel_id=%d", channel.Id)) || strings.Contains(err.Error(), "demo-secret") || strings.Contains(err.Error(), tc.stored) {
				t.Fatal("解密错误必须含渠道 ID，且不应含密钥")
			}
			public, err := GetChannelById(channel.Id, false)
			if err != nil || public.Key != "" {
				t.Fatalf("不读取 Key 的管理查询应仍然可用: %v", err)
			}
		})
	}
}

func TestChannelKeySearchMixedStorage(t *testing.T) {
	setupChannelKeyDB(t)
	keyword := "demo+secret/with=padding&query"
	fixtures := []Channel{
		{Id: 1, Name: "legacy", Key: keyword, Type: 1},
		{Id: 2, Name: "encrypted-one", Key: keyword, Type: 1},
		{Id: 3, Name: "encrypted-two", Key: keyword, Type: 2},
		{Id: 4, Name: "disabled", Key: keyword, Type: 1, Status: common.ChannelStatusManuallyDisabled},
		{Id: 5, Name: keyword, Key: "different-key", Type: 3},
	}
	if err := DB.Create(&fixtures).Error; err != nil {
		t.Fatal(err)
	}
	if err := DB.Table("channels").Where("id = ?", 1).Update("key", keyword).Error; err != nil {
		t.Fatal(err)
	}
	if storedChannelKey(t, 2) == storedChannelKey(t, 3) {
		t.Fatal("相同 Key 的存储密文应不同")
	}
	status, channelType := common.ChannelStatusEnabled, 1
	for _, tc := range []struct {
		keyword             string
		status, channelType *int
		page, size          int
		wantTotal           int64
		wantID              int
	}{
		{keyword, nil, nil, 2, 2, 5, 3},
		{keyword, &status, &channelType, 2, 1, 2, 1},
		{storedChannelKey(t, 2), nil, nil, 1, 10, 1, 2},
		{"encrypted-one", nil, nil, 1, 10, 1, 2},
		{"3", nil, nil, 1, 10, 1, 3},
		{"unmatched-key", nil, nil, 1, 10, 0, 0},
	} {
		channels, total, counts, err := SearchChannelsAndCount(tc.keyword, tc.status, tc.channelType, tc.page, tc.size)
		if err != nil || total != tc.wantTotal {
			t.Fatalf("混合存储搜索或分页总数错误: total=%d, err=%v", total, err)
		}
		if total > 0 && (len(channels) == 0 || channels[0].Id != tc.wantID) {
			t.Fatal("搜索分页顺序错误")
		}
		if tc.channelType != nil && (counts[1] != 2 || counts[2] != 1 || counts[3] != 1) {
			t.Fatalf("类型统计应包含其它类型且服从状态筛选: %v", counts)
		}
		for _, channel := range channels {
			if channel.Key != "" {
				t.Fatal("搜索结果不应加载或回显 Key")
			}
		}
	}
}

func TestChannelKeySearchAcrossBatches(t *testing.T) {
	setupChannelKeyDB(t)
	channels := make([]Channel, 205)
	for i := range channels {
		channels[i] = Channel{Name: "batch", Key: "other-key"}
	}
	channels[204].Key = "last-batch-key"
	if err := BatchInsertChannels(channels); err != nil {
		t.Fatal(err)
	}
	matched, total, _, err := SearchChannelsAndCount("last-batch-key", nil, nil, 1, 10)
	if err != nil || total != 1 || len(matched) != 1 || matched[0].Id != channels[204].Id {
		t.Fatalf("搜索不能遗漏第二批记录: %v", err)
	}
}

func TestEncryptedChannelMultiKeyAndCache(t *testing.T) {
	setupChannelKeyDB(t)
	channel := Channel{Key: "first-key\nsecond-key", Type: common.ChannelTypeOpenAI, Models: "demo", Group: "default",
		MultiKeyInfo: MultiKeyInfo{IsMultiKey: true, KeyCount: 2}}
	if err := channel.Insert(); err != nil {
		t.Fatal(err)
	}
	loaded, err := GetChannelById(channel.Id, true)
	if err != nil {
		t.Fatal(err)
	}
	if key, err := loaded.GetKeyByIndex(1); err != nil || key != "second-key" {
		t.Fatalf("多 Key 选择必须先解密: %v", err)
	}
	if err := loaded.BatchImportKeys([]string{"third-key"}, BatchImportAppend); err != nil {
		t.Fatal(err)
	}
	assertEncryptedChannelKey(t, channel.Id, "first-key\nsecond-key\nthird-key")
	if err := loaded.ToggleKeyStatus(1, false); err != nil {
		t.Fatal(err)
	}
	if err := loaded.DeleteDisabledKeys(); err != nil {
		t.Fatal(err)
	}
	assertEncryptedChannelKey(t, channel.Id, "first-key\nthird-key")
	selected, err := GetRandomSatisfiedChannel("default", "demo")
	if err != nil || selected.Key != "first-key\nthird-key" {
		t.Fatalf("联表选渠道必须解密 Key: %v", err)
	}
	for _, load := range []func() ([]*Channel, error){
		func() ([]*Channel, error) { return GetAllChannels(0, 0, "all") },
		func() ([]*Channel, error) { return GetAllChannelsForTest(0, 0, "all", "", nil, nil) },
	} {
		channels, err := load()
		if err != nil || len(channels) != 1 || channels[0].Key != "first-key\nthird-key" {
			t.Fatalf("批量余额查询、巡检使用的渠道必须解密: %v", err)
		}
	}
	oldGroups, oldChannels := group2model2channels, channelsIDM
	oldCache := config.MemoryCacheEnabled
	t.Cleanup(func() {
		group2model2channels, channelsIDM = oldGroups, oldChannels
		config.MemoryCacheEnabled = oldCache
	})
	config.MemoryCacheEnabled = true
	InitChannelCache()
	cached, err := CacheGetChannel(channel.Id)
	if err != nil || cached.Key != "first-key\nthird-key" {
		t.Fatalf("缓存必须持有可用明文: %v", err)
	}
	config.ChannelKeyEncryptionKey = strings.Repeat("x", 32)
	InitChannelCache()
	cached, err = CacheGetChannel(channel.Id)
	if err != nil || cached.Key != "first-key\nthird-key" {
		t.Fatalf("读取失败的缓存刷新不得覆盖上次有效缓存: %v", err)
	}
}
