FROM alpine:3.21 AS rules-pack
COPY rules/ /tmp/rules/
RUN tar -czf /rules.tar.gz -C /tmp/rules .

FROM alpine:3.21

ARG TARGETARCH=amd64
ENV TZ=Asia/Shanghai \
    MAM_PORT=80

RUN apk add --no-cache \
      bash ca-certificates curl openssl iproute2 iptables ethtool \
      wireguard-tools tzdata && \
    ln -snf /usr/share/zoneinfo/$TZ /etc/localtime && echo $TZ > /etc/timezone

# 容器内 systemd / journalctl 轻量兼容层（COPY --chmod 避免 OverlayFS 双倍层）
COPY --chmod=0755 docker/systemctl /usr/local/bin/systemctl
COPY --chmod=0755 docker/journalctl /usr/local/bin/journalctl
COPY --chmod=0755 docker/entrypoint.sh /usr/local/bin/mam-entrypoint.sh

# 核心静态二进制（支持按需打包，默认 MosDNS + Mihomo + m@m Panel，sing-box 可选内置或面板一键按需装）
COPY --chmod=0755 dist/mam-panel-linux-${TARGETARCH} /usr/local/bin/mam-panel
COPY --chmod=0755 cores/linux-${TARGETARCH}/ /usr/local/bin/

# 内置默认脱敏配置与压缩版离线分流规则集（首次启动自动解压，6MB -> 1.2MB）
COPY --from=rules-pack /rules.tar.gz /opt/mam-defaults/rules.tar.gz
COPY docker/mihomo-default.yaml /opt/mam-defaults/mihomo-config.yaml

VOLUME ["/etc/mosdns", "/etc/mihomo", "/etc/sing-box", "/etc/wireguard", "/etc/mam"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD curl -sf "http://127.0.0.1:${MAM_PORT:-80}/api/mam/healthz" >/dev/null || exit 1

ENTRYPOINT ["/usr/local/bin/mam-entrypoint.sh"]
