// input_integrity.spec.mjs — text fields must keep what is typed into them.
//
// `value` is a special property the reconciler always writes, and it decides
// whether to write by comparing the new prop against the PREVIOUS RENDER'S prop
// rather than against what the box holds. Any field bound to state that changes
// per keystroke therefore gets an older string written back over it whenever a
// render resolves after the next key. Measured before the fix: the assistant
// composer kept 13 of 76 characters, and three of four Settings fields lost text —
// including the OpenAI API key, where a mangled value reads as an auth failure
// rather than as a typing bug.
//
// These cases type one character at a time, like a person, and then ask the box
// what it holds. A test that calls fill() cannot see this bug at all: fill sets
// the value once and never races a render.
import { test, expect, nav, openAddAccount } from "./fixtures.mjs";

// Long enough that a render lands mid-word, with repeated words so a dropped
// character shows up as a mangled string rather than a plausible one.
const SENTENCE = "The quick brown fox jumps over the lazy dog and keeps going";

// The ledger's search box. It is a text input with the searchbox role, so the
// browser does not add a second clear control beside the toolbar's own.
const SEARCH = "filter-toolbar-search";

/** Type into a field one key at a time and return what survived. */
async function typeInto(app, locator) {
  await locator.click();
  await locator.fill("");
  for (const ch of SENTENCE) {
    await app.keyboard.type(ch);
  }
  return locator.inputValue();
}

test.describe("settings: the AI credential fields keep what is typed", () => {
  test.beforeEach(async ({ app }) => {
    await nav(app, "/settings");
    await app.locator(".settings-page .set-tab-strip button", { hasText: "AI" }).first().click();
  });

  // The key fields are the sharpest case: a silently dropped character produces a
  // credential that looks right and fails at the provider.
  for (const [name, label] of [
    ["the OpenAI API key", /OpenAI API key/i],
    ["the web-search key", /Web search API key/i],
    ["the API endpoint", /AI base URL|API endpoint/i],
  ]) {
    test(`${name} survives being typed`, async ({ app }) => {
      const field = app.getByLabel(label).first();
      await expect(field).toBeVisible();
      expect(await typeInto(app, field)).toBe(SENTENCE);
    });
  }

  test("the key field is still a password field after being rebuilt on the shared component", async ({ app }) => {
    // The shared component sets type="text" by default; a call site overriding it
    // via Extra has to win, or the key would be shoulder-readable.
    await expect(app.getByLabel(/OpenAI API key/i).first()).toHaveAttribute("type", "password");
  });

  test("no field leaks a style rule as visible text", async ({ app }) => {
    // A bare css.Rule passed as an element option is not a prop — the renderer
    // emits it as a text node beside the field. It reads as garbage on screen.
    const stray = await app.evaluate(() => (document.body.innerText.match(/\bc-[a-z0-9]{10,}\b/g) || []).length);
    expect(stray).toBe(0);
  });
});

test.describe("forms: fields across the app keep what is typed", () => {
  // Spot-checks on the real forms, one per shape the shared component has to get
  // right: a plain text field, a number field whose caret API cannot be read, and
  // a date field — where reading the caret would throw and take the page down.
  test("the account form's name field survives being typed", async ({ app }) => {
    await nav(app, "/accounts");
    await openAddAccount(app);
    const name = app.locator("form input[type='text']").first();
    await expect(name).toBeVisible();
    expect(await typeInto(app, name)).toBe(SENTENCE);
  });

  test("a number field takes a full amount without dropping digits", async ({ app }) => {
    // 1250.75 silently becoming 120.75 is a wrong number that still looks like one.
    await nav(app, "/accounts");
    await openAddAccount(app);
    const amount = app.locator("form input[type='number']").first();
    await expect(amount).toBeVisible();
    await amount.click();
    await amount.fill("");
    for (const ch of "1250.75") await app.keyboard.type(ch);
    await expect(amount).toHaveValue("1250.75");
  });

  test("typing in a form does not crash the page on a date field", async ({ app }) => {
    // Reading selectionStart on input[type=date] throws in Chrome, and an exception
    // crossing back into wasm takes the whole app down — a blank screen, not a
    // mistyped value. This asserts the app is still alive and rendering after a
    // date field has been focused and written to.
    await nav(app, "/accounts");
    await openAddAccount(app);
    // The default account type shows its lock-until date only under Advanced.
    await app.getByTestId("account-add-advanced").click();
    const date = app.locator("form input[type='date']").first();
    await date.click();
    await date.fill("2026-08-16");
    await expect(date).toHaveValue("2026-08-16");
    await expect(app.getByTestId("account-add-form")).toBeVisible();
    expect(await app.evaluate(() => document.documentElement.getAttribute("data-app-ready"))).toBe("true");
  });
});

test.describe("forms: what is typed also REACHES the app", () => {
  // Every test above this point asks the box what it holds. That is only half the
  // contract, and the half that hid a worse bug than the one being fixed: an
  // earlier version of the shared field wrapped the element in a component, which
  // silently broke the call site's own OnInput. The DOM kept the text and looked
  // perfect — the search filtered nothing and the form saved no account. So these
  // assert the EFFECT of typing, never the text.

  test("typing in the ledger search actually filters the rows", async ({ app }) => {
    await nav(app, "/transactions");
    const search = app.getByTestId(SEARCH);
    await expect(search).toBeVisible();
    const rows = app.locator(".data-table tbody tr");
    expect(await rows.count()).toBeGreaterThan(0);
    await search.click();
    for (const ch of "zzzzqqq") await app.keyboard.type(ch);
    // A query nothing matches must empty the table, not merely sit in the box.
    await expect(rows).toHaveCount(0, { timeout: 10_000 });
    await expect(search).toHaveValue("zzzzqqq");
  });

  test("a name typed into the account form is the name that gets saved", async ({ app }) => {
    await nav(app, "/accounts");
    await openAddAccount(app);
    const name = app.locator("form input[type='text']").first();
    await name.click();
    await name.fill("");
    for (const ch of "ProbeAcct") await app.keyboard.type(ch);
    const amount = app.locator("form input[type='number']").first();
    await amount.click();
    await amount.fill("");
    for (const ch of "1250.75") await app.keyboard.type(ch);
    // The Save control is pinned in the modal footer, OUTSIDE the form element.
    await app.locator('button[form="account-add-form"]').click();
    await expect(app.getByTestId("account-add-form")).toHaveCount(0);
    await expect(app.locator("#main")).toContainText("ProbeAcct", { timeout: 10_000 });
  });
});

test.describe("search: the pending state is immediate, not eventually", () => {
  // C628. The indicator existed and worked — 520ms after the keystroke that needed
  // it. Raising the flag is an application state write, and on the ledger that
  // costs a full re-render of a screen heavy enough to stall the main thread for
  // 300ms at a time, so the word "Searching…" arrived after the 400ms debounce it
  // was describing had nearly elapsed. Worse, the flag's lifetime was SHORTER than
  // the round trip, so the render that would have made the stale rows inert usually
  // never happened at all.
  //
  // These measure from inside the page, because a Playwright round-trip is itself
  // longer than the window being measured.
  test("typing marks the search busy and the stale rows inert in the same tick", async ({ app }) => {
    await nav(app, "/transactions");
    await expect(app.getByTestId(SEARCH)).toBeVisible();
    await expect(app.locator(".data-table tbody tr").first()).toBeVisible();

    const first = await app.evaluate(async (testid) => {
      const el = document.querySelector(`[data-testid="${testid}"]`);
      el.focus();
      el.value = "co";
      el.dispatchEvent(new Event("input", { bubbles: true }));
      await new Promise((r) => setTimeout(r, 20));
      const note = document.querySelector(".fctrl-pending");
      const body = document.querySelector(".data-table tbody");
      return {
        noteVisible: note ? getComputedStyle(note).display !== "none" : false,
        ariaBusy: document.querySelector(`[data-testid="${testid}"]`)?.getAttribute("aria-busy"),
        rowsInert: body ? getComputedStyle(body).pointerEvents === "none" : null,
      };
    }, SEARCH);
    expect(first.noteVisible).toBe(true);
    expect(first.ariaBusy).toBe("true");
    expect(first.rowsInert).toBe(true);
  });

  test("once the query has been applied the rows are clickable again", async ({ app }) => {
    // The stale marking is made outside the vdom's knowledge, so nothing else will
    // ever take it off. A results table left permanently inert would be a far worse
    // bug than the one being fixed.
    await nav(app, "/transactions");
    const search = app.getByTestId(SEARCH);
    await expect(app.locator(".data-table tbody tr").first()).toBeVisible();
    await search.click();
    await app.keyboard.type("co");
    await expect
      .poll(async () =>
        app.evaluate(() => {
          const body = document.querySelector(".data-table tbody");
          return body ? getComputedStyle(body).pointerEvents : "?";
        }),
      { timeout: 10_000 })
      .toBe("auto");
    const note = app.locator(".fctrl-pending").first();
    await expect(note).toBeHidden();
  });
});
