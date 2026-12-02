// Package agent 实现主机信息采集与上报。
package agent

import (
	"net"
	"os"
	"runtime"
	"strings"

	"github.com/zjh1987/headless-knight-ip/internal/shared"
)

// Version 由构建时 -ldflags 覆盖。
var Version = "dev"

// ifaceSnapshot 是网卡信息的中间表示，便于纯函数测试。
type ifaceSnapshot struct {
	Name     string
	MAC      string
	Up       bool
	Loopback bool
	Addrs    []net.IP
}

// BuildReport 采集本机信息并构建上报负载。
func BuildReport(agentID string) shared.Report {
	hostname, _ := os.Hostname()
	return shared.Report{
		AgentID:       agentID,
		Hostname:      hostname,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		AgentVersion:  Version,
		UptimeSeconds: uptimeSeconds(),
		Interfaces:    buildFromSnapshots(snapshotInterfaces()),
	}
}

// buildFromSnapshots 过滤不可用网卡与地址，并选出主网卡。
func buildFromSnapshots(snaps []ifaceSnapshot) []shared.Interface {
	out := make([]shared.Interface, 0)
	for _, snap := range snaps {
		if !snap.Up || snap.Loopback {
			continue
		}
		ipv4 := make([]string, 0)
		ipv6 := make([]string, 0)
		for _, ip := range snap.Addrs {
			s := ip.String()
			if ip.To4() != nil {
				if shared.IsUsableIPv4(s) {
					ipv4 = append(ipv4, s)
				}
			} else if shared.IsUsableIPv6(s) {
				ipv6 = append(ipv6, s)
			}
		}
		if len(ipv4) == 0 && len(ipv6) == 0 {
			continue
		}
		out = append(out, shared.Interface{
			Name: snap.Name,
			MAC:  snap.MAC,
			IPv4: ipv4,
			IPv6: ipv6,
		})
	}
	// 主网卡选择：优先物理网卡 IPv4，其次虚拟网卡 IPv4，最后任意有地址的网卡。
	for _, virtual := range []bool{false, true} {
		for i := range out {
			if isVirtualInterface(out[i].Name) != virtual {
				continue
			}
			if len(out[i].IPv4) > 0 {
				out[i].IsPrimary = true
				return out
			}
		}
	}
	if len(out) > 0 {
		out[0].IsPrimary = true
	}
	return out
}

// isVirtualInterface 判断网卡名是否属于常见虚拟/隧道网卡。
func isVirtualInterface(name string) bool {
	lower := strings.ToLower(name)
	prefixes := []string{"docker", "veth", "br-", "virbr", "vmnet", "vboxnet", "vethernet", "hyper-v", "tailscale", "zt", "wg", "tun", "tap"}
	for _, p := range prefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

// snapshotInterfaces 读取本机网卡信息。
func snapshotInterfaces() []ifaceSnapshot {
	nifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	snaps := make([]ifaceSnapshot, 0, len(nifs))
	for _, nif := range nifs {
		snap := ifaceSnapshot{
			Name:     nif.Name,
			MAC:      nif.HardwareAddr.String(),
			Up:       nif.Flags&net.FlagUp != 0,
			Loopback: nif.Flags&net.FlagLoopback != 0,
		}
		addrs, err := nif.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			if ipnet, ok := addr.(*net.IPNet); ok {
				snap.Addrs = append(snap.Addrs, ipnet.IP)
			}
		}
		snaps = append(snaps, snap)
	}
	return snaps
}
