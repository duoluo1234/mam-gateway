#!/usr/bin/env bash
# ==============================================================================
#  m@m Gateway — GitHub 一键在线安装 / 无损升级脚本
#  仓库: https://github.com/duoluo1234/mam-gateway
#  支持环境自动探测: PVE LXC / KVM·VM / 物理机 / Docker 容器 / 宿主机 --docker 一键部署
#  用法:
#    curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo bash
#    curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo bash -s -- --docker
#  可选环境变量:
#    MAM_PORT=80           面板监听端口（默认 80）
#    MAM_VERSION=latest    指定版本号（如 v1.5.6，默认 latest）
#    GH_PROXY=""           GitHub 加速前缀（如 https://gh-proxy.com/）
#    SKIP_SINGBOX=0        设为 1 跳过下载 sing-box（仅装 Mihomo）
# ==============================================================================
set -euo pipefail

REPO="duoluo1234/mam-gateway"
MAM_PORT_EXPLICIT="${MAM_PORT:+1}"
MAM_PORT="${MAM_PORT:-80}"
MOSDNS_PORT_EXPLICIT="${MOSDNS_PORT:+1}"
MOSDNS_PORT="${MOSDNS_PORT:-53}"
MOSDNS_API_PORT="${MOSDNS_API_PORT:-9099}"
MIHOMO_API_PORT="${MIHOMO_API_PORT:-9090}"
MIHOMO_MIXED_PORT="${MIHOMO_MIXED_PORT:-7890}"
MAM_VERSION="${MAM_VERSION:-latest}"
GH_PROXY="${GH_PROXY:-}"
SKIP_SINGBOX_EXPLICIT="${SKIP_SINGBOX:+1}"
SKIP_SINGBOX="${SKIP_SINGBOX:-0}"
NONINTERACTIVE="${MAM_NONINTERACTIVE:-0}"
MODE="native"
UNINSTALL=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --uninstall) UNINSTALL=1 ;;
    --docker) MODE="docker" ;;
    -y|--yes) NONINTERACTIVE=1 ;;
    --port=*) MAM_PORT="${1#*=}"; MAM_PORT_EXPLICIT=1 ;;
    --port) shift; MAM_PORT="${1:-80}"; MAM_PORT_EXPLICIT=1 ;;
    --dns-port=*) MOSDNS_PORT="${1#*=}"; MOSDNS_PORT_EXPLICIT=1 ;;
    --dns-port) shift; MOSDNS_PORT="${1:-53}"; MOSDNS_PORT_EXPLICIT=1 ;;
    --mosdns-api-port=*) MOSDNS_API_PORT="${1#*=}" ;;
    --mosdns-api-port) shift; MOSDNS_API_PORT="${1:-9099}" ;;
    --mihomo-api-port=*) MIHOMO_API_PORT="${1#*=}" ;;
    --mihomo-api-port) shift; MIHOMO_API_PORT="${1:-9090}" ;;
    --mixed-port=*) MIHOMO_MIXED_PORT="${1#*=}" ;;
    --mixed-port) shift; MIHOMO_MIXED_PORT="${1:-7890}" ;;
    --version=*) MAM_VERSION="${1#*=}" ;;
    --version) shift; MAM_VERSION="${1:-latest}" ;;
    --gh-proxy=*) GH_PROXY="${1#*=}" ;;
    --gh-proxy) shift; GH_PROXY="${1:-}" ;;
  esac
  shift || true
done

if [[ "$(id -u)" -ne 0 ]]; then
  echo "❌ 请使用 root 权限运行，例如:" >&2
  echo "   curl -fsSL https://raw.githubusercontent.com/${REPO}/main/install.sh | sudo bash" >&2
  exit 1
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

# 官方 Ed25519 发布公钥（与 release_pubkey.go 一致），用于校验 SHA256SUMS.txt.sig 防镜像劫持
MAM_RELEASE_PUBKEY_B64="zrvkSZdLzrJ7NbXvStDdT1pRCcI0MEBduSjFwfaDxQE="

# Pinned upstream cores (mirror of cores.lock; CI refuses drift). Cores are
# normally taken from the signature-verified release tarball; these pins are
# the fail-closed fallback and the trust anchor GH_PROXY cannot substitute.
MOSDNS_VERSION=v5.3.4
MOSDNS_AMD64_SHA256=3abcc73080789eb1ccca78dab5049b85ac1e9b8f865ab60158a527b77cd72e85
MOSDNS_ARM64_SHA256=82d80a1a21606fca0bc6b65ac6f90d30cff6bb4a19a6ab6a246cf247dbb78bc0
MIHOMO_VERSION=v1.19.36
MIHOMO_AMD64_SHA256=fd5dffb1d8b3a9428fc63b42dc31c7620165cb46a76e0fe313eb1d41ef4d0f69
MIHOMO_ARM64_SHA256=8ded8c0519e8c10cecdc0e41f1317e798c47947f7337c91a562600ab3ce60925
SINGBOX_VERSION=v1.14.12
SINGBOX_AMD64_SHA256=46c37c49897680f296d2af2b142ddc02fce6f9db139ffbf51b61389f6c22be2a
SINGBOX_ARM64_SHA256=7dcf7445d816d8a0069255625a70836bb1ff5750c7422d8a13ce74c0a3a19ff6
GEOIP_SHA256=6e9acfd264b5549e3fd39063150143b22d52f9209002c08c4cb9634ddd211b4c
# Anti-downgrade floor: a replayed old signed tarball below this is refused
# unless MAM_ALLOW_DOWNGRADE=1 is set explicitly.
INSTALL_SH_VERSION="v1.8.10"
MAM_VERSION_FLOOR="v1.8.10"

ver_lt() { # ver_lt A B -> true if A < B (vX.Y.Z)
  local a="${1#v}" b="${2#v}" i x y
  local IFS=.
  # shellcheck disable=SC2206
  local av=($a) bv=($b)
  for i in 0 1 2; do
    x="${av[$i]:-0}"; y="${bv[$i]:-0}"
    x="${x%%[^0-9]*}"; y="${y%%[^0-9]*}"
    [[ -n "$x" ]] || x=0; [[ -n "$y" ]] || y=0
    ((10#$x < 10#$y)) && return 0
    ((10#$x > 10#$y)) && return 1
  done
  return 1
}

guard_target_version() { # target installed_or_empty
  local target="$1" installed="${2:-}"
  if [[ ! "$target" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    echo "❌ 版本号格式无效: ${target}" >&2; exit 1
  fi
  if [[ "${MAM_ALLOW_DOWNGRADE:-0}" == "1" ]]; then return 0; fi
  if ver_lt "$target" "$MAM_VERSION_FLOOR"; then
    echo "❌ 目标版本 ${target} 低于本脚本下限 ${MAM_VERSION_FLOOR}，拒绝降级回放（如确需降级设 MAM_ALLOW_DOWNGRADE=1）" >&2; exit 1
  fi
  if [[ -n "$installed" ]] && ver_lt "$target" "$installed"; then
    echo "❌ 目标版本 ${target} 低于已装版本 ${installed}，拒绝降级（如确需降级设 MAM_ALLOW_DOWNGRADE=1）" >&2; exit 1
  fi
}

ensure_verify_tools() {
  if command -v openssl >/dev/null 2>&1 && command -v sha256sum >/dev/null 2>&1; then return 0; fi
  echo "  -> 补装验签工具 openssl/coreutils..."
  if command -v apt-get >/dev/null 2>&1; then
    DEBIAN_FRONTEND=noninteractive apt-get update -qq >/dev/null 2>&1 || true
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends openssl coreutils >/dev/null 2>&1 || true
  elif command -v dnf >/dev/null 2>&1; then dnf install -y -q openssl coreutils >/dev/null 2>&1 || true
  elif command -v yum >/dev/null 2>&1; then yum install -y -q openssl coreutils >/dev/null 2>&1 || true
  elif command -v apk >/dev/null 2>&1; then apk add --no-cache openssl coreutils >/dev/null 2>&1 || true
  fi
  if ! command -v openssl >/dev/null 2>&1 || ! command -v sha256sum >/dev/null 2>&1; then
    echo "❌ 缺少 openssl/sha256sum，无法验证发布签名，已中止" >&2; exit 1
  fi
}

fetch_pinned() { # url dest sha256
  curl -fsSL -o "$2" "$(gh_url "$1")"
  echo "$3  $2" | sha256sum -c - >/dev/null || {
    echo "❌ 下载文件 SHA-256 与钉版摘要不符: $1" >&2; exit 1; }
}

verify_release_tarball() {
  local base_dl="$1" tar_name="$2" tmp_dir="$3"
  if ! curl -fsSL -o "${tmp_dir}/SHA256SUMS.txt" "$(gh_url "${base_dl}/SHA256SUMS.txt")"; then
    echo "❌ 下载 SHA256SUMS.txt 失败，已中止安装（拒绝跳过完整性校验）" >&2
    exit 1
  fi
  if ! curl -fsSL -o "${tmp_dir}/SHA256SUMS.txt.sig" "$(gh_url "${base_dl}/SHA256SUMS.txt.sig")"; then
    echo "❌ 下载 SHA256SUMS.txt.sig 签名失败，已中止安装（拒绝跳过签名校验）" >&2
    exit 1
  fi
  local sig_ok=0
  if command -v openssl >/dev/null 2>&1; then
    {
      printf '\x30\x2a\x30\x05\x06\x03\x2b\x65\x70\x03\x21\x00'
      printf '%s' "$MAM_RELEASE_PUBKEY_B64" | openssl base64 -d -A
    } | openssl base64 | awk 'BEGIN{print "-----BEGIN PUBLIC KEY-----"}{print}END{print "-----END PUBLIC KEY-----"}' > "${tmp_dir}/release-pub.pem"
    local ossl_err
    if ossl_err="$(openssl pkeyutl -verify -pubin -inkey "${tmp_dir}/release-pub.pem" -rawin -in "${tmp_dir}/SHA256SUMS.txt" -sigfile "${tmp_dir}/SHA256SUMS.txt.sig" 2>&1)"; then
      sig_ok=1
    elif echo "$ossl_err" | grep -qiE 'unknown option|rawin|not supported'; then
      # OpenSSL 1.1.1（如 OpenWrt 21.02 / Ubuntu 20.04）不支持 pkeyutl -rawin，回退至纯 Python3 标准库 RFC 8032 Ed25519 严格验签
      if command -v python3 >/dev/null 2>&1; then
        if python3 - "${tmp_dir}/SHA256SUMS.txt" "${tmp_dir}/SHA256SUMS.txt.sig" "$MAM_RELEASE_PUBKEY_B64" << 'PYEOF'
import sys, base64, hashlib
p = (1 << 255) - 19
d = (-121665 * pow(121666, p - 2, p)) % p
I = pow(2, (p - 1) // 4, p)
def xrec(y):
    xx = (y * y - 1) * pow(d * y * y + 1, p - 2, p) % p
    x = pow(xx, (p + 3) // 8, p)
    if (x * x - xx) % p != 0: x = (x * I) % p
    if (x * x - xx) % p != 0: raise ValueError("bad pt")
    return p - x if (x & 1) else x
By = (4 * pow(5, p - 2, p)) % p
B = (xrec(By), By, 1, (xrec(By) * By) % p)
def add(P, Q):
    X1, Y1, Z1, T1 = P; X2, Y2, Z2, T2 = Q
    A, B_ = ((Y1 - X1) * (Y2 - X2)) % p, ((Y1 + X1) * (Y2 + X2)) % p
    C, D = (2 * d * T1 * T2) % p, (2 * Z1 * Z2) % p
    E, F, G, H = (B_ - A) % p, (D - C) % p, (D + C) % p, (B_ + A) % p
    return ((E * F) % p, (G * H) % p, (F * G) % p, (E * H) % p)
def mul(P, e):
    R, Q = (0, 1, 1, 0), P
    while e > 0:
        if e & 1: R = add(R, Q)
        Q = add(Q, Q); e >>= 1
    return R
def dec(b):
    y = int.from_bytes(b, "little"); s = (y >> 255) & 1; y &= (1 << 255) - 1
    if y >= p: raise ValueError("y>=p")
    x = xrec(y)
    if (x & 1) != s: x = p - x
    return (x, y, 1, (x * y) % p)
def enc(P):
    zi = pow(P[2], p - 2, p)
    return (((P[1] * zi) % p) | ((((P[0] * zi) % p) & 1) << 255)).to_bytes(32, "little")
msg, sig, pub = open(sys.argv[1], "rb").read(), open(sys.argv[2], "rb").read(), base64.b64decode(sys.argv[3])
L = (1 << 252) + 27742317777372353535851937790883648493
assert len(sig) == 64 and len(pub) == 32
Rb, S = sig[:32], int.from_bytes(sig[32:], "little")
assert S < L
A, R = dec(pub), dec(Rb)
k = int.from_bytes(hashlib.sha512(Rb + pub + msg).digest(), "little") % L
assert enc(mul(B, S)) == enc(add(R, mul(A, k)))
PYEOF
        then
          sig_ok=1
        fi
      else
        echo "❌ 当前系统 OpenSSL 版本过旧（不支持 pkeyutl -rawin）且缺少 python3，无法验证 Ed25519 签名" >&2
        exit 1
      fi
    fi
  elif command -v python3 >/dev/null 2>&1; then
    echo "❌ 缺少 openssl，无法验证官方 Ed25519 发布签名，已中止安装" >&2
    exit 1
  else
    echo "❌ 缺少 openssl，无法验证官方 Ed25519 发布签名，已中止安装" >&2
    exit 1
  fi
  if [[ "$sig_ok" != "1" ]]; then
    echo "❌ SHA256SUMS.txt.sig 官方 Ed25519 签名校验失败，文件可能被镜像篡改，已中止安装" >&2
    exit 1
  fi
  local exp_sha
  exp_sha="$(awk -v f="${tar_name}" '{gsub(/\r$/, ""); sub(/^\*/, "", $2); if ($2==f) {print $1; exit}}' "${tmp_dir}/SHA256SUMS.txt")"
  if [[ -z "$exp_sha" ]]; then
    echo "❌ SHA256SUMS.txt 中未找到 ${tar_name} 的校验摘要，已中止安装" >&2
    exit 1
  fi
  (cd "$tmp_dir" && echo "${exp_sha}  ${tar_name}" | sha256sum -c -) || {
    echo "❌ ${tar_name} SHA-256 校验失败，文件可能被篡改或下载损坏" >&2
    exit 1
  }
  echo "  -> Ed25519 签名与 SHA-256 校验通过"
}

# 兼容 BusyBox / OpenWrt（无 GNU install 命令）
install_bin() {
  local src="$1" dst="$2"
  mkdir -p "$(dirname "$dst")"
  cp -f "$src" "$dst"
  chmod 0755 "$dst"
}

# 使用 github.com/<repo>/releases/latest 的 302 跳转拿最新 tag，彻底免疫 api.github.com 403 限流
get_latest_tag() {
  local repo="$1"
  local url eff tag
  url="$(gh_url "https://github.com/${repo}/releases/latest")"
  eff="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "$url" 2>/dev/null || true)"
  tag="${eff##*/}"
  if [[ -z "$tag" || "$tag" == "latest" || "$tag" == "releases" ]]; then
    # 兜底尝试 GitHub API
    tag="$(curl -fsSL "https://api.github.com/repos/${repo}/releases/latest" 2>/dev/null | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1 || true)"
  fi
  echo "$tag"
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

detect_platform() {
  local virt=""
  if command -v systemd-detect-virt >/dev/null 2>&1; then
    virt="$(systemd-detect-virt 2>/dev/null || true)"
  fi
  if [[ -f /.dockerenv ]] || grep -qaE 'docker|containerd' /proc/1/cgroup 2>/dev/null || [[ "$virt" == "docker" ]]; then
    echo "docker-container"
  elif [[ "$virt" == "lxc" ]] || grep -qa 'container=lxc' /proc/1/environ 2>/dev/null || grep -qa '/lxc/' /proc/1/cgroup 2>/dev/null; then
    echo "pve-lxc"
  elif [[ "$virt" == "kvm" || "$virt" == "qemu" ]]; then
    echo "kvm-vm"
  elif [[ "$virt" == "vmware" || "$virt" == "microsoft" || "$virt" == "xen" ]]; then
    echo "vm-${virt}"
  else
    echo "bare-metal"
  fi
}

platform_label() {
  case "$1" in
    docker-container) echo "Docker 容器内部 (Container)" ;;
    pve-lxc)          echo "PVE / Linux LXC 容器" ;;
    kvm-vm)           echo "KVM / QEMU 虚拟机" ;;
    vm-*)             echo "虚拟机 (${1#vm-})" ;;
    bare-metal)       echo "物理机 (Bare-Metal)" ;;
    *)                echo "$1" ;;
  esac
}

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

ARCH="$(detect_arch)"
PLATFORM="$(detect_platform)"
PLAT_LABEL="$(platform_label "$PLATFORM")"
TMP_DIR="$(mktemp -d /tmp/mam-install.XXXXXX)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "=============================================================="
echo "  m@m Gateway 一键在线安装 / 无损升级"
echo "  探测环境: ${PLAT_LABEL} | 架构: linux/${ARCH} | 模式: ${MODE}"
echo "  核心栈  : MosDNS v5 + Mihomo + sing-box + m@m Panel"
echo "  官方仓库: https://github.com/${REPO}"
echo "=============================================================="

# TUN 设备检查与 LXC 精准提示
if [[ ! -c /dev/net/tun ]]; then
  echo "⚠️ 警告: 当前未检测到 /dev/net/tun 设备，透明代理 TUN 模式将无法启动！"
  if [[ "$PLATFORM" == "pve-lxc" ]]; then
    echo "   请在 PVE 宿主机 /etc/pve/lxc/<CTID>.conf 中追加以下两行后重启容器："
    echo "     lxc.cgroup2.devices.allow: c 10:200 rwm"
    echo "     lxc.mount.entry: /dev/net/tun dev/net/tun none bind,create=file"
  fi
fi

# 检测本机 TCP/UDP 端口是否已被占用（兼容 BusyBox 且避免 pipefail 下 grep -q 触发 SIGPIPE）
port_in_use() {
  local p="$1" out=""
  if command -v ss >/dev/null 2>&1; then
    out="$(ss -tuln 2>/dev/null || true)"
    printf '%s\n' "$out" | grep -E "[:.]${p}( |$)" >/dev/null 2>&1 && return 0
  elif command -v netstat >/dev/null 2>&1; then
    out="$(netstat -tuln 2>/dev/null || true)"
    printf '%s\n' "$out" | grep -E "[:.]${p}( |$)" >/dev/null 2>&1 && return 0
  else
    local hex
    hex="$(printf '%04X' "$p")"
    grep -iE "^[ ]*[0-9]+:[ ]+[0-9A-F]+:${hex}[ ]+" /proc/net/tcp /proc/net/tcp6 /proc/net/udp /proc/net/udp6 >/dev/null 2>&1 && return 0
  fi
  return 1
}

# 读取交互输入（兼容 curl | bash 管道模式，经由 /dev/tty 读取）
prompt_tty() {
  local prompt="$1" default="$2" ans=""
  if [[ "$NONINTERACTIVE" == "1" ]] || [[ ! -r /dev/tty ]]; then
    echo "$default"
    return 0
  fi
  printf "%s" "$prompt" > /dev/tty
  IFS= read -r ans < /dev/tty || true
  ans="$(printf '%s' "$ans" | tr -d '\r' | sed 's/^[[:space:]]*//;s/[[:space:]]*$//')"
  echo "${ans:-$default}"
}

DEFER_MOVE_DNSMASQ=0
DNSMASQ_CHANGED=0

apply_deferred_dnsmasq_migration() {
  if [[ "${DEFER_MOVE_DNSMASQ:-0}" == "1" ]]; then
    local lan_ip
    lan_ip="$(uci -q get network.lan.ipaddr 2>/dev/null | cut -d/ -f1 || true)"
    echo "--------------------------------------------------------------"
    echo "  🔄 [系统变更] OpenWrt dnsmasq 端口迁移: :53 -> :5353"
    echo "     执行: uci set dhcp.@dnsmasq[0].port='5353'"
    uci set dhcp.@dnsmasq[0].port='5353'
    if [[ -n "$lan_ip" ]]; then
      echo "     执行: uci add_list dhcp.lan.dhcp_option='6,${lan_ip}'（确保 DHCP 仍下发本机 MosDNS 为客户端 DNS）"
      uci -q del_list dhcp.lan.dhcp_option="6,${lan_ip}" 2>/dev/null || true
      uci add_list dhcp.lan.dhcp_option="6,${lan_ip}"
    fi
    uci commit dhcp
    /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
    # 防止容器停机/重建时 OpenWrt 宿主机自身断 DNS（保留 127.0.0.1 首位，追加 223.5.5.5 兜底）
    if [[ -f /etc/resolv.conf ]] && ! grep -q '^nameserver[[:space:]]\+223\.5\.5\.5' /etc/resolv.conf 2>/dev/null; then
      printf '\nnameserver 223.5.5.5\n' >> /etc/resolv.conf
      echo "     执行: /etc/resolv.conf 追加备选 nameserver 223.5.5.5（防止容器停机时宿主机断 DNS）"
    fi
    DNSMASQ_CHANGED=1
    echo "     ✅ 已完成迁移，:53 已释放给 MosDNS（还原命令: uci delete dhcp.@dnsmasq[0].port && uci commit dhcp && /etc/init.d/dnsmasq restart）"
    echo "--------------------------------------------------------------"
  fi
}

apply_openwrt_host_tuning() {
  [[ -f /etc/openwrt_release ]] || return 0
  echo "🔧 [OpenWrt 底层优化] 配置宿主机内核网络参数与防火墙 utun/IPv6 PMTU 规则..."
  mkdir -p /etc/sysctl.d
  local cc_line=""
  if grep -qw bbr /proc/sys/net/ipv4/tcp_available_congestion_control 2>/dev/null; then
    cc_line="net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr"
  fi
  cat > /etc/sysctl.d/99-mam-gateway.conf <<SYSCTL
# m@m Gateway OpenWrt host tuning (BBR / Socket Buffer / IPv6 RA & PMTU)
net.ipv4.ip_forward = 1
net.ipv6.conf.all.forwarding = 1
net.ipv6.conf.all.accept_ra = 2
net.ipv6.conf.default.accept_ra = 2
net.ipv4.tcp_mtu_probing = 1
net.core.rmem_max = 33554432
net.core.wmem_max = 33554432
net.core.rmem_default = 1048576
net.core.wmem_default = 1048576
net.ipv4.tcp_rmem = 4096 1048576 33554432
net.ipv4.tcp_wmem = 4096 1048576 33554432
${cc_line}
SYSCTL
  sysctl -p /etc/sysctl.d/99-mam-gateway.conf >/dev/null 2>&1 || true
  local wan_if
  wan_if="$(ip -4 route show default 2>/dev/null | awk '{print $5; exit}')"
  [[ -n "${wan_if:-}" ]] && sysctl -w "net.ipv6.conf.${wan_if}.accept_ra=2" >/dev/null 2>&1 || true

  # 持久化 utun 转发与 IPv4/IPv6 TCPMSS PMTU Clamping + ICMPv6 Packet-Too-Big 放行到 /etc/firewall.user
  if [[ -f /etc/firewall.user ]] && ! grep -q '# m@m-gateway utun & PMTU' /etc/firewall.user 2>/dev/null; then
    cat >> /etc/firewall.user <<'FWUSER'

# m@m-gateway utun & PMTU
iptables -C FORWARD -o utun -j ACCEPT 2>/dev/null || iptables -I FORWARD 1 -o utun -j ACCEPT
iptables -C FORWARD -i utun -j ACCEPT 2>/dev/null || iptables -I FORWARD 1 -i utun -j ACCEPT
ip6tables -C FORWARD -o utun -j ACCEPT 2>/dev/null || ip6tables -I FORWARD 1 -o utun -j ACCEPT
ip6tables -C FORWARD -i utun -j ACCEPT 2>/dev/null || ip6tables -I FORWARD 1 -i utun -j ACCEPT
iptables -t mangle -C FORWARD -o utun -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null || \
  iptables -t mangle -A FORWARD -o utun -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu
iptables -t mangle -C FORWARD -i utun -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null || \
  iptables -t mangle -A FORWARD -i utun -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu
ip6tables -t mangle -C FORWARD -o utun -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null || \
  ip6tables -t mangle -A FORWARD -o utun -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu
ip6tables -t mangle -C FORWARD -i utun -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu 2>/dev/null || \
  ip6tables -t mangle -A FORWARD -i utun -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu
ip6tables -C FORWARD -p icmpv6 --icmpv6-type packet-too-big -j ACCEPT 2>/dev/null || \
  ip6tables -I FORWARD 1 -p icmpv6 --icmpv6-type packet-too-big -j ACCEPT
FWUSER
  fi
  sh /etc/firewall.user >/dev/null 2>&1 || true
  echo "   ✅ 已应用 BBR/fq/32MB 缓冲、IPv6 accept_ra=2 / tcp_mtu_probing=1 与 utun PMTU 防火墙持久化"
}

configure_ports_and_dnsmasq() {
  local has_tty=0
  [[ "$NONINTERACTIVE" != "1" && -r /dev/tty ]] && has_tty=1

  # 1. 检测 OpenWrt dnsmasq 占用 :53 端口（此处仅记录选项，延后至下载构建完成、启动前再切换，避免安装中途断 DNS）
  if [[ -f /etc/openwrt_release ]] && command -v uci >/dev/null 2>&1 && [[ -x /etc/init.d/dnsmasq ]]; then
    local dm_port
    dm_port="$(uci -q get dhcp.@dnsmasq[0].port 2>/dev/null || true)"
    if [[ -z "$dm_port" || "$dm_port" == "53" ]]; then
      echo ""
      echo "⚠️ 检测到 OpenWrt 自带 dnsmasq 当前占用 :53 端口（与 MosDNS 默认端口冲突）。"
      local move_ans="N"
      if [[ "$has_tty" == "1" ]]; then
        move_ans="$(prompt_tty "   是否安装完成后自动将 OpenWrt dnsmasq 改至 5353 以释放 :53 给 MosDNS？[y/N]（默认 N，回车跳过）: " "N")"
      fi
      case "$move_ans" in
        [yY]|[yY][eE][sS])
          DEFER_MOVE_DNSMASQ=1
          echo "   ✅ 已记录：将在下载与镜像构建完成后再切换 dnsmasq 至 :5353（避免安装中途断网）。"
          ;;
        *)
          echo "   -> 已保留 OpenWrt dnsmasq 在 :53（MosDNS 默认推荐端口将调整为 :5353）。"
          [[ "${MOSDNS_PORT_EXPLICIT:-0}" != "1" ]] && MOSDNS_PORT="5353"
          ;;
      esac
    fi
  fi

  # 2. 检测 :80 是否被占用（如 OpenWrt uhttpd/LuCI）
  local web_hint=""
  if [[ "${MAM_PORT_EXPLICIT:-0}" != "1" ]] && port_in_use 80; then
    MAM_PORT="8080"
    web_hint="（检测到 :80 已被占用，自动推荐 8080）"
  fi

  # 3. 交互式确认关键端口（回车全部采用默认值）
  if [[ "$has_tty" == "1" ]]; then
    echo ""
    echo "🔧 关键端口配置（直接回车使用默认值）："
    MAM_PORT="$(prompt_tty "   1) Web 控制台端口 [默认 ${MAM_PORT}]${web_hint}: " "${MAM_PORT}")"
    MOSDNS_PORT="$(prompt_tty "   2) MosDNS DNS 监听端口 [默认 ${MOSDNS_PORT}]: " "${MOSDNS_PORT}")"
    local adv_ans
    adv_ans="$(prompt_tty "   3) 是否自定义内部端口（MosDNS API:${MOSDNS_API_PORT} / Mihomo API:${MIHOMO_API_PORT} / 代理混合口:${MIHOMO_MIXED_PORT}）？[y/N]（默认 N，回车跳过）: " "N")"
    case "$adv_ans" in
      [yY]|[yY][eE][sS])
        MOSDNS_API_PORT="$(prompt_tty "      - MosDNS API 端口 [默认 ${MOSDNS_API_PORT}]: " "${MOSDNS_API_PORT}")"
        MIHOMO_API_PORT="$(prompt_tty "      - Mihomo API 端口 [默认 ${MIHOMO_API_PORT}]: " "${MIHOMO_API_PORT}")"
        MIHOMO_MIXED_PORT="$(prompt_tty "      - Mihomo 混合代理端口 [默认 ${MIHOMO_MIXED_PORT}]: " "${MIHOMO_MIXED_PORT}")"
        ;;
    esac
  fi

  echo "📌 本次生效端口: Web=:${MAM_PORT} | MosDNS=:${MOSDNS_PORT} (API:${MOSDNS_API_PORT}) | Mihomo API=:${MIHOMO_API_PORT} | Mixed=:${MIHOMO_MIXED_PORT}"
  echo ""
}

configure_ports_and_dnsmasq

# ======================== Docker 一键部署模式 (--docker) ========================
if [[ "$MODE" == "docker" ]]; then
  if ! command -v docker >/dev/null 2>&1; then
    echo "❌ 未检测到 docker 命令，请先安装 Docker Engine 后重试。" >&2
    exit 1
  fi
  DOCKER_DIR="${MAM_DOCKER_DIR:-/opt/mam-gateway-docker}"
  echo "[Docker 1/4] 准备部署目录: ${DOCKER_DIR}"
  mkdir -p "${DOCKER_DIR}/docker" "${DOCKER_DIR}/dist" "${DOCKER_DIR}/cores/linux-${ARCH}" "${DOCKER_DIR}/rules"
  mkdir -p "${DOCKER_DIR}/data/mosdns" "${DOCKER_DIR}/data/mihomo" "${DOCKER_DIR}/data/sing-box" "${DOCKER_DIR}/data/wireguard" "${DOCKER_DIR}/data/mam"

  ensure_verify_tools
  echo "[Docker 2/4] 拉取签名校验的发布包（面板+三核心+规则+docker 文件同包）(${ARCH})..."
  if [[ "$MAM_VERSION" == "latest" ]]; then
    MAM_VERSION="$(get_latest_tag "$REPO")"
  fi
  [[ -n "$MAM_VERSION" ]] || { echo "❌ 获取最新版本号失败" >&2; exit 1; }
  INSTALLED_VER=""
  if [[ -x "${DOCKER_DIR}/dist/mam-panel-linux-${ARCH}" ]]; then
    INSTALLED_VER="$("${DOCKER_DIR}/dist/mam-panel-linux-${ARCH}" --version 2>/dev/null | awk '{print $NF}')" || true
  fi
  guard_target_version "$MAM_VERSION" "$INSTALLED_VER"
  PANEL_TAR="mam-gateway-${MAM_VERSION}-linux-${ARCH}.tar.gz"
  BASE_DL="https://github.com/${REPO}/releases/download/${MAM_VERSION}"
  curl -fsSL -o "${TMP_DIR}/${PANEL_TAR}" "$(gh_url "${BASE_DL}/${PANEL_TAR}")"
  verify_release_tarball "$BASE_DL" "$PANEL_TAR" "$TMP_DIR"
  mkdir -p "${TMP_DIR}/panel-ext"
  tar -xzf "${TMP_DIR}/${PANEL_TAR}" -C "${TMP_DIR}/panel-ext"
  PKG_TOP="$(find "${TMP_DIR}/panel-ext" -mindepth 1 -maxdepth 1 -type d -name 'mam-gateway-*' | head -n 1)"
  [[ -n "$PKG_TOP" && -x "${PKG_TOP}/bin/mam-panel" ]] || { echo "❌ 解压包结构异常，未找到 bin/mam-panel" >&2; exit 1; }
  NEW_VER="$("${PKG_TOP}/bin/mam-panel" --version 2>/dev/null | awk '{print $NF}')"
  if [[ "$NEW_VER" != "$MAM_VERSION" ]]; then
    echo "❌ 包内面板版本 ${NEW_VER:-未知} 与目标 ${MAM_VERSION} 不符，拒绝安装" >&2; exit 1
  fi
  install_bin "${PKG_TOP}/bin/mam-panel" "${DOCKER_DIR}/dist/mam-panel-linux-${ARCH}"
  for core in mosdns mihomo sing-box; do
    if [[ "$core" == "sing-box" && "$SKIP_SINGBOX" == "1" ]]; then continue; fi
    [[ -x "${PKG_TOP}/bin/${core}" ]] || { echo "❌ 发布包缺少核心 ${core}" >&2; exit 1; }
    install_bin "${PKG_TOP}/bin/${core}" "${DOCKER_DIR}/cores/linux-${ARCH}/${core}"
  done
  for f in Dockerfile docker-compose.yml entrypoint.sh systemctl journalctl mihomo-default.yaml; do
    cp -f "${PKG_TOP}/docker/${f}" "${DOCKER_DIR}/docker/${f}"
  done
  chmod +x "${DOCKER_DIR}/docker/entrypoint.sh" "${DOCKER_DIR}/docker/systemctl" "${DOCKER_DIR}/docker/journalctl"
  for f in geosite_cn.txt geosite_non_cn.txt apple_cn.txt microsoft_cn.txt google_cn.txt ad_block.txt geoip_cn.txt; do
    cp -f "${PKG_TOP}/rules/${f}" "${DOCKER_DIR}/rules/${f}"
  done
  if [[ ! -s "${DOCKER_DIR}/data/mihomo/geoip.metadb" ]]; then
    cp -f "${PKG_TOP}/rules/geoip.metadb" "${DOCKER_DIR}/data/mihomo/geoip.metadb"
  fi

  echo "[Docker 3/4] 构建本地镜像 mam-gateway:latest..."
  if ! docker image inspect alpine:3.21 >/dev/null 2>&1; then
    echo "  -> 拉取基础镜像 alpine:3.21..."
    if ! docker pull alpine:3.21 >/dev/null 2>&1; then
      echo "  ⚠️ Docker Hub 直连受限，自动尝试国内镜像源拉取 alpine:3.21..."
      ALPINE_OK=0
      for mirror in \
        "docker.m.daocloud.io/library/alpine:3.21" \
        "docker.1ms.run/library/alpine:3.21" \
        "swr.cn-north-4.myhuaweicloud.com/ddn-k8s/docker.io/library/alpine:3.21"; do
        if docker pull "$mirror" >/dev/null 2>&1; then
          docker tag "$mirror" alpine:3.21
          docker rmi "$mirror" >/dev/null 2>&1 || true
          echo "  ✅ 已通过镜像源 (${mirror%%/*}) 拉取 alpine:3.21"
          ALPINE_OK=1
          break
        fi
      done
      if [[ "$ALPINE_OK" != "1" ]]; then
        echo "❌ 拉取 alpine:3.21 失败，请为 Docker 配置镜像加速器或代理后重试。" >&2
        exit 1
      fi
    fi
  fi
  docker build --network host --build-arg "TARGETARCH=${ARCH}" -f "${DOCKER_DIR}/docker/Dockerfile" -t mam-gateway:latest "${DOCKER_DIR}"

  echo "[Docker 4/4] 启动 Docker Compose 服务 (Web :${MAM_PORT} / DNS :${MOSDNS_PORT})..."
  apply_deferred_dnsmasq_migration
  apply_openwrt_host_tuning
  COMPOSE_FILE="${DOCKER_DIR}/docker-compose.yml"
  cp -f "${DOCKER_DIR}/docker/docker-compose.yml" "$COMPOSE_FILE"
  sed -i "s/MAM_PORT=80/MAM_PORT=${MAM_PORT}/g" "$COMPOSE_FILE"
  sed -i "s/MOSDNS_PORT=53/MOSDNS_PORT=${MOSDNS_PORT}/g" "$COMPOSE_FILE"
  sed -i "s/MOSDNS_API_PORT=9099/MOSDNS_API_PORT=${MOSDNS_API_PORT}/g" "$COMPOSE_FILE"
  sed -i "s/MIHOMO_API_PORT=9090/MIHOMO_API_PORT=${MIHOMO_API_PORT}/g" "$COMPOSE_FILE"
  sed -i "s/MIHOMO_MIXED_PORT=7890/MIHOMO_MIXED_PORT=${MIHOMO_MIXED_PORT}/g" "$COMPOSE_FILE"
  if docker compose version >/dev/null 2>&1; then
    (cd "${DOCKER_DIR}" && docker compose up -d)
  elif command -v docker-compose >/dev/null 2>&1; then
    if ! grep -q '^version:' "$COMPOSE_FILE"; then
      sed -i '1i version: "3.8"' "$COMPOSE_FILE"
    fi
    (cd "${DOCKER_DIR}" && docker-compose up -d)
  else
    echo "❌ 未检测到 docker compose 或 docker-compose 命令，请先安装后重试。" >&2
    exit 1
  fi
  LOCAL_IP="$(ip -4 route get 223.5.5.5 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src") {print $(i+1); exit}}' || echo '127.0.0.1')"
  # 触发首次 /api/auth/status 懒生成并直接读取首次开箱引导码
  BOOT_TOKEN=""
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    curl -fsS "http://127.0.0.1:${MAM_PORT}/api/mam/auth/status" >/dev/null 2>&1 || true
    if [[ -s "${DOCKER_DIR}/data/mam/.bootstrap-token" ]]; then
      BOOT_TOKEN="$(tr -d ' \t\r\n' < "${DOCKER_DIR}/data/mam/.bootstrap-token" 2>/dev/null || true)"
      [[ -n "$BOOT_TOKEN" ]] && break
    fi
    [[ -f "${DOCKER_DIR}/data/mam/auth.json" ]] && break
    sleep 1
  done
  HEALTH="$(curl -fsS "http://127.0.0.1:${MAM_PORT}/api/mam/healthz" 2>/dev/null || true)"
  SVC_SUMMARY=""
  for svc in mosdns mihomo mam-ecmp mam-panel; do
    if docker exec mam-gateway systemctl is-active --quiet "${svc}.service" 2>/dev/null; then
      SVC_SUMMARY="${SVC_SUMMARY} ${svc}:✅"
    else
      SVC_SUMMARY="${SVC_SUMMARY} ${svc}:⚠️"
    fi
  done
  echo "=============================================================="
  echo "  ✅ m@m Gateway ${MAM_VERSION} Docker 版部署完成！"
  echo "  🌐 面板地址: http://${LOCAL_IP}$([[ "$MAM_PORT" != "80" ]] && echo ":${MAM_PORT}")/"
  echo "  🩺 健康探活: ${HEALTH:-starting}"
  echo "  🚀 服务状态:${SVC_SUMMARY}"
  echo "  📋 本次变更:"
  if [[ "${DNSMASQ_CHANGED:-0}" == "1" ]]; then
    echo "     - OpenWrt dnsmasq 端口: :53 -> :5353（已释放 :53 给 MosDNS）"
  else
    echo "     - 宿主机 DNS: 未修改"
  fi
  echo "     - 生效端口: Web=:${MAM_PORT} | MosDNS=:${MOSDNS_PORT} (API:${MOSDNS_API_PORT}) | Mihomo API=:${MIHOMO_API_PORT} | Mixed=:${MIHOMO_MIXED_PORT}"
  echo "     - 配置文件: ${COMPOSE_FILE}"
  echo "     - 数据目录: ${DOCKER_DIR}/data/"
  if [[ -n "$BOOT_TOKEN" ]]; then
    echo "  🔑 首次开箱引导码: ${BOOT_TOKEN}"
  elif [[ -f "${DOCKER_DIR}/data/mam/auth.json" ]]; then
    echo "  🔐 已检测到现有账号配置，请直接使用原密码登录"
  else
    echo "  🔑 首次开箱引导码: 正在生成，可稍后运行 docker exec mam-gateway cat /etc/mam/.bootstrap-token"
  fi
  echo "=============================================================="
  exit 0
fi

# ======================== 原生宿主机模式 (LXC / KVM / 物理机) ========================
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
  MAM_VERSION="$(get_latest_tag "$REPO")"
  if [[ -z "$MAM_VERSION" ]]; then
    echo "❌ 无法获取最新 Release 版本号，请检查网络或通过 GH_PROXY / HTTPS_PROXY 重试" >&2
    exit 1
  fi
fi
INSTALLED_VER=""
if [[ -x /usr/local/bin/mam-panel ]]; then
  INSTALLED_VER="$(/usr/local/bin/mam-panel --version 2>/dev/null | awk '{print $NF}')" || true
fi
guard_target_version "$MAM_VERSION" "$INSTALLED_VER"
echo "  -> 目标版本: ${MAM_VERSION} (${ARCH})"
PANEL_TAR="mam-gateway-${MAM_VERSION}-linux-${ARCH}.tar.gz"
BASE_DL="https://github.com/${REPO}/releases/download/${MAM_VERSION}"
curl -fsSL -o "${TMP_DIR}/${PANEL_TAR}" "$(gh_url "${BASE_DL}/${PANEL_TAR}")"
verify_release_tarball "$BASE_DL" "$PANEL_TAR" "$TMP_DIR"
mkdir -p "${TMP_DIR}/panel-ext"
tar -xzf "${TMP_DIR}/${PANEL_TAR}" -C "${TMP_DIR}/panel-ext"
PKG_TOP="$(find "${TMP_DIR}/panel-ext" -mindepth 1 -maxdepth 1 -type d -name 'mam-gateway-*' | head -n 1)"
[[ -n "$PKG_TOP" && -x "${PKG_TOP}/bin/mam-panel" ]] || { echo "❌ 解压包结构异常，未找到 bin/mam-panel" >&2; exit 1; }
PANEL_BIN="${PKG_TOP}/bin/mam-panel"
NEW_VER="$("$PANEL_BIN" --version 2>/dev/null | awk '{print $NF}')"
if [[ "$NEW_VER" != "$MAM_VERSION" ]]; then
  echo "❌ 包内面板版本 ${NEW_VER:-未知} 与目标 ${MAM_VERSION} 不符，拒绝安装" >&2; exit 1
fi
chmod 0755 "$PANEL_BIN"
mv -f "$PANEL_BIN" /usr/local/bin/mam-panel
echo "  -> 已安装: $(/usr/local/bin/mam-panel --version)"

echo "[4/7] 按需安装核心引擎（取自已验签发布包，已安装则无损保留）..."
for core in mosdns mihomo sing-box; do
  if [[ "$core" == "sing-box" && "$SKIP_SINGBOX" == "1" ]]; then continue; fi
  if [[ ! -x "/usr/local/bin/${core}" ]]; then
    [[ -x "${PKG_TOP}/bin/${core}" ]] || { echo "❌ 发布包缺少核心 ${core}" >&2; exit 1; }
    echo "  -> 安装 ${core}（发布包内钉版核心）"
    install_bin "${PKG_TOP}/bin/${core}" "/usr/local/bin/${core}"
  fi
done

echo "[5/7] 初始化默认配置与离线规则集（绝不覆盖已有配置）..."
mkdir -p /etc/mosdns/rules /etc/mihomo/rules /etc/sing-box /etc/wireguard /etc/mam /var/lib/mam /var/lib/ldm/snapshots
for f in direct_domains.txt proxy_domains.txt realip_domains.txt block_domains.txt pcdn_domains.txt hosts.txt; do
  [[ -f "/etc/mosdns/rules/$f" ]] || touch "/etc/mosdns/rules/$f"
done
for f in custom-direct.yaml custom-proxy.yaml cf-auto-direct.yaml; do
  [[ -f "/etc/mihomo/rules/$f" ]] || printf 'payload: []\n' > "/etc/mihomo/rules/$f"
done

for f in geosite_cn.txt geosite_non_cn.txt apple_cn.txt microsoft_cn.txt google_cn.txt ad_block.txt geoip_cn.txt; do
  if [[ ! -s "/etc/mosdns/rules/$f" ]]; then
    cp -f "${PKG_TOP}/rules/$f" "/etc/mosdns/rules/$f" || touch "/etc/mosdns/rules/$f"
  fi
done
if [[ ! -s /etc/mihomo/geoip.metadb && -s "${PKG_TOP}/rules/geoip.metadb" ]]; then
  cp -f "${PKG_TOP}/rules/geoip.metadb" /etc/mihomo/geoip.metadb
fi
if [[ ! -f /etc/mihomo/config.yaml ]]; then
  cp -f "${PKG_TOP}/docker/mihomo-default.yaml" /etc/mihomo/config.yaml
  if ! grep -q '^secret:' /etc/mihomo/config.yaml; then
    SECRET="$(openssl rand -hex 32 2>/dev/null || (head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n'))"
    printf '\nsecret: "%s"\n' "$SECRET" >> /etc/mihomo/config.yaml
  fi
  sed -i 's/^allow-lan:.*/allow-lan: false/' /etc/mihomo/config.yaml
  sed -i "s/^mixed-port:.*/mixed-port: ${MIHOMO_MIXED_PORT}/" /etc/mihomo/config.yaml
  sed -i "s|^external-controller:.*|external-controller: 127.0.0.1:${MIHOMO_API_PORT}|" /etc/mihomo/config.yaml
  chmod 0600 /etc/mihomo/config.yaml
fi

if [[ ! -f /etc/mosdns/config.yaml ]]; then
  cat > /etc/mosdns/config.yaml <<YAML
log:
  level: warn

api:
  http: "127.0.0.1:${MOSDNS_API_PORT}"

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
          socks5: "127.0.0.1:${MIHOMO_MIXED_PORT}"
          bootstrap: "223.5.5.5"
        - addr: "https://8.8.8.8/dns-query"
          socks5: "127.0.0.1:${MIHOMO_MIXED_PORT}"
          bootstrap: "223.5.5.5"
  - tag: forward_fakeip
    type: forward
    args:
      upstreams:
        - addr: "udp://127.0.0.1:7874"
  - tag: query_local
    type: sequence
    args:
      - exec: \$lazy_cache
      - matches: has_resp
        exec: accept
      - exec: \$forward_local
      - exec: accept
  - tag: query_foreign
    type: sequence
    args:
      - matches: qtype 28
        exec: reject 0
      - exec: \$forward_fakeip
      - matches: "!has_resp"
        exec: \$forward_remote
  - tag: main_sequence
    type: sequence
    args:
      - exec: metrics_collector main
      - exec: \$custom_hosts
      - matches: has_resp
        exec: accept
      - matches: qname \$block_domains
        exec: reject 3
      - matches: qname \$direct_domains
        exec: goto query_local
      - matches: qname \$proxy_domains
        exec: goto query_foreign
      - matches: qname \$geosite_cn
        exec: goto query_local
      - exec: goto query_foreign
  - tag: udp_server
    type: udp_server
    args:
      entry: main_sequence
      listen: ":${MOSDNS_PORT}"
  - tag: tcp_server
    type: tcp_server
    args:
      entry: main_sequence
      listen: ":${MOSDNS_PORT}"
YAML
fi

echo "[6/7] 写入内核转发参数与 systemd 服务单元..."
mkdir -p /etc/sysctl.d /etc/systemd/system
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
if [[ "$PLATFORM" != "docker-container" ]]; then
  sysctl --system >/dev/null 2>&1 || true
fi

cat > /etc/systemd/system/mosdns.service <<'UNIT'
[Unit]
Description=MosDNS v5 Smart DNS Server
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
UMask=0077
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
UMask=0077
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
UMask=0077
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
Wants=network-online.target

[Service]
Type=simple
UMask=0077
Environment="GOGC=60" "GOMEMLIMIT=256MiB"
ExecStart=/usr/local/bin/mam-panel -ecmp-daemon
Restart=always
RestartSec=2s
LimitNOFILE=1048576

[Install]
WantedBy=multi-user.target
UNIT

cat > /etc/systemd/system/mam-panel.service <<UNIT
[Unit]
Description=m@m Gateway Web Console & API
After=network-online.target mosdns.service mam-ecmp.service
Wants=network-online.target

[Service]
Type=simple
UMask=0077
Environment="GOGC=60" "GOMEMLIMIT=192MiB"
ExecStart=/usr/local/bin/mam-panel -listen :${MAM_PORT} -mosdns-api http://127.0.0.1:${MOSDNS_API_PORT} -mihomo-api http://127.0.0.1:${MIHOMO_API_PORT} -mihomo-config /etc/mihomo/config.yaml
Restart=always
RestartSec=2s
LimitNOFILE=65536

[Install]
WantedBy=multi-user.target
UNIT

echo "[7/7] 启动服务并探活验收..."
apply_deferred_dnsmasq_migration
if command -v systemctl >/dev/null 2>&1 && [[ -d /run/systemd/system ]]; then
  systemctl daemon-reload
  systemctl enable --now mosdns.service mam-ecmp.service mam-panel.service
  ACTIVE_PROXY="mihomo"
  if [[ -f /etc/mihomo/.ldm-active-proxy ]]; then
    saved="$(tr -d ' \t\r\n' < /etc/mihomo/.ldm-active-proxy || true)"
    [[ "$saved" == "sing-box" && -f /etc/sing-box/config.json ]] && ACTIVE_PROXY="sing-box"
  fi
  systemctl enable --now "${ACTIVE_PROXY}.service"
  systemctl restart mam-ecmp.service
  systemctl restart mam-panel.service
  sleep 1.5
  BOOT_TOKEN=""
  for _ in 1 2 3 4 5 6; do
    curl -fsS "http://127.0.0.1:${MAM_PORT}/api/mam/auth/status" >/dev/null 2>&1 || true
    if [[ -s /etc/mam/.bootstrap-token ]]; then
      BOOT_TOKEN="$(tr -d ' \t\r\n' < /etc/mam/.bootstrap-token 2>/dev/null || true)"
      [[ -n "$BOOT_TOKEN" ]] && break
    fi
    [[ -f /etc/mam/auth.json ]] && break
    sleep 1
  done
  HEALTH="$(curl -fsS "http://127.0.0.1:${MAM_PORT}/api/mam/healthz" 2>/dev/null || true)"
  LOCAL_IP="$(ip -4 route get 223.5.5.5 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src") {print $(i+1); exit}}' || echo '127.0.0.1')"
  echo "=============================================================="
  echo "  ✅ m@m Gateway ${MAM_VERSION} 安装 / 升级完成！（${PLAT_LABEL}）"
  echo "  🌐 面板地址: http://${LOCAL_IP}$([[ "$MAM_PORT" != "80" ]] && echo ":${MAM_PORT}")/"
  echo "  🩺 健康探活: ${HEALTH:-pending}"
  echo "  📡 端口汇总: Web=:${MAM_PORT} | MosDNS=:${MOSDNS_PORT} (API:${MOSDNS_API_PORT}) | Mihomo API=:${MIHOMO_API_PORT} | Mixed=:${MIHOMO_MIXED_PORT}"
  if [[ -n "$BOOT_TOKEN" ]]; then
    echo "  🔑 首次开箱引导码: ${BOOT_TOKEN}"
  elif [[ -f /etc/mam/auth.json ]]; then
    echo "  🔐 已检测到现有账号配置，请直接使用原密码登录"
  fi
  echo "=============================================================="
else
  echo "=============================================================="
  echo "  ✅ 二进制与配置已全部就绪（探测环境: ${PLAT_LABEL}，未运行 systemd）"
  echo "  💡 如需在宿主机使用 Docker 一键部署，请运行:"
  echo "     curl -fsSL https://raw.githubusercontent.com/${REPO}/main/install.sh | sudo bash -s -- --docker"
  echo "=============================================================="
fi
