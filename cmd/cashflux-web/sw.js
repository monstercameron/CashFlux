// SPDX-License-Identifier: MIT
//
// Lets the new app start without a network (#755). It is our own only until GoWebFrameWerks can do it,
// monstercameron/GoWebFrameWerks#249, and does nothing else. formal/offline is its model.
//
// Each version has a store of its own, which is complete or not used at all. A note says which version
// windows get. It changes when a person agrees to a new version, in one step, so whichever worker hands
// out the files, a window gets those of one version. Nothing is stored after the installation, and
// what is in no store is left to the network.
//
// The worker of a new version then stays in the background until all windows are closed. Chromium lost
// about one page in twenty that was loaded while one worker took the place of another: it stayed empty.
//
// The version before stays until the new one has shown itself. index.html goes back to it otherwise.

// tools/webrelease writes this line. "files" are {path, pieces}, with the hash of each piece of a file.
// "whenClosed" lets a new version take over without a question when no window is open.
const RELEASE = { build: "", whenClosed: false, files: [] };
const PIECE = 8 << 20; // bytes

const OURS = "cashflux-"; // the stores of the app before this one begin with it as well
const MINE = `${OURS}web-${RELEASE.build}`;
// The note holds /chosen, the store that windows get, /before, the one that they got before it while the
// new one has not started yet, /bad, one that could not start, /asked, one that found the household damaged
// and lets the one before look, and /failed, why this one is missing.
const NOTE = `${OURS}web-note`;
const SHARE = `${OURS}web-share`; // holds files shared to Documents until opened and unlocked
const SHARE_PENDING = "/pending.json";
const SHARE_MAX_BYTES = 10_000_000;
const SHARE_MAX_FILES = 10;
const SHARE_MAX_REFUSED = 20;
const SHARE_MAX_AGE_MS = 7 * 24 * 60 * 60 * 1000;
const SHARE_LOCK = "cashflux:share";
const SHARE_EXTS = new Set([".csv", ".tsv", ".txt", ".ofx", ".qfx", ".qbo", ".qif", ".xlsx", ".pdf"]);
const SHARE_REFUSED_EXTS = new Set([".svg", ".svgz", ".html", ".htm", ".xhtml", ".xhtm", ".xht", ".shtml", ".shtm", ".mht", ".mhtml", ".xml", ".xsl", ".xslt", ".js", ".mjs", ".hta"]);
const SHARE_TYPES = new Set([
  "application/pdf", "text/csv", "text/plain", "text/tab-separated-values",
  "application/x-ofx", "application/vnd.intu.qfx", "application/vnd.intu.qbo",
  "application/x-qif", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
]);
const SHARE_IMAGES = new Set(["png", "jpeg", "jpg", "webp", "gif", "bmp", "avif", "heic", "heif", "tiff"]);
const WHOLE = "/whole"; // is written last into a store

// The server answers these itself. internal/server/app.go has the same list.
const BASE = new URL(".", self.location.href).pathname.replace(/\/$/, "");
const SERVER = ["/v1", "/grpc", "/_fw", "/console", "/portal", "/legal", "/livez", "/healthz", "/readyz", "/status", "/metrics"];
const PLAIN = new Set([`${BASE}/build.json`, `${BASE}/sw.js`]);

const read = async (store, path) => (await caches.has(store)) ? (await caches.open(store)).match(path) : undefined;
const isWhole = async (store) => !!(await read(store, WHOLE));

// chosen is the store that windows get, or "" when nothing is chosen or the browser threw it away.
async function chosen() {
  const name = await noted("/chosen");
  return name && await isWhole(name) ? name : "";
}
const noted = async (path) => (await read(NOTE, path))?.text();

// choose gives windows this version. When the one so far never started either, the one before it stays.
// The pages change the note under the same lock.
const choose = () => navigator.locks.request("cashflux:version", async () => {
  const now = await chosen(), before = await noted("/before"), note = await caches.open(NOTE);
  if (before === MINE) await note.delete("/before");
  else if (now && now !== MINE && !(before && await isWhole(before))) await note.put("/before", new Response(now));
  await note.delete("/asked"); // that one is over
  await note.put("/chosen", new Response(MINE));
});

async function hash(bytes) {
  return Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256", bytes)), (b) => b.toString(16).padStart(2, "0")).join("");
}

// isRight compares a stored file with the list, one piece at a time: the program is larger than what a
// phone lets a page have in memory twice.
async function isRight(store, { path, pieces }) {
  const reader = (await store.match(path)).body.getReader(), piece = new Uint8Array(PIECE);
  let filled = 0, n = 0;
  for (;;) {
    let { done, value = new Uint8Array() } = await reader.read();
    while (value.length) {
      const part = value.subarray(0, PIECE - filled);
      piece.set(part, filled);
      filled += part.length;
      value = value.subarray(part.length);
      if (filled === PIECE) { if (await hash(piece) !== pieces[n++]) return false; filled = 0; }
    }
    if (done) break;
  }
  if (filled && await hash(piece.subarray(0, filled)) !== pieces[n++]) return false;
  return n === pieces.length;
}

// clear deletes the stores of versions that no window gets any more.
async function clear(prefix, waiting) {
  const keep = [await chosen(), await noted("/before"), await noted("/asked"), waiting, MINE, NOTE, SHARE];
  for (const name of await caches.keys()) {
    if (name.startsWith(prefix) && !keep.includes(name)) await caches.delete(name);
  }
}

async function download() {
  if (await isWhole(MINE)) return;
  await caches.delete(MINE);
  // An app that is never closed gets one version after another, and each is large.
  const { waiting } = self.registration;
  await clear(`${OURS}web-`, waiting && `${OURS}web-${new URL(waiting.scriptURL).searchParams.get("build")}`);
  if (!RELEASE.files.length) throw new Error("this worker belongs to no release");
  const store = await caches.open(MINE);
  for (const file of RELEASE.files) {
    // The answer is stored as it came. A browser keeps the compiled program only with such an answer: with
    // one that a worker made, every start compiled all of it again (tools/webpreview/pages/secondstart.mjs).
    const answer = await fetch(file.path, { cache: "no-cache", credentials: "same-origin" });
    if (!answer.ok) throw new Error(`${file.path}: ${answer.status}`);
    await store.put(file.path, answer);
    if (!await isRight(store, file)) throw new Error(`${file.path} is not the file of this version`);
  }
  await store.put(WHOLE, new Response(RELEASE.build));
  // What is written into a store that was deleted meanwhile is gone without an error.
  if (!await isWhole(MINE)) throw new Error("the store was deleted while it was filled");
}

self.addEventListener("install", (event) => event.waitUntil((async () => {
  try {
    await download();
    if (await caches.has(NOTE)) await (await caches.open(NOTE)).delete("/failed");
  } catch (e) {
    // The version before goes on. The page reads the reason and says it in Settings.
    await caches.delete(MINE);
    await caches.open(NOTE).then((note) => note.put("/failed", new Response(e.name === "QuotaExceededError" ? "room" : "other"))).catch(() => {});
    throw e;
  }
})()));

self.addEventListener("activate", (event) => event.waitUntil((async () => {
  if (!await chosen() || (RELEASE.whenClosed && ![await noted("/bad"), await noted("/asked")].includes(MINE))) await choose();
  // A still newer version may be filling its store. The next one that takes over clears up then.
  if (self.registration.installing || self.registration.waiting) return;
  await clear(OURS);
})()));

// The app before this one says it with this message when the person agrees, and loads its page again once
// this worker is there. A page of the new app only writes the note (internal/webui/update).
self.addEventListener("message", (event) => {
  if (event.data === "SKIP_WAITING" || event.data?.type === "SKIP_WAITING") event.waitUntil(isWhole(MINE).then((whole) => whole && choose()).then(() => self.skipWaiting()));
});

// A window can get a version that has other files than this one. Programs carry a hash in their names.
const listed = new Set(RELEASE.files.map((f) => f.path));
const isFile = (path) => listed.has(path) || /\.[0-9a-f]{16}\.(wasm|js)$/.test(path);

async function stored(path) {
  const name = await chosen();
  return name ? read(name, path) : undefined;
}

function shareExtension(name) {
  const clean = (name || "").trim().replace(/[. ]+$/, "").toLowerCase();
  const dot = clean.lastIndexOf(".");
  return dot >= 0 ? clean.slice(dot) : "";
}

function shareAllowed(file) {
  const ext = shareExtension(file.name);
  if (SHARE_REFUSED_EXTS.has(ext)) return false;
  const type = (file.type || "").split(";", 1)[0].trim().toLowerCase();
  if (type) {
    const [top, sub = ""] = type.split("/", 2);
    if (sub === "html" || sub === "xml" || sub === "xsl" || sub === "xslt" || sub === "svg"
      || sub.endsWith("+xml") || sub.endsWith("+html") || sub.includes("javascript") || sub.includes("ecmascript")) {
      return false;
    }
    if (SHARE_TYPES.has(type)) return true;
    if (top === "image" && SHARE_IMAGES.has(sub.replace(/^x-/, ""))) return true;
  }
  return SHARE_EXTS.has(ext);
}

function makeShareID() {
  return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
}

function withShareLock(run) {
  const locks = self.navigator?.locks;
  return locks && typeof locks.request === "function" ? locks.request(SHARE_LOCK, run) : run();
}

async function clearShareStore(store) {
  for (const req of await store.keys()) await store.delete(req);
}

// receiveShare keeps files shared to CashFlux on this device until Documents opens them (after App Lock).
async function receiveShare(request) {
  let incoming = [];
  let badForm = false;
  try {
    incoming = (await request.formData()).getAll("file").filter((item) => item && typeof item.arrayBuffer === "function");
  } catch {
    badForm = true;
  }
  await withShareLock(async () => {
    const now = Date.now();
    const store = await caches.open(SHARE);
    let state = { files: [], refused: [] };
    const prev = await store.match(SHARE_PENDING);
    if (prev) {
      try {
        const parsed = await prev.json();
        if (!parsed || typeof parsed !== "object" || !Array.isArray(parsed.files) || !Array.isArray(parsed.refused)) {
          throw new Error("bad pending share");
        }
        for (const f of parsed.files) {
          if (!f || typeof f.id !== "string" || typeof f.addedAt !== "number" || now - f.addedAt > SHARE_MAX_AGE_MS) {
            if (f?.id) await store.delete(`/file-${f.id}`).catch(() => {});
            state.refused.push({ id: makeShareID(), code: "expired", name: typeof f?.name === "string" ? f.name : "", addedAt: now });
            continue;
          }
          state.files.push(f);
        }
        for (const r of parsed.refused) {
          if (r && typeof r.id === "string" && typeof r.code === "string" && typeof r.addedAt === "number" && now - r.addedAt <= SHARE_MAX_AGE_MS) {
            state.refused.push(r);
          }
        }
      } catch {
        await clearShareStore(store);
        state = { files: [], refused: [{ id: makeShareID(), code: "corrupt", name: "", addedAt: now }] };
      }
    }
    if (badForm) {
      state.refused.push({ id: makeShareID(), code: "empty", name: "", addedAt: now });
    }
    let sawMany = false;
    for (const file of incoming) {
      const name = (file.name || "").trim();
      if (!file.size) {
        state.refused.push({ id: makeShareID(), code: "empty", name, addedAt: now });
        continue;
      }
      if (state.files.length >= SHARE_MAX_FILES) {
        if (!sawMany) {
          state.refused.push({ id: makeShareID(), code: "many", name, addedAt: now });
          sawMany = true;
        }
        continue;
      }
      if (file.size > SHARE_MAX_BYTES) {
        state.refused.push({ id: makeShareID(), code: "size", name, addedAt: now });
        continue;
      }
      if (!shareAllowed(file)) {
        state.refused.push({ id: makeShareID(), code: "kind", name, addedAt: now });
        continue;
      }
      const id = makeShareID();
      const path = `/file-${id}`;
      const mime = (file.type || "").split(";", 1)[0].trim().toLowerCase() || "application/octet-stream";
      try {
        await store.put(path, new Response(await file.arrayBuffer(), { headers: { "Content-Type": mime } }));
        state.files.push({ id, name, mime, size: file.size, addedAt: now });
      } catch (e) {
        await store.delete(path).catch(() => {});
        state.refused.push({ id: makeShareID(), code: e?.name === "QuotaExceededError" ? "room" : "damaged", name, addedAt: now });
      }
    }
    if (state.refused.length > SHARE_MAX_REFUSED) {
      state.refused = state.refused.slice(-SHARE_MAX_REFUSED);
    }
    await store.put(SHARE_PENDING, new Response(JSON.stringify(state), { headers: { "Content-Type": "application/json" } }));
  });
  return Response.redirect(`${BASE}/documents?shared=1`, 303);
}

self.addEventListener("fetch", (event) => {
  const { request } = event, url = new URL(request.url), { origin, pathname } = url;
  if (request.method === "POST" && origin === self.location.origin && pathname === `${BASE}/documents` && url.searchParams.get("share") === "1") {
    event.respondWith(receiveShare(request));
    return;
  }
  if (request.method !== "GET" || origin !== self.location.origin || PLAIN.has(pathname)) return;
  const relPath = BASE && pathname.startsWith(`${BASE}/`) ? pathname.slice(BASE.length) : pathname;
  if (SERVER.some((path) => relPath === path || relPath.startsWith(`${path}/`))) return;
  const page = request.mode === "navigate" && !isFile(pathname);
  event.respondWith(stored(page ? `${BASE}/index.html` : pathname).catch(() => undefined).then((found) => found || fetch(request)));
});

// Clicking a phone or desktop notification opens the alert (or /notifications when neutral or missing).
self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  const target = new URL(event.notification.data?.url || `${BASE}/notifications`, self.location.origin);
  if (target.origin !== self.location.origin) return;
  event.waitUntil((async () => {
    const windows = await self.clients.matchAll({ type: "window", includeUncontrolled: true });
    for (const win of windows) {
      if (new URL(win.url).origin === self.location.origin) {
        await win.focus();
        if ("navigate" in win) await win.navigate(target.href).catch(() => {});
        return;
      }
    }
    await self.clients.openWindow(target.href);
  })());
});
