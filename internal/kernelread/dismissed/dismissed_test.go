// SPDX-License-Identifier: MIT

package dismissed_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/dismissed"
)

const list = dismissed.List("cashflux:rulesuggest:dismissed")

func TestADismissedSuggestionStaysAwayForAWhile(t *testing.T) {
	f := kerneltest.New(t)
	start := f.Now()
	dismiss := func(key string) {
		t.Helper()
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.dismiss", Needs: kernel.EditRecords,
			Plan: func(tx *kernel.Tx) error { return list.Add(tx, key) }}); err != nil {
			t.Fatal(err)
		}
	}
	read := func() dismissed.Times {
		t.Helper()
		times, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (dismissed.Times, error) { return list.Read(r) })
		if err != nil {
			t.Fatal(err)
		}
		return times
	}
	dismiss("milk")
	f.Clock.Set(start.Add(dismissed.Quiet - time.Second))
	dismiss("milk") // a second click does not start the time again
	dismiss("bread")
	if times := read(); times["milk"] != start.Unix() || !times.Away("milk", f.Now()) || times.Away("eggs", f.Now()) {
		t.Errorf("a second before it comes back: %v", times)
	}
	f.Clock.Set(start.Add(dismissed.Quiet))
	if times := read(); times.Away("milk", f.Now()) || !times.Away("bread", f.Now()) {
		t.Errorf("after the time: %v", times)
	}
	dismiss("eggs")
	if times := read(); len(times) != 2 || !times.Away("eggs", f.Now()) || !times.Away("bread", f.Now()) {
		t.Errorf("what may come back is still kept: %v", times)
	}
}

func TestADamagedListDismissesNothing(t *testing.T) {
	f := kerneltest.New(t)
	for _, raw := range []string{"", "null", "[1]", "{not json"} {
		if _, err := f.Do(t.Context(), kernel.Command{Name: "test.damage", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
			if err := kernel.SetValue(tx, kernel.Values, string(list), raw); err != nil {
				return err
			}
			if times, err := list.Read(tx); err != nil || len(times) != 0 {
				t.Errorf("%q: %v, %v", raw, times, err)
			}
			return list.Add(tx, "milk")
		}}); err != nil {
			t.Errorf("%q: %v", raw, err)
		}
	}
}
