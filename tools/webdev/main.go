// SPDX-License-Identifier: MIT

// Command webdev is the page around the new interface while it is being worked on. "fw dev" builds the
// interface after every change, starts this server, and swaps the new build into the open page without
// losing its place. Run it from the module root, where fw.json says how:
//
//	fw dev
//
// With CASHFLUX_DEV_OPENAI_KEY or CASHFLUX_DEV_JEV_KEY in its environment, the page opens with that AI
// service switched on. The key stays in this server.
package main

import (
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/monstercameron/CashFlux/internal/airelay"
)

// builds is where fw dev puts what it builds.
var builds = filepath.Join(".fw", "dev")

// app is the page of the released app. What it shows while the program starts is shown here, too.
var app = filepath.Join("cmd", "cashflux-web", "index.html")

// shell is that page with the loader of the framework in place of its own.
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
    <meta name="cashflux-dev-ai" content="%s" data-key="%s" />
    <script src="/theme-init.js"></script>
    <script src="/_fw/assets/%s" defer></script>
    <script src="/_fw/assets/%s" defer></script>
    %s
  </head>
  <body>
    <div id="app"></div>
    <div id="modal-root"></div>
    %s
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

// themeInitScript applies the saved light/dark mode before first paint without inline script tags
// so the dev server keeps strict CSP (script-src 'self').
const themeInitScript = `try{var m=localStorage.getItem("cashflux.mode");if(m==="dark"||m==="light")document.documentElement.dataset.theme=m;}catch(e){}`

func main() {
	http.HandleFunc("/theme-init.js", themeInit)
	http.HandleFunc("/", page)
	http.Handle(airelay.Path, withKeys(known(), airelay.New(nil)))
	if err := http.ListenAndServe(os.Getenv("ADDR"), nil); err != nil {
		slog.Error("the development page cannot be served", "err", err)
		os.Exit(1)
	}
}

func themeInit(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", rules)
	_, _ = w.Write([]byte(themeInitScript))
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
	released, err := os.ReadFile(app)
	if err != nil {
		http.Error(w, "the page of the app cannot be read: "+err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	// The rules of the web host. Without them fw dev sets stricter ones, which refuse the styles.
	w.Header().Set("Content-Security-Policy", rules)
	fmt.Fprintf(w, shell, html.EscapeString(m.BuildHash), html.EscapeString(m.Assets.Wasm), connected(known()), standIn, html.EscapeString(m.Assets.WasmExec), html.EscapeString(m.Assets.Loader),
		part(string(released), "opening styles"), part(string(released), "opening picture"))
}

// part is what stands between two comments of the page that name it.
func part(page, name string) string {
	_, rest, _ := strings.Cut(page, "<!-- "+name)
	_, rest, _ = strings.Cut(rest, "-->")
	inside, _, _ := strings.Cut(rest, "<!-- /"+name+" -->")
	return inside
}
