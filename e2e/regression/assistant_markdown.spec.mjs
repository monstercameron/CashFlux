// assistant_markdown.spec.mjs — verifies assistant Markdown rendering in a real
// browser with the bundled web/marked.min.js and web/purify.min.js: allowlisted
// Markdown (tables, lists, emphasis, links with rel="noopener noreferrer")
// renders cleanly while remote images, background attributes, media, inline
// styles, and forms trigger zero network requests.
import { test, expect, nav } from "./fixtures.mjs";

const KEY_LABEL = /OpenAI API key/i;

async function configureKey(app) {
  await nav(app, "/settings");
  await app.locator(".settings-page .set-tab-strip button", { hasText: "AI" }).first().click();
  const field = app.getByLabel(KEY_LABEL).first();
  await expect(field).toBeVisible();
  await field.fill("sk-test-not-a-real-key");
  await expect(field).toHaveValue("sk-test-not-a-real-key");
}

async function mockAnswer(app, text) {
  await app.route("**/v1/models*", async (route) => {
    await route.fulfill({
      status: 200,
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ data: [{ id: "gpt-4o-mini" }] }),
    });
  });
  await app.route("**/responses*", async (route) => {
    const output = [{ type: "message", role: "assistant", content: [{ type: "output_text", text }] }];
    const events = [
      "data: " + JSON.stringify({ type: "response.output_text.delta", delta: text }) + "\n\n",
      "data: " + JSON.stringify({
        type: "response.completed",
        response: { status: "completed", output, usage: { input_tokens: 100, output_tokens: 40 } },
      }) + "\n\n",
      "data: [DONE]\n\n",
    ];
    await route.fulfill({
      status: 200,
      headers: { "content-type": "text/event-stream" },
      body: events.join(""),
    });
  });
}

test.describe("assistant: Markdown rendering with real marked and DOMPurify", { tag: "@prod" }, () => {
  test("blocks remote media and forms while rendering normal Markdown and hardened links", async ({ app }) => {
    const leakedRequests = [];
    app.on("request", (req) => {
      if (req.url().includes("leak.example")) {
        leakedRequests.push(req.url());
      }
    });
    await app.route("**://leak.example/**", async (route) => {
      leakedRequests.push(route.request().url());
      await route.abort();
    });

    const answer = [
      "## Spending summary",
      "",
      `<img src="https://leak.example/img.png" alt="img">`,
      `<img srcset="https://leak.example/srcset-1x.png 1x, https://leak.example/srcset-2x.png 2x">`,
      `<picture><source srcset="https://leak.example/picture-source.png"></picture>`,
      `<table background="https://leak.example/table-bg.png"><tr><td background="https://leak.example/td-bg.png">bg cell</td></tr></table>`,
      `<input type="image" src="https://leak.example/input-img.png" alt="go">`,
      `<video poster="https://leak.example/poster.png" src="https://leak.example/video.mp4"></video>`,
      `<svg><image href="https://leak.example/svg.png" xlink:href="https://leak.example/svg-xlink.png"></image></svg>`,
      `<style>body{background:url(https://leak.example/style-tag.png)}</style>`,
      `<p style="background-image:url(https://leak.example/inline-style.png)">Styled paragraph</p>`,
      `<form action="https://leak.example/submit"><button type="submit">Submit</button></form>`,
      "![x](https://leak.example/md-img.png)",
      "",
      "| Category | Spent |",
      "| :--- | ---: |",
      "| Groceries | $120 |",
      "",
      "- Groceries on track",
      "- Dining **slightly high**",
      "",
      "3. Third step",
      "4. Fourth step",
      "",
      `[Open budgets](/budgets) · [Budget guide](https://example.com/guide "Guide") · [Unsafe](javascript:alert(1))`,
    ].join("\n");

    await mockAnswer(app, answer);
    await configureKey(app);
    await nav(app, "/assistant");

    const box = app.locator("#cf-chat-input");
    await expect(box).toBeVisible();
    await box.fill("Give me a spending summary");
    await app.getByTestId("assistant-send").click();

    const md = app.locator('[id^="cf-md-"]').last();
    await expect(md).toBeVisible();
    await expect(md).toHaveAttribute("data-cf-md", /^md:/);
    await expect(md.locator("h2")).toHaveText("Spending summary");

    // Allow two animation frames so any DOM-initiated fetch would appear in the network log.
    await app.evaluate(() => new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r))));
    expect(leakedRequests).toEqual([]);

    // Disallowed tags and attributes must not exist in the rendered answer.
    await expect(
      md.locator("img, input, video, audio, svg, style, picture, source, form, button, iframe, object, embed"),
    ).toHaveCount(0);
    await expect(md.locator("[background], [src], [srcset], [poster], [style]")).toHaveCount(0);

    // Normal Markdown table (with column alignment), bullet & numbered lists, emphasis, and safe links remain intact.
    const mdTable = md.locator("table:has(thead)");
    await expect(mdTable.locator("thead th")).toHaveText(["Category", "Spent"]);
    await expect(mdTable.locator("thead th").nth(0)).toHaveAttribute("align", "left");
    await expect(mdTable.locator("thead th").nth(1)).toHaveAttribute("align", "right");
    await expect(mdTable.locator("tbody td")).toHaveText(["Groceries", "$120"]);
    await expect(mdTable.locator("tbody td").nth(0)).toHaveAttribute("align", "left");
    await expect(mdTable.locator("tbody td").nth(1)).toHaveAttribute("align", "right");
    await expect(md.locator("ul li")).toHaveText(["Groceries on track", "Dining slightly high"]);
    await expect(md.locator("ul li strong")).toHaveText("slightly high");
    const ordered = md.locator("ol");
    await expect(ordered).toHaveAttribute("start", "3");
    await expect(ordered.locator("li")).toHaveText(["Third step", "Fourth step"]);

    const appLink = md.locator('a[href="/budgets"]');
    await expect(appLink).toHaveText("Open budgets");
    await expect(appLink).not.toHaveAttribute("target", "_blank");

    const extLink = md.locator('a[href="https://example.com/guide"]');
    await expect(extLink).toHaveText("Budget guide (example.com)");
    await expect(extLink).toHaveAttribute("title", "https://example.com/guide");
    await expect(extLink).toHaveAttribute("target", "_blank");
    await expect(extLink).toHaveAttribute("rel", "noopener noreferrer");

    const unsafeLink = md.locator("a", { hasText: "Unsafe" });
    await expect(unsafeLink).toBeVisible();
    await expect(unsafeLink).not.toHaveAttribute("href", /.+/);
  });
});
