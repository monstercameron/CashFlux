// SPDX-License-Identifier: MIT
//
// Serves a built app and runs on it what scripts/port-look.sh asks for: pictures of addresses and
// scripts of pages. Everything goes on, also after a failure, and it ends with 1 if one failed.
// Needs the packages of e2e, like shots.mjs.
//
//   node tools/webpreview/look.mjs <app folder> <results folder> <request.json>
//
// The request is {"paths": ["/events"], "scripts": ["recurring.mjs"]}, with scripts of tools/webpreview/pages.
// Each of them is called with the address of the app and a folder for its pictures.
import { spawn } from "node:child_process";
import { createReadStream, existsSync, mkdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { availableParallelism } from "node:os";
import { basename, dirname, extname, join, normalize } from "node:path";
import { fileURLToPath } from "node:url";

const [app, results, request] = process.argv.slice(2);
const { paths = [], scripts = [] } = JSON.parse(readFileSync(request, "utf8"));
const here = dirname(fileURLToPath(import.meta.url));
mkdirSync(results, { recursive: true });

// Every address without a file is a page of the app.
const types = { ".wasm": "application/wasm", ".js": "text/javascript", ".html": "text/html; charset=utf-8", ".woff2": "font/woff2", ".css": "text/css" };
const server = createServer((asked, answer) => {
  let file = join(app, normalize(decodeURIComponent(new URL(asked.url, "http://localhost").pathname)));
  if (!existsSync(file) || !statSync(file).isFile()) file = join(app, "index.html");
  answer.writeHead(200, { "Content-Type": types[extname(file)] ?? "application/octet-stream", "Content-Length": statSync(file).size });
  createReadStream(file).pipe(answer);
});
await new Promise((done) => server.listen(0, "localhost", done));
const url = `http://localhost:${server.address().port}`;

// run prints what a job says when it has ended, so that jobs side by side do not mix their lines.
const run = ({ name, args }) => new Promise((done) => {
  const start = Date.now();
  const child = spawn(process.execPath, args, { stdio: ["ignore", "pipe", "pipe"], timeout: 10 * 60 * 1000 });
  let said = "";
  child.stdout.on("data", (d) => { said += d; });
  child.stderr.on("data", (d) => { said += d; });
  child.on("close", (code) => {
    const text = `== ${name}: ${code === 0 ? "good" : "FAILED"} after ${Math.round((Date.now() - start) / 1000)} s\n${said.trim()}\n`;
    console.log(text);
    done({ bad: code !== 0, text });
  });
});

// Each browser compiles the app for itself, which takes most of its time, and one browser with many
// addresses compiles it once. Two at a time is what the four processors of a runner have room for.
const lanes = Math.min(2, Math.max(1, Math.floor(availableParallelism() / 2)));
const shares = Array.from({ length: Math.min(lanes, paths.length) }, (_, lane) => paths.filter((_, i) => i % lanes === lane));
const jobs = [
  ...shares.map((share) => ({ name: `pictures of ${share.join(" ")}`, args: [join(here, "shots.mjs"), url, results, ...share] })),
  ...scripts.map((name) => ({ name: `script ${name}`, args: [join(here, "pages", basename(name)), url, join(results, basename(name, ".mjs"))] })),
];
const ended = [];
await Promise.all(Array.from({ length: lanes }, async () => {
  while (jobs.length) ended.push(await run(jobs.shift()));
}));
server.close();
const bad = ended.filter((e) => e.bad).length;
const verdict = bad ? `${bad} of ${ended.length} FAILED` : `all ${ended.length} good`;
console.log(verdict);
writeFileSync(join(results, "output.txt"), ended.map((e) => e.text).join("\n") + verdict + "\n");
process.exit(bad ? 1 : 0);
