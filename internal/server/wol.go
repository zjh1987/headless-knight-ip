package server

import (
	"bytes"
	"encoding/hex"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"
)

// buildMagicPacket 构造 WoL 魔术包：6 字节 0xFF + 16 次 MAC。
func buildMagicPacket(mac string) ([]byte, error) {
	clean := strings.NewReplacer(":", "", "-", "").Replace(strings.TrimSpace(mac))
	raw, err := hex.DecodeString(clean)
	if err != nil || len(raw) != 6 {
		return nil, fmt.Errorf("invalid mac address %q", mac)
	}
	packet := make([]byte, 0, 102)
	packet = append(packet, bytes.Repeat([]byte{0xFF}, 6)...)
	for i := 0; i < 16; i++ {
		packet = append(packet, raw...)
	}
	return packet, nil
}

// SendMagicPacket 向指定广播地址发送 3 次魔术包，间隔 100ms。
func SendMagicPacket(mac, broadcast string, port int) error {
	packet, err := buildMagicPacket(mac)
	if err != nil {
		return err
	}
	conn, err := net.Dial("udp", net.JoinHostPort(broadcast, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	defer conn.Close()
	for i := 0; i < 3; i++ {
		if _, err := conn.Write(packet); err != nil {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

// sameSubnet24 粗略判断主机 IP 与广播地址是否同 /24 网段（用于 UI 提示 WoL 是否可能可用）。
func sameSubnet24(ip, broadcast string) bool {
	if broadcast == "255.255.255.255" {
		return true
	}
	a := net.ParseIP(ip).To4()
	b := net.ParseIP(broadcast).To4()
	if a == nil || b == nil {
		return false
	}
	return a[0] == b[0] && a[1] == b[1] && a[2] == b[2]
}
