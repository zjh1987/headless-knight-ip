# 无头骑士 IP 实现计划

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 构建一个可在手机浏览器查看多台无头主机在线状态与局域网 IP 的自托管系统：Go 服务端运行在飞牛 NAS 的 Docker 中，跨平台 Go agent 在各主机上报，经 Cloudflare Tunnel 支持外网访问。

**Architecture:** agent 每 10 秒向服务端 POST 全量网卡信息（Bearer Token）；服务端用 SQLite 存储并按 `last_seen` 判定在线状态，内嵌手机优先的 Web UI，通过 SSE 推送变化；WoL 魔术包由服务端在局域网内广播；管理端使用单管理员密码 + HMAC 签名 Cookie 会话。

**Tech Stack:** Go 1.27（标准库 `net/http`、`embed`、`log/slog`）、modernc.org/sqlite（纯 Go，无 CGO）、golang.org/x/crypto/bcrypt、原生 HTML/CSS/JS、Docker、Cloudflare Tunnel。

---

## 文件结构

| 路径 | 职责 |
|------|------|
| `go.mod` | module `headlessknight`，依赖 sqlite 与 bcrypt |
| `internal/shared/types.go` | 上报/接口共用数据结构与主 IP 选择逻辑 |
| `internal/store/store.go` | SQLite 打开、建表、上报 upsert、主机查询/更新/删除、设置项 |
| `internal/server/auth.go` | 密码哈希、登录校验、HMAC 会话 Cookie |
| `internal/server/wol.go` | 魔术包构造与 UDP 广播发送 |
| `internal/server/hub.go` | SSE 订阅/广播 |
| `internal/server/api.go` | 全部 HTTP handler |
| `internal/server/server.go` | Server 组装、路由、静态资源托管 |
| `internal/agent/collect.go` | 网卡采集与上报 payload 构建 |
| `internal/agent/agent_id.go` | agent_id 生成与持久化 |
| `internal/agent/uptime_windows.go` / `uptime_linux.go` / `uptime_other.go` | 运行时长采集 |
| `internal/agent/runner.go` | 定时上报、失败指数退避 |
| `cmd/server/main.go` | 服务端入口与环境变量配置 |
| `cmd/agent/main.go` | agent 入口与命令行配置 |
| `web/embed.go` + `web/index.html` + `web/app.js` + `web/styles.css` | 内嵌 Web UI |
| `deploy/Dockerfile` | 服务端多阶段构建镜像 |
| `deploy/docker-compose.yml` | NAS 部署（server + 可选 cloudflared） |
| `deploy/agent/install-windows.ps1` / `uninstall-windows.ps1` / `headless-ip-agent.service` | agent 安装脚本 |
| `README.md` | 部署与使用说明 |

---

### Task 0: Go 工具链与项目初始化

**Files:**
- Create: `go.mod`

- [ ] **Step 1: 安装 Go 1.27.4 到独立目录（无需管理员权限）**

Run（PowerShell）:
```powershell
New-Item -ItemType Directory -Force D:\FP\.tools | Out-Null
Invoke-WebRequest -Uri "https://golang.google.cn/dl/go1.27.4.windows-amd64.zip" -OutFile "D:\FP\.tools\go.zip"
Expand-Archive "D:\FP\.tools\go.zip" -DestinationPath "D:\FP\.tools" -Force
D:\FP\.tools\go\bin\go.exe version
```

Expected: `go version go1.27.4 windows/amd64`

- [ ] **Step 2: 设置模块代理并初始化 go.mod**

Run:
```powershell
$env:GOPROXY = "https://goproxy.cn,direct"
cd D:\FP\无头骑士IP
D:\FP\.tools\go\bin\go.exe mod init headlessknight
```

Expected: `go: creating new go.mod: module headlessknight`

- [ ] **Step 3: 添加上游依赖**

Run:
```powershell
D:\FP\.tools\go\bin\go.exe get modernc.org/sqlite@latest
D:\FP\.tools\go\bin\go.exe get golang.org/x/crypto@latest
```

Expected: go.mod 中出现两个 require，生成 go.sum，无报错。

- [ ] **Step 4: 创建目录骨架与 .gitignore**

Run:
```powershell
New-Item -ItemType Directory -Force cmd\server, cmd\agent, internal\shared, internal\store, internal\server, internal\agent, web, deploy\agent | Out-Null
```

`.gitignore`:
```gitignore
dist/
data/
tmp-data/
tmp-agent/
deploy/data/
```

- [ ] **Step 5: Commit**

```powershell
git add go.mod go.sum .gitignore
git commit -m "chore: initialize Go module with sqlite and bcrypt"
```

---

### Task 1: 共用类型与主 IP 选择

**Files:**
- Create: `internal/shared/types.go`
- Test: `internal/shared/types_test.go`

- [ ] **Step 1: 写失败测试**

`internal/shared/types_test.go`:
```go
package shared

import "testing"

func TestIsUsableIPv4(t *testing.T) {
	cases := map[string]bool{
		"192.168.1.10": true,
		"10.0.0.2":     true,
		"127.0.0.1":    false,
		"169.254.3.4":  false,
		"::1":          false,
		"not-an-ip":    false,
	}
	for ip, want := range cases {
		if got := IsUsableIPv4(ip); got != want {
			t.Errorf("IsUsableIPv4(%q) = %v, want %v", ip, got, want)
		}
	}
}

func TestPrimaryIPv4PrefersPrimaryInterface(t *testing.T) {
	ifs := []Interface{
		{Name: "lo", IPv4: []string{"127.0.0.1"}},
		{Name: "eth0", IPv4: []string{"169.254.1.2", "192.168.1.5"}},
		{Name: "eth1", IPv4: []string{"10.0.0.2"}, IsPrimary: true},
	}
	if got := PrimaryIPv4(ifs); got != "10.0.0.2" {
		t.Fatalf("PrimaryIPv4() = %q, want 10.0.0.2", got)
	}
}

func TestPrimaryIPv4FallsBackToFirstUsable(t *testing.T) {
	ifs := []Interface{
		{Name: "lo", IPv4: []string{"127.0.0.1"}},
		{Name: "eth0", IPv4: []string{"169.254.1.2", "192.168.1.5"}},
	}
	if got := PrimaryIPv4(ifs); got != "192.168.1.5" {
		t.Fatalf("PrimaryIPv4() = %q, want 192.168.1.5", got)
	}
}

func TestPrimaryIPv4Empty(t *testing.T) {
	if got := PrimaryIPv4(nil); got != "" {
		t.Fatalf("PrimaryIPv4(nil) = %q, want empty", got)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/shared -v`
Expected: FAIL，`undefined: IsUsableIPv4` 等编译错误。

- [ ] **Step 3: 实现类型与逻辑**

`internal/shared/types.go`:
```go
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
```

- [ ] **Step 4: 运行测试确认通过**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/shared -v`
Expected: 4 个测试全部 PASS。

- [ ] **Step 5: Commit**

```powershell
git add internal/shared
git commit -m "feat: add shared report types and primary IP selection"
```

---

### Task 2: SQLite 存储层

**Files:**
- Create: `internal/store/store.go`
- Test: `internal/store/store_test.go`

- [ ] **Step 1: 写失败测试**

`internal/store/store_test.go`:
```go
package store

import (
	"errors"
	"testing"
	"time"

	"headlessknight/internal/shared"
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
	hosts, _ := st.ListHosts(now.Add(30 * time.Second))
	if !hosts[0].Online {
		t.Fatal("host should be online at exactly 30s")
	}
	hosts, _ = st.ListHosts(now.Add(31 * time.Second))
	if hosts[0].Online {
		t.Fatal("host should be offline at 31s")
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
```

- [ ] **Step 2: 运行测试确认失败**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/store -v`
Expected: FAIL，`undefined: Open` 等编译错误。

- [ ] **Step 3: 实现存储层**

`internal/store/store.go`:
```go
// Package store 提供基于 SQLite 的主机数据持久化。
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"headlessknight/internal/shared"
)

// OnlineTimeout 是判定主机离线的阈值：超过 3 个上报周期未收到心跳。
const OnlineTimeout = 30 * time.Second

// ErrNotFound 表示记录不存在。
var ErrNotFound = errors.New("not found")

// Host 是主机对外展示的完整信息。
type Host struct {
	ID            int64              `json:"id"`
	AgentID       string             `json:"agent_id"`
	Hostname      string             `json:"hostname"`
	DisplayName   string             `json:"display_name"`
	Note          string             `json:"note"`
	GroupName     string             `json:"group_name"`
	Tags          []string           `json:"tags"`
	OS            string             `json:"os"`
	Arch          string             `json:"arch"`
	AgentVersion  string             `json:"agent_version"`
	UptimeSeconds int64              `json:"uptime_seconds"`
	FirstSeen     time.Time          `json:"first_seen"`
	LastSeen      time.Time          `json:"last_seen"`
	Online        bool               `json:"online"`
	PrimaryIP     string             `json:"primary_ip"`
	WOLSupported  bool               `json:"wol_supported"`
	Interfaces    []shared.Interface `json:"interfaces"`
}

// Patch 描述可编辑的主机元数据，nil 字段表示不修改。
type Patch struct {
	DisplayName *string   `json:"display_name"`
	Note        *string   `json:"note"`
	GroupName   *string   `json:"group_name"`
	Tags        *[]string `json:"tags"`
}

// Store 封装 SQLite 连接。
type Store struct {
	db *sql.DB
}

var schemaStmts = []string{
	`CREATE TABLE IF NOT EXISTS hosts (
		id             INTEGER PRIMARY KEY AUTOINCREMENT,
		agent_id       TEXT NOT NULL UNIQUE,
		hostname       TEXT NOT NULL,
		display_name   TEXT,
		note           TEXT,
		group_name     TEXT,
		tags           TEXT,
		os             TEXT,
		arch           TEXT,
		agent_version  TEXT,
		uptime_seconds INTEGER,
		first_seen     TEXT NOT NULL,
		last_seen      TEXT NOT NULL
	)`,
	`CREATE TABLE IF NOT EXISTS interfaces (
		id         INTEGER PRIMARY KEY AUTOINCREMENT,
		host_id    INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
		if_name    TEXT NOT NULL,
		mac        TEXT,
		ipv4       TEXT,
		ipv6       TEXT,
		is_primary INTEGER NOT NULL DEFAULT 0
	)`,
	`CREATE INDEX IF NOT EXISTS idx_interfaces_host ON interfaces(host_id)`,
	`CREATE TABLE IF NOT EXISTS settings (
		key   TEXT PRIMARY KEY,
		value TEXT NOT NULL
	)`,
}

// Open 打开（必要时创建）数据库并初始化表结构。
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, pragma := range []string{
		`PRAGMA busy_timeout = 5000`,
		`PRAGMA journal_mode = WAL`,
		`PRAGMA foreign_keys = ON`,
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("pragma: %w", err)
		}
	}
	for _, stmt := range schemaStmts {
		if _, err := db.Exec(stmt); err != nil {
			db.Close()
			return nil, fmt.Errorf("migrate: %w", err)
		}
	}
	return &Store{db: db}, nil
}

// Close 关闭数据库连接。
func (s *Store) Close() error { return s.db.Close() }

// UpsertReport 按 agent_id 插入或更新主机，并整体替换其网卡列表。
func (s *Store) UpsertReport(r shared.Report, now time.Time) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	lastSeen := now.UTC().Format(time.RFC3339)
	var hostID int64
	err = tx.QueryRow(`SELECT id FROM hosts WHERE agent_id = ?`, r.AgentID).Scan(&hostID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		res, err := tx.Exec(
			`INSERT INTO hosts (agent_id, hostname, os, arch, agent_version, uptime_seconds, first_seen, last_seen)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			r.AgentID, r.Hostname, r.OS, r.Arch, r.AgentVersion, r.UptimeSeconds, lastSeen, lastSeen,
		)
		if err != nil {
			return err
		}
		hostID, err = res.LastInsertId()
		if err != nil {
			return err
		}
	case err != nil:
		return err
	default:
		if _, err := tx.Exec(
			`UPDATE hosts SET hostname = ?, os = ?, arch = ?, agent_version = ?, uptime_seconds = ?, last_seen = ? WHERE id = ?`,
			r.Hostname, r.OS, r.Arch, r.AgentVersion, r.UptimeSeconds, lastSeen, hostID,
		); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(`DELETE FROM interfaces WHERE host_id = ?`, hostID); err != nil {
		return err
	}
	for _, ifc := range r.Interfaces {
		if _, err := tx.Exec(
			`INSERT INTO interfaces (host_id, if_name, mac, ipv4, ipv6, is_primary) VALUES (?, ?, ?, ?, ?, ?)`,
			hostID, ifc.Name, ifc.MAC, strings.Join(ifc.IPv4, ","), strings.Join(ifc.IPv6, ","), boolToInt(ifc.IsPrimary),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ListHosts 返回全部主机，附带在线状态、主 IP 与网卡信息。
func (s *Store) ListHosts(now time.Time) ([]Host, error) {
	rows, err := s.db.Query(
		`SELECT id, agent_id, hostname, COALESCE(display_name, ''), COALESCE(note, ''),
		        COALESCE(group_name, ''), COALESCE(tags, ''), COALESCE(os, ''), COALESCE(arch, ''),
		        COALESCE(agent_version, ''), COALESCE(uptime_seconds, 0), first_seen, last_seen
		 FROM hosts ORDER BY last_seen DESC`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	hosts := make([]Host, 0)
	index := make(map[int64]int)
	for rows.Next() {
		var h Host
		var tags, firstSeen, lastSeen string
		if err := rows.Scan(&h.ID, &h.AgentID, &h.Hostname, &h.DisplayName, &h.Note, &h.GroupName,
			&tags, &h.OS, &h.Arch, &h.AgentVersion, &h.UptimeSeconds, &firstSeen, &lastSeen); err != nil {
			return nil, err
		}
		h.Tags = splitList(tags)
		h.FirstSeen = parseTime(firstSeen)
		h.LastSeen = parseTime(lastSeen)
		h.Online = now.Sub(h.LastSeen) <= OnlineTimeout
		h.Interfaces = make([]shared.Interface, 0)
		hosts = append(hosts, h)
		index[h.ID] = len(hosts) - 1
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	ifRows, err := s.db.Query(
		`SELECT host_id, if_name, COALESCE(mac, ''), COALESCE(ipv4, ''), COALESCE(ipv6, ''), is_primary
		 FROM interfaces ORDER BY is_primary DESC, id`,
	)
	if err != nil {
		return nil, err
	}
	defer ifRows.Close()
	for ifRows.Next() {
		var hostID int64
		var ifc shared.Interface
		var ipv4, ipv6 string
		var primary int
		if err := ifRows.Scan(&hostID, &ifc.Name, &ifc.MAC, &ipv4, &ipv6, &primary); err != nil {
			return nil, err
		}
		ifc.IPv4 = splitList(ipv4)
		ifc.IPv6 = splitList(ipv6)
		ifc.IsPrimary = primary == 1
		if i, ok := index[hostID]; ok {
			hosts[i].Interfaces = append(hosts[i].Interfaces, ifc)
		}
	}
	if err := ifRows.Err(); err != nil {
		return nil, err
	}

	for i := range hosts {
		hosts[i].PrimaryIP = shared.PrimaryIPv4(hosts[i].Interfaces)
	}
	return hosts, nil
}

// GetHost 返回单台主机。
func (s *Store) GetHost(id int64) (Host, error) {
	hosts, err := s.ListHosts(time.Now())
	if err != nil {
		return Host{}, err
	}
	for _, h := range hosts {
		if h.ID == id {
			return h, nil
		}
	}
	return Host{}, ErrNotFound
}

// UpdateHost 更新主机元数据并返回更新后的记录。
func (s *Store) UpdateHost(id int64, p Patch) (Host, error) {
	h, err := s.GetHost(id)
	if err != nil {
		return Host{}, err
	}
	if p.DisplayName != nil {
		h.DisplayName = *p.DisplayName
	}
	if p.Note != nil {
		h.Note = *p.Note
	}
	if p.GroupName != nil {
		h.GroupName = *p.GroupName
	}
	if p.Tags != nil {
		h.Tags = *p.Tags
	}
	if _, err := s.db.Exec(
		`UPDATE hosts SET display_name = ?, note = ?, group_name = ?, tags = ? WHERE id = ?`,
		h.DisplayName, h.Note, h.GroupName, strings.Join(h.Tags, ","), id,
	); err != nil {
		return Host{}, err
	}
	return s.GetHost(id)
}

// DeleteHost 删除主机及其网卡记录。
func (s *Store) DeleteHost(id int64) error {
	res, err := s.db.Exec(`DELETE FROM hosts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// GetSetting 读取设置项，不存在时返回 ErrNotFound。
func (s *Store) GetSetting(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

// SetSetting 写入或覆盖设置项。
func (s *Store) SetSetting(key, value string) error {
	_, err := s.db.Exec(
		`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		key, value,
	)
	return err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func splitList(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ",")
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/store -v`
Expected: 全部 PASS（首次运行会编译 modernc.org/sqlite，耗时较长）。

- [ ] **Step 5: Commit**

```powershell
git add internal/store
git commit -m "feat: add sqlite store with report upsert and host management"
```

---

### Task 3: 认证（密码哈希与会话 Cookie）

**Files:**
- Create: `internal/server/auth.go`
- Test: `internal/server/auth_test.go`

- [ ] **Step 1: 写失败测试**

`internal/server/auth_test.go`:
```go
package server

import (
	"net/http/httptest"
	"testing"
	"time"
)

func testAuth(t *testing.T) *Auth {
	t.Helper()
	hash, err := HashPassword("secret123")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}
	return NewAuth([]byte("test-secret-key-material-123456"), hash)
}

func TestVerifyPassword(t *testing.T) {
	a := testAuth(t)
	if !a.VerifyPassword("secret123") {
		t.Fatal("correct password rejected")
	}
	if a.VerifyPassword("wrong") {
		t.Fatal("wrong password accepted")
	}
}

func TestSessionCookieRoundTrip(t *testing.T) {
	a := testAuth(t)
	now := time.Now()
	cookie := a.NewCookie(now)
	if !cookie.HttpOnly {
		t.Fatal("cookie must be HttpOnly")
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(cookie)
	if !a.Valid(req) {
		t.Fatal("fresh cookie should be valid")
	}
}

func TestSessionCookieRejectsTamperedValue(t *testing.T) {
	a := testAuth(t)
	cookie := a.NewCookie(time.Now())
	cookie.Value = cookie.Value + "x"
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(cookie)
	if a.Valid(req) {
		t.Fatal("tampered cookie accepted")
	}
}

func TestSessionCookieRejectsExpired(t *testing.T) {
	a := testAuth(t)
	expired := a.NewCookie(time.Now().Add(-8 * 24 * time.Hour))
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(expired)
	if a.Valid(req) {
		t.Fatal("expired cookie accepted")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/server -run TestVerifyPassword -v`
Expected: FAIL，`undefined: HashPassword` 等编译错误。

- [ ] **Step 3: 实现认证**

`internal/server/auth.go`:
```go
package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const sessionCookieName = "hk_session"
const sessionTTL = 7 * 24 * time.Hour

// Auth 负责管理员密码校验与无状态会话 Cookie。
type Auth struct {
	secret       []byte
	passwordHash []byte
}

// NewAuth 使用 HMAC 密钥与 bcrypt 哈希构造认证器。
func NewAuth(secret, passwordHash []byte) *Auth {
	return &Auth{secret: secret, passwordHash: passwordHash}
}

// HashPassword 生成 bcrypt 哈希。
func HashPassword(password string) ([]byte, error) {
	return bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
}

// VerifyPassword 校验管理密码。
func (a *Auth) VerifyPassword(password string) bool {
	return bcrypt.CompareHashAndPassword(a.passwordHash, []byte(password)) == nil
}

// NewCookie 生成签名会话 Cookie。
func (a *Auth) NewCookie(now time.Time) *http.Cookie {
	expires := now.Add(sessionTTL)
	payload := strconv.FormatInt(expires.Unix(), 10)
	mac := hmac.New(sha256.New, a.secret)
	mac.Write([]byte(payload))
	value := payload + "." + hex.EncodeToString(mac.Sum(nil))
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Expires:  expires,
	}
}

// ExpiredCookie 返回用于登出的过期 Cookie。
func (a *Auth) ExpiredCookie() *http.Cookie {
	return &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Expires:  time.Unix(0, 0),
		MaxAge:   -1,
	}
}

// Valid 校验请求携带的会话 Cookie。
func (a *Auth) Valid(r *http.Request) bool {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		return false
	}
	parts := strings.SplitN(cookie.Value, ".", 2)
	if len(parts) != 2 {
		return false
	}
	expires, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Now().Unix() > expires {
		return false
	}
	mac := hmac.New(sha256.New, a.secret)
	mac.Write([]byte(parts[0]))
	want := []byte(hex.EncodeToString(mac.Sum(nil)))
	return hmac.Equal([]byte(parts[1]), want)
}

// Require 是要求有效会话的中间件。
func (a *Auth) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !a.Valid(r) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/server -v`
Expected: 4 个测试 PASS，无编译错误（本任务不依赖 `writeJSON`）。

- [ ] **Step 5: Commit**

```powershell
git add internal/server/auth.go internal/server/auth_test.go
git commit -m "feat: add password auth and signed session cookies"
```

---

### Task 4: WoL 魔术包发送

**Files:**
- Create: `internal/server/wol.go`
- Test: `internal/server/wol_test.go`

- [ ] **Step 1: 写失败测试**

`internal/server/wol_test.go`:
```go
package server

import (
	"bytes"
	"testing"
)

func TestBuildMagicPacket(t *testing.T) {
	pkt, err := buildMagicPacket("AA:BB:CC:DD:EE:FF")
	if err != nil {
		t.Fatalf("buildMagicPacket: %v", err)
	}
	if len(pkt) != 102 {
		t.Fatalf("packet length = %d, want 102", len(pkt))
	}
	if !bytes.Equal(pkt[:6], []byte{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}) {
		t.Fatal("packet does not start with 6 x 0xFF")
	}
	mac := []byte{0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF}
	for i := 0; i < 16; i++ {
		start := 6 + i*6
		if !bytes.Equal(pkt[start:start+6], mac) {
			t.Fatalf("repetition %d mismatch", i)
		}
	}
}

func TestBuildMagicPacketAcceptsDashFormat(t *testing.T) {
	if _, err := buildMagicPacket("aa-bb-cc-dd-ee-ff"); err != nil {
		t.Fatalf("dash format rejected: %v", err)
	}
}

func TestBuildMagicPacketRejectsInvalid(t *testing.T) {
	cases := []string{"", "aa:bb", "zz:bb:cc:dd:ee:ff", "aa:bb:cc:dd:ee:ff:00"}
	for _, c := range cases {
		if _, err := buildMagicPacket(c); err == nil {
			t.Fatalf("buildMagicPacket(%q) should fail", c)
		}
	}
}

func TestSameSubnet24(t *testing.T) {
	if !sameSubnet24("192.168.1.23", "192.168.1.255") {
		t.Fatal("same /24 should match")
	}
	if sameSubnet24("192.168.2.23", "192.168.1.255") {
		t.Fatal("different /24 should not match")
	}
	if !sameSubnet24("10.0.0.5", "255.255.255.255") {
		t.Fatal("global broadcast should always be supported")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/server -run TestBuildMagicPacket -v`
Expected: FAIL，`undefined: buildMagicPacket` 编译错误。

- [ ] **Step 3: 实现 WoL**

`internal/server/wol.go`:
```go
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
```

- [ ] **Step 4: 运行测试确认通过**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/server -run "TestBuildMagicPacket|TestSameSubnet" -v`
Expected: 4 个测试 PASS。

- [ ] **Step 5: Commit**

```powershell
git add internal/server/wol.go internal/server/wol_test.go
git commit -m "feat: add wake-on-lan magic packet sender"
```

---

### Task 5: SSE 广播 Hub

**Files:**
- Create: `internal/server/hub.go`
- Test: `internal/server/hub_test.go`

- [ ] **Step 1: 写失败测试**

`internal/server/hub_test.go`:
```go
package server

import "testing"

func TestHubPublishToSubscribers(t *testing.T) {
	h := NewHub()
	a := h.Subscribe()
	b := h.Subscribe()
	h.Publish("changed")
	for name, ch := range map[string]chan string{"a": a, "b": b} {
		select {
		case msg := <-ch:
			if msg != "changed" {
				t.Fatalf("%s got %q", name, msg)
			}
		default:
			t.Fatalf("%s did not receive message", name)
		}
	}
}

func TestHubUnsubscribe(t *testing.T) {
	h := NewHub()
	ch := h.Subscribe()
	h.Unsubscribe(ch)
	if _, ok := <-ch; ok {
		t.Fatal("channel should be closed after unsubscribe")
	}
	h.Publish("ignored") // 不应 panic
}

func TestHubSlowSubscriberDoesNotBlock(t *testing.T) {
	h := NewHub()
	ch := h.Subscribe()
	for i := 0; i < 10; i++ {
		h.Publish("x")
	}
	if len(ch) > cap(ch) {
		t.Fatal("buffer overflow")
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/server -run TestHub -v`
Expected: FAIL，`undefined: NewHub` 编译错误。

- [ ] **Step 3: 实现 Hub**

`internal/server/hub.go`:
```go
package server

import "sync"

// Hub 维护 SSE 订阅者集合，向所有订阅者非阻塞广播消息。
type Hub struct {
	mu          sync.Mutex
	subscribers map[chan string]struct{}
}

// NewHub 创建 Hub。
func NewHub() *Hub {
	return &Hub{subscribers: make(map[chan string]struct{})}
}

// Subscribe 注册一个新订阅者。
func (h *Hub) Subscribe() chan string {
	ch := make(chan string, 4)
	h.mu.Lock()
	h.subscribers[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

// Unsubscribe 移除订阅者并关闭其通道。
func (h *Hub) Unsubscribe(ch chan string) {
	h.mu.Lock()
	delete(h.subscribers, ch)
	h.mu.Unlock()
	close(ch)
}

// Publish 向所有订阅者投递消息，通道满则丢弃。
func (h *Hub) Publish(msg string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subscribers {
		select {
		case ch <- msg:
		default:
		}
	}
}
```

- [ ] **Step 4: 运行测试确认通过**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/server -run TestHub -v`
Expected: 3 个测试 PASS。

- [ ] **Step 5: Commit**

```powershell
git add internal/server/hub.go internal/server/hub_test.go
git commit -m "feat: add SSE broadcast hub"
```

---

### Task 6: HTTP handlers 与服务端组装

**Files:**
- Create: `internal/server/api.go`
- Create: `internal/server/server.go`
- Test: `internal/server/api_test.go`

- [ ] **Step 1: 写失败测试**

`internal/server/api_test.go`:
```go
package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"headlessknight/internal/shared"
	"headlessknight/internal/store"
)

type testServer struct {
	srv    *Server
	host   string
	client *http.Client
}

func newTestServer(t *testing.T) *testServer {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	hash, err := HashPassword("pw")
	if err != nil {
		t.Fatal(err)
	}
	auth := NewAuth([]byte("test-secret-key-material-123456"), hash)
	srv := New(st, auth, "agent-token", "255.255.255.255")
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	client := ts.Client()
	client.Jar = jar
	// 先登录以复用 Cookie
	body, _ := json.Marshal(map[string]string{"password": "pw"})
	resp, err := client.Post(ts.URL+"/api/v1/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login status = %d", resp.StatusCode)
	}
	return &testServer{srv: srv, host: ts.URL, client: client}
}

func sampleBody() []byte {
	rep := shared.Report{
		AgentID:       "agent-1",
		Hostname:      "node-01",
		OS:            "linux",
		Arch:          "amd64",
		AgentVersion:  "0.1.0",
		UptimeSeconds: 10,
		Interfaces: []shared.Interface{
			{Name: "eth0", MAC: "aa:bb:cc:dd:ee:ff", IPv4: []string{"192.168.1.23"}, IsPrimary: true},
		},
	}
	b, _ := json.Marshal(rep)
	return b
}

func TestReportRequiresAgentToken(t *testing.T) {
	ts := newTestServer(t)
	resp, err := http.Post(ts.host+"/api/v1/report", "application/json", bytes.NewReader(sampleBody()))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestReportAcceptedWithToken(t *testing.T) {
	ts := newTestServer(t)
	req, _ := http.NewRequest("POST", ts.host+"/api/v1/report", bytes.NewReader(sampleBody()))
	req.Header.Set("Authorization", "Bearer agent-token")
	req.Header.Set("Content-Type", "application/json")
	resp, err := ts.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
}

func TestReportRejectsMissingFields(t *testing.T) {
	ts := newTestServer(t)
	req, _ := http.NewRequest("POST", ts.host+"/api/v1/report", bytes.NewReader([]byte(`{"agent_id":"a"}`)))
	req.Header.Set("Authorization", "Bearer agent-token")
	resp, err := ts.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}

func TestHostsRequiresLogin(t *testing.T) {
	ts := newTestServer(t)
	resp, err := http.Get(ts.host + "/api/v1/hosts") // 无 Cookie 的新客户端
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestListPatchDeleteFlow(t *testing.T) {
	ts := newTestServer(t)
	req, _ := http.NewRequest("POST", ts.host+"/api/v1/report", bytes.NewReader(sampleBody()))
	req.Header.Set("Authorization", "Bearer agent-token")
	resp, err := ts.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	resp, err = ts.client.Get(ts.host + "/api/v1/hosts")
	if err != nil {
		t.Fatal(err)
	}
	var hosts []store.Host
	json.NewDecoder(resp.Body).Decode(&hosts)
	resp.Body.Close()
	if len(hosts) != 1 || hosts[0].PrimaryIP != "192.168.1.23" {
		t.Fatalf("unexpected hosts: %+v", hosts)
	}
	id := hosts[0].ID

	patch := `{"display_name":"客厅主机","group_name":"客厅","tags":["linux","下载"]}`
	req, _ = http.NewRequest("PATCH", ts.host+"/api/v1/hosts/"+itoa(id), bytes.NewReader([]byte(patch)))
	resp, err = ts.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var updated store.Host
	json.NewDecoder(resp.Body).Decode(&updated)
	resp.Body.Close()
	if updated.DisplayName != "客厅主机" || updated.GroupName != "客厅" || len(updated.Tags) != 2 {
		t.Fatalf("unexpected updated: %+v", updated)
	}

	req, _ = http.NewRequest("DELETE", ts.host+"/api/v1/hosts/"+itoa(id), nil)
	resp, err = ts.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d", resp.StatusCode)
	}

	resp, _ = ts.client.Get(ts.host + "/api/v1/hosts")
	json.NewDecoder(resp.Body).Decode(&hosts)
	resp.Body.Close()
	if len(hosts) != 0 {
		t.Fatalf("hosts after delete = %d", len(hosts))
	}
}

func TestWOLSendsPacket(t *testing.T) {
	ts := newTestServer(t)
	var gotMAC, gotBroadcast string
	var gotPort int
	ts.srv.SendWOL = func(mac, broadcast string, port int) error {
		gotMAC, gotBroadcast, gotPort = mac, broadcast, port
		return nil
	}
	req, _ := http.NewRequest("POST", ts.host+"/api/v1/report", bytes.NewReader(sampleBody()))
	req.Header.Set("Authorization", "Bearer agent-token")
	resp, _ := ts.client.Do(req)
	resp.Body.Close()
	resp, _ = ts.client.Get(ts.host + "/api/v1/hosts")
	var hosts []store.Host
	json.NewDecoder(resp.Body).Decode(&hosts)
	resp.Body.Close()

	req, _ = http.NewRequest("POST", ts.host+"/api/v1/hosts/"+itoa(hosts[0].ID)+"/wol", bytes.NewReader([]byte(`{"broadcast":"192.168.1.255","port":7}`)))
	resp, err := ts.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("wol status = %d", resp.StatusCode)
	}
	if gotMAC != "aa:bb:cc:dd:ee:ff" || gotBroadcast != "192.168.1.255" || gotPort != 7 {
		t.Fatalf("got mac=%q broadcast=%q port=%d", gotMAC, gotBroadcast, gotPort)
	}
}

func TestLoginRejectsWrongPassword(t *testing.T) {
	ts := newTestServer(t)
	body := bytes.NewReader([]byte(`{"password":"wrong"}`))
	resp, err := ts.client.Post(ts.host+"/api/v1/auth/login", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestHealth(t *testing.T) {
	ts := newTestServer(t)
	resp, err := http.Get(ts.host + "/api/v1/health")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
}

func TestWOLSupportedFlag(t *testing.T) {
	ts := newTestServer(t)
	ts.srv.WolBroadcast = "192.168.1.255"
	req, _ := http.NewRequest("POST", ts.host+"/api/v1/report", bytes.NewReader(sampleBody()))
	req.Header.Set("Authorization", "Bearer agent-token")
	resp, _ := ts.client.Do(req)
	resp.Body.Close()
	resp, _ = ts.client.Get(ts.host + "/api/v1/hosts")
	var hosts []store.Host
	json.NewDecoder(resp.Body).Decode(&hosts)
	resp.Body.Close()
	if !hosts[0].WOLSupported {
		t.Fatal("wol_supported should be true for same /24")
	}
}

func itoa(v int64) string {
	return fmt.Sprintf("%d", v)
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/server -run TestReport -v`
Expected: FAIL，`undefined: New` 编译错误。

- [ ] **Step 3: 实现 handlers 与 Server 组装**

`internal/server/server.go`:
```go
package server

import (
	"io/fs"
	"net/http"
	"time"

	"headlessknight/internal/store"
	"headlessknight/web"
)

// Server 组装全部路由与依赖。
type Server struct {
	Store        *store.Store
	Auth         *Auth
	Hub          *Hub
	AgentToken   string
	WolBroadcast string
	SendWOL      func(mac, broadcast string, port int) error
	mux          *http.ServeMux
}

// New 构造 Server 并注册路由。
func New(st *store.Store, auth *Auth, agentToken, wolBroadcast string) *Server {
	s := &Server{
		Store:        st,
		Auth:         auth,
		Hub:          NewHub(),
		AgentToken:   agentToken,
		WolBroadcast: wolBroadcast,
		SendWOL:      SendMagicPacket,
	}
	s.buildMux()
	return s
}

func (s *Server) buildMux() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/report", s.handleReport)
	mux.HandleFunc("POST /api/v1/auth/login", s.handleLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", s.handleLogout)
	mux.HandleFunc("GET /api/v1/health", s.handleHealth)

	mux.Handle("GET /api/v1/hosts", s.Auth.Require(http.HandlerFunc(s.handleListHosts)))
	mux.Handle("PATCH /api/v1/hosts/{id}", s.Auth.Require(http.HandlerFunc(s.handlePatchHost)))
	mux.Handle("DELETE /api/v1/hosts/{id}", s.Auth.Require(http.HandlerFunc(s.handleDeleteHost)))
	mux.Handle("POST /api/v1/hosts/{id}/wol", s.Auth.Require(http.HandlerFunc(s.handleWOL)))
	mux.Handle("GET /api/v1/events", s.Auth.Require(http.HandlerFunc(s.handleEvents)))

	static, err := fs.Sub(web.Files, ".")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServer(http.FS(static)))
	s.mux = mux
}

// ServeHTTP 实现 http.Handler。
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// now 便于测试注入时间。
func (s *Server) now() time.Time { return time.Now() }
```

`internal/server/api.go`:
```go
package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"headlessknight/internal/shared"
	"headlessknight/internal/store"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if token == "" || subtle.ConstantTimeCompare([]byte(token), []byte(s.AgentToken)) != 1 {
		writeError(w, http.StatusUnauthorized, "invalid agent token")
		return
	}
	var rep shared.Report
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&rep); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if rep.AgentID == "" || rep.Hostname == "" {
		writeError(w, http.StatusBadRequest, "agent_id and hostname are required")
		return
	}
	if err := s.Store.UpsertReport(rep, s.now()); err != nil {
		writeError(w, http.StatusInternalServerError, "store error")
		return
	}
	s.Hub.Publish("{}")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !s.Auth.VerifyPassword(req.Password) {
		writeError(w, http.StatusUnauthorized, "invalid password")
		return
	}
	http.SetCookie(w, s.Auth.NewCookie(s.now()))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, s.Auth.ExpiredCookie())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListHosts(w http.ResponseWriter, r *http.Request) {
	hosts, err := s.Store.ListHosts(s.now())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store error")
		return
	}
	for i := range hosts {
		hosts[i].WOLSupported = sameSubnet24(hosts[i].PrimaryIP, s.WolBroadcast)
	}
	writeJSON(w, http.StatusOK, hosts)
}

func (s *Server) handlePatchHost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	var patch store.Patch
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	host, err := s.Store.UpdateHost(id, patch)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "host not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store error")
		return
	}
	host.WOLSupported = sameSubnet24(host.PrimaryIP, s.WolBroadcast)
	s.Hub.Publish("{}")
	writeJSON(w, http.StatusOK, host)
}

func (s *Server) handleDeleteHost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if err := s.Store.DeleteHost(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "host not found")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "store error")
		return
	}
	s.Hub.Publish("{}")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleWOL(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	host, err := s.Store.GetHost(id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "host not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "store error")
		return
	}
	var req struct {
		Broadcast string `json:"broadcast"`
		Port      int    `json:"port"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
	if req.Broadcast == "" {
		req.Broadcast = s.WolBroadcast
	}
	if req.Port == 0 {
		req.Port = 9
	}
	if req.Port < 1 || req.Port > 65535 {
		writeError(w, http.StatusBadRequest, "invalid port")
		return
	}
	mac := ""
	for _, ifc := range host.Interfaces {
		if ifc.IsPrimary && ifc.MAC != "" {
			mac = ifc.MAC
			break
		}
	}
	if mac == "" {
		for _, ifc := range host.Interfaces {
			if ifc.MAC != "" {
				mac = ifc.MAC
				break
			}
		}
	}
	if mac == "" {
		writeError(w, http.StatusBadRequest, "host has no mac address")
		return
	}
	if err := s.SendWOL(mac, req.Broadcast, req.Port); err != nil {
		writeError(w, http.StatusBadGateway, fmt.Sprintf("send wol failed: %v", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	fmt.Fprint(w, "event: ready\ndata: {}\n\n")
	flusher.Flush()

	ch := s.Hub.Subscribe()
	defer s.Hub.Unsubscribe(ch)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			fmt.Fprintf(w, "event: hosts\ndata: %s\n\n", msg)
			flusher.Flush()
		case <-ticker.C:
			fmt.Fprint(w, ": ping\n\n")
			flusher.Flush()
		}
	}
}
```

- [ ] **Step 4: 确认测试文件可编译**

检查 `internal/server/api_test.go` 的 import 与 Step 1 完全一致（含 `net/http/cookiejar`、`fmt`），文件末尾无多余语句。

- [ ] **Step 4: 创建 web 包占位文件（保证本任务可编译）**

`web/embed.go`:
```go
// Package web 内嵌前端静态资源。
package web

import "embed"

// Files 包含全部前端文件，由 server 直接托管。
//go:embed index.html app.js styles.css
var Files embed.FS
```

`web/index.html`（占位，Task 11 替换为完整 UI）:
```html
<!DOCTYPE html>
<html lang="zh-CN"><head><meta charset="utf-8"><title>无头骑士 IP</title></head>
<body><h1>无头骑士 IP</h1></body></html>
```

`web/app.js`（占位）:
```js
// 前端逻辑将在 Task 11 实现
```

`web/styles.css`（占位）:
```css
/* 样式将在 Task 11 实现 */
```

- [ ] **Step 5: 运行测试确认通过**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/server -v`
Expected: 全部 PASS（web 包占位文件已在 Step 4 创建）。

- [ ] **Step 6: Commit**

```powershell
git add internal/server web
git commit -m "feat: add HTTP API, auth middleware, SSE and WOL endpoints"
```

---

### Task 7: 服务端入口

**Files:**
- Create: `cmd/server/main.go`

- [ ] **Step 1: 实现入口**

`cmd/server/main.go`:
```go
package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"headlessknight/internal/server"
	"headlessknight/internal/store"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	listenAddr := env("LISTEN_ADDR", ":8080")
	dataDir := env("DATA_DIR", "./data")
	adminPassword := os.Getenv("ADMIN_PASSWORD")
	agentToken := os.Getenv("AGENT_TOKEN")
	wolBroadcast := env("WOL_BROADCAST", "255.255.255.255")

	if adminPassword == "" || agentToken == "" {
		log.Fatal("ADMIN_PASSWORD and AGENT_TOKEN environment variables are required")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		log.Fatalf("create data dir: %v", err)
	}
	st, err := store.Open(filepath.Join(dataDir, "headless-ip.db"))
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	passwordHash, err := st.GetSetting("admin_password_hash")
	if errors.Is(err, store.ErrNotFound) {
		hashed, hashErr := server.HashPassword(adminPassword)
		if hashErr != nil {
			log.Fatalf("hash password: %v", hashErr)
		}
		passwordHash = string(hashed)
		if setErr := st.SetSetting("admin_password_hash", passwordHash); setErr != nil {
			log.Fatalf("save password: %v", setErr)
		}
		log.Print("admin password initialized from ADMIN_PASSWORD")
	} else if err != nil {
		log.Fatalf("read password setting: %v", err)
	}

	sessionSecret, err := st.GetSetting("session_secret")
	if errors.Is(err, store.ErrNotFound) {
		buf := make([]byte, 32)
		if _, randErr := rand.Read(buf); randErr != nil {
			log.Fatalf("generate session secret: %v", randErr)
		}
		sessionSecret = hex.EncodeToString(buf)
		if setErr := st.SetSetting("session_secret", sessionSecret); setErr != nil {
			log.Fatalf("save session secret: %v", setErr)
		}
	} else if err != nil {
		log.Fatalf("read session secret: %v", err)
	}
	secretBytes, err := hex.DecodeString(sessionSecret)
	if err != nil {
		log.Fatalf("decode session secret: %v", err)
	}

	srv := server.New(st, server.NewAuth(secretBytes, []byte(passwordHash)), agentToken, wolBroadcast)
	httpServer := &http.Server{
		Addr:              listenAddr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
	}
	log.Printf("headless-knight-ip server listening on %s", listenAddr)
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("serve: %v", err)
	}
}
```

- [ ] **Step 2: 编译验证**

Run: `D:\FP\.tools\go\bin\go.exe build ./...`
Expected: 编译通过，退出码 0。

- [ ] **Step 3: 本地启动冒烟测试**

Run:
```powershell
$env:ADMIN_PASSWORD="test123"; $env:AGENT_TOKEN="agent-test"; $env:DATA_DIR=".\tmp-data"
D:\FP\.tools\go\bin\go.exe run ./cmd/server
```
另开终端验证：
```powershell
curl.exe -s http://localhost:8080/api/v1/health
```
Expected: `{"status":"ok"}`

测试完成后停止进程并删除 `tmp-data`（不提交）。

- [ ] **Step 4: Commit**

```powershell
git add cmd/server
git commit -m "feat: add server entrypoint with env config"
```

---

### Task 8: Agent 采集与 agent_id

**Files:**
- Create: `internal/agent/collect.go`
- Create: `internal/agent/agent_id.go`
- Create: `internal/agent/uptime_windows.go`
- Create: `internal/agent/uptime_linux.go`
- Create: `internal/agent/uptime_other.go`
- Test: `internal/agent/collect_test.go`
- Test: `internal/agent/agent_id_test.go`

- [ ] **Step 1: 写失败测试**

`internal/agent/collect_test.go`:
```go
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
	if !got[0].IsPrimary {
		t.Fatal("first interface with IPv4 should be primary")
	}
	if len(got[1].IPv4) != 1 || got[1].IPv4[0] != "192.168.1.23" {
		t.Fatalf("link-local should be filtered, got %v", got[1].IPv4)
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
```

`internal/agent/agent_id_test.go`:
```go
package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadOrCreateAgentIDPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "agent_id")
	id1, err := LoadOrCreateAgentID(path)
	if err != nil {
		t.Fatalf("first load: %v", err)
	}
	if len(id1) != 36 {
		t.Fatalf("agent id length = %d, want 36 (%q)", len(id1), id1)
	}
	id2, err := LoadOrCreateAgentID(path)
	if err != nil {
		t.Fatalf("second load: %v", err)
	}
	if id1 != id2 {
		t.Fatalf("agent id changed: %q -> %q", id1, id2)
	}
}

func TestLoadOrCreateAgentIDReplacesEmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent_id")
	if err := os.WriteFile(path, []byte("  \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := LoadOrCreateAgentID(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(id) != 36 {
		t.Fatalf("agent id = %q", id)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/agent -v`
Expected: FAIL，`undefined: ifaceSnapshot` 等编译错误。

- [ ] **Step 3: 实现采集与 agent_id**

`internal/agent/collect.go`:
```go
// Package agent 实现主机信息采集与上报。
package agent

import (
	"net"
	"os"
	"runtime"

	"headlessknight/internal/shared"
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
	for i := range out {
		if len(out[i].IPv4) > 0 {
			out[i].IsPrimary = true
			return out
		}
	}
	if len(out) > 0 {
		out[0].IsPrimary = true
	}
	return out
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
```

`internal/agent/agent_id.go`:
```go
package agent

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// DefaultDataDir 返回 agent 默认数据目录。
func DefaultDataDir() string {
	if runtime.GOOS == "windows" {
		if programData := os.Getenv("ProgramData"); programData != "" {
			return filepath.Join(programData, "headless-ip")
		}
	}
	return "/var/lib/headless-ip"
}

// LoadOrCreateAgentID 读取 agent_id，不存在则生成并持久化。
func LoadOrCreateAgentID(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err == nil {
		if id := strings.TrimSpace(string(data)); id != "" {
			return id, nil
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}

	id, err := newUUID()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(id), 0o644); err != nil {
		return "", err
	}
	return id, nil
}

func newUUID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}
```

`internal/agent/uptime_windows.go`:
```go
//go:build windows

package agent

import "syscall"

var (
	kernel32        = syscall.NewLazyDLL("kernel32.dll")
	procGetTickCount = kernel32.NewProc("GetTickCount64")
)

// uptimeSeconds 返回系统运行秒数（Windows）。
func uptimeSeconds() int64 {
	ms, _, _ := procGetTickCount.Call()
	return int64(ms / 1000)
}
```

`internal/agent/uptime_linux.go`:
```go
//go:build linux

package agent

import (
	"os"
	"strconv"
	"strings"
)

// uptimeSeconds 返回系统运行秒数（Linux）。
func uptimeSeconds() int64 {
	data, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(data))
	if len(fields) == 0 {
		return 0
	}
	seconds, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}
	return int64(seconds)
}
```

`internal/agent/uptime_other.go`:
```go
//go:build !windows && !linux

package agent

// uptimeSeconds 在未适配平台返回 0。
func uptimeSeconds() int64 { return 0 }
```

- [ ] **Step 4: 运行测试确认通过**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/agent -v`
Expected: 全部 PASS。

- [ ] **Step 5: Commit**

```powershell
git add internal/agent
git commit -m "feat: add agent collection, agent id persistence and uptime"
```

---

### Task 9: Agent 上报 Runner

**Files:**
- Create: `internal/agent/runner.go`
- Test: `internal/agent/runner_test.go`

- [ ] **Step 1: 写失败测试**

`internal/agent/runner_test.go`:
```go
package agent

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"headlessknight/internal/shared"
)

func TestNextBackoff(t *testing.T) {
	base := 10 * time.Second
	cases := []struct{ in, want time.Duration }{
		{10 * time.Second, 20 * time.Second},
		{20 * time.Second, 40 * time.Second},
		{40 * time.Second, 60 * time.Second},
		{60 * time.Second, 60 * time.Second},
	}
	for _, c := range cases {
		if got := nextBackoff(c.in, base); got != c.want {
			t.Fatalf("nextBackoff(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestReportOnceSendsAuthAndPayload(t *testing.T) {
	var gotAuth string
	var gotReport shared.Report
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &gotReport)
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	r := &Runner{
		ServerURL: ts.URL,
		Token:     "tok",
		AgentID:   "agent-x",
		Client:    ts.Client(),
		Build: func() shared.Report {
			return shared.Report{Hostname: "h1", OS: "linux", Arch: "amd64"}
		},
	}
	if err := r.reportOnce(context.Background()); err != nil {
		t.Fatalf("reportOnce: %v", err)
	}
	if gotAuth != "Bearer tok" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotReport.AgentID != "agent-x" || gotReport.Hostname != "h1" {
		t.Fatalf("unexpected report: %+v", gotReport)
	}
}

func TestReportOnceFailsOnNon200(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()
	r := &Runner{ServerURL: ts.URL, Token: "tok", AgentID: "a", Client: ts.Client(), Build: func() shared.Report { return shared.Report{Hostname: "h"} }}
	if err := r.reportOnce(context.Background()); err == nil {
		t.Fatal("expected error for 500 response")
	}
}

func TestRunRetriesAfterFailure(t *testing.T) {
	var calls int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.AddInt32(&calls, 1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	r := &Runner{
		ServerURL: ts.URL,
		Token:     "tok",
		AgentID:   "a",
		Interval:  20 * time.Millisecond,
		Client:    ts.Client(),
		Log:       discardLogger(),
		Build:     func() shared.Report { return shared.Report{Hostname: "h"} },
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	r.Run(ctx)
	if atomic.LoadInt32(&calls) < 2 {
		t.Fatalf("calls = %d, want at least 2", calls)
	}
}
```

- [ ] **Step 2: 运行测试确认失败**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/agent -run "TestNextBackoff|TestReportOnce|TestRun" -v`
Expected: FAIL，`undefined: Runner` 编译错误。

- [ ] **Step 3: 实现 Runner**

`internal/agent/runner.go`:
```go
package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"headlessknight/internal/shared"
)

const maxBackoff = 60 * time.Second

// Runner 定时采集并上报，失败时指数退避。
type Runner struct {
	ServerURL string
	Token     string
	AgentID   string
	Interval  time.Duration
	Client    *http.Client
	Log       *slog.Logger
	Build     func() shared.Report
}

// Run 阻塞运行上报循环，直到 ctx 取消。
func (r *Runner) Run(ctx context.Context) {
	interval := r.Interval
	if interval <= 0 {
		interval = 10 * time.Second
	}
	delay := interval
	for {
		if err := r.reportOnce(ctx); err != nil {
			r.logger().Warn("report failed", "error", err, "retry_in", delay.String())
			delay = nextBackoff(delay, interval)
		} else {
			delay = interval
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func (r *Runner) reportOnce(ctx context.Context) error {
	report := r.Build()
	report.AgentID = r.AgentID
	body, err := json.Marshal(report)
	if err != nil {
		return err
	}
	url := strings.TrimRight(r.ServerURL, "/") + "/api/v1/report"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+r.Token)

	client := r.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("server returned %d", resp.StatusCode)
	}
	return nil
}

func (r *Runner) logger() *slog.Logger {
	if r.Log != nil {
		return r.Log
	}
	return slog.Default()
}

// nextBackoff 计算下一次失败重试间隔：翻倍、下限为 base、上限 60s。
func nextBackoff(current, base time.Duration) time.Duration {
	next := current * 2
	if next < base {
		next = base
	}
	if next > maxBackoff {
		next = maxBackoff
	}
	return next
}
```

在 `internal/agent/runner_test.go` 末尾补充测试辅助函数：
```go
func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
```
并在 import 中加入 `"log/slog"`。

- [ ] **Step 4: 运行测试确认通过**

Run: `D:\FP\.tools\go\bin\go.exe test ./internal/agent -v`
Expected: 全部 PASS。

- [ ] **Step 5: Commit**

```powershell
git add internal/agent/runner.go internal/agent/runner_test.go
git commit -m "feat: add agent runner with exponential backoff"
```

---

### Task 10: Agent 入口与安装脚本

**Files:**
- Create: `cmd/agent/main.go`
- Create: `deploy/agent/install-windows.ps1`
- Create: `deploy/agent/uninstall-windows.ps1`
- Create: `deploy/agent/headless-ip-agent.service`
- Create: `deploy/agent/install-linux.sh`

- [ ] **Step 1: 实现 agent 入口**

`cmd/agent/main.go`:
```go
package main

import (
	"context"
	"flag"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"headlessknight/internal/agent"
	"headlessknight/internal/shared"
)

func env(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	serverURL := flag.String("server", env("SERVER_URL", ""), "服务端地址，例如 https://ip.example.com")
	token := flag.String("token", env("AGENT_TOKEN", ""), "Agent 上报令牌")
	dataDir := flag.String("data-dir", agent.DefaultDataDir(), "数据目录（存放 agent_id 与日志）")
	interval := flag.Duration("interval", 10*time.Second, "上报间隔")
	showVersion := flag.Bool("version", false, "打印版本号")
	flag.Parse()

	if *showVersion {
		os.Stdout.WriteString(agent.Version + "\n")
		return
	}
	if *serverURL == "" || *token == "" {
		os.Stderr.WriteString("缺少 -server 或 -token 参数（也可用 SERVER_URL / AGENT_TOKEN 环境变量）\n")
		os.Exit(2)
	}
	if err := os.MkdirAll(*dataDir, 0o755); err != nil {
		os.Stderr.WriteString("创建数据目录失败: " + err.Error() + "\n")
		os.Exit(1)
	}

	logFile, err := os.OpenFile(filepath.Join(*dataDir, "agent.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		os.Stderr.WriteString("打开日志文件失败: " + err.Error() + "\n")
		os.Exit(1)
	}
	defer logFile.Close()
	logger := slog.New(slog.NewTextHandler(io.MultiWriter(os.Stdout, logFile), nil))

	agentID, err := agent.LoadOrCreateAgentID(filepath.Join(*dataDir, "agent_id"))
	if err != nil {
		logger.Error("load agent id failed", "error", err)
		os.Exit(1)
	}
	logger.Info("agent started", "agent_id", agentID, "server", *serverURL, "interval", interval.String())

	runner := &agent.Runner{
		ServerURL: *serverURL,
		Token:     *token,
		AgentID:   agentID,
		Interval:  *interval,
		Log:       logger,
		Build: func() shared.Report {
			return agent.BuildReport(agentID)
		},
	}
	runner.Run(context.Background())
}
```

- [ ] **Step 2: 编译并手工验证上报**

Run（先确保服务端按 Task 7 方式启动，监听 8080）:
```powershell
D:\FP\.tools\go\bin\go.exe run ./cmd/agent -server http://localhost:8080 -token agent-test -interval 5s -data-dir .\tmp-agent
```
Expected: 日志出现 `agent started`；服务端日志无错误；打开 `http://localhost:8080` 登录后能看到本机（Windows）主机记录。

验证后停止 agent，删除 `tmp-agent`（不提交）。

- [ ] **Step 3: 编写安装脚本**

`deploy/agent/install-windows.ps1`:
```powershell
param(
    [Parameter(Mandatory = $true)][string]$Server,
    [Parameter(Mandatory = $true)][string]$Token,
    [string]$Interval = "10s"
)

$ErrorActionPreference = "Stop"
$exe = Join-Path $PSScriptRoot "headless-ip-agent.exe"
if (-not (Test-Path $exe)) {
    throw "未找到 $exe，请先把编译好的 agent 放到本脚本同目录"
}

$dataDir = Join-Path $env:ProgramData "headless-ip"
New-Item -ItemType Directory -Force -Path $dataDir | Out-Null

$arguments = "-server `"$Server`" -token `"$Token`" -interval $Interval -data-dir `"$dataDir`""
$action = New-ScheduledTaskAction -Execute $exe -Argument $arguments
$trigger = New-ScheduledTaskTrigger -AtStartup
$principal = New-ScheduledTaskPrincipal -UserId "SYSTEM" -LogonType ServiceAccount -RunLevel Highest

Register-ScheduledTask -TaskName "HeadlessKnightIPAgent" -Action $action -Trigger $trigger -Principal $principal -Force | Out-Null
Start-ScheduledTask -TaskName "HeadlessKnightIPAgent"

Write-Host "已安装并启动计划任务 HeadlessKnightIPAgent"
Write-Host "日志: $dataDir\agent.log"
```

`deploy/agent/uninstall-windows.ps1`:
```powershell
$ErrorActionPreference = "Stop"
Stop-ScheduledTask -TaskName "HeadlessKnightIPAgent" -ErrorAction SilentlyContinue
Unregister-ScheduledTask -TaskName "HeadlessKnightIPAgent" -Confirm:$false
Write-Host "已卸载 HeadlessKnightIPAgent"
```

`deploy/agent/headless-ip-agent.service`:
```ini
[Unit]
Description=Headless Knight IP Agent
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/headless-ip-agent -server https://ip.example.com -token CHANGE_ME -data-dir /var/lib/headless-ip
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
```

`deploy/agent/install-linux.sh`:
```bash
#!/usr/bin/env sh
set -eu

if [ $# -lt 2 ]; then
    echo "用法: $0 <服务端地址> <AGENT_TOKEN>" >&2
    exit 1
fi

SERVER="$1"
TOKEN="$2"
BIN_DIR="$(cd "$(dirname "$0")" && pwd)"

install -m 0755 "$BIN_DIR/headless-ip-agent" /usr/local/bin/headless-ip-agent
mkdir -p /var/lib/headless-ip

cat > /etc/systemd/system/headless-ip-agent.service <<EOF
[Unit]
Description=Headless Knight IP Agent
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/headless-ip-agent -server ${SERVER} -token ${TOKEN} -data-dir /var/lib/headless-ip
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now headless-ip-agent
echo "已安装并启动 headless-ip-agent"
```

- [ ] **Step 4: 交叉编译验证**

Run:
```powershell
New-Item -ItemType Directory -Force dist | Out-Null
$env:GOOS="linux"; $env:GOARCH="amd64"; D:\FP\.tools\go\bin\go.exe build -o dist\headless-ip-agent-linux-amd64 ./cmd/agent
$env:GOOS="linux"; $env:GOARCH="arm64"; D:\FP\.tools\go\bin\go.exe build -o dist\headless-ip-agent-linux-arm64 ./cmd/agent
Remove-Item Env:GOOS; Remove-Item Env:GOARCH
D:\FP\.tools\go\bin\go.exe build -o dist\headless-ip-agent.exe ./cmd/agent
D:\FP\.tools\go\bin\go.exe build -o dist\headless-ip-server.exe ./cmd/server
```
Expected: `dist/` 下生成 4 个二进制，无编译错误。`dist/` 已加入 `.gitignore`。

- [ ] **Step 5: Commit**

```powershell
git add cmd/agent deploy/agent
git commit -m "feat: add agent entrypoint and install scripts"
```

---

### Task 11: Web UI

**Files:**
- Modify: `web/index.html`
- Modify: `web/app.js`
- Modify: `web/styles.css`

- [ ] **Step 1: 实现页面结构**

`web/index.html`:
```html
<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover">
<meta name="theme-color" content="#111827">
<title>无头骑士 IP</title>
<link rel="stylesheet" href="/styles.css">
</head>
<body>
<header class="topbar">
  <h1>无头骑士 IP</h1>
  <div id="summary" class="summary"></div>
</header>

<main id="login-view" class="view">
  <form id="login-form" class="login-card">
    <label for="password">管理密码</label>
    <input id="password" type="password" autocomplete="current-password" placeholder="请输入管理密码" required>
    <button type="submit">登录</button>
    <p id="login-error" class="error" hidden></p>
  </form>
</main>

<main id="list-view" class="view" hidden>
  <div class="toolbar">
    <input id="search" type="search" placeholder="搜索名称 / IP / 备注 / 标签">
    <div id="groups" class="chips"></div>
  </div>
  <div id="hosts" class="hosts"></div>
  <p id="empty" class="empty" hidden>还没有主机上报，请先在主机上启动 agent。</p>
</main>

<div id="detail" class="modal" hidden>
  <div class="modal-card">
    <button id="detail-close" class="icon-btn" aria-label="关闭">×</button>
    <h2 id="detail-title"></h2>
    <p id="detail-meta" class="detail-meta"></p>
    <table class="iface-table">
      <thead><tr><th>网卡</th><th>IP 地址</th><th>MAC</th></tr></thead>
      <tbody id="iface-body"></tbody>
    </table>
    <form id="edit-form" class="edit-form">
      <label>显示名<input name="display_name" maxlength="64"></label>
      <label>备注<input name="note" maxlength="200"></label>
      <label>分组<input name="group_name" maxlength="32"></label>
      <label>标签（逗号分隔）<input name="tags" maxlength="200"></label>
      <div class="actions">
        <button type="submit">保存</button>
        <button type="button" id="wol-btn">网络唤醒</button>
        <button type="button" id="delete-btn" class="danger">删除记录</button>
      </div>
      <p id="wol-hint" class="hint" hidden></p>
    </form>
  </div>
</div>

<div id="toast" class="toast" hidden></div>
<script src="/app.js"></script>
</body>
</html>
```

- [ ] **Step 2: 实现样式**

`web/styles.css`:
```css
:root {
  --bg: #f3f4f6;
  --card: #ffffff;
  --text: #111827;
  --muted: #6b7280;
  --accent: #2563eb;
  --online: #16a34a;
  --offline: #9ca3af;
  --danger: #dc2626;
  --border: #e5e7eb;
  font-size: 16px;
}

* { box-sizing: border-box; }

[hidden] { display: none !important; }

body {
  margin: 0;
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif;
  background: var(--bg);
  color: var(--text);
  padding-bottom: env(safe-area-inset-bottom);
}

.topbar {
  position: sticky;
  top: 0;
  z-index: 10;
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 12px;
  padding: 14px 16px;
  background: rgba(243, 244, 246, 0.92);
  backdrop-filter: blur(8px);
  border-bottom: 1px solid var(--border);
}

.topbar h1 { font-size: 1.15rem; margin: 0; }
.summary { color: var(--muted); font-size: 0.85rem; }

.view { padding: 16px; max-width: 720px; margin: 0 auto; }

.login-card {
  margin: 18vh auto 0;
  max-width: 360px;
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 14px;
  padding: 24px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.login-card label { font-size: 0.9rem; color: var(--muted); }

input {
  width: 100%;
  padding: 12px;
  font-size: 1rem;
  border: 1px solid var(--border);
  border-radius: 10px;
  background: var(--card);
  color: var(--text);
}

button {
  padding: 12px 16px;
  font-size: 1rem;
  border: none;
  border-radius: 10px;
  background: var(--accent);
  color: #fff;
  cursor: pointer;
}

button:disabled { opacity: 0.45; cursor: not-allowed; }
button.danger { background: var(--danger); }
.button-ghost { background: var(--card); color: var(--text); border: 1px solid var(--border); }

.error { color: var(--danger); font-size: 0.9rem; }
.hint { color: var(--muted); font-size: 0.82rem; margin: 0; }

.toolbar { display: flex; flex-direction: column; gap: 10px; margin-bottom: 14px; }

.chips { display: flex; flex-wrap: wrap; gap: 8px; }

.chip {
  padding: 6px 12px;
  border-radius: 999px;
  border: 1px solid var(--border);
  background: var(--card);
  color: var(--text);
  font-size: 0.85rem;
}

.chip.active { background: var(--accent); border-color: var(--accent); color: #fff; }

.hosts { display: flex; flex-direction: column; gap: 12px; }

.host-card {
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 14px;
  padding: 14px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  cursor: pointer;
}

.host-card header { display: flex; align-items: center; gap: 8px; }
.host-card h2 { font-size: 1rem; margin: 0; flex: 1; }

.dot { width: 10px; height: 10px; border-radius: 50%; background: var(--offline); flex: none; }
.dot.online { background: var(--online); }

.ip-button {
  align-self: flex-start;
  font-family: "SFMono-Regular", Consolas, monospace;
  font-size: 1.25rem;
  padding: 6px 10px;
  border-radius: 8px;
  background: #eff6ff;
  color: #1d4ed8;
  border: 1px solid #bfdbfe;
}

.ip-placeholder { color: var(--muted); font-size: 0.9rem; }

.meta { color: var(--muted); font-size: 0.82rem; display: flex; flex-wrap: wrap; gap: 8px; }

.tag { background: #f3f4f6; border-radius: 6px; padding: 2px 8px; }

.empty { text-align: center; color: var(--muted); padding: 48px 16px; }

.modal {
  position: fixed;
  inset: 0;
  background: rgba(17, 24, 39, 0.5);
  display: flex;
  align-items: flex-end;
  justify-content: center;
  z-index: 20;
  padding: 0;
}

.modal-card {
  position: relative;
  width: 100%;
  max-width: 720px;
  max-height: 88vh;
  overflow-y: auto;
  background: var(--card);
  border-radius: 18px 18px 0 0;
  padding: 20px 16px env(safe-area-inset-bottom);
}

@media (min-width: 640px) {
  .modal { align-items: center; padding: 24px; }
  .modal-card { border-radius: 18px; }
}

.icon-btn {
  position: absolute;
  top: 10px;
  right: 12px;
  width: 36px;
  height: 36px;
  padding: 0;
  font-size: 1.4rem;
  line-height: 1;
  background: transparent;
  color: var(--muted);
}

.iface-table { width: 100%; border-collapse: collapse; margin: 12px 0; font-size: 0.82rem; }
.iface-table th, .iface-table td { text-align: left; padding: 8px 6px; border-bottom: 1px solid var(--border); vertical-align: top; }
.iface-table th { color: var(--muted); font-weight: 500; }
.iface-table td { word-break: break-all; }

.edit-form { display: flex; flex-direction: column; gap: 10px; margin-top: 8px; }
.edit-form label { display: flex; flex-direction: column; gap: 6px; font-size: 0.85rem; color: var(--muted); }
.actions { display: flex; flex-wrap: wrap; gap: 10px; margin-top: 6px; }

.toast {
  position: fixed;
  left: 50%;
  bottom: 32px;
  transform: translateX(-50%);
  background: rgba(17, 24, 39, 0.9);
  color: #fff;
  padding: 10px 18px;
  border-radius: 999px;
  font-size: 0.9rem;
  z-index: 30;
  max-width: 86vw;
  text-align: center;
}
```

- [ ] **Step 3: 实现前端逻辑**

`web/app.js`:
```js
const state = {
  hosts: [],
  selectedId: null,
  group: "",
  query: "",
  pollTimer: null,
  eventSource: null,
  loading: false,
};

const $ = (selector) => document.querySelector(selector);

async function api(path, options = {}) {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json" },
    ...options,
  });
  if (res.status === 401) {
    showLogin();
    throw new Error("未登录");
  }
  if (!res.ok) {
    let message = res.statusText;
    try {
      const data = await res.json();
      if (data && data.error) message = data.error;
    } catch (_) {}
    throw new Error(message);
  }
  if (res.status === 204) return null;
  return res.json();
}

function showLogin() {
  stopUpdates();
  $("#list-view").hidden = true;
  $("#login-view").hidden = false;
  $("#detail").hidden = true;
}

function showList() {
  $("#login-view").hidden = true;
  $("#list-view").hidden = false;
}

function toast(message) {
  const el = $("#toast");
  el.textContent = message;
  el.hidden = false;
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => { el.hidden = true; }, 1800);
}

function relativeTime(iso) {
  const diff = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (diff < 60) return `${Math.floor(diff)} 秒前`;
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`;
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`;
  return `${Math.floor(diff / 86400)} 天前`;
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
  } catch (_) {
    const area = document.createElement("textarea");
    area.value = text;
    document.body.appendChild(area);
    area.select();
    document.execCommand("copy");
    area.remove();
  }
  toast(`已复制 ${text}`);
}

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

async function refresh() {
  if (state.loading) return;
  state.loading = true;
  try {
    const hosts = await api("/api/v1/hosts");
    state.hosts = Array.isArray(hosts) ? hosts : [];
    render();
    if (state.selectedId !== null) {
      const current = state.hosts.find((h) => h.id === state.selectedId);
      if (current) fillDetail(current);
    }
  } catch (err) {
    if (err.message !== "未登录") console.error(err);
  } finally {
    state.loading = false;
  }
}

function render() {
  const onlineCount = state.hosts.filter((h) => h.online).length;
  $("#summary").textContent = state.hosts.length
    ? `${onlineCount}/${state.hosts.length} 在线`
    : "";

  renderGroups();

  const container = $("#hosts");
  container.replaceChildren();
  const filtered = state.hosts.filter((host) => {
    if (state.group && host.group_name !== state.group) return false;
    if (!state.query) return true;
    const haystack = [host.display_name, host.hostname, host.note, host.group_name, host.primary_ip, (host.tags || []).join(" ")]
      .join(" ")
      .toLowerCase();
    return haystack.includes(state.query.toLowerCase());
  });

  $("#empty").hidden = state.hosts.length !== 0;
  for (const host of filtered) {
    container.appendChild(renderCard(host));
  }
}

function renderGroups() {
  const groups = Array.from(new Set(state.hosts.map((h) => h.group_name).filter(Boolean)));
  const wrap = $("#groups");
  wrap.replaceChildren();
  if (groups.length === 0) return;

  const makeChip = (label, value) => {
    const chip = el("button", "chip", label);
    chip.type = "button";
    if (state.group === value) chip.classList.add("active");
    chip.addEventListener("click", () => {
      state.group = state.group === value ? "" : value;
      render();
    });
    return chip;
  };
  wrap.appendChild(makeChip("全部", ""));
  for (const group of groups) wrap.appendChild(makeChip(group, group));
}

function renderCard(host) {
  const card = el("article", "host-card");
  const header = el("header");
  const dot = el("span", `dot${host.online ? " online" : ""}`);
  const title = el("h2", "", host.display_name || host.hostname);
  header.append(dot, title);
  if (host.group_name) header.appendChild(el("span", "chip", host.group_name));
  card.appendChild(header);

  if (host.primary_ip) {
    const ip = el("button", "ip-button", host.primary_ip);
    ip.type = "button";
    ip.addEventListener("click", (event) => {
      event.stopPropagation();
      copyText(host.primary_ip);
    });
    card.appendChild(ip);
  } else {
    card.appendChild(el("span", "ip-placeholder", "暂无 IP"));
  }

  const meta = el("div", "meta");
  meta.appendChild(el("span", "", host.online ? "在线" : `最后在线 ${relativeTime(host.last_seen)}`));
  if (host.note) meta.appendChild(el("span", "", host.note));
  for (const tag of host.tags || []) meta.appendChild(el("span", "tag", tag));
  card.appendChild(meta);

  card.addEventListener("click", () => openDetail(host.id));
  return card;
}

function openDetail(id) {
  state.selectedId = id;
  const host = state.hosts.find((h) => h.id === id);
  if (!host) return;
  fillDetail(host);
  $("#detail").hidden = false;
}

function fillDetail(host) {
  $("#detail-title").textContent = host.display_name || host.hostname;
  const metaParts = [
    host.online ? "在线" : `离线 · 最后在线 ${relativeTime(host.last_seen)}`,
    host.hostname,
    `${host.os}/${host.arch}`,
    host.group_name,
  ].filter(Boolean);
  $("#detail-meta").textContent = metaParts.join(" · ");

  const tbody = $("#iface-body");
  tbody.replaceChildren();
  for (const ifc of host.interfaces || []) {
    const tr = el("tr");
    tr.appendChild(el("td", "", ifc.name));
    const addr = [...(ifc.ipv4 || []), ...(ifc.ipv6 || [])].join("\n");
    const ipCell = el("td", "", addr || "-");
    if (ifc.ipv4 && ifc.ipv4.length > 0) {
      ipCell.style.cursor = "copy";
      ipCell.title = "点击复制";
      ipCell.addEventListener("click", () => copyText(ifc.ipv4[0]));
    }
    tr.appendChild(ipCell);
    tr.appendChild(el("td", "", ifc.mac || "-"));
    tbody.appendChild(tr);
  }

  const form = $("#edit-form");
  form.display_name.value = host.display_name || "";
  form.note.value = host.note || "";
  form.group_name.value = host.group_name || "";
  form.tags.value = (host.tags || []).join(", ");

  const wolBtn = $("#wol-btn");
  const hint = $("#wol-hint");
  wolBtn.disabled = !host.wol_supported || !(host.interfaces || []).some((i) => i.mac);
  hint.hidden = false;
  hint.textContent = wolBtn.disabled
    ? "该主机与服务端不在同一广播域（或缺少 MAC），无法远程唤醒。"
    : "唤醒仅在服务端与主机处于同一广播域时有效。";
}

async function saveDetail(event) {
  event.preventDefault();
  if (state.selectedId === null) return;
  const form = $("#edit-form");
  const payload = {
    display_name: form.display_name.value.trim(),
    note: form.note.value.trim(),
    group_name: form.group_name.value.trim(),
    tags: form.tags.value.split(",").map((t) => t.trim()).filter(Boolean),
  };
  try {
    await api(`/api/v1/hosts/${state.selectedId}`, {
      method: "PATCH",
      body: JSON.stringify(payload),
    });
    toast("已保存");
    await refresh();
  } catch (err) {
    toast(`保存失败：${err.message}`);
  }
}

async function wakeHost() {
  if (state.selectedId === null) return;
  try {
    await api(`/api/v1/hosts/${state.selectedId}/wol`, { method: "POST", body: "{}" });
    toast("已发送唤醒魔术包");
  } catch (err) {
    toast(`唤醒失败：${err.message}`);
  }
}

async function deleteHost() {
  if (state.selectedId === null) return;
  if (!confirm("确定删除这条主机记录？agent 下次上报后它会重新出现。")) return;
  try {
    await api(`/api/v1/hosts/${state.selectedId}`, { method: "DELETE" });
    state.selectedId = null;
    $("#detail").hidden = true;
    toast("已删除");
    await refresh();
  } catch (err) {
    toast(`删除失败：${err.message}`);
  }
}

function startUpdates() {
  stopUpdates();
  refresh();
  state.pollTimer = setInterval(refresh, 10000);
  try {
    state.eventSource = new EventSource("/api/v1/events");
    state.eventSource.addEventListener("hosts", () => refresh());
  } catch (_) {
    state.eventSource = null;
  }
}

function stopUpdates() {
  if (state.pollTimer) clearInterval(state.pollTimer);
  state.pollTimer = null;
  if (state.eventSource) state.eventSource.close();
  state.eventSource = null;
}

$("#login-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const errorEl = $("#login-error");
  errorEl.hidden = true;
  try {
    await api("/api/v1/auth/login", {
      method: "POST",
      body: JSON.stringify({ password: $("#password").value }),
    });
    $("#password").value = "";
    showList();
    startUpdates();
  } catch (err) {
    errorEl.textContent = err.message === "invalid password" ? "密码错误" : err.message;
    errorEl.hidden = false;
  }
});

$("#search").addEventListener("input", (event) => {
  state.query = event.target.value.trim();
  render();
});

$("#detail-close").addEventListener("click", () => {
  $("#detail").hidden = true;
  state.selectedId = null;
});

$("#detail").addEventListener("click", (event) => {
  if (event.target === $("#detail")) {
    $("#detail").hidden = true;
    state.selectedId = null;
  }
});

$("#edit-form").addEventListener("submit", saveDetail);
$("#wol-btn").addEventListener("click", wakeHost);
$("#delete-btn").addEventListener("click", deleteHost);

refresh().then(() => {
  showList();
  startUpdates();
}).catch(() => {
  showLogin();
});
```

- [ ] **Step 4: 手动验证 UI**

Run:
```powershell
$env:ADMIN_PASSWORD="test123"; $env:AGENT_TOKEN="agent-test"; $env:DATA_DIR=".\tmp-data"
D:\FP\.tools\go\bin\go.exe run ./cmd/server
```
另开终端：
```powershell
D:\FP\.tools\go\bin\go.exe run ./cmd/agent -server http://localhost:8080 -token agent-test -interval 5s -data-dir .\tmp-agent
```

浏览器（可用手机模拟视图）验证：
1. 登录页输入 `test123` 后进入列表
2. 看到本机记录、在线绿点、主 IP
3. 点击 IP 出现「已复制」提示
4. 点击卡片打开详情，能编辑显示名/备注/分组/标签并保存
5. 搜索、分组筛选生效
6. 停掉 agent 30 秒后刷新，主机变为离线灰点
7. 重新启动 agent 后恢复在线

Expected: 以上全部通过。验证后停止进程，删除 `tmp-data`、`tmp-agent`。

- [ ] **Step 5: Commit**

```powershell
git add web
git commit -m "feat: add mobile-first web UI with login, realtime list and detail editing"
```

---

### Task 12: 部署文件与文档

**Files:**
- Create: `deploy/Dockerfile`
- Create: `.dockerignore`
- Create: `deploy/docker-compose.yml`
- Create: `deploy/.env.example`
- Create: `README.md`

- [ ] **Step 1: 编写 Dockerfile**

`deploy/Dockerfile`:
```dockerfile
FROM golang:1.27 AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags "-s -w" -o /out/headless-ip-server ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=build /out/headless-ip-server /app/server
ENV LISTEN_ADDR=":8080" DATA_DIR="/data"
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/app/server"]
```

`.dockerignore`:
```gitignore
.git/
data/
deploy/data/
dist/
tmp-data/
tmp-agent/
```

- [ ] **Step 2: 编写 compose 与 env 示例**

`deploy/docker-compose.yml`:
```yaml
services:
  server:
    build:
      context: ..
      dockerfile: deploy/Dockerfile
    container_name: headless-ip-server
    restart: unless-stopped
    network_mode: host
    environment:
      LISTEN_ADDR: "${LISTEN_ADDR:-:8080}"
      DATA_DIR: "/data"
      ADMIN_PASSWORD: "${ADMIN_PASSWORD}"
      AGENT_TOKEN: "${AGENT_TOKEN}"
      WOL_BROADCAST: "${WOL_BROADCAST:-255.255.255.255}"
    volumes:
      - ./data:/data

  cloudflared:
    image: cloudflare/cloudflared:latest
    container_name: headless-ip-tunnel
    restart: unless-stopped
    network_mode: host
    command: tunnel --no-autoupdate run --token ${CLOUDFLARE_TUNNEL_TOKEN}
    profiles: ["tunnel"]
```

`deploy/.env.example`:
```dotenv
ADMIN_PASSWORD=change-me-to-a-strong-password
AGENT_TOKEN=change-me-to-a-random-token
WOL_BROADCAST=192.168.1.255
LISTEN_ADDR=:8080
CLOUDFLARE_TUNNEL_TOKEN=
```

- [ ] **Step 3: 编写 README**

`README.md`:
```markdown
# 无头骑士 IP

自托管的无头主机（无显示器主机）IP 与在线状态看板。手机浏览器打开即可查看所有主机当前局域网 IP，支持复制 IP、WoL 唤醒、备注/分组/标签。

## 架构

- **server**：Go 单二进制 + SQLite + 内嵌 Web UI，部署在 NAS 的 Docker 中
- **agent**：Go 单二进制，运行在每台主机上，每 10 秒出站上报网卡信息
- 在线判定：超过 30 秒未上报即显示离线（记录保留）
- 外网访问：Cloudflare Tunnel 暴露 server；建议叠加 Cloudflare Access

## 快速开始（本地）

1. 构建：
   ```bash
   go build -o dist/headless-ip-server ./cmd/server
   go build -o dist/headless-ip-agent ./cmd/agent
   ```
2. 启动服务端：
   ```bash
   ADMIN_PASSWORD=test123 AGENT_TOKEN=agent-test DATA_DIR=./data ./dist/headless-ip-server
   ```
3. 启动 agent：
   ```bash
   ./dist/headless-ip-agent -server http://localhost:8080 -token agent-test
   ```
4. 浏览器打开 `http://localhost:8080`，用 `test123` 登录。

## NAS 部署（飞牛 Docker）

1. 把仓库放到 NAS 可访问的目录，进入 `deploy/`：
   ```bash
   cp .env.example .env
   # 编辑 .env：设置 ADMIN_PASSWORD、AGENT_TOKEN、WOL_BROADCAST
   ```
2. 启动：
   ```bash
   docker compose up -d --build
   ```
3. 访问 `http://<NAS内网IP>:8080` 验证。

> 服务端使用 `network_mode: host`，WoL 魔术包才能广播到物理局域网。若改用 bridge 网络，WoL 通常不可用。
> `ADMIN_PASSWORD` 仅在首次启动时写入数据库；之后修改环境变量不会改变已设置的密码（可删除 `deploy/data` 重置，或直接修改数据库）。

## Cloudflare Tunnel

1. 在 Cloudflare Zero Trust 控制台创建 Tunnel，添加 Public Hostname 指向 `http://localhost:8080`（因为 server 使用 host 网络）。
2. 在 `.env` 填入 `CLOUDFLARE_TUNNEL_TOKEN`。
3. 启动隧道：
   ```bash
   docker compose --profile tunnel up -d
   ```
4. 手机访问 `https://你的域名`。
5. 强烈建议在 Cloudflare 侧为该域名启用 Access 策略（邮箱验证码或 Google 登录），形成第二道防护。

## 安装 agent

### Windows

1. 将 `headless-ip-agent.exe` 与 `install-windows.ps1` 放到同一目录。
2. 以管理员身份打开 PowerShell：
   ```powershell
   .\install-windows.ps1 -Server https://ip.example.com -Token <AGENT_TOKEN>
   ```
3. 日志位于 `C:\ProgramData\headless-ip\agent.log`。

### Linux

```bash
sudo ./install-linux.sh https://ip.example.com <AGENT_TOKEN>
```

或手动复制 `headless-ip-agent` 到 `/usr/local/bin/`，参考 `deploy/agent/headless-ip-agent.service` 编写 systemd 单元。

### 交叉编译

```bash
GOOS=linux GOARCH=amd64 go build -o dist/headless-ip-agent-linux-amd64 ./cmd/agent
GOOS=linux GOARCH=arm64 go build -o dist/headless-ip-agent-linux-arm64 ./cmd/agent
GOOS=windows GOARCH=amd64 go build -o dist/headless-ip-agent.exe ./cmd/agent
```

## 安全说明

- 管理端使用单管理员密码 + HMAC 签名 Cookie（7 天有效），公网部署务必设置强密码
- `AGENT_TOKEN` 为全局上报令牌，泄露后更换环境变量并重启服务端、更新各 agent
- agent 只做出站 HTTPS 请求，不监听端口

## WoL 限制

魔术包只能由与服务端同一广播域的设备发出。异地主机的唤醒按钮会置灰，这是网络层限制，不是配置问题。`WOL_BROADCAST` 建议设为实际网段广播地址（如 `192.168.1.255`）。
```

- [ ] **Step 4: 构建 Docker 镜像验证**

Run（如果本机有 Docker；没有则跳过并在 NAS 上验证）:
```powershell
docker build -f deploy/Dockerfile -t headless-ip-server:test .
```
Expected: 构建成功。

- [ ] **Step 5: Commit**

```powershell
git add deploy/Dockerfile .dockerignore deploy/docker-compose.yml deploy/.env.example README.md
git commit -m "docs: add Docker deployment, Cloudflare Tunnel config and usage guide"
```

---

### Task 13: 端到端验收

**Files:**
- 无新增文件

- [ ] **Step 1: 运行全部测试**

Run: `D:\FP\.tools\go\bin\go.exe test ./... -v`
Expected: 全部 PASS。

- [ ] **Step 2: 静态检查与构建**

Run:
```powershell
D:\FP\.tools\go\bin\go.exe vet ./...
D:\FP\.tools\go\bin\go.exe build ./...
```
Expected: 无输出、退出码 0。

- [ ] **Step 3: 本地双进程验收**

按 Task 11 Step 4 的方式启动 server 与 agent，在浏览器中依次验证：
- 登录、列表、在线状态、主 IP 复制
- 详情中编辑备注/分组/标签并持久化（刷新后仍在）
- 停止 agent ≥ 30 秒后离线显示
- 恢复 agent 后重新在线
- WoL 按钮在 `WOL_BROADCAST` 与主机同 /24 时可用（点击后服务端日志无错误即视为通过，无需真机唤醒）

Expected: 全部通过。

- [ ] **Step 4: 最终提交**

```powershell
git add -A
git commit -m "chore: final verification fixes"
```

（若无改动则跳过提交。）

---

## 自检结果

- **规格覆盖**：核心上报/在线判定（Task 2、6）、手机 UI（Task 11）、复制 IP（Task 11）、WoL（Task 4、6、11）、备注/分组/标签（Task 2、6、11）、Cloudflare Tunnel（Task 12）、agent 跨平台安装（Task 10）、认证（Task 3、6）、SSE（Task 5、6）、部署（Task 12）、测试（各 Task + Task 13）均有对应任务。
- **占位符**：无 TBD/TODO；所有代码步骤均给出完整实现。
- **类型一致性**：`shared.Report` / `shared.Interface` / `store.Host` / `store.Patch` / `Runner` 字段在任务间保持一致；`writeJSON` 唯一定义在 `internal/server/api.go`，`Auth.Require` 不依赖它。
