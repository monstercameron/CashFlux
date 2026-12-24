// SPDX-License-Identifier: MIT
//
// Where the window of the desktop app may go. It shows the bundled files and nothing else, it opens no
// second window, and a web address goes to the browser of the system.
const path = require("node:path");
const { fileURLToPath } = require("node:url");

// external returns a web address as the system may open it, or "" for anything else: another scheme, no
// address at all, or one with a name and password in it.
function external(address) {
  let url;
  try {
    url = new URL(address);
  } catch {
    return "";
  }
  const web = url.protocol === "https:" || url.protocol === "http:";
  return web && url.hostname && !url.username && !url.password ? url.href : "";
}

// inside reports whether an address stays inside the app: either on the bundled app:// origin
// (when root is an app:// URL) or a file in the folder root.
function inside(address, root) {
  if (typeof root === "string" && root.startsWith("app://")) {
    let url, base;
    try {
      url = new URL(address);
      base = new URL(root);
      decodeURIComponent(url.pathname);
    } catch {
      return false;
    }
    return url.protocol === base.protocol && url.host === base.host && !url.username && !url.password;
  }
  let file;
  try {
    file = fileURLToPath(address);
  } catch {
    return false;
  }
  const way = path.relative(root, file);
  return way !== "" && way !== ".." && !way.startsWith(".." + path.sep) && !path.isAbsolute(way);
}

// hold keeps a window at the files in root. openExternal gets the web addresses that it is asked for.
function hold(contents, root, openExternal) {
  const elsewhere = (address) => {
    const web = external(address);
    if (web) openExternal(web);
  };
  contents.setWindowOpenHandler(({ url }) => {
    elsewhere(url);
    return { action: "deny" };
  });
  contents.on("will-navigate", (event) => {
    if (inside(event.url, root)) return;
    event.preventDefault();
    elsewhere(event.url);
  });
  // The bundled files redirect nowhere.
  contents.on("will-redirect", (event) => {
    if (!inside(event.url, root)) event.preventDefault();
  });
}

module.exports = { external, inside, hold };
