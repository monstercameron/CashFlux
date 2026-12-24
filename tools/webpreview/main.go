// SPDX-License-Identifier: MIT

// Command webpreview builds the new interface and serves it on the sample household. Run it from
// the module root:
//
//	go run ./tools/webpreview                          serve on http://localhost:8090
//	go run ./tools/webpreview -shots <dir> /events     take pictures of addresses and stop
//
// Any address starts without the household when it ends in ?start=empty, the way a new person finds
// the app: http://localhost:8090/budgets?start=empty.
//
// Pictures are taken at 360, 768 and 1280 pixels, light and dark. The command fails when a page is
// wider than the screen, breaks an axe accessibility rule or writes an error to the console.
package main

import (
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/monstercameron/CashFlux/internal/airelay"
)

func main() {
	addr := flag.String("addr", "localhost:8090", "address to serve on")
	shots := flag.String("shots", "", "directory to write pictures of the given addresses to")
	flag.Parse()
	if err := run(*addr, *shots, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "webpreview:", err)
		os.Exit(1)
	}
}

func run(addr, shots string, paths []string) error {
	dir, err := os.MkdirTemp("", "cashflux-web")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	wasm := filepath.Join(dir, "app.wasm")
	build := exec.Command("go", "build", "-tags", "preview", "-o", wasm, "./cmd/cashflux-web")
	build.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		return fmt.Errorf("building the interface: %w", err)
	}
	if shots != "" {
		addr = "localhost:0"
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	url := "http://" + listener.Addr().String()
	served := make(chan error, 1)
	go func() { served <- http.Serve(listener, handler(wasm)) }()
	if shots == "" {
		fmt.Println("CashFlux is at", url)
		return <-served
	}
	if len(paths) == 0 {
		return errors.New("name the addresses to take pictures of")
	}
	take := exec.Command("node", append([]string{"tools/webpreview/shots.mjs", url, shots}, paths...)...)
	take.Env = append(os.Environ(), "MSYS_NO_PATHCONV=1")
	take.Stdout, take.Stderr = os.Stdout, os.Stderr
	return take.Run()
}

// handler serves the host page at every address without a file.
func handler(wasm string) http.Handler {
	mux := http.NewServeMux()
	file := func(name string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) { http.ServeFile(w, r, name) }
	}
	mux.Handle("/fonts/", http.FileServer(http.Dir("web")))
	mux.HandleFunc("/app.wasm", file(wasm))
	mux.HandleFunc("/wasm_exec.js", file(filepath.Join(goroot(), "lib", "wasm", "wasm_exec.js")))
	mux.Handle(airelay.Path, airelay.New(nil))
	mux.HandleFunc("/", file(filepath.Join("cmd", "cashflux-web", "index.html")))
	return mux
}

func goroot() string {
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		return runtime.GOROOT()
	}
	return strings.TrimSpace(string(out))
}
