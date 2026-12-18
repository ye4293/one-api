package aesgcm_test

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/songquanpeng/one-api/common/aesgcm"
)

const testKey = "0123456789abcdef0123456789abcdef"

func Example() {
	// 示例仅使用虚构数据。实际主密钥由调用方从安全配置中注入。
	masterKey := testKey
	channelKey := "demo-channel-key"
	encoded, err := aesgcm.Encrypt(channelKey, masterKey)
	if err != nil {
		panic(err)
	}
	decoded, err := aesgcm.Decrypt(encoded, masterKey)
	if err != nil {
		panic(err)
	}
	fmt.Println(decoded == channelKey)
	// Output: true
}

func TestRoundTrip(t *testing.T) {
	for name, plaintext := range map[string]string{
		"text":       "demo channel",
		"chinese":    "测试渠道",
		"emoji":      "🔑🌍",
		"multiline":  "  demo-key-1\r\ndemo-key-2\n ",
		"json":       `{"key":"虚构数据","enabled":true}`,
		"whitespace": " \t\n ",
	} {
		t.Run(name, func(t *testing.T) {
			encoded, err := aesgcm.Encrypt(plaintext, testKey)
			if err != nil {
				t.Fatal(err)
			}
			got, err := aesgcm.Decrypt(encoded, testKey)
			if err != nil || got != plaintext {
				t.Fatalf("round trip failed: %v", err)
			}
		})
	}
}

func TestEmptyInput(t *testing.T) {
	for _, key := range []string{testKey, ""} {
		if got, err := aesgcm.Encrypt("", key); err != nil || got != "" {
			t.Fatal("empty plaintext must pass through")
		}
		if got, err := aesgcm.Decrypt("", key); err != nil || got != "" {
			t.Fatal("empty ciphertext must pass through")
		}
	}
}

func TestGoCompatibility(t *testing.T) {
	// 12 个字符共 32 字节，包含首尾空白。
	key := " " + strings.Repeat("测", 10) + "\n"
	plaintext := "  示例🔑\n" + strings.Repeat("demo", 32)
	block, err := aes.NewCipher([]byte(key))
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("GoToTool", func(t *testing.T) {
		nonce := make([]byte, gcm.NonceSize())
		if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
			t.Fatal(err)
		}
		raw := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
		got, err := aesgcm.Decrypt(base64.StdEncoding.EncodeToString(raw), key)
		if err != nil || got != plaintext {
			t.Fatalf("cannot decrypt Go ciphertext: %v", err)
		}
	})

	t.Run("ToolToGo", func(t *testing.T) {
		encoded, err := aesgcm.Encrypt(plaintext, key)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || base64.StdEncoding.EncodeToString(raw) != encoded {
			t.Fatal("expected canonical standard base64")
		}
		if len(raw) != 12+len(plaintext)+16 {
			t.Fatal("unexpected nonce, ciphertext or tag length")
		}
		got, err := gcm.Open(nil, raw[:12], raw[12:], nil)
		if err != nil || string(got) != plaintext {
			t.Fatalf("Go cannot decrypt tool ciphertext: %v", err)
		}
	})
}

func TestRandomNonce(t *testing.T) {
	encrypt := func() string {
		t.Helper()
		encoded, err := aesgcm.Encrypt("demo", testKey)
		if err != nil {
			t.Fatal(err)
		}
		return encoded
	}
	// 前 12 字节 nonce 恰好占 16 个 Base64 字符。
	first, second := encrypt(), encrypt()
	if len(first) < 16 || len(second) < 16 || first[:16] == second[:16] {
		t.Fatal("missing or repeated nonce")
	}
}

func TestInvalidKeyLength(t *testing.T) {
	encoded, err := aesgcm.Encrypt("demo", testKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"", testKey[:16], testKey[:24], testKey[:31], testKey + "x", strings.Repeat("测", 32)} {
		if got, err := aesgcm.Encrypt("demo", key); err == nil || got != "" {
			t.Errorf("encryption accepted a %d-byte key", len(key))
		}
		if got, err := aesgcm.Decrypt(encoded, key); err == nil || got != "" {
			t.Errorf("decryption accepted a %d-byte key", len(key))
		}
	}
}

func TestRejectInvalidCiphertext(t *testing.T) {
	encoded, err := aesgcm.Encrypt("demo", testKey)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) != 32 {
		t.Fatal("invalid test ciphertext")
	}
	tamper := func(i int) string {
		modified := bytes.Clone(raw)
		modified[i] ^= 1
		return base64.StdEncoding.EncodeToString(modified)
	}
	// 32 字节编码后有一个 =，倒数第二个字符的低两位必须为零。
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
	last := len(encoded) - 2
	index := strings.IndexByte(alphabet, encoded[last])
	nonCanonical := encoded[:last] + string(alphabet[index|1]) + "="
	for name, input := range map[string]string{
		"nonZeroPaddingBits": nonCanonical,
		"nonce":              tamper(0),
		"payload":            tamper(12),
		"tag":                tamper(len(raw) - 1),
		"shortNonce":         base64.StdEncoding.EncodeToString(raw[:11]),
		"shortTag":           base64.StdEncoding.EncodeToString(raw[:27]),
		"truncated":          base64.StdEncoding.EncodeToString(raw[:len(raw)-1]),
		"invalidBase64":      "demo!@#",
		"missingPadding":     strings.TrimRight(encoded, "="),
		"lineBreak":          encoded[:4] + "\r\n" + encoded[4:],
		"base64URL":          "_" + encoded[1:],
	} {
		t.Run(name, func(t *testing.T) {
			if got, err := aesgcm.Decrypt(input, testKey); err == nil || got != "" {
				t.Fatal("expected failure without plaintext")
			}
		})
	}
	if got, err := aesgcm.Decrypt(encoded, strings.Repeat("x", 32)); err == nil || got != "" {
		t.Fatal("expected authentication failure with wrong key")
	}
}
