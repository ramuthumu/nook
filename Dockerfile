FROM --platform=linux/arm64 node:22-bookworm-slim

ARG CODEX_VERSION=0.167.0
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
       ca-certificates curl git openssh-client python3 python3-venv \
       ripgrep jq unzip build-essential tini util-linux bubblewrap procps \
    && rm -rf /var/lib/apt/lists/* \
    && npm install --global --ignore-scripts @openai/codex@${CODEX_VERSION} \
    && npm cache clean --force
RUN curl -fsSL https://antigravity.google/cli/install.sh -o /tmp/install-agy.sh \
    && bash /tmp/install-agy.sh --dir /usr/local/bin \
    && rm /tmp/install-agy.sh \
    && codex --version && agy --version

COPY entrypoint.sh /usr/local/bin/nook-entrypoint
RUN chmod 755 /usr/local/bin/nook-entrypoint
ENV HOME=/home/node CODEX_HOME=/home/node/.codex
USER node
WORKDIR /workspace
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/nook-entrypoint"]
