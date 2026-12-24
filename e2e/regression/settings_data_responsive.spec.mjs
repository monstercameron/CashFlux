import { test, expect } from "@playwright/test";

const tinyPNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=",
  "base64",
);

async function waitForPersistedArtifact(page, filename) {
  await expect
    .poll(
      async () =>
        page.evaluate(async (name) => {
          const ds = window.cashfluxStoreGet?.("cashflux:dataset") || "";
          if (ds.includes(name)) return true;
          const headRaw = window.cashfluxStoreGet?.("cashflux:dataset:head") || "";
          if (!headRaw) return false;
          try {
            const head = JSON.parse(headRaw);
            for (let key = head.tail; key; ) {
              const nodeRaw = window.cashfluxStoreGet?.(key) || "";
              if (!nodeRaw) break;
              const node = JSON.parse(nodeRaw);
              for (const rk of node.keys || []) {
                const recRaw = window.cashfluxStoreGet?.(rk) || "";
                if (recRaw.includes(name)) return true;
              }
              key = node.parent || "";
            }
          } catch {
            return false;
          }
          return false;
        }, filename),
      { timeout: 15_000, intervals: [200, 300, 500] },
    )
    .toBe(true);
}

test("Settings Data tab stays responsive and answers clicks after a saved upload", async ({ browser }) => {
  test.setTimeout(60_000);
  const context = await browser.newContext({ serviceWorkers: "block", reducedMotion: "reduce" });
  const page = await context.newPage();
  const ready = () =>
    page.waitForFunction(() => document.documentElement.getAttribute("data-app-ready") === "true", null, {
      timeout: 45_000,
    });

  try {
    await page.goto("/artifacts");
    await ready();

    const [chooser] = await Promise.all([
      page.waitForEvent("filechooser"),
      page.getByRole("button", { name: /upload image/i }).click(),
    ]);
    await chooser.setFiles({ name: "saved-data-tab-check.png", mimeType: "image/png", buffer: tinyPNG });
    await expect(page.getByTestId("artifact-name").filter({ hasText: "saved-data-tab-check.png" })).toBeVisible();

    // Wait until the uploaded artifact record is durably persisted in storage
    // so /settings boots with the saved upload present.
    await waitForPersistedArtifact(page, "saved-data-tab-check.png");

    await page.goto("/settings");
    await ready();

    // Open the Data tab — must draw immediately without blocking on IndexedDB.
    await page.locator(".settings-page .set-tab-strip button", { hasText: "Data" }).first().click({ timeout: 10_000 });
    await expect(page.getByTestId("data-status-card")).toBeVisible({ timeout: 10_000 });

    // The page must answer clicks while and after the Data tab renders.
    await page.getByRole("button", { name: "Wipe data" }).click({ timeout: 10_000 });
    await expect(page.getByRole("dialog")).toBeVisible({ timeout: 10_000 });
    await page.getByRole("dialog").getByRole("button", { name: /cancel/i }).click({ timeout: 10_000 });
    await expect(page.getByRole("dialog")).toBeHidden({ timeout: 10_000 });

    // Missing-files check must settle off-thread (no stuck checking state and no false missing file).
    await expect(page.getByTestId("data-missing-files-checking")).toHaveCount(0, { timeout: 15_000 });
    await expect(page.getByTestId("data-missing-attachments")).toHaveCount(0);

    // Switching tabs must also remain responsive.
    await page.locator(".settings-page .set-tab-strip button", { hasText: "Household" }).first().click({ timeout: 10_000 });
    await expect(page.getByTestId("household-people-card")).toBeVisible({ timeout: 10_000 });
  } finally {
    await context.close();
  }
});
