# m@m Gateway

**100% 开源全平台三核透明代理网关与智能 DNS 牵引控制面** — `MosDNS v5 + Mihomo / sing-box / reF1nd`

`m@m` 将开源高性能 **MosDNS v5**（解析层分流牵引引擎）与 **Mihomo (Meta)** / **sing-box 官方版** / **sing-box reF1nd**（数据面硬互斥透明代理内核）深度解耦整合，提供全中文 Liquid Glass 统一控制面（6 大模块化导航：`概览 / 监控 / 出口 / 入站 / DNS / 设置` + 侧栏一体化三核与解析模式快捷切换卡），原生支持 **PVE LXC、KVM 虚拟机、物理机（systemd / OpenWrt procd）与 Docker（`amd64` + `arm64`）**，已实测完整对接 **RouterOS v7、OpenWrt 24.10 / 25.12、ImmortalWrt 25.12 与爱快 iKuai 3.x/4.0**。

---

## 界面实景预览（已开启内置抗 AI 实心强脱敏）

| 网关实时概览 & 流量趋势 | 分流雷达 2.0 & 网络医生 11 项体检 |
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
- [备份与恢复（脱敏 / 加密全量）](#备份与恢复脱敏--加密全量)
- [STUN 穿透联动通知（BT 下载器自动改端口）](#stun-穿透联动通知bt-下载器自动改端口)
- [v1.8.10 安全修复要点](#v1810-安全修复要点)
- [常见问题 FAQ](#常见问题-faq)
- [开源协议](#开源协议)

---

## 核心技术特性

### 1. 解析层智能 DNS 牵引（MosDNS v5）
- **多模式 DNS 分流牵引（侧栏支持 `Real-IP` / `Fake-IP` 一键直切并联动双核）**：
  - **`Fake-IP 透明牵引（默认推荐）`**：本地直连域名返回真实 IP 直出；远端与未知域名下发 `198.18.0.0/15` 虚拟地址段，直接牵引至代理内核 TUN 数据面，实现零 DNS 泄漏与毫秒级路由收敛。
  - **`Real-IP 零泄漏`**：本地直连走加密 DoH，远端与未知域名直走 SOCKS5 通道加密 DoH，无 Fake-IP 兼容性顾虑，并内置独立 `remote_cache`（乐观缓存）大幅降低远端高频域名解析延迟。
  - **`Real-IP 智能分流 + 漏网域名自学习（Auto-Learn）`**：未知域名优先经远端加密 DoH 解析，若应答 IP 命中 `geoip_cn` 直连网段，自动回切常规 DoH 获取最优本地 CDN，并由后台协程经 `query_summary` 无损收录至持久化 `learned_cn.txt`，后续查询直接命中本地直连（0 QPS 损耗，支持随时审计、删改与清空）。
- **多维度开源规则集与优先级管线**：
  - 内置 7 套开源规则集独立开关（关闭时不加载进内存 Trie / Radix 树以保极限 QPS）：直连规则 (`geosite_cn`)、苹果直连 (`apple_cn`)、微软直连 (`microsoft_cn`)、Google 直连 (`google_cn`)、远端分流 (`geosite_non_cn`)、DNS 广告拦截 (`ad_block`, `NXDOMAIN`)、PCDN 调度屏蔽 (`pcdn_domains`)。
  - 支持覆盖内置规则集远程 URL、添加自定义远程规则集，并保留 6 套最高优先级本地名单（强制直连 / 强制代理 / 强制真实 IP `realip_domains` / 自定义屏蔽 / PCDN / 自定义 Hosts）。
- **精细化 SVCB / HTTPS RR 与 ECH 过滤及缓存引擎**：
  - **代理与未知域名强制屏蔽 `Type64 (SVCB)` / `Type65 (HTTPS)`**：即便关闭类型屏蔽开关，仍强制返回空记录（`NOERROR / NODATA`），避免客户端利用 `ipv4hint`/`ipv6hint` 绕过 Fake-IP 或因 `ECH (Encrypted Client Hello)` 破坏 SNI 嗅探。
  - **本地直连保留 `HTTPS (Type65)` 解析**：保留主流应用的 HTTP/3 (QUIC) 0-RTT 建连优势（仅在全局禁 IPv6 `drop_all` 模式下联动屏蔽以防 `ipv6hint` 抢跑）。
  - **高性能缓存与上游隧道隔离**：支持核心缓存、远端缓存、乐观缓存（Lazy Cache）、缓存落盘持久化（`dump_file` 重启零预热损失）、三档 IPv6 (AAAA) 策略，以及按上游独立绑定直连、默认转发或任意地区策略组 / 单节点专属 SOCKS5 通道。
- **全中文白话日志审计与按需抓包**：
  - 将 MosDNS / Mihomo / sing-box 运行日志实时解析为全中文白话表格并附带「可能原因」诊断，支持一键切换原版终端日志及自定义秒数（10~3600s，默认 60s）临时抓包。

### 2. 三核本地独立常驻秒切与全生命周期管理
- **Mihomo (Meta) ↔ sing-box 官方版 ↔ sing-box reF1nd 三核秒切**：
  - 本地独立缓存 `/usr/local/bin/mihomo`、`/usr/local/bin/sing-box-official` 与 `/usr/local/bin/sing-box-ref1nd`，仅首次缺失某分支时自动下载校验缓存，后续互切全程纯本地秒切（0 重复下载）；
  - 左侧边栏内置一体化快捷控制卡（免确认直切 + 异常自动回滚），切核前自动按 L1→L5 拓扑权重稳定归位规则顺序，自动完成双核配置等价转换、脱机 `check` 校验与 20 秒防误杀探活。
- **三核官方 Release 升级体系**：MosDNS v5、Mihomo、sing-box（官方 + reF1nd）均支持面板直连 GitHub Release 自动匹配架构（`amd64`/`arm64`/CPU ISA 指令集）一键升级、本地上传、SHA-256 摘要校验与探活失败自动回滚；代理出口触发 GitHub 匿名限流时自动经物理网卡兜底重试。
- **统一 QUIC 快速降级开关（Fast Fallback）**：同步联动内核规则（带 `GEOIP,PRIVATE,no-resolve` 与 `GEOIP,CN,no-resolve` 保护）与 `iptables` 对转发域名 `UDP/443` 返回 `ICMP Port Unreachable`（`<1ms` 触发浏览器回退 HTTP/2 over TCP）。

### 3. Hosts 与 Cloudflare 边缘智能优选（三端单一真源）
- **多维边缘站点智能研判**：结合加密 DoH 权威解析、多源解析一致性校验、物理网卡直连 TLS/SNI 探活与双链路响应对比（兼容通用人机校验页与反爬重定向），自动精准区分「直连优选」与「需走分流策略」的站点。
- **双核原生 `hosts` 优选直连对齐**：由单一真源同时驱动 **MosDNS (`hosts.txt`)**、**Mihomo (`use-hosts: true` + `hosts:` 托管块)** 与 **sing-box (原生 `"type": "hosts"` DNS Server)**，Real-IP 开启目标域名嗅探时直连拨号 0ms 内存命中优选 IP，不再二次解析绕回慢速地址。
- **双核分层规则隔离与自愈**：独立托管 `cf-auto-direct.yaml` 置于优先业务分流规则之后、兜底规则之前，不覆盖既有策略；支持同主域一致性联动、Top 3 优选 IP 秒级热备切换、30 天冷门记录自洁、前端搜索筛选与单行即时重测。

### 4. 回家入站、ECMP 竞速与全平台硬件自愈
- **多协议回家入站**：内核态 `WireGuard`（独立于代理内核，附带 2.5s 实时下行/上行速率监控）+ `VLESS-Vision + REALITY` / `Trojan` / `Shadowsocks` / `SOCKS5` / `HTTP`，支持扫码与客户端分流模板导出，并可在导出时联动面板 STUN 规则的对外域名与当前公网端口。
- **ECMP 多路径轻错峰竞速（Staggered Racing）**：动态识别本机真实出口 IPv4（防 TUN 自环），多路轻错峰建连避开高延迟慢路。
- **全平台硬件/网络自愈引擎**：自动画像 LXC / KVM / Docker / 物理机，一键落地 BBRv1 + fq、网卡 GRO 调优、单臂旁路由 v4/v6 `MASQUERADE`、`rp_filter=0`、`accept_ra=2`、systemd `UMask=0077` / `GOMEMLIMIT` 配额与 5 分钟周期自愈守护。
- **RFC 9636 Slim TZif 时区引擎**：零外部依赖解析 Slim TZif v1–v4 与 POSIX TZ Footer，精准推算夏令时区冬夏偏移。

### 5. 分流雷达 2.0 与单节点零打扰沙盒验货台
- **Network X-Ray 综合体检总评**：综合出口纯净度、应用服务连通可用率、IPv4/IPv6 双栈连通性与活跃出口均值延迟，输出 `A+ ~ F` 评级与跨维度异常告警。
- **EgressLens 出口照妖镜 & IPv6 双栈核验**：并发探测本地物理口单栈（`SO_BINDTODEVICE` 绕过 TUN）与 12 路远端业务 `/cdn-cgi/trace`，按真实出口 IP 自动聚合卡片并实时检测 IPv6 绕过泄漏。
- **免 Key 多源出口 IP 纯净度评分**：并发查询 RDAP 官方注册国（原生 IP vs 广播 IP）、`ipwho.is` ASN、Shodan InternetDB 开放端口与风险标签及公共 DNSBL 黑名单，输出 `0–100` 评分与扣分明细，支持任意 IP 手动体检。
- **单节点全项沙盒验货台（零打扰现网）**：拉起独立瞬时沙盒进程直出物理网卡，不修改现网配置、不中断在线连接；支持选择网关已有节点或粘贴新节点链接（`vless://`、`trojan://`、`ss://`、`vmess://`、`hysteria2://`、`tuic://`、`socks5://`、Clash YAML）先验货（29 项 AI/流媒体检测 + IP 纯净度）并一键将目标服务分流至该节点。

### 6. 多主路由自动对接、外网入口六合一、网络医生与全量备份
- **DNS ↔ 代理规则双边自动联动**：在「出口 → 分流规则」或「DNS → DNS 规则与名单」任一侧增删自定义直连/代理域名，后台自动同步写齐另一侧并热重载，彻底消除双引擎规则冲突。
- **单节点手工导入 & 定时规则库更新**：支持全协议分享链接或 Clash YAML 单条/批量直导入库（导入前自动校验）；MosDNS GeoIP/GeoSite 规则库支持自定义库源与每周定时自动更新开关。
- **GitHub 自动检查更新 + Ed25519 签名校验一键热升级**：侧栏与顶栏实时展示当前版本；后台每 6 小时自动检查 GitHub Release 新版并在顶栏提示，支持面板一键热升级（官方 `SHA256SUMS.txt` + Ed25519 签名清单校验 + ELF 预检 + 12 秒看门狗探活失败自动回退，升级期间不断网并联动重启 `mam-ecmp`）。非官方下载地址必须提供 SHA-256 才会更新。
- **上游二进制摘要校验**：Mihomo / sing-box / MosDNS / cloudflared 官方升级均校验 GitHub Release 资产自带的 SHA-256 摘要；自定义内核直链必须填写 64 位 SHA-256。acme.sh 引导在固定 Release tag 下校验后本地安装。可通过环境变量 `MAM_GITHUB_TOKEN`（或 `GITHUB_TOKEN`）提高 GitHub API 额度。
- **可选 FORWARD 默认 DROP 加固**：执行 `mam-panel -harden-forward` 仅放行 eth0↔eth0、eth0↔utun 与 wg0 转发，并将 IPv4/IPv6 `FORWARD` 默认策略改为 `DROP`，同时安装重启后仍生效的 systemd 单元。
- **多主路由自动对接器（Router Adapters）**：实测完整适配 **RouterOS v7 (REST API)**、**OpenWrt 24.10 / 25.12、ImmortalWrt 25.12 (ubus RPC / UCI)**、**爱快 iKuai 3.x & 4.0 (HTTP/HTTPS API)**、**OPNsense** 与 **VyOS**；支持一键同步 DHCP 租约、通用拉取主路由现役端口映射防冲突、极简 FastTrack 无损加速牵引与回家/反代/STUN 端口一键联动。
- **按 MAC 设备分组管控与全网双栈定时断网联动**：预置 4 组策略，后台每 30 秒跟随 ARP/IPv6 邻居与租约自动追踪换 IP；策略变更按受影响 IP 精准踢断连接（不误杀其他设备长流）；进入 `REJECT` 断网状态时自动联动 RouterOS / OpenWrt (`fw4`) / 爱快 (`acl_mac`) 实现 IPv4/IPv6 双栈全网断网，到点自动恢复。
- **抗 AI 零像素泄露实心强脱敏**：一键将全站域名、IP、密钥、MCP Token、UUID、订阅链接与二维码替换为不可逆实心斜纹封条，截图分享零隐私风险。
- **外网入口六合一（原生平替 Lucky + Cloudflare Tunnel）**：内置双栈 DDNS、Let's Encrypt EC-384 自动签发续期、多域名 SNI 反代（路径边界校验 + WebSocket + CIDR 白名单）、跟随 MAC 端口映射、**纯 Go 原生 STUN 内网穿透**（RFC 3489/5780 精确 NAT1~NAT4 体检 + TCP/UDP 保活打洞 + 自定义自建 STUN + Cloudflare A 记录自动同步 + **Cloudflare 固定域名 302 自动跳转** + 主路由自动放行与过期端口回收 + 实时日志）与 **Cloudflare Tunnel (`cloudflared`)** 一键安装托管（Token `0600` 隔离 + Fake-IP 旁路由自动规避 + 面板内直管域名行内编辑与单条停用/启用）。
- **网络医生 11 项全维体检 & 全链路流量追踪**：一键输出健康总分、11 项体检明细（含双源权威 DNS 泄漏检测）与 5 步域名决策链追踪（精准区分直连/Fake-IP/转发/广告拦截），并同步暴露为 MCP 只读诊断工具。
- **配置导出/迁移 & 定时自动备份**：默认脱敏导出 `.tar.gz`（排除全部含密文件、订阅链接脱敏）；勾选「包含私密配置」并设置至少 8 位密码后，导出加密全量包 `.tar.gz.enc`，导入时输密码解密还原。内置定时自动备份（默认每天 1 次、保留最近 7 份，本机全量、权限 `0600`）。详见[备份与恢复](#备份与恢复脱敏--加密全量)。

---

## 环境要求

- **目标架构**：Linux `amd64` (x86_64) 或 `arm64` (aarch64)
- **运行平台**：PVE LXC（需挂载 `/dev/net/tun`）、KVM/ESXi 虚拟机、Debian/Ubuntu/RHEL/Alpine/OpenWrt 物理机或 Docker
- **推荐资源**：1C / 512MB 起步（推荐 2~4C / 1~2GB，常驻内存约 120~150MB）
- **监听端口**：`:53`（MosDNS UDP/TCP）、`:80`（Web 控制面，可通过 `MAM_PORT` 指定）、`:7890`（仅环回 `127.0.0.1` Mixed 端口）

> **PVE LXC 宿主机配置**：请在 `/etc/pve/lxc/<CTID>.conf` 中追加以下两行以放行 TUN 设备：
> ```ini
> lxc.cgroup2.devices.allow: c 10:200 rwm
> lxc.mount.entry: /dev/net/tun dev/net/tun none bind,create=file
> ```

---

## 快速部署

### 方式一：GitHub 一键在线安装 / 无损升级（推荐 · LXC / VM / 物理机）

自动识别 `amd64 / arm64`，从 GitHub Releases 拉取最新版 `mam-panel` 并强制做 **`SHA256SUMS.txt` 校验**，按需自动安装 `MosDNS v5` / `Mihomo` / `sing-box`、离线规则集与全部服务（systemd 系统写 systemd 单元，OpenWrt 写 procd init.d 五服务并开机自启；重复执行为无损升级，绝不覆盖已有订阅与配置）：

```bash
curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo bash
```

常用自定义参数：

```bash
# 自定义端口（默认 80）
curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo MAM_PORT=8080 bash

# 使用 GitHub 加速前缀或代理
curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo GH_PROXY=https://gh-proxy.com/ bash

# 自动探测环境并采用 Docker Compose 一键部署（无需手动 git clone）
curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo bash -s -- --docker

# 仅卸载服务（保留配置目录）
curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo bash -s -- --uninstall
```

部署完成后访问 **`http://<网关IP>/`**，首次初始化请通过 `sudo cat /etc/mam/.bootstrap-token` 获取 `0600` 引导码设置面板管理员密码。

**OpenWrt 原生安装（procd，不用 Docker）**：以 root SSH 登录后执行（无需预装 bash/curl，脚本经 opkg/apk 自动补齐；无 sudo）：

```sh
wget -qO- https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sh
```

- 服务以 procd 托管：`mosdns / mihomo / sing-box / mam-ecmp / mam-panel` 五个 `/etc/init.d/` 脚本，开机自启、崩溃自动拉起（respawn）；面板经内置 `systemctl` 兼容层驱动核心，日志在 `/var/log/mam/`。
- 面板 80 被 LuCI 占用时自动让 8080（再被占继续 8081…），LuCI 不受影响。
- 安装时询问是否将 dnsmasq 迁至 5353 释放 53 给 MosDNS（默认否，选是才迁；非交互加 `MAM_MOVE_DNSMASQ=1`）。迁移在服务注册后执行并验收 MosDNS 接管 53，不应答自动回滚 dnsmasq，不留 DNS 空窗。选否时 MosDNS 改听 5353。
- LAN 转发捕获与 fw4 utun 放行由守护进程自动补齐（同 Docker 形态），客户端网关/DNS 指本机 LAN IP 即可。
- **全环境检测缺啥补啥**：安装先检测工具（bash/curl/openssl/ip/iptables/ethtool/wg/qrencode 等）与内核模块（kmod-tun、TPROXY 两后端），经 apt/dnf/yum/opkg/apk 自动补齐并复检；必需项补不上中止并指方向（不改动现有服务/DNS），可选功能补不上只警告降级。TPROXY 双后端：新内核走 nftables（kmod-nft-tproxy+kmod-nft-socket），老厂商内核（如 OpenWrt 21.02/4.9 无 nf_tables）自动走 iptables xt_TPROXY+xt_socket（kmod-ipt-tproxy+iptables-mod-tproxy），面板按探针自动选用。GeoSite.dat/geoip.metadb 随发布包内置并钉版校验，首启不联网下载。
- 卸载：`wget -qO- https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sh -s -- --uninstall`（保留配置）

### 方式二：Docker Compose 容器化部署

预构建多架构镜像（`linux/amd64` + `linux/arm64`）发布在 GitHub Container Registry：

```bash
docker pull ghcr.io/duoluo1234/mam-gateway:v1.9.6
# 或: docker pull ghcr.io/duoluo1234/mam-gateway:latest
```

使用预构建镜像启动：

```bash
git clone https://github.com/duoluo1234/mam-gateway.git
cd mam-gateway/docker
docker compose -f docker-compose.ghcr.yml up -d
```

指定版本：`MAM_IMAGE=ghcr.io/duoluo1234/mam-gateway:v1.9.6 docker compose -f docker-compose.ghcr.yml up -d`。

无法访问 Registry 时，可下载 Release 中的 `mam-gateway-v1.9.6-docker-amd64.tar.gz` 或 `mam-gateway-v1.9.6-docker-arm64.tar.gz` 后执行：

```bash
docker load < mam-gateway-v1.9.6-docker-amd64.tar.gz   # arm64 使用 -arm64 归档
```

导入后的本地镜像标签为 `mam-gateway:v1.9.6-amd64` / `mam-gateway:v1.9.6-arm64`，可用导入的本地镜像启动：

```bash
MAM_IMAGE=mam-gateway:v1.9.6-amd64 docker compose -f docker-compose.ghcr.yml up -d
# arm64 使用 MAM_IMAGE=mam-gateway:v1.9.6-arm64
```

`install.sh --docker` 的本地构建模式仍保留，可用 `docker compose up -d` 使用本地构建的 `mam-gateway:latest`。

容器采用 `network_mode: host` + `pid: host` 并需要 `NET_ADMIN`/`NET_RAW`/`SYS_ADMIN`/`SYS_PTRACE` 权限与 `/dev/net/tun` 设备映射（`pid: host`+`SYS_ADMIN`/`SYS_PTRACE` 用于 OpenWrt 宿主 dnsmasq 占 53 时自动迁移，见下）；配置、流量统计（`/var/lib/mam`）与快照备份（`/var/lib/ldm/snapshots`）均持久化挂载在 `./data/` 下。


**自适应旁路由（三种形态自动识别，无需手动配路由/防火墙）**：容器启动自动识别宿主形态并补齐 LAN 转发捕获（`ip rule from LAN 网段 lookup 2022`）与 OpenWrt fw4 对 utun 的放行（fw4 reload 后自动补回）：

1. **主路由 OpenWrt 同机 docker**：客户端网关/DNS 指本机 LAN IP 即可。53 端口自动让出：容器启动检测到宿主 dnsmasq 占 53 时自动迁移其到 5353（与 `install.sh` 同口径，DHCP 保留、DHCP option 6 下发本机 MosDNS、宿主 resolv.conf 追加 223.5.5.5 兜底），无需手动 uci；前提是 compose 的 `pid: host` + `SYS_ADMIN`/`SYS_PTRACE`（官方 compose 已含），设 `MAM_AUTO_DNSMASQ_MIGRATE=0` 可关自动迁移。迁移失败容器日志会明确指出方向。
2. **独立旁路由机 OpenWrt+docker**：WAN 口上联主路由，LAN 口接客户端（或在主路由 DHCP 里把网关/DNS 指到旁路由 LAN IP）；旁路由机关闭自己的 DHCP 避免双发，其余同上自动处理。
3. **普通旁路由（单网口 Linux/LXC/虚拟机）**：客户端网关/DNS 指本机 IP，自动捕获该网段转发流量。

**端口自适应**：面板端口未显式指定时自动选口——80 空闲用 80，被 OpenWrt uhttpd/LuCI 占用自动让 8080（8080 也被占继续 8081…），与 `install.sh` 同口径，LuCI 不受影响；显式设 `MAM_PORT` 则固定该口、冲突时容器日志报错指方向。53 由 dnsmasq 自动迁移让出（见上）。内部口（MosDNS API 9099 / Mihomo API 9090 / Mixed 7890 / Fake-IP DNS 7874）被面板与核心多处引用不自动改口，启动前检测到被宿主占用会日志明确报错指方向。反向代理监听（默认 8080/8443）启用时校验与面板/核心口冲突并报错指方向。

首次启动后获取 `0600` 引导码并访问 `http://<网关IP>/`（80 被占时为 `http://<网关IP>:8080/`，以容器日志「生效端口」为准）初始化管理员密码：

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
ARCH=amd64 VER=v1.9.6 bash package.sh
```

---

## 主路由对接指南

假设主路由 IP 为 `192.168.0.1`，`m@m` 旁路由网关 IP 为 `192.168.0.250`：

### OpenWrt 对接
1. **模式 A（全屋透明旁路由 · 零路由配置）**：
   - 「网络 → 接口 → LAN → DHCP 服务器 → 高级设置」添加 DHCP 选项：`3,192.168.0.250`（网关）与 `6,192.168.0.250`（DNS）。
2. **模式 B（Fake-IP DNS 牵引 · 主路由直出本地流量）**：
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

`m@m` 控制面按功能高内聚划分为 **6 大主导航板块**，左侧边栏底部内置 **三核（`Mihomo` / `sing-box` / `reF1nd`）+ 分流解析模式（`Real-IP` / `Fake-IP`）一体化快捷控制卡**，顶栏实时展示 MosDNS / 代理核心状态、当前版本与 GitHub 新版提示角标，并内置全局命令搜索 (`⌘K` / `/`) 与一键 **抗 AI 实心强脱敏** 按钮：

### 1. 概览（Overview）
- **实时核心仪表盘**：一屏呈现上下行实时速率、TCP/UDP/ICMP 连接数、在线设备数、每秒 PPS / SYN 握手数、MosDNS 响应耗时与真实缓存命中率、主机 CPU/内存分进程占比与累计代理流量。
- **入站协议与出口节点速览**：快速查看透明代理 + Mixed + WireGuard + VLESS/Trojan 回家通道状态与各地区策略组实时延迟。
- **近 10 分钟流量 & DNS QPS 趋势 + 流量路径全景**：实时折线图与直连/转发占比动态飞线可视化。

### 2. 监控（Monitor）
- **实时连接**：按来源设备、目标域名/IP、命中规则、转发链路与流量实时检索并一键断开异常连接。
- **内网客户端**：基于连接 ID 增量精确统计每台内网设备的**纯转发流量**（剥离直连流量）与基于 `AF_PACKET/cBPF` 零损耗统计的 **DNS 查询次数**；支持一键修改设备备注、单机指定策略（直连 / 全局 / 指定地区 / 断网）与流量统计归零。
- **设备分组管控**：按 MAC 地址将设备归入「默认智能分流 / 纯直连免代理 / 全局代理 / 儿童定时管控」等分组，后台每 30 秒自动跟随 DHCP 租约与 ARP/IPv6 邻居追踪换 IP；支持星期过滤与跨午夜定时窗口（如 `22:30-07:00`），进入 `REJECT` 断网状态时自动联动 RouterOS / OpenWrt (`fw4`) / 爱快 (`acl_mac`) 实现含本地直连在内的双栈真全网断网，到点自动零残留恢复。
- **90 天 / 全年流量趋势**：按 24 小时 / 7 天 / 30 天 / 90 天 / 365 天查看分层流量与 DNS 趋势，带磁盘水位自动清理机制。
- **全中文白话日志**：实时将 MosDNS、Mihomo、sing-box 与面板日志翻译为中文白话并附带原因排查提示，支持一键切换原版终端日志。

### 3. 出口（Outbound）
- **节点组**：可视化切换默认代理与各地区策略组、批量测速优选、自定义新增/删除策略组，以及策略引擎自动评估。
- **分流规则**：统一管理托管开源规则集（`MetaCubeX/meta-rules-dat` 每日自动更新）、自定义直连/代理规则（**默认自动与 MosDNS 名单双边同步对齐，彻底消除规则冲突**）、实时域名规则演练 (`Dry-Run`)、L1→L5 拓扑自动归位与规则健康审计。
- **节点与订阅**：支持远程订阅 URL 导入与定时更新，同时支持**单节点 / 多行批量手工导入**（兼容 `vless://`、`trojan://`、`ss://`、`vmess://`、`hysteria2://`、`tuic://`、`socks5://` 与 Clash YAML，导入前自动校验）。
- **分流雷达 2.0**：集成 Network X-Ray 综合评级（`A+ ~ F`）、EgressLens 出口照妖镜与 IPv4/IPv6 双栈防泄漏核验、免 Key 多源 IP 纯净度评分、29 项 AI/流媒体检测矩阵，以及**单节点零打扰沙盒验货台**（支持验货满意后一键入库或一键指定分流）。
- **ECMP 快路**：独立守护进程（`mam-ecmp.service`）承载多路径错峰竞速，面板升级或重启时全程不断流。

### 4. 入站（Inbounds）
- **代理入站 & 活动监控**：一键创建管理 `VLESS+REALITY` / `Trojan` / `Shadowsocks` / `SOCKS5` / `HTTP` 入站通道，支持二维码扫码与客户端分流模板导出；入站活动按通道汇总展示并自动识别来源公网 IP 归属运营商。
- **WireGuard 回家**：独立于代理内核的内核态 `wg0` 回家服务（自动启用 `PresharedKey` 加密、NAT 转发与实时速率监控），支持多 Peer 管理、配置下载与二维码扫码。
- **外网入口与反代（六合一套件）**：
  - **双栈 DDNS**：支持 Cloudflare / DNSPod / 自定义 Webhook 物理口直探公网 IPv4/IPv6 自动同步；
  - **TLS 证书中心**：支持 Let's Encrypt DNS-01 自动签发与续期（EC-384）、自有 PEM 导入与一键生成 10 年自签 ECC 证书；
  - **多域名 SNI 反向代理**：支持路径边界校验、WebSocket 透传、强制 HTTPS 与 CIDR 白名单；
  - **端口映射管理**：支持跟随内网设备 MAC 换 IP 自动追踪转发，内置**主路由现役端口映射只读总表**（默认折叠，自动防端口冲突）及**一键同步外网入口端口到主路由**；
  - **⚡ STUN 内网穿透（原生平替 Lucky）**：纯 Go RFC 5389/3489 引擎，支持一键精准 NAT1~NAT4 体检、TCP 长连接保活与 UDP 打洞、支持自定义自建 STUN 服务器（严格不回退防串出口）、可选自动同步 Cloudflare A 记录、**固定域名 Cloudflare 302 自动跳转（免记端口、零服务器、大流量直连）**、端口变动联动通知（Webhook / qBittorrent / Transmission / Deluge / μTorrent / aria2 自动改监听端口）、**主路由一键/自动放行与删停自动回收（RouterOS / OpenWrt / 爱快）**、点击行回显全字段编辑与折叠式运行日志；在入站「导出回家配置」时自动关联目标端口匹配的 STUN 规则；
  - **☁️ Cloudflare Tunnel (`cloudflared`)**：零公网 IP / 零端口映射内网穿透，面板一键下载安装官方 `cloudflared` 并托管 `mam-cloudflared.service`（Token `0600` 隔离不入进程命令行、Fake-IP 旁路由自动规避、支持脱敏日志查看），配置 CF API Token 后可在面板内直接添加、行内编辑目标服务地址、单条一键停用/启用（保留本地配置秒恢复）或删除公网域名。

### 5. DNS
- **上游与状态 / 健康看板**：分别管理本地直连与远端加密上游（UDP / TCP / DoT / DoH），实时显示延迟，支持为每条远端上游独立指定直连、默认转发或任意地区组/单节点专属 SOCKS5 通道。
- **DNS 规则与名单**：7 套内置开源规则集独立开关、支持自定义更换规则库源与**定时自动更新开关（默认每周）**；统一管理强制直连、强制代理（自动联动代理规则）、强制真实 IP、广告/自定义屏蔽、PCDN 屏蔽、**自学习本地直连域名库**与本地 Hosts。
- **缓存与开关**：支持在侧栏或本页一键切换 `Fake-IP` / `Real-IP 零泄漏` / `Real-IP 智能分流 + 自学习` 三大模式，精细控制核心缓存、远端缓存（`remote_cache`）、乐观缓存（Lazy Cache）、缓存落盘持久化、IPv6 (AAAA) 三档策略与 HTTPS/SVCB (Type64/65) 防泄漏。
- **Hosts 与 CF 优选**：内置 Cloudflare 官方双栈网段直出测速排序（Top 3 热备秒切）、多维边缘站点智能识别与双核原生 `hosts` 同步，以及任意域名多候选 IP 测速排序（支持搜索筛选、单行重测与独立直连出站开关）。
- **DNS 日志与拨测**：实时域名解析拨测、自定义时长（10~3600s）临时抓包排障与 MosDNS 配置预览。

### 6. 设置（Settings）
- **代理与内核**：`Mihomo (Meta) ↔ sing-box 官方版 ↔ sing-box reF1nd` 三核本地独立缓存一键秒切（自动归位 L1→L5 规则并脱机校验）、MosDNS / Mihomo / sing-box 官方 Release 一键在线升级与自动回滚、统一 QUIC 快速降级开关。
- **主路由自动对接**：内置 4 步首次接入引导向导；统一对接 **RouterOS v7 / OpenWrt 24.10 / 25.12 / 爱快 iKuai 3.x & 4.0 / OPNsense / VyOS**，支持连通测试、DHCP 租约同步、极简 FastTrack 无损路由下发与一键脚本生成。
- **网络优化**：自动识别 LXC / KVM / 物理机 / Docker，一键落地 BBRv1 + fq、网卡 GRO、旁路由 NAT 与 5 分钟自动巡检自愈；内置 RFC 9636 Slim TZif 时区设置。
- **配置快照与备份**：默认脱敏导出，或勾选「包含私密配置」设密码导出加密全量包 `.tar.gz.enc`；导入自动识别加密包并提示输密码。定时自动备份默认每天 1 次、保留最近 7 份（本机全量、`0600`），支持历史回滚。详见[备份与恢复](#备份与恢复脱敏--加密全量)。
- **面板与外观**：多套深浅/毛玻璃主题切换、侧栏/顶栏布局切换、自定义品牌名称与管理密码鉴权保护（PBKDF2-HMAC-SHA256 600,000 轮、旧哈希登录时自动迁移、至少 8 位密码 + 可识别可信反代的暴力破解限流 + CSP/HSTS + 写操作审计日志）。
- **面板更新**：每 6 小时自动检测 GitHub 新版并在顶栏提示，支持一键在线热升级（Ed25519 签名校验 + ELF 预检 + 12 秒看门狗自动回滚，全程不断网）或本地上传包更新。
- **MCP 接入 & 接入指南**：内置标准 MCP Server（Bearer Token 鉴权 + 读写权限控制 + Token 默认 30 天自动轮换，暴露网关诊断与受控运维工具供 AI 助手调用）及各主路由快速接入文档。

---

## 备份与恢复（脱敏 / 加密全量）

入口在「设置 → 配置快照与备份」。导出有两种，区别只在要不要把私密配置一起带走：

### 方式一：脱敏导出（默认，不勾选）

1. 直接点导出，下载 `.tar.gz` 备份包。
2. 包里**不含** CF token、域名/外部访问、订阅链接、入站与 WireGuard 凭据、证书私钥、面板认证等含密文件，订阅链接也会脱敏。
3. 适合分享、排查问题或留一份不怕泄露的配置副本。恢复后需要自己重新填入凭据和订阅。

### 方式二：加密全量导出（勾选「包含私密配置」）

1. 勾选醒目的「🔐 包含私密配置」选项。
2. 设置**至少 8 位**备份密码，再输入一遍确认。没设密码或太短会被拒绝导出。
3. 下载的是加密包 `.tar.gz.enc`，里面是全部自有配置：CF token、域名、订阅、入站/WireGuard 凭据、证书私钥、面板认证等。加密方式为 PBKDF2-SHA256（60 万次迭代）+ AES-256-GCM，包被改动会被检出。
4. 适合换机迁移、重装后一键还原。**密码忘了加密包将无法打开**，没有找回办法，请把密码单独保管，不要和备份包放在一起。

### 导入恢复

1. 在导入处选择备份包上传。普通 `.tar.gz` 直接恢复；加密包 `.tar.gz.enc` 会自动识别并弹出密码框，输入导出时设置的密码解密。
2. 密码错误或包被篡改会明确报错，**不会写入任何文件**，改对密码重新导入即可。
3. 解密后仍会走导入内容校验：面板认证、证书私钥、自有 Mihomo/WireGuard 配置只允许从加密包恢复，明文包导入这些文件会被拒绝；脚本永不恢复。导入前会自动留一份本机快照，恢复坏了可以回滚。
4. 一次性引导码永不进任何备份包。

### 自动备份

- 定时自动备份默认开启：每天 1 次、保留最近 7 份（可在面板调整），只存在网关本机，目录权限 `0700`、文件权限 `0600`，只有 root 能读，不会上传到任何地方。
- 自动备份是**本机全量**（含私密配置），用途是配置改坏时一键回滚；从面板下载快照时仍会脱敏过滤含密文件。
- 注意：自动备份在本机，整机损坏就没了。重要配置请再手动导出一份加密包放到别处。

---

## STUN 穿透联动通知（BT 下载器自动改端口）

STUN 穿透拿到的公网端口会变。BT 下载器的监听端口如果不跟着改，外面就连不进来、没有入站连接。联动通知就是让网关在穿透端口变化时，自动登录下载器把监听端口改成新端口，不用再额外部署脚本。

### 怎么设置

1. 到「入站 → 外网入口 → STUN 内网穿透」，添加或编辑一条穿透规则。
2. 在表单下方「🔔 联动通知」里分段选择联动方式：**不启用 / Webhook / qBittorrent / Transmission / Deluge / μTorrent / aria2**。
3. 选下载器时填写：
   - **WebUI 地址**（必填）：下载器 WebUI 的内网地址，例如 `http://192.168.1.20:8080`（qBittorrent 常用 8080，Transmission 常用 9091，Deluge 常用 8112，μTorrent 常用 8080）。aria2 时这一栏是 RPC 地址，例如 `http://192.168.1.20:6800/jsonrpc`。
   - **用户名 / 密码**：下载器 WebUI 开了认证就填；免认证可留空。aria2 时密码栏填 RPC secret。
4. 点「测试连接」确认能登录成功，再保存规则。
5. 保存后穿透端口每次变化，网关会自动改下载器的监听端口（qBittorrent 同时关闭随机端口），失败自动重试 3 次，结果和日志在规则列表里能看到。

### 说明

- **BitComet / eMule** 没有可靠的远程改端口 API，界面里不列这两个选项；这类软件请用 Webhook 方式，自己接脚本处理，或手动改端口。
- **Webhook** 保持原有用法：端口变化时向你填的地址发通知，内容可自定义模板。
- 下载器账号密码只保存在网关本机（权限 `0600`），界面不回显、日志不记录；备份时**只进加密全量包，不进脱敏包**。
- WebUI 地址可以填内网 NAS/本机地址；指向面板自身和云元数据地址会被拦截，防止误填。

---

## v1.8.10 安全修复要点

v1.8.10 是安全复审残留集中修复版，建议所有用户升级，Docker 用户请拉取新镜像。要点如下（完整记录见 Release 说明）：

- **mixed 入站保存失败**：生成的 Mihomo 配置含重复键、保存必被拒绝回滚，已修复；存量空凭据入站自动收紧为仅回环监听。
- **备份默认脱敏 + 可选加密全量**：默认导出排除全部含密文件、订阅链接脱敏；勾选「包含私密配置」设密码后加密打包，见[备份与恢复](#备份与恢复脱敏--加密全量)。
- **导入内容校验**：拒绝无认证的非回环入站、任意 sing-box/mihomo 配置植入；合法的 WireGuard/证书/MosDNS 文件正常恢复不丢件。
- **核心钉版校验**：MosDNS、Mihomo、sing-box 与 geoip 数据钉定版本并校验 SHA256，不再安装 latest 未校验版本；install.sh 只从已验签的发布包取文件。
- **防降级**：install 与面板升级校验签名与版本一致性，拒绝降级回放旧版。
- **Docker 镜像竞态**：镜像在 Release 资产签名发布后构建，推送前校验资产版本与 tag 一致，docker 归档纳入签名范围。
- **引导码一次性**：环境变量引导码使用后立即失效，不可复用。
- 其他：组名回退不再生成悬空引用、配置转义、损坏状态不复活默认配置、快照权限与防符号链接、原子写、登录限速返回 Retry-After、版本号不再显示 `+dirty`。


---

## 常见问题 FAQ

- **Q：DNS 规则集与代理分流规则会冲突吗？**
  - 不会。两者处于解耦的上下游层级：DNS 规则（解析层牵引）仅决定下发本地真实 IP（直出不进代理）还是 Fake-IP/远端 IP（牵引进入代理 TUN）；代理分流规则（数据面选路）决定进入代理后的连接路由至哪个地区节点。若需覆盖某条直连规则，将目标域名加入最高优先级的「强制代理」名单即可。
- **Q：Real-IP 模式下为何 `ping` 部分远端站点超时，但网页访问正常？**
  - 代理协议（VLESS / Trojan / SS）仅封装传输层 TCP/UDP，不转发网络层原生 ICMP；Fake-IP 下由虚拟网卡本地代答 ICMP，Real-IP 下返回真实公网 IP 不会伪造假回包。验证连通性请使用 `curl -I https://example.com` 或浏览器。
- **Q：日志出现公共 DoH `HTTP 429` 限流如何处理？**
  - 公共 DoH 免费节点对单 IP 瞬时 QPS 存在限流阈值。在主路由为 `m@m` 配置 53 端口劫持豁免后，于「DNS → 上游与状态」同时启用 **阿里 UDP 223** 与 **腾讯 UDP 119** 即可彻底消除 429 并提升解析吞吐。
- **Q：正常重启后会丢失热缓存或自学习库吗？**
  - 不会。开启「缓存持久化」（默认开启）后，MosDNS 每 10 分钟及优雅停机前自动落盘，重启即刻恢复热缓存；全部规则集与自学习库 (`learned_cn.txt`) 均持久化于磁盘。

---

## 开源协议

本项目基于 [MIT License](LICENSE) 开源。
