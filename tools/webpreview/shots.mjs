// Takes pictures of pages for "go run ./tools/webpreview -shots". Needs the packages of e2e.
import { createRequire } from "node:module";
import { mkdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");
const axe = readFileSync(require.resolve("axe-core/axe.min.js"), "utf8");

const [url, dir, ...paths] = process.argv.slice(2);
mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
let failures = 0;
const fail = (where, what) => { failures++; console.log(`${where}: ${what}`); };

for (const path of paths) {
  for (const width of [360, 768, 1280]) {
    for (const colorScheme of ["light", "dark"]) {
      const name = `${path.replace(/^\//, "").replace(/[^a-z0-9]+/gi, "-") || "home"}-${width}-${colorScheme}`;
      const page = await browser.newPage({ viewport: { width, height: width < 600 ? 740 : 900 }, colorScheme, reducedMotion: "reduce" });
      page.on("console", (m) => { if (m.type() === "error") fail(name, m.text()); });
      page.on("pageerror", (e) => fail(name, e.message));
      await page.goto(url + path);
      await page.waitForSelector("h1", { timeout: 60000 }).catch(() => fail(name, "no heading appeared"));
      await page.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), null, { timeout: 10000 }).catch(() => fail(name, "still loading after 10 seconds"));
      await page.evaluate(() => document.fonts.ready);
      const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
      if (wide > 0) fail(name, `the page is ${wide} pixels wider than the screen`);
      await page.evaluate(axe);
      // widgets.Drawer is an <aside role="dialog">: monstercameron/GoWebFrameWidgets#192.
      const { violations } = await page.evaluate(() => window.axe.run({ exclude: ["aside[role=dialog]"] }, { runOnly: ["aria-allowed-role"] })
        .then(async (role) => ({ violations: [...role.violations, ...(await window.axe.run(document, { rules: { "aria-allowed-role": { enabled: false } } })).violations] })));
      for (const v of violations) fail(name, `${v.id}: ${v.help} (${v.nodes.length}) ${v.nodes[0].html.slice(0, 160)}`);
      await page.screenshot({ path: join(dir, name + ".png"), fullPage: true });
      await page.close();
    }
  }
}
await browser.close();
console.log(failures ? `${failures} problems` : "no problems");
process.exit(failures ? 1 : 0);
