// SPDX-License-Identifier: MIT
//
// Proves that every page works without a network once the app is loaded. It loads the app, cuts the
// network, goes to every address of internal/webui/pages.go by the menu and by links, and back again, and
// then changes one thing on each page and takes it back. It writes a table: offline.md in the folder for
// pictures.
//
//	scripts/port-look.sh tip --script offline.mjs                          on GitHub
//	node tools/webpreview/pages/offline.mjs <url> [folder for pictures [address]...]    on a preview that
//	                                                                       runs, all pages or only these
//
// A page fails when it does not open, says that something failed, asks a server for anything, is still
// loading after ten seconds, or does not keep a change or does not take it back. A page that stops
// answering is given up after 40 seconds, and the app is loaded again for the others. Ends with 1 when one
// failed. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const [url = "http://localhost:8090", dir, ...only] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const all = [...readFileSync("internal/webui/pages.go", "utf8").matchAll(/path: "([^"]+)", page:/g)].map(([, path]) => path.replace("{slug}", "side-hustle"));
// Two parts of Debt are pages of their own to a person, and open by a tab.
const tabs = { "/debt?view=loans": "Loans", "/debt?view=credit": "Cards" };
all.push(...Object.keys(tabs));
if (only.length) all.splice(0, all.length, ...all.filter((path) => only.includes(path)));

const browser = await chromium.launch();
let page, heard = [], offline = false, fonts = 0;
// load starts the app as a first visit does, and cuts the network when all has arrived.
const load = async () => {
  if (page) await Promise.race([page.context().close(), new Promise((done) => setTimeout(done, 5000))]);
  offline = false;
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" });
  page = await context.newPage();
  page.setDefaultTimeout(8000);
  let lost = 0; // fonts that were asked for again: the browser says each of them once more in the console
  page.on("pageerror", (e) => heard.push(`the app says: ${e.message.split("\n")[0]}`));
  page.on("console", (m) => {
    if (m.type() !== "error" && !m.text().startsWith("panic:")) return;
    if (/\.woff2$/.test(m.location().url ?? "") && lost > 0) { lost--; return; }
    heard.push(`the console says: ${m.text().split("\n")[0].slice(0, 200)}`);
  });
  page.on("request", (r) => {
    if (!offline || /^(data|blob):/.test(r.url())) return;
    // No page asks for the fonts, the style sheet does. They have a line of their own under the table.
    if (/\.woff2$/.test(r.url())) { fonts++; lost++; return; }
    heard.push(`it asks a server: ${r.method()} ${r.url().slice(0, 160)}`);
  });
  await page.goto(url + "/", { timeout: 120000 });
  await page.waitForSelector("h1", { timeout: 120000 });
  await settled();
  await page.evaluate(() => document.fonts.ready);
  await page.waitForTimeout(3000); // what the first page still fetches belongs to loading the app
  await context.setOffline(true);
  offline = true;
  // Playwright leaves requests to this computer alone in some browsers, so the cut is proved first.
  const cut = await page.evaluate(() => fetch("/index.html?offline", { cache: "no-store" }).then(() => false, () => true));
  if (!cut) { console.log("the network is not cut, so nothing is proved"); process.exit(1); }
  await page.waitForTimeout(100);
  heard = [];
};
// attempt does one thing with a page and notes what went wrong. A page that stops answering would hold up
// everything after it, so the app is loaded again then.
const attempt = async (result, how, does) => {
  let late;
  const stuck = new Promise((done) => { late = setTimeout(done, 40000, "stuck"); });
  const doing = does().catch((e) => { result.wrong.push(`${how}: ${String(e.message ?? e).split("\n")[0]}`); });
  if (await Promise.race([doing, stuck]) === "stuck") {
    result.wrong.push(`${how}: the page stopped answering`);
    await load();
  }
  clearTimeout(late);
};

// settled waits until nothing loads any more, or says so.
const settled = async () => {
  const quiet = await page.waitForFunction(() => document.querySelector("h1") && !document.querySelector('[aria-busy="true"]'), null, { timeout: 10000 }).then(() => true, () => false);
  await page.waitForTimeout(300);
  return quiet ? "" : "it is still loading after ten seconds";
};
const path = () => page.evaluate((known) => location.pathname + (known.includes(location.pathname + location.search) ? location.search : ""), Object.keys(tabs));
const title = () => page.evaluate(() => document.querySelector("h1")?.textContent.trim() ?? "");
// faults are what a page says went wrong, in the words of design.Load, and what was heard since the last
// time.
const faults = async () => {
  const said = await page.evaluate(() => ["This could not be loaded", "There is no page here"].filter((words) => document.body.innerText.includes(words)));
  const out = [...said.map((words) => `it says "${words}"`), ...new Set(heard)];
  heard = [];
  return out;
};

await load();

// links are the pages one can go to from here, except by the menu.
const links = () => page.evaluate(() => [...document.querySelectorAll("a[href]")].filter((a) => !a.closest("nav") && a.checkVisibility() && a.origin === location.origin && !a.target).map((a) => a.pathname));
const results = new Map(all.map((p) => [p, { menu: "", link: "", back: "", change: "", wrong: [] }]));
const roads = new Map(); // address to a page with a link that leads there

const arrive = async (to, result, how) => {
  const slow = await settled();
  if (slow) result.wrong.push(`${how}: ${slow}`);
  if (await path() !== to) { result.wrong.push(`${how}: it leads to ${await path()}`); return false; }
  result.wrong.push(...(await faults()).map((f) => `${how}: ${f}`));
  return true;
};
const goBack = async (from, name, result) => {
  await page.goBack();
  const slow = await settled();
  if (slow || await path() !== from || await title() !== name) result.wrong.push(`back: ${slow || `it leads to ${await path()}, "${await title()}"`}`);
  else result.back = "yes";
  result.wrong.push(...(await faults()).map((f) => `back: ${f}`));
};

const picture = async (to, more = "") => { if (dir) await page.screenshot({ path: join(dir, `${to.slice(1).replaceAll(/[^a-z0-9]+/gi, "-") || "home"}${more}.png`) }); };
// open goes to an address inside the app, as a bookmark in it would.
const open = (to) => page.evaluate((p) => { history.pushState(history.state, "", p); dispatchEvent(new PopStateEvent("popstate", { state: history.state })); }, to);

// 1. By the menu, and back.
for (const [to, result] of results) {
  await attempt(result, "by the menu", async () => {
    const from = await path(), name = await title();
    const entry = page.locator(`nav a[href="${to}"]`).first();
    if (to === from) { result.menu = result.back = "yes"; return; }
    if (!(await entry.count()) || !(await entry.isVisible())) return;
    await entry.click();
    if (await arrive(to, result, "by the menu")) result.menu = "yes";
    await picture(to);
    for (const other of await links()) if (all.includes(other) && other !== to && !roads.has(other)) roads.set(other, to);
    await goBack(from, name, result);
  });
}
// 2. By a link on another page, and back.
for (const [to, from] of roads) {
  const result = results.get(to), how = `by a link on ${from}`;
  await attempt(result, how, async () => {
    await open(from);
    await settled();
    await faults();
    const name = await title();
    const link = page.locator(`a[href^="${to}"]`).and(page.locator(":not(nav a)")).filter({ visible: true });
    for (let i = 0; i < await link.count(); i++) {
      if (new URL(await link.nth(i).evaluate((a) => a.href)).pathname !== to) continue;
      await link.nth(i).click();
      if (await arrive(to, result, how)) result.link = from;
      if (!result.menu) await picture(to);
      await goBack(from, name, result);
      return;
    }
  });
}
// 3. What neither led to is opened by its address.
for (const [to, result] of results) {
  if (result.menu || result.link) continue;
  const how = tabs[to] ? "by its tab" : "by its address";
  await attempt(result, how, async () => {
    await open(tabs[to] ? "/debt" : to);
    if (tabs[to]) {
      await settled();
      await page.getByRole("tab", { name: tabs[to], exact: true }).click();
    }
    if (await arrive(to, result, how)) result.link = tabs[to] ? "tab of /debt" : "address only";
    await picture(to);
  });
}

// 4. One change on each page, taken back with Undo.
const main = () => page.locator("main"), dialog = () => page.getByRole("dialog");
const press = (at, name) => at.getByRole("button", { name }).filter({ visible: true }).first().click();
const menu = async (of, item) => { await press(main(), of); await page.getByRole("menuitem", { name: item }).first().click(); };
// pick takes the first of what a field offers.
const pick = async (field, words = "") => { await field.click(); if (words) await field.fill(words); else await field.press("ArrowDown"); await page.getByRole("option").first().click(); };
// agree answers the question that some pages ask before they do it.
const agree = async (name) => {
  await page.waitForTimeout(500);
  if (await dialog().count()) await dialog().getByRole("button", { name }).last().click();
};
// fill writes something in every field a form needs, and in no other.
const fill = async () => {
  let month = 3; // a second day has to be later than the first
  await dialog().locator("input, textarea").first().waitFor();
  await page.waitForTimeout(300);
  for (const field of await dialog().locator("input[required], input[aria-required=true], textarea[required]").all()) {
    if (!(await field.isVisible()) || await field.inputValue()) continue;
    const { type, role, mode } = await field.evaluate((e) => ({ type: e.type, role: e.getAttribute("role"), mode: e.inputMode }));
    if (type === "radio" || type === "checkbox") continue;
    if (role === "combobox") await pick(field);
    else await field.fill(type === "date" ? `2027-0${month++}-01` : type === "month" ? `2027-0${month++}` : type === "number" || /decimal|numeric/.test(mode) ? "25" : "Without a network");
  }
};
const form = async (name, save) => { await press(main(), name); await fill(); await press(dialog(), save); };
// Each change has what it does and how. A third part counts what shows it, for pages where the words do not
// come back as they were, and a fourth is the address where it is done.
const backs = () => main().getByRole("button", { name: "Put back", exact: true }).or(main().getByRole("link", { name: "Put back", exact: true })).count();
const changes = {
  "/": ["ticks a to-do", () => main().getByRole("checkbox").first().click()],
  "/transactions": ["gives a payment a category", () => press(main(), /^Use /)],
  "/accounts": ["says that a balance is right", async () => { await press(main(), "Update balances"); await press(dialog(), /is still right$/); }],
  "/recurring": ["leaves out a payment", () => menu(/^More for /, "Leave it out this time")],
  "/todo": ["ticks a to-do", () => main().getByRole("checkbox", { name: /^Mark .* as done$/ }).first().click()],
  "/budgets": ["adds a budget", async () => {
    await press(main(), "Add budget");
    // The field is not marked as needed, because a name does as well.
    await pick(dialog().getByRole("combobox").first());
    await fill();
    await press(dialog(), "Save budget");
  }],
  "/goals": ["sets money aside", async () => { await press(main(), "Set aside"); await press(dialog(), /^Set aside/); }],
  "/allocate": ["leaves out an account", async () => {
    const places = main().locator("#all-places");
    if (await places.count()) {
      if (!(await places.evaluate((el) => el.hasAttribute("open")))) await places.locator("summary").first().click();
      await places.getByRole("button", { name: /^More for / }).filter({ visible: true }).first().click();
      await page.getByRole("menuitem", { name: "Leave it out" }).first().click();
      return;
    }
    await menu(/^More for /, "Leave it out");
  }, () => main().evaluate((el) => el.textContent)],
  "/debt": ["adds a loan to the plan", () => press(main(), "Add to plan")],
  "/planning": ["adds a plan", async () => { await open("/planning?view=year&open=new"); await dialog().getByLabel("By how much").first().fill("25"); await fill(); await press(dialog(), "Add plan"); }, undefined, "/planning?view=year"],
  "/events": ["adds an event", () => form("Add event", "Save event")],
  "/investments": ["says that a price is right", async () => { await press(main(), "Update prices"); await press(dialog(), /is still right$/); }],
  "/plan": ["answers a question", () => press(main(), "Yes")],
  "/categories": ["adds a category", () => form("Add category", "Add category")],
  "/rules": ["moves a rule", () => menu(/^More for /, "Move down")],
  "/documents": ["imports a file", async () => {
    await press(main(), "Import a file");
    await dialog().locator("select").first().selectOption({ index: 1 });
    const day = new Date(Date.now() - 9 * 86400000).toISOString().slice(0, 10);
    await dialog().locator("input[type=file]").first().setInputFiles({ name: "offline.csv", mimeType: "text/csv", buffer: Buffer.from(`Date,Description,Amount\n${day},Without a network,-5.50\n`) });
    await page.waitForURL((at) => at.searchParams.has("review"));
    await settled();
    await press(page, /^(Add \d|Finish)/);
  }, async () => (await words()).includes("offline.csv") && !(await page.evaluate(() => new URL(location.href).searchParams.has("review")))],
  "/artifacts": ["deletes a file", async () => { await menu(/^More for /, "Delete"); await agree(/^Delete/); }],
  "/household": ["adds a person", () => form("Add person", "Add person")],
  "/studio": ["copies a tile", async () => {
    await menu(/^More for /, "Make a copy");
    await main().getByRole("button", { name: "Save tile" }).click();
    await page.locator("[data-toast-width]").getByRole("button", { name: "Undo" }).first().waitFor();
    await open("/studio");
    await settled();
  }],
  "/settings": ["adds a rate", async () => {
    await press(main(), "Add rate");
    await pick(dialog().getByRole("combobox").first(), "Swiss");
    await dialog().getByLabel("One of it is worth").fill("1.08");
    await fill();
    await press(dialog(), "Save rate");
  }],
  "/p/side-hustle": ["gives the page another name", async () => {
    await menu(/^More$/, "Page settings");
    await dialog().getByRole("textbox").first().fill("Without a network");
    await press(dialog(), "Save changes");
  }],
  "/notifications": ["dismisses an alert", () => menu(/^More for /, "Dismiss")],
  "/reports": ["saves a report under a name", async () => {
    await press(main(), /^Filters/);
    await dialog().locator("select[id^=filter-]").first().selectOption({ index: 1 });
    await press(dialog(), "Save this view");
    await dialog().locator("#filter-name").fill("Without a network");
    await press(dialog(), /^Save$/);
  }, () => page.getByRole("button", { name: "Forget this view" }).count()],
  "/activity": ["undoes a change of another page", async () => {
    // What the sample household says was done before cannot be undone, so something is done first.
    await open("/todo");
    await settled();
    await changes["/todo"][1]();
    await page.locator("[data-toast-width]").getByRole("button", { name: "Undo" }).first().waitFor();
    await open("/activity");
    await settled();
    await main().locator("[data-row]").getByRole("button", { name: "Undo" }).or(main().locator("[data-row]").getByRole("link", { name: "Undo" })).first().click();
    await press(dialog(), /^Undo (this change|\d+ changes)$/);
    await dialog().waitFor({ state: "detached" });
  }, backs],
  "/debt?view=loans": ["changes the interest of a loan", async () => {
    await press(main(), "Details");
    await press(dialog(), "Edit");
    await dialog().getByLabel("Interest per year").fill("9");
    await press(dialog(), "Save details");
  }, undefined, "/debt?view=loans&account=acct-carloan-marcus"],
  "/duplicates": ["keeps both payments", () => press(main(), /^Keep both/)],
  "/setup": ["starts with an empty household", async () => {
    await press(main(), "Start with your own");
    await page.waitForTimeout(500);
    if (await dialog().count()) await press(dialog(), /^Start/);
  }],
};
const nothing = {
  "/networth": "keeps only how it is looked at", "/health": "nothing to change", "/help": "nothing to change", "/about": "nothing to change", "/plans": "nothing to change",
  "/debt?view=credit": "nothing to change", "/assistant": "changes not tried", "/admin": "needs a server",
};
// How much room is taken grows with every save, so an Undo does not take it back.
const words = async () => (await main().innerText()).replace(/[\d.,]+ [KMG]?B of /g, "some of ");
// steady is what a page says once it says the same twice in a row. Some parts come after the heading.
const steady = async (state) => {
  let was = await state();
  for (let i = 0; i < 20; i++) {
    await page.waitForTimeout(400);
    const now = await state();
    if (now === was && !String(now).split("\n").includes("Loading")) break;
    was = now;
  }
  return was;
};
const same = async (is, state, before) => {
  for (let i = 0; i < 25; i++) {
    if ((await state() === before) === is) return true;
    await page.waitForTimeout(200);
  }
  return false;
};
for (const [to, result] of results) {
  if (!changes[to]) { result.change = nothing[to] ?? "not tried"; continue; }
  const [what, does, state = words, at = to] = changes[to];
  const faulty = result.wrong.length;
  await attempt(result, `it ${what}`, async () => {
    await open(at);
    await settled();
    await faults();
    // The message with Undo comes after everything else in the page.
    const before = await steady(state), undo = page.locator("[data-toast-width], #step").getByRole("button", { name: "Undo", exact: true }).filter({ visible: true }).last();
    try {
      await does();
      await undo.waitFor();
    } catch (e) {
      const seen = await page.evaluate(() => [...(document.querySelector("[role=dialog]") ?? document.querySelector("main")).querySelectorAll("button, input, select, [role=menuitem]")].filter((e) => e.checkVisibility()).slice(0, 14).map((e) => (e.getAttribute("aria-label") || e.labels?.[0]?.innerText || e.innerText).trim().replace(/\s+/g, " ").slice(0, 30)).join(", "));
      await picture(to, "-change");
      throw new Error(`${String(e.message ?? e).split("\n")[0]} It shows: ${seen}`);
    }
    await page.waitForTimeout(200);
    const changed = await same(false, state, before);
    await picture(to, "-change");
    await undo.click();
    const back = await same(true, state, before);
    result.wrong.push(...(await faults()).map((f) => `it ${what}: ${f}`));
    if (!changed) result.wrong.push(`it ${what}: the page stays as it was`);
    if (!back) {
      const now = String(await state()).split("\n"), was = String(before).split("\n");
      result.wrong.push(`it ${what}, and after Undo it differs: "${now.filter((l) => !was.includes(l)).slice(0, 3).join(", ")}" for "${was.filter((l) => !now.includes(l)).slice(0, 3).join(", ")}"`);
    } else if (changed) result.change = `${what}, and takes it back`;
  });
  // A form that stays open keeps the app on its page, so the next page begins with the app loaded again.
  if (result.wrong.length > faulty) await load();
  else await page.keyboard.press("Escape").catch(() => {});
}

// 5. What needs a server or the AI says so in a sentence, and does not only fail.
const sentences = {
  "/admin": [/This app has no server|Sign in to see your server/, async () => {}],
  "/assistant": [/You are offline\.|With an AI service I could\./, async () => {
    const box = page.locator("#question");
    await box.fill("Write a short poem about our kitchen");
    await box.press("Enter");
  }],
};
for (const [to, [says, does]] of Object.entries(sentences)) {
  if (!results.has(to)) continue;
  const result = results.get(to);
  await attempt(result, "without a server", async () => {
    await open(to);
    await settled();
    await does();
    await main().getByText(says).first().waitFor();
    result.change = `${result.change}, and says so`;
    result.wrong.push(...(await faults()).map((f) => `without a server: ${f}`));
  });
  await picture(to, "-server").catch(() => {});
}
const drawn = await page.evaluate(() => [...document.fonts].map((f) => `${f.family.replaceAll('"', "")} ${f.status}`).join(", ")).catch(() => "unknown");

const bad = [...results].filter(([, r]) => r.wrong.length || !(r.menu || r.link));
const table = [
  `# Without a network: ${bad.length ? `${bad.length} of ${all.length} pages have a problem` : `all ${all.length} pages work`}`, "",
  "| Page | Menu | Link from | Back | One change | What is wrong |", "|---|---|---|---|---|---|",
  ...[...results].map(([p, r]) => `| ${p} | ${r.menu || "not in it"} | ${r.link || "none seen"} | ${r.back || (r.menu || !/address|tab/.test(r.link) ? "no" : "not tried")} | ${r.change || "no"} | ${r.wrong.join("; ").replaceAll("|", "/").replaceAll("<", "&lt;") || (r.menu || r.link ? "" : "it was not reached")} |`), "",
  fonts ? `The fonts were asked for again ${fonts} times without a network. At the end: ${drawn}.` : "The fonts were not asked for again.", "",
].join("\n");
console.log(table);
if (dir) writeFileSync(join(dir, "offline.md"), table);
await browser.close();
process.exit(bad.length ? 1 : 0);
