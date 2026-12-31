"""Hook tests: feed payloads through stdin, check the status file.
Run: python agent-status\\hook\\test_hook.py   (exit code 1 when any check fails)"""
import json, os, subprocess, sys, tempfile

HOOK = os.path.join(os.path.dirname(os.path.abspath(__file__)), "agent_status_hook.py")
d = tempfile.mkdtemp()
proj = tempfile.mkdtemp()
with open(os.path.join(proj, ".agent-goal"), "w", encoding="utf-8") as f:
    f.write("\n  PO 核准流程加入金額檢核  \n第二行\n")
# The hook skips its temp folder; give it a separate one so mkdtemp() folders still count as projects.
hook_tmp = tempfile.mkdtemp()
env = dict(os.environ, AGENT_STATUS_DIR=d, TEMP=hook_tmp, TMP=hook_tmp)
fails = 0


def run(tool, event, payload):
    subprocess.run([sys.executable, HOOK, tool, event], input=json.dumps(payload).encode("utf-8"), env=env)


def state(tool, sid):
    with open(os.path.join(d, f"{tool}-{sid}.json"), encoding="utf-8") as f:
        return json.load(f)


def check(name, expected, actual):
    global fails
    ok = expected == actual
    fails += not ok
    print(f"QA_RESULT|STATUS:{'PASS' if ok else 'FAIL'}|{name}|EXPECTED:{expected}|ACTUAL:{actual}")


def sts(s):
    return [x["status"][0] for x in s["steps"]]


base = {"session_id": "s1", "cwd": proj}
run("claude", "UserPromptSubmit", base)
check("goal first non-empty line", "PO 核准流程加入金額檢核", state("claude", "s1")["goal"])
check("no steps yet", [], state("claude", "s1")["steps"])

items = [{"content": "讀程式", "status": "in_progress"}, {"content": "寫測試", "status": "pending"}, {"content": "改寫", "status": "pending"}]
run("claude", "PostToolUse", {**base, "tool_name": "mcp__ccd_turn__update_plan", "tool_input": {"items": items, "scope": "first_task"}})
check("items replace", ["i", "p", "p"], sts(state("claude", "s1")))
check("content", "寫測試", state("claude", "s1")["steps"][1]["content"])

run("claude", "PostToolUse", {**base, "tool_name": "mcp__ccd_turn__update_plan", "tool_input": {"advance": True}})
check("advance", ["c", "i", "p"], sts(state("claude", "s1")))

run("claude", "PostToolUse", {**base, "tool_name": "mcp__ccd_turn__update_plan", "tool_input": {"done": [2], "start": 3}})
check("done/start", ["c", "c", "i"], sts(state("claude", "s1")))

run("claude", "PostToolUse", {**base, "tool_name": "Bash", "tool_input": {"command": "ls"}})
check("other tool keeps steps", ["c", "c", "i"], sts(state("claude", "s1")))

run("claude", "Stop", base)
check("Stop keeps steps", ["c", "c", "i"], sts(state("claude", "s1")))
check("Stop state", "waiting", state("claude", "s1")["state"])

run("claude", "PostToolUse", {**base, "tool_name": "TodoWrite", "tool_input": {"todos": [{"content": "A", "status": "completed", "activeForm": "a"}, {"content": "B", "status": "pending", "activeForm": "b"}]}})
check("TodoWrite", ["c", "p"], sts(state("claude", "s1")))

run("claude", "PostToolUse", {**base, "tool_name": "mcp__ccd_turn__update_plan", "tool_input": "not json"})
check("bad input keeps steps, still writes", ["c", "p"], sts(state("claude", "s1")))

cx = {"session_id": "c1", "cwd": d}
run("codex", "PostToolUse", {**cx, "tool_name": "update_plan", "tool_input": json.dumps({"plan": [{"step": "X", "status": "completed"}, {"step": "Y", "status": "in_progress"}]})})
check("codex plan (string input)", ["c", "i"], sts(state("codex", "c1")))
check("no .agent-goal -> empty", "", state("codex", "c1")["goal"])

def out(tool, event, payload):
    r = subprocess.run([sys.executable, HOOK, tool, event], input=json.dumps(payload).encode("utf-8"), env=env, capture_output=True)
    return r.stdout.decode("utf-8")


def prompted(o):
    return bool(o) and "README.md 沒有專案目的" in json.loads(o)["hookSpecificOutput"]["additionalContext"]


bare = tempfile.mkdtemp()
check("no README: prompt", True, prompted(out("claude", "UserPromptSubmit", {"session_id": "g1", "cwd": bare})))
check("no README: flag saved", True, state("claude", "g1")["goal_prompted"])
check("second prompt: silent", "", out("claude", "UserPromptSubmit", {"session_id": "g1", "cwd": bare}))
out("claude", "PostToolUse", {"session_id": "g1", "cwd": bare, "tool_name": "Bash", "tool_input": {}})
check("flag survives other events", True, state("claude", "g1")["goal_prompted"])
check("Stop never prompts", "", out("claude", "Stop", {"session_id": "g2", "cwd": bare}))

heads = tempfile.mkdtemp()
with open(os.path.join(heads, "README.md"), "w", encoding="utf-8") as f:
    f.write("# 標題\n\n- 清單\n```\n程式碼\n```\n")
check("README with only heading/list/code: prompt", True, prompted(out("codex", "UserPromptSubmit", {"session_id": "g3", "cwd": heads})))

good = tempfile.mkdtemp()
with open(os.path.join(good, "README.md"), "w", encoding="utf-8-sig") as f:
    f.write("# 標題\n\n這個專案自動開立 PR。\n")
check("README with goal: silent", "", out("claude", "UserPromptSubmit", {"session_id": "g4", "cwd": good}))
check("README with goal: flag false", False, state("claude", "g4")["goal_prompted"])
check(".agent-goal present: silent", "", out("claude", "UserPromptSubmit", {"session_id": "g5", "cwd": proj}))
scratch = os.path.join(hook_tmp, "claude", "scratchpad")
os.makedirs(scratch)
check("temp folder: no README prompt", "", out("claude", "UserPromptSubmit", {"session_id": "g6", "cwd": scratch}))

codex_auto = os.path.join(os.path.expanduser("~"), "Documents", "Codex", "2026-11-14", "based-on-everything-you-know-about")
if os.path.isdir(codex_auto):
    check("Codex auto folder excluded", "", out("codex", "UserPromptSubmit", {"session_id": "g6", "cwd": codex_auto}))
skill_dir = os.path.join(os.path.expanduser("~"), ".claude", "skills", "fix_dev")
if os.path.isdir(skill_dir):
    check(".claude folder excluded", "", out("claude", "UserPromptSubmit", {"session_id": "g7", "cwd": skill_dir}))
check("home excluded", "", out("claude", "UserPromptSubmit", {"session_id": "g8", "cwd": os.path.expanduser("~")}))
check("missing cwd: silent", "", out("claude", "UserPromptSubmit", {"session_id": "g9", "cwd": os.path.join(bare, "nope")}))

def transcript(texts, pad=0):
    p = os.path.join(tempfile.mkdtemp(), "t.jsonl")
    with open(p, "w", encoding="utf-8") as f:
        if pad:
            f.write(json.dumps({"type": "user", "message": {"content": "x" * pad}}) + "\n")
        for t in texts:
            f.write(json.dumps({"type": "assistant", "message": {"content": [{"type": "text", "text": t}]}}, ensure_ascii=False) + "\n")
        f.write(json.dumps({"type": "assistant", "message": {"content": [{"type": "tool_use", "name": "Bash"}]}}) + "\n")
    return p


def na(sid, tool="claude"):
    return state(tool, sid).get("next_action")


tp = transcript(["舊的\n下一步：不要用這句", "結論。\n\n下一步：打開看板，點 **Lang_analy** 確認 `連結`。"])
run("claude", "Stop", {"session_id": "n1", "cwd": d, "transcript_path": tp})
check("Stop: last 下一步 line", "打開看板，點 Lang_analy 確認 連結。", na("n1"))
run("claude", "PostToolUse", {"session_id": "n1", "cwd": d, "tool_name": "Bash", "tool_input": {}})
check("PostToolUse keeps next_action", "打開看板，點 Lang_analy 確認 連結。", na("n1"))
run("claude", "UserPromptSubmit", {"session_id": "n1", "cwd": d})
check("UserPromptSubmit clears", "", na("n1"))

big = transcript(["下一步：大檔也找得到"], pad=600 * 1024)
run("claude", "Stop", {"session_id": "n2", "cwd": d, "transcript_path": big})
check("transcript > 256KB tail", "大檔也找得到", na("n2"))

run("claude", "Stop", {"session_id": "n3", "cwd": d, "transcript_path": transcript(["沒有寫下一步的回覆"])})
check("no 下一步 line", "", na("n3"))
run("claude", "Stop", {"session_id": "n4", "cwd": d, "transcript_path": os.path.join(d, "missing.jsonl")})
check("missing transcript: still writes", "waiting", state("claude", "n4")["state"])

run("codex", "Stop", {"session_id": "n5", "cwd": d, "last_assistant_message": "做完了\n**下一步**：送 Codex review"})
check("codex last_assistant_message", "送 Codex review", na("n5", "codex"))

run("claude", "Notification", {"session_id": "n6", "cwd": d, "message": "Claude needs your permission to use Bash"})
check("Notification message", "Claude needs your permission to use Bash", na("n6"))
check("Notification permission: blocked", "blocked", state("claude", "n6")["state"])
idle = {"cwd": d, "message": "Claude is waiting for your input"}
run("claude", "Notification", {**idle, "session_id": "n6"})
check("idle notification keeps a pending permission", ["blocked", "Claude needs your permission to use Bash"], [state("claude", "n6")["state"], na("n6")])
run("claude", "Stop", {"session_id": "n8", "cwd": d, "last_assistant_message": "下一步：跑測試"})
run("claude", "Notification", {**idle, "session_id": "n8"})
check("idle notification after Stop", ["waiting", "跑測試"], [state("claude", "n8")["state"], na("n8")])
run("claude", "Stop", {"session_id": "n9", "cwd": d, "last_assistant_message": "下一步：跑測試"})
run("claude", "Notification", {"session_id": "n9", "cwd": d, "notification_type": "idle_prompt", "message": "other text"})
check("idle notification by type", ["waiting", "跑測試"], [state("claude", "n9")["state"], na("n9")])
run("codex", "PermissionRequest", {"session_id": "n7", "cwd": d, "tool_name": "shell"})
check("PermissionRequest", "核准 shell", na("n7", "codex"))

# Context size: Claude = last main-chain assistant usage (input + cache read/creation + output);
# Codex = last token_count total_tokens with model_context_window.
def ctx(sid, tool="claude"):
    s = state(tool, sid)
    return [s.get("context_tokens"), s.get("context_window")]


def jsonl(path, entries):
    with open(path, "w", encoding="utf-8") as f:
        for e in entries:
            f.write(json.dumps(e) + "\n")
    return path


u = lambda i, r, c, o: {"input_tokens": i, "cache_read_input_tokens": r, "cache_creation_input_tokens": c, "output_tokens": o}
cp = jsonl(os.path.join(tempfile.mkdtemp(), "c.jsonl"), [
    {"type": "assistant", "message": {"usage": u(1, 1000, 0, 5), "content": []}},
    {"type": "assistant", "message": {"usage": u(2, 109244, 2609, 366), "content": [{"type": "text", "text": "下一步：看板"}]}},
    {"type": "assistant", "isSidechain": True, "message": {"usage": u(9, 9, 9, 9), "content": []}},
    {"type": "user", "message": {"content": "x"}},
])
run("claude", "Stop", {"session_id": "x1", "cwd": d, "transcript_path": cp})
check("claude context from last main assistant usage", [112221, 0], ctx("x1"))
run("claude", "PostToolUse", {"session_id": "x1", "cwd": d, "tool_name": "Bash", "tool_input": {}})
check("PostToolUse keeps context", [112221, 0], ctx("x1"))
run("claude", "SessionStart", {"session_id": "x1", "cwd": d})
check("SessionStart (incl. after compact) clears context", [0, 0], ctx("x1"))

tc = lambda total, win: {"type": "event_msg", "payload": {"type": "token_count", "info": {"last_token_usage": {"total_tokens": total}, "model_context_window": win}}}
codex_home = tempfile.mkdtemp()
env["CODEX_HOME"] = codex_home
day = os.path.join(codex_home, "sessions", "2026", "12", "09")
os.makedirs(day)
jsonl(os.path.join(day, "rollout-2026-12-09T11-08-09-cx-1.jsonl"),
      [tc(5000, 258400), tc(98623, 258400), {"type": "event_msg", "payload": {"type": "token_count", "info": None}}])
run("codex", "Stop", {"session_id": "cx-1", "cwd": d, "last_assistant_message": "好"})
check("codex context found by session id under CODEX_HOME", [98623, 258400], ctx("cx-1", "codex"))
tp2 = jsonl(os.path.join(tempfile.mkdtemp(), "r.jsonl"), [tc(1234, 200000)])
run("codex", "Stop", {"session_id": "cx-2", "cwd": d, "transcript_path": tp2})
check("codex context from transcript_path", [1234, 200000], ctx("cx-2", "codex"))
run("claude", "Stop", {"session_id": "x2", "cwd": d, "transcript_path": os.path.join(d, "missing.jsonl")})
check("missing transcript: context 0", [0, 0], ctx("x2"))

# cwd follows the shell's cd in later payloads; the status file keeps the session's project folder.
sub = os.path.join(good, "server")
os.makedirs(sub)
run("claude", "SessionStart", {"session_id": "w1", "cwd": good})
run("claude", "PostToolUse", {"session_id": "w1", "cwd": sub, "tool_name": "Bash", "tool_input": {}})
check("PostToolUse keeps cwd", good, state("claude", "w1")["cwd"])
check("UserPromptSubmit after cd: no README prompt", "", out("claude", "UserPromptSubmit", {"session_id": "w1", "cwd": sub}))
check("UserPromptSubmit keeps cwd", good, state("claude", "w1")["cwd"])
run("claude", "Stop", {"session_id": "w1", "cwd": sub})
check("Stop keeps cwd", good, state("claude", "w1")["cwd"])
run("claude", "SessionStart", {"session_id": "w1", "cwd": bare})
check("SessionStart resets cwd", bare, state("claude", "w1")["cwd"])
run("claude", "Stop", {"session_id": "w2", "cwd": sub})
check("first event sets cwd", sub, state("claude", "w2")["cwd"])

# /compact and auto-compact send SessionStart with source "compact": the session goes on, only its context starts again.
seen = lambda sid: [state("claude", sid)[k] for k in ("state", "cwd", "next_action", "context_tokens")]
run("claude", "SessionStart", {"session_id": "k1", "cwd": good, "source": "startup"})
run("claude", "UserPromptSubmit", {"session_id": "k1", "cwd": good})
run("claude", "SessionStart", {"session_id": "k1", "cwd": sub, "source": "compact"})
check("auto-compact keeps running and the folder", ["running", good, "", 0], seen("k1"))
run("claude", "Stop", {"session_id": "k1", "cwd": sub, "transcript_path": cp, "last_assistant_message": "下一步：跑測試"})
run("claude", "SessionStart", {"session_id": "k1", "cwd": sub, "source": "compact"})
check("/compact after Stop keeps waiting and the next step", ["waiting", good, "跑測試", 0], seen("k1"))
run("claude", "SessionStart", {"session_id": "k2", "cwd": good, "source": "compact"})
check("compact without a status file", ["waiting", good, "", 0], seen("k2"))
run("claude", "SessionStart", {"session_id": "k1", "cwd": sub, "source": "resume"})
check("resume still starts again", ["waiting", sub, "", 0], seen("k1"))

# update_plan often arrives together with another tool call; two hooks then run at once.
# The other hook must not write back the step list it read before update_plan replaced it.
def start(tool, event, payload):
    p = subprocess.Popen([sys.executable, HOOK, tool, event], stdin=subprocess.PIPE, env=env)
    p.stdin.write(json.dumps(payload).encode("utf-8"))
    return p


lost = 0
for i in range(30):
    sid = f"r{i}"
    run("claude", "PostToolUse", {"session_id": sid, "cwd": d, "tool_name": "mcp__ccd_turn__update_plan", "tool_input": {"items": [{"content": "舊", "status": "pending"}]}})
    ps = [start("claude", "PostToolUse", {"session_id": sid, "cwd": d, "tool_name": "Bash", "tool_input": {}}),
          start("claude", "PostToolUse", {"session_id": sid, "cwd": d, "tool_name": "mcp__ccd_turn__update_plan", "tool_input": {"items": [{"content": "新", "status": "pending"}]}})]
    for p in ps:
        p.stdin.close()
    for p in ps:
        p.wait()
    lost += state("claude", sid)["steps"][0]["content"] != "新"
check("parallel PostToolUse keeps update_plan steps (30 rounds, random timing)", 0, lost)

# Deterministic: while another writer holds the session lock, the hook must wait,
# then build on what that writer saved (not on what was there when it started).
import msvcrt, time
run("claude", "PostToolUse", {"session_id": "k1", "cwd": d, "tool_name": "mcp__ccd_turn__update_plan", "tool_input": {"items": [{"content": "舊", "status": "pending"}]}})
with open(os.path.join(d, "claude-k1.json.lock"), "a+") as lk:
    msvcrt.locking(lk.fileno(), msvcrt.LK_LOCK, 1)
    p = start("claude", "PostToolUse", {"session_id": "k1", "cwd": d, "tool_name": "Bash", "tool_input": {}})
    p.stdin.close()
    time.sleep(1.5)
    check("hook waits while the lock is held", True, p.poll() is None)
    s = state("claude", "k1")
    s["steps"] = [{"content": "新", "status": "pending"}]
    with open(os.path.join(d, "claude-k1.json"), "w", encoding="utf-8") as f:
        json.dump(s, f, ensure_ascii=False)
    msvcrt.locking(lk.fileno(), msvcrt.LK_UNLCK, 1)
p.wait()
check("after the lock is released, hook keeps the other writer's steps", "新", state("claude", "k1")["steps"][0]["content"])

# Codex desktop runs background work with cwd in its own install folder; not a user session.
codex_bin = os.path.join(os.environ["LOCALAPPDATA"], "OpenAI", "Codex", "bin", "5449c1f0f26f1f98")
for ev in ("SessionStart", "UserPromptSubmit", "PostToolUse", "Stop"):
    run("codex", ev, {"session_id": "bg1", "cwd": codex_bin, "tool_name": "shell", "tool_input": {}})
check("Codex install folder: no status file", False, os.path.exists(os.path.join(d, "codex-bg1.json")))
check("Codex install folder: no lock file", False, os.path.exists(os.path.join(d, "codex-bg1.json.lock")))
look_alike = os.path.join(os.environ["LOCALAPPDATA"], "OpenAI", "CodexProjects", "p")
run("codex", "Stop", {"session_id": "bg2", "cwd": look_alike})
check("similar folder name still recorded", True, os.path.exists(os.path.join(d, "codex-bg2.json")))

print("FAILS:", fails)
sys.exit(1 if fails else 0)
