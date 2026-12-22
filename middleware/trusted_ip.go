package middleware

import (
	"net"
	"strings"
	"sync"

	"github.com/gin-gonic/gin"
	"github.com/songquanpeng/one-api/common/config"
	"github.com/songquanpeng/one-api/common/logger"
)

// 全局 gin 未设置 TrustedProxies，c.ClientIP() 会信任任意来源的 X-Forwarded-For，可被伪造。
// 这里提供一个独立、不可伪造的客户端 IP 解析，仅用于访问密钥的 IP 白名单判定。

var (
	trustedProxyOnce sync.Once
	trustedProxyNets []*net.IPNet
)

func parseTrustedProxies(raw string) []*net.IPNet {
	var nets []*net.IPNet
	for _, e := range strings.Split(raw, ",") {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		if !strings.Contains(e, "/") {
			if ip := net.ParseIP(e); ip != nil {
				bits := 128
				if ip.To4() != nil {
					ip, bits = ip.To4(), 32
				}
				nets = append(nets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
				continue
			}
		}
		_, n, err := net.ParseCIDR(e)
		if err != nil {
			logger.SysError("TRUSTED_PROXIES 中存在无效条目，已忽略: " + e)
			continue
		}
		nets = append(nets, n)
	}
	return nets
}

func getTrustedProxyNets() []*net.IPNet {
	trustedProxyOnce.Do(func() {
		trustedProxyNets = parseTrustedProxies(config.TrustedProxies)
	})
	return trustedProxyNets
}

func ipInNets(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// trustedClientIP 返回不可伪造的客户端 IP：
//   - TCP 对端不在可信代理内：直接使用对端地址，忽略所有转发头；
//   - 对端是可信代理：从右向左遍历 X-Forwarded-For，跳过可信代理，取第一个不可信地址；
//     条目无法解析时返回 nil（拒绝），全部可信时取最左侧地址。
func trustedClientIP(c *gin.Context, nets []*net.IPNet) net.IP {
	remote := net.ParseIP(c.RemoteIP())
	if remote == nil {
		return nil
	}
	if !ipInNets(remote, nets) {
		return remote
	}
	var hops []string
	for _, h := range c.Request.Header.Values("X-Forwarded-For") {
		for _, p := range strings.Split(h, ",") {
			hops = append(hops, strings.TrimSpace(p))
		}
	}
	if len(hops) == 0 {
		return remote
	}
	var ip net.IP
	for i := len(hops) - 1; i >= 0; i-- {
		ip = net.ParseIP(hops[i])
		if ip == nil {
			return nil
		}
		if !ipInNets(ip, nets) {
			return ip
		}
	}
	return ip
}

// TrustedClientIP 使用 TRUSTED_PROXIES 配置解析客户端 IP。
func TrustedClientIP(c *gin.Context) net.IP {
	return trustedClientIP(c, getTrustedProxyNets())
}
