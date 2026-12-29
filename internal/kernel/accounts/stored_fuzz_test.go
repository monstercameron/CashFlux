// SPDX-License-Identifier: MIT

package accounts_test

import (
	"reflect"
	"testing"
	"unicode/utf8"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// FuzzSavedValues puts any text where the page has what somebody left half done, and how the list is drawn. The page
// and the match open all the same, the next statement is kept as it is typed, and starting over takes back what was
// booked. The
// preferences are other: they say which two accounts a transfer of its own is between, so that one never guesses.
func FuzzSavedValues(f *testing.F) {
	for _, text := range []string{
		"", "|", "||", "12.00|2026-03-04", "1e9|2026-02-31", "99999999999999999999|0001-01-01", "92233720368547758.07|9999-12-31", "$5|yesterday",
		`5|2026-03-04|{"ticked":["coffee","gone",""],"booked":["first"]}`, `5|2026-03-04|{"booked":["first","first"]}`, `5|2026-03-04|{"booked":["coffee","arrived","gone",""]}`, `5|2026-03-04|{"ticked":7}`, `5|2026-03-04|{`, "[", "[]", "null",
		`[{"since":"9999-12-31T23:59:59.999999999Z","draft":"5|"}]`, "group", "true", "\u202e", `{"roundUpFromAccountId":7}`,
	} {
		f.Add(text)
	}
	f.Fuzz(func(t *testing.T, text string) {
		if !utf8.ValidString(text) {
			return // nothing else is in the storage
		}
		store, api := busy(t)
		store.Store.Write(t, kernel.Values.Table(), reconcile.DraftKey("savings"), text)
		for _, key := range []string{"cashflux:accounts-grouping", domain.AccountGroupCollapsedKey("daily"), kernelread.LanguageKey} {
			store.Store.Write(t, kernel.SettingValues.Table(), key, text)
		}
		if _, err := api.Page(t.Context(), accounts.View{}); err != nil {
			t.Fatalf("the page does not open: %v", err)
		}
		opened, err := api.Reconciliation(t.Context(), "savings", nil)
		if err != nil {
			t.Fatalf("the match does not open: %v", err)
		}
		want := statement(700_00, 4)
		if _, err := api.KeepStatement(t.Context(), "savings", want); err != nil {
			t.Fatalf("the next statement is not kept: %v", err)
		}
		if got, err := api.Reconciliation(t.Context(), "savings", nil); err != nil || got.Statement.Balance == nil || *got.Statement.Balance != *want.Balance || !got.Statement.Day.Equal(want.Day) {
			t.Fatalf("kept %+v, want %+v: %v", got.Statement, want, err)
		}
		if _, err := api.CancelReconciliation(t.Context(), "savings", nil, opened.BookedIDs); err != nil {
			t.Fatalf("starting over does not take back %q: %v", opened.BookedIDs, err)
		}
		store.Store.Write(t, kernel.SettingValues.Table(), prefs.StorageKey, text)
		before := store.Store.Dump()
		if receipt, err := api.RunMonthlyRoundUp(t.Context(), "Change"); err == nil && receipt.Changed() {
			t.Fatalf("money was moved by %q", text)
		}
		if !reflect.DeepEqual(before, store.Store.Dump()) {
			t.Fatalf("something was saved with the preferences %q", text)
		}
	})
}
