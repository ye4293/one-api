package model

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/songquanpeng/one-api/common/aesgcm"
	"github.com/songquanpeng/one-api/common/config"
	"github.com/songquanpeng/one-api/common/logger"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/schema"
)

// 标识和密文共用现有 key 列，不新增字段；Channel.Key 在内存中始终为明文。
const channelKeyEncryptionMarker = "enc:aesgcm:"
const channelKeyEncryptionPrefix = channelKeyEncryptionMarker + "v1:"

func init() {
	schema.RegisterSerializer("channel_key", channelKeySerializer{})
}

func encryptChannelKey(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if len(config.ChannelKeyEncryptionKey) != 32 {
		return "", errors.New("CHANNEL_KEY_ENCRYPTION_KEY must be exactly 32 bytes")
	}
	ciphertext, err := aesgcm.Encrypt(plaintext, config.ChannelKeyEncryptionKey)
	if err != nil {
		return "", err
	}
	return channelKeyEncryptionPrefix + ciphertext, nil
}

func decryptChannelKey(stored string) (string, error) {
	if !strings.HasPrefix(stored, channelKeyEncryptionMarker) {
		return stored, nil // 兼容历史明文，不要求配置主密钥。
	}
	if !strings.HasPrefix(stored, channelKeyEncryptionPrefix) {
		return "", errors.New("unsupported channel key encryption version")
	}
	if len(config.ChannelKeyEncryptionKey) != 32 {
		return "", errors.New("CHANNEL_KEY_ENCRYPTION_KEY must be exactly 32 bytes")
	}
	ciphertext := strings.TrimPrefix(stored, channelKeyEncryptionPrefix)
	if ciphertext == "" {
		return "", errors.New("empty encrypted channel key")
	}
	return aesgcm.Decrypt(ciphertext, config.ChannelKeyEncryptionKey)
}

func channelKeyError(ctx context.Context, id int, operation string, err error) error {
	wrapped := fmt.Errorf("channel key %s failed (channel_id=%d): %w", operation, id, err)
	// 错误只含渠道 ID 和固定格式的原因，不记录明文、密文或主密钥。
	logger.Error(ctx, wrapped.Error())
	return wrapped
}

type channelKeySerializer struct{}

func (channelKeySerializer) Value(ctx context.Context, field *schema.Field, dst reflect.Value, fieldValue interface{}) (interface{}, error) {
	plaintext, ok := fieldValue.(string)
	if !ok {
		return nil, errors.New("channel key must be a string")
	}
	ciphertext, err := encryptChannelKey(plaintext)
	if err != nil {
		return nil, channelKeyError(ctx, int(reflect.Indirect(dst).FieldByName("Id").Int()), "encrypt", err)
	}
	return ciphertext, nil
}

func (channelKeySerializer) Scan(ctx context.Context, field *schema.Field, dst reflect.Value, dbValue interface{}) error {
	// 失败时清空字段，防止忽略查询错误的调用方继续使用旧值或密文。
	field.ReflectValueOf(ctx, dst).SetString("")
	var stored string
	switch value := dbValue.(type) {
	case nil:
		return nil
	case string:
		stored = value
	case []byte:
		stored = string(value)
	default:
		return errors.New("invalid stored channel key type")
	}
	plaintext, err := decryptChannelKey(stored)
	if err != nil {
		return channelKeyError(ctx, int(reflect.Indirect(dst).FieldByName("Id").Int()), "decrypt", err)
	}
	field.ReflectValueOf(ctx, dst).SetString(plaintext)
	return nil
}

// findChannelsByEncryptedKey 分批读取原始密文，仅作原有 key 字段的精确匹配。
// 结果 ID 复用于分页、总数与类型统计，避免分页后过滤导致数量不一致。
func findChannelsByEncryptedKey(keyword string, status *int) ([]int, error) {
	var ids []int
	if keyword == "" {
		return ids, nil
	}
	const batchSize = 200
	lastID := 0
	for {
		var rows []struct {
			Id  int
			Key string
		}
		// 使用独立结构读取存储值，不触发 Channel 的解密序列化器。
		query := DB.Table("channels").Select("id", "key").
			Where(clause.Like{Column: clause.Column{Name: "key"}, Value: channelKeyEncryptionMarker + "%"}).
			Where("id > ?", lastID).Order("id").Limit(batchSize)
		if status != nil {
			query = query.Where("status = ?", *status)
		}
		if err := query.Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			if row.Key == keyword {
				ids = append(ids, row.Id)
				continue
			}
			plaintext, err := decryptChannelKey(row.Key)
			if err != nil {
				return nil, channelKeyError(context.Background(), row.Id, "search decrypt", err)
			}
			if plaintext == keyword {
				ids = append(ids, row.Id)
			}
		}
		if len(rows) < batchSize {
			return ids, nil
		}
		lastID = rows[len(rows)-1].Id
	}
}
