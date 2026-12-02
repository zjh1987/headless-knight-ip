// Package shared 定义 agent 与 server 共用的上报数据结构与地址选择逻辑。
package shared

import "net"

// Interface 描述一块网卡的地址信息。
type Interface struct {
	Name      string   `json:"name"`
	MAC       string   `json:"mac"`
	IPv4      []string `json:"ipv4"`
	IPv6      []string `json:"ipv6"`
	IsPrimary bool     `json:"is_primary"`
}

// Report 是 agent 每次上报的完整负载。
type Report struct {
	AgentID       string      `json:"agent_id"`
	Hostname      string      `json:"hostname"`
	OS            string      `json:"os"`
	Arch          string      `json:"arch"`
	AgentVersion  string      `json:"agent_version"`
	UptimeSeconds int64       `json:"uptime_seconds"`
	Interfaces    []Interface `json:"interfaces"`
}

// IsUsableIPv4 判断地址是否为可展示的全局 IPv4（排除回环与链路本地）。
func IsUsableIPv4(ip string) bool {
	parsed := net.ParseIP(ip)
	return parsed != nil && parsed.To4() != nil && !parsed.IsLoopback() && !parsed.IsLinkLocalUnicast()
}

// IsUsableIPv6 判断地址是否为可展示的全局 IPv6（排除回环与链路本地）。
func IsUsableIPv6(ip string) bool {
	parsed := net.ParseIP(ip)
	return parsed != nil && parsed.To4() == nil && !parsed.IsLoopback() && !parsed.IsLinkLocalUnicast()
}

// PrimaryIPv4 返回主机主 IP：优先 is_primary 网卡的可用 IPv4，否则取第一个可用 IPv4。
func PrimaryIPv4(ifs []Interface) string {
	for _, ifc := range ifs {
		if !ifc.IsPrimary {
			continue
		}
		for _, ip := range ifc.IPv4 {
			if IsUsableIPv4(ip) {
				return ip
			}
		}
	}
	for _, ifc := range ifs {
		for _, ip := range ifc.IPv4 {
			if IsUsableIPv4(ip) {
				return ip
			}
		}
	}
	return ""
}
