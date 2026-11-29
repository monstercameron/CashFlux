// health.spec.mjs — regressions for the /health analysis redesign: the resilience
// runway, the interactive stress-test tile (pay cut / surprise bill / rate hike),
// and the money-leaks read (recurring load + spending creep). The seeded sample
// dataset carries income, cash, cards, recurring charges, and a multi-year history,
// so every surface has real signal.
import { test, expect, nav } from "./fixtures.mjs";

test.describe("health: resilience runway", () => {
  test("the hero states a runway and the stress tile leads with the buffer", async ({ app }) => {
    await nav(app, "/health");
    await expect(app.getByTestId("health-runway-hero")).toContainText(/resilient for/i);
    await expect(app.getByTestId("stress-runway")).toContainText(/no income/i);
  });
});

test.describe("health: interactive stress tests", () => {
  test("changing the pay-cut shock recomputes the outcome", async ({ app }) => {
    await nav(app, "/health");
    const out = app.getByTestId("stress-drop");
    const before = await out.innerText();
    // Move from the default 20% to 50% — the outcome sentence must change.
    await app.getByTestId("stress-chip-drop-50").click();
    await expect(app.getByTestId("stress-chip-drop-50")).toHaveAttribute("aria-pressed", "true");
    await expect(out).not.toHaveText(before);
    await expect(out).toContainText(/50%/);
  });

  test("a large surprise bill and a rate hike produce concrete figures", async ({ app }) => {
    await nav(app, "/health");
    await app.getByTestId("stress-chip-sur-3").click(); // the $5,000 preset
    await expect(app.getByTestId("stress-surprise")).toContainText(/surprise/i);
    // Rate-hike outcome names a monthly and annual interest figure (cards exist in the seed).
    await app.getByTestId("stress-chip-rate-10").click();
    await expect(app.getByTestId("stress-rate")).toContainText(/interest/i);
  });
});

test.describe("health: money leaks", () => {
  test("shows the recurring load and spending creep", async ({ app }) => {
    await nav(app, "/health");
    const leaks = app.locator("#sec-health-leaks");
    await expect(leaks).toBeVisible();
    await expect(leaks).toContainText(/recurring commitments/i);
    await expect(leaks).toContainText(/\/ mo/i);
    await expect(leaks).toContainText(/spending creep/i);
  });

  test("a spending-creep row drills to that category's transactions", async ({ app }) => {
    await nav(app, "/health");
    const row = app.getByTestId("health-creep-row").first();
    await expect(row).toBeVisible();
    await row.click();
    // Landed on the transactions screen (the drill destination).
    await expect(app.locator('#main[data-route="/transactions"]').first()).toBeVisible();
  });
});

test.describe("health: score contribution breakdown", () => {
  test("the hero shows a per-factor contribution bar summing under the score", async ({ app }) => {
    await nav(app, "/health");
    await expect(app.locator(".hlt-contrib")).toBeVisible();
    // Six factors are applicable on the seed, so six legend keys: a factor that
    // contributes nothing is still named, as the reason the score is what it is.
    const keys = app.locator(".hlt-contrib-key");
    await expect(keys).toHaveCount(6);
    await expect(app.locator(".hlt-contrib-legend")).toContainText(/savings rate/i);
    const points = (await app.locator(".hlt-contrib-pts").allInnerTexts()).map((t) => Number(t.replace("+", "")));
    // Every factor that contributes points draws a segment as wide as its points;
    // one that contributes none has no width to draw.
    const segments = app.locator(".hlt-contrib-seg");
    await expect(segments).toHaveCount(points.filter((p) => p > 0).length);
    expect(await segments.evaluateAll((els) => els.map((el) => el.style.width)))
      .toEqual(points.filter((p) => p > 0).map((p) => `${p}%`));
    // The parts sum to the score, give or take each factor's rounding.
    const name = await app.locator(".hlt-contrib-bar").getAttribute("aria-label");
    const score = Number(name.match(/score of (\d+)/i)?.[1]);
    expect(Math.abs(points.reduce((a, b) => a + b, 0) - score)).toBeLessThanOrEqual(3);
  });
});

test.describe("health: metrics workspace", () => {
  test("revealing the metrics workspace scrolls it into view", async ({ app }) => {
    await nav(app, "/health");
    const scroller = () => app.evaluate(() => {
      const m = document.querySelector("#main") || document.scrollingElement;
      return m.scrollTop;
    });
    const before = await scroller();
    await app.getByTestId("health-toggle-formulas").click();
    // The workspace mounts and then scrolls; wait for the scroll, not a fixed delay.
    await expect.poll(scroller).toBeGreaterThan(before + 100);
    await expect(app.locator("#sec-health-formulas")).toBeVisible();
  });
});
