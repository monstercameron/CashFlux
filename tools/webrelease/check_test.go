// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBuildArgsAlwaysIncludesProductionTag(t *testing.T) {
	cases := []struct {
		name      string
		opts      buildOpts
		wantTags  string
		wantPkg   string
		wantFlags string
	}{
		{"release", buildOpts{out: "app.wasm"}, "production", "./cmd/cashflux-web", "-s -w"},
		{"preview", buildOpts{out: "app.wasm", preview: true}, "preview,production", "./cmd/cashflux-web", "-s -w"},
		{"speed", buildOpts{out: "speed.wasm", speed: true}, "production", "./tools/webpreview/speed", "-w"},
		{"with id and p", buildOpts{out: "app.wasm", buildID: "rel-1", jobs: 2}, "production", "./cmd/cashflux-web", "BuildID=rel-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := buildArgs(tc.opts)
			ti := slices.Index(args, "-tags")
			if ti < 0 || ti+1 >= len(args) || args[ti+1] != tc.wantTags {
				t.Fatalf("tags = %v, want %q", args, tc.wantTags)
			}
			if got := args[len(args)-1]; got != tc.wantPkg {
				t.Fatalf("pkg = %q, want %q", got, tc.wantPkg)
			}
			li := slices.Index(args, "-ldflags")
			if li < 0 || !strings.Contains(args[li+1], tc.wantFlags) {
				t.Fatalf("ldflags = %v, want containing %q", args, tc.wantFlags)
			}
		})
	}
	devArgs := buildArgs(buildOpts{out: "app.wasm", dev: true})
	if slices.Contains(devArgs, "-tags") {
		t.Fatalf("dev build unexpectedly included -tags: %v", devArgs)
	}
	devPreviewArgs := buildArgs(buildOpts{out: "app.wasm", dev: true, preview: true})
	ti := slices.Index(devPreviewArgs, "-tags")
	if ti < 0 || ti+1 >= len(devPreviewArgs) || devPreviewArgs[ti+1] != "preview" {
		t.Fatalf("dev+preview tags = %v, want %q", devPreviewArgs, "preview")
	}
}

func TestCheckNoDevRejectsDevMarkers(t *testing.T) {
	clean := append([]byte("\x00asm\x01\x00\x00\x00"), []byte("normal app payload")...)
	if err := checkNoDev(clean); err != nil {
		t.Fatalf("clean wasm rejected: %v", err)
	}
	for _, marker := range devMarkers {
		dirty := append(append([]byte{}, clean...), []byte(marker)...)
		if err := checkNoDev(dirty); err == nil {
			t.Errorf("checkNoDev accepted dev marker %q", marker)
		}
	}
}

func TestCheckReleaseRejectsWhatOnlyTheOldAppRan(t *testing.T) {
	clean := []byte("\x00asm\x01\x00\x00\x00smartengine.DetectUnusualFindings")
	if err := checkRelease(clean); err != nil {
		t.Fatalf("clean wasm rejected: %v", err)
	}
	for _, name := range append(slices.Clone(leftOutMarkers), devMarkers...) {
		if err := checkRelease(append(slices.Clone(clean), name...)); err == nil {
			t.Errorf("checkRelease accepted %q", name)
		}
	}
}

func TestReleaseWriteRejectsDevWasm(t *testing.T) {
	dir := t.TempDir()
	r := release{
		wasm: filepath.Join(dir, "app.wasm"), loader: filepath.Join(dir, "wasm_exec.js"), id: "test-1", out: filepath.Join(dir, "out"),
		app: "../../cmd/cashflux-web", web: "../../web", texts: "../../internal/webui/language/texts", schema: 3, compress: false,
	}
	if err := os.WriteFile(r.wasm, []byte("\x00asm"+devMarkers[0]), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.loader, []byte("class Go {}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.write(); err == nil {
		t.Fatal("release.write() accepted a wasm containing a dev marker")
	}
}

// TestIndexHTMLSupportsLocalizedOpeningAndFailureCopy pins L6: the loading and failure texts in
// cmd/cashflux-web/index.html must follow cashflux.lang or the browser language before WASM starts.
func TestIndexHTMLSupportsLocalizedOpeningAndFailureCopy(t *testing.T) {
	raw, err := os.ReadFile("../../cmd/cashflux-web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(raw)
	for _, want := range []string{
		`cashflux.lang`,
		`navigator.languages`,
		`Abriendo tus libros`,
		`La primera vez tarda un poco más.`,
		`CashFlux no pudo iniciarse. Comprueba tu conexión y vuelve a cargar esta página.`,
		`window.__cashfluxOpeningCopy`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("cmd/cashflux-web/index.html missing %q", want)
		}
	}
}

// Somebody can choose a dark app on a light phone, and its bar has to go along. The shell writes data-paper.
func TestTheBarOfAPhoneHasTheChosenPaper(t *testing.T) {
	raw, err := os.ReadFile("../../cmd/cashflux-web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`observe(document.documentElement, { attributeFilter: ["data-paper"] })`, `bar.content = paper`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("cmd/cashflux-web/index.html missing %q", want)
		}
	}
}

// On a slow network the first words changed their typeface half a second after they appeared.
func TestTheOpeningWordsWaitForTheirTypeface(t *testing.T) {
	raw, err := os.ReadFile("../../cmd/cashflux-web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	faces := 0
	for line := range strings.Lines(string(raw)) {
		if strings.Contains(line, "@font-face") {
			if faces++; !strings.Contains(line, "font-display: block;") {
				t.Errorf("the words do not wait for %s", strings.TrimSpace(line))
			}
		}
	}
	if faces != 2 {
		t.Errorf("%d typefaces, want 2", faces)
	}
}

func TestIndexHTMLSetsLightAndDarkThemeColors(t *testing.T) {
	raw, err := os.ReadFile("../../cmd/cashflux-web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(raw)
	for _, want := range []string{
		`<meta name="theme-color" media="(prefers-color-scheme: light)" content="#E6EDE4" />`,
		`<meta name="theme-color" media="(prefers-color-scheme: dark)" content="#18231E" />`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("cmd/cashflux-web/index.html missing %q", want)
		}
	}
}

// Fetching and streaming app.wasm must have a time limit so a stalled download does not leave the
// opening screen up forever, and timing out must not mark a good release as broken.
func TestIndexHTMLBoundsWasmFetch(t *testing.T) {
	raw, err := os.ReadFile("../../cmd/cashflux-web/index.html")
	if err != nil {
		t.Fatal(err)
	}
	html := string(raw)
	for _, want := range []string{
		`new AbortController()`,
		`fetch("/app.wasm", { signal: `,
		`limit.signal.aborted`,
		`clearTimeout(`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("cmd/cashflux-web/index.html missing %q", want)
		}
	}
}
