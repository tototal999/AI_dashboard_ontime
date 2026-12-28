// node mdview_sql_test.mjs：表格裡的整段 SQL 要變成獨立區塊。資料都是假的。
import fs from "node:fs";
import vm from "node:vm";
const web = new URL("./web/", import.meta.url);
const ctx = vm.createContext({ document: { addEventListener() {}, documentElement: { dataset: {} } }, localStorage: { getItem: () => "0" }, matchMedia: () => ({}) });
vm.runInContext(fs.readFileSync(new URL("marked.umd.js", web), "utf8"), ctx);
vm.runInContext(fs.readFileSync(new URL("md-view.js", web), "utf8"), ctx);

const esc = c => c.replaceAll("|", "\\|").replaceAll("\n", "<br>");
const table = rows => rows.map((r, i) => "| " + r.map(esc).join(" | ") + " |" + (i ? "" : "\n|" + "---|".repeat(r.length))).join("\n") + "\n";
const col = (lines, n = 3, c = 0) => lines.map(l => Array.from({ length: n }, (_, i) => i === c ? l : ""));
const convert = src => ctx.splitSql ? ctx.splitSql(src) : src;
const blocks = src => ctx.marked.lexer(convert(src)).filter(t => t.type === "code").map(t => t.text);

let bad = 0, n = 0;
function eq(name, want, got) {
  n++;
  const ok = JSON.stringify(want) === JSON.stringify(got);
  if (!ok) bad++;
  console.log(`QA_RESULT|STATUS:${ok ? "PASS" : "FAIL"}|EXPECTED:${JSON.stringify(want)}|ACTUAL:${JSON.stringify(got)}|${name}`);
}

const upd = ["UPDATE DEMO_LINES L", "   SET L.CODE = 'CLOSED'", " WHERE L.ID IN", "          (SELECT ID", "             FROM DEMO)", "   AND L.X = 1;"];
eq("縮排保留、說明列不算 SQL", [upd.join("\n")], blocks(table(col(["問題說明", "Line Update", ...upd, "", "其他說明"]))));
eq("|| <> * 照原樣", ["SELECT a.*, '<b>' || b_1 || '*'\n  FROM t\n WHERE x <> 1"], blocks(table(col(["說明", "SELECT a.*, '<b>' || b_1 || '*'", "  FROM t", " WHERE x <> 1"]))));
eq("SQL 從表頭列開始", ["SELECT 1\n  FROM DUAL;"], blocks(table(col(["SELECT 1", "  FROM DUAL;"]))));
eq("SQL 在第 2 欄", ["SELECT 1\n  FROM DUAL;"], blocks(table(col(["說明", "SELECT 1", "  FROM DUAL;"], 3, 1))));
const pl = ["DECLARE", "  v NUMBER;", "", "BEGIN", "  IF v = 1 THEN", "    v := 2;", "  END IF;", "", "  BEGIN", "    NULL;", "  END;", "", "  COMMIT;", "END;", "/"];
eq("PL/SQL 不被空白列切斷", [pl.join("\n")], blocks(table(col(["說明", ...pl, "", "後面的說明"]))));
eq("前面的註解一起收，兩段分開", ["--第一段\nSELECT 1\n  FROM DUAL;", "--第二段\nDELETE FROM T\n WHERE ID = 1;"], blocks(table(col(["--第一段", "SELECT 1", "  FROM DUAL;", "", "--第二段", "DELETE FROM T", " WHERE ID = 1;"]))));
eq("沒有分號也分成兩段", ["SELECT 1\n  FROM A", "SELECT 2\n  FROM B"], blocks(table(col(["SELECT 1", "  FROM A", "", "SELECT 2", "  FROM B"]))));
eq("旁邊欄位有資料就維持表格", [], blocks(table([["SELECT 1", "", ""], ["  FROM A", "備註", ""], [" WHERE X = 1;", "", ""]])));
eq("只有開頭字像 SQL 不算", [], blocks(table(col(["Update 進度", "Select 供應商", "完成"]))));
eq("一格內多行 SQL，字串內的 <br> 不拆", ["SELECT 'a<br>b'\n  FROM DUAL;"], blocks(table([["x", ""], ["SELECT 'a<br>b'\n  FROM DUAL;", ""]])));
eq("WHERE 被說明列隔開就不轉，避免複製到沒有 WHERE 的 UPDATE", [], blocks(table(col(["UPDATE T", "   SET A = 1", "中文說明", " WHERE ID = 1;"]))));
eq("分號後面還有 WHERE 也不轉", [], blocks(table(col(["DELETE FROM T;", " WHERE ID = 1;"]))));
eq("後半句寫在別欄就不轉", [], blocks(table([["UPDATE T", ""], ["   SET A = 1,", ""], ["", "       B = 2"], ["", " WHERE ID = 1;"]])));
eq("括號沒收完就不轉", [], blocks(table(col(["SELECT A", "  FROM T", " WHERE ID IN (SELECT ID", "中文說明"]))));
const gaps = convert(table([["說明", ""], ["", ""], ["", ""], ["", ""], ["下一段", ""], ["", ""], ["", ""]]));
eq("連續空白列收成一列，結尾的空白列拿掉", "| 說明 |  |\n|---|---|\n|  |  |\n| 下一段 |  |", gaps.trim());
const fenced = "```\n| SELECT 1 |  |\n|---|---|\n| FROM A |  |\n```\n";
eq("程式碼區塊裡的表格不動", fenced, convert(fenced));
const rest = convert(table([["名稱", "值"], ["SELECT 1", ""], ["  FROM A;", ""], ["  子項", "5"]]));
eq("後半段表格用空白表頭、保留縮排", true, rest.includes("|  |  |\n|---|---|\n| <span class=\"ind\">  </span>子項 | 5 |"));
eq("不用 nbsp", false, /nbsp|\u00a0/.test(rest));
eq("沒有表格就原樣", "# A\n\n文字\n", convert("# A\n\n文字\n"));
const view = fs.readFileSync(new URL("md-view.js", web), "utf8");
eq("只套用在 /note/", true, /location\.pathname\.startsWith\("\/note\/"\) \? splitSql\(src\) : src/.test(view));
console.log(`QA_RESULT|STATUS:${bad ? "FAIL" : "PASS"}|EXPECTED:${n} 項 PASS|ACTUAL:${n - bad} 項 PASS、${bad} 項 FAIL|合計`);
process.exit(bad ? 1 : 0);
