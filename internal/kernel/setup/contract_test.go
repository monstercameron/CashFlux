// SPDX-License-Identifier: MIT

package setup_test

import (
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

func TestEmptyHouseholdSetCurrencyAndStartOwn(t *testing.T) {
	f, area := open(t)
	ctx := t.Context()

	p := read(t, area)
	if !p.CanEdit || p.Sample || p.CurrencyFixed || p.Next != setup.Currency || len(p.People) != 0 || p.Unnamed != "" || len(p.PaidInto) != 0 || len(p.PaidFrom) != 0 {
		t.Errorf("empty page: %+v", p)
	}
	before := f.Store.Dump()
	rec, err := area.SetCurrency(ctx, "EUR", prefs.WeekMonday)
	if err != nil || !rec.Changed() {
		t.Fatalf("SetCurrency on empty: %+v, %v", rec, err)
	}
	if _, err := f.Undo(ctx, rec); err != nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Errorf("SetCurrency undo on empty: %v, left %v", err, f.Store.Dump())
	}
	_, err = area.StartOwn(ctx, "")
	problem(t, err, "", setup.ProblemNoSample)
}

func TestStartOwnReportsDamagedRecord(t *testing.T) {
	f, area := open(t)
	f.Unreadable("settings damaged on purpose")
	f.Store.Write(t, "settings", "app", 7)
	before := f.Store.Dump()
	if _, err := area.StartOwn(t.Context(), ""); err == nil || !reflect.DeepEqual(f.Store.Dump(), before) {
		t.Errorf("StartOwn with damaged settings: %v", err)
	}
}
