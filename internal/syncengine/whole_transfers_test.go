// SPDX-License-Identifier: MIT

package syncengine

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/store"
)

// One device made a transfer from a payment that both have, so long ago that no history has the command any
// more. Whole copies are compared, and the other device still has the payment alone. The payment used to
// come from there and the other side of the transfer from here: money out of nothing.
func TestAnOldTransferStaysWholeWhenWholeCopiesAreCombined(t *testing.T) {
	plain := transfer("out", "checking", "", -10000)
	plain.TransferGroupID = ""
	alone := household(plain)
	made := household(transfer("out", "checking", "savings", -10000), transfer("in", "savings", "checking", 10000))
	changed := household(transfer("out", "checking", "savings", -15000), transfer("in", "savings", "checking", 15000))
	export := func(ds store.Dataset) []byte {
		raw, err := store.Export(ds)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	for name, tc := range map[string]struct {
		local, server store.Dataset
		prefer        MergePreference
		want          map[string]int64
	}{
		"made there, own copy":     {alone, made, PreferLocal, map[string]int64{"out": -10000, "in": 10000}},
		"made there, other copy":   {alone, made, PreferServer, map[string]int64{"out": -10000, "in": 10000}},
		"made here, own copy":      {made, alone, PreferLocal, map[string]int64{"out": -10000, "in": 10000}},
		"made here, other copy":    {made, alone, PreferServer, map[string]int64{"out": -10000, "in": 10000}},
		"changed here, own copy":   {changed, made, PreferLocal, map[string]int64{"out": -15000, "in": 15000}},
		"changed here, other copy": {changed, made, PreferServer, map[string]int64{"out": -10000, "in": 10000}},
	} {
		t.Run(name, func(t *testing.T) {
			raw, _, err := MergeDatasets(export(tc.local), export(tc.server), nil, nil, tc.prefer)
			if err != nil {
				t.Fatal(err)
			}
			ds, err := store.Import(raw)
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range integrity.Run(integrity.Input{Accounts: ds.Accounts, Transactions: ds.Transactions}) {
				t.Errorf("the merged books: %+v", f)
			}
			if got := amountsOf(ds); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}
