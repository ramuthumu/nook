"""Integration checks against a running Apple container service and built image."""

import os
from pathlib import Path
import subprocess
import tempfile


launcher = Path(__file__).resolve().parents[1] / "bin/agent-box"
with tempfile.TemporaryDirectory(prefix="agent-box-smoke-") as temporary:
    root = Path(temporary).resolve()
    project = root / "project with spaces"
    project.mkdir()
    base = [str(launcher), "--project", str(project), "--state-dir", str(root / "state")]

    def run(*args):
        result = subprocess.run(
            [*base, *args], capture_output=True, text=True, timeout=90,
            env={**os.environ, "AGENT_BOX_TEST_SECRET": "must-not-be-forwarded"},
        )
        if result.returncode:
            raise AssertionError(result.stdout + result.stderr)
        return result.stdout

    assert "codex-cli" in run("codex", "--version")
    assert run("agy", "--version").strip()
    run("shell", "codex", "sh", "-c", '''set -eu
test "$(id -u)" = 1000
test "$(uname -m)" = aarch64
test -z "${AGENT_BOX_TEST_SECRET:-}"
test ! -e /Users/ramu
test ! -e /var/run/docker.sock
test "$(awk '/CapEff/ {print $2}' /proc/self/status)" = 0000000000000000
printf project-data > project-marker
printf home-data > "$HOME/home-marker"
git init -q
git status --porcelain
''')
    assert (project / "project-marker").read_text() == "project-data"
    run("shell", "codex", "sh", "-c", '''set -eu
test "$(cat project-marker)" = project-data
test "$(cat "$HOME/home-marker")" = home-data
''')
    run("shell", "agy", "sh", "-c", '''set -eu
test -f project-marker
test ! -e "$HOME/home-marker"
''')
print("PASS: both CLIs, ARM64, non-root, dropped capabilities, project writes, persistent home, agent isolation, no implicit host secrets")
