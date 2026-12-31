#!/usr/bin/env python3
"""Claude Code / Codex hook: write per-session status file for AgentStatus.exe.

Usage (from hooks config):  python agent_status_hook.py <claude|codex> <EventName>
Reads hook JSON payload from stdin. Always exits 0. Prints only once per
session, on UserPromptSubmit, when the project README.md has no goal.
"""
import glob
import json
import msvcrt
import os
import re
import subprocess
import sys
import tempfile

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
# Temp folders (Claude scratchpad, test runs) are not projects either.
NO_README_DIRS.append(tempfile.gettempdir())
# Codex desktop runs background work (no thread, no rollout) with cwd in its install folder.
CODEX_INSTALL_DIR = os.path.join(os.environ.get("LOCALAPPDATA") or os.path.join(HOME, "AppData", "Local"), "OpenAI", "Codex")


def under(path, root):
    p, r = os.path.normcase(os.path.abspath(path)), os.path.normcase(os.path.abspath(root))
    return p == r or p.startswith(r + os.sep)

GOAL_PROMPT = (
    "[Agent Status] 此專案的 README.md 沒有專案目的。"
    "完成使用者這次的要求後，若使用者或專案文件已說明這個專案要做什麼，"
    "在 README.md 第一個標題下補一段一句話的專案目的（寫成一般段落，不要用清單或表格）；"
    "README.md 不存在就新建，只放標題與這一段。"
    "只能從程式碼推測專案目的時，不要寫 README.md，在回覆最後問使用者這個專案的目的。"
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


NEXT_LINE = re.compile(r"^\s*\**下一步\**\s*[:：]\s*(.*)$")
TAIL_BYTES = 256 * 1024


def tail_lines(path):
    """Whole lines in the last TAIL_BYTES of a JSONL file; [] when it cannot be read."""
    try:
        with open(path, "rb") as f:
            size = f.seek(0, os.SEEK_END)
            f.seek(max(0, size - TAIL_BYTES))
            lines = f.read().decode("utf-8", errors="replace").splitlines()
    except Exception:
        return []
    return lines[1:] if size > TAIL_BYTES else lines  # first line is cut in the middle


def last_assistant_text(payload):
    """Codex sends last_assistant_message; Claude Code sends transcript_path (JSONL)."""
    text = payload.get("last_assistant_message")
    if isinstance(text, str) and text.strip():
        return text
    path = payload.get("transcript_path")
    if not path:
        return ""
    for line in reversed(tail_lines(path)):
        try:
            entry = json.loads(line)
        except ValueError:
            continue
        if entry.get("type") != "assistant":
            continue
        content = (entry.get("message") or {}).get("content")
        if isinstance(content, list):
            for c in reversed(content):
                if isinstance(c, dict) and c.get("type") == "text" and c.get("text", "").strip():
                    return c["text"]
    return ""


def codex_rollout(session_id):
    """The Codex rollout file whose name ends with the session id, or ""."""
    home = os.environ.get("CODEX_HOME") or os.path.join(HOME, ".codex")
    found = glob.glob(os.path.join(glob.escape(home), "sessions", "*", "*", "*", f"rollout-*{glob.escape(session_id)}.jsonl"))
    return max(found, key=os.path.getmtime) if found else ""


def context_usage(tool, payload):
    """(tokens in the context, context window or 0 when unknown) after the last model call."""
    path = payload.get("transcript_path") or (codex_rollout(str(payload.get("session_id") or "")) if tool == "codex" else "")
    for line in reversed(tail_lines(path) if path else []):
        try:
            e = json.loads(line)
        except ValueError:
            continue
        p = e.get("payload") or {}
        if e.get("type") == "event_msg" and p.get("type") == "token_count" and p.get("info"):
            info = p["info"]
            return int((info.get("last_token_usage") or {}).get("total_tokens") or 0), int(info.get("model_context_window") or 0)
        u = (e.get("message") or {}).get("usage") if e.get("type") == "assistant" and not e.get("isSidechain") else None
        if u:
            keys = ("input_tokens", "cache_read_input_tokens", "cache_creation_input_tokens", "output_tokens")
            return sum(int(u.get(k) or 0) for k in keys), 0
    return 0, 0


def next_action(text):
    # Last line that starts with 下一步： (the closing line CLAUDE.md asks for).
    for line in reversed(text.splitlines()):
        m = NEXT_LINE.match(line)
        if m:
            return m.group(1).replace("**", "").replace("`", "").strip()[:200]
    return ""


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
        for p in (path, path + ".lock"):
            try:
                os.remove(p)
            except OSError:
                pass
        return

    state = STATE_BY_EVENT.get(event)
    if state is None:
        return
    if payload.get("cwd") and under(payload["cwd"], CODEX_INSTALL_DIR):
        return

    # Two hooks of one session can run at once (update_plan next to another tool call).
    # Hold a lock from reading the old file to writing the new one, or one write is lost.
    # LK_LOCK retries for about 10 seconds, then raises and the hook exits without writing.
    os.makedirs(STATUS_DIR, exist_ok=True)
    lock = open(path + ".lock", "a+")
    msvcrt.locking(lock.fileno(), msvcrt.LK_LOCK, 1)

    old = {}
    try:
        with open(path, encoding="utf-8") as f:
            old = json.load(f)
    except Exception:
        pass

    # Claude Code also notifies when a finished session sits idle: that needs no approval.
    idle = event == "Notification" and (payload.get("notification_type") == "idle_prompt"
                                        or "waiting for your input" in str(payload.get("message") or ""))
    if idle and old.get("state") != "blocked":
        state = "waiting"

    # /compact and auto-compact also send SessionStart, but the session goes on: only its context starts again.
    compacted = event == "SessionStart" and payload.get("source") == "compact"
    if compacted:
        state = old.get("state") or state

    # payload cwd follows the shell's cd; keep the folder the session started in.
    if (event == "SessionStart" and not compacted) or not old.get("cwd"):
        cwd = payload.get("cwd") or os.getcwd()
    else:
        cwd = old["cwd"]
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
    # What this session does next: set when the agent stops or asks, cleared when the user sends a prompt.
    if event == "Stop":
        action = next_action(last_assistant_text(payload))
    elif event == "Notification" and not idle:
        action = str(payload.get("message") or "")[:200]
    elif event == "PermissionRequest":
        action = ("核准 " + str(payload.get("tool_name") or "")).strip()
    elif event in ("UserPromptSubmit", "SessionStart") and not compacted:
        action = ""
    else:
        action = old.get("next_action", "")
    # Context size: read when the agent stops; a new or compacted session starts again from 0.
    # Antigravity's adapter sends token_usage itself; it has no transcript_path here.
    if event == "Stop":
        usage = payload.get("token_usage") if isinstance(payload.get("token_usage"), dict) else None
        ctx_tokens, ctx_window = (int(usage.get("context_tokens") or 0), 0) if usage else context_usage(tool, payload)
    elif event == "SessionStart":
        usage, ctx_tokens, ctx_window = None, 0, 0
    else:
        usage, ctx_tokens, ctx_window = old.get("token_usage"), old.get("context_tokens", 0), old.get("context_window", 0)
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
        "next_action": action,
        "context_tokens": ctx_tokens,
        "context_window": ctx_window,
        "token_usage": usage,
    }

    tmp = f"{path}.{os.getpid()}.tmp"
    with open(tmp, "w", encoding="utf-8") as f:
        json.dump(data, f, ensure_ascii=False)
    os.replace(tmp, path)
    msvcrt.locking(lock.fileno(), msvcrt.LK_UNLCK, 1)
    lock.close()

    if prompt_now:
        out = {"hookSpecificOutput": {"hookEventName": "UserPromptSubmit", "additionalContext": GOAL_PROMPT}}
        sys.stdout.buffer.write(json.dumps(out, ensure_ascii=False).encode("utf-8"))


if __name__ == "__main__":
    try:
        main()
    except Exception:
        pass
    sys.exit(0)
