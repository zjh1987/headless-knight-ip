package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/zjh1987/headless-knight-ip/internal/server"
	"github.com/zjh1987/headless-knight-ip/internal/store"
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
	resetPassword := os.Getenv("RESET_ADMIN_PASSWORD") == "1" || strings.EqualFold(os.Getenv("RESET_ADMIN_PASSWORD"), "true")
	if resetPassword || errors.Is(err, store.ErrNotFound) {
		hashed, hashErr := server.HashPassword(adminPassword)
		if hashErr != nil {
			log.Fatalf("hash password: %v", hashErr)
		}
		passwordHash = string(hashed)
		if setErr := st.SetSetting("admin_password_hash", passwordHash); setErr != nil {
			log.Fatalf("save password: %v", setErr)
		}
		if resetPassword {
			log.Print("admin password reset from ADMIN_PASSWORD")
		} else {
			log.Print("admin password initialized from ADMIN_PASSWORD")
		}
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

	srv := server.New(st, server.NewAuth(secretBytes, []byte(passwordHash)), agentToken, wolBroadcast, dataDir, os.Getenv("LAN_URL"), os.Getenv("PUBLIC_URL"))
	httpServer := &http.Server{
		Addr:              listenAddr,
		Handler:           srv,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	log.Printf("headless-knight-ip server listening on %s", listenAddr)
	if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("serve: %v", err)
	}
}
