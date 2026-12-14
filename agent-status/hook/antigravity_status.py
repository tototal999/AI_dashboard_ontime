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


def token_usage(path):
    """Token figures from the model-call rows of transcript.jsonl (next to path), or None.

    transcript.jsonl is the smaller log with the same rows; path is used when it is missing.
    """
    small = os.path.join(os.path.dirname(path), "transcript.jsonl")
    calls = []
    try:
        with open(small if os.path.isfile(small) else path, encoding="utf-8", errors="replace") as f:
            for line in f:
                try:
                    row = json.loads(line)
                except ValueError:
                    continue
                if isinstance(row, dict) and type(row.get("input_tokens")) is int:
                    calls.append(row)
    except OSError:
        return None
    if not calls:
        return None
    num = lambda r, k: r.get(k) if type(r.get(k)) is int else 0
    last = calls[-1]
    # /compact writes a CHECKPOINT row: input_tokens is the old context it read, output_tokens the summary,
    # which is the context from then on. Its full read is not a cache miss.
    compacted = last.get("type") == "CHECKPOINT"
    ctx = num(last, "output_tokens") if compacted else num(last, "input_tokens") + num(last, "cache_read_tokens")
    return {
        "model": next((str(r["model"]) for r in reversed(calls) if r.get("model")), ""),
        "model_calls": len(calls),
        "context_tokens": ctx,
        "last_input_tokens": num(last, "input_tokens"),
        "last_cache_read_tokens": num(last, "cache_read_tokens"),
        "total_input_tokens": sum(num(r, "input_tokens") for r in calls),
        "total_cache_read_tokens": sum(num(r, "cache_read_tokens") for r in calls),
        "total_output_tokens": sum(num(r, "output_tokens") for r in calls),
        # The whole context was sent again without cache: model switch or expired cache.
        "cache_miss_spike": not compacted and len(calls) > 1 and num(last, "cache_read_tokens") == 0 and num(last, "input_tokens") > 30000,
        # Same as Claude Code: both have a 1M window, so /compact is suggested at 300K.
        "alert_level": "warn" if ctx >= 300000 else "ok",
    }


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
        # For the board only: token figures are never sent back into the conversation.
        usage = token_usage(data["transcriptPath"])
        if usage:
            payload["token_usage"] = usage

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
