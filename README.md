# Agent Status

在一個瀏覽器分頁裡列出本機所有 Claude Code、Codex 與 Antigravity session 目前的狀態，讓你知道哪一個 session 正在等你。

這份是 Windows 原生版：Claude Code、Codex、看板都跑在 Windows，不經過 WSL。

## 運作方式

Claude Code 或 Codex 觸發 hook 事件時，會執行 `agent-status\hook\agent_status_hook.py`。這支程式把該 session 的狀態寫成一個 JSON 檔，放在 `%USERPROFILE%\.agent-status`，檔名是 `claude-<session_id>.json` 或 `codex-<session_id>.json`。

Codex session 不看 `codex-*.json`，改由 `AgentStatus.exe` 直接讀 Codex 自己的資料（設了 `CODEX_HOME` 就讀那裡），全部唯讀開啟。原因是 Codex 桌面版 26.1212（2026-12-15 自動更新）把 hook 放進沙箱執行，hook 寫不進 `.agent-status`，連 `%LOCALAPPDATA%\Temp` 也不行，錯誤又被 hook 吞掉，看板因此看不到 Codex session。各欄位的來源：

| 欄位 | 來源 |
|---|---|
| session 清單、cwd、更新時間 | `state_5.sqlite` 的 `threads`：今天有更新、`archived = 0`、`source` 不是 subagent（Guardian review 等子代理不列出）。cwd 去掉 `\\?\` 前綴 |
| 狀態 | `thread_history_1.sqlite` 的 `thread_turns` 最後一輪：`inProgress` 是執行中，超過 30 分鐘沒更新改成可能已中斷；其他是等你下一步。Codex 沒有記錄「等你核准」，所以 Codex session 不會出現卡住等人 |
| 下一步 | `thread_items` 最後一則 `agentMessage`，規則同 hook |
| 上下文大小、上限 | `threads.rollout_path` 那份 rollout 的最後一筆 `token_count` |

步驟清單在這些資料裡找不到，Codex 分頁不顯示步驟與圓形圖。Codex 的 hook 設定可以留著，它寫出的檔案看板不讀。

`AgentStatus.exe` 讀這個目錄，在 `http://127.0.0.1:47100/` 提供一張表格，頁面每 3 秒重新抓一次。它只聽本機位址。它不改專案裡的檔案；在這個目錄裡它只寫釘選檔，並刪掉超過 7 天沒更新的狀態檔。請求的 Host 標頭不是 `127.0.0.1:47100` 或 `localhost:47100` 時回 403，避免惡意網頁把自己的網域指到 127.0.0.1 後讀取看板資料（DNS rebinding）。

同一個 session 的兩支 hook 可能同時執行，例如 agent 同時送出 `update_plan` 與另一個工具。hook 從讀舊狀態檔到寫新檔之間會鎖住同名的 `.lock` 檔，避免後寫的一方用舊步驟蓋掉新步驟。等鎖超過約 10 秒時，hook 放棄這次寫入。`SessionEnd` 會連 `.lock` 檔一起刪掉。

Antigravity（桌面版與 `agy` CLI）執行 `agent-status\hook\antigravity_status.py`。它把 Antigravity 的 payload 轉成 Claude Code 格式，再以 `antigravity` 身分呼叫 `agent_status_hook.py`，寫出 `antigravity-<conversationId>.json`：`conversationId` 當 session id，專案目錄取 `workspacePaths` 的第一個，每一輪第一個 `PreInvocation`（`invocationNum` 為 0）當成 `UserPromptSubmit`，同一輪後面的 `PreInvocation` 略過。`Stop` 時讀 `transcriptPath` 檔尾 256KB，取最後一筆有內容的 `PLANNER_RESPONSE` 抽「下一步：」，並讀同目錄的 `transcript.jsonl`（不存在就讀 `transcriptPath`）算出 `token_usage`，見下方「上下文大小」。它對每個事件都只輸出 `{}`（README 補寫提示除外），token 統計只寫進狀態檔，不注入 Antigravity 對話，也不擋、不改工具呼叫。

狀態檔裡的專案目錄取自 session 的第一個事件，之後只有 `SessionStart` 會更新。agent 在 shell 裡 `cd` 到子目錄時，hook 收到的 cwd 會跟著變，所以其他事件沿用狀態檔原本的值。

## 狀態

| 畫面文字 | state | 由哪些事件寫入 |
|---|---|---|
| 卡住等人 | `blocked` | `Notification`、`PermissionRequest` |
| 等你下一步 | `waiting` | `SessionStart`、`Stop` |
| 執行中 | `running` | `UserPromptSubmit`、`PostToolUse` |
| 可能已中斷 | `stale` | 看板判定：`running` 超過 30 分鐘沒更新 |

## 畫面

上方四張統計卡對應上表四種狀態。點一張卡，左邊清單只留該狀態的 session；再點一次或按「清除篩選」就取消。

左邊是 session 清單。Codex session 顯示 Codex 桌面版的對話標題，`AgentStatus.exe` 每次回傳資料時從 `%USERPROFILE%\.codex\session_index.jsonl` 讀取（設了 `CODEX_HOME` 就讀那裡），所以在 Codex 改名後下一次重新整理就會反映。Antigravity session 顯示 Antigravity 的對話標題，讀 `%USERPROFILE%\.gemini\antigravity\annotations\<對話 id>.pbtxt` 的 `title` 欄位，改名後同樣下一次重新整理就會反映。找不到標題時，以及所有 Claude Code session，顯示 cwd 最後一層資料夾名稱。色點代表狀態，第二行最前面是上下文大小，有步驟清單的 session 下方多一條進度條。建議壓縮的 session 排最前面，其餘依上表順序，同一種狀態裡最近更新的排前面；有釘選時兩組各自這樣排。

清單上方的搜尋框依名稱、路徑、分支、id 篩選目前分頁的 session，不分大小寫；搜尋時清單標題顯示「符合筆數 / 總筆數」。

滑鼠移到一筆 session 上，右側會出現圖釘與 X 兩個按鈕。

X 把該筆從清單關閉。它只影響看板，不會結束 Claude Code 或 Codex 的 session。關閉的 session 不出現在清單、統計卡、分頁數字與瀏覽器分頁標題的筆數裡，清單標題會顯示「已關閉 N」。搜尋時會連關閉的 session 一起找，找到的那筆標「已關閉」並淡化顯示，X 換成還原按鈕，點了就回到清單。

圖釘按鈕點了就釘選。釘選存在伺服器端的 `~/.agent-status/pinned_sessions.txt`（`/api/pins`），所以不同瀏覽器、不同 Chrome 設定檔看到的釘選都一樣；v1.6.0 以前存在瀏覽器 `localStorage` 的釘選，在伺服器還沒有釘選檔時，由第一個開啟頁面、且有舊釘選的瀏覽器搬過去。有釘選的 session 時，清單分成「已釘選」與「其他」兩組，點組標題可以摺起來或展開。沒有任何釘選時，清單不分組。

點左邊一筆，右邊顯示該 session 的詳情。沒點過時，從看得到的項目裡預設選第一筆 `blocked`，沒有 `blocked` 就選第一筆；摺起來的組裡的 session 不會被預設選中。

| 右邊欄位 | 資料來源 |
|---|---|
| 開發文件 | 8 個固定類別，看板依檔名自動找，`.agent-docs` 可以覆蓋，見下方「開發文件連結」 |
| 專案目的 | 專案根目錄 `.agent-goal` 檔的第一個非空行；沒有這個檔時改用 `README.md` 第一段正文的第一句。兩者都沒有就顯示空白提示 |
| 處理步驟 | agent 自己的待辦清單，見下方「步驟清單」 |
| 目前進度 | 狀態是 `in_progress` 的第一步 |
| 下一步驟 | 狀態是 `pending` 的第一步 |
| 圓形圖 | `completed` 步數 ÷ 總步數 |

agent 沒有建立待辦清單時（短任務常常不建），右邊只顯示「此 session 沒有步驟清單」，不畫圓形圖。

頁面分成 Claude Code、Codex、Antigravity 三個分頁，統計卡與清單只算目前分頁的 session。分頁名稱旁的數字是該工具 `blocked` 加 `waiting` 的筆數，0 時不顯示。瀏覽器分頁標題顯示三個工具合計的筆數。最右邊另有「Win排程」分頁，見下方「Win排程」。

統計卡上方的「方案使用量限制」卡片顯示目前分頁那個工具的 5 小時限制與每週限制：已用百分比、距離重設還有多久（例如「4 小時 37 分後重設」，旁邊附重設時刻）、方案名稱，以及資料截至幾點。用到 100% 時改顯示「還要 2 小時 13 分 才能使用」。倒數每 3 秒隨頁面更新。讀不到用量時，卡片右上角說明原因與該做什麼：找不到 `claude` 或 `codex` 時顯示「找不到 Claude Code。請安裝並打開 Claude Code 登入，看板 5 分鐘內會自動更新」（Codex 同樣寫法），沒有登入時顯示「Claude Code 沒有登入。請打開 Claude Code 登入…」，有登入但沒有方案限制（例如用 API key）時顯示「這個帳號沒有方案用量限制」，查詢逾時顯示「… 60 秒沒有回應，5 分鐘後會再試」；其他錯誤照原文顯示。90% 以上進度條變成紅色，重設時間已過就顯示 0% 與「已重設」。資料來自 `/api/usage`，頁面每 30 秒取一次，按重新整理會立刻取。

- Claude Code：`AgentStatus.exe` 啟動時與之後每 5 分鐘執行一次 `claude -p --input-format stream-json`，送出 `get_usage` 控制請求。不送提示詞，所以不消耗 token；加上 `disableAllHooks`，這次執行不會出現在看板上。`claude` 要在 PATH 裡。查詢失敗時保留上一次的數字並顯示原因。`get_usage` 沒有正式文件，Claude Code 改版可能讓它失效。
- Codex：`AgentStatus.exe` 啟動時與之後每 5 分鐘執行一次 `codex app-server`，送出 `account/rateLimits/read`，讀的是目前登入帳號的即時數字，不送提示詞、不建立對話串。每次 `/api/usage` 被讀取時會比對 `%USERPROFILE%\.codex\auth.json`（設了 `CODEX_HOME` 就讀那裡）的 `account_id`，只讀這個欄位；切換帳號後卡片先顯示「正在讀取目前帳號的用量」，查到新帳號的數字才換上，不會顯示另一個帳號的數字。`auth.json` 沒有 `account_id`（例如用 API key 登入）時照常顯示，只是切換帳號要等下一次 5 分鐘輪詢。app-server 60 秒沒有回應就用 `taskkill /T` 結束整個行程樹，不會留下 `node.exe`。即時查詢失敗時，改讀 `sessions` 裡最新一份有 `rate_limits` 的 `rollout-*.jsonl` 的最後一筆，並標示「可能是另一個帳號」，因為 log 的用量沒有記錄帳號。`account/rateLimits/read` 在 Codex 標為 experimental，Codex 升級後格式變了就會落到這條退回路徑。
- Antigravity：`AgentStatus.exe` 啟動時與之後每 5 分鐘執行一次 `agy -p /usage --output-format json`。這是 `agy` 的唯讀指令，不啟動 agent、不消耗 token、不觸發 hook。`agy` 要在 PATH 裡。Antigravity 的用量分成「Gemini Models」與「Claude and GPT models」兩組，各有 5 小時與每週限制，卡片每組一行。`agy` 回傳的是剩餘比例，卡片顯示 100 減剩餘的已用百分比。`agy` 不回傳方案名稱，所以標題沒有方案。查詢失敗時保留上一次的數字並顯示原因。

頁面每 3 秒自動重新取得資料，標題列的重新整理按鈕可以立刻取一次。配色是淺色系（淡紫、淡黃、淡藍、淡粉統計卡；淺色模式是 #F3F3F3 灰底白卡、#0F1111 文字、#D5D9D9 邊框、#007185 青藍連結，強調色是深藍灰 #232F3E；深色模式強調色是淡橘 #FEBD69 配 #131A22 底，用量條與清單選取線用橘色 #FF9900），統計卡與狀態標籤另有同狀態的色點，所有樣式與圖示都內嵌在 `index.html`，不連外部網址。左邊清單的右緣可以拖拉調整寬度，範圍 200 到 600px，雙擊右緣還原成 300px；寬度 900px 以下時清單移到上方，不能拖拉。選過的分頁、深淺色、清單寬度、摺疊與關閉狀態記在瀏覽器的 `localStorage`（`agent_tool`、`dark_mode`、`side_width`、`list_collapsed`、`hidden_sessions`）；深淺色沒選過時跟著 Windows 設定。

### 上下文大小

每個 session 停下來（`Stop`）時，hook 從 transcript 讀出最後一次模型呼叫的上下文大小，寫進狀態檔的 `context_tokens` 與 `context_window`。清單卡片第二行與詳情的專案目的下方顯示成「31K / 828K（4%）」，超過門檻時標籤變紅，詳情寫「建議在這個 session 輸入 /compact」。數字在 session 停下來之前不會變；新開或壓縮後的 session 先歸零，下一次停下來才寫入。

| 工具 | 上下文怎麼算 | 上限 | 變紅門檻 |
|---|---|---|---|
| Claude Code | 最後一筆主線 `assistant` 的 `usage`：input + cache read + cache creation + output | transcript 沒有記錄，一律當 1M | 300K |
| Codex | 最後一筆 `token_count` 的 `last_token_usage.total_tokens` | rollout 的 `model_context_window`（12/14 重啟後的新 session 是 828,400，之前的是 258,400） | 100K |
| Antigravity | 最後一筆有 `input_tokens` 的模型呼叫：`input_tokens + cache_read_tokens` | 一律當 1M | 300K |

Codex 門檻較低，因為每次呼叫都重讀整段上下文：12/14 一個約 150K 的 session 呼叫 119 次，5 小時用量從 0% 到 93%。Codex 的 hook 沒有帶 transcript 路徑時，用 session id 到 `%USERPROFILE%\.codex\sessions` 找檔名結尾相同的 rollout（設了 `CODEX_HOME` 就找那裡）。

Antigravity 的詳情另外顯示模型、呼叫次數，以及整段對話累計的輸入、快取、輸出。最後一次呼叫沒有用到快取、輸入超過 30,000 而且不是第一次呼叫時，多一行「全額重算（換了模型或快取過期）」。在 Antigravity 執行 `/compact` 後，transcript 最後一筆是 `type: CHECKPOINT`，它的 `input_tokens` 是壓縮前讀進去的舊上下文，`output_tokens` 才是之後的上下文，看板取後者。狀態檔裡的 `alert_level`（300K 以上是 `warn`）只是記錄，變紅與否由看板依上表判斷，所以舊版 adapter 寫的 60K／100K 等級不會影響畫面。

另有一支每小時寄信的排程 `\Claude\session-check-hourly`（`%USERPROFILE%\.claude\scheduled-tasks\session-check-hourly`，不在這個 repo），三個工具一律超過 300K 才寄信，算法與上表相同。

### Win排程

列出 Windows 工作排程器裡 `\Microsoft\` 以外、而且是你自己的排程：建立者（Author）是執行 `AgentStatus.exe` 的 Windows 帳號（例如 `SUNON\TF000054`），或執行帳號是這個帳號。Adobe、Edge、Google 這類安裝程式建的排程，以及別的帳號（例如 hqadm）建的排程都不列。用 PowerShell 建立的排程沒有建立者，要靠執行帳號判斷；排程以 SYSTEM 執行又沒有建立者時就不會列出。`AgentStatus.exe` 用 `powershell.exe` 執行 `Get-ScheduledTask` 與 `Get-ScheduledTaskInfo` 讀取，一次約 1 秒，結果快取 10 秒。在這個分頁時頁面每 3 秒取一次，在其他分頁時每 30 秒取一次，讓分頁名稱旁的數字保持更新。

版面同 session 分頁：左邊清單、右邊詳情。四張統計卡改成下表，點卡片一樣可以篩選；分頁名稱旁的數字是「上次失敗」的筆數。上方沒有用量卡片。

| 統計卡 | 條件 |
|---|---|
| 上次失敗 | 上次執行結果不是成功、從未執行、執行中或被終止 |
| 正常 | 其餘。被終止是結果碼 `0x40010004`（`DBG_TERMINATE_PROCESS`），程式被外部關掉，例如使用者登出，不算失敗 |
| 執行中 | 排程狀態是 Running |
| 已停用 | 排程狀態是 Disabled |

詳情顯示說明、上次執行時間與結果（失敗時附結果碼，例如 `0x2`）、下次執行時間、執行的程式與參數。搜尋比對名稱、資料夾、執行的程式與說明。

「立即執行」按鈕先跳出確認框，列出要執行的程式，按確定後呼叫 `Start-ScheduledTask`，等同在工作排程器按「執行」。執行中或已停用的排程按鈕不能按。`/api/tasks/run` 只接受下列請求：方法是 POST、`Origin` 是 `http://127.0.0.1:47100` 或 `http://localhost:47100`、`Content-Type` 是 `application/json`，而且要執行的排程在目前的清單裡。所以別的網站與 `/doc/` 底下的專案頁面（`Origin` 是 `null`）都不能啟動排程，`\Microsoft\` 底下的排程也不能。排程的資料夾與名稱用環境變數傳給 PowerShell，不會拼進指令字串。

#### 其他電腦的排程

在 `%USERPROFILE%\.agent-status\remote-tasks.txt` 一行寫一台電腦，格式是「分頁名稱=電腦名稱」，每台會多一個「Win排程 <分頁名稱>」分頁，排在本機「Win排程」後面：

```
# 遠端主機的 Win排程分頁：一行一台，格式 名稱=電腦名稱
V:=HQ-XOAH-P37
```

`#` 開頭、沒有 `=`、分頁名稱重複的行會略過。電腦名稱只接受英數字、`.`、`-`。檔案改完不用重啟，重新整理頁面就會套用新的分頁。

清單與立即執行都透過 `Schedule.Service` COM 物件連到那台電腦，走 RPC，與 `schtasks /s` 相同，所以那台電腦不必開 WinRM，但目前登入的 Windows 帳號要有那台電腦的管理權限。電腦名稱同樣用環境變數傳給 PowerShell。顯示內容、統計卡、篩選、搜尋、只列自己的排程都和本機分頁相同，略過的是 `\Microsoft` 資料夾。詳情與確認框會寫出「電腦：<電腦名稱> · IP <IPv4>」，IP 是 `/api/tasks/hosts` 回傳時用 DNS 查的，2 秒內查不到就不顯示 IP。每台電腦各自快取 10 秒，連不上時保留上一次的清單並顯示原因，讀取最多等 30 秒；不在目前分頁的電腦在背景讀取，不會拖慢整頁。

### 下一步按鈕

右邊詳情標題旁的「下一步」按鈕，顯示這個 session 接下來要做的事。文字可以選取，下方的「複製」按鈕把整句複製到剪貼簿。點面板以外的地方或按 Esc 關閉。

這一句由 hook 存進狀態檔的 `next_action`：

| 事件 | `next_action` |
|---|---|
| `Stop` | agent 最後一則回覆裡，最後一行以「下一步：」開頭的內容（`**` 與反引號拿掉，最多 200 字）。Claude Code 從 `transcript_path` 讀檔尾 256KB；Codex 用 `last_assistant_message` |
| `Notification` | 通知訊息，例如要求核准某個工具 |
| `PermissionRequest` | 「核准 <工具名稱>」 |
| `UserPromptSubmit`、`SessionStart` | 清空，表示你已經在處理 |
| 其他事件 | 沿用上一次的值 |

agent 的回覆沒有「下一步：」那一行時，面板顯示「這個 session 最後一則回覆沒有寫「下一步：」」。

### 開發文件連結

右邊固定顯示 8 個類別，分成「文件」「圖」「其他」三組。看板依檔名自動在專案目錄裡找，找不到的類別顯示虛線框「缺」：

| 組 | 類別 | 自動找的檔案 | 找到多份時 |
|---|---|---|---|
| 文件 | README | 檔名是 `README.md` | 取最淺的一份 |
| 文件 | 開發計畫 | 檔名是 `plan.md` 或 `SD-spec.md` | 取最淺的一份 |
| 文件 | 開發步驟 | 檔名是 `todo.md` 或 `SD-plans.md` | 取最淺的一份 |
| 文件 | 文件入口 | `docs\index.html` | — |
| 圖 | 架構圖 | 檔名含「架構」或 `architecture` 的 `.html` | 最新的 3 份 |
| 圖 | 流程圖 | 檔名含「流程」或 `flow` 的 `.html` | 最新的 3 份 |
| 圖 | 資料模型 | 檔名含「資料模型」、`erd`、`data-model`、`datamodel` 的 `.html` | 最新的 3 份 |
| 其他 | 最近修改 | 上面各類別沒列到的任何 `.html` | 最新的 3 份 |

同一個檔只列在表中第一個列到它的類別，「最近修改」不會重複列出已經在別的類別出現的檔。

「文件」組在 README 後面固定多一張 GitHub 卡片，資料全部來自本機 git，不連網：

| 卡片內容 | 來源 |
|---|---|
| 連結與 repo 名稱 | `git remote get-url origin`，只認 github.com，換成 `https://github.com/<owner>/<repo>`；網址裡的帳號、密碼或 token 會去掉 |
| 分支、領先／落後、未 commit 檔數 | `git status --porcelain=v2 --branch`；沒有 upstream 時顯示「沒有 upstream」 |
| 最新 commit | `git log -1`：短 hash、訊息、多久以前 |
| tag | `git describe --tags --abbrev=0`，HEAD 往回最近的 tag |

origin 不在 github.com 時卡片顯示「沒有 GitHub remote」但仍列出本機資訊；專案不是 git repo 時顯示「不是 git repo」。git 指令以 `GIT_OPTIONAL_LOCKS=0` 執行，不會鎖住專案的 index；每個資料夾的結果快取 30 秒。過期後那一次請求先回舊資料，同時在背景重新讀 git，下一次重新整理才換成新資料，所以剛 commit 或 push 後大約 35 秒內會反映；某個專案的 git 很慢時，其他專案與整個頁面不用等它。

檔名比對不分大小寫。自動尋找最多往下 3 層資料夾，最多看 5000 個檔案。它略過 `.git`、`node_modules`、`venv`、`.venv`、`__pycache__`、`old`、`archive`、`dist`、`build`、`bin`、`obj`、`bak` 資料夾，也略過檔名含 `.old` 或 `review` 的檔案。使用者目錄本身（只限這一層，底下的專案照常尋找）、`.claude`、`.codex`、`.gemini`、`Documents\Codex` 不做自動尋找，只顯示 `.agent-docs` 寫的項目。

自動找錯或要指定別份時，在專案根目錄放 `.agent-docs`，一行一份文件，格式是「名稱=相對路徑」：

```
開發計畫=docs\dev\開工順序.md
開發步驟=docs\dev\Form1_施工單_v2.md
```

名稱等於上表某個類別時，該類別改用 `.agent-docs` 寫的檔案，不再自動找。其他名稱放在「其他」組。`#` 開頭與沒有 `=` 的行會略過。寫的是 `.md`、旁邊又有 md2html 產生的同名 `.html` 時，連結改指向 `.html`，自動找到的 `.md` 也一樣。寫了但檔案不存在時顯示「找不到檔案」。

連結由 `AgentStatus.exe` 提供，網址是 `http://127.0.0.1:47100/doc/<session_id>/<相對路徑>`，在新分頁開啟。瀏覽器不允許從 http 頁面直接開 `file://`，所以要由看板代為提供。它只提供今天看板上有的 session 的專案目錄內的檔案，路徑跳出專案目錄一律回 404。副檔名只限 `.html`、`.md`、`.css`、`.js`、`.png`、`.jpg`、`.jpeg`、`.gif`、`.svg`、`.webp`，讓 `.html` 引用的圖片與樣式也能載入。`.md` 會轉成 HTML 頁面顯示，深淺色跟看板共用同一個設定，右上角的切換鈕改了之後看板也跟著變；「原始檔」連到純文字原文（網址加 `?raw=1`）。每個標題右側有「複製本節」，複製從這個標題到下一個同級或更高級標題之前的整節，剪貼簿同時放 Markdown 原文與排好版的 HTML，貼進 Word、Outlook 是有格式的內容，貼進記事本或 AI 對話框是 Markdown；程式碼區塊是深色面板，上方標頭列顯示語言並固定有「複製」鈕。轉換用內嵌在 exe 裡的 marked v18.0.5（MIT），不連外部網址；mermaid 區塊只顯示原始碼。這個頁面帶 Content-Security-Policy，只執行看板自己的 script，Markdown 裡的 `<script>` 或 `onerror` 不會執行。

其他檔案（`.html`、`.svg` 等）帶 `Content-Security-Policy: sandbox allow-scripts ...`。頁面自己的 script 照常執行，但瀏覽器給它一個獨立的 origin：它讀不到 `/api/status` 與別的專案的檔案，也改不了釘選。同一個原因讓這些頁面不能用 `localStorage`，md2html 頁面切換的深淺色、目錄收合在重新整理後不會保留。

`.agent-docs` 與自動尋找都在每次重新整理時執行，改了之後不用等 hook。

### 步驟清單

hook 在 `PostToolUse` 看工具名稱，遇到下列待辦工具就更新狀態檔的 `steps`，其他工具不動 `steps`。

| 工具 | 來源 | 處理方式 |
|---|---|---|
| `mcp__ccd_turn__update_plan` | Claude Code 桌面版 | `items` 整份取代；`advance` 把進行中那步標完成、下一個 `pending` 標進行中；`done`／`start` 依 1 起算的序號改狀態 |
| `TodoWrite` | Claude Code 舊版 CLI | `todos` 整份取代 |
| `update_plan` | Codex | `plan` 整份取代，步驟文字取 `step` |

每步最多存 200 字，最多 50 步。

### 專案目的

在專案根目錄放 `.agent-goal`，寫一行目的，例如：

```
PO 核准流程加入金額檢核
```

hook 在 `SessionStart` 與 `UserPromptSubmit` 時重新讀這個檔。改了檔案後，送下一句話給該 session 才會更新。

沒有 `.agent-goal` 時，`AgentStatus.exe` 每次回傳資料時讀專案根目錄的 `README.md`；檔案不是合法 UTF-8 時當成系統 ANSI 碼頁（繁中 Windows 是 Big5）轉換。它跳過標題、圖片、清單、表格、引言、HTML 與程式碼區塊，取第一段正文，截到第一個「。」為止，最多 120 字。`**` 與反引號會拿掉。README 改了之後，下一次重新整理就會反映。

README 第一段寫的不是目的時，放一個 `.agent-goal` 蓋過它。

`.agent-goal` 與 README 目的都沒有時，hook 在 `UserPromptSubmit` 對該 session 的 agent 送出一段提示：完成這次要求後，在 `README.md` 第一個標題下補一句專案目的；檔案不存在就新建；不清楚專案在做什麼就先問使用者。同一個 session 只提示一次，狀態檔用 `goal_prompted` 記錄。下列目錄不提示：使用者目錄本身、`%USERPROFILE%\.claude`、`%USERPROFILE%\.codex`、`%USERPROFILE%\Documents\Codex`（Codex 桌面版自動建立的對話資料夾）。

這是 hook 唯一會輸出內容的情況，格式是 `hookSpecificOutput.additionalContext`。

cwd 在 `%LOCALAPPDATA%\OpenAI\Codex` 底下的 session，hook 不寫狀態檔。那是 Codex 桌面版在背景跑的工作，cwd 是它自己的安裝目錄，`session_index.jsonl` 與 `sessions` 底下都沒有它的紀錄，看板上只會顯示一串沒有名稱的 id，而且它不會等你回應。

`SessionEnd` 會刪掉該 session 的狀態檔。只顯示今天 00:00（本機時間）之後更新過的 session。更早的狀態檔不顯示。看板啟動時與之後每 24 小時，會刪掉超過 7 天沒更新的狀態檔與它的 `.lock`，以及狀態檔已經不在的 `.lock`。

## 目錄

```
agent-status\
  AgentStatus.exe              看板程式，不進版控，照「建置與測試」編出來
  hook\agent_status_hook.py    hook 本體
  hook\antigravity_status.py   Antigravity 用的 hook，轉成 Claude Code 格式後呼叫 hook 本體
  install\claude-hooks.json    要併入 Claude Code 設定的 hook
  install\codex-hooks.json     要併入 Codex 設定的 hook
  server\main.go               看板原始碼
  server\tasks.go              Win排程分頁：讀排程、立即執行（本機與 remote-tasks.txt 的電腦）
  server\ansi_windows.go       README 不是 UTF-8 時用系統 ANSI 碼頁讀取
  server\status_test.go        看板的測試
  server\web\index.html        看板頁面，編譯時嵌入 exe（整個 web 目錄都會嵌入）
```

## 需求

- Windows，`python` 在 `PATH` 上。
- 要顯示分支名稱與 GitHub 卡片的話，`git` 也要在 `PATH` 上。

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

### Antigravity

在 `%USERPROFILE%\.gemini\config\hooks.json` 加一個名為 `agent-status` 的項目，掛 `SessionStart`、`PreInvocation`、`Stop`（直接放 handler 陣列）與 `PostToolUse`（要包一層 `"matcher": "*"` 與 `hooks`）。指令寫成 `python C:/app/AI_dashboard_ontime/agent-status/hook/antigravity_status.py <事件>`。

**指令裡的路徑不要加雙引號。** Windows 上 Antigravity 用 `cmd /c` 執行、工作目錄是 `hooks.json` 所在的資料夾，加了引號的路徑會被接在那個資料夾後面而找不到檔案。另外 `PreToolUse` hook 執行失敗時 Antigravity 會擋掉工具呼叫，所以這裡不掛 `PreToolUse`。

## 啟動看板

執行 `agent-status\AgentStatus.exe`，它會開啟預設瀏覽器到 `http://127.0.0.1:47100/`。它沒有視窗；要停止時在工作管理員結束 `AgentStatus.exe`，或執行 `Stop-Process -Name AgentStatus`。

47100 port 已被佔用時，程式假設已有另一份在跑，只開啟瀏覽器後結束。

## 設定

| 項目 | 預設值 | 怎麼改 |
|---|---|---|
| hook 寫入的目錄 | `%USERPROFILE%\.agent-status` | 環境變數 `AGENT_STATUS_DIR` |
| 看板讀取的目錄 | `%USERPROFILE%\.agent-status` | 改 `main.go` 後重編 |
| 看板位址 | `127.0.0.1:47100` | 改 `main.go` 的 `listenAddr` 後重編 |
| `stale` 門檻 | 30 分鐘 | 改 `main.go` 的 `staleAfter` 後重編 |
| 顯示範圍 | 今天 00:00 之後 | 改 `main.go` 的 `readSessions` 後重編 |
| 其他電腦的 Win排程分頁 | 沒有 | `%USERPROFILE%\.agent-status\remote-tasks.txt`，見「其他電腦的排程」 |

`AGENT_STATUS_DIR` 只影響 hook。設了它之後看板仍讀預設目錄，兩邊會對不上。

## 建置與測試

需要 Go。

```powershell
cd agent-status\server
go test ./...
go build -ldflags "-H windowsgui" -o ..\AgentStatus.exe .
```

hook 的測試不需要 Go，失敗時 exit code 是 1：

```powershell
python agent-status\hook\test_hook.py
python agent-status\hook\test_antigravity.py
```

## 已知限制

- 專案沒有 README 目的時，agent 會在該專案新建或修改 `README.md`。不想被改的專案，先放一個 `.agent-goal`。
- hook 遇到任何錯誤都不輸出訊息並以 exit code 0 結束，避免擋住 Claude Code 或 Codex。裝錯時看板只會顯示「目前沒有 session」。
- `PostToolUse` 每次工具呼叫都會啟動一次 Python。
- session 沒有正常結束（例如直接關掉視窗）時不會觸發 `SessionEnd`，狀態檔會留下來，隔天 00:00 之後才從看板消失，7 天後由看板刪除。
- 分支名稱只在 `SessionStart` 與 `UserPromptSubmit` 時重新讀取。
- Claude Code CLI 新版的 `TaskCreate`／`TaskUpdate` 不處理。這台機器上找不到它們的實際 payload，無法核對格式；用 CLI 版時右邊不會有步驟清單。
- Codex 分頁改讀 Codex 資料庫後，只有狀態，沒有步驟與圓形圖，也不會出現卡住等人（見「運作方式」）。
- 步驟文字是 agent 自己寫的待辦內容，會原樣存進狀態檔。
- Antigravity 沒有 `SessionEnd`、`Notification`、`PermissionRequest` 事件，所以它的 session 不會出現「卡住等人」，結束後狀態檔也不會被刪，隔天才從看板消失。沒有 annotations 檔的 Antigravity 對話（實測 47 個對話中有 26 個有檔）沒有標題，顯示資料夾名稱。

## 驗證狀態

| 項目 | 狀態 |
|---|---|
| hook 寫檔、刪檔、中文路徑 | 已驗證：模擬 payload 從 stdin 餵入，14 項斷言 PASS |
| Claude Code 實際觸發 hook | 已驗證：`UserPromptSubmit` 後出現狀態檔 |
| `Notification`、`SessionEnd` 在 Claude Code 下的行為 | 已寫未驗證 |
| Codex 的 hook 設定 | 已驗證：在 Codex 桌面版「設定 → Hooks」信任六筆 hook 後，Codex session 的 `Stop` 寫出 `codex-*.json`，看板 Codex 分頁顯示該筆 |
| Codex 的 `UserPromptSubmit`、`PostToolUse`、`SessionEnd` | 已驗證：codex-cli 0.169.0 用 `codex exec` 跑一次真實對話，側錄狀態檔依序為 `SessionStart`(waiting)、`UserPromptSubmit`(running)、`PostToolUse`(running)、`Stop`(waiting)，結束後狀態檔被刪除 |
| Codex 掛上 `PermissionRequest` 後是否仍詢問核准 | 已驗證：使用者在 Codex 桌面版實際執行需要核准的指令，回報正常 |
| 「今天 00:00 之後」的顯示範圍 | 已驗證：`go test` PASS；同一支測試跑改版前的 `main.go` 為 FAIL（7 筆只回 5 筆） |
| `AgentStatus.exe` 執行結果 | 已驗證：只聽 `127.0.0.1:47100`，頁面、共用 UI 檔、`/api/status` 都回 200，列出的 session 與狀態檔一致 |
| 步驟清單與 `.agent-goal` 的 hook 邏輯 | 已驗證：模擬 payload 13 項斷言 PASS，含 `items`、`advance`、`done`／`start`、`TodoWrite`、Codex `plan`、壞掉的輸入、`Stop` 保留步驟 |
| Claude Code 桌面版實際觸發 `update_plan` | 已驗證：本 repo 的開發 session 送出 7 步清單後，狀態檔存進 7 步，看板顯示 5/7、71% |
| Codex 對話標題 | 已驗證：`TestCodexTitles` PASS（後出現的同 id 覆蓋前面、壞行略過、檔案不存在回空）；正式資料下 Codex 分頁顯示「用中文狠狠吐槽我」「整合 80/20 工作效率原則」，與 Codex 桌面版一致 |
| Antigravity 對話標題 | 已驗證：`TestAgyTitle` PASS（中文標題、跳脫的雙引號、檔案不存在回空）；正式資料下 `/api/status` 回傳「自動開立PR-2.Form3計算邏輯」「Oracle PL/SQL Function Error Analysis」，與 Antigravity 側欄一致 |
| `README.md` 當專案目的 | 已驗證：`TestReadmeGoal` PASS（BOM、標題、圖片、程式碼區塊、清單、表格、引言、HTML、截句、120 字上限、沒有檔案）；正式資料下 Lang_analy 與本 repo 都讀出第一句 |
| README 沒有目的時提示 agent 補寫 | 已驗證：模擬 payload 13 項斷言 PASS（只提示一次、`Stop` 不提示、只有標題清單程式碼仍提示、有目的或有 `.agent-goal` 不提示、排除目錄不提示）；在沒有 README 的測試專案用 `claude -p` 送一句話，agent 回答後新建 `README.md` 並寫入一句目的 |
| Codex 收到補寫提示 | 已驗證：同一次 `codex exec` 在沒有 README 的資料夾，`UserPromptSubmit` 後 `goal_prompted` 變 true，Codex 回覆提到要補 `README.md` |
| `.agent-docs` 文件連結 | 已驗證：`TestAgentDocs`、`TestDocHandler` PASS（BOM、註解與壞行略過、`.md` 換成同名 `.html`、缺檔、中文與空白跳脫、`..` 與 `%5C` 越界、`.exe`、資料夾、不認得的 session 都回 404）；正式看板上用測試專案點開 `.html` 與 `.md` 連結，內容與中文都正常 |
| 下一步的抽取 | 已驗證：模擬 payload 9 項斷言 PASS（取最後一行「下一步：」、`**` 與反引號、`PostToolUse` 保留、送話清除、超過 256KB 的 transcript、沒有下一步、transcript 不存在、Codex `last_assistant_message`、`Notification`、`PermissionRequest`）；用本 repo 開發 session 的真實 transcript 抽出上一輪的下一步 |
| 詳情卡的下一步按鈕 | 已驗證：在 1280 寬的瀏覽器注入下一步資料，面板開在按鈕正下方、右緣對齊，「複製」後剪貼簿內容與那一句相同（內嵌瀏覽器拒絕 Clipboard API，走 `execCommand` 備援）；375px 寬面板落在 16–359px、沒有水平捲軸 |
| 詳情卡標題列換行 | 已驗證：原本標題區塊 `flex:1` 基準寬 0，375px 寬時標題截斷、路徑擠成約 73px 寬。改成 `flex:1 1 220px` 後，375px 寬標題與路徑各佔 309px、狀態標籤與下一步按鈕換到下一行、面板開在按鈕下方，沒有水平捲軸；1280 寬仍是同一行 |
| 只接受本機 Host | 已驗證：`TestLocalOnly` 改前 5 筆 FAIL、改後 PASS（`127.0.0.1:47100`、`localhost:47100` 放行；外來網域、只有 IP 沒有 port、空白都回 403） |
| session 的專案目錄不跟著 cd 移動 | 已驗證：`test_hook.py` 改前 4 項 FAIL（含切到子目錄後誤送補寫 README 的提示），改後 PASS |
| 兩支 hook 同時寫同一個狀態檔 | 已驗證：hook 從讀舊檔到寫新檔之間鎖住 `<狀態檔>.lock`。`test_hook.py` 先拿住鎖再啟動 hook，改前 hook 不等鎖直接寫（FAIL），改後 hook 等到鎖放開才寫，且保留另一方寫入的步驟（PASS）。另有 30 輪隨機排程的平行測試，它只能當補充，無法證明不會覆寫 |
| Codex 的 `Stop` 是否帶 `last_assistant_message` | 已驗證：`codex exec` 的 `Stop` 後狀態檔 `next_action` 為回覆最後一行「下一步：」的內容 |
| 開發文件自動尋找 | 已驗證：`TestProjectDocs` PASS（最淺優先、最新優先、`.md` 換 `.html`、`.agent-docs` 覆蓋、其他組、缺、略過資料夾與 `.old`／`-review`、3 層深度、排除目錄）；12/9 補：使用者目錄底下的專案原本整個被略過，`TestProjectDocs` 先跑出 `expected 9 docs, actual 2` 的 FAIL，修正後 PASS，Rebate 從 0 份變成列出 `STEP2\Step2_流程圖.html`；新增「最近修改」並略過 `bak` 與檔名含 `review`，先跑出 FAIL（`bak\docs\流程.html`、`_REVIEW.html` 被列入、缺最近修改），修正後 PASS，拿掉 `.md` 換 `.html` 的去重那一行時斷言 FAIL，MENU107005 列出 `9013單頁匯入匯出需求討論.html` 且沒有 `bak\` 的檔；正式資料下 Lang_analy 沒寫 `.agent-docs` 也找到架構圖、2 份流程圖與開發步驟，自動開立PR第一階段 7 個連結都回 200，`/api/status` 80ms |
| `docs\index.html` 連結 | 已驗證：原本 `http.ServeFile` 把 `…/index.html` 轉址成資料夾而回 404；`TestDocHandler` 先跑出 301 FAIL，改用 `http.ServeContent` 後 PASS |
| 略過 Codex 背景工作 | 已驗證：`test_hook.py` 用 cwd 在 Codex 安裝目錄的 payload 送 4 種事件，改前寫出狀態檔與 lock 檔（FAIL），改後都沒有（PASS）；名稱相近的 `OpenAI\CodexProjects` 仍會記錄 |
| GitHub 卡片 | 已驗證：`TestGithubRepo`、`TestGitInfo` 先對空殼跑出 FAIL，實作後 PASS（https、ssh、`git@`、帶 token 的網址、非 GitHub、github.com 開頭的假網域；領先 1、2 個未 commit 檔、中文 commit 訊息、tag、子資料夾、非 repo、沒有 upstream）；正式資料下本 repo 的分支、未 commit 數、commit、tag 與 git 指令結果一致，4 個顯示「不是 git repo」的專案 `git rev-parse` 都是 exit 128，沒有留下 `index.lock`；9 個資料夾第一次查詢 1.5 秒，快取命中 37 ms |
| 用 X 關閉 session | 已驗證：10 筆時關掉第一筆，清單剩 9 筆、標題「9 筆 · 已關閉 1」，等你下一步、分頁數字、瀏覽器標題都從 9 變 8；搜尋它的名稱找得到，標「已關閉」、按鈕是還原；重新整理後仍是關閉；按還原後回到 10 筆；375px 寬按鈕一律顯示、不擋文字、沒有水平捲軸 |
| 搜尋、釘選、摺疊 | 已驗證：1280 寬的瀏覽器搜尋 `erp` 只剩 1 筆、標題顯示「1 / 3 筆」，查無結果有提示，清空後回 3 筆；點圖釘後出現「已釘選 · 1」「其他 · 2」兩組，不會改變目前選取；摺起「其他」後重新整理仍是摺起，預設選到看得到的那筆；取消釘選後回到不分組；375px 寬沒有水平捲軸、圖釘一律顯示 |
| 拖拉調整左邊清單寬度 | 已驗證：1280 寬的瀏覽器從 300px 拖到 450px，重新整理後仍是 450px；超出範圍時停在 200px 與 600px；雙擊還原 300px 並清掉 `side_width`；375px 寬看不到分隔線、沒有水平捲軸 |
| 左清單右詳情畫面 | 已驗證：用正式資料在瀏覽器看過淺色、深色、375px 寬，統計卡篩選與清除篩選都操作過 |
| 版面整理（unslop：保留原配色） | 已驗證：色碼與 v1.4.0 的 `index.html` 完全相同；字重只剩 400／500／600、字級 6 種、間距在 4px 格線、圖示 16px 線寬 1.5、步驟圖示改 SVG。`go test` PASS、重編後首頁回 200；375px 淺色與深色看過，沒有水平捲軸。1280 寬只在灰階試作版量過尺寸，換回原配色後沒有重看 |
| `blocked`、`stale` 在看板上的呈現 | `blocked` 已驗證：用 hook 寫入 `PermissionRequest`（tool `Bash`）的測試 session，看板「卡住等人」計 1、詳情卡標「卡住等人」、下一步面板顯示「核准 Bash」，測完以 `SessionEnd` 刪除。這是模擬 payload，不是 agent 真的停在核准畫面。`stale` 未驗證 |
| `.agent-goal` 在實際 session 的顯示 | 已寫未驗證：只跑過模擬 payload |
| Codex `update_plan` 產生步驟 | 已寫未驗證 |
| 方案使用量限制 | 已驗證：`TestParseClaudeUsage`、`TestCodexUsage` 先對空殼跑出 FAIL，實作後 PASS（略過 hook 與非 JSON 行、失敗回應、沒有限制資料、ISO 時間轉 unix、取最新紀錄的最後一筆、`rate_limits: null` 略過、較新但沒有限制的紀錄退回前一份、資料夾不存在）。正式資料：`/api/usage` 的 Claude 5 小時 61%、21:00 重設、每週 14%、週一 12:00 重設，與 Claude 桌面版用量畫面同一天的讀數相符（56%／13%，時間差約一小時）；Codex 5 小時 100%、19:27 重設、每週 42%，與最新 rollout 紀錄相同。查用量時沒有新增假 session。375px 淺色、1280 寬深色看過，沒有水平捲軸 |
| 釘選存伺服器端 | 已驗證：`TestPinsHandler` 先對空殼跑出 FAIL，實作後 PASS（沒存過回 null、PUT 後讀回、壞 JSON 與非字串回 400 且不覆蓋、清空），連跑 50 次 0 FAIL；重啟後 Chrome 把 `localStorage` 的舊釘選搬到伺服器，內建瀏覽器（另一份 `localStorage`）看到同一份釘選；點圖釘釘選與取消都寫回伺服器，7 秒自動更新後沒有被舊資料蓋回 |
| `.md` 轉 HTML | 已驗證：`TestDocMarkdownView` 先跑出 3 筆 FAIL，實作後 4 筆 PASS（`.md` 回 HTML 頁、載入 marked 與 `md-view.js`、CSP 只允許 `script-src 'self'`、`?raw=1` 回原文）；內建瀏覽器開本專案 README.md 轉出 11 個 h2、8 個表格、5 個程式碼區塊，深色模式，沒有水平捲軸；在該頁插入 `<img onerror>` 與 inline `<script>` 都沒有執行 |
| 專案 `.html`、`.svg` 的 sandbox | 已驗證：`TestDocSandbox` 改前 2 筆 FAIL、改後 PASS；內建瀏覽器開 md2html 產的 `todo.html`，`self.origin` 是 `null`，`fetch('/api/status')` 與 `PUT /api/pins` 都失敗，`localStorage` 丟 `SecurityError`，目錄與深淺色切換鈕仍可用 |
| 清掉舊狀態檔 | 已驗證：`TestCleanOld` 先對空殼跑出 3 筆 FAIL，實作後 7 筆 PASS（8 天前的 `.json` 與它的 `.lock` 刪除、沒有 `.json` 的舊 `.lock` 刪除；6 天前的 `.json`、它那個日期較舊的 `.lock`、釘選檔都留下） |
| git 資料背景更新 | 已驗證：`TestCachedGitInfo` 改前 3 筆 FAIL（過期時卡住 2 秒以上、另一個資料夾也跟著等），改後 5 筆 PASS，全部測試連跑 20 輪 0 FAIL；實機 8 個 session 每 3 秒請求一次 `/api/status`，改前快取過期那次 1.9 秒，改後連續 14 次（跨過過期點）都在 0.043 秒以內 |
| Codex 用量跟著登入帳號 | 已驗證：`TestParseCodexRateLimits`、`TestCodexAccount`、`TestCodexLiveSwitch` 先對空殼跑出 9 筆 FAIL，實作後 10 筆 PASS（切換帳號後回「讀取中」不回舊帳號數字、重查後換成新帳號、查詢失敗退回 log 並標示、失敗後不會每次請求都重查）；全部測試連跑 10 輪 0 FAIL |
| Gemini 審查後的修正 | 已驗證：`TestCodexLiveNoAccount`、`TestFetchCodexUsageReply`、`TestFetchCodexUsageHang` 修改前 5 筆 FAIL（`auth.json` 沒有 `account_id` 時一直停在讀取中且每次請求都重查、`jsonrpc` 欄位在前或冒號後有空白時讀不到回應、app-server 卡住時 15 秒還沒回來且孫行程還活著），修改後 PASS（逾時 2 秒回錯誤、孫行程已結束）；用測試程式本身扮演假的 app-server；全部測試連跑 10 輪 0 FAIL |
| 讀不到用量時的提示文字 | 已驗證：`TestFriendlyErrors`、`TestFriendlyCodexErrors` 修改前 6 筆 FAIL（畫面上是 `exec: "claude": executable file not found` 這類原始錯誤），修改後 PASS；「沒有登入」的判斷依據是實測：`CLAUDE_CONFIG_DIR`、`CODEX_HOME` 指到空目錄時，Claude 的 `get_usage` 回 `subscription_type: null`，Codex 回錯誤 `codex account authentication required to read rate limits` |
| Antigravity 分頁 | 已驗證：`agy` CLI 0.64.0 在測試資料夾跑兩輪，側錄到 `SessionStart`、`PreInvocation`、`PostInvocation`、`Stop` 的 payload（`invocationNum` 每輪從 0 開始），adapter 寫出 `antigravity-*.json` 並帶 `next_action`；看板 Antigravity 分頁列出 2 筆、分頁數字 1，重新整理後仍停在該分頁；`.gemini` 底下的 session 沒有自動找文件；375px 寬三個分頁按鈕都是一行、沒有水平捲軸，1280 寬 Claude Code 分頁的用量卡片照常顯示。`go test` PASS |
| Antigravity 專用 hook | 已驗證（CLI 與桌面版）：原本靠 `claude_hook_adapter.py` 寫狀態檔，12/1 那組 hook 被設成 `"enabled": false` 後看板就沒有 Antigravity session。改用 `antigravity_status.py`，`test_antigravity.py` 先對空殼跑出 12 筆 FAIL，實作後 18 項 PASS（各事件狀態、`workspacePaths` 正斜線、`.agent-goal`、同一輪第二個 `PreInvocation` 不動狀態、從 `PLANNER_RESPONSE` 抽下一步、新一輪清空、README 補寫提示轉成 `systemMessage` 且只送一次、壞輸入仍輸出 JSON）；`test_hook.py` 仍 0 FAIL。掛進 `~/.gemini/config/hooks.json` 後 `agy -p` 實跑一次，狀態檔 `waiting`、`goal`、`next_action` 正確；桌面版在「集團報價優化」對話送一句話後，看板 Antigravity 分頁出現該對話（`PostToolUse`、執行中、中文路徑正常） |
| Win排程分頁 | 已驗證：`TestParseTasks`、`TestTasksRunHandler`、`TestTaskListCache` 先對空殼跑出 FAIL，實作後 PASS（略過 `\Microsoft\`、成功／從未執行／執行中／失敗結果碼含負數、停用；GET、沒有 Origin、別的網站、`null`、`text/plain`、壞 JSON、不在清單、系統排程都不啟動，合法請求才以環境變數傳入資料夾與名稱；10 秒快取、讀取失敗保留舊清單並附原因）。正式資料：`/api/tasks` 1.2 秒回 7 個排程，與 `Get-ScheduledTask` 一致，`LangGraph_DailyAnalyze` 標「上次失敗（0x2）」。另外暫時註冊一個只寫一個檔的測試排程，從別的 Origin 與 `null` 送出的請求都回 403 且沒有執行；從頁面按立即執行後檔案出現，詳情由「從未執行」變成「成功」，測完已刪除該排程。375、700、1280 寬都沒有水平捲軸，375 寬四個分頁按鈕排成兩列；切回 Claude Code 分頁時統計卡文字與用量卡片還原 |
| 其他電腦的 Win排程 | 已驗證：`TestRemoteTasks` 先對空殼跑出 FAIL（`hosts = []`），實作後 PASS（設定檔略過註解、沒有 `=`、含 `;` 的電腦名稱、重複名稱；`?host=V:` 以 `AS_HOST` 讀遠端、不帶 host 讀本機、不在設定檔的名稱回 404；立即執行帶 `AS_HOST`、不在設定檔的名稱回 404）。正式資料：`/api/tasks?host=V:` 762ms 回 HQ-XOAH-P37 的 9 個排程，與 `schtasks /s HQ-XOAH-P37 /query` 逐筆相同；本機分頁仍是 7 個。頁面出現「Win排程 V:」分頁、數字 1，重新整理後仍停在該分頁，詳情與確認框寫出 HQ-XOAH-P37，按取消沒有送出請求；1280 與 375 寬沒有水平捲軸。**對遠端電腦按確定實際執行未驗證**：沒有在那台電腦上跑任何排程 |
| 只列自己的排程、被終止、電腦 IP | 已驗證：`TestTaskOwner` 先對空殼跑出 FAIL（Adobe、Edge、Google、hqadm 的排程都列出），實作後只剩建立者或執行帳號是自己的 3 筆；`TestParseTasks` 的 `0x40010004` 先 FAIL（失敗）後 PASS（正常、被終止）；`TestRemoteTasks` 的 `ip` 先 FAIL（空字串）後 PASS。正式資料：本機 7 筆全部保留；HQ-XOAH-P37 由 9 筆變 1 筆 `ERP_TO_EXCEL_Backup`；`/api/tasks/hosts` 的 IP 10.1.54.5 與 `Resolve-DnsName` 相同；頁面詳情與確認框顯示「電腦：HQ-XOAH-P37 · IP 10.1.54.5」，按取消沒有送出請求 |
| Antigravity 用量 | 已驗證：`TestParseAgyUsage`、`TestFetchAgyUsageMissing` 先對空殼跑出 2 筆 FAIL，實作後 PASS（兩組、剩餘比例換成已用百分比、ISO 時間轉 unix、看不懂的輸出、`status` 不是 `SUCCESS`、沒有用量資料、找不到 `agy`）。正式資料：`/api/usage` 的 Gemini 5 小時 19%、每週 7%，與同時執行 `agy -p /usage` 的剩餘 81%、93% 相符；查完沒有殘留的 `agy` 行程，也沒有新增狀態檔。375px 與 1280 寬卡片內容都在卡片內、沒有水平捲軸 |
| README 是 Big5 時的專案目的 | 已驗證：`TestReadmeGoalBig5` 改前 FAIL（亂碼），改後 PASS；`C:\app\Import_general_supplier\readme.md`（Big5）讀出「本專案旨在讓非原物料供應商經 BPM 開單與簽核後匯入 ERP。」 |
| 上下文大小與變紅門檻 | 已驗證：`test_hook.py` 的上下文 6 項改前 FAIL、改後 PASS（Claude 取主線最後一筆、略過 sidechain、`SessionStart` 歸零、Codex 依 session id 找 rollout、`transcript_path`、缺檔）；`TestCompactAdvised` 邊界 Claude 299,999／300,000、Codex 99,999／100,000 與上限補值 PASS；正式資料：本 repo session 143K、Codex 103K／258K 與另外手算一致，12/14 重啟後的 Codex session 顯示 31K / 828K，與 Codex 自己回報的總容量 828,400 相同 |
| Antigravity token 監看 | 已驗證：`test_antigravity.py` 改前 9 筆 FAIL、改後 PASS（優先讀 `transcript.jsonl`、退回 `transcriptPath`、spike 邊界、壞資料與缺檔仍輸出 `{}`）；`1e38e04a` 的 24 次呼叫、上下文 69,048、累計輸入 234,525、快取 979,650、輸出 29,937 與獨立重算一致；Stop 時 stdout 是 `{}` |
| Antigravity 壓縮後的上下文 | 已驗證：使用者 `/compact` 後仍收到超標信；`CHECKPOINT` 的測試改前 FAIL（477,941）、改後 PASS（6,364）；`47ec575e` 由 478K 變 6K、`1657e8b6` 由 400K 變 5K |
| Antigravity 改用 300K | 已驗證：`test_antigravity.py` 改前 5 筆 FAIL（63K 是 `warn`、120K 是 `critical`）、改後 PASS（299,999 `ok`、300,000 `warn`）；`TestSessionCompactAntigravity` 改前 FAIL（帶舊 `warn` 的 63K 變紅、300K 沒變紅）、改後 PASS |
| 建議壓縮的排最前面 | 已驗證：`TestCompactFirst` 改前編譯失敗、改後 PASS；正式資料 Codex 分頁 `13f1e4`（135K）排第一；卡片標籤移到第二行後，1280 寬專案名稱 172–193px、375 寬沒有水平捲軸 |
| Codex session 改讀 Codex 資料庫 | 已驗證：`TestReadCodexSessions`、`TestBoardSessions`、`TestReadCodexSessionsMissing` 改前編譯失敗、改後 PASS（等你下一步、執行中、可能已中斷、排除子代理／封存／昨天以前、去掉 `\\?\`、下一步、上下文、`codex-*.json` 不讀）；正式資料 Codex 分頁顯示 PO_SIMP，上下文 153,212 / 828,400 與 Codex 桌面版一致，Guardian review 沒有列出 |
| `AgentStatus.exe` 與 `main.go` 是否一致 | 已驗證：用 Go 1.27.4 從 repo 內的 `main.go` 重編，`go test` PASS（含 `goal`、`steps` 欄位解析） |
