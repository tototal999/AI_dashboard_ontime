# Agent Status

## English

### Overview

Agent Status is a local Windows dashboard that lists Claude Code, Codex, and Antigravity sessions in one browser tab, so you can see at a glance which session is waiting for you. It answers the question "which of my sessions is waiting for me?" in one place. It is a single-machine tool (Windows, the only machine that can scan the processes) and does not ask for cloud credentials.

### How It Works

A Go program (`agent-status`) periodically scans the Claude Code / Codex / Antigravity processes on the machine, reads session state and conversation history, and serves a local web page. The frontend polls `status.json` every few seconds and can also push notifications (ntfy / Slack / Discord) when a session starts waiting for input. Sessions can be grouped by project folder, hidden, or killed from the page.

Codex counts as open only while the Codex desktop app has a visible window or a Codex CLI (`codex.exe`) is running. When Codex is closed or minimized to the system tray, the Codex tab lists no sessions and shows a "Codex未開啟" (Codex is not open) warning.

### Requirements

- Windows
- Go (to build `agent-status`)
- Python 3 (for the launcher / supervisor scripts)

### Quick Start

```powershell
cd <your-local-path>\AI_dashboard_ontime\agent-status
go build -o agent-status.exe .
```

Run the launcher script, then open the local dashboard in your browser (default http://127.0.0.1:8000). The scan interval and notification channels are configured in `agent-status/config.json` (see `config.example.json`).

### Configuration

See `agent-status/config.example.json` for the available settings (scan interval, notification webhook, hidden projects). Copy it to `config.json` and edit locally; do not commit your local configuration.

### Testing

```powershell
go test ./...
```

### Status

In development / internal use. Known limitations are listed in the Chinese section below.

### License

MIT License. See [LICENSE](LICENSE).

---

## 中文

Agent Status 是本機 Windows dashboard，把 Claude Code、Codex、Antigravity 的 session 集中列在一個瀏覽器分頁，讓你一眼看出哪個 session 正在等你。它回答「我的哪個 session 正在等我？」這個問題。單機工具（Windows，唯一能掃 process 的機器），不要求雲端憑證。

### 運作方式

Go 程式（`agent-status`）定期掃描本機 Claude Code／Codex／Antigravity process，讀取 session 狀態與對話紀錄，提供本機網頁。前端每隔幾秒輪詢 `status.json`，session 開始等待輸入時也可推送通知（ntfy／Slack／Discord）。Session 可依專案資料夾分組、隱藏，或從頁面結束。

Codex 桌面版有可見視窗，或有 Codex CLI（`codex.exe`）在跑，才算 Codex 開啟。Codex 關閉或縮到系統匣時，Codex 分頁不列 session，改顯示「Codex未開啟」警示。

### 需求

- Windows
- Go（建置 `agent-status`）
- Python 3（launcher／supervisor 腳本）

### 快速開始

```powershell
cd <your-local-path>\AI_dashboard_ontime\agent-status
go build -o agent-status.exe .
```

執行 launcher 腳本後，在瀏覽器開啟本機 dashboard（預設 http://127.0.0.1:8000）。掃描間隔與通知管道在 `agent-status/config.json` 設定（見 `config.example.json`）。

### 設定

可用設定見 `agent-status/config.example.json`（掃描間隔、通知 webhook、隱藏專案）。複製為 `config.json` 後在本機編輯；不要把本機設定 commit 進 repo。

### 測試

```powershell
go test ./...
```

### 狀態與已知限制

開發中／內部使用。已知限制：僅支援 Windows；狀態判斷依賴各工具的本機檔案格式，格式變更時需同步更新。

### 授權

MIT License，見 [LICENSE](LICENSE)。
