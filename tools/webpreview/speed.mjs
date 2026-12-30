// SPDX-License-Identifier: MIT
//
// Measures how fast a page is with 50,000 transactions of ten years, beside the sample household: from
// the click on its link until the answer is on the screen, a change of what it shows, the share of the
// kernel, of building the page and of drawing, the longest time in which nothing reacts, and memory. A
// further run of each with a profile says where the time goes. A page needs a script of a few lines, such as
// pages/speed-reports.mjs, and runs on GitHub, where nobody else uses the machine:
//
//	scripts/port-look.sh tip --script speed-reports.mjs
//
// It builds tools/webpreview/speed for itself. The results are tables in output.txt, numbers.json and
// profiles that open in the developer tools of Chrome. Times are in milliseconds, without motion. A
// script gets fifteen minutes there, so no run begins after eleven, and the tables say how many there were.
import { execFileSync } from "node:child_process";
import { appendFileSync, createReadStream, cpSync, existsSync, mkdirSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import { createRequire } from "node:module";
import { cpus, totalmem } from "node:os";
import { extname, join, resolve } from "node:path";

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const loadChromium = () => require("playwright").chromium;

const households = ["sample", "many"];
const began = Date.now(), enough = 11 * 60 * 1000;
const types = { ".wasm": "application/wasm", ".js": "text/javascript", ".html": "text/html; charset=utf-8", ".woff2": "font/woff2", ".json": "application/json; charset=utf-8" };

export const build = (app) => {
  mkdirSync(app, { recursive: true });
  // With the names of the functions, for the profile, and without what only a debugger needs.
  execFileSync("go", ["run", "./tools/webrelease", "-build", "-speed", "-wasm", join(app, "app.wasm")], { stdio: "inherit" });
  const root = execFileSync("go", ["env", "GOROOT"], { encoding: "utf8" }).trim();
  cpSync(join(root, "lib/wasm/wasm_exec.js"), join(app, "wasm_exec.js"));
  cpSync("cmd/cashflux-web/index.html", join(app, "index.html"));
  cpSync("web/fonts", join(app, "fonts"), { recursive: true });
  cpSync("internal/webui/language/texts", join(app, "texts"), { recursive: true });
};

export const serve = async (app) => {
  const server = createServer((asked, answer) => {
    let file = join(app, new URL(asked.url, "http://localhost").pathname);
    if (!existsSync(file) || !statSync(file).isFile()) file = join(app, "index.html");
    answer.writeHead(200, { "Content-Type": types[extname(file)] ?? "application/octet-stream", "Content-Length": statSync(file).size });
    createReadStream(file).pipe(answer);
  });
  await new Promise((done) => server.listen(0, "localhost", done));
  return { url: `http://localhost:${server.address().port}`, stop: () => server.close() };
};

// inPage watches the page from inside. The clock starts with the click as the browser took it in.
const inPage = (answer) => {
  const read = new Function(`return (${answer})()`);
  const w = window.speed = { long: [] };
  const see = (list) => { for (const e of list) w.long.push({ start: e.startTime, time: e.duration }); };
  const observer = new PerformanceObserver((list) => see(list.getEntries()));
  observer.observe({ type: "longtask" });
  w.flush = () => see(observer.takeRecords());
  w.arm = () => {
    Object.assign(w, { before: read(), start: 0, answered: 0, painted: 0, last: 0, calls: window.speedCalls.length });
    addEventListener("click", (e) => { w.start = e.timeStamp; }, { capture: true, once: true });
  };
  new MutationObserver(() => {
    if (!w.start) return;
    w.last = performance.now();
    if (w.answered) return;
    const now = read();
    if (!now || now === w.before) return;
    w.answered = w.last;
    requestAnimationFrame(() => { const c = new MessageChannel(); c.port1.onmessage = () => { w.painted = performance.now(); }; c.port2.postMessage(0); });
  }).observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true });
};

export const middle = (list) => { const s = [...list].sort((a, b) => a - b), at = s.length >> 1; return s.length % 2 ? s[at] : (s[at - 1] + s[at]) / 2; };
export const shown = (list, digits = 0) => { const real = list.filter(Number.isFinite); return real.length ? `${middle(real).toFixed(digits)} (${Math.min(...real).toFixed(digits)}–${Math.max(...real).toFixed(digits)})` : "–"; };

// owner says whose work a sample of the profile is, from the functions it stands in, innermost first.
const owner = (names) => {
  const has = (what) => names.some((n) => what.test(n));
  if (/^\(idle\)$/.test(names[0])) return "";
  if (has(/^runtime\.(gcBgMarkWorker|gcAssist|bgsweep|gcStart|gcMark|bgscavenge|gcDrain|sweepone|scanobject|scanSpan|greyobject)/)) return "Go collects garbage";
  if (has(/CashFlux_internal_store|ncruces|database_sql|sqlite/)) return "kernel: reading the store";
  if (has(/encoding_json/) && !has(/GoWebFrame/)) return "kernel: decoding records";
  if (has(/CashFlux_internal_(kernel|lookback|counted|currency|money|categorytree|payeealias|transferpair|reconcile|reviewqueue|dateutil)/) && !has(/CashFlux_internal_webui/)) return "kernel: working it out";
  if (has(/CashFlux_internal_webui|GoWebFrameWidgets|GoWebFrameWerks/)) return "building the page";
  if (/^\((program|garbage collector)\)$/.test(names[0]) || has(/^(insertBefore|appendChild|setAttribute|getBoundingClientRect)/)) return "the browser itself";
  if (has(/syscall_js|valueCall|valueSet|valueGet|valueNew/)) return "the bridge between Go and the browser";
  return "Go, not known for whom";
};

const summary = (profile) => {
  const node = new Map(profile.nodes.map((n) => [n.id, n]));
  for (const n of profile.nodes) for (const c of n.children ?? []) node.get(c).parent = n;
  const stack = new Map();
  const names = (n) => { if (!stack.has(n)) stack.set(n, [n.callFrame.functionName || "(no name)", ...(n.parent ? names(n.parent) : [])]); return stack.get(n); };
  const owners = {}, self = {}, inside = {};
  let total = 0;
  profile.samples.forEach((id, i) => {
    const all = names(node.get(id)), time = (profile.timeDeltas[i + 1] ?? 0) / 1000, who = owner(all);
    if (!who) return;
    total += time;
    owners[who] = (owners[who] ?? 0) + time;
    self[all[0]] = (self[all[0]] ?? 0) + time;
    for (const name of new Set(all)) if (/CashFlux|GoWebFrame|encoding_json|database_sql|^runtime\.(gcBgMarkWorker|mallocgc|gcAssistAlloc)/.test(name)) inside[name] = (inside[name] ?? 0) + time;
  });
  const top = (of, count) => Object.entries(of).sort((a, b) => b[1] - a[1]).slice(0, count).map(([name, time]) => `${time.toFixed(0).padStart(7)}  ${(100 * time / total).toFixed(0).padStart(3)} %  ${name.replace("github.com_monstercameron_", "")}`).join("\n");
  return `${total.toFixed(0)} ms of work\n-- whose\n${top(owners, 12)}\n-- in and below a function\n${top(inside, 45)}\n-- in a function itself\n${top(self, 25)}`;
};

// measure does everything. page.answer is a function for the browser that returns the text of the
// answer, or nothing while it is not there. Each of page.changes gets the page ready with prepare and
// returns what to click. The answer has to be another one after it.
export const measure = async ({ name, address, answer, changes, runs = 5, width = 1280 }) => {
  const dir = process.argv[3] ?? "speed";
  mkdirSync(dir, { recursive: true });
  // What is said is also in a file at once, for a run that is cut off.
  const say = (text) => { console.log(text); appendFileSync(join(dir, "speed.txt"), text + "\n"); };
  build("speed-app");
  const { url, stop } = await serve("speed-app");
  const rows = [], memories = [], starts = [];
  let failed = 0, version = "";

  const chromium = loadChromium();
  const visit = async (household, run, profiled) => {
    const browser = await chromium.launch();
    version = browser.version();
    try {
      const page = await (await browser.newContext({ viewport: { width, height: 900 }, reducedMotion: "reduce" })).newPage();
      page.setDefaultTimeout(60000);
      page.on("pageerror", (e) => { failed++; say(`PAGE ERROR ${e.message.split("\n")[0]}`); });
      const asked = Date.now();
      await page.goto(`${url}/about?household=${household}`, { waitUntil: "commit" });
      const link = page.locator(`a[href="${address}"]`).filter({ visible: true }).first();
      await link.waitFor({ timeout: 300000 });
      starts.push({ household, time: Date.now() - asked });
      say(`${Math.round((Date.now() - began) / 1000)} s: ${household}, run ${run}, the app is there after ${Date.now() - asked} ms`);
      await page.evaluate(inPage, String(answer));
      await page.waitForTimeout(2000);
      const tools = await page.context().newCDPSession(page);
      await tools.send("Performance.enable");
      const spent = async () => Object.fromEntries((await tools.send("Performance.getMetrics")).metrics.map((m) => [m.name, m.value * 1000]));
      const remember = async (when) => { if (!profiled) memories.push({ household, run, when, ...(await page.evaluate(() => window.speedMemory())) }); };
      const press = async (what, target) => {
        await page.evaluate(() => window.speed.arm());
        if (profiled) { await tools.send("Profiler.enable"); await tools.send("Profiler.setSamplingInterval", { interval: 500 }); await tools.send("Profiler.start"); }
        const before = await spent();
        await target.click();
        await page.waitForFunction(() => window.speed.painted && performance.now() - window.speed.last > 800 && !document.querySelector('main [aria-busy="true"]'), null, { polling: 200 });
        const after = await spent();
        if (profiled) {
          const { profile } = await tools.send("Profiler.stop");
          const file = `${household}-${what}`.replaceAll(/\W+/g, "-");
          writeFileSync(join(dir, `${file}.cpuprofile`), JSON.stringify(profile));
          say(`\n### Profile: ${household}, ${what}\n${summary(profile)}`);
          return;
        }
        const seen = await page.evaluate(() => {
          const w = window.speed;
          w.flush();
          const calls = window.speedCalls.slice(w.calls);
          return {
            answer: w.painted - w.start, settled: w.last - w.start, longest: Math.max(0, ...w.long.filter((l) => l.start + l.time > w.start).map((l) => l.time)),
            kernel: calls.reduce((sum, c) => sum + c.time, 0), calls: calls.map((c) => `${c.name} ${Math.round(c.time)}`).join(", "), nodes: document.querySelectorAll("*").length,
          };
        });
        const drawing = after.LayoutDuration + after.RecalcStyleDuration - before.LayoutDuration - before.RecalcStyleDuration;
        const script = after.ScriptDuration - before.ScriptDuration;
        rows.push({ household, run, what, ...seen, building: script - seen.kernel, drawing, all: after.TaskDuration - before.TaskDuration });
      };
      await remember("before");
      await press("open", link);
      if (run === 1) await page.screenshot({ path: join(dir, `${household}.png`) });
      await remember("open");
      for (const change of profiled ? changes.slice(0, 2) : changes) {
        await change.prepare?.(page);
        await press(change.name, change.press(page));
      }
      await remember(`after ${changes.length} changes`);
    } catch (e) {
      failed++;
      say(`FAIL ${household}, run ${run}: ${String(e).split("\n")[0]}`);
      await browser.contexts()[0]?.pages()[0]?.screenshot({ path: join(dir, `fail-${household}-${run}.png`) }).catch(() => {});
    }
    await browser.close();
  };

  let done = 0;
  while (done < runs && (done === 0 || Date.now() - began < enough)) {
    done++;
    for (const household of households) await visit(household, done, false);
    // The profile makes everything slower, so its times are only good for comparing with each other.
    if (done === 1) for (const household of households) await visit(household, 0, true);
  }
  writeFileSync(join(dir, "numbers.json"), JSON.stringify({ rows, memories, starts }, null, 1));

  say(`## ${name}: ${done} runs, the middle one (least–most), in ms\n`);
  say(`${process.env.GITHUB_ACTIONS ? "GitHub runner ubuntu-latest" : "Here"}: ${cpus().length} × ${cpus()[0].model}, ${Math.round(totalmem() / 2 ** 30)} GB, Chromium ${version}, ${width} px, without motion\n`);
  say("| Household | What | Answer on the screen | Kernel | Building the page | Drawing | Longest pause | Questions of the last run | Elements |\n|---|---|---|---|---|---|---|---|---|");
  for (const household of households) for (const what of new Set(rows.map((r) => r.what))) {
    const those = rows.filter((r) => r.household === household && r.what === what), of = (key) => shown(those.map((r) => r[key]));
    if (those.length) say(`| ${household} | ${what} (${those.length}) | ${of("answer")} | ${of("kernel")} | ${of("building")} | ${of("drawing")} | ${of("longest")} | ${those.at(-1).calls} | ${those.at(-1).nodes} |`);
  }
  say("\n| Household | Memory | Used, MB | Taken from the browser, MB |\n|---|---|---|---|");
  for (const household of households) for (const when of new Set(memories.map((m) => m.when))) {
    const those = memories.filter((m) => m.household === household && m.when === when);
    say(`| ${household} | ${when} | ${shown(those.map((m) => m.used), 1)} | ${shown(those.map((m) => m.taken), 1)} |`);
  }
  for (const household of households) say(`\nStart of the app, ${household}, with making up the household: ${shown(starts.filter((s) => s.household === household).map((s) => s.time))}`);
  stop();
  if (failed) process.exitCode = 1;
};
