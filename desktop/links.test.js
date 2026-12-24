// SPDX-License-Identifier: MIT
//
// Run with: node --test desktop/links.test.js
const assert = require("node:assert/strict");
const { EventEmitter } = require("node:events");
const path = require("node:path");
const test = require("node:test");
const { pathToFileURL } = require("node:url");
const { external, inside, hold } = require("./links.js");

const root = path.resolve("bundle", "web");
const at = (...parts) => pathToFileURL(path.join(root, ...parts)).href;

const web = ["https://example.com/a?b=c#d", "http://example.com/", "HTTPS://EXAMPLE.COM/"];
const others = [
  "", "about:blank", "example.com", "//example.com", "https://", "httpx://example.com", "http-app://x", "javascript:alert(1)",
  "data:text/html,<p>x", "blob:null/1", "file:///etc/passwd", "ftp://example.com/x", "mailto:a@example.com", "ms-settings:privacy",
  "https://user:secret@example.com/", "https://user@example.com/",
];
const outside = [
  at("..", "secret.html"), at("..", "website", "index.html"), at(), at(".."), "file://server/share/index.html", "file:///",
  at("index.html").replace("file:", "view-source:file:"), at("a") + "%2F..%2F..%2Fsecret.html",
];

test("only a web address goes to the system", () => {
  for (const url of web) assert.equal(external(url), new URL(url).href);
  for (const url of others) assert.equal(external(url), "", url);
});

test("only the bundled files are inside", () => {
  for (const url of [at("index.html"), at("index.html") + "?a=1#b", at("admin", "index.html"), at("..x.html")]) assert.ok(inside(url, root), url);
  for (const url of [...outside, ...web, ...others]) assert.ok(!inside(url, root), url);
});

test("a window opens no other one and stays where it is", () => {
  const contents = new EventEmitter(), opened = [];
  let ask;
  contents.setWindowOpenHandler = (handler) => { ask = handler; };
  hold(contents, root, (url) => opened.push(url));

  // asked counts what a request opens in the browser of the system, and returns whether the window goes there.
  const goes = (name, url) => {
    let went = true;
    contents.emit(name, { url, preventDefault: () => { went = false; } });
    return went;
  };
  for (const url of [...web, ...others, ...outside, at("index.html")]) assert.deepEqual(ask({ url }), { action: "deny" }, url);
  assert.deepEqual(opened.splice(0), web.map((url) => new URL(url).href));

  for (const url of [...web, ...others, ...outside]) assert.ok(!goes("will-navigate", url), url);
  assert.deepEqual(opened.splice(0), web.map((url) => new URL(url).href));

  for (const url of [...web, ...others, ...outside]) assert.ok(!goes("will-redirect", url), url);
  assert.ok(goes("will-navigate", at("index.html")) && goes("will-redirect", at("index.html")));
  assert.deepEqual(opened, []);
});
