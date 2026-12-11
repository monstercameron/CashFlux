// txn_audit.spec.mjs — the Transactions-page audit expansion (C560–C572).
//
// Each test names the ticket it locks down and asserts the ticket's OWN
// acceptance criterion, not the implementation that satisfies it today. Where a
// ticket's failure was "a control reported a state it did not apply", the test
// reads BOTH the control and the thing it claims to control, in the same moment
// — that disagreement is the whole bug, and a test that reads only the label
// would have passed against the broken build.
import { test, expect, nav, openVia, settle, openAddTransaction, reloadApp } from "./fixtures.mjs";

// The suite's pinned clock (fixtures.FIXED_NOW) is 2026-07-01, so "this month"
// is July 2026 and the month before it is June 2026 everywhere below.
const THIS_MONTH = /July 2026/i;
const PREV_MONTH = /June 2026/i;

// dialog helpers — the app's in-page confirm (never window.confirm). It is a modal
// dialog like any other, told apart by the confirm button it alone carries.
const dialog = (app) => app.getByRole("dialog").filter({ has: app.locator("#cf-dialog-confirm") });
const dialogConfirm = (app) => app.locator("#cf-dialog-confirm");
const dialogCancel = (app) => app.locator("#cf-dialog-cancel");

// A CLOSED overflow menu stays in the DOM (it wears `hidden-menu`), so "the item
// exists" is not "the menu is open" — every popover assertion here keys off the
// open menu, never off an item's presence.
const openMenuIn = (scope) => scope.locator(".add-menu:not(.hidden-menu)");

// openMenu clicks a ⋯ trigger until ITS menu is actually open. openVia retries the
// click because a freshly-mounted screen can still be re-rendering, and a click
// landing in that window sets state on a tree about to be replaced.
async function openMenu(app, scope, trigger) {
  await openVia(app, trigger, openMenuIn(scope));
  return openMenuIn(scope);
}

// openRowMenu opens a ledger row's ⋯ menu and returns the row locator. It picks a
// row from the middle of the page (clear of the sticky chrome) and skips transfer
// legs, which deliberately omit the category-bearing entries.
async function openRowMenu(app, { needs = "txn-split-open" } = {}) {
  for (let i = 4; i < 14; i++) {
    const row = app.locator(String.raw`tr[data-testid^="txn-row-"]`).nth(i);
    await row.scrollIntoViewIfNeeded();
    const menu = await openMenu(app, row, row.locator('[data-testid^="txn-kebab-"]'));
    if (await menu.locator(`[data-testid="${needs}"]`).count()) return row;
    await app.keyboard.press("Escape");
    await expect(openMenuIn(row)).toHaveCount(0);
  }
  throw new Error(`no ledger row offered ${needs}`);
}

// clickRowMenuItem opens a row's menu and activates one of its entries.
async function clickRowMenuItem(app, row, testid) {
  const menu = await openMenu(app, row, row.locator('[data-testid^="txn-kebab-"]'));
  await menu.locator(`[data-testid="${testid}"]`).click();
}

// clickToolbarMenuItem does the same for the toolbar's "⋯ More" overflow.
async function clickToolbarMenuItem(app, testid) {
  const wrap = app.locator('.add-wrap:has([data-testid="txn-more-btn"])');
  const menu = await openMenu(app, wrap, app.getByTestId("txn-more-btn"));
  await menu.locator(`[data-testid="${testid}"]`).click();
}

// selectRow ticks a row's bulk checkbox and waits for the bulk bar to mount.
//
// NOT openVia: that helper retries the CLICK until its check appears, which is
// right for an idempotent "open" button and wrong for a toggle — a slow frame
// makes the second click deselect the row, and the bulk bar never arrives. The
// checkbox's own checked state is the idempotency guard here, so the click is
// repeated only while the box is actually clear.
async function selectRow(app, row) {
  const box = row.locator("input[type=checkbox]");
  await expect
    .poll(async () => {
      if (!(await box.isChecked())) await box.click().catch(() => {});
      return box.isChecked();
    }, { timeout: 20_000 })
    .toBe(true);
  await expect(app.getByTestId("bulk-category-picker")).toBeVisible();
}

// The ledger states its period twice, in the picker and in the name of the group
// around it; both come from the same date filter.
const scopeBar = (app) => app.getByTestId("txn-scopebar");
const periodPicker = (app) => scopeBar(app).getByRole("combobox", { name: "Period", exact: true });

// stepBackAMonth starts on the current month and takes the previous-period step.
// The step is not offered on an unbounded ledger, so a period is chosen first.
async function stepBackAMonth(app) {
  await periodPicker(app).selectOption("this-month");
  await expect(scopeBar(app)).toHaveAttribute("aria-label", THIS_MONTH);
  await app.getByTestId("txn-scope-prev").click();
  await expect(scopeBar(app)).toHaveAttribute("aria-label", PREV_MONTH);
}

// savedGeneration reads the record every successful autosave rewrites in
// IndexedDB, so a reload can wait for the write instead of racing it.
async function savedGeneration(page) {
  return page.evaluate(async () => {
    const names = (await indexedDB.databases())
      .map(({ name }) => name)
      .filter((name) => name?.startsWith("cashflux-kv"))
      .sort((a, b) => Number(b.includes("-v2:")) - Number(a.includes("-v2:")));
    for (const name of names) {
      const value = await new Promise((resolve) => {
        const open = indexedDB.open(name);
        open.onerror = () => resolve(null);
        open.onsuccess = () => {
          const db = open.result;
          if (!db.objectStoreNames.contains("kv")) { db.close(); resolve(null); return; }
          const get = db.transaction("kv", "readonly").objectStore("kv").get("cashflux:dataset:gen");
          get.onsuccess = () => { db.close(); resolve(get.result ?? null); };
          get.onerror = () => { db.close(); resolve(null); };
        };
      });
      if (value != null) return JSON.stringify(value);
    }
    return null;
  });
}

// waitForSaveAfter waits for a write later than `before`, then for the writer to
// stay quiet for longer than its four-second ticker, so nothing is left unwritten.
async function waitForSaveAfter(page, before) {
  await expect
    .poll(async () => {
      const first = await savedGeneration(page);
      if (first === before) return false;
      await page.waitForTimeout(4_500);
      return (await savedGeneration(page)) === first;
    }, { timeout: 30_000 })
    .toBe(true);
}

// openRowEditor opens a ledger row's editor from the row's description button.
async function openRowEditor(app, row) {
  await openVia(app, row.getByTestId("txn-description-edit"), app.getByTestId("txn-edit-amount"));
}

// openPaymentLink opens the payment-link editor on its bill side, through the
// row menu's "Link to…" submenu.
async function openPaymentLink(app) {
  const row = await openRowMenu(app, { needs: "txn-link-open" });
  const bill = row.locator('[data-testid="txn-markbill-open"]');
  // A late re-render of the ledger can close the menu between the two presses, so
  // the pair is retried. A submenu that cannot be pressed still fails here.
  await expect(async () => {
    const menu = await openMenu(app, row, row.locator('[data-testid^="txn-kebab-"]'));
    if (!(await bill.count())) await menu.locator('[data-testid="txn-link-open"]').click();
    await bill.click({ timeout: 3_000 });
  }).toPass({ timeout: 30_000 });
}

// openSplit opens the split editor from a row's menu.
async function openSplit(app) {
  const row = await openRowMenu(app);
  await clickRowMenuItem(app, row, "txn-split-open");
  await expect(app.getByTestId("split-editor")).toBeVisible();
  return row;
}

// unassigned reads the money an untouched draft still has to account for, in minor
// units, from its "Left to assign" line.
async function unassigned(app) {
  const line = app.getByTestId("split-remainder");
  await expect(line).toHaveText(/^Left to assign: \D*[\d,]+\.\d{2}$/);
  const text = await line.textContent();
  const total = Math.round(parseFloat(text.replace(/[^0-9.]/g, "")) * 100);
  expect(Number.isFinite(total) && total > 1, `unreadable remainder ${text}`).toBe(true);
  return total;
}

// categorizeFirstLine makes sure the seeded first line has a category: a charge
// that was never filed seeds it blank.
async function categorizeFirstLine(app) {
  const cat = app.getByTestId("split-cat-0");
  if (!(await cat.inputValue())) await cat.selectOption({ index: 2 });
}

// finishSplit divides the whole charge across two complete lines.
async function finishSplit(app) {
  const total = await unassigned(app);
  const half = (Math.floor(total / 2) / 100).toFixed(2);
  const rest = ((total - Math.floor(total / 2)) / 100).toFixed(2);
  await categorizeFirstLine(app);
  await app.getByTestId("split-amt-0").fill(half);
  await app.getByTestId("split-cat-1").selectOption({ index: 1 });
  await app.getByTestId("split-amt-1").fill(rest);
  await expect(app.getByTestId("split-remainder")).toHaveText(/^\s*balanced\s*$/i);
  return { half, rest };
}

// rowDates reads the visible rows' date cells, which is how a test can tell that
// the ROWS moved and not merely the label above them.
async function rowDates(app) {
  return app.evaluate(() =>
    [...document.querySelectorAll('tr[data-testid^="txn-row-"]')]
      .map((r) => r.querySelector("td:nth-child(2)")?.textContent.trim())
      .filter(Boolean),
  );
}

test.describe("C560 — one period across the label, the rows and the calendar", () => {
  test("the ledger owns its period, and the top bar's reporting pill is gone", async ({ app }) => {
    await nav(app, "/transactions");
    // The pill could not represent a single day or a hand-typed range, so it could
    // never agree with this page. It belongs to the aggregate surfaces only.
    await expect(app.getByTestId("period-pill")).toHaveCount(0);
    await expect(app.getByTestId("txn-scopebar")).toBeVisible();
    // It opens on the current month and says so; unbounded is one choice away and
    // is named too, rather than implying a month.
    await expect(periodPicker(app)).toHaveValue("this-month");
    await expect(scopeBar(app)).toHaveAttribute("aria-label", THIS_MONTH);
    await periodPicker(app).selectOption("all-dates");
    await expect(periodPicker(app).locator("option:checked")).toHaveText(/all dates/i);
    await expect(scopeBar(app)).toHaveAttribute("aria-label", /all dates/i);
    // The dashboard still has the pill — this is a scoping change, not a removal.
    await nav(app, "/");
    await expect(app.getByTestId("period-pill")).toBeVisible();
  });

  test("stepping the period moves the label, the rows, the chips and the calendar together", async ({ app }) => {
    await nav(app, "/transactions");
    // The group's name and the picker name the stepped-to month...
    await stepBackAMonth(app);
    await expect(periodPicker(app)).toHaveValue("last-month");
    await expect(app.locator(".txn-countline-wrap [role=status]")).toContainText(PREV_MONTH);
    // ...and EVERY visible row falls inside it. This is the assertion the broken
    // build failed: the label said July while the rows were August.
    await expect
      .poll(async () => {
        const dates = await rowDates(app);
        return dates.length > 0 && dates.every((d) => /Jun\b/.test(d));
      }, { timeout: 15_000 })
      .toBe(true);
    // The filter panel's dates carry the same month, and the period control offers
    // to remove them. They are not repeated as chips: the period control owns them.
    await expect(app.getByTestId("txn-scope-clear")).toBeVisible();
    const filters = app.locator(".filter-toolbar").getByRole("button", { name: /^Filters/ });
    await openVia(app, filters, app.getByTestId("txn-presets"));
    const dateInputs = app.locator('[data-testid^="txn-filter-date-"]');
    await expect(dateInputs.nth(0)).toHaveValue(/^(2026-06-01|06\/01\/2026|Jun 1, 2026)$/);
    await expect(dateInputs.nth(1)).toHaveValue(/^(2026-06-30|06\/30\/2026|Jun 30, 2026)$/);
    await app.getByTestId("filter-panel-close").click();
    // The calendar is a projection of that same scope, not a third opinion.
    await app.getByTestId("txn-view-calendar").click();
    await expect(app.getByTestId("txn-cal-month")).toHaveText(PREV_MONTH);
    await expect(scopeBar(app)).toHaveAttribute("aria-label", PREV_MONTH);
  });

  test("the period survives leaving the page and coming back", async ({ app }) => {
    await nav(app, "/transactions");
    await stepBackAMonth(app);
    await nav(app, "/budgets");
    await nav(app, "/transactions");
    await expect(scopeBar(app)).toHaveAttribute("aria-label", PREV_MONTH);
    await expect
      .poll(async () => {
        const dates = await rowDates(app);
        return dates.length > 0 && dates.every((d) => /Jun\b/.test(d));
      }, { timeout: 15_000 })
      .toBe(true);
  });

  test("the period survives a reload", async ({ app }) => {
    await nav(app, "/transactions");
    const before = await savedGeneration(app);
    expect(before, "no autosave record to compare against").not.toBeNull();
    await stepBackAMonth(app);
    await waitForSaveAfter(app, before);
    await reloadApp(app);
    await nav(app, "/transactions");
    await expect(scopeBar(app)).toHaveAttribute("aria-label", PREV_MONTH);
    await expect(periodPicker(app)).toHaveValue("last-month");
  });

  test("This month and All dates return to their named states", async ({ app }) => {
    await nav(app, "/transactions");
    const scope = app.getByTestId("txn-scopebar");
    const period = scope.getByRole("combobox", { name: "Period", exact: true });
    const status = app.locator(".txn-countline-wrap [role=status]");
    // The current picker owns the ledger period; the older standalone label and
    // preset buttons no longer exist. Move through the same named states using
    // its options, including All dates.
    await period.selectOption("last-month");
    await expect(period).toHaveValue("last-month");
    await expect(period.locator("option:checked")).toHaveText("Last month");
    await expect(scope).toHaveAttribute("aria-label", PREV_MONTH);
    await expect(status).toContainText(PREV_MONTH);
    await expect.poll(async () => (await rowDates(app)).length > 0 && (await rowDates(app)).every((d) => /Jun\b/.test(d))).toBe(true);
    await period.selectOption("this-month");
    await expect(period).toHaveValue("this-month");
    await expect(period.locator("option:checked")).toHaveText("This month");
    await expect(scope).toHaveAttribute("aria-label", THIS_MONTH);
    await expect(status).toContainText(THIS_MONTH);
    const thisMonthRows = await rowDates(app);
    expect(thisMonthRows.length).toBeGreaterThan(0);
    await expect.poll(async () => (await rowDates(app)).every((d) => /Jul\b/.test(d))).toBe(true);
    await period.selectOption("all-dates");
    await expect(period).toHaveValue("all-dates");
    await expect(period.locator("option:checked")).toHaveText(/All dates/i);
    await expect(scope).toHaveAttribute("aria-label", /All dates/i);
    await expect(status).toContainText(/All dates/i);
    await expect.poll(async () => (await rowDates(app)).length >= thisMonthRows.length).toBe(true);
  });

  test("Ledger and Calendar are a pressed pair with a one-click way back", async ({ app }) => {
    await nav(app, "/transactions");
    // One radio group: exactly one of the two is checked at any time.
    const views = app.getByRole("radiogroup", { name: "Show as" });
    const ledger = views.getByTestId("txn-view-ledger");
    const calendar = views.getByTestId("txn-view-calendar");
    await expect(ledger).toHaveAttribute("aria-checked", "true");
    await expect(calendar).toHaveAttribute("aria-checked", "false");
    await calendar.click();
    await expect(calendar).toHaveAttribute("aria-checked", "true");
    await expect(ledger).toHaveAttribute("aria-checked", "false");
    await expect(app.locator(".txn-cal-weeks")).toBeVisible();
    // The way back is the visible pair, not a rediscovered overflow entry.
    await ledger.click();
    await expect(ledger).toHaveAttribute("aria-checked", "true");
    await expect(app.locator('tr[data-testid^="txn-row-"]').first()).toBeVisible();
    // And the calendar no longer hides in "⋯ More".
    const more = app.locator(String.raw`.add-wrap:has([data-testid="txn-more-btn"])`);
    const moreMenu = await openMenu(app, more, app.getByTestId("txn-more-btn"));
    await expect(moreMenu.locator(String.raw`[data-testid="txn-calendar-btn"]`)).toHaveCount(0);
  });

  test("the calendar carries a caption, not a second month stepper", async ({ app }) => {
    await nav(app, "/transactions");
    await app.getByTestId("txn-view-calendar").click();
    await expect(app.getByTestId("txn-cal-month")).toBeVisible();
    // Two identical month controls stacked is what this removed.
    await expect(app.getByTestId("txn-cal-prev")).toHaveCount(0);
    await expect(app.getByTestId("txn-cal-next")).toHaveCount(0);
    await expect(app.getByTestId("txn-cal-today")).toHaveCount(0);
  });

  test("picking a calendar day scopes the ledger to that day and says so", async ({ app }) => {
    await nav(app, "/transactions");
    const scope = app.getByTestId("txn-scopebar");
    const period = scope.getByRole("combobox", { name: "Period", exact: true });
    await period.selectOption("this-month");
    await expect(scope).toHaveAttribute("aria-label", THIS_MONTH);
    await app.getByTestId("txn-view-calendar").click();
    await expect(app.getByTestId("txn-cal-month")).toHaveText(THIS_MONTH);
    // Any in-month day with activity; the first enabled cell will do.
    const day = app.locator('[data-testid^="txn-cal-day-2026-07-"]:not([disabled])').first();
    const key = await day.getAttribute("data-date");
    await day.click();
    // Back on the ledger, scoped to exactly that day — and the label states the DAY,
    // not the month it sits in, because the rows are one day's worth.
    await expect(app.getByTestId("txn-view-ledger")).toHaveAttribute("aria-checked", "true");
    const pickedDate = new Date(`${key}T12:00:00Z`);
    const rowDate = pickedDate.toLocaleDateString("en-US", { month: "short", day: "numeric", timeZone: "UTC" });
    const selectedDate = `${rowDate}, ${pickedDate.getUTCFullYear()}`;
    // Date scope is stated by the period control; the generic filter summary
    // describes the other filters and need not exist for a date-only selection.
    await expect(scope).toHaveAttribute("aria-label", `Period shown: ${selectedDate}`);
    await expect(period.getByRole("option", { selected: true })).toHaveText(selectedDate);
    await expect.poll(async () => {
      const dates = await rowDates(app);
      return dates.length > 0 && dates.every((date) => date === rowDate);
    }).toBe(true);
    await expect(scope).not.toHaveAttribute("aria-label", THIS_MONTH);
  });

  test("the upcoming band steps aside outside a period containing today", async ({ app }) => {
    await nav(app, "/transactions");
    // It belongs to the present, so it shows on the current month, the default...
    await expect(app.getByTestId("txn-upcoming-strip")).toBeVisible();
    // ...and on an unbounded ledger.
    await periodPicker(app).selectOption("all-dates");
    await expect(scopeBar(app)).toHaveAttribute("aria-label", /all dates/i);
    await expect(app.getByTestId("txn-upcoming-strip")).toBeVisible();
    // Paged back a month, "upcoming" is answering a question the page is not asking.
    await stepBackAMonth(app);
    await expect(app.getByTestId("txn-upcoming-strip")).toHaveCount(0);
    // Returning to the current month brings it back.
    await app.getByTestId("txn-scope-next").click();
    await expect(scopeBar(app)).toHaveAttribute("aria-label", THIS_MONTH);
    await expect(app.getByTestId("txn-upcoming-strip")).toBeVisible();
  });
});

test.describe("C561 — Bulk Categorize needs a real choice", () => {
  test("Categorize is inert until a category is chosen, and cannot write a blank one", async ({ app }) => {
    await nav(app, "/transactions");
    const row = app.locator(String.raw`tr[data-testid^="txn-row-"]`).nth(4);
    await row.scrollIntoViewIfNeeded();
    // textContent on both sides: innerText normalizes whitespace and drops hidden
    // nodes, so comparing one against the other reports a difference where the DOM
    // has none.
    const cat = row.locator("td.td-cat");
    const before = await cat.textContent();
    await selectRow(app, row);
    const picker = app.getByTestId("bulk-category-picker");
    // The resting control is a PROMPT, not the destructive "No category" it used to be.
    await expect(picker).toHaveText("Category");
    // Picking from the list is the commit: there is no separate verb that could be
    // fired with nothing chosen.
    await expect(app.getByTestId("bulk-apply-category")).toHaveCount(0);
    await picker.click();
    const options = app.getByTestId("bulk-category-picker-option");
    await expect(options.first()).toBeVisible();
    // The ticket's AC is about the DATA: nothing in the list can write a blank.
    const blanks = (await options.allInnerTexts()).filter((t) => /^\s*(no category|category|choose a category)?\s*$/i.test(t));
    expect(blanks, "the bulk category list offers a blank choice").toEqual([]);
    // Dismissing the list without picking changes nothing, and the selection survives.
    await app.getByTestId("bulk-category-picker-search").press("Escape");
    await expect(options).toHaveCount(0);
    await expect(picker).toBeVisible();
    await expect.poll(() => cat.textContent(), { timeout: 5_000 }).toBe(before);
    // Clearing a category is a separate, named action rather than the default's job.
    await app.getByTestId("bulk-more-actions").click();
    await expect(app.getByTestId("bulk-clear-category")).toBeVisible();
  });

  test("choosing a category enables Categorize, and the result names count and category", async ({ app }) => {
    await nav(app, "/transactions");
    const row = app.locator(String.raw`tr[data-testid^="txn-row-"]`).nth(4);
    await row.scrollIntoViewIfNeeded();
    await selectRow(app, row);
    await app.getByTestId("bulk-category-picker").click();
    const option = app.getByTestId("bulk-category-picker-option").first();
    const chosen = (await option.innerText()).trim();
    await option.click();
    // The toast states BOTH figures, so the commit is verifiable without re-reading rows.
    const toast = app.locator(".toast-msg").first();
    await expect(toast).toContainText(chosen);
    await expect(toast).toContainText(/filed/i);
    await expect(toast).toContainText(/\b1\b/);
    await expect(row.locator("td.td-cat")).toContainText(chosen);
  });

  test("clearing a category asks first and says what it costs", async ({ app }) => {
    await nav(app, "/transactions");
    const row = app.locator(String.raw`tr[data-testid^="txn-row-"]`).nth(4);
    await row.scrollIntoViewIfNeeded();
    const cat = row.locator("td.td-cat");
    const before = await cat.textContent();
    await selectRow(app, row);
    await app.getByTestId("bulk-more-actions").click();
    await app.getByTestId("bulk-clear-category").click();
    await expect(dialog(app)).toBeVisible();
    await expect(dialog(app)).toContainText(/uncategorized/i);
    await expect(dialog(app)).toContainText(/budget|report/i);
    // Backing out changes nothing.
    await dialogCancel(app).click();
    await expect(dialog(app)).toHaveCount(0);
    await expect(app.getByTestId("bulk-category-picker")).toBeVisible(); // selection intact
    expect(await cat.textContent()).toBe(before);
  });
});

test.describe("C562 — excluding from reports is a confirmed, reversible change", () => {
  test("exclude asks, states that balances are unaffected, and can be backed out", async ({ app }) => {
    await nav(app, "/transactions");
    const row = await openRowMenu(app, { needs: "txn-toggle-exclude" });
    await clickRowMenuItem(app, row, "txn-toggle-exclude");
    await expect(dialog(app)).toBeVisible();
    // The boundary is the point: nothing about this row's own figures changes.
    await expect(dialog(app)).toContainText(/account balance stays the same/i);
    await expect(dialog(app)).toContainText(/budget/i);
    await dialogCancel(app).click();
    await expect(dialog(app)).toHaveCount(0);
    await expect(row).not.toHaveClass(/\btxn-excluded\b/);
  });

  test("confirming excludes it, and including it again is immediate and undoable", async ({ app }) => {
    await nav(app, "/transactions");
    const row = await openRowMenu(app, { needs: "txn-toggle-exclude" });
    await clickRowMenuItem(app, row, "txn-toggle-exclude");
    await dialogConfirm(app).click();
    // The row shows it two ways: its amount is struck through, and its details
    // mark says what the exclusion means.
    await expect(row).toHaveClass(/\btxn-excluded\b/);
    await expect(row.locator("td.td-amount").first()).toHaveCSS("text-decoration-line", "line-through");
    await expect(row.getByTestId("txn-row-info")).toHaveAttribute("aria-label", /left out of budgets and reports/i);
    // Both directions post an undoable toast naming the reversal path.
    await expect(app.locator(".toast").first()).toContainText(/undo/i);
    // The menu entry flips, and the restorative direction needs no confirmation.
    const reopened = await openMenu(app, row, row.locator(String.raw`[data-testid^="txn-kebab-"]`));
    await expect(reopened.locator(String.raw`[data-testid="txn-toggle-exclude"]`)).toHaveText(/include in reports/i);
    await clickRowMenuItem(app, row, "txn-toggle-exclude");
    await expect(dialog(app)).toHaveCount(0);
    await expect(row).not.toHaveClass(/\btxn-excluded\b/);
    await expect(row.locator('[data-testid="txn-row-info"][aria-label*="left out of budgets"]')).toHaveCount(0);
  });
});

test.describe("C563 — editing a row is visible and keyboard-reachable", () => {
  test("every row carries a named Edit control that opens the editor", async ({ app }) => {
    await nav(app, "/transactions");
    const rows = app.locator(String.raw`tr[data-testid^="txn-row-"]`);
    const row = rows.nth(4);
    await row.scrollIntoViewIfNeeded();
    // The description is the row's visible Edit button; no row is without one.
    await expect(rows.getByTestId("txn-description-edit")).toHaveCount(await rows.count());
    const edit = row.getByTestId("txn-description-edit");
    await expect(edit).toBeVisible();
    // Named for assistive tech, and it names the transaction it edits.
    const text = (await edit.innerText()).trim();
    await expect(edit).toHaveAttribute("aria-label", /^Edit .+/);
    expect(await edit.getAttribute("aria-label")).toContain(text);
    await edit.click();
    await expect(app.getByTestId("txn-edit-amount")).toBeVisible();
  });

  test("the Edit control is in the tab order and does not swallow the kebab", async ({ app }) => {
    await nav(app, "/transactions");
    const row = app.locator(String.raw`tr[data-testid^="txn-row-"]`).nth(4);
    await row.scrollIntoViewIfNeeded();
    const edit = row.getByTestId("txn-description-edit");
    // Reachable by keyboard — the <tr> click target never was.
    await edit.focus();
    await expect(edit).toBeFocused();
    await expect(edit).not.toHaveAttribute("tabindex", "-1");
    // The kebab fits its cell and still opens, with Edit as the menu's first entry.
    const box = await row.locator("td.td-actions").boundingBox();
    const kebab = await row.locator('[data-testid^="txn-kebab-"]').boundingBox();
    expect(kebab.x + kebab.width).toBeLessThanOrEqual(box.x + box.width + 1);
    const menu = await openMenu(app, row, row.locator(String.raw`[data-testid^="txn-kebab-"]`));
    await expect(menu.getByRole("menuitem").first()).toHaveAttribute("data-testid", "txn-rowedit");
    await menu.getByTestId("txn-rowedit").click();
    await expect(app.getByTestId("txn-edit-amount")).toBeVisible();
  });

  test("Enter on the focused Edit control opens the editor", async ({ app }) => {
    await nav(app, "/transactions");
    const row = app.locator(String.raw`tr[data-testid^="txn-row-"]`).nth(4);
    await row.scrollIntoViewIfNeeded();
    await row.getByTestId("txn-description-edit").focus();
    await app.keyboard.press("Enter");
    await expect(app.getByTestId("txn-edit-amount")).toBeVisible();
  });
});

test.describe("C564 — Split from receipt never no-ops silently", () => {
  test("without an inference key it explains what is needed instead of doing nothing", async ({ app }) => {
    await nav(app, "/transactions");
    await openSplit(app);
    await app.getByTestId("txn-receipt-split-open").click();
    // Nothing on screen need change on activation, so silence is indistinguishable
    // from a broken feature. Whichever branch is taken — no key, no resolvable
    // transaction, or a browser that declined the file picker — it must SAY so,
    // and say something about this flow rather than leaving a stale toast to
    // satisfy the assertion.
    await expect(app.locator(".toast-msg").first()).toBeVisible();
    await expect(app.locator(".toast-msg").first()).toContainText(
      /receipt|OpenAI key|file picker/i,
    );
  });
});

test.describe("C565 — a payment-link dialog cannot save a no-op", () => {
  test("Save is disabled on an unlinked charge and explains the required choice", async ({ app }) => {
    await nav(app, "/transactions");
    await openPaymentLink(app);
    await expect(app.getByTestId("txnlink-save")).toBeVisible();
    await expect(app.getByTestId("txnlink-save")).toBeDisabled();
    await expect(app.getByTestId("txnlink-nothing")).toContainText(/choose a bill or subscription/i);
  });

  test("choosing a real target enables Save", async ({ app }) => {
    await nav(app, "/transactions");
    await openPaymentLink(app);
    // The bill picker is a button opening a list portalled to <body>; option 0
    // is "Not a bill payment", so option 1 is the first real target.
    const picker = app.getByTestId("txnlink-bill-select");
    await expect(picker).toBeVisible();
    await picker.click();
    await app.locator("[id^=txnlink-bill-select-option-]").nth(1).click();
    await expect(app.getByTestId("txnlink-save")).toBeEnabled();
    await expect(app.getByTestId("txnlink-preview")).toBeVisible();
  });
});

test.describe("C566 — a split with an unfinished line is neither balanced nor saveable", () => {
  // The dialog opens without error messages and validates when Save is pressed, so
  // "withheld" here means Save refuses the draft, says why, and keeps it open.
  test("the seeded blank line is named, and Save is withheld", async ({ app }) => {
    await nav(app, "/transactions");
    await openSplit(app);
    // An untouched draft does not claim balance: it says what is still unassigned.
    await expect(app.getByTestId("split-remainder")).toContainText(/left to assign/i);
    await expect(app.getByTestId("split-remainder")).not.toHaveText(/^\s*balanced\s*$/i);
    await app.getByTestId("split-save").click();
    await expect(app.getByTestId("split-editor").getByRole("alert")).toContainText(/at least two categories/i);
    await expect(app.getByTestId("split-editor")).toBeVisible();
  });

  test("a half-filled line is called out and still blocks Save", async ({ app }) => {
    await nav(app, "/transactions");
    await openSplit(app);
    // The first line takes the whole charge; the second has a category and no
    // amount: started, not finished.
    const total = await unassigned(app);
    await categorizeFirstLine(app);
    await app.getByTestId("split-amt-0").fill((total / 100).toFixed(2));
    await app.getByTestId("split-cat-1").selectOption({ index: 1 });
    await app.getByTestId("split-save").click();
    await expect(app.getByTestId("split-remainder")).toContainText(/add a category and amount to this row/i);
    await expect(app.getByTestId("split-editor").getByRole("alert")).toBeVisible();
    await expect(app.getByTestId("split-editor")).toBeVisible();
  });

  test("finishing every line enables Save and the split persists", async ({ app }) => {
    await nav(app, "/transactions");
    const row = await openSplit(app);
    const { half, rest } = await finishSplit(app);
    await expect(app.getByTestId("split-save")).toBeEnabled();
    await app.getByTestId("split-save").click();
    await expect(app.getByTestId("split-editor")).toHaveCount(0);
    // Reopening the same row shows both saved lines.
    await clickRowMenuItem(app, row, "txn-split-open");
    await expect(app.getByTestId("split-amt-0")).toHaveValue(half);
    await expect(app.getByTestId("split-amt-1")).toHaveValue(rest);
  });

  test("Enter still commits the draft rather than discarding it", async ({ app }) => {
    await nav(app, "/transactions");
    await openSplit(app);
    await finishSplit(app);
    await expect(app.getByTestId("split-save")).toBeEnabled();
    // Moving the footer into the editor body must not change what the keyboard
    // does. Enter from a field submits the form; the panel's fallback would have
    // been "no save handler, so close" — silently discarding the draft.
    await app.getByTestId("split-amt-1").press("Enter");
    await expect(app.getByTestId("split-editor")).toHaveCount(0);
    await expect(app.locator(".toast-msg").first()).toContainText(/split/i);
  });
});

test.describe("C567 — a read-only history modal offers nothing to save", () => {
  test("the footer is a single Close", async ({ app }) => {
    await nav(app, "/transactions");
    const row = app.locator(String.raw`tr[data-testid^="txn-row-"]`).nth(4);
    await row.scrollIntoViewIfNeeded();
    // History lives in the editor's Tools menu, so its dialog opens over the editor.
    await openRowEditor(app, row);
    await openVia(app, app.getByTestId("txn-edit-more-actions"), app.getByTestId("txn-history-open"));
    await app.getByTestId("txn-history-open").click();
    await expect(app.getByTestId("txn-history-panel")).toBeVisible();
    const history = app.getByRole("dialog").filter({ has: app.getByTestId("txn-history-panel") }).last();
    const foot = history.locator(".set-foot button");
    await expect(foot).toHaveCount(1);
    await expect(foot.first()).toHaveText(/close/i);
    // Specifically: no Save that could only ever do nothing.
    await expect(history.getByTestId("flip-save")).toHaveCount(0);
  });
});

test.describe("C568 — quick-filter counts describe the current view", () => {
  test("the counts shrink to the searched cohort and say what they count", async ({ app }) => {
    await nav(app, "/transactions");
    const readCounts = async () =>
      app.evaluate(() =>
        [...document.querySelectorAll('[data-testid^="txn-preset-"]')].map((c) =>
          Number((c.getAttribute("aria-label") || "").match(/(\d+) in the current view/)?.[1] ?? -1),
        ),
      );
    const filters = app.locator(".filter-toolbar").getByRole("button", { name: /^Filters/ });
    await openVia(app, filters, app.getByTestId("txn-presets"));
    const wide = await readCounts();
    // -1 means the accessible name did not carry a count at all — the chip would
    // then be announcing a bare number with no population, which is the defect.
    expect(wide.length, "no preset chips found").toBeGreaterThan(0);
    expect(wide.includes(-1), "a preset chip's accessible name carries no count").toBe(false);
    expect(wide.some((n) => n > 0)).toBe(true);
    // The note qualifies the figures at rest, not on hover.
    await expect(app.getByTestId("txn-presets-note")).toContainText(/current search and filters/i);
    // A search that matches a small cohort must pull every count down with it.
    await app.locator("input.fctrl-input").fill("Car payment");
    await expect
      .poll(async () => {
        const narrow = await readCounts();
        return narrow.length === wide.length && narrow.every((n, i) => n <= wide[i]) && narrow.some((n, i) => n < wide[i]);
      }, { timeout: 15_000 })
      .toBe(true);
  });
});

test.describe("the Amount column sorts by the figure it displays", () => {
  test("ascending runs most-negative to most-positive, not by size", async ({ app }) => {
    await nav(app, "/transactions");
    // Sort by Amount ascending. The first click takes the column's default
    // direction (descending), so click until the header reports ascending — read
    // through evaluate so a second `.txn-table` on the page cannot trip strict mode.
    const amountSort = () =>
      app.evaluate(() => {
        const th = [...document.querySelectorAll(".txn-table thead th")].find(
          (h) => h.textContent.trim().startsWith("Amount"),
        );
        return th ? th.getAttribute("aria-sort") : null;
      });
    // The re-sort is deferred a macrotask so the busy state paints first, so a
    // read taken straight after the click sees the PREVIOUS direction. Poll the
    // header's own state and click only while it is not yet ascending; the column
    // cycles none → descending → ascending, so this settles in two clicks.
    const amountHeader = app
      .locator(".txn-table thead th", { hasText: "Amount" })
      .first()
      .locator("button.th-sort");
    await expect
      .poll(async () => {
        if ((await amountSort()) === "ascending") return "ascending";
        await amountHeader.click().catch(() => {});
        await app.waitForTimeout(800);
        return amountSort();
      }, { timeout: 30_000 })
      .toBe("ascending");
    // The column in force keeps its title beside the sort arrow.
    await expect(app.locator(".txn-table thead th[aria-sort=ascending] button.th-sort")).toHaveText("Amount");

    // Read the displayed figures. A minus sign (U+2212) is the ledger's notation for
    // money out, so "−$620.00" is -620; a transfer is printed without a sign. The
    // sort must agree with THAT reading.
    const values = await app.evaluate(() =>
      [...document.querySelectorAll('tr[data-testid^="txn-row-"] td.td-amount')].map((td) => {
        const raw = td.textContent.trim();
        const n = Number(raw.replace(/[^0-9.]/g, ""));
        return /^[(\u2212-]/.test(raw) ? -n : n;
      }),
    );
    expect(values.length).toBeGreaterThan(2);
    expect(values.some((v) => v < 0), "no row read as money out").toBe(true);
    // Non-decreasing down the column. Under the old magnitude ordering a small
    // expense preceded a large one and income was interleaved throughout.
    const sorted = [...values].sort((a, b) => a - b);
    expect(values, `column is not in ascending order: ${values.slice(0, 8)}`).toEqual(sorted);
  });
});

test.describe("a hidden column cannot order the table", () => {
  test("hiding the sorted column returns the rows to newest-first, and showing it restores the sort", async ({ app }) => {
    await nav(app, "/transactions");
    const amountSort = () =>
      app.evaluate(() => {
        const th = [...document.querySelectorAll(".txn-table thead th")].find(
          (h) => h.textContent.trim().startsWith("Amount"),
        );
        return th ? th.getAttribute("aria-sort") : null;
      });
    // Sort by Amount (any direction — the point is that a sort is in force).
    await app.locator(".txn-table thead th", { hasText: "Amount" }).first().locator("button.th-sort").click();
    await expect.poll(amountSort, { timeout: 15_000 }).not.toBe("none");
    const sortedFirst = await app.locator('tr[data-testid^="txn-row-"]').first().getAttribute("data-testid");

    // Hide the Amount column.
    await clickToolbarMenuItem(app, "txn-columns-btn");
    await app.getByTestId("col-toggle-amount").click();
    await expect(app.locator(".txn-table thead th", { hasText: "Amount" })).toHaveCount(0);
    await app.keyboard.press("Escape");

    // Some header must own the order. Previously NO header carried a sort while
    // the rows stayed in amount order — an arrangement the page never stated.
    // Polled, not read once: the table re-renders after the column toggle, and a
    // single evaluate can land between "amount header gone" and "date header
    // marked", reading zero for a reason that is not the defect.
    await expect
      .poll(
        () =>
          app.evaluate(
            () =>
              [...document.querySelectorAll(".txn-table thead th")]
                .map((h) => h.getAttribute("aria-sort"))
                .filter((s) => s && s !== "none").length,
          ),
        { timeout: 15_000 },
      )
      .toBe(1);
    await expect(app.locator(".txn-table thead th", { hasText: "Date" }).first()).toHaveAttribute(
      "aria-sort",
      "descending",
    );

    // Showing the column again restores the sort rather than making the user
    // re-pick it — the stored preference was never discarded.
    await clickToolbarMenuItem(app, "txn-columns-btn");
    await app.getByTestId("col-toggle-amount").click();
    await app.keyboard.press("Escape");
    await expect.poll(amountSort, { timeout: 15_000 }).not.toBe("none");
    await expect
      .poll(() => app.locator('tr[data-testid^="txn-row-"]').first().getAttribute("data-testid"), { timeout: 15_000 })
      .toBe(sortedFirst);
  });
});

test.describe("the header checkbox selects every row in view", () => {
  test("it selects all shown rows, then clears them", async ({ app }) => {
    await nav(app, "/transactions");
    const box = app.getByTestId("txn-select-all-visible");
    await expect(box).toBeVisible();
    await expect(box).not.toBeChecked();

    const rowBoxes = app.locator('tr[data-testid^="txn-row-"] input[type=checkbox]');
    const shown = await rowBoxes.count();
    expect(shown).toBeGreaterThan(1);

    await box.click();
    await expect(box).toBeChecked();
    // Every row on screen, not merely some of them.
    await expect
      .poll(async () => {
        let n = 0;
        for (let i = 0; i < shown; i++) if (await rowBoxes.nth(i).isChecked()) n++;
        return n;
      }, { timeout: 15_000 })
      .toBe(shown);
    // And the bulk bar agrees about the count.
    await expect(app.getByTestId("bulk-category-picker")).toBeVisible();
    await expect(app.locator(".bulk-count")).toHaveText(`${shown} selected`);

    // Clicking again clears them.
    await box.click();
    await expect(box).not.toBeChecked();
    await expect
      .poll(async () => {
        let n = 0;
        for (let i = 0; i < shown; i++) if (await rowBoxes.nth(i).isChecked()) n++;
        return n;
      }, { timeout: 15_000 })
      .toBe(0);
  });

  test("a partial selection shows the middle state, not an empty box", async ({ app }) => {
    await nav(app, "/transactions");
    // A mid-list row, not the first: the sticky header overlays the top rows and
    // can swallow the click (the same hazard splits.spec documents).
    const rowBoxes = app.locator('tr[data-testid^="txn-row-"] input[type=checkbox]');
    const one = rowBoxes.nth(3);
    await one.scrollIntoViewIfNeeded();
    await expect.poll(async () => {
      if (!(await one.isChecked())) await one.click().catch(() => {});
      return one.isChecked();
    }, { timeout: 20_000 }).toBe(true);
    const box = app.getByTestId("txn-select-all-visible");
    // An unchecked box over a partial selection would claim nothing is selected;
    // `indeterminate` is a property, so this is read off the element itself.
    await expect
      .poll(() => box.evaluate((el) => el.indeterminate), { timeout: 15_000 })
      .toBe(true);
    await expect(box).not.toBeChecked();
    // From partial, one click completes the selection rather than clearing it.
    await box.click();
    await expect(box).toBeChecked();
    await expect.poll(() => box.evaluate((el) => el.indeterminate)).toBe(false);
  });
});

test.describe("C569 — the ledger says it is re-sorting", () => {
  test("aria-busy and the column spinner hold across the re-sort", async ({ app }) => {
    await nav(app, "/transactions");
    const table = app.locator(".txn-table").first();
    const header = app.locator(".txn-table th button.th-sort").first();
    // The busy window is short by design, so it is watched with a FRAME-polled
    // predicate armed BEFORE the click rather than sampled in a loop after it. A
    // sampling loop that happens to miss the window would report "never busy" on a
    // correct build — the flake would look exactly like the bug.
    const sawBusy = app.waitForFunction(
      () => {
        const t = document.querySelector(".txn-table");
        // The two signals must agree in the same frame: a spinner without the
        // table marked busy would announce nothing to assistive tech.
        return !!t && t.getAttribute("aria-busy") === "true" && !!t.querySelector(".dt-spin");
      },
      null,
      { timeout: 15_000, polling: "raf" },
    );
    await header.click();
    await sawBusy;
    // It is transient, not stuck, and the rows survive the transition.
    await expect.poll(() => table.getAttribute("aria-busy"), { timeout: 15_000 }).toBeNull();
    await expect(app.locator(".txn-table .dt-spin")).toHaveCount(0);
    await expect(app.locator('tr[data-testid^="txn-row-"]').first()).toBeVisible();
  });
});

test.describe("C570 — every category picker names the full path", () => {
  test("bulk categorize lists qualified paths, sorted, behind a prompt", async ({ app }) => {
    await nav(app, "/transactions");
    const row = app.locator(String.raw`tr[data-testid^="txn-row-"]`).nth(4);
    await row.scrollIntoViewIfNeeded();
    // The bulk bar is a tile the surface adds once a selection exists, so wait for
    // it rather than reading the DOM in the same tick as the click.
    await selectRow(app, row);
    const picker = app.getByTestId("bulk-category-picker");
    await expect(picker).toHaveText("Category");
    await picker.click();
    const options = app.getByTestId("bulk-category-picker-option");
    await expect(options.nth(1)).toBeVisible();
    const opts = await options.allInnerTexts();
    // A nested category shows its parent, so two leaves with the same name differ.
    expect(opts.some((t) => t.includes(" > ")), `no qualified path in ${opts.slice(0, 8)}`).toBe(true);
    expect(opts, "the bulk category list is not in order").toEqual([...opts].sort((a, b) => a.localeCompare(b)));
  });

  test("the split editor lists qualified paths", async ({ app }) => {
    await nav(app, "/transactions");
    const row = await openRowMenu(app);
    await clickRowMenuItem(app, row, "txn-split-open");
    const opts = await app.evaluate(() =>
      [...document.querySelectorAll('[data-testid="split-cat-1"] option')].map((o) => o.text),
    );
    expect(opts.some((t) => t.includes(" > "))).toBe(true);
  });

  test("quick-add lists qualified paths", async ({ app }) => {
    await nav(app, "/transactions");
    await openAddTransaction(app, app.getByTestId("txn-add-amount"));
    const opts = await app.evaluate(() =>
      [...document.querySelectorAll('[data-testid="txn-add-category"] option')].map((o) => o.text),
    );
    expect(opts.some((t) => t.includes(" > "))).toBe(true);
  });
});

test.describe("C571 — duplicate review names what survives", () => {
  test("merge names the kept entry, the count and the real recovery path", async ({ app }) => {
    await nav(app, "/transactions");
    await clickToolbarMenuItem(app, "txn-dupes-btn");
    const merge = app.getByTestId("dup-merge-btn").first();
    // The seeded household may hold no duplicate group at the pinned clock; the
    // copy is still worth locking down when one exists, and skipping is honest
    // about the gap rather than asserting against an empty panel.
    if (!(await merge.count())) test.skip(true, "the seeded dataset has no duplicate group");
    await expect(merge).toBeVisible();
    await merge.click();
    await expect(dialog(app)).toBeVisible();
    await expect(dialog(app)).toContainText(/stays/i);
    await expect(dialog(app)).toContainText(/(copy is|copies are) removed/i);
    // The old copy claimed "this can't be undone" while the code captured an undo
    // point. The confirmation now describes the recovery that actually exists.
    await expect(dialog(app)).toContainText(/undo this from Activity/i);
    await expect(dialogConfirm(app)).toHaveText(/merge into one/i);
    await dialogCancel(app).click();
  });

  test("deleting a duplicate names the copy and leaves the kept entry alone", async ({ app }) => {
    await nav(app, "/transactions");
    await clickToolbarMenuItem(app, "txn-dupes-btn");
    const del = app.getByTestId("dup-delete-btn").first();
    if (!(await del.count())) test.skip(true, "the seeded dataset has no deletable duplicate copy");
    await del.click();
    await expect(dialog(app)).toBeVisible();
    // Both entries are named: the one removed and the one that stays.
    await expect(dialog(app)).toContainText(/remove the copy “.+” on .+, and keep “.+” on /i);
    await expect(dialog(app)).toContainText(/kept entry is untouched/i);
    await expect(dialog(app)).toContainText(/undo this from the toast or from Activity/i);
    await expect(dialog(app)).not.toContainText(/can't be undone/i);
    await dialogCancel(app).click();
  });
});

test.describe("C572 — the row menu communicates risk before activation", () => {
  test("entries are grouped by cost, in order, with the destructive ones marked", async ({ app }) => {
    await nav(app, "/transactions");
    const row = await openRowMenu(app);
    const shape = await app.evaluate(() => {
      const menu = [...document.querySelectorAll(".add-menu")].find((m) => !m.classList.contains("hidden-menu"));
      if (!menu) return null;
      return {
        sections: [...menu.querySelectorAll(".add-menu-section")].map((s) => s.textContent.trim()),
        exclude: [...menu.querySelectorAll(".add-item")]
          .find((x) => x.dataset.testid === "txn-toggle-exclude")?.classList.contains("danger"),
        del: [...menu.querySelectorAll(".add-item")]
          .find((x) => x.dataset.testid === "txn-delete")?.classList.contains("danger"),
      };
    });
    expect(shape.sections).toEqual(["Organize", "Link", "Budgets and reports", "Delete"]);
    // Risk is legible from the item itself, not only from its position. Excluding is
    // reversible and confirmed first, so only Delete wears the destructive look.
    expect(shape.exclude, "a reversible exclusion should not read as destructive").toBe(false);
    expect(shape.del, "Delete should read as destructive").toBe(true);
    // Creating a rule moved to the editor's Tools menu; it is routine there too.
    await app.keyboard.press("Escape");
    await expect(openMenuIn(row)).toHaveCount(0);
    await openRowEditor(app, row);
    await openVia(app, app.getByTestId("txn-edit-more-actions"), app.getByTestId("txn-create-rule"));
    await expect(app.getByTestId("txn-create-rule")).not.toHaveClass(/\bdanger\b/);
  });

  test("the grouped menu stays usable at a narrow width", async ({ app }) => {
    await app.setViewportSize({ width: 860, height: 900 });
    await nav(app, "/transactions");
    await settle(app);
    const row = await openRowMenu(app, { needs: "txn-delete" });
    const del = row.locator('[data-testid="txn-delete"]');
    await expect(del).toBeVisible();
    // Inside the viewport, not clipped off the right edge.
    const box = await del.boundingBox();
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(860);
  });
});
