#!/usr/bin/env bash
# ==============================================================================
#  m@m Gateway — GitHub 一键在线安装 / 无损升级脚本
#  仓库: https://github.com/duoluo1234/mam-gateway
#  用法:
#    curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo bash
#  可选环境变量:
#    MAM_PORT=80           面板监听端口（默认 80）
#    MAM_VERSION=latest    指定版本号（如 v1.5.6，默认 latest）
#    GH_PROXY=""           GitHub 加速前缀（如 https://gh-proxy.com/）
#    SKIP_SINGBOX=0        设为 1 跳过下载 sing-box（仅装 Mihomo）
# ==============================================================================
set -euo pipefail

REPO="duoluo1234/mam-gateway"
MAM_PORT="${MAM_PORT:-80}"
MAM_VERSION="${MAM_VERSION:-latest}"
GH_PROXY="${GH_PROXY:-}"
SKIP_SINGBOX="${SKIP_SINGBOX:-0}"
UNINSTALL=0

for arg in "$@"; do
  case "$arg" in
    --uninstall) UNINSTALL=1 ;;
    --port=*) MAM_PORT="${arg#*=}" ;;
    --version=*) MAM_VERSION="${arg#*=}" ;;
    --gh-proxy=*) GH_PROXY="${arg#*=}" ;;
  esac
done

if [[ "$(id -u)" -ne 0 ]]; then
  echo "❌ 请使用 root 权限运行，例如:" >&2
  echo "   curl -fsSL https://raw.githubusercontent.com/${REPO}/main/install.sh | sudo bash" >&2
  exit 1
fi

if [[ "$UNINSTALL" -eq 1 ]]; then
  echo "正在停止并移除 m@m Gateway 系统服务（保留 /etc/mam /etc/mosdns /etc/mihomo 配置以便重装）..."
  for svc in mam-cloudflared mam-panel mam-ecmp mihomo sing-box mosdns; do
    systemctl disable --now "${svc}.service" 2>/dev/null || true
    rm -f "/etc/systemd/system/${svc}.service"
  done
  systemctl daemon-reload 2>/dev/null || true
  rm -f /usr/local/bin/mam-panel /etc/sysctl.d/99-mam-gateway.conf
  echo "✅ 已卸载服务。如需彻底清空配置请手动执行: rm -rf /etc/mam /etc/mosdns /etc/mihomo /etc/sing-box"
  exit 0
fi

# 规范化 GH_PROXY（末尾补 /）
if [[ -n "$GH_PROXY" && "${GH_PROXY: -1}" != "/" ]]; then
  GH_PROXY="${GH_PROXY}/"
fi

gh_url() {
  local raw="$1"
  if [[ -n "$GH_PROXY" ]]; then
    echo "${GH_PROXY}${raw}"
  else
    echo "$raw"
  fi
}

detect_arch() {
  local m
  m="$(uname -m)"
  case "$m" in
    x86_64|amd64) echo "amd64" ;;
    aarch64|arm64) echo "arm64" ;;
    *) echo "❌ 不支持的 CPU 架构: $m（仅支持 amd64 / arm64）" >&2; exit 1 ;;
  esac
}

ARCH="$(detect_arch)"
TMP_DIR="$(mktemp -d /tmp/mam-install.XXXXXX)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "=============================================================="
echo "  m@m Gateway 一键在线安装 / 无损升级 (Linux ${ARCH})"
echo "  核心：MosDNS v5 + Mihomo + sing-box + m@m Panel"
echo "  仓库：https://github.com/${REPO}"
echo "=============================================================="

echo "[1/7] 检查并安装基础系统依赖..."
if command -v apt-get >/dev/null 2>&1; then
  MISSING=()
  for pkg in curl ca-certificates tar gzip unzip openssl iproute2 iptables ethtool wireguard-tools qrencode; do
    dpkg -s "$pkg" >/dev/null 2>&1 || MISSING+=("$pkg")
  done
  if [[ ${#MISSING[@]} -gt 0 ]]; then
    DEBIAN_FRONTEND=noninteractive apt-get update -o Acquire::Check-Valid-Until=false -qq || true
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends "${MISSING[@]}" || true
  fi
elif command -v dnf >/dev/null 2>&1 || command -v yum >/dev/null 2>&1; then
  PKG_MGR="$(command -v dnf || command -v yum)"
  "$PKG_MGR" install -y -q curl ca-certificates tar gzip unzip openssl iproute iptables ethtool wireguard-tools qrencode || true
fi

echo "[2/7] 释放 :53 端口（如存在 systemd-resolved 冲突）..."
if command -v systemctl >/dev/null 2>&1 && systemctl is-active --quiet systemd-resolved 2>/dev/null; then
  systemctl disable --now systemd-resolved || true
  if [[ -L /etc/resolv.conf ]]; then
    rm -f /etc/resolv.conf
    printf "nameserver 223.5.5.5\nnameserver 119.29.29.29\n" > /etc/resolv.conf
  fi
fi

echo "[3/7] 从 GitHub Release 获取最新 m@m Panel 并校验 SHA-256..."
if [[ "$MAM_VERSION" == "latest" ]]; then
  MAM_VERSION="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  if [[ -z "$MAM_VERSION" ]]; then
    echo "❌ 无法获取最新 Release 版本号，请检查网络或通过 GH_PROXY / HTTPS_PROXY 重试" >&2
    exit 1
  fi
fi
echo "  -> 目标版本: ${MAM_VERSION} (${ARCH})"
PANEL_TAR="mam-panel-${MAM_VERSION}-linux-${ARCH}.tar.gz"
BASE_DL="https://github.com/${REPO}/releases/download/${MAM_VERSION}"
curl -fsSL -o "${TMP_DIR}/${PANEL_TAR}" "$(gh_url "${BASE_DL}/${PANEL_TAR}")"
if curl -fsSL -o "${TMP_DIR}/SHA256SUMS.txt" "$(gh_url "${BASE_DL}/SHA256SUMS.txt")" 2>/dev/null; then
  (cd "$TMP_DIR" && grep " ${PANEL_TAR}$" SHA256SUMS.txt | sha256sum -c -)
  echo "  -> SHA-256 校验通过"
fi
tar -xzf "${TMP_DIR}/${PANEL_TAR}" -C "$TMP_DIR" mam-panel
chmod 0755 "${TMP_DIR}/mam-panel"
mv -f "${TMP_DIR}/mam-panel" /usr/local/bin/mam-panel
echo "  -> 已安装: $(/usr/local/bin/mam-panel --version)"

echo "[4/7] 按需安装核心引擎（MosDNS v5 / Mihomo / sing-box，已安装则无损保留）..."
if [[ ! -x /usr/local/bin/mosdns ]]; then
  echo "  -> 下载 MosDNS v5..."
  MOS_TAG="$(curl -fsSL "https://api.github.com/repos/IrineSistiana/mosdns/releases/latest" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  MOS_URL="https://github.com/IrineSistiana/mosdns/releases/download/${MOS_TAG}/mosdns-linux-${ARCH}.zip"
  curl -fsSL -o "${TMP_DIR}/mosdns.zip" "$(gh_url "$MOS_URL")"
  unzip -qo "${TMP_DIR}/mosdns.zip" mosdns -d "$TMP_DIR"
  install -m 0755 "${TMP_DIR}/mosdns" /usr/local/bin/mosdns
fi

if [[ ! -x /usr/local/bin/mihomo ]]; then
  echo "  -> 下载 Mihomo (Meta)..."
  MIH_TAG="$(curl -fsSL "https://api.github.com/repos/MetaCubeX/mihomo/releases/latest" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  if [[ "$ARCH" == "amd64" ]]; then
    MIH_FILE="mihomo-linux-amd64-compatible-${MIH_TAG}.gz"
  else
    MIH_FILE="mihomo-linux-arm64-${MIH_TAG}.gz"
  fi
  MIH_URL="https://github.com/MetaCubeX/mihomo/releases/download/${MIH_TAG}/${MIH_FILE}"
  curl -fsSL -o "${TMP_DIR}/mihomo.gz" "$(gh_url "$MIH_URL")"
  gzip -dc "${TMP_DIR}/mihomo.gz" > "${TMP_DIR}/mihomo"
  install -m 0755 "${TMP_DIR}/mihomo" /usr/local/bin/mihomo
fi

if [[ "$SKIP_SINGBOX" != "1" && ! -x /usr/local/bin/sing-box ]]; then
  echo "  -> 下载 sing-box..."
  SB_TAG="$(curl -fsSL "https://api.github.com/repos/SagerNet/sing-box/releases/latest" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  SB_VER="${SB_TAG#v}"
  SB_NAME="sing-box-${SB_VER}-linux-${ARCH}"
  SB_URL="https://github.com/SagerNet/sing-box/releases/download/${SB_TAG}/${SB_NAME}.tar.gz"
  curl -fsSL -o "${TMP_DIR}/sing-box.tar.gz" "$(gh_url "$SB_URL")"
  tar -xzf "${TMP_DIR}/sing-box.tar.gz" -C "$TMP_DIR" "${SB_NAME}/sing-box"
  install -m 0755 "${TMP_DIR}/${SB_NAME}/sing-box" /usr/local/bin/sing-box
fi

echo "[5/7] 初始化默认配置与离线规则集（绝不覆盖已有配置）..."
mkdir -p /etc/mosdns/rules /etc/mihomo/rules /etc/sing-box /etc/wireguard /etc/mam /var/lib/mam /var/lib/ldm/snapshots
for f in direct_domains.txt proxy_domains.txt realip_domains.txt block_domains.txt pcdn_domains.txt hosts.txt; do
  [[ -f "/etc/mosdns/rules/$f" ]] || touch "/etc/mosdns/rules/$f"
done

RAW_BASE="https://raw.githubusercontent.com/${REPO}/main"
for f in geosite_cn.txt geosite_non_cn.txt apple_cn.txt microsoft_cn.txt google_cn.txt ad_block.txt geoip_cn.txt; do
  if [[ ! -s "/etc/mosdns/rules/$f" ]]; then
    curl -fsSL -o "/etc/mosdns/rules/$f" "$(gh_url "${RAW_BASE}/rules/${f}")" || touch "/etc/mosdns/rules/$f"
  fi
done
if [[ ! -f /etc/mihomo/config.yaml ]]; then
  curl -fsSL -o /etc/mihomo/config.yaml "$(gh_url "${RAW_BASE}/docker/mihomo-default.yaml")"
  chmod 0600 /etc/mihomo/config.yaml
fi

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

echo "[6/7] 写入内核转发参数与 systemd 服务单元..."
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

cat > /etc/systemd/system/mosdns.service <<'UNIT'
[Unit]
Description=MosDNS v5 Smart DNS Server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/local/bin/mosdns start -c /etc/mosdns/config.yaml
Restart=always
RestartSec=2s
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
UNIT

cat > /etc/systemd/system/mihomo.service <<'UNIT'
[Unit]
Description=Mihomo (Meta) Transparent Proxy Core
After=network-online.target mosdns.service
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/local/bin/mihomo -d /etc/mihomo -f /etc/mihomo/config.yaml
Restart=always
RestartSec=2s
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
UNIT

cat > /etc/systemd/system/sing-box.service <<'UNIT'
[Unit]
Description=sing-box Transparent Proxy Core
After=network-online.target mosdns.service
Wants=network-online.target

[Service]
Type=simple
ExecStart=/usr/local/bin/sing-box run -c /etc/sing-box/config.json
Restart=always
RestartSec=2s
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
UNIT

cat > /etc/systemd/system/mam-ecmp.service <<'UNIT'
[Unit]
Description=m@m Standalone ECMP Fast-Path Daemon
After=network-online.target

[Service]
Type=simple
Environment="GOGC=60" "GOMEMLIMIT=128MiB"
ExecStart=/usr/local/bin/mam-panel -ecmp-daemon
Restart=always
RestartSec=2s
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
UNIT

cat > /etc/systemd/system/mam-panel.service <<UNIT
[Unit]
Description=m@m Gateway Web Console & API
After=network-online.target mosdns.service

[Service]
Type=simple
Environment="GOGC=60" "GOMEMLIMIT=192MiB"
ExecStart=/usr/local/bin/mam-panel -listen :${MAM_PORT} -mosdns-api http://127.0.0.1:9099 -mihomo-api http://127.0.0.1:9090 -mihomo-config /etc/mihomo/config.yaml
Restart=always
RestartSec=2s
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
UNIT

echo "[7/7] 启动服务并探活验收..."
if command -v systemctl >/dev/null 2>&1 && [[ -d /run/systemd/system ]]; then
  systemctl daemon-reload
  systemctl enable --now mosdns.service mam-ecmp.service mam-panel.service
  ACTIVE_PROXY="mihomo"
  if [[ -f /etc/mihomo/.ldm-active-proxy ]]; then
    saved="$(tr -d '[:space:]' < /etc/mihomo/.ldm-active-proxy || true)"
    [[ "$saved" == "sing-box" && -f /etc/sing-box/config.json ]] && ACTIVE_PROXY="sing-box"
  fi
  systemctl enable --now "${ACTIVE_PROXY}.service"
  systemctl restart mam-panel.service mam-ecmp.service
  sleep 1.5
  HEALTH="$(curl -fsS "http://127.0.0.1:${MAM_PORT}/api/mam/healthz" 2>/dev/null || true)"
  LOCAL_IP="$(ip -4 route get 223.5.5.5 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src") {print $(i+1); exit}}' || echo '127.0.0.1')"
  echo "=============================================================="
  echo "  ✅ m@m Gateway ${MAM_VERSION} 安装 / 升级完成！"
  echo "  🌐 面板地址: http://${LOCAL_IP}$([[ "$MAM_PORT" != "80" ]] && echo ":${MAM_PORT}")/"
  echo "  🩺 健康探活: ${HEALTH:-pending}"
  if [[ -f /etc/mam/.bootstrap-token ]]; then
    echo "  🔑 首次开箱请运行: sudo cat /etc/mam/.bootstrap-token 获取初始化引导码"
  fi
  echo "=============================================================="
else
  echo "⚠️ 当前环境未运行 systemd（如纯容器环境），二进制与配置已就绪，请按容器方式启动。"
fi
