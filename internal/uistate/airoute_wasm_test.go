// SPDX-License-Identifier: MIT

//go:build js && wasm

package uistate

import (
	"io"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
)

func TestTheAIRouteIsTheOneInSettings(t *testing.T) {
	prior := appstate.Default
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	appstate.Default = app
	invalidatePrefsCache()
	t.Cleanup(func() {
		appstate.Default = prior
		invalidatePrefsCache()
		_ = app.Store().Close()
	})
	settings := app.Settings()
	settings.OpenAIBaseURL = "http://localhost:11434/v1"
	if err := app.PutSettings(settings); err != nil {
		t.Fatal(err)
	}
	for _, off := range []bool{true, false} {
		p := LoadPrefs()
		p.AIDisabled = off
		if err := PersistPrefs(p); err != nil {
			t.Fatal(err)
		}
		if r := aiRoute(); r.Off != off || r.Address != "http://localhost:11434/v1" {
			t.Errorf("off %v: the route is %+v", off, r)
		}
	}
}
