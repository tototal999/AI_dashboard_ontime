# AgentStatus 設計

AgentStatus 在一個本機網頁上列出 Claude Code、Codex、Antigravity 的所有 session，顯示每個 session 的狀態與上下文用量，另有 Windows 排程分頁。看板位址是 `http://127.0.0.1:47100`。

待辦與驗證紀錄見 `todo.md`，安裝與使用見 `README.md`。

## 1. 架構

- `agent-status\hook\agent_status_hook.py`：Claude Code 與 Codex 的 hook，每個事件把該 session 的狀態寫成一個檔案到 `%USERPROFILE%\.agent-status`。hook 讀環境變數 `AGENT_STATUS_DIR` 可改目錄，但 server 不讀它（`todo.md` 第 10 項），所以實際上只能用預設目錄。平行的 `PostToolUse` 用 `msvcrt` 檔案鎖避免互相覆蓋。
- `agent-status\hook\antigravity_status.py`：Antigravity 的狀態檔寫入器。
- `agent-status\server`：Go 寫的 `AgentStatus.exe`，讀狀態檔並提供 `/api/status`、`/api/tasks`、`/api/tars`、`/api/usage`、`/doc/`。
- `agent-status\server\web\index.html`：前端，內嵌在 exe 內，改了要重新 build。
- 狀態檔超過 7 天會被清掉，連同 `.lock` 檔。

## 2. 安全限制

- 只接受 Host 標頭是本機的請求，其他 Host 回 403，防止網頁用 DNS rebinding 讀看板。
- 專案內的 `.html`、`.svg` 經 `/doc/` 開啟時帶 sandbox CSP，無法讀 `/api/status` 或其他專案的檔案。
- `/api/tasks/run` 與 `/api/tars/check` 只接受看板自己頁面發出的 POST，其他網站與 sandbox 頁面（Origin 為 `null`）一律拒絕。

## 3. 各工具的資料來源

| 工具 | session 清單與狀態 | 上下文大小 | window |
|---|---|---|---|
| Claude Code | hook 狀態檔 | hook 寫入 | 固定 1M |
| Antigravity | hook 狀態檔，標題讀 `annotations\<id>.pbtxt` | token 監看，壓縮後以 checkpoint 之後的上下文為準 | 固定 1M |
| Codex | 讀 Codex 自己的 `state_5.sqlite` 與 rollout jsonl | rollout 的 `token_count` 事件，取 `last_token_usage.total_tokens` | rollout 的 `model_context_window`，隨模型不同 |

Codex 桌面版的 hook 在沙箱內寫不進狀態資料夾，所以 Codex 不靠 hook。Codex 沒有待核准的紀錄，Codex session 的狀態只有 `running` 與 `waiting`，不會是 `blocked`。

Codex 開啟的判斷：桌面版（`ChatGPT.exe` 啟動的 `codex.exe`）要有可見視窗才算開啟，縮到系統匣算關閉；其他 `codex.exe` 視為 CLI，算開啟。兩者都沒有時，Codex 分頁顯示「Codex未開啟」。

## 4. 用量卡

| 工具 | 取得方式 |
|---|---|
| Claude | 啟動 `claude -p`，讀 `get_usage` 回應；不送 prompt、不耗 token；hook 關閉，避免這次執行出現在看板 |
| Codex | 啟動 `codex app-server`，呼叫 `account/rateLimits/read`；失敗時退回 session 紀錄裡最後一筆，並標示可能是另一個帳號 |
| Antigravity | `agy -p /usage --output-format json` |

三者都是啟動時讀一次，之後定期更新。讀取失敗時保留上一次的數字並附上錯誤訊息。Claude 用量只能由 PowerShell 啟動的 exe 讀到，從 Bash 啟動會因找不到 `claude` 失敗。

## 5. 看板規則

- 狀態：`blocked`（等你核准）、`running`、`waiting`、`stale`。
- 排序：先依狀態，再依閒置時間，最後依上下文 token 由多到少。
- 卡片底部的線是上下文佔比（上下文 token ÷ window），一般用文字色，超過 `/compact` 建議門檻轉紅。上下文為 0 時不畫線。
- `/compact` 建議門檻：Codex 250K，Claude 與 Antigravity 300K。
- 步數顯示在卡片 meta 列的「x/y 步」。
- 已移除釘選功能（v1.14.0），`/api/pins` 不存在。舊的 `%USERPROFILE%\.agent-status\pinned_sessions.txt` 程式不再讀。

## 6. Win排程分頁

- 資料由 PowerShell 讀工作排程器，列出 `\Microsoft\` 以外、由本帳號建立或以本帳號執行的任務，結果快取 10 秒。
- 卡片狀態對應：上次執行失敗是 `blocked`，正常是 `waiting`，執行中是 `running`，已停用是 `stale`。`0x40010004`（被終止）不算失敗。
- 清單依用途分組，預設收起，按 `+` 展開、`−` 收起，展開狀態存在瀏覽器。搜尋或點狀態卡篩選時全部展開。組內有上次失敗的排程時，標題顯示紅色數字。
- 分組對照在 `%USERPROFILE%\.agent-status\task-groups.txt`，每行 `排程名稱=用途`，順序就是分組順序；沒列到的歸「其他」，沒有這個檔就不分組。每次讀取清單時重讀，改完不用重啟。
- 「立即執行」按鈕呼叫 `/api/tasks/run`，由工作排程器啟動該任務，結果碼要等任務結束才會更新。
- 其他電腦的排程列在 `%USERPROFILE%\.agent-status\remote-tasks.txt`，每行 `標籤=電腦名稱`，例如 `V:=HQ-XOAH-P37`。遠端用 `Schedule.Service` COM（RPC）讀取，不需要對方開 WinRM。

## 7. Tars 分頁

- TARS 是公司的 LLM。「確認活著」實際問它一句話，收到回答才算活著；閘道有回應但沒有回答（例如 HTTP 502）算沒有回應。30 秒沒有回應算失敗。
- 開啟分頁時，若上次確認超過 5 分鐘或還沒確認過，會自動問一次。不在背景定時詢問。結果只存在記憶體，看板重啟後清空。
- 上次確認失敗時，分頁標籤顯示紅點數字 1。
- 位址與模型寫在 `%USERPROFILE%\.agent-status\tars.txt`（`url=`、`model=` 各一行），不寫進 repo。
- 請求的 User-Agent 是 `AgentStatus`。公司網路會重設 User-Agent 為 `curl` 的連線（2026-12-24 實測），所以 curl 預設值測不出 TARS 的死活。

## 8. 建置與發佈

- 重啟：用 PowerShell 停止 `AgentStatus`，`go build -ldflags "-H windowsgui" -o ..\AgentStatus.exe .`，再 `Start-Process`。不可從 Bash 啟動。
- 測試：`go test`（server）與 `python test_hook.py`、`python test_antigravity.py`（hook）。修 bug 先寫能重現的測試。
- 版號用 git tag。新增或移除功能升 minor，修正升 patch。
- 使用者訊息含「上Git」時才 commit、push、tag，三件一起做。
