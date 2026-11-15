# Agent Box

For a persistent development VM with repositories and logins stored entirely inside Linux, use **[Nook](../NOOK.md)**. Run `nook shell` to enter it. The project-mounted launcher below remains available separately.

Run Codex CLI and Google Antigravity CLI in Linux ARM64 VMs using Apple's `container` runtime. Each invocation creates a disposable container. The selected project and a separate persistent home for the selected agent are mounted read/write.

Requires an Apple Silicon Mac, macOS 26+, Python 3, and [Apple container](https://github.com/apple/container). This is independent of `../local-agents` and its offline Ollama configuration.

On this Mac, the launcher is already linked at `~/.local/bin/agent-box`, which is on the shell PATH.

## Setup

Add the launcher to your current shell's PATH (add the same line to `~/.zshrc` to keep it):

```sh
export PATH="$HOME/programming/agent-box/bin:$PATH"
container system start  # only needed if the service is stopped
agent-box build
```

If the builder reports "Rosetta is not installed", set `rosetta = false` under `[build]` in `~/.config/container/config.toml` and restart the container service when no other containers are running. This has already been configured on this Mac for native ARM64 builds.

The image includes Node 22/npm, Python 3/venv, Git, SSH client, ripgrep, jq, curl, and C/C++ build tools. Codex is pinned in the Dockerfile; Antigravity's official installer selects its current Linux ARM64 release and verifies the release checksum. Go, Java, Android SDKs, GUI apps, and a browser are not included.

## Run from any project

```sh
cd ~/programming/your-project
agent-box codex
agent-box agy

# Or select a directory explicitly. Launcher options precede the command.
agent-box --project ~/programming/your-project codex
agent-box --cpus 6 --memory 8G agy
agent-box codex exec "Explain this project"
agent-box agy --print "Explain this project"
agent-box shell codex
agent-box shell agy
```

All arguments after `codex` or `agy` are passed through unchanged. The launcher preserves the CLIs' normal permission prompts. Files written in the project persist on your Mac, including deletions. Use separate standalone clones when running both agents concurrently. External Git worktrees are rejected because their metadata resides outside the selected directory; nested submodules with external metadata likewise need a self-contained checkout.

Each project has a stable, unique path inside the container, so session history can distinguish projects. Paths containing spaces work. Commas and newlines are unsupported by the mount syntax.

## Sign in

```sh
cd ~/programming/your-project
agent-box login codex
agent-box login agy
```

Codex uses device authentication: open the printed URL on your Mac and enter the code. Enable device-code login in ChatGPT security settings if requested. For Antigravity, select Google OAuth, open its printed URL in your Mac browser, then follow the code handoff back to the terminal. Complete authentication yourself; the launcher does not copy host credentials.

Persistent homes are stored in `~/Library/Application Support/agent-box/default/codex` and `.../agy`. They hold credentials, configuration, history, and caches. These are separate from host CLI settings. `--profile NAME` selects another pair of homes; `AGENT_BOX_STATE` or `--state-dir PATH` changes the storage root. Keep this root outside project mounts. Do not commit it.

For explicit API-key use, forward the environment variable by name:

```sh
agent-box --env OPENAI_API_KEY shell codex sh -c 'printenv OPENAI_API_KEY | codex login --with-api-key'
agent-box --env GEMINI_API_KEY agy --settings '{"modelProvider":"gemini"}'
```

These commands expect the variable to already be set in your shell. Values are not placed in the launcher's argument list. API usage has separate billing from account subscriptions.

## Development servers and tools

```sh
agent-box --publish 3000:3000 codex
agent-box shell codex npm install
agent-box --dry-run codex --version
agent-box doctor
```

Published ports bind to `127.0.0.1` on the Mac; servers inside the container must listen on `0.0.0.0`. Internet access is enabled for model APIs and dependencies. No host home, Docker socket, SSH agent, or host credentials are automatically mounted. Agents can access everything in the selected project, including any `.env` files there, plus their persistent home. Both CLIs exist in the image; separate homes prevent automatic sharing of the other agent's credentials.

Containers run as UID/GID 1000 with Linux capabilities dropped. Container filesystem changes outside the mounted project/home disappear on exit. Install extra user tools under `~/.local/bin` (on PATH), or extend the Dockerfile for system packages. Host-native `node_modules` and other compiled artifacts may need separate Linux installations; a standalone working clone avoids mixing architectures.

## Update and validate

```sh
agent-box build --no-cache --pull
python3 -m unittest discover -s tests -v
python3 tests/smoke.py  # requires the running service and built image
agent-box codex --version
agent-box agy --version
agent-box shell codex sh -c 'id; uname -m; node --version; python3 --version'
```

Update `CODEX_VERSION` in the Dockerfile (or pass `--build-arg CODEX_VERSION=...` after `build`) when upgrading Codex. Rebuilding does not delete agent homes. Exit the CLI or shell to stop and remove its container. The Apple container service stays running.

Sources: [Codex CLI](https://learn.chatgpt.com/docs/codex/cli), [Codex authentication](https://learn.chatgpt.com/docs/auth), [Antigravity installation](https://antigravity.google/docs/getting-started?tab=cli), [Antigravity authentication](https://antigravity.google/docs/install?tab=cli).
