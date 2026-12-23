# Agent Status

## English

### Overview

Agent Status is a local Windows dashboard that lists Claude Code, Codex, and Antigravity sessions in one browser tab, so you can see at a glance which session is waiting for you. It answers the question "which of my sessions is waiting for me?" in one place. It is a single-machine tool (Windows) and does not ask for cloud credentials.

### How It Works

Claude Code, Codex, and Antigravity run a small Python hook (`agent-status/hook/agent_status_hook.py`) on each event. The hook writes one status file per session to `%USERPROFILE%\.agent-status`. `AgentStatus.exe` (a Go program) reads those files and serves the dashboard at http://127.0.0.1:47100. The page polls `/api/status` every few seconds. Each card shows the state, the context size, and the step count; the line at the bottom of the card is the share of the context window used, and turns red past the `/compact` advice threshold (Codex 250K, others 300K). Sessions are listed by context size, largest first.

Codex desktop cannot write the status folder from its sandbox, so Codex sessions are read from Codex's own databases and rollout logs instead of hooks. Codex counts as open only while the Codex desktop app has a visible window or a Codex CLI (`codex.exe`) is running. When Codex is closed or minimized to the system tray, the Codex tab lists no sessions and shows a "Codex未開啟" (Codex is not open) warning.

The page also has a Win排程 tab that lists Windows scheduled tasks (outside `\Microsoft\`) and can start one. Tasks on other computers are listed from `%USERPROFILE%\.agent-status\remote-tasks.txt`, one `label=computer` per line.

The dashboard accepts requests for the local host only. See `plan.md` for the design.

### Requirements

- Windows
- Go (to build `AgentStatus.exe`)
- Python 3 (to run the hooks)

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

There is no configuration file. The status folder is always `%USERPROFILE%\.agent-status`. The only setting is `remote-tasks.txt` in that folder, which lists other computers for the Win排程 tab.

### Testing

```powershell
cd agent-status\server
go test ./...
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

Codex 桌面版在沙箱內寫不進狀態資料夾，所以 Codex 的 session 改讀 Codex 自己的資料庫與 rollout 紀錄，不靠 hook。Codex 桌面版有可見視窗，或有 Codex CLI（`codex.exe`）在跑，才算 Codex 開啟。Codex 關閉或縮到系統匣時，Codex 分頁不列 session，改顯示「Codex未開啟」警示。

頁面另有 Win排程 分頁，列出 `\Microsoft\` 以外的 Windows 排程，可以立即執行其中一個。其他電腦的排程列在 `%USERPROFILE%\.agent-status\remote-tasks.txt`，每行一個 `標籤=電腦名稱`。

看板只接受本機 Host 的請求。設計細節見 `plan.md`。

### 需求

- Windows
- Go（建置 `AgentStatus.exe`）
- Python 3（執行 hook）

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

沒有設定檔。狀態資料夾固定是 `%USERPROFILE%\.agent-status`。唯一的設定是該資料夾內的 `remote-tasks.txt`，用來列出 Win排程 分頁要顯示的其他電腦。

### 測試

```powershell
cd agent-status\server
go test ./...
cd ..\hook
python test_hook.py
python test_antigravity.py
```

### 狀態與已知限制

開發中／內部使用。已知限制：僅支援 Windows；狀態判斷依賴各工具的本機檔案格式，格式變更時需同步更新。

### 授權

MIT License，見 [LICENSE](LICENSE)。
