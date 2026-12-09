"""Antigravity hook tests: feed Antigravity payloads through stdin, check the status file and stdout.
Run: python agent-status\\hook\\test_antigravity.py   (exit code 1 when any check fails)"""
import json, os, subprocess, sys, tempfile

HOOK = os.path.join(os.path.dirname(os.path.abspath(__file__)), "antigravity_status.py")
d = tempfile.mkdtemp()
proj = tempfile.mkdtemp()
with open(os.path.join(proj, ".agent-goal"), "w", encoding="utf-8") as f:
    f.write("Antigravity 測試專案\n")
no_goal = tempfile.mkdtemp()
env = dict(os.environ, AGENT_STATUS_DIR=d)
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

check("no conversationId: stdout is JSON", {}, run("Stop", {"workspacePaths": [proj]}))
check("bad stdin: stdout is JSON", True, isinstance(
    json.loads(subprocess.run([sys.executable, HOOK, "Stop"], input=b"not json", env=env, capture_output=True).stdout or b"null"), dict))

print("FAILS:", fails)
sys.exit(1 if fails else 0)
