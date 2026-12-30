# 待辦

## 第一批（正確性與資料外洩）— 已完成（v1.1.1；檔案鎖於 v1.2.0 commit）

- [x] 1. 看板檢查 Host 標頭 → `TestLocalOnly` 改前 5 筆 FAIL、改後 PASS；實機外來 Host 回 403
- [x] 2. hook 沿用狀態檔的 cwd，只有 `SessionStart` 重設 → `test_hook.py` 改前 4 項 FAIL、改後 PASS
- [x] 3. 平行的 `PostToolUse` 蓋掉步驟 → Codex 審查指出隨機排程測試證明不了；改用 `msvcrt` 檔案鎖，持鎖測試改前 FAIL、改後 PASS
- [x] 4. hook 測試搬進 `agent-status\hook\test_hook.py` → 現 47 項全數 PASS
- [x] 5. README 驗證狀態表與 `main.go`、hook 的過期註解 → 已改

## 之後（輪到才展開）

- 7. 安裝腳本 — 要裝到別台機器時才做
- 8. `/api/status` 的文件搜尋加快取 — session 多到畫面卡頓時才做（2026-11-17 量過：8 個 session、git 快取有效時整個 `/api/status` 是 0.018 到 0.046 秒，還不需要）
- 9. hook 改寫進 exe 省掉 Python 啟動 — 覺得 agent 變慢時才做
- 10. 看板讀 `AGENT_STATUS_DIR` — 要改目錄時才做
- 11. 實機驗證 — Codex 事件、`blocked` 畫面、375px 下一步面板已驗證（見 README）；剩 Codex `update_plan` 步驟（`codex exec` 沒有這個工具，要在桌面版驗）與 `stale`
- [x] 12. 375px 寬詳情卡標題列被擠壓 → 標題區塊改 `flex:1 1 220px`，375px 與 1280 寬實機檢查通過
- [x] 13. 專案 `.html`、`.svg` 帶 sandbox CSP → `TestDocSandbox` 改前 FAIL、改後 PASS
- [x] 14. 刪掉超過 7 天的狀態檔與 `.lock` → `TestCleanOld` 改前 FAIL、改後 PASS
- [x] 15. git 快取過期時先回舊值、背景更新 → `TestCachedGitInfo` 改前 FAIL、改後 PASS
- [x] 16. Antigravity 分頁（狀態檔由 `claude_hook_adapter.py` 寫入）→ 瀏覽器 1280／375 寬檢查通過
- [x] 17. Antigravity 用量卡片（`agy -p /usage`）→ `TestParseAgyUsage`、`TestFetchAgyUsageMissing` 改前 FAIL、改後 PASS
- [x] 18. Antigravity 改用 repo 內的 `antigravity_status.py` → `test_antigravity.py` 改前 12 筆 FAIL、改後 18 項 PASS；CLI 與桌面版實機通過
- [x] 19. Win排程分頁（非系統排程、可立即執行）→ `tasks_test.go` 改前 FAIL、改後 PASS；測試排程實際執行通過
- [x] 21. 其他電腦的 Win排程分頁（`remote-tasks.txt`，V: = PC-REMOTE-01）→ `TestRemoteTasks` 改前 FAIL、改後 PASS；清單與 `schtasks /s` 一致；遠端立即執行未實測
- [x] 22. Win排程只列自己的排程、`0x40010004` 算被終止、遠端分頁顯示電腦與 IP → `TestTaskOwner`、`TestParseTasks`、`TestRemoteTasks` 改前 FAIL、改後 PASS；PC-REMOTE-01 只剩 `ERP_TO_EXCEL_Backup`
- 20. Antigravity 訂閱到期日 — 沒有公開的唯讀介面，使用者喊停；要做時再選手動填日期或探測桌面版本機服務
- [x] 23. README 是 Big5 時專案目的亂碼 → `TestReadmeGoalBig5` 改前 FAIL、改後 PASS（v1.10.1）
- [x] 24. 每個 session 顯示上下文大小、建議 `/compact`；Antigravity token 監看 → `test_hook.py`、`test_antigravity.py` 改前 FAIL、改後 PASS（v1.11.0）
- [x] 25. Antigravity 壓縮後仍算舊上下文 → `CHECKPOINT` 測試改前 FAIL（477,941）、改後 PASS（6,364）（v1.11.0）
- [x] 26. 上限 Claude／Agy 1M、Codex 用 rollout 記錄值；門檻 Claude／Agy 300K、Codex 100K；卡片顯示「xxK / 上限（%）」、建議壓縮的排最前面 → `TestCompactAdvised`、`TestSessionCompactAntigravity`、`TestCompactFirst` 改前 FAIL、改後 PASS
- [x] 27. Codex 桌面版 26.1212 的 hook 在沙箱寫不進狀態檔 → 看板改讀 `state_5.sqlite`、`thread_history_1.sqlite` 與 rollout；`TestReadCodexSessions`、`TestBoardSessions` 改前編譯失敗、改後 PASS；正式資料顯示 PO_SIMP
- [x] 28. Antigravity session 只顯示資料夾名稱、分不出是哪個對話 → 讀 `annotations\<id>.pbtxt` 的標題；`TestAgyTitle` 改前編譯失敗、改後 PASS；正式資料顯示「自動開立PR-2.Form3計算邏輯」
- [x] 29. Codex 沒開仍列出今天的 session → Codex 桌面版沒有可見視窗（含縮到系統匣）且沒有 CLI 時，Codex 分頁顯示「Codex未開啟」；`TestBoardSessions`、`TestCodexOpenIn` 改前編譯失敗、改後 PASS；正式環境系統匣狀態回 false，開視窗回 true 未實測
- [x] 30. Codex 828K 的 session 在 100K（約 12%）就建議 `/compact` → Codex 門檻改 250K；`TestCompactAdvised` 改前 FAIL、改後 PASS；正式資料 491130（130K）不再提示（v1.13.3）
- [x] 31. 卡片底部的線改成上下文佔比（原為任務進度，步數仍顯示在 meta 列），一般為文字色、超過 `/compact` 門檻為紅色 → 瀏覽器核對 Claude Code 9 張、Codex 1 張卡的線寬與 % 一致；紅色用假資料（260K / 258K）核對（v1.13.4）
- [x] 32. 清單改成釘選在最上面、其餘依上下文 token 由多到少排（取代第 26 項「建議壓縮的排最前面」）→ `TestMostContextFirst` 改前 FAIL（b a c d e）、改後 PASS（c b a e d）；瀏覽器核對 Claude Code 9 張卡由 266K 遞減到 106K，暫時釘選 106K 那張時排在「已釘選」群（v1.13.5）
- [x] 33. 拿掉釘選功能（含 `/api/pins`、「已釘選／其他」群組），清單只依上下文 token 由多到少排 → `go test` PASS；`/api/pins` 回 404；瀏覽器 Antigravity 分頁依序 268K、76K、69K、4K，釘選鈕 0 個、無 console 錯誤；舊檔 `~\.agent-status\pinned_sessions.txt` 程式不再讀取（v1.14.0）
- [x] 34. Tars 頁簽：公司 LLM 狀態與「確認活著」按鈕，位址放 `tars.txt` → `TestReadTars`、`TestCheckTars`、`TestTarsHandlers` 全數 PASS；瀏覽器確認活著、沒有回應、未設定三種畫面
- [x] 35. Win排程依用途分組，按 + 展開、− 收起，對照放 `task-groups.txt` → `TestTaskGroups` 改前 4 項 FAIL、改後 PASS；瀏覽器確認展開、收起、搜尋、篩選、V: 分頁
- [x] 36. hq-ai01 頁簽：列出閘道每個模型的名稱與狀況，位址放 `hq-ai01.txt` → `TestReadHqai`、`TestCheckHqai`、`TestHqaiHandlers` 改前編譯失敗、改後 PASS；正式看板 1280 與 375 寬檢查通過，與閘道實際回應一致
- [x] 37. `LangGraph_DailyAnalyze` 詳情用表格顯示各 Type 的完成／全部與未完成原因，資料由 LangGraph 寫 `task-progress` → `TestTaskProgress` 改前編譯失敗、改後 PASS；預覽版 1280 與 375 寬、正式看板 1280 寬檢查通過，批次執行中數字會更新
- [x] 38. EBS程式查詢 頁簽：輸入程式名顯示 PROD 程式的功能摘要與開頭說明註解，`query.py` 路徑放 `ebs-query.txt` → `TestReadEbs`、`TestHeaderComment`、`TestEbsSearch`、`TestEbsObject` PASS；預覽版 1280 與 375 寬檢查通過，五種類型都用 PROD 快照查過；正式看板 API 查 `SUNONDEMO0001_P` 正確
- [x] 39. EBS程式查詢 改版面，搜尋框自動轉大寫 → 正式看板輸入小寫 `sunondemo0001` 轉成大寫並列出 4 支
- [x] 40. EBS程式查詢 加類型按鈕，後端 `/api/ebs` 加 `type` → `TestEbsSearch` 改前 FAIL、改後 PASS；正式看板五種類型的支數與 PROD 快照一致
- [x] 41. 分頁上方加大分類 AI／LLM／WIN／Code Search，紅點數字加總；同一台電腦的 Win排程 分頁不會重複加入 → 正式看板四個分類的分頁與加總檢查 PASS；重複加入的成因未重現過
- [x] 42. PO筆記 頁簽：搜尋並顯示本機筆記資料夾，路徑放 `po-notes.txt` → `TestNotesSearch`、`TestNotesLimit`、`TestNotesNotSet`、`TestNotesPage` 改前 FAIL、改後 PASS；預覽版 774 篇都能開啟，1280 與 375 寬、深淺色檢查通過；中文輸入法逐字選字未測
- [x] 43. EBS程式查詢 加 IT 負責人、登記的需求、Concurrent 程式名稱、誰用到這支程式 → `go test` PASS；正式看板抽 8 支程式，三種筆數都與 PROD 快照一致
- [x] 44. PO筆記 左邊依業務主題分群，主題與關鍵字放 `po-groups.txt` → `TestNotesGroups` 改前編譯失敗、改後 PASS；預覽版 1280 與 375 寬檢查通過；正式看板每篇都剛好在一群
- [x] 45. PO筆記 表格裡的 SQL 獨立成程式碼區塊並附複製按鈕 → `mdview_sql_test.mjs` 改前 10 項 FAIL、改後 PASS；781 篇轉換前後內容比對 0 篇有差異；沒有實際貼到 TOAD 試過（v1.18.0）
- [x] 46. PO筆記 連續空白列收成一列 → `mdview_sql_test.mjs` 改前 1 項 FAIL、改後 20 項 PASS（v1.18.0）
- [x] 47. EBS程式查詢 加「看原始碼」，附行號與複製按鈕 → `TestEbsSource` 改前 FAIL、改後 PASS；PROCEDURE、PACKAGE、TRIGGER、VIEW 各一支與 PROD 快照逐字一致；FUNCTION 未單獨測
- [x] 48. Win排程 加「電腦資訊」，顯示 CPU、RAM、磁碟與開機時間 → `TestHostInfo` 改前 FAIL、改後 PASS；PC-REMOTE-01 的磁碟容量與網路磁碟機一致，CPU 與 RAM 沒有第二個來源可核對
- [x] 49. PO筆記 圖片與文字方塊搬回原本的列或行，不切斷 SQL → `mdview_sql_test.mjs` 改前 17 項 FAIL（與 50 合計）、改後 37 項 PASS；782 篇比對，每個圖文剛好出現一次，單欄筆記的內文順序不變，沒有 `UPDATE`、`DELETE` 與 `WHERE` 被切開（v1.20.0）
- [x] 50. PO筆記 隱藏整欄空白的欄位，程式碼區塊的連續空白行最多留兩行 → 測試同 49（v1.20.0）
- [x] 51. PO筆記 加「最近7天修改」按鈕，依編號由大到小 → `TestNotesRecent` 改前 FAIL、改後 PASS；預覽版開關、搭配關鍵字、查無結果正常，1280 與 375 寬檢查通過；正式看板順序正確（v1.21.0）
- [x] 52. PO筆記 顯示 Excel 內嵌檔案的連結，HTML 隔離開啟、其他下載 → `TestNotesFile` 與 `mdview_sql_test.mjs` 新增的 3 項改前 FAIL、改後 PASS；正式看板 10 個附件內容與檔案相同；沒有附件的筆記顯示與改前逐字相同（v1.21.0）
- [x] 53. PO筆記 加「刪除筆記」，檔案移到 `_bak` → `TestNotesDelete` PASS：只有 `DELETE` 會刪，不合規則或不存在的檔名回 404，移到 `_bak` 的內容與原檔相同；正式看板沒有實際刪過筆記（v1.22.0）
- [x] 54. PO筆記 筆記頁顯示修改日期 → 正式看板抽 5 篇，畫面日期與檔案修改日期相同；沒有自動測試（v1.22.0）
- [x] 55. 大分類改成深藍底、選取橘底 → 預覽版 1280 寬深淺色截圖正常，375 寬沒有橫向捲動；正式看板深色截圖正常；滑鼠移過與鍵盤焦點的顏色未測（v1.22.0）
- [x] 56. 看板改用石墨灰階，顏色只表示狀態（取代第 55 項的深藍底與橘底），同時統一間距、字級，文件卡不重複印檔名 → `go test` 與 `mdview_sql_test.mjs` 40 項 PASS；預覽版 1280 寬截圖：深色看 AI、WIN、PO筆記，淺色看 AI、EBS程式查詢；375 寬四個分頁沒有橫向捲動；正式看板深色看 AI 與 TARS；用量 93%、Codex 未開啟、session 卡住是塞假資料看的；滑鼠移過、鍵盤焦點、淺色的筆記內頁未測（v1.22.1）
- [x] 57. PO筆記 移到 EBS程式查詢 前面，第一次開 Code Search 時顯示 PO筆記 → 正式看板的分頁順序正確；沒有自動測試（v1.22.1）
- [x] 58. hq-ai01 的兩個測試模型不計入紅色數字標籤 → 計數檢查 5 項，改前 2 項 FAIL、改後全部 PASS，檢查用的 script 不在 repo；正式看板 6 / 8 活著時沒有紅色數字標籤（v1.22.2）
