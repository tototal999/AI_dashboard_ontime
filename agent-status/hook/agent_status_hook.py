#!/usr/bin/env python3
"""Claude Code / Codex hook: write per-session status file for AgentStatus.exe.

Usage (from hooks config):  python agent_status_hook.py <claude|codex> <EventName>
Reads hook JSON payload from stdin. Never prints, always exits 0.
"""
import json
import os
import subprocess
import sys

# Windows native: same folder AgentStatus.exe reads (%USERPROFILE%\.agent-status)
STATUS_DIR = os.environ.get("AGENT_STATUS_DIR") or os.path.join(os.path.expanduser("~"), ".agent-status")

STATE_BY_EVENT = {
    "UserPromptSubmit": "running",
    "PostToolUse": "running",
    "Notification": "blocked",
    "PermissionRequest": "blocked",
    "SessionStart": "waiting",
    "Stop": "waiting",
}


def git_branch(cwd):
    try:
        r = subprocess.run(
            ["git", "-C", cwd, "rev-parse", "--abbrev-ref", "HEAD"],
            capture_output=True, text=True, timeout=2,
        )
        return r.stdout.strip() if r.returncode == 0 else ""
    except Exception:
        return ""


def main():
    tool = sys.argv[1] if len(sys.argv) > 1 else "unknown"
    # Read bytes: Windows stdin defaults to cp950, the payload is UTF-8.
    raw = sys.stdin.buffer.read().decode("utf-8", errors="replace")
    payload = json.loads(raw) if raw.strip() else {}
    event = sys.argv[2] if len(sys.argv) > 2 else payload.get("hook_event_name", "")

    session_id = str(payload.get("session_id") or "")
    if not session_id:
        return
    safe_id = "".join(c for c in session_id if c.isalnum() or c in "-_")
    path = os.path.join(STATUS_DIR, f"{tool}-{safe_id}.json")

    if event == "SessionEnd":
        try:
            os.remove(path)
        except FileNotFoundError:
            pass
        return

    state = STATE_BY_EVENT.get(event)
    if state is None:
        return

    old = {}
    try:
        with open(path, encoding="utf-8") as f:
            old = json.load(f)
    except Exception:
        pass

    cwd = payload.get("cwd") or os.getcwd()
    if event in ("SessionStart", "UserPromptSubmit") or "branch" not in old:
        branch = git_branch(cwd)
    else:
        branch = old.get("branch", "")

    data = {
        "tool": tool,
        "session_id": session_id,
        "cwd": cwd,
        "branch": branch,
        "state": state,
        "event": event,
        "label": session_id[-6:],
    }

    os.makedirs(STATUS_DIR, exist_ok=True)
    tmp = f"{path}.{os.getpid()}.tmp"
    with open(tmp, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False)
    os.replace(tmp, path)


if __name__ == "__main__":
    try:
        main()
    except Exception:
        pass
    sys.exit(0)
