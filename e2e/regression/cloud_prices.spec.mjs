// A price, the trial and a way to subscribe are shown only when the connected server says that
// checkout is possible. In every other case the pages say that Cloud is not open yet.
import { test, expect, nav } from "./fixtures.mjs";
import { startServer, createPasswordAccount, login, openCloudSettings } from "./sv0_helpers.mjs";

const CLOSED = "CashFlux Cloud is not open for subscriptions yet.";
const OFFER = /34\.99|3\.99|14-day|14 days|free trial|cancel anytime|subscribe\b/i;
const SIZES = [{ width: 1280, height: 900 }, { width: 390, height: 844 }];

async function eachSize(page, info, name, check, show) {
  for (const size of SIZES) {
    await page.setViewportSize(size);
    await check();
    const wide = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth);
    expect(wide, `${name} is wider than ${size.width} px`).toBeLessThanOrEqual(0);
    // Settings scrolls inside the page, so the picture needs the place itself in view.
    if (show) {
      const place = page.getByTestId(show);
      await expect(async () => {
        await place.evaluate((el) => el.scrollIntoView({ block: "center", behavior: "instant" }));
        await expect(place).toBeInViewport({ ratio: 1, timeout: 500 });
      }).toPass({ timeout: 15_000 });
    }
    await info.attach(`${name}-${size.width}`, { body: await page.screenshot({ fullPage: true, animations: "disabled" }), contentType: "image/png" });
  }
}

async function expectClosedPlans(page) {
  const main = page.locator("#main").first();
  await expect(main.getByTestId("cloud-not-open")).toHaveText(CLOSED);
  await expect(main).not.toContainText(OFFER);
  await expect(main).toContainText("$0 / forever");
  // Nothing empty is left where the price was.
  for (const box of await main.locator(".plan-price").all()) await expect(box).not.toBeEmpty();
}

test("Plans names no price without a server, and asks nobody about one", { tag: "@prod" }, async ({ app }, info) => {
  // Not /v1/version: saving on this device looks up who its data belongs to there, with or without
  // this page. That the prices ask nothing there is checked by TestCheckoutIsAskedOnceAndNeverWithoutAServer.
  const asked = [];
  app.on("request", (request) => { if (/\/v1\/billing/.test(request.url())) asked.push(request.url()); });
  await nav(app, "/plans");
  await eachSize(app, info, "plans-no-server", () => expectClosedPlans(app));
  expect(asked, "a device without a server must not ask about a subscription").toEqual([]);
});

test("Cloud prices follow what the server says about checkout", async ({ app, request }, info) => {
  test.setTimeout(240_000);
  const server = await startServer();
  try {
    const username = `prices-${Date.now()}`, password = "CashFlux-Prices-2026!";
    await createPasswordAccount(request, server.origin, username, password);

    // The server is a real one without billing. These answers replace only what it says about that.
    let version = {}, status = null, down = false;
    await app.route(`${server.origin}/v1/version`, async (route) => {
      if (down) return route.abort();
      const response = await route.fetch();
      return route.fulfill({ response, json: { ...(await response.json()), ...version } });
    });
    await app.route(`${server.origin}/v1/billing/status`, async (route) => {
      if (down) return route.abort();
      const response = await route.fetch();
      return route.fulfill({ response, json: status ?? (await response.json()) });
    });

    await openCloudSettings(app);
    await app.getByTestId("cloud-setup-start").click();
    await app.getByRole("radio", { name: "CashFlux Cloud", exact: true }).click();
    await app.getByTestId("sync-server-url").fill(`${server.origin}/`);
    await app.getByTestId("sync-test").click();
    await expect(app.getByTestId("sync-discovery-ok")).toBeVisible({ timeout: 20_000 });
    await app.getByTestId("cloud-where-continue").click();
    await expect(app.getByTestId("cloud-setup-signin")).toBeVisible();

    const openAdvanced = async () => {
      await openCloudSettings(app);
      const toggle = app.getByTestId("cloud-advanced");
      await expect(toggle).toBeVisible({ timeout: 20_000 });
      if (!(await app.getByTestId("cloud-change-connection").isVisible())) await toggle.click();
      await expect(app.getByTestId("cloud-change-connection")).toBeVisible();
    };
    // Every visit asks the server again.
    const openPlans = async () => { await nav(app, "/about"); await nav(app, "/plans"); };
    const main = app.locator("#main").first();

    await openAdvanced();
    await eachSize(app, info, "settings-billing-off", async () => {
      await expect(app.getByTestId("cloud-not-open")).toHaveText(CLOSED);
      await expect(app.getByTestId("cloud-subscribe")).toHaveCount(0);
      await expect(app.locator("body")).not.toContainText(/34\.99|3\.99|14-day/);
    }, "cloud-not-open");

    await login(app, username, password, false, "sample-data");
    await openPlans();
    await eachSize(app, info, "plans-billing-off", () => expectClosedPlans(app));

    version = { billingEnabled: true, paymentProviders: [] };
    status = { status: "none" };
    await openPlans();
    await expectClosedPlans(app);

    version = { billingEnabled: true, paymentProviders: ["stripe"], offer: { yearAmount: 3499, monthAmount: 399, currency: "USD", trialDays: 14 } };
    await openPlans();
    await expect(main.getByTestId("plans-start-trial")).toBeVisible({ timeout: 20_000 });
    await eachSize(app, info, "plans-open", async () => {
      await expect(main).toContainText("$34.99/year");
      await expect(main).toContainText("14-day free trial");
      await expect(main.getByTestId("cloud-not-open")).toHaveCount(0);
    });
    await openAdvanced();
    await expect(app.getByTestId("cloud-subscribe")).toBeVisible({ timeout: 20_000 });
    await eachSize(app, info, "settings-open", () => expect(app.locator("body")).toContainText("$34.99/year"), "cloud-subscribe");

    // Somebody who subscribed keeps the way to it, also when nobody new can.
    version = { billingEnabled: true, paymentProviders: [] };
    status = { status: "active", plan: "personal_annual" };
    await openPlans();
    await expect(main.getByTestId("plans-manage")).toBeVisible({ timeout: 20_000 });
    await eachSize(app, info, "plans-subscriber", async () => {
      await expect(main).toContainText("Cloud · your plan");
      await expect(main).not.toContainText(CLOSED);
      await expect(main).not.toContainText(/34\.99|free trial/);
    });
    await main.getByTestId("plans-manage").click();
    await openAdvanced();
    await eachSize(app, info, "settings-subscriber", () => expect(app.getByTestId("manage-subscription")).toBeVisible(), "manage-subscription");

    down = true;
    await openPlans();
    await eachSize(app, info, "plans-no-answer", () => expectClosedPlans(app));
  } finally {
    await server.stop();
  }
});
