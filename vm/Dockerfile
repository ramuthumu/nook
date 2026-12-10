FROM --platform=linux/arm64 golang:1.26-bookworm AS go
FROM --platform=linux/arm64 nook-base:local
USER root
COPY --from=go /usr/local/go /usr/local/go
RUN apt-get update \
    && apt-get install -y --no-install-recommends tmux nano iproute2 iptables less bubblewrap procps \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir -p /home/node/repos /home/node/.local/bin /home/node/.local/lib /home/node/.codex \
    && printf "prefix=/home/node/.local\n" > /home/node/.npmrc \
    && chown -R node:node /home/node \
    && find /usr /bin /sbin -xdev -type f -perm /6000 -exec chmod a-s {} +
COPY boot.sh /usr/local/sbin/agent-vm-boot
COPY nook-runner /usr/local/bin/nook-runner
RUN chmod 755 /usr/local/sbin/agent-vm-boot /usr/local/bin/nook-runner \
    && mkdir -p /usr/share/terminfo/x /usr/share/terminfo/78
ENV PATH=/home/node/.local/bin:/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin \
    HOME=/home/node CODEX_HOME=/home/node/.codex
WORKDIR /home/node/repos
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/sbin/agent-vm-boot"]
