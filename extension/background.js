// redpencil service worker: turns sites on, keeps the comments (chrome.storage.local, one list
// per origin), talks to the local host (native messaging, docs/protocollo-host.md) and takes
// the screenshots of the commented spots.
const HOST = "dev.redpencil.host";
const scriptId = origin => "rp:" + origin;
const KEY = origin => "comments:" + origin;
const t = (k, ...s) => chrome.i18n.getMessage(k, s.map(String)) || k;
const lang = () => (chrome.i18n.getUILanguage() || "en").toLowerCase().startsWith("it") ? "it" : "en";

// ---- storage: this worker is the only writer, one change at a time
let queue = Promise.resolve();
const serial = fn => { const p = queue.then(fn); queue = p.catch(() => {}); return p; };
const getSites = async () => (await chrome.storage.local.get("sites")).sites || {};
const getComments = async origin => (await chrome.storage.local.get(KEY(origin)))[KEY(origin)] || [];
const patchSite = (origin, patch) => serial(async () => {
  const sites = await getSites();
  sites[origin] = { ...(sites[origin] || {}), ...patch };
  await chrome.storage.local.set({ sites });
  return sites[origin];
});
const changeComments = (origin, fn) => serial(async () => {
  const list = fn(await getComments(origin));
  await chrome.storage.local.set({ [KEY(origin)]: list });
  return list;
});
// the phone view: the tab shows phone.html?url=<page>, the page in a phone-sized frame
const PHONE_PAGE = chrome.runtime.getURL("phone.html");
const isPhone = tab => !!tab.url && tab.url.startsWith(PHONE_PAGE + "?");
const pageUrl = tab => isPhone(tab) ? new URL(tab.url).searchParams.get("url") || "" : tab.url;
const tabsOf = async origin => (await chrome.tabs.query({})).filter(tab => {
  try { return new URL(pageUrl(tab)).origin === origin; } catch { return false; }
});

// ---- the side panel belongs to tabs: it shows in the tabs of the sites that are on and in those
// where the icon opened it, bound to the tab (sidepanel.html?tab=<id>). There is no panel for the
// whole window (no default_path in the manifest), so another tab hides it and coming back shows it
// again. Chrome forgets a tab's options when the tab closes. Not awaited: the icon and the pin set
// them right before sidePanel.open, in the same user gesture.
chrome.sidePanel.setOptions({ enabled: false }).catch(() => {});
const panelOn = tabId => chrome.sidePanel.setOptions({ tabId, path: "sidepanel.html?tab=" + tabId, enabled: true }).catch(() => {});
const panelOff = tabId => chrome.sidePanel.setOptions({ tabId, enabled: false }).catch(() => {});
function openPanel(tabId) {
  panelOn(tabId);
  try { chrome.sidePanel.open({ tabId }).catch(() => {}); } catch {}
}

// ---- turning a site on and off
async function enable(origin, tabId) {
  const id = scriptId(origin);
  // in every frame: the overlay itself stays only in the top one and in the phone view's frame
  const [have] = await chrome.scripting.getRegisteredContentScripts({ ids: [id] });
  if (!have) {
    await chrome.scripting.registerContentScripts([{ id, matches: [origin + "/*"], js: ["overlay.js"], runAt: "document_idle", allFrames: true, persistAcrossSessions: true }]);
  } else if (!have.allFrames) await chrome.scripting.updateContentScripts([{ id, allFrames: true }]);
  const wasOn = ((await getSites())[origin] || {}).on;
  await patchSite(origin, { on: true });
  // every tab of the site gets it now. In the phone view the page is in a frame of phone.html, where
  // it can't be injected (the tab's own page is ours): phone.html loads the page again, and the
  // registered script puts the overlay in
  const tabs = await tabsOf(origin);
  if (tabId != null && !tabs.some(tab => tab.id === tabId)) { const tab = await chrome.tabs.get(tabId).catch(() => null); if (tab) tabs.push(tab); }
  for (const tab of tabs) panelOn(tab.id);
  for (const tab of tabs) {
    if (isPhone(tab)) { if (!wasOn) chrome.runtime.sendMessage({ type: "phoneReload", tabId: tab.id }).catch(() => {}); }
    else await chrome.scripting.executeScript({ target: { tabId: tab.id }, files: ["overlay.js"] }).catch(() => {});
  }
  fromRegistry(origin);
}

// a tab that goes to a site that is on gets the panel; going elsewhere keeps it (it stays with the tab)
chrome.tabs.onUpdated.addListener(async (tabId, info, tab) => {
  if (!info.url) return;
  let origin;
  try { origin = new URL(pageUrl(tab)).origin; } catch { return; }
  if (((await getSites())[origin] || {}).on) panelOn(tabId);
});

async function disable(origin) {
  await chrome.scripting.unregisterContentScripts({ ids: [scriptId(origin)] }).catch(() => {});
  await patchSite(origin, { on: false });
  for (const tab of await tabsOf(origin)) {
    chrome.tabs.sendMessage(tab.id, { type: "off" }).catch(() => {});
    panelOff(tab.id);
  }
}

// the icon: the side panel opens in this tab and the site turns on. The panel opens while this is
// still the user's click, before any await (Chrome allows it only during a user gesture). If the app
// on this computer can't be used, the welcome page says what to do (once per browser session).
function onIcon(tab) {
  openPanel(tab.id);
  let origin = null;
  try { origin = new URL(pageUrl(tab)).origin; } catch {}
  if (origin && /^https?:/.test(origin)) enable(origin, tab.id).catch(() => {});
  (async () => {
    const s = await ensureHello();
    if (s.ok || s.state === "noT3") return;
    const { welcomed } = await chrome.storage.session.get("welcomed");
    if (welcomed) return;
    await chrome.storage.session.set({ welcomed: true });
    chrome.tabs.create({ url: "welcome.html" });
  })();
}
chrome.action.onClicked.addListener(onIcon);

chrome.runtime.onInstalled.addListener(({ reason }) => {
  if (reason === "install") chrome.tabs.create({ url: "welcome.html" });
});

chrome.commands.onCommand.addListener(async (command, tab) => {
  if (command === "box" && tab) chrome.tabs.sendMessage(tab.id, { type: "box" }).catch(() => {});
  if (command === "phone" && tab) togglePhone(tab.id).catch(() => {});
});

// ---- the phone view: the page in a 390 px frame of phone.html, in the same tab. Many sites refuse
// to be framed (X-Frame-Options, CSP frame-ancestors): for that tab only, a session rule drops those
// headers from the frames of the site's host. It goes when the tab leaves the phone view.
async function togglePhone(tabId) {
  const tab = await chrome.tabs.get(tabId);
  if (isPhone(tab)) return chrome.tabs.update(tabId, { url: pageUrl(tab) });
  if (!/^https?:/.test(tab.url || "")) return;
  await chrome.tabs.update(tabId, { url: PHONE_PAGE + "?url=" + encodeURIComponent(tab.url) });
}
// The rule is for the page's exact origin (scheme, host and port): requestDomains alone would
// match every subdomain too. Chrome can't drop only frame-ancestors, so the whole CSP goes, for
// frames of that origin, in that tab, while it is in the phone view.
const escapeRegex = s => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
async function allowFrame(tabId, url) {
  const u = new URL(url);
  await chrome.declarativeNetRequest.updateSessionRules({ removeRuleIds: [tabId], addRules: [{
    id: tabId, priority: 1,
    action: { type: "modifyHeaders", responseHeaders: [
      { header: "x-frame-options", operation: "remove" }, { header: "content-security-policy", operation: "remove" }] },
    condition: { tabIds: [tabId], resourceTypes: ["sub_frame"], requestDomains: [u.hostname],
      regexFilter: "^" + escapeRegex(u.origin) + "([/?#]|$)" },
  }] });
}
const draftKey = (tabId, origin, page) => "draft:" + tabId + ":" + origin + page;
async function dropDrafts(tabId) {
  const keys = Object.keys(await chrome.storage.session.get(null)).filter(k => k.startsWith("draft:" + tabId + ":"));
  if (keys.length) await chrome.storage.session.remove(keys);
}
chrome.tabs.onRemoved.addListener(tabId => { dropDrafts(tabId).catch(() => {}); });
const leavePhone = tabId => {
  chrome.declarativeNetRequest.updateSessionRules({ removeRuleIds: [tabId] }).catch(() => {});
  chrome.storage.session.remove("phone:" + tabId).catch(() => {});
};
chrome.tabs.onRemoved.addListener(leavePhone);
chrome.tabs.onUpdated.addListener((tabId, info) => { if (info.url && !info.url.startsWith(PHONE_PAGE + "?")) leavePhone(tabId); });

// ---- the local host
// PROTOCOL is the version of the messages with the app (docs/protocollo-host.md); MIN_HOST the
// oldest app protocol this extension works with. The app answers hello with its own and the oldest
// extension protocol it serves (`min`): whichever side is behind is the one to update.
const PROTOCOL = 1, MIN_HOST = 1, VERSION = chrome.runtime.getManifest().version;
const REQUESTS = ["hello", "site", "suggest", "check", "threads", "send", "watch", "undo", "publish"];

// the last lines about the app, for "Copy diagnostics"
const logLines = [];
const note = text => { logLines.push(new Date().toISOString().slice(11, 19) + " " + text); if (logLines.length > 20) logLines.shift(); };

// state: connected | noT3 | missing | forbidden | crashed | incompatible (with `update`: "host" or
// "extension") | unknown (not asked yet)
let host = { state: "unknown" };
const usable = () => host.state === "connected" || host.state === "noT3";
const hostState = () => ({ ok: usable(), ...host });
const failure = message => ({
  state: /not found/i.test(message) ? "missing" : /forbidden/i.test(message) ? "forbidden" : "crashed", error: message,
});

let port = null, nextId = 1, hostError = null, watching = null;
let attempts = 0, retryTimer = 0, stableTimer = 0;
const waiting = new Map();

function connect() {
  if (port) return port;
  let p;
  try { p = port = chrome.runtime.connectNative(HOST); } catch (e) { hostError = e.message; host = failure(e.message); return null; }
  p.onMessage.addListener(onHostMessage);
  p.onDisconnect.addListener(() => {
    if (port !== p) return;
    hostError = (chrome.runtime.lastError && chrome.runtime.lastError.message) || "The host stopped";
    note("disconnected: " + hostError);
    dropPort(hostError);
    host = failure(hostError);
    foldersInUse().then(f => f.length && retryLater());  // outcomes are expected: keep trying
  });
  return p;
}
// the connection is over: what waits on it fails
function dropPort(reason) {
  port = null; watching = null;
  clearTimeout(stableTimer);
  for (const w of waiting.values()) w.reject(new Error(reason));
  waiting.clear();
}
// closes the connection, so the next request starts the app again: after an update, the new binary
function disconnect() {
  const p = port;
  if (!p) return;
  dropPort("The host was restarted");
  try { p.disconnect(); } catch {}
}

// backoff with jitter, capped at a minute; a connection that holds 5 seconds starts it over. The
// worker may sleep in between: the "reconnect" alarm wakes it while outcomes are expected.
function retryLater() {
  clearTimeout(retryTimer);
  const cap = Math.min(1000 * 2 ** attempts, 60000);
  attempts++;
  retryTimer = setTimeout(reconnect, cap / 2 + Math.random() * cap / 2);
  chrome.alarms.get("reconnect").then(a => a || chrome.alarms.create("reconnect", { periodInMinutes: 0.5 })).catch(() => {});
}
async function reconnect() {
  if (port) return;
  if ((await foldersInUse()).length) hello(); else chrome.alarms.clear("reconnect");
}
chrome.alarms.onAlarm.addListener(a => { if (a.name === "reconnect") reconnect(); });

// every request but hello goes through here: after the worker slept, the app starts again with the
// handshake (protocol check, watch) before anything else
const ensureHello = () => usable() ? Promise.resolve(hostState()) : hello();
async function request(type, payload = {}, timeout = 120000) {
  const s = await ensureHello();
  if (!s.ok) throw new Error(s.state === "incompatible" ? t("errIncompatible") : s.error || t("errNoHost"));
  return post(type, payload, timeout);
}
function post(type, payload, timeout) {
  return new Promise((resolve, reject) => {
    const p = connect();
    if (!p) return reject(new Error(hostError));
    const id = nextId++;
    const timer = setTimeout(() => { waiting.delete(id); reject(new Error("The host didn't answer")); }, timeout);
    waiting.set(id, { resolve: v => { clearTimeout(timer); resolve(v); }, reject: e => { clearTimeout(timer); reject(e); } });
    try { p.postMessage({ id, type, ...payload }); } catch (e) { waiting.delete(id); clearTimeout(timer); reject(e); }
  });
}

function onHostMessage(m) {
  if (!m) return;
  if (m.re != null) {
    const w = waiting.get(m.re);
    if (!w) return;
    waiting.delete(m.re);
    if (m.ok) w.resolve(m); else w.reject(new Error(m.error || "Error"));
  } else if (m.type === "outcome") onOutcome(m);
}

// one handshake at a time
let helloing = null;
function hello() {
  return helloing || (helloing = shake().finally(() => { helloing = null; }));
}
async function shake() {
  try {
    const r = await post("hello", { protocol: PROTOCOL, version: VERSION, capabilities: REQUESTS }, 10000);
    const theirs = r.protocol || 0;  // the app before 0.3.0 doesn't say
    const update = theirs < MIN_HOST ? "host" : PROTOCOL < (r.min || 0) ? "extension" : null;
    host = { state: update ? "incompatible" : r.t3 ? "connected" : "noT3", version: r.version || null, protocol: theirs, min: r.min || 0, t3: !!r.t3 };
    if (update) host.update = update;
    note(`hello: app ${host.version} (protocol ${theirs}, min ${host.min}), ${host.state}${update ? ", update the " + (update === "host" ? "app" : "extension") : ""}`);
    if (update) { disconnect(); return hostState(); }  // "Check again" starts the app anew
    clearTimeout(stableTimer);
    stableTimer = setTimeout(() => { attempts = 0; }, 5000);
    watch();
    for (const origin of r.served || []) autoEnable(origin);
  } catch (e) {
    host = failure(e.message);
    note("hello failed: " + e.message);
  }
  return hostState();
}

function diagnostics() {
  return [
    "redpencil diagnostics",
    `extension ${VERSION} (protocol ${PROTOCOL}), id ${chrome.runtime.id}`,
    host.version ? `app ${host.version} (protocol ${host.protocol}, min ${host.min})` : "app: not reached",
    `state: ${host.state}${host.update ? " (update the " + (host.update === "host" ? "app" : "extension") + ")" : ""}${host.error ? " - " + host.error : ""}`,
    `T3 Code: ${host.t3 ? "found" : "not found"}`,
    `browser: ${navigator.userAgent}`,
    "log:", ...logLines.map(l => "  " + l),
  ].join("\n");
}

// the host watches the folders of the comments that are with an agent
async function withAgent() {
  const all = await chrome.storage.local.get(null), out = [];
  for (const [k, list] of Object.entries(all)) {
    if (k.startsWith("comments:")) list.forEach(c => (c.status === "sent" || c.status === "working" || c.undoAsked) && c.folder && out.push({ folder: c.folder, id: c.id, status: c.status }));
  }
  return out;
}
const foldersInUse = async () => [...new Set((await withAgent()).map(c => c.folder))].sort();
// the first watch of a connection lists those comments too: the host sends again the outcomes this
// worker missed (pushed while it was away, or lost on the way)
async function watch() {
  const list = await withAgent(), folders = [...new Set(list.map(c => c.folder))].sort(), k = JSON.stringify(folders);
  if (folders.length) { if (!(await chrome.alarms.get("reconnect"))) chrome.alarms.create("reconnect", { periodInMinutes: 0.5 }); }
  else chrome.alarms.clear("reconnect");
  if (k === watching || (!port && !folders.length)) return;
  const payload = watching === null ? { folders, pending: list } : { folders };
  try { await request("watch", payload, 10000); watching = k; } catch {}
}

// a change done in the folder of a site served from elsewhere: it shows on the site after a deploy
const toPublish = c => c.status === "done" && c.live === false;

// an outcome is for the comment with that id sent to that folder (ids are only unique per folder)
async function onOutcome({ folder, id, status, reply, live, preview }) {
  if (!["working", "done", "answered", "undone"].includes(status) || !folder) return;
  const ours = c => c.id === id && c.folder === folder;
  const all = await chrome.storage.local.get(null);
  for (const [k, list] of Object.entries(all)) {
    if (!k.startsWith("comments:") || !list.some(ours)) continue;
    const origin = k.slice("comments:".length);
    let was = null;
    const updated = await changeComments(origin, l => l.map(c => {
      if (!ours(c)) return c;
      was = c.status;
      const { undoAsked, ...rest } = c;
      const next = { ...rest, status, reply: status === "undone" ? c.reply ?? reply ?? null : reply ?? c.reply ?? null };
      if (status !== "working") delete next.publishing;
      if (status === "done") {  // live false: done in the code, not on the site yet (with a preview of it)
        next.live = live !== false;
        delete next.preview;
        if (!next.live && preview) next.preview = preview;
      }
      return next;
    }));
    const c = updated.find(ours);
    if (c && ((status === "done" && c.live !== false) || (status === "undone" && was !== "undone"))) reloadPage(origin, c.page);
  }
  watch();
}

// the commented page reloads (the overlay waits if a comment is being written)
async function reloadPage(origin, page) {
  const site = (await getSites())[origin] || {};
  if (site.reload === false) return;
  for (const tab of await tabsOf(origin)) {
    const u = new URL(pageUrl(tab));
    if (u.pathname + u.search !== page) continue;
    chrome.tabs.sendMessage(tab.id, { type: "reload" }).catch(() => chrome.tabs.reload(tab.id, { bypassCache: true }));
  }
}

// ---- pages served by `redpencil open`: the host's registry knows their folder and the thread of
// the session that opened them. A registry value is used when it differs from the one last taken
// from there (`registry`): so the user's own choice stays until the registry says something new.
const baseName = f => f.replace(/\/+$/, "").split("/").pop() || f;
async function fromRegistry(origin) {
  let r;
  try { r = await request("site", { origin }, 10000); } catch { return null; }
  if (!r.folder) return null;
  await serial(async () => {
    const sites = await getSites(), site = sites[origin] || {}, seen = site.registry || {}, patch = {};
    if (r.folder !== seen.folder && r.folder !== site.folder) Object.assign(patch, { folder: r.folder, folderName: baseName(r.folder), target: "new" });
    if (r.thread && (r.thread !== seen.thread || patch.folder)) patch.target = r.thread;
    sites[origin] = { ...site, ...patch, registry: { folder: r.folder, thread: r.thread || null } };
    await chrome.storage.local.set({ sites });
  });
  return r;
}

// a served origin turns on by itself, unless the user turned it off (one check at a time per origin:
// a page load fires several events)
const checking = new Map();
// the overlay goes in once per page (overlay.js checks), so injecting again is harmless
async function injectIfOn(origin, tabId) {
  if (!((await getSites())[origin] || {}).on) return;
  await chrome.scripting.executeScript({ target: { tabId }, files: ["overlay.js"] }).catch(() => {});
}
function autoEnable(origin, tabId) {
  if (checking.has(origin)) {
    // a check already running (at startup the host's list and the page load both start one): this
    // tab gets the overlay when it ends, or it would miss it on its first load
    const p = checking.get(origin);
    if (tabId != null) p.then(() => injectIfOn(origin, tabId));
    return p;
  }
  const p = (async () => {
    const site = (await getSites())[origin] || {};
    if (site.on === false) return;
    if (site.on) return fromRegistry(origin);
    if (await fromRegistry(origin)) await enable(origin, tabId);
  })().catch(() => {}).finally(() => checking.delete(origin));
  checking.set(origin, p);
  return p;
}
const loopback = /^http:\/\/(127\.0\.0\.1|localhost):\d+$/;
chrome.tabs.onUpdated.addListener((tabId, info, tab) => {
  if (!tab.url) return;
  let origin;
  try { origin = new URL(tab.url).origin; } catch { return; }
  if (info.status === "loading" && loopback.test(origin)) autoEnable(origin, tabId);
  // an overlay injected while the page was still loading is lost when the document commits
  if (info.status === "complete" && loopback.test(origin)) injectIfOn(origin, tabId);
});

// ---- sending comments to a T3 thread
const wire = ({ folder, undoAsked, live, preview, publishing, ...c }) => c;  // only ours (the host keeps its own)
async function send(origin, ids) {
  if (!(await ensureHello()).ok) return { ok: false, error: t("errNoHost") };
  const site = (await getSites())[origin] || {};
  if (!site.folder) return { ok: false, error: t("errNoFolder"), need: "folder" };
  // the folder goes on the comments first: an outcome may come back before the answer to send
  const was = new Map();
  const comments = (await changeComments(origin, l => l.map(c => {
    if (!ids.includes(c.id)) return c;
    was.set(c.id, c.status);
    return { ...c, folder: site.folder };
  }))).filter(c => ids.includes(c.id));
  if (!comments.length) return { ok: true, thread: null };
  let r;
  try {
    r = await request("send", { folder: site.folder, origin, thread: site.target && site.target !== "new" ? site.target : null,
      comments: comments.map(wire), lang: lang() });
  } catch (e) { return { ok: false, error: e.message }; }
  const th = r.thread || {};
  // sent only if nothing newer came meanwhile (the agent may already be working on it)
  await changeComments(origin, l => l.map(c => !ids.includes(c.id) ? c :
    { ...c, thread: th.id || null, folder: site.folder, ...(c.status === was.get(c.id) ? { status: "sent" } : {}) }));
  if (th.id && th.link) {
    await serial(async () => {
      const links = (await chrome.storage.local.get("links")).links || {};
      links[th.id] = th.link;
      await chrome.storage.local.set({ links });
    });
  }
  watch();
  return { ok: true, thread: th };
}

// ---- undoing the change made for a comment: the host puts the files back, or asks the agent
async function undo(origin, id) {
  const c = (await getComments(origin)).find(x => x.id === id);
  if (!c || !c.folder) return { ok: false, error: t("errNoFolder") };
  if (!(await ensureHello()).ok) return { ok: false, error: t("errNoHost") };
  let r;
  try { r = await request("undo", { folder: c.folder, comment: id }); } catch (e) { return { ok: false, error: e.message }; }
  if (r.undone) {  // the host pushes the outcome too: whichever comes first reloads the page
    let was = null;
    await changeComments(origin, l => l.map(x => { if (x.id !== id) return x; was = x.status; const { undoAsked, ...rest } = x; return { ...rest, status: "undone" }; }));
    if (was !== "undone") reloadPage(origin, c.page);
    return { ok: true, undone: true };
  }
  // asked: unless the agent already answered (its outcome came before this reply)
  await changeComments(origin, l => l.map(x => x.id === id && x.status === c.status ? { ...x, undoAsked: true } : x));
  watch();
  return { ok: true, asked: !!r.asked };
}

// ---- publishing: the agent deploys the changes waiting for it, the way the project does it
async function publish(origin, ids) {
  if (!(await ensureHello()).ok) return { ok: false, error: t("errNoHost") };
  const groups = new Map();  // one request per folder and thread
  for (const c of (await getComments(origin)).filter(c => ids.includes(c.id) && toPublish(c) && c.folder)) {
    const k = c.folder + "\n" + (c.thread || "");
    groups.set(k, [...(groups.get(k) || []), c]);
  }
  if (!groups.size) return { ok: true };
  const failed = [];
  try {
    for (const list of groups.values()) {
      const { folder, thread } = list[0], these = list.map(c => c.id);
      try { await request("publish", { folder, origin, thread: thread || null, ids: these }); } catch (e) { failed.push(baseName(folder) + ": " + e.message); continue; }
      // publishing, unless the agent already said more: its working (the deploy) gets the mark, a done or
      // an answer stays as it is
      await changeComments(origin, l => l.map(c => {
        if (!these.includes(c.id) || c.folder !== folder) return c;
        if (toPublish(c)) return { ...c, status: "working", publishing: true };
        return c.status === "working" ? { ...c, publishing: true } : c;
      }));
    }
  } finally { watch(); }  // the groups that went out are watched even when a later one failed
  return failed.length ? { ok: false, error: failed.join("; ") } : { ok: true };
}

// ---- screenshot of a part of the visible tab
async function crop(url, r, vw) {
  const bmp = await createImageBitmap(await (await fetch(url)).blob());
  const k = bmp.width / vw;
  const sx = Math.max(0, r.x * k), sy = Math.max(0, r.y * k);
  const sw = Math.min(bmp.width - sx, r.w * k), sh = Math.min(bmp.height - sy, r.h * k);
  if (sw < 2 || sh < 2) return null;
  const scale = Math.min(1, 1600 / sw);
  const cv = new OffscreenCanvas(Math.round(sw * scale), Math.round(sh * scale));
  cv.getContext("2d").drawImage(bmp, sx, sy, sw, sh, 0, 0, cv.width, cv.height);
  const buf = new Uint8Array(await (await cv.convertToBlob({ type: "image/png" })).arrayBuffer());
  let s = "";
  for (let i = 0; i < buf.length; i += 0x8000) s += String.fromCharCode(...buf.subarray(i, i + 0x8000));
  return "data:image/png;base64," + btoa(s);
}

// ---- messages from the overlay (content script) and the side panel
// the frame's own address: in the phone view the overlay is in a frame of phone.html
const senderOrigin = sender => { try { return new URL(sender.url || sender.tab.url).origin; } catch { return null; } };
const fromUs = sender => sender.id === chrome.runtime.id && (sender.url || "").startsWith(chrome.runtime.getURL(""));  // our pages, not a site
const passThrough = (type, payload) => request(type, payload).then(r => r, e => ({ ok: false, error: e.message }));

const handlers = {
  async save({ comment }, sender) {
    const origin = fromUs(sender) ? null : senderOrigin(sender);
    if (!origin || !comment || !/^[a-z0-9]{8}$/.test(comment.id)) return { ok: false };
    const c = { ...comment, origin, status: "saved", reply: null, thread: null };
    await changeComments(origin, l => [...l.filter(x => x.id !== c.id), c]);
    return { ok: true };
  },
  async send({ origin, ids }, sender) {
    if (!fromUs(sender)) origin = senderOrigin(sender);  // a site only sends its own comments
    return send(origin, ids);
  },
  async update({ origin, id, text }, sender) {
    if (!fromUs(sender)) return { ok: false };
    await changeComments(origin, l => l.map(c => c.id === id ? { ...c, text } : c));
    return { ok: true };
  },
  async delete({ origin, id }, sender) {
    if (!fromUs(sender)) return { ok: false };
    await changeComments(origin, l => l.filter(c => c.id !== id));
    return { ok: true };
  },
  undo: ({ origin, id }, sender) => fromUs(sender) ? undo(origin, id) : { ok: false },
  publish: ({ origin, ids }, sender) => fromUs(sender) ? publish(origin, ids) : { ok: false },
  async site({ origin, patch }, sender) {
    if (!fromUs(sender)) return { ok: false };
    const allowed = ["folder", "folderName", "target", "reload"];
    const site = await patchSite(origin, Object.fromEntries(Object.entries(patch).filter(([k]) => allowed.includes(k))));
    if ("folder" in patch) watch();
    return { ok: true, site };
  },
  async host({ fresh }) {
    if (usable() && !fresh) return hostState();
    if (fresh) { await helloing; disconnect(); }  // "Check again": the app as it is now, maybe updated
    return hello();
  },
  diagnostics: (msg, sender) => fromUs(sender) ? { ok: true, text: diagnostics() } : null,
  suggest: ({ origin }, sender) => fromUs(sender) ? passThrough("suggest", { origin }) : null,
  check: ({ folder }, sender) => fromUs(sender) ? passThrough("check", { folder }) : null,
  threads: ({ folder }, sender) => fromUs(sender) ? passThrough("threads", { folder }) : null,
  async registry({ origin }, sender) { if (fromUs(sender)) await fromRegistry(origin); return { ok: true }; },
  async enable({ origin, tabId }, sender) { if (fromUs(sender)) await enable(origin, tabId); return { ok: true }; },
  async disable({ origin }, sender) { if (fromUs(sender)) await disable(origin); return { ok: true }; },
  async shot({ rect, vw }, sender) {
    if (!sender.tab || !sender.tab.active) return null;  // only what is on screen can be captured
    if (sender.frameId) {  // the phone's frame: where phone.html put it in the tab
      const k = "phone:" + sender.tab.id, at = (await chrome.storage.session.get(k))[k];
      if (!at || !isPhone(sender.tab)) return null;
      rect = { ...rect, x: rect.x + at.x, y: rect.y + at.y };
      vw = at.vw;
    }
    try { return await crop(await chrome.tabs.captureVisibleTab(sender.tab.windowId, { format: "png" }), rect, vw); } catch { return null; }
  },
  async phone({ tabId }, sender) { if (fromUs(sender)) await togglePhone(tabId); return { ok: true }; },
  async phoneFrame({ url }, sender) {  // phone.html, before it loads the page in its frame
    if (!fromUs(sender) || !sender.tab || !/^https?:/.test(url)) return { ok: false };
    await allowFrame(sender.tab.id, url);
    return { ok: true };
  },
  // the draft of the overlay's dialog, per tab and page: without `draft` it is read, with null removed
  draft(msg, sender) {
    const origin = fromUs(sender) ? null : senderOrigin(sender);
    if (!origin || !sender.tab || typeof msg.page !== "string") return null;
    const k = draftKey(sender.tab.id, origin, msg.page);
    if (!("draft" in msg)) return chrome.storage.session.get(k).then(r => r[k] || null);
    if (msg.draft === null) return chrome.storage.session.remove(k).then(() => null);
    if (typeof msg.draft !== "object" || JSON.stringify(msg.draft).length > 200000) return null;
    return chrome.storage.session.set({ [k]: msg.draft }).then(() => null);
  },
  // the overlay's page after a change: from the server, not from the cache, which may still hold the
  // old page or its old styles (a change in the same second as the last load looks unchanged)
  async reload(msg, sender) {
    if (fromUs(sender) || !sender.tab || sender.frameId !== 0) return { ok: false };  // phone view: the frame reloads itself
    await chrome.tabs.reload(sender.tab.id, { bypassCache: true });
    return { ok: true };
  },
  focus(msg, sender) {  // a pin was clicked: the panel opens on it (see the listener below)
    if (sender.tab) chrome.storage.session.set({ focus: { tabId: sender.tab.id, id: msg.id } });
    return null;
  },
};

chrome.runtime.onMessage.addListener((msg, sender, reply) => {
  const h = msg && handlers[msg.type];
  if (!h) return;
  // a pin's click lets us open the panel, but only right now: after an await Chrome refuses it
  if (msg.type === "focus" && sender.tab) openPanel(sender.tab.id);
  Promise.resolve().then(() => h(msg, sender)).then(reply, e => reply({ ok: false, error: e.message }));
  return true;
});

// ---- the badge on the icon, per tab: how many comments of the tab's site are still open, red while
// some are with the agent, grey if only saved; amber with the changes waiting to be published; a check
// mark once they're all done (and on the site) or answered
const BADGE = { agent: "#d93025", saved: "#6b6b6b", done: "#1e8e3e", publish: "#b25e00" };
async function updateBadge(tab) {
  let origin;
  try { origin = new URL(pageUrl(tab)).origin; } catch { origin = null; }
  const list = origin && /^https?:/.test(origin) ? await getComments(origin) : [];
  const open = list.filter(c => c.status === "saved" || c.status === "sent" || c.status === "working");
  let text = "", color = BADGE.saved;
  const pending = list.filter(toPublish);
  if (open.length) { text = String(open.length); color = open.some(c => c.status !== "saved") ? BADGE.agent : BADGE.saved; }
  else if (pending.length) { text = String(pending.length); color = BADGE.publish; }
  else if (list.some(c => c.status === "done" || c.status === "answered")) { text = "✓"; color = BADGE.done; }
  await chrome.action.setBadgeText({ tabId: tab.id, text }).catch(() => {});
  await chrome.action.setBadgeBackgroundColor({ tabId: tab.id, color }).catch(() => {});
}
chrome.action.setBadgeTextColor({ color: "#ffffff" }).catch(() => {});
chrome.tabs.onUpdated.addListener((tabId, info, tab) => { if (info.url || info.status === "complete") updateBadge(tab); });
chrome.storage.onChanged.addListener(async (changes, area) => {
  if (area !== "local") return;
  for (const k of Object.keys(changes)) {
    if (k.startsWith("comments:")) (await tabsOf(k.slice("comments:".length))).forEach(updateBadge);
  }
});

// a worker that wakes up with comments still with an agent goes back to watching them
foldersInUse().then(f => f.length && hello());
