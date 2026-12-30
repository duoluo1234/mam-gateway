#!/usr/bin/env bash
set -euo pipefail

export TZ="${TZ:-Asia/Shanghai}"
export MAM_PORT="${MAM_PORT:-80}"
export MOSDNS_PORT="${MOSDNS_PORT:-53}"
export MOSDNS_API_PORT="${MOSDNS_API_PORT:-9099}"
export MIHOMO_API_PORT="${MIHOMO_API_PORT:-9090}"
export MIHOMO_MIXED_PORT="${MIHOMO_MIXED_PORT:-7890}"

mkdir -p /run/mam /var/log/mam /var/lib/mam /etc/mam /etc/mosdns/rules /etc/mihomo/rules /etc/sing-box /etc/wireguard

for f in direct_domains.txt proxy_domains.txt realip_domains.txt block_domains.txt pcdn_domains.txt hosts.txt; do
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
