// SPDX-License-Identifier: MIT

package apppages

import "testing"

func TestEveryPageStandsOnce(t *testing.T) {
	ids, paths := map[string]bool{}, map[string]bool{}
	for _, group := range Groups() {
		for _, page := range group.Pages {
			if ids[page.ID] || paths[page.Path] || Path(page.ID) != page.Path {
				t.Errorf("%+v is there twice or cannot be found", page)
			}
			ids[page.ID], paths[page.Path] = true, true
		}
	}
	if Path("none") != "" || Path("dashboard") != "/" {
		t.Error("paths are wrong")
	}
	Groups()[0].Pages[0].Path = "/elsewhere"
	if Path("dashboard") != "/" {
		t.Error("a caller can change the list")
	}
}
