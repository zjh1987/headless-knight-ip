package store

import (
	"errors"
	"testing"
	"time"

	"github.com/zjh1987/headless-knight-ip/internal/shared"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func sampleReport() shared.Report {
	return shared.Report{
		AgentID:       "agent-1",
		Hostname:      "node-01",
		OS:            "linux",
		Arch:          "amd64",
		AgentVersion:  "0.1.0",
		UptimeSeconds: 100,
		Interfaces: []shared.Interface{
			{Name: "lo", MAC: "", IPv4: []string{"127.0.0.1"}},
			{Name: "eth0", MAC: "aa:bb:cc:dd:ee:ff", IPv4: []string{"192.168.1.23"}, IsPrimary: true},
		},
	}
}

func TestUpsertInsertAndList(t *testing.T) {
	st := testStore(t)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if err := st.UpsertReport(sampleReport(), now); err != nil {
		t.Fatalf("UpsertReport: %v", err)
	}
	hosts, err := st.ListHosts(now.Add(5 * time.Second))
	if err != nil {
		t.Fatalf("ListHosts: %v", err)
	}
	if len(hosts) != 1 {
		t.Fatalf("got %d hosts, want 1", len(hosts))
	}
	h := hosts[0]
	if h.Hostname != "node-01" || !h.Online || h.PrimaryIP != "192.168.1.23" {
		t.Fatalf("unexpected host: %+v", h)
	}
	if len(h.Interfaces) != 2 {
		t.Fatalf("got %d interfaces, want 2", len(h.Interfaces))
	}
}

func TestUpsertUpdatesAndReplacesInterfaces(t *testing.T) {
	st := testStore(t)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if err := st.UpsertReport(sampleReport(), now); err != nil {
		t.Fatal(err)
	}
	rep := sampleReport()
	rep.Interfaces = []shared.Interface{
		{Name: "eth0", MAC: "aa:bb:cc:dd:ee:ff", IPv4: []string{"192.168.1.99"}, IsPrimary: true},
	}
	if err := st.UpsertReport(rep, now.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}
	hosts, _ := st.ListHosts(now.Add(10 * time.Second))
	if len(hosts) != 1 {
		t.Fatalf("got %d hosts, want 1", len(hosts))
	}
	if hosts[0].PrimaryIP != "192.168.1.99" {
		t.Fatalf("PrimaryIP = %q, want 192.168.1.99", hosts[0].PrimaryIP)
	}
	if len(hosts[0].Interfaces) != 1 {
		t.Fatalf("got %d interfaces, want 1", len(hosts[0].Interfaces))
	}
}

func TestOnlineBoundary(t *testing.T) {
	st := testStore(t)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	if err := st.UpsertReport(sampleReport(), now); err != nil {
		t.Fatal(err)
	}
	hosts, _ := st.ListHosts(now.Add(90 * time.Second))
	if !hosts[0].Online {
		t.Fatal("host should be online at exactly 90s")
	}
	hosts, _ = st.ListHosts(now.Add(91 * time.Second))
	if hosts[0].Online {
		t.Fatal("host should be offline at 91s")
	}
}

func TestUpdateHostMetadata(t *testing.T) {
	st := testStore(t)
	now := time.Now()
	if err := st.UpsertReport(sampleReport(), now); err != nil {
		t.Fatal(err)
	}
	hosts, _ := st.ListHosts(now)
	name := "客厅小主机"
	note := "跑下载"
	group := "客厅"
	tags := []string{"linux", "下载"}
	updated, err := st.UpdateHost(hosts[0].ID, Patch{
		DisplayName: &name, Note: &note, GroupName: &group, Tags: &tags,
	})
	if err != nil {
		t.Fatalf("UpdateHost: %v", err)
	}
	if updated.DisplayName != name || updated.Note != note || updated.GroupName != group {
		t.Fatalf("unexpected updated host: %+v", updated)
	}
	if len(updated.Tags) != 2 || updated.Tags[1] != "下载" {
		t.Fatalf("unexpected tags: %v", updated.Tags)
	}
	// 再次上报不应覆盖用户填写的元数据
	if err := st.UpsertReport(sampleReport(), now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	hosts, _ = st.ListHosts(now.Add(time.Second))
	if hosts[0].DisplayName != name || hosts[0].GroupName != group {
		t.Fatalf("metadata overwritten by report: %+v", hosts[0])
	}
}

func TestGetHostNotFound(t *testing.T) {
	st := testStore(t)
	if _, err := st.GetHost(999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
}

func TestDeleteHost(t *testing.T) {
	st := testStore(t)
	now := time.Now()
	if err := st.UpsertReport(sampleReport(), now); err != nil {
		t.Fatal(err)
	}
	hosts, _ := st.ListHosts(now)
	if err := st.DeleteHost(hosts[0].ID); err != nil {
		t.Fatalf("DeleteHost: %v", err)
	}
	hosts, _ = st.ListHosts(now)
	if len(hosts) != 0 {
		t.Fatalf("got %d hosts after delete, want 0", len(hosts))
	}
}

func TestListHostsStableOrder(t *testing.T) {
	st := testStore(t)
	now := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

	zeta := sampleReport()
	zeta.AgentID = "agent-zeta"
	zeta.Hostname = "zeta"
	alpha := sampleReport()
	alpha.AgentID = "agent-alpha"
	alpha.Hostname = "alpha"

	// 按相反顺序上报且 last_seen 不同，列表顺序仍应按名称稳定排序。
	if err := st.UpsertReport(zeta, now); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertReport(alpha, now.Add(10*time.Second)); err != nil {
		t.Fatal(err)
	}

	hosts, err := st.ListHosts(now.Add(10 * time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 2 {
		t.Fatalf("got %d hosts, want 2", len(hosts))
	}
	if hosts[0].Hostname != "alpha" || hosts[1].Hostname != "zeta" {
		t.Fatalf("unexpected order: %q, %q", hosts[0].Hostname, hosts[1].Hostname)
	}
}

func TestSettings(t *testing.T) {
	st := testStore(t)
	if _, err := st.GetSetting("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	if err := st.SetSetting("k", "v1"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting("k", "v2"); err != nil {
		t.Fatal(err)
	}
	v, err := st.GetSetting("k")
	if err != nil || v != "v2" {
		t.Fatalf("GetSetting = %q, %v; want v2", v, err)
	}
}
