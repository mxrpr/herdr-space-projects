#!/usr/bin/env python3
"""Claude Code hook: shows how many steps of the agent's plan are done ("3/7") beside its space.

It reads the hook's event on stdin, counts the steps of the session's step list (TodoWrite's
todos, a tool's steps, else the task files of the session) and sets the label projects.steps of the
desktop app's terminal and the token project_steps of terminal Herdr's space. With no steps, or all
done, it clears them. A subagent's call changes nothing. The setup is in README.md, "Step progress".
A failure prints one line on stderr and exits with 1, which Claude Code ignores.
"""
import fcntl
import json
import os
import subprocess
import sys
from pathlib import Path


def statuses(event):
    """The statuses of the session's steps, in no order."""
    if event.get("hook_event_name") == "SessionEnd":
        return []
    tool_input = event.get("tool_input")
    if isinstance(tool_input, dict):
        for key in ("todos", "steps"):
            if isinstance(tool_input.get(key), list):
                return [s.get("status") for s in tool_input[key] if isinstance(s, dict)]
    session = event.get("session_id")
    # It names a folder: nothing that could leave the tasks folder.
    if not isinstance(session, str) or not session or "/" in session or session.startswith("."):
        raise ValueError(f"bad session_id {session!r}")
    config = os.environ.get("CLAUDE_CONFIG_DIR") or Path.home() / ".claude"
    tasks = Path(config, "tasks", session)
    if not tasks.is_dir():
        return []
    found = []
    for path in tasks.glob("*.json"):
        task = json.loads(path.read_text(encoding="utf-8"))
        if isinstance(task, dict):
            found.append(task.get("status"))
    return found


def value(steps):
    """ "done/total", or "" (clear) with no steps or all done: the done sign says that already."""
    done = steps.count("completed")
    return f"{done}/{len(steps)}" if done < len(steps) else ""


def send(text):
    """Tells the app and terminal Herdr, whichever this runs in; the errors of both."""
    calls = []
    if os.environ.get("HC_TERMINAL_ID"):
        calls.append(["hc", "label", os.environ["HC_TERMINAL_ID"], "projects.steps=" + text])
    if os.environ.get("HERDR_ENV") == "1" and os.environ.get("HERDR_WORKSPACE_ID"):
        token = ["--token", "project_steps=" + text] if text else ["--clear-token", "project_steps"]
        herdr = os.environ.get("HERDR_BIN_PATH") or "herdr"
        space = os.environ["HERDR_WORKSPACE_ID"]
        calls.append([herdr, "workspace", "report-metadata", space, "--source", "mxrpr.projects", *token])
    errors = []
    for args in calls:
        try:
            # Not on stdout: Claude Code reads a SessionStart hook's stdout as context.
            subprocess.run(args, stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                           timeout=2, check=True)
        except (OSError, subprocess.SubprocessError) as e:
            errors.append(f"{args[0]}: {e}")
    return errors


def main():
    try:
        event = json.load(sys.stdin)
        if not isinstance(event, dict):
            raise ValueError("the event is not a JSON object")
        if event.get("agent_id"):
            return 0  # a subagent's list must not replace the agent's
        # Hooks of parallel calls run at once: in turn, the last one sends the newest state.
        with open(__file__, "rb") as lock:
            fcntl.flock(lock, fcntl.LOCK_EX)
            errors = send(value(statuses(event)))
    except (ValueError, OSError) as e:
        errors = [str(e)]
    if errors:
        print("claude-steps: " + "; ".join(errors).replace("\n", " "), file=sys.stderr)
        return 1  # not 2: that would block Claude
    return 0


if __name__ == "__main__":
    sys.exit(main())
