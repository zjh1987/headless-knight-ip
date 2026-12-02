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

	"github.com/zjh1987/headless-knight-ip/internal/shared"
)

const maxBackoff = 60 * time.Second

// Runner 定时采集并上报，失败时指数退避；支持多个上报地址按优先级故障转移。
type Runner struct {
	ServerURLs []string
	Token      string
	AgentID    string
	Interval   time.Duration
	Client     *http.Client
	Log        *slog.Logger
	Build      func() shared.Report

	preferred int // 上次成功的地址索引，仅由 Run 的单 goroutine 访问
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
	if len(r.ServerURLs) == 0 {
		return fmt.Errorf("no server url configured")
	}
	report := r.Build()
	report.AgentID = r.AgentID
	body, err := json.Marshal(report)
	if err != nil {
		return err
	}
	var lastErr error
	for i := 0; i < len(r.ServerURLs); i++ {
		idx := (r.preferred + i) % len(r.ServerURLs)
		base := r.ServerURLs[idx]
		if err := r.post(ctx, base, body); err != nil {
			lastErr = fmt.Errorf("%s: %w", base, err)
			continue
		}
		r.preferred = idx
		return nil
	}
	return lastErr
}

func (r *Runner) post(ctx context.Context, base string, body []byte) error {
	url := strings.TrimRight(base, "/") + "/api/v1/report"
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
