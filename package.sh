#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
cd "$ROOT"

ARCH="${ARCH:-amd64}"
VER="${VER:-v1.9.6}"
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
if [[ ! -s rules/geosite.dat ]]; then
  echo "ERROR: 缺少 rules/geosite.dat（须按 cores.lock GEOSITE_SHA256 钉版预置，拒绝 latest 兜底下载）" >&2
  exit 1
fi
echo "${GEOSITE_SHA256}  rules/geosite.dat" | sha256sum -c - >/dev/null || {
  echo "ERROR: rules/geosite.dat 摘要与 cores.lock 不符，请按 bump 流程更新 cores.lock" >&2
  exit 1
}
cp -p rules/geosite.dat "$STAGE/rules/geosite.dat"
cp -p docker/mihomo-default.yaml "$STAGE/docker/mihomo-default.yaml"
cp -p docker/Dockerfile docker/docker-compose.yml docker/entrypoint.sh docker/systemctl docker/journalctl "$STAGE/docker/"
mkdir -p "$STAGE/procd/init.d"
cp -p procd/mam-systemctl procd/mam-journalctl procd/mam-adaptive-guard "$STAGE/procd/"
cp -p procd/init.d/mosdns.init procd/init.d/mihomo.init procd/init.d/sing-box.init procd/init.d/mam-ecmp.init procd/init.d/mam-panel.init "$STAGE/procd/init.d/"
cp -p LICENSE README.md THIRD_PARTY_NOTICES.md cores.lock "$STAGE/"

echo ">>> [4/5] 生成全平台通用 install.sh (支持 LXC / VM / 物理机 / systemd)..."
cat > "$STAGE/install.sh" <<'EOF'
#!/usr/bin/env bash
# OpenWrt 默认只有 ash 且常无 bash：被 sh 执行时自动补齐 bash 后重执行。
# 以下 bootstrap 必须保持 ash 兼容。
if [ -z "${BASH_VERSION:-}" ]; then
  if ! command -v bash >/dev/null 2>&1; then
    echo "-> 未检测到 bash，自动补齐（OpenWrt opkg/apk）..."
    if command -v opkg >/dev/null 2>&1; then
      opkg update >/dev/null 2>&1 || true
      opkg install bash curl ca-bundle >/dev/null 2>&1 || true
    elif command -v apk >/dev/null 2>&1; then
      apk add --no-cache bash curl ca-certificates >/dev/null 2>&1 || true
    fi
  fi
  if command -v bash >/dev/null 2>&1 && [ -f "$0" ]; then
    exec bash "$0" "$@"
  fi
  echo "❌ 缺少 bash 且自动补齐失败。方向：opkg update && opkg install bash curl ca-bundle 后重跑" >&2
  exit 1
fi
set -euo pipefail

if [[ "$(id -u)" -ne 0 ]]; then
  echo "请使用 root 权限运行: sudo bash install.sh（OpenWrt 直接以 root 运行 sh install.sh）" >&2
  exit 1
fi

DIR="$(cd "$(dirname "$0")" && pwd)"
MAM_PORT_EXPLICIT="${MAM_PORT:+1}"
MAM_PORT="${MAM_PORT:-80}"
port_in_use() {
  local hex
  hex="$(printf '%04X' "$1")"
  grep -qiE "^[ ]*[0-9]+:[ ]+[0-9A-F]+:${hex}[ ]+" /proc/net/tcp /proc/net/tcp6 /proc/net/udp /proc/net/udp6 2>/dev/null
}
INIT_SYSTEM="none"
if command -v systemctl >/dev/null 2>&1 && [[ -d /run/systemd/system ]]; then
  INIT_SYSTEM="systemd"
elif [[ -f /etc/openwrt_release && -f /etc/rc.common && -d /etc/init.d ]]; then
  INIT_SYSTEM="procd"
fi

UNINSTALL=0
PURGE=0
OPENWRT_PREINSTALL_BACKUP="/etc/mam-openwrt-preinstall.tar.gz"
for _arg in "$@"; do
  case "$_arg" in
    --uninstall) UNINSTALL=1 ;;
    --purge) UNINSTALL=1; PURGE=1 ;;
  esac
done

backup_openwrt_preinstall() {
  [[ -f /etc/openwrt_release ]] || return 0
  if [[ -f "$OPENWRT_PREINSTALL_BACKUP" ]]; then
    echo "   ℹ️ 已存在安装前 OpenWrt 配置备份: ${OPENWRT_PREINSTALL_BACKUP}（保留原始基线不覆盖）"
    return 0
  fi
  local targets=()
  for f in etc/config etc/resolv.conf; do
    [[ -e "/$f" ]] && targets+=("$f")
  done
  if [[ ${#targets[@]} -gt 0 ]]; then
    if tar -czf "${OPENWRT_PREINSTALL_BACKUP}.tmp" -C / "${targets[@]}" 2>/dev/null; then
      chmod 0600 "${OPENWRT_PREINSTALL_BACKUP}.tmp"
      mv -f "${OPENWRT_PREINSTALL_BACKUP}.tmp" "$OPENWRT_PREINSTALL_BACKUP"
      echo "   ✅ 已全量备份安装前 OpenWrt 配置 (/etc/config) -> ${OPENWRT_PREINSTALL_BACKUP}（卸载或失败时自动还原）"
    else
      rm -f "${OPENWRT_PREINSTALL_BACKUP}.tmp"
    fi
  fi
}

restore_openwrt_preinstall() {
  [[ -f /etc/openwrt_release ]] || return 0
  if [[ -f "$OPENWRT_PREINSTALL_BACKUP" ]]; then
    if tar -xzf "$OPENWRT_PREINSTALL_BACKUP" -C / 2>/dev/null; then
      /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
      /etc/init.d/firewall reload >/dev/null 2>&1 || true
      /etc/init.d/uhttpd reload >/dev/null 2>&1 || true
      echo "   ✅ 已从 ${OPENWRT_PREINSTALL_BACKUP} 还原安装前 OpenWrt 全量配置（/etc/config）"
      [[ "${PURGE:-0}" -eq 1 ]] && rm -f "$OPENWRT_PREINSTALL_BACKUP"
      return 0
    fi
  fi
  if command -v uci >/dev/null 2>&1; then
    local dm_port
    dm_port="$(uci -q get dhcp.@dnsmasq[0].port 2>/dev/null || true)"
    if [[ "$dm_port" == "5353" ]]; then
      uci -q delete dhcp.@dnsmasq[0].port || true
      uci commit dhcp >/dev/null 2>&1 || true
      /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
      echo "   ✅ 已自动将 dnsmasq 还原回默认 :53 端口"
    fi
  fi
}

if [[ "$UNINSTALL" -eq 1 ]]; then
  if [[ "$PURGE" -eq 1 ]]; then
    echo "正在彻底卸载 m@m Gateway（含服务、二进制、网络规则、配置与日志）..."
  else
    echo "正在卸载 m@m Gateway 服务与网络规则（保留配置以便重装；加 --purge 可彻底清空）..."
  fi
  if command -v docker >/dev/null 2>&1 && docker ps -a --format '{{.Names}}' 2>/dev/null | grep -qx 'mam-gateway'; then
    docker rm -f mam-gateway >/dev/null 2>&1 || true
  fi
  if [[ "$INIT_SYSTEM" == "procd" ]]; then
    for svc in mam-cloudflared mam-panel mam-ecmp mihomo sing-box mosdns mam-netopt mam-forward-policy; do
      if [[ -x "/etc/init.d/${svc}" ]]; then
        "/etc/init.d/${svc}" stop >/dev/null 2>&1 || true
        "/etc/init.d/${svc}" disable >/dev/null 2>&1 || true
        rm -f "/etc/init.d/${svc}"
      fi
      rm -f "/etc/systemd/system/${svc}.service"
    done
    killall mam-adaptive-guard >/dev/null 2>&1 || true
    grep -q 'mam-systemctl-shim' /usr/bin/systemctl 2>/dev/null && rm -f /usr/bin/systemctl
    grep -q 'mam-journalctl-shim' /usr/bin/journalctl 2>/dev/null && rm -f /usr/bin/journalctl
    rm -f /usr/local/bin/mam-adaptive-guard
  else
    for svc in mam-cloudflared mam-panel mam-ecmp mihomo sing-box mosdns mam-netopt mam-forward-policy; do
      systemctl disable --now "${svc}.service" 2>/dev/null || true
      rm -f "/etc/systemd/system/${svc}.service"
    done
    systemctl daemon-reload 2>/dev/null || true
  fi
  if command -v ip >/dev/null 2>&1; then
    _i=0
    while [[ "$_i" -lt 16 ]]; do
      ip rule del priority 8999 lookup 2022 >/dev/null 2>&1 || break
      _i=$((_i + 1))
    done
    ip -4 rule del fwmark 0x1 lookup 100 >/dev/null 2>&1 || true
    ip -6 rule del fwmark 0x1 lookup 100 >/dev/null 2>&1 || true
    ip -4 route flush table 100 >/dev/null 2>&1 || true
    ip -6 route flush table 100 >/dev/null 2>&1 || true
  fi
  if command -v nft >/dev/null 2>&1; then
    nft delete table inet mam_tproxy >/dev/null 2>&1 || true
    if nft list table inet fw4 >/dev/null 2>&1; then
      for ch in input forward; do
        nft -a list chain inet fw4 "$ch" 2>/dev/null | awk '/mam-utun-/{print $NF}' | while read -r h; do
          [[ -n "$h" ]] && nft delete rule inet fw4 "$ch" handle "$h" >/dev/null 2>&1 || true
        done || true
      done
    fi
  fi
  for ipt in iptables ip6tables; do
    command -v "$ipt" >/dev/null 2>&1 || continue
    for proto in tcp udp; do
      "$ipt" -t mangle -D PREROUTING -p "$proto" -m socket --transparent -j MAM_DIVERT >/dev/null 2>&1 || true
      "$ipt" -t mangle -D PREROUTING -p "$proto" -j MAM_TPROXY >/dev/null 2>&1 || true
      "$ipt" -D INPUT -p "$proto" --dport 7893 -m mark ! --mark 0x1 -j DROP >/dev/null 2>&1 || true
    done
    "$ipt" -t mangle -F MAM_TPROXY >/dev/null 2>&1 || true
    "$ipt" -t mangle -X MAM_TPROXY >/dev/null 2>&1 || true
    "$ipt" -t mangle -F MAM_DIVERT >/dev/null 2>&1 || true
    "$ipt" -t mangle -X MAM_DIVERT >/dev/null 2>&1 || true
  done
  restore_openwrt_preinstall
  rm -f /usr/local/bin/mam-panel /etc/sysctl.d/99-mam-gateway.conf
  if [[ "$PURGE" -eq 1 ]]; then
    rm -f /usr/local/bin/mosdns /usr/local/bin/mihomo /usr/local/bin/sing-box /usr/local/bin/sing-box-official /usr/local/bin/sing-box-ref1nd /usr/local/bin/mam-panel.bak*
    rm -rf /etc/mam /etc/mosdns /etc/mihomo /etc/sing-box /var/log/mam /var/lib/mam /var/lib/ldm /opt/mam-gateway-docker
    echo "✅ 已彻底卸载 m@m Gateway（服务、核心、网络规则、配置与日志均已清除）。"
  else
    echo "✅ 已卸载服务与网络规则（已保留配置）。如需彻底清空请加参数: --uninstall --purge"
  fi
  exit 0
fi

if [[ -z "$MAM_PORT_EXPLICIT" ]] && port_in_use 80; then
  for cand in 8080 8081 8082 8083 8084 8085 8086 8087 8088 8089 18080; do
    if ! port_in_use "$cand"; then MAM_PORT="$cand"; break; fi
  done
  echo "-> :80 已被占用（OpenWrt LuCI？），面板自动让至 :${MAM_PORT}"
fi

backup_openwrt_preinstall
INSTALL_SUCCEEDED=0
on_install_exit() {
  local rc=$?
  if [[ "$rc" -ne 0 && "${INSTALL_SUCCEEDED:-0}" -ne 1 && -f /etc/openwrt_release ]]; then
    echo "⚠️ 安装异常中断（exit=${rc}），正在自动还原 OpenWrt 安装前配置..." >&2
    for _svc in mam-panel mihomo sing-box mosdns mam-ecmp; do
      [[ -x "/etc/init.d/${_svc}" ]] && "/etc/init.d/${_svc}" stop >/dev/null 2>&1 || true
    done
    restore_openwrt_preinstall
  fi
}
trap on_install_exit EXIT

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
elif command -v opkg >/dev/null 2>&1; then
  opkg update >/dev/null 2>&1 || true
  for pkg in bash curl ca-bundle openssl-util coreutils-sha256sum libelf1 ip-full iptables-nft iptables-mod-tproxy ethtool wireguard-tools qrencode kmod-tun kmod-nft-tproxy kmod-nft-socket kmod-ipt-tproxy; do
    opkg install "$pkg" >/dev/null 2>&1 || echo "   ⚠️ 依赖 ${pkg} 安装失败（源无此包？），相关功能可能不可用，方向：opkg update 后手动 opkg install ${pkg}"
  done
elif command -v apk >/dev/null 2>&1; then
  if [[ -f /etc/openwrt_release ]]; then
    apk update >/dev/null 2>&1 || true
    for pkg in bash curl ca-bundle openssl-util coreutils-sha256sum ip-full ethtool wireguard-tools qrencode kmod-tun kmod-nft-tproxy kmod-nft-socket; do
      apk add --no-cache "$pkg" >/dev/null 2>&1 || echo "   ⚠️ 依赖 ${pkg} 安装失败（源无此包？），相关功能可能不可用，方向：手动 apk add ${pkg}"
    done
  else
    for pkg in bash curl ca-certificates openssl coreutils iproute2 iptables nftables util-linux ethtool wireguard-tools qrencode; do
      apk add --no-cache "$pkg" >/dev/null 2>&1 || echo "   ⚠️ 依赖 ${pkg} 安装失败（源无此包？），相关功能可能不可用，方向：手动 apk add ${pkg}"
    done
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
mkdir -p /usr/local/bin
cp -f "$DIR/bin/mosdns" /usr/local/bin/mosdns && chmod 0755 /usr/local/bin/mosdns
cp -f "$DIR/bin/mihomo" /usr/local/bin/mihomo && chmod 0755 /usr/local/bin/mihomo
cp -f "$DIR/bin/sing-box" /usr/local/bin/sing-box && chmod 0755 /usr/local/bin/sing-box
cp -f "$DIR/bin/mam-panel" /usr/local/bin/mam-panel && chmod 0755 /usr/local/bin/mam-panel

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
[[ -s /etc/mihomo/GeoSite.dat ]] || [[ ! -f "$DIR/rules/geosite.dat" ]] || cp -p "$DIR/rules/geosite.dat" /etc/mihomo/GeoSite.dat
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

echo "[6/7] 注册系统守护服务 (自动适配 systemd / OpenWrt procd，当前: ${INIT_SYSTEM})..."
if [[ "$INIT_SYSTEM" == "systemd" ]]; then
mkdir -p /etc/systemd/system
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
elif [[ "$INIT_SYSTEM" == "procd" ]]; then
  echo "    OpenWrt procd：写入 init.d 五服务 + systemctl/journalctl 兼容层..."
  mkdir -p /var/log/mam /usr/local/bin
  for svc in mosdns mihomo sing-box mam-ecmp mam-panel; do
    src_init="$DIR/procd/init.d/${svc}.init"
    [[ -f "$src_init" ]] || src_init="$DIR/procd/init.d/${svc}"
    sed -e "s/__MAM_PORT__/${MAM_PORT}/g" -e "s/__MOSDNS_API_PORT__/9099/g" -e "s/__MIHOMO_API_PORT__/9090/g" \
      "$src_init" > "/etc/init.d/${svc}"
    chmod 0755 "/etc/init.d/${svc}"
  done
  cp -f "$DIR/procd/mam-adaptive-guard" /usr/local/bin/mam-adaptive-guard && chmod 0755 /usr/local/bin/mam-adaptive-guard
  if [[ ! -e /usr/bin/systemctl ]] || grep -q 'mam-systemctl-shim' /usr/bin/systemctl 2>/dev/null; then
    cp -f "$DIR/procd/mam-systemctl" /usr/bin/systemctl && chmod 0755 /usr/bin/systemctl
  fi
  if [[ ! -e /usr/bin/journalctl ]] || grep -q 'mam-journalctl-shim' /usr/bin/journalctl 2>/dev/null; then
    cp -f "$DIR/procd/mam-journalctl" /usr/bin/journalctl && chmod 0755 /usr/bin/journalctl
  fi
  for svc in mosdns mam-ecmp mam-panel mihomo; do /etc/init.d/${svc} enable >/dev/null 2>&1 || true; done
  /etc/init.d/sing-box disable >/dev/null 2>&1 || true
  echo "[7/7] 启动核心服务 (procd)..."
  # MosDNS 固定听 :53：dnsmasq 占 53 时迁移至 5353 并验收，不应答回滚防断 DNS
  DNSMASQ_CHANGED=0
  if [[ "${MAM_MOVE_DNSMASQ:-1}" == "1" ]] && command -v uci >/dev/null 2>&1; then
    dm_port="$(uci -q get dhcp.@dnsmasq[0].port 2>/dev/null || true)"
    if [[ -z "$dm_port" || "$dm_port" == "53" ]]; then
      lan_ip="$(uci -q get network.lan.ipaddr 2>/dev/null | cut -d/ -f1 || true)"
      uci set dhcp.@dnsmasq[0].port='5353'
      if [[ -n "$lan_ip" ]]; then
        uci -q del_list dhcp.lan.dhcp_option="6,${lan_ip}" 2>/dev/null || true
        uci add_list dhcp.lan.dhcp_option="6,${lan_ip}"
      fi
      uci commit dhcp
      /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
      DNSMASQ_CHANGED=1
      echo "    dnsmasq 已迁至 :5353（DHCP 保留），:53 交 MosDNS"
    fi
  fi
  /etc/init.d/mosdns stop >/dev/null 2>&1 || true
  /etc/init.d/mosdns start || true
  if [[ "$DNSMASQ_CHANGED" == "1" ]]; then
    ok=0
    for _ in 1 2 3 4 5 6 7 8 9 10; do
      if port_in_use 53 && port_in_use 9099; then ok=1; break; fi
      sleep 1
    done
    if [[ "$ok" != "1" ]]; then
      echo "❌ MosDNS 未能在 :53 应答，回滚 dnsmasq 防全屋 DNS 中断。方向：看 /var/log/mam/mosdns.log" >&2
      uci -q delete dhcp.@dnsmasq[0].port || true
      uci commit dhcp
      /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
      exit 1
    fi
    echo "    ✅ MosDNS 已接管 :53"
  fi
  /etc/init.d/sing-box stop >/dev/null 2>&1 || true
  for svc in mihomo mam-ecmp mam-panel; do
    "/etc/init.d/${svc}" stop >/dev/null 2>&1 || true
    "/etc/init.d/${svc}" start
  done
else
  echo "    未检测到 systemd/procd，自动安装轻量 systemctl/journalctl 兼容层 (无自启，仅当前会话守护)..."
  cp -f "$DIR/docker/systemctl" /usr/local/bin/systemctl && chmod 0755 /usr/local/bin/systemctl
  cp -f "$DIR/docker/journalctl" /usr/local/bin/journalctl && chmod 0755 /usr/local/bin/journalctl
  echo "[7/7] 启动核心服务 (非 systemd 守护模式)..."
  systemctl restart mosdns.service
  systemctl stop sing-box.service 2>/dev/null || true
  systemctl restart mihomo.service
  systemctl restart mam-panel.service
fi

LAN_IP="$(hostname -I 2>/dev/null | awk '{print $1}' || ip -4 route get 223.5.5.5 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src") {print $(i+1); exit}}' || true)"
echo "=============================================================="
echo "  m@m Gateway 安装完成！"
echo "  控制台地址: http://${LAN_IP:-127.0.0.1}:${MAM_PORT}/"
echo "  DNS 入口  : ${LAN_IP:-127.0.0.1}:53 (MosDNS v5)"
echo "=============================================================="
INSTALL_SUCCEEDED=1
EOF
chmod +x "$STAGE/install.sh"

echo ">>> [5/5] 打包发行归档与 SHA256SUMS..."
(cd "$OUT_DIR" && tar -czf "${PKG_NAME}.tar.gz" "${PKG_NAME}" && if command -v sha256sum >/dev/null 2>&1; then sha256sum "${PKG_NAME}.tar.gz" "mam-panel-linux-${ARCH}" > SHA256SUMS; else shasum -a 256 "${PKG_NAME}.tar.gz" "mam-panel-linux-${ARCH}" > SHA256SUMS; fi)
ls -lh "$OUT_DIR/${PKG_NAME}.tar.gz" "$OUT_DIR/SHA256SUMS"
