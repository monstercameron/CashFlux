// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"go/build"
	"slices"
	"testing"
)

// A preview can start without the example household. The app that people use has no such way in: what
// reads the address is not compiled into it.
func TestOnlyPreviewsCanStartEmpty(t *testing.T) {
	const reads = "start_preview.go"
	for _, tags := range [][]string{nil, {"preview"}} {
		at := build.Default
		at.GOOS, at.GOARCH, at.BuildTags = "js", "wasm", tags
		app, err := at.ImportDir("../../cmd/cashflux-web", 0)
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(app.GoFiles, reads); got != (tags != nil) {
			t.Errorf("tags %v: %s in the app is %t, files %v", tags, reads, got, app.GoFiles)
		}
	}
}
