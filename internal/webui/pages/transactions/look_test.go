// SPDX-License-Identifier: MIT

package transactions

import (
	"net/url"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// TestLookReadsTheWordsOnce compares what a look keeps with what its words say.
func TestLookReadsTheWordsOnce(t *testing.T) {
	for _, address := range []string{"", "by=shop", "by=amount", "by=amount&sort=payee", "by=nonsense", "sort=-amount", "sort=day", "sort=-nonsense", "sort=-",
		"by=category&sort=-day", "view=calendar&by=account", "review=waiting&sort=-payee", "month=2026-03&account=a,b&sort=category&page=3"} {
		for _, wide := range []bool{false, true} {
			words, err := url.ParseQuery(address)
			if err != nil {
				t.Fatal(err)
			}
			got := newLook(words, wide)
			by, down := sortIn(got.values())
			if got.by != known(orders, got.values().Get(byKey)) || got.sort != by || got.down != down {
				t.Errorf("%q: by %q, sort %q %v", address, got.by, got.sort, got.down)
			}
			paged := got.layout == listing && (got.by == transactions.ByDay || got.by == transactions.ByAmount)
			if got.paged() != paged || got.flat() != (paged && (wide || by != "")) || got.table() != (paged && wide) {
				t.Errorf("%q wide %v: paged %v, flat %v, table %v", address, wide, got.paged(), got.flat(), got.table())
			}
			if same := newLook(words, wide); same != got {
				t.Errorf("%q: two looks of one address differ", address)
			}
			view := got.view()
			if view.By != got.by || view.Table && (view.Sort != by || view.Down != down) {
				t.Errorf("%q: the kernel is asked for %q %q %v", address, view.By, view.Sort, view.Down)
			}
		}
	}
}
