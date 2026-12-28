// SPDX-License-Identifier: MIT

package apphost

import (
	"os"
	"regexp"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kerneltext"
)

// Problems were shown as raw messages of the program (#635).
func TestEveryProblemHasWording(t *testing.T) {
	for _, file := range []string{"../studio/api.go", "../workflows/api.go", "../settings/look.go", "../pages/api.go"} {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		codes := regexp.MustCompile(`= "(\w+\.problem\.\w+)"`).FindAllSubmatch(source, -1)
		if len(codes) < 5 {
			t.Errorf("%s: only %d problems found", file, len(codes))
		}
		for _, code := range codes {
			if key := string(code[1]); kerneltext.Say(key) == key {
				t.Errorf("%s has no wording", key)
			}
		}
	}
}
