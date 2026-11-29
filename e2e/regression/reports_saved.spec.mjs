// reports_saved.spec.mjs — saved report views: name the current period+scope,
// reopen it from the picker, delete it.
import { test, expect, nav, openFullReport } from "./fixtures.mjs";

// The start-up reminders notice shares the one toast and arrives late. Letting it
// land first keeps it from replacing the notice a test is about to read.
const startupNotice = (app) => expect(app.getByTestId("app-notice")).toContainText(/reminders waiting/);

test.describe("reports: turn into action", () => {
  test("the actions menu creates a follow-up task and routes to the review inbox", async ({ app }) => {
    await openFullReport(app);
    await startupNotice(app);
    await app.getByTestId("reports-actions-btn").click();
    await app.getByTestId("reports-action-task").click();
    await expect(app.locator("body")).toContainText(/Task added: Follow up on the .* report/);
    // The task exists on /todo.
    await nav(app, "/todo");
    await app.getByTestId("filter-toolbar-search").fill("Follow up on the");
    await expect(app.locator("#main")).toContainText(/Follow up on the .* report/);
    // Review inbox action opens the inbox overlay.
    await openFullReport(app);
    await app.getByTestId("reports-actions-btn").click();
    await app.getByTestId("reports-action-review").click();
    await expect(app.getByTestId("review-inbox")).toBeVisible();
    await app.keyboard.press("Escape");
  });
});

test.describe("reports: life-event annotations", () => {
  test("an event overlapping the report window shows as a chip", async ({ app }) => {
    // Create a life event inside the current (default) report month.
    await nav(app, "/events");
    await app.getByTestId("events-add").click();
    await app.getByTestId("event-name").fill("Portugal trip");
    await app.getByTestId("event-start").fill("2026-07-05");
    await app.getByTestId("event-end").fill("2026-07-10");
    await app.getByTestId("event-save").click();
    // The report annotates the window with it.
    await openFullReport(app);
    const chips = app.getByTestId("report-event-chips");
    await chips.scrollIntoViewIfNeeded();
    await expect(chips).toBeVisible();
    await expect(chips).toContainText(/Life events in this period/);
    await expect(chips).toContainText(/Portugal trip/);
    await expect(chips).toContainText(/Jul 5 – Jul 9/); // End is exclusive
    // Manage routes to /events.
    await app.getByTestId("report-events-manage").click();
    await expect(app.locator('#main[data-route="/events"]').first()).toBeVisible();
  });
});

test.describe("reports: snapshots", () => {
  test("Snapshot freezes the aggregates; the picker reopens them read-only", async ({ app }) => {
    await openFullReport(app);
    await startupNotice(app);
    await app.getByTestId("reports-snap-take").click();
    await expect(app.locator("body")).toContainText(/Snapshot of .* saved/);
    // The snapshot auto-selects and renders the frozen panel.
    const panel = app.getByTestId("report-snap-panel");
    await expect(panel).toBeVisible();
    await expect(panel).toContainText(/Frozen view of .* read-only/);
    await expect(panel).toContainText(/Income .*Spending .*Net /);
    // The picker lists it; deleting from the panel empties it.
    await expect(app.getByTestId("reports-snap-select")).toBeAttached();
    await app.getByTestId("reports-snap-delete").click();
    await expect(app.getByTestId("report-snap-panel")).toHaveCount(0);
  });
});

test.describe("reports: saved views", () => {
  test("save, apply after changing the period, and delete", async ({ app }) => {
    await nav(app, "/reports");
    // Saved views belong to the long-form report toolbar; Summary hides it.
    const summaryMode = app.getByTestId("rpta-mode-summary");
    const fullMode = app.getByTestId("rpta-mode-full");
    await expect(summaryMode).toHaveAttribute("aria-selected", "true");
    await expect(fullMode).toHaveAttribute("aria-selected", "false");
    await fullMode.click();
    await expect(fullMode).toHaveAttribute("aria-selected", "true");
    const saved = app.getByTestId("reports-saved");
    await expect(saved).toBeVisible();
    // No saved views yet: only the Save affordance shows.
    await expect(app.getByTestId("reports-saved-select")).toHaveCount(0);
    // Save the current view under a name.
    await app.getByTestId("reports-saved-open").click();
    await app.getByTestId("reports-saved-name").fill("July check-in");
    await app.getByTestId("reports-saved-confirm").click();
    await expect(app.locator("body")).toContainText(/Saved "July check-in"/);
    const select = app.getByTestId("reports-saved-select");
    await expect(select).toBeVisible();
    // Note the current period pill, then jump the period backward (top bar).
    const pill = app.getByTestId("period-pill");
    const beforeText = (await pill.innerText()).trim();
    await app.locator('[aria-label="Previous period"]').first().click();
    await expect(pill).not.toContainText(beforeText);
    // Applying the saved view restores the saved period.
    await select.selectOption({ label: "July check-in" });
    await expect(app.locator("body")).toContainText(/Applied "July check-in"/);
    await expect(pill).toContainText(beforeText);
    // Delete it: the picker empties back to save-only.
    await app.getByTestId("reports-saved-delete").click();
    await expect(app.locator("body")).toContainText(/Saved view deleted/);
    await expect(app.getByTestId("reports-saved-select")).toHaveCount(0);
  });
});
