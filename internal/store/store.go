// Package store 提供基于 SQLite 的主机数据持久化。
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/zjh1987/headless-knight-ip/internal/shared"
)

// OnlineTimeout 是判定主机离线的阈值：容忍网络抖动与上报重试，超过 90 秒未收到心跳才判离线。
const OnlineTimeout = 90 * time.Second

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
		 FROM hosts
		 ORDER BY CASE WHEN COALESCE(display_name, '') = '' THEN hostname ELSE display_name END COLLATE NOCASE ASC, id ASC`,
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
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM interfaces WHERE host_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM hosts WHERE id = ?`, id)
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
	return tx.Commit()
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
