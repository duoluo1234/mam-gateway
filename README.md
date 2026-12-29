# m@m Gateway

**100% 开源全平台双核透明代理网关与智能 DNS 牵引控制面** — `MosDNS v5 + Mihomo / sing-box`

`m@m` 将开源高性能 **MosDNS v5**（解析层分流牵引引擎）与 **Mihomo (Meta)** / **sing-box**（数据面硬互斥透明代理内核）深度解耦整合，提供全中文 Liquid Glass 统一控制面（6 大模块化导航：`概览 / 监控 / 出口 / 入站 / DNS / 设置`），原生支持 **PVE LXC、KVM 虚拟机、物理机（systemd / OpenRC / OpenWrt procd）与 Docker（`amd64` + `arm64`）**，已实测完整对接 **RouterOS v7、OpenWrt 24.10 / 25.12、ImmortalWrt 25.12 与爱快 iKuai 3.x/4.0**。

---

## 界面实景预览（已开启内置抗 AI 实心强脱敏）

| 网关实时概览 & 流量趋势 | 分流雷达 2.0 & 网络医生 10 项体检 |
| :---: | :---: |
| ![概览](docs/screenshots/01-overview.png) | ![分流雷达与网络医生](docs/screenshots/02-radar.png) |

| 出口节点与策略组 | 智能 DNS 上游管理 & 延迟监控 |
| :---: | :---: |
| ![出口节点](docs/screenshots/03-egress.png) | ![DNS管理](docs/screenshots/12-dns.png) |

<details open>
<summary><b>📂 外网入口六大独立小签完整实景（DDNS / TLS 证书 / 反向代理 / STUN 穿透 / CF Tunnel / 端口映射）</b></summary>

| 🌍 双栈 DDNS | 🔐 TLS 证书中心 |
| :---: | :---: |
| ![双栈DDNS](docs/screenshots/06-ext-ddns.png) | ![TLS证书](docs/screenshots/07-ext-certs.png) |

| 🔀 多域名 SNI 反向代理 | ⚡ STUN 内网穿透（Lucky 平替） |
| :---: | :---: |
| ![反向代理](docs/screenshots/08-ext-proxy.png) | ![STUN内网穿透](docs/screenshots/09-ext-stun.png) |

| ☁️ Cloudflare Tunnel (cloudflared) | 🎯 端口映射与主路由现役总表 |
| :---: | :---: |
| ![Cloudflare Tunnel](docs/screenshots/10-ext-cftunnel.png) | ![端口映射](docs/screenshots/11-ext-portfwd.png) |

</details>

<details>
<summary><b>📂 更多核心页面实景（回家入站 / WireGuard / 主路由自动对接 / 配置快照与定时备份）</b></summary>

| 代理回家入站（VLESS+REALITY / Trojan） | 内核态 WireGuard 回家（联动 DDNS） |
| :---: | :---: |
| ![代理入站](docs/screenshots/04-inbounds-proxy.png) | ![WireGuard回家](docs/screenshots/05-inbounds-wg.png) |

| 多主路由自动对接器（ROS / OpenWrt / 爱快） | 全量配置导出与 7 份定时自动备份 |
| :---: | :---: |
| ![主路由自动对接](docs/screenshots/13-router.png) | ![配置快照与备份](docs/screenshots/14-backup.png) |

</details>

---

## 目录

- [界面实景预览（已开启内置抗 AI 实心强脱敏）](#界面实景预览已开启内置抗-ai-实心强脱敏)
- [核心技术特性](#核心技术特性)
- [环境要求](#环境要求)
- [快速部署](#快速部署)
  - [方式一：GitHub 一键在线安装 / 无损升级（推荐 · LXC / VM / 物理机）](#方式一github-一键在线安装--无损升级推荐--lxc--vm--物理机)
  - [方式二：Docker Compose 容器化部署](#方式二docker-compose-容器化部署)
  - [方式三：从源码静态编译](#方式三从源码静态编译)
- [主路由对接指南](#主路由对接指南)
  - [OpenWrt 对接](#openwrt-对接)
  - [爱快 (iKuai) 对接](#爱快-ikuai-对接)
  - [RouterOS v7 对接](#routeros-v7-对接)
- [控制面六大板块功能说明](#控制面六大板块功能说明)
- [常见问题 FAQ](#常见问题-faq)
- [开源协议](#开源协议)

---

## 核心技术特性

### 1. 解析层智能 DNS 牵引（MosDNS v5）
- **三模式 DNS 分流牵引（Traffic Steering）**：
  - **`Fake-IP 透明牵引（Zero DNS Leak · 默认推荐）`**：国内域名返回真实 IP 直出；境外与未知域名下发 `198.18.0.0/15` 虚拟地址段，直接牵引至代理内核 TUN 数据面，实现零 DNS 泄漏与毫秒级路由收敛。
  - **`Real-IP 零泄漏（Zero DNS Leak）`**：国内直连走加密 DoH，境外与未知域名直走 SOCKS5 代理加密 DoH，无 Fake-IP 兼容性顾虑。
  - **`Real-IP 智能分流 + 漏网域名自学习（Auto-Learn CN）`**：未知域名优先经境外加密 DoH 解析（0 泄漏），若应答 IP 命中 `geoip_cn`（国内地址段），自动回切国内 DoH 获取最优 CDN，并由后台协程经 `query_summary` 无损收录至持久化 `learned_cn.txt`，后续查询直接命中本地直连（0 QPS 损耗，支持随时审计、删改与清空）。
- **多维度开源规则集与优先级管线**：
  - 内置 7 套开源规则集独立开关（关闭时不加载进内存 Trie / Radix 树以保极限 QPS）：国内直连 (`geosite_cn`)、苹果国内 (`apple_cn`)、微软国内 (`microsoft_cn`)、Google 国内 (`google_cn`)、海外代理 (`geosite_non_cn`)、DNS 广告拦截 (`ad_block`, `NXDOMAIN`)、PCDN 调度屏蔽 (`pcdn_domains`)。
  - 支持覆盖内置规则集远程 URL、添加自定义远程规则集，并保留 6 套最高优先级本地名单（强制直连 / 强制代理 / 强制境外真实 IP `realip_domains` / 自定义屏蔽 / PCDN / 自定义 Hosts）。
- **精细化 SVCB / HTTPS RR 与 ECH 过滤及缓存引擎**：
  - **代理与未知域名强制屏蔽 `Type64 (SVCB)` / `Type65 (HTTPS)`**：即便关闭类型屏蔽开关，仍强制返回空记录（`NOERROR / NODATA`），彻底杜绝客户端利用 `ipv4hint`/`ipv6hint` 绕过 Fake-IP 或因 `ECH (Encrypted Client Hello)` 破坏代理 SNI 嗅探。
  - **国内直连保留 `HTTPS (Type65)` 解析**：保留国内主流应用的 HTTP/3 (QUIC) 0-RTT 建连优势（仅在全局禁 IPv6 `drop_all` 模式下联动屏蔽以防 `ipv6hint` 抢跑）。
  - **高性能缓存与上游隧道隔离**：支持核心缓存、乐观缓存（Lazy Cache）、缓存落盘持久化（`dump_file` 重启零预热损失）、三档 IPv6 (AAAA) 策略，以及按上游独立绑定直连、默认代理或任意国家策略组 / 单节点专属 SOCKS5 隧道。
- **全中文白话日志审计与按需抓包**：
  - 将 MosDNS / Mihomo / sing-box 运行日志实时解析为全中文白话表格并附带「可能原因」诊断，支持一键切换原版终端日志及自定义秒数（10~3600s，默认 60s）临时抓包。

### 2. 数据面双代理内核热切换与三核生命周期管理
- **Mihomo (Meta) ↔ sing-box（含 reF1nd）硬互斥双核**：自动完成配置等价转换与脱机校验，支持零断流热切换。
- **三核官方 Release 升级体系**：MosDNS v5、Mihomo、sing-box 均支持面板直连官方 GitHub Release 自动匹配架构（`amd64`/`arm64`/CPU ISA 指令集）一键升级、本地上传与探活失败自动回滚。
- **零重载 QUIC 快速降级开关（Fast Fallback）**：通过动态增删内核 `iptables` 规则对代理域名 `UDP/443` 返回 `ICMP Port Unreachable`（`<1ms` 触发浏览器回退 HTTP/2 over TCP），切换过程不重载代理内核、零断流。

### 3. 回家入站、ECMP 竞速与全平台硬件自愈
- **多协议回家入站**：内核态 `WireGuard`（独立于代理内核，附带 2.5s 实时下行/上行速率监控）+ `VLESS-Vision + REALITY` / `Trojan` / `Shadowsocks`，支持扫码与客户端分流模板导出，并可在导出时联动面板 STUN 规则的对外域名与当前公网端口。
- **ECMP 多路径轻错峰竞速（Staggered Racing）**：自动识别本机真实出口 IPv4，多路轻错峰建连避开运营商高延迟慢路。
- **全平台硬件/网络自愈引擎**：自动画像 LXC / KVM / Docker / 物理机，一键落地 BBRv1 + fq、网卡 GRO 调优、单臂旁路由 v4/v6 `MASQUERADE`、`rp_filter=0`、`accept_ra=2`、systemd `Nice` / `GOMEMLIMIT` 防 OOM 配额与 5 分钟周期自愈守护。
- **RFC 9636 Slim TZif 时区引擎**：零外部依赖解析 Slim TZif v1–v4 与 POSIX TZ Footer，精准推算夏令时区冬夏偏移。

### 4. 分流雷达 2.0 与单节点零打扰沙盒验货台
- **Network X-Ray 综合体检总评**：综合出口纯净度、流媒体/AI 真解锁率、IPv4/IPv6 双栈连通性与活跃出口均值延迟，输出 `A+ ~ F` 评级与跨维度异常告警。
- **EgressLens 出口照妖镜 & IPv6 双栈核验**：并发探测国内物理口单栈（`SO_BINDTODEVICE` 绕过 TUN）与 12 路海外业务 `/cdn-cgi/trace`，按真实出口 IP 自动聚合卡片并实时检测 IPv6 绕过泄漏。
- **免 Key 多源出口 IP 纯净度评分**：并发查询 RDAP 官方注册国（原生 IP vs 广播 IP）、`ipwho.is` ASN、Shodan InternetDB 开放端口与风险标签及公共 DNSBL 黑名单，输出 `0–100` 评分与扣分明细，支持任意 IP 手动体检。
- **单节点全项沙盒验货台（零打扰现网）**：拉起独立瞬时沙盒进程直出物理网卡，不修改现网配置、不中断在线连接；支持选择网关已有节点或粘贴新节点链接（`vless://`、`trojan://`、`ss://`、`vmess://`、`hysteria2://`、`tuic://`、`socks5://`、Clash YAML）先验货（29 项 AI/流媒体真解锁 + IP 纯净度）并一键将已解锁服务分流至该节点。

### 5. 多主路由自动对接、外网入口六合一、网络医生与全量备份（v1.1 起持续演进）
- **DNS ↔ 代理规则双边自动联动**：在「出口 → 分流规则」或「DNS → DNS 规则与名单」任一侧增删自定义直连/代理域名，后台自动同步写齐另一侧并热重载，彻底消除双引擎规则打架。
- **单节点手工导入 & 定时规则库更新**：支持全协议分享链接（`vless://`、`trojan://`、`ss://`、`vmess://`、`hysteria2://`、`tuic://` 等）或 Clash YAML 单条/批量直导入库（导入前自动 `mihomo -t` 校验）；MosDNS GeoIP/GeoSite 规则库支持自定义库源与每周定时自动更新开关。
- **GitHub 自动检查更新 + Ed25519 签名校验一键热升级**：侧栏与顶栏实时展示当前版本；后台每 6 小时自动检查 GitHub Release 新版并在顶栏提示，支持面板一键热升级（官方 `SHA256SUMS.txt` + Ed25519 签名清单校验 + ELF 预检 + 12 秒看门狗探活失败自动回退，升级期间不断网并联动重启 `mam-ecmp`）。非官方下载地址必须提供 SHA-256 才会更新。
- **上游二进制摘要校验**：Mihomo / sing-box / MosDNS / cloudflared 官方升级会校验 GitHub Release 资产自带的 SHA-256 摘要，上游缺失摘要时安全失败；自定义内核直链必须填写 64 位 SHA-256。acme.sh 引导改为在固定 Release tag 下校验 `acme.sh` 与 `dnsapi/dns_cf.sh` 后本地安装，不再 `curl | sh`。可通过环境变量 `MAM_GITHUB_TOKEN`（或 `GITHUB_TOKEN`）提高 GitHub API 额度。
- **可选 FORWARD 默认 DROP 加固**：执行 `mam-panel -harden-forward` 会仅放行 eth0↔eth0、eth0↔utun 与 wg0 转发，并将 IPv4/IPv6 `FORWARD` 默认策略改为 `DROP`，同时安装重启后仍生效的 systemd 单元；已启用时网络自愈巡检会维持该策略。该白名单按当前网关拓扑设计，多网卡自定义拓扑请先核对规则。
- **多主路由自动对接器（Router Adapters）**：实测完整适配 **RouterOS v7 (REST API)**、**OpenWrt 24.10 / 25.12、ImmortalWrt 25.12 (ubus RPC / UCI)**、**爱快 iKuai 3.x & 4.0 (HTTP/HTTPS API)**、**OPNsense** 与 **VyOS**；支持一键同步 DHCP 租约、通用拉取主路由现役端口映射防冲突、极简 FastTrack 无损加速牵引与回家/反代/STUN 端口一键联动（RouterOS 自动补齐 `dstnat` + 置于兜底丢弃前的 `forward accept`）。
- **按 MAC 设备分组管控与全网定时断网联动**：预置 4 组策略，后台每 30 秒跟随 ARP/租约自动追踪换 IP；进入 `REJECT` 断网状态时自动联动 RouterOS / OpenWrt (`fw4`) / 爱快 (`acl_mac`) 实现含国内直连在内的真全网断网，到点自动恢复。
- **抗 AI 零像素泄露实心强脱敏**：一键将全站域名、IP、密钥、UUID、订阅链接与二维码替换为不可逆实心斜纹封条，截图分享零隐私风险。
- **外网入口六合一（原生平替 Lucky + Cloudflare Tunnel）**：内置双栈 DDNS、Let's Encrypt EC-384 自动签发续期、多域名 SNI 反代（WebSocket + CIDR 白名单）、跟随 MAC 端口映射、**纯 Go 原生 STUN 内网穿透**（RFC 3489/5780 精确 NAT1~NAT4 体检 + TCP/UDP 保活打洞 + 自定义自建 STUN + Cloudflare A 记录自动同步 + **Cloudflare 固定域名 302 自动跳转** + 主路由自动放行与过期端口回收 + 实时日志）与 **Cloudflare Tunnel (`cloudflared`)** 一键安装托管（Token `0600` 隔离 + Fake-IP 边缘直连 + 面板内直管域名行内编辑与单条停用/启用）。
- **网络医生 10 项全维体检 & 全链路流量追踪**：一键输出健康总分、10 项体检明细（含磁盘/内存水位与安全基线）与 5 步域名决策链追踪（精准区分直连/Fake-IP/代理/拦截），并同步暴露为 MCP 只读诊断工具。
- **全量配置导出/迁移 & 定时自动备份**：支持流式导出全套 `.tar.gz` 备份包与上传一键迁移还原（自动排除密码文件防锁死），内置定时自动备份（默认每天 1 次、仅保留最近 7 份自动轮转清理）。

---

## 环境要求

- **目标架构**：Linux `amd64` (x86_64) 或 `arm64` (aarch64)
- **运行平台**：PVE LXC（需挂载 `/dev/net/tun`）、KVM/ESXi 虚拟机、Debian/Ubuntu/RHEL/Alpine/OpenWrt 物理机或 Docker
- **推荐资源**：1C / 512MB 起步（推荐 2~4C / 1~2GB，常驻内存约 120~150MB）
- **监听端口**：`:53`（MosDNS UDP/TCP）、`:80`（Web 控制面，可通过 `MAM_PORT` 指定）、`:7890`（Mixed 代理端口）

> **PVE LXC 宿主机配置**：请在 `/etc/pve/lxc/<CTID>.conf` 中追加以下两行以放行 TUN 设备：
> ```ini
> lxc.cgroup2.devices.allow: c 10:200 rwm
> lxc.mount.entry: /dev/net/tun dev/net/tun none bind,create=file
> ```

---

## 快速部署

### 方式一：GitHub 一键在线安装 / 无损升级（推荐 · LXC / VM / 物理机）

自动识别 `amd64 / arm64`，从 GitHub Releases 拉取最新版 `mam-panel` 并强制做 **`SHA256SUMS.txt` 校验**，按需自动安装 `MosDNS v5` / `Mihomo` / `sing-box`、离线规则集与全部 `systemd` 服务（重复执行为无损升级，绝不覆盖已有订阅与配置）：

```bash
curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo bash
```

常用自定义参数：

```bash
# 自定义端口（默认 80）
curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo MAM_PORT=8080 bash

# 国内网络使用 GitHub 加速前缀或代理
curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo GH_PROXY=https://gh-proxy.com/ bash

# 自动探测环境并采用 Docker Compose 一键部署（无需手动 git clone）
curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo bash -s -- --docker

# 仅卸载服务（保留配置目录）
curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo bash -s -- --uninstall
```

部署完成后访问 **`http://<网关IP>/`**，首次初始化请通过 `sudo cat /etc/mam/.bootstrap-token` 获取 `0600` 引导码设置面板管理员密码。

### 方式二：Docker Compose 容器化部署

预构建多架构镜像（`linux/amd64` + `linux/arm64`）发布在 GitHub Container Registry：

```bash
docker pull ghcr.io/duoluo1234/mam-gateway:v1.8.2
# 或: docker pull ghcr.io/duoluo1234/mam-gateway:latest
```

使用预构建镜像启动：

```bash
git clone https://github.com/duoluo1234/mam-gateway.git
cd mam-gateway/docker
docker compose -f docker-compose.ghcr.yml up -d
```

指定版本：`MAM_IMAGE=ghcr.io/duoluo1234/mam-gateway:v1.8.2 docker compose -f docker-compose.ghcr.yml up -d`。

无法访问 Registry 时，可下载 Release 中的 `mam-gateway-v1.8.2-docker-amd64.tar.gz` 或 `mam-gateway-v1.8.2-docker-arm64.tar.gz` 后执行：

```bash
docker load < mam-gateway-v1.8.2-docker-amd64.tar.gz   # arm64 使用 -arm64 归档
```

导入后的本地镜像标签为 `mam-gateway:v1.8.2-amd64` / `mam-gateway:v1.8.2-arm64`，可用导入的本地镜像启动：

```bash
MAM_IMAGE=mam-gateway:v1.8.2-amd64 docker compose -f docker-compose.ghcr.yml up -d
# arm64 使用 MAM_IMAGE=mam-gateway:v1.8.2-arm64
```

`install.sh --docker` 的本地构建模式仍保留，可用 `docker compose up -d` 使用本地构建的 `mam-gateway:latest`。

容器采用 `network_mode: host` 并需要 `NET_ADMIN` 权限与 `/dev/net/tun` 设备映射；持久化数据挂载在 `./data/`。

首次启动后获取 `0600` 引导码并访问 `http://<网关IP>/` 初始化管理员密码：

```bash
docker exec mam-gateway cat /etc/mam/.bootstrap-token
```

### 方式三：从源码静态编译

需 Go 1.24+：

```bash
git clone https://github.com/duoluo1234/mam-gateway.git
cd mam-gateway
go test -race ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o mam-panel .
```

构建完整离线发行包（需先将官方 `mosdns`、`mihomo`、`sing-box` 置于 `cores/linux-amd64/` 或 `cores/linux-arm64/`）：

```bash
ARCH=amd64 VER=v1.8.2 bash package.sh
```

---

## 主路由对接指南

假设主路由 IP 为 `192.168.0.1`，`m@m` 旁路由网关 IP 为 `192.168.0.250`：

### OpenWrt 对接
1. **模式 A（全屋透明旁路由 · 零路由配置）**：
   - 「网络 → 接口 → LAN → DHCP 服务器 → 高级设置」添加 DHCP 选项：`3,192.168.0.250`（网关）与 `6,192.168.0.250`（DNS）。
2. **模式 B（Fake-IP DNS 牵引 · 主路由直出国内）**：
   - 保持主路由网关不变，仅将 DHCP DNS (`6,192.168.0.250`) 指向 `m@m`，并在「网络 → 路由」新增静态路由：目的 `198.18.0.0/15`，下一跳 `192.168.0.250`。

### 爱快 (iKuai) 对接
1. 「网络设置 → DHCP 设置 → DHCP 服务端」将首选 DNS 设为 `192.168.0.250`（全屋旁路由模式可同时将默认网关设为 `192.168.0.250`）。
2. Fake-IP 牵引模式下，在「高级应用 → 静态路由」添加目的地址 `198.18.0.0/15`、网关 `192.168.0.250`。
3. `m@m` 已自动配置单臂旁路由 `MASQUERADE` 与 `rp_filter=0`，无需在爱快侧额外关闭非对称检查。

### RouterOS v7 对接
1. **DHCP 下发 DNS**：`/ip dhcp-server network set [find] dns-server=192.168.0.250`
2. **Fake-IP 牵引静态路由**：
   ```routeros
   /ip route add dst-address=198.18.0.0/15 gateway=192.168.0.250 comment="m@m Fake-IP 网段牵引"
   ```
3. **DNS 53 端口劫持豁免**：若主路由开启了局域网 UDP/TCP 53 透明劫持，将 `192.168.0.250` 加入豁免地址列表（`m@m` 默认使用加密 DoH 防环路，豁免后可在面板一键启用 223/119 明文 UDP 进一步压低首包延迟）。

---

## 控制面六大板块功能说明

`m@m` 控制面按功能高内聚划分为 **6 大主导航板块**，顶栏实时展示 MosDNS / 代理核心状态、当前版本与 GitHub 新版提示角标，并内置全局命令搜索 (`⌘K` / `/`) 与一键 **抗 AI 实心强脱敏** 按钮：

### 1. 概览（Overview）
- **实时核心仪表盘**：一屏呈现上下行实时速率、TCP/UDP/ICMP 连接数、在线设备数、每秒 PPS / SYN 握手数、MosDNS 响应耗时与真实缓存命中率、主机 CPU/内存分进程占比与累计代理流量。
- **入站协议与出口节点速览**：快速查看透明代理 + Mixed + WireGuard + VLESS/Trojan 回家通道状态与各地区策略组实时延迟。
- **近 10 分钟流量 & DNS QPS 趋势 + 流量路径全景**：实时折线图与直连/代理占比动态飞线可视化。

### 2. 监控（Monitor）
- **实时连接**：按来源设备、目标域名/IP、命中规则、代理链路与流量实时检索并一键断开异常连接。
- **内网客户端**：基于连接 ID 增量精确统计每台内网设备的**纯代理流量**（剥离直连流量）与基于 `AF_PACKET/cBPF` 零损耗统计的 **DNS 查询次数**；支持一键修改设备备注、单机指定策略（直连 / 全局 / 指定国家 / 断网）与流量统计归零。
- **设备分组管控**：按 MAC 地址将设备归入「默认智能分流 / 纯直连免代理 / 全局代理 / 儿童定时管控」等分组，后台每 30 秒自动跟随 DHCP 租约与 ARP 追踪换 IP；支持星期过滤与跨午夜定时窗口（如 `22:30-07:00`），进入 `REJECT` 断网状态时自动联动 RouterOS / OpenWrt (`fw4`) / 爱快 (`acl_mac`) 实现含国内直连在内的真全网断网，到点自动零残留恢复。
- **90 天 / 全年流量趋势**：按 24 小时 / 7 天 / 30 天 / 90 天 / 365 天查看分层流量与 DNS 趋势，带磁盘水位自动清理机制。
- **全中文白话日志**：实时将 MosDNS、Mihomo、sing-box 与面板日志翻译为中文白话并附带原因排查提示，支持一键切换原版终端日志。

### 3. 出口（Outbound）
- **节点组**：可视化切换默认代理与各地区策略组、批量测速优选、自定义新增/删除策略组，以及策略引擎自动评估。
- **分流规则**：统一管理托管开源规则集（`MetaCubeX/meta-rules-dat` 每日自动更新）、自定义直连/代理规则（**默认自动与 MosDNS 名单双边同步对齐，彻底消除规则打架**）、实时域名规则演练 (`Dry-Run`) 与规则健康审计。
- **节点与订阅**：支持远程订阅 URL 导入与定时更新，同时支持**单节点 / 多行批量手工导入**（兼容 `vless://`、`trojan://`、`ss://`、`vmess://`、`hysteria2://`、`tuic://`、`socks5://` 与 Clash YAML，导入前自动 `mihomo -t` 校验）。
- **分流雷达 2.0**：集成 Network X-Ray 综合评级（`A+ ~ F`）、EgressLens 出口照妖镜与 IPv4/IPv6 双栈防泄漏核验、免 Key 多源 IP 纯净度评分、29 项 AI/流媒体真解锁矩阵，以及**单节点零打扰沙盒验货台**（支持验货满意后一键入库或一键指定分流）。
- **ECMP 快路**：独立守护进程（`mam-ecmp.service`）承载多路径错峰竞速，面板升级或重启时全程不断流。

### 4. 入站（Inbounds）
- **代理入站 & 活动监控**：一键创建管理 `VLESS+REALITY` / `Trojan` / `Shadowsocks` 回家通道，支持二维码扫码与客户端分流模板导出；入站活动按通道汇总展示并自动识别来源公网 IP 归属运营商。
- **WireGuard 回家**：独立于代理内核的内核态 `wg0` 回家服务（自动启用 `PresharedKey` 加密、NAT 转发与实时速率监控），支持多 Peer 管理、配置下载与二维码扫码。
- **外网入口与反代（六合一套件）**：
  - **双栈 DDNS**：支持 Cloudflare / DNSPod / 自定义 Webhook 物理口直探公网 IPv4/IPv6 自动同步；
  - **TLS 证书中心**：支持 Let's Encrypt DNS-01 自动签发与续期（EC-384）、自有 PEM 导入与一键生成 10 年自签 ECC 证书；
  - **多域名 SNI 反向代理**：支持路径分流、WebSocket 透传、强制 HTTPS 与 CIDR 白名单；
  - **端口映射管理**：支持跟随内网设备 MAC 换 IP 自动追踪转发，内置**主路由现役端口映射只读总表**（默认折叠，自动防端口冲突）及**一键同步外网入口端口到主路由**；
  - **⚡ STUN 内网穿透（原生平替 Lucky）**：纯 Go RFC 5389/3489 引擎，支持一键精准 NAT1~NAT4 体检、TCP 长连接保活与 UDP 打洞、支持自定义自建 STUN 服务器（严格不回退防串出口）、可选自动同步 Cloudflare A 记录、**固定域名 Cloudflare 302 自动跳转（免记端口、零服务器、大流量直连）**、端口变动 Webhook 回调、**主路由一键/自动放行与删停自动回收（RouterOS / OpenWrt / 爱快）**、点击行回显全字段编辑与折叠式运行日志；在入站「导出回家配置」时自动关联目标端口匹配的 STUN 规则；
  - **☁️ Cloudflare Tunnel (`cloudflared`)**：零公网 IP / 零端口映射内网穿透，面板一键下载安装官方 `cloudflared` 并托管 `mam-cloudflared.service`（Token `0600` 隔离不入进程命令行、Fake-IP 旁路由自动规避、支持脱敏日志查看），配置 CF API Token 后可在面板内直接添加、行内编辑目标服务地址、单条一键停用/启用（保留本地配置秒恢复）或删除公网域名。

### 5. DNS
- **上游与状态 / 健康看板**：分别管理国内直连与境外加密上游（UDP / TCP / DoT / DoH），实时显示延迟，支持为每条境外上游独立指定直连、默认代理或任意国家组/单节点专属 SOCKS5 隧道。
- **DNS 规则与名单**：7 套内置开源规则集独立开关、支持自定义更换规则库源与**定时自动更新开关（默认每周）**；统一管理强制直连、强制代理（自动联动代理规则）、强制境外真实 IP、广告/自定义屏蔽、PCDN 屏蔽、**自学习国内域名库**与本地 Hosts。
- **缓存与开关**：一键切换 `Fake-IP` / `Real-IP 零泄漏` / `Real-IP 智能分流 + 国内自学习` 三大模式，精细控制核心缓存、乐观缓存（Lazy Cache）、缓存落盘持久化、IPv6 (AAAA) 三档策略与 HTTPS/SVCB (Type64/65) 防泄漏。
- **Hosts 与 CF 优选**：内置 Cloudflare 官方双栈网段直出测速排序，以及任意域名多候选 IP 测速排序并无损写入 `hosts.txt`。
- **DNS 日志与拨测**：实时域名解析拨测、自定义时长（10~3600s）临时抓包排障与 MosDNS 配置预览。

### 6. 设置（Settings）
- **代理与内核**：`Mihomo (Meta) ↔ sing-box` 硬互斥双核一键热切换（自动转换全部节点与规则并脱机校验）、MosDNS / Mihomo / sing-box 三核官方 Release 一键在线升级与自动回滚、零重载 QUIC 快速降级开关。
- **主路由自动对接**：内置 4 步首次接入引导向导；统一对接 **RouterOS v7 / OpenWrt 24.10 / 25.12 / 爱快 iKuai 3.x & 4.0 / OPNsense / VyOS**，支持连通测试、DHCP 租约同步、极简 FastTrack 无损路由下发与一键脚本生成。
- **网络优化**：自动识别 LXC / KVM / 物理机 / Docker，一键落地 BBRv1 + fq、网卡 GRO、旁路由 NAT 与 5 分钟自动巡检自愈；内置 RFC 9636 Slim TZif 时区设置。
- **配置快照与全量备份**：一键导出全量 `.tar.gz` 配置包与上传迁移还原，内置定时自动备份（默认每天 1 次、仅保留最近 7 份自动轮转清理）与历史回滚。
- **面板与外观**：多套深浅/毛玻璃主题切换、侧栏/顶栏布局切换、自定义品牌名称与管理密码鉴权保护（PBKDF2-HMAC-SHA256 600,000 轮、旧哈希登录时自动迁移、至少 8 位密码 + 可识别可信反代的暴力破解限流 + CSP/HSTS + 写操作审计日志）。
- **面板更新**：每 6 小时自动检测 GitHub 新版并在顶栏提示，支持一键在线热升级（ELF 预检 + 12 秒看门狗自动回滚，全程不断网）或本地上传包更新。
- **MCP 接入 & 接入指南**：内置标准 MCP Server（Bearer Token 鉴权 + 读写权限控制 + Token 默认 30 天自动轮换，暴露网关诊断与受控运维工具供 AI 助手调用）及各主路由快速接入文档。

---

## 常见问题 FAQ

- **Q：DNS 规则集与代理分流规则会冲突吗？**
  - 不会。两者处于解耦的上下游层级：DNS 规则（解析层牵引）仅决定下发国内真实 IP（直出不进代理）还是 Fake-IP/境外 IP（牵引进入代理 TUN）；代理分流规则（数据面选路）决定进入代理后的连接路由至哪个地区节点。若需覆盖某条国内直连规则，将目标域名加入最高优先级的「强制代理」名单即可。
- **Q：Real-IP 模式下为何 `ping www.youtube.com` 超时，但网页访问正常？**
  - 代理协议（VLESS / Trojan / SS）仅封装传输层 TCP/UDP，不转发网络层原生 ICMP；Fake-IP 下由虚拟网卡本地代答 ICMP，Real-IP 下返回真实境外公网 IP 不会伪造假回包。验证连通性请使用 `curl -I https://www.youtube.com` 或浏览器。
- **Q：日志出现公共 DoH `HTTP 429` 限流如何处理？**
  - 公共 DoH 免费节点对单 IP 瞬时 QPS 存在限流阈值。在主路由为 `m@m` 配置 53 端口劫持豁免后，于「DNS → 上游与状态」同时启用 **阿里 UDP 223** 与 **腾讯 UDP 119** 即可彻底消除 429 并提升解析吞吐。
- **Q：正常重启后会丢失热缓存或自学习库吗？**
  - 不会。开启「缓存持久化」（默认开启）后，MosDNS 每 10 分钟及优雅停机前自动落盘，重启即刻恢复热缓存；全部规则集与自学习库 (`learned_cn.txt`) 均持久化于磁盘。

---

## 开源协议

本项目基于 [MIT License](LICENSE) 开源。
