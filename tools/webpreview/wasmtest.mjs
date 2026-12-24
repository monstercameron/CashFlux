// SPDX-License-Identifier: MIT
//
// Runs the Go tests of one package in a real browser, for what Node cannot do, such as drawing a
// picture. Ends with 1 when a test fails, and also when every test was skipped or there was none.
// Needs the packages of e2e, like shots.mjs.
//
//   GOOS=js GOARCH=wasm go test -c -o picture.wasm ./internal/stopgap
//   node tools/webpreview/wasmtest.mjs picture.wasm [flags of the test, such as -test.run=Picture]
import { execFileSync } from "node:child_process";
import { readFileSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { join } from "node:path";
import { fileURLToPath } from "node:url";

const { chromium } = createRequire(fileURLToPath(new URL("../../e2e/package.json", import.meta.url)))("playwright");
const [wasm, ...flags] = process.argv.slice(2);
const root = execFileSync("go", ["env", "GOROOT"], { encoding: "utf8" }).trim();
const files = {
  "/": ["text/html", "<!doctype html><title>test</title><script src=/exec.js></script>"],
  "/exec.js": ["text/javascript", readFileSync(join(root, "lib/wasm/wasm_exec.js"))],
  "/test.wasm": ["application/wasm", readFileSync(wasm)],
};
const server = createServer((asked, answer) => {
  const [type, body] = files[asked.url] ?? [];
  answer.writeHead(type ? 200 : 404, { "Content-Type": type ?? "text/plain" });
  answer.end(body);
});
await new Promise((done) => server.listen(0, "localhost", done));

const browser = await chromium.launch();
const page = await browser.newPage();
let said = "";
page.on("console", (message) => { said += message.text() + "\n"; console.log(message.text()); });
page.on("pageerror", (error) => console.error(error.message));
await page.goto(`http://localhost:${server.address().port}/`);
const code = await page.evaluate(async (flags) => {
  const go = new Go();
  let code = 0;
  go.argv = ["test", "-test.v", ...flags];
  go.exit = (with_) => { code = with_; };
  const { instance } = await WebAssembly.instantiateStreaming(fetch("/test.wasm"), go.importObject);
  await go.run(instance);
  return code;
}, flags);
await browser.close();
server.close();
const ran = /^\s*--- PASS/m.test(said);
if (!ran) console.error("no test ran in the browser");
process.exitCode = code === 0 && ran ? 0 : 1;
