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
    doc.innerHTML = marked.parse(src);
    addCopyButtons(doc, src);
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
function addCopyButtons(doc, src) {
  const tokens = marked.lexer(src);
  const sections = [];
  tokens.forEach((t, i) => {
    if (t.type !== "heading") return;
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
