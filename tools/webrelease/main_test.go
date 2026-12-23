// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/buildinfo"
)

func write(t *testing.T, program string) (release, string) {
	t.Helper()
	dir := t.TempDir()
	r := release{
		wasm: filepath.Join(dir, "app.wasm"), loader: filepath.Join(dir, "wasm_exec.js"), id: "test-1", out: filepath.Join(dir, "out"),
		app: "../../cmd/cashflux-web", web: "../../web", schema: 3,
	}
	for name, text := range map[string]string{r.wasm: "\x00asm" + program, r.loader: "class Go {}"} {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.write(); err != nil {
		t.Fatal(err)
	}
	return r, r.out
}

func read(t *testing.T, name ...string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(name...))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func listOf(t *testing.T, out string) (list struct {
	Build      string
	WhenClosed bool
	Files      []file
}) {
	t.Helper()
	line := regexp.MustCompile(`(?m)^const RELEASE = (.*);$`).FindSubmatch(read(t, out, "sw.js"))
	if line == nil {
		t.Fatal("the worker has no list")
	}
	if err := json.Unmarshal(line[1], &list); err != nil {
		t.Fatal(err)
	}
	return list
}

func TestEveryFileOfTheListIsThere(t *testing.T) {
	_, out := write(t, "one")
	list := listOf(t, out)
	if list.Build != "test-1" || list.WhenClosed {
		t.Errorf("the list says %q, %v", list.Build, list.WhenClosed)
	}
	var paths []string
	for _, f := range list.Files {
		paths = append(paths, f.Path)
		if got := listed(f.Path, read(t, out, f.Path)); len(f.Pieces) == 0 || !slices.Equal(got.Pieces, f.Pieces) {
			t.Errorf("%s has other hashes", f.Path)
		}
	}
	// What the page, the manifest and the fonts ask for has to be in the list.
	asked := regexp.MustCompile(`(?:src|href|fetch|url)\\?"?[:=(]\s*\\?"(/[^"\\]+)`)
	texts := [][]byte{read(t, out, "index.html"), read(t, out, "manifest.webmanifest")}
	for _, text := range texts {
		for _, m := range asked.FindAllSubmatch(text, -1) {
			if name := string(m[1]); name != "/" && !slices.Contains(paths, name) {
				t.Errorf("%s is asked for and not in the list", name)
			}
		}
	}
	for _, m := range regexp.MustCompile(`face\("[^"]+", "([^"]+)"`).FindAllSubmatch(read(t, "../../internal/webui/design/theme.go"), -1) {
		if name := "/fonts/ledger/" + string(m[1]) + ".woff2"; !slices.Contains(paths, name) {
			t.Errorf("the font %s is not in the list", name)
		}
	}
	// Nothing here links to it: the server sends the window of a sign-in there. Without it in the list the
	// worker would open the app in that window.
	if !slices.Contains(paths, "/signed-in.html") {
		t.Error("the page where a sign-in ends is not in the list")
	}
	if !strings.Contains(string(read(t, out, "index.html")), `const BUILD = "test-1";`) {
		t.Error("the page does not know its version, so it cannot go back to the one before")
	}
	if info, err := buildinfo.ParseBuildJSON(read(t, out, "build.json")); err != nil || info.BuildID != "test-1" || info.Schema != 3 {
		t.Errorf("build.json says %+v, %v", info, err)
	}
}

// The owner decided that on 2026-12-23. -when-closed=false makes a release that waits for a person.
func TestAReleaseTakesOverQuietly(t *testing.T) {
	if !flags(flag.NewFlagSet("", flag.ContinueOnError)).whenClosed {
		t.Error("a new version waits until a person opens it")
	}
}

// A page must never find the program of another version.
func TestEachProgramHasItsName(t *testing.T) {
	name := func(program string) string {
		_, out := write(t, program)
		page := string(read(t, out, "index.html"))
		if strings.Contains(page, `"/app.wasm"`) || strings.Contains(page, `"/wasm_exec.js"`) {
			t.Error("the page asks for a file without a hash")
		}
		return regexp.MustCompile(`/app\.[0-9a-f]{16}\.wasm`).FindString(page)
	}
	one, again, two := name("one"), name("one"), name("two")
	if one == "" || one != again || one == two {
		t.Errorf("the names are %q, %q and %q", one, again, two)
	}
}

func TestWhatIsRefused(t *testing.T) {
	r, _ := write(t, "one")
	if err := r.write(); err == nil {
		t.Error("it wrote over a release")
	}
	r.out = filepath.Join(t.TempDir(), "new")
	for _, id := range []string{"", "dev", "a b"} {
		r.id = id
		if err := r.write(); err == nil {
			t.Errorf("it took the id %q", id)
		}
	}
	r.id, r.wasm = "test-2", r.loader
	if err := r.write(); err == nil {
		t.Error("it took a program that is none")
	}
}

func TestLargeFilesAreCheckedInPieces(t *testing.T) {
	raw := make([]byte, 2*piece+1)
	f := listed("/x", raw)
	if want := []string{hash(raw[:piece]), hash(raw[:piece]), hash(raw[:1])}; !slices.Equal(f.Pieces, want) {
		t.Errorf("the pieces are %v", f.Pieces)
	}
	if !strings.Contains(string(read(t, "../../cmd/cashflux-web/sw.js")), "const PIECE = 8 << 20;") {
		t.Error("the worker has pieces of another size")
	}
}

// The worker must not answer for the server, so both have the same list of its addresses.
func TestTheWorkerKnowsTheServersAddresses(t *testing.T) {
	list := func(text []byte, begin string) []string {
		_, rest, found := strings.Cut(string(text), begin)
		if !found {
			t.Fatalf("no %q", begin)
		}
		rest = rest[:strings.IndexAny(rest, "]{")+1]
		if i := strings.Index(string(text), begin); strings.HasPrefix(begin, "for") {
			rest, _, _ = strings.Cut(string(text)[i+len(begin):], "}")
		}
		var out []string
		for _, m := range regexp.MustCompile(`"(/[^"]+)"`).FindAllStringSubmatch(rest, -1) {
			out = append(out, m[1])
		}
		slices.Sort(out)
		return out
	}
	server := list(read(t, "../../internal/server/app.go"), "for _, prefix := range []string{")
	worker := list(read(t, "../../cmd/cashflux-web/sw.js"), "const SERVER = [")
	if len(server) == 0 || !slices.Equal(server, worker) {
		t.Errorf("the server has %v, the worker %v", server, worker)
	}
}
