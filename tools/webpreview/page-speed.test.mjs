// SPDX-License-Identifier: MIT
//
// The parts of the page speed check that need no browser: node --test tools/webpreview/page-speed.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { spawnSync } from "node:child_process";
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { pagesFrom } from "./pagelist.mjs";

const run = (script, ...args) =>
  spawnSync(process.execPath, [`tools/webpreview/${script}`, ...args], { encoding: "utf8", env: { ...process.env, GITHUB_STEP_SUMMARY: "" } });

const folder = (t) => {
  const dir = mkdtempSync(join(tmpdir(), "page-speed-test-"));
  t.after(() => rmSync(dir, { recursive: true, force: true }));
  return dir;
};

test("addresses are read as people and Git Bash write them", () => {
  assert.deepEqual(pagesFrom(""), []);
  assert.deepEqual(pagesFrom(" /accounts  /debt?view=loans "), ["/accounts", "/debt?view=loans"]);
  assert.deepEqual(pagesFrom("accounts todo"), ["/accounts", "/todo"]);
  assert.deepEqual(pagesFrom("C:/Program Files/Git/accounts"), ["/accounts"]);
  assert.deepEqual(pagesFrom("C:/Program Files/Git/accounts /todo"), ["/accounts", "/todo"]);
  assert.deepEqual(pagesFrom("D:/Git/accounts D:/Git/todo"), ["/accounts", "/todo"]);
  assert.throws(() => pagesFrom("C:\\accounts"), /not the address of a page/);
  assert.throws(() => pagesFrom("--fail"), /not the address of a page/);
});

test("a shard without a page says so in its file", (t) => {
  const out = join(folder(t), "timing-1");
  const done = run("check-speed.mjs", "--pages", "C:/Program Files/Git/accounts", "--mode", "timing", "--shard", "1/6", "--out", out);
  assert.equal(done.status, 0, done.stderr);
  const file = JSON.parse(readFileSync(join(out, "numbers.json"), "utf8"));
  assert.deepEqual(file.asked, []);
  assert.equal(file.opts.shard, "1/6");
});

// summarize writes the files of the shards and gives back what the summary says about them.
const summarize = (t, shards) => {
  const dir = folder(t);
  for (const [name, data] of Object.entries(shards)) {
    mkdirSync(join(dir, "in", name), { recursive: true });
    writeFileSync(join(dir, "in", name, "numbers.json"), JSON.stringify(data));
  }
  const out = join(dir, "summary.md");
  const done = run("summarize-speed.mjs", "--in", join(dir, "in"), "--out", out);
  return { status: done.status, text: readFileSync(out, "utf8") };
};

const timing = (shard, asked, measured = asked) => ({
  opts: { mode: "timing", shard, txns: 3000, runs: 1 },
  asked,
  timingRows: measured.map((address) => ({ address, run: 0, open: 400, pause: 90, download: 0, tap: 40 })),
});
const memory = (shard, asked, measured = asked) => ({
  opts: { mode: "memory", shard, txns: 3000, cycles: 10 },
  asked,
  memoryRows: measured.map((address) => ({ address, holds: 1, kept: 0.01, memory10m: 0.1 })),
});

test("the summary is green when every page has its figures", (t) => {
  const { status, text } = summarize(t, {
    t0: timing("0/2", ["/accounts"]), t1: timing("1/2", ["/todo"]),
    m0: memory("0/2", ["/accounts"]), m1: memory("1/2", ["/todo"]),
  });
  assert.equal(status, 0, text);
  assert.match(text, /^\| \/accounts \|.* 400 \|/m);
  assert.match(text, /^\| \/todo \|.* 400 \|/m);
  assert.doesNotMatch(text, /NOT MEASURED/);
});

test("the summary is green when shards had no page to measure", (t) => {
  const { status, text } = summarize(t, {
    t0: timing("0/2", ["/accounts"]), t1: timing("1/2", []),
    m0: memory("0/2", ["/accounts"]), m1: memory("1/2", []),
  });
  assert.equal(status, 0, text);
});

test("the summary names a page that a shard did not get to", (t) => {
  const { status, text } = summarize(t, {
    t0: timing("0/1", ["/accounts", "/todo"], ["/accounts"]),
    m0: memory("0/1", ["/accounts", "/todo"], ["/todo"]),
  });
  assert.equal(status, 1);
  assert.match(text, /^- \/todo: timing$/m);
  assert.match(text, /^- \/accounts: memory$/m);
});

test("the summary names a shard that left nothing", (t) => {
  const { status, text } = summarize(t, {
    t0: timing("0/2", ["/accounts"]), m0: memory("0/2", ["/accounts"]), m1: memory("1/2", ["/todo"]),
  });
  assert.equal(status, 1);
  assert.match(text, /^- timing shard 1\/2 left no figures$/m);
  assert.match(text, /^\| \/todo \|/m);
});

test("the summary says it when nothing was measured at all", (t) => {
  const none = summarize(t, {});
  assert.equal(none.status, 1);
  assert.match(none.text, /no shard left any figures/);
  const empty = summarize(t, { t0: timing("0/1", []), m0: memory("0/1", []) });
  assert.equal(empty.status, 1);
  assert.match(empty.text, /no page was asked for/);
});
