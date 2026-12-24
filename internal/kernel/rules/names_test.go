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
	want := []rules.NameRow{{ID: "b", Raw: "Bean", Shown: "Blue Bean", Transactions: 1}, {ID: "u", Raw: "UBER", Shown: "Uber rides", Transactions: 5}}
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
