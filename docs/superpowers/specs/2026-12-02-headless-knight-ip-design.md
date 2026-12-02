# 无头骑士 IP · 设计文档

日期：2026-12-02
状态：已确认

## 1. 背景与目标

用户拥有多台无显示器的「无头主机」，分布在家庭局域网（可能含多个 VLAN/网段）与异地网络。网络配置各异，IP 可能动态变化，主机本身难以直接操作。需要一个系统，让用户在手机上随时查看所有主机的在线状态与当前 IP，并支持快速复制 IP、网络唤醒（WoL）以及为主机添加备注、分组和标签。

## 2. 需求

### 2.1 核心需求

- 实时查看所有已登记主机的在线/离线状态
- 查看每台主机当前所有网卡的 IPv4/IPv6 地址与 MAC
- 手机浏览器可访问，外网亦可访问
- 主机 IP 变化时，页面自动更新为最新值

### 2.2 附加需求（本次范围）

- 一键复制主 IP
- 对支持的主机发送 WoL 魔术包
- 为主机设置显示名、备注、分组、标签，并支持搜索与按分组筛选

### 2.3 明确不做（YAGNI)

- IP 变更历史记录
- 上下线推送通知
- 多用户账户体系、权限管理
- 跨网段的 WoL 代理唤醒
- PWA/原生 App

## 3. 整体架构

```
[手机浏览器] ──HTTPS──> [Cloudflare Tunnel] ──> ┌─────────────────────────┐
                                               │ NAS (Docker)            │
                                               │ headless-ip-server (Go) │
                                               │  ├─ REST API + 鉴权      │
                                               │  ├─ SQLite              │
                                               │  ├─ 内嵌 Web UI          │
                                               │  └─ WoL 发送器           │
                                               └─────────────────────────┘
                                                         ▲
                       HTTPS 出站上报 (Agent Token)       │
        ┌──────────────────────┬─────────────────────────┴────┐
   [家里主机 Agent]       [异地主机 Agent]              [同网段主机 Agent]
   (内网地址上报)         (域名走 CF Tunnel)            (域名或内网)
```

### 3.1 组件职责

**server**（Go 单二进制，Docker 部署于飞牛 NAS）

- 接收 agent 上报并 upsert 主机与网卡信息
- 在线判定（基于 `last_seen`）
- 主机信息 CRUD、登录鉴权
- 发送 WoL 魔术包
- SSE 实时推送主机变化
- 内嵌并托管前端静态资源

**agent**（Go 单二进制，交叉编译 Windows/Linux/ARM）

- 采集 hostname、OS、架构、运行时长、全部网卡（名称、IPv4、IPv6、MAC）及主 IP
- 每 10 秒向服务端出站 POST 上报
- 不监听任何入站端口
- 上报失败时指数退避重试，不阻塞采集
- 配置通过命令行参数或环境变量提供

**web**（由 server 内嵌托管）

- 手机优先的响应式单页界面
- 登录页、主机列表、主机详情

### 3.2 数据流

1. agent 首次启动生成并持久化 `agent_id`（UUID）：Windows 存于 `%ProgramData%\headless-ip\agent_id`，Linux 存于 `/var/lib/headless-ip/agent_id`
2. agent 每 10 秒 `POST /api/v1/report`，携带 Bearer `AGENT_TOKEN`
3. server 校验 token，按 `agent_id` upsert `hosts` 与 `interfaces`，更新 `last_seen = UTC now`
4. server 通过 SSE 向已登录的 Web 客户端推送变更事件
5. 前端收到事件后增量更新列表；SSE 连接断开时降级为每 10 秒轮询

### 3.3 在线判定

- 在线：`now - last_seen <= 90s`（容忍网络抖动与上报重试）
- 离线：超过 90s 未收到上报
- 离线主机不删除记录，继续展示最后一次上报的 IP 与「最后在线时间」

## 4. 数据模型（SQLite）

```sql
CREATE TABLE hosts (
    id             INTEGER PRIMARY KEY AUTOINCREMENT,
    agent_id       TEXT NOT NULL UNIQUE,
    hostname       TEXT NOT NULL,
    display_name   TEXT,
    note           TEXT,
    group_name     TEXT,
    tags           TEXT,             -- 逗号分隔，展示时拆分
    os             TEXT,
    arch           TEXT,
    agent_version  TEXT,
    uptime_seconds INTEGER,
    first_seen     TEXT NOT NULL,    -- RFC3339 UTC
    last_seen      TEXT NOT NULL     -- RFC3339 UTC
);

CREATE TABLE interfaces (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    host_id    INTEGER NOT NULL REFERENCES hosts(id) ON DELETE CASCADE,
    if_name    TEXT NOT NULL,
    mac        TEXT,
    ipv4       TEXT,                 -- 逗号分隔的地址列表
    ipv6       TEXT,                 -- 逗号分隔的地址列表
    is_primary INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_interfaces_host ON interfaces(host_id);

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
```

- 主 IP 选择规则：优先取 agent 标记的 `is_primary` 网卡；若无标记，取第一个非回环、非链路本地（`fe80::`、`169.254.`）的 IPv4
- 时间统一以 RFC3339 UTC 存储，前端按浏览器时区展示

## 5. HTTP 接口

| 方法 | 路径 | 鉴权 | 说明 |
|------|------|------|------|
| POST | `/api/v1/report` | Agent Token | agent 上报心跳与网卡信息 |
| POST | `/api/v1/auth/login` | 无 | 管理员密码登录，返回 HttpOnly 签名 Cookie |
| POST | `/api/v1/auth/logout` | 会话 | 退出登录 |
| GET | `/api/v1/hosts` | 会话 | 主机列表（含在线状态与网卡） |
| PATCH | `/api/v1/hosts/{id}` | 会话 | 修改 display_name / note / group_name / tags |
| DELETE | `/api/v1/hosts/{id}` | 会话 | 删除主机记录（agent 再次上报会重现） |
| POST | `/api/v1/hosts/{id}/wol` | 会话 | 发送 WoL 魔术包 |
| GET | `/api/v1/events` | 会话 | SSE 事件流 |
| GET | `/api/v1/health` | 无 | 健康检查 |

### 5.1 上报请求体

```json
{
  "agent_id": "uuid",
  "hostname": "node-01",
  "os": "linux",
  "arch": "amd64",
  "agent_version": "0.1.0",
  "uptime_seconds": 86400,
  "interfaces": [
    {
      "name": "eth0",
      "mac": "aa:bb:cc:dd:ee:ff",
      "ipv4": ["192.168.1.23"],
      "ipv6": ["fe80::1"],
      "is_primary": true
    }
  ]
}
```

### 5.2 WoL 接口

```json
POST /api/v1/hosts/{id}/wol
{ "broadcast": "192.168.1.255", "port": 9 }
```

- 魔术包发送 3 次，间隔 100ms
- `broadcast` 缺省时使用服务端配置 `WOL_BROADCAST`（默认 `255.255.255.255`），`port` 缺省为 9
- 仅当目标主机与服务端处于同一广播域时有效；异地主机在 UI 中禁用该按钮并注明原因
- 目标 MAC 取该主机 `is_primary` 网卡的 MAC；无 MAC 时接口返回 400

## 6. 认证与安全

- 管理端：单管理员密码；`ADMIN_PASSWORD` 环境变量在首次启动时初始化，仅存储 bcrypt 哈希；会话使用 HMAC 签名的 HttpOnly Cookie，有效期 7 天
- Agent 端：全局 `AGENT_TOKEN` 环境变量，请求头 `Authorization: Bearer <token>`；token 使用常量时间比较
- 公网暴露：Cloudflare Tunnel 将 `ip.example.com` 指向 NAS 上的 server 端口；文档建议叠加 Cloudflare Access 作为可选的第二道门
- 所有写接口（PATCH/DELETE/WOL）要求有效会话

## 7. Web UI

### 7.1 页面

1. **登录页**：密码输入 + 登录按钮，错误提示
2. **主机列表页（首页）**
   - 顶部：搜索框、分组筛选 chips、在线/离线计数
   - 每台主机一张卡片：在线绿点/离线灰点、显示名（无则 hostname）、分组与标签、主 IP（大号等宽字体，点击复制并提示「已复制」）、其他 IP 摘要、最后在线相对时间
   - 空状态：提示「等待 agent 上报」
3. **主机详情**：全部网卡表格（名称/IP/MAC）、编辑显示名与备注、分组/标签编辑、WoL 按钮（含可用性说明）

### 7.2 交互

- 列表通过 SSE 实时更新；SSE 断开时自动降级为 10 秒轮询
- 复制使用 Clipboard API，失败时回退到 `document.execCommand('copy')`
- 移动端优先布局（单列卡片），桌面端自适应为双列
- 无前端构建步骤：原生 HTML/CSS/JS，通过 Go `embed` 打包进二进制

## 8. 错误处理

- **agent**：上报失败记录日志并按 10s → 20s → 40s（上限 60s）退避重试；成功一次后恢复 10s 周期；采集失败时仍上报基础心跳
- **server**：启动时自动建表；非法 JSON 返回 400；鉴权失败返回 401；WoL 广播地址非法返回 400；数据库错误返回 500 并记录日志
- **前端**：网络错误显示顶部提示条并保留上次数据；登录过期自动跳转登录页

## 9. 部署

### 9.1 服务端（飞牛 NAS）

- 提供 `docker-compose.yml`：`server` 服务 + 可选的 `cloudflared` 服务（profile 控制）
- 数据卷：`./data` 挂载到容器 `/data` 存放 SQLite
- 环境变量：`ADMIN_PASSWORD`、`AGENT_TOKEN`、`LISTEN_ADDR`（默认 `:8080`）、`WOL_BROADCAST`（默认 `255.255.255.255`）
- 镜像基于 `gcr.io/distroless/static` 或 `alpine`，单二进制

### 9.2 agent

- 发布产物：`agent-windows-amd64.exe`、`agent-linux-amd64`、`agent-linux-arm64`（覆盖树莓派）
- Windows：提供 `install-windows.ps1`（用 `schtasks` 注册开机启动计划任务，SYSTEM 账户运行）与卸载脚本
- Linux：提供 `headless-ip-agent.service` systemd 模板，README 说明安装步骤
- 配置示例：`agent.exe -server https://ip.example.com -token <AGENT_TOKEN>`，或对应环境变量 `SERVER_URL`、`AGENT_TOKEN`

### 9.3 文档

- 根目录 `README.md`：架构简述、快速启动、NAS 部署、Cloudflare Tunnel 配置要点、agent 安装、WoL 说明

## 10. 测试

- **server 单元测试**：在线判定边界（29s/30s/31s）、鉴权中间件、上报 upsert（新增主机、IP 变化、网卡减少）、主 IP 选择规则
- **server API 测试**：使用 `httptest` 覆盖登录、列表、PATCH、WOL 参数校验
- **agent 测试**：网卡信息过滤（回环/链路本地）、主 IP 选择、上报 payload 构建
- **端到端手工验证**：本地启动 server 与 agent，浏览器验证登录、列表实时更新、复制 IP、编辑备注、WoL

## 11. 项目结构

```
无头骑士IP/
├── cmd/
│   ├── server/main.go
│   └── agent/main.go
├── internal/
│   ├── server/        # HTTP handlers、鉴权、SSE、WoL
│   ├── store/         # SQLite 访问层
│   ├── agent/         # 采集与上报
│   └── shared/        # 上报/接口数据结构
├── web/               # 内嵌静态资源
├── deploy/
│   ├── docker-compose.yml
│   ├── Dockerfile
│   └── agent/         # systemd unit、Windows 安装脚本
├── docs/superpowers/specs/
└── README.md
```
