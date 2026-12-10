FROM --platform=linux/arm64 golang:1.26-bookworm AS go
FROM --platform=linux/arm64 node:22-bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
       ca-certificates curl git openssh-client python3 python3-venv \
       ripgrep jq unzip build-essential tini util-linux bubblewrap procps \
       tmux nano iproute2 iptables less \
    && rm -rf /var/lib/apt/lists/*

RUN curl -fsSL https://antigravity.google/cli/install.sh -o /tmp/install-agy.sh \
    && bash /tmp/install-agy.sh --dir /usr/local/bin \
    && rm /tmp/install-agy.sh \
    && agy --version

ARG CODEX_VERSION=0.167.0
RUN npm install --global --ignore-scripts @openai/codex@${CODEX_VERSION} \
    && npm cache clean --force \
    && codex --version

COPY --from=go /usr/local/go /usr/local/go
RUN mkdir -p /home/node/repos /home/node/.local/bin /home/node/.local/lib /home/node/.codex \
    && printf "prefix=/home/node/.local\n" > /home/node/.npmrc \
    && chown -R node:node /home/node \
    && find /usr /bin /sbin -xdev -type f -perm /6000 -exec chmod a-s {} + \
    && mkdir -p /usr/share/terminfo/x /usr/share/terminfo/78

COPY --chmod=755 entrypoint.sh /usr/local/bin/nook-entrypoint
COPY --chmod=755 vm/boot.sh /usr/local/sbin/agent-vm-boot
COPY --chmod=755 vm/nook-runner /usr/local/bin/nook-runner
ENV PATH=/home/node/.local/bin:/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin \
    HOME=/home/node CODEX_HOME=/home/node/.codex
WORKDIR /home/node/repos
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/sbin/agent-vm-boot"]
