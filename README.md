# Agent Status

在一個瀏覽器分頁裡列出本機所有 Claude Code 與 Codex session 目前的狀態，讓你知道哪一個 session 正在等你。

這份是 Windows 原生版：Claude Code、Codex、看板都跑在 Windows，不經過 WSL。

## 運作方式

Claude Code 或 Codex 觸發 hook 事件時，會執行 `agent-status\hook\agent_status_hook.py`。這支程式把該 session 的狀態寫成一個 JSON 檔，放在 `%USERPROFILE%\.agent-status`，檔名是 `claude-<session_id>.json` 或 `codex-<session_id>.json`。

`AgentStatus.exe` 讀這個目錄，在 `http://127.0.0.1:47100/` 提供一張表格，頁面每 3 秒重新抓一次。它只聽本機位址，只讀檔，不寫檔。

## 狀態

| 畫面文字 | state | 由哪些事件寫入 |
|---|---|---|
| 卡住等人 | `blocked` | `Notification`、`PermissionRequest` |
| 等你下一步 | `waiting` | `SessionStart`、`Stop` |
| 執行中 | `running` | `UserPromptSubmit`、`PostToolUse` |
| 可能已中斷 | `stale` | 看板判定：`running` 超過 30 分鐘沒更新 |

頁面每 3 秒自動重新取得資料，標題列的重新整理按鈕可以立刻取一次。頁面用 Claude 視覺風格（米白底、陶土橘強調色），所有樣式與圖示都內嵌在 `index.html`，不連外部網址。深淺色沒選過時跟著 Windows 設定，選過後記在 `localStorage`（`dark_mode`）。

頁面分成 Claude Code 與 Codex 兩個分頁，統計卡與表格只算目前分頁的 session。分頁名稱旁的紅色數字是該工具 `blocked` 加 `waiting` 的筆數，0 時不顯示。選過的分頁記在瀏覽器的 `localStorage`（`agent_tool`），重新整理後維持。

表格依上表順序由上到下排列，同一種狀態裡最近更新的排前面。瀏覽器分頁標題顯示兩個工具合計的 `blocked` 與 `waiting` 筆數。

`SessionEnd` 會刪掉該 session 的狀態檔。只顯示今天 00:00（本機時間）之後更新過的 session。更早的狀態檔不顯示，但不會被刪除。

## 目錄

```
agent-status\
  AgentStatus.exe              已編好的看板程式
  hook\agent_status_hook.py    hook 本體
  install\claude-hooks.json    要併入 Claude Code 設定的 hook
  install\codex-hooks.json     要併入 Codex 設定的 hook
  server\main.go               看板原始碼
  server\status_test.go        看板的測試
  server\web\index.html        看板頁面，編譯時嵌入 exe（整個 web 目錄都會嵌入）
```

## 需求

- Windows，`python` 在 `PATH` 上。
- 要顯示分支名稱的話，`git` 也要在 `PATH` 上。

## 安裝

兩份 hook 設定裡的路徑寫死為 `C:/app/AI_dashboard_ontime/agent-status/hook/agent_status_hook.py`。**把 repo 放在別的位置時，要先把兩份設定裡的路徑全部改掉**，否則 hook 找不到檔案，而且不會報錯。

### Claude Code

1. 備份 `%USERPROFILE%\.claude\settings.json`。
2. 把 `agent-status\install\claude-hooks.json` 裡六個事件的內容併入 `settings.json` 的 `hooks`。已經有同名事件時，在該事件的陣列尾端加一組，不要蓋掉既有的 hook。
3. 送一句話給任一個 Claude Code session，確認 `%USERPROFILE%\.agent-status` 出現 `claude-*.json`。

設定存檔後，已經開著的 session 也會生效。

### Codex

`agent-status\install\codex-hooks.json` 要併入 `%USERPROFILE%\.codex\hooks.json`，併法同上。

Codex 會略過新建或變更過、還沒被信任的 hook，而且不會報錯。併入設定後，要在 Codex 桌面版的「設定 → Hooks」（CLI 版用 `/hooks`）逐筆信任，信任紀錄會寫進 `%USERPROFILE%\.codex\config.toml` 的 `[hooks.state]`。

**掛上 `PermissionRequest` hook 之後，先執行一個需要核准的指令，確認 Codex 仍然會問你。** 如果它沒問就直接執行，把這個事件從設定拿掉。

## 啟動看板

執行 `agent-status\AgentStatus.exe`，它會開啟預設瀏覽器到 `http://127.0.0.1:47100/`。關掉它的視窗就停止。

47100 port 已被佔用時，程式假設已有另一份在跑，只開啟瀏覽器後結束。

## 設定

| 項目 | 預設值 | 怎麼改 |
|---|---|---|
| hook 寫入的目錄 | `%USERPROFILE%\.agent-status` | 環境變數 `AGENT_STATUS_DIR` |
| 看板讀取的目錄 | `%USERPROFILE%\.agent-status` | 改 `main.go` 後重編 |
| 看板位址 | `127.0.0.1:47100` | 改 `main.go` 的 `listenAddr` 後重編 |
| `stale` 門檻 | 30 分鐘 | 改 `main.go` 的 `staleAfter` 後重編 |
| 顯示範圍 | 今天 00:00 之後 | 改 `main.go` 的 `readSessions` 後重編 |

`AGENT_STATUS_DIR` 只影響 hook。設了它之後看板仍讀預設目錄，兩邊會對不上。

## 建置與測試

需要 Go。

```powershell
cd agent-status\server
go test ./...
go build -o ..\AgentStatus.exe .
```

## 已知限制

- hook 遇到任何錯誤都不輸出訊息並以 exit code 0 結束，避免擋住 Claude Code 或 Codex。裝錯時看板只會顯示「目前沒有 session」。
- `PostToolUse` 每次工具呼叫都會啟動一次 Python。
- session 沒有正常結束（例如直接關掉視窗）時不會觸發 `SessionEnd`，狀態檔會留下來，隔天 00:00 之後才從看板消失。
- 分支名稱只在 `SessionStart` 與 `UserPromptSubmit` 時重新讀取。

## 驗證狀態

| 項目 | 狀態 |
|---|---|
| hook 寫檔、刪檔、中文路徑 | 已驗證：模擬 payload 從 stdin 餵入，14 項斷言 PASS |
| Claude Code 實際觸發 hook | 已驗證：`UserPromptSubmit` 後出現狀態檔 |
| `Notification`、`SessionEnd` 在 Claude Code 下的行為 | 已寫未驗證 |
| Codex 的 hook 設定 | 已驗證：在 Codex 桌面版「設定 → Hooks」信任六筆 hook 後，Codex session 的 `Stop` 寫出 `codex-*.json`，看板 Codex 分頁顯示該筆 |
| Codex 的 `UserPromptSubmit`、`PostToolUse`、`SessionEnd` | 已寫未驗證：只看到 `Stop` 的結果 |
| Codex 掛上 `PermissionRequest` 後是否仍詢問核准 | 已驗證：使用者在 Codex 桌面版實際執行需要核准的指令，回報正常 |
| 「今天 00:00 之後」的顯示範圍 | 已驗證：`go test` PASS；同一支測試跑改版前的 `main.go` 為 FAIL（7 筆只回 5 筆） |
| `AgentStatus.exe` 執行結果 | 已驗證：只聽 `127.0.0.1:47100`，頁面、共用 UI 檔、`/api/status` 都回 200，列出的 session 與狀態檔一致 |
| `blocked`、`stale` 在看板上的呈現 | 已驗證：Claude 風格版用假資料在瀏覽器看過淺色、深色、375px 寬，兩個分頁與重新整理按鈕都操作過 |
| `AgentStatus.exe` 與 `main.go` 是否一致 | 已驗證：用 Go 1.27.4 從 repo 內的 `main.go` 重編 |
