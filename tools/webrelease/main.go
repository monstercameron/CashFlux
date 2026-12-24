// SPDX-License-Identifier: MIT

// Command webrelease puts a release of the new interface into a folder that a server can hand out as
// it is. The program and its loader get a hash in their names, the worker gets the list of all files
// that make up this version, and build.json says which version is served. The worker stores exactly
// these files, so that the app starts without a network (#755).
//
//	go run ./tools/webrelease -wasm app.wasm -loader wasm_exec.js -id <build id> -out <new folder>
//
// The program has to be built with the same id, see buildinfo.LDFlags. Without this command the app
// has no build.json, and then it never asks for a worker.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/buildinfo"
	"github.com/monstercameron/CashFlux/internal/store"
)

func main() {
	var r release
	flag.StringVar(&r.wasm, "wasm", "", "the built program")
	flag.StringVar(&r.loader, "loader", "", "wasm_exec.js of the Go version that built it")
	flag.StringVar(&r.id, "id", "", "the build id that the program was built with")
	flag.StringVar(&r.out, "out", "", "the folder to write; it must not exist or be empty")
	flag.StringVar(&r.app, "app", "cmd/cashflux-web", "the folder of index.html, sw.js and the manifest")
	flag.StringVar(&r.web, "web", "web", "the folder of the fonts and icons")
	flag.IntVar(&r.schema, "schema", store.SchemaVersion, "the version of the format that this build saves")
	flag.BoolVar(&r.whenClosed, "when-closed", false, "let this version take over without a question when no window is open")
	flag.Parse()
	if err := r.write(); err != nil {
		slog.Error("webrelease failed", "error", err)
		os.Exit(1)
	}
}

type release struct {
	wasm, loader, id, out, app, web string
	schema                          int
	whenClosed                      bool
}

// file is one line of the worker's list.
type file struct {
	Path   string   `json:"path"`
	Pieces []string `json:"pieces"` // the SHA-256 of each piece
}

// piece is how many bytes the worker checks at a time. sw.js has the same number.
const piece = 8 << 20

// shared are the files that keep their names in every version.
var shared = []string{
	"/fonts/ledger/besley-latin.woff2",
	"/fonts/ledger/besley-latin-ext.woff2",
	"/fonts/ledger/libre-franklin-latin.woff2",
	"/fonts/ledger/libre-franklin-latin-ext.woff2",
	"/favicon.svg",
	"/apple-touch-icon.png",
	"/icon-192.png",
	"/icon-512.png",
	"/icon-maskable-192.png",
	"/icon-maskable-512.png",
	"/signed-in.html",    // where the window of Google or GitHub ends, internal/serverlink/window_js.go
	"/erase-device.html", // deletes origin-wide storage after the Wasm page leaves, internal/keep/browserdisk/leave.go
	"/device-erase.js",
}

// links are the lines that only a release has: a preview has none of these files.
const links = `<link rel="manifest" href="/manifest.webmanifest" />
    <link rel="icon" href="/favicon.svg" type="image/svg+xml" />
    <link rel="apple-touch-icon" href="/apple-touch-icon.png" />
    `

const emptyRelease = `const RELEASE = { build: "", whenClosed: false, files: [] };`

func (r release) write() error {
	if r.id == "" || r.id != buildinfo.Sanitize(r.id) || r.id == buildinfo.DevBuild {
		return fmt.Errorf("%q is not the id of a release", r.id)
	}
	if entries, err := os.ReadDir(r.out); err == nil && len(entries) > 0 {
		return fmt.Errorf("%s is not empty", r.out)
	}
	program, err := os.ReadFile(r.wasm)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(program, []byte("\x00asm")) {
		return fmt.Errorf("%s is not a WebAssembly program", r.wasm)
	}
	loader, err := os.ReadFile(r.loader)
	if err != nil {
		return err
	}
	programPath, loaderPath := "/app."+hash(program)[:16]+".wasm", "/wasm_exec."+hash(loader)[:16]+".js"

	page, err := r.page(programPath, loaderPath)
	if err != nil {
		return err
	}
	manifest, err := os.ReadFile(filepath.Join(r.app, "manifest.webmanifest"))
	if err != nil {
		return err
	}
	files := []file{listed("/index.html", page), listed(loaderPath, loader), listed(programPath, program), listed("/manifest.webmanifest", manifest)}
	content := map[string][]byte{"/index.html": page, loaderPath: loader, programPath: program, "/manifest.webmanifest": manifest}
	for _, name := range shared {
		raw, err := os.ReadFile(filepath.Join(r.web, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		content[name] = raw
		files = append(files, listed(name, raw))
	}
	if content["/sw.js"], err = r.worker(files); err != nil {
		return err
	}
	if content["/build.json"], err = buildinfo.MarshalBuildJSON(buildinfo.Info{BuildID: r.id, Schema: r.schema}); err != nil {
		return err
	}
	for name, raw := range content {
		if err := put(path.Join(filepath.ToSlash(r.out), name), raw); err != nil {
			return err
		}
	}
	return nil
}

// page is index.html with the names of this version.
func (r release) page(program, loader string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(r.app, "index.html"))
	if err != nil {
		return nil, err
	}
	text := string(raw)
	for _, change := range [][2]string{
		{`const BUILD = "";`, `const BUILD = "` + r.id + `";`},
		{`"/app.wasm"`, `"` + program + `"`},
		{`"/wasm_exec.js"`, `"` + loader + `"`},
		{`<link rel="preload"`, links + `<link rel="preload"`},
	} {
		if !strings.Contains(text, change[0]) {
			return nil, fmt.Errorf("index.html has no %s", change[0])
		}
		text = strings.Replace(text, change[0], change[1], 1)
	}
	return []byte(text), nil
}

// worker is sw.js with the list of this version.
func (r release) worker(files []file) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(r.app, "sw.js"))
	if err != nil {
		return nil, err
	}
	if strings.Count(string(raw), emptyRelease) != 1 {
		return nil, errors.New("sw.js has no empty release to fill in")
	}
	list, err := json.Marshal(struct {
		Build      string `json:"build"`
		WhenClosed bool   `json:"whenClosed"`
		Files      []file `json:"files"`
	}{r.id, r.whenClosed, files})
	if err != nil {
		return nil, err
	}
	return []byte(strings.Replace(string(raw), emptyRelease, "const RELEASE = "+string(list)+";", 1)), nil
}

func hash(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func listed(name string, raw []byte) file {
	f := file{Path: name}
	for part := range slices.Chunk(raw, piece) {
		f.Pieces = append(f.Pieces, hash(part))
	}
	return f
}

func put(name string, raw []byte) error {
	if err := os.MkdirAll(filepath.Dir(filepath.FromSlash(name)), 0o755); err != nil {
		return err
	}
	return os.WriteFile(filepath.FromSlash(name), raw, 0o644)
}
