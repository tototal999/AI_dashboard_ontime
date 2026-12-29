// Renders /doc/<session>/<file>.md and /note/<file>.md: md.html loads this, and the Markdown comes from <same path>?raw=1.
// The page's CSP blocks inline scripts, so HTML inside the Markdown cannot run code.
try {
  const m = localStorage.getItem("dark_mode");
  if (m === "1" || (m === null && matchMedia("(prefers-color-scheme: dark)").matches)) document.documentElement.dataset.theme = "dark";
} catch (_) {}

document.addEventListener("DOMContentLoaded", async () => {
  const name = decodeURIComponent(location.pathname.split("/").pop());
  const raw = location.pathname + "?raw=1";
  document.title = name;
  document.getElementById("name").textContent = name;
  document.getElementById("raw").href = raw;
  if (self !== top) { // inside the PO筆記 tab: keep the note in place and follow the board's theme
    document.getElementById("raw").target = "_blank";
    document.getElementById("theme").hidden = true;
    addEventListener("storage", e => {
      if (e.key !== "dark_mode") return;
      if (e.newValue === "1") document.documentElement.dataset.theme = "dark";
      else delete document.documentElement.dataset.theme;
    });
  }
  // Same key as the board, so the choice carries over both ways.
  document.getElementById("theme").addEventListener("click", () => {
    const dark = document.documentElement.dataset.theme !== "dark";
    if (dark) document.documentElement.dataset.theme = "dark";
    else delete document.documentElement.dataset.theme;
    try { localStorage.setItem("dark_mode", dark ? "1" : "0"); } catch (_) {}
  });
  const doc = document.getElementById("doc");
  try {
    const res = await fetch(raw, { cache: "no-store" });
    if (!res.ok) throw new Error(res.status);
    const src = await res.text();
    const changed = res.headers.get("Last-Modified");
    if (changed && location.pathname.startsWith("/note/")) document.getElementById("date").textContent = "修改 " + new Date(changed).toLocaleDateString("sv"); // sv: 2026-01-31
    const view = location.pathname.startsWith("/note/") ? splitSql(src) : src;
    doc.innerHTML = marked.parse(view);
    if (location.pathname.startsWith("/note/")) for (const h of doc.querySelectorAll("thead")) if (!h.textContent.trim()) h.remove(); // rows after a SQL block
    for (const a of doc.querySelectorAll('a[href^="files/"]')) a.target = "_blank"; // files that were embedded in the workbook
    addCopyButtons(doc, src, view);
  } catch (e) {
    doc.textContent = "讀不到這個檔案（" + e.message + "）";
  }
});

const COPY_ICON = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"><rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15V5a2 2 0 0 1 2-2h10"/></svg>`;

// getData returns { text, html }. With html, the clipboard holds both: Word and
// Outlook paste the formatted section, plain-text editors paste the Markdown.
function copyButton(getData, label) {
  const b = document.createElement("button");
  b.className = "copy";
  b.title = label === "複製" ? "複製" : "複製這一節（Markdown 與格式）";
  b.innerHTML = COPY_ICON + "<span>" + label + "</span>";
  b.addEventListener("click", async () => {
    const { text, html } = getData();
    try {
      if (html && window.ClipboardItem) {
        await navigator.clipboard.write([new ClipboardItem({
          "text/plain": new Blob([text], { type: "text/plain" }),
          "text/html": new Blob([html], { type: "text/html" }),
        })]);
      } else {
        await navigator.clipboard.writeText(text);
      }
      b.classList.add("done");
      b.lastChild.textContent = "已複製";
      setTimeout(() => { b.classList.remove("done"); b.lastChild.textContent = label; }, 1500);
    } catch (_) {
      b.title = "複製失敗";
    }
  });
  return b;
}

// Each top-level heading gets a button that copies its section: the heading
// and everything up to the next heading of the same or a higher level.
// Code blocks get a bar with the language and their own copy button.
function addCopyButtons(doc, src, view = src) {
  const tokens = marked.lexer(src);
  const sections = [];
  // Text boxes that moved into the table are no headings on the page.
  const shown = marked.lexer(view).filter(t => t.type === "heading").map(t => t.raw.trim());
  tokens.forEach((t, i) => {
    if (t.type !== "heading" || t.raw.trim() !== shown[0]) return;
    shown.shift();
    let end = i + 1;
    while (end < tokens.length && !(tokens[end].type === "heading" && tokens[end].depth <= t.depth)) end++;
    const md = tokens.slice(i, end).map(x => x.raw).join("").trim();
    sections.push({ text: md, html: marked.parse(md) });
  });
  const heads = doc.querySelectorAll(":scope > :is(h1, h2, h3, h4, h5, h6)");
  if (heads.length === sections.length) {
    heads.forEach((h, i) => {
      const b = copyButton(() => sections[i], "複製本節");
      b.classList.add("sec");
      h.append(b);
    });
  }
  for (const el of doc.querySelectorAll(":scope > pre")) {
    const code = el.querySelector("code") || el;
    const lang = ((code.className || "").match(/language-(\S+)/) || [])[1] || "code";
    const box = document.createElement("div");
    box.className = "code";
    const bar = document.createElement("div");
    bar.className = "code-bar";
    const name = document.createElement("span");
    name.textContent = lang;
    bar.append(name, copyButton(() => ({ text: code.textContent.replace(/\n$/, "") }), "複製"));
    el.replaceWith(box);
    box.append(bar, el);
  }
}

// ---------- SQL inside note tables ----------
// A note is an Excel sheet turned into one table, so a statement typed one line
// per row becomes one line per cell, and marked trims the indentation. splitSql
// rewrites the Markdown: each statement that stands alone in its rows becomes a
// ```sql block, and the rows around it stay a table.
const SQL_START = /^\s*\(*\s*(SELECT|WITH|UPDATE|INSERT\s+INTO|DELETE|MERGE|DECLARE|BEGIN|CREATE|ALTER)\b/i;
const SQL_PLSQL = /^\s*(DECLARE|BEGIN|CREATE\s+(OR\s+REPLACE\s+)?(PACKAGE|PROCEDURE|FUNCTION|TRIGGER|TYPE))\b/i;
const SQL_MORE = /^\s*([(),;\/+*=<>|'"]|--|(SELECT|FROM|WHERE|AND|OR|ON|SET|VALUES|GROUP|ORDER|HAVING|UNION|MINUS|INTERSECT|INNER|LEFT|RIGHT|FULL|CROSS|JOIN|WHEN|THEN|ELSE|END|CASE|EXISTS|NOT|IN|USING|START|CONNECT|FOR)\b)/i;
const SQL_NEEDS = {
  SELECT: /\bFROM\b/i, WITH: /\bSELECT\b/i, UPDATE: /\bSET\b/i, INSERT: /\b(VALUES|SELECT)\b/i, DELETE: /^\s*DELETE\s+(FROM\s+)?[\w$#.]+(\s*;|\s+\w+\s*;|[\s\S]*\bWHERE\b|\s*$)/i,
  MERGE: /\bUSING\b/i, DECLARE: /\bEND\b/i, BEGIN: /\bEND\b/i, CREATE: /\b(AS|IS|ON|BEGIN)\b|\(/i, ALTER: /^\s*ALTER\s+(TABLE|INDEX|SESSION|TRIGGER|PACKAGE|SYSTEM|SEQUENCE|USER|VIEW|PROCEDURE|FUNCTION)\b/i,
};
const SQL_REST = /^\s*(\)|(FROM|WHERE|AND|OR|SET|VALUES|INTO|GROUP|ORDER|HAVING|WHEN|ELSE|ELSIF|EXCEPTION|END)\b)/i;
const CJK_FIRST = /^\s*[\u3000-\u9fff\uff00-\uffef]/;
const indent = s => s.match(/^\s*/)[0].length;

// The cells as written, without the one space of padding on each side.
function rawCells(line) {
  return line.trim().replace(/^\||(?<!\\)\|$/g, "").split(/(?<!\\)\|/).map(c => c.replace(/^ | $/g, ""));
}

// Cell text as it was in Excel. A <br> inside a string literal is part of the SQL.
function cellText(c) {
  let quoted = false;
  return c.replaceAll("\\|", "|").replace(/'|<br>/g, m => {
    if (m === "'") quoted = !quoted;
    return m === "<br>" && !quoted ? "\n" : m;
  });
}

// The statement that starts at row i in column c: { end, text }, or null when it
// is not SQL or another column has data next to it.
function sqlAt(rows, i, c) {
  const alone = r => r.every((x, k) => k === c || !x.trim());
  const first = cellText(rows[i][c]);
  const word = first.match(SQL_START);
  if (!word) return null;
  const plsql = SQL_PLSQL.test(first);
  const lines = [];
  let end = i, open = 0, comment = false, done = false, gap = false;
  for (let k = i; k < rows.length; k++) {
    const text = cellText(rows[k][c]);
    if (!text.trim()) {
      if (!alone(rows[k])) { if (!done && !gap) return null; break; }
      gap = true;
      continue;
    }
    if (done && !/^\s*\/\s*$/.test(text)) break;
    if (k > i && !comment) {
      if (CJK_FIRST.test(text)) break;
      if (!plsql && gap && open <= 0 && !SQL_MORE.test(text)) break;
      if (!plsql && gap && open <= 0 && SQL_START.test(text) && !/\b(UNION|ALL|MINUS|INTERSECT|AS)\s*$|\($/i.test(lines.at(-1))) break;
    }
    if (!alone(rows[k])) return null;
    while (end + 1 < k) { lines.push(""); end++; }
    lines.push(text);
    end = k;
    gap = false;
    for (const l of text.split("\n")) {
      // Comments and strings do not count for brackets and ends.
      const m = l.replace(/'[^']*'/g, "''").match(/\/\*|\*\/|--|[()]|[^-\/*()]+|./g) || [];
      let code = "";
      for (const t of m) {
        if (comment) { if (t === "*/") comment = false; continue; }
        if (t === "/*") { comment = true; continue; }
        if (t === "--") break;
        if (t === "(") open++;
        if (t === ")") open--;
        code += t;
      }
      if (comment) continue;
      if (/^\s*\/\s*$/.test(l)) done = true;
      else if (plsql) done = /^\s*END(\s+(?!IF\b|LOOP\b|CASE\b)[\w$#"]+)?\s*;\s*$/i.test(code) && indent(l) <= indent(first);
      else if (code.trim()) done = /;\s*$/.test(code);
    }
  }
  // Cut off before its own WHERE or END: leave it in the table, so nobody copies half a statement.
  const next = rows.slice(end + 1).find(r => r[c].trim() && !CJK_FIRST.test(r[c]));
  if (next && SQL_REST.test(cellText(next[c])) || !done && (open > 0 || /,\s*$/.test(lines.at(-1)))) return null;
  const text = lines.join("\n");
  return SQL_NEEDS[word[1].split(/\s/)[0].toUpperCase()].test(text) ? { end, text } : null;
}

// Blank rows in Excel held space for pictures: two in a row are enough.
const squeeze = s => s.replace(/\n(?:[^\S\n]*\n){3,}/g, "\n\n\n");

// shapes: [{ row, raw }], pictures and text boxes to put back before that row
// (counted from 0). One that falls inside a statement goes after the statement,
// so moving it never cuts SQL in two.
function splitTable(raw, shapes = []) {
  const src = raw.trimEnd().split("\n");
  const width = rawCells(src[0]).length;
  const rows = [src[0], ...src.slice(2)].map(l => {
    const r = rawCells(l);
    while (r.length < width) r.push("");
    return r;
  });
  const line = r => "| " + r.filter((_, k) => used[k]).map(c => c.replace(/^ +(?=\S)/, s => `<span class="ind">${s}</span>`)).join(" | ") + " |";
  const out = [], todo = [...shapes].sort((a, b) => a.row - b.row);
  let rest = [], at = 0, used = [];
  const flush = () => {
    while (rest.length && !rest.at(-1).some(x => x.trim())) rest.pop();
    // Columns that are empty in this part only held space for a picture or text box.
    used = rest.length ? rest[0].map((_, k) => rest.some(r => r[k].trim())) : [];
    const n = used.filter(Boolean).length, rule = "|" + "---|".repeat(n);
    if (rest.length) out.push(at ? ["|" + "  |".repeat(n), rule, ...rest.map(line)].join("\n")
      : [line(rest[0]), rule, ...rest.slice(1).map(line)].join("\n"));
    rest = [];
  };
  const note = (r, c) => /^\s*(--|\/\*.*\*\/\s*$)/.test(cellText(r[c])) && r.every((x, k) => k === c || !x.trim());
  const place = row => {
    if (!todo.length || todo[0].row > row) return;
    flush();
    at = 1;
    while (todo.length && todo[0].row <= row) out.push(todo.shift().raw.trim());
  };
  for (let i = 0; i < rows.length;) {
    const c = rows[i].findIndex(x => x.trim());
    const sql = c < 0 ? null : sqlAt(rows, i, c);
    if (!sql) {
      // Not between the comment rows that lead to a statement.
      if (!(c >= 0 && note(rows[i], c) && rest.length && note(rest.at(-1), c))) place(i);
      // Empty rows are where Excel had a picture or a text box: one is enough.
      if (c >= 0 || rest.length && rest.at(-1).some(x => x.trim())) rest.push(rows[i]);
      i++;
      continue;
    }
    // Comment rows right above belong to the statement.
    const lead = [];
    while (rest.length && note(rest.at(-1), c)) lead.unshift(cellText(rest.pop()[c]));
    flush();
    place(i);
    at = 1;
    const text = squeeze([...lead, sql.text].join("\n"));
    const fence = "`".repeat(Math.max(2, ...(text.match(/`+/g) || []).map(s => s.length)) + 1);
    out.push(fence + "sql\n" + text + "\n" + fence);
    i = sql.end + 1;
  }
  flush();
  place(Infinity);
  return out.join("\n\n") + "\n\n";
}

// Lines that a cut must not fall between: whole statements, and unfinished ones
// up to their last clause, so that no block holds an UPDATE without its WHERE.
const SQL_UNIT = /^\s*(PACKAGE|PROCEDURE|FUNCTION)\s+[\w$#"]/i;
function keepWhole(lines) {
  const rows = lines.map(l => [l]), keep = new Array(lines.length + 1).fill(false); // keep[p]: no cut before line p
  const hold = (from, to) => { for (let p = from + 1; p <= to; p++) keep[p] = true; };
  const last = (from, to, re) => { for (let k = to - 1; k > from; k--) if (re.test(lines[k])) return k; return from; };
  const until = (from, re) => { let k = from + 1; while (k < lines.length && !re.test(lines[k])) k++; return k; };
  for (let i = 0; i < lines.length; i++) {
    if (SQL_UNIT.test(lines[i])) hold(i, last(i, until(i, SQL_UNIT), /^\s*END\b[^;]*;/i));
    if (!SQL_START.test(lines[i])) continue;
    const sql = sqlAt(rows, i, 0);
    if (sql) { hold(i, sql.end); i = sql.end; }
    else if (SQL_PLSQL.test(lines[i])) hold(i, last(i, until(i, /^\s*\/\s*$/), /^\s*END\b[^;]*;/i));
    else hold(i, last(i, until(i, SQL_START), SQL_MORE));
  }
  return keep;
}

// A sheet with one column is one code block. shapes: [{ row, raw }], row is a line in it.
function splitCode(raw, text, shapes) {
  const lines = text.split("\n"), keep = keepWhole(lines), fence = raw.match(/^`+/)[0], out = [];
  const blank = p => !lines[p].trim();
  let from = 0;
  const flush = to => {
    let a = from, b = to;
    while (a < b && blank(a)) a++;
    while (b > a && blank(b - 1)) b--;
    if (b > a) out.push(squeeze(fence + "\n" + lines.slice(a, b).join("\n") + "\n" + fence));
    from = to;
  };
  const ok = p => {
    if (keep[p] || p && !blank(p) && !blank(p - 1)) return false;
    let k = p;
    while (k < lines.length && blank(k)) k++;
    return k === lines.length || k === 0 || !SQL_MORE.test(lines[k]) || SQL_START.test(lines[k]);
  };
  for (const s of [...shapes].sort((a, b) => a.row - b.row)) {
    let p = Math.max(from, s.row);
    while (p < lines.length && !ok(p)) p++;
    flush(Math.min(p, lines.length));
    out.push(s.raw.trim());
  }
  flush(lines.length);
  return out.join("\n\n") + "\n\n";
}

// The importer lists pictures and text boxes below the table or text and writes the
// row or line each one came from. They go back there; without it they stay where they are.
const SHAPE_ROW = /（原在 [A-Z]+\d+，(?:表格第 (\d+) 列|內文第 (\d+) 行)）/;
function splitSql(src) {
  const tokens = marked.lexer(src);
  const head = tokens.findIndex(t => t.type === "heading" && t.text === "文字方塊／圖形");
  const inTable = tokens.some(t => t.type === "table");
  const table = tokens.findIndex((t, i) => inTable ? t.type === "table" : t.type === "code" && i < head);
  const whole = tokens[table]?.raw;
  for (const t of tokens) if (t.type === "code") t.raw = squeeze(t.raw);
  const shapes = [];
  if (table >= 0) for (let i = table + 1; i < tokens.length; i++) {
    const t = tokens[i], m = t.raw.match(SHAPE_ROW);
    if (!m || !m[1] === inTable) continue;
    const box = t.type === "heading" && t.text.startsWith("文字方塊 ");
    if (!box && !(t.type === "paragraph" && /^(?:!?\[圖|\[?附件) \d+（原在 [^\n]*$/.test(t.raw.trim()))) continue;
    let end = i;
    if (box) {
      while (tokens[end + 1]?.type === "space") end++;
      if (tokens[end + 1]?.type !== "code") continue;
      end++;
    }
    const raw = tokens.slice(i, end + 1).map(x => x.raw).join("");
    shapes.push({ row: (m[1] || m[2]) - 1, raw: box ? raw.replace(/^### (文字方塊 \d+)（(原在 [A-Z]+\d+).*/, "**$1**（$2）") : raw });
    for (let k = i; k <= end; k++) tokens[k] = { type: "space", raw: "\n" };
    i = end;
  }
  // The heading above the shapes has nothing below it when all of them moved.
  if (shapes.length && head >= 0 && tokens.slice(head + 1).every(t => t.type === "space" || t.type === "blockquote")) tokens.fill({ type: "space", raw: "\n" }, head);
  return tokens.map((t, i) => t.type === "table" ? splitTable(t.raw, i === table ? shapes : [])
    : i === table && shapes.length ? splitCode(whole, t.text, shapes) : t.raw).join("");
}
