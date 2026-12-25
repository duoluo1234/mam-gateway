FROM debian:12-slim

ARG TARGETARCH=amd64
ENV TZ=Asia/Shanghai \
    MAM_PORT=80 \
    DEBIAN_FRONTEND=noninteractive

RUN apt-get update -qq && \
    apt-get install -y --no-install-recommends \
      ca-certificates curl openssl iproute2 iptables ethtool procps \
      wireguard-tools qrencode tzdata && \
    ln -snf /usr/share/zoneinfo/$TZ /etc/localtime && echo $TZ > /etc/timezone && \
    rm -rf /var/lib/apt/lists/*

# 容器内 systemd / journalctl 轻量兼容层
COPY docker/systemctl /usr/local/bin/systemctl
COPY docker/journalctl /usr/local/bin/journalctl
COPY docker/entrypoint.sh /usr/local/bin/mam-entrypoint.sh
RUN chmod +x /usr/local/bin/systemctl /usr/local/bin/journalctl /usr/local/bin/mam-entrypoint.sh

# 四大开源核心二进制（MosDNS v5 + Mihomo + sing-box + m@m Panel）
COPY dist/mam-panel-linux-${TARGETARCH} /usr/local/bin/mam-panel
COPY cores/linux-${TARGETARCH}/mosdns /usr/local/bin/mosdns
COPY cores/linux-${TARGETARCH}/mihomo /usr/local/bin/mihomo
COPY cores/linux-${TARGETARCH}/sing-box /usr/local/bin/sing-box
RUN chmod +x /usr/local/bin/mam-panel /usr/local/bin/mosdns /usr/local/bin/mihomo /usr/local/bin/sing-box

# 内置默认脱敏配置与开源离线分流规则集（geosite_cn + geoip_cn）
COPY rules/ /opt/mam-defaults/rules/
COPY docker/mihomo-default.yaml /opt/mam-defaults/mihomo-config.yaml

VOLUME ["/etc/mosdns", "/etc/mihomo", "/etc/sing-box", "/etc/wireguard", "/etc/mam"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD curl -sf "http://127.0.0.1:${MAM_PORT:-80}/api/mam/overview" >/dev/null || exit 1

ENTRYPOINT ["/usr/local/bin/mam-entrypoint.sh"]
