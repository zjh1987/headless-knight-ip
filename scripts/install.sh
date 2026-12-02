#!/usr/bin/env sh
set -eu

if [ $# -lt 2 ]; then
    echo "用法: $0 <服务端地址[,备用地址...]> <AGENT_TOKEN> [上报间隔]" >&2
    echo "示例: sudo $0 http://192.168.1.10:18082,https://ip.example.com your-token 10s" >&2
    exit 1
fi

if [ "$(id -u)" -ne 0 ]; then
    echo "请以 root 运行（sudo）" >&2
    exit 1
fi

SERVER_LIST="$1"
TOKEN="$2"
INTERVAL="${3:-10s}"

case "$(uname -m)" in
    x86_64|amd64) ARCH=amd64 ;;
    aarch64|arm64) ARCH=arm64 ;;
    *) echo "不支持的架构: $(uname -m)" >&2; exit 1 ;;
esac

TMP_FILE="$(mktemp)"
trap 'rm -f "$TMP_FILE"' EXIT

if [ -n "${HK_DOWNLOAD_BASE:-}" ]; then
    BASES="${HK_DOWNLOAD_BASE%/}"
else
    BASES="$SERVER_LIST"
fi

DOWNLOADED=0
OLD_IFS="$IFS"
IFS=','
for BASE in $BASES; do
    BASE="${BASE%/}"
    [ -n "$BASE" ] || continue
    URL="$BASE/downloads/headless-ip-agent-linux-$ARCH"
    echo "尝试下载: $URL"
    if command -v curl >/dev/null 2>&1; then
        if curl -fsSL "$URL" -o "$TMP_FILE"; then
            DOWNLOADED=1
            break
        fi
    elif command -v wget >/dev/null 2>&1; then
        if wget -qO "$TMP_FILE" "$URL"; then
            DOWNLOADED=1
            break
        fi
    else
        echo "需要 curl 或 wget" >&2
        exit 1
    fi
done
IFS="$OLD_IFS"

if [ "$DOWNLOADED" -ne 1 ]; then
    echo "所有下载地址均失败: $BASES" >&2
    exit 1
fi

install -m 0755 "$TMP_FILE" /usr/local/bin/headless-ip-agent
mkdir -p /var/lib/headless-ip

cat > /etc/systemd/system/headless-ip-agent.service <<EOF
[Unit]
Description=Headless Knight IP Agent
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/headless-ip-agent -server ${SERVER_LIST} -token ${TOKEN} -interval ${INTERVAL} -data-dir /var/lib/headless-ip
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable headless-ip-agent >/dev/null 2>&1
systemctl restart headless-ip-agent
sleep 1
systemctl --no-pager --lines=0 status headless-ip-agent || true

echo "安装完成。查看日志: journalctl -u headless-ip-agent -f"
