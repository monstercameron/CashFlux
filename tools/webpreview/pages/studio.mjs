// SPDX-License-Identifier: MIT
//
// Uses Studio like somebody who has never built anything: finds a finished tile, changes it, sees the
// real result before it is saved, saves it, takes it back. Then figures, workflows and pages, on a phone, a
// tablet and a computer, light and dark, by finger and by keyboard, with letters of twice the size.
//
//	scripts/port-look.sh tip --script studio.mjs                          on GitHub
//	node tools/webpreview/pages/studio.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something does not do what it should. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");
const axe = readFileSync(require.resolve("axe-core/axe.min.js"), "utf8");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
let failed = 0;

const settled = async (page) => {
  await page.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), null, { timeout: 60000 });
  await page.evaluate(() => document.fonts.ready);
  await page.waitForTimeout(700);
};
const open = async (width, height, { scheme = "light", motion = false, address = "/about" } = {}) => {
  const touch = width < 1000;
  const page = await browser.newPage({ viewport: { width, height }, hasTouch: touch, isMobile: touch, colorScheme: scheme, reducedMotion: motion ? "no-preference" : "reduce" });
  page.errors = [];
  page.on("console", (m) => { if (m.type() === "error") page.errors.push(m.text()); });
  page.on("pageerror", (e) => page.errors.push(e.message));
  await page.goto(url + address);
  await page.waitForSelector("h1", { timeout: 120000 });
  await settled(page);
  return page;
};
const press = (page, button) => (page.viewportSize().width < 1000 ? button.tap() : button.click());
const step = async (page, name, does) => {
  let wrong;
  try {
    wrong = await does();
    if (!wrong && page.errors.length) wrong = `the console says ${page.errors[0].slice(0, 200)}`;
  } catch (e) { wrong = String(e).split("\n")[0]; }
  page.errors.length = 0;
  if (wrong) failed++;
  console.log(wrong ? "FAIL" : "ok  ", name, wrong || "");
  if (dir && wrong) await page.screenshot({ path: join(dir, `wrong-${name.replaceAll(/[^a-z0-9]+/gi, "-")}.png`) });
};
const snap = async (page, name) => { if (dir) await page.screenshot({ path: join(dir, `${name}.png`) }); };
// tall is a picture of the whole page, with the window as high as the page and back again.
const tall = async (page, name) => {
  if (!dir) return;
  const size = page.viewportSize();
  await page.setViewportSize({ width: size.width, height: await page.evaluate(() => Math.min(document.documentElement.scrollHeight, 9000)) });
  await page.waitForTimeout(600);
  await snap(page, name);
  await page.setViewportSize(size);
  await page.waitForTimeout(300);
};
const until = async (what, get, want) => {
  let got;
  for (const end = Date.now() + 15000; Date.now() < end;) {
    got = await get().catch(() => undefined);
    if (got === want) return;
    await new Promise((done) => setTimeout(done, 100));
  }
  throw new Error(`${what} is "${got}" and not "${want}"`);
};
const main = (page) => page.locator("main").innerText();
const dialog = (page) => page.getByRole("dialog");
const undo = (page) => press(page, page.getByRole("button", { name: "Undo" }).last());
const go = async (page, address) => { await page.goto(url + address); await page.waitForSelector("h1", { timeout: 120000 }); await settled(page); };
// tiles is how many tiles the page says the household has made.
const tiles = async (page) => Number((await main(page)).match(/You have made (\d+) tiles?/)?.[1]);

// misfits are words that are cut off, leave the window or lie on other words, in the open sheet or on
// the page. Words that scroll inside a box of their own may leave the window.
const misfits = (page) => page.evaluate(() => {
  const wrong = [], wide = document.documentElement.clientWidth;
  const over = document.documentElement.scrollWidth - wide;
  if (over > 0) wrong.push(`the page is ${over} pixels too wide`);
  const root = document.querySelector("[role=dialog]") ?? document.querySelector("main");
  const seen = (e) => {
    if (!e.checkVisibility({ checkOpacity: true, checkVisibilityCSS: true, contentVisibilityAuto: true })) return false;
    for (let at = e; at && at !== document.body; at = at.parentElement) {
      const r = at.getBoundingClientRect();
      if ((r.width <= 2 && r.height <= 2) || getComputedStyle(at).clipPath !== "none") return false;
    }
    return true;
  };
  const scrolls = (e) => { for (let at = e; at && at !== root; at = at.parentElement) if (/auto|scroll/.test(getComputedStyle(at).overflowX) && at.scrollWidth > at.clientWidth + 1) return true; return false; };
  // A tile shows on a phone only what fits. The rest lies beside it, where nobody sees it.
  const beside = (e, r) => {
    for (let at = e; at && at !== root; at = at.parentElement) {
      if (!/clip|hidden/.test(getComputedStyle(at).overflowX)) continue;
      const box = at.getBoundingClientRect();
      if (r.left >= box.right - 1 || r.right <= box.left + 1) return true;
    }
    return false;
  };
  const words = [];
  const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  while (walk.nextNode()) {
    const node = walk.currentNode, e = node.parentElement, text = node.data.trim().slice(0, 40);
    if (!text || !seen(e) || scrolls(e)) continue;
    const range = document.createRange();
    range.selectNodeContents(node);
    // A line box is higher than its letters.
    for (const r of range.getClientRects()) {
      if (r.width < 2 || r.height < 2 || beside(e, r)) continue;
      if (r.right > wide + 1 || r.left < -1) wrong.push(`"${text}" leaves the window`);
      words.push({ node, text, left: r.left, right: r.right, top: r.top + r.height * 0.25, bottom: r.bottom - r.height * 0.2 });
    }
    if (getComputedStyle(e).overflowX !== "visible" && e.scrollWidth > e.clientWidth + 1) wrong.push(`"${text}" is cut off`);
  }
  for (let i = 0; i < words.length; i++) {
    for (let j = i + 1; j < words.length; j++) {
      const a = words[i], b = words[j];
      if (a.node !== b.node && Math.min(a.right, b.right) - Math.max(a.left, b.left) > 1 && Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top) > 1) wrong.push(`"${a.text}" lies on "${b.text}"`);
    }
  }
  return [...new Set(wrong)].slice(0, 6).join("; ");
});

// broken are words that go over two lines, and labels of a chart that leave its picture.
const broken = (page) => page.evaluate(() => {
  const wrong = [], root = document.querySelector("[role=dialog]") ?? document.querySelector("main");
  const walk = document.createTreeWalker(root, NodeFilter.SHOW_TEXT), range = document.createRange();
  while (walk.nextNode()) {
    const node = walk.currentNode;
    if (!node.parentElement.checkVisibility() || node.parentElement.closest("svg, code")) continue;
    for (const { 0: word, index } of node.data.matchAll(/[\p{L}\p{N}]+/gu)) {
      range.setStart(node, index);
      range.setEnd(node, index + word.length);
      const lines = new Set([...range.getClientRects()].filter((r) => r.width > 1).map((r) => Math.round(r.top)));
      if (lines.size > 1) wrong.push(`"${word}" goes over ${lines.size} lines`);
    }
  }
  for (const label of root.querySelectorAll("svg text")) {
    const at = label.getBoundingClientRect(), picture = label.ownerSVGElement.getBoundingClientRect();
    if (at.width && (at.left < picture.left - 0.5 || at.right > picture.right + 0.5)) wrong.push(`the label "${label.textContent}" leaves its picture`);
  }
  return [...new Set(wrong)].slice(0, 6).join("; ");
});

// tooSmall are the controls a finger can miss: from their middle it reaches less than 44 pixels. What
// enlarges a control without being seen counts, and so does the label of a field.
const tooSmall = (page) => page.evaluate(() => {
  const root = document.querySelector("[role=dialog]") ?? document.querySelector("main") ?? document.body;
  if (!matchMedia("(pointer: coarse)").matches) return "this is no touch screen";
  const found = {};
  for (const e of root.querySelectorAll("button, input, select, textarea, summary, [role=switch], [role=button], [role=menuitem], [role=menuitemradio], [role=combobox], a[href]")) {
    if (!e.checkVisibility({ visibilityProperty: true }) || e.closest("[inert]")) continue;
    // A link in a row leads where the row does, so the row is its place for a finger. A link in a
    // sentence has the height of the line.
    if (e.matches('a[href]') && getComputedStyle(e).display === "inline") continue;
    e.scrollIntoView({ block: "center" });
    const r = e.getBoundingClientRect(), x = r.x + r.width / 2, y = r.y + r.height / 2;
    if (r.width <= 1 || r.height <= 1) continue;
    const mine = (dx, dy) => {
      const hit = document.elementFromPoint(x + dx, y + dy);
      if (!hit) return false;
      return e === hit || e.contains(hit) || hit.closest("label")?.control === e || (e.matches('[data-control="title"]') && !!e.closest("[data-row]").contains(hit));
    };
    const reach = (dx, dy) => { let n = 0; while (n < 60 && mine(dx * (n + 1), dy * (n + 1))) n++; return n; };
    const w = Math.max(Math.round(r.width), reach(-1, 0) + reach(1, 0) + 1), h = Math.max(Math.round(r.height), reach(0, -1) + reach(0, 1) + 1);
    if (w >= 43 && h >= 43) continue; // half pixels at both edges
    (found[`${w}x${h}`] ??= []).push((e.getAttribute("aria-label") ?? e.innerText ?? e.name ?? "").trim().slice(0, 30));
  }
  scrollTo(0, 0);
  return Object.entries(found).map(([size, names]) => `${names.length} of ${size}, such as "${names[0]}"`).join("; ");
});

const rules = async (page) => {
  await page.evaluate(axe);
  const { violations } = await page.evaluate(() => window.axe.run());
  if (violations.length) return violations.map((v) => `${v.id}: ${v.nodes[0].html.slice(0, 160)}`).join("; ");
};

// Each part has a browser window of its own, so three of them go side by side. What is measured in
// milliseconds goes alone, afterwards.
const parts = [];
const together = async () => {
  await Promise.all([1, 2, 3].map(async () => { while (parts.length) await parts.shift()(); }));
};

const views = [
  { name: "tiles", address: "/studio", says: ["Start from a finished tile", "Change and keep it", "A tile is one thing to look at"] },
  { name: "figures", address: "/studio?view=figures", says: ["Look up any figure", "what it leaves out"] },
  { name: "pages", address: "/studio?view=pages", says: ["Put the tiles for one subject"] },
  { name: "workflows", address: "/studio?view=workflows", says: ["Start from a finished workflow", "What it would do now", "Change and keep it"] },
  { name: "workflows-to-start-with", address: "/studio?view=workflows&open=new", says: ["Ready to use", "Start empty"] },
  { name: "new-workflow", address: "/studio?view=workflows&open=new&from=big-charge-review", says: ["Save workflow", "Only if", "Tried on"] },
  { name: "all-to-start-with", address: "/studio?open=new", says: ["Ready to use", "Start with"] },
  { name: "one-figure", address: "/studio?view=figures&open=safe_to_spend", says: ["What it counts", "Add a tile with it"] },
  { name: "own-figure", address: "/studio?view=figures&open=new&figure=income", says: ["Now it is", "What it counts"] },
  { name: "new-page", address: "/studio?view=pages&open=new", says: ["Sentence at the top"] },
  { name: "on-a-page", address: "/p/side-hustle", says: ["Side hustle", "Savings rate", "Open reports"] },
  { name: "maker", address: "/studio?edit=new&from=daily", says: ["Save tile", "Show it on"] },
  { name: "steps", address: "/studio?edit=new&from=largest&as=steps", says: ["Step 1", "Step 2", "They run from top to bottom", "Add step"] },
];
for (const [width, height] of [[360, 740], [768, 1024], [1280, 900]]) {
  for (const scheme of ["light", "dark"]) parts.push(async () => {
    const page = await open(width, height, { scheme, address: "/studio" });
    for (const view of views) {
      const at = `${width} ${scheme} ${view.name}:`;
      await step(page, `${at} says what it is for`, async () => {
        await go(page, view.address);
        const text = await page.evaluate(() => document.body.innerText);
        if (/being rebuilt|records are made up/.test(text)) return "this is not the page on real records";
        if (text.includes("**")) return "a note shows its marks";
        if (view.name === "tiles" && text.includes("Nothing to show yet")) return "a tile of the example household is empty";
        return view.says.filter((want) => !text.includes(want)).map((want) => `it does not say "${want}"`).join("; ");
      });
      await step(page, `${at} the words fit`, () => misfits(page));
      await step(page, `${at} words and labels are whole`, () => broken(page));
      if (width < 1000) await step(page, `${at} a finger can hit everything`, () => tooSmall(page));
      await step(page, `${at} rules of accessibility`, () => rules(page));
      await tall(page, `${view.name}-${width}-${scheme}`);
    }
    await page.close();
  });
}

for (const [name, width, size] of [["320 wide", 320, "100%"], ["letters of 200 %", 360, "200%"]]) parts.push(async () => {
  const page = await open(width, 640, { address: "/studio" });
  for (const view of views) {
    await step(page, `${name}: ${view.name} fits`, async () => {
      await go(page, view.address);
      await page.evaluate((s) => { document.documentElement.style.fontSize = s; }, size);
      await page.waitForTimeout(500);
      return misfits(page);
    });
    await tall(page, `${view.name}-${width}-${size.replace("%", "")}`);
  }
  await page.close();
});

// From a finished tile to one's own and back, by finger and by mouse.
for (const [name, width, height] of [["touch", 360, 740], ["mouse", 1280, 900]]) parts.push(async () => {
  const page = await open(width, height, { address: "/studio" });
  const before = await tiles(page);
  await step(page, `${name}: look at the finished tiles`, async () => {
    for (const tile of ["In and out this month", "Largest payments this month", "Kept of what came in"]) {
      await press(page, page.getByRole("button", { name: tile, exact: true }));
      await page.getByRole("link", { name: `Change and keep it: ${tile}` }).waitFor();
      await snap(page, `finished-${tile.split(" ")[0].toLowerCase()}-${width}`);
    }
  });
  await step(page, `${name}: change one, and see the real result before it is saved`, async () => {
    await press(page, page.getByRole("button", { name: "Left to spend each day", exact: true }));
    const shown = (await page.getByText("a day until the end of the month").first().innerText()).match(/[$€£][\d,.]+/)?.[0];
    if (!shown) return "the finished tile has no figure";
    await press(page, page.getByRole("link", { name: "Change and keep it: Left to spend each day" }));
    const title = page.getByLabel("Title", { exact: false }).first();
    await title.waitFor();
    await settled(page);
    await title.fill("Money for each day");
    await page.getByLabel("Line below").first().fill("a day, for {{days_left}} more days");
    if (width < 768) await press(page, page.getByRole("button", { name: "Preview", exact: true }));
    await page.getByText(/a day, for \d+ more days/).first().waitFor();
    const now = await main(page);
    if (!now.includes(shown)) return `the form does not show ${shown}`;
    if (!now.includes("What it counts")) return "it does not say what it counts";
    await tall(page, `changed-${width}`);
    if (width < 768) await press(page, page.getByRole("button", { name: "Settings", exact: true }));
  });
  await step(page, `${name}: save it, and take it back`, async () => {
    await press(page, page.getByRole("button", { name: "Save tile" }));
    await until("the number of tiles", () => tiles(page), before + 1);
    if (!(await main(page)).includes("Money for each day")) return "the new tile is not in the list";
    await undo(page);
    await until("the number of tiles after Undo", () => tiles(page), before);
  });
  await step(page, `${name}: each step of a tile says what comes out of it`, async () => {
    await go(page, "/studio?edit=new&from=steps");
    await page.getByText(/^Gives [\d,]+ rows?\.$/).first().waitFor();
    await press(page, page.getByRole("button", { name: "Add step" }));
    await page.getByText("Step 3", { exact: true }).first().waitFor();
    await page.getByText("Choose what is missing to see what comes out.").first().waitFor();
    await page.getByText("Waits for the step it starts from.").first().waitFor();
    await tall(page, `more-steps-${width}`);
    // The new step stands before the one that shows the result, and can go down and up.
    const order = async () => (await main(page)).match(/Keeps the rows that fit|Draws the result/g)?.join();
    const before = await order();
    if (before !== "Keeps the rows that fit,Draws the result") return `the new step stands in the wrong place: ${before}`;
    await press(page, page.getByRole("button", { name: "Move line 2 down" }));
    await until("the order of the steps", order, "Draws the result,Keeps the rows that fit");
    if (width >= 1000) {
      await page.keyboard.press("Control+z");
      await until("the order after Ctrl+Z", order, before);
    } else await press(page, page.getByRole("button", { name: "Undo", exact: true }).first());
    await press(page, page.getByRole("button", { name: "Undo", exact: true }).first());
    await until("how many steps there are", () => page.getByText("Step 3", { exact: true }).count(), 0);
  });
  await step(page, `${name}: typing in the search of figures`, async () => {
    await go(page, "/studio?view=figures");
    await page.getByRole("searchbox").first().fill("net worth");
    await until("the address", async () => new URL(page.url()).searchParams.get("q"), "net worth");
    await settled(page);
    await press(page, page.locator("main").getByRole("link", { name: "Net worth", exact: true }).first());
    await dialog(page).waitFor();
    await page.keyboard.press("Escape");
    await dialog(page).waitFor({ state: "hidden" });
    if (new URL(page.url()).searchParams.get("q") !== "net worth") return "closing a figure forgets the search";
  });
  await step(page, `${name}: add a page, and take it back`, async () => {
    await go(page, "/studio?view=pages&open=new");
    await dialog(page).getByLabel("Name").fill("Garden plans");
    await press(page, dialog(page).getByRole("button", { name: "Save and add tiles" }));
    await until("the address", async () => new URL(page.url()).pathname, "/p/garden-plans");
    await undo(page);
    await go(page, "/studio?view=pages");
    if ((await main(page)).includes("Garden plans")) return "the page is still there after Undo";
  });
  await page.close();
});

// A workflow from its form to its history, by finger, with large letters and by mouse. A reload forgets
// what was made, so it stays on one page.
for (const [name, width, height, size] of [["touch", 360, 740, "100%"], ["letters of 200 %", 360, 740, "200%"], ["mouse", 1280, 900, "100%"]]) parts.push(async () => {
  const page = await open(width, height, { address: "/workflows" }), shot = `${width}-${size.replace("%", "")}`;
  const larger = () => page.evaluate((s) => { document.documentElement.style.fontSize = s; }, size);
  const looks = async (what) => {
    await settled(page);
    await tall(page, `flow-${what}-${shot}`);
    return (await misfits(page)) || (await rules(page)) || undefined;
  };
  const flow = page.getByRole("switch", { name: "Water the plants is on" }), off = page.getByRole("link", { name: "Look and turn on: Water the plants" });
  const says = (text) => dialog(page).getByText(text).first().waitFor({ timeout: 15000 });
  await step(page, `${name}: the old address of the workflows`, async () => {
    const { pathname, search } = new URL(page.url());
    if (pathname + search !== "/studio?view=workflows") return `it leads to ${pathname}${search}`;
    const text = await main(page);
    if (!text.includes("Start from a finished workflow")) return "the workflows are not there";
    if (text.includes("Give the workflow a name")) return "a finished workflow does not say what it would do";
  });
  await step(page, `${name}: make a workflow, and see before what it would do`, async () => {
    await go(page, "/studio?view=workflows&open=new&from=empty");
    await larger();
    await dialog(page).getByLabel("Name").fill("Water the plants");
    await dialog(page).getByLabel(/^To-do/).fill("Water them");
    await says(/it would do this now: .*Water them/);
    const wrong = await looks("form");
    await press(page, dialog(page).getByRole("button", { name: "Save workflow" }));
    await dialog(page).waitFor({ state: "hidden" });
    await flow.waitFor();
    return wrong;
  });
  await step(page, `${name}: turn it off, and read what it does before it is on again`, async () => {
    await press(page, flow);
    await off.waitFor();
    const list = await looks("list");
    await press(page, off);
    await says(/Once it is on, it does what stands below/);
    await says(/Water them/);
    const wrong = await looks("off");
    await press(page, dialog(page).getByRole("button", { name: "Turn on", exact: true }));
    await says("Water the plants is on.");
    return list || wrong;
  });
  await step(page, `${name}: run it, and see that it did`, async () => {
    await press(page, dialog(page).getByRole("button", { name: "Run now" }));
    await says("What it did last");
    return looks("ran");
  });
  await step(page, `${name}: delete it, and take that back`, async () => {
    await press(page, dialog(page).getByRole("button", { name: "More" }));
    await press(page, page.getByRole("menuitem", { name: "Delete" }));
    await dialog(page).waitFor({ state: "hidden" });
    await until("how many there are after deleting it", () => flow.count(), 0);
    await undo(page);
    await flow.waitFor();
    if (!(await main(page)).includes("What they did")) return "the history is not there";
    return looks("history");
  });
  await step(page, `${name}: one on a schedule names its first day before it is on`, async () => {
    await go(page, "/studio?view=workflows&open=new&from=monthly-reconciliation");
    await larger();
    await press(page, dialog(page).getByRole("button", { name: "Save workflow" }));
    await dialog(page).waitFor({ state: "hidden" });
    await press(page, page.getByRole("switch", { name: "Tidy up every month is on" }));
    await press(page, page.getByRole("link", { name: "Look and turn on: Tidy up every month" }));
    await says(/Its first day would be: .+\./);
    const day = (await dialog(page).innerText()).match(/Its first day would be: (.+?)\./)[1], wrong = await looks("first-day");
    await press(page, dialog(page).getByRole("button", { name: "Turn on", exact: true }));
    await says(`Next: ${day}.`);
    return wrong;
  });
  await page.close();
});

// The wall: a tile opens wherever it is pressed, and people find one again.
for (const [name, width, height] of [["touch", 360, 740], ["mouse", 1280, 900]]) parts.push(async () => {
  const page = await open(width, height, { address: "/studio" });
  await step(page, `${name}: press a tile on the wall, and come back to it`, async () => {
    const tile = page.locator("[data-tile]").filter({ hasText: "Net worth" }).first();
    await tile.scrollIntoViewIfNeeded();
    await settled(page);
    // Its last line, away from the name. The space below a tile is not the tile.
    const box = await tile.locator("[data-opens]").boundingBox(), at = [box.x + box.width / 2, box.y + box.height - 6];
    await (width < 1000 ? page.touchscreen.tap(...at) : page.mouse.click(...at));
    await until("whether the tile is open", async () => new URL(page.url()).searchParams.has("edit"), true);
    await page.goBack();
    await page.getByText("Start from a finished tile").waitFor();
  });
  await step(page, `${name}: the wall comes first, and is as wide as the page`, async () => {
    await go(page, "/studio");
    return page.evaluate(() => {
      const tile = document.querySelector("[data-tile]"), main = document.querySelector("main");
      const samples = [...main.querySelectorAll("h2")].find((h) => h.innerText === "Start from a finished tile");
      if (samples.getBoundingClientRect().top < tile.getBoundingClientRect().top) return "the finished tiles stand above the wall";
      const right = (e) => Math.round(e.getBoundingClientRect().right), edge = right(main.querySelector('[role="tablist"]'));
      const chain = [];
      for (let e = tile.closest("ul"); e && e !== main; e = e.parentElement) chain.push(`${e.tagName} ${e.className} ends at ${right(e)}`);
      if (Math.abs(right(tile.closest("ul")) - edge) > 1) return `the board does not end at ${edge}: ${chain.join(" < ")}`;
    });
  });
  await step(page, `${name}: find a tile by its name, open it, and be back at what was found`, async () => {
    await go(page, "/studio");
    const all = await page.locator("[data-tile]").count();
    await page.getByRole("searchbox").first().fill("shop");
    await until("the address", async () => new URL(page.url()).searchParams.get("q"), "shop");
    await settled(page);
    const found = await page.locator("[data-tile]").count();
    if (!found || found >= all) return `${found} of ${all} tiles are called shop`;
    await snap(page, `found-${width}`);
    await go(page, "/studio?kind=chart");
    const charts = await page.locator("[data-tile]").count();
    if (!charts || charts >= all) return `${charts} of ${all} tiles are charts`;
  });
  await step(page, `${name}: a list of names, which the device remembers`, async () => {
    await go(page, "/studio");
    await press(page, page.getByRole("button", { name: "List", exact: true }));
    await until("how many tiles are drawn", () => page.locator("[data-tile]").count(), 0);
    await settled(page);
    await tall(page, `list-${width}`);
    await go(page, "/studio");
    if (await page.locator("[data-tile]").count()) return "the choice is forgotten";
    await press(page, page.getByRole("button", { name: "Wall", exact: true }));
    await page.locator("[data-tile]").first().waitFor();
  });
  await page.close();
});

await together();

// How soon the wall is there, coming from another page, so that loading the app does not count, and
// whether the page ever stands still while somebody looks through it.
for (const [name, width, height] of [["phone", 360, 740], ["computer", 1280, 900]]) {
  const page = await open(width, height, { address: "/help", motion: true });
  await step(page, `speed, ${name}: the first tiles within 300 ms, no pause over 100 ms`, async () => {
    // The link of the menu, because any other one would load the app again. On a phone the menu opens first.
    const way = page.locator('a[href="/studio"]:visible').first();
    if (!(await way.count())) await press(page, page.locator("body *:not(main *)").getByRole("button", { name: "More", exact: true }).last());
    await way.waitFor();
    await settled(page);
    const took = await page.evaluate(() => new Promise((done) => {
      window.pauses = [];
      new PerformanceObserver((list) => { for (const e of list.getEntries()) window.pauses.push(Math.round(e.duration)); }).observe({ type: "longtask" });
      const link = [...document.querySelectorAll('a[href="/studio"]')].find((a) => a.checkVisibility()), from = performance.now();
      const drawn = () => [...document.querySelectorAll("[data-tile]")].some((tile) => tile.innerText.length > (tile.querySelector("h2, h3")?.innerText.length ?? 0) + 8);
      const watch = () => (drawn() || performance.now() - from > 20000 ? done(Math.round(performance.now() - from)) : requestAnimationFrame(watch));
      link.click();
      watch();
    }));
    const opening = await page.evaluate(() => window.pauses.splice(0));
    for (let i = 0; i < 40; i++) { await page.mouse.wheel(0, 300); await page.waitForTimeout(120); }
    const looking = await page.evaluate(() => window.pauses);
    const says = `first tile after ${took} ms, pauses while opening ${opening.join(", ") || "none"}, while looking through ${looking.join(", ") || "none"}`;
    console.log("     ", name, says);
    if (took > 300 || [...opening, ...looking].some((ms) => ms > 100)) return says;
  });
  await page.close();
}

// By keyboard, with motion, which has to be over soon, and without.
{
  const page = await open(1280, 900, { address: "/studio", motion: true });
  await step(page, "keyboard: from the finished tile to its form and back", async () => {
    const chip = page.getByRole("button", { name: "In and out this month", exact: true });
    await chip.focus();
    await page.keyboard.press("Enter");
    const keep = page.getByRole("link", { name: "Change and keep it: In and out this month" });
    await keep.waitFor();
    await keep.focus();
    await page.keyboard.press("Enter");
    await page.getByRole("button", { name: "Save tile" }).waitFor();
    await settled(page);
    const names = [];
    for (let i = 0; i < 60 && names.at(-1) !== "Save tile"; i++) {
      await page.keyboard.press("Tab");
      names.push(await page.evaluate(() => (document.activeElement.innerText || document.activeElement.getAttribute("aria-label") || document.activeElement.id).trim()));
    }
    if (!names.includes("Save tile")) return "Tab does not come to Save tile";
    await page.goBack();
    await page.getByText("Start from a finished tile").waitFor();
  });
  await page.close();
  const calm = await open(1280, 900, { address: "/studio" });
  await step(calm, "calm: nothing moves", async () => {
    await press(calm, calm.getByRole("button", { name: "In and out this month", exact: true }));
    await calm.waitForTimeout(60);
    const moving = await calm.evaluate(() => document.getAnimations().filter((a) => a.playState === "running" && a.effect.getComputedTiming().duration > 1).length);
    if (moving) return `${moving} parts move`;
  });
  await calm.close();
}

await browser.close();
process.exit(failed ? 1 : 0);
