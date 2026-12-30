// SPDX-License-Identifier: MIT

package kerneltext

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"
)

// The codes a kernel area reports are copy keys. One without wording would show up raw on a page.
// An area is looked at as soon as this package words one of its codes, so no list names it here;
// the areas named below must have wording in any case.
func TestKernelCodesHaveWording(t *testing.T) {
	code := regexp.MustCompile(`"([a-z]+\.(?:problem|notice)\.[a-zA-Z]+)"`)
	files, err := filepath.Glob("../kernel/*/*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no kernel areas: %v", err)
	}
	worded, missing := map[string]bool{}, map[string][]string{}
	for _, file := range files {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		area := filepath.Base(filepath.Dir(file))
		for _, match := range code.FindAllSubmatch(source, -1) {
			key := string(match[1])
			if _, ok := english[key]; ok {
				worded[area] = true
			} else if !slices.Contains(missing[area], key) {
				missing[area] = append(missing[area], key)
			}
		}
	}
	for area := range worded {
		if len(missing[area]) > 0 {
			t.Errorf("area %s: no wording for %v", area, missing[area])
		}
	}
	for _, area := range []string{"budgets", "documents", "duplicates", "goals", "household", "investments"} {
		if !worded[area] {
			t.Errorf("area %s: no codes with wording found", area)
		}
	}
}
