package main

import (
	"context"
	"flag"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/zjh1987/headless-knight-ip/internal/agent"
	"github.com/zjh1987/headless-knight-ip/internal/shared"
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
