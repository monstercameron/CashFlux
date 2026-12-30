// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
)

var ownLinks = regexp.MustCompile(`open=transfer&|&open=transfer|recurring\?pay=|"transfer"\}, "to"`)

// The forms that move money and that pay a bill have one address each, in design (MoveTo and PayLate). Pages had seven
// helpers of their own for it, and some left the amount out.
func TestPagesTakeTheWayToAPaymentFromTheDesign(t *testing.T) {
	// Allocate names the account that the money comes from too, and says that it is an extra payment.
	const alone = "allocate/aside.go"
	seen := false
	err := fs.WalkDir(os.DirFS("pages"), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		text, err := os.ReadFile("pages/" + path)
		if found := ownLinks.Find(text); found != nil && path != alone {
			t.Errorf("%s has %q: take design.MoveTo or design.PayLate", path, found)
		} else if found != nil {
			seen = true
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !seen {
		t.Errorf("%s has none any more and needs no exception", alone)
	}
}
