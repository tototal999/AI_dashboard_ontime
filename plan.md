# AgentStatus 設計

AgentStatus 在一個本機網頁上列出 Claude Code、Codex、Antigravity 的所有 session，顯示每個 session 的狀態與上下文用量，另有 Windows 排程分頁。看板位址是 `http://127.0.0.1:47100`。

待辦與驗證紀錄見 `todo.md`，安裝與使用見 `README.md`。

## 1. 架構

- `agent-status\hook\agent_status_hook.py`：Claude Code 與 Codex 的 hook，每個事件把該 session 的狀態寫成一個檔案到 `%USERPROFILE%\.agent-status`。hook 讀環境變數 `AGENT_STATUS_DIR` 可改目錄，但 server 不讀它（`todo.md` 第 10 項），所以實際上只能用預設目錄。平行的 `PostToolUse` 用 `msvcrt` 檔案鎖避免互相覆蓋。
- `agent-status\hook\antigravity_status.py`：Antigravity 的狀態檔寫入器。
- `agent-status\server`：Go 寫的 `AgentStatus.exe`，讀狀態檔並提供 `/api/status`、`/api/tasks`、`/api/tars`、`/api/hq-ai01`、`/api/ebs`、`/api/notes`、`/api/usage`、`/doc/`、`/note/`。
- `agent-status\server\web\index.html`：前端，內嵌在 exe 內，改了要重新 build。
- 狀態檔超過 7 天會被清掉，連同 `.lock` 檔。

## 2. 安全限制

- 只接受 Host 標頭是本機的請求，其他 Host 回 403，防止網頁用 DNS rebinding 讀看板。
- 專案內的 `.html`、`.svg` 經 `/doc/` 開啟時帶 sandbox CSP，無法讀 `/api/status` 或其他專案的檔案。
- `/api/tasks/run`、`/api/tars/check` 與 `/api/hq-ai01/check` 只接受看板自己頁面發出的 POST，其他網站與 sandbox 頁面（Origin 為 `null`）一律拒絕。

## 3. 各工具的資料來源

| 工具 | session 清單與狀態 | 上下文大小 | window |
|---|---|---|---|
| Claude Code | hook 狀態檔 | hook 寫入 | 固定 1M |
| Antigravity | hook 狀態檔，標題讀 `annotations\<id>.pbtxt` | token 監看，壓縮後以 checkpoint 之後的上下文為準 | 固定 1M |
| Codex | 讀 Codex 自己的 `state_5.sqlite` 與 rollout jsonl | rollout 的 `token_count` 事件，取 `last_token_usage.total_tokens` | rollout 的 `model_context_window`，隨模型不同 |

Codex 桌面版的 hook 在沙箱內寫不進狀態資料夾，所以 Codex 不靠 hook。Codex 沒有待核准的紀錄，Codex session 的狀態只有 `running` 與 `waiting`，不會是 `blocked`。

Codex 開啟的判斷：桌面版（`ChatGPT.exe` 啟動的 `codex.exe`）要有可見視窗才算開啟，縮到系統匣算關閉；其他 `codex.exe` 視為 CLI，算開啟。兩者都沒有時，Codex 分頁顯示「Codex 未開啟」。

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

- 分頁上方有一列大分類：AI（Claude Code、Codex、Antigravity）、LLM（TARS、hq-ai01）、WIN（Win排程與其他電腦）、Code Search（PO筆記、EBS程式查詢）。下面只顯示該分類的分頁，切回分類時開上次看的那個；Code Search 第一次開的是 PO筆記。分類的數字標籤是底下各分頁的加總。
- 底色、文字與選取都用石墨灰階，顏色只留給狀態燈：紅是卡住或失敗，琥珀是等你下一步，藍是執行中，灰是可能已中斷、已停用。
- 選取的大分類在深色模式是白底深字，在淺色模式是黑底白字；下面一層分頁的選取是淺一階的灰底，用來區分層級。
- 狀態卡的數字是 0 時，圓點變空心、字與外框變灰。
- 後端的 `waiting` 在 Win排程 是「正常」，在 TARS 與 hq-ai01 是「活著」，這兩處用灰色，不用琥珀。
- 數字標籤：底下有卡住、失敗或沒有回應時是紅色，只有等你下一步時是琥珀色。
- 用量卡是灰底，用量到 90% 時進度條變紅。
- PO筆記 的內頁與專案文件頁（`md.html`）用同一組顏色，兩個檔各自寫一份色碼，改色時要一起改。

## 6. Win排程分頁

- 資料由 PowerShell 讀工作排程器，列出 `\Microsoft\` 以外、由本帳號建立或以本帳號執行的任務，結果快取 10 秒。
- 卡片狀態對應：上次執行失敗是 `blocked`，正常是 `waiting`，執行中是 `running`，已停用是 `stale`。`0x40010004`（被終止）不算失敗。
- 清單依用途分組，預設收起，按 `+` 展開、`−` 收起，展開狀態存在瀏覽器。搜尋或點狀態卡篩選時全部展開。組內有上次失敗的排程時，標題顯示紅色數字。
- 分組對照在 `%USERPROFILE%\.agent-status\task-groups.txt`，每行 `排程名稱=用途`，順序就是分組順序；沒列到的歸「其他」，沒有這個檔就不分組。每次讀取清單時重讀，改完不用重啟。
- 「立即執行」按鈕呼叫 `/api/tasks/run`，由工作排程器啟動該任務，結果碼要等任務結束才會更新。
- 排程可以自己寫進度檔 `%USERPROFILE%\.agent-status\task-progress\<排程名稱>.json`，看板有讀到就在該排程的詳情用表格顯示各類型的完成數，並可展開未完成清單。格式是 `{"at": unix 秒, "rows": [{"type", "done", "all", "note", "pending": [{"name", "state", "reason"}]}]}`，`state` 是 `失敗`、`排除` 或 `等待`。只讀本機排程，檔案不是有效 JSON 就不顯示。目前只有 `LangGraph_DailyAnalyze` 會寫。
- 其他電腦的排程列在 `%USERPROFILE%\.agent-status\remote-tasks.txt`，每行 `標籤=電腦名稱`，例如 `V:=PC-REMOTE-01`。遠端用 `Schedule.Service` COM（RPC）讀取，不需要對方開 WinRM。
- 「電腦資訊」按鈕呼叫 `/api/tasks/host`，顯示機型、作業系統、CPU、RAM、本機磁碟與開機時間，本機與其他電腦都有。資料由 CIM 讀取，遠端走 DCOM，用看板的 Windows 帳號連線，也不需要 WinRM。
- 電腦資訊每次展開讀一次，不定時更新，畫面標示讀取時間。CPU 使用率是讀取當下的值。連不到電腦時顯示 Windows 的錯誤訊息。
- `/api/tasks/host` 只接受 `remote-tasks.txt` 裡的標籤，其他回 404。

## 7. TARS 分頁

- TARS 是公司的 LLM。「確認活著」實際問它一句話，收到回答才算活著；閘道有回應但沒有回答（例如 HTTP 502）算沒有回應。30 秒沒有回應算失敗。
- 開啟分頁時，若上次確認超過 5 分鐘或還沒確認過，會自動問一次。不在背景定時詢問。結果只存在記憶體，看板重啟後清空。
- 上次確認失敗時，分頁標籤顯示紅點數字 1。
- 位址與模型寫在 `%USERPROFILE%\.agent-status\tars.txt`（`url=`、`model=` 各一行），不寫進 repo。
- 請求的 User-Agent 是 `AgentStatus`。公司網路會重設 User-Agent 為 `curl` 的連線（2026-12-24 實測），所以 curl 預設值測不出 TARS 的死活。

### 7.1 hq-ai01 分頁

- hq-ai01 是公司的模型閘道，後面有多個模型。分頁左邊列出每個模型的名稱與狀況，右邊顯示選取模型的回答、回應時間或錯誤。
- 模型清單每次確認時從閘道的 `/models` 讀，不寫死。讀到清單後同時對每個模型各問一句話，每個模型 30 秒沒有回應算失敗。
- 模型有回答，或只回了推理內容（`reasoning_content`）就用完字數上限，都算活著；後者在畫面註明沒有答完。
- 回應的 `model` 與模型名稱不同時，畫面顯示實際回答的模型。
- 何時自動確認與 TARS 分頁相同。分頁的紅色數字標籤是沒有回應的模型數，讀不到清單時是 1。
- 測試用的 `mistral-5-nano` 與 `mistral-5-nano-translate` 不計入紅色數字標籤，清單照樣顯示它們的狀況。名單是 `index.html` 的 `HQAI_TEST`。
- 位址寫在 `%USERPROFILE%\.agent-status\hq-ai01.txt`（一行 `url=`，到 `/v1` 為止），不寫進 repo。

### 7.2 EBS程式查詢 分頁

- 用程式名查 PROD `APPS` 的 `SUNON*` 程式（PROCEDURE、FUNCTION、PACKAGE、TRIGGER、VIEW）是做什麼的。只查詢，不呼叫模型。
- 資料一律經 `query.py` 讀取，不直接開快照的 `.db`。`query.py` 的完整路徑寫在 `%USERPROFILE%\.agent-status\ebs-query.txt`（一行 `script=`），不寫進 repo。
- `query.py` 不收綁定變數，所以 `/api/ebs/object` 只接受符合識別字格式的名稱與上述五種類型，其他回 400。
- 程式清單讀一次約 5 秒，在記憶體保留 30 分鐘，搜尋直接從清單篩選。完全同名的排第一，其次是開頭相符的，最多列 100 支。
- 類型按鈕由 `/api/ebs` 的 `type` 參數篩選，先篩類型再取前 100 支，所以不會漏掉排在後面的。沒有輸入程式名、只選類型也會列出。
- 搜尋框輸入的字自動轉成大寫，只限這個分頁。
- 功能摘要取最新一份 LangGraph 分析報告，畫面標明由模型產生。報告的原始碼與目前快照不同時，提示摘要可能過時。
- 說明註解取原始碼前 80 行內第一段三行以上的區塊註解；沒有就取程式碼開始之前的 `--` 註解。被註解掉的程式碼不算。PACKAGE 先看 spec，再看 body。
- IT 負責人與登記的需求取自 `prod_prgman` 的客製程式清單。登記名稱有 `名稱:說明`、`名稱-說明`、`PKG.子程式` 三種寫法，比對時只取開頭的識別字，所以一個 PACKAGE 可能有多筆。
- Concurrent 程式只列執行方式是 PL/SQL 預存程序（代碼 `I`）的，已停用的會標示。
- 「誰用到這支程式」取 `all_dependencies` 的直接相依，PACKAGE 自己的 body 不算。動態 SQL、Form、報表的呼叫查不到，畫面有註明。
- 五個查詢同時執行。其中一個失敗時，只有那一段顯示錯誤，其他段照常顯示。
- 「看原始碼」呼叫 `/api/ebs/source`，按了才讀，顯示時取代說明各段，再按一次回到說明。名稱與類型的檢查與 `/api/ebs/object` 相同。
- 原始碼附行號。PACKAGE 的 spec 與 body 分成兩段，各自從第 1 行起算，與 Oracle 錯誤訊息的行號一致。
- 「複製」給的是 `all_source`（VIEW 是 `all_views`）的原文，不補 `CREATE OR REPLACE`，避免誤貼就編譯。
- 沒有嵌入 LangGraph 的分析工作台：那個網頁要另外啟動，查一支程式的步驟也較多（2026-12-24 使用者決定）。

### 7.3 PO筆記 分頁

- 搜尋並顯示本機一個資料夾的 Markdown 筆記，可以刪除，不能編輯。編輯用筆記自己的工具，避免兩邊同時改同一篇。
- 「刪除筆記」先跳確認，再呼叫 `DELETE /api/notes?file=<檔名>`，把檔案移到筆記資料夾的 `_bak`，檔名加上 `.deleted.<時間>`。要救回時移回原資料夾並改回原檔名。每日匯入不會把刪掉的筆記建回來。
- 刪除只接受 `DELETE`，其他網站或筆記裡的表單送不出這種請求。
- 筆記頁上方顯示檔案的修改日期，取自回應的 `Last-Modified`。
- 資料夾寫在 `%USERPROFILE%\.agent-status\po-notes.txt`（一行 `dir=`）。筆記是私人內容，標題、內文與路徑都不寫進 repo，測試用假筆記。
- 只列檔名是三位數序號開頭的 `.md`（`NNN_名稱.md`），子資料夾不列。
- 搜尋不分大小寫，用空格分開的每個字都要出現。標題符合的排最前面，其次是「語意用途」那一行，再來是內文，最多列 100 篇。圖片裡的字搜不到。
- 還沒輸入關鍵字時，依 `%USERPROFILE%\.agent-status\po-groups.txt` 的主題分群，預設收起，展開的群記在瀏覽器。一行一群（`主題=關鍵字,關鍵字`），行的順序就是畫面的順序。沒有這個檔就不分群。
- 每篇只放一群：取標題裡最先出現的關鍵字，標題沒有才看「語意用途」，都沒有就放「其他」。英文關鍵字要是獨立的字，`PR` 不會配到 `PRICE`；在「語意用途」裡 `PO_LINES` 這種表名也不算。
- 「最近7天修改」只列檔案修改時間在 7 天內的筆記，編號大的在前，每篇顯示日期，可以和關鍵字一起用。匯入程式重排筆記時要保留檔案時間，否則全部筆記都會被列進來。
- 筆記留在記憶體，每次搜尋時只重讀修改時間或大小有變的檔案，所以在別處改完不用重啟看板。
- 筆記用 `/note/<檔名>` 開成獨立頁面，再以 iframe 放進看板。頁面的 CSP 不准執行筆記裡的 script，所以筆記內的 HTML 無法呼叫看板的 API。圖片只收 `images` 資料夾下的 png 與 jpg。
- 筆記由 Excel 轉成，SQL 一行佔表格一列。`md-view.js` 把整段獨佔其列的 SQL 轉成程式碼區塊，附複製按鈕。只改顯示，不改筆記檔，也只套用在 `/note/`。
- 旁邊欄位有資料，或語句看起來不完整（例如後面還有 `WHERE`、括號沒收完）時，留在表格，避免複製到漏掉條件的 `UPDATE` 或 `DELETE`。
- 連續的空白列收成一列，表格結尾的空白列不顯示。程式碼區塊內的連續空白行最多留兩行。
- 表格被 SQL 區塊、圖片或文字方塊隔成幾段時，每段各自隱藏整欄空白的欄位。
- 筆記檔把圖片與文字方塊列在最後，並註明原本的位置（`原在 A28，表格第 28 列`；只有一欄的工作表寫 `內文第 5 行`）。`md-view.js` 依這個註明把它們搬回原本的列或行，只改顯示。沒有註明的留在頁面下方。
- Excel 內嵌的檔案由匯入程式取出放 `files` 資料夾，筆記在原位置放連結。看板只收檔名是 `NNN_n_名稱` 的檔。HTML 開新分頁，CSP 用 sandbox 並擋掉連線與表單，所以報告裡的 script 讀不到看板的 API。其他類型一律下載。
- 圖片或文字方塊落在一段 SQL 或 PL/SQL 中間時，放到整段後面，避免複製到漏掉 `WHERE` 的語句。

## 8. 建置與發佈

- 重啟：用 PowerShell 停止 `AgentStatus`，`go build -ldflags "-H windowsgui" -o ..\AgentStatus.exe .`，再 `Start-Process`。不可從 Bash 啟動。
- 測試：`go test` 與 `node mdview_sql_test.mjs`（server），以及 `python test_hook.py`、`python test_antigravity.py`（hook）。修 bug 先寫能重現的測試。
- 版號用 git tag。新增或移除功能升 minor，修正升 patch。
- 使用者訊息含「上Git」時才 commit、push、tag，三件一起做。
