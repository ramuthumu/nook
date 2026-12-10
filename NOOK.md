# Using Nook

Nook keeps a persistent Linux ARM64 development environment in the Apple container VM named `nook`. No host directories, SSH agent, or Docker socket are shared. Guest processes normally run without root privileges. Repositories and installed tools persist across stop/start.

## Start

Build the CLI with `./macos/build_app.sh --cli-only`, or build the macOS app with `./macos/build_app.sh`. Use `bin/nook` from the checkout, or `Nook.app/Contents/MacOS/nook` from the app bundle.

```sh
nook setup                 # builds the image if needed, then creates or starts the VM
nook shell
nook --dir /home/node/repos/my-project codex
nook --dir /home/node/repos/my-project agy
nook pi
nook agy --reset           # kills and recreates the persistent tmux session
nook stop
```

Clone repositories inside `~/repos`. Interactive `nook shell`, `nook codex`, `nook agy`, and `nook pi` sessions automatically attach to persistent `tmux` sessions (`nook-shell`, `nook-codex`, `nook-agy`, `nook-pi`) so closing a window detaches instead of spawning duplicate sessions; pass `--reset` (or click `↻` in `Nook.app`) to start a fresh session. `nook build` never replaces an existing VM or updates its installed tools. `nook admin COMMAND` explicitly runs as guest root and can change the VM's security settings. Guest root is outside the firewall threat boundary.

## Network modes

```sh
nook network lan           # strict private LAN only (default)
nook network lan+          # LAN and internet
nook network lanplus       # alias for lan+
nook network internet      # internet; private destinations blocked
```

The service gateway enforces these modes too. OpenRouter is unavailable in strict LAN mode. Ollama on a private LAN address is available. The gateway always rejects the Mac VM bridge (`192.168.64.1`), host loopback, link-local metadata addresses, multicast, and unspecified destinations. It checks DNS results and connects directly to the checked address.

That rule covers gateway requests only. In `lan` and `lan+` modes the guest firewall allows direct connections to private addresses, including the Mac bridge and your Mac's own LAN address. Any Mac service listening on all interfaces is therefore reachable from the VM. To keep Mac services out of reach, bind them to `127.0.0.1` or use `internet` mode.

Changing network mode stops active gateway requests before changing VM firewall rules. Launch another `nook shell`, `nook run`, or agent session to restart the gateway afterward. Existing sessions retain the same gateway URL and token. Direct guest connections are governed by the guest firewall.

To run `agy` or another tool that starts a localhost listener from a Codex workspace-write session, launch Codex with `nook codex --vm-network`. This enables sockets in the Codex workspace-write sandbox. Commands in that session can reach destinations allowed by the selected Nook network mode, including the LAN where permitted. Use `nook network internet` if `agy` needs to reach Google and you want to block direct LAN access.

LAN mode allows private-address destinations, not only devices you own. An allowed LAN service could itself relay traffic to the internet. The gateway restricts requests to configured model operations; this does not prevent a configured model service from accessing other systems on its own.

## Connect model services

Register an OpenAI-compatible HTTPS API with a bearer key supplied on stdin:

```sh
# If OPENROUTER_API_KEY is already set in your Mac shell:
printf '%s' "$OPENROUTER_API_KEY" | nook service add openrouter https://openrouter.ai/api/v1 --key-stdin

# Local Ollama, without an API key (replace the example LAN address):
nook service add ollama http://192.168.1.50:11434
nook service list
nook service remove openrouter
```

Keys are written directly to macOS Keychain through Security framework APIs. They are not placed in shell arguments, VM environment variables, or JSON configuration. macOS may prompt for Keychain access. Services using credentials require HTTPS. Service destinations cannot be changed in place: remove and re-add them deliberately.

New VM sessions receive `NOOK_OPENROUTER_BASE_URL`, `NOOK_OLLAMA_BASE_URL` (for the examples above), and `NOOK_GATEWAY_TOKEN`. Configure your model client to use the chosen base URL and use `NOOK_GATEWAY_TOKEN` as its bearer API key. This token authorizes access to configured Nook services; it is not the upstream provider key. A client must support a custom endpoint and bearer authentication.

For example, inside a Nook shell:

```sh
curl -fsS "$NOOK_OPENROUTER_BASE_URL/models" \
  -H "Authorization: Bearer $NOOK_GATEWAY_TOKEN"
curl -fsS "$NOOK_OLLAMA_BASE_URL/api/tags" \
  -H "Authorization: Bearer $NOOK_GATEWAY_TOKEN"
```

Supported operations include OpenAI-compatible models, chat/completions, completions, responses, and embeddings; and Ollama tags, chat, generate, embed, embeddings, and show. Other paths, query strings, redirects, WebSocket upgrades, and CONNECT tunnels are rejected. Streaming responses are forwarded. Provider-specific clients and OAuth flows are not automatically adapted.

One host gateway serves concurrent sessions at `192.168.64.1:47621`. This version requires that Apple container gateway address. It binds only that interface and requires the workspace token. There is no general HTTP proxy and no custom TLS CA installation. `nook gateway stop` stops it; the next session starts it on demand.

All sessions in this one VM share service permissions. An agent can use authorized services and spend their API allowance. Provider responses are trusted; Nook does not promise to remove a credential deliberately echoed by an upstream service. Use scoped provider credentials and provider-side spending limits.

## Sign in to Pi with ChatGPT

Run `nook update pi` if Pi is missing or needs an update. With internet access enabled, run `nook login pi`, open the link Pi displays in your Mac browser, and enter the device code there. Then run `nook pi` or open the Pi tab in Nook.app.

Pi keeps its login in its guest credential store (by default `~/.pi/agent/auth.json`). A Pi Durable runner in the same VM can use that store through Pi's credential-store API with the `openai-codex` provider. Pi Durable is a library and needs its own runner.

## Existing OAuth logins

```sh
nook login codex
nook login agy
nook login sync
nook login keep-refresh on|off
```

These are a separate compatibility path. Refresh tokens are stored in a Mac file vault; access tokens are staged inside the VM and can be read by the corresponding agent. They do **not** provide the same credential isolation as model services. The group permissions restrict direct file access, not a complete boundary between agents sharing a UID and workspace.

`nook login keep-refresh on` (the default) stages the agy refresh token in the VM, readable by the `node` user, so `agy` started from `nook agy` or `nook shell` can refresh its own access token during long sessions. Any process in the VM can then read that refresh token. Codex tokens are always stripped, because codex refresh tokens rotate on use and an in-VM refresh would invalidate the Mac vault copy. `nook login keep-refresh off` restores stripped, group-isolated agy tokens.

## Storage and upgrading

Configuration and runtime state now live under `~/Library/Application Support/Nook` (override with `NOOK_STATE_DIR`). API keys live in Keychain. OAuth files live in the state's `vault` directory, unless `NOOK_VAULT_DIR` is set.

On credential sync, missing OAuth files are copied from the current checkout’s `.state/vault` into the new vault under a lock; existing destination files are preserved. Legacy source files are not deleted. If you run a moved app bundle that cannot locate the old checkout, run `bin/nook login sync` from that checkout first, or set `NOOK_VAULT_DIR` to the old vault’s absolute path. Legacy `secrets.json` values are no longer injected. Re-register needed model service keys using `nook service add`; delete obsolete plaintext copies only after checking your migration. Existing GitHub/npm secret substitution is not supported by the model gateway.

Previously installed guest CA certificates and Git credential helpers are not removed automatically. They are unused by the new gateway. Restart old sessions to stop using their previous proxy environment.

## Files and maintenance

```sh
nook import ~/my-project /home/node/repos/my-project
nook export /home/node/repos/my-project ~/Downloads/my-project-copy
nook update [codex|agy|pi|all]
nook admin apt-get update
nook doctor
nook status --summary
```

Import/export copy files, including `.env` and Git metadata, and require new destinations. Review what you import. Back up work with Git and separately back up other guest data. There are no automatic snapshots. Deleting or pruning the container can permanently delete its writable filesystem.

`nook doctor` checks configuration without starting the VM or reading keys. It explicitly reports that live network enforcement and provider compatibility were not checked. Run `go test ./...` for automated gateway and CLI regressions. The legacy VM smoke scripts change live state; do not run them during agent work.

Gateway network policy is read once at startup. Nook network changes and admin commands stop the gateway first; direct out-of-band root changes using `container exec` require `nook gateway stop` too. Requests may wait up to 15 minutes for upstream response headers to accommodate model loading and non-streaming reasoning. Other Mac LAN addresses remain eligible when explicitly configured as services in LAN modes; blocking the bridge does not block every service on your Mac.
