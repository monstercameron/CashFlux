// CashFlux device erasure runs on a separate page so the Wasm app has released
// its IndexedDB connections and cannot save or sync while deletion is in flight.
(function (root, factory) {
  const api = factory();
  if (typeof module === "object" && module.exports) module.exports = api;
  else root.CashFluxDeviceErase = api;
})(typeof window === "object" ? window : globalThis, function () {
  "use strict";

  const marker = "cashflux:erase-in-progress";
  const erasedFlag = "cf-device-erased-v1"; // Nonpersonal; prevents demo data on the next boot.

  function cashFluxDatabase(name) {
    return name === "cashflux" || name === "cashflux-kv" || name === "cashflux-sign-in" ||
      name.startsWith("cashflux-kv-v2:") ||
      name.startsWith("cashflux-atrest-keys-v1:") ||
      name.startsWith("cashflux-refresh-v1:") || name.startsWith("cfv2:");
  }

  function cashFluxCache(name) {
    return name.startsWith("cashflux-");
  }

  function cashFluxLocalKey(name) {
    return (name.startsWith("cashflux:") && name !== marker) ||
      name.startsWith("cashflux.") ||
      name === "cf.artifactSalt" ||
      name === "cf.applockTries";
  }

  function localKeys(storage) {
    const keys = [];
    for (let i = 0; i < storage.length; i++) keys.push(storage.key(i));
    return keys.filter(cashFluxLocalKey);
  }

  async function inventory(env) {
    if (!env.indexedDB || typeof env.indexedDB.databases !== "function") {
      throw new Error("This browser cannot list saved databases. Erasure could not be verified.");
    }
    if (!env.caches || typeof env.caches.keys !== "function") {
      throw new Error("This browser cannot check saved caches. Erasure could not be verified.");
    }
    const databases = await env.indexedDB.databases();
    const cacheNames = await env.caches.keys();
    return {
      databases: databases.map((entry) => entry.name).filter((name) => name && cashFluxDatabase(name)),
      caches: cacheNames.filter(cashFluxCache),
      localKeys: localKeys(env.localStorage),
    };
  }

  function deleteDatabase(factory, name, timeoutMs) {
    return new Promise((resolve, reject) => {
      let request;
      try { request = factory.deleteDatabase(name); }
      catch (error) { reject(error); return; }
      let settled = false;
      let blocked = false;
      const finish = (error) => {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        if (error) reject(error);
        else resolve();
      };
      const timer = setTimeout(() => finish(new Error(blocked
        ? "Another CashFlux tab still has saved data open. Close it and retry."
        : "Deleting saved data took too long. Retry erasure.")), timeoutMs);
      request.onsuccess = () => finish();
      request.onerror = () => finish(new Error("Deleting " + name + " failed: " + (request.error?.message || "browser error")));
      request.onblocked = () => { blocked = true; };
    });
  }

  async function unregisterWorkers(env) {
    if (!env.navigator?.serviceWorker) return;
    const registrations = await env.navigator.serviceWorker.getRegistrations();
    const ownScript = new URL("./sw.js", env.document.baseURI);
    for (const registration of registrations) {
      const script = registration.active?.scriptURL || registration.waiting?.scriptURL || registration.installing?.scriptURL;
      if (!script) continue;
      const registeredScript = new URL(script);
      if (registeredScript.origin !== ownScript.origin || registeredScript.pathname !== ownScript.pathname) continue;
      if (!(await registration.unregister())) throw new Error("CashFlux's offline worker could not be removed. Retry erasure.");
    }
  }

  async function erase(env, progress, timeoutMs = 10000) {
    const before = await inventory(env);
    progress?.("Stopping offline storage");
    await unregisterWorkers(env);
    progress?.("Removing saved databases");
    for (const name of before.databases) await deleteDatabase(env.indexedDB, name, timeoutMs);
    progress?.("Removing offline caches");
    for (const name of before.caches) {
      if (!(await env.caches.delete(name))) throw new Error("Deleting offline cache " + name + " failed. Retry erasure.");
    }
    progress?.("Removing legacy browser records");
    for (const name of before.localKeys) env.localStorage.removeItem(name);
    const after = await inventory(env);
    if (after.databases.length || after.caches.length || after.localKeys.length) {
      throw new Error("Some saved records remain. Close other CashFlux tabs and retry erasure.");
    }
    return { before, after };
  }

  // The page outlives the app and its translations, so it brings its own. The English words are the key.
  const spanish = {
    "Erase this device — CashFlux": "Borrar este dispositivo — CashFlux",
    "Erasing CashFlux from this device": "Borrando CashFlux de este dispositivo",
    "Checking saved data…": "Revisando los datos guardados…",
    "Your copy on the server is separate and will remain available.": "Tu copia en el servidor es independiente y seguirá disponible.",
    "Retry erasure": "Reintentar el borrado",
    "Open CashFlux": "Abrir CashFlux",
    "Erasure is in progress in another tab": "El borrado está en marcha en otra pestaña",
    "Keep this tab here while CashFlux closes its saved data.": "Deja esta pestaña abierta mientras CashFlux cierra sus datos guardados.",
    "If erasure stops, return to the erasing tab or retry here.": "Si el borrado se detiene, vuelve a la otra pestaña o reinténtalo aquí.",
    "This device has been erased": "Este dispositivo se ha borrado",
    "CashFlux's saved data and files have been removed from this browser.": "Los datos y archivos que CashFlux guardaba en este navegador se han eliminado.",
    "Your server copy remains separate. Opening CashFlux again may reconnect to it after you sign in.": "Tu copia en el servidor sigue aparte. Si vuelves a abrir CashFlux e inicias sesión, puede conectarse de nuevo a ella.",
    "Erasure is unfinished": "El borrado no ha terminado",
    "The browser could not finish erasing saved data.": "El navegador no pudo terminar de borrar los datos guardados.",
    "Close other CashFlux tabs, then retry. The server copy has not been deleted.": "Cierra las demás pestañas de CashFlux y reinténtalo. La copia del servidor no se ha borrado.",
    "The other tab completed erasure.": "La otra pestaña terminó el borrado.",
    "Your server copy remains separate.": "Tu copia en el servidor sigue aparte.",
    "Erasure could not be verified.": "No se pudo comprobar el borrado.",
    "Saved CashFlux records remain. Retry erasure.": "Quedan datos guardados de CashFlux. Reintenta el borrado.",
    "Retry to finish removing CashFlux from this browser.": "Reinténtalo para terminar de quitar CashFlux de este navegador.",
    "No erasure is running": "No hay ningún borrado en marcha",
    "Open CashFlux to start a new device erase.": "Abre CashFlux para empezar un nuevo borrado del dispositivo.",
    "The browser could not access local storage. Enable it and retry.": "El navegador no pudo acceder al almacenamiento local. Actívalo y reinténtalo.",
    "This browser cannot list saved databases. Erasure could not be verified.": "Este navegador no puede mostrar las bases de datos guardadas. No se pudo comprobar el borrado.",
    "This browser cannot check saved caches. Erasure could not be verified.": "Este navegador no puede revisar las copias guardadas. No se pudo comprobar el borrado.",
    "Another CashFlux tab still has saved data open. Close it and retry.": "Otra pestaña de CashFlux aún tiene abiertos los datos guardados. Ciérrala y reinténtalo.",
    "Deleting saved data took too long. Retry erasure.": "Borrar los datos guardados tardó demasiado. Reintenta el borrado.",
    "CashFlux's offline worker could not be removed. Retry erasure.": "No se pudo quitar la parte de CashFlux que funciona sin conexión. Reintenta el borrado.",
    "Some saved records remain. Close other CashFlux tabs and retry erasure.": "Quedan algunos datos guardados. Cierra las demás pestañas de CashFlux y reintenta el borrado.",
    "Stopping offline storage": "Deteniendo el almacenamiento sin conexión",
    "Removing saved databases": "Eliminando las bases de datos guardadas",
    "Removing offline caches": "Eliminando las copias para usar sin conexión",
    "Removing legacy browser records": "Eliminando los datos antiguos del navegador",
  };
  const spanishWithName = [
    [/^Deleting offline cache (.+) failed\. Retry erasure\.$/, "No se pudo borrar la copia sin conexión $1. Reintenta el borrado."],
    [/^Deleting (.+) failed: (.+)$/, "No se pudo borrar $1: $2"],
  ];

  // language is that of the app, or of the browser once the app's choice is erased too.
  function language(env) {
    let saved = "";
    try { saved = (env.localStorage.getItem("cashflux.lang") || "").trim().toLowerCase(); } catch {}
    const wanted = saved ? [saved] : env.navigator?.languages?.length ? env.navigator.languages : [env.navigator?.language || ""];
    for (const tag of wanted) {
      const found = /^(es|en)\b/i.exec(String(tag).trim());
      if (found) return found[1].toLowerCase();
    }
    return "en";
  }

  // speaker returns what says a sentence in this language. One without a translation stays as it is.
  function speaker(lang) {
    if (lang !== "es") return (text) => text;
    return (text) => {
      if (Object.hasOwn(spanish, text)) return spanish[text];
      for (const [pattern, words] of spanishWithName) if (pattern.test(text)) return text.replace(pattern, words);
      return text;
    };
  }

  return { marker, erasedFlag, cashFluxDatabase, cashFluxCache, cashFluxLocalKey, inventory, erase, language, speaker };
});
