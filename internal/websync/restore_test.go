// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Somebody puts the household back as it was, from a file or from the copy that the device kept, while it is
// open or while another workspace is. The other device then shows the same, and keeps what it had before.
func TestAHouseholdThatWasPutBackReachesTheOtherDevice(t *testing.T) {
	const entered = "entered later"
	for name, tc := range map[string]struct{ copied, closed bool }{
		"a file": {}, "a file, the household is not open": {closed: true},
		"a copy": {copied: true}, "a copy, the household is not open": {copied: true, closed: true},
	} {
		homeStory(t, name, 2, func(r *homeRun) {
			t, a, b := r.t, r.devs[0], r.devs[1]
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			has := func(ds store.Dataset) bool {
				return slices.ContainsFunc(ds.Transactions, func(x domain.Transaction) bool { return x.ID == entered })
			}
			file, err := b.dev.Backup(r.ctx, "")
			must(err)
			kept, err := b.dev.KeepCopy(r.ctx, settings.CopyDebts)
			must(err)
			r.must(1, entered, homeBuy(entered, "chk", "USD", "c0", 11_00, r.first))
			r.meet()
			if !has(a.data()) {
				t.Fatal("the other device never had the payment")
			}
			books, err := b.dev.Books(r.ctx)
			must(err)
			if tc.closed {
				must(b.dev.AddBook(r.ctx, "boat", "Boat"))
			}
			if tc.copied {
				_, err = b.dev.GoBack(r.ctx, kept.ID)
				must(err)
			} else {
				in, err := b.dev.Read(r.ctx, "backup.json", file.Data, "")
				must(err)
				_, err = b.dev.Accept(r.ctx, in.ID)
				must(err)
			}
			if tc.closed {
				must(b.dev.OpenBook(r.ctx, books.List[0].ID))
			}
			r.meet()
			if has(a.data()) || has(b.data()) {
				t.Errorf("the payment is still there: on the other device %v, on the one that went back %v", has(a.data()), has(b.data()))
			}
			safety, err := a.dev.Safety(r.ctx)
			must(err)
			if !slices.ContainsFunc(safety.Copies, func(c settings.Copy) bool {
				file, err := a.dev.CopyFile(r.ctx, c.ID)
				must(err)
				ds, err := store.Import(file.Data)
				must(err)
				return has(ds)
			}) {
				t.Errorf("the other device kept no copy with the payment: %+v", safety.Copies)
			}
		})
	}
}
