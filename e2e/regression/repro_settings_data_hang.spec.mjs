import { test, expect, chromium } from "@playwright/test";

const tinyPNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRZkAAAAASUVORK5CYII=",
  "base64",
);

const ITERATIONS = Number(process.env.REPRO_ITERATIONS || "100");
const CPU_RATE = Number(process.env.REPRO_CPU_THROTTLE || "4");
const BUDGET_MS = Number(process.env.REPRO_BUDGET_MS || String(16 * 60 * 1000));

function withTimeout(promise, ms, label) {
  return Promise.race([
    promise,
    new Promise((_, reject) => setTimeout(() => reject(new Error(`timeout after ${ms}ms (${label})`)), ms)),
  ]);
}

async function setupTwoWorkspacesAndUploads(baseURL) {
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
    const [chooser] = await Promise.all([
      page.waitForEvent("filechooser"),
      page.getByRole("button", { name: /upload image/i }).click(),
    ]);
    await chooser.setFiles({ name: filename, mimeType: "image/png", buffer: tinyPNG });
    await expect(page.getByTestId("artifact-name").filter({ hasText: filename })).toBeVisible();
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

  const before = await page.evaluate(async () => {
    const request = indexedDB.open("cashflux");
    const db = await new Promise((resolve, reject) => {
      request.onsuccess = () => resolve(request.result);
      request.onerror = () => reject(request.error);
    });
    try {
      return await new Promise((resolve, reject) => {
        const count = db.transaction("artifacts", "readonly").objectStore("artifacts").count();
        count.onsuccess = () => resolve(count.result);
        count.onerror = () => reject(count.error);
      });
    } finally {
      db.close();
    }
  });
  expect(before).toBeGreaterThanOrEqual(2);
  return { browser, context, page, cdp, before };
}

test("reproduce Settings Data tab hang after start with two workspaces and two uploads", async ({ baseURL }) => {
  test.setTimeout(22 * 60 * 1000);
  const startedAt = Date.now();
  let okCount = 0;
  let hangCount = 0;
  let otherErrCount = 0;
  let dumpedFullStacks = 0;
  let env = null;

  const tearDown = async () => {
    if (!env) return;
    const b = env.browser;
    env = null;
    try {
      await withTimeout(b.close(), 10_000, "browser.close");
    } catch (e) {
      console.log(`[REPRO] browser.close error: ${e.message}`);
      try {
        b.process()?.kill("SIGKILL");
      } catch {}
    }
  };

  try {
    for (let iter = 1; iter <= ITERATIONS; iter++) {
      if (Date.now() - startedAt > BUDGET_MS) {
        console.log(`[REPRO] budget reached after ${iter - 1} iterations`);
        break;
      }
      if (!env) {
        console.log(`[REPRO] iter ${iter}: creating fresh browser with 2 workspaces + 2 uploads (CPU ${CPU_RATE}x)...`);
        env = await setupTwoWorkspacesAndUploads(baseURL);
      }

      const { page, cdp } = env;
      const logs = [];
      const pageErrors = [];
      const onConsole = (msg) => logs.push(`[${msg.type()}] ${msg.text()}`);
      const onError = (err) => pageErrors.push(String(err));
      page.on("console", onConsole);
      page.on("pageerror", onError);

      try {
        await page.goto("/settings", { timeout: 60_000 });
        await page.waitForFunction(
          () => document.documentElement.getAttribute("data-app-ready") === "true",
          null,
          { timeout: 60_000 },
        );
        const dataTab = page.locator(".settings-page .set-tab-strip button", { hasText: "Data" }).first();
        await dataTab.waitFor({ state: "visible", timeout: 15_000 });

        const clickStart = Date.now();
        await dataTab.click({ timeout: 15_000 });
        await page.getByRole("button", { name: "Wipe data" }).waitFor({ state: "visible", timeout: 10_000 });
        okCount++;
        const elapsed = Date.now() - clickStart;
        const artLine = logs.find((l) => l.includes("BEFORE UnavailableArtifacts")) || "(no UnavailableArtifacts log)";
        console.log(`[REPRO] iter ${iter}/${ITERATIONS}: OK in ${elapsed}ms | ${artLine}`);
        if (artLine.includes("artifacts=0")) {
          console.log(`[REPRO] iter ${iter}: artifacts=0 (second upload had not persisted before goto(/settings)); recreating fresh context`);
          await tearDown();
        }
      } catch (err) {
        const msg = String(err?.message || err);
        const isHang = msg.includes("Timeout") || msg.includes("timeout");
        if (isHang) {
          hangCount++;
        } else {
          otherErrCount++;
        }
        console.log(`[REPRO] iter ${iter}/${ITERATIONS}: ${isHang ? "HUNG" : "ERROR"}: ${msg.split("\n")[0]}`);
        if (dumpedFullStacks < 3) {
          dumpedFullStacks++;
          console.log(`[REPRO] --- console logs for iter ${iter} (${logs.length} lines) ---`);
          for (const line of logs.slice(-80)) {
            console.log(line);
          }
          if (pageErrors.length > 0) {
            console.log(`[REPRO] --- pageerrors for iter ${iter} ---`);
            for (const pe of pageErrors) console.log(pe);
          }
          try {
            const stacks = await withTimeout(
              page.evaluate(() => (typeof window.__cfDumpStacks === "function" ? window.__cfDumpStacks() : "missing")),
              3_000,
              "__cfDumpStacks",
            );
            console.log(`[REPRO] --- window.__cfDumpStacks() ---\n${stacks}`);
          } catch (e) {
            console.log(`[REPRO] __cfDumpStacks failed (page JS thread blocked): ${e.message}`);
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
            console.log(`[REPRO] --- CDP Debugger.paused frames ---\n${frames}`);
            await withTimeout(cdp.send("Debugger.resume"), 1_000, "Debugger.resume").catch(() => {});
          } catch (e) {
            console.log(`[REPRO] CDP Debugger.pause failed: ${e.message}`);
          }
        }
        await tearDown();
      } finally {
        page.off("console", onConsole);
        page.off("pageerror", onError);
      }
    }
  } finally {
    await tearDown();
  }

  const total = okCount + hangCount + otherErrCount;
  console.log(
    `[REPRO] SUMMARY: total=${total} ok=${okCount} hung=${hangCount} other_err=${otherErrCount} cpu_throttle=${CPU_RATE}x`,
  );
  // Intentionally fail when hangs occur so the workflow highlights the reproduction clearly.
  expect(hangCount, `reproduced Settings Data tab hang ${hangCount}/${total} times`).toBe(0);
});
