"""Run before using Nook: briefly restarts it and switches its network policy."""
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
from pathlib import Path
import subprocess
import tempfile
import threading

launcher = Path(__file__).resolve().parents[1] / "bin/nook"


def run(*args, check=True):
    result = subprocess.run([str(launcher), *args], capture_output=True, text=True, timeout=60)
    if check and result.returncode:
        raise AssertionError(result.stdout + result.stderr)
    return result


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"nook-network-test")

    def log_message(self, *args):
        pass


config = json.loads(run("status").stdout)
assert not config["configuration"]["mounts"]
assert not config["configuration"]["ssh"]
gateway = config["status"]["networks"][0]["ipv4Gateway"]
server = HTTPServer((gateway, 0), Handler)
thread = threading.Thread(target=server.serve_forever, daemon=True)
thread.start()
url = f"http://{gateway}:{server.server_port}/"
original = run("network").stdout.strip()
try:
    run("run", "sh", "-c", '''set -eu
test "$(id -u)" = 1000
test "$(uname -m)" = aarch64
test -z "${SSH_AUTH_SOCK:-}"
test ! -e /Users/ramu
test ! -e /var/run/docker.sock
test "$(awk '/CapEff/ {print $2}' /proc/self/status)" = 0000000000000000
test "$(awk '/NoNewPrivs/ {print $2}' /proc/self/status)" = 1
test ! -w /etc/nook-network
printf persistent > "$HOME/.nook-smoke"
go version
codex --version
agy --version
''')
    run("network", "lan+")
    assert "nook-network-test" in run("run", "curl", "-fsS", "--max-time", "5", url).stdout
    run("network", "internet")
    assert run("run", "curl", "-fsS", "--max-time", "5", url, check=False).returncode != 0
    run("run", "curl", "-fsS", "--max-time", "15", "https://example.com")
    run("stop")
    assert run("network").stdout.strip() == "internet"
    run("run", "sh", "-c", 'test "$(cat "$HOME/.nook-smoke")" = persistent && rm "$HOME/.nook-smoke"')
    with tempfile.TemporaryDirectory(prefix="nook-transfer-") as temporary:
        host = Path(temporary)
        source = host / "sample project"
        source.mkdir()
        (source / "sample.txt").write_text("transfer-ok")
        guest = "/home/node/repos/nook-smoke-transfer"
        run("import", str(source), guest)
        try:
            run("run", "test", "-w", guest + "/sample.txt")
            run("export", guest, str(host / "exported"))
            assert (host / "exported/sample.txt").read_text() == "transfer-ok"
        finally:
            run("run", "rm", "-r", guest)
finally:
    run("network", original)
    server.shutdown()
    server.server_close()
print("PASS: VM isolation, non-root agents, LAN allow/block, internet/DNS, restart persistence, explicit import/export")
