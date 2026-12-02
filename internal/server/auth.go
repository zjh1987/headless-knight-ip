package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const sessionCookieName = "hk_session"
const sessionTTL = 7 * 24 * time.Hour

// Auth 负责管理员密码校验与无状态会话 Cookie。
type Auth struct {
	mu           sync.RWMutex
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
	a.mu.RLock()
	hash := a.passwordHash
	a.mu.RUnlock()
	return bcrypt.CompareHashAndPassword(hash, []byte(password)) == nil
}

// SetPasswordHash 更新内存中的密码哈希（修改密码后立即生效）。
func (a *Auth) SetPasswordHash(hash []byte) {
	a.mu.Lock()
	a.passwordHash = hash
	a.mu.Unlock()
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
