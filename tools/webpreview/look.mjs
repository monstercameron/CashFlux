// SPDX-License-Identifier: MIT
//
// Serves a built app and runs on it what scripts/port-look.sh asks for: pictures of addresses and
// scripts of pages. Everything goes on, also after a failure, and it ends with 1 if one failed.
// Needs the packages of e2e, like shots.mjs.
//
//   node tools/webpreview/look.mjs <app folder> <results folder> <request.json>
//
// The request is {"paths": ["/events"], "scripts": ["recurring.mjs"]}, with scripts of tools/webpreview/pages.
// Each of them is called with the address of the app and a folder for its pictures. With "menu": true it
// opens every page of the app in two looks and writes pages.md, a list of the pages with what is wrong.
import { spawn } from "node:child_process";
import { appendFileSync, createReadStream, existsSync, mkdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { availableParallelism } from "node:os";
import { basename, dirname, extname, join, normalize } from "node:path";
import { fileURLToPath } from "node:url";

const [app, results, request] = process.argv.slice(2);
const { paths = [], scripts = [], menu = false } = JSON.parse(readFileSync(request, "utf8"));
const here = dirname(fileURLToPath(import.meta.url));
mkdirSync(results, { recursive: true });
if (menu) {
  const all = [...readFileSync("internal/webui/pages.go", "utf8").matchAll(/path: "([^"]+)", page:/g)].map(([, path]) => path.replace("{slug}", "side-hustle"));
  // Pages of their own to a person, although they share the address of Debt payoff.
  all.push("/debt?view=loans", "/debt?view=credit");
  paths.push(...all.filter((path) => !paths.includes(path)));
}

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
  const child = spawn(process.execPath, args, { stdio: ["ignore", "pipe", "pipe"], timeout: 15 * 60 * 1000 });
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
  ...shares.map((share) => ({ name: `pictures of ${share.join(" ")}`, args: [join(here, "shots.mjs"), url, results, ...(menu ? ["--looks", "360-light,1280-dark"] : []), ...share] })),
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
if (menu) {
  // shots.mjs ends what it says about an address with "/events: 2 problems".
  const found = new Map(), soon = new Set();
  for (const { text } of ended) {
    let said = [];
    for (const line of text.split("\n").slice(1)) {
      const [, later] = /^(\/\S*): it only says that it is being rebuilt$/.exec(line) ?? [];
      if (later) { soon.add(later); continue; }
      const [, path, count] = /^(\/\S*): (no|\d+) problems?$/.exec(line) ?? [];
      if (path) found.set(path, count === "no" ? [] : said);
      said = path ? [] : [...said, line];
    }
  }
  const red = paths.filter((path) => found.get(path)?.length !== 0);
  const list = [
    `# ${red.length ? `${red.length} of ${paths.length} pages have a problem` : `None of ${paths.length} pages has a problem`}`, "",
    `Commit ${(process.env.GITHUB_SHA ?? "here").slice(0, 8)}, ${new Date().toISOString().slice(0, 16).replace("T", " ")} UTC, at 360 pixels light and 1280 dark.`, "",
    ...red.flatMap((path) => [`- **${path}**`, ...(found.get(path) ?? ["it did not come to an end, see output.txt"]).map((line) => `  - ${line.slice(0, 300).replaceAll("<", "&lt;")}`)]), "",
    `Sound: ${paths.filter((path) => !red.includes(path) && !soon.has(path)).join(", ") || "none"}`, "",
    ...(soon.size ? [`Not built yet, so nothing was checked: ${[...soon].join(", ")}`, ""] : []),
  ].join("\n");
  writeFileSync(join(results, "pages.md"), list);
  if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, list);
}
process.exit(bad ? 1 : 0);
