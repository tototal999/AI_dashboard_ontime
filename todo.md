# 待辦

## 第一批（正確性與資料外洩）— 已完成（v1.1.1；檔案鎖於 v1.2.0 commit）

- [x] 1. 看板檢查 Host 標頭 → `TestLocalOnly` 改前 5 筆 FAIL、改後 PASS；實機外來 Host 回 403
- [x] 2. hook 沿用狀態檔的 cwd，只有 `SessionStart` 重設 → `test_hook.py` 改前 4 項 FAIL、改後 PASS
- [x] 3. 平行的 `PostToolUse` 蓋掉步驟 → Codex 審查指出隨機排程測試證明不了；改用 `msvcrt` 檔案鎖，持鎖測試改前 FAIL、改後 PASS
- [x] 4. hook 測試搬進 `agent-status\hook\test_hook.py` → 現 47 項全數 PASS
- [x] 5. README 驗證狀態表與 `main.go`、hook 的過期註解 → 已改

## 之後（輪到才展開）

- 7. 安裝腳本 — 要裝到別台機器時才做
- 8. `/api/status` 的文件搜尋加快取 — session 多到畫面卡頓時才做
- 9. hook 改寫進 exe 省掉 Python 啟動 — 覺得 agent 變慢時才做
- 10. 看板讀 `AGENT_STATUS_DIR` — 要改目錄時才做
- 11. 實機驗證 — Codex 事件、`blocked` 畫面、375px 下一步面板已驗證（見 README）；剩 Codex `update_plan` 步驟（`codex exec` 沒有這個工具，要在桌面版驗）與 `stale`
- [x] 12. 375px 寬詳情卡標題列被擠壓 → 標題區塊改 `flex:1 1 220px`，375px 與 1280 寬實機檢查通過
