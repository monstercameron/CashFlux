import { test, expect } from "@playwright/test";
import { boot, nav, ROUTES } from "./fixtures.mjs";

// The page's Content-Security-Policy (the meta tag in web/index.html and the other
// pages; built and checked by internal/server/csp_test.go). Two things have to hold:
// the app never trips over its own policy, and code or pictures from outside do not
// run or load. Runs in Chromium and, because the app is also an iPhone Home Screen
// app, in WebKit.

const SERVER = `http://127.0.0.1:${process.env.E2E_RPC_PORT || "8198"}`;
const violation = /content.security.policy|refused to|violates the following/i;

/** Collect what the policy blocked, on every page this tab opens. */
async function watch(page) {
  const blocked = [];
  const errors = [];
  await page.exposeBinding("__cspBlocked", (_source, entry) => { blocked.push(entry); });
  await page.addInitScript(() => {
    document.addEventListener("securitypolicyviolation", (e) => {
      window.__cspBlocked(`${e.effectiveDirective} ${e.blockedURI} at ${e.sourceFile}:${e.lineNumber} on ${location.pathname}`);
    });
  });
  page.on("console", (message) => {
    // The static test host has no build.json and no sync server on the default port.
    if (/^Failed to load resource|ERR_CONNECTION_REFUSED/.test(message.text())) return;
    if (message.type() === "error" || violation.test(message.text())) errors.push(message.text());
  });
  page.on("pageerror", (error) => errors.push(String(error)));
  return { blocked, errors };
}

const policyOf = (page) => page.locator('meta[http-equiv="Content-Security-Policy"]').getAttribute("content");

test("every page of the app works under the policy", async ({ page }) => {
  test.setTimeout(400_000);
  const seen = await watch(page);
  await boot(page);
  expect(await policyOf(page)).toContain("default-src 'none'");
  // The sync worker is a page of its own, whose violations do not reach this one.
  await expect(page.locator("html")).toHaveAttribute("data-services-worker", "ready");
  for (const [route, anchor] of ROUTES) {
    await nav(page, route);
    await expect(page.locator("#main")).toContainText(anchor);
    // Charts and diagrams below the fold draw when they come into view.
    await page.evaluate(async () => {
      const main = document.querySelector("#main");
      for (const el of [main, document.scrollingElement]) {
        for (let y = 0; y <= el.scrollHeight; y += 600) {
          el.scrollTop = y;
          await new Promise((done) => setTimeout(done, 25));
        }
        el.scrollTop = 0;
      }
    });
    expect(seen.blocked, `blocked on ${route}`).toEqual([]);
  }
  expect(seen.errors).toEqual([]);
});

test("Mermaid diagrams, D3 charts, Markdown and the framework's own helpers run", async ({ page }) => {
  const seen = await watch(page);
  await boot(page);
  await nav(page, "/reports");
  await expect(page.locator("#main svg path").first()).toBeAttached();
  const result = await page.evaluate(async () => {
    const box = document.body.appendChild(document.createElement("div"));
    await new Promise((done, fail) => {
      const tag = document.createElement("script");
      tag.src = "/mermaid.min.js"; tag.onload = done; tag.onerror = fail;
      document.head.append(tag);
    });
    const { svg } = await window.mermaid.render("csp-diagram", "flowchart LR\n A[Income] --> B[Savings]");
    box.innerHTML = window.DOMPurify.sanitize(window.marked.parse("**bold** and `code`"));
    return {
      diagram: svg.includes("Savings"),
      markdown: box.querySelector("strong")?.textContent,
      batching: typeof window.__gwcAttrFlush,
      call: new Function("fn", "args", "try { return { ok: true, value: fn.apply(undefined, args) }; } catch (error) { return { ok: false, error: error }; }")(Math.max, [1, 2]).value,
    };
  });
  expect(result).toEqual({ diagram: true, markdown: "bold", batching: "function", call: 2 });
  expect(seen.blocked).toEqual([]);
  expect(seen.errors).toEqual([]);
});

test("dragging in the widget builder works from its script file", async ({ page }) => {
  const seen = await watch(page);
  await boot(page);
  await nav(page, "/widget-builder");
  const node = page.locator(".wb-canvas .wb-node").first();
  await node.scrollIntoViewIfNeeded();
  const before = await node.evaluate((el) => el.style.left);
  const box = await node.boundingBox();
  await page.mouse.move(box.x + 30, box.y + 12);
  await page.mouse.down();
  await page.mouse.move(box.x + 90, box.y + 40, { steps: 5 });
  await page.mouse.up();
  expect(await node.evaluate((el) => el.style.left)).not.toBe(before);
  expect(seen.blocked).toEqual([]);
});

test("a stored picture that cannot be shown gets the placeholder, a good one is shown", async ({ page }) => {
  const seen = await watch(page);
  await boot(page);
  await nav(page, "/artifacts");
  // The sample files hold receipts whose bytes are not a picture, and a real chart.
  await expect(page.locator(".artifact-thumb-fallback").first()).toBeVisible();
  await expect(page.locator('.artifact-thumb-wrap img[alt="pho-receipt.png"]')).toHaveCount(0);
  const good = page.locator('.artifact-thumb-wrap img[alt="shop-aov.svg"]');
  await expect(good).toBeVisible();
  expect(await good.evaluate((img) => img.naturalWidth)).toBeGreaterThan(0);
  expect(seen.blocked).toEqual([]);
});

test("injected code and remote pictures are blocked", async ({ page }) => {
  await boot(page);
  const outside = [];
  await page.route(/outside\.example\.com/, (route) => { outside.push(route.request().url()); return route.abort(); });
  const result = await page.evaluate(async () => {
    // Chromium lets eval through while a DevTools call is on the stack; get off it.
    await new Promise((done) => setTimeout(done, 0));
    const directives = [];
    document.addEventListener("securitypolicyviolation", (e) => directives.push(e.effectiveDirective));
    window.ran = [];
    const script = document.createElement("script");
    script.textContent = "window.ran.push('inline')";
    document.head.append(script);
    const remote = document.createElement("script");
    remote.src = "https://outside.example.com/x.js";
    document.head.append(remote);
    const box = document.body.appendChild(document.createElement("div"));
    box.innerHTML = `<img src="data:," onerror="window.ran.push('handler')">
      <img src="https://outside.example.com/pixel.png"><a id="csp-js" href="javascript:void window.ran.push('url')">x</a>
      <iframe src="https://outside.example.com/f"></iframe><object data="https://outside.example.com/o"></object>
      <form id="csp-form" action="https://outside.example.com/post"><input name="d" value="1"></form>`;
    document.getElementById("csp-js").click();
    document.getElementById("csp-form").submit();
    try { window.eval("window.ran.push('eval')"); } catch (e) { directives.push("eval threw"); }
    try { new Function("window.ran.push('Function')")(); } catch (e) { directives.push("Function threw"); }
    const base = document.createElement("base"); base.href = "https://outside.example.com/";
    document.head.prepend(base);
    const baseKept = !document.baseURI.includes("outside.example");
    await new Promise((done) => setTimeout(done, 1000));
    return { ran: window.ran, directives: [...new Set(directives)], baseKept };
  });
  expect(result.ran).toEqual([]);
  expect(result.baseKept).toBe(true);
  expect(outside).toEqual([]);
  expect(result.directives).toEqual(expect.arrayContaining(["img-src", "frame-src", "form-action", "eval threw", "Function threw"]));
  expect(result.directives.join()).toMatch(/script-src/);
});

test("the server's app, console, portal and erase pages work under their policies", async ({ page, request }) => {
  test.setTimeout(180_000);
  const seen = await watch(page);
  const open = async (path) => {
    const response = await page.goto(SERVER + path);
    expect(response.headers()["content-security-policy"], path).toBe("frame-ancestors 'none'");
    expect(await policyOf(page), path).toContain("script-src 'self' 'wasm-unsafe-eval' 'sha256-");
  };
  // The console pages also ask for a Google font; keep the test off the network.
  await page.route(/fonts\.googleapis\.com/, (route) => route.fulfill({ contentType: "text/css", headers: { "access-control-allow-origin": "*", "cross-origin-resource-policy": "cross-origin" }, body: "" }));

  await open("/");
  await page.waitForFunction(() => document.documentElement.getAttribute("data-app-ready") === "true", null, { timeout: 60_000 });
  await open("/console/");
  await expect(page.getByRole("heading", { name: "Create owner account" }).or(page.getByTestId("admin-credential-signin")).first()).toBeVisible({ timeout: 30_000 });
  await open("/portal/");
  await expect(page.getByRole("button").first()).toBeVisible({ timeout: 30_000 });
  await open("/erase-device.html");
  await expect(page.locator("body")).toContainText(/erase|device/i);
  expect(seen.blocked).toEqual([]);
  expect(seen.errors.filter((text) => violation.test(text))).toEqual([]);

  const api = await request.get(SERVER + "/v1/version");
  expect(api.headers()["content-security-policy"]).toBe("default-src 'none'; frame-ancestors 'none'");
});
