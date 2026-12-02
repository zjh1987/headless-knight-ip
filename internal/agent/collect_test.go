package agent

import (
	"net"
	"testing"
)

func TestBuildFromSnapshotsFiltersUnusable(t *testing.T) {
	snaps := []ifaceSnapshot{
		{Name: "lo", Up: true, Loopback: true, Addrs: []net.IP{net.ParseIP("127.0.0.1")}},
		{Name: "docker0", Up: true, Addrs: []net.IP{net.ParseIP("172.17.0.1")}, MAC: "02:42:ac:11:00:02"},
		{Name: "wlan0", Up: false, Addrs: []net.IP{net.ParseIP("192.168.1.50")}, MAC: "aa:aa:aa:aa:aa:aa"},
		{Name: "eth0", Up: true, Addrs: []net.IP{net.ParseIP("169.254.3.4"), net.ParseIP("192.168.1.23")}, MAC: "aa:bb:cc:dd:ee:ff"},
		{Name: "eth1", Up: true, Addrs: []net.IP{net.ParseIP("fe80::1")}, MAC: "aa:bb:cc:dd:ee:00"},
	}
	got := buildFromSnapshots(snaps)
	if len(got) != 2 {
		t.Fatalf("got %d interfaces, want 2: %+v", len(got), got)
	}
	if got[0].Name != "docker0" || got[1].Name != "eth0" {
		t.Fatalf("unexpected interfaces: %+v", got)
	}
	if got[0].IsPrimary {
		t.Fatal("virtual docker0 should not be primary when a physical interface has IPv4")
	}
	if !got[1].IsPrimary {
		t.Fatal("physical eth0 with IPv4 should be primary")
	}
	if len(got[1].IPv4) != 1 || got[1].IPv4[0] != "192.168.1.23" {
		t.Fatalf("link-local should be filtered, got %v", got[1].IPv4)
	}
}

func TestBuildFromSnapshotsVirtualOnlyFallback(t *testing.T) {
	snaps := []ifaceSnapshot{
		{Name: "docker0", Up: true, Addrs: []net.IP{net.ParseIP("172.17.0.1")}, MAC: "02:42:ac:11:00:02"},
	}
	got := buildFromSnapshots(snaps)
	if len(got) != 1 || !got[0].IsPrimary {
		t.Fatalf("virtual-only host should still fallback to primary: %+v", got)
	}
}

func TestBuildFromSnapshotsPrimaryFallbackWithoutIPv4(t *testing.T) {
	snaps := []ifaceSnapshot{
		{Name: "eth0", Up: true, Addrs: []net.IP{net.ParseIP("2001:db8::1")}, MAC: "aa:bb:cc:dd:ee:ff"},
	}
	got := buildFromSnapshots(snaps)
	if len(got) != 1 || !got[0].IsPrimary {
		t.Fatalf("interface without IPv4 should still be primary fallback: %+v", got)
	}
}

func TestBuildFromSnapshotsEmpty(t *testing.T) {
	if got := buildFromSnapshots(nil); len(got) != 0 {
		t.Fatalf("got %v, want empty", got)
	}
}

func TestBuildReportHasAgentID(t *testing.T) {
	rep := BuildReport("agent-123")
	if rep.AgentID != "agent-123" {
		t.Fatalf("AgentID = %q", rep.AgentID)
	}
	if rep.Hostname == "" {
		t.Fatal("hostname should be set")
	}
	if rep.OS == "" || rep.Arch == "" {
		t.Fatal("os/arch should be set")
	}
}
