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
eq("連續空白列收成一列，結尾的空白列與整欄空白拿掉", "| 說明 |\n|---|\n|  |\n| 下一段 |", gaps.trim());
const fenced = "```\n| SELECT 1 |  |\n|---|---|\n| FROM A |  |\n```\n";
eq("程式碼區塊裡的表格不動", fenced, convert(fenced));
const rest = convert(table([["名稱", "值"], ["SELECT 1", ""], ["  FROM A;", ""], ["  子項", "5"]]));
eq("後半段表格用空白表頭、保留縮排", true, rest.includes("|  |  |\n|---|---|\n| <span class=\"ind\">  </span>子項 | 5 |"));
eq("不用 nbsp", false, /nbsp|\u00a0/.test(rest));
eq("沒有表格就原樣", "# A\n\n文字\n", convert("# A\n\n文字\n"));
// 圖片與文字方塊放回原本的列
const tail = (...s) => "\n## 文字方塊／圖形\n\n> 本工作表另含 1 張圖片\n\n" + s.join("\n\n") + "\n";
const pic = (k, row) => `![圖 ${k}（原在 A${row}，表格第 ${row} 列）](images/001_${k}.png)`;
const box = (k, row, text) => `### 文字方塊 ${k}（原在 D${row}，表格第 ${row} 列）\n\n\`\`\`\n${text}\n\`\`\``;
const seq = src => ctx.marked.lexer(ctx.splitSql(src)).filter(t => t.type !== "space" && t.type !== "blockquote")
  .map(t => t.type === "table" ? "表:" + [...t.header, ...t.rows.flat()].map(c => c.text).filter(Boolean).join(",") : t.type === "code" ? "碼:" + t.text : t.text);
const list = [["甲", "", ""], ["", "", ""], ["", "", "乙"], ["", "", "丙"]];
eq("圖文回到原本的列，空的標題拿掉", ["表:甲", "**文字方塊 1**（原在 D3）", "碼:SELECT 9", "表:乙,丙", pic(1, 9)],
  seq(table(list) + tail(pic(1, 9), box(1, 3, "SELECT 9"))));
eq("隱藏空白欄後不剩空格子", false, /\|  \|  \| 乙/.test(ctx.splitSql(table(list) + tail(box(1, 3, "x")))));
const half = col(["說明", "UPDATE T", "   SET A = 1", "", " WHERE ID = 1;", "結尾"]);
eq("圖片落在 UPDATE 中間時放到整段後面，不切斷 SQL", ["表:說明", "碼:UPDATE T\n   SET A = 1\n\n WHERE ID = 1;", pic(1, 4), "表:結尾"], seq(table(half) + tail(pic(1, 4))));
const lead = col(["說明", "--註解一", "--註解二", "SELECT 1", "  FROM A;"]);
for (const row of [3, 4]) eq(`圖片落在第 ${row} 列，SQL 上方的註解不分開`, ["表:說明", pic(1, row), "碼:--註解一\n--註解二\nSELECT 1\n  FROM A;"], seq(table(lead) + tail(pic(1, row))));
eq("程式碼區塊的連續空白最多 2 列", "```\nA\n\n\nB\n\n\nC\n\nD\n```\n", ctx.splitSql("```\nA\n\n \n\n\u3000\n\nB\n\n\nC\n\nD\n```\n"));
eq("表格轉出的 SQL 也最多 2 列空白", ["SELECT 1\n\n\n  FROM A;"], blocks(table(col(["SELECT 1", "", "", "", "", "  FROM A;"]))));
eq("文字方塊也最多 2 列空白", ["表:甲", "**文字方塊 1**（原在 D3）", "碼:x\n\n\ny", "表:乙,丙"], seq(table(list) + tail(box(1, 3, "x\n\n\n\n\ny"))));
const one = (lines, ...s) => "```\n" + lines.join("\n") + "\n```\n" + tail(...s);
const pic1 = (k, line) => `![圖 ${k}（原在 A${line}，內文第 ${line} 行）](images/001_${k}.png)`;
eq("單欄筆記：圖文回到原本的行，底部說明拿掉", ["碼:甲", pic1(1, 3), "碼:乙", "**文字方塊 1**（原在 D9）", "碼:x"],
  seq(one(["甲", "", "", "", "", "乙"], pic1(1, 3), "### 文字方塊 1（原在 D9，內文第 9 行）\n\n```\nx\n```")));
eq("單欄筆記：全部搬走後沒有剩下的標題與說明", false, /文字方塊／圖形|另含/.test(ctx.splitSql(one(["甲", "", "乙"], pic1(1, 2)))));
eq("單欄筆記：圖片不切斷 UPDATE", ["碼:UPDATE T\n   SET A = 1\n\n WHERE ID = 1;", pic1(1, 3), "碼:結尾"], seq(one(["UPDATE T", "   SET A = 1", "", " WHERE ID = 1;", "", "結尾"], pic1(1, 3))));
eq("單欄筆記：WHERE 被說明隔開也不切", ["碼:UPDATE T\n   SET A = 1\n\n中文說明\n\n WHERE ID = 1;", pic1(1, 3)], seq(one(["UPDATE T", "   SET A = 1", "", "中文說明", "", " WHERE ID = 1;"], pic1(1, 3))));
eq("單欄筆記：圖片不切斷 PL/SQL", ["碼:" + pl.join("\n"), pic1(1, 3)], seq(one(pl, pic1(1, 3))));
const proc = ["PROCEDURE P IS", "  v NUMBER;", "", "BEGIN", "  v := 1;", "", "  v := 2;", "END P;"];
eq("單欄筆記：圖片不切斷 PROCEDURE", ["碼:" + proc.join("\n"), pic1(1, 3)], seq(one(proc, pic1(1, 3))));
eq("單欄筆記：先算行號再縮空白", ["碼:甲\n\n\n乙", pic1(1, 9), "碼:丙"], seq(one(["甲", "", "", "", "", "", "乙", "", "", "", "丙"], pic1(1, 9))));
const file = (k, at) => `[附件 ${k}（原在 ${at}）：a_b.html](files/001_${k}_a_b.html)`;
eq("附件連結回到表格原本的列", ["表:甲", file(1, "D3，表格第 3 列"), "表:乙,丙"], seq(table(list) + tail(file(1, "D3，表格第 3 列"))));
eq("附件連結回到單欄筆記原本的行", ["碼:甲", file(1, "A3，內文第 3 行"), "碼:乙"], seq(one(["甲", "", "", "", "", "乙"], file(1, "A3，內文第 3 行"))));
const held = "附件 1（原在 A3，內文第 3 行）：s.sql（疑似含帳密，未取出，請開 Excel 看）";
eq("沒取出的附件也回到原本的行", ["碼:甲", held, "碼:乙"], seq(one(["甲", "", "", "", "", "乙"], held)));
const old = table(list) + tail("![圖 1](images/001_1.png)", "### 文字方塊 1\n\n```\nx\n```");
eq("沒有位置標示的舊筆記，圖文留在下面", ["表:甲,乙,丙", "文字方塊／圖形", "![圖 1](images/001_1.png)", "文字方塊 1", "碼:x"], seq(old));
eq("單欄筆記原樣", "```\nA\n```\n" + tail(box(1, 3, "x").replace("，表格第 3 列", "")), ctx.splitSql("```\nA\n```\n" + tail(box(1, 3, "x").replace("，表格第 3 列", ""))));
const view = fs.readFileSync(new URL("md-view.js", web), "utf8");
eq("只套用在 /note/", true, /location\.pathname\.startsWith\("\/note\/"\) \? splitSql\(src\) : src;/.test(view));
console.log(`QA_RESULT|STATUS:${bad ? "FAIL" : "PASS"}|EXPECTED:${n} 項 PASS|ACTUAL:${n - bad} 項 PASS、${bad} 項 FAIL|合計`);
process.exit(bad ? 1 : 0);
