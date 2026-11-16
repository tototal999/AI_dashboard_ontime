// Renders /doc/<session>/<file>.md: md.html loads this, and the Markdown comes from <same path>?raw=1.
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
  const doc = document.getElementById("doc");
  try {
    const res = await fetch(raw, { cache: "no-store" });
    if (!res.ok) throw new Error(res.status);
    doc.innerHTML = marked.parse(await res.text());
  } catch (e) {
    doc.textContent = "讀不到這個檔案（" + e.message + "）";
  }
});
