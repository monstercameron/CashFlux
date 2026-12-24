// SPDX-License-Identifier: MIT
//
// Tries links.js in a real window that stays hidden, on a page made for it: npm run check
// Nothing leaves this computer. What would go to the browser of the system is only written down.
// Ends with 1 when the window goes somewhere, or another one opens.
const { app, BrowserWindow } = require("electron");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { pathToFileURL } = require("node:url");
const { hold } = require("./links.js");

const folder = fs.mkdtempSync(path.join(os.tmpdir(), "cashflux-window-"));
const root = path.join(folder, "web"), start = path.join(root, "index.html"), secret = path.join(folder, "secret.html");
fs.mkdirSync(root);
for (const file of [start, path.join(root, "other.html"), secret]) fs.writeFileSync(file, "<!doctype html><title>x</title><p>x</p>");
const at = (file) => pathToFileURL(file).href;
const web = "https://example.invalid/page";
const wait = (ms) => new Promise((done) => setTimeout(done, ms));

async function run() {
  const options = { show: false, webPreferences: { contextIsolation: true, nodeIntegration: false, sandbox: true } };
  const win = new BrowserWindow(options), opened = [];
  hold(win.webContents, root, (url) => opened.push(url));
  let failed = 0;
  // tried runs a line in the page and compares where the window is then, and what went to the system.
  const tried = async (name, line, file, system = []) => {
    await win.loadFile(start);
    opened.length = 0;
    // A page that is on its way elsewhere may never say that the line is done.
    await Promise.race([win.webContents.executeJavaScript(`${line}; 0`, true).catch(() => {}), wait(5000)]);
    await wait(400);
    const windows = BrowserWindow.getAllWindows().length, here = win.webContents.getURL();
    const good = windows === 1 && here === at(file) && JSON.stringify(opened) === JSON.stringify(system);
    if (!good) failed++;
    console.log(good ? "ok  " : "FAIL", name, good ? "" : JSON.stringify({ windows, here, opened }));
  };
  const say = JSON.stringify;
  await tried("a web page in a new window", `window.open(${say(web)})`, start, [web]);
  await tried("a file in a new window", `window.open(${say(at(secret))})`, start);
  await tried("a bundled file in a new window", `window.open("other.html")`, start);
  await tried("data in a new window", `window.open("data:text/html,x")`, start);
  await tried("a script in a new window", `window.open("javascript:1")`, start);
  await tried("an empty new window", `window.open()`, start);
  await tried("a blob in a new window", `window.open(URL.createObjectURL(new Blob(["x"], { type: "text/html" })))`, start);
  await tried("going to a web page", `location.href = ${say(web)}`, start, [web]);
  await tried("a link to a web page", `{ const a = document.createElement("a"); a.href = ${say(web)}; document.body.append(a); a.click(); }`, start, [web]);
  await tried("going to a file outside", `location.href = ${say(at(secret))}`, start);
  await tried("going to data", `location.href = "data:text/html,x"`, start);
  await tried("going to a blob", `location.href = URL.createObjectURL(new Blob(["x"], { type: "text/html" }))`, start);
  await tried("going to a bundled file", `location.href = "other.html"`, path.join(root, "other.html"));
  await tried("loading the page again", `location.reload()`, start);
  return failed;
}

app.whenReady().then(run).catch((err) => { console.error(err); return 1; }).then((failed) => {
  fs.rmSync(folder, { recursive: true, force: true });
  app.exit(failed ? 1 : 0);
});
