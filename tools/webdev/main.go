// SPDX-License-Identifier: MIT

// Command webdev is the page around the new interface while it is being worked on. "fw dev" builds the
// interface after every change, starts this server, and swaps the new build into the open page without
// losing its place. Run it from the module root, where fw.json says how:
//
//	fw dev
package main

import (
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
)

// builds is where fw dev puts what it builds.
var builds = filepath.Join(".fw", "dev")

// shell is the page of cmd/cashflux-web/index.html with the loader of the framework in place of its own.
// Drawers, dialogs and messages are drawn in modal-root, which has to be there before the app starts.
const shell = `<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1, viewport-fit=cover" />
    <title>CashFlux</title>
    <base href="/" />
    <meta name="fw-build" content="%s" />
    <meta name="fw-wasm" content="/_fw/assets/%s" />
    <script src="/_fw/assets/%s" defer></script>
    <script src="/_fw/assets/%s" defer></script>
  </head>
  <body>
    <div id="app"></div>
    <div id="modal-root"></div>
  </body>
</html>
`

// rules lets the interface add its styles while it runs, as the host of the app does.
const rules = "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src *; object-src 'none'; base-uri 'self'"

// manifest names the files of the newest build.
type manifest struct {
	BuildHash string `json:"buildHash"`
	Assets    struct {
		Wasm     string `json:"wasm"`
		WasmExec string `json:"wasmExec"`
		Loader   string `json:"loader"`
	} `json:"assets"`
}

func main() {
	http.HandleFunc("/", page)
	if err := http.ListenAndServe(os.Getenv("ADDR"), nil); err != nil {
		slog.Error("the development page cannot be served", "err", err)
		os.Exit(1)
	}
}

func page(w http.ResponseWriter, r *http.Request) {
	var m manifest
	data, err := os.ReadFile(filepath.Join(builds, "fw-manifest.json"))
	if err == nil {
		err = json.Unmarshal(data, &m)
	}
	if err != nil {
		http.Error(w, "the interface is not built yet: "+err.Error(), http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// The rules of the web host. Without them fw dev sets stricter ones, which refuse the styles.
	w.Header().Set("Content-Security-Policy", rules)
	fmt.Fprintf(w, shell, html.EscapeString(m.BuildHash), html.EscapeString(m.Assets.Wasm), html.EscapeString(m.Assets.WasmExec), html.EscapeString(m.Assets.Loader))
}
