#!/usr/bin/env bash
# ==============================================================================
#  m@m Gateway — GitHub 一键在线安装 / 无损升级脚本
#  仓库: https://github.com/duoluo1234/mam-gateway
#  支持环境自动探测: PVE LXC / KVM·VM / 物理机 / Docker 容器 / 宿主机 --docker 一键部署
#  用法:
#    Debian/Ubuntu 等 systemd 系统:
#      curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo bash
#      curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo bash -s -- --docker
#    OpenWrt 原生（procd，无需预装 bash/curl，脚本自动补齐；以 root 运行，无 sudo）:
#      wget -qO- https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sh
#      wget -qO- https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sh -s -- --docker
#    卸载（自动清理网络规则并还原 OpenWrt 安装前配置与 dnsmasq :53；加 --purge 彻底清空配置与核心）:
#      curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo bash -s -- --uninstall
#      curl -fsSL https://raw.githubusercontent.com/duoluo1234/mam-gateway/main/install.sh | sudo bash -s -- --uninstall --purge
#  可选环境变量:
#    MAM_PORT=80           面板监听端口（默认 80，被占自动让 8080…）
#    MAM_VERSION=latest    指定版本号（如 v1.5.6，默认 latest）
#    GH_PROXY=""           GitHub 加速前缀（如 https://gh-proxy.com/）
#    SKIP_SINGBOX=0        设为 1 跳过下载 sing-box（仅装 Mihomo）
#    MAM_MOVE_DNSMASQ=1    非交互时也将 OpenWrt dnsmasq 迁至 5353 释放 53
#    MAM_LOCAL_TARBALL=路径 使用本地发布包（跳过下载与签名校验，显式指定才生效）
# ==============================================================================
# --- POSIX sh bootstrap: OpenWrt 默认只有 ash 且常无 bash/curl。被 sh 管道
# 执行时先自动补齐 bash 再以 bash 重执行自身；以下代码必须保持 ash 兼容，
# 不得出现 bash 语法。已在 bash 下运行时整段跳过。
if [ -z "${BASH_VERSION:-}" ]; then
  if ! command -v bash >/dev/null 2>&1; then
    echo "-> 未检测到 bash，自动补齐（OpenWrt opkg/apk）..."
    if command -v opkg >/dev/null 2>&1; then
      opkg update >/dev/null 2>&1 || true
      opkg install bash curl ca-bundle >/dev/null 2>&1 || true
    elif command -v apk >/dev/null 2>&1; then
      if [ -f /etc/openwrt_release ]; then apk add --no-cache bash curl ca-bundle >/dev/null 2>&1 || true
      else apk add --no-cache bash curl ca-certificates >/dev/null 2>&1 || true; fi
    fi
  fi
  if command -v bash >/dev/null 2>&1; then
    if [ -f "$0" ]; then
      exec bash "$0" "$@"
    else
      _mam_self="$(mktemp /tmp/mam-install-self.XXXXXX)"
      cat > "$_mam_self"
      exec bash "$_mam_self" "$@"
    fi
  fi
  echo "❌ 缺少 bash 且自动补齐失败。方向：OpenWrt 先执行 opkg update && opkg install bash curl ca-bundle（25.12 用 apk add bash curl ca-certificates），再重跑安装" >&2
  exit 1
fi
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
PURGE=0
OPENWRT_PREINSTALL_BACKUP="/etc/mam-openwrt-preinstall.tar.gz"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --uninstall) UNINSTALL=1 ;;
    --purge) UNINSTALL=1; PURGE=1 ;;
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
  if [[ -f /etc/openwrt_release ]]; then
    echo "   wget -qO- https://raw.githubusercontent.com/${REPO}/main/install.sh | sh" >&2
  else
    echo "   curl -fsSL https://raw.githubusercontent.com/${REPO}/main/install.sh | sudo bash" >&2
  fi
  exit 1
fi

# 初始化系统探测：systemd / OpenWrt procd / 无（容器内等）
detect_init() {
  if command -v systemctl >/dev/null 2>&1 && [[ -d /run/systemd/system ]]; then
    echo "systemd"
  elif [[ -f /etc/openwrt_release && -f /etc/rc.common && -d /etc/init.d ]]; then
    echo "procd"
  else
    echo "none"
  fi
}
INIT_SYSTEM="$(detect_init)"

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
GEOIP_SHA256=2eb256a50ab3b696bd4d7ebb8f3b5be3a5f7926de0d2db4687f5230a92366eb6
GEOSITE_SHA256=7089e70d6c21999e7b307a088e2a53c44bdffedda82f2fd6b82c8746246c40ff
# Anti-downgrade floor: a replayed old signed tarball below this is refused
# unless MAM_ALLOW_DOWNGRADE=1 is set explicitly.
INSTALL_SH_VERSION="v1.9.6"
MAM_VERSION_FLOOR="v1.9.6"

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
  if [[ ! "$target" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-(rc|dev|beta)[0-9]*)?$ ]]; then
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
  if command -v curl >/dev/null 2>&1 && command -v openssl >/dev/null 2>&1 && command -v sha256sum >/dev/null 2>&1; then return 0; fi
  echo "  -> 补装下载/验签工具 curl/openssl/sha256sum..."
  if command -v apt-get >/dev/null 2>&1; then
    DEBIAN_FRONTEND=noninteractive apt-get update -qq >/dev/null 2>&1 || true
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends curl ca-certificates openssl coreutils >/dev/null 2>&1 || true
  elif command -v dnf >/dev/null 2>&1; then dnf install -y -q curl ca-certificates openssl coreutils >/dev/null 2>&1 || true
  elif command -v yum >/dev/null 2>&1; then yum install -y -q curl ca-certificates openssl coreutils >/dev/null 2>&1 || true
  elif command -v opkg >/dev/null 2>&1; then
    opkg update >/dev/null 2>&1 || true
    opkg install curl ca-bundle openssl-util coreutils-sha256sum >/dev/null 2>&1 || true
  elif command -v apk >/dev/null 2>&1; then
    if [[ -f /etc/openwrt_release ]]; then apk add --no-cache curl ca-bundle openssl-util coreutils-sha256sum >/dev/null 2>&1 || true
    else apk add --no-cache curl ca-certificates openssl coreutils >/dev/null 2>&1 || true; fi
  fi
  if ! command -v curl >/dev/null 2>&1 || ! command -v openssl >/dev/null 2>&1 || ! command -v sha256sum >/dev/null 2>&1; then
    echo "❌ 缺少 curl/openssl/sha256sum，无法下载并验证发布签名，已中止。方向：OpenWrt 执行 opkg update && opkg install curl ca-bundle openssl-util coreutils-sha256sum 后重试" >&2; exit 1
  fi
}

# 全环境检测：工具/内核模块缺啥补啥（apt/dnf/yum/opkg/apk），补完复检。
# 必需项补不上中止并指方向；可选功能（TPROXY/WG/二维码等）补不上只警告，
# 且区分 nft TPROXY 与 iptables xt_TPROXY 两条后端（老厂商内核如
# OpenWrt 21.02/4.9 无 nf_tables，但有 xt_TPROXY+xt_socket，面板自动走 iptables 后端）。
pkg_install() { # pkg...
  if command -v apt-get >/dev/null 2>&1; then
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends "$@" >/dev/null 2>&1
  elif command -v dnf >/dev/null 2>&1; then dnf install -y -q "$@" >/dev/null 2>&1
  elif command -v yum >/dev/null 2>&1; then yum install -y -q "$@" >/dev/null 2>&1
  elif command -v opkg >/dev/null 2>&1; then opkg install "$@" >/dev/null 2>&1
  elif command -v apk >/dev/null 2>&1; then apk add --no-cache "$@" >/dev/null 2>&1
  else return 1; fi
}
pkg_update() {
  if command -v apt-get >/dev/null 2>&1; then DEBIAN_FRONTEND=noninteractive apt-get update -o Acquire::Check-Valid-Until=false -qq >/dev/null 2>&1 || true
  elif command -v opkg >/dev/null 2>&1; then opkg update >/dev/null 2>&1 || true
  elif command -v apk >/dev/null 2>&1; then apk update >/dev/null 2>&1 || true; fi
}
ensure_environment() {
  echo "  -> 全环境检测（工具/内核模块，缺啥补啥）..."
  local owrt=0; [[ -f /etc/openwrt_release ]] && owrt=1
  # 工具 -> 包名映射（按发行版分流）
  local -a want=()
  add_pkg() { local x; for x in "${want[@]:-}"; do [[ "$x" == "$1" ]] && return; done; want+=("$1"); }
  need_cmd() { # cmd apt_pkg owrt_pkg alpine_pkg
    command -v "$1" >/dev/null 2>&1 && return
    if [[ $owrt == 1 ]]; then add_pkg "$3"
    elif command -v apk >/dev/null 2>&1; then add_pkg "$4"
    else add_pkg "$2"; fi
  }
  need_cmd curl curl curl curl
  need_cmd openssl openssl openssl-util openssl
  need_cmd sha256sum coreutils coreutils-sha256sum coreutils
  need_cmd ip iproute2 ip-full iproute2
  need_cmd iptables iptables iptables-nft iptables
  need_cmd ethtool ethtool ethtool ethtool
  need_cmd wg wireguard-tools wireguard-tools wireguard-tools
  need_cmd qrencode qrencode qrencode libqrencode-tools
  need_cmd tar tar tar tar
  need_cmd unzip unzip unzip unzip
  # 内核模块：TUN 必需；TPROXY 两后端任一即可
  if [[ ! -e /dev/net/tun ]]; then
    if [[ $owrt == 1 ]]; then add_pkg kmod-tun; fi
    modprobe tun >/dev/null 2>&1 || true
  fi
  local nft_tp=0 ipt_tp=0
  grep -qw nft_tproxy /proc/modules 2>/dev/null && grep -qw nft_socket /proc/modules 2>/dev/null && nft_tp=1
  grep -qw TPROXY /proc/net/ip_tables_targets 2>/dev/null && grep -qw socket /proc/net/ip_tables_matches 2>/dev/null && ipt_tp=1
  if [[ $nft_tp == 0 && $ipt_tp == 0 && $owrt == 1 ]]; then
    # 先试 nft 两模块，再试 iptables 两模块（源里有哪个装哪个）
    add_pkg kmod-nft-tproxy; add_pkg kmod-nft-socket
    add_pkg kmod-ipt-tproxy; add_pkg iptables-mod-tproxy
  fi
  if [[ $owrt == 1 ]]; then
    add_pkg bash; add_pkg ca-bundle; add_pkg libelf1
    # nft/nsenter 在老厂商源常无包（kmod-nft-core 缺失），不强装：TPROXY 走 iptables 后端，nsenter 仅 Docker 形态需要
  else
    need_cmd nft nftables nftables nftables
    need_cmd nsenter util-linux util-linux util-linux
    command -v update-ca-certificates >/dev/null 2>&1 || add_pkg ca-certificates
  fi
  if [[ ${#want[@]} -gt 0 ]]; then
    echo "     缺失待补: ${want[*]}"
    pkg_update
    local pkg
    for pkg in "${want[@]}"; do
      pkg_install "$pkg" || echo "     ⚠️ ${pkg} 安装失败（源无此包或网络问题），继续复检"
    done
  fi
  # 复检：必需项
  local fatal=0 c
  for c in bash curl openssl sha256sum ip iptables; do
    if ! command -v "$c" >/dev/null 2>&1; then
      echo "     ❌ 必需工具 ${c} 仍缺失。方向：检查软件源后手动安装 ${c} 对应包再重跑" >&2; fatal=1
    fi
  done
  if [[ ! -e /dev/net/tun ]]; then
    modprobe tun >/dev/null 2>&1 || true
    if [[ ! -e /dev/net/tun ]]; then
      echo "     ❌ /dev/net/tun 不存在且 kmod-tun 补不上，TUN 数据面无法工作。方向：OpenWrt 手动 opkg/apk install kmod-tun 并重启；厂商内核无此模块时只能换固件" >&2; fatal=1
    fi
  fi
  # 复检：可选功能，只报状态与方向
  nft_tp=0; ipt_tp=0
  grep -qw nft_tproxy /proc/modules 2>/dev/null && grep -qw nft_socket /proc/modules 2>/dev/null && nft_tp=1
  grep -qw TPROXY /proc/net/ip_tables_targets 2>/dev/null && grep -qw socket /proc/net/ip_tables_matches 2>/dev/null && ipt_tp=1
  if [[ $nft_tp == 1 ]] && command -v nft >/dev/null 2>&1; then
    echo "     ✅ TPROXY 后端: nftables (nft_tproxy+nft_socket)"
  elif [[ $ipt_tp == 1 ]]; then
    echo "     ✅ TPROXY 后端: iptables (xt_TPROXY+xt_socket，老内核替代路径，面板自动选用)"
  else
    echo "     ⚠️ TPROXY 两后端均不可用（源无 kmod-nft-tproxy/kmod-nft-socket 与 kmod-ipt-tproxy，或内核未编译 nf_tables/xt_TPROXY），仅 TUN 可用。方向：换带 nf_tables 的固件，或确认厂商源提供 kmod-ipt-tproxy+iptables-mod-tproxy"
  fi
  for c in ethtool wg qrencode nft nsenter; do
    command -v "$c" >/dev/null 2>&1 || echo "     ⚠️ 可选工具 ${c} 缺失，相关功能降级（方向：手动安装 ${c} 对应包）"
  done
  [[ $fatal == 0 ]] || { echo "❌ 环境检测未通过，已中止（未改动现有服务/DNS）" >&2; exit 1; }
  echo "     ✅ 环境检测完成"
}

# 下载发布包并验签；MAM_LOCAL_TARBALL 显式指定本地包时跳过（离线/自建包，
# 来源由操作者负责，仍校验包内面板版本与目标版本一致）。
fetch_release_tarball() { # base_dl tar_name tmp_dir
  if [[ -n "${MAM_LOCAL_TARBALL:-}" ]]; then
    [[ -f "$MAM_LOCAL_TARBALL" ]] || { echo "❌ MAM_LOCAL_TARBALL 不存在: ${MAM_LOCAL_TARBALL}" >&2; exit 1; }
    echo "  ⚠️ 使用本地发布包 ${MAM_LOCAL_TARBALL}（跳过下载与签名校验）"
    cp -f "$MAM_LOCAL_TARBALL" "$3/$2"
    return 0
  fi
  curl -fsSL -o "$3/$2" "$(gh_url "$1/$2")"
  verify_release_tarball "$1" "$2" "$3"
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
  if ! command -v openssl >/dev/null 2>&1; then
    echo "❌ 缺少 openssl，无法验证官方 Ed25519 发布签名，已中止安装" >&2
    exit 1
  fi
  {
    printf '\x30\x2a\x30\x05\x06\x03\x2b\x65\x70\x03\x21\x00'
    printf '%s' "$MAM_RELEASE_PUBKEY_B64" | base64 -d
  } | base64 | tr -d '\n' | fold -w 64 | awk 'BEGIN{print "-----BEGIN PUBLIC KEY-----"}{print}END{print "-----END PUBLIC KEY-----"}' > "${tmp_dir}/release-pub.pem"
  if ! openssl pkeyutl -verify -pubin -inkey "${tmp_dir}/release-pub.pem" -rawin -in "${tmp_dir}/SHA256SUMS.txt" -sigfile "${tmp_dir}/SHA256SUMS.txt.sig" >/dev/null 2>&1; then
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

backup_openwrt_preinstall() {
  # 仅在 OpenWrt 首次安装前全量备份 /etc/config 与 /etc/resolv.conf，
  # 已有基线时不覆盖，保证卸载或安装失败时能完整还原。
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
  # 兜底：无备份文件时，若 dnsmasq 曾被迁至 5353 则自动恢复回默认 :53 防全屋断 DNS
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

cleanup_mam_network_state() {
  if command -v ip >/dev/null 2>&1; then
    local _i=0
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
  if [[ -f /etc/mam/bridge-nf-call.prev ]]; then
    for k in bridge-nf-call-iptables bridge-nf-call-ip6tables; do
      local v
      v="$(grep -oE "\"/proc/sys/net/bridge/${k}\":\"[01]\"" /etc/mam/bridge-nf-call.prev 2>/dev/null | grep -oE '[01]"$' | tr -d '"' || true)"
      [[ -n "$v" && -w "/proc/sys/net/bridge/${k}" ]] && printf '%s\n' "$v" > "/proc/sys/net/bridge/${k}" 2>/dev/null || true
    done
    rm -f /etc/mam/bridge-nf-call.prev
  fi
}

if [[ "$UNINSTALL" -eq 1 ]]; then
  if [[ "$PURGE" -eq 1 ]]; then
    echo "正在彻底卸载 m@m Gateway（含服务、二进制、网络规则、配置与日志）..."
  else
    echo "正在停止并卸载 m@m Gateway 服务与网络规则（保留 /etc/mam /etc/mosdns /etc/mihomo 配置以便重装；加 --purge 可彻底清空）..."
  fi
  if command -v docker >/dev/null 2>&1 && docker ps -a --format '{{.Names}}' 2>/dev/null | grep -qx 'mam-gateway'; then
    echo "   -> 停止并移除 Docker 容器 mam-gateway..."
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
  cleanup_mam_network_state
  restore_openwrt_preinstall
  rm -f /usr/local/bin/mam-panel /etc/sysctl.d/99-mam-gateway.conf
  if [[ "$PURGE" -eq 1 ]]; then
    rm -f /usr/local/bin/mosdns /usr/local/bin/mihomo /usr/local/bin/sing-box /usr/local/bin/sing-box-official /usr/local/bin/sing-box-ref1nd /usr/local/bin/mam-panel.bak*
    rm -rf /etc/mam /etc/mosdns /etc/mihomo /etc/sing-box /var/log/mam /var/lib/mam /var/lib/ldm "${MAM_DOCKER_DIR:-/opt/mam-gateway-docker}"
    echo "✅ 已彻底卸载 m@m Gateway（服务、核心、网络规则、配置与日志均已清除）。"
  else
    echo "✅ 已卸载服务与网络规则（已保留配置）。如需彻底清空请加参数: --uninstall --purge"
  fi
  exit 0
fi

# OpenWrt 安装前自动全量快照原始配置（/etc/config + /etc/resolv.conf）
backup_openwrt_preinstall
INSTALL_SUCCEEDED=0

ARCH="$(detect_arch)"
PLATFORM="$(detect_platform)"
PLAT_LABEL="$(platform_label "$PLATFORM")"
TMP_DIR="$(mktemp -d /tmp/mam-install.XXXXXX)"
on_install_exit() {
  local rc=$?
  rm -rf "$TMP_DIR"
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
echo "  m@m Gateway 一键在线安装 / 无损升级"
echo "  探测环境: ${PLAT_LABEL} | 架构: linux/${ARCH} | 模式: ${MODE} | 初始化: ${INIT_SYSTEM}"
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

# dnsmasq 迁移回滚：MosDNS 没接上 53 时把 dnsmasq 还回 53，防全屋 DNS 断。
rollback_dnsmasq_migration() {
  [[ "${DNSMASQ_CHANGED:-0}" == "1" ]] || return 0
  echo "  ↩️ 回滚 dnsmasq 端口迁移（恢复 :53）..."
  uci -q delete dhcp.@dnsmasq[0].port || true
  uci commit dhcp
  /etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
  DNSMASQ_CHANGED=0
  echo "     ✅ dnsmasq 已恢复 :53，宿主 DNS 不受影响"
}

# 迁移后验收 MosDNS 真的在 53 应答；不应答则回滚并中止，绝不留 DNS 空窗。
verify_mosdns_or_rollback() {
  [[ "${DNSMASQ_CHANGED:-0}" == "1" ]] || return 0
  local i
  for i in 1 2 3 4 5 6 7 8 9 10; do
    if port_in_use 53 && curl -fsS --max-time 2 "http://127.0.0.1:${MOSDNS_API_PORT}/" >/dev/null 2>&1; then
      echo "  ✅ MosDNS 已接管 :53（API :${MOSDNS_API_PORT} 应答正常）"
      return 0
    fi
    # API 根路径可能 404，curl -f 会判失败；再以端口监听+进程存活兜底
    if port_in_use 53 && port_in_use "$MOSDNS_API_PORT"; then
      echo "  ✅ MosDNS 已接管 :53（:53 与 API :${MOSDNS_API_PORT} 均在监听）"
      return 0
    fi
    sleep 1
  done
  echo "❌ MosDNS 未能在 :53 应答，已回滚 dnsmasq 迁移防全屋 DNS 中断" >&2
  rollback_dnsmasq_migration
  echo "   方向：看 /var/log/mam/mosdns.log（procd）或 journalctl -u mosdns（systemd）定位 MosDNS 启动失败原因后重跑安装" >&2
  exit 1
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
  wan_if="$(ip -4 route show default 2>/dev/null | awk '{print $5; exit}' || true)"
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
      if [[ "${MAM_MOVE_DNSMASQ:-0}" == "1" ]]; then
        move_ans="y"
      elif [[ "$has_tty" == "1" ]]; then
        move_ans="$(prompt_tty "   是否安装完成后自动将 OpenWrt dnsmasq 改至 5353 以释放 :53 给 MosDNS？[y/N]（默认 N，回车跳过）: " "N")"
      fi
      # 无初始化系统时服务根本起不来，迁走 dnsmasq 只会断全屋 DNS：强制不迁。
      if [[ "$MODE" == "native" && "$INIT_SYSTEM" == "none" && "$move_ans" != "N" ]]; then
        echo "   ⚠️ 未检测到 systemd/procd，服务无法自启，已取消 dnsmasq 迁移防 DNS 中断。"
        move_ans="N"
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

  # 2. 检测 :80 是否被占用（如 OpenWrt uhttpd/LuCI）；被占自动让 8080，
  # 8080 也被占则继续往后找空闲口（与 docker entrypoint 同口径）
  local web_hint=""
  if [[ "${MAM_PORT_EXPLICIT:-0}" != "1" ]] && port_in_use 80; then
    local cand
    MAM_PORT=""
    for cand in 8080 8081 8082 8083 8084 8085 8086 8087 8088 8089 18080 18081 18082; do
      # 升级场景：候选口被自家旧面板占用则复用，避免端口漂移
      if curl -fsS -m 2 "http://127.0.0.1:${cand}/api/mam/healthz" 2>/dev/null | grep -q '"version"'; then MAM_PORT="$cand"; break; fi
      if ! port_in_use "$cand"; then MAM_PORT="$cand"; break; fi
    done
    [[ -z "$MAM_PORT" ]] && MAM_PORT="18083"
    web_hint="（检测到 :80 已被占用，自动推荐 ${MAM_PORT}）"
  elif [[ "${MAM_PORT_EXPLICIT:-0}" == "1" ]] && port_in_use "$MAM_PORT"; then
    echo "⚠️ 面板端口 ${MAM_PORT}（显式指定）已被占用。方向：释放该端口，或改 MAM_PORT 为空闲口（如 8080）；不设 MAM_PORT 则自动选口"
  fi
  # 2b. 内部口冲突检测（被面板/核心多处引用，不自动改口，报错指方向）
  local spec iport iname
  for spec in "${MOSDNS_API_PORT}:MosDNS API" "${MIHOMO_API_PORT}:Mihomo API" "${MIHOMO_MIXED_PORT}:Mihomo Mixed 代理口" "7874:Fake-IP DNS 入口"; do
    iport="${spec%%:*}"; iname="${spec#*:}"
    if port_in_use "$iport"; then
      echo "⚠️ 内部端口 ${iport}（${iname}）已被占用，相关核心将 bind 失败。方向：释放该端口后重试（内部口不自动改口）"
    fi
  done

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
  ensure_environment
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
  fetch_release_tarball "$BASE_DL" "$PANEL_TAR" "$TMP_DIR"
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
  if [[ ! -s "${DOCKER_DIR}/data/mihomo/GeoSite.dat" && -s "${PKG_TOP}/rules/geosite.dat" ]]; then
    cp -f "${PKG_TOP}/rules/geosite.dat" "${DOCKER_DIR}/data/mihomo/GeoSite.dat"
  fi

  echo "[Docker 3/4] 构建本地镜像 mam-gateway:latest..."
  if ! docker image inspect alpine:3.22 >/dev/null 2>&1; then
    echo "  -> 拉取基础镜像 alpine:3.22..."
    if ! docker pull alpine:3.22 >/dev/null 2>&1; then
      echo "  ⚠️ Docker Hub 直连受限，自动尝试国内镜像源拉取 alpine:3.22..."
      ALPINE_OK=0
      for mirror in \
        "docker.m.daocloud.io/library/alpine:3.22" \
        "docker.1ms.run/library/alpine:3.22" \
        "swr.cn-north-4.myhuaweicloud.com/ddn-k8s/docker.io/library/alpine:3.22"; do
        if docker pull "$mirror" >/dev/null 2>&1; then
          docker tag "$mirror" alpine:3.22
          docker rmi "$mirror" >/dev/null 2>&1 || true
          echo "  ✅ 已通过镜像源 (${mirror%%/*}) 拉取 alpine:3.22"
          ALPINE_OK=1
          break
        fi
      done
      if [[ "$ALPINE_OK" != "1" ]]; then
        echo "❌ 拉取 alpine:3.22 失败，请为 Docker 配置镜像加速器或代理后重试。" >&2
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
  sed -i "s|MAM_PORT=\${MAM_PORT:-}|MAM_PORT=${MAM_PORT}|g" "$COMPOSE_FILE"
  sed -i "s|MOSDNS_PORT=\${MOSDNS_PORT:-53}|MOSDNS_PORT=${MOSDNS_PORT}|g" "$COMPOSE_FILE"
  sed -i "s|MOSDNS_API_PORT=\${MOSDNS_API_PORT:-9099}|MOSDNS_API_PORT=${MOSDNS_API_PORT}|g" "$COMPOSE_FILE"
  sed -i "s|MIHOMO_API_PORT=\${MIHOMO_API_PORT:-9090}|MIHOMO_API_PORT=${MIHOMO_API_PORT}|g" "$COMPOSE_FILE"
  sed -i "s|MIHOMO_MIXED_PORT=\${MIHOMO_MIXED_PORT:-7890}|MIHOMO_MIXED_PORT=${MIHOMO_MIXED_PORT}|g" "$COMPOSE_FILE"
  if docker compose version >/dev/null 2>&1; then
    if ! (cd "${DOCKER_DIR}" && docker compose up -d); then
      rollback_dnsmasq_migration
      echo "❌ docker compose up 失败，已回滚 dnsmasq 迁移。方向：看上方 compose 报错修复后重跑" >&2
      exit 1
    fi
  elif command -v docker-compose >/dev/null 2>&1; then
    if ! grep -q '^version:' "$COMPOSE_FILE"; then
      sed -i '1i version: "3.8"' "$COMPOSE_FILE"
    fi
    if ! (cd "${DOCKER_DIR}" && docker-compose up -d); then
      rollback_dnsmasq_migration
      echo "❌ docker-compose up 失败，已回滚 dnsmasq 迁移。方向：看上方 compose 报错修复后重跑" >&2
      exit 1
    fi
  else
    rollback_dnsmasq_migration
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
echo "[1/7] 全环境检测并补齐基础依赖..."
ensure_environment
ensure_verify_tools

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
fetch_release_tarball "$BASE_DL" "$PANEL_TAR" "$TMP_DIR"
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
mkdir -p /usr/local/bin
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
# GeoSite.dat 必须随包内置：默认 GEOSITE,cn 规则引用它，缺失时 Mihomo 首启
# 要联网下载，而境外解析又依赖自身 MosDNS 形成死锁（.97 实测僵死）。
if [[ ! -s /etc/mihomo/GeoSite.dat && -s "${PKG_TOP}/rules/geosite.dat" ]]; then
  cp -f "${PKG_TOP}/rules/geosite.dat" /etc/mihomo/GeoSite.dat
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

echo "[6/7] 写入内核转发参数与服务单元（初始化系统: ${INIT_SYSTEM}）..."
mkdir -p /etc/sysctl.d
CC_LINES=""
if grep -qw bbr /proc/sys/net/ipv4/tcp_available_congestion_control 2>/dev/null; then
  CC_LINES="net.core.default_qdisc = fq
net.ipv4.tcp_congestion_control = bbr"
fi
cat > /etc/sysctl.d/99-mam-gateway.conf <<SYSCTL
net.ipv4.ip_forward = 1
net.ipv6.conf.all.forwarding = 1
net.ipv6.conf.all.accept_ra = 2
net.ipv6.conf.default.accept_ra = 2
net.ipv4.conf.all.send_redirects = 0
net.ipv4.conf.default.send_redirects = 0
net.ipv4.conf.all.rp_filter = 0
net.ipv4.conf.default.rp_filter = 0
${CC_LINES}
SYSCTL
if [[ "$PLATFORM" != "docker-container" ]]; then
  sysctl -p /etc/sysctl.d/99-mam-gateway.conf >/dev/null 2>&1 || sysctl --system >/dev/null 2>&1 || true
fi

ACTIVE_PROXY="mihomo"
if [[ -f /etc/mihomo/.ldm-active-proxy ]]; then
  saved="$(tr -d ' \t\r\n' < /etc/mihomo/.ldm-active-proxy || true)"
  [[ "$saved" == "sing-box" && -f /etc/sing-box/config.json ]] && ACTIVE_PROXY="sing-box"
fi

if [[ "$INIT_SYSTEM" == "systemd" ]]; then
mkdir -p /etc/systemd/system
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
elif [[ "$INIT_SYSTEM" == "procd" ]]; then
  # OpenWrt 原生：procd init.d 五服务 + systemctl/journalctl 兼容层
  # （面板经 systemctl 驱动核心，兼容层转译到 /etc/init.d）。
  if [[ ! -d "${PKG_TOP}/procd/init.d" ]]; then
    echo "❌ 发布包 ${MAM_VERSION} 不含 procd 支持文件（旧版本包），已中止且未改动 dnsmasq。" >&2
    echo "   方向：升级到含 procd 的新版本，或改用 Docker 形态: wget -qO- https://raw.githubusercontent.com/${REPO}/main/install.sh | sh -s -- --docker" >&2
    exit 1
  fi
  mkdir -p /var/log/mam /usr/local/bin
  for svc in mosdns mihomo sing-box mam-ecmp mam-panel; do
    src_init="${PKG_TOP}/procd/init.d/${svc}.init"
    [[ -f "$src_init" ]] || src_init="${PKG_TOP}/procd/init.d/${svc}"
    sed -e "s/__MAM_PORT__/${MAM_PORT}/g" \
        -e "s/__MOSDNS_API_PORT__/${MOSDNS_API_PORT}/g" \
        -e "s/__MIHOMO_API_PORT__/${MIHOMO_API_PORT}/g" \
        "$src_init" > "/etc/init.d/${svc}"
    chmod 0755 "/etc/init.d/${svc}"
  done
  install_bin "${PKG_TOP}/procd/mam-adaptive-guard" /usr/local/bin/mam-adaptive-guard
  # 兼容层只装在系统 PATH 内且不覆盖已有真实命令
  if [[ ! -e /usr/bin/systemctl ]] || grep -q 'mam-systemctl-shim' /usr/bin/systemctl 2>/dev/null; then
    install_bin "${PKG_TOP}/procd/mam-systemctl" /usr/bin/systemctl
  fi
  if [[ ! -e /usr/bin/journalctl ]] || grep -q 'mam-journalctl-shim' /usr/bin/journalctl 2>/dev/null; then
    install_bin "${PKG_TOP}/procd/mam-journalctl" /usr/bin/journalctl
  fi
  apply_openwrt_host_tuning
fi

echo "[7/7] 启动服务并探活验收..."
if [[ "$INIT_SYSTEM" == "systemd" || "$INIT_SYSTEM" == "procd" ]]; then
  # dnsmasq 迁移与服务启动的顺序：先注册自启，再迁移，最后拉起 MosDNS
  # 并验收 53 应答；不应答自动回滚 dnsmasq，绝不留全屋 DNS 空窗。
  if [[ "$INIT_SYSTEM" == "systemd" ]]; then
    systemctl daemon-reload
    systemctl enable mosdns.service mam-ecmp.service mam-panel.service "${ACTIVE_PROXY}.service" >/dev/null 2>&1 || true
  else
    for svc in mosdns mam-ecmp mam-panel "$ACTIVE_PROXY"; do
      "/etc/init.d/${svc}" enable >/dev/null 2>&1 || true
    done
    # 互斥核心确保不自启
    if [[ "$ACTIVE_PROXY" == "mihomo" ]]; then /etc/init.d/sing-box disable >/dev/null 2>&1 || true; else /etc/init.d/mihomo disable >/dev/null 2>&1 || true; fi
  fi
  apply_deferred_dnsmasq_migration
  # 拉起失败不直接退出：交给 verify 验收并回滚 dnsmasq
  if [[ "$INIT_SYSTEM" == "systemd" ]]; then
    systemctl restart mosdns.service || true
  else
    /etc/init.d/mosdns stop >/dev/null 2>&1 || true
    /etc/init.d/mosdns start || true
  fi
  verify_mosdns_or_rollback
  if [[ "$INIT_SYSTEM" == "systemd" ]]; then
    systemctl restart "${ACTIVE_PROXY}.service"
    systemctl restart mam-ecmp.service
    systemctl restart mam-panel.service
  else
    for svc in "$ACTIVE_PROXY" mam-ecmp mam-panel; do
      "/etc/init.d/${svc}" stop >/dev/null 2>&1 || true
      "/etc/init.d/${svc}" start
    done
  fi
  sleep 2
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
  echo "  ✅ m@m Gateway ${MAM_VERSION} 安装 / 升级完成！（${PLAT_LABEL} / ${INIT_SYSTEM}）"
  echo "  🌐 面板地址: http://${LOCAL_IP}$([[ "$MAM_PORT" != "80" ]] && echo ":${MAM_PORT}")/"
  echo "  🩺 健康探活: ${HEALTH:-pending}"
  echo "  📡 端口汇总: Web=:${MAM_PORT} | MosDNS=:${MOSDNS_PORT} (API:${MOSDNS_API_PORT}) | Mihomo API=:${MIHOMO_API_PORT} | Mixed=:${MIHOMO_MIXED_PORT}"
  if [[ "${DNSMASQ_CHANGED:-0}" == "1" ]]; then
    echo "  📋 OpenWrt dnsmasq 已迁至 :5353（DHCP 保留），:53 由 MosDNS 接管"
  fi
  if [[ -n "$BOOT_TOKEN" ]]; then
    echo "  🔑 首次开箱引导码: ${BOOT_TOKEN}"
  elif [[ -f /etc/mam/auth.json ]]; then
    echo "  🔐 已检测到现有账号配置，请直接使用原密码登录"
  fi
  echo "=============================================================="
else
  echo "=============================================================="
  echo "  ✅ 二进制与配置已全部就绪（探测环境: ${PLAT_LABEL}，未检测到 systemd/procd，服务未启动、未改动 dnsmasq）"
  echo "  💡 如需在宿主机使用 Docker 一键部署，请运行:"
  echo "     curl -fsSL https://raw.githubusercontent.com/${REPO}/main/install.sh | sudo bash -s -- --docker"
  echo "=============================================================="
fi
INSTALL_SUCCEEDED=1
