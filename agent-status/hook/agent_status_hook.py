#!/usr/bin/env python3
"""Claude Code / Codex hook: write per-session status file for AgentStatus.exe.

Usage (from hooks config):  python agent_status_hook.py <claude|codex> <EventName>
Reads hook JSON payload from stdin. Always exits 0. Prints only once per
session, on UserPromptSubmit, when the project README.md has no goal.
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


def read_goal(cwd):
    # First non-empty line of <cwd>\.agent-goal; missing file -> "".
    try:
        with open(os.path.join(cwd, ".agent-goal"), encoding="utf-8-sig") as f:
            for line in f:
                if line.strip():
                    return line.strip()[:120]
    except Exception:
        pass
    return ""


HOME = os.path.expanduser("~")
# Tool folders and Codex auto-created chat folders are not projects.
NO_README_DIRS = [os.path.join(HOME, d) for d in (".claude", ".codex", os.path.join("Documents", "Codex"))]

GOAL_PROMPT = (
    "[Agent Status] 此專案的 README.md 沒有專案目的。"
    "完成使用者這次的要求後，請依你對這個專案的了解，在 README.md 第一個標題下補一段一句話的專案目的"
    "（寫成一般段落，不要用清單或表格）；README.md 不存在就新建，只放標題與這一段。"
    "不清楚專案在做什麼時，先問使用者，不要猜。"
)


def readme_goal(cwd):
    # Same rule as readmeGoal in main.go: first body paragraph line.
    try:
        with open(os.path.join(cwd, "README.md"), encoding="utf-8-sig") as f:
            in_code = False
            for line in f:
                line = line.strip()
                if line.startswith("```"):
                    in_code = not in_code
                    continue
                if in_code or not line or line[0] in "#![<>|-*+":
                    continue
                return line
    except Exception:
        pass
    return ""


def needs_goal_prompt(cwd):
    if not os.path.isdir(cwd) or os.path.normcase(os.path.abspath(cwd)) == os.path.normcase(HOME):
        return False
    c = os.path.normcase(os.path.abspath(cwd))
    if any(c == os.path.normcase(d) or c.startswith(os.path.normcase(d) + os.sep) for d in NO_README_DIRS):
        return False
    return not read_goal(cwd) and not readme_goal(cwd)


def norm_status(s):
    s = str(s or "").lower()
    if s in ("completed", "done"):
        return "completed"
    if s in ("in_progress", "in-progress", "active"):
        return "in_progress"
    return "pending"


def to_steps(items, text_key):
    return [{"content": str(i.get(text_key) or "")[:200], "status": norm_status(i.get("status"))}
            for i in items[:50] if isinstance(i, dict)]


def update_steps(steps, tool_name, inp):
    """Return the new step list after a to-do tool call, or the old list unchanged."""
    if isinstance(inp, str):
        inp = json.loads(inp)
    if not isinstance(inp, dict):
        return steps
    if tool_name == "TodoWrite" and isinstance(inp.get("todos"), list):
        return to_steps(inp["todos"], "content")
    if not tool_name.endswith("update_plan"):
        return steps
    if isinstance(inp.get("items"), list):          # Claude desktop app
        return to_steps(inp["items"], "content")
    if isinstance(inp.get("plan"), list):           # Codex
        return to_steps(inp["plan"], "step")
    steps = [dict(s) for s in steps]
    if inp.get("advance"):
        cur = next((i for i, s in enumerate(steps) if s["status"] == "in_progress"), None)
        if cur is not None:
            steps[cur]["status"] = "completed"
        nxt = next((s for s in steps if s["status"] == "pending"), None)
        if nxt:
            nxt["status"] = "in_progress"
    for n in inp.get("done") or []:
        if isinstance(n, int) and 1 <= n <= len(steps):
            steps[n - 1]["status"] = "completed"
    n = inp.get("start")
    if isinstance(n, int) and 1 <= n <= len(steps):
        steps[n - 1]["status"] = "in_progress"
    return steps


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
    if event in ("SessionStart", "UserPromptSubmit") or "goal" not in old:
        goal = read_goal(cwd)
    else:
        goal = old.get("goal", "")
    goal_prompted = bool(old.get("goal_prompted"))
    prompt_now = event == "UserPromptSubmit" and not goal_prompted and needs_goal_prompt(cwd)
    steps = old.get("steps") or []
    if event == "PostToolUse":
        try:
            steps = update_steps(steps, str(payload.get("tool_name") or ""), payload.get("tool_input"))
        except Exception:
            pass

    data = {
        "tool": tool,
        "session_id": session_id,
        "cwd": cwd,
        "branch": branch,
        "state": state,
        "event": event,
        "label": session_id[-6:],
        "goal": goal,
        "steps": steps,
        "goal_prompted": goal_prompted or prompt_now,
    }

    os.makedirs(STATUS_DIR, exist_ok=True)
    tmp = f"{path}.{os.getpid()}.tmp"
    with open(tmp, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False)
    os.replace(tmp, path)

    if prompt_now:
        out = {"hookSpecificOutput": {"hookEventName": "UserPromptSubmit", "additionalContext": GOAL_PROMPT}}
        sys.stdout.buffer.write(json.dumps(out, ensure_ascii=False).encode("utf-8"))


if __name__ == "__main__":
    try:
        main()
    except Exception:
        pass
    sys.exit(0)
