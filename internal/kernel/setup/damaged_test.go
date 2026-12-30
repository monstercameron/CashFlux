// SPDX-License-Identifier: MIT

package setup_test

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/notify"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// While something cannot be read, nobody knows whether an amount is recorded. The setup says so instead
// of taking the household for a new one, and changes nothing.
func TestWhatCannotBeReadIsNotTakenForNothing(t *testing.T) {
	for name, at := range map[string][2]string{
		"an account":          {kernel.Accounts.Table(), "a"},
		"a bill":              {kernel.Recurring.Table(), "b"},
		"a person":            {kernel.Members.Table(), "m"},
		"the limits":          {"settingskv", notify.RuleConfigKey()},
		"the retirement plan": {"settingskv", "cashflux:retirement-plan"},
	} {
		t.Run(name, func(t *testing.T) {
			f, area := open(t)
			f.Unreadable("one record is damaged on purpose")
			f.Store.Write(t, at[0], at[1], json.RawMessage(`[]`))
			before := f.Store.Dump()
			if page, err := area.Page(t.Context(), setup.View{}); err == nil {
				t.Errorf("the page is %+v", page)
			}
			if _, err := area.SetCurrency(t.Context(), "EUR", prefs.WeekMonday); err == nil {
				t.Error("the currency was chosen")
			}
			if after := f.Store.Dump(); !reflect.DeepEqual(after, before) {
				t.Errorf("stored is %v, it was %v", after, before)
			}
		})
	}
}

// Another first day of the week is written into the preferences. When those cannot be read, writing
// would lose the others, so nothing is saved, not even the currency.
func TestDamagedPreferencesAreNotWrittenOver(t *testing.T) {
	f, area := open(t)
	f.Unreadable("the preferences are damaged on purpose")
	f.Store.Write(t, "settingskv", prefs.StorageKey, `{"weekStart":`)
	before := f.Store.Dump()
	if _, err := area.SetCurrency(t.Context(), "EUR", prefs.WeekMonday); err == nil {
		t.Error("it was saved")
	}
	if after := f.Store.Dump(); !reflect.DeepEqual(after, before) {
		t.Errorf("stored is %v, it was %v", after, before)
	}
}

// Rent that is charged to a card by mistake would not lower what can be spent, and pay seldom goes to savings.
func TestAnEverydayAccountIsOfferedBeforeSavingsAndCards(t *testing.T) {
	for _, usual := range []string{"", "card"} {
		f, area := open(t)
		kerneltest.Seed(t, f, kernel.Accounts, account("card", "A card", domain.TypeCreditCard), account("savings", "Emergency", domain.TypeSavings),
			account("checking", "Joint", domain.TypeChecking))
		f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", DefaultAccountID: usual})
		page := read(t, area)
		if page.PaidFrom[0].AccountID != "checking" || page.PaidInto[0].AccountID != "checking" {
			t.Errorf("default %q: a bill is paid from %+v and pay goes to %+v", usual, page.PaidFrom, page.PaidInto)
		}
	}
}

// The lowest number has no positive counterpart, so what such a bill costs cannot be shown.
func TestABillThatCannotBeTurnedIsAnError(t *testing.T) {
	f, area := open(t)
	f.Unreadable("the amount is too large on purpose")
	kerneltest.Seed(t, f, kernel.Recurring, item("rent", "Rent", math.MinInt64, 3))
	if page, err := area.Page(t.Context(), setup.View{}); err == nil {
		t.Errorf("the bills are %+v", page.Bills)
	}
}

// The household's default account is offered first, whatever its name and its id are.
func TestTheDefaultAccountIsOfferedFirst(t *testing.T) {
	for _, first := range []string{"1", "2", "3"} {
		f, area := open(t)
		kerneltest.Seed(t, f, kernel.Accounts, account("1", "Wallet", domain.TypeCash), account("2", "Joint", domain.TypeChecking), account("3", "Savings", domain.TypeSavings))
		f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", DefaultAccountID: first})
		page := read(t, area)
		if len(page.PaidInto) != 3 || page.PaidInto[0].AccountID != first || page.PaidFrom[0].AccountID != first {
			t.Errorf("%s is the default, offered are %+v and %+v", first, page.PaidInto, page.PaidFrom)
		}
	}
}
