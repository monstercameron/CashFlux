// SPDX-License-Identifier: MIT
//
// Uses Transactions with a finger, with the keyboard only, with text of 200 % and in a window of 640
// pixels, which is 1280 at 200 % zoom, and looks whether the list and the search stay where they are.
// It adds one transaction and takes it back. Tests in testkit cannot see where things lie, how large
// they are or where a word breaks.
//
//	scripts/port-look.sh tip --script transactions.mjs                          on GitHub
//	node tools/webpreview/pages/transactions.mjs <url> [folder for pictures]    on a preview that runs
//
// Ends with 1 when something does not work. Needs the packages of e2e, like shots.mjs.
import { createRequire } from "node:module";
import { mkdirSync } from "node:fs";
import { join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium } = require("playwright");

const [url = "http://localhost:8090", dir] = process.argv.slice(2);
if (dir) mkdirSync(dir, { recursive: true });
const browser = await chromium.launch();
let failed = 0;

const picture = async (page, name) => { if (dir) await page.screenshot({ path: join(dir, `${name}.png`) }); };
const settled = async (page) => {
  await page.waitForFunction(() => !document.querySelector('[aria-busy="true"]'), null, { timeout: 60000 });
  await page.waitForTimeout(700);
};
// visit loads the app at an address.
const visit = async (page, address = "") => {
  await page.goto(`${url}/transactions${address}`);
  await page.waitForSelector("[data-row], [role=grid], [role=dialog]", { timeout: 120000 });
  await settled(page);
};
// turn goes to an address as a link in the page does, without a new load, which takes seconds. ID in the
// address stands for the first transaction of the list: the made-up household has new ids after a load.
const first = new WeakMap();
const turn = async (page, address = "") => {
  if (!first.has(page)) {
    await visit(page);
    first.set(page, await titles(page).evaluateAll((all) => all.map((e) => new URL(e.href ?? "", location).searchParams.get("open")).find(Boolean)));
  }
  await page.evaluate((to) => {
    history.pushState(null, "", to);
    dispatchEvent(new PopStateEvent("popstate"));
  }, `/transactions${address.replace("=ID", `=${encodeURIComponent(first.get(page))}`)}`);
  await dialog(page).first().waitFor({ state: /(open|edit|split|categorize)=/.test(address) ? "visible" : "detached", timeout: 30000 });
  await settled(page);
  if (await dialog(page).getByText("This no longer exists").count()) throw new Error(`${address} has no transaction`);
};
const step = async (page, name, does) => {
  let wrong;
  try { wrong = await does(); } catch (e) { wrong = String(e).split("\n")[0]; }
  if (wrong) failed++;
  console.log(wrong ? "FAIL" : "ok  ", name, wrong || "");
  await picture(page, name.replaceAll(/[^a-z0-9]+/gi, "-")).catch(() => {});
};

const dialog = (page) => page.getByRole("dialog");
const words = (page) => new URL(page.url()).searchParams;
const titles = (page) => page.locator('[data-control="title"]');
const search = (page) => page.getByRole("searchbox", { name: "Search transactions" });
const middle = async (page, locator) => {
  await locator.evaluate((e) => e.scrollIntoView({ block: "center" }));
  await page.waitForTimeout(300);
  return locator.boundingBox();
};
// tap presses the place on the glass and not the element, so it finds what lies on top.
const tap = async (page, locator) => {
  const box = await middle(page, locator);
  await page.touchscreen.tap(box.x + box.width / 2, box.y + box.height / 2);
  await page.waitForTimeout(700);
};

// focused says where the focus is, and what is wrong with it for a person who sees it move.
const focused = (page) => page.evaluate(() => {
  const e = document.activeElement;
  if (!e || e === document.body) return { name: "", drawer: false, wrong: "" };
  const name = `${e.tagName.toLowerCase()} "${(e.getAttribute("aria-label") ?? e.innerText ?? "").trim().replace(/\s+/g, " ").slice(0, 40)}"`;
  const wrong = [];
  // The ring may be drawn by the element, or by what is around it.
  let ring = false;
  for (let at = e, i = 0; at && i < 3; at = at.parentElement, i++) {
    const c = getComputedStyle(at);
    ring ||= (c.outlineStyle !== "none" && parseFloat(c.outlineWidth) > 0) || (at === e && c.boxShadow !== "none");
  }
  if (!ring) wrong.push("no ring");
  const r = e.getBoundingClientRect();
  if (r.bottom <= 0 || r.top >= innerHeight) wrong.push("outside the window");
  else {
    const x = r.x + r.width / 2, y = Math.min(innerHeight - 1, Math.max(0, r.y + r.height / 2));
    const top = document.elementFromPoint(x, y);
    if (top && !e.contains(top) && !top.contains(e)) wrong.push(`under ${top.tagName.toLowerCase()} "${(top.innerText ?? "").slice(0, 20)}"`);
  }
  return { name, drawer: !!e.closest("[role=dialog]"), wrong: wrong.join(", ") };
});

// small are the controls a finger can miss: from their middle it reaches less than 44 pixels. What
// enlarges a control without being seen counts, and so does the label of a field.
const small = (page) => page.evaluate(() => {
  const root = document.querySelector("[role=dialog]") ?? document.querySelector("main") ?? document.body;
  const found = {};
  for (const e of root.querySelectorAll("button, input, select, textarea, [role=button], [role=menuitem], [role=menuitemradio], [role=combobox], a[href]")) {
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
      if (hit.closest("[role=presentation]")?.contains(e)) return true; // the box around a field that takes several
      return e === hit || e.contains(hit) || hit.closest("label")?.control === e || (e.matches('[data-control="title"]') && !!e.closest("[data-row]").contains(hit));
    };
    const reach = (dx, dy) => { let n = 0; while (n < 60 && mine(dx * (n + 1), dy * (n + 1))) n++; return n; };
    const w = Math.max(Math.round(r.width), reach(-1, 0) + reach(1, 0) + 1), h = Math.max(Math.round(r.height), reach(0, -1) + reach(0, 1) + 1);
    if (w >= 43 && h >= 43) continue; // half pixels at both edges
    (found[`${w}x${h}`] ??= []).push((e.getAttribute("aria-label") ?? e.innerText ?? e.name ?? "").trim().slice(0, 30));
  }
  return Object.entries(found).map(([size, names]) => `${names.length} of ${size}, such as "${names[0]}"`).join("; ");
});

// cut finds what does not fit: the page or the drawer moves sideways, words are cut off, or a word
// breaks in its middle. The first of them comes into view, for the picture.
const cut = (page) => page.evaluate(() => {
  const wide = document.documentElement.clientWidth, wrong = [];
  const over = document.documentElement.scrollWidth - wide;
  if (over > 0) wrong.push(`the page is ${over} pixels too wide`);
  const root = document.querySelector("[role=dialog]") ?? document.body;
  if (root !== document.body && root.scrollWidth > root.clientWidth + 1) wrong.push(`the drawer is ${root.scrollWidth - root.clientWidth} pixels too wide`);
  const broken = new Set();
  // What scrolls in a box of its own can be reached, such as the calendar in large text.
  const scrolls = (e) => {
    for (let at = e.parentElement; at && at !== root; at = at.parentElement) if (/auto|scroll/.test(getComputedStyle(at).overflowX) && at.scrollWidth > at.clientWidth + 1) return true;
  };
  let seen;
  const range = document.createRange();
  for (const e of root.querySelectorAll("*")) {
    const own = [...e.childNodes].filter((n) => n.nodeType === Node.TEXT_NODE && n.data.trim());
    const r = e.getBoundingClientRect(), c = getComputedStyle(e);
    if (!own.length || r.width < 2 || r.height < 2 || c.clipPath !== "none" || !e.checkVisibility({ visibilityProperty: true })) continue;
    const says = `"${e.textContent.trim().slice(0, 40)}"`;
    if ((r.right > wide + 1 || r.left < -1) && !scrolls(e)) wrong.push(`${says} leaves the window`);
    if (c.overflowX !== "visible" && e.scrollWidth > e.clientWidth + 1) wrong.push(`${says} is cut off`);
    for (const text of own) {
      for (const word of text.data.matchAll(/[\p{L}\p{N}$.,%]+/gu)) {
        range.setStart(text, word.index);
        range.setEnd(text, word.index + word[0].length);
        if (new Set([...range.getClientRects()].filter((q) => q.width > 0).map((q) => Math.round(q.top))).size > 1) { broken.add(word[0]); seen ??= e; }
      }
    }
  }
  seen?.scrollIntoView({ block: "center" });
  if (broken.size) wrong.push(`${broken.size} words break in their middle: ${[...broken].slice(0, 6).join(", ")}`);
  return wrong.slice(0, 8).join("; ");
});

// use does steps in a window of its own, with a household of its own.
const use = async (options, does) => {
  const page = await browser.newPage(options);
  await does(page);
  await page.close();
};

const drawers = {
  "a transaction": "?open=ID", "a new one": "?open=new", "a change": "?edit=ID", "a category": "?categorize=ID",
  "a split": "?split=ID", "several in a row": "?open=line", "the filters": "?open=filters",
};
const views = { "the page": "", "the review": "?review=waiting", "the calendar": "?view=calendar", "a list by category": "?by=category", "a search without a match": "?q=zzzz" };

// long are the names of the list that take more than one line, and the texts of rows that are cut off.
const long = (page) => page.evaluate(() => {
  const wrong = [], range = document.createRange();
  for (const row of document.querySelectorAll("[data-row]")) {
    const name = row.querySelector('[data-control="title"], label');
    if (!name) continue; // a row of a table, such as the numbers of the days
    range.selectNodeContents(name);
    const lines = new Set([...range.getClientRects()].filter((r) => r.width > 1).map((r) => Math.round(r.top))).size;
    if (lines > 1) wrong.push(`"${name.innerText.trim()}" takes ${lines} lines`);
    for (const e of row.querySelectorAll("*")) {
      const c = getComputedStyle(e);
      if (c.overflowX !== "visible" && c.clipPath === "none" && e.clientWidth > 1 && e.scrollWidth > e.clientWidth + 1) wrong.push(`"${e.textContent.trim()}" is cut off`);
    }
  }
  return wrong.length ? `${wrong.length}: ${[...new Set(wrong)].slice(0, 6).join("; ")}` : "";
});

// The parts do not depend on each other, so they go at the same time.
await Promise.all([
  use({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true, reducedMotion: "reduce" }, async (phone) => {
    for (const [name, address] of Object.entries({ ...views, ...drawers })) {
      await step(phone, `a finger finds the controls of ${name}`, async () => {
        await turn(phone, address);
        if (name.startsWith("a search")) await phone.getByText("Nothing found for").first().waitFor();
        return small(phone);
      });
    }
  }),
  use({ viewport: { width: 360, height: 740 }, hasTouch: true, isMobile: true, reducedMotion: "reduce" }, async (phone) => {
    await step(phone, "a finger opens a transaction and Back closes it", async () => {
      await visit(phone);
      await tap(phone, titles(phone).first());
      await dialog(phone).waitFor({ timeout: 30000 });
      await settled(phone);
      await phone.goBack();
      await dialog(phone).waitFor({ state: "detached", timeout: 10000 });
    });

    await step(phone, "a finger chooses a day and takes that back", async () => {
      await visit(phone);
      // The first touch says what the day came to, as a pointer over it does.
      await tap(phone, phone.locator("[data-day]").first());
      await tap(phone, phone.getByText("Show only this day", { exact: true }));
      await settled(phone);
      if (!words(phone).get("from") || words(phone).get("from") !== words(phone).get("to")) return `the address is ${phone.url()}`;
      await tap(phone, phone.getByText("Show the whole month", { exact: true }));
      await settled(phone);
      if (words(phone).has("from")) return `the address is still ${phone.url()}`;
    });

    // What needs a decision goes away during a search, so the field may move up by that, but not out of sight.
    await step(phone, "the search field stays in sight and keeps the focus while somebody types", async () => {
      await visit(phone);
      await middle(phone, search(phone));
      await search(phone).fill("market");
      await phone.waitForTimeout(600);
      await settled(phone);
      const after = await search(phone).boundingBox();
      if (words(phone).get("q") !== "market") return `the address is ${phone.url()}`;
      if (after.y < 60 || after.y > 400) return `it is ${Math.round(after.y)} pixels from the top`;
      if (!(await search(phone).evaluate((e) => e === document.activeElement))) return "it lost the focus";
    });

    await step(phone, "adding one takes an amount, a place and one press, and Undo takes it back", async () => {
      await visit(phone, "?open=new");
      const amount = phone.getByLabel(/^Amount/).first();
      const keypad = await amount.getAttribute("inputmode");
      if (keypad !== "decimal") return `the amount has the keyboard "${keypad}"`;
      await amount.fill("4.20");
      await phone.getByLabel(/^Where/).first().fill("Corner kiosk of the check");
      await tap(phone, dialog(phone).getByRole("button", { name: "Add transaction" }));
      await dialog(phone).waitFor({ state: "detached", timeout: 15000 });
      await phone.getByRole("button", { name: "Undo" }).first().tap();
      await phone.getByText("Corner kiosk of the check").first().waitFor({ state: "detached", timeout: 15000 });
    });

    await step(phone, "a transaction takes a picture of its receipt, and Undo takes it off", async () => {
      await turn(phone, "?open=ID");
      const pictures = dialog(phone).locator("img");
      if (await pictures.count()) return "it has a picture already";
      // The first field takes a file, the second one opens the camera.
      await dialog(phone).locator('input[type="file"]').first().setInputFiles({ name: "receipt.png", mimeType: "image/png", buffer: await phone.screenshot() });
      await pictures.first().waitFor({ timeout: 20000 });
      await middle(phone, pictures.first());
      await picture(phone, "receipt");
      const wrong = [await small(phone), await cut(phone)].filter(Boolean).join("; ");
      await phone.getByRole("button", { name: "Undo" }).first().tap();
      await pictures.first().waitFor({ state: "detached", timeout: 15000 });
      return wrong;
    });

    // The filters are a drawer, and the button of a saved view is in it. Large text comes last, because it
    // stays until the next load.
    await step(phone, "a saved view shows on Home and comes off again, and the button keeps the focus", async () => {
      await visit(phone, "?q=market&open=filters");
      await tap(phone, dialog(phone).getByRole("button", { name: "Save this view" }));
      await dialog(phone).getByLabel("Name", { exact: true }).fill("Market of the check");
      await tap(phone, dialog(phone).getByRole("button", { name: "Save", exact: true }));
      const [show, off] = ["Show on Home", "Take off Home"].map((name) => dialog(phone).getByRole("button", { name }));
      await show.waitFor({ timeout: 15000 });
      // The fields above are looked at with the other drawers.
      const { height } = await middle(phone, show), wrong = [await cut(phone), height < 43 ? `the button is ${height} pixels high` : ""];
      await middle(phone, show);
      await picture(phone, "view-off-home");
      await show.focus();
      await phone.keyboard.press("Enter");
      await off.waitFor({ timeout: 15000 });
      await phone.waitForTimeout(700);
      if (!(await off.evaluate((e) => e === document.activeElement))) wrong.push("the button lost the focus");
      if (await show.count()) wrong.push("both buttons are there");
      await picture(phone, "view-on-home");
      await tap(phone, off);
      await show.waitFor({ timeout: 15000 });
      await phone.getByRole("button", { name: "Undo" }).first().tap();
      await off.waitFor({ timeout: 15000 });
      return wrong.filter(Boolean).join("; ");
    });

    await step(phone, "text of 200 percent, a saved view on Home", async () => {
      const off = dialog(phone).getByRole("button", { name: "Take off Home" });
      await phone.addStyleTag({ content: "html{font-size:200% !important}" });
      await phone.waitForTimeout(700);
      await middle(phone, off);
      const wrong = await cut(phone);
      await middle(phone, off);
      return wrong;
    });

    await step(phone, "the fields of the form stay in sight above the keyboard", async () => {
      await visit(phone, "?open=new");
      await phone.setViewportSize({ width: 360, height: 400 });
      try {
        for (const field of await dialog(phone).locator("input:visible, select:visible").all()) {
          await field.focus();
          await phone.waitForTimeout(250);
          const at = await focused(phone);
          if (at.wrong) return `${at.name}: ${at.wrong}`;
        }
      } finally {
        await picture(phone, "keyboard");
        await phone.setViewportSize({ width: 360, height: 740 });
      }
    });

    for (const [name, address] of Object.entries({ "the page": "", "the review": views["the review"], "the calendar": views["the calendar"], ...drawers })) {
      await step(phone, `text of 200 percent, ${name}`, async () => {
        await turn(phone, address);
        await phone.addStyleTag({ content: "html{font-size:200% !important}" });
        await phone.waitForTimeout(700);
        return cut(phone);
      });
    }
  }),
  use({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" }, async (keys) => {
    for (const width of [768, 1024, 1280, 1600]) {
      await step(keys, `every name on one line at ${width} pixels`, async () => {
        await keys.setViewportSize({ width, height: 900 });
        await turn(keys);
        return long(keys);
      });
      await step(keys, `every name on one line at ${width} pixels while selecting`, async () => {
        await keys.getByRole("button", { name: "Select", exact: true }).click();
        await keys.waitForTimeout(500);
        const wrong = await long(keys);
        await keys.keyboard.press("Escape");
        return wrong;
      });
    }
    await keys.setViewportSize({ width: 1280, height: 900 });

    await step(keys, "a record takes one line in a wide list", async () => {
      await visit(keys);
      // A note, such as "2 times what you usually pay here", has a line of its own.
      const rows = await keys.locator("[data-row]").evaluateAll((all) => all.map((e) => Math.round(e.getBoundingClientRect().height)).sort((a, b) => a - b));
      const most = rows[Math.floor(rows.length * 0.9)];
      if (most > 48) return `one in ten of the ${rows.length} rows is ${most} pixels high or more`;
    });

    await step(keys, "every stop of the tab key can be seen", async () => {
      await visit(keys);
      const wrong = new Set();
      for (let i = 0; i < 90; i++) {
        await keys.keyboard.press("Tab");
        const at = await focused(keys);
        if (!at.name && i > 5) break;
        if (at.wrong) wrong.add(`${at.name}: ${at.wrong}`);
      }
      return [...wrong].slice(0, 6).join("; ");
    });

    await step(keys, "a transaction opens with Enter and closes with Escape", async () => {
      await visit(keys);
      const title = titles(keys).first();
      const name = (await title.innerText()).trim();
      await title.focus();
      await keys.keyboard.press("Enter");
      await dialog(keys).waitFor({ timeout: 30000 });
      await settled(keys);
      await keys.keyboard.press("Escape");
      await dialog(keys).waitFor({ state: "detached", timeout: 10000 });
      await keys.waitForTimeout(500);
      const back = await focused(keys);
      if (!back.name.includes(name)) return `the focus went to ${back.name || "nothing"} instead of ${name}`;
    });

    await step(keys, "the keys of the page", async () => {
      await visit(keys);
      await keys.keyboard.press("/");
      await keys.keyboard.type("in");
      await keys.waitForTimeout(600);
      await settled(keys);
      if (words(keys).get("q") !== "in") return `the search got "${words(keys).get("q")}"`;
      await visit(keys);
      const title = titles(keys).first();
      await title.focus();
      await keys.keyboard.press("e");
      await dialog(keys).getByText("Edit transaction").first().waitFor({ timeout: 30000 });
      if (!words(keys).get("edit")) return `the address is ${keys.url()}`;
    });
  }),
  use({ viewport: { width: 640, height: 450 }, deviceScaleFactor: 2, reducedMotion: "reduce" }, async (zoomed) => {
    for (const [name, address] of Object.entries({ "the page": "", "the calendar": views["the calendar"], ...drawers })) {
      await step(zoomed, `zoom of 200 percent, ${name}`, async () => {
        await turn(zoomed, address);
        return cut(zoomed);
      });
    }
  }).then(() => use({ viewport: { width: 1280, height: 900 }, colorScheme: "dark", reducedMotion: "reduce" }, async (dark) => {
    // The drawers of a transaction have no address that holds after a load, so their pictures are taken here.
    for (const [name, address] of Object.entries(drawers).filter(([, address]) => address.includes("=ID"))) {
      await step(dark, `a wide window has ${name}`, () => turn(dark, address));
    }
    await dark.setViewportSize({ width: 900, height: 900 });
    await step(dark, "a window of 900 pixels", async () => {
      await turn(dark);
      return cut(dark);
    });
  })),
]);

// This one measures a time, so nothing else runs beside it.
await use({ viewport: { width: 1280, height: 900 }, reducedMotion: "reduce" }, async (keys) => {
  await step(keys, "Select all takes what the list has not shown", async () => {
    await visit(keys, "?months=all");
    const shown = await titles(keys).count();
    await keys.getByRole("button", { name: "Select", exact: true }).click();
    const start = Date.now();
    await keys.getByRole("button", { name: "Select all" }).click();
    const said = keys.getByText(/^[\d,]+ selected$/).first();
    await said.waitFor();
    const count = Number((await said.innerText()).replace(/\D/g, ""));
    if (count <= shown) return `${count} selected, and the list shows ${shown}`;
    if (Date.now() - start > 2000) return `it took ${Date.now() - start} ms for ${count}`;
    await keys.getByRole("button", { name: "Change", exact: true }).click();
    await dialog(keys).getByText(new RegExp(`^Change (${count}|${count.toLocaleString("en-US")}) transactions$`)).first().waitFor({ timeout: 30000 }).catch(() => { throw new Error(`the form is not about ${count}`); });
    await keys.keyboard.press("Escape");
  });
});

await browser.close();
console.log(failed ? `${failed} FAILED` : "all good");
process.exit(failed ? 1 : 0);
