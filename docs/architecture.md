# Architecture

Nook has one persistent VM and one host service. The Go CLI controls VM lifecycle and starts the service on demand. The Swift app invokes the same CLI. Apple container supplies virtualization; Nook does not implement a hypervisor.

- `cmd/nook/main.go`: CLI and Apple container execution.
- `cmd/nook/services.go`: service metadata, atomic configuration writes, Keychain references.
- `cmd/nook/gateway.go`: shared gateway lifecycle, host-only control socket, network policy and model routes.
- `internal/keychain`: native macOS credential storage.
- `cmd/nook/credentials.go`: legacy OAuth compatibility.
- `vm/`: guest image and firewall setup.
- `macos/`: app and local bundle packaging.

The guest receives a gateway capability token. A request names a configured service and a supported operation. The gateway loads VM policy at startup, resolves and checks upstream addresses, attaches the upstream credential, and forwards the response. It does not accept arbitrary upstream URLs or forward arbitrary guest headers. The host control socket is not exposed to the VM.

State mutations use a host file lock and atomic JSON replacement. OAuth refresh and interactive login use a separate vault lock, shared by sessions using that vault. Network changes stop the gateway before changing the guest policy, terminating active proxied connections. Each upstream request has a fresh transport; checked DNS addresses cannot be replaced by a second resolution or reused from a pool under a different policy.

Scope: one Mac, one VM, shared service permissions. Not implemented: per-agent capabilities, request budgets, snapshots, full Dev Container support, transparent OAuth brokering, a service-management GUI, or distribution notarization.

## 1. High-Level System & Trust Boundaries

```mermaid
flowchart LR
    subgraph Mac["MacBook Host (Trusted)"]
        App["Nook.app (SwiftUI)\nmacos/NookApp"]
        CLI["nook CLI (Go)\ncmd/nook/main.go"]
        KC["macOS Keychain\ninternal/keychain"]
        State["~/Library/Application Support/Nook\nservices.json + vault/"]
        GW["nook gateway serve\n192.168.64.1:47621 + gateway.sock"]
    end

    subgraph VM["Nook Linux VM (Apple container 'nook')"]
        Boot["PID 1: agent-vm-boot\nvm/boot.sh (iptables/ip6tables)"]
        Secrets["/run/nook-secrets (RAM tmpfs)\ncodex (0:1001) | agy (1000:1000 or 0:1002)"]
        Shell["User Sessions (UID 1000 'node')\nnook shell | codex | agy | pi"]
        Repos["/home/node/repos\nPersistent Git Workspaces"]
    end

    App -->|"spawns"| CLI
    CLI -->|"reads/writes API keys"| KC
    CLI -->|"locks & updates"| State
    CLI -->|"starts/stops via gateway.sock"| GW
    GW -->|"fetches upstream API key"| KC
    CLI -->|"container exec (setpriv --no-new-privs)"| Shell
    CLI -->|"stages tokens"| Secrets
    Shell -->|"reads"| Secrets
    Shell -->|"works in"| Repos
    Shell -->|"HTTP + NOOK_GATEWAY_TOKEN"| GW
    Boot -.->|"enforces egress policy"| Shell
```

## 2. Model Service Gateway Request Flow (`nook service`)

```mermaid
sequenceDiagram
    autonumber
    participant Agent as Agent in VM (UID 1000)
    participant GW as Host Gateway (192.168.64.1:47621)
    participant KC as macOS Keychain
    participant DNS as DNS + policyDial
    participant API as Upstream Model API (OpenRouter / Ollama)

    Agent->>GW: POST /services/openrouter/chat/completions (Bearer NOOK_GATEWAY_TOKEN)
    GW->>GW: Verify NOOK_GATEWAY_TOKEN (constant-time)
    GW->>GW: Check allowed route (modelOperation, no query/Upgrade)
    GW->>KC: Fetch real API key for "service/openrouter"
    KC-->>GW: Upstream API key
    GW->>DNS: Resolve hostname & check every IP against active network mode
    DNS-->>GW: Verified IP address (blocks 192.168.64.1, loopback, link-local, etc.)
    GW->>API: Dial verified IP directly + inject "Authorization: Bearer <Real Key>"
    API-->>GW: Stream response (blocks 3xx redirects)
    GW-->>Agent: Forward response stream
```

## 3. OAuth Credential Lifecycle (`nook login` & `keep-refresh`)

```mermaid
flowchart TD
    Vault["Mac Vault\n~/Library/Application Support/Nook/vault/\ncodex-auth.json & agy-oauth.json"]
    Refresh["Mac Pre-Sync Check\nRefresh token if expiring soon"]
    Mode{"keep-refresh enabled?\n(nook login keep-refresh on)"}

    CodexStage["Codex (/run/nook-secrets/codex)\nAlways strips refresh_token\nOwned by 0:1001 (chmod 640)"]
    AgyStrict["Agy Default (/run/nook-secrets/agy)\nStrips refresh_token\nOwned by 0:1002 (chmod 640)"]
    AgyKeep["Agy Keep-Refresh (/run/nook-secrets/agy)\nKeeps refresh_token for in-VM refresh\nOwned by 1000:1000 (chmod 600)"]

    Vault --> Refresh
    Refresh -->|"codex (rotating token)"| CodexStage
    Refresh -->|"agy"| Mode
    Mode -->|"off (default)"| AgyStrict
    Mode -->|"on"| AgyKeep
```

## 4. Network Modes & Egress Enforcement

```mermaid
flowchart TD
    Cmd["nook network mode"] --> StopGW["1. Stop Host Gateway\n(terminates active proxy streams)"]
    StopGW --> Apply["2. Write /etc/nook-network &\nrun agent-vm-boot --firewall-only"]

    Apply --> LAN["lan (stored: lan-only) [Default]\n- Allows RFC1918 private LAN + IPv6 ULA/link-local\n- Blocks public internet & public DNS\n- Gateway allows private LAN services (e.g. Ollama)"]
    Apply --> LANPlus["lan+ (stored: lan)\n- Allows both private LAN and public internet\n- Gateway allows any global unicast (LAN + internet)"]
    Apply --> Internet["internet (stored: blocked)\n- Allows 192.168.64.1:47621 (Host Gateway)\n- Blocks all RFC1918 private LAN, loopback, link-local, CGNAT\n- Allows public IPv4 & global IPv6 (2000::/3)"]
```

## File Map

| File | Role |
| :--- | :--- |
| `cmd/nook/main.go` | CLI parser, VM lifecycle (`build`, `create`, `start`, `stop`), `exec` runner, `network`, `update`, `import`/`export` |
| `cmd/nook/gateway.go` | Host reverse proxy (`192.168.64.1:47621`), Unix control socket (`gateway.sock`), DNS/IP policy enforcement |
| `cmd/nook/services.go` | `nook service add/list/remove`, `services.json` management, Keychain integration |
| `cmd/nook/credentials.go` | `codex` and `agy` OAuth vault management, token refresh, `/run/nook-secrets` staging |
| `internal/keychain/keychain.go` | Native macOS `Security.framework` wrapper (`dev.nook.services`) |
| `vm/boot.sh` | Container PID 1 script: sets up `iptables`/`ip6tables` rules and drops privileges |
| `macos/NookApp/Sources/NookApp/NookApp.swift` | macOS SwiftUI desktop app wrapping `nook` terminal tabs (`shell`, `codex`, `agy`), network picker, and drag-and-drop import/export |
