// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/buildinfo"
)

// devMarkers are byte strings emitted only when compiled without -tags production
// (GoWebFrameWidgets ds.Dev warnings and GoWebFrameWerks !production checks).
// Every marker is verified present in dev WASM builds and absent in production WASM builds.
var devMarkers = []string{
	`gowebframewidgets: `,
	`in the document: labels and aria references reach only the first.`,
	`blocked unsafe HTML tag in h.Elem:`,
	`duplicate key in h.ForSlice`,
}

// leftOutMarkers are names of functions that only the old app ran. One use of the table that names them brings all
// of its 76 detectors back, which are 1 MB.
var leftOutMarkers = []string{"smartengine.a1BalanceAnomaly", "internal/i18n.DefaultBundle"}

// checkRelease fails if program contains what a release does not have.
func checkRelease(program []byte) error {
	for _, name := range leftOutMarkers {
		if bytes.Contains(program, []byte(name)) {
			return fmt.Errorf("wasm contains %s of the old app, which no page uses", name)
		}
	}
	return checkNoDev(program)
}

// checkNoDev fails if program contains any development-only check string.
func checkNoDev(program []byte) error {
	var found []string
	for _, m := range devMarkers {
		if bytes.Contains(program, []byte(m)) {
			found = append(found, strconv.Quote(m))
		}
	}
	if len(found) > 0 {
		return fmt.Errorf("wasm contains development-only checks (%s); build with -tags production", strings.Join(found, ", "))
	}
	return nil
}

type buildOpts struct {
	out     string
	preview bool
	speed   bool
	dev     bool
	buildID string
	jobs    int
}

func buildArgs(o buildOpts) []string {
	var tags string
	switch {
	case o.dev && o.preview:
		tags = "preview"
	case o.dev:
		tags = ""
	case o.preview:
		tags = "preview,production"
	default:
		tags = "production"
	}
	pkg := "./cmd/cashflux-web"
	ldflags := "-s -w"
	if o.speed {
		pkg = "./tools/webpreview/speed"
		ldflags = "-w"
	}
	if o.buildID != "" {
		ldflags += " " + buildinfo.LDFlags(o.buildID)
	}
	args := []string{"build", "-buildvcs=false"}
	if o.jobs > 0 {
		args = append(args, "-p", strconv.Itoa(o.jobs))
	}
	if tags != "" {
		args = append(args, "-tags", tags)
	}
	args = append(args, "-ldflags", ldflags, "-o", o.out, pkg)
	return args
}

func buildApp(o buildOpts) error {
	if o.out == "" {
		return fmt.Errorf("-wasm output path is required with -build")
	}
	if err := os.MkdirAll(filepath.Dir(o.out), 0o755); err != nil {
		return err
	}
	cmd := exec.Command("go", buildArgs(o)...)
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("go build failed: %w", err)
	}
	program, err := os.ReadFile(o.out)
	if err != nil {
		return err
	}
	if !bytes.HasPrefix(program, []byte("\x00asm")) {
		return fmt.Errorf("%s is not a WebAssembly program", o.out)
	}
	if o.dev {
		return nil
	}
	return checkRelease(program)
}
