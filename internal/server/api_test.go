package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/zjh1987/headless-knight-ip/internal/shared"
	"github.com/zjh1987/headless-knight-ip/internal/store"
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
	srv := New(st, auth, "agent-token", "255.255.255.255", t.TempDir(), "", "")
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

func TestAgentInstallInfoRequiresLogin(t *testing.T) {
	ts := newTestServer(t)
	resp, err := http.Get(ts.host + "/api/v1/agent/install")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestAgentInstallInfo(t *testing.T) {
	ts := newTestServer(t)
	resp, err := ts.client.Get(ts.host + "/api/v1/agent/install")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var info struct {
		AgentToken string   `json:"agent_token"`
		ServerURLs []string `json:"server_urls"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	if info.AgentToken != "agent-token" {
		t.Fatalf("agent_token = %q", info.AgentToken)
	}
	if len(info.ServerURLs) == 0 {
		t.Fatal("server_urls should not be empty")
	}
}

func TestAgentInstallInfoServerURLs(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, err := HashPassword("pw")
	if err != nil {
		t.Fatal(err)
	}
	srv := New(st, NewAuth([]byte("test-secret-key-material-123456"), hash), "agent-token", "255.255.255.255", t.TempDir(), "http://192.168.1.10:18082/", "https://ip.example.com")

	req := httptest.NewRequest("GET", "/api/v1/agent/install", nil)
	rec := httptest.NewRecorder()
	srv.handleAgentInstall(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var info struct {
		ServerURLs []string `json:"server_urls"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&info); err != nil {
		t.Fatal(err)
	}
	want := []string{"http://192.168.1.10:18082", "https://ip.example.com", "http://example.com"}
	if len(info.ServerURLs) != len(want) {
		t.Fatalf("server_urls = %v, want %v", info.ServerURLs, want)
	}
	for i := range want {
		if info.ServerURLs[i] != want[i] {
			t.Fatalf("server_urls = %v, want %v", info.ServerURLs, want)
		}
	}
}

func TestChangePasswordRequiresLogin(t *testing.T) {
	ts := newTestServer(t)
	body := bytes.NewReader([]byte(`{"current_password":"pw","new_password":"newpassword1"}`))
	resp, err := http.Post(ts.host+"/api/v1/auth/password", "application/json", body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", resp.StatusCode)
	}
}

func TestChangePasswordFlow(t *testing.T) {
	ts := newTestServer(t)

	post := func(payload string) *http.Response {
		req, _ := http.NewRequest("POST", ts.host+"/api/v1/auth/password", bytes.NewReader([]byte(payload)))
		resp, err := ts.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	resp := post(`{"current_password":"wrong","new_password":"newpassword1"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong current password status = %d, want 401", resp.StatusCode)
	}

	resp = post(`{"current_password":"pw","new_password":"short"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("short password status = %d, want 400", resp.StatusCode)
	}

	resp = post(`{"current_password":"pw","new_password":"newpassword1"}`)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("change password status = %d, want 200", resp.StatusCode)
	}

	login := func(password string) int {
		body, _ := json.Marshal(map[string]string{"password": password})
		resp, err := http.Post(ts.host+"/api/v1/auth/login", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.StatusCode
	}
	if code := login("pw"); code != http.StatusUnauthorized {
		t.Fatalf("old password login = %d, want 401", code)
	}
	if code := login("newpassword1"); code != http.StatusOK {
		t.Fatalf("new password login = %d, want 200", code)
	}
}

func TestDownloadsServed(t *testing.T) {
	dataDir := t.TempDir()
	downloads := filepath.Join(dataDir, "downloads")
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(downloads, "agent.bin"), []byte("agent-binary"), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	hash, err := HashPassword("pw")
	if err != nil {
		t.Fatal(err)
	}
	srv := New(st, NewAuth([]byte("test-secret-key-material-123456"), hash), "agent-token", "255.255.255.255", dataDir, "", "")
	ts := httptest.NewServer(srv)
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/downloads/agent.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != "agent-binary" {
		t.Fatalf("status = %d, body = %q", resp.StatusCode, string(body))
	}
}
