"""Tests of the Claude Code hook claude-steps.py: python3 hooks/claude-steps.test.py"""
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("claude-steps.py")
CLEAR_HERDR = "herdr workspace report-metadata w1 --source mxrpr.projects --clear-token project_steps"


def todos(*statuses):
    return {"session_id": "s1", "hook_event_name": "PostToolUse", "tool_name": "TodoWrite",
            "tool_input": {"todos": [{"content": f"step {i}", "status": s} for i, s in enumerate(statuses)]}}


class ClaudeSteps(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.dir = Path(tmp.name)
        self.bin = self.dir / "bin"
        self.bin.mkdir()
        self.log = self.dir / "calls"
        for name in ("hc", "herdr"):
            self.fake(name)
        # From scratch: the real HC_TERMINAL_ID or HERDR_* must not reach a real app or Herdr.
        self.env = {"PATH": str(self.bin), "HOME": str(self.dir), "CLAUDE_CONFIG_DIR": str(self.dir / "claude")}

    def fake(self, name, code=0):
        path = self.bin / name
        # Its output must reach neither Claude (stdout) nor the hook's one line on stderr.
        path.write_text(f'#!/bin/sh\nprintf "%s\\n" "{name} $*" >> "{self.log}"\necho out; echo err >&2\nexit {code}\n')
        path.chmod(0o755)

    def tasks(self, session, *statuses):
        folder = self.dir / "claude" / "tasks" / session
        folder.mkdir(parents=True)
        (folder / ".lock").write_text("")
        for i, s in enumerate(statuses, 1):
            (folder / f"{i}.json").write_text(json.dumps({"id": str(i), "subject": "x", "status": s}))

    def run_hook(self, event, hc=True, herdr=True):
        env = dict(self.env)
        if hc:
            env["HC_TERMINAL_ID"] = "t7"
        if herdr:
            env.update(HERDR_ENV="1", HERDR_WORKSPACE_ID="w1")
        stdin = event if isinstance(event, str) else json.dumps(event)
        result = subprocess.run([sys.executable, str(SCRIPT)], input=stdin, capture_output=True, text=True, env=env,
                                timeout=10)
        calls = self.log.read_text().splitlines() if self.log.exists() else []
        return result, calls

    def test_todos(self):
        result, calls = self.run_hook(todos("completed", "in_progress", "pending"), herdr=False)
        self.assertEqual((result.returncode, result.stdout, result.stderr), (0, "", ""))
        self.assertEqual(calls, ["hc label t7 projects.steps=1/3"])

    def test_steps(self):
        event = {"session_id": "s1", "hook_event_name": "PostToolUse", "tool_name": "PanePlan",
                 "tool_input": {"steps": [{"text": "a", "status": "completed"}, {"text": "b", "status": "completed"},
                                          {"text": "c", "status": "pending"}]}}
        result, calls = self.run_hook(event, hc=False)
        self.assertEqual(result.returncode, 0)
        self.assertEqual(calls, ["herdr workspace report-metadata w1 --source mxrpr.projects --token project_steps=2/3"])

    def test_task_files_of_the_session(self):
        self.tasks("s1", "completed", "in_progress", "pending", "pending")
        self.tasks("s2", "completed")
        event = {"session_id": "s1", "hook_event_name": "PostToolUse", "tool_name": "TaskUpdate",
                 "tool_input": {"taskId": "1", "status": "completed"}}
        result, calls = self.run_hook(event)
        self.assertEqual(result.returncode, 0)
        self.assertEqual(calls, ["hc label t7 projects.steps=1/4",
                                 "herdr workspace report-metadata w1 --source mxrpr.projects --token project_steps=1/4"])

    def test_all_done_clears(self):
        result, calls = self.run_hook(todos("completed", "completed"))
        self.assertEqual(result.returncode, 0)
        self.assertEqual(calls, ["hc label t7 projects.steps=", CLEAR_HERDR])

    def test_session_end_clears(self):
        self.tasks("s1", "pending")
        result, calls = self.run_hook({"session_id": "s1", "hook_event_name": "SessionEnd"})
        self.assertEqual(result.returncode, 0)
        self.assertEqual(calls, ["hc label t7 projects.steps=", CLEAR_HERDR])

    def test_session_start(self):
        result, calls = self.run_hook({"session_id": "s1", "hook_event_name": "SessionStart", "source": "clear"})
        self.assertEqual((result.returncode, result.stdout), (0, ""))
        self.assertEqual(calls, ["hc label t7 projects.steps=", CLEAR_HERDR])
        self.log.unlink()
        self.tasks("s1", "completed", "pending")  # resumed
        result, calls = self.run_hook({"session_id": "s1", "hook_event_name": "SessionStart", "source": "resume"}, hc=False)
        self.assertEqual(calls, ["herdr workspace report-metadata w1 --source mxrpr.projects --token project_steps=1/2"])

    def test_subagent_ignored(self):
        event = dict(todos("pending"), agent_id="a1")
        result, calls = self.run_hook(event)
        self.assertEqual((result.returncode, calls), (0, []))

    def test_neither_target_sends_nothing(self):
        self.env["HERDR_WORKSPACE_ID"] = "w1"  # without HERDR_ENV=1
        result, calls = self.run_hook(todos("pending"), hc=False, herdr=False)
        self.assertEqual((result.returncode, result.stderr, calls), (0, "", []))

    def test_herdr_bin_path(self):
        self.fake("herdr-test")
        self.env["HERDR_BIN_PATH"] = str(self.bin / "herdr-test")
        result, calls = self.run_hook(todos("pending"), hc=False)
        self.assertEqual(result.returncode, 0)
        self.assertEqual(calls, ["herdr-test workspace report-metadata w1 --source mxrpr.projects --token project_steps=0/1"])

    def test_missing_or_failing_hc_still_tells_herdr(self):
        for name, setup in {"missing": lambda: (self.bin / "hc").unlink(), "failing": lambda: self.fake("hc", 3)}.items():
            with self.subTest(name):
                setup()
                result, calls = self.run_hook(todos("completed", "pending"))
                self.assertEqual((result.returncode, result.stdout), (1, ""))
                self.assertRegex(result.stderr, r"^claude-steps: hc: [^\n]+\n$")
                self.assertEqual(calls[-1], "herdr workspace report-metadata w1 --source mxrpr.projects --token project_steps=1/2")

    def test_bad_json(self):
        for stdin in ("{not json", "[1, 2]", ""):
            with self.subTest(stdin):
                result, calls = self.run_hook(stdin)
                self.assertEqual((result.returncode, result.stdout, calls), (1, "", []))
                self.assertRegex(result.stderr, r"^claude-steps: [^\n]+\n$")

    def test_bad_session_id(self):
        self.tasks(".x", "pending")  # would be read as tasks/.x
        (self.dir / "claude" / "s1").mkdir()  # tasks/../s1
        for session in ("../s1", ".x", "a/b", "", None, 5):
            with self.subTest(session):
                result, calls = self.run_hook({"session_id": session, "hook_event_name": "SessionStart"})
                self.assertEqual((result.returncode, result.stdout, calls), (1, "", []))
                self.assertIn("bad session_id", result.stderr)


if __name__ == "__main__":
    unittest.main()
