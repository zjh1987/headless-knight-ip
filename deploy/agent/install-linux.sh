#!/usr/bin/env sh
set -eu

if [ $# -lt 2 ]; then
    echo "用法: $0 <服务端地址> <AGENT_TOKEN>" >&2
    exit 1
fi

SERVER="$1"
TOKEN="$2"
BIN_DIR="$(cd "$(dirname "$0")" && pwd)"

install -m 0755 "$BIN_DIR/headless-ip-agent" /usr/local/bin/headless-ip-agent
mkdir -p /var/lib/headless-ip

cat > /etc/systemd/system/headless-ip-agent.service <<EOF
[Unit]
Description=Headless Knight IP Agent
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/headless-ip-agent -server ${SERVER} -token ${TOKEN} -data-dir /var/lib/headless-ip
Restart=always
RestartSec=10

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now headless-ip-agent
echo "已安装并启动 headless-ip-agent"
