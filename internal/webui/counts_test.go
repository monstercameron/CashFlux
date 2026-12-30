// SPDX-License-Identifier: MIT

//go:build !js

package webui_test

import (
	"io/fs"
	"os"
	"regexp"
	"strings"
	"testing"
)

// plainCount is a number of records that is written without a thousands separator: i18n.Int and strconv
// know none.
var plainCount = regexp.MustCompile(`i18n\.Int\("(count|total|files|all|done|made|shown|payments)"|(Str|Word|Figure)\("(count|total|all|done|changed)", strconv\.`)

// The review of an import said "2000 new transactions" beside a list that said "2,000". So every page
// writes how many there are of something with design.Count or design.CountText.
func TestCountsHaveAThousandsSeparator(t *testing.T) {
	err := fs.WalkDir(os.DirFS("."), ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		if path == "design/numbers.go" { // how many decimals a currency has
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, found := range plainCount.FindAllString(string(source), -1) {
			t.Errorf("%s writes a count with %s", path, found)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
