// Runs in Chrome's isolated world. Ordinary trade pages do nothing.
(async () => {
  const request = /^#pricerth=(\d{13})\.([\w-]{85}[AQgw])$/.exec(location.hash);
  if (!request) return;
  const page = location.href.split("#")[0];
  history.replaceState(history.state, "", page);
  const deadline = Number(request[1]);

  // A page may still be loading at document_start. Keep the notice out
  // of the site's results and leave all of its controls usable.
  const notice = document.createElement("div");
  notice.setAttribute("role", "status");
  notice.style.cssText = "position:fixed;z-index:2147483647;bottom:20px;left:20px;max-width:min(400px,85vw);" +
    "background:#171c22;color:#f6efdb;border:1px solid #d5af60;border-radius:8px;padding:12px 16px;" +
    "font:16px/1.45 system-ui,sans-serif;pointer-events:none;box-shadow:0 4px 18px #0008";
  const show = text => {
    notice.textContent = "Pricerth · " + text;
    if (document.documentElement && !notice.isConnected) document.documentElement.append(notice);
  };
  if (!document.documentElement) {
    document.addEventListener("DOMContentLoaded", () => document.documentElement.append(notice), { once: true });
  }
  const cancel = new AbortController();
  const stop = text => {
    if (cancel.signal.aborted) return;
    cancel.abort();
    show(text);
    setTimeout(() => notice.remove(), 10000);
  };
  const pending = () => !cancel.signal.aborted && Date.now() < deadline;
  if (!pending() || deadline > Date.now() + 15000) {
    return stop("Travel request expired. Check the listing again in Profit Maker.");
  }
  show("Looking for your selected listing…");
  const interrupted = () => stop("Travel cancelled. You can still use the trade page.");
  for (const event of ["pointerdown", "keydown", "pagehide", "popstate"]) {
    window.addEventListener(event, interrupted, { capture: true, signal: cancel.signal });
  }
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) interrupted();
  }, { signal: cancel.signal });

  // Verify the listing independently of its controls. An unavailable
  // button and a missing listing need different advice.
  const failed = () => stop("Couldn’t verify this request. Reload Pricerth Travel in Chrome.");
  const rows = () => Array.from(document.querySelectorAll(".resultset .row[data-id]"));
  const buttons = row => Array.from(row.querySelectorAll("button.direct-btn")).filter(b =>
    /^Travel\s+to\s+Hideout$/i.test(b.innerText.trim()) && b.closest("[data-id]") === row &&
    !b.matches(":disabled, .disabled, [aria-disabled=true]") && b.getClientRects().length);
  let selected = "";
  const missing = "The selected listing is missing. Try the next ranked item in Profit Maker.";
  const timeout = () => stop(selected ? "Listing found, but travel is unavailable. Check the highlighted offer." :
    rows().length ? missing :
    "No listings loaded. Check the trade page for a sign-in prompt or cooldown.");
  const timer = setTimeout(timeout, deadline - Date.now());
  cancel.signal.addEventListener("abort", () => clearTimeout(timer));
  try {
    const bytes = text => Uint8Array.from(atob(text), c => c.charCodeAt(0));
    const signature = bytes(request[2].replaceAll("-", "+").replaceAll("_", "/"));
    const key = await crypto.subtle.importKey("raw", bytes("__PUBLIC_KEY__"), "Ed25519", false, ["verify"]);
    const verify = id => crypto.subtle.verify("Ed25519", key, signature,
      new TextEncoder().encode(deadline + "|" + page + "|" + id));
    const checked = new Map();
    let claiming = false;
    let settled;
    cancel.signal.addEventListener("abort", () => clearTimeout(settled));
    async function ready() {
      if (!pending() || claiming) return;
      if (!selected) {
        const ids = rows().map(row => row.dataset.id).filter(Boolean);
        for (const id of ids) {
          if (!checked.has(id)) {
            checked.set(id, verify(id));
            clearTimeout(settled);
            settled = undefined;
          }
        }
        const verified = await Promise.all(ids.map(id => checked.get(id)));
        if (!pending() || claiming) return;
        selected ||= ids[verified.indexOf(true)] || "";
        // Give the initial results time to arrive together. Do not wait
        // for scrolling or a later live update to supply a missing item.
        if (!selected && !settled && (ids.length || /No results found/i.test(document.body?.innerText))) {
          settled = setTimeout(() => { if (!selected) stop(missing); }, 1500);
        }
      }
      if (!selected || !pending() || claiming || document.hidden) return;
      const matches = () => rows().filter(r => r.dataset.id === selected);
      const found = matches();
      if (found.length !== 1) return stop("The listing changed. Check it again in Profit Maker.");
      const row = found[0];
      if (!row.style.outline) {
        row.style.outline = "3px solid #e6bd66";
        row.scrollIntoView({block: "center"});
        show("Selected listing found. Checking travel availability…");
      }
      if (/Item no longer available/i.test(row.querySelector(".details")?.innerText)) {
        return stop("This item is no longer available. Try the next ranked item in Profit Maker.");
      }
      if (buttons(row).length !== 1) return;
      claiming = true;
      if (!await chrome.runtime.sendMessage({token: request[2], deadline})) {
        return stop("Travel request already used or inactive. Check the highlighted offer.");
      }
      const current = matches();
      if (!pending() || document.hidden || current.length !== 1 || current[0] !== row) return interrupted();
      const actions = buttons(row);
      if (actions.length !== 1) return stop("Travel is unavailable for the highlighted offer.");
      stop("Travel requested. Check the trade page or game for confirmation.");
      actions[0].click();
    }
    const observer = new MutationObserver(() => ready().catch(failed));
    if (!pending()) return;
    cancel.signal.addEventListener("abort", () => observer.disconnect());
    observer.observe(document, { subtree: true, childList: true, attributes: true, characterData: true });
    await ready();
  } catch {
    failed();
  }
})();
