// What the side panel and the welcome page say about the redpencil app on this computer (the state
// comes from the worker's hello): one plain sentence per state, and the command to run when there
// is one. `t` is the page's own translation helper.
function describeHost(h, t) {
  if (!h || h.state === "unknown") return { text: t("hostChecking") };
  if (h.state === "connected") return { text: t("hostReady") };
  if (h.state === "noT3") return { text: t("hostNoT3") };
  if (h.state === "missing") return { text: t("hostMissing"), command: "redpencil install" };
  if (h.state === "forbidden") return { text: t("hostForbidden"), command: "redpencil install --extension-id " + chrome.runtime.id };
  if (h.state === "incompatible" && h.update === "extension") return { text: t("extensionOld") };
  if (h.state === "incompatible") return { text: t("hostOld"), command: "redpencil install" };
  return { text: t("hostCrashed"), command: "redpencil install" };
}

// fills `box` with the sentence, the command and, unless all is well, "Check again"
function fillHostBox(box, h, t, retry) {
  box.textContent = "";
  const add = (tag, text, cls) => {
    const x = document.createElement(tag);
    x.textContent = text;
    if (cls) x.className = cls;
    return box.appendChild(x);
  };
  const d = describeHost(h, t);
  add("p", d.text);
  if (d.command) add("code", d.command);
  if (h && h.state !== "connected" && h.state !== "unknown") {
    const b = add("button", t("checkAgain"), "link retry");
    b.type = "button";
    b.onclick = retry;
  }
}
