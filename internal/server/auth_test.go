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
