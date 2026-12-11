// The page opened when redpencil is installed (and by the icon when the app on this computer can't
// be used): how to start, and whether comments can reach the agent.
const t = (k, ...s) => chrome.i18n.getMessage(k, s.map(String)) || k;
const $ = id => document.getElementById(id);

document.querySelectorAll("[data-i18n]").forEach(el => { el.textContent = t(el.dataset.i18n); });
document.documentElement.lang = chrome.i18n.getUILanguage();

async function check(fresh) {
  fillHostBox($("host"), null, t);
  const h = await chrome.runtime.sendMessage({ type: "host", fresh }).catch(() => null);
  fillHostBox($("host"), h || { state: "crashed" }, t, () => check(true));
  $("host").classList.toggle("warn", !h || !h.ok);
}

$("copy-diag").onclick = async () => {
  const r = await chrome.runtime.sendMessage({ type: "diagnostics" });
  await navigator.clipboard.writeText(r.text);
  $("copy-diag").textContent = t("copied");
  setTimeout(() => { $("copy-diag").textContent = t("copyDiag"); }, 1500);
};

check(false);
