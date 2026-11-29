// smart.spec.mjs — the Smart layer's top-bar trigger (2026-07-17 visual audit P0).
// The per-page insight strip renders NOTHING by default: its icon+count trigger
// lives in the top bar's ⋯ More menu, and clicking it opens the full insight card
// at the top of the content column (inside the stable slot wrapper). Collapse
// restores the zero-footprint default, and navigation resets the strip to collapsed.
import { test, expect, nav } from "./fixtures.mjs";

// pressTrigger opens the top bar's More menu if it is closed, then presses the
// Smart trigger inside it.
async function pressTrigger(app, peek) {
  const more = app.getByTestId("topbar-more");
  await expect(async () => {
    if ((await more.getAttribute("aria-expanded")) !== "true") await more.click();
    await expect(peek).toBeVisible({ timeout: 2_000 });
  }).toPass({ timeout: 20_000 });
  await peek.click();
}

// Routes the seeded dataset tends to surface Free-engine insights on. We probe a
// few and use the first that renders the top-bar trigger, so the test doesn't
// hard-code which page the seed happens to light up.
const PROBE = ["/accounts", "/transactions", "/budgets", "/goals", "/planning", "/subscriptions", "/bills", "/"];

test.describe("smart trigger", () => {
  test("the top-bar trigger opens the insight card at the top of the content column", async ({ app }) => {
    // Find a route whose Smart layer is active (renders the top-bar trigger).
    let key = null;
    let route = null;
    for (const r of PROBE) {
      await nav(app, r);
      const peek = app.locator('[data-testid^="smart-peek-"]').first();
      if (await peek.count()) {
        key = (await peek.getAttribute("data-testid")).replace("smart-peek-", "");
        route = r;
        break;
      }
    }
    expect(key, "at least one seeded route surfaces the Smart trigger").not.toBeNull();

    const slot = app.getByTestId(`smart-strip-slot-${key}`);
    // The trigger belongs to the top bar: it is one of the More menu's controls.
    const peek = app.locator(".topbar-more").getByTestId(`smart-peek-${key}`);
    await expect(peek).toHaveCount(1);
    await expect(peek).toHaveAttribute("aria-expanded", "false");
    await expect(peek).toHaveAttribute("aria-label", /smart/i);

    // Collapsed default: the page carries NO strip card at all.
    await expect(slot.getByTestId(`smart-strip-${key}`)).toHaveCount(0);

    // Expand: press the trigger.
    await pressTrigger(app, peek);

    // The open card renders INSIDE the stable slot wrapper at the top of the
    // content column; the trigger stays mounted as an expanded toggle.
    const card = slot.getByTestId(`smart-strip-${key}`);
    await expect(card).toBeVisible();
    await expect(peek).toHaveAttribute("aria-expanded", "true");
    const cardBox = await card.boundingBox();
    expect(cardBox.y, "the card opens at the top of the content column").toBeLessThan(400);
    // The menu gets out of the way, so nothing covers the card it opened.
    await expect(app.getByTestId("topbar-more")).toHaveAttribute("aria-expanded", "false");

    // Collapse from the card header restores the zero-footprint default.
    await app.getByTestId("smart-strip-collapse").click();
    await expect(slot.getByTestId(`smart-strip-${key}`)).toHaveCount(0);
    await expect(peek).toHaveAttribute("aria-expanded", "false");

    // Navigation resets the strip to collapsed: open it, leave, come back.
    await pressTrigger(app, peek);
    await expect(slot.getByTestId(`smart-strip-${key}`)).toBeVisible();
    await nav(app, "/settings");
    await nav(app, route);
    await expect(app.getByTestId(`smart-strip-slot-${key}`).getByTestId(`smart-strip-${key}`)).toHaveCount(0);
  });
});
