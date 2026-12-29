// SPDX-License-Identifier: MIT

package device

import (
	"context"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Erase is that of settings.Files.
func (d *Device) Erase(ctx context.Context, name string) (settings.Erased, error) {
	books, err := ask(d, d.books)
	if err != nil {
		return settings.Erased{}, err
	}
	if open, _ := books.Active(); !sameName(open.Name, name) {
		return settings.Erased{}, invalid("name", settings.ProblemOtherName)
	}
	sync, err := d.syncStatus(ctx)
	if err != nil {
		return settings.Erased{}, err
	}
	var kept []string
	if remembers, ok := d.Sync.(Remembers); ok {
		if kept, err = remembers.Kept(); err != nil { // signing out forgets which households it had
			return settings.Erased{}, err
		}
	}
	if sync.Account != "" {
		if _, err := d.SignOut(ctx); err != nil {
			return settings.Erased{}, fmt.Errorf("sign out: %w", err)
		}
	}
	if err := d.do(ctx, "erase", func() error { return d.erase(kept) }); err != nil {
		return settings.Erased{}, err
	}
	out := settings.Erased{Leave: "/"}
	if d.options.Leave != nil {
		out.Leave, err = d.options.Leave(ctx)
	}
	return out, err
}

// Remembers is a Sync that names what it keeps in the Drawer, so that Erase deletes it in the same step.
type Remembers interface{ Kept() ([]string, error) }

// erase deletes all values, and kept of sync, and empties the open workspace.
func (d *Device) erase(kept []string) error {
	books, err := d.books()
	if err != nil {
		return err
	}
	copies, err := d.copies()
	if err != nil {
		return err
	}
	gone := map[string]string{
		booksKey: "", copiesKey: "", stateKey: "", datasetKey: "",
		activeIdentityKey: "", memberPINsKey: "", keyRecord: "",
	}
	for _, book := range books.Workspaces {
		gone[bookPrefix+book.ID] = ""
	}
	for _, each := range copies {
		gone[copyPrefix+each.ID] = ""
	}
	for _, name := range kept {
		gone[name] = ""
	}
	if err := d.save(gone); err != nil {
		return err
	}
	clear(d.handed)
	d.typed, d.typedSince = nil, time.Time{}
	d.typedJev, d.typedJevSince = nil, time.Time{}
	if err := d.app.Store().Load(store.EmptyDataset()); err != nil {
		return fmt.Errorf("empty the household: %w", err)
	}
	return d.turn()
}
