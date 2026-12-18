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
      const row = id => '<div class="row" data-id="' + id + '"><div class="right"><div class="details">' +
        (id === options.gone ? 'Item is in demand<br>Item no longer available' :
          '<div class="btns"><div class="btn-group"><button class="btn btn-xs btn-default direct-btn" ' +
          (options.disabled ? 'disabled' : '') + ' onclick="document.body.dataset.hit+=this.closest(\'.row\').dataset.id">' +
          (options.label || "Travel to Hideout") + '</button></div></div>') +
        '</div></div></div>';
      fixture = '<!doctype html><body data-hit=""><div class="resultset"></div><script>' +
        'setTimeout(()=>{document.querySelector(".resultset").innerHTML=' +
        JSON.stringify(ids.length ? ids.map(row).join("") : "No results found") + '},100)</script></body>';
      const tab = await browser.newPage();
      await tab.goto(url);
      if (options.cancel) await tab.keyboard.press("Escape");
      if (options.hide) await browser.pages()[0].bringToFront();
      if (ids.length) await tab.locator(".row").first().waitFor();
      if (options.enable) {
        await tab.waitForTimeout(100);
        await tab.locator(".row button").evaluate(b => { b.disabled = false; });
      }
      if (expected) await tab.locator('body[data-hit="' + expected + '"]').waitFor({timeout: 2000});
      await tab.waitForTimeout(150);
      assert.equal(await tab.locator("body").getAttribute("data-hit"), expected, name);
      const notice = tab.locator('[role=status]');
      if (!url.includes("#pricerth=")) assert.equal(await notice.count(), 0, name);
      if (options.missing) {
        await tab.getByText("Try the next ranked item").waitFor({ timeout: 3000 });
        await tab.locator(".resultset").evaluate((root, html) => { root.innerHTML = html; }, row(options.missing));
        await tab.waitForTimeout(100);
        assert.equal(await tab.locator("body").getAttribute("data-hit"), "", name);
      }
      if (options.message) assert.match(await notice.innerText(), options.message, name);
      if (expected) {
        assert.match(await notice.innerText(), /Travel requested/, name);
        assert.equal(await tab.locator(".row[style*=outline]").getAttribute("data-id"), expected, name);
      }
      await tab.close();
    }
    await check("exact item", links[0], ["similar", "item0"], "item0");
    await check("replay", links[0], ["item0"], "", { message: /already used/ });
    await check("ordinary search", links[1].split("#")[0], ["item1"], "");
    await check("different listing", links[2], ["similar"], "");
    await check("changed search", links[3].replace("ask=5", "ask=6"), ["item3"], "");
    await check("duplicate", links[4], ["item4","item4"], "");
    await check("disabled", links[5], ["item5"], "", { disabled: true });
    await check("confirmation", links[6], ["item6"], "", { label: "Teleport anyway?" });
    await check("interrupted", links[7], ["item7"], "", { cancel: true, message: /cancelled/ });
    await check("background", links[8], ["item8"], "", { hide: true });
    await check("different action", links[9], ["item9"], "", { label: "Secure Item" });
    await check("late button", links[10], ["item10"], "item10", { disabled: true, enable: true });
    await check("expired", links[11], ["item11"], "", { message: /expired/ });
    await check("already taken", links[12], ["similar", "item12"], "", { gone: "item12", message: /no longer available/ });
    await check("missing from first page", links[13], ["similar"], "", { missing: "item13" });
    await check("no results", links[14], [], "", { missing: "item14" });
  } finally {
    await browser.close();
  }
}

replay().catch(error => { console.error(error); process.exitCode = 1; });
