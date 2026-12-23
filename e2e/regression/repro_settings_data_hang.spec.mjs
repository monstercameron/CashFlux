import { test, expect, chromium } from "@playwright/test";
import { startServer, createPasswordAccount, login, openCloudSettings } from "./sv0_helpers.mjs";

const tinyPNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=",
  "base64",
);

const CPU_RATE = Number(process.env.REPRO_CPU_THROTTLE || "2");

function withTimeout(promise, ms, label) {
  return Promise.race([
    promise,
    new Promise((_, reject) => setTimeout(() => reject(new Error(`timeout after ${ms}ms (${label})`)), ms)),
  ]);
}

async function tearDownBrowser(browser) {
  if (!browser) return;
  try {
    await withTimeout(browser.close(), 8_000, "browser.close");
  } catch (e) {
    console.log(`[REPRO] browser.close error: ${e.message}`);
    try {
      browser.process()?.kill("SIGKILL");
    } catch {}
  }
}

async function setupTwoWorkspacesAndUploads(baseURL, waitForPersist) {
  const browser = await chromium.launch({ args: ["--disable-gpu"] });
  const context = await browser.newContext({
    baseURL,
    serviceWorkers: "block",
    reducedMotion: "reduce",
    viewport: { width: 1440, height: 900 },
  });
  const page = await context.newPage();
  const cdp = await context.newCDPSession(page);
  if (CPU_RATE > 1) {
    await cdp.send("Emulation.setCPUThrottlingRate", { rate: CPU_RATE });
  }
  const ready = () =>
    page.waitForFunction(() => document.documentElement.getAttribute("data-app-ready") === "true", null, {
      timeout: 60_000,
    });
  const upload = async (filename) => {
    await page.goto("/artifacts");
    await ready();
    const genBefore = await page.evaluate(() => window.cashfluxStoreGet?.("cashflux:dataset:gen") || "");
    const [chooser] = await Promise.all([
      page.waitForEvent("filechooser"),
      page.getByRole("button", { name: /upload image/i }).click(),
    ]);
    await chooser.setFiles({ name: filename, mimeType: "image/png", buffer: tinyPNG });
    await expect(page.getByTestId("artifact-name").filter({ hasText: filename })).toBeVisible();
    if (waitForPersist) {
      await expect
        .poll(async () => (await page.evaluate(() => window.cashfluxStoreGet?.("cashflux:dataset:gen") || "")) !== genBefore, {
          timeout: 15_000,
          intervals: [100, 250, 500],
        })
        .toBe(true);
    }
  };

  await page.goto("/");
  await ready();
  const firstWorkspace = await page.evaluate(() => JSON.parse(window.cashfluxStoreGet("cashflux:workspaces")).activeId);
  await upload("erase-first-workspace.png");

  await page.keyboard.press("Control+k");
  await page.locator("#cf-cmd-input").fill("new workspace");
  await page.getByText(/new workspace/i).last().click();
  const workspaceName = page.getByRole("dialog").getByRole("textbox", { name: "Name the new workspace" });
  await workspaceName.fill("Second erase workspace");
  await Promise.all([page.waitForEvent("load"), workspaceName.press("Enter")]);
  await ready();
  const secondWorkspace = await page.evaluate(() => JSON.parse(window.cashfluxStoreGet("cashflux:workspaces")).activeId);
  expect(secondWorkspace).not.toBe(firstWorkspace);
  await expect
    .poll(() => page.evaluate((key) => !!window.cashfluxStoreGet(key), `cashflux:ws-data:${firstWorkspace}`))
    .toBe(true);
  await upload("erase-second-workspace.png");
  return { browser, context, page, cdp };
}

test("1. Settings Data tab hang when uploaded artifact is persisted", async ({ baseURL }) => {
  test.setTimeout(8 * 60 * 1000);
  const runs = 5;
  let okCount = 0;
  let hangCount = 0;
  let dumped = 0;

  for (let i = 1; i <= runs; i++) {
    let env = null;
    const logs = [];
    const pageErrors = [];
    try {
      env = await setupTwoWorkspacesAndUploads(baseURL, true);
      const { page } = env;
      page.on("console", (msg) => logs.push(`[${msg.type()}] ${msg.text()}`));
      page.on("pageerror", (err) => pageErrors.push(String(err)));

      await page.goto("/settings", { timeout: 60_000 });
      await page.waitForFunction(
        () => document.documentElement.getAttribute("data-app-ready") === "true",
        null,
        { timeout: 60_000 },
      );
      const dataTab = page.locator(".settings-page .set-tab-strip button", { hasText: "Data" }).first();
      await dataTab.waitFor({ state: "visible", timeout: 15_000 });

      const t0 = Date.now();
      await dataTab.click({ timeout: 12_000 });
      await page.getByRole("button", { name: "Wipe data" }).waitFor({ state: "visible", timeout: 8_000 });
      okCount++;
      const artLine = logs.find((l) => l.includes("BEFORE UnavailableArtifacts")) || "(none)";
      console.log(`[REPRO-1] iter ${i}/${runs}: OK in ${Date.now() - t0}ms | ${artLine}`);
    } catch (err) {
      hangCount++;
      console.log(`[REPRO-1] iter ${i}/${runs}: HUNG/ERR: ${String(err?.message || err).split("\n")[0]}`);
      if (dumped < 2) {
        dumped++;
        const diagLines = logs.filter((l) => l.includes("[REPRO-DIAG]") || l.includes("fatal") || l.includes("panic") || l.includes("recovery") || l.includes("artifact"));
        console.log(`[REPRO-1] --- diag console logs (${diagLines.length} of ${logs.length} total) ---`);
        for (const line of diagLines.slice(-80)) {
          console.log(line);
        }
        if (pageErrors.length > 0) {
          console.log(`[REPRO-1] --- pageerrors ---`);
          for (const pe of pageErrors) console.log(pe);
        }
        if (env) {
          const { page, cdp } = env;
          try {
            const stacks = await withTimeout(
              page.evaluate(() => (typeof window.__cfDumpStacks === "function" ? window.__cfDumpStacks() : "missing")),
              3_000,
              "__cfDumpStacks",
            );
            console.log(`[REPRO-1] --- window.__cfDumpStacks() ---\n${stacks}`);
          } catch (e) {
            console.log(`[REPRO-1] __cfDumpStacks failed (JS main thread blocked): ${e.message}`);
          }
          try {
            await withTimeout(cdp.send("Debugger.enable"), 2_000, "Debugger.enable");
            const pausedPromise = new Promise((resolve) => cdp.once("Debugger.paused", resolve));
            await withTimeout(cdp.send("Debugger.pause"), 2_000, "Debugger.pause");
            const paused = await withTimeout(pausedPromise, 3_000, "Debugger.paused");
            const frames = (paused?.callFrames || [])
              .slice(0, 20)
              .map((f) => `  ${f.functionName || "<anon>"} (${f.url}:${f.location?.lineNumber}:${f.location?.columnNumber})`)
              .join("\n");
            console.log(`[REPRO-1] --- CDP Debugger.paused frames ---\n${frames}`);
          } catch (e) {
            console.log(`[REPRO-1] CDP Debugger.pause failed: ${e.message}`);
          }
        }
      }
    } finally {
      await tearDownBrowser(env?.browser);
    }
  }
  console.log(`[REPRO-1] SUMMARY: runs=${runs} ok=${okCount} hung=${hangCount}`);
});

test("2. Sign-in with sample data unchained records banner (30x on plain main)", async ({ baseURL, request }) => {
  test.setTimeout(18 * 60 * 1000);
  const server = await startServer();
  const totalRuns = 30;
  let bannerHits = 0;
  let unchainedLogHits = 0;
  let dataMismatchHits = 0;
  let okRuns = 0;
  let errorRuns = 0;

  try {
    for (let i = 1; i <= totalRuns; i++) {
      const browser = await chromium.launch({ args: ["--disable-gpu"] });
      const context = await browser.newContext({
        baseURL,
        serviceWorkers: "block",
        reducedMotion: "reduce",
        viewport: { width: 1440, height: 900 },
      });
      const page = await context.newPage();
      const logs = [];
      page.on("console", (msg) => logs.push(msg.text()));

      try {
        const username = `repro-signin-${i}-${Date.now()}`;
        const password = "CashFlux-Prices-2026!";
        await createPasswordAccount(request, server.origin, username, password);

        await page.goto("/");
        await page.waitForFunction(() => document.documentElement.getAttribute("data-app-ready") === "true", null, {
          timeout: 60_000,
        });

        await openCloudSettings(page);
        await page.getByTestId("cloud-setup-start").click();
        await page.getByRole("radio", { name: "CashFlux Cloud", exact: true }).click();
        await page.getByTestId("sync-server-url").fill(`${server.origin}/`);
        await page.getByTestId("sync-test").click();
        await expect(page.getByTestId("sync-discovery-ok")).toBeVisible({ timeout: 20_000 });
        await page.getByTestId("cloud-where-continue").click();
        await expect(page.getByTestId("cloud-setup-signin")).toBeVisible();

        const beforeSummary = JSON.parse(await page.evaluate(() => window.__cfHouseholdSummary?.() || "{}"));

        await login(page, username, password, false, "sample-data");
        // Wait 3s after reload/login settles so banner and recovery logs have landed.
        await page.waitForTimeout(1500);

        const afterSummary = JSON.parse(await page.evaluate(() => window.__cfHouseholdSummary?.() || "{}"));
        const bodyText = await page.locator("body").innerText();
        const hasBanner = bodyText.includes("We couldn't read your saved data");
        const unchainedLines = logs.filter((l) => l.includes("unchained records retained") || l.includes("REPAIR DETAIL"));
        const hasUnchained = unchainedLines.some((l) => l.includes("unchained records retained"));

        const entityDiff =
          beforeSummary.accounts !== afterSummary.accounts ||
          beforeSummary.transactions !== afterSummary.transactions ||
          beforeSummary.budgets !== afterSummary.budgets ||
          beforeSummary.goals !== afterSummary.goals ||
          beforeSummary.categories !== afterSummary.categories ||
          beforeSummary.rules !== afterSummary.rules ||
          beforeSummary.artifacts !== afterSummary.artifacts;

        if (hasBanner) bannerHits++;
        if (hasUnchained) unchainedLogHits++;
        if (entityDiff) dataMismatchHits++;
        okRuns++;

        console.log(
          `[REPRO-2] iter ${i}/${totalRuns}: banner=${hasBanner} unchained=${hasUnchained} entityDiff=${entityDiff} before=${JSON.stringify(beforeSummary)} after=${JSON.stringify(afterSummary)}`,
        );
        if (hasUnchained || hasBanner) {
          for (const line of unchainedLines) {
            console.log(`[REPRO-2]   DETAIL: ${line}`);
          }
        }
      } catch (err) {
        errorRuns++;
        console.log(`[REPRO-2] iter ${i}/${totalRuns}: ERROR: ${String(err?.message || err).split("\n")[0]}`);
      } finally {
        await tearDownBrowser(browser);
      }
    }
  } finally {
    await server.stop();
  }

  console.log(
    `[REPRO-2] SUMMARY: total=${totalRuns} completed=${okRuns} errors=${errorRuns} bannerHits=${bannerHits} unchainedLogHits=${unchainedLogHits} dataMismatchHits=${dataMismatchHits}`,
  );
});
