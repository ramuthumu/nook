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
