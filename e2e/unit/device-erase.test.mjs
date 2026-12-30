import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import erase from "../../web/device-erase.js";

function fixture({ blocked = false } = {}) {
  const names = new Set([
    "cashflux", "cashflux-kv", "cashflux-kv-v2:other-account",
    "cashflux-atrest-keys-v1:other-workspace", "cashflux-refresh-v1:other-account",
    "cfv2:other-workspace", "cashflux-sign-in", "unrelated-app",
  ]);
  const savedCaches = new Set(["cashflux-fav1-old", "cashflux-private-legacy", "unrelated-cache"]);
  const values = new Map([
    ["cashflux:workspaces", "two workspaces"],
    ["cashflux:sync-queue", "pending snapshot"],
    ["cf.artifactSalt", "legacy salt"],
    [erase.marker, "ticket"],
    ["unrelated:key", "keep"],
  ]);
  const localStorage = {
    get length() { return values.size; },
    key(index) { return Array.from(values.keys())[index] ?? null; },
    removeItem(key) { values.delete(key); },
  };
  const indexedDB = {
    async databases() { return Array.from(names, (name) => ({ name })); },
    deleteDatabase(name) {
      const request = {};
      setTimeout(() => {
        if (blocked) request.onblocked?.();
        else { names.delete(name); request.onsuccess?.(); }
      }, 0);
      return request;
    },
  };
  const caches = {
    async keys() { return Array.from(savedCaches); },
    async delete(name) { return savedCaches.delete(name); },
  };
  const env = { indexedDB, caches, localStorage, document: { baseURI: "https://app.test/cashflux/erase-device.html" }, navigator: { serviceWorker: { async getRegistrations() { return []; } } } };
  return { env, names, savedCaches, values };
}

test("erase removes every CashFlux storage family while retaining unrelated origins and the retry marker", async () => {
  const { env, names, savedCaches, values } = fixture();
  const result = await erase.erase(env);
  assert.equal(result.before.databases.length, 7);
  assert.deepEqual(result.after, { databases: [], caches: [], localKeys: [] });
  assert.deepEqual(Array.from(names), ["unrelated-app"]);
  assert.deepEqual(Array.from(savedCaches), ["unrelated-cache"]);
  assert.deepEqual(Array.from(values.keys()), [erase.marker, "unrelated:key"]);
});

test("a blocked second tab never produces a success acknowledgement", async () => {
  const { env, names } = fixture({ blocked: true });
  await assert.rejects(erase.erase(env, null, 20), /Another CashFlux tab/);
  assert.ok(names.has("cashflux"));
});

test("verification fails closed when the browser cannot enumerate databases", async () => {
  const { env } = fixture();
  delete env.indexedDB.databases;
  await assert.rejects(erase.erase(env), /could not be verified/);
});

test("erase unregisters only this app's service worker", async () => {
  const { env } = fixture();
  let ownRemoved = false;
  let unrelatedRemoved = false;
  env.navigator.serviceWorker.getRegistrations = async () => [
    { active: { scriptURL: "https://app.test/other/sw.js" }, async unregister() { unrelatedRemoved = true; return true; } },
    { active: { scriptURL: "https://app.test/cashflux/sw.js?build=abc" }, async unregister() { ownRemoved = true; return true; } },
  ];
  await erase.erase(env);
  assert.equal(ownRemoved, true);
  assert.equal(unrelatedRemoved, false);
});

test("erase removes new-app localStorage keys and caches without touching other apps on the same origin", async () => {
  const { env, savedCaches, values } = fixture();
  savedCaches.add("cashflux-web-123");
  savedCaches.add("cashflux-web-note");
  values.set("cf.applockTries", "2");
  values.set("cashflux.stamps", '["goal-1"]');
  values.set("cashflux.studio.tiles", "list");
  values.set("cashflux.mode", "dark");
  values.set("gwfw.mode", "light");
  values.set(erase.erasedFlag, "1");

  await erase.erase(env);
  assert.deepEqual(Array.from(savedCaches), ["unrelated-cache"]);
  assert.deepEqual(
    Array.from(values.keys()).sort(),
    [erase.erasedFlag, erase.marker, "gwfw.mode", "unrelated:key"].sort(),
  );
});

test("every sentence of the page has a Spanish one", () => {
  const read = (name) => readFileSync(new URL(`../../web/${name}`, import.meta.url), "utf8");
  const page = read("erase-device.html"), code = read("device-erase.js");
  const sentences = [
    ...page.matchAll(/<(?:title|h1|p|button|a)\b[^>]*>([^<]+)</g), // as the page arrives
    ...page.matchAll(/"([A-Z][^"]* [^"]+)"/g),
    ...code.slice(0, code.indexOf("const spanish = {")).matchAll(/"([A-Z][^"]* [^"]+)"/g),
  ].map((found) => found[1]).filter((text) => !text.startsWith("Deleting ") || text.endsWith("."));
  assert.ok(sentences.length > 25, `only ${sentences.length} sentences were found`);
  const say = erase.speaker("es");
  for (const text of [...sentences, "Deleting cashflux failed: browser error", "Deleting offline cache cashflux-1 failed. Retry erasure."]) {
    assert.notEqual(say(text), text, `"${text}" has no Spanish words`);
  }
  assert.equal(say("Deleting cashflux failed: full"), "No se pudo borrar cashflux: full");
  assert.equal(erase.speaker("en")("Retry erasure"), "Retry erasure");
  assert.doesNotMatch(page, /textContent = "/, "a sentence that is never translated");
});

test("the page speaks the language of the app, and that of the browser once the choice is gone", () => {
  const env = (saved, ...languages) => ({ localStorage: { getItem: (key) => (key === "cashflux.lang" ? saved : null) }, navigator: { languages } });
  assert.equal(erase.language(env("es", "en-US")), "es");
  assert.equal(erase.language(env("en", "es-MX")), "en");
  assert.equal(erase.language(env(null, "fr-FR", "es-MX", "en")), "es");
  assert.equal(erase.language(env(null, "de")), "en");
  assert.equal(erase.language({ localStorage: { getItem() { throw new Error("blocked"); } }, navigator: { language: "es" } }), "es");
});
