// SPDX-License-Identifier: MIT

package i18n

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// The codes a kernel area reports are copy keys. One without wording would show up raw on a page.
func TestKernelCodesHaveWording(t *testing.T) {
	code := regexp.MustCompile(`"([a-z]+\.(?:problem|notice)\.[a-zA-Z]+)"`)
	for _, area := range []string{"budgets", "household", "investments"} {
		files, err := filepath.Glob("../kernel/" + area + "/*.go")
		if err != nil || len(files) == 0 {
			t.Fatalf("no files of area %s: %v", area, err)
		}
		found := 0
		for _, file := range files {
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, match := range code.FindAllSubmatch(source, -1) {
				found++
				if _, ok := english[string(match[1])]; !ok {
					t.Errorf("%s has no wording (used in %s)", match[1], file)
				}
			}
		}
		if found == 0 {
			t.Errorf("area %s: no codes found", area)
		}
	}
}
