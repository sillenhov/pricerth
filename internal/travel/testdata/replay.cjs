// The Go test provides a fresh extension and synthetic links. All routes
// are intercepted before opening any page, including redirects.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const [profile, extension, ...links] = process.argv.slice(2);

async function replay() {
  const browser = await chromium.launchPersistentContext(profile, {
    executablePath: process.env.PRICERTH_CHROMIUM,
    headless: true,
    args: ["--disable-extensions-except=" + extension, "--load-extension=" + extension],
  });
  try {
    let fixture;
    await browser.route("**/*", route => route.fulfill({ contentType: "text/html", body: fixture }));
    async function check(name, url, ids, expected, options = {}) {
      const row = id => '<div class="row" data-id="' + id + '"><button ' +
        (options.disabled ? 'disabled' : '') + ' onclick="document.body.dataset.hit+=this.parentNode.dataset.id">' +
        (options.label || "Travel to Hideout") + '</button></div>';
      fixture = '<!doctype html><body data-hit=""><div class="resultset"></div><script>' +
        'setTimeout(()=>{document.querySelector(".resultset").innerHTML=' +
        JSON.stringify(ids.map(row).join("")) + '},100)</script></body>';
      const tab = await browser.newPage();
      await tab.goto(url);
      if (options.cancel) await tab.keyboard.press("Escape");
      if (options.hide) await browser.pages()[0].bringToFront();
      await tab.locator(".row").first().waitFor();
      if (expected) await tab.locator('body[data-hit="' + expected + '"]').waitFor({timeout: 2000});
      await tab.waitForTimeout(150);
      assert.equal(await tab.locator("body").getAttribute("data-hit"), expected, name);
      await tab.close();
    }
    await check("exact item", links[0], ["similar", "item0"], "item0");
    await check("replay", links[0], ["item0"], "");
    await check("ordinary search", links[1].split("#")[0], ["item1"], "");
    await check("different listing", links[2], ["similar"], "");
    await check("changed search", links[3].replace("ask=5", "ask=6"), ["item3"], "");
    await check("duplicate", links[4], ["item4","item4"], "");
    await check("sold", links[5], ["item5"], "", { disabled: true });
    await check("confirmation", links[6], ["item6"], "", { label: "Teleport anyway?" });
    await check("interrupted", links[7], ["item7"], "", { cancel: true });
    await check("background", links[8], ["item8"], "", { hide: true });
    await check("alternate label", links[9], ["item9"], "item9", { label: "Secure Item" });
  } finally {
    await browser.close();
  }
}

replay().catch(error => { console.error(error); process.exitCode = 1; });
