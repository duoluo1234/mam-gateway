FROM alpine:3.22 AS rules-pack
COPY rules/ /tmp/rules/
RUN tar -czf /rules.tar.gz -C /tmp/rules .

FROM alpine:3.22

# 不要给 TARGETARCH 设置默认值：buildx 会按目标平台自动注入，
# 写死默认值会覆盖自动注入，导致 arm64 镜像误打入 amd64 二进制。
ARG TARGETARCH
ENV TZ=Asia/Shanghai

RUN (apk add --no-cache \
      bash ca-certificates curl openssl iproute2 iptables iptables-legacy nftables ethtool \
      wireguard-tools libqrencode-tools tzdata gcompat util-linux-misc || \
    (sed -i 's|dl-cdn.alpinelinux.org|mirrors.aliyun.com|g' /etc/apk/repositories && \
     apk add --no-cache \
      bash ca-certificates curl openssl iproute2 iptables iptables-legacy nftables ethtool \
      wireguard-tools libqrencode-tools tzdata gcompat util-linux-misc)) && \
    ln -snf /usr/share/zoneinfo/$TZ /etc/localtime && echo $TZ > /etc/timezone

# 容器内 systemd / journalctl 轻量兼容层（不使用 --chmod 以兼容未启用 BuildKit 的旧版 Docker）
COPY docker/systemctl /usr/local/bin/systemctl
COPY docker/journalctl /usr/local/bin/journalctl
COPY docker/entrypoint.sh /usr/local/bin/mam-entrypoint.sh

# 核心静态二进制（支持按需打包，默认 MosDNS + Mihomo + m@m Panel，sing-box 可选内置或面板一键按需装）
COPY dist/mam-panel-linux-${TARGETARCH} /usr/local/bin/mam-panel
COPY cores/linux-${TARGETARCH}/ /usr/local/bin/
RUN chmod 0755 /usr/local/bin/*

# 内置默认脱敏配置与压缩版离线分流规则集（首次启动自动解压，6MB -> 1.2MB）
COPY --from=rules-pack /rules.tar.gz /opt/mam-defaults/rules.tar.gz
COPY docker/mihomo-default.yaml /opt/mam-defaults/mihomo-config.yaml

VOLUME ["/etc/mosdns", "/etc/mihomo", "/etc/sing-box", "/etc/wireguard", "/etc/mam"]

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD sh -c 'p="$(cat /run/mam/panel-port 2>/dev/null || echo "${MAM_PORT:-80}")"; curl -sf "http://127.0.0.1:${p}/api/mam/healthz" >/dev/null' || exit 1

ENTRYPOINT ["/usr/local/bin/mam-entrypoint.sh"]
