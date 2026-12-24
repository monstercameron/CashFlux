// SPDX-License-Identifier: MIT

//go:build js && wasm

// Command goback puts the households of this browser back as they were before a newer version of CashFlux
// saved them, with saved.GoBack. No person uses it: both-apps.mjs opens it to try the way back on what the
// new app really left, and then lets the current app open the result. It has to be built with the form of
// the current app (store.SchemaVersion). The page's title says how it went.
package main

import (
	"context"
	"fmt"
	"syscall/js"

	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/saved"
)

func main() {
	said := "went back"
	if err := goBack(context.Background()); err != nil {
		said = "failed: " + err.Error()
	}
	js.Global().Get("document").Set("title", said)
}

func goBack(ctx context.Context) error {
	browserstore.Init()
	var disk browserdisk.Disk
	names := []string{saved.WorkspacesKey, saved.DatasetKey, saved.GenerationKey, saved.HeadKey, saved.OwnerKey, saved.BackupKey}
	now, err := disk.Read(ctx, names, []string{saved.RecordPrefix, saved.ParkedPrefix, saved.BeforePrefix})
	if err != nil {
		return fmt.Errorf("read the device: %w", err)
	}
	for name, err := range now.Errors {
		return fmt.Errorf("read %s: %w", name, err)
	}
	values, err := saved.GoBack(now.Values, id.New(), id.New())
	if err != nil {
		return err
	}
	return disk.Write(ctx, values, now.Values)
}
