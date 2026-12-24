// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const webRoot = "../../web"

// cspPage is an HTML page that carries its own policy in a meta tag. This table is the
// source of the policies; UPDATE_CSP=1 writes them into the pages.
type cspPage struct {
	file string
	// googleFonts is set for the consoles, which load the Inter font from Google.
	googleFonts bool
	// connect lists where the page may fetch from.
	connect string
}

const (
	sameOrigin = "'self'"
	// appConnect cannot be a list of known hosts: people set their own AI address and
	// their own sync server. So it does NOT stop a script that is already running in
	// the page from sending data to any https host. Keeping such a script out is
	// script-src's job. The http entries are the addresses the app accepts for an AI
	// model or a sync server on the same device or network (aiprovider.IsLocalEndpoint,
	// backendauth.ValidateServerEndpoint). [::1] is missing because CSP has no way to
	// write an IPv6 host.
	appConnect = "'self' https: wss: http://localhost:* ws://localhost:* http://127.0.0.1:* ws://127.0.0.1:* " +
		"http://0.0.0.0:* http://host.docker.internal:* http://*.local:*"
)

var cspPages = []cspPage{
	{file: "index.html", connect: appConnect},
	{file: "erase-device.html", connect: sameOrigin},
	{file: "signed-in.html", connect: sameOrigin},
	{file: "admin/index.html", googleFonts: true, connect: sameOrigin},
	{file: "portal/index.html", googleFonts: true, connect: sameOrigin},
}

// policy builds a page's policy from its inline scripts.
func (p cspPage) policy(html []byte) string {
	script := "script-src 'self' 'wasm-unsafe-eval'" // compiling the app's WebAssembly; does not allow eval
	for _, m := range inlineScripts(html) {
		sum := sha256.Sum256(m)
		script += " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
	}
	// Inline styles stay allowed: the framework, the charts and Mermaid all add
	// <style> elements and style attributes while the app runs.
	style, font := "style-src 'self' 'unsafe-inline'", "font-src 'self'"
	if p.googleFonts {
		style += " https://fonts.googleapis.com"
		font += " https://fonts.gstatic.com"
	}
	return strings.Join([]string{
		"default-src 'none'", script, style, font,
		"img-src 'self' data: blob:",
		"media-src 'self'",
		"connect-src " + p.connect,
		"worker-src 'self'",
		"manifest-src 'self'",
		"object-src 'none'",
		"base-uri 'self'",
		"form-action 'self'",
	}, "; ")
}

var (
	htmlComment  = regexp.MustCompile(`(?s)<!--.*?-->`)
	scriptBlock  = regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script\s*>`)
	srcAttribute = regexp.MustCompile(`(?i)(^|\s)src\s*=`)
	cspMeta      = regexp.MustCompile(`(<meta http-equiv="Content-Security-Policy" content=")([^"]*)(")`)
	htmlTag      = regexp.MustCompile(`(?s)<[a-zA-Z](?:"[^"]*"|'[^']*'|[^'">])*>`)
	inlineCode   = regexp.MustCompile(`(?i)[\s"'/]on[a-z]+\s*=|javascript:|\ssrcdoc\s*=`)
)

func inlineScripts(html []byte) [][]byte {
	var out [][]byte
	for _, m := range scriptBlock.FindAllSubmatch(htmlComment.ReplaceAll(html, nil), -1) {
		if !srcAttribute.Match(m[1]) {
			out = append(out, m[2])
		}
	}
	return out
}

func TestPagePolicies(t *testing.T) {
	for _, page := range cspPages {
		t.Run(page.file, func(t *testing.T) {
			name := filepath.Join(webRoot, page.file)
			raw, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			want := page.policy(raw)
			if os.Getenv("UPDATE_CSP") != "" {
				raw = cspMeta.ReplaceAll(raw, []byte("${1}"+want+"${3}"))
				if err := os.WriteFile(name, raw, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			// The server adds a tag to the page it serves; check that result.
			served := injectHostedAppMeta(raw)
			metas := cspMeta.FindAllSubmatch(served, -1)
			if len(metas) != 1 {
				t.Fatalf("%d policy tags, want one", len(metas))
			}
			if got := string(metas[0][2]); got != want || page.policy(served) != want {
				t.Errorf("the policy does not match the page's inline scripts.\n got: %s\nwant: %s\n"+
					"Run: UPDATE_CSP=1 go test ./internal/server -run TestPagePolicies", got, want)
			}
			// A policy only binds what comes after it.
			bare := htmlComment.ReplaceAll(served, nil)
			at := cspMeta.FindIndex(bare)[0]
			for _, tag := range []string{"<script", "<link", "<style", "<base"} {
				if i := bytes.Index(bare, []byte(tag)); i >= 0 && i < at {
					t.Errorf("%s comes before the policy", tag)
				}
			}
			markup := scriptBlock.ReplaceAll(bare, []byte("<script$1></script>"))
			for _, tag := range htmlTag.FindAll(markup, -1) {
				if inlineCode.Match(tag) {
					t.Errorf("inline code in an attribute is blocked by the policy: %s", tag)
				}
			}
		})
	}
}

// TestEveryPageHasAPolicy keeps a new HTML file from being served without one.
func TestEveryPageHasAPolicy(t *testing.T) {
	known := map[string]bool{}
	for _, page := range cspPages {
		known[page.file] = true
	}
	err := filepath.WalkDir(webRoot, func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(name) != ".html" {
			return err
		}
		rel, err := filepath.Rel(webRoot, name)
		if err != nil {
			return err
		}
		// 404.html is the copy of index.html that the Pages deploy makes.
		if rel = filepath.ToSlash(rel); !known[rel] && rel != "404.html" {
			t.Errorf("web/%s has no Content-Security-Policy; add it to cspPages", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestInlineCodeIsRecognised(t *testing.T) {
	for _, tag := range []string{`<img src=x onerror=alert(1)>`, `<a href="javascript:x()">`, `<b class="a"onclick="x">`, `<iframe srcdoc="x">`} {
		if !inlineCode.MatchString(tag) {
			t.Errorf("%s was not recognised", tag)
		}
	}
	page := []byte("<!-- <script>no</script> --><script>a</script><script defer src=\"x.js\"></script><script data-src=\"y\">b</script>")
	if got := inlineScripts(page); len(got) != 2 || string(got[0]) != "a" || string(got[1]) != "b" {
		t.Errorf("inline scripts = %q", got)
	}
}

// TestAppRunsNoTextAsCode covers what the app itself adds to the page at runtime: an
// on* attribute, eval or Function would all be refused by the policy.
func TestAppRunsNoTextAsCode(t *testing.T) {
	banned := regexp.MustCompile(`Attr\("on[a-z]+"|"setAttribute", "on[a-z]+"|(Call|Get)\("(eval|Function)"|<[a-z][^>` + "`" + `]*\son[a-z]+=`)
	for _, dir := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(dir, func(name string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || filepath.Ext(name) != ".go" || strings.HasSuffix(name, "_test.go") {
				return err
			}
			raw, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(raw), "\n") {
				if banned.MatchString(line) && !strings.HasPrefix(strings.TrimSpace(line), "//") {
					t.Errorf("%s:%d runs text as code, which the page's policy blocks: %s", name, i+1, strings.TrimSpace(line))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// TestFrameworkRuntimeCodeIsPrecompiled ties web/gwc-csp.js to the framework version in
// go.mod: every text the framework turns into code must be in that file.
func TestFrameworkRuntimeCodeIsPrecompiled(t *testing.T) {
	shim, err := os.ReadFile(filepath.Join(webRoot, "gwc-csp.js"))
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"admin", "portal"} {
		other, err := os.ReadFile(filepath.Join(webRoot, dir, "gwc-csp.js"))
		if err != nil || !bytes.Equal(shim, other) {
			t.Errorf("web/%s/gwc-csp.js differs from web/gwc-csp.js (%v)", dir, err)
		}
	}
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/monstercameron/GoWebComponents/v8").Output()
	if err != nil || len(bytes.TrimSpace(out)) == 0 {
		t.Skipf("framework source is not available: %v", err)
	}
	root := string(bytes.TrimSpace(out))

	// How often each file of the framework reaches for eval or Function.
	uses := map[string]int{}
	var texts []string
	for _, dir := range []string{"interop", "internal/platform/jsdom"} {
		files, err := filepath.Glob(filepath.Join(root, dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no framework source in %s: %v", dir, err)
		}
		for _, name := range files {
			if strings.HasSuffix(name, "_test.go") {
				continue
			}
			file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.ValueSpec:
					if len(n.Names) == 1 && n.Names[0].Name == "attrBatchHelperScript" {
						texts = append(texts, strings.TrimSuffix(stringLiteral(n.Values[0]), "()"))
					}
				case *ast.CallExpr:
					sel, ok := n.Fun.(*ast.SelectorExpr)
					if !ok {
						return true
					}
					if sel.Sel.Name == "Get" && len(n.Args) == 1 {
						if arg := stringLiteral(n.Args[0]); arg == "eval" || arg == "Function" {
							uses[filepath.Base(name)]++
						}
					}
					if sel.Sel.Name != "New" || len(n.Args) < 2 {
						return true
					}
					var parts []string
					for _, arg := range n.Args {
						parts = append(parts, stringLiteral(arg))
					}
					if slices.Contains(parts, "") {
						return true // not all fixed text, so not a call to Function
					}
					body := parts[len(parts)-1]
					// import() needs no precompiled form: the app loads no modules.
					if !strings.Contains(body, "import(") {
						texts = append(texts, "("+strings.Join(parts[:len(parts)-1], ", ")+") => {"+body+"}")
					}
				}
				return true
			})
		}
	}
	if want := map[string]int{"attr_batch.go": 1, "value_wasm.go": 1, "interop_wasm.go": 2}; !maps.Equal(uses, want) {
		t.Errorf("the framework's uses of eval and Function changed: %v, want %v", uses, want)
	}
	if len(texts) != 4 {
		t.Errorf("found %d texts the framework runs as code, want 4", len(texts))
	}
	for _, text := range texts {
		if !bytes.Contains(shim, []byte(text)) {
			t.Errorf("web/gwc-csp.js does not hold this framework code:\n%s", text)
		}
	}
}

func stringLiteral(e ast.Expr) string {
	lit, ok := e.(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return ""
	}
	s, err := strconv.Unquote(lit.Value)
	if err != nil {
		return ""
	}
	return s
}

func TestContentSecurityPolicyHeaders(t *testing.T) {
	h := NewMux(Config{AuthMode: "token", AppDir: webRoot, ConsoleDir: webRoot + "/admin", PortalDir: webRoot + "/portal"}, openTestStore(t))
	for path, want := range map[string]string{
		// These pages carry their policy themselves. A second full policy in the
		// header would have to agree with whatever HTML the service worker cached.
		"/": pageCSP, "/index.html": pageCSP, "/budgets": pageCSP, "/erase-device.html": pageCSP,
		"/console/": pageCSP, "/portal/": pageCSP,
		// A worker obeys the headers of its own script, so these must not be tight.
		"/sw.js": pageCSP, "/services-worker.js": pageCSP,
		"/v1/version": apiCSP, "/v1/me": apiCSP, "/healthz": apiCSP, "/legal/terms": apiCSP, "/grpc": apiCSP,
	} {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, path, nil))
		if got := rr.Header().Get("Content-Security-Policy"); got != want {
			t.Errorf("%s: policy %q, want %q", path, got, want)
		}
	}
}
