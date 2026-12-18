package config

import "github.com/songquanpeng/one-api/common/env"

// 渠道密钥的 AES-256-GCM 主密钥，必须为 32 字节；所有节点须保持一致并持久保存。
// 不接入 options 表，避免与被加密的渠道密钥一起存入数据库。
var ChannelKeyEncryptionKey = env.String("CHANNEL_KEY_ENCRYPTION_KEY", "")
