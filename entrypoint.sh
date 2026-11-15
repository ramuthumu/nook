#!/bin/sh
set -eu
umask 077
mkdir -p "$HOME/.codex" "$HOME/.local/bin"
export PATH="$HOME/.local/bin:$PATH"
exec "$@"
