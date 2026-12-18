// Package aesgcm 使用 AES-256-GCM 加解密字符串，仅依赖 Go 1.24+ 标准库。
// 明文和主密钥均直接使用 UTF-8 字节。渠道 Key 作为明文传入，主密钥由调用方单独注入。
// 主密钥必须恰好为 32 字节，同一主密钥最多加密 2^32 条消息。
// 非空密文格式为 Base64(nonce[12] || ciphertext || tag[16])，不使用 AAD。
package aesgcm

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

func newGCM(key string) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("aesgcm: master key must be exactly 32 bytes")
	}
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		return nil, fmt.Errorf("aesgcm: initialize AES: %w", err)
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// Encrypt 返回标准 Base64 编码的密文。空明文直接返回空字符串。
func Encrypt(plaintext, key string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}

	// Seal 自动写入 12 字节随机 nonce、密文和 16 字节认证标签。
	raw := gcm.Seal(nil, nil, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(raw), nil
}

// Decrypt 验证认证标签后返回明文。空密文直接返回空字符串，失败时返回空字符串和错误。
func Decrypt(ciphertext, key string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	gcm, err := newGCM(key)
	if err != nil {
		return "", err
	}

	// Go 的 Strict 解码仍会忽略回车和换行，单独拒绝这两种字符。
	if strings.ContainsAny(ciphertext, "\r\n") {
		return "", errors.New("aesgcm: unexpected line break in base64")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(ciphertext)
	if err != nil {
		return "", fmt.Errorf("aesgcm: decode base64: %w", err)
	}
	if len(raw) < gcm.Overhead() {
		return "", errors.New("aesgcm: ciphertext too short for nonce and tag")
	}

	plaintext, err := gcm.Open(nil, nil, raw, nil)
	if err != nil {
		return "", fmt.Errorf("aesgcm: authenticate ciphertext: %w", err)
	}
	return string(plaintext), nil
}
