# m@m Gateway

**100% 开源全平台双核透明网关与智能 DNS 控制面板** — `MosDNS v5 + Mihomo / sing-box`

`m@m` 将开源高性能 `MosDNS v5` 智能分流 DNS 引擎与 `Mihomo (Meta)` / `sing-box` 互斥双代理内核深度整合，提供统一、直观的全中文 Liquid Glass Web 控制台，开箱支持 **PVE LXC、KVM 虚拟机、物理机（systemd / OpenRC / OpenWrt procd）与 Docker（`amd64` + `arm64`）**，无缝对接 OpenWrt、爱快（iKuai）与 RouterOS。

## 核心特性

- **100% 开源智能 DNS（MosDNS v5）**
  - **三模式分流**：`Fake-IP 极速 0 泄漏`、`Real-IP 零泄漏`、`Real-IP 智能分流（未知先查国外 0 泄漏，命中 CN IP 切国内 CDN）`。
  - **国内域名自学习（Auto-Learn CN）**：Real-IP 智能分流下命中国内 IP 的漏网域名自动收录至 `learned_cn.txt`，下次直接国内直连，0 QPS 损耗且支持随时查看/编辑/清空。
  - **7 套内置开源规则集 + 自定义远程规则集**：国内直连 (`geosite_cn`)、苹果国内 (`apple_cn`)、微软国内 (`microsoft_cn`)、Google 国内 (`google_cn`)、海外代理 (`geosite_non_cn`)、DNS 广告拦截 (`ad_block`)、PCDN 屏蔽，支持独立开关、一键在线更新与自定义规则链接；另配 6 个最高优先级自定义名单（含强制境外真实 IP `realip_domains`）。
  - **精细化 HTTPS/SVCB 与缓存策略**：代理与未知域名始终屏蔽 Type64/65（防真实 IP 与 ECH 泄漏）；国内直连照常解析 HTTPS (Type65) 保留 HTTP/3 加速（全局禁 IPv6 时除外）；支持核心缓存、乐观缓存（Lazy Cache）、缓存落盘持久化、三档 IPv6 策略与按上游指定任意国家策略组/单节点代理隧道。
  - **全中文白话日志与自定义抓包**：内置 Mihomo / sing-box / MosDNS 日志全中文解读与「可能原因」自动诊断，支持一键切换原版日志及自定义秒数实时抓包。
- **双代理内核硬互斥零断流热切换**
  - 原生支持 **Mihomo (Meta)** 与 **sing-box**（含 reF1nd 分支），配置自动等价转换校验。
  - 三核管理卡片：**MosDNS v5 / Mihomo / sing-box** 均支持官方 Release 一键在线升级、本地上传与失败自动回滚。
  - 支持「屏蔽代理域名 QUIC (UDP/443)」无感秒切开关（不重载内核、零断流）。
- **高级网络与回家能力**
  - **WireGuard + VLESS+REALITY / Trojan / SS 回家入站**：自带扫码导出、自定义路由规则与 WireGuard 实时下行/上行速度监控。
  - **ECMP 错峰快慢路加速**：自动识别本机真实出口 IP，多路轻错峰探测避开慢路。
  - **全平台硬件与网络自愈引擎**：自动探测 LXC / KVM / Docker / 物理机，落地 BBR + fq、网卡 GRO 优化、单臂旁路由 v4/v6 MASQUERADE、Fake-IP UDP/443 `<1ms` 秒退、systemd `Nice` / `GOMEMLIMIT` 防 OOM 配额及 5 分钟周期自动自愈。
  - **RFC 9636 Slim TZif 时区引擎**：零外部依赖解析 Slim TZif v1–v4 与 POSIX TZ Footer，精准推算夏令时区冬夏偏移。

## 快速开始

### 方式一：源码静态编译（Go 1.22+）

```bash
git clone https://github.com/duoluo1234/mam-gateway.git
cd mam-gateway
go test -race ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o mam-panel .
```

### 方式二：构建全平台离线发行包（LXC / VM / 物理机）

将官方 `mosdns`、`mihomo`、`sing-box` 二进制放入 `cores/linux-amd64/`（或 `cores/linux-arm64/`）后执行：

```bash
ARCH=amd64 VER=v1.0.0 bash package.sh
# 产物位于 dist/mam-gateway-v1.0.0-linux-amd64.tar.gz
# 目标机解压后执行：sudo bash install.sh
```

### 方式三：Docker Compose 部署

```bash
cd docker
docker compose up -d
```

## 开源协议

本项目基于 [MIT License](LICENSE) 开源。
