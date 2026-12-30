// SPDX-License-Identifier: MIT
//
// Measures all four speed limits for any page address(es) against tools/webpreview/limits.json,
// using a large sample household (default: 50,000 transactions over 10 years, fixed seed in
// tools/webpreview/speed/main.go), a fixed mid-range phone CPU slowdown and Fast 4G network profile,
// several runs (reporting the middle value), and a time-lapse of repeated visits for memory after
// 10 minutes of use.
//
//	node tools/webpreview/check-speed.mjs /notifications /todo
//	node tools/webpreview/check-speed.mjs --enforced --app speed-app --out speed-results
//	node tools/webpreview/check-speed.mjs --all --txns 5000 --runs 3 --cycles 10
//	node tools/webpreview/check-speed.mjs --all --pages "accounts todo"
//
// --pages takes all addresses in one argument, also as Git Bash on Windows changes them (pagelist.mjs).
// Pages that are named come before --all.
//
// Measures:
//   download   KB transferred (encodedDataLength) when navigating to the page after app boot
//   open       ms from navigation until settled (nothing busy in or near the window, 500ms quiet), 4x CPU + Fast 4G
//   tap        ms from tapping the first safe control on the page to next paint (Event Timing / rAF)
//   pause      ms longest main-thread longtask while opening
//   holds      MB extra live heap while open, after double runtime.GC()
//   kept       MB average heap retained per repeat visit after closing, after double runtime.GC()
//   memory10m  MB net heap growth over the repeated-use time-lapse cycles after first-visit warmup
//
// Exits 1 when a page exceeds an enforced limit (page in limits.pages without "fail": false,
// top-level "fail": true, or --fail passed on the command line), or when a page throws an error.
import { appendFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { cpus, tmpdir } from "node:os";
import { join, resolve } from "node:path";
import { gzipSync } from "node:zlib";
import { pagesFrom } from "./pagelist.mjs";
import { build, middle, serve, shown } from "./speed.mjs";

const limitsPath = "tools/webpreview/limits.json";
const limits = JSON.parse(readFileSync(limitsPath, "utf8"));
const profile = limits.profile ?? {};

const args = process.argv.slice(2);
const opts = {
  household: "many",
  txns: profile.txns ?? 50000,
  tasks: 0,
  runs: profile.runs ?? 3,
  cycles: profile.cycles ?? 10,
  cpu: profile.cpu_slowdown ?? 4,
  refTarget: profile.ref_target_ms ?? 0,
  network: profile.network ?? "fast4g",
  app: "",
  out: "speed-results",
  shard: "",
  mode: "all",
  all: false,
  enforced: false,
  fail: false,
  listEnforced: false,
  pages: [],
};

for (let i = 0; i < args.length; i++) {
  const a = args[i];
  if (a === "--household") opts.household = args[++i];
  else if (a === "--txns") opts.txns = Number(args[++i]);
  else if (a === "--tasks") opts.tasks = Number(args[++i]);
  else if (a === "--runs") opts.runs = Number(args[++i]);
  else if (a === "--cycles") opts.cycles = Number(args[++i]);
  else if (a === "--cpu") opts.cpu = Number(args[++i]);
  else if (a === "--ref-target") opts.refTarget = Number(args[++i]);
  else if (a === "--network") opts.network = args[++i];
  else if (a === "--app") opts.app = args[++i];
  else if (a === "--out") opts.out = args[++i];
  else if (a === "--shard") opts.shard = args[++i];
  else if (a === "--mode") opts.mode = args[++i];
  else if (a === "--all") opts.all = true;
  else if (a === "--pages") opts.pages.push(...pagesFrom(args[++i]));
  else if (a === "--enforced") opts.enforced = true;
  else if (a === "--fail") opts.fail = true;
  else if (a === "--list-enforced") opts.listEnforced = true;
  else if (a === "--help" || a === "-h") {
    console.log("usage: node tools/webpreview/check-speed.mjs [paths...] [--pages \"paths\"] [--all|--enforced|--list-enforced] [--shard i/n] [--mode all|timing|memory] [--household many|sample] [--txns N] [--runs N] [--cycles N] [--cpu N] [--network fast4g|none] [--app dir] [--out dir] [--fail]");
    process.exit(0);
  } else if (a.startsWith("/")) {
    opts.pages.push(a);
  } else {
    throw new Error(`unknown argument: ${a}`);
  }
}

const enforcedPages = Object.entries(limits.pages ?? {})
  .filter(([, cfg]) => cfg && cfg.fail !== false)
  .map(([path]) => path);

if (opts.listEnforced) {
  console.log(enforcedPages.join("\n"));
  process.exit(0);
}

const allRoutes = () => {
  const routes = [...readFileSync("internal/webui/pages.go", "utf8").matchAll(/path: "([^"]+)", page:/g)]
    .map(([, path]) => path.replace("{slug}", "side-hustle"));
  // Include debt tab views whose legacy routes (/credit, /loans) have dedicated speed issues (#473, #479).
  for (const extra of ["/debt?view=credit", "/debt?view=loans"]) {
    if (!routes.includes(extra)) routes.push(extra);
  }
  return routes;
};

let addresses = opts.pages.length
  ? opts.pages
  : opts.all
    ? allRoutes()
    : opts.enforced
      ? enforcedPages
      : [];

if (opts.shard) {
  const match = /^(\d+)\/(\d+)$/.exec(opts.shard);
  if (!match) throw new Error(`invalid --shard value: ${opts.shard} (expected i/n)`);
  const index = Number(match[1]);
  const total = Number(match[2]);
  if (total < 1 || index < 0 || index >= total) {
    throw new Error(`invalid --shard bounds: ${opts.shard}`);
  }
  addresses = addresses.filter((_, i) => i % total === index);
  if (!addresses.length) {
    console.log(`Shard ${opts.shard} has no pages assigned; skipping.`);
    // The summary tells a shard without work from one that failed by this file.
    mkdirSync(opts.out, { recursive: true });
    writeFileSync(join(opts.out, "numbers.json"), JSON.stringify({ opts, asked: [] }, null, 2));
    process.exit(0);
  }
}

if (!addresses.length) {
  console.log(opts.enforced ? "No enforced pages in tools/webpreview/limits.json; nothing to check." : "No page addresses given. Pass paths, --all, or --enforced.");
  process.exit(opts.enforced ? 0 : 2);
}

const require = createRequire(resolve(process.env.CASHFLUX_E2E ?? "e2e", "package.json"));
const { chromium, devices } = require("playwright");

mkdirSync(opts.out, { recursive: true });
const say = (text) => {
  console.log(text);
  appendFileSync(join(opts.out, "speed.txt"), text + "\n");
};

const networkProfiles = {
  fast4g: {
    offline: false,
    latency: profile.latency_ms ?? 150,
    downloadThroughput: ((profile.download_kbps ?? 1600) * 1024) / 8,
    uploadThroughput: ((profile.upload_kbps ?? 750) * 1024) / 8,
  },
  none: null,
};
if (!(opts.network in networkProfiles)) {
  throw new Error(`unknown network profile: ${opts.network} (use fast4g or none)`);
}
if (!["all", "timing", "memory"].includes(opts.mode)) {
  throw new Error(`unknown mode: ${opts.mode} (use all, timing, or memory)`);
}

// routeOf strips the boot query parameters so navigating to /about from the boot page is seen as a no-op.
const routeOf = (rawUrl) => {
  const u = new URL(rawUrl);
  if (u.searchParams.has("household") || u.searchParams.has("txns")) return u.pathname;
  return u.pathname + u.search;
};

// inPage observes DOM settlement, long tasks, and Event Timing tap latency.
const inPage = () => {
  const w = (window.speedCheck = { start: 0, last: 0, long: [], taps: [] });
  const long = new PerformanceObserver((list) => w.long.push(...list.getEntries()));
  long.observe({ type: "longtask" });
  try {
    const taps = new PerformanceObserver((list) => w.taps.push(...list.getEntries()));
    taps.observe({ type: "event", durationThreshold: 16 });
    w.tapObserver = taps;
  } catch {
    w.tapObserver = null;
  }
  new MutationObserver(() => {
    w.last = performance.now();
  }).observe(document.body, { subtree: true, childList: true, characterData: true, attributes: true });
  const begin = () => {
    Object.assign(w, { start: performance.now(), last: 0, long: [], taps: [] });
  };
  w.open = (address) => {
    begin();
    history.pushState({}, "", address);
    dispatchEvent(new PopStateEvent("popstate", { state: history.state }));
  };
  // A section further down than NearMargin (internal/stopgap/near.go) loads once somebody scrolls to
  // it, so the page is ready although that section still says it is busy.
  w.busy = () => [...document.querySelectorAll('main [aria-busy="true"]')].some((e) => {
    const r = e.getBoundingClientRect();
    return r.bottom > -300 && r.top < innerHeight + 300;
  });
  w.calm = () => {
    w.long.push(...long.takeRecords());
    const mine = w.long.filter((l) => l.startTime + l.duration > w.start);
    const end = Math.max(w.last, ...mine.map((l) => l.startTime + l.duration));
    if (!w.last || performance.now() - end < 500 || w.busy()) return null;
    return {
      time: end - w.start,
      pause: Math.max(0, ...mine.map((l) => l.duration)),
      title: document.querySelector("h1")?.textContent ?? "",
    };
  };
  // asked are the questions to the kernel that tools/webpreview/speed/questions.go times, each with how long it took
  // and when it began.
  w.asked = () => (window.speedCalls ?? []).filter((c) => c.start >= w.start)
    .map((c) => `${c.name} ${Math.round(c.time)} at ${Math.round(c.start - w.start)}`).join(", ");
  w.choose = () => {
    const stays = (e) => !e.href || new URL(e.href).pathname === location.pathname;
    const seen = (e) => {
      // Closed <details> bodies rendered with overflow:clip keep non-zero rects and visibility:visible,
      // so skip descendants of any closed <details> except that disclosure's own <summary>.
      const closed = e.closest("details:not([open])");
      if (closed && !(e.tagName === "SUMMARY" && e.parentElement === closed)) return false;
      const r = e.getBoundingClientRect();
      return r.width > 0 && r.height > 0 && getComputedStyle(e).visibility !== "hidden" && !e.disabled && e.getAttribute("aria-disabled") !== "true";
    };
    for (const kind of ['a[href*="open="]', "button[aria-haspopup]", "button[aria-expanded]", '[role="tab"]:not([aria-selected="true"])', "summary", 'a[href*="?"]']) {
      const found = [...document.querySelectorAll("main " + kind)].find((e) => stays(e) && seen(e));
      if (!found) continue;
      document.querySelector("[data-measured]")?.removeAttribute("data-measured");
      found.setAttribute("data-measured", "");
      begin();
      return (found.getAttribute("aria-label") || found.textContent).trim().slice(0, 40) || kind;
    }
    return null;
  };
  w.tapped = () => {
    if (w.tapObserver) w.taps.push(...w.tapObserver.takeRecords());
    const eventMax = Math.max(0, ...w.taps.filter((e) => e.interactionId).map((e) => e.duration));
    if (eventMax > 0) return eventMax;
    return w.last > w.start ? w.last - w.start : 0;
  };
};

const calm = async (page) =>
  (await page.waitForFunction(() => window.speedCheck.calm(), null, { polling: 100, timeout: 120000 })).jsonValue();

const navigate = async (page, address) => {
  await page.evaluate((to) => window.speedCheck.open(to), address);
  return calm(page);
};

const bootUrl = (baseUrl) => {
  const params = new URLSearchParams();
  if (opts.household === "many") {
    params.set("household", "many");
    params.set("txns", String(opts.txns));
  } else {
    params.set("household", "sample");
  }
  if (opts.tasks > 0) params.set("tasks", String(opts.tasks));
  return `${baseUrl}/about?${params.toString()}`;
};

// Build only when --app is not supplied, and clean up our temp directory afterwards.
let appDir = opts.app;
let tempAppDir = "";
if (!appDir) {
  tempAppDir = mkdtempSync(join(tmpdir(), "cashflux-speed-"));
  appDir = tempAppDir;
  say(`Building tools/webpreview/speed into ${appDir}...`);
  build(appDir);
}
if (!existsSync(join(appDir, "app.wasm"))) {
  throw new Error(`app.wasm not found in ${appDir}`);
}
const wasmBytes = readFileSync(join(appDir, "app.wasm"));
const wasmSizeMB = (wasmBytes.length / 1e6).toFixed(1);
const wasmGzipMB = (gzipSync(wasmBytes, { level: 6 }).length / 1e6).toFixed(1);
const server = await serve(appDir);

const startBrowser = async (errors) => {
  const browser = await chromium.launch();
  const context = await browser.newContext({ ...devices["Pixel 7"], reducedMotion: "reduce" });
  const page = await context.newPage();
  page.setDefaultTimeout(60000);
  page.on("pageerror", (e) => errors.push(e.message.split("\n")[0]));
  await page.goto(bootUrl(server.url), { waitUntil: "commit" });
  await page.waitForSelector("h1", { timeout: 300000 });
  await page.evaluate(inPage);
  await page.waitForTimeout(1000);
  return { browser, page };
};

// refWork runs a fixed deterministic CPU loop inside the page to compare runner speeds.
// Returns the median of 5 runs after 3 warmup runs, plus all 5 raw samples.
const refWork = () => {
  const once = () => {
    const t0 = performance.now();
    let x = 0x12345678;
    const arr = new Int32Array(32768);
    for (let round = 0; round < 6; round++) {
      for (let i = 0; i < arr.length; i++) {
        x = Math.imul(x ^ (x >>> 15), 0x85ebca6b);
        x = Math.imul(x ^ (x >>> 13), 0xc2b2ae35);
        arr[i] = x ^ (x >>> 16);
      }
      arr.sort();
    }
    let acc = 0;
    for (let i = 0; i < arr.length; i++) acc = (acc + (Math.imul(arr[i], 31) ^ i)) | 0;
    return { dt: performance.now() - t0, acc };
  };
  for (let w = 0; w < 3; w++) once(); // warmup
  const samples = [];
  let checksum = 0;
  for (let i = 0; i < 5; i++) {
    const r = once();
    samples.push(r.dt);
    checksum = r.checksum ?? r.acc;
  }
  const sorted = [...samples].sort((a, b) => a - b);
  return { ms: sorted[2], samples, checksum };
};

const shortCPU = (model) =>
  String(model || "unknown")
    .replace(/\(R\)|\(TM\)|Processor/g, "")
    .replace(/\s+/g, " ")
    .trim();

const clampRate = (rate, maxRate) => Math.round(Math.min(maxRate, Math.max(1, rate)) * 100) / 100;

const cpuModel = cpus()[0]?.model ?? "unknown";
const timingRows = [];
const memoryRows = [];
const calibrations = [];
const errors = [];
let browserVersion = "";
let failed = 0;

// measureRaw settles cold-start spikes and post-boot turbo ramps on run-start
// so the initial CPU throttling factor is not set too low for the first pages.
const measureRaw = async (page, label) => {
  let raw = await page.evaluate(refWork);
  if (label !== "run-start") return raw;
  for (let attempt = 0; attempt < 2; attempt++) {
    const min = Math.min(...raw.samples);
    const max = Math.max(...raw.samples);
    const noisy = !(min > 0) || max / min > 1.2;
    await page.waitForTimeout(noisy ? 250 : 150);
    const next = await page.evaluate(refWork);
    const moved = raw.ms > 0 && Math.abs(next.ms - raw.ms) / raw.ms > 0.05;
    raw = next;
    if (!noisy && !moved) break;
  }
  return raw;
};

const calibrate = async (page, cdp, label, run, prevRate = 0, prevRawMs = 0) => {
  await cdp.send("Emulation.setCPUThrottlingRate", { rate: 1 });
  const raw = await measureRaw(page, label);
  let rate = opts.cpu;
  if (opts.refTarget > 0 && raw.ms > 0) {
    rate = clampRate(opts.refTarget / raw.ms, opts.cpu * 2);
  }
  const shifted =
    prevRate > 0 &&
    (Math.abs(rate - prevRate) / prevRate > 0.05 || (prevRawMs > 0 && Math.abs(raw.ms - prevRawMs) / prevRawMs > 0.05));
  await cdp.send("Emulation.setCPUThrottlingRate", { rate });
  const throttled = await page.evaluate(refWork);
  const entry = {
    label,
    run,
    at: new Date().toISOString(),
    cpuModel,
    rawMs: Number(raw.ms.toFixed(2)),
    rate,
    throttledMs: Number(throttled.ms.toFixed(2)),
    samples: raw.samples.map((v) => Number(v.toFixed(2))),
    shifted,
  };
  if (label === "run-start" || shifted || calibrations.length === 0) {
    calibrations.push(entry);
    console.log(
      `[calibrate ${label} run ${run + 1}] cpu="${shortCPU(cpuModel)}" raw=${entry.rawMs}ms factor=${rate}x throttled=${entry.throttledMs}ms${opts.refTarget > 0 ? ` target=${opts.refTarget}ms` : " (uncalibrated ref)"}${shifted ? " SHIFTED" : ""}`,
    );
  }
  return entry;
};

// flush writes what is known so far. "asked" are the pages this shard has to measure, so that the
// summary can name those it did not get to.
const flush = (verdict = {}) => {
  writeFileSync(
    join(opts.out, "numbers.json"),
    JSON.stringify(
      { opts, asked: addresses, cpuModel, refTargetMs: opts.refTarget, calibrations, wasmBytes: wasmBytes.length, browserVersion, timingRows, memoryRows, ...verdict, errors },
      null,
      2,
    ),
  );
};
flush();

try {
  if (opts.mode === "all" || opts.mode === "timing") {
    // Timing & added-download runs: calibrated CPU slowdown + network profile after boot.
    for (let run = 0; run < opts.runs; run++) {
      const { browser, page } = await startBrowser(errors);
      browserVersion = browser.version();
      try {
        const cdp = await page.context().newCDPSession(page);
        let cal = await calibrate(page, cdp, "run-start", run);
        let lastCalAt = Date.now();
        await cdp.send("Network.enable");
        if (networkProfiles[opts.network]) {
          await cdp.send("Network.emulateNetworkConditions", networkProfiles[opts.network]);
        }
        let addedBytes = 0;
        cdp.on("Network.loadingFinished", (evt) => {
          addedBytes += evt.encodedDataLength ?? 0;
        });

        const from = Math.floor((run * addresses.length) / Math.max(1, opts.runs));
        const order = [...addresses.slice(from), ...addresses.slice(0, from)];
        for (let idx = 0; idx < order.length; idx++) {
          const address = order[idx];
          if (idx > 0 && (idx % 2 === 0 || Date.now() - lastCalAt > 45000)) {
            cal = await calibrate(page, cdp, "recheck", run, cal.rate, cal.rawMs);
            lastCalAt = Date.now();
          }
          const row = { address, run, cpuModel, cpuRate: cal.rate, refRawMs: cal.rawMs, refThrottledMs: cal.throttledMs };
          timingRows.push(row);
          try {
            const neutral = address === "/about" ? "/help" : "/about";
            if (routeOf(page.url()) === address) await navigate(page, neutral);
            addedBytes = 0;
            const opened = await navigate(page, address);
            row.open = opened.time;
            row.pause = opened.pause;
            row.download = addedBytes / 1024;
            row.asked = await page.evaluate(() => window.speedCheck.asked());
            if (opened.title === "This page does not exist") {
              throw new Error("page rendered not-found");
            }
            row.control = await page.evaluate(() => window.speedCheck.choose());
            if (row.control) {
              await page.locator("[data-measured]").tap({ timeout: 5000 });
              await page.waitForTimeout(700);
              if (new URL(page.url()).pathname === new URL(address, server.url).pathname) {
                row.tap = await page.evaluate(() => window.speedCheck.tapped());
              } else {
                row.control += " (navigated)";
              }
              await page.keyboard.press("Escape").catch(() => {});
            }
            if (row.asked) console.log(`[timing run ${run + 1}/${opts.runs}] ${address} asks the kernel: ${row.asked} (ms)`);
            console.log(`[timing run ${run + 1}/${opts.runs}] ${address}: open=${row.open.toFixed(0)}ms pause=${row.pause.toFixed(0)}ms tap=${row.tap?.toFixed(0) ?? "-"}ms cpu=${shortCPU(cpuModel)} rate=${cal.rate}x ref=${cal.rawMs}/${cal.throttledMs}ms`);
          } catch (e) {
            row.wrong = String(e).split("\n")[0].slice(0, 160);
            console.log(`[timing run ${run + 1}/${opts.runs}] ${address}: ERROR ${row.wrong}`);
            failed++;
          }
          flush();
        }
      } finally {
        await browser.close();
      }
    }
  }

  if (opts.mode === "all" || opts.mode === "memory") {
    // Memory time-lapse runs: repeated open/close cycles with double GC.
    const { browser, page } = await startBrowser(errors);
    if (!browserVersion) browserVersion = browser.version();
    try {
      const used = async () => (await page.evaluate(() => window.speedMemory())).used;
      const cycles = Math.max(2, opts.cycles);
      for (const address of addresses) {
        const neutral = address === "/about" ? "/help" : "/about";
        const row = { address, cycles };
        memoryRows.push(row);
        try {
          if (routeOf(page.url()) !== neutral) await navigate(page, neutral);
          const before = await used();
          const afterClose = [];
          for (let c = 0; c < cycles; c++) {
            await navigate(page, address);
            if (c === 0) row.holds = (await used()) - before;
            await navigate(page, neutral);
            afterClose.push(await used());
          }
          row.kept = (afterClose.at(-1) - afterClose[0]) / (cycles - 1);
          row.memory10m = afterClose.at(-1) - afterClose[0];
          console.log(`[memory] ${address}: holds=${row.holds.toFixed(1)}MB kept=${row.kept.toFixed(2)}MB mem10m=${row.memory10m.toFixed(2)}MB`);
        } catch (e) {
          row.wrong = String(e).split("\n")[0].slice(0, 160);
          console.log(`[memory] ${address}: ERROR ${row.wrong}`);
          failed++;
        }
        flush();
      }
    } finally {
      await browser.close();
    }
  }
} finally {
  server.stop();
  if (tempAppDir) rmSync(tempAppDir, { recursive: true, force: true });
}

const enforcedFor = (address) => {
  if (opts.fail) return true;
  if (limits.fail === true) return true;
  const pageCfg = limits.pages?.[address];
  return Boolean(pageCfg && pageCfg.fail !== false);
};

const limitFor = (address, key) => limits.pages?.[address]?.[key] ?? limits["every page"]?.[key];

const over = [];
const warnings = [];
const judge = (address, key, values, digits = 0) => {
  const real = values.filter(Number.isFinite);
  if (!real.length) return "–";
  const med = middle(real);
  const limit = limitFor(address, key);
  const exceeded = limit !== undefined && med > limit;
  if (exceeded) {
    const msg = `${address}: ${key} ${med.toFixed(digits)} > limit ${limit}`;
    if (enforcedFor(address)) over.push(msg);
    else warnings.push(msg);
  }
  const text = real.length > 1 ? shown(real, digits) : med.toFixed(digits);
  return exceeded ? `**${text}**` : text;
};

const lines = addresses.map((address) => {
  const mine = timingRows.filter((r) => r.address === address);
  const mem = memoryRows.find((m) => m.address === address);
  const of = (k) => mine.map((r) => r[k]);
  const wrong = [...new Set([...of("wrong"), mem?.wrong].filter(Boolean))].join("; ");
  const control = of("control").find(Boolean) ?? "none";
  const rateVals = of("cpuRate").filter(Number.isFinite);
  const rawVals = of("refRawMs").filter(Number.isFinite);
  const thrVals = of("refThrottledMs").filter(Number.isFinite);
  const runnerCell = shortCPU(of("cpuModel").find(Boolean) ?? cpuModel);
  const factorCell = rateVals.length ? `${middle(rateVals).toFixed(2)}x` : "–";
  const refCell = rawVals.length ? `${middle(rawVals).toFixed(1)}/${thrVals.length ? middle(thrVals).toFixed(1) : "–"}` : "–";
  return `| ${address} | ${judge(address, "download", of("download"), 1)} | ${judge(address, "open", of("open"))} | ${judge(address, "pause", of("pause"))} | ${judge(address, "tap", of("tap"))} | ${control} | ${judge(address, "holds", [mem?.holds], 1)} | ${judge(address, "kept", [mem?.kept], 2)} | ${judge(address, "memory10m", [mem?.memory10m], 2)} | ${runnerCell} | ${factorCell} | ${refCell} |${wrong ? ` ${wrong}` : ""}`;
});

const householdDesc = opts.household === "many" ? `large household (${opts.txns} transactions, 10 years, fixed seed)` : "sample household";
const netDesc = opts.network === "none" ? "unthrottled" : `${opts.network} (${profile.latency_ms ?? 150}ms, ${profile.download_kbps ?? 1600} kbps down, ${profile.upload_kbps ?? 750} kbps up)`;
const calNote = opts.refTarget > 0 ? `calibrated to ref target ${opts.refTarget} ms (base ${opts.cpu}x)` : `base ${opts.cpu}x (uncalibrated; set profile.ref_target_ms after first run)`;
const report = [
  `## Page speed check: ${addresses.length} page(s), ${opts.runs} runs (middle, min–max)`,
  "",
  `${process.env.GITHUB_ACTIONS ? "GitHub runner" : "Local"}: ${cpus().length} x ${cpuModel}, Chromium ${browserVersion}, Pixel 7, CPU ${calNote}, network ${netDesc}, ${householdDesc}.`,
  `Shared boot binary (tools/webpreview/speed): ${wasmSizeMB} MB raw, ${wasmGzipMB} MB gzip. Memory after 10 minutes uses a time-lapse of ${Math.max(2, opts.cycles)} repeated open/close cycles with double GC.`,
  "",
  "| Page | Download (KB) | Open (ms) | Pause (ms) | Tap (ms) | Tapped | Holds (MB) | Kept/visit (MB) | Mem 10m (MB) | Runner | Factor | Ref (raw/thr ms) |",
  "|---|---:|---:|---:|---:|---|---:|---:|---:|---|---:|---:|",
  ...lines,
  "",
  over.length ? `FAILED (${over.length} enforced limit(s) exceeded):\n${over.map((m) => `- ${m}`).join("\n")}` : "No enforced limits exceeded.",
  ...(warnings.length ? ["", `Warnings (${warnings.length} unenforced):\n${warnings.map((m) => `- ${m}`).join("\n")}`] : []),
  ...(errors.length ? ["", `Page errors:\n${[...new Set(errors)].map((e) => `- ${e}`).join("\n")}`] : []),
].join("\n");

say(report);
flush({ over, warnings });
if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, report + "\n");
if (failed || errors.length || over.length) process.exitCode = 1;
