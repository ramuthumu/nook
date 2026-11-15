"""Check strict LAN-only mode without ever enabling public internet access."""
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
from pathlib import Path
import subprocess
import threading

launcher = Path(__file__).resolve().parents[1] / "bin/nook"


def run(*args, check=True):
    result = subprocess.run([str(launcher), *args], capture_output=True, text=True, timeout=30)
    if check and result.returncode:
        raise AssertionError(result.stdout + result.stderr)
    return result


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        self.send_response(200)
        self.end_headers()
        self.wfile.write(b"local-only-test")

    def log_message(self, *args):
        pass


assert run("network").stdout.strip() == "lan"
config = json.loads(run("status").stdout)
gateway = config["status"]["networks"][0]["ipv4Gateway"]
server = HTTPServer((gateway, 0), Handler)
threading.Thread(target=server.serve_forever, daemon=True).start()
try:
    url = f"http://{gateway}:{server.server_port}/"
    assert "local-only-test" in run("run", "curl", "--noproxy", "*", "-fsS", "--max-time", "4", url).stdout
    for target in ["https://1.1.1.1", "https://example.com", "https://[2606:4700:4700::1111]", "http://100.100.100.100"]:
        assert run("run", "curl", "--noproxy", "*", "-kfsS", "--max-time", "4", target, check=False).returncode != 0, target
    # Inspect the enforced policy too: IPv6 might otherwise fail merely for lack of routing.
    for command in ["iptables", "ip6tables"]:
        rules = run("admin", command, "-S", "OUTPUT").stdout
        assert "-P OUTPUT DROP" in rules
        assert rules.strip().splitlines()[-1].startswith("-A OUTPUT -j REJECT")
        assert "-A OUTPUT -j ACCEPT" not in rules
        assert "--dport 53" not in rules  # no public-DNS exception
    assert run("run", "iptables", "-F", "OUTPUT", check=False).returncode != 0
finally:
    server.shutdown()
    server.server_close()
print("PASS: LAN service reachable; public IPv4/IPv6, web and Tailscale blocked; no DNS bypass; non-root cannot change firewall")
