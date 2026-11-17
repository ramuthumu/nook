<p align="left">
  <img src="assets/logo.png" alt="Nook logo" width="120" />
</p>

# Nook

A persistent Linux development VM for coding agents on Apple Silicon. Repositories and tools live inside Linux; model service keys stay in the Mac Keychain.

Requires macOS 26+, Apple container, Go 1.26+, and Swift 6 (Command Line Tools) to build.

```sh
./macos/build_app.sh
open dist/Nook.app
# CLI: bin/nook, or Nook.app/Contents/MacOS/nook
bin/nook build
bin/nook create
bin/nook shell
```

The app bundle includes its CLI and image build resources. You can move it to Applications. The Apple container runtime remains a separately installed prerequisite. The local build is ad-hoc signed, not notarized for public distribution.

See [usage and security boundaries](NOOK.md) and [architecture](docs/architecture.md).

## Development

```sh
go test ./...
go vet ./...
./macos/build_app.sh
```

Tests use fake credentials and do not access your Keychain or change your VM. Live VM smoke scripts under `tests/` can change networking or restart the VM; use them only when no agent jobs are active. `nook doctor` checks configuration, not live isolation.
