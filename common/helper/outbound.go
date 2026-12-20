package helper

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// AllowPrivateUpstream 允许出站请求访问内网/回环地址。
// 默认关闭（阻断 SSRF 与云元数据访问），确有自建内网上游时通过环境变量显式开启。
func AllowPrivateUpstream() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("ALLOW_PRIVATE_UPSTREAM")), "true")
}

// IsPrivateOrReservedIP 判断 IP 是否属于回环、私网、链路本地（含 169.254.169.254 云元数据）、
// 未指定、组播等不允许作为出站目标的地址。
func IsPrivateOrReservedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
		// CGNAT 100.64.0.0/10
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		// 0.0.0.0/8
		if ip4[0] == 0 {
			return true
		}
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast()
}

// ValidateOutboundHost 校验主机名/IP 是否允许作为出站目标。host 可以是 host 或 host:port。
func ValidateOutboundHost(host string) error {
	host = strings.TrimSpace(host)
	if host == "" {
		return errors.New("出站地址为空")
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return errors.New("出站地址为空")
	}
	lower := strings.ToLower(host)
	if lower == "localhost" || strings.HasSuffix(lower, ".localhost") ||
		strings.HasSuffix(lower, ".local") || strings.HasSuffix(lower, ".internal") {
		if AllowPrivateUpstream() {
			return nil
		}
		return fmt.Errorf("禁止访问本地或内网主机: %s", host)
	}
	if ip := net.ParseIP(host); ip != nil {
		if IsPrivateOrReservedIP(ip) && !AllowPrivateUpstream() {
			return fmt.Errorf("禁止访问内网或保留地址: %s", host)
		}
	}
	return nil
}

// ValidateOutboundURL 校验 HTTP(S) 出站 URL。空字符串视为未配置，直接放行。
func ValidateOutboundURL(raw string) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("非法 URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("不支持的目标协议: %s", u.Scheme)
	}
	if u.Hostname() == "" {
		return errors.New("URL 缺少主机名")
	}
	return ValidateOutboundHost(u.Hostname())
}

// SafeDialContext 返回带出站地址校验的 DialContext：每次拨号前解析并在建连前检查实际 IP，
// 阻断内网、回环、链路本地（含云元数据 169.254.169.254）等地址，避免 DNS rebinding。
func SafeDialContext(timeout, keepAlive time.Duration) func(ctx context.Context, network, addr string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		if err := ValidateOutboundHost(host); err != nil && !AllowPrivateUpstream() {
			return nil, err
		}
		dialer := &net.Dialer{Timeout: timeout, KeepAlive: keepAlive}
		if AllowPrivateUpstream() {
			return dialer.DialContext(ctx, network, addr)
		}
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("无法解析目标主机: %s", host)
		}
		var lastErr error
		for _, ipAddr := range ips {
			if IsPrivateOrReservedIP(ipAddr.IP) {
				lastErr = fmt.Errorf("禁止访问内网或保留地址: %s", ipAddr.IP.String())
				continue
			}
			conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
			if err == nil {
				return conn, nil
			}
			lastErr = err
		}
		if lastErr == nil {
			lastErr = fmt.Errorf("无法连接目标主机: %s", host)
		}
		return nil, lastErr
	}
}

// NewSafeHTTPClient 构造带出站地址校验的 HTTP 客户端。
// 基于 http.DefaultTransport 克隆，保留其调优并兼容测试对 DefaultTransport 的替换；
// 若 DefaultTransport 被替换为非 *http.Transport，则沿用之（地址校验由调用方的
// ValidateOutboundURL 兜底）。
func NewSafeHTTPClient(timeout time.Duration) *http.Client {
	var transport http.RoundTripper
	if dt, ok := http.DefaultTransport.(*http.Transport); ok {
		cloned := dt.Clone()
		cloned.Proxy = http.ProxyFromEnvironment
		cloned.DialContext = SafeDialContext(10*time.Second, 30*time.Second)
		transport = cloned
	} else {
		transport = http.DefaultTransport
	}
	return &http.Client{Timeout: timeout, Transport: transport}
}
