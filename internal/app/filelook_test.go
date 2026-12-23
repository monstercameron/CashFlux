// SPDX-License-Identifier: MIT

package app

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/theme"
)

func TestAWorkspaceFromAFileBringsOnlyALookThatCanBeUsed(t *testing.T) {
	const photo = `{"kind":"image","value":"data:image/png;base64,iVBORw0KGgo=","name":"Hero"}`
	const away = `{"kind":"image","value":"https://example.com/a.png","name":"Hero"}`
	for value, want := range map[string]string{photo: photo, away: ""} {
		got, err := workspaceFromFile(map[string]string{theme.BannerKey: value}, "")
		if err != nil {
			t.Fatal(err)
		}
		if got[theme.BannerKey] != want {
			t.Errorf("%s became %q", value, got[theme.BannerKey])
		}
	}
}
