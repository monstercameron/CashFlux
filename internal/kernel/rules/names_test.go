// SPDX-License-Identifier: MIT

package rules_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
)

func TestNames(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.PayeeAliases, domain.PayeeAlias{ID: "u", RawPayee: "UBER", Display: "Uber rides"}, domain.PayeeAlias{ID: "b", RawPayee: "Bean", Display: "Blue Bean"})
	got := must[rules.Names](t)(api.Names(t.Context(), ""))
	// "correction" in household(t) has an empty Payee and Desc "Uber", so it counts with the 5 Uber payees.
	want := []rules.NameRow{{ID: "b", Raw: "Bean", Shown: "Blue Bean", Transactions: 1}, {ID: "u", Raw: "UBER", Shown: "Uber rides", Transactions: 6}}
	if !reflect.DeepEqual(got.Names, want) || !got.CanEdit || got.Count != 2 {
		t.Errorf("got %+v", got)
	}
	for search, id := range map[string]string{" blue ": "b", "uber": "u"} {
		if got := must[rules.Names](t)(api.Names(t.Context(), search)); got.Matching != 1 || got.Count != 2 || got.Names[0].ID != id {
			t.Errorf("%q: got %+v", search, got)
		}
	}
	form := must[rules.NameDetails](t)(api.Name(t.Context(), ""))
	if len(form.Merchants) != 2 || form.Draft != (rules.NameDraft{}) {
		t.Errorf("offers %+v, want only merchants without a name", form.Merchants)
	}
}

func TestSaveName(t *testing.T) {
	f, api := household(t)
	draft := rules.NameDraft{ID: "n", Raw: " bean ", Shown: " Blue Bean "}
	if n := must[int](t)(api.TryName(t.Context(), draft)); n != 1 {
		t.Errorf("changes %d", n)
	}
	must[kernel.Receipt](t)(api.SaveName(t.Context(), draft))
	f.Clock.Set(kerneltest.Now.Add(time.Minute))
	if again := must[kernel.Receipt](t)(api.SaveName(t.Context(), draft)); again.Changed() {
		t.Error("a repeated submit changed something")
	}
	if payee := stored(t, f, "bean").Payee; payee != "Bean" {
		t.Errorf("the transaction says %q now", payee)
	}

	open := must[rules.NameDetails](t)(api.Name(t.Context(), "n")).Draft
	for _, shown := range []string{"blue bean", "Bean & Co", "Bean & Co"} {
		d := must[rules.NameDetails](t)(api.Name(t.Context(), "n")).Draft
		d.Shown, d.Raw = shown, "something else"
		must[kernel.Receipt](t)(api.SaveName(t.Context(), d))
	}
	got := must[rules.NameDetails](t)(api.Name(t.Context(), "n"))
	if want := []rules.EarlierName{{Name: "blue bean", Until: today}}; got.Draft.Raw != "bean" || got.Draft.Shown != "Bean & Co" || !reflect.DeepEqual(got.Earlier, want) {
		t.Errorf("got %+v", got)
	}
	if n := must[int](t)(api.TryName(t.Context(), got.Draft)); n != 0 {
		t.Errorf("the same name changes %d", n)
	}
	open.Shown = "Late"
	if _, err := api.SaveName(t.Context(), open); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an outdated form was saved: %v", err)
	}
	got.Draft.Shown = " "
	if _, err := api.SaveName(t.Context(), got.Draft); !slices.Equal(codes(err), []string{rules.ProblemShown}) {
		t.Errorf("got %v", err)
	}
	if _, err := api.SaveName(t.Context(), rules.NameDraft{ID: "m"}); !slices.Equal(codes(err), []string{rules.ProblemShown, rules.ProblemRaw}) {
		t.Errorf("got %v", err)
	}
	if _, err := api.SaveName(t.Context(), rules.NameDraft{ID: "m", Raw: "BEAN", Shown: "x"}); !slices.Equal(codes(err), []string{rules.ProblemNameTaken}) {
		t.Errorf("got %v", err)
	}
	must[kernel.Receipt](t)(api.RemoveName(t.Context(), "n"))
	_, err := api.RemoveName(t.Context(), "n")
	_, errName := api.Name(t.Context(), "n")
	if !errors.Is(err, kernel.ErrNotFound) || !errors.Is(errName, kernel.ErrNotFound) {
		t.Errorf("got %v and %v", err, errName)
	}
}

func TestNamesDescriptionOnlyAndPayeePrecedence(t *testing.T) {
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "bank", Name: "Checking", Currency: "USD"})
	api := rules.New(f.Kernel)
	kerneltest.Seed(t, f, kernel.Transactions,
		domain.Transaction{ID: "d1", AccountID: "bank", Date: today, Payee: "", Desc: "CARD 123 CAFE", Amount: *usd(-1000)},
		domain.Transaction{ID: "d2", AccountID: "bank", Date: today, Payee: "   ", Desc: "card 123 cafe", Amount: *usd(-1500)},
		domain.Transaction{ID: "p1", AccountID: "bank", Date: today, Payee: "Corner Bakery", Desc: "CARD 123 CAFE", Amount: *usd(-2000)},
		domain.Transaction{ID: "p2", AccountID: "bank", Date: today, Payee: "Market", Desc: "MKT 99", Amount: *usd(-3000)},
	)

	// New-name form offers both description-only and payee-based merchants (Payee wins over Desc).
	form := must[rules.NameDetails](t)(api.Name(t.Context(), ""))
	gotMerchants := make([]string, len(form.Merchants))
	for i, m := range form.Merchants {
		gotMerchants[i] = m.Name
	}
	// h.transactions sorts ties by ID descending, so d2 ("card 123 cafe") is seen before d1.
	wantMerchants := []string{"card 123 cafe", "Corner Bakery", "Market"}
	if !slices.Equal(gotMerchants, wantMerchants) {
		t.Fatalf("merchants = %v, want %v", gotMerchants, wantMerchants)
	}

	// Preview counts only the two description-only transactions; p1 has a non-empty Payee.
	draft := rules.NameDraft{ID: "cafe", Raw: "CARD 123 CAFE", Shown: "Corner Cafe"}
	if n := must[int](t)(api.TryName(t.Context(), draft)); n != 2 {
		t.Fatalf("TryName(new description-only) = %d, want 2", n)
	}
	if n := must[int](t)(api.TryName(t.Context(), rules.NameDraft{ID: "mkt", Raw: "Market", Shown: "City Market"})); n != 1 {
		t.Fatalf("TryName(matching payee) = %d, want 1", n)
	}

	// Save alias and verify Names counts match the two description-only rows.
	must[kernel.Receipt](t)(api.SaveName(t.Context(), draft))
	list := must[rules.Names](t)(api.Names(t.Context(), "cafe"))
	wantList := []rules.NameRow{{ID: "cafe", Raw: "CARD 123 CAFE", Shown: "Corner Cafe", Transactions: 2}}
	if !reflect.DeepEqual(list.Names, wantList) {
		t.Fatalf("Names = %+v, want %+v", list.Names, wantList)
	}

	// Existing alias: same name changes 0; renaming changes both and records history.
	loaded := must[rules.NameDetails](t)(api.Name(t.Context(), "cafe"))
	if n := must[int](t)(api.TryName(t.Context(), loaded.Draft)); n != 0 {
		t.Fatalf("TryName(unchanged alias) = %d, want 0", n)
	}
	loaded.Draft.Shown = "Harbor Cafe"
	if n := must[int](t)(api.TryName(t.Context(), loaded.Draft)); n != 2 {
		t.Fatalf("TryName(renamed alias) = %d, want 2", n)
	}
	must[kernel.Receipt](t)(api.SaveName(t.Context(), loaded.Draft))
	updated := must[rules.NameDetails](t)(api.Name(t.Context(), "cafe"))
	if updated.Draft.Shown != "Harbor Cafe" || len(updated.Earlier) != 1 || updated.Earlier[0].Name != "Corner Cafe" {
		t.Fatalf("updated alias = %+v, want Shown=Harbor Cafe with Earlier=[Corner Cafe]", updated)
	}
}
