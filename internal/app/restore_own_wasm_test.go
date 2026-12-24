// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"encoding/json"
	"strings"
	"syscall/js"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backup"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/store"
)

// A backup leads to no server. Each workspace keeps the connection that it has here, and one that is new
// here has none.
func TestARestoreKeepsTheConnectionOfThePage(t *testing.T) {
	isolateDurableGlobals(t)
	solp22Journal(t)
	connected := func(code string) string {
		ds := store.EmptyDataset()
		ds.SettingsKV = map[string]string{prefsKey: `{"serverUrl":"https://money.example.test","serverToken":"` + code + `"}`}
		data, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	bundle, _ := json.Marshal(map[string]string{datasetStoreKey: connected("code-of-other")})
	here := loadRegistry().Add("other", "Other").SetActive("solp22-workspace")
	registry, _ := json.Marshal(here)
	solp22Batch(t, map[string]string{workspacesKey: string(registry), wsBlobKey("other"): string(bundle)}, nil)
	t.Cleanup(func() {
		solp22Batch(t, map[string]string{wsBlobKey("other"): "", wsBlobKey("new"): "", prefsKey: ""}, nil)
	})
	solp22Batch(t, map[string]string{prefsKey: `{"serverUrl":"https://money.example.test","serverToken":"code-of-page","weekStart":"sunday"}`}, nil)
	if err := appstate.Default.SetSettingKV(prefsKey, `{"serverUrl":"https://money.example.test","serverToken":"code-of-open"}`); err != nil {
		t.Fatal(err)
	}

	old, reloads := js.Global().Get("location"), make(chan struct{}, 8)
	reload := js.FuncOf(func(js.Value, []js.Value) any {
		reloads <- struct{}{}
		return nil
	})
	location := js.Global().Get("Object").New()
	location.Set("reload", reload)
	js.Global().Set("location", location)
	t.Cleanup(func() { js.Global().Set("location", old); reload.Release() })

	inFile, _ := json.Marshal(here.Add("new", "New").SetActive("solp22-workspace"))
	applyBackup(backup.Envelope{
		Datasets: []string{connected("code-in-file"), connected("code-in-file"), connected("code-in-file")}, WorkspaceRegistry: string(inFile),
		Appearance: backup.Appearance{Prefs: `{"serverUrl":"https://file.example.test","serverToken":"code-in-file","weekStart":"monday"}`},
	})
	select {
	case <-reloads:
	case <-time.After(30 * time.Second):
		t.Fatal("the page was not reloaded")
	}
	browserstore.Barrier()
	open, _, err := materializeLocalDataset()
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ saved, code string }{
		"open": {string(open), "code-of-open"}, "other": {loadBlob("other")[datasetStoreKey], "code-of-other"}, "new": {loadBlob("new")[datasetStoreKey], ""},
	} {
		if c.saved == "" || strings.Contains(c.saved, "code-in-file") || !strings.Contains(c.saved, c.code) || c.code == "" && strings.Contains(c.saved, "serverToken") {
			t.Errorf("%s: %s", name, c.saved)
		}
	}
	// The page reads these before the household is open.
	page := lsGet(prefsKey)
	for _, want := range []string{"code-of-page", "https://money.example.test", "monday"} {
		if !strings.Contains(page, want) {
			t.Errorf("the preferences of the page have no %q: %s", want, page)
		}
	}
	if strings.Contains(page, "file") {
		t.Errorf("the preferences of the page have the connection of the file: %s", page)
	}
}
