package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/zjh1987/headless-knight-ip/internal/shared"
	"github.com/zjh1987/headless-knight-ip/internal/store"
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
	cookie := s.Auth.NewCookie(s.now())
	cookie.Secure = r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, cookie)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, s.Auth.ExpiredCookie())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !s.Auth.VerifyPassword(req.CurrentPassword) {
		writeError(w, http.StatusUnauthorized, "current password is incorrect")
		return
	}
	if len(req.NewPassword) < 8 {
		writeError(w, http.StatusBadRequest, "new password must be at least 8 characters")
		return
	}
	hash, err := HashPassword(req.NewPassword)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "hash password failed")
		return
	}
	if err := s.Store.SetSetting("admin_password_hash", string(hash)); err != nil {
		writeError(w, http.StatusInternalServerError, "store error")
		return
	}
	s.Auth.SetPasswordHash(hash)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAgentInstall(w http.ResponseWriter, r *http.Request) {
	urls := make([]string, 0, 3)
	add := func(u string) {
		u = strings.TrimRight(strings.TrimSpace(u), "/")
		if u == "" {
			return
		}
		for _, existing := range urls {
			if existing == u {
				return
			}
		}
		urls = append(urls, u)
	}
	add(s.LANURL)
	add(s.PublicURL)
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	add(scheme + "://" + r.Host)

	writeJSON(w, http.StatusOK, map[string]any{
		"agent_token": s.AgentToken,
		"server_urls": urls,
	})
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
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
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
	if ip := net.ParseIP(req.Broadcast); ip == nil || ip.To4() == nil {
		writeError(w, http.StatusBadRequest, "invalid broadcast address")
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
