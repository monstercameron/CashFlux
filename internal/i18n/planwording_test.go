// SPDX-License-Identifier: MIT

package i18n

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// As TestKernelCodesHaveWording, for the areas that plan money.
func TestCodesOfPlanningAreasHaveWording(t *testing.T) {
	code := regexp.MustCompile(`"([a-z]+\.(?:problem|notice)\.[a-zA-Z]+)"`)
	for _, area := range []string{"goals"} {
		files, err := filepath.Glob("../kernel/" + area + "/api.go")
		if err != nil || len(files) != 1 {
			t.Fatalf("no API of area %s: %v", area, err)
		}
		source, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		found := code.FindAllSubmatch(source, -1)
		if len(found) == 0 {
			t.Errorf("area %s: no codes found", area)
		}
		for _, match := range found {
			if _, ok := english[string(match[1])]; !ok {
				t.Errorf("%s has no wording", match[1])
			}
		}
	}
}
