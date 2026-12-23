// CashFlux desktop — Electron main process.
//
// Wraps the existing local-first web/ build as a native desktop app: no separate
// UI codebase, the production WASM bundle is the renderer payload (§5.1). The app
// is fully offline — everything is served from the bundled web/ directory.
//
// web/ is served through a privileged app:// scheme rather than file://. The page
// sets <base href="/">, so over file:// every asset (./wasm_exec.js, ./bin/main.wasm)
// resolved to the root of the disk; file:// also has no fetch() and no streaming
// WebAssembly compile. app://cashflux/ gives the page a real origin and root.
const { app, BrowserWindow, Menu, net, protocol, shell } = require("electron");
const fs = require("fs");
const path = require("path");
const { pathToFileURL } = require("url");
const { hold } = require("./links.js");

const SCHEME = "app";
const HOST = "cashflux";
const APP_URL = `${SCHEME}://${HOST}/`;

protocol.registerSchemesAsPrivileged([
  {
    scheme: SCHEME,
    privileges: { standard: true, secure: true, supportFetchAPI: true, corsEnabled: true, stream: true },
  },
]);

// Content types the renderer needs exactly: instantiateStreaming refuses wasm
// that is not served as application/wasm.
const MIME = {
  ".html": "text/html; charset=utf-8",
  ".js": "text/javascript; charset=utf-8",
  ".mjs": "text/javascript; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".json": "application/json",
  ".webmanifest": "application/manifest+json",
  ".wasm": "application/wasm",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".ico": "image/x-icon",
  ".woff2": "font/woff2",
  ".mp3": "audio/mpeg",
  ".ogg": "audio/ogg",
};

// The renderer payload is the repo's production web/ build. When packaged,
// electron-builder copies ../web into resources/web (see package.json
// extraResources); in dev it's one level up from desktop/.
function webDir() {
  return app.isPackaged
    ? path.join(process.resourcesPath, "web")
    : path.join(__dirname, "..", "web");
}

// Serves web/ for app://cashflux/. A path outside web/ is refused, and a route
// with no file behind it (an SPA deep link such as /p/taxes) gets index.html.
function serveWeb() {
  const root = path.resolve(webDir());
  protocol.handle(SCHEME, async (request) => {
    let url, pathname;
    try {
      url = new URL(request.url);
      pathname = decodeURIComponent(url.pathname);
    } catch {
      return new Response("Bad Request", { status: 400 });
    }
    if (url.host !== HOST) return new Response("Not found", { status: 404 });
    let file = path.resolve(root, "." + pathname);
    if (file !== root && !file.startsWith(root + path.sep)) {
      return new Response("Forbidden", { status: 403 });
    }
    let stat = await fs.promises.stat(file).catch(() => null);
    if (stat && stat.isDirectory()) {
      file = path.join(file, "index.html");
      stat = await fs.promises.stat(file).catch(() => null);
    }
    if (!stat) {
      if (path.extname(url.pathname)) return new Response("Not found", { status: 404 });
      file = path.join(root, "index.html");
    }
    const response = await net.fetch(pathToFileURL(file).toString());
    const type = MIME[path.extname(file).toLowerCase()];
    if (!type) return response;
    return new Response(response.body, {
      status: response.status,
      headers: { "Content-Type": type },
    });
  });
}

function createWindow() {
  const win = new BrowserWindow({
    width: 1280,
    height: 860,
    minWidth: 720,
    minHeight: 560,
    backgroundColor: "#0e0e0f", // matches the app's dark base so there's no white flash
    title: "CashFlux",
    icon: path.join(__dirname, "icon.png"),
    webPreferences: {
      preload: path.join(__dirname, "preload.js"),
      contextIsolation: true,
      nodeIntegration: false,
      // The WASM app needs no Node access; keep the renderer sandboxed.
      sandbox: true,
    },
  });

  // Before anything is loaded: the window stays at the bundled app origin, and web links go to the user's browser.
  hold(win.webContents, APP_URL, (url) => {
    shell.openExternal(url).catch((err) => console.error("could not open a link", err));
  });
  win.loadURL(APP_URL);

  return win;
}

// Minimal native menu: app/edit/view/window, plus a link to the changelog. Keeps
// platform-standard shortcuts (copy/paste/zoom/devtools) without bespoke chrome.
function buildMenu() {
  const isMac = process.platform === "darwin";
  const template = [
    ...(isMac ? [{ role: "appMenu" }] : []),
    { role: "fileMenu" },
    { role: "editMenu" },
    { role: "viewMenu" },
    { role: "windowMenu" },
    {
      role: "help",
      submenu: [
        {
          label: "CashFlux Changelog",
          click: () =>
            shell
              .openExternal(
                "https://github.com/monstercameron/CashFlux/blob/main/CHANGELOG.md"
              )
              .catch((err) => console.error("could not open a link", err)),
        },
      ],
    },
  ];
  Menu.setApplicationMenu(Menu.buildFromTemplate(template));
}

app.whenReady().then(() => {
  serveWeb();
  buildMenu();
  createWindow();

  app.on("activate", () => {
    if (BrowserWindow.getAllWindows().length === 0) createWindow();
  });
});

app.on("window-all-closed", () => {
  if (process.platform !== "darwin") app.quit();
});
