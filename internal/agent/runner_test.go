package agent

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zjh1987/headless-knight-ip/internal/shared"
)

func TestRetryDelay(t *testing.T) {
	base := 5 * time.Second
	cases := []struct {
		failures int
		want     time.Duration
	}{
		{1, 5 * time.Second},
		{2, 10 * time.Second},
		{3, 20 * time.Second},
		{4, 40 * time.Second},
		{5, 60 * time.Second},
		{6, 60 * time.Second},
	}
	for _, c := range cases {
		if got := retryDelay(c.failures, base); got != c.want {
			t.Fatalf("retryDelay(%d) = %v, want %v", c.failures, got, c.want)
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
		ServerURLs: []string{ts.URL},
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
	r := &Runner{ServerURLs: []string{ts.URL}, Token: "tok", AgentID: "a", Client: ts.Client(), Build: func() shared.Report { return shared.Report{Hostname: "h"} }}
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
		ServerURLs: []string{ts.URL},
		Token:      "tok",
		AgentID:    "a",
		Interval:   20 * time.Millisecond,
		RetryBase:  5 * time.Millisecond,
		Client:     ts.Client(),
		Log:        discardLogger(),
		Build:      func() shared.Report { return shared.Report{Hostname: "h"} },
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	r.Run(ctx)
	if atomic.LoadInt32(&calls) < 2 {
		t.Fatalf("calls = %d, want at least 2", calls)
	}
}

func TestReportOnceFallsBackToSecondServer(t *testing.T) {
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer good.Close()

	r := &Runner{
		ServerURLs: []string{bad.URL, good.URL},
		Token:      "tok",
		AgentID:    "a",
		Client:     &http.Client{Timeout: 5 * time.Second},
		Build:      func() shared.Report { return shared.Report{Hostname: "h"} },
	}
	if err := r.reportOnce(context.Background()); err != nil {
		t.Fatalf("reportOnce: %v", err)
	}
	if r.preferred != 1 {
		t.Fatalf("preferred = %d, want 1", r.preferred)
	}
	// 下一次应优先使用上次成功的地址
	if err := r.reportOnce(context.Background()); err != nil {
		t.Fatalf("second reportOnce: %v", err)
	}
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}
