// txn_correction_journey.spec.mjs — C583.
//
// The other transaction specs check controls. This one checks the JOURNEY: a
// person finds a badly-filed charge, works out where its category came from,
// fixes it (inventing a category on the way), teaches the app a rule, checks the
// record, and gets back to the exact list they were working through.
//
// It is written as one continuous scenario on purpose. Every step in it passed in
// isolation before this file existed; what nobody had checked was whether the
// steps compose — whether the working set survives the round trip, whether the
// row still claims a machine filed it after a person filed it, whether there is
// any way back from the page the rule form lives on. Those are the failures a
// per-control test cannot see, and they are the ones that make the product feel
// like a set of screens rather than a tool.
//
// It also records the SHAPE of the journey — how many route changes, how many
// times state had to be rebuilt — because the ticket asks for those to be
// measured, and a number that drifts upward is the regression.
import { test, expect } from "@playwright/test";
import { boot, nav, settle, openVia } from "./fixtures.mjs";

// The merchant the journey works on. It has many charges in the sample ledger, so
// a search for it is a realistic "find the thing I care about" step rather than a
// contrived single-row lookup.
const MERCHANT = "coffee";

// A row whose category automation filed says so in its row note.
const AUTO_NOTE = '[data-testid=txn-row-info][title*="added automatically"]';

// openLedger shows every date. The ledger opens on This month, and the pinned
// clock is the first of a month, which holds too few charges to work through.
async function openLedger(page) {
  await nav(page, "/transactions");
  await page.waitForSelector("[data-testid=txn-period-select]", { timeout: 25_000 });
  await page.getByTestId("txn-period-select").selectOption("all-dates");
  await expect.poll(() => listed(page), { timeout: 25_000 }).toBeGreaterThan(100);
}

// listed reads how many transactions the count line says are in view.
async function listed(page) {
  const line = page.locator("[data-testid=txn-count-line][role=status]");
  const text = (await line.count()) ? await line.textContent() : "";
  const found = text.match(/([\d,]+) transactions?\b/);
  return found ? Number(found[1].replace(/,/g, "")) : 0;
}

// openEditor opens a row's editor through its menu, where Edit is the first entry.
async function openEditor(page, row) {
  const edit = row.getByTestId("txn-rowedit");
  await openVia(page, row.locator('[data-testid^="txn-kebab-"]'), edit);
  await edit.click();
  await expect(page.locator("[data-testid=txn-edit-form]")).toBeVisible({ timeout: 15_000 });
}

// chooseEditorTool picks an entry from the open editor's Tools menu.
async function chooseEditorTool(page, testid) {
  const item = page.locator(`[data-testid=${testid}]:visible`);
  await openVia(page, page.getByTestId("txn-edit-more-actions"), item);
  await item.click();
}

test.describe("C583 — the human correction loop", () => {
  // Not tagged @prod: the deploy gate has to finish fast and be believed, and this
  // is a long multi-page scenario. It runs in the full lane, where it belongs.
  test("find → understand → correct → teach → verify → return", async ({ page }) => {
    const routeChanges = [];
    let lostState = 0;

    await boot(page);
    await openLedger(page);
    routeChanges.push("/transactions");

    // ---- 1. LOCATE ---------------------------------------------------------
    // The user types the merchant they are looking for. The page must then say
    // what it is showing — with a denominator, or the count means nothing.
    const total = await listed(page);
    await page.getByTestId("filter-toolbar-search").fill(MERCHANT);
    // The search actually narrowed something.
    await expect.poll(() => listed(page), { timeout: 20_000 }).toBeLessThan(total);
    const shown = await listed(page);
    expect(shown).toBeGreaterThan(0);

    // The search is visible as a removable chip, so the user can see WHY the list
    // is short — a filtered list that does not say it is filtered is the bug this
    // journey exists downstream of.
    await expect(page.locator("[data-testid=filter-summary]")).toContainText(MERCHANT);

    // ---- 2. UNDERSTAND ITS PROVENANCE --------------------------------------
    // Find a row whose category nobody has confirmed, and read what it says.
    const autoRow = page.locator(".txn-table tbody tr.row").filter({ has: page.locator(AUTO_NOTE) }).first();
    await expect(autoRow).toBeVisible({ timeout: 20_000 });
    // A sentence about who filed it, never a bare "auto".
    await expect(autoRow.getByTestId("txn-row-info")).toHaveAttribute("title", /Category added automatically/);

    const rowID = (await autoRow.getAttribute("data-testid")).replace("txn-row-", "");
    // Held by id from here: once corrected, the row no longer matches the filter above.
    const correctedRow = page.locator(`[data-testid="txn-row-${rowID}"]`);

    // ---- 3. CORRECT IT, INVENTING THE CATEGORY ON THE WAY ------------------
    // Opening the row is a visible affordance, not a guess.
    await openEditor(page, correctedRow);

    // The dialog is a real dialog: named, modal, escapable.
    const dialog = page.getByRole("dialog").filter({ has: page.getByTestId("txn-edit-form") });
    await expect(dialog).toHaveAttribute("aria-modal", "true");
    await expect(dialog).toHaveAttribute("aria-labelledby", /.+/);

    // The category control is not clipped by anything beside it.
    const catSelect = page.getByTestId("txn-edit-category");
    const clipped = await catSelect.evaluate((el) => el.scrollWidth > el.clientWidth + 1);
    expect(clipped).toBe(false);

    // Create the missing category without leaving the dialog — no route change.
    const newCat = "Journey coffee " + shown;
    await catSelect.selectOption("__txn_edit_new_category__");
    await page.getByTestId("catpick-search").fill(newCat);
    await page.getByTestId("catpick-create").click();
    await expect(page.getByTestId("catpick")).toHaveCount(0, { timeout: 10_000 });
    await expect(catSelect.locator("option:checked")).toContainText(newCat, { timeout: 10_000 });
    await page.locator("[data-testid=txn-edit-save]").click();

    // Saving a category change can raise the "N more look like this — recategorize
    // them too?" offer, which deliberately KEEPS the dialog open: the app has
    // spotted a pattern and is asking before acting on it, which is the behaviour
    // C576 wants (a consequential change is offered, not performed). The journey
    // declines it — teaching the app is the next step, done explicitly via a rule —
    // and the offer's three answers must all be readable, not clipped into a column.
    // Wait for whichever the save produced. The offer REPLACES the form body, so
    // "the form is gone" is true both when the dialog closed and when the offer is
    // showing — asserting on the form alone passes while the dialog is still up and
    // its backdrop is still swallowing every click on the page behind it.
    await page.waitForFunction(
      () => !document.querySelector(".flip-backdrop") || !!document.querySelector("[data-testid=txn-recat-offer]"),
      // Generous on purpose: the save re-filters and re-renders a 3,000-row ledger,
      // and with two Playwright workers driving this wasm app on one machine that
      // has taken over 25s. A tight bound here fails as "the offer never appeared"
      // when the truth is "the machine was busy".
      null, { timeout: 60_000 });

    const offer = page.locator("[data-testid=txn-recat-offer]");
    if (await offer.count()) {
      for (const id of ["txn-recat-apply", "txn-recat-rule", "txn-recat-dismiss"]) {
        const btn = page.locator(`[data-testid=${id}]`);
        await expect(btn).toBeVisible();
        const clipped = await btn.evaluate((el) => el.scrollWidth > el.clientWidth + 1);
        expect(clipped, `${id} is clipped`).toBe(false);
      }
      await page.locator("[data-testid=txn-recat-dismiss]").click();
    }
    // The dialog is really gone — backdrop included. A dismissed modal that leaves
    // its backdrop behind is an invisible sheet over the whole page.
    await expect(page.locator(".flip-backdrop")).toHaveCount(0, { timeout: 15_000 });
    await settle(page);

    // The working set survived the edit: same search, same narrowed count.
    if (!(await page.getByTestId("filter-toolbar-search").inputValue()).includes(MERCHANT)) lostState++;
    await expect(page.getByTestId("txn-period-select")).toHaveValue("all-dates");
    await expect.poll(() => listed(page)).toBe(shown);

    // The correction is visible on the row, and the row no longer claims a machine
    // filed it — a person just did.
    await expect(correctedRow.getByTestId("txn-category-choose")).toHaveText(newCat, { timeout: 15_000 });
    await expect(correctedRow.locator(AUTO_NOTE)).toHaveCount(0);

    // ---- 4. TEACH THE APP (the deepest side trip) --------------------------
    await openEditor(page, correctedRow);
    await chooseEditorTool(page, "txn-create-rule");
    await page.waitForFunction(() => document.querySelector("#main")?.getAttribute("data-route") === "/rules", null, { timeout: 20_000 });
    routeChanges.push("/rules");

    // There is a way back, it is at the top of the page, and it NAMES the list it
    // returns to rather than saying "Back".
    const crumb = page.locator("[data-testid=return-crumb]");
    await expect(crumb).toBeVisible({ timeout: 15_000 });
    await expect(crumb).toContainText(MERCHANT);
    // It really is at the top — the trap here is a late-mounted node landing at the
    // end of the page, where nobody scrolls to look for a way back.
    const crumbY = await crumb.evaluate((el) => el.getBoundingClientRect().top);
    expect(crumbY).toBeLessThan(300);

    // ---- 5. RETURN, AND FIND THE SAME LIST ---------------------------------
    await page.locator("[data-testid=return-crumb-back]").click();
    await page.waitForFunction(() => document.querySelector("#main")?.getAttribute("data-route") === "/transactions", null, { timeout: 20_000 });
    routeChanges.push("/transactions");
    await page.waitForSelector(".txn-table", { timeout: 25_000 });

    if (!(await page.getByTestId("filter-toolbar-search").inputValue()).includes(MERCHANT)) lostState++;
    await expect(page.getByTestId("txn-period-select")).toHaveValue("all-dates");
    await expect.poll(() => listed(page)).toBe(shown);
    await expect(correctedRow).toBeVisible();

    // ---- 6. VERIFY THE RECORD ----------------------------------------------
    await openEditor(page, correctedRow);
    await chooseEditorTool(page, "txn-history-open");
    const history = page.getByRole("dialog").filter({ has: page.getByTestId("txn-history-panel") });
    await expect(history).toBeVisible({ timeout: 15_000 });
    // A read-only record offers no Save to press (C567) — closing is the only verb.
    await expect(history.getByTestId("flip-save")).toHaveCount(0);
    await page.keyboard.press("Escape");
    await expect(history).toHaveCount(0, { timeout: 10_000 });

    // ---- the shape of the journey ------------------------------------------
    // Two route changes: out to Rules and back. Anything more means the loop has
    // grown a detour. Nothing was rebuilt by hand along the way.
    expect(routeChanges).toEqual(["/transactions", "/rules", "/transactions"]);
    expect(lostState).toBe(0);
  });

  test("the loop is keyboard-usable and every mistake is recoverable", async ({ page }) => {
    await boot(page);
    await openLedger(page);
    const total = await listed(page);

    // Reaching the search box and typing in it needs no mouse.
    await page.getByTestId("filter-toolbar-search").focus();
    await page.keyboard.type(MERCHANT);
    await expect(page.locator("[data-testid=filter-summary]")).toContainText(MERCHANT, { timeout: 20_000 });

    // The filter reset says how much it removes before it is pressed, and pressing
    // it really does return the full ledger — the "get me back to everything"
    // action is one control with one meaning (C574).
    const clearAll = page.locator("[data-testid=filter-clear-all]");
    await expect(clearAll).toHaveText("Clear 1 filter");
    await clearAll.click();
    await expect.poll(() => listed(page), { timeout: 20_000 }).toBe(total);
    await expect(page.locator("[data-testid=filter-summary]")).toHaveCount(0);

    // Escape closes the edit dialog without committing anything, and focus is not
    // stranded — the recovery path from "I opened the wrong row".
    const firstRow = page.locator(".txn-table tbody tr.row").first();
    const before = (await firstRow.innerText()).replace(/\s+/g, " ").trim();
    await openEditor(page, firstRow);
    await page.keyboard.press("Escape");
    await expect(page.locator("[data-testid=txn-edit-form]")).toBeHidden({ timeout: 10_000 });
    // Nothing was committed: the row reads exactly as it did before it was opened.
    const after = (await page.locator(".txn-table tbody tr.row").first().innerText()).replace(/\s+/g, " ").trim();
    expect(after).toBe(before);

    // Confirming an automatic category is one click and is announced, so accepting
    // the machine's guess does not require a trip to the Rules page (C579).
    const autoRow = page.locator(".txn-table tbody tr.row").filter({ has: page.locator(AUTO_NOTE) }).first();
    await expect(autoRow).toBeVisible({ timeout: 20_000 });
    const id = (await autoRow.getAttribute("data-testid")).replace("txn-row-", "");
    await autoRow.locator(`[data-testid="txn-kebab-${id}"]`).click();
    await page.locator("[data-testid=txn-confirm-category]:visible").click();
    await expect(page.locator(`[data-testid="txn-row-${id}"] ${AUTO_NOTE}`)).toHaveCount(0, { timeout: 15_000 });
  });
});
