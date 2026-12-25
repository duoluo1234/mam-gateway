# m@m Gateway

**100% 开源全平台双核透明网关与智能 DNS 控制面板** — `MosDNS v5 + Mihomo / sing-box`

`m@m` 将开源高性能 **MosDNS v5** 智能分流 DNS 引擎与 **Mihomo (Meta)** / **sing-box** 互斥双代理内核深度整合，提供统一、直观的全中文 Liquid Glass Web 控制台，开箱支持 **PVE LXC、KVM 虚拟机、物理机（systemd / OpenRC / OpenWrt procd）与 Docker（`amd64` + `arm64`）**，无缝对接 **OpenWrt、爱快（iKuai）与 RouterOS**。

---

## 目录

- [核心特性](#核心特性)
- [环境要求](#环境要求)
- [快速部署](#快速部署)
  - [方式一：离线一体化安装包（推荐 · LXC / VM / 物理机）](#方式一离线一体化安装包推荐--lxc--vm--物理机)
  - [方式二：Docker Compose 部署](#方式二docker-compose-部署)
  - [方式三：从源码编译](#方式三从源码编译)
- [主路由对接指南](#主路由对接指南)
  - [OpenWrt 对接](#openwrt-对接)
  - [爱快 (iKuai) 对接](#爱快-ikuai-对接)
  - [RouterOS v7 对接](#routeros-v7-对接)
- [面板使用说明](#面板使用说明)
- [常见问题 FAQ](#常见问题-faq)
- [开源协议](#开源协议)

---

## 核心特性

### 1. 100% 开源智能 DNS（MosDNS v5）
- **三种分流解析模式**：
  - **`Fake-IP 极速 0 泄漏`（默认推荐）**：国内直连返回真实 IP，境外返回 `198.18.0.0/15` 虚 IP，0 DNS 泄漏、极速分流。
  - **`Real-IP 零泄漏`**：国内走国内加密 DoH，未知/境外直走代理加密 DoH，纯真实 IP 无 Fake-IP 兼容顾虑。
  - **`Real-IP 智能分流 + 国内域名自学习`**：未知域名先查国外加密 DoH（0 泄漏），若命中国内 IP 段 (`geoip_cn`) 则自动切国内 DoH 获取最优 CDN，并由后台协程自动收录至 `learned_cn.txt`，下次直接走国内直连（0 QPS 损耗，支持在面板随时查看/删改/清空）。
- **7 套内置开源规则集 + 自定义远程规则集**：
  - 国内直连 (`geosite_cn`)、苹果国内 (`apple_cn`)、微软国内 (`microsoft_cn`)、Google 国内 (`google_cn`)、海外代理 (`geosite_non_cn`)、DNS 广告拦截 (`ad_block`)、PCDN 屏蔽 (`pcdn_domains`)。
  - 每套规则集独立开关（关闭时不加载进内存以保高吞吐）、支持一键在线更新与自定义获取链接，还可自由添加任意自定义远程规则集与 6 个最高优先级本地名单（强制直连 / 强制代理 / 强制境外真实 IP / 自定义屏蔽 / PCDN / 自定义 Hosts）。
- **精细化 HTTPS/SVCB 与缓存开关**：
  - 代理与未知域名始终屏蔽 Type64/65 (`SVCB/HTTPS/ECH`) 防止客户端拿到真实 IP 绕过 Fake-IP 或破坏 SNI 嗅探；国内直连照常解析 `HTTPS (Type65)` 保留国内大厂 HTTP/3 加速（全局禁 IPv6 时除外）。
  - 支持核心缓存、乐观缓存（Lazy Cache）、缓存落盘持久化（重启不丢热缓存）、三档 IPv6 策略，以及按上游独立指定直连、默认代理或任意国家策略组/单节点出口。
- **全中文白话日志与自定义抓包**：
  - 内置 Mihomo / sing-box / MosDNS 日志全中文解读与「可能原因」自动诊断，支持一键切换原版日志及自定义秒数实时抓包（默认 60 秒，到期自动关闭恢复满血性能）。

### 2. 双代理内核零断流热切换与三核升级
- 原生支持 **Mihomo (Meta)** 与 **sing-box**（含 reF1nd 增强分支）硬互斥切换，自动校验配置等价转换。
- **MosDNS v5 / Mihomo / sing-box** 三大核心均支持面板直连官方 GitHub Release 一键升级、本地上传与失败自动回滚。
- 支持 **「屏蔽代理域名的 QUIC (UDP/443)」** 无感秒切开关（不重载代理内核、零断流）。

### 3. 高级网络、回家入站与系统自愈
- **回家入站**：内置 `WireGuard`（含实时下行/上行速度监控）与 `VLESS+REALITY` / `Trojan` / `Shadowsocks`，一键扫码与客户端配置导出。
- **ECMP 错峰快慢路**：自动识别本机真实出口 IP，多路轻错峰探测避开高延迟慢路。
- **硬件与网络自愈引擎**：自动探测 LXC / KVM / Docker / 物理机，落地 BBR + fq、网卡 GRO 优化、单臂旁路由 v4/v6 MASQUERADE、Fake-IP UDP/443 `<1ms` 秒退、systemd `Nice` / `GOMEMLIMIT` 防 OOM 配额与 5 分钟周期自动自愈。
- **RFC 9636 Slim TZif 时区引擎**：零外部依赖解析 Slim TZif v1–v4 与 POSIX TZ Footer，精准推算夏令时区冬夏偏移。

---

## 环境要求

- **架构**：Linux `amd64` (x86_64) 或 `arm64` (aarch64)
- **平台**：PVE LXC（需开启 `/dev/net/tun`）、KVM/ESXi 虚拟机、Debian/Ubuntu/RHEL/Alpine/OpenWrt 物理机或 Docker
- **建议配置**：1 核 CPU / 512MB 内存起步（推荐 2~4 核 / 1~2GB 内存，常驻仅约 120~150MB）
- **端口占用**：`:53`（MosDNS UDP/TCP）、`:80`（Web 面板，可通过 `MAM_PORT` 修改）、`:7890`（Mixed 代理端口）

> **PVE LXC 注意事项**：创建容器后请在宿主机 `/etc/pve/lxc/<CTID>.conf` 中追加以下两行以开启 TUN 设备支持：
> ```ini
> lxc.cgroup2.devices.allow: c 10:200 rwm
> lxc.mount.entry: /dev/net/tun dev/net/tun none bind,create=file
> ```

---

## 快速部署

### 方式一：离线一体化安装包（推荐 · LXC / VM / 物理机）

从 [Releases](https://github.com/duoluo1234/mam-gateway/releases) 下载对应架构的离线包（已内置 `mosdns`、`mihomo`、`sing-box`、`mam-panel` 及全套离线规则集）：

```bash
# 以 linux-amd64 为例（arm64 将 amd64 替换为 arm64）
curl -fsSLO https://github.com/duoluo1234/mam-gateway/releases/latest/download/mam-gateway-v1.0.0-linux-amd64.tar.gz
tar -xzf mam-gateway-v1.0.0-linux-amd64.tar.gz
cd mam-gateway-v1.0.0-linux-amd64

# 一键安装或无损升级（不覆盖已有配置）
sudo bash install.sh
```

安装完成后，浏览器打开 **`http://<网关IP>/`** 即可进入控制台（如需自定义端口，运行 `MAM_PORT=8080 sudo -E bash install.sh`）。

### 方式二：Docker Compose 部署

```bash
git clone https://github.com/duoluo1234/mam-gateway.git
cd mam-gateway/docker
docker compose up -d
```

容器使用 `network_mode: host` 并需要 `NET_ADMIN` 权限与 `/dev/net/tun` 映射；所有配置持久化在宿主机 `./data/` 目录。

### 方式三：从源码编译

需要 Go 1.22+：

```bash
git clone https://github.com/duoluo1234/mam-gateway.git
cd mam-gateway
go test -race ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o mam-panel .
```

如需构建完整离线发行包，将官方 `mosdns`、`mihomo`、`sing-box` 放入 `cores/linux-amd64/`（或 `cores/linux-arm64/`）后运行：

```bash
ARCH=amd64 VER=v1.0.0 bash package.sh
```

---

## 主路由对接指南

假设你的主路由 IP 为 `192.168.0.1`，`m@m` 旁路由 IP 为 `192.168.0.250`：

### OpenWrt 对接
1. **方式 A（全屋旁路由模式 · 最简单）**：
   - 在「网络 → 接口 → LAN → DHCP 服务器 → 高级设置」的 DHCP 选项中添加：
     - `3,192.168.0.250`（下发网关为 `m@m`）
     - `6,192.168.0.250`（下发 DNS 为 `m@m`）
   - 在「网络 → 防火墙」中关闭「SYN-flood 防御」对 LAN 的误拦（一般默认无需改动）。
2. **方式 B（仅分流 Fake-IP 模式）**：
   - 保持主路由网关不变，仅将 DHCP DNS (`6,192.168.0.250`) 指向 `m@m`，并在「网络 → 路由」添加静态路由：`198.18.0.0/15` 下一跳 `192.168.0.250`。

### 爱快 (iKuai) 对接
1. 在「网络设置 → DHCP 设置 → DHCP 服务端」中，将默认网关或首选 DNS 设为 `192.168.0.250`。
2. 如仅走 Fake-IP 分流：保持默认网关为主路由，将首选 DNS 设为 `192.168.0.250`，并在「高级应用 → 静态路由」添加目的地址 `198.18.0.0/15`、网关 `192.168.0.250`。
3. `m@m` 已内置单臂旁路由 `MASQUERADE` 与 `rp_filter=0`，无需在爱快上额外关闭非对称检查。

### RouterOS v7 对接
1. **DHCP 下发 DNS**：`/ip dhcp-server network set [find] dns-server=192.168.0.250`
2. **Fake-IP 静态路由**：
   ```routeros
   /ip route add dst-address=198.18.0.0/15 gateway=192.168.0.250 comment="m@m Fake-IP 网段转发"
   ```
3. **防止 53 端口劫持环路（如主路由开启了 DNS 劫持）**：
   - 将 `192.168.0.250` 加入你的 DNS 劫持豁免列表（`m@m` 默认已启用加密 DoH 国内上游，即使暂未加豁免也 100% 防环路；加豁免后可在面板一键勾选 223/119 明文 UDP 降低延迟）。

---

## 面板使用说明

1. **首次配置订阅与节点**：进入 **「出口 → 节点与订阅」** 添加机场订阅或自建节点，保存后在 **「出口 → 策略组」** 测速优选。
2. **设置面板登录密码**：点击右下角「未设密码（点击加锁）」或在 **「设置 → 面板与外观」** 设置管理密码（采用 120,000 轮 HMAC-SHA256 拉伸 + 防爆破限流）。
3. **一键网络与硬件调优**：进入 **「设置 → 网络优化」** 点击「一键应用全部优化」，自动开启 BBR、网卡优化、单臂 NAT、QUIC 秒退与 5 分钟自愈守护。
4. **DNS 模式与规则微调**：
   - 在 **「DNS → 缓存与开关」** 自由切换 `Fake-IP` / `Real-IP 零泄漏` / `Real-IP 智能分流` 及缓存、IPv6、自学习开关。
   - 在 **「DNS → 上游与状态」** 可实时查看上游延迟，并为每条上游独立指定直连、默认代理或任意国家策略组/单节点。
   - 在 **「规则 → DNS 规则与名单」** 管理 7 套内置开源规则集、自定义远程规则集与 6 个最高优先级本地名单。
5. **切换代理内核与升级**：在 **「设置 → 代理与内核」** 可在 `Mihomo` 与 `sing-box` 之间一键热切换，并直接升级 MosDNS / Mihomo / sing-box 官方最新版本。

---

## 常见问题 FAQ

- **Q：DNS 规则和代理分流规则会打架吗？**
  - 不会。两者职责解耦：DNS 规则（MosDNS）是第 1 道门，只决定返回国内真实 IP（直接出网不进代理）还是 Fake-IP/境外 IP（交给代理内核）；代理分流规则（Mihomo/sing-box）是第 2 道门，决定进入代理后的流量走哪国节点。若某域名在 DNS 命中了国内直连但你想让它走代理，将其加入「强制代理」名单即可覆盖。
- **Q：Real-IP 模式下为什么 `ping www.youtube.com` 不通，但网页能秒开？**
  - 正常现象。VLESS / Trojan / SS 等代理协议只转发 TCP 和 UDP，不转发原生 ICMP；Fake-IP 下是虚拟网卡本地代答 ICMP，而 Real-IP 下返回真实境外 IP 不会伪造假 ping 回包。测连通性请直接用浏览器或 `curl -I https://www.youtube.com`。
- **Q：日志里提示公共 DoH 出现 `HTTP 429` 限流怎么办？**
  - 免费公共 DoH 对单 IP 瞬时并发有速率限制。在主路由为 `m@m` 放行 53 端口劫持豁免后，到「DNS → 上游与状态」勾选 **阿里 UDP 223** 与 **腾讯 UDP 119** 即可彻底消除 429 限流并进一步降低解析延迟。
- **Q：正常重启后会丢失热缓存或自学习域名吗？**
  - 不会。开启「缓存持久化」（默认已开）后，MosDNS 每 10 分钟及正常重启前都会自动把热缓存落盘，开机自动恢复；所有规则集与自学习国内域名 (`learned_cn.txt`) 均持久化保存在硬盘上。

---

## 开源协议

本项目基于 [MIT License](LICENSE) 开源。
