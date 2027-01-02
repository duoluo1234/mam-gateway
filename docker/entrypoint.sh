#!/usr/bin/env bash
set -euo pipefail

export TZ="${TZ:-Asia/Shanghai}"
# 区分「用户显式指定」与「未指定」：未指定时面板口可自动让位
# （80 被 uhttpd/LuCI 占 -> 8080 -> 8081...，与 install.sh 同口径），
# 显式指定则尊重原值、冲突时日志报错指方向不静默改口。
MAM_PORT_EXPLICIT="${MAM_PORT:+1}"
export MOSDNS_PORT="${MOSDNS_PORT:-53}"
export MOSDNS_API_PORT="${MOSDNS_API_PORT:-9099}"
export MIHOMO_API_PORT="${MIHOMO_API_PORT:-9090}"
export MIHOMO_MIXED_PORT="${MIHOMO_MIXED_PORT:-7890}"

# 端口占用检测（host 网络下 ss 能看到宿主监听；不用 grep -q 收尾防 SIGPIPE+pipefail 误判）
tcp_port_in_use() {
  local listeners
  listeners="$(ss -ltn 2>/dev/null | grep -E ":$1[[:space:]]" || true)"
  [[ -n "$listeners" ]]
}
udp_port_in_use() {
  local listeners
  listeners="$(ss -lun 2>/dev/null | grep -E ":$1[[:space:]]" | grep -v '198\.18\.' || true)"
  [[ -n "$listeners" ]]
}
port_in_use() { tcp_port_in_use "$1" || udp_port_in_use "$1"; }

ensure_panel_port() {
  mkdir -p /run/mam
  if [[ "${MAM_PORT_EXPLICIT:-0}" == "1" ]]; then
    if tcp_port_in_use "${MAM_PORT}"; then
      echo "[init] ⚠️ 面板端口 ${MAM_PORT}（显式指定）已被占用，面板将 bind 失败。方向：释放该端口，或改 compose 环境变量 MAM_PORT 为空闲口（如 8080）后重建容器；删掉 MAM_PORT 则自动选口（80 被占自动让 8080 起）"
    fi
  else
    local cand
    for cand in 80 8080 8081 8082 8083 8084 8085 8086 8087 8088 8089 18080 18081 18082; do
      if ! tcp_port_in_use "$cand"; then
        export MAM_PORT="$cand"
        break
      fi
    done
    if [[ -z "${MAM_PORT:-}" ]]; then
      export MAM_PORT=18083
      echo "[init] ⚠️ 80/8080-8089/18080-18082 全部被占用，面板暂用 ${MAM_PORT}。方向：释放任一端口后重启容器，或显式设 MAM_PORT"
    elif [[ "${MAM_PORT}" != "80" ]]; then
      echo "[init] ✅ 检测到 :80 已被占用（如 OpenWrt uhttpd/LuCI），面板自动让至 :${MAM_PORT}（LuCI 不受影响；显式设 MAM_PORT 可固定端口）"
    fi
  fi
  printf '%s\n' "${MAM_PORT}" > /run/mam/panel-port
}

# 内部口（MosDNS API/Mihomo API/Mixed/Fake-IP DNS）被面板与核心配置多处引用，
# 自动改口会断引用，故不自动让位：启动前检测冲突并明确报错指方向。
ensure_internal_ports() {
  local spec port name
  for spec in "${MOSDNS_API_PORT}:MosDNS API" "${MIHOMO_API_PORT}:Mihomo API" "${MIHOMO_MIXED_PORT}:Mihomo Mixed 代理口" "7874:Fake-IP DNS 入口"; do
    port="${spec%%:*}"; name="${spec#*:}"
    if port_in_use "$port"; then
      echo "[init] ⚠️ 内部端口 ${port}（${name}）已被宿主其他服务占用，相关核心将 bind 失败。方向：释放宿主 ${port} 端口后重启容器（内部口被面板/核心多处引用，不自动改口）"
    fi
  done
  if [[ "${MOSDNS_PORT}" != "53" ]] && port_in_use "${MOSDNS_PORT}"; then
    echo "[init] ⚠️ MosDNS 端口 ${MOSDNS_PORT}（显式指定）已被占用。方向：释放该端口，或改 MOSDNS_PORT 为空闲口后重建容器"
  fi
}
ensure_panel_port
ensure_internal_ports

mkdir -p /run/mam /var/log/mam /var/lib/mam /etc/mam /etc/mam/bin /etc/mosdns/rules /etc/mihomo/rules /etc/sing-box /etc/wireguard

for f in direct_domains.txt proxy_domains.txt realip_domains.txt block_domains.txt pcdn_domains.txt direct_clients.txt proxy_whitelist.txt hosts.txt; do
  [[ -f "/etc/mosdns/rules/$f" ]] || touch "/etc/mosdns/rules/$f"
done
for f in custom-direct.yaml custom-proxy.yaml cf-auto-direct.yaml; do
  [[ -f "/etc/mihomo/rules/$f" ]] || printf 'payload: []\n' > "/etc/mihomo/rules/$f"
done

if [[ -f /opt/mam-defaults/rules.tar.gz ]] && [[ ! -s /etc/mosdns/rules/geosite_cn.txt ]]; then
  mkdir -p /tmp/mam-rules-unpack
  tar -xzf /opt/mam-defaults/rules.tar.gz -C /tmp/mam-rules-unpack 2>/dev/null || true
  for f in geosite_cn.txt geosite_non_cn.txt apple_cn.txt microsoft_cn.txt google_cn.txt ad_block.txt geoip_cn.txt; do
    if [[ ! -s "/etc/mosdns/rules/$f" ]] && [[ -f "/tmp/mam-rules-unpack/$f" ]]; then
      cp -p "/tmp/mam-rules-unpack/$f" "/etc/mosdns/rules/$f"
    fi
  done
  # GeoSite.dat/geoip.metadb 随镜像内置（rules.tar.gz），首启落位到 Mihomo
  # 目录，避免 GEOSITE 规则首启联网下载死锁。
  [[ -s /etc/mihomo/GeoSite.dat ]] || [[ ! -f /tmp/mam-rules-unpack/geosite.dat ]] || cp -p /tmp/mam-rules-unpack/geosite.dat /etc/mihomo/GeoSite.dat
  [[ -s /etc/mihomo/geoip.metadb ]] || [[ ! -f /tmp/mam-rules-unpack/geoip.metadb ]] || cp -p /tmp/mam-rules-unpack/geoip.metadb /etc/mihomo/geoip.metadb
  rm -rf /tmp/mam-rules-unpack
else
  for f in geosite_cn.txt geosite_non_cn.txt apple_cn.txt microsoft_cn.txt google_cn.txt ad_block.txt geoip_cn.txt; do
    if [[ ! -s "/etc/mosdns/rules/$f" ]] && [[ -f "/opt/mam-defaults/rules/$f" ]]; then
      cp -p "/opt/mam-defaults/rules/$f" "/etc/mosdns/rules/$f"
    fi
  done
fi

if [[ ! -f /etc/mihomo/config.yaml ]]; then
  cp -p /opt/mam-defaults/mihomo-config.yaml /etc/mihomo/config.yaml
  if ! grep -q '^secret:' /etc/mihomo/config.yaml; then
    SECRET="$(openssl rand -hex 32 2>/dev/null || (head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n'))"
    printf '\nsecret: "%s"\n' "$SECRET" >> /etc/mihomo/config.yaml
  fi
  sed -i 's/^allow-lan:.*/allow-lan: false/' /etc/mihomo/config.yaml
  sed -i "s/^mixed-port:.*/mixed-port: ${MIHOMO_MIXED_PORT}/" /etc/mihomo/config.yaml
  sed -i "s|^external-controller:.*|external-controller: 127.0.0.1:${MIHOMO_API_PORT}|" /etc/mihomo/config.yaml
  chmod 0600 /etc/mihomo/config.yaml
fi

# 首次无 MosDNS 配置时自动生成标准 Fake-IP 配置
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

echo "=============================================================="
echo "  m@m Gateway (MosDNS v5 + Mihomo / sing-box Dual Core)"
echo "  生效端口: Web=:${MAM_PORT} | MosDNS=:${MOSDNS_PORT} (API:${MOSDNS_API_PORT}) | Mihomo API=:${MIHOMO_API_PORT} | Mixed=:${MIHOMO_MIXED_PORT}"
echo "  配置目录: /etc/mosdns | /etc/mihomo | /etc/sing-box | /etc/mam"
if [[ -x /etc/mam/bin/mam-panel ]]; then
  echo "  面板二进制: 持久卷升级版 $(/etc/mam/bin/mam-panel -version 2>/dev/null | head -n 1)（优先于镜像版，容器重建不回退）"
else
  echo "  面板二进制: 镜像版 $(/usr/local/bin/mam-panel -version 2>/dev/null | head -n 1)"
fi
echo "=============================================================="

echo "[init] 探测内核 iptables 后端..."
if ! iptables -t nat -S POSTROUTING >/dev/null 2>&1; then
  if command -v iptables-legacy >/dev/null 2>&1 && iptables-legacy -t nat -S POSTROUTING >/dev/null 2>&1; then
    LEG_V4="$(command -v iptables-legacy)"
    LEG_V6="$(command -v ip6tables-legacy || true)"
    for p in /sbin/iptables /usr/sbin/iptables; do
      [[ -e "$p" || -L "$p" ]] && ln -sf "$LEG_V4" "$p"
    done
    if [[ -n "$LEG_V6" ]]; then
      for p in /sbin/ip6tables /usr/sbin/ip6tables; do
        [[ -e "$p" || -L "$p" ]] && ln -sf "$LEG_V6" "$p"
      done
    fi
    echo "[init] ✅ 检测到旧内核不支持 nf_tables，已自动切换至 iptables-legacy 后端"
  fi
fi

echo "[init] 配置内核转发参数 (ip_forward / accept_ra / rp_filter)..."
sysctl -w net.ipv4.ip_forward=1 >/dev/null 2>&1 || true
sysctl -w net.ipv6.conf.all.forwarding=1 >/dev/null 2>&1 || true
sysctl -w net.ipv6.conf.all.accept_ra=2 >/dev/null 2>&1 || true
sysctl -w net.ipv6.conf.default.accept_ra=2 >/dev/null 2>&1 || true
sysctl -w net.ipv4.conf.all.send_redirects=0 >/dev/null 2>&1 || true
sysctl -w net.ipv4.conf.default.send_redirects=0 >/dev/null 2>&1 || true
sysctl -w net.ipv4.conf.all.rp_filter=0 >/dev/null 2>&1 || true
sysctl -w net.ipv4.conf.default.rp_filter=0 >/dev/null 2>&1 || true
WAN_IF="$(ip -4 route show default 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="dev" && $(i+1)!="utun") {print $(i+1); exit}}')"
if [[ -n "${WAN_IF:-}" ]]; then
  echo "[init] 检测到出口网卡 ${WAN_IF}，启用 NAT MASQUERADE 与 QUIC Fast-Fallback 规则..."
  sysctl -w "net.ipv6.conf.${WAN_IF}.accept_ra=2" >/dev/null 2>&1 || true
  iptables -t nat -C POSTROUTING -o "$WAN_IF" -j MASQUERADE >/dev/null 2>&1 || \
    iptables -t nat -A POSTROUTING -o "$WAN_IF" -j MASQUERADE >/dev/null 2>&1 || true
  ip6tables -t nat -C POSTROUTING -o "$WAN_IF" -j MASQUERADE >/dev/null 2>&1 || \
    ip6tables -t nat -A POSTROUTING -o "$WAN_IF" -j MASQUERADE >/dev/null 2>&1 || true
fi
iptables -C FORWARD -d 198.18.0.0/15 -p udp --dport 443 -j REJECT --reject-with icmp-port-unreachable >/dev/null 2>&1 || \
  iptables -I FORWARD 1 -d 198.18.0.0/15 -p udp --dport 443 -j REJECT --reject-with icmp-port-unreachable >/dev/null 2>&1 || true
# 放行 utun 透明代理网卡转发（兼容 OpenWrt fw3/fw4 或 Docker 默认 FORWARD DROP/REJECT 策略）
ensure_utun_forward() {
  iptables -C FORWARD -o utun -j ACCEPT >/dev/null 2>&1 || iptables -I FORWARD 2 -o utun -j ACCEPT >/dev/null 2>&1 || true
  iptables -C FORWARD -i utun -j ACCEPT >/dev/null 2>&1 || iptables -I FORWARD 2 -i utun -j ACCEPT >/dev/null 2>&1 || true
  ip6tables -C FORWARD -o utun -j ACCEPT >/dev/null 2>&1 || ip6tables -I FORWARD 1 -o utun -j ACCEPT >/dev/null 2>&1 || true
  ip6tables -C FORWARD -i utun -j ACCEPT >/dev/null 2>&1 || ip6tables -I FORWARD 1 -i utun -j ACCEPT >/dev/null 2>&1 || true
}
ensure_utun_forward

# 自适应旁路由（三种形态同一套处理，不靠用户手动配置）：
# ① 主路由 OpenWrt 同机 docker mm：LAN=br-lan、WAN=默认出口口，客户端网关/DNS 指本机
# ② 独立旁路由机 OpenWrt+docker mm：同上，WAN 上联主路由 LAN
# ③ 普通旁路由（单网口，如 LXC/虚拟机）：LAN 与上联同口，客户端网关/DNS 指本机
# Mihomo TUN auto-route 只捕获本机流量（iif lo lookup 2022），LAN 转发流量
# 默认走 main 表 NAT 直连绕过代理；这里自动补 from LAN 网段 lookup 2022
# （表 2022 已排除私网段，私网/回程自动落回 main），并自动补 fw4
# input/forward 对 utun 的放行（等价把 utun 加入 lan zone，fw4 reload 后
# 本函数在守护循环里每 5 秒复查补回）。
MAM_FORM_LOGGED=""
ensure_side_router_adaptive() {
  # fw4 放行 utun（OpenWrt 形态；无 fw4 时跳过）
  if command -v nft >/dev/null 2>&1 && nft list table inet fw4 >/dev/null 2>&1; then
    # 不用 grep -q 收尾：匹配后提前退出触发 SIGPIPE，pipefail 下整条管道
    # 误报失败 -> 每 5 秒重复插入（VM206 实测堆积 25 条）。捕获变量判断。
    local fw4_input fw4_forward
    fw4_input="$(nft list chain inet fw4 input 2>/dev/null || true)"
    fw4_forward="$(nft list chain inet fw4 forward 2>/dev/null || true)"
    case "$fw4_input" in *mam-utun-input*) ;; *)
      nft insert rule inet fw4 input iifname "utun" accept comment '"mam-utun-input"' >/dev/null 2>&1 || true ;;
    esac
    case "$fw4_forward" in *mam-utun-fwd-in*) ;; *)
      nft insert rule inet fw4 forward iifname "utun" accept comment '"mam-utun-fwd-in"' >/dev/null 2>&1 || true ;;
    esac
    case "$fw4_forward" in *mam-utun-fwd-out*) ;; *)
      nft insert rule inet fw4 forward oifname "utun" accept comment '"mam-utun-fwd-out"' >/dev/null 2>&1 || true ;;
    esac
  fi
  # LAN 转发捕获：utun 与表 2022 就绪才加，避免无 TUN 时黑洞
  ip link show utun >/dev/null 2>&1 || return 0
  [[ -n "$(ip route show table 2022 2>/dev/null | head -1)" ]] || return 0
  local wan_if candidates="" line ifname cidr subnet
  wan_if="$(ip -4 route show default 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="dev" && $(i+1)!="utun") {print $(i+1); exit}}')"
  while read -r _ ifname _ cidr _; do
    case "$ifname" in lo|utun|docker*|veth*|wg*|tailscale*|zt*) continue ;; esac
    case "$cidr" in 198.18.*|169.254.*|127.*) continue ;; esac
    subnet="$(echo "$cidr" | awk -F/ '{split($1,a,"."); p=$2; m=(p==0?0:4294967296-2^(32-p)); ip=a[1]*16777216+a[2]*65536+a[3]*256+a[4]; n=ip-(ip%(4294967296-m)); printf "%d.%d.%d.%d/%d", int(n/16777216)%256, int(n/65536)%256, int(n/256)%256, n%256, p}')"
    [[ -n "$subnet" ]] && candidates="${candidates}${ifname} ${subnet}
"
  done <<EOF
$(ip -4 -o addr show scope global 2>/dev/null)
EOF
  # 有独立 LAN 口时排除 WAN 口（形态①②）；只有单口时该口即 LAN（形态③）
  local nonwan=""
  while read -r ifname subnet; do
    [[ -z "${ifname:-}" ]] && continue
    [[ "$ifname" != "$wan_if" ]] && nonwan="${nonwan}${ifname} ${subnet}
"
  done <<EOF
$candidates
EOF
  [[ -n "$nonwan" ]] && candidates="$nonwan"
  while read -r ifname subnet; do
    [[ -z "${ifname:-}" || -z "${subnet:-}" ]] && continue
    local existing_rules
    existing_rules="$(ip rule show priority 8999 2>/dev/null || true)"
    case "$existing_rules" in *"from ${subnet} lookup 2022"*) continue ;; esac
    if true; then
      if ip rule add priority 8999 from "$subnet" lookup 2022 >/dev/null 2>&1; then
        echo "[init] ✅ 自适应旁路由：LAN ${subnet}（${ifname}）转发流量已捕获进 TUN 表 2022"
      fi
    fi
  done <<EOF
$candidates
EOF
  if [[ -z "$MAM_FORM_LOGGED" ]]; then
    MAM_FORM_LOGGED=1
    if command -v nft >/dev/null 2>&1 && nft list table inet fw4 >/dev/null 2>&1; then
      echo "[init] 形态识别：OpenWrt fw4 宿主（同机主路由/独立旁路由机），已自动补 fw4 utun 放行与 LAN 捕获；客户端网关/DNS 指本机 LAN IP 即可"
    else
      echo "[init] 形态识别：普通旁路由（无 fw4），已自动补 LAN 捕获；客户端网关/DNS 指本机 IP 即可"
    fi
    # 53 自动迁移未成功时给明确方向（口径与 install.sh 一致：dnsmasq 改 5353）
    if [[ "${MAM_DNS53_CONFLICT:-0}" == "1" ]]; then
      echo "[init] ⚠️ 53 端口仍被宿主 dnsmasq 占用，MosDNS 无法监听。方向：compose 需 pid: host + cap_add SYS_ADMIN/SYS_PTRACE 以便容器自动迁移；或在 OpenWrt 宿主手动执行 uci set dhcp.@dnsmasq[0].port='5353' && uci commit dhcp && /etc/init.d/dnsmasq restart（DHCP 保留，53 交 MosDNS）"
    fi
  fi
}
# docker 部署自动让 53（与 install.sh 同口径）：OpenWrt 宿主 dnsmasq 占 53 时，
# 经 nsenter 进宿主命名空间自动迁移 dnsmasq 到 5353（DHCP 保留、option 6 下发
# 本机 MosDNS、resolv.conf 追加 223.5.5.5 兜底），53 交 MosDNS。
# 前提：compose pid: host + cap_add SYS_ADMIN/SYS_PTRACE（缺 SYS_PTRACE 时 nsenter 被拒，VM206 实测）。MAM_AUTO_DNSMASQ_MIGRATE=0 可关。
# 失败不静默：日志明确指出方向（补 compose 配置或宿主手动 uci 5353）。
# ss 看不到宿主进程名（无 SYS_PTRACE 时进程列为空），按监听地址判断：
# 本函数只在 MosDNS 启动前调用，此时 :53 有监听（排除 mihomo TUN 的
# 198.18.0.1 DNS 劫持地址）即宿主 dnsmasq 冲突。
dnsmasq_on_53() {
  # 不用 grep -q 收尾：提前退出触发 SIGPIPE，pipefail 下整条管道误报失败（VM206 实测）
  local listeners
  listeners="$({ ss -lun 2>/dev/null; ss -ltn 2>/dev/null; } | grep -E ':53[[:space:]]' | grep -v '198\.18\.' || true)"
  [[ -n "$listeners" ]]
}
ensure_dnsmasq_migration() {
  [[ "${MOSDNS_PORT}" == "53" ]] || return 0
  dnsmasq_on_53 || return 0
  if [[ "${MAM_AUTO_DNSMASQ_MIGRATE:-1}" == "0" ]]; then
    MAM_DNS53_CONFLICT=1
    echo "[init] ⚠️ 53 被宿主 dnsmasq 占用且 MAM_AUTO_DNSMASQ_MIGRATE=0，MosDNS 无法监听。方向：去掉该环境变量让容器自动迁移，或宿主手动 uci set dhcp.@dnsmasq[0].port='5353' && uci commit dhcp && /etc/init.d/dnsmasq restart"
    return 0
  fi
  if ! command -v nsenter >/dev/null 2>&1 || ! nsenter -t 1 -m true >/dev/null 2>&1; then
    MAM_DNS53_CONFLICT=1
    echo "[init] ⚠️ 53 被宿主 dnsmasq 占用，容器无权进宿主命名空间自动迁移，MosDNS 无法监听。方向：compose 加 pid: host 与 cap_add: [SYS_ADMIN, SYS_PTRACE] 后重建容器；或宿主手动 uci set dhcp.@dnsmasq[0].port='5353' && uci commit dhcp && /etc/init.d/dnsmasq restart"
    return 0
  fi
  if ! nsenter -t 1 -m test -f /etc/openwrt_release >/dev/null 2>&1; then
    MAM_DNS53_CONFLICT=1
    echo "[init] ⚠️ 53 被 dnsmasq 占用但宿主非 OpenWrt，不自动迁移。方向：手动把宿主 dnsmasq 改到 5353 释放 53 给 MosDNS"
    return 0
  fi
  if port_in_use 5353; then
    echo "[init] ⚠️ 5353 已被其他服务占用（如 avahi mDNS），dnsmasq 迁移后其 DNS 可能 bind 失败（DHCP 不受影响，53 仍释放给 MosDNS）。方向：停用宿主 5353 占用服务，或接受 dnsmasq 仅作 DHCP"
  fi
  echo "[init] 🔄 检测到 OpenWrt dnsmasq 占 53，自动迁移 dnsmasq :53 -> :5353（与 install.sh 同口径，DHCP 保留）..."
  if nsenter -t 1 -m -u -i -n -p -- /bin/sh -s <<'HOSTEOS'
set -e
lan_ip="$(uci -q get network.lan.ipaddr 2>/dev/null | cut -d/ -f1 || true)"
uci set dhcp.@dnsmasq[0].port='5353'
if [ -n "$lan_ip" ]; then
  uci -q del_list dhcp.lan.dhcp_option="6,${lan_ip}" 2>/dev/null || true
  uci add_list dhcp.lan.dhcp_option="6,${lan_ip}"
fi
uci commit dhcp
/etc/init.d/dnsmasq restart >/dev/null 2>&1 || true
if [ -f /etc/resolv.conf ] && ! grep -q '^nameserver[[:space:]]\+223\.5\.5\.5' /etc/resolv.conf 2>/dev/null; then
  printf '\nnameserver 223.5.5.5\n' >> /etc/resolv.conf || true
fi
HOSTEOS
  then
    for _ in 1 2 3 4 5 6 7 8 9 10; do
      dnsmasq_on_53 || break
      sleep 0.5
    done
    if dnsmasq_on_53; then
      MAM_DNS53_CONFLICT=1
      echo "[init] ⚠️ dnsmasq 迁移命令已执行但 53 仍被占用，MosDNS 可能起不来。方向：宿主查 uci get dhcp.@dnsmasq[0].port 与 logread | grep dnsmasq，手动 /etc/init.d/dnsmasq restart"
    else
      echo "[init] ✅ dnsmasq 已自动迁移至 5353，53 已释放给 MosDNS（还原：宿主 uci delete dhcp.@dnsmasq[0].port && uci commit dhcp && /etc/init.d/dnsmasq restart）"
    fi
  else
    MAM_DNS53_CONFLICT=1
    echo "[init] ⚠️ dnsmasq 自动迁移失败，MosDNS 无法监听 53。方向：宿主手动 uci set dhcp.@dnsmasq[0].port='5353' && uci commit dhcp && /etc/init.d/dnsmasq restart，再重启容器"
  fi
}
# TPROXY 数据面需要宿主内核 nft_tproxy + nft_socket 两模块（OpenWrt 包
# kmod-nft-tproxy / kmod-nft-socket，缺一不可，VM206 实测）。容器内 nft -c
# 探针直接验宿主内核；缺模块且宿主是 OpenWrt 时经 nsenter 自动安装
# （apk 优先、opkg 兜底），MAM_AUTO_KMOD=0 可关。失败日志指方向不静默。
tproxy_kmods_ok() {
  command -v nft >/dev/null 2>&1 || return 1
  printf 'table inet __mam_probe { chain p { type filter hook prerouting priority mangle; policy accept; meta l4proto tcp tproxy ip to :7893 meta mark set 0x1 accept\n  }\n}\n' | nft -c -f - >/dev/null 2>&1 || return 1
  printf 'table inet __mam_probe { chain p { type filter hook prerouting priority mangle; policy accept; meta l4proto { tcp, udp } socket transparent 1 meta mark set 0x1 accept\n  }\n}\n' | nft -c -f - >/dev/null 2>&1 || return 1
  return 0
}
ensure_tproxy_kmods() {
  tproxy_kmods_ok && return 0
  if [[ "${MAM_AUTO_KMOD:-1}" == "0" ]]; then
    echo "[init] ⚠️ 宿主内核缺 TPROXY 模块且 MAM_AUTO_KMOD=0，TPROXY 数据面不可用（TUN 不受影响）。方向：OpenWrt 宿主 apk/opkg install kmod-nft-tproxy kmod-nft-socket"
    return 0
  fi
  if ! command -v nsenter >/dev/null 2>&1 || ! nsenter -t 1 -m test -f /etc/openwrt_release >/dev/null 2>&1; then
    echo "[init] ⚠️ 宿主内核缺 TPROXY 模块（kmod-nft-tproxy/kmod-nft-socket），容器无权或宿主非 OpenWrt 无法自动安装，TPROXY 不可用（TUN 不受影响）。方向：compose 加 pid: host 与 cap_add: [SYS_ADMIN, SYS_PTRACE]，或宿主手动安装两模块"
    return 0
  fi
  echo "[init] 🔄 宿主内核缺 TPROXY 模块，自动安装 kmod-nft-tproxy + kmod-nft-socket..."
  if nsenter -t 1 -m -u -i -n -p -- /bin/sh -c '
    if command -v apk >/dev/null 2>&1; then apk add kmod-nft-tproxy kmod-nft-socket;
    elif command -v opkg >/dev/null 2>&1; then opkg update && opkg install kmod-nft-tproxy kmod-nft-socket;
    else exit 1; fi' >/dev/null 2>&1 && tproxy_kmods_ok; then
    echo "[init] ✅ TPROXY 内核模块已自动安装，TPROXY 数据面可用"
  else
    echo "[init] ⚠️ TPROXY 模块自动安装失败（源不可达或内核版本不匹配），TPROXY 不可用（TUN 不受影响）。方向：宿主手动 apk/opkg install kmod-nft-tproxy kmod-nft-socket 后重启容器"
  fi
}
ensure_tproxy_kmods || true
ensure_dnsmasq_migration || true
ensure_side_router_adaptive || true

start_and_log() {
  local svc="$1"
  systemctl start "${svc}.service" || true
  if systemctl is-active --quiet "${svc}.service" 2>/dev/null; then
    echo "[start] ✅ ${svc} 已启动"
  else
    echo "[start] ⚠️ ${svc} 启动异常（请检查 /var/log/mam/${svc}.log）"
  fi
}

start_and_log mosdns
# 等待 MosDNS API 就绪后再拉起代理内核，避免首次启动 DNS 竞态
for _ in 1 2 3 4 5 6 7 8 9 10; do
  curl -sf "http://127.0.0.1:${MOSDNS_API_PORT}/metrics" >/dev/null 2>&1 && break
  sleep 0.5
done

ACTIVE_PROXY="mihomo"
if [[ -f /etc/mihomo/.ldm-active-proxy ]]; then
  saved="$(tr -d ' \t\r\n' < /etc/mihomo/.ldm-active-proxy || true)"
  if [[ "$saved" == "sing-box" && -f /etc/sing-box/config.json ]]; then
    ACTIVE_PROXY="sing-box"
  fi
fi
start_and_log "${ACTIVE_PROXY}"
start_and_log mam-ecmp
start_and_log mam-panel
if [[ -f /etc/mam/cf-tunnel.env && -x /usr/local/bin/cloudflared ]]; then
  start_and_log mam-cloudflared
fi

cleanup() {
  systemctl stop mam-cloudflared.service || true
  systemctl stop mam-panel.service || true
  systemctl stop mam-ecmp.service || true
  systemctl stop mihomo.service || true
  systemctl stop sing-box.service || true
  systemctl stop mosdns.service || true
  exit 0
}
trap cleanup SIGTERM SIGINT

while true; do
  sleep 5
  ensure_utun_forward
  ensure_side_router_adaptive || true
  systemctl is-active --quiet mosdns.service 2>/dev/null || systemctl start mosdns.service || true
  CUR_PROXY="mihomo"
  if [[ -f /etc/mihomo/.ldm-active-proxy ]]; then
    saved="$(tr -d ' \t\r\n' < /etc/mihomo/.ldm-active-proxy || true)"
    [[ "$saved" == "sing-box" && -f /etc/sing-box/config.json ]] && CUR_PROXY="sing-box"
  fi
  systemctl is-active --quiet "${CUR_PROXY}.service" 2>/dev/null || systemctl start "${CUR_PROXY}.service" || true
  systemctl is-active --quiet mam-ecmp.service 2>/dev/null || systemctl start mam-ecmp.service || true
  systemctl is-active --quiet mam-panel.service 2>/dev/null || systemctl start mam-panel.service || true
  if [[ -f /etc/mam/cf-tunnel.env && -x /usr/local/bin/cloudflared ]]; then
    systemctl is-active --quiet mam-cloudflared.service 2>/dev/null || systemctl start mam-cloudflared.service || true
  fi
done
