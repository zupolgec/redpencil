// redpencil overlay, on the pages of the sites the user turned on. Everything it shows lives in a
// closed shadow root on a fixed, click-through layer: no style of the site gets in or out and the
// page keeps its layout. Select text and press Comment, right-click anything (Alt+right-click for
// the browser's menu), or drag a box; numbered pins mark the comments with their status.
(() => {
  // in a frame only as the page of the phone view (phone.html of this extension, around it)
  const PHONE = window !== top;
  if (PHONE && !(window.parent === top && location.ancestorOrigins.length === 1
    && location.ancestorOrigins[0] === chrome.runtime.getURL("").replace(/\/$/, ""))) return;
  if (window.__redpencil) return;  // this script's own world: once per page
  window.__redpencil = true;

  const t = (k, ...s) => chrome.i18n.getMessage(k, s.map(String)) || k;
  const ORIGIN = location.origin, KEY = "comments:" + ORIGIN;
  const MAC = /Mac|iPhone|iPad/.test(navigator.platform);
  const pageOf = () => location.pathname + location.search;
  let here = pageOf(), items = [], dead = false;

  // Lucide icons (lucide.dev, ISC license)
  const ICONS = {
    comment: '<path d="M22 17a2 2 0 0 1-2 2H6.828a2 2 0 0 0-1.414.586l-2.202 2.202A.71.71 0 0 1 2 21.286V5a2 2 0 0 1 2-2h16a2 2 0 0 1 2 2z"/>',
    check: '<path d="M20 6 9 17l-5-5"/>',
    spin: '<path d="M21 12a9 9 0 1 1-6.219-8.56"/>',
    answer: '<path d="M7.9 20A9 9 0 1 0 4 16.1L2 22Z"/>',
    x: '<path d="M18 6 6 18"/><path d="m6 6 12 12"/>',
    upload: '<path d="M12 13v8"/><path d="M4 14.899A7 7 0 1 1 15.71 8h1.79a4.5 4.5 0 0 1 2.5 8.242"/><path d="m8 17 4-4 4 4"/>',
    send: '<path d="M14.536 21.686a.5.5 0 0 0 .937-.024l6.5-19a.496.496 0 0 0-.635-.635l-19 6.5a.5.5 0 0 0-.024.937l7.93 3.18a2 2 0 0 1 1.112 1.11z"/><path d="m21.854 2.147-10.94 10.939"/>',
  };
  const ic = (n, size = 14) => `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${ICONS[n]}</svg>`;

  const CSS_TEXT = `
  :host{all:initial}
  *{box-sizing:border-box}
  .layer{--accent:#d93025;--accent-soft:#fdecea;--done:#1e8e3e;--pending:#b25e00;--on-pending:#fff;--answer:#6d4fc2;--bg:#fff;--fg:#1f1f1f;--muted:#6b6b6b;--line:#e6e4e0;--field:#faf9f7;--shadow:0 10px 30px rgba(20,16,12,.16),0 1px 3px rgba(20,16,12,.12);
    position:fixed;inset:0;pointer-events:none;font:13px/1.45 ui-sans-serif,system-ui,-apple-system,"Segoe UI",sans-serif;color:var(--fg);-webkit-font-smoothing:antialiased}
  @media (prefers-color-scheme:dark){.layer{--accent:#f2665a;--accent-soft:#3a201d;--done:#4cc27a;--pending:#e8a23d;--on-pending:#1b1a19;--answer:#a08ce8;--bg:#232220;--fg:#ecebe8;--muted:#a3a19c;--line:#3a3835;--field:#1b1a19;--shadow:0 12px 34px rgba(0,0,0,.5),0 1px 3px rgba(0,0,0,.4)}}
  button{font:inherit;color:inherit;cursor:pointer}
  .pin{pointer-events:auto;position:absolute;display:grid;place-items:center;min-width:22px;height:22px;padding:0 6px;border-radius:11px 11px 11px 3px;border:1.5px solid var(--accent);background:var(--bg);color:var(--accent);font:700 11px/1 ui-sans-serif,system-ui,sans-serif;box-shadow:0 2px 6px rgba(0,0,0,.18);transform:translate(-2px,-100%);transition:transform .12s}
  .pin:hover{transform:translate(-2px,-100%) scale(1.08)}
  .pin[data-status=sent],.pin[data-status=working]{background:var(--accent);color:#fff}
  .pin[data-status=working] svg{animation:spin .8s linear infinite}
  .pin[data-status=done]{background:var(--done);border-color:var(--done);color:#fff}
  .pin[data-status=answered]{background:var(--answer);border-color:var(--answer);color:#fff}
  .pin[data-live=false]{background:var(--pending);border-color:var(--pending);color:var(--on-pending)}
  .pin svg{display:block}
  .pin[data-outdated=true]{border-style:dashed;opacity:.7}
  .original{position:absolute;border-radius:6px;overflow:hidden;background:var(--bg);box-shadow:0 0 0 2px var(--fg),var(--shadow)}
  .original img{display:block;width:100%;height:100%;object-fit:contain}
  .original .label{position:absolute;top:6px;left:6px;padding:2px 8px;border-radius:999px;background:var(--fg);color:var(--bg);font-size:11px;font-weight:600;opacity:.85}
  @keyframes spin{to{transform:rotate(360deg)}}
  .area{position:absolute;border:1.5px dashed var(--accent);background:color-mix(in srgb,var(--accent) 7%,transparent);border-radius:4px}
  .area[data-status=done]{border-color:var(--done);background:none}
  .area[data-live=false]{border-color:var(--pending)}
  .mark{position:absolute;border:2px solid var(--accent);border-radius:5px;box-shadow:0 0 0 4px color-mix(in srgb,var(--accent) 18%,transparent);transition:opacity .4s}
  #comment-btn{pointer-events:auto;position:absolute;display:none;align-items:center;gap:6px;padding:6px 11px 6px 9px;border:0;border-radius:8px;background:var(--fg);color:var(--bg);font-weight:600;box-shadow:var(--shadow)}
  #comment-btn.on{display:inline-flex}
  .draw{pointer-events:auto;position:absolute;inset:0;cursor:crosshair;background:rgba(0,0,0,.04)}
  .draw .rect{position:absolute;border:1.5px dashed var(--accent);background:color-mix(in srgb,var(--accent) 10%,transparent);border-radius:4px}
  .draw .tip,.toast{position:absolute;left:50%;transform:translateX(-50%);padding:8px 14px;border-radius:999px;background:var(--fg);color:var(--bg);box-shadow:var(--shadow);white-space:nowrap;font-weight:500}
  .draw .tip{top:16px}
  .toast{bottom:24px;pointer-events:auto;max-width:calc(100% - 32px);white-space:normal;text-align:center;border-radius:12px}
  .toast.err{background:var(--accent);color:#fff}
  .dialog{pointer-events:auto;position:absolute;width:372px;max-width:calc(100vw - 24px);padding:12px;border-radius:12px;background:var(--bg);border:1px solid var(--line);box-shadow:var(--shadow);display:grid;gap:10px}
  .dialog .ctx{display:flex;align-items:start;gap:8px;padding-right:24px;color:var(--muted);font-size:12px;min-width:0}
  .dialog blockquote{margin:0;padding:2px 0 2px 9px;border-left:2px solid var(--accent);color:var(--fg);max-height:4.4em;overflow:hidden;overflow-wrap:anywhere}
  .dialog .el{font:12px/1.4 ui-monospace,SFMono-Regular,Menlo,monospace;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
  .dialog img.shot{display:block;max-width:100%;max-height:110px;border-radius:6px;border:1px solid var(--line);justify-self:start}
  .dialog textarea{font:inherit;font-size:14px;color:var(--fg);background:var(--field);border:1px solid var(--line);border-radius:8px;padding:9px 10px;min-height:76px;max-height:40vh;resize:vertical;outline:none;width:100%}
  .dialog textarea:focus{border-color:var(--accent);box-shadow:0 0 0 3px color-mix(in srgb,var(--accent) 18%,transparent)}
  .dialog .row{display:flex;align-items:center;gap:6px}
  .dialog .hint{flex:1;color:var(--muted);font-size:11px;min-width:0}
  .dialog .row button{border:1px solid var(--line);background:var(--bg);border-radius:8px;padding:6px 11px;font-weight:600;white-space:nowrap}
  .dialog .row button:hover{background:var(--field)}
  .dialog .row button.send{background:var(--accent);border-color:var(--accent);color:#fff;display:inline-flex;align-items:center;gap:6px}
  .dialog .row button.send:hover{filter:brightness(1.05)}
  .dialog .x{position:absolute;top:8px;right:8px;border:0;background:none;color:var(--muted);padding:4px;border-radius:6px;display:grid}
  .dialog .x:hover{background:var(--field);color:var(--fg)}
  .dialog .err{margin:0;color:var(--accent);font-size:12px}`;

  // ---- the layer: fixed, click-through, in a closed shadow root
  const hostEl = document.createElement("redpencil-overlay");
  const hostStyle = "all:initial;position:fixed;inset:0;z-index:2147483647;pointer-events:none;display:block;contain:strict";
  hostEl.style.cssText = hostStyle.split(";").map(d => d && d + "!important").join(";");
  const root = hostEl.attachShadow({ mode: "closed" });
  root.innerHTML = `<style>${CSS_TEXT}</style><div class="layer"><div class="marks"></div><div class="pins"></div><button id="comment-btn" type="button">${ic("comment")}<span>${t("comment")}</span></button></div>`;
  const layer = root.querySelector(".layer"), pinsEl = root.querySelector(".pins"), marksEl = root.querySelector(".marks");
  const selBtn = root.getElementById("comment-btn");
  document.documentElement.appendChild(hostEl);
  const ours = e => e.composedPath().includes(hostEl);
  const setVisible = on => hostEl.style.setProperty("visibility", on ? "visible" : "hidden", "important");

  // the quoted text gets highlighted: a rule for the whole document, as an adopted sheet (no element added)
  let sheet = null;
  try {
    sheet = new CSSStyleSheet();
    sheet.replaceSync("::highlight(redpencil){background-color:rgba(217,48,37,.2)}");
    document.adoptedStyleSheets = [...document.adoptedStyleSheets, sheet];
  } catch {}
  const setHighlights = ranges => { try { if (ranges.length) CSS.highlights.set("redpencil", new Highlight(...ranges)); else CSS.highlights.delete("redpencil"); } catch {} };

  // ---- describing a spot
  const path = el => {
    const parts = [];
    while (el && el.nodeType === 1 && el !== document.body && el !== document.documentElement) {
      if (el.id) { parts.unshift("#" + CSS.escape(el.id)); break; }
      const tag = el.tagName.toLowerCase(), i = [...el.parentNode.children].filter(c => c.tagName === el.tagName).indexOf(el) + 1;
      parts.unshift(`${tag}:nth-of-type(${i})`);
      el = el.parentElement;
    }
    return parts.join(" > ") || "body";
  };
  const describe = el => {
    const s = (el.getAttribute("alt") || el.getAttribute("aria-label") || el.textContent || "").replace(/\s+/g, " ").trim();
    const tag = el.tagName.toLowerCase();
    return s ? `${tag} "${s.slice(0, 80)}${s.length > 80 ? "…" : ""}"` : tag;
  };
  const find = c => { try { return c.selector ? document.querySelector(c.selector) : null; } catch { return null; } };
  const norm = s => s.replace(/\s+/g, " ").trim();

  // the quoted text inside an element, as a Range (whitespace normalized), without touching the DOM
  const rangeOf = (el, quote) => {
    if (!el || !quote) return null;
    const map = [], tw = document.createTreeWalker(el, NodeFilter.SHOW_TEXT);
    let text = "", n;
    while ((n = tw.nextNode())) {
      for (let i = 0; i < n.data.length; i++) {
        const ch = /\s/.test(n.data[i]) ? " " : n.data[i];
        if (ch === " " && text.endsWith(" ")) continue;
        text += ch; map.push([n, i]);
      }
    }
    const at = text.indexOf(quote);
    if (at < 0) return null;
    const a = map[at], b = map[at + quote.length - 1], r = document.createRange();
    r.setStart(a[0], a[1]); r.setEnd(b[0], b[1] + 1);
    return r;
  };

  // a box keeps to the element it was drawn over, so it follows the content when the layout moves
  // (a wider window, the side panel, the phone view): the element under the box that fits it best
  // (intersection over union), from the one under its centre up to the body. Its offset and size are
  // fractions of that element's box: a box around a column that gets narrower gets narrower with it
  const anchorOf = b => {
    const top = document.elementsFromPoint(b.left + b.width / 2, b.top + b.height / 2).find(n => n !== hostEl && !hostEl.contains(n));
    let best = null, score = 0;
    for (let el = top; el && el !== document.body && el !== document.documentElement; el = el.parentElement) {
      const r = el.getBoundingClientRect();
      const iw = Math.min(r.right, b.right) - Math.max(r.left, b.left), ih = Math.min(r.bottom, b.bottom) - Math.max(r.top, b.top);
      if (iw <= 0 || ih <= 0) continue;
      const i = iw * ih, s = i / (r.width * r.height + b.width * b.height - i);
      if (s > score) { score = s; best = [el, r]; }
    }
    if (!best) return null;
    const [el, r] = best, f = n => Math.round(n * 10000) / 10000;
    return { selector: path(el), x: f((b.left - r.left) / r.width), y: f((b.top - r.top) / r.height), w: f(b.width / r.width), h: f(b.height / r.height) };
  };
  // where a box is now (viewport px): from its anchor, or where it was drawn when the anchor is gone
  const areaRect = c => {
    const a = c.anchor, el = a && find(a);
    const r = el && el.getBoundingClientRect();
    if (r && r.width && r.height) return new DOMRect(r.left + a.x * r.width, r.top + a.y * r.height, a.w * r.width, a.h * r.height);
    return new DOMRect(c.area.x - scrollX, c.area.y - scrollY, c.area.w, c.area.h);
  };
  const scrollToArea = (c, behavior) => scrollTo({ top: areaRect(c).top + scrollY - innerHeight / 3, behavior });

  // where a comment is on screen (viewport px), or null
  const rectOf = c => {
    if (c.area) return areaRect(c);
    const el = find(c);
    if (!el) return null;
    const r = rangeOf(el, c.quote);
    const b = (r || el).getBoundingClientRect();
    return b.width || b.height ? b : null;
  };
  // where a pin goes: the end of the quote, or where the text ends when the quote is gone, or the end
  // of the first line for a whole element
  // (not the corner of a box that may be as wide as the page)
  const pinRectOf = c => {
    const b = rectOf(c), el = !c.area && find(c);
    if (!b || !el || (c.quote && rangeOf(el, c.quote))) return b;
    const r = document.createRange();
    r.selectNodeContents(el);
    const rs = [...r.getClientRects()].filter(x => x.width || x.height);
    if (!el.textContent.trim() || !rs.length) return b;
    // a lost quote: where the text ends; a whole element: the end of its first line
    return c.quote ? rs[rs.length - 1] : rs[0];
  };

  // ---- pins and highlights
  const PIN_ICON = { working: "spin", done: "check", answered: "answer" };
  const CHANGED = ["done", "answered"];  // there is an "original" to look back at
  // done in the code of a site served from elsewhere: on the site after a deploy (with a preview of it)
  const waiting = c => c.status === "done" && c.live === false;
  let dlgTarget = null;  // the spot of the open dialog, outlined while writing
  // outdated: the quoted text or the element is no longer on the page (the comment stays)
  const isOutdated = c => {
    if (c.area || c.status === "undone") return false;
    const el = find(c);
    if (c.selector && !el) return true;
    return !!(el && c.quote && !rangeOf(el, c.quote));
  };
  let outdated = [], told = null;
  const tellOutdated = () => {
    const k = outdated.join();
    if (k === told) return;
    told = k;
    chrome.runtime.sendMessage({ type: "outdated", ids: outdated }).catch(() => {});
  };
  // the long press going on: its release
  let pressing = null;
  const letGo = () => { const r = pressing; pressing = null; if (r) r(); };
  const place = () => {
    if (dead) return;
    pinsEl.textContent = ""; marksEl.textContent = "";
    const ranges = [];
    outdated = items.filter(isOutdated).map(c => c.id);
    tellOutdated();
    items.forEach((c, i) => {
      if (c.status === "undone") return;  // put away, like a resolved comment
      if (c.quote && !c.area) { const r = rangeOf(find(c), c.quote); if (r) ranges.push(r); }
      const b = pinRectOf(c);
      if (!b || b.bottom < -40 || b.top > innerHeight + 40) return;
      if (c.area) {
        const a = document.createElement("div");
        a.className = "area"; a.dataset.status = c.status;
        if (waiting(c)) a.dataset.live = "false";
        Object.assign(a.style, { left: b.left + "px", top: b.top + "px", width: b.width + "px", height: b.height + "px" });
        marksEl.appendChild(a);
      }
      const p = document.createElement("button");
      p.type = "button"; p.className = "pin"; p.dataset.id = c.id; p.dataset.status = c.status;
      p.title = c.text; p.setAttribute("aria-label", `${i + 1}. ${c.text}`);
      if (waiting(c)) { p.dataset.live = "false"; p.title = t("statusToPublish") + " · " + c.text; }
      const icon = waiting(c) ? "upload" : PIN_ICON[c.status];
      p.innerHTML = icon ? ic(icon, 12) : String(i + 1);
      p.style.left = Math.min(Math.max(b.right - 4, 4), innerWidth - 30) + "px";
      p.style.top = Math.max(b.top, 24) + "px";
      if (outdated.includes(c.id)) { p.dataset.outdated = "true"; p.title = t("outdated") + " · " + c.text; }
      // a long press shows the original (or the preview of a change not on the site yet), a click opens
      // the comment in the panel. The pin may be redrawn while held (the page moved): letting go anywhere
      // ends the press (letGo, on the window)
      let timer = 0, held = false;
      const release = () => { clearTimeout(timer); if (pressing === release) pressing = null; if (held) original(c.id, false); };
      const kind = waiting(c) && c.preview ? "preview" : c.shot && CHANGED.includes(c.status) ? "original" : null;
      if (kind) {
        p.onpointerdown = () => {
          letGo();
          held = false; pressing = release;
          timer = setTimeout(() => { held = true; original(c.id, true, kind); }, 350);
        };
        p.onpointerup = p.onpointerleave = p.onpointercancel = release;
      }
      p.onclick = () => {
        if (held) { held = false; return; }
        chrome.runtime.sendMessage({ type: "focus", id: c.id }).catch(() => {});
      };
      pinsEl.appendChild(p);
    });
    setHighlights(ranges);
    if (dlgTarget) {
      const b = dlgTarget();
      if (b) {
        const m = document.createElement("div");
        m.className = "mark";
        Object.assign(m.style, { left: b.left - 4 + "px", top: b.top - 4 + "px", width: b.width + 8 + "px", height: b.height + 8 + "px" });
        marksEl.appendChild(m);
      }
    }
    placeSelBtn();
  };
  let raf = 0;
  const placeSoon = () => { if (!raf) raf = requestAnimationFrame(() => { raf = 0; place(); }); };

  const load = async () => {
    const all = (await chrome.storage.local.get(KEY))[KEY] || [];
    items = all.filter(c => c.page === here).sort((a, b) => a.created < b.created ? -1 : 1);
    place();
  };
  const onStorage = (ch, area) => { if (area === "local" && ch[KEY] && !dead) load(); };
  chrome.storage.onChanged.addListener(onStorage);

  // ---- toasts
  const toast = (text, err = false) => {
    root.querySelectorAll(".toast").forEach(n => n.remove());
    const d = document.createElement("div");
    d.className = "toast" + (err ? " err" : ""); d.textContent = text; d.setAttribute("role", "status");
    layer.appendChild(d);
    setTimeout(() => d.remove(), err ? 6000 : 2200);
  };

  // ---- screenshots of the spot, without our layer and highlights in them
  const frames = () => new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)));
  const shoot = async b => {
    const m = 16, x = Math.max(0, b.left - m), y = Math.max(0, b.top - m);
    const w = Math.min(innerWidth, b.right + m) - x, h = Math.min(innerHeight, b.bottom + m) - y;
    if (w < 8 || h < 8) return null;
    setVisible(false); setHighlights([]);
    await frames();
    let url = null;
    try { url = await chrome.runtime.sendMessage({ type: "shot", rect: { x, y, w, h }, vw: innerWidth }); } catch {}
    setVisible(true); place();
    return url;
  };

  // ---- the dialog
  // the draft being written is kept by the service worker for this tab and page, out of reach of
  // the page's own scripts (they could read it, or plant one the user would then send)
  const draft = d => chrome.runtime.sendMessage({ type: "draft", page: here, draft: d }).catch(() => {});
  let dlg = null, reloadAfter = false;
  // the service worker reloads the tab past the cache; in the phone view's frame, the frame reloads
  const freshReload = () => chrome.runtime.sendMessage({ type: "reload" })
    .then(r => { if (!r || !r.ok) location.reload(); }, () => location.reload());
  const newId = () => { const a = crypto.getRandomValues(new Uint8Array(8)); return [...a].map(n => "abcdefghijklmnopqrstuvwxyz0123456789"[n % 36]).join(""); };
  const closeDialog = () => {
    if (!dlg) return;
    dlg.remove(); dlg = null; dlgTarget = null;
    draft(null);
    place();
    if (reloadAfter) freshReload();
  };
  // spot: {el, quote, area, anchor}; text: a draft to restore. One dialog at a time: while one is
  // being opened (the screenshot), another right click does nothing
  let opening = false;
  const ask = async (spot, text = "") => {
    if (opening || dead) return;
    closeDialog();
    const el = spot.el || document.body;
    dlgTarget = () => spot.area ? rectOf({ area: spot.area, anchor: spot.anchor }) : (spot.quote && rangeOf(el, spot.quote) || el).getBoundingClientRect();
    const b0 = dlgTarget();
    opening = true;
    let shot = null;
    try { shot = text ? null : await shoot(b0); } finally { opening = false; }
    if (dead) return;
    const d = document.createElement("div");
    d.className = "dialog"; d.setAttribute("role", "dialog");
    const hint = MAC ? t("hintKeysMac") : t("hintKeys");
    d.innerHTML = `<div class="ctx"></div><textarea rows="3"></textarea><div class="row"><span class="hint"></span><button type="button" class="save">${t("save")}</button><button type="button" class="send">${ic("send", 13)}<span>${t("saveSend")}</span></button></div><button type="button" class="x" aria-label="${t("close")}" title="${t("close")}">${ic("x", 14)}</button>`;
    const ctx = d.querySelector(".ctx");
    if (spot.quote) { const q = document.createElement("blockquote"); q.textContent = spot.quote; ctx.appendChild(q); }
    else if (spot.area) ctx.textContent = t("areaLabel", spot.area.w, spot.area.h);
    else { const s = document.createElement("span"); s.className = "el"; s.textContent = describe(el); ctx.appendChild(s); }
    if (shot) { const im = document.createElement("img"); im.className = "shot"; im.alt = ""; im.src = shot; ctx.after(im); }
    d.querySelector(".hint").textContent = hint;
    const ta = d.querySelector("textarea");
    ta.placeholder = t("placeholder"); ta.value = text;
    layer.appendChild(d);
    dlg = d;
    // next to the spot: below it if there is room, otherwise above, otherwise in the middle
    const pos = () => {
      const b = dlgTarget(), r = d.getBoundingClientRect();
      let top = b.bottom + 10;
      if (top + r.height > innerHeight - 12) top = b.top - r.height - 10;
      if (top < 12) top = Math.max(12, (innerHeight - r.height) / 2);
      d.style.top = top + "px";
      d.style.left = Math.max(12, Math.min(b.left, innerWidth - r.width - 12)) + "px";
    };
    pos();
    place();
    // what is being written survives a reload or a crash of the page
    const keep = () => draft({ page: here, selector: path(el), quote: spot.quote || null, area: spot.area || null, anchor: spot.anchor || null, text: ta.value });
    keep();
    ta.addEventListener("input", keep);
    const submit = async send => {
      const text = ta.value.trim();
      if (!text) return ta.focus();
      const comment = { id: newId(), origin: ORIGIN, page: here, title: document.title, quote: spot.quote || null,
        element: el === document.body ? null : describe(el), selector: el === document.body ? null : path(el), area: spot.area || null,
        viewport: { w: innerWidth, h: innerHeight }, text, created: new Date().toISOString().replace(/\.\d+Z$/, "Z"),
        status: "saved", reply: null, thread: null, shot, ...(spot.anchor ? { anchor: spot.anchor } : {}), ...(PHONE ? { view: "phone" } : {}) };
      let r = null;
      try { r = await chrome.runtime.sendMessage({ type: "save", comment }); } catch {}
      if (!r || !r.ok) {  // stays open: nothing gets lost
        let err = d.querySelector(".err");
        if (!err) { err = document.createElement("p"); err.className = "err"; ta.after(err); }
        err.textContent = t("saveFailed");
        return;
      }
      closeDialog();
      if (!send) return toast(t("toastSaved"));
      const s = await chrome.runtime.sendMessage({ type: "send", ids: [comment.id] }).catch(e => ({ ok: false, error: e.message }));
      if (s && s.ok) toast(t("toastSent")); else toast(t("toastNotSent", (s && s.error) || ""), true);
    };
    // Enter saves, Cmd/Ctrl+Enter saves and sends, Shift+Enter adds a line, Esc closes
    ta.addEventListener("keydown", e => {
      e.stopPropagation();
      if (e.key === "Enter" && !e.shiftKey && !e.isComposing) { e.preventDefault(); submit(e.metaKey || e.ctrlKey); }
      else if (e.key === "Escape") { e.preventDefault(); closeDialog(); }
    });
    ["keyup", "keypress", "input"].forEach(type => d.addEventListener(type, e => e.stopPropagation()));
    d.querySelector(".save").onclick = () => submit(false);
    d.querySelector(".send").onclick = () => submit(true);
    d.querySelector(".x").onclick = closeDialog;
    ta.focus();
    ta.setSelectionRange(ta.value.length, ta.value.length);
  };

  // ---- text selection: a Comment button below it
  let selSpot = null;
  const currentSelection = () => {
    const sel = getSelection();
    const q = sel && sel.rangeCount && !sel.isCollapsed ? norm(sel.toString()) : "";
    if (!q) return null;
    const range = sel.getRangeAt(0), node = range.commonAncestorContainer;
    const el = node.nodeType === 1 ? node : node.parentElement;
    if (!el || el === hostEl || hostEl.contains(el)) return null;
    return { el, quote: q, range };
  };
  const placeSelBtn = () => {
    if (!selSpot || dlg) { selBtn.classList.remove("on"); return; }
    const b = selSpot.range.getBoundingClientRect();
    if (!b.width && !b.height) { selBtn.classList.remove("on"); return; }
    selBtn.classList.add("on");
    selBtn.style.top = Math.min(b.bottom + 8, innerHeight - 40) + "px";
    selBtn.style.left = Math.max(8, Math.min(b.left, innerWidth - selBtn.offsetWidth - 8)) + "px";
  };
  let selTimer = 0;
  const onSelection = () => { selSpot = currentSelection(); placeSelBtn(); };
  const onSelectionChange = () => { if (dead) return; clearTimeout(selTimer); selTimer = setTimeout(onSelection, 200); };
  document.addEventListener("selectionchange", onSelectionChange);
  selBtn.addEventListener("mousedown", e => e.preventDefault());  // keeps the selection
  selBtn.onclick = () => {
    const s = selSpot;
    selSpot = null; placeSelBtn();
    getSelection().removeAllRanges();
    if (s) ask({ el: s.el, quote: s.quote });
  };

  // ---- right click: the selection, otherwise what is under the cursor
  const onContext = e => {
    if (dead || e.altKey || ours(e) || dlg || drawing) return;
    if (opening) { e.preventDefault(); e.stopPropagation(); return; }
    e.preventDefault(); e.stopPropagation();
    const s = currentSelection();
    selSpot = null; placeSelBtn();
    if (s) { getSelection().removeAllRanges(); return ask({ el: s.el, quote: s.quote }); }
    const el = e.target && e.target.nodeType === 1 ? e.target : document.body;
    ask({ el });
  };
  window.addEventListener("contextmenu", onContext, true);

  // ---- box mode: drag over an area
  let drawing = null;
  const startBox = () => {
    if (drawing || dead) return;
    closeDialog();
    const d = document.createElement("div");
    d.className = "draw";
    d.innerHTML = `<div class="tip"></div>`;
    d.querySelector(".tip").textContent = t("boxHint");
    layer.appendChild(d);
    drawing = d;
    let r = null, x0 = 0, y0 = 0;
    const quit = () => { d.remove(); drawing = null; removeEventListener("keydown", onKey, true); };
    const onKey = e => { if (e.key === "Escape") { e.preventDefault(); quit(); } };
    addEventListener("keydown", onKey, true);
    d.onmousedown = e => { e.preventDefault(); x0 = e.clientX; y0 = e.clientY; r = document.createElement("div"); r.className = "rect"; d.appendChild(r); };
    d.onmousemove = e => {
      if (!r) return;
      Object.assign(r.style, { left: Math.min(x0, e.clientX) + "px", top: Math.min(y0, e.clientY) + "px",
        width: Math.abs(e.clientX - x0) + "px", height: Math.abs(e.clientY - y0) + "px" });
    };
    d.onmouseup = () => {
      const b = r && r.getBoundingClientRect();
      quit();
      if (!b || b.width < 4 || b.height < 4) return;
      let el = document.elementFromPoint(b.left + b.width / 2, b.top + b.height / 2);
      if (!el || el === hostEl) el = document.body;
      ask({ el, area: { x: Math.round(b.left + scrollX), y: Math.round(b.top + scrollY), w: Math.round(b.width), h: Math.round(b.height) }, anchor: anchorOf(b) });
    };
  };

  // ---- the page reloads after a change, but never under an open dialog
  const reloadSoon = () => { if (dlg) reloadAfter = true; else freshReload(); };

  // "hold to see original": the screenshot taken with the comment, over the spot as it is now; or the
  // agent's preview of a change that is not on the site yet
  const original = (id, on, kind = "original") => {
    root.querySelectorAll(".original").forEach(n => n.remove());
    const c = items.find(x => x.id === id), src = c && (kind === "preview" ? c.preview : c.shot);
    if (!on || !src) return;
    let b = rectOf(c);
    if (b && (b.bottom < 0 || b.top > innerHeight)) {
      if (c.area) scrollToArea(c, "instant");
      else find(c).scrollIntoView({ block: "center", behavior: "instant" });
      b = rectOf(c);
    }
    const m = 16;  // the margin the screenshot has around the spot
    const w = b ? Math.max(b.width + 2 * m, 48) : innerWidth * 0.6, h = b ? Math.max(b.height + 2 * m, 32) : innerHeight * 0.6;
    const x = b ? b.left - m : (innerWidth - w) / 2, y = b ? b.top - m : (innerHeight - h) / 2;
    const d = document.createElement("div");
    d.className = "original";
    Object.assign(d.style, { left: x + "px", top: y + "px", width: w + "px", height: h + "px" });
    const im = document.createElement("img");
    im.alt = ""; im.src = src;
    const label = document.createElement("span");
    label.className = "label"; label.textContent = t(kind === "preview" ? "preview" : "original");
    d.append(im, label);
    layer.appendChild(d);
  };

  // a spot shown from the panel
  const show = id => {
    const c = items.find(x => x.id === id);
    if (!c) return;
    const el = find(c);
    if (c.area) scrollToArea(c, "smooth");
    else if (el) el.scrollIntoView({ behavior: "smooth", block: "center" });
    setTimeout(() => {
      const b = rectOf(c);
      if (!b) return;
      const m = document.createElement("div");
      m.className = "mark";
      Object.assign(m.style, { left: b.left - 4 + "px", top: b.top - 4 + "px", width: b.width + 8 + "px", height: b.height + 8 + "px" });
      layer.appendChild(m);
      setTimeout(() => { m.style.opacity = "0"; setTimeout(() => m.remove(), 400); }, 1200);
    }, 450);
  };

  // turned off: nothing of ours stays on the page (turned on again, a new overlay starts from scratch)
  const teardown = () => {
    dead = true;
    letGo();
    hostEl.remove();
    setHighlights([]);
    if (sheet) try { document.adoptedStyleSheets = document.adoptedStyleSheets.filter(s => s !== sheet); } catch {}
    window.removeEventListener("contextmenu", onContext, true);
    removeEventListener("scroll", placeSoon, { capture: true });
    removeEventListener("resize", placeSoon);
    removeEventListener("load", placeSoon);
    removeEventListener("pointerup", letGo, true);
    removeEventListener("pointercancel", letGo, true);
    removeEventListener("blur", letGo);
    document.removeEventListener("selectionchange", onSelectionChange);
    chrome.storage.onChanged.removeListener(onStorage);
    observer.disconnect();
    clearInterval(addressTimer);
    clearTimeout(moTimer); clearTimeout(selTimer); cancelAnimationFrame(raf);
    window.__redpencil = false;
  };

  const onMessage = (msg, sender, reply) => {
    if (dead || !msg) return;
    if (msg.type === "state") reply({ outdated });
    else if (msg.type === "original") original(msg.id, msg.on, msg.kind);
    else if (msg.type === "box") startBox();
    else if (msg.type === "reload") reloadSoon();
    else if (msg.type === "show") show(msg.id);
    else if (msg.type === "off") { chrome.runtime.onMessage.removeListener(onMessage); teardown(); }
  };
  chrome.runtime.onMessage.addListener(onMessage);

  addEventListener("scroll", placeSoon, { capture: true, passive: true });
  addEventListener("resize", placeSoon, { passive: true });
  addEventListener("load", placeSoon);
  addEventListener("pointerup", letGo, true);
  addEventListener("pointercancel", letGo, true);
  addEventListener("blur", letGo);
  // the page changes by itself (scripts, images loading): pins follow, a little later
  let moTimer = 0;
  const observer = new MutationObserver(muts => {
    if (dead || muts.every(m => m.target === hostEl)) return;
    if (!moTimer) moTimer = setTimeout(() => { moTimer = 0; placeSoon(); }, 200);
  });
  observer.observe(document.documentElement, { childList: true, subtree: true, attributes: true, characterData: true });
  // pages that change address by themselves (history API)
  // in the phone view, phone.html follows the address and the title of the page
  const tellPhone = () => { if (PHONE && !dead) chrome.runtime.sendMessage({ type: "here", url: location.href, title: document.title }).catch(() => {}); };
  tellPhone();
  const addressTimer = setInterval(() => { if (!dead && pageOf() !== here) { here = pageOf(); closeDialog(); load(); tellPhone(); } }, 700);

  // a draft left by a reload comes back
  const restore = async () => {
    const d = await chrome.runtime.sendMessage({ type: "draft", page: here }).catch(() => null);
    if (!d || d.page !== here || dead || dlg) return;
    let el = null;
    try { el = d.selector ? document.querySelector(d.selector) : null; } catch {}
    ask({ el: el || document.body, quote: d.quote, area: d.area, anchor: d.anchor }, d.text);
  };
  load().then(restore);
})();
