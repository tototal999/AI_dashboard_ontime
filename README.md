# Agent Status

在一個本機網頁上列出 Claude Code、Codex、Antigravity 的所有 session，讓使用者一眼看出哪個 session 正在等自己處理。

## English

### Overview

Agent Status is a local Windows dashboard that lists Claude Code, Codex, and Antigravity sessions in one browser tab, so you can see at a glance which session is waiting for you. It answers the question "which of my sessions is waiting for me?" in one place. It is a single-machine tool (Windows) and does not ask for cloud credentials.

### How It Works

Claude Code, Codex, and Antigravity run a small Python hook (`agent-status/hook/agent_status_hook.py`) on each event. The hook writes one status file per session to `%USERPROFILE%\.agent-status`. `AgentStatus.exe` (a Go program) reads those files and serves the dashboard at http://127.0.0.1:47100. The page polls `/api/status` every few seconds. Each card shows the state, the context size, and the step count; the line at the bottom of the card is the share of the context window used, and turns red past the `/compact` advice threshold (Codex 250K, others 300K). Sessions are listed by context size, largest first.

Codex desktop cannot write the status folder from its sandbox, so Codex sessions are read from Codex's own databases and rollout logs instead of hooks. Codex counts as open only while the Codex desktop app has a visible window or a Codex CLI (`codex.exe`) is running. When Codex is closed or minimized to the system tray, the Codex tab lists no sessions and shows a "Codex 未開啟" (Codex is not open) warning.

The tabs are in four groups: AI (Claude Code, Codex, Antigravity), LLM (TARS, hq-ai01), WIN (Win排程) and Code Search (PO筆記, EBS程式查詢). The number on a group is the sum of its tabs.

Color shows state only: red is blocked or failed, amber is waiting for you, blue is running. A state card whose number is 0 turns grey with a hollow dot.

The page also has a Win排程 tab that lists Windows scheduled tasks (outside `\Microsoft\`) and can start one. Tasks on other computers are listed from `%USERPROFILE%\.agent-status\remote-tasks.txt`, one `label=computer` per line. The 電腦資訊 button shows the CPU, RAM, disks and start time of the computer that runs the task. A task that writes `task-progress\<task name>.json` in the status folder also gets a progress table (see `plan.md`).

The TARS tab shows whether the company LLM is alive. Its button asks the model one short question; only a real answer counts as alive.

The hq-ai01 tab lists every model of the company model gateway and shows which ones respond. Its button asks each model one short question.

The EBS程式查詢 tab finds a `SUNON*` program of the PROD database by name and shows what it does: the summary of its analysis report and the comment at the top of its source. It also shows the IT owner, the registered request, the concurrent program names and the objects that use the program directly. Calls from dynamic SQL, Forms and reports are not found. Buttons limit the list to one type, such as PACKAGE or VIEW. The 看原始碼 button shows the whole source with line numbers and a copy button. It only reads.

The PO筆記 tab searches a local folder of Markdown notes by title, purpose and text, and shows the selected note with its pictures. Before you search, the list shows all notes by subject. SQL inside a table is shown as a separate block with a copy button, and a run of empty rows is shown as one. The note page shows the date of the last change. The 刪除筆記 button moves the open note to the `_bak` folder, after you confirm. You cannot edit notes here.

The dashboard accepts requests for the local host only. See `plan.md` for the design.

### Requirements

- Windows
- Go (to build `AgentStatus.exe`)
- Python 3 (to run the hooks)
- Node.js (only for the `mdview_sql_test.mjs` test)

### Quick Start

Build and start from PowerShell (not from Git Bash, or the Claude usage card cannot find `claude`):

```powershell
cd <your-local-path>\AI_dashboard_ontime\agent-status\server
go build -ldflags "-H windowsgui" -o ..\AgentStatus.exe .
Start-Process ..\AgentStatus.exe
```

Then open http://127.0.0.1:47100 in your browser.

### Hooks

- Claude Code: merge `agent-status/install/claude-hooks.json` into the `hooks` of `~/.claude/settings.json`.
- Codex: `agent-status/install/codex-hooks.json` is the hook example for Codex.
- Antigravity: set `python antigravity_status.py <event>` in `~/.gemini/config/hooks.json`.

The example files use `C:/app/AI_dashboard_ontime` as the project path. Change it to your own path.

### Configuration

There is no configuration file. The status folder is always `%USERPROFILE%\.agent-status`. The settings are seven files in that folder: `remote-tasks.txt`, which lists other computers for the Win排程 tab, and `tars.txt`, which holds the chat completions address and the model for the TARS tab (`url=...` and `model=...`, one per line). The third, `task-groups.txt`, groups the Win排程 list by purpose (`task name=group`, one per line). The fourth, `hq-ai01.txt`, holds the gateway address for the hq-ai01 tab (`url=...`, up to `/v1`). The fifth, `ebs-query.txt`, holds the full path of the snapshot query script for the EBS程式查詢 tab (`script=...`); that tab needs `python` on the PATH. The sixth, `po-notes.txt`, holds the folder of the notes for the PO筆記 tab (`dir=...`). The seventh, `po-groups.txt`, holds the subjects of that tab (`subject=keyword,keyword`, one per line).

### Testing

```powershell
cd agent-status\server
go test ./...
node mdview_sql_test.mjs
cd ..\hook
python test_hook.py
python test_antigravity.py
```

### Status

In development / internal use. Known limitations are listed in the Chinese section below.

### License

MIT License. See [LICENSE](LICENSE).

---

## 中文

Agent Status 是本機 Windows dashboard，把 Claude Code、Codex、Antigravity 的 session 集中列在一個瀏覽器分頁，讓你一眼看出哪個 session 正在等你。它回答「我的哪個 session 正在等我？」這個問題。單機工具（Windows），不要求雲端憑證。

### 運作方式

Claude Code、Codex、Antigravity 每個事件都會執行一支小的 Python hook（`agent-status/hook/agent_status_hook.py`），hook 為每個 session 寫一個狀態檔到 `%USERPROFILE%\.agent-status`。`AgentStatus.exe`（Go 程式）讀這些檔案，在 http://127.0.0.1:47100 提供看板。前端每隔幾秒輪詢 `/api/status`。每張卡片顯示狀態、上下文大小與步數；卡片底部的線是上下文佔 window 的比例，超過 `/compact` 建議門檻（Codex 250K，其他 300K）轉紅。清單依上下文由大到小排列。

Codex 桌面版在沙箱內寫不進狀態資料夾，所以 Codex 的 session 改讀 Codex 自己的資料庫與 rollout 紀錄，不靠 hook。Codex 桌面版有可見視窗，或有 Codex CLI（`codex.exe`）在跑，才算 Codex 開啟。Codex 關閉或縮到系統匣時，Codex 分頁不列 session，改顯示「Codex 未開啟」警示。

分頁分成四類：AI（Claude Code、Codex、Antigravity）、LLM（TARS、hq-ai01）、WIN（Win排程）、Code Search（PO筆記、EBS程式查詢）。分類上的數字是底下各分頁數字的加總。

顏色只用來表示狀態：紅色是卡住或失敗，琥珀色是等你下一步，藍色是執行中。狀態卡的數字是 0 時，圓點變空心、字變灰。

頁面另有 Win排程 分頁，列出 `\Microsoft\` 以外的 Windows 排程，可以立即執行其中一個。其他電腦的排程列在 `%USERPROFILE%\.agent-status\remote-tasks.txt`，每行一個 `標籤=電腦名稱`。按「電腦資訊」會顯示執行排程那台電腦的 CPU、RAM、磁碟與開機時間。排程若在狀態資料夾寫了 `task-progress\<排程名稱>.json`，詳情會多一張進度表（格式見 `plan.md`）。

TARS 分頁顯示公司 LLM 是否活著。按「確認活著」會實際問模型一句話，有回答才算活著。

hq-ai01 分頁列出公司模型閘道的每個模型，並顯示哪些有回應。按「全部確認」會對每個模型各問一句話。

EBS程式查詢 分頁用程式名查 PROD 的 `SUNON*` 程式是做什麼的，顯示分析報告的摘要與原始碼開頭的說明註解。另外列出 IT 負責人、登記的需求、Concurrent 程式名稱，以及直接用到這支程式的物件；動態 SQL、Form、報表的呼叫查不到。按鈕可以只列一種類型，例如 PACKAGE 或 VIEW。按「看原始碼」會顯示整支程式，附行號與複製按鈕。只查詢，不修改資料。

PO筆記 分頁搜尋本機一個 Markdown 筆記資料夾的標題、用途與內文，並顯示選取的筆記與圖片。還沒搜尋時，清單依主題分群列出全部筆記。表格裡的 SQL 會獨立成區塊並附複製按鈕，連續的空白列只顯示一列。筆記頁上方顯示修改日期。「刪除筆記」按鈕會先要你確認，再把開著的筆記移到 `_bak` 資料夾。這裡不能編輯筆記。

看板只接受本機 Host 的請求。設計細節見 `plan.md`。

### 需求

- Windows
- Go（建置 `AgentStatus.exe`）
- Python 3（執行 hook）
- Node.js（只有測試 `mdview_sql_test.mjs` 用到）

### 快速開始

用 PowerShell 建置並啟動（不要從 Git Bash 啟動，否則 Claude 用量卡會找不到 `claude`）：

```powershell
cd <your-local-path>\AI_dashboard_ontime\agent-status\server
go build -ldflags "-H windowsgui" -o ..\AgentStatus.exe .
Start-Process ..\AgentStatus.exe
```

接著在瀏覽器開啟 http://127.0.0.1:47100。

### 設定 hook

- Claude Code：把 `agent-status/install/claude-hooks.json` 合併進 `~/.claude/settings.json` 的 `hooks`。
- Codex：`agent-status/install/codex-hooks.json` 是 Codex 的 hook 範例。
- Antigravity：在 `~/.gemini/config/hooks.json` 設定 `python antigravity_status.py <事件>`。

範例檔裡的專案路徑是 `C:/app/AI_dashboard_ontime`，請改成你自己的路徑。

### 設定

沒有設定檔。狀態資料夾固定是 `%USERPROFILE%\.agent-status`。設定是該資料夾內的七個檔案：`remote-tasks.txt` 列出 Win排程 分頁要顯示的其他電腦；`tars.txt` 寫 TARS 分頁的聊天介面網址與模型（`url=...`、`model=...` 各一行）；`task-groups.txt` 把 Win排程 清單依用途分組（每行 `排程名稱=用途`）；`hq-ai01.txt` 寫 hq-ai01 分頁的閘道網址（`url=...`，到 `/v1` 為止）；`ebs-query.txt` 寫 EBS程式查詢 分頁用的快照查詢程式完整路徑（`script=...`），這個分頁需要 PATH 裡有 `python`；`po-notes.txt` 寫 PO筆記 分頁的筆記資料夾（`dir=...`）；`po-groups.txt` 寫這個分頁的主題（每行 `主題=關鍵字,關鍵字`）。

### 測試

```powershell
cd agent-status\server
go test ./...
node mdview_sql_test.mjs
cd ..\hook
python test_hook.py
python test_antigravity.py
```

### 狀態與已知限制

開發中／內部使用。已知限制：僅支援 Windows；狀態判斷依賴各工具的本機檔案格式，格式變更時需同步更新。

### 授權

MIT License，見 [LICENSE](LICENSE)。
