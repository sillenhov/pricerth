// Runs in Chrome's isolated world. Ordinary trade pages do nothing.
(async () => {
  const request = /^#pricerth=(\d{13})\.([\w-]{85}[AQgw])$/.exec(location.hash);
  if (!request) return;
  const page = location.href.split("#")[0];
  history.replaceState(history.state, "", page);
  const deadline = Number(request[1]);
  if (deadline <= Date.now() || deadline > Date.now() + 15000) return;

  // A manual interaction, navigation or loss of visibility ends the handoff.
  const cancel = new AbortController();
  const stop = () => cancel.abort();
  for (const event of ["pointerdown", "keydown", "pagehide", "popstate"]) {
    window.addEventListener(event, stop, { capture: true, signal: cancel.signal });
  }
  document.addEventListener("visibilitychange", () => { if (document.hidden) stop(); }, { signal: cancel.signal });
  const bytes = text => Uint8Array.from(atob(text), c => c.charCodeAt(0));
  const signature = bytes(request[2].replaceAll("-", "+").replaceAll("_", "/"));
  const key = await crypto.subtle.importKey("raw", bytes("__PUBLIC_KEY__"), "Ed25519", false, ["verify"]);
  const pending = () => !cancel.signal.aborted && Date.now() < deadline;
  const verify = id => crypto.subtle.verify("Ed25519", key, signature,
    new TextEncoder().encode(deadline + "|" + page + "|" + id));

  // The trade site renders results asynchronously. Never substitute the
  // first item, click a confirmation, or follow later live-search updates.
  const buttons = row => Array.from(row.querySelectorAll("button")).filter(b =>
    /^(Travel\s+to\s+Hideout|Secure\s+Item)$/i.test(b.innerText.trim()) &&
    !b.matches(":disabled, [aria-disabled=true]") && b.getClientRects().length);
  const rows = () => Array.from(document.querySelectorAll(".resultset .row[data-id]"));
  const checked = new Set();
  async function ready() {
    for (const row of rows()) {
      if (!pending()) return;
      const id = row.dataset.id;
      if (!id || checked.has(id) || buttons(row).length !== 1) continue;
      checked.add(id);
      if (!await verify(id)) continue;
      if (!pending() || document.hidden) return;
      if (!await chrome.runtime.sendMessage({token: request[2], deadline})) return;
      const matches = rows().filter(r => r.dataset.id === id);
      if (!pending() || document.hidden || matches.length !== 1) return;
      const actions = buttons(matches[0]);
      stop();
      if (actions.length === 1) actions[0].click();
      return;
    }
  }
  const observer = new MutationObserver(() => ready().catch(stop));
  if (!pending()) return;
  const timer = setTimeout(stop, deadline - Date.now());
  cancel.signal.addEventListener("abort", () => { observer.disconnect(); clearTimeout(timer); });
  observer.observe(document, { subtree: true, childList: true, attributes: true, characterData: true });
  await ready();
})().catch(() => {}); // The normal trade page stays available for manual travel.
