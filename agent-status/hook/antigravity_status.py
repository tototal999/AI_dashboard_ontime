#!/usr/bin/env python3
"""Antigravity hook: turn the Antigravity payload into the Claude Code one and run agent_status_hook.py.

Usage (from ~/.gemini/config/hooks.json):  python antigravity_status.py <SessionStart|PreInvocation|PostToolUse|Stop>
Antigravity wants a JSON object on stdout for every event, so this always prints one and exits 0.
It never blocks or changes a tool call.
"""
import json
import os
import subprocess
import sys

STATUS_HOOK = os.path.join(os.path.dirname(os.path.abspath(__file__)), "agent_status_hook.py")
TAIL_BYTES = 256 * 1024


def last_reply(path):
    """Text of the last PLANNER_RESPONSE that has content in transcript_full.jsonl."""
    try:
        with open(path, "rb") as f:
            size = f.seek(0, os.SEEK_END)
            f.seek(max(0, size - TAIL_BYTES))
            lines = f.read().decode("utf-8", errors="replace").splitlines()
    except Exception:
        return ""
    if size > TAIL_BYTES:
        lines = lines[1:]  # first line is cut in the middle
    for line in reversed(lines):
        try:
            row = json.loads(line)
        except ValueError:
            continue
        if row.get("type") == "PLANNER_RESPONSE" and str(row.get("content") or "").strip():
            return row["content"]
    return ""


def main():
    event = sys.argv[1] if len(sys.argv) > 1 else ""
    raw = sys.stdin.buffer.read().decode("utf-8", errors="replace")
    data = json.loads(raw) if raw.strip() else {}
    if not isinstance(data, dict) or not data.get("conversationId"):
        return {}
    # PreInvocation fires before every model call; only the first one of a turn is a new prompt.
    if event == "PreInvocation":
        if data.get("invocationNum", 0) != 0:
            return {}
        event = "UserPromptSubmit"
    if event not in ("SessionStart", "UserPromptSubmit", "PostToolUse", "Stop"):
        return {}

    paths = data.get("workspacePaths") or []
    payload = {"session_id": data["conversationId"], "cwd": os.path.normpath(paths[0]) if paths else ""}
    if event == "PostToolUse":
        payload["tool_name"] = str((data.get("toolCall") or {}).get("name") or "")
        payload["tool_input"] = (data.get("toolCall") or {}).get("args") or {}
    if event == "Stop" and data.get("transcriptPath"):
        payload["last_assistant_message"] = last_reply(data["transcriptPath"])

    r = subprocess.run([sys.executable, STATUS_HOOK, "antigravity", event],
                       input=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
                       capture_output=True, timeout=20)
    try:
        extra = json.loads(r.stdout.decode("utf-8"))["hookSpecificOutput"]["additionalContext"]
    except Exception:
        return {}
    return {"injectSteps": [{"systemMessage": {"systemMessage": extra}}]}


if __name__ == "__main__":
    try:
        out = main()
    except Exception:
        out = {}
    sys.stdout.buffer.write(json.dumps(out, ensure_ascii=False).encode("utf-8"))
    sys.exit(0)
