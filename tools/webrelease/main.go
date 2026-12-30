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
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/buildinfo"
	"github.com/monstercameron/CashFlux/internal/store"
)

func main() {
	var r release
	var doBuild, doCheck bool
	var b buildOpts
	flag.BoolVar(&doBuild, "build", false, "build the new web app with -tags production and verify no dev checks remain")
	flag.BoolVar(&doCheck, "check", false, "verify an existing WebAssembly program contains no dev-only checks")
	flag.BoolVar(&b.preview, "preview", false, "include the preview build tag alongside production (with -build)")
	flag.BoolVar(&b.speed, "speed", false, "build ./tools/webpreview/speed keeping symbol names (with -build)")
	flag.BoolVar(&b.dev, "dev", false, "build without -tags production so dev checks run (with -build; refused by release publishing)")
	flag.IntVar(&b.jobs, "p", 0, "parallel build jobs passed to go build -p (with -build)")
	flag.StringVar(&r.wasm, "wasm", "", "the built program (or output path with -build)")
	flag.StringVar(&r.loader, "loader", "", "wasm_exec.js of the Go version that built it")
	flag.StringVar(&r.id, "id", "", "the build id that the program was built with")
	flag.StringVar(&r.out, "out", "", "the folder to write; it must not exist or be empty")
	flag.StringVar(&r.app, "app", "cmd/cashflux-web", "the folder of index.html, sw.js and the manifest")
	flag.StringVar(&r.web, "web", "web", "the folder of the fonts and icons")
	flag.StringVar(&r.texts, "texts", "internal/webui/language/texts", "the folder of non-English language JSON files copied to /texts/")
	flag.StringVar(&r.base, "base", "/", "URL base path where the release is hosted (e.g. / or /CashFlux/)")
	flag.IntVar(&r.schema, "schema", store.SchemaVersion, "the version of the format that this build saves")
	flag.BoolVar(&r.whenClosed, "when-closed", false, "let this version take over without a question when no window is open")
	flag.BoolVar(&r.compress, "compress", true, "write .gz and .br siblings next to the WebAssembly program for servePrecompressed")
	flag.IntVar(&r.brotliQuality, "brotli-quality", 9, "brotli compression quality (0-11) for the .br sibling")
	flag.Parse()
	var err error
	switch {
	case doBuild:
		b.out, b.buildID = r.wasm, r.id
		err = buildApp(b)
	case doCheck:
		var program []byte
		program, err = os.ReadFile(r.wasm)
		if err == nil {
			err = checkRelease(program)
		}
	default:
		err = r.write()
	}
	if err != nil {
		slog.Error("webrelease failed", "error", err)
		os.Exit(1)
	}
}

type release struct {
	wasm, loader, id, out, app, web, texts, base string
	schema                                       int
	whenClosed                                   bool
	compress                                     bool
	brotliQuality                                int
}

// normalizeBase normalizes a hosting base path to start and end with "/" and returns
// both the base ("/" or "/CashFlux/") and the prefix without trailing slash ("" or "/CashFlux").
func normalizeBase(raw string) (base, prefix string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "/", "", nil
	}
	if strings.Contains(s, "://") || strings.ContainsAny(s, "?#\\") {
		return "", "", fmt.Errorf("invalid base path %q", raw)
	}
	for _, seg := range strings.Split(s, "/") {
		if seg == ".." {
			return "", "", fmt.Errorf("invalid base path %q", raw)
		}
	}
	cleaned := path.Clean("/" + s)
	if cleaned == "/" {
		return "/", "", nil
	}
	return cleaned + "/", cleaned, nil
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
	"/fonts/ledger/besley-symbols.woff2",
	"/fonts/ledger/libre-franklin-latin.woff2",
	"/fonts/ledger/libre-franklin-latin-ext.woff2",
	"/fonts/ledger/libre-franklin-symbols.woff2",
	"/favicon.ico",
	"/favicon.svg",
	"/apple-touch-icon.png",
	"/icon-192.png",
	"/icon-512.png",
	"/icon-maskable-192.png",
	"/icon-maskable-512.png",
	"/badge-72.png",
	"/signed-in.html",    // where the window of Google or GitHub ends, internal/serverlink/window_js.go
	"/erase-device.html", // deletes origin-wide storage after the Wasm page leaves, internal/keep/browserdisk/leave.go
	"/device-erase.js",
}

// links are the lines that only a release has: a preview has none of these files.
const links = `<link rel="manifest" href="/manifest.webmanifest" />
    <link rel="icon" href="/favicon.ico" sizes="any" />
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
	if err := checkRelease(program); err != nil {
		return err
	}
	loader, err := os.ReadFile(r.loader)
	if err != nil {
		return err
	}
	base, prefix, err := normalizeBase(r.base)
	if err != nil {
		return err
	}
	programFile, loaderFile := "/app."+hash(program)[:16]+".wasm", "/wasm_exec."+hash(loader)[:16]+".js"
	programPath, loaderPath := prefix+programFile, prefix+loaderFile

	page, err := r.page(base, prefix, programPath, loaderPath)
	if err != nil {
		return err
	}
	manifest, err := r.manifest(prefix)
	if err != nil {
		return err
	}
	files := []file{
		listed(prefix+"/index.html", page),
		listed(loaderPath, loader),
		listed(programPath, program),
		listed(prefix+"/manifest.webmanifest", manifest),
	}
	content := map[string][]byte{"/index.html": page, loaderFile: loader, programFile: program, "/manifest.webmanifest": manifest}
	for _, name := range shared {
		raw, err := os.ReadFile(filepath.Join(r.web, filepath.FromSlash(name)))
		if err != nil {
			return err
		}
		content[name] = raw
		files = append(files, listed(prefix+name, raw))
	}
	if r.texts != "" {
		entries, err := os.ReadDir(r.texts)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
				continue
			}
			raw, err := os.ReadFile(filepath.Join(r.texts, entry.Name()))
			if err != nil {
				return err
			}
			name := "/texts/" + entry.Name()
			content[name] = raw
			files = append(files, listed(prefix+name, raw))
		}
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
	if r.compress {
		if err := writeCompressed(r.out, path.Base(programFile), program, r.brotliQuality); err != nil {
			return err
		}
	}
	return nil
}

// writeCompressed writes .gz (always, stdlib) and .br (when brotli CLI or node is available) siblings
// inside outDir beside base so internal/server's servePrecompressed can negotiate Content-Encoding.
func writeCompressed(outDir, base string, raw []byte, brotliQuality int) error {
	if brotliQuality < 0 || brotliQuality > 11 {
		return fmt.Errorf("brotli quality %d is outside 0..11", brotliQuality)
	}
	if base == "" || base == "." || base == ".." || filepath.Base(base) != base || strings.ContainsAny(base, `/\`) {
		return fmt.Errorf("invalid wasm filename %q", base)
	}
	root, err := os.OpenRoot(outDir)
	if err != nil {
		return err
	}
	defer root.Close()
	var gzBuf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&gzBuf, gzip.BestCompression)
	if err != nil {
		return err
	}
	if _, err := gw.Write(raw); err != nil {
		_ = gw.Close()
		return err
	}
	if err := gw.Close(); err != nil {
		return err
	}
	if err := root.WriteFile(base+".gz", gzBuf.Bytes(), 0o644); err != nil {
		return err
	}
	return writeBrotli(filepath.Join(filepath.Clean(outDir), base), brotliQuality)
}

func writeBrotli(wasmPath string, quality int) error {
	if bin, err := exec.LookPath("brotli"); err == nil {
		cmd := exec.Command(bin, "-f", "-k", "-q", strconv.Itoa(quality), wasmPath)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("brotli failed: %w: %s", err, bytes.TrimSpace(out))
		}
		return nil
	}
	if node, err := exec.LookPath("node"); err == nil {
		script := `const fs=require("node:fs"),zlib=require("node:zlib");const [src,q]=process.argv.slice(1);const raw=fs.readFileSync(src);const br=zlib.brotliCompressSync(raw,{params:{[zlib.constants.BROTLI_PARAM_QUALITY]:Number(q)}});fs.writeFileSync(src+".br",br);`
		cmd := exec.Command(node, "-e", script, wasmPath, strconv.Itoa(quality))
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("node brotli failed: %w: %s", err, bytes.TrimSpace(out))
		}
		return nil
	}
	slog.Warn("no brotli or node found; skipping .br sibling (serving .gz fallback)", "file", wasmPath)
	return nil
}

// page is index.html with the names of this version.
func (r release) page(base, prefix, program, loader string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(r.app, "index.html"))
	if err != nil {
		return nil, err
	}
	text := string(raw)
	linkBlock := links
	if prefix != "" {
		linkBlock = strings.ReplaceAll(linkBlock, `href="/`, `href="`+prefix+`/`)
	}
	for _, change := range [][2]string{
		{`const BUILD = "";`, `const BUILD = "` + r.id + `";`},
		{`"/app.wasm"`, `"` + program + `"`},
		{`"/wasm_exec.js"`, `"` + loader + `"`},
		{`<link rel="preload"`, linkBlock + `<link rel="preload"`},
	} {
		if !strings.Contains(text, change[0]) {
			return nil, fmt.Errorf("index.html has no %s", change[0])
		}
		text = strings.Replace(text, change[0], change[1], 1)
	}
	if prefix != "" {
		if !strings.Contains(text, `<base href="/" />`) {
			return nil, errors.New(`index.html has no <base href="/" />`)
		}
		text = strings.Replace(text, `<base href="/" />`, `<base href="`+base+`" />`, 1)
		text = strings.ReplaceAll(text, `href="/fonts/ledger/`, `href="`+prefix+`/fonts/ledger/`)
		text = strings.ReplaceAll(text, `url("/fonts/ledger/`, `url("`+prefix+`/fonts/ledger/`)
		text = strings.ReplaceAll(text, `content="/icon-512.png"`, `content="`+prefix+`/icon-512.png"`)
	}
	return []byte(text), nil
}

// manifest returns manifest.webmanifest, prefixed when hosted under a subpath.
func (r release) manifest(prefix string) ([]byte, error) {
	raw, err := os.ReadFile(filepath.Join(r.app, "manifest.webmanifest"))
	if err != nil || prefix == "" {
		return raw, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	prefixPath := func(s string) string {
		if strings.HasPrefix(s, "/") {
			return prefix + s
		}
		return s
	}
	for _, key := range []string{"id", "start_url", "scope"} {
		if s, ok := m[key].(string); ok {
			m[key] = prefixPath(s)
		}
	}
	if st, ok := m["share_target"].(map[string]any); ok {
		if action, ok := st["action"].(string); ok {
			st["action"] = prefixPath(action)
		}
	}
	if icons, ok := m["icons"].([]any); ok {
		for _, item := range icons {
			if icon, ok := item.(map[string]any); ok {
				if src, ok := icon["src"].(string); ok {
					icon["src"] = prefixPath(src)
				}
			}
		}
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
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
