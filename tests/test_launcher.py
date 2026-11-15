import importlib.machinery
import importlib.util
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch


launcher = Path(__file__).resolve().parents[1] / "bin/agent-box"
loader = importlib.machinery.SourceFileLoader("launcher", str(launcher))
spec = importlib.util.spec_from_loader(loader.name, loader)
module = importlib.util.module_from_spec(spec)
loader.exec_module(module)


class LauncherTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name).resolve()
        self.project = self.root / "project with spaces and $literal"
        self.project.mkdir()

    def options(self, *args):
        return module.parser().parse_args([
            "--project", str(self.project), "--state-dir", str(self.root / "state"), *args,
        ])

    def test_arguments_and_paths_are_not_shell_evaluated(self):
        command, home = module.prepare(self.options("codex", "exec", "$(touch /tmp/bad); 'hello'"))
        self.assertEqual(command[-3:], ["codex", "exec", "$(touch /tmp/bad); 'hello'"])
        self.assertIn(f"type=bind,source={self.project},target=" , " ".join(command))
        self.assertFalse(home.exists())

    def test_agent_homes_are_separate_and_projects_have_stable_paths(self):
        codex, codex_home = module.prepare(self.options("codex"))
        agy, agy_home = module.prepare(self.options("agy"))
        self.assertNotEqual(codex_home, agy_home)
        self.assertEqual(codex[codex.index("--workdir") + 1], agy[agy.index("--workdir") + 1])
        other = self.root / "other"
        other.mkdir()
        options = self.options("codex")
        options.project = other
        command, _ = module.prepare(options)
        self.assertNotEqual(codex[codex.index("--workdir") + 1], command[command.index("--workdir") + 1])

    def test_login_and_shell(self):
        command, _ = module.prepare(self.options("login", "codex"))
        self.assertEqual(command[-3:], ["codex", "login", "--device-auth"])
        command, home = module.prepare(self.options("shell", "agy", "sh", "-c", "echo ok"))
        self.assertEqual(home.name, "agy")
        self.assertEqual(command[-3:], ["sh", "-c", "echo ok"])

    def test_explicit_environment_and_loopback_ports(self):
        with patch.dict(os.environ, {"TEST_AGENT_KEY": "secret-not-in-argv"}):
            command, _ = module.prepare(self.options("--env", "TEST_AGENT_KEY", "--publish", "3000:8000", "agy"))
        self.assertIn("TEST_AGENT_KEY", command)
        self.assertNotIn("secret-not-in-argv", command)
        self.assertIn("127.0.0.1:3000:8000", command)

    def test_reject_unsafe_mounts_and_invalid_options(self):
        for args in [("--profile", "../codex", "agy"), ("--cpus", "0", "codex"),
                     ("--env", "KEY=value", "codex"), ("--publish", "0.0.0.0:80:80", "codex"),
                     ("--state-dir", str(self.project / "state"), "codex")]:
            with self.subTest(args=args), self.assertRaises(ValueError):
                module.prepare(self.options(*args))

    def test_external_worktree_fails_with_explanation(self):
        (self.project / ".git").write_text("gitdir: ../other/.git/worktrees/example\n")
        with self.assertRaisesRegex(ValueError, "standalone clone"):
            module.prepare(self.options("codex"))


if __name__ == "__main__":
    unittest.main()
