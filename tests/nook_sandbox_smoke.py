"""Exercise Codex sandbox execution and enforcement without a model request."""
from pathlib import Path
import subprocess

launcher = Path(__file__).resolve().parents[1] / "bin/nook"
code = '''
from pathlib import Path
import subprocess
import tempfile
with tempfile.TemporaryDirectory(prefix=".nook-sandbox-check-", dir=Path.home()) as temporary:
    target = str(Path(temporary) / "denied")
    result = subprocess.run([
        "codex", "sandbox", "--", "sh", "-c",
        'if touch "$1" 2>/dev/null; then echo "ERROR: sandbox allowed write outside workspace"; exit 1; fi; echo "PASS: Codex sandbox executes and blocks writes outside workspace"',
        "test", target,
    ], check=True)
    assert not Path(target).exists()
subprocess.run(["ps", "-o", "pid=,comm="], check=True, stdout=subprocess.DEVNULL)
'''
subprocess.run([str(launcher), "run", "python3", "-c", code], check=True)
