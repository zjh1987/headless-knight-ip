# 无头骑士 IP

自托管的无头主机（无显示器主机）IP 与在线状态看板。手机浏览器打开即可查看所有主机当前局域网 IP，支持复制 IP、WoL 唤醒、备注/分组/标签。

## 架构

- **server**：Go 单二进制 + SQLite + 内嵌 Web UI，部署在 NAS 的 Docker 中
- **agent**：Go 单二进制，运行在每台主机上，每 10 秒出站上报网卡信息
- 在线判定：超过 30 秒未上报即显示离线（记录保留）
- 外网访问：Cloudflare Tunnel 暴露 server；建议叠加 Cloudflare Access

## 快速开始（本地）

1. 构建：
   ```bash
   mkdir -p dist
   go build -o dist/headless-ip-server ./cmd/server
   go build -o dist/headless-ip-agent ./cmd/agent
   ```
2. 启动服务端：
   ```bash
   ADMIN_PASSWORD=test123 AGENT_TOKEN=agent-test DATA_DIR=./data ./dist/headless-ip-server
   ```
3. 启动 agent：
   ```bash
   ./dist/headless-ip-agent -server http://localhost:8080 -token agent-test
   ```
4. 浏览器打开 `http://localhost:8080`，用 `test123` 登录。

## NAS 部署（飞牛 Docker）

1. 把仓库放到 NAS 可访问的目录，进入 `deploy/`：
   ```bash
   cp .env.example .env
   # 编辑 .env：设置 ADMIN_PASSWORD、AGENT_TOKEN、WOL_BROADCAST
   ```
2. 启动：
   ```bash
   docker compose up -d --build
   ```
3. 访问 `http://<NAS内网IP>:8080` 验证。

> 服务端使用 `network_mode: host`，WoL 魔术包才能广播到物理局域网。若改用 bridge 网络，WoL 通常不可用。
> `ADMIN_PASSWORD` 仅在首次启动时写入数据库；之后修改环境变量不会改变已设置的密码（可删除 `deploy/data` 重置，或直接修改数据库）。

## Cloudflare Tunnel

1. 在 Cloudflare Zero Trust 控制台创建 Tunnel，添加 Public Hostname 指向 `http://localhost:8080`（因为 server 使用 host 网络）。
2. 在 `.env` 填入 `CLOUDFLARE_TUNNEL_TOKEN`。
3. 启动隧道：
   ```bash
   docker compose --profile tunnel up -d
   ```
4. 手机访问 `https://你的域名`。
5. 强烈建议在 Cloudflare 侧为该域名启用 Access 策略（邮箱验证码或 Google 登录），形成第二道防护。

## 安装 agent

### Windows

1. 将 `headless-ip-agent.exe` 与 `install-windows.ps1` 放到同一目录。
2. 以管理员身份打开 PowerShell：
   ```powershell
   .\install-windows.ps1 -Server https://ip.example.com -Token <AGENT_TOKEN>
   ```
3. 日志位于 `C:\ProgramData\headless-ip\agent.log`。

### Linux

```bash
sudo ./install-linux.sh https://ip.example.com <AGENT_TOKEN>
```

或手动复制 `headless-ip-agent` 到 `/usr/local/bin/`，参考 `deploy/agent/headless-ip-agent.service` 编写 systemd 单元。

### 交叉编译

```bash
GOOS=linux GOARCH=amd64 go build -o dist/headless-ip-agent-linux-amd64 ./cmd/agent
GOOS=linux GOARCH=arm64 go build -o dist/headless-ip-agent-linux-arm64 ./cmd/agent
GOOS=windows GOARCH=amd64 go build -o dist/headless-ip-agent.exe ./cmd/agent
```

## 安全说明

- 管理端使用单管理员密码 + HMAC 签名 Cookie（7 天有效），公网部署务必设置强密码
- `AGENT_TOKEN` 为全局上报令牌，泄露后更换环境变量并重启服务端、更新各 agent
- agent 只做出站 HTTPS 请求，不监听端口

## WoL 限制

魔术包只能由与服务端同一广播域的设备发出。异地主机的唤醒按钮会置灰，这是网络层限制，不是配置问题。`WOL_BROADCAST` 建议设为实际网段广播地址（如 `192.168.1.255`）。

## License

[MIT](LICENSE)

