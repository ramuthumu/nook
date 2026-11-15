import json
import os
from pathlib import Path
import stat
import subprocess
import tempfile
import unittest

NOOK_BIN = Path(__file__).resolve().parents[1] / "bin/nook"


class NookCLITests(unittest.TestCase):
    def run_with_fake_container(self, nook_args, inspect_doc=None):
        if inspect_doc is None:
            inspect_doc = [{
                "configuration": {"labels": {"dev.nook.managed": "true"}, "mounts": [], "ssh": False},
                "status": {"state": "running"},
            }]
        with tempfile.TemporaryDirectory() as tmp:
            tmp_path = Path(tmp)
            log_file = tmp_path / "calls.jsonl"
            inspect_file = tmp_path / "inspect.json"
            inspect_file.write_text(json.dumps(inspect_doc))
            fake_container = tmp_path / "container"
            fake_container.write_text(f"""#!/usr/bin/env python3
import json, sys
with open({str(log_file)!r}, "a") as f:
    f.write(json.dumps(sys.argv[1:]) + "\\n")
if sys.argv[1:3] == ["inspect", "nook"]:
    with open({str(inspect_file)!r}) as f:
        print(f.read())
""")
            fake_container.chmod(fake_container.stat().st_mode | stat.S_IEXEC)
            env = dict(os.environ)
            env["PATH"] = f"{tmp}:{env.get('PATH', '')}"
            # Never lock real state, stop a live gateway, or import host logins.
            env["NOOK_STATE_DIR"] = str(tmp_path / "state")
            env["NOOK_VAULT_DIR"] = str(tmp_path / "vault")
            env["HOME"] = str(tmp_path / "home")
            proc = subprocess.run([str(NOOK_BIN), *nook_args], env=env, capture_output=True, text=True)
            calls = []
            if log_file.exists():
                calls = [json.loads(line) for line in log_file.read_text().splitlines() if line.strip()]
            return proc, calls

    def test_network_mode_mapping(self):
        for choice, stored in [("lan", "lan-only"), ("lan+", "lan"), ("lanplus", "lan"), ("internet", "blocked"), ("lan-only", "lan-only")]:
            with self.subTest(choice=choice):
                proc, calls = self.run_with_fake_container(["network", choice])
                self.assertEqual(proc.returncode, 0, proc.stderr)
                exec_call = calls[-1]
                self.assertEqual(exec_call[-1], stored)
                self.assertIn("0:0", exec_call)

    def test_network_help_does_not_start_vm(self):
        proc, calls = self.run_with_fake_container(["network", "help"])
        self.assertEqual(proc.returncode, 0)
        self.assertEqual(calls, [])

    def test_refuses_unexpected_host_sharing(self):
        for change in [
            {"mounts": [{"source": "/Users/user"}]},
            {"ssh": True},
            {"publishedSockets": [{"source": "docker.sock"}]},
            {"labels": {}},
        ]:
            with self.subTest(change=change):
                cfg = {"labels": {"dev.nook.managed": "true"}, "mounts": [], "ssh": False}
                cfg.update(change)
                doc = [{"configuration": cfg, "status": {"state": "running"}}]
                proc, _ = self.run_with_fake_container(["status"], inspect_doc=doc)
                self.assertNotEqual(proc.returncode, 0)

    def test_running_machine_does_not_restart(self):
        proc, calls = self.run_with_fake_container(["start"])
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertNotIn(["start", "nook"], calls)

    def test_agent_commands_run_unprivileged_without_shell_interpolation(self):
        proc, calls = self.run_with_fake_container(["run", "codex", "$(touch /tmp/nope)"])
        self.assertEqual(proc.returncode, 0, proc.stderr)
        command = calls[-1]
        self.assertEqual(command[command.index("--user") + 1], "1000:1000")
        self.assertEqual(command[-4:], ["setpriv", "--no-new-privs", "codex", "$(touch /tmp/nope)"])


if __name__ == "__main__":
    unittest.main()
