#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
cd "$ROOT"

ARCH="${ARCH:-amd64}"
VER="${VER:-v1.8.10}"
OUT_DIR="$ROOT/dist"
PKG_NAME="mam-gateway-${VER}-linux-${ARCH}"
STAGE="$OUT_DIR/${PKG_NAME}"
CORES_DIR="$ROOT/cores/linux-${ARCH}"

echo ">>> [1/5] 校验前端语法、Go Vet 与单元测试..."
node --check static/mam.js
go vet ./...
go test -v ./...

echo ">>> [2/5] 静态编译 mam-panel (linux/${ARCH}, ${VER})..."
rm -rf "$STAGE"
mkdir -p "$STAGE/bin" "$STAGE/rules" "$STAGE/docker" "$OUT_DIR"
GOOS=linux GOARCH="$ARCH" CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.panelVersion=${VER}" -o "$STAGE/bin/mam-panel" .
cp -f "$STAGE/bin/mam-panel" "$OUT_DIR/mam-panel-linux-${ARCH}"

echo ">>> [3/5] 集成开源核心 (MosDNS v5 + Mihomo + sing-box) 与离线 Geo 规则..."
for bin in mosdns mihomo sing-box; do
  if [[ ! -x "$CORES_DIR/$bin" ]]; then
    echo "ERROR: 缺少核心二进制 $CORES_DIR/$bin" >&2
    exit 1
  fi
  cp -p "$CORES_DIR/$bin" "$STAGE/bin/$bin"
done
chmod +x "$STAGE/bin/"*
cp -p rules/*.txt "$STAGE/rules/"
# geoip.metadb must be the pinned digest from cores.lock; never fetch rolling latest.
source "$ROOT/cores.lock"
if [[ ! -s rules/geoip.metadb ]]; then
  echo "ERROR: 缺少 rules/geoip.metadb（须按 cores.lock 钉版摘要预置，拒绝 latest 兜底下载）" >&2
  exit 1
fi
echo "${GEOIP_SHA256}  rules/geoip.metadb" | sha256sum -c - >/dev/null || {
  echo "ERROR: rules/geoip.metadb 摘要与 cores.lock 不符，请按 bump 流程更新 cores.lock" >&2
  exit 1
}
cp -p rules/geoip.metadb "$STAGE/rules/geoip.metadb"
cp -p docker/mihomo-default.yaml "$STAGE/docker/mihomo-default.yaml"
cp -p docker/Dockerfile docker/docker-compose.yml docker/entrypoint.sh docker/systemctl docker/journalctl "$STAGE/docker/"
cp -p LICENSE README.md THIRD_PARTY_NOTICES.md cores.lock "$STAGE/"

echo ">>> [4/5] 生成全平台通用 install.sh (支持 LXC / VM / 物理机 / systemd)..."
cat > "$STAGE/install.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail

if [[ "$(id -u)" -ne 0 ]]; then
  echo "请使用 root 权限运行: sudo bash install.sh" >&2
  exit 1
fi

DIR="$(cd "$(dirname "$0")" && pwd)"
MAM_PORT="${MAM_PORT:-80}"

echo "=============================================================="
echo "  m@m Gateway 全平台离线一体化安装 / 无损升级脚本"
echo "  核心：MosDNS v5 + Mihomo + sing-box + m@m Panel"
echo "  平台：LXC / PVE / KVM VM / 物理机 (Debian/Ubuntu/RHEL)"
echo "=============================================================="

echo "[1/7] 检查并补齐基础网络依赖..."
if command -v apt-get >/dev/null 2>&1; then
  MISSING=()
  for pkg in curl openssl iproute2 iptables ethtool wireguard-tools qrencode ca-certificates; do
    dpkg -s "$pkg" >/dev/null 2>&1 || MISSING+=("$pkg")
  done
  if [[ ${#MISSING[@]} -gt 0 ]]; then
    DEBIAN_FRONTEND=noninteractive apt-get update -o Acquire::Check-Valid-Until=false -qq || true
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends "${MISSING[@]}" || true
  fi
fi

echo "[2/7] 释放 :53 端口（如存在 systemd-resolved 冲突）..."
if systemctl is-active --quiet systemd-resolved 2>/dev/null; then
  systemctl disable --now systemd-resolved || true
  if [[ -L /etc/resolv.conf ]]; then
    rm -f /etc/resolv.conf
    printf "nameserver 223.5.5.5\nnameserver 119.29.29.29\n" > /etc/resolv.conf
  fi
fi

echo "[3/7] 安装核心二进制到 /usr/local/bin/..."
install -m 0755 "$DIR/bin/mosdns" /usr/local/bin/mosdns
install -m 0755 "$DIR/bin/mihomo" /usr/local/bin/mihomo
install -m 0755 "$DIR/bin/sing-box" /usr/local/bin/sing-box
install -m 0755 "$DIR/bin/mam-panel" /usr/local/bin/mam-panel

echo "[4/7] 初始化 MosDNS / Mihomo / sing-box 配置与离线规则（不覆盖已有配置）..."
mkdir -p /etc/mosdns/rules /etc/mihomo/rules /etc/mihomo/providers /etc/sing-box /etc/wireguard /etc/mam /var/lib/mam /var/lib/ldm/snapshots
chmod 700 /etc/mihomo/providers 2>/dev/null || true
find /etc/mihomo/providers -type f -exec chmod 600 {} + 2>/dev/null || true
for f in direct_domains.txt proxy_domains.txt realip_domains.txt block_domains.txt pcdn_domains.txt learned_cn.txt hosts.txt; do
  [[ -f "/etc/mosdns/rules/$f" ]] || touch "/etc/mosdns/rules/$f"
done
for f in geosite_cn.txt geosite_non_cn.txt apple_cn.txt microsoft_cn.txt google_cn.txt ad_block.txt geoip_cn.txt; do
  [[ -s "/etc/mosdns/rules/$f" ]] || [[ ! -f "$DIR/rules/$f" ]] || cp -p "$DIR/rules/$f" "/etc/mosdns/rules/$f"
done
[[ -f /etc/mihomo/config.yaml ]] || cp -p "$DIR/docker/mihomo-default.yaml" /etc/mihomo/config.yaml
[[ -s /etc/mihomo/geoip.metadb ]] || [[ ! -f "$DIR/rules/geoip.metadb" ]] || cp -p "$DIR/rules/geoip.metadb" /etc/mihomo/geoip.metadb
chown -R root:root /etc/mihomo /etc/mosdns 2>/dev/null || true
chmod 600 /etc/mihomo/config.yaml 2>/dev/null || true

if [[ ! -f /etc/mosdns/config.yaml ]]; then
  cat > /etc/mosdns/config.yaml <<'YAML'
log:
  level: warn

api:
  http: "127.0.0.1:9099"

plugins:
  - tag: geosite_cn
    type: domain_set
    args:
      files:
        - "/etc/mosdns/rules/geosite_cn.txt"
  - tag: geoip_cn
    type: ip_set
    args:
      files:
        - "/etc/mosdns/rules/geoip_cn.txt"
  - tag: direct_domains
    type: domain_set
    args:
      files:
        - "/etc/mosdns/rules/direct_domains.txt"
  - tag: proxy_domains
    type: domain_set
    args:
      files:
        - "/etc/mosdns/rules/proxy_domains.txt"
  - tag: block_domains
    type: domain_set
    args:
      files:
        - "/etc/mosdns/rules/block_domains.txt"
  - tag: custom_hosts
    type: hosts
    args:
      files:
        - "/etc/mosdns/rules/hosts.txt"
  - tag: lazy_cache
    type: cache
    args:
      size: 20000
      lazy_cache_ttl: 86400
      dump_file: "/var/lib/mam/mosdns-cache.dump"
      dump_interval: 600
  - tag: forward_local
    type: forward
    args:
      concurrent: 2
      upstreams:
        - addr: "https://223.5.5.5/dns-query"
          bootstrap: "223.5.5.5"
        - addr: "https://1.12.12.12/dns-query"
          bootstrap: "223.5.5.5"
  - tag: forward_remote
    type: forward
    args:
      concurrent: 2
      upstreams:
        - addr: "https://1.1.1.1/dns-query"
          socks5: "127.0.0.1:7890"
          bootstrap: "223.5.5.5"
        - addr: "https://8.8.8.8/dns-query"
          socks5: "127.0.0.1:7890"
          bootstrap: "223.5.5.5"
  - tag: forward_fakeip
    type: forward
    args:
      upstreams:
        - addr: "udp://127.0.0.1:7874"
  - tag: query_local
    type: sequence
    args:
      - exec: $lazy_cache
      - matches: has_resp
        exec: accept
      - exec: $forward_local
      - exec: accept
  - tag: query_foreign
    type: sequence
    args:
      - matches: qtype 28
        exec: reject 0
      - exec: $forward_fakeip
      - matches: "!has_resp"
        exec: $forward_remote
  - tag: main_sequence
    type: sequence
    args:
      - exec: metrics_collector main
      - exec: $custom_hosts
      - matches: has_resp
        exec: accept
      - matches: qname $block_domains
        exec: reject 3
      - matches: qname $direct_domains
        exec: goto query_local
      - matches: qname $proxy_domains
        exec: goto query_foreign
      - matches: qname $geosite_cn
        exec: goto query_local
      - exec: goto query_foreign
  - tag: udp_server
    type: udp_server
    args:
      entry: main_sequence
      listen: ":53"
  - tag: tcp_server
    type: tcp_server
    args:
      entry: main_sequence
      listen: ":53"
YAML
fi

echo "[5/7] 配置网络转发与内核参数（IP 转发 + BBR + Fake-IP UDP/443 秒退）..."
cat > /etc/sysctl.d/99-mam-gateway.conf <<'SYSCTL'
net.ipv4.ip_forward = 1
net.ipv6.conf.all.forwarding = 1
net.ipv6.conf.all.accept_ra = 2
net.ipv6.conf.default.accept_ra = 2
net.ipv4.conf.all.send_redirects = 0
net.ipv4.conf.default.send_redirects = 0
net.ipv4.conf.all.rp_filter = 0
net.ipv4.conf.default.rp_filter = 0
net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr
SYSCTL
sysctl --system >/dev/null 2>&1 || true

WAN_IF="$(ip -4 route show default 2>/dev/null | awk '{print $5; exit}')"
if [[ -n "${WAN_IF:-}" ]]; then
  sysctl -w "net.ipv4.conf.${WAN_IF}.send_redirects=0" >/dev/null 2>&1 || true
  sysctl -w "net.ipv4.conf.${WAN_IF}.rp_filter=0" >/dev/null 2>&1 || true
  sysctl -w "net.ipv6.conf.${WAN_IF}.accept_ra=2" >/dev/null 2>&1 || true
  iptables -t nat -C POSTROUTING -o "$WAN_IF" -j MASQUERADE >/dev/null 2>&1 || \
    iptables -t nat -A POSTROUTING -o "$WAN_IF" -j MASQUERADE >/dev/null 2>&1 || true
  ip6tables -t nat -C POSTROUTING -o "$WAN_IF" -j MASQUERADE >/dev/null 2>&1 || \
    ip6tables -t nat -A POSTROUTING -o "$WAN_IF" -j MASQUERADE >/dev/null 2>&1 || true
fi
iptables -P FORWARD ACCEPT >/dev/null 2>&1 || true
iptables -C FORWARD -d 198.18.0.0/15 -p udp --dport 443 -j REJECT --reject-with icmp-port-unreachable >/dev/null 2>&1 || \
  iptables -I FORWARD 1 -d 198.18.0.0/15 -p udp --dport 443 -j REJECT --reject-with icmp-port-unreachable >/dev/null 2>&1 || true

echo "[6/7] 注册系统守护服务 (自动适配 systemd / OpenRC / OpenWrt procd)..."
if command -v systemctl >/dev/null 2>&1 && [[ -d /run/systemd/system ]]; then
cat > /etc/systemd/system/mosdns.service <<'UNIT'
[Unit]
Description=m@m MosDNS v5 Smart DNS Engine
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
Type=simple
Nice=-10
ExecStart=/usr/local/bin/mosdns start -c /etc/mosdns/config.yaml
Restart=always
RestartSec=2
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
UNIT

cat > /etc/systemd/system/mihomo.service <<'UNIT'
[Unit]
Description=m@m Mihomo Transparent Proxy Core
After=network-online.target mosdns.service

[Service]
Type=simple
Nice=-5
UMask=0077
ExecStart=/usr/local/bin/mihomo -d /etc/mihomo -f /etc/mihomo/config.yaml
Restart=always
RestartSec=2
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
UNIT

cat > /etc/systemd/system/sing-box.service <<'UNIT'
[Unit]
Description=m@m sing-box Transparent Proxy Core
After=network-online.target mosdns.service

[Service]
Type=simple
Nice=-5
UMask=0077
ExecStart=/usr/local/bin/sing-box run -c /etc/sing-box/config.json
Restart=always
RestartSec=2
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
UNIT

cat > /etc/systemd/system/mam-ecmp.service <<'UNIT'
[Unit]
Description=m@m Standalone ECMP Fast-Path Relay Daemon
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
Nice=-5
ExecStart=/usr/local/bin/mam-panel -ecmp-daemon
ExecReload=/bin/kill -HUP $MAINPID
Restart=always
RestartSec=1

[Install]
WantedBy=multi-user.target
UNIT

cat > /etc/systemd/system/mam-panel.service <<UNIT
[Unit]
Description=m@m Gateway Web Control Panel
After=network-online.target mosdns.service

[Service]
Type=simple
Nice=5
Environment=GOGC=60
Environment=GOMEMLIMIT=192MiB
ExecStart=/usr/local/bin/mam-panel -listen ":${MAM_PORT}" -mosdns-api "http://127.0.0.1:9099" -mihomo-api "http://127.0.0.1:9090" -mihomo-config "/etc/mihomo/config.yaml"
Restart=always
RestartSec=2

[Install]
WantedBy=multi-user.target
UNIT

systemctl daemon-reload
systemctl enable mosdns.service mihomo.service mam-ecmp.service mam-panel.service >/dev/null 2>&1 || true

echo "[7/7] 启动核心服务 (systemd)..."
systemctl restart mosdns.service
systemctl stop sing-box.service 2>/dev/null || true
systemctl restart mihomo.service
systemctl restart mam-ecmp.service
systemctl restart mam-panel.service
else
  echo "    未检测到 systemd，自动安装轻量 systemctl/journalctl 兼容层 (适配 Alpine / OpenWrt / 无 systemd 容器)..."
  install -m 0755 "$DIR/docker/systemctl" /usr/local/bin/systemctl
  install -m 0755 "$DIR/docker/journalctl" /usr/local/bin/journalctl
  echo "[7/7] 启动核心服务 (非 systemd 守护模式)..."
  systemctl restart mosdns.service
  systemctl stop sing-box.service 2>/dev/null || true
  systemctl restart mihomo.service
  systemctl restart mam-panel.service
fi

LAN_IP="$(hostname -I 2>/dev/null | awk '{print $1}')"
echo "=============================================================="
echo "  m@m Gateway 安装完成！"
echo "  控制台地址: http://${LAN_IP:-127.0.0.1}:${MAM_PORT}/"
echo "  DNS 入口  : ${LAN_IP:-127.0.0.1}:53 (MosDNS v5)"
echo "=============================================================="
EOF
chmod +x "$STAGE/install.sh"

echo ">>> [5/5] 打包发行归档与 SHA256SUMS..."
(cd "$OUT_DIR" && tar -czf "${PKG_NAME}.tar.gz" "${PKG_NAME}" && if command -v sha256sum >/dev/null 2>&1; then sha256sum "${PKG_NAME}.tar.gz" "mam-panel-linux-${ARCH}" > SHA256SUMS; else shasum -a 256 "${PKG_NAME}.tar.gz" "mam-panel-linux-${ARCH}" > SHA256SUMS; fi)
ls -lh "$OUT_DIR/${PKG_NAME}.tar.gz" "$OUT_DIR/SHA256SUMS"
