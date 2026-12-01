// sqlite_file.spec.mjs — exporting and importing the household as a real
// SQLite database file, driven through the actual UI in a real browser.
//
// The unit tests prove the bytes round-trip. What only a browser can prove is
// the part between them: that the download is triggered and arrives as binary
// (a Blob built from a Uint8Array, not text mangled by an encoding), that the
// file picker hands those exact bytes back to wasm, and that importing replaces
// the household the user is looking at.
import { test, expect, nav } from "./fixtures.mjs";
import fs from "node:fs/promises";

const SQLITE_MAGIC = "SQLite format 3\0";

const EXPORT_SQLITE = "Export current workspace database (.sqlite)";

/** Open Settings → Data, where the export/import buttons live. */
async function openDataTab(app) {
  await nav(app, "/settings");
  await app
    .locator(".settings-page .set-tab-strip button", { hasText: "Data" })
    .first()
    .click();
  await expect(app.getByRole("button", { name: EXPORT_SQLITE })).toBeVisible();
}

/** Click a data-tab button and return the bytes it downloads. */
async function downloadBytes(app, buttonName) {
  const [download] = await Promise.all([
    app.waitForEvent("download"),
    app.getByRole("button", { name: buttonName }).click(),
  ]);
  const path = await download.path();
  return { name: download.suggestedFilename(), bytes: await fs.readFile(path) };
}

/** Wait for the app to finish booting (used after any reload). */
async function waitForAppReady(app) {
  await app.waitForFunction(
    () => document.documentElement.getAttribute("data-app-ready") === "true",
    null,
    { timeout: 45_000 },
  );
}

/**
 * Click an import button and hand the picker a file.
 *
 * pickFile creates its <input type=file> detached and clicks it without ever
 * appending it to the document, so there is no element to locate — the file
 * chooser event is the only handle on it.
 */
async function importFile(app, buttonName, file) {
  const [chooser] = await Promise.all([
    app.waitForEvent("filechooser"),
    app.getByRole("button", { name: buttonName }).click(),
  ]);
  await chooser.setFiles(file);
}

/**
 * Count visible transaction rows. The protected dataset checkpoint is encrypted
 * in browser storage, so its raw JSON is no longer a valid transaction oracle.
 */
async function transactionCount(app) {
  if (await app.locator('#main[data-route="/transactions"]').count() === 0) {
    await nav(app, "/transactions");
  }
  return app.locator('tr[data-testid^="txn-row-"]').count();
}

test.describe("SQLite database file export and import", () => {
  test.describe.configure({ mode: "serial" });

  test("exports a real SQLite file and imports it back through the UI", async ({
    app,
  }) => {
    test.setTimeout(180_000);

    await expect.poll(() => transactionCount(app), { timeout: 30_000 }).toBeGreaterThan(0);
    const before = await transactionCount(app);
    expect(before).toBeGreaterThan(0); // the sample household seeds rows

    // ── Export ────────────────────────────────────────────────────────────
    await openDataTab(app);
    const { name, bytes } = await downloadBytes(app, EXPORT_SQLITE);

    expect(name).toBe("cashflux.sqlite");
    // The bytes must be a genuine database, not a JSON blob with a new
    // extension — this is the whole promise of the feature.
    expect(bytes.subarray(0, SQLITE_MAGIC.length).toString("binary")).toBe(
      SQLITE_MAGIC,
    );
    // A Blob built from text rather than a Uint8Array would arrive mangled and
    // truncated; a real database of a seeded household is comfortably past this.
    expect(bytes.length).toBeGreaterThan(4096);
    // And it carries the household, not just an empty schema.
    expect(bytes.includes(Buffer.from("transactions"))).toBe(true);

    // ── Wipe, so the import has something to prove ────────────────────────
    // Whole-device erasure runs on its own page after the app releases its
    // databases. Reopen explicitly after its verified completion.
    await openDataTab(app);
    await app.getByRole("button", { name: "Wipe data" }).click();
    const erase = app.getByRole("button", { name: "Erase everything" });
    await expect(erase).toBeVisible();
    await erase.click();
    await expect(app.getByRole("heading", { name: "This device has been erased" })).toBeVisible({ timeout: 30_000 });
    await app.getByRole("link", { name: "Open CashFlux" }).click();
    await waitForAppReady(app);
    await expect
      .poll(async () => transactionCount(app), { timeout: 30_000 })
      .toBe(0);

    // ── Import it back ────────────────────────────────────────────────────
    await openDataTab(app);
    await importFile(app, "Import database (.sqlite)…", {
      name: "cashflux.sqlite",
      mimeType: "application/vnd.sqlite3",
      buffer: bytes,
    });
    const replace = app.getByRole("button", { name: "Replace all data" });
    await expect(replace).toBeVisible();
    await replace.click();
    await expect(app.getByText("Imported your database.", { exact: true })).toBeVisible({ timeout: 30_000 });

    await expect
      .poll(async () => transactionCount(app), { timeout: 30_000 })
      .toBe(before);
  });

  test("refuses a file that is not one of our databases, and keeps the data", async ({
    app,
  }) => {
    test.setTimeout(120_000);

    await expect.poll(() => transactionCount(app), { timeout: 30_000 }).toBeGreaterThan(0);
    const before = await transactionCount(app);
    expect(before).toBeGreaterThan(0);

    await openDataTab(app);
    await importFile(app, "Import database (.sqlite)…", {
      name: "notes.sqlite",
      mimeType: "application/vnd.sqlite3",
      buffer: Buffer.from('{"members":[],"schemaVersion":1}'), // a JSON export, renamed
    });
    const replace = app.getByRole("button", { name: "Replace all data" });
    await expect(replace).toBeVisible();
    await replace.click();

    // It says so plainly, and — the part that matters — the household is intact.
    await expect(
      app.getByText(/Couldn't import that database/i).first(),
    ).toBeVisible({
      timeout: 15_000,
    });
    expect(await transactionCount(app)).toBe(before);
  });

  test("@prod missing attachment requires an explicitly incomplete recovery export", async ({ app }) => {
    test.setTimeout(180_000);
    await openDataTab(app);

    // Make a disposable fixture with a file record whose bytes are unavailable.
    // Give it a new ID so the sample workspace's existing IndexedDB blob cannot
    // accidentally satisfy the missing-file lookup after import.
    const json = await downloadBytes(app, "Export current workspace (JSON)");
    const dataset = JSON.parse(json.bytes.toString("utf8"));
    const original = dataset.artifacts.find((a) => a.bytes && a.size > 0);
    expect(original).toBeTruthy();
    const missing = { ...original, id: "test-unavailable-attachment", name: "unavailable-test-file.png" };
    delete missing.bytes;
    delete missing.blobRef;
    dataset.artifacts.push(missing);
    await importFile(app, "Import dataset…", {
      name: "missing-file-fixture.json",
      mimeType: "application/json",
      buffer: Buffer.from(JSON.stringify(dataset)),
    });
    await app.getByRole("button", { name: "Replace all data" }).click();
    await expect(app.getByText("Imported your data.", { exact: false })).toBeVisible({ timeout: 30_000 });

    await app.getByRole("button", { name: EXPORT_SQLITE }).click();
    await expect(app.getByText(/Couldn't export your database/i).first()).toBeVisible({ timeout: 30_000 });
    await app.getByRole("button", { name: "Recover database without unavailable files" }).click();
    await expect(app.getByText(/This recovery copy is incomplete: 1 attached file/)).toContainText("unavailable-test-file.png", { timeout: 30_000 });
    const [download] = await Promise.all([
      app.waitForEvent("download"),
      app.getByRole("button", { name: "Save recovery copy" }).click(),
    ]);
    expect(download.suggestedFilename()).toBe("cashflux-recovery.sqlite");
    const bytes = await fs.readFile(await download.path());
    expect(bytes.subarray(0, SQLITE_MAGIC.length).toString("binary")).toBe(SQLITE_MAGIC);
    expect(bytes.includes(Buffer.from("test-unavailable-attachment"))).toBe(true);
    expect(bytes.includes(Buffer.from("cashflux:recovery:missing-files"))).toBe(true);

    // Import warns before replacement, rather than presenting a recovery copy
    // as a full backup. Leave the current sample dataset untouched.
    await importFile(app, "Import database (.sqlite)…", {
      name: "cashflux-recovery.sqlite", mimeType: "application/vnd.sqlite3", buffer: bytes,
    });
    await expect(app.getByText(/This recovery database is missing 1 attached file/)).toBeVisible({ timeout: 30_000 });
  });
});
