// redpencil side panel: the comments of the site in the tab (this page first, then the others),
// where they go (project folder, new or existing T3 thread), and what the agent answered.
// Opened by the icon; also works as sidepanel.html?tab=<id>, bound to that tab.
const t = (k, ...s) => chrome.i18n.getMessage(k, s.map(String)) || k;
const $ = id => document.getElementById(id);
const send = msg => chrome.runtime.sendMessage(msg).catch(e => ({ ok: false, error: e.message }));

// Lucide icons (lucide.dev, ISC license)
const ICONS = {
  box: '<path d="M3 7V5a2 2 0 0 1 2-2h2"/><path d="M17 3h2a2 2 0 0 1 2 2v2"/><path d="M21 17v2a2 2 0 0 1-2 2h-2"/><path d="M7 21H5a2 2 0 0 1-2-2v-2"/>',
  send: '<path d="M14.536 21.686a.5.5 0 0 0 .937-.024l6.5-19a.496.496 0 0 0-.635-.635l-19 6.5a.5.5 0 0 0-.024.937l7.93 3.18a2 2 0 0 1 1.112 1.11z"/><path d="m21.854 2.147-10.94 10.939"/>',
  edit: '<path d="M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497z"/><path d="m15 5 4 4"/>',
  delete: '<path d="M10 11v6"/><path d="M14 11v6"/><path d="M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6"/><path d="M3 6h18"/><path d="M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>',
  spin: '<path d="M21 12a9 9 0 1 1-6.219-8.56"/>',
  check: '<path d="M20 6 9 17l-5-5"/>',
  answer: '<path d="M7.9 20A9 9 0 1 0 4 16.1L2 22Z"/>',
  undo: '<path d="M9 14 4 9l5-5"/><path d="M4 9h10.5a5.5 5.5 0 0 1 5.5 5.5a5.5 5.5 0 0 1-5.5 5.5H11"/>',
  eye: '<path d="M2.062 12.348a1 1 0 0 1 0-.696 10.75 10.75 0 0 1 19.876 0 1 1 0 0 1 0 .696 10.75 10.75 0 0 1-19.876 0"/><circle cx="12" cy="12" r="3"/>',
  link: '<path d="M15 3h6v6"/><path d="M10 14 21 3"/><path d="M18 13v6a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V8a2 2 0 0 1 2-2h6"/>',
};
const ic = (n, size = 15) => `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[n]}</svg>`;
const STATUS = { saved: "statusSaved", sent: "statusSent", working: "statusWorking", done: "statusDone", answered: "statusAnswered", undone: "statusUndone" };
const pinIcon = c => c.status === "done" ? ic("check", 11) : c.status === "answered" ? ic("answer", 11) : c.status === "undone" ? ic("undo", 11) : null;

// texts of the page
document.querySelectorAll("*").forEach(el => {
  for (const a of [...el.attributes]) {
    if (a.name === "data-i18n") el.textContent = t(a.value);
    else if (a.name.startsWith("data-i18n-")) el.setAttribute(a.name.slice(10), t(a.value));
  }
});
$("box").innerHTML = ic("box", 16);

const FIXED = new URLSearchParams(location.search).has("tab") ? Number(new URLSearchParams(location.search).get("tab")) : null;
let tabId = FIXED, origin = null, page = null, site = {}, comments = [], links = {};
let host = null, threads = [], suggestions = [], changingFolder = false, editing = null, editText = "", focusId = null, notice = "";
let outdated = new Set(), holding = null;

const byDate = (a, b) => (a.created < b.created ? -1 : a.created > b.created ? 1 : 0);

async function currentTab() {
  if (FIXED != null) return chrome.tabs.get(FIXED).catch(() => null);
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  return tab || null;
}

async function loadData() {
  if (!origin) return;
  const k = "comments:" + origin, all = await chrome.storage.local.get(["sites", k, "links"]);
  site = (all.sites || {})[origin] || {};
  comments = (all[k] || []).slice().sort(byDate);
  links = all.links || {};
}

async function refreshTab() {
  const tab = await currentTab();
  if (tab) tabId = tab.id;
  let u = null;
  try { u = new URL(tab.url); } catch {}
  const was = origin;
  origin = u && /^https?:$/.test(u.protocol) ? u.origin : null;
  page = u ? u.pathname + u.search : null;
  await loadData();
  if (origin !== was) { changingFolder = false; threads = []; suggestions = []; loadProject(); }
  render();
  askOutdated();
}

// the project of the site: its folder, the threads there; the host suggests a folder at first
async function loadProject() {
  if (!origin || !host || !host.ok) return;
  await send({ type: "registry", origin });  // a page of `redpencil open`: its folder and thread
  await loadData();
  if (site.folder) {
    const r = await send({ type: "threads", folder: site.folder });
    threads = r && r.ok ? r.threads || [] : [];
  }
  if (!site.folder || changingFolder) {
    const r = await send({ type: "suggest", origin });
    suggestions = r && r.ok ? r.folders || [] : [];
  }
  render();
}

async function useFolder(folder) {
  $("folder-error").hidden = true;
  const r = await send({ type: "check", folder });
  if (!r || !r.ok) {
    $("folder-error").textContent = (r && r.error) || t("folderBad");
    $("folder-error").hidden = false;
    return;
  }
  changingFolder = false;
  await send({ type: "site", origin, patch: { folder: r.folder, folderName: r.name, target: "new" } });
  await loadData();
  await loadProject();
}

function renderHost() {
  const box = $("host");
  box.hidden = !host || host.state === "connected";
  if (box.hidden) return;
  box.classList.toggle("warn", !host.ok);
  fillHostBox(box, host, t, async () => { host = await send({ type: "host", fresh: true }); render(); loadProject(); });
  if (!host.ok) { const x = document.createElement("p"); x.textContent = t("hostMeanwhile"); box.appendChild(x); }
}

function renderProject() {
  $("project").hidden = !host || !host.ok;
  const set = !!site.folder && !changingFolder;
  $("folder-set").hidden = !set;
  $("folder-form").hidden = set;
  $("folder-name").textContent = site.folderName || "";
  $("folder-path").textContent = site.folder ? "\u200e" + site.folder + "\u200e" : "";  // marks keep the slashes in place (the line is right-to-left to cut the start)
  const sug = $("suggestions");
  sug.textContent = "";
  if (!set) {
    suggestions.filter(f => f !== site.folder).forEach(f => {
      const b = document.createElement("button");
      b.type = "button"; b.className = "suggestion"; b.textContent = f.replace(/^\/(Users|home)\/[^/]+/, "~"); b.title = f;
      b.onclick = () => useFolder(f);
      sug.appendChild(b);
    });
  }
  $("target-field").hidden = !site.folder;
  const sel = $("target"), want = site.target || "new";
  sel.textContent = "";
  const opt = (value, label) => { const o = document.createElement("option"); o.value = value; o.textContent = label; sel.appendChild(o); };
  opt("new", t("newThread"));
  // the thread of the session that opened the page with `redpencil open`
  const own = site.registry && site.registry.folder === site.folder && site.registry.thread;
  if (own) {
    const th = threads.find(x => x.id === own);
    opt(own, th && th.title ? t("thisSessionTitled", th.title) : t("thisSession"));
  }
  threads.filter(th => th.id !== own).forEach(th => opt(th.id, th.title || th.id));
  if (want !== "new" && want !== own && !threads.some(th => th.id === want)) opt(want, want);
  sel.value = want;
}

function where(c) {
  if (c.area) return t("areaLabel", c.area.w, c.area.h);
  return c.element || "";
}

// which comments no longer match the page: the overlay knows, and tells when it changes
async function askOutdated() {
  if (tabId == null) return;
  const r = await chrome.tabs.sendMessage(tabId, { type: "state" }).catch(() => null);
  if (r && Array.isArray(r.outdated)) { outdated = new Set(r.outdated); render(); }
}

// "hold to see original": the overlay shows the screenshot while the control is held
function hold(id, on) {
  if (!on && holding !== id) return;
  holding = on ? id : null;
  chrome.tabs.sendMessage(tabId, { type: "original", id, on }).catch(() => {});
}
const releaseHold = () => { if (holding) hold(holding, false); };
addEventListener("pointerup", releaseHold);
addEventListener("blur", releaseHold);

let toastTimer = 0;
function toast(text) {
  const el = $("toast");
  el.textContent = text; el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, 5000);
}

async function undo(c) {
  notice = "";
  const r = await send({ type: "undo", origin, id: c.id });
  if (!r || !r.ok) notice = t("undoFailed", (r && r.error) || "");
  else if (r.asked) toast(t("undoAsked"));
  render();
}

function card(c, n) {
  const d = document.createElement("article");
  d.className = "card" + (c.id === focusId ? " focus" : "");
  d.dataset.id = c.id; d.dataset.status = c.status;
  const pin = pinIcon(c) || String(n);
  const canSend = c.status === "saved" && host && host.ok;
  d.innerHTML = `<div class="head"><span class="pin">${pin}</span><span class="status">${c.status === "working" ? ic("spin", 11) : ""}<span></span></span><span class="where"></span><div class="acts">${canSend ? `<button type="button" class="send" title="${t("send")}" aria-label="${t("send")}">${ic("send")}</button>` : ""}<button type="button" class="edit" title="${t("edit")}" aria-label="${t("edit")}">${ic("edit")}</button><button type="button" class="delete" title="${t("delete")}" aria-label="${t("delete")}">${ic("delete")}</button></div></div>`;
  d.querySelector(".status span").textContent = t(STATUS[c.status] || "statusSaved");
  d.querySelector(".where").textContent = where(c);
  d.querySelector(".where").title = c.selector || "";
  if (outdated.has(c.id) && c.status !== "undone") {
    const o = document.createElement("span");
    o.className = "outdated"; o.textContent = t("outdated"); o.title = t("outdatedHint");
    d.querySelector(".where").before(o);
    d.dataset.outdated = "true";
  }
  const add = (tag, cls, text) => { const x = document.createElement(tag); x.className = cls; x.textContent = text; d.appendChild(x); return x; };
  if (c.quote) add("blockquote", "quote", c.quote);
  if (editing === c.id) {
    const ta = document.createElement("textarea");
    ta.value = editText;  // kept across renders while the list changes
    d.appendChild(ta);
    ta.addEventListener("input", () => { editText = ta.value; });
    ta.addEventListener("keydown", async e => {
      if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
        e.preventDefault();
        const text = ta.value.trim();
        editing = null;
        if (text && text !== c.text) await send({ type: "update", origin, id: c.id, text });
        render();
      } else if (e.key === "Escape") { editing = null; render(); }
    });
    setTimeout(() => { ta.focus(); ta.setSelectionRange(ta.value.length, ta.value.length); });
  } else if (c.reply) {
    add("p", "asked", t("youAsked", c.text));
    add("p", "reply", c.reply);
  } else add("p", "text", c.text);
  if (c.shot && c.shot.startsWith("data:image/")) { const im = add("img", "shot", ""); im.src = c.shot; im.alt = ""; }
  const canHold = c.shot && (c.status === "done" || c.status === "answered");
  const canUndo = c.status === "done" && c.folder && host && host.ok;
  if (canHold || canUndo) {
    const row = add("div", "change", "");
    if (canHold) {
      const b = document.createElement("button");
      b.type = "button"; b.className = "hold";
      b.innerHTML = `${ic("eye", 13)}<span></span>`;
      b.querySelector("span").textContent = t("holdOriginal");
      b.addEventListener("pointerdown", e => { e.preventDefault(); hold(c.id, true); });
      ["pointerup", "pointerleave", "pointercancel"].forEach(ev => b.addEventListener(ev, () => hold(c.id, false)));
      b.addEventListener("keydown", e => {
        if (e.key !== " " && e.key !== "Enter") return;
        e.preventDefault();
        if (!e.repeat) hold(c.id, true);
      });
      b.addEventListener("keyup", e => { if (e.key === " " || e.key === "Enter") { e.preventDefault(); hold(c.id, false); } });
      row.appendChild(b);
    }
    if (canUndo) {
      const b = document.createElement("button");
      b.type = "button"; b.className = "undo";
      b.innerHTML = `${ic("undo", 13)}<span></span>`;
      b.querySelector("span").textContent = t("undo");
      row.appendChild(b);
    }
  }
  if (c.thread && links[c.thread]) {
    const a = add("a", "thread", "");
    a.href = links[c.thread]; a.target = "_blank"; a.rel = "noreferrer";
    a.innerHTML = `${ic("link", 12)}<span></span>`;
    a.querySelector("span").textContent = t("openThread");
  }
  d.onclick = async e => {
    const b = e.target.closest("button");
    if (b && b.classList.contains("send")) return sendIds([c.id]);
    if (b && b.classList.contains("edit")) { editing = c.id; editText = c.text; return render(); }
    if (b && b.classList.contains("delete")) return send({ type: "delete", origin, id: c.id });
    if (b && b.classList.contains("undo")) { b.disabled = true; return undo(c); }
    if (b && b.classList.contains("hold")) return;
    if (e.target.closest("a, textarea")) return;
    focusId = c.id;
    [...document.querySelectorAll(".card.focus")].forEach(x => x.classList.remove("focus"));
    d.classList.add("focus");
    chrome.tabs.sendMessage(tabId, { type: "show", id: c.id }).catch(() => {});
  };
  return d;
}

function render() {
  $("none").hidden = !!origin;
  const on = !!origin && !!site.on;
  $("off").hidden = !origin || on;
  $("main").hidden = !on;
  $("foot").hidden = !on;
  $("box").hidden = !on;
  $("site-name").textContent = origin ? new URL(origin).host : "redpencil";
  $("page-name").textContent = origin ? page : "";
  if (!on) return;
  renderHost();
  renderProject();

  const mine = comments.filter(c => c.page === page);
  const cards = $("cards");
  cards.textContent = "";
  mine.forEach((c, i) => cards.appendChild(card(c, i + 1)));
  $("count").textContent = mine.length ? String(mine.length) : "";
  $("empty").hidden = mine.length > 0;
  if (notice) {
    const n = document.createElement("p");
    n.className = "error"; n.textContent = notice;
    cards.prepend(n);
  }

  const others = new Map();
  comments.filter(c => c.page !== page).forEach(c => others.set(c.page, [...(others.get(c.page) || []), c]));
  $("others").hidden = !others.size;
  const ol = $("other-list");
  ol.textContent = "";
  for (const [p, list] of others) {
    const g = document.createElement("div");
    g.className = "other";
    g.innerHTML = '<div class="page"></div>';
    g.querySelector(".page").textContent = p;
    list.forEach((c, i) => {
      const a = document.createElement("a");
      a.href = origin + p; a.dataset.status = c.status;
      a.innerHTML = `<span class="pin">${pinIcon(c) || i + 1}</span><span></span>`;
      a.lastChild.textContent = c.text;
      a.onclick = e => { e.preventDefault(); focusId = c.id; chrome.tabs.update(tabId, { url: origin + p }); };
      g.appendChild(a);
    });
    ol.appendChild(g);
  }

  const saved = comments.filter(c => c.status === "saved");
  const sa = $("send-all");
  sa.hidden = !saved.length || !host || !host.ok;
  sa.textContent = t("sendAll", saved.length);
  $("reload").checked = site.reload !== false;
}

async function sendIds(ids) {
  notice = "";
  const r = await send({ type: "send", origin, ids });
  if (!r || !r.ok) {
    notice = t("notSent", (r && r.error) || "");
    if (r && r.need === "folder") { changingFolder = true; loadProject(); setTimeout(() => $("folder").focus()); }
  }
  render();
}

function markdown() {
  const out = [`# redpencil comments on ${origin}`, ""];
  const pages = [...new Set(comments.map(c => c.page))];
  for (const p of pages) {
    out.push(`## ${origin}${p}`, "");
    comments.filter(c => c.page === p).forEach((c, i) => {
      out.push(`${i + 1}. ${c.text.replace(/\n/g, "\n   ")}`);
      if (c.quote) out.push(`   - Quote: "${c.quote}"`);
      if (c.element) out.push(`   - Element: ${c.element}`);
      if (c.selector) out.push(`   - Selector: \`${c.selector}\``);
      if (c.area) out.push(`   - Area: ${c.area.w}×${c.area.h} px at ${c.area.x}, ${c.area.y} (page)`);
      out.push(`   - Viewport: ${c.viewport.w}×${c.viewport.h}`, `   - Status: ${c.status}`);
      if (c.reply) out.push(`   - Reply: ${c.reply.replace(/\n/g, " ")}`);
    });
    out.push("");
  }
  return out.join("\n");
}

$("copy-md").onclick = async () => {
  await navigator.clipboard.writeText(markdown());
  $("copy-md").textContent = t("copied");
  setTimeout(() => { $("copy-md").textContent = t("copyMd"); }, 1500);
};
$("send-all").onclick = () => sendIds(comments.filter(c => c.status === "saved").map(c => c.id));
$("box").onclick = () => chrome.tabs.sendMessage(tabId, { type: "box" }).catch(() => {});
$("reload").onchange = e => send({ type: "site", origin, patch: { reload: e.target.checked } });
$("target").onchange = e => send({ type: "site", origin, patch: { target: e.target.value } });
$("folder-form").onsubmit = e => { e.preventDefault(); const f = $("folder").value.trim(); if (f) useFolder(f); };
$("folder-change").onclick = () => { changingFolder = true; $("folder").value = site.folder || ""; render(); loadProject(); };
$("site-off").onclick = () => send({ type: "disable", origin });
$("site-on").onclick = () => send({ type: "enable", origin, tabId });
$("copy-diag").onclick = async () => {
  const r = await send({ type: "diagnostics" });
  await navigator.clipboard.writeText(r.text);
  $("copy-diag").textContent = t("copied");
  setTimeout(() => { $("copy-diag").textContent = t("copyDiag"); }, 1500);
};

chrome.storage.onChanged.addListener(async (ch, area) => {
  if (area !== "local" || !origin || !(ch.sites || ch.links || ch["comments:" + origin])) return;
  const folder = site.folder;
  await loadData();
  if (site.folder !== folder && site.folder) { changingFolder = false; return loadProject(); }  // set by the registry
  render();
});
chrome.tabs.onUpdated.addListener((id, info) => { if (id === tabId && (info.url || info.status === "complete")) refreshTab(); });
chrome.tabs.onActivated.addListener(() => { if (FIXED == null) refreshTab(); });
chrome.runtime.onMessage.addListener((msg, sender) => {
  if (!msg || !sender.tab || sender.tab.id !== tabId) return;
  if (msg.type === "outdated") { outdated = new Set(msg.ids || []); return render(); }
  if (msg.type !== "focus") return;
  focusId = msg.id;
  render();
  const el = document.querySelector(`.card[data-id="${CSS.escape(msg.id)}"]`);
  if (el) el.scrollIntoView({ behavior: "smooth", block: "nearest" });
});

(async () => {
  await refreshTab();
  host = await send({ type: "host" });
  render();
  loadProject();
})();
