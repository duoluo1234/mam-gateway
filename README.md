# m@m Gateway

**100% 开源全平台双核透明代理网关与智能 DNS 牵引控制面** — `MosDNS v5 + Mihomo / sing-box`

`m@m` 将开源高性能 **MosDNS v5**（解析层分流牵引引擎）与 **Mihomo (Meta)** / **sing-box**（数据面硬互斥透明代理内核）深度解耦整合，提供全中文 Liquid Glass 统一控制面（6 大模块化导航：`概览 / 监控 / 出口 / 入站 / DNS / 设置`），原生支持 **PVE LXC、KVM 虚拟机、物理机（systemd / OpenRC / OpenWrt procd）与 Docker（`amd64` + `arm64`）**，已实测完整对接 **RouterOS v7、OpenWrt 24.10 与爱快 iKuai 3.x/4.0**。

---

## 界面实景预览（已开启内置抗 AI 实心强脱敏）

| 网关实时概览 & 流量趋势 | 分流雷达 2.0 & 出口照妖镜 |
| :---: | :---: |
| ![概览](docs/screenshots/01-overview.png) | ![分流雷达](docs/screenshots/02-radar.png) |

| 智能 DNS 上游管理 & 延迟监控 | 外网入口四合一（DDNS / ACME / 反代 / 端口映射） |
| :---: | :---: |
| ![DNS管理](docs/screenshots/03-dns.png) | ![外网入口](docs/screenshots/04-inbounds.png) |

<details>
<summary>点击展开：多主路由自动对接器（RouterOS v7 / OpenWrt 24.10 / 爱快 iKuai 4.0）</summary>

![主路由自动对接](docs/screenshots/05-router-adapter.png)

</details>

---

## 目录

- [界面实景预览（已开启内置抗 AI 实心强脱敏）](#界面实景预览已开启内置抗-ai-实心强脱敏)
- [核心技术特性](#核心技术特性)
- [环境要求](#环境要求)
- [快速部署](#快速部署)
  - [方式一：全平台离线一体化发行包（推荐 · LXC / VM / 物理机）](#方式一全平台离线一体化发行包推荐--lxc--vm--物理机)
  - [方式二：Docker Compose 容器化部署](#方式二docker-compose-容器化部署)
  - [方式三：从源码静态编译](#方式三从源码静态编译)
- [主路由对接指南](#主路由对接指南)
  - [OpenWrt 对接](#openwrt-对接)
  - [爱快 (iKuai) 对接](#爱快-ikuai-对接)
  - [RouterOS v7 对接](#routeros-v7-对接)
- [控制面功能说明](#控制面功能说明)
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
- **多协议回家入站**：内核态 `WireGuard`（独立于代理内核，附带 2.5s 实时下行/上行速率监控）+ `VLESS-Vision + REALITY` / `Trojan` / `Shadowsocks`，支持扫码与客户端分流模板导出。
- **ECMP 多路径轻错峰竞速（Staggered Racing）**：自动识别本机真实出口 IPv4，多路轻错峰建连避开运营商高延迟慢路。
- **全平台硬件/网络自愈引擎**：自动画像 LXC / KVM / Docker / 物理机，一键落地 BBRv1 + fq、网卡 GRO 调优、单臂旁路由 v4/v6 `MASQUERADE`、`rp_filter=0`、`accept_ra=2`、systemd `Nice` / `GOMEMLIMIT` 防 OOM 配额与 5 分钟周期自愈守护。
- **RFC 9636 Slim TZif 时区引擎**：零外部依赖解析 Slim TZif v1–v4 与 POSIX TZ Footer，精准推算夏令时区冬夏偏移。

### 4. 分流雷达 2.0 与单节点零打扰沙盒验货台
- **Network X-Ray 综合体检总评**：综合出口纯净度、流媒体/AI 真解锁率、IPv4/IPv6 双栈连通性与活跃出口均值延迟，输出 `A+ ~ F` 评级与跨维度异常告警。
- **EgressLens 出口照妖镜 & IPv6 双栈核验**：并发探测国内物理口单栈（`SO_BINDTODEVICE` 绕过 TUN）与 12 路海外业务 `/cdn-cgi/trace`，按真实出口 IP 自动聚合卡片并实时检测 IPv6 绕过泄漏。
- **免 Key 多源出口 IP 纯净度评分**：并发查询 RDAP 官方注册国（原生 IP vs 广播 IP）、`ipwho.is` ASN、Shodan InternetDB 开放端口与风险标签及公共 DNSBL 黑名单，输出 `0–100` 评分与扣分明细，支持任意 IP 手动体检。
- **单节点全项沙盒验货台（零打扰现网）**：拉起独立瞬时沙盒进程直出物理网卡，不修改现网配置、不中断在线连接；支持选择网关已有节点或粘贴新节点链接（`vless://`、`trojan://`、`ss://`、`vmess://`、`hysteria2://`、`tuic://`、`socks5://`、Clash YAML）先验货（29 项 AI/流媒体真解锁 + IP 纯净度）并一键将已解锁服务分流至该节点。

### 5. 多主路由自动对接、规则双边联动、在线热升级与外网入口套件（v1.1 ~ v1.3 演进）
- **DNS ↔ 代理规则双边自动联动**：在「出口 → 分流规则」或「DNS → DNS 规则与名单」任一侧增删自定义直连/代理域名，后台自动同步写齐另一侧并热重载，彻底消除双引擎规则打架。
- **单节点手工导入 & 定时规则库更新**：支持全协议分享链接（`vless://`、`trojan://`、`ss://`、`vmess://`、`hysteria2://`、`tuic://` 等）或 Clash YAML 单条/批量直导入库（导入前自动 `mihomo -t` 校验）；MosDNS GeoIP/GeoSite 规则库支持自定义库源与每周定时自动更新开关。
- **GitHub 自动检查更新 + 一键不断网热升级**：侧栏与顶栏实时展示当前版本；后台每 6 小时自动检查 GitHub Release 新版并在顶栏提示，支持面板一键热升级（ELF 预检 + 12 秒看门狗探活失败自动回退，升级期间不重启 MosDNS / 代理内核 / ECMP）。
- **多主路由自动对接器（Router Adapters）**：实测完整适配 **RouterOS v7 (REST API)**、**OpenWrt 24.10 / ImmortalWrt (ubus RPC / UCI)**、**爱快 iKuai 3.x & 4.0 (HTTP/HTTPS API)**、**OPNsense** 与 **VyOS**；支持一键同步 DHCP 租约、通用拉取主路由现役端口映射防冲突、极简 FastTrack 无损加速牵引与回家/反代端口一键同步。
- **按 MAC 设备分组管控与全网定时断网联动**：预置 4 组策略，后台每 30 秒跟随 ARP/租约自动追踪换 IP；进入 `REJECT` 断网状态时自动联动 RouterOS / OpenWrt (`fw4`) / 爱快 (`acl_mac`) 实现含国内直连在内的真全网断网，到点自动恢复。
- **抗 AI 零像素泄露实心强脱敏**：一键将全站域名、IP、密钥、UUID、订阅链接与二维码替换为不可逆实心斜纹封条，截图分享零隐私风险。
- **Cloudflare 边缘优选 & 外网入口四合一**：内置 CF 官方双栈网段测速排序写入 `hosts.txt`；内置双栈 DDNS、Let's Encrypt EC-384 自动签发续期、多域名 SNI 反代（支持 WebSocket 与 CIDR 白名单）及跟随 MAC 端口映射；90 天/全年分层流量与 `AF_PACKET/cBPF` 零损耗客户端 DNS 查询统计。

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

### 方式一：全平台离线一体化发行包（推荐 · LXC / VM / 物理机）

从 [Releases](https://github.com/duoluo1234/mam-gateway/releases) 下载对应架构的离线包（已集成 `mosdns`、`mihomo`、`sing-box`、`mam-panel`、7 套离线规则集及 `geoip.metadb`，国内环境开箱 2 秒秒起）：

```bash
# 以 linux-amd64 为例（ARM64 将 amd64 替换为 arm64）
curl -fsSLO https://github.com/duoluo1234/mam-gateway/releases/download/v1.3.2/mam-gateway-v1.3.2-linux-amd64.tar.gz
tar -xzf mam-gateway-v1.3.2-linux-amd64.tar.gz
cd mam-gateway-v1.3.2-linux-amd64

# 一键安装或无损升级（保留已有订阅、规则与持久化配置）
sudo bash install.sh
```

部署完成后访问 **`http://<网关IP>/`** 进入控制面（自定义端口：`MAM_PORT=8080 sudo -E bash install.sh`）。

### 方式二：Docker Compose 容器化部署

```bash
git clone https://github.com/duoluo1234/mam-gateway.git
cd mam-gateway/docker
docker compose up -d
```

容器采用 `network_mode: host` 并需要 `NET_ADMIN` 权限与 `/dev/net/tun` 设备映射；持久化数据挂载在 `./data/`。

### 方式三：从源码静态编译

需 Go 1.22+：

```bash
git clone https://github.com/duoluo1234/mam-gateway.git
cd mam-gateway
go test -race ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o mam-panel .
```

构建完整离线发行包（需先将官方 `mosdns`、`mihomo`、`sing-box` 置于 `cores/linux-amd64/` 或 `cores/linux-arm64/`）：

```bash
ARCH=amd64 VER=v1.0.0 bash package.sh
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

## 控制面功能说明

- **出口与订阅**：在「出口 → 节点与订阅」导入订阅或节点，在「出口 → 策略组」执行测速优选。
- **鉴权与安全**：点击右下角锁图标或在「设置 → 面板与外观」启用管理密码（120,000 轮 HMAC-SHA256 拉伸 + 暴力破解限流）。
- **网络与硬件调优**：在「设置 → 网络优化」一键应用全部内核与服务资源调优，并开启 5 分钟自愈守护。
- **DNS 牵引与自学习**：在「DNS → 缓存与开关」「DNS → 上游与状态」「规则 → DNS 规则与名单」集中管理解析模式、缓存、上游专属代理出口与自学习域名库。
- **双核切换与升级**：在「设置 → 代理与内核」完成 Mihomo / sing-box 热切换、三核官方在线升级与零重载 QUIC 开关控制。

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
