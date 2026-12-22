package model

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"

	"github.com/songquanpeng/one-api/common"
	"github.com/songquanpeng/one-api/common/helper"
)

// 长期管理访问密钥：供无人值守脚本调用限定范围的管理接口。
// 安全边界由「IP 白名单 + scope 路由白名单 + 到期 + 可吊销 + 实时校验用户」构成，
// 替代会话的空闲超时与逐次 MFA；明文只在创建时返回一次，库中只存 SHA-256。

const (
	ApiAccessKeyPrefix = "ezk_"

	ScopeChannelRead  = "channel:read"
	ScopeChannelWrite = "channel:write"
	ScopeUsageRead    = "usage:read"

	ApiAccessKeyDefaultTTLDays = 90
	ApiAccessKeyMaxTTLDays     = 365
	ApiAccessKeyMaxActive      = 10
	ApiAccessKeyMaxAllowlist   = 20
	apiAccessKeyMinIPv4Prefix  = 16
	apiAccessKeyMinIPv6Prefix  = 48
	apiAccessKeyTouchInterval  = 60
)

var validApiAccessKeyScopes = map[string]bool{
	ScopeChannelRead:  true,
	ScopeChannelWrite: true,
	ScopeUsageRead:    true,
}

type ApiAccessKey struct {
	Id          int    `json:"id" gorm:"primaryKey;autoIncrement"`
	UserId      int    `json:"user_id" gorm:"index"`
	Name        string `json:"name" gorm:"type:varchar(64)"`
	KeyHash     string `json:"-" gorm:"type:char(64);uniqueIndex"`
	KeyPrefix   string `json:"key_prefix" gorm:"type:varchar(16)"`
	Scopes      string `json:"scopes" gorm:"type:varchar(255)"`
	IpAllowlist string `json:"ip_allowlist" gorm:"type:varchar(1024)"`
	ExpiresAt   int64  `json:"expires_at" gorm:"bigint;index"`
	LastUsedAt  int64  `json:"last_used_at" gorm:"bigint;default:0"`
	LastUsedIp  string `json:"last_used_ip" gorm:"type:varchar(64)"`
	RevokedAt   int64  `json:"revoked_at" gorm:"bigint;default:0;index"`
	CreatedAt   int64  `json:"created_at" gorm:"bigint"`
}

func (ApiAccessKey) TableName() string {
	return "api_access_keys"
}

// HasScope 判断密钥是否包含指定 scope。
func (k *ApiAccessKey) HasScope(scope string) bool {
	for _, s := range strings.Split(k.Scopes, ",") {
		if s == scope {
			return true
		}
	}
	return false
}

// AllowsIP 判断 ip 是否命中白名单；白名单为空或解析失败一律拒绝。
func (k *ApiAccessKey) AllowsIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	nets, _, err := ParseIPAllowlist(strings.Split(k.IpAllowlist, ","))
	if err != nil {
		return false
	}
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// NormalizeApiAccessKeyScopes 校验并去重排序 scope。
func NormalizeApiAccessKeyScopes(scopes []string) (string, error) {
	set := map[string]bool{}
	for _, s := range scopes {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if !validApiAccessKeyScopes[s] {
			return "", fmt.Errorf("不支持的权限范围: %s", s)
		}
		set[s] = true
	}
	if len(set) == 0 {
		return "", errors.New("至少选择一个权限范围")
	}
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return strings.Join(out, ","), nil
}

// ParseIPAllowlist 解析 IP / CIDR 白名单，返回网段与规范化字符串。
// 拒绝空列表、未指定地址、过宽网段（IPv4 短于 /16、IPv6 短于 /48）。
func ParseIPAllowlist(entries []string) ([]*net.IPNet, string, error) {
	nets := make([]*net.IPNet, 0, len(entries))
	seen := map[string]bool{}
	normalized := make([]string, 0, len(entries))
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		var n *net.IPNet
		if strings.Contains(e, "/") {
			_, parsed, err := net.ParseCIDR(e)
			if err != nil {
				return nil, "", fmt.Errorf("无效的 IP 网段: %s", e)
			}
			n = parsed
		} else {
			ip := net.ParseIP(e)
			if ip == nil {
				return nil, "", fmt.Errorf("无效的 IP 地址: %s", e)
			}
			if v4 := ip.To4(); v4 != nil {
				n = &net.IPNet{IP: v4, Mask: net.CIDRMask(32, 32)}
			} else {
				n = &net.IPNet{IP: ip, Mask: net.CIDRMask(128, 128)}
			}
		}
		ones, bits := n.Mask.Size()
		if n.IP.IsUnspecified() {
			return nil, "", fmt.Errorf("不允许使用未指定地址: %s", e)
		}
		if (bits == 32 && ones < apiAccessKeyMinIPv4Prefix) || (bits == 128 && ones < apiAccessKeyMinIPv6Prefix) {
			return nil, "", fmt.Errorf("网段过宽: %s（IPv4 至少 /%d，IPv6 至少 /%d）", e, apiAccessKeyMinIPv4Prefix, apiAccessKeyMinIPv6Prefix)
		}
		s := n.String()
		if seen[s] {
			continue
		}
		seen[s] = true
		nets = append(nets, n)
		normalized = append(normalized, s)
	}
	if len(nets) == 0 {
		return nil, "", errors.New("IP 白名单不能为空")
	}
	if len(nets) > ApiAccessKeyMaxAllowlist {
		return nil, "", fmt.Errorf("IP 白名单最多 %d 条", ApiAccessKeyMaxAllowlist)
	}
	return nets, strings.Join(normalized, ","), nil
}

func newApiAccessKeyPlaintext() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return ApiAccessKeyPrefix + hex.EncodeToString(b), nil
}

// CreateApiAccessKey 签发访问密钥，返回明文（仅此一次可见）。
func CreateApiAccessKey(user *User, name string, scopes []string, allowlist []string, ttlDays int) (string, *ApiAccessKey, error) {
	if user == nil || user.Role < common.RoleAdminUser || user.Status != common.UserStatusEnabled {
		return "", nil, errors.New("仅启用状态的管理员可以创建访问密钥")
	}
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 64 {
		return "", nil, errors.New("名称不能为空且不超过 64 个字符")
	}
	scopeStr, err := NormalizeApiAccessKeyScopes(scopes)
	if err != nil {
		return "", nil, err
	}
	_, allowStr, err := ParseIPAllowlist(allowlist)
	if err != nil {
		return "", nil, err
	}
	if len(allowStr) > 1024 {
		return "", nil, errors.New("IP 白名单过长")
	}
	if ttlDays == 0 {
		ttlDays = ApiAccessKeyDefaultTTLDays
	}
	if ttlDays < 1 || ttlDays > ApiAccessKeyMaxTTLDays {
		return "", nil, fmt.Errorf("有效期需在 1 到 %d 天之间", ApiAccessKeyMaxTTLDays)
	}
	now := helper.GetTimestamp()
	var active int64
	if err := DB.Model(&ApiAccessKey{}).
		Where("user_id = ? AND revoked_at = 0 AND expires_at > ?", user.Id, now).
		Count(&active).Error; err != nil {
		return "", nil, err
	}
	if active >= ApiAccessKeyMaxActive {
		return "", nil, fmt.Errorf("每个用户最多 %d 个有效访问密钥，请先吊销不用的密钥", ApiAccessKeyMaxActive)
	}
	plain, err := newApiAccessKeyPlaintext()
	if err != nil {
		return "", nil, err
	}
	key := &ApiAccessKey{
		UserId:      user.Id,
		Name:        name,
		KeyHash:     hashSessionToken(plain),
		KeyPrefix:   plain[:12],
		Scopes:      scopeStr,
		IpAllowlist: allowStr,
		ExpiresAt:   now + int64(ttlDays)*24*60*60,
		CreatedAt:   now,
	}
	if err := DB.Create(key).Error; err != nil {
		return "", nil, err
	}
	return plain, key, nil
}

// ValidateApiAccessKey 校验明文密钥：存在、未吊销、未过期，所属用户启用且仍为管理员。
// IP 与 scope 由调用方（中间件）结合请求上下文校验。
func ValidateApiAccessKey(plain string) (*ApiAccessKey, *User, error) {
	if !strings.HasPrefix(plain, ApiAccessKeyPrefix) || len(plain) != len(ApiAccessKeyPrefix)+64 {
		return nil, nil, errors.New("invalid access key format")
	}
	var key ApiAccessKey
	if err := DB.Where("key_hash = ?", hashSessionToken(plain)).First(&key).Error; err != nil {
		return nil, nil, err
	}
	now := helper.GetTimestamp()
	if key.RevokedAt != 0 || now >= key.ExpiresAt {
		return nil, nil, errors.New("access key expired or revoked")
	}
	user, err := GetUserById(key.UserId, true)
	if err != nil {
		return nil, nil, err
	}
	if user.Status != common.UserStatusEnabled || user.Role < common.RoleAdminUser {
		return nil, nil, errors.New("access key owner disabled or no longer admin")
	}
	return &key, user, nil
}

// TouchApiAccessKey 记录最近使用时间与 IP，按分钟节流写库。
func TouchApiAccessKey(key *ApiAccessKey, ip string) {
	now := helper.GetTimestamp()
	if now-key.LastUsedAt < apiAccessKeyTouchInterval && key.LastUsedIp == ip {
		return
	}
	DB.Model(&ApiAccessKey{}).Where("id = ?", key.Id).Updates(map[string]any{
		"last_used_at": now,
		"last_used_ip": ip,
	})
}

// ListApiAccessKeys 列出用户的访问密钥（不含哈希）。
func ListApiAccessKeys(userId int) ([]ApiAccessKey, error) {
	var keys []ApiAccessKey
	err := DB.Where("user_id = ?", userId).Order("id desc").Find(&keys).Error
	return keys, err
}

// RevokeApiAccessKey 吊销密钥；非 root 只能吊销自己的密钥。
func RevokeApiAccessKey(id int, operatorId int, operatorIsRoot bool) error {
	q := DB.Model(&ApiAccessKey{}).Where("id = ? AND revoked_at = 0", id)
	if !operatorIsRoot {
		q = q.Where("user_id = ?", operatorId)
	}
	result := q.Update("revoked_at", helper.GetTimestamp())
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("访问密钥不存在或已吊销")
	}
	return nil
}

// RevokeUserApiAccessKeys 吊销用户全部访问密钥（禁用、删除用户时调用）。
func RevokeUserApiAccessKeys(userId int) error {
	return DB.Model(&ApiAccessKey{}).Where("user_id = ? AND revoked_at = 0", userId).
		Update("revoked_at", helper.GetTimestamp()).Error
}
