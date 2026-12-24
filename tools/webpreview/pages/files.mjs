// SPDX-License-Identifier: MIT
//
// Uses Files like a person does: adds photos, papers and tables, sees one refused, says what a file is
// for and follows that, renames, deletes and takes it back, drops a file on the page, looks for one among
// hundreds, and does it with a finger, with the keys and with text of 200 %. It also looks that no picture
// comes from another address and that nothing moves with reduced motion.
//
//	scripts/port-look.sh tip --script files.mjs                          on GitHub
//	node tools/webpreview/pages/files.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something does not work. The preview keeps files only until it is loaded again, so every
// window adds its own and goes from page to page without loading. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");
const axe = readFileSync(require.resolve("axe-core/axe.min.js"), "utf8");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const many = Number(process.env.MANY ?? 300);
const browser = await chromium.launch();
let failed = 0;
const fail = (where, what) => { failed++; console.log("FAIL", where, what); };

const dialog = (page) => page.getByRole("dialog");
const words = (page) => new URL(page.url()).searchParams;
const says = (page) => page.locator("body").innerText();
const button = (at, name) => at.getByRole("button", { name }).first();
const row = (page, name) => page.locator("main [data-row]").filter({ hasText: name }).first();
const calm = async (page) => {
  await page.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), null, { timeout: 60000 });
  await page.waitForTimeout(500);
};
// go leads to an address inside the page, so that the files stay.
const go = async (page, address) => {
  await page.evaluate((to) => { history.pushState(null, "", to); dispatchEvent(new PopStateEvent("popstate")); }, address);
  await calm(page);
};

// photo draws a receipt, so that a preview has something to show.
const photo = async (page, shop, lines, wide = 480, high = 720) => Buffer.from(await page.evaluate(([shop, lines, wide, high]) => {
  const c = Object.assign(document.createElement("canvas"), { width: wide, height: high }), g = c.getContext("2d");
  g.fillStyle = "#6b5a48"; g.fillRect(0, 0, wide, high);
  g.fillStyle = "#fbf9f2"; g.fillRect(wide * 0.12, high * 0.06, wide * 0.76, high * 0.88);
  g.fillStyle = "#222"; g.font = "bold 30px sans-serif"; g.fillText(shop, wide * 0.18, high * 0.15);
  g.font = "22px monospace"; lines.forEach((line, i) => g.fillText(line, wide * 0.18, high * 0.24 + i * 34));
  return c.toDataURL("image/png").split(",")[1];
}, [shop, lines, wide, high]), "base64");
const pdf = Buffer.from("%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[]/Count 0>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n" + "%".repeat(90000));
const csv = Buffer.from("Date,Description,Amount\n" + Array.from({ length: 80 }, (_, i) => `2026-11-${String(1 + (i % 28)).padStart(2, "0")},Shop ${i},-${i}.50`).join("\n"));
const papers = async (page) => [
  { name: "corner-market.png", mimeType: "image/png", buffer: await photo(page, "Corner Market", ["Milk      2.49", "Bread     3.20", "Apples    4.10", "Total     9.79"]) },
  { name: "Portugal beach in the evening with everybody on it.png", mimeType: "image/png", buffer: await photo(page, "Portugal", ["", "Two tickets"], 900, 500) },
  { name: "garage-lease-2026-signed-by-both-parties-final-version.pdf", mimeType: "application/pdf", buffer: pdf },
  { name: "november-statement.csv", mimeType: "text/csv", buffer: csv },
  { name: "washing machine warranty.pdf", mimeType: "application/pdf", buffer: Buffer.concat([pdf, Buffer.from("%2\n")]) },
];

const add = async (page, files) => {
  if (!(await dialog(page).count())) await button(page.locator("main"), "Add files").click();
  await dialog(page).locator("input[type=file]").first().setInputFiles(files);
};
const seed = async (page) => {
  await add(page, await papers(page));
  await page.waitForFunction(() => (document.querySelector("[role=dialog]")?.innerText.match(/Added/g) ?? []).length === 5, null, { timeout: 60000 });
  await button(dialog(page), "Done").click();
  await dialog(page).waitFor({ state: "detached" });
  await calm(page);
};

const open = async (options, address = "/artifacts") => {
  const page = await browser.newPage({ reducedMotion: "reduce", ...options });
  page.setDefaultTimeout(20000);
  page.on("pageerror", (e) => fail("the page", e.message));
  page.on("console", (m) => { if (m.type() === "error") fail("the console", m.text().slice(0, 300)); });
  page.on("request", (r) => { if (!/^(blob|data):/.test(r.url()) && new URL(r.url()).origin !== new URL(url).origin) fail("the network", `asks ${r.url().slice(0, 120)}`); });
  await page.goto(url + address);
  await page.waitForSelector("h1", { timeout: 120000 });
  await calm(page);
  return page;
};

// small are the controls a finger can miss: from their middle it reaches less than 44 pixels.
const small = (page) => page.evaluate(() => {
  const root = document.querySelector("[role=dialog]") ?? document.querySelector("main"), found = {};
  for (const e of root.querySelectorAll("button, input, select, textarea, [role=button], [role=menuitem], [role=combobox], a[href]")) {
    if (!e.checkVisibility({ visibilityProperty: true }) || e.closest("[inert]") || (e.matches("a[href]") && getComputedStyle(e).display === "inline")) continue;
    e.scrollIntoView({ block: "center" });
    const r = e.getBoundingClientRect(), x = r.x + r.width / 2, y = r.y + r.height / 2;
    if (r.width <= 1 || r.height <= 1) continue;
    const mine = (dx, dy) => {
      const hit = document.elementFromPoint(x + dx, y + dy);
      return !!hit && (e.contains(hit) || hit.closest("label")?.control === e || (e.matches('[data-control="title"]') && !!e.closest("[data-row]").contains(hit)));
    };
    const reach = (dx, dy) => { let n = 0; while (n < 60 && mine(dx * (n + 1), dy * (n + 1))) n++; return n; };
    const w = Math.max(Math.round(r.width), reach(-1, 0) + reach(1, 0) + 1), h = Math.max(Math.round(r.height), reach(0, -1) + reach(0, 1) + 1);
    if (w < 43 || h < 43) (found[`${w}x${h}`] ??= []).push((e.getAttribute("aria-label") ?? e.innerText ?? e.name ?? "").trim().slice(0, 30));
  }
  scrollTo(0, 0);
  return Object.entries(found).map(([size, names]) => `${names.length} of ${size}, such as "${names[0]}"`).join("; ");
});

// cut finds what does not fit: something moves sideways, words are cut off, or a word breaks in its middle.
// A file may be called anything, so a long name without spaces may break.
const cut = (page) => page.evaluate(() => {
  const wide = document.documentElement.clientWidth, wrong = [], broken = new Set(), range = document.createRange();
  const over = document.documentElement.scrollWidth - wide;
  if (over > 0) wrong.push(`the page is ${over} pixels too wide`);
  const root = document.querySelector("[role=dialog]") ?? document.body;
  if (root !== document.body && root.scrollWidth > root.clientWidth + 1) wrong.push(`the drawer is ${root.scrollWidth - root.clientWidth} pixels too wide`);
  for (const e of root.querySelectorAll("*")) {
    const own = [...e.childNodes].filter((n) => n.nodeType === Node.TEXT_NODE && n.data.trim()), r = e.getBoundingClientRect(), c = getComputedStyle(e);
    if (!own.length || r.width < 2 || r.height < 2 || c.clipPath !== "none" || !e.checkVisibility({ visibilityProperty: true })) continue;
    if (r.right > wide + 1 || r.left < -1) wrong.push(`"${e.textContent.trim().slice(0, 40)}" leaves the window`);
    if (c.overflowX !== "visible" && e.scrollWidth > e.clientWidth + 1) wrong.push(`"${e.textContent.trim().slice(0, 40)}" is cut off`);
    for (const text of own) for (const word of text.data.matchAll(/[\p{L}\p{N}$.,%]+/gu)) {
      range.setStart(text, word.index);
      range.setEnd(text, word.index + word[0].length);
      if (word[0].length < 20 && new Set([...range.getClientRects()].filter((q) => q.width > 0).map((q) => Math.round(q.top))).size > 1) broken.add(word[0]);
    }
  }
  if (broken.size) wrong.push(`words break in their middle: ${[...broken].slice(0, 6).join(", ")}`);
  return wrong.slice(0, 8).join("; ");
});

const shot = async (page, name, fullPage = true) => { if (dir) await page.screenshot({ path: join(dir, `${name}.png`), fullPage }); };
// judge takes a picture and looks for what is wrong on it.
const judge = async (page, name) => {
  await calm(page);
  await shot(page, name);
  const wrong = [await cut(page)];
  if (!(await page.evaluate(() => !!window.axe))) await page.evaluate(axe);
  const { violations } = await page.evaluate(() => window.axe.run(document, { rules: { "aria-allowed-role": { enabled: false } } }));
  for (const v of violations) wrong.push(`${v.id}: ${v.help}: ${v.nodes[0].html.slice(0, 160)}`);
  if (/web\.[a-z]+\.|%!/.test(await says(page))) wrong.push("a text is not a text");
  for (const what of wrong.filter(Boolean)) fail(name, what);
};
// looks judges the state in the sizes and colours of a desk and a tablet.
const looks = async (page, name) => {
  for (const [width, colorScheme] of [[1280, "light"], [1280, "dark"], [768, "light"]]) {
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme, reducedMotion: "reduce" });
    await judge(page, `${name}-${width}-${colorScheme}`);
  }
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.emulateMedia({ colorScheme: "light", reducedMotion: "reduce" });
};
const step = async (page, name, does) => {
  const start = Date.now();
  let wrong;
  try { wrong = await does(); } catch (e) { wrong = `${String(e).split("\n").slice(0, 3).join(" ")} at ${page.url()}`; }
  if (!wrong) return console.log("ok  ", name, `${Math.round((Date.now() - start) / 1000)} s`);
  fail(name, wrong);
  await shot(page, `failed-${name.replaceAll(/[^a-z0-9]+/gi, "-")}`, false).catch(() => {});
};

const fresh = await open({ viewport: { width: 1280, height: 900 } }, "/artifacts?start=empty");
await step(fresh, "a page without files", async () => {
  await looks(fresh, "0-empty");
  if (await fresh.locator("main [data-row]").count()) return "there are files";
});
await fresh.close();
const desk = await open({ viewport: { width: 1280, height: 900 } });
await step(desk, "the files of the example household", async () => {
  await looks(desk, "1-first");
  if (/artifact/i.test(await says(desk))) return "it says Artifacts";
});
await step(desk, "add five files", async () => {
  await add(desk, await papers(desk));
  await desk.waitForFunction(() => (document.querySelector("[role=dialog]")?.innerText.match(/Added/g) ?? []).length === 5, null, { timeout: 60000 });
  await looks(desk, "2-added");
  await button(dialog(desk), "Done").click();
  await dialog(desk).waitFor({ state: "detached" });
  await looks(desk, "3-list");
});
await step(desk, "a file that is refused says why", async () => {
  await add(desk, [{ name: "page.html", mimeType: "text/html", buffer: Buffer.from("<script>1</script>") }, { name: "nothing.pdf", mimeType: "application/pdf", buffer: Buffer.alloc(0) }]);
  await dialog(desk).getByText("Try again").nth(1).waitFor();
  await judge(desk, "4-refused-1280-light");
  await desk.keyboard.press("Escape");
});
await step(desk, "a picture shows itself", async () => {
  await go(desk, "/artifacts");
  await row(desk, "corner-market").getByRole("link").first().click();
  await dialog(desk).locator("img").first().waitFor();
  const from = await dialog(desk).locator("img").first().evaluate((e) => (e.naturalWidth > 0 ? e.src : "nothing"));
  await looks(desk, "5-picture");
  if (!from.startsWith("blob:")) return `the picture comes from ${from}`;
});
await step(desk, "a table shows its lines", async () => {
  await desk.keyboard.press("Escape");
  await dialog(desk).waitFor({ state: "detached" });
  await row(desk, "november-statement").getByRole("link").first().click();
  await dialog(desk).getByText("Shop 3").first().waitFor();
  await looks(desk, "6-table");
  await desk.keyboard.press("Escape");
});
await step(desk, "say what a file is for, and follow it", async () => {
  await dialog(desk).waitFor({ state: "detached" });
  await row(desk, "corner-market").getByRole("button", { name: "Attach" }).first().click();
  const which = dialog(desk).getByRole("combobox").last();
  await which.click();
  await desk.getByRole("option").first().waitFor();
  await judge(desk, "7-attach-1280-light");
  await desk.getByRole("option").first().click();
  await dialog(desk).getByRole("button", { name: "Attach" }).last().click();
  await dialog(desk).waitFor({ state: "detached" });
  await calm(desk);
  await row(desk, "corner-market").getByRole("link").first().click();
  await dialog(desk).getByText("Used for").waitFor();
  await looks(desk, "8-used");
  await dialog(desk).locator('[data-control="title"]').first().click();
  await desk.waitForURL((at) => at.pathname === "/transactions" && at.searchParams.has("open"));
  await dialog(desk).waitFor();
  await calm(desk);
  await shot(desk, "8-transaction", false);
  if (/no longer exists/.test(await says(desk))) return "the link leads to nothing";
  await desk.goBack();
  await calm(desk);
});
await step(desk, "a file in use names its places before it goes", async () => {
  await go(desk, "/artifacts");
  const used = row(desk, "corner-market");
  await used.locator('[data-control="menu"] button').first().click();
  await desk.getByRole("menuitem", { name: "Delete" }).click();
  await button(dialog(desk), "Delete the file").waitFor();
  await looks(desk, "9-places");
  if (!(await dialog(desk).locator('a[href*="/transactions"]').count())) return "the places are no links";
  await button(dialog(desk), "Delete the file").click();
  await used.waitFor({ state: "detached" });
  await button(desk, "Undo").click();
  await used.waitFor();
  if (await used.getByText("Not used").count()) return "Undo does not bring its place back";
});
await step(desk, "delete, and take it back", async () => {
  await go(desk, "/artifacts");
  const lease = row(desk, "garage-lease");
  await lease.locator('[data-control="menu"] button').first().click();
  await desk.getByRole("menuitem").first().waitFor();
  await shot(desk, "10-menu", false);
  await desk.getByRole("menuitem", { name: "Delete" }).click();
  await lease.waitFor({ state: "detached" });
  await shot(desk, "11-deleted", false);
  await button(desk, "Undo").click();
  await lease.waitFor();
});
await step(desk, "drop a file on the page", async () => {
  const data = await desk.evaluateHandle(() => { const d = new DataTransfer(); d.items.add(new File(["%PDF-1.4\n%%EOF"], "dropped.pdf", { type: "application/pdf" })); return d; });
  await desk.locator("main [data-row]").first().dispatchEvent("dragenter", { dataTransfer: data });
  const place = desk.locator("[data-veil]");
  await place.dispatchEvent("dragover", { dataTransfer: data });
  await shot(desk, "12-dragging", false);
  await place.dispatchEvent("drop", { dataTransfer: data });
  await row(desk, "dropped").waitFor({ timeout: 5000 });
  await judge(desk, "13-dropped-1280-light");
});
await step(desk, "the keys", async () => {
  await go(desk, "/artifacts");
  await desk.locator("h1").focus();
  await desk.keyboard.press("n");
  await dialog(desk).waitFor();
  await desk.keyboard.press("Escape");
  await dialog(desk).waitFor({ state: "detached" });
  await desk.locator('main [data-control="title"]').first().focus();
  await desk.keyboard.press("ArrowDown");
  await desk.keyboard.press("Enter");
  await dialog(desk).waitFor();
  await desk.keyboard.press("Escape");
  await dialog(desk).waitFor({ state: "detached" });
  if (!(await desk.evaluate(() => !!document.activeElement?.closest("[data-row]")))) return "the focus does not come back to the file";
});

const phone = await open({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true });
await step(phone, "a phone with the example household", async () => {
  await judge(phone, "20-phone-start");
  if (await phone.locator("main [data-row]").getByRole("button", { name: "Attach", exact: true }).count()) return "a button takes a line in every row";
});
await step(phone, "a phone offers a photo", async () => {
  await button(phone.locator("main"), "Add files").click();
  await dialog(phone).waitFor();
  await calm(phone);
  await judge(phone, "21-phone-new");
  if (!(await dialog(phone).locator("input[capture]").count())) return "no field takes a photo";
  return small(phone);
});
await step(phone, "a phone with files", async () => {
  await seed(phone);
  await judge(phone, "22-phone-list");
  await shot(phone, "22-phone-first", false);
  return small(phone);
});
const states = { file: "", new: "?open=new" };
await step(phone, "a phone opens a file", async () => {
  await row(phone, "corner-market").getByRole("link").first().tap();
  await dialog(phone).locator("img").first().waitFor();
  states.file = "?open=" + words(phone).get("open");
  await judge(phone, "23-phone-file");
  return small(phone);
});
await step(phone, "a phone says what a file is for", async () => {
  await button(dialog(phone), "Attach").tap();
  await phone.waitForURL((at) => at.searchParams.has("attach"));
  await judge(phone, "24-phone-attach");
  return small(phone);
});
await step(phone, "a phone deletes from the menu", async () => {
  await go(phone, "/artifacts");
  await row(phone, "washing").locator('[data-control="menu"] button').first().tap();
  await phone.getByRole("menuitem").first().waitFor();
  await shot(phone, "25-phone-menu", false);
  const low = await phone.getByRole("menuitem").evaluateAll((all) => all.filter((e) => e.getBoundingClientRect().height < 43.5).map((e) => e.innerText));
  if (low.length) return `too low for a thumb: ${low}`;
  await phone.getByRole("menuitem", { name: "Delete" }).tap();
  await row(phone, "washing").waitFor({ state: "detached" });
  await button(phone, "Undo").tap();
  await row(phone, "washing").waitFor();
});
for (const [name, address] of Object.entries({ list: "", ...states })) {
  await step(phone, `text of 200 percent, ${name}`, async () => {
    await go(phone, "/artifacts" + address);
    await phone.evaluate(() => { document.documentElement.style.fontSize = "200%"; });
    await calm(phone);
    await shot(phone, `26-phone-large-${name}`);
    return cut(phone);
  });
}
await phone.close();

await step(desk, `${many} files`, async () => {
  await go(desk, "/artifacts");
  await add(desk, Array.from({ length: many }, (_, i) => ({ name: `Receipt number ${i + 1}.pdf`, mimeType: "application/pdf", buffer: Buffer.from(`%PDF-1.4\n%${i}\n%%EOF`) })));
  await desk.waitForFunction((n) => (document.querySelector("[role=dialog]")?.innerText.match(/Added/g) ?? []).length === n, many, { timeout: 300000 });
  await desk.keyboard.press("Escape");
  await dialog(desk).waitFor({ state: "detached" });
  await looks(desk, "30-many");
  const start = Date.now();
  await desk.getByRole("searchbox").first().fill(`number ${many}`);
  await row(desk, `number ${many}`).waitFor();
  await desk.waitForFunction(() => document.querySelectorAll("main [data-row]").length === 1);
  const took = Date.now() - start;
  console.log("     the search took", took, "ms");
  await judge(desk, "31-search-1280-light");
  if (took > 2000) return `the search took ${took} ms`;
});

await browser.close();
console.log(failed ? `${failed} things are wrong` : "all good");
process.exit(failed ? 1 : 0);
