"""Antigravity hook tests: feed Antigravity payloads through stdin, check the status file and stdout.
Run: python agent-status\\hook\\test_antigravity.py   (exit code 1 when any check fails)"""
import json, os, subprocess, sys, tempfile

HOOK = os.path.join(os.path.dirname(os.path.abspath(__file__)), "antigravity_status.py")
d = tempfile.mkdtemp()
proj = tempfile.mkdtemp()
with open(os.path.join(proj, ".agent-goal"), "w", encoding="utf-8") as f:
    f.write("Antigravity 測試專案\n")
no_goal = tempfile.mkdtemp()
# The hook skips its temp folder; give it a separate one so mkdtemp() folders still count as projects.
hook_tmp = tempfile.mkdtemp()
env = dict(os.environ, AGENT_STATUS_DIR=d, TEMP=hook_tmp, TMP=hook_tmp)
fails = 0


def run(event, payload):
    r = subprocess.run([sys.executable, HOOK, event], input=json.dumps(payload, ensure_ascii=False).encode("utf-8"),
                       env=env, capture_output=True)
    try:
        return json.loads(r.stdout.decode("utf-8"))
    except ValueError:
        return None


def state(cid):
    try:
        with open(os.path.join(d, f"antigravity-{cid}.json"), encoding="utf-8") as f:
            return json.load(f)
    except OSError:
        return {}


def check(name, expected, actual):
    global fails
    ok = expected == actual
    fails += not ok
    print(f"QA_RESULT|STATUS:{'PASS' if ok else 'FAIL'}|{name}|EXPECTED:{expected}|ACTUAL:{actual}")


# Antigravity sends forward slashes and camelCase keys.
transcript = os.path.join(proj, "transcript_full.jsonl")
with open(transcript, "w", encoding="utf-8") as f:
    for row in (
        {"step_index": "0", "type": "USER_INPUT", "content": "<USER_REQUEST>\n做事\n</USER_REQUEST>"},
        {"step_index": "1", "type": "PLANNER_RESPONSE", "content": "先讀檔\n下一步：舊的", "tool_calls": "[]"},
        {"step_index": "2", "type": "GENERIC", "status": "DONE", "content": "工具結果"},
        {"step_index": "3", "type": "PLANNER_RESPONSE", "content": "完成了。\n\n下一步：**跑 `go test`**"},
        {"step_index": "4", "type": "PLANNER_RESPONSE", "thinking": "沒有 content 的一步"},
    ):
        f.write(json.dumps(row, ensure_ascii=False) + "\n")
base = {"conversationId": "a1", "workspacePaths": [proj.replace("\\", "/")], "transcriptPath": transcript.replace("\\", "/")}

o = run("SessionStart", base)
check("SessionStart: stdout is JSON", True, isinstance(o, dict))
s = state("a1")
check("SessionStart: state", "waiting", s.get("state"))
check("SessionStart: tool", "antigravity", s.get("tool"))
check("SessionStart: cwd is the first workspace", os.path.normcase(proj), os.path.normcase(os.path.normpath(s.get("cwd", ""))))
check("SessionStart: goal from .agent-goal", "Antigravity 測試專案", s.get("goal"))

o = run("PreInvocation", dict(base, invocationNum=0, lastUserInput="做事"))
check("PreInvocation 0: stdout is JSON", True, isinstance(o, dict))
check("PreInvocation 0: running", "running", state("a1").get("state"))
check("PreInvocation 0: event", "UserPromptSubmit", state("a1").get("event"))

run("PostToolUse", dict(base, toolCall={"name": "read_file", "args": {"Path": "x"}}, stepIdx=2))
check("PostToolUse: event", "PostToolUse", state("a1").get("event"))
run("PreInvocation", dict(base, invocationNum=1))
check("PreInvocation 1 (same turn): event unchanged", "PostToolUse", state("a1").get("event"))

o = run("Stop", dict(base, terminationReason="NO_TOOL_CALL", fullyIdle=True))
check("Stop: stdout is JSON", True, isinstance(o, dict))
check("Stop: state", "waiting", state("a1").get("state"))
check("Stop: next action from the last PLANNER_RESPONSE", "跑 go test", state("a1").get("next_action"))

run("PreInvocation", dict(base, invocationNum=0))
check("new prompt clears next action", "", state("a1").get("next_action"))

# A project without a goal gets the one-time README prompt as an Antigravity system message.
nb = {"conversationId": "a2", "workspacePaths": [no_goal]}
o = run("PreInvocation", dict(nb, invocationNum=0))
msg = ((((o or {}).get("injectSteps") or [{}])[0]).get("systemMessage") or {}).get("systemMessage", "")
check("no goal: README prompt injected", True, "README.md" in msg)
o = run("PreInvocation", dict(nb, invocationNum=0))
check("no goal: prompted only once", {}, o)

# Token monitor: Stop reads model calls from transcript.jsonl next to transcriptPath and writes
# token_usage to the status file only; nothing goes back into the conversation.
def rows(path, items):
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w", encoding="utf-8") as f:
        for r in items:
            f.write((r if isinstance(r, str) else json.dumps(r, ensure_ascii=False)) + "\n")


call = lambda i, c, o, m="gemini-4-hydrogen-medium": {"source": "MODEL", "type": "PLANNER_RESPONSE", "status": "DONE", "model": m, "input_tokens": i, "cache_read_tokens": c, "output_tokens": o}
rows(os.path.join(proj, "transcript.jsonl"), [
    {"step_index": 0, "type": "USER_INPUT", "content": "做事"},
    call(25355, 0, 850), "not json", call(2000, 40000, 300), call(3000, 60000, 500, "gemini-4-neon-medium")])
o = run("Stop", base)
check("token: Stop stdout has no injected message", {}, o)
check("token: transcript.jsonl preferred over transcript_full.jsonl", {
    "model": "gemini-4-neon-medium", "model_calls": 3, "context_tokens": 63000,
    "last_input_tokens": 3000, "last_cache_read_tokens": 60000,
    "total_input_tokens": 30355, "total_cache_read_tokens": 100000, "total_output_tokens": 1650,
    "cache_miss_spike": False, "alert_level": "ok"}, state("a1").get("token_usage"))
check("token: context_tokens for the card", 63000, state("a1").get("context_tokens"))
run("PostToolUse", dict(base, toolCall={"name": "x", "args": {}}))
check("token: kept until the next Stop", 63000, (state("a1").get("token_usage") or {}).get("context_tokens"))
run("SessionStart", base)
check("token: SessionStart clears", None, state("a1").get("token_usage"))

full_only = os.path.join(tempfile.mkdtemp(), "transcript_full.jsonl")
rows(full_only, [call(5000, 0, 10), call(120000, 0, 20, "m2")])
run("Stop", {"conversationId": "a3", "workspacePaths": [proj], "transcriptPath": full_only})
tu = state("a3").get("token_usage") or {}
check("token: falls back to transcriptPath", [2, 120000], [tu.get("model_calls"), tu.get("context_tokens")])
check("token: 120000 is below 300K: ok", "ok", tu.get("alert_level"))
check("token: no cache after the first call and > 30000 is a spike", True, tu.get("cache_miss_spike"))

for cid, items, want in (("a4", [call(40000, 0, 1)], [False, "ok"]),            # one call: no spike
                         ("a5", [call(1, 0, 1), call(30000, 0, 1)], [False, "ok"]),  # 30000 is not > 30000
                         ("a6", [call(100, 59900, 1)], [False, "ok"]),               # 60000 is ok now
                         ("a10", [call(1000, 298999, 1)], [False, "ok"]),            # 299999 is ok
                         ("a11", [call(1000, 299000, 1)], [False, "warn"])):         # 300K suggests /compact, like Claude Code
    p = os.path.join(tempfile.mkdtemp(), "transcript.jsonl")
    rows(p, items)
    run("Stop", {"conversationId": cid, "workspacePaths": [proj], "transcriptPath": p})
    tu = state(cid).get("token_usage") or {}
    check(f"token: {cid} spike/level", want, [tu.get("cache_miss_spike"), tu.get("alert_level")])

# After /compact Agy writes a SYSTEM CHECKPOINT row: input_tokens is the old context it read,
# output_tokens is the summary, which is the context from then on.
ck = os.path.join(tempfile.mkdtemp(), "transcript.jsonl")
rows(ck, [call(3000, 470000, 400), {"source": "USER_EXPLICIT", "type": "USER_INPUT", "content": "<USER_REQUEST>\n/compact\n</USER_REQUEST>"},
          {"source": "SYSTEM", "type": "CHECKPOINT", "status": "DONE", "input_tokens": 477941, "cache_read_tokens": 0, "output_tokens": 6364}])
run("Stop", {"conversationId": "a9", "workspacePaths": [proj], "transcriptPath": ck})
tu = state("a9").get("token_usage") or {}
check("token: after compact, context is the summary size", [6364, "ok", False, "gemini-4-hydrogen-medium"],
      [tu.get("context_tokens"), tu.get("alert_level"), tu.get("cache_miss_spike"), tu.get("model")])

bad = os.path.join(tempfile.mkdtemp(), "transcript.jsonl")
rows(bad, ["not json", {"type": "USER_INPUT"}, {"input_tokens": "x"}])
o = run("Stop", {"conversationId": "a7", "workspacePaths": [proj], "transcriptPath": bad})
check("token: unreadable rows -> no token_usage", None, state("a7").get("token_usage"))
check("token: unreadable rows -> stdout is JSON, status still written", [{}, "waiting"], [o, state("a7").get("state")])
o = run("Stop", {"conversationId": "a8", "workspacePaths": [proj], "transcriptPath": os.path.join(d, "missing", "transcript_full.jsonl")})
check("token: missing transcript -> stdout is JSON, no token_usage", [{}, None], [o, state("a8").get("token_usage")])

check("no conversationId: stdout is JSON", {}, run("Stop", {"workspacePaths": [proj]}))
check("bad stdin: stdout is JSON", True, isinstance(
    json.loads(subprocess.run([sys.executable, HOOK, "Stop"], input=b"not json", env=env, capture_output=True).stdout or b"null"), dict))

print("FAILS:", fails)
sys.exit(1 if fails else 0)
