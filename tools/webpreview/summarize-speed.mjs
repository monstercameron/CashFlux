// SPDX-License-Identifier: MIT
//
// Combines shard numbers.json outputs produced by check-speed.mjs into one
// sorted markdown table for GitHub Actions job summaries and artifacts. It names every page and
// every shard without figures, and is not green then.
//
//	node tools/webpreview/summarize-speed.mjs --in speed-shards --out speed-summary/summary.md
import { appendFileSync, existsSync, mkdirSync, readdirSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { middle, shown } from "./speed.mjs";

const args = process.argv.slice(2);
let inDir = "speed-shards";
let outFile = "speed-summary/summary.md";
const limitsPath = "tools/webpreview/limits.json";

for (let i = 0; i < args.length; i++) {
  if (args[i] === "--in") inDir = args[++i];
  else if (args[i] === "--out") outFile = args[++i];
  else throw new Error(`unknown argument: ${args[i]}`);
}

const limits = JSON.parse(readFileSync(limitsPath, "utf8"));
const profile = limits.profile ?? {};

const modes = ["timing", "memory"];

const findFiles = (dir) => {
  if (!existsSync(dir)) return [];
  const out = [];
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry);
    if (statSync(full).isDirectory()) out.push(...findFiles(full));
    else if (entry === "numbers.json") out.push(full);
  }
  return out.sort();
};

const files = findFiles(inDir);

const asked = new Set();
const arrived = new Set();
let shards = 0;
const timingRows = [];
const memoryRows = [];
const calibrations = [];
const over = [];
const warnings = [];
const errors = [];
let wasmBytes = 0;
let opts = {};
let refTargetMs = 0;

for (const file of files) {
  const data = JSON.parse(readFileSync(file, "utf8"));
  if (!wasmBytes && data.wasmBytes) wasmBytes = data.wasmBytes;
  if (!opts.txns && data.opts) opts = data.opts;
  if (!refTargetMs && data.refTargetMs) refTargetMs = data.refTargetMs;
  for (const address of data.asked ?? []) asked.add(address);
  const [index, total] = (data.opts?.shard || "0/1").split("/").map(Number);
  shards = Math.max(shards, total);
  for (const mode of modes) {
    if ((data.opts?.mode ?? "all") === "all" || data.opts.mode === mode) arrived.add(`${mode} ${index}`);
  }
  timingRows.push(...(data.timingRows ?? []));
  memoryRows.push(...(data.memoryRows ?? []));
  calibrations.push(...(data.calibrations ?? []));
  over.push(...(data.over ?? []));
  warnings.push(...(data.warnings ?? []));
  errors.push(...(data.errors ?? []));
}

const shortCPU = (model) =>
  String(model || "unknown")
    .replace(/\(R\)|\(TM\)|Processor/g, "")
    .replace(/\s+/g, " ")
    .trim();

const enforcedFor = (address) => {
  if (limits.fail === true) return true;
  const cfg = limits.pages?.[address];
  return Boolean(cfg && cfg.fail !== false);
};
const limitFor = (address, key) => limits.pages?.[address]?.[key] ?? limits["every page"]?.[key];

const judge = (address, key, values, digits = 0) => {
  const real = values.filter(Number.isFinite);
  if (!real.length) return "–";
  const med = middle(real);
  const limit = limitFor(address, key);
  const text = real.length > 1 ? shown(real, digits) : med.toFixed(digits);
  return limit !== undefined && med > limit ? `**${text}**` : text;
};

const addresses = [...new Set([...asked, ...timingRows.map((r) => r.address), ...memoryRows.map((r) => r.address)])];
addresses.sort((a, b) => {
  const medOf = (addr) => {
    const vals = timingRows.filter((r) => r.address === addr).map((r) => r.open).filter(Number.isFinite);
    return vals.length ? middle(vals) : -1;
  };
  return medOf(b) - medOf(a) || a.localeCompare(b);
});

const unmeasured = [];
if (!files.length) unmeasured.push("no shard left any figures; the logs of the measuring jobs say why");
else if (!addresses.length) unmeasured.push("no page was asked for");
for (const mode of modes) {
  for (let i = 0; i < shards; i++) {
    if (!arrived.has(`${mode} ${i}`)) unmeasured.push(`${mode} shard ${i}/${shards} left no figures`);
  }
}
for (const address of addresses) {
  const timed = timingRows.some((r) => r.address === address && Number.isFinite(r.open));
  const held = memoryRows.some((r) => r.address === address && Number.isFinite(r.memory10m));
  if (!timed || !held) unmeasured.push(`${address}: ${[!timed && "timing", !held && "memory"].filter(Boolean).join(" and ")}`);
}

const lines = addresses.map((address) => {
  const mine = timingRows.filter((r) => r.address === address);
  const mem = memoryRows.find((m) => m.address === address);
  const of = (k) => mine.map((r) => r[k]);
  const wrong = [...new Set([...of("wrong"), mem?.wrong].filter(Boolean))].join("; ");
  const control = of("control").find(Boolean) ?? "none";
  const mode = enforcedFor(address) ? "enforced" : "shown";
  const runner = shortCPU(of("cpuModel").find(Boolean) ?? "unknown");
  const rateVals = of("cpuRate").filter(Number.isFinite);
  const rawVals = of("refRawMs").filter(Number.isFinite);
  const thrVals = of("refThrottledMs").filter(Number.isFinite);
  const factor = rateVals.length ? `${middle(rateVals).toFixed(2)}x` : "–";
  const ref = rawVals.length ? `${middle(rawVals).toFixed(1)}/${thrVals.length ? middle(thrVals).toFixed(1) : "–"}` : "–";
  return `| ${address} | ${mode} | ${judge(address, "download", of("download"), 1)} | ${judge(address, "open", of("open"))} | ${judge(address, "pause", of("pause"))} | ${judge(address, "tap", of("tap"))} | ${control} | ${judge(address, "holds", [mem?.holds], 1)} | ${judge(address, "kept", [mem?.kept], 2)} | ${judge(address, "memory10m", [mem?.memory10m], 2)} | ${runner} | ${factor} | ${ref} |${wrong ? ` ${wrong}` : ""}`;
});

const calLines = calibrations.map(
  (c) =>
    `- ${shortCPU(c.cpuModel)} (${c.label}, run ${c.run + 1}): raw **${c.rawMs} ms** (samples: ${c.samples.join(", ")}) → factor **${c.rate}x**, throttled **${c.throttledMs} ms**${c.shifted ? " *(factor updated)*" : ""}`,
);

const wasmSizeMB = (wasmBytes / 1e6).toFixed(1);
const netDesc = opts.network === "none" ? "unthrottled" : `${opts.network ?? "fast4g"} (${profile.latency_ms ?? 150}ms, ${profile.download_kbps ?? 1600} kbps down, ${profile.upload_kbps ?? 750} kbps up)`;
const calNote = refTargetMs > 0 ? `calibrated to ref target ${refTargetMs} ms (base ${opts.cpu ?? 4}x)` : `base ${opts.cpu ?? 4}x (uncalibrated; pin profile.ref_target_ms after measuring fastest runner)`;
const report = [
  `## All pages speed check: ${addresses.length} page(s), ${files.length} shard(s), ${opts.runs ?? 3} runs (middle, min–max)`,
  "",
  `Profile: Pixel 7, CPU ${calNote}, network ${netDesc}, ${opts.household === "sample" ? "sample household" : `${opts.txns ?? 3000} transactions over 10 years`}.`,
  `Shared boot binary: ${wasmSizeMB} MB raw. Values over limits.json thresholds are bold; only \`enforced\` pages (\`"fail": true\`) fail CI.`,
  "",
  "| Page | Mode | Download (KB) | Open (ms) | Pause (ms) | Tap (ms) | Tapped | Holds (MB) | Kept/visit (MB) | Mem 10m (MB) | Runner | Factor | Ref (raw/thr ms) |",
  "|---|---|---:|---:|---:|---:|---|---:|---:|---:|---|---:|---:|",
  ...lines,
  ...(unmeasured.length ? ["", `NOT MEASURED (${unmeasured.length}):\n${unmeasured.map((m) => `- ${m}`).join("\n")}`] : []),
  ...(calLines.length ? ["", "### Runner calibration", ...calLines] : []),
  "",
  over.length ? `FAILED (${over.length} enforced limit(s) exceeded):\n${over.map((m) => `- ${m}`).join("\n")}` : "No enforced limits exceeded.",
  ...(warnings.length ? ["", `Warnings (${warnings.length} unenforced):\n${warnings.map((m) => `- ${m}`).join("\n")}`] : []),
  ...(errors.length ? ["", `Page errors:\n${[...new Set(errors)].map((e) => `- ${e}`).join("\n")}`] : []),
].join("\n");

mkdirSync(dirname(outFile), { recursive: true });
writeFileSync(outFile, report + "\n");
console.log(report);
if (process.env.GITHUB_STEP_SUMMARY) {
  appendFileSync(process.env.GITHUB_STEP_SUMMARY, report + "\n");
}
if (unmeasured.length || over.length || errors.length || timingRows.some((r) => r.wrong) || memoryRows.some((r) => r.wrong)) {
  process.exitCode = 1;
}
