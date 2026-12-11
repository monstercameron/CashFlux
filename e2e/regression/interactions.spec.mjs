// interactions.spec.mjs — per-page interaction regressions. Each test drives a
// real user action and asserts the RESULT (not just "the page loaded"), pinning a
// specific fixed bug so it can't silently regress. Ported from the v1 wave-1/2
// bespoke scripts onto the Playwright runner with web-first waits.
import { test, expect, nav, setTheme, openVia } from "./fixtures.mjs";

// The ledger's search box on /transactions.
const LEDGER_SEARCH = "filter-toolbar-search";

// The row's menu nests the payment links under "Link to…". Each step retries
// until its target shows, since the ledger can still be re-rendering after a
// route change and drop a click.
async function openRowLinkItem(row, itemTestId) {
  await row.scrollIntoViewIfNeeded();
  const links = row.getByTestId("txn-link-open");
  await openVia(row.page(), row.locator('[data-testid^="txn-kebab-"]'), links);
  const item = row.getByTestId(itemTestId);
  await openVia(row.page(), links, item);
  await item.click();
}

// chooseBill picks an account in the payment-link dialog's bill picker: a button
// that opens a searchable list portalled to <body>. With a name it searches and
// clicks that account; without one it clicks the first account (option 0 is the
// "Not a bill payment" way out). It returns the chosen label.
async function chooseBill(app, name) {
  await app.getByTestId("txnlink-bill-select").click();
  if (name) {
    await app.locator("#txnlink-bill-select-search").fill(name);
    await app.getByRole("option", { name, exact: true }).click();
    return name;
  }
  const first = app.locator("[id^=txnlink-bill-select-option-]").nth(1);
  const label = (await first.innerText()).trim();
  await first.click();
  return label;
}

// firstDebt reads the first debt card's account id and name off the Debt page.
async function firstDebt(app) {
  await nav(app, "/debt");
  const card = app.locator('[data-testid^="debt-card-"]').first();
  const acctId = (await card.getAttribute("data-testid")).replace("debt-card-", "");
  const name = (await card.locator(".debt-name").innerText()).trim();
  return { acctId, name };
}

// The shared toolbar's Filters trigger, named by the panel it discloses.
const FILTERS_TRIGGER = '.filter-toolbar [aria-controls="filter-inline-panel"]';

// openLedgerTool chooses an entry from the Transactions toolbar's "More" menu.
async function openLedgerTool(app, itemTestId) {
  const item = app.getByTestId(itemTestId);
  await openVia(app, app.getByTestId("txn-more-btn"), item);
  await item.click();
}

test.describe("wave-1 fixes", () => {
  test("todo: adding a task refreshes the list and toasts", async ({ app }) => {
    await nav(app, "/todo");
    // Open the add-task form via the page's own visible "Add task" affordance
    // (data-testid=todo-add) — not the global "+" menu's hidden "New task" item.
    await app.getByTestId("todo-add").first().click();
    const title = app.locator("#task-add");
    await expect(title).toBeVisible();
    await title.fill("AAA regression check task");
    // Wait until the value is actually committed before submitting — under CPU
    // contention the fill can lag the click.
    await expect(title).toHaveValue("AAA regression check task");
    // The list pages at 20 and sorts by due date, and the seed already holds more
    // dated work than that. Due today puts the new task on the page in view, so
    // the assertion below is still about the list refreshing on its own.
    await app.getByRole("dialog").getByLabel("Due date", { exact: true }).fill("2026-07-01");
    await app.getByTestId("task-add-submit").click();
    // The new task appears (data-revision bump) and a toast confirms — both async
    // re-renders, so give them headroom beyond the default expect timeout.
    await expect(app.locator("#main")).toContainText("AAA regression check task", { timeout: 20_000 });
    await expect(app.locator("body")).toContainText(/task added/i, { timeout: 20_000 });
  });

  // MIGRATED to rhythm.spec.mjs — /bills and /subscriptions now render the one
  // unified Bills & recurring surface, so both of these assertions were reading a
  // page that no longer exists:
  //
  //   - "a liability + its recurring flow are not double-counted" counted a name's
  //     occurrences in the whole page text, which the merged surface legitimately
  //     shows twice (agenda row + roster row). The invariant itself is now enforced
  //     by bills.DedupeObligations and is asserted per due date, plus the anchor
  //     chip that proves the fold kept the liability's identity.
  //   - "share is sane / planned recurring isn't flagged cancellable" read the old
  //     subscriptions panel's share bar; shares are now the roster's %-of-outflow
  //     spine.
  test("investments: holdings carry real security-type badges", async ({ app }) => {
    await nav(app, "/investments");
    await expect(app.locator("#main")).toContainText(/mutual fund|etf|stock/i);
  });

  test("budgets: no '1 budgets are over' plural bug", async ({ app }) => {
    await nav(app, "/budgets");
    await expect(app.locator("#main")).not.toContainText(/\b1 budgets are over\b/i);
  });

  test("light theme: meter track is not the fixed dark hex", async ({ app }) => {
    await setTheme(app, "light");
    await nav(app, "/allocate");
    const bar = app.locator("#main .cf-bar, #main [role='meter']").first();
    if (await bar.count()) {
      const bg = await bar.evaluate((el) => getComputedStyle(el).backgroundColor);
      expect(bg, "meter track must not be the hardcoded dark #232325 in light theme").not.toBe("rgb(35, 35, 37)");
    }
  });
});

test.describe("wave-2 fixes", () => {
  test("custom-page list rows show a distinguishing date sub-line", async ({ app }) => {
    await nav(app, "/p/side-hustle");
    // No leading \b: innerText concatenates the row label with the sub-line
    // ("revenueApr 23, 2026"), so a word boundary before the month never matches.
    await expect(app.locator("#main")).toContainText(
      /(jan|feb|mar|apr|may|jun|jul|aug|sep|oct|nov|dec)\s+\d{1,2},\s+20\d\d/i,
    );
  });

  test("costs chart plots positive magnitudes (no negative $ axis)", async ({ app }) => {
    await nav(app, "/p/priya-business");
    // Custom-page tiles below the fold hydrate ~300ms after first paint (useAfterSettle),
    // so wait for the costs tile to mount before inspecting its axis.
    await app
      .waitForFunction(
        () => [...document.querySelectorAll("*")].some(
          (e) => e.textContent && e.textContent.trim() === "Shop costs (live, 12 months)",
        ),
        null,
        { timeout: 8000 },
      )
      .catch(() => {});
    const hasNeg = await app.evaluate(() => {
      const tiles = [...document.querySelectorAll("*")].filter(
        (e) => e.textContent && e.textContent.trim() === "Shop costs (live, 12 months)",
      );
      if (!tiles.length) return "no-tile";
      let card = tiles[0];
      for (let i = 0; i < 6 && card && !card.querySelector("svg"); i++) card = card.parentElement;
      if (!card) return "no-card";
      return /[-−]\s?\$/.test(card.innerText || "") ? "HAS_NEG" : "positive";
    });
    expect(hasNeg, "costs chart should read positive").toBe("positive");
  });

  test("Settings Cloud: backend defaults off and live actions are hidden", async ({ app }) => {
    await nav(app, "/settings");
    await app.locator(".settings-page .set-tab-strip button", { hasText: "Cloud" }).first().click();
    const main = app.locator("#main");
    const status = app.getByTestId("sync-status-card");
    await expect(status).toContainText("Sync is off");
    await expect(status).toContainText("Your changes stay on this device");
    // Off is turned on through setup; there is nothing to pause or delete until then.
    await expect(app.getByTestId("cloud-setup-start")).toBeVisible();
    await expect(app.getByTestId("cloud-danger")).toHaveCount(0);
    await expect(app.getByTestId("sync-now")).toHaveCount(0);
    await expect(main).not.toContainText(/test connection/i);
    await expect(main).not.toContainText(/sync now/i);
    await expect(main).not.toContainText(/upload key/i);
  });

  test("Settings Advanced: single-language picker is hidden with a hint", async ({ app }) => {
    await nav(app, "/settings");
    await app.locator(".settings-page .set-tab-strip button", { hasText: "Advanced" }).first().click();
    await expect(app.locator("#main")).toContainText(/only language installed/i);
    await expect(
      app.locator(".settings-page select[title='Display language'], .settings-page select[aria-label='Display language']"),
    ).toHaveCount(0);
  });
});

test.describe("payment linkage", () => {
  // Open a mid-list row's ⋯ menu and click one of its "Mark as…" items. A mid-list row
  // (nth 6) avoids row 1, which sits under the sticky topbar/toolbar where the click
  // auto-scroll parks the menu item under the sticky chrome.
  async function openLinkModal(app, itemTestId) {
    await openRowLinkItem(app.locator('tr[data-testid^="txn-row-"]').nth(6), itemTestId);
    await expect(app.getByTestId("txnlink-summary")).toBeVisible();
    // The FlipPanel does a ~550ms 3D flip; wait past it so the picker inside isn't
    // mid-transform (transforming elements read as "not stable" to Playwright clicks).
    await app.waitForTimeout(600);
  }

  test("bill: mark via the flip modal → the account shows it and drills to it", async ({ app }) => {
    // The picker shows names, not ids, so read a debt's id and name first.
    const { acctId, name } = await firstDebt(app);
    expect(acctId).toBeTruthy();

    await nav(app, "/transactions");
    await openLinkModal(app, "txn-markbill-open");
    await expect(app.getByTestId("txnlink-bill-select")).toBeVisible();
    await chooseBill(app, name);
    await expect(app.getByTestId("txnlink-bill-select")).toHaveText(name);
    await app.getByTestId("txnlink-save").click();

    // The Accounts page shows a bill-payment line on that account (works for any
    // account, not only debts), and its link drills to exactly the one we marked.
    await nav(app, "/accounts");
    // The line sits in the account row's details drawer.
    await app.getByTestId(`acct-details-toggle-${acctId}`).click();
    await expect(app.locator(`[data-testid="acct-bill-${acctId}"]`)).toBeVisible();
    await app.locator(`[data-testid="acct-bill-link-${acctId}"]`).click();
    await expect(app.locator('#main[data-route="/transactions"]').first()).toBeVisible();
    await expect(app.locator('tr[data-testid^="txn-row-"]')).toHaveCount(1);
  });

  test("bill: a liability still shows the payment on the Debt page", async ({ app }) => {
    // Read a real liability off the Debt page so the account we link is a debt.
    const { acctId, name: debtName } = await firstDebt(app);
    expect(debtName.length).toBeGreaterThan(0);

    await nav(app, "/transactions");
    await openLinkModal(app, "txn-markbill-open");
    await chooseBill(app, debtName);
    await app.getByTestId("txnlink-save").click();

    await nav(app, "/debt");
    await expect(app.locator(`[data-testid="debt-bill-${acctId}"]`)).toBeVisible();
    await app.locator(`[data-testid="debt-bill-link-${acctId}"]`).click();
    await expect(app.locator('#main[data-route="/transactions"]').first()).toBeVisible();
    await expect(app.locator('tr[data-testid^="txn-row-"]')).toHaveCount(1);
  });

  // MIGRATED to rhythm.spec.mjs — the subscription half of this pair read
  // `.sub-row .sub-drill` and `sub-pay-*`, the retired subscriptions-panel
  // vocabulary. The linkage itself is asserted there as a durable round-trip
  // through the flip modal; the "last paid" line it used to drill from has no
  // home on the unified surface (recorded as a gap, not silently dropped).
});

test.describe("account class override", () => {
  test("an Other-type account can be counted as a liability", async ({ app }) => {
    await nav(app, "/accounts");
    // Open the add-account form via the top-bar "+" menu.
    const item = app.getByRole("menuitem", { name: /new account/i });
    await openVia(app, app.getByTestId("add-menu-btn"), item);
    await item.click();
    const form = app.locator('[data-testid="account-add-form"]');
    await expect(form).toBeVisible();

    await form.locator('input[type="text"]').first().fill("Test HOA Dues");
    await form.getByTestId("account-type-select").selectOption({ label: "Other" });
    const liab = app.getByTestId("acct-add-as-liability");
    await expect(liab).toBeVisible(); // the toggle appears only for the Other type
    await liab.click();
    await expect(liab).toBeChecked();
    // The add modal was standardized onto the FlipPanel FormID footer (internal/app/
    // addhost.go), so the submit button lives in the pinned panel footer and submits
    // the body form via form="account-add-form" — it is no longer inside the form.
    await app.locator('button[form="account-add-form"]').click();

    // It now appears under the Liabilities filter, not Assets — the class formulas
    // read the stored class, so the override takes effect.
    await nav(app, "/accounts");
    await app.getByTestId("acct-class-liabilities").click();
    await expect(app.locator("#main")).toContainText("Test HOA Dues");
    await app.getByTestId("acct-class-assets").click();
    await expect(app.locator("#main")).not.toContainText("Test HOA Dues");
  });
});

test.describe("account filter includes linked payments", () => {
  test("filtering by an account surfaces bill payments linked to it (booked elsewhere)", async ({ app }) => {
    const { acctId, name: debtName } = await firstDebt(app);

    await nav(app, "/transactions");
    const row = app.locator('tr[data-testid^="txn-row-"]').nth(6);
    const rowId = await row.getAttribute("data-testid");
    await openRowLinkItem(row, "txn-markbill-open");
    await expect(app.getByTestId("txnlink-summary")).toBeVisible();
    await app.waitForTimeout(600); // past the FlipPanel flip
    await chooseBill(app, debtName);
    await app.getByTestId("txnlink-save").click();

    // The debt card's "Transactions" drill filters by Account:<acctId>. The linked
    // payment shows even though it's booked on a different account.
    await nav(app, "/debt");
    await app.locator(`[data-testid="debt-view-${acctId}"]`).click();
    await expect(app.locator('#main[data-route="/transactions"]').first()).toBeVisible();
    await expect(app.locator(`[data-testid="${rowId}"]`)).toBeVisible();
  });
});

test.describe("auto budget", () => {
  test("suggests budgets from history, tunes with sliders, switches method, and saves", async ({ app }) => {
    await nav(app, "/budgets");
    // Auto budget lives in the toolbar's Tools menu, which is hidden by a class
    // until it opens.
    const auto = app.locator(".bud2-tools-menu:not(.hidden-menu)").getByTestId("budgets-autobudget");
    await openVia(app, app.getByTestId("budgets-tools"), auto);
    await auto.click();
    await expect(app.getByTestId("autobudget-rows")).toBeVisible();
    await app.waitForTimeout(650); // FlipPanel flip

    const rows = app.locator('[data-testid^="autobudget-row-"]');
    expect(await rows.count()).toBeGreaterThan(0);

    // Tune the first category to 50% and confirm its target amount changes.
    const firstAmt = app.locator('[data-testid^="autobudget-amt-"]').first();
    const before = (await firstAmt.innerText()).trim();
    await app.locator('[data-testid^="autobudget-slider-"]').first().fill("50");
    await expect(firstAmt).not.toHaveText(before);

    // The Smart+ "Healthy average" method reviews a longer window (3→6 months).
    await expect(app.getByTestId("autobudget-intro")).toContainText(/3 months/);
    await app.getByTestId("autobudget-method-healthy").click();
    await expect(app.getByTestId("autobudget-intro")).toContainText(/6 months/);

    // Ensure at least one category is selected, then save.
    const firstPick = app.locator('[data-testid^="autobudget-pick-"]').first();
    if (!(await firstPick.isChecked())) await firstPick.click();
    await app.getByTestId("autobudget-save").click();
    await expect(app.locator("body")).toContainText(/saved/i, { timeout: 15000 });
    await expect(app.getByTestId("autobudget-rows")).toHaveCount(0);
  });
});

test.describe("bill auto-link rule", () => {
  test("linking a bill with auto-link creates a rule for future payments", async ({ app }) => {
    await nav(app, "/transactions");
    await openRowLinkItem(app.locator('tr[data-testid^="txn-row-"]').nth(6), "txn-markbill-open");
    await expect(app.getByTestId("txnlink-summary")).toBeVisible();
    await app.waitForTimeout(650); // FlipPanel flip

    // The auto-link toggle appears once an account is chosen.
    await chooseBill(app);
    const toggle = app.getByTestId("txnlink-autolink");
    await expect(toggle).toBeVisible();
    await toggle.click();
    await expect(toggle).toBeChecked();
    await app.getByTestId("txnlink-save").click();

    // The toast confirms a rule was created so future payments auto-link.
    await expect(app.locator("body")).toContainText(/link automatically/i, { timeout: 15000 });
  });
});

test.describe("multi-category budgets", () => {
  test("edit a budget's tracked categories via the card's ⋯ menu", async ({ app }) => {
    await nav(app, "/budgets");
    // "Edit tracking" lives in the card's ⋯ overflow (footer diet) — open it first.
    const kebab = app.locator('[data-testid^="budget-kebab-"]').first();
    await kebab.scrollIntoViewIfNeeded();
    const bid = (await kebab.getAttribute("data-testid")).replace("budget-kebab-", "");
    await kebab.click();
    await app.locator(`.add-menu [data-testid="edit-budget-cats-btn-${bid}"]`).click();
    await expect(app.getByTestId("budgetcats-rows")).toBeVisible();
    await app.waitForTimeout(650); // FlipPanel flip

    // Check the first two categories → a multi-category budget.
    const picks = app.locator('[data-testid^="budgetcat-pick-"]');
    const n = await picks.count();
    let checked = 0;
    for (let i = 0; i < n && checked < 2; i++) {
      const p = picks.nth(i);
      if (!(await p.isChecked())) await p.click();
      checked++;
    }
    await app.getByTestId("budgetcats-save").click();
    await expect(app.locator("body")).toContainText(/tracked categories updated/i, { timeout: 15000 });
    // The tracked-category line sits in the card's details disclosure. This many
    // budgets open as compact rows, so switch to cards first.
    const details = app.getByTestId(`budget-details-${bid}`);
    await openVia(app, app.getByTestId("budgets-density"), details);
    await details.click();
    await expect(app.locator(`[data-testid="budget-tracked-cats-${bid}"]`)).toBeVisible();
  });
});

test.describe("budget category picker", () => {
  test("search filters the list; add form embeds the picker", async ({ app }) => {
    await nav(app, "/budgets");
    // Tracked-categories modal (opened from the card's ⋯ menu): search narrows the checklist.
    const kebab = app.locator('[data-testid^="budget-kebab-"]').first();
    await kebab.scrollIntoViewIfNeeded();
    const kbid = (await kebab.getAttribute("data-testid")).replace("budget-kebab-", "");
    await kebab.click();
    await app.locator(`.add-menu [data-testid="edit-budget-cats-btn-${kbid}"]`).click();
    await expect(app.getByTestId("budgetcats-rows")).toBeVisible();
    await app.waitForTimeout(650);
    const before = await app.locator('[data-testid^="budgetcat-pick-"]').count();
    await app.getByTestId("budgetcats-search").fill("din");
    await app.waitForTimeout(150);
    expect(await app.locator('[data-testid^="budgetcat-pick-"]').count()).toBeLessThan(before);
    await app.getByTestId("budgetcats-cancel").click();

    // The add-budget form embeds the same picker — behind the "More options"
    // disclosure (the essentials-first layout keeps the default form two fields).
    await app.getByTestId("budgets-add").first().click();
    await expect(app.getByTestId("budget-add-form")).toBeVisible();
    await app.waitForTimeout(650);
    await app.getByTestId("budget-add-advanced").click();
    await expect(app.getByTestId("budgetcats-search")).toBeVisible();
  });
});

// The one-click "Last month's spend" overlay was removed on purpose: it mixed two
// periods on one card (BV7D, guarded by budgets_bv7d_wasm_test). Looking back is
// now the period stepper, and each row reads one period.
test.describe("budgets last month", () => {
  test("one click moves the budgets view to last month and back", async ({ app }) => {
    await nav(app, "/budgets");
    const pill = app.getByTestId("period-pill");
    await expect(pill).toContainText(/Jul/);
    await app.getByRole("button", { name: "Previous period" }).click();
    await expect(pill).toContainText(/Jun/);
    await app.getByRole("button", { name: "Next period" }).click();
    await expect(pill).toContainText(/Jul/);
  });
});

test.describe("budgets actions widget", () => {
  test("icon+label actions, a Sort picker, and no metrics/template/smart buttons", async ({ app }) => {
    await nav(app, "/budgets");
    // The budgets toolbar uses the shared filter-toolbar vocabulary: the Budget
    // settings and Tools menus, row density, and the primary Add.
    const actions = app.locator(".budgets-tb .filter-toolbar-actions");
    await expect(actions).toBeVisible();
    // Retired from the toolbar: the Smart sparkle shortcut, the Budget-metrics toggle,
    // and the 50/30/20 template (moved into the Add-budget modal).
    await expect(actions.locator('[data-testid="smart-section-action"]')).toHaveCount(0);
    await expect(app.locator('[data-testid="budgets-toggle-formulas"]')).toHaveCount(0);
    await expect(actions.locator('[data-testid="budgets-template-503020"]')).toHaveCount(0);
    // Each action carries a glyph beside its text.
    for (const id of ["budgets-settings", "budgets-tools", "budgets-density", "budgets-add"]) {
      const action = actions.getByTestId(id);
      await expect(action.locator("svg").first()).toBeVisible();
      expect((await action.innerText()).trim().length, `${id} shows a text label`).toBeGreaterThan(1);
    }
    // The Sort picker is in Budget settings with its six orderings.
    const settings = app.locator(".bud-set-menu:not(.hidden-menu)");
    await openVia(app, app.getByTestId("budgets-settings"), settings);
    const sort = settings.getByTestId("budgets-sort");
    await expect(sort).toBeVisible();
    await expect(sort.locator("option")).toHaveCount(6);
    await app.keyboard.press("Escape");
    await expect(settings).toHaveCount(0);
    const tools = app.locator(".bud2-tools-menu:not(.hidden-menu)");
    await openVia(app, app.getByTestId("budgets-tools"), tools);
    await expect(tools.getByTestId("budgets-autobudget").locator("svg")).toBeVisible();
  });
});

test.describe("import wizard", () => {
  // The flip modal takes its name from its heading.
  const importModal = (app) => app.getByRole("dialog", { name: "Import", exact: true });

  // A finished import stays open to report what happened; closing it returns to
  // the ledger.
  async function expectResultThenClose(app) {
    await expect(importModal(app)).toContainText("Import result: 1 added", { timeout: 20_000 });
    await importModal(app).getByRole("button", { name: "Close", exact: true }).click();
    await expect(importModal(app)).toHaveCount(0);
  }

  // Open the single merged Import flip modal and wait past the ~550ms 3D flip.
  async function openImport(app) {
    await nav(app, "/transactions");
    await openLedgerTool(app, "txn-import-btn");
    await app.waitForTimeout(650); // past the FlipPanel flip
  }

  test("Stage 1 is a Smart / Smart+ document-type picker (one Import button)", async ({ app }) => {
    await openImport(app);
    await expect(app.getByTestId("import-type-picker")).toBeVisible();
    // All four sources across the two branches are offered.
    for (const id of ["import-type-csv", "import-type-stmt", "import-type-pdf", "import-type-receipt"]) {
      await expect(app.getByTestId(id)).toBeVisible();
    }
    // Each tile names its branch: the two generative-AI sources read Smart+, the
    // deterministic ones Smart.
    for (const id of ["import-type-pdf", "import-type-receipt"]) {
      await expect(app.getByTestId(id).getByText("Smart+", { exact: true })).toBeVisible();
    }
    for (const id of ["import-type-csv", "import-type-stmt"]) {
      await expect(app.getByTestId(id).getByText("Smart", { exact: true })).toBeVisible();
    }
    // The old standalone "Import statement" toolbar button is retired.
    await expect(app.getByTestId("txn-statement-import-btn")).toHaveCount(0);
  });

  test("picking the Statement PDF tile reveals its form; back returns to the grid", async ({ app }) => {
    await openImport(app);
    await app.getByTestId("import-type-pdf").click();
    await expect(app.getByTestId("import-source-form")).toBeVisible();
    await expect(app.getByTestId("statementimport-choose")).toBeVisible();
    await expect(app.getByTestId("statementimport-run")).toBeVisible();
    // Back to the type chooser hides the form and re-shows the grid.
    await app.getByTestId("import-back-types").click();
    await expect(app.getByTestId("import-type-picker")).toBeVisible();
    await expect(app.getByTestId("statementimport-choose")).toHaveCount(0);
  });

  test("statement-text Parse advances to review, and footer Save imports the rows", async ({ app }) => {
    await openImport(app);
    await app.getByTestId("import-type-stmt").click();
    const ta = importModal(app).locator('textarea[placeholder^="Posting Date"]');
    await expect(ta).toBeVisible();
    await ta.fill("Posting Date,Description,Debit,Credit\n2026-07-01,REGRESSION STMT IMPORT,,64.00\n");
    // The on-device read (no AI) yields a draft and advances to the review step.
    await importModal(app).getByRole("button", { name: "Read statement" }).click();
    await expect(app.getByTestId("flip-save")).toBeVisible({ timeout: 20_000 });
    await expect(importModal(app)).toContainText("REGRESSION STMT IMPORT");
    // "Add more data" returns to Stage 1 (keeping the draft) → the review shortcut appears.
    await app.getByTestId("import-back-btn").click();
    await expect(app.getByTestId("import-review-btn")).toBeVisible();
    await app.getByTestId("import-review-btn").click();
    // Footer Save commits the reviewed draft.
    await app.getByTestId("flip-save").click();
    await expectResultThenClose(app);
    // The imported row is now in the ledger.
    await app.getByTestId(LEDGER_SEARCH).fill("REGRESSION STMT IMPORT");
    await expect(app.locator("#main")).toContainText("REGRESSION STMT IMPORT", { timeout: 20_000 });
  });

  test("the CSV tile imports pasted rows directly (lossless path, no review)", async ({ app }) => {
    await openImport(app);
    await app.getByTestId("import-type-csv").click();
    const ta = importModal(app).locator('textarea[placeholder^="date,payee"]');
    await expect(ta).toBeVisible();
    await ta.fill("date,desc,amount\n2026-07-03,REGRESSION CSV IMPORT,-9.99\n");
    // CSV never goes through the draft review: a preview states what will happen,
    // and confirming it commits the rows.
    await importModal(app).getByRole("button", { name: "Preview CSV" }).click();
    await expect(app.getByTestId("csv-preflight-counts")).toContainText("1 new transaction");
    await app.getByTestId("csv-preflight-confirm").click();
    await expect(app.getByTestId("csv-preflight")).toHaveCount(0, { timeout: 20_000 });
    await expect(app.getByTestId("flip-save")).toHaveCount(0);
    await expectResultThenClose(app);
    await app.getByTestId(LEDGER_SEARCH).fill("REGRESSION CSV IMPORT");
    await expect(app.locator("#main")).toContainText("REGRESSION CSV IMPORT", { timeout: 20_000 });
  });
});

test.describe("review duplicates", () => {
  const dupesModal = (app) => app.getByRole("dialog", { name: "Review duplicates" });

  test("the duplicates button opens the review modal over the ledger", async ({ app }) => {
    await nav(app, "/transactions");
    await openLedgerTool(app, "txn-dupes-btn");
    await app.waitForTimeout(650); // past the FlipPanel flip
    const modal = dupesModal(app);
    await expect(modal).toBeVisible();
    // The review UI: a duplicate group with proper Merge + Delete buttons.
    await expect(modal.getByTestId("dup-merge-btn").first()).toBeVisible();
    await expect(modal.getByTestId("dup-delete-btn").first()).toBeVisible();
    // The ledger stays mounted behind the modal (not an in-place takeover).
    await expect(app.locator('[data-testid="txn-table"], table').first()).toBeVisible();
    // The old in-place duplicates tile is gone.
    await expect(app.locator('[data-testid="txn-duplicates"], #txn-duplicates')).toHaveCount(0);
    // The Close footer dismisses.
    await modal.locator(".set-btn.close").click();
    await expect(dupesModal(app)).toHaveCount(0);
  });

  test("merging a duplicate group resolves it, leaving the empty state", async ({ app }) => {
    await nav(app, "/transactions");
    await openLedgerTool(app, "txn-dupes-btn");
    await app.waitForTimeout(650);
    const modal = dupesModal(app);
    await expect(modal.getByTestId("dup-merge-btn").first()).toBeVisible();
    await modal.getByTestId("dup-merge-btn").first().click();
    // Confirm the destructive merge in the shared confirm dialog.
    await app.locator("#cf-dialog-confirm").click();
    // The resolved group drops off; the still-open modal shows the empty state.
    await expect(modal).toContainText("No duplicate transactions found", { timeout: 20_000 });
  });
});

test.describe("pager scroll-to-top", () => {
  // Delta between the ledger anchor's top and the scroll container's top, in px.
  // Near the table's scroll margin means we scrolled to it.
  const anchorDelta = (app) =>
    app.evaluate(() => {
      const anchor = document.getElementById("txn-ledger-anchor");
      const sc = document.querySelector("main.cf-scroll");
      if (!anchor || !sc) return 99999;
      return Math.round(anchor.getBoundingClientRect().top - sc.getBoundingClientRect().top);
    });

  test("clicking Next from the bottom jumps the ledger back to the top", async ({ app }) => {
    await nav(app, "/transactions");
    await expect(app.locator('#main[data-route="/transactions"]').first()).toBeVisible();
    // The ledger opens on this month, which fits one page. All dates gives the
    // pager something to page through.
    await app.getByRole("combobox", { name: "Period", exact: true }).selectOption({ label: "All dates" });
    const scroller = app.locator("main.cf-scroll");
    // Multi-page seed → the pager's Next is present and enabled on page 1.
    const nextBtn = app.locator('button[aria-label="Next page"]').last();
    await expect(nextBtn).toBeEnabled();

    // Strand the user at the very bottom of the page, so the ledger's top is scrolled
    // far above the viewport (a large negative delta). Polled, because the longer
    // list may still be rendering after the period change.
    await expect
      .poll(() => scroller.evaluate((el) => { el.scrollTop = el.scrollHeight; return el.scrollTop; }), {
        message: "scrolled well down",
      })
      .toBeGreaterThan(200);
    expect(await anchorDelta(app), "ledger top scrolled above the viewport").toBeLessThan(-100);

    // Paging forward scrolls the ledger anchor back to the top of the scroll
    // container, stopping its scroll margin short so the sticky top bar does not
    // cover the first rows. Polled on the distance from that resting place: the
    // delta is already negative before the scroll starts.
    const margin = await app.locator("#txn-ledger-anchor").evaluate((el) => parseFloat(getComputedStyle(el).scrollMarginTop) || 0);
    expect(margin, "the resting place clears the top bar without leaving the ledger low").toBeLessThan(96);
    await nextBtn.click();
    await expect
      .poll(async () => Math.abs((await anchorDelta(app)) - margin), { message: "ledger pinned to the container top" })
      .toBeLessThan(8);
  });
});

test.describe("multi-value filters", () => {
  test("multiple account pills filter OR-within, with per-value chips + a count badge", async ({ app }) => {
    await nav(app, "/transactions");
    // Open the filter panel (the funnel trigger toggles it).
    const trigger = app.locator(FILTERS_TRIGGER);
    await trigger.click();
    await expect(app.locator(".filter-panel")).toBeVisible();
    // The account group is first — select its first two pills (multi-select).
    const pills = app.locator(".filter-pill");
    await pills.nth(0).click();
    await pills.nth(1).click();
    // Both read as selected; each is a removable per-value chip; the trigger badges 2.
    await expect(app.locator(".filter-pill.on")).toHaveCount(2);
    await expect(app.locator(".filter-chip")).toHaveCount(2);
    await expect(trigger.locator(".filter-badge")).toHaveText("2");
    // Removing one chip drops just that value (not the whole dimension).
    await app.locator(".filter-chip .chip-x").first().click();
    await expect(app.locator(".filter-pill.on")).toHaveCount(1);
    await expect(app.locator(".filter-chip")).toHaveCount(1);
  });
});

test.describe("unified search control", () => {
  // The transactions + accounts toolbars share the FilterToolbar search, which was
  // switched to the same .fctrl "control pill" markup the to-do page uses (a leading
  // magnifier, a borderless input, and a clear × that appears only when it holds a
  // query) so every toolbar speaks one control language.
  for (const route of ["/transactions", "/accounts"]) {
    test(`${route} search uses the shared .fctrl pill (magnifier + input + clear)`, async ({ app }) => {
      await nav(app, route);
      const pill = app.locator(".filter-toolbar .fctrl.fctrl-search").first();
      await expect(pill).toBeVisible();
      // A leading magnifier icon and a borderless input inside the pill.
      await expect(pill.locator("svg")).toBeVisible();
      const input = pill.locator("input.fctrl-input");
      await expect(input).toBeVisible();
      // No clear affordance until there's a query.
      await expect(pill.locator(".fctrl-clear")).toHaveCount(0);
      // Typing lights the accent ring and reveals the clear (×).
      await input.fill("coffee");
      await expect(pill).toHaveClass(/is-active/);
      const clear = pill.locator(".fctrl-clear");
      await expect(clear).toBeVisible();
      // Clearing empties the field and hides the affordance again.
      await clear.click();
      await expect(input).toHaveValue("");
      await expect(pill.locator(".fctrl-clear")).toHaveCount(0);
    });
  }
});

test.describe("labeled toolbar buttons", () => {
  test("transactions toolbar actions show visible text labels (not icon-only)", async ({ app }) => {
    await nav(app, "/transactions");
    // The Add action is a labeled .btn-tool with its text visible inline.
    const add = app.getByTestId("txn-add-btn");
    await expect(add).toHaveClass(/btn-tool/);
    await expect(add).not.toHaveClass(/tbar-btn/);
    await expect(add).not.toBeEmpty(); // carries a visible text label, not just a glyph
    const label = (await add.innerText()).trim();
    expect(label.length, "the Add button shows a readable text label").toBeGreaterThan(1);
    // Exactly one icon glyph on the button (single-glyph rule).
    await expect(add.locator("svg")).toHaveCount(1);
    // The Filters trigger is also labeled now (not a bare funnel glyph).
    const filters = app.locator(FILTERS_TRIGGER);
    await expect(filters).toHaveClass(/btn-tool/);
    expect((await filters.innerText()).trim().length, "Filters trigger shows its label").toBeGreaterThan(1);
  });

  test("the toolbar is one row and the green Add sits at the right end of the page actions", async ({ app }) => {
    await nav(app, "/transactions");
    // Search, Filters and More share the toolbar; Add and Review sit at the top
    // right of the summary card above it.
    await expect(app.getByTestId("txn-add-btn")).toHaveClass(/btn-primary/);
    const info = await app.evaluate(() => {
      const row = (el) => new Set([...el.children].filter((k) => k.getBoundingClientRect().height > 0)
        .map((k) => { const r = k.getBoundingClientRect(); return Math.round((r.top + r.bottom) / 2 / 8); })).size;
      const toolbar = document.querySelector(".filter-toolbar-primary");
      const actions = document.querySelector(".txn-top-actions");
      const add = actions.querySelector('[data-testid="txn-add-btn"]').getBoundingClientRect();
      const buttons = [...actions.querySelectorAll("button")].filter((b) => b.getBoundingClientRect().width > 0);
      const frame = actions.parentElement.getBoundingClientRect();
      return {
        toolbarRows: row(toolbar),
        actionTops: new Set(buttons.map((b) => Math.round(b.getBoundingClientRect().top))).size,
        addIsRightmost: buttons.every((b) => b.getBoundingClientRect().right <= add.right + 0.5),
        gapToEdge: Math.round(frame.right - add.right),
      };
    });
    // Single rows at the standard desktop width: the primary action doesn't wrap.
    expect(info.toolbarRows, "toolbar is a single row").toBe(1);
    expect(info.actionTops, "page actions are a single row").toBe(1);
    expect(info.addIsRightmost, "the green Add is the rightmost page action").toBe(true);
    expect(info.gapToEdge, "Add is flush with the card's right edge").toBeLessThanOrEqual(24);
  });

  test("the least-used utilities live in a labeled ⋯ More overflow", async ({ app }) => {
    await nav(app, "/transactions");
    const more = app.getByTestId("txn-more-btn");
    await expect(more).toHaveClass(/btn-tool/);
    await expect(more).toContainText("More"); // labeled, not a bare glyph
    // Export CSV / Columns are not inline — they surface only when the menu opens.
    await expect(app.getByTestId("txn-export-btn")).toBeHidden();
    await more.click();
    await expect(app.getByTestId("txn-export-btn")).toBeVisible();
    await expect(app.getByTestId("txn-columns-btn")).toBeVisible();
  });
});
