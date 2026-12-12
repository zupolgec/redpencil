// redpencil phone view: the page of ?url= in a frame as wide as a phone (390×844 CSS px), so it lays
// out with the phone's media queries. The overlay works inside the frame (overlay.js); this page
// follows the address and the title of the page in it, and tells the service worker where the
// frame is in the tab, for the screenshots of the commented spots.
const t = (k, ...s) => chrome.i18n.getMessage(k, s.map(String)) || k;
document.querySelectorAll("[data-i18n]").forEach(el => { el.textContent = t(el.dataset.i18n); });
document.querySelectorAll("[data-i18n-title]").forEach(el => { el.title = t(el.dataset.i18nTitle); });
document.title = t("phoneView");

const frame = document.getElementById("frame");
let url = null;
try { url = new URL(new URLSearchParams(location.search).get("url")); } catch {}

(async () => {
  if (!url || !/^https?:$/.test(url.protocol)) {
    document.getElementById("phone").hidden = true;
    document.getElementById("bad").hidden = false;
    return;
  }
  const tab = await chrome.tabs.getCurrent();
  const where = () => {
    const r = frame.getBoundingClientRect();
    chrome.storage.session.set({ ["phone:" + tab.id]: { x: r.left, y: r.top, vw: innerWidth } });
  };
  where();
  addEventListener("resize", where);
  chrome.runtime.onMessage.addListener((msg, sender) => {
    // the site was turned on again: its page loads anew, with the overlay
    if (msg && msg.type === "phoneReload" && msg.tabId === tab.id) { frame.src = url.href; return; }
    if (!msg || msg.type !== "here" || !sender.tab || sender.tab.id !== tab.id || !sender.frameId) return;
    if (msg.url !== url.href) {
      url = new URL(msg.url);
      history.replaceState(null, "", "?url=" + encodeURIComponent(msg.url));
    }
    document.title = msg.title || url.host;
  });
  await chrome.runtime.sendMessage({ type: "phoneFrame", url: url.href }).catch(() => {});
  frame.src = url.href;
})();
