// SPDX-License-Identifier: MIT

package kernelread_test

import (
	"errors"
	"testing"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

func TestSettled(t *testing.T) {
	f := kerneltest.New(t)
	f.Store.Write(t, "appkv", bills.PaidKey, `{"recurring:rent|2026-03-01":1,"card|2026-03-20":1}`)
	f.Store.Write(t, "appkv", bills.BookedKey("gym", day(5)), "1")
	kerneltest.Seed(t, f, kernel.TxnLinks,
		domain.TxnLink{ID: "match", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"t"}, RecurringID: "power", OccurrenceDate: day(9)},
		domain.TxnLink{ID: "order", Kind: domain.TxnLinkOrderGroup, TxnIDs: []string{"t", "u"}})
	got := read(t, f, func(r kernel.Reader) (map[string]bool, error) {
		settled, err := kernelread.Settled(r)
		if err != nil {
			return nil, err
		}
		out := map[string]bool{}
		for id, due := range map[string]int{"recurring:rent": 1, "card": 20, "recurring:gym": 5, "recurring:power": 9, "loan": 20, "recurring:water": 1, "rent": 1} {
			if out[id], err = settled(id, day(due)); err != nil {
				return nil, err
			}
			if later, err := settled(id, day(due+1)); later || err != nil {
				t.Errorf("%s: the next day is settled too (%v)", id, err)
			}
		}
		return out, nil
	})
	for id, settled := range got {
		if want := id == "recurring:rent" || id == "card" || id == "recurring:gym" || id == "recurring:power"; settled != want {
			t.Errorf("%s: settled is %t", id, settled)
		}
	}
	// Pages open as if nothing was marked, and the app names the list. A command must not pay by that guess.
	f.Unreadable("a damaged list is not the same as nothing paid")
	f.Store.Write(t, "appkv", bills.PaidKey, "{")
	if _, err := kernel.Query(t.Context(), f.Kernel, kernelread.Settled); err != nil {
		t.Errorf("a damaged list closes a page: %v", err)
	}
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.pay", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		_, err := kernelread.Settled(tx)
		return err
	}}); !errors.Is(err, kernel.ErrInvalid) {
		t.Errorf("a command took a damaged list for nothing paid: %v", err)
	}
}
