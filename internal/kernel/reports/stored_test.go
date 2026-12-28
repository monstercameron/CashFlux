// SPDX-License-Identifier: MIT

package reports_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/reports"
)

func TestChoose(t *testing.T) {
	f, api := household(t)
	ctx, ok := t.Context(), must[kernel.Receipt](t)
	f.Identity.Become(domain.RoleViewer)
	ok(api.Choose(ctx, reports.Time{Kind: reports.Days, From: on(2, 1), To: on(2, 3)}, reports.Nothing))
	p := page(t, api, reports.View{})
	if !p.Span.From.Equal(on(2, 1)) || !p.Span.To.Equal(on(2, 3)) || p.Against != reports.Nothing {
		t.Errorf("the choice of a viewer: %+v against %s", p.Span, p.Against)
	}
	f.Identity.Become(domain.RoleOwner)
	if p := page(t, api, reports.View{}); p.Span.Time != (reports.Time{Kind: reports.Months, Months: 12}) {
		t.Errorf("somebody else chose nothing: %+v", p.Span)
	}
}

func names(views []reports.SavedView) []string {
	var out []string
	for _, view := range views {
		out = append(out, view.ID+" "+view.Name)
	}
	return out
}

func TestSavedViews(t *testing.T) {
	f, api := household(t)
	ctx, ok := t.Context(), must[kernel.Receipt](t)
	view := reports.View{
		Time: reports.Time{Kind: reports.Month, From: on(2, 1)}, Against: reports.Nothing, AccountIDs: []string{"checking", "card"}, BankID: "b1",
		Kind: domain.TypeChecking, MemberIDs: []string{"ann"}, By: reports.ByShop, MostChanged: true,
	}
	ok(api.SaveView(ctx, "v1", " Work ", view))
	ok(api.SaveView(ctx, "v2", "All", reports.View{}))
	p := page(t, api, view)
	if got := names(p.Views); !slices.Equal(got, []string{"v2 All", "v1 Work"}) || p.ActiveViewID != "v1" || !reflect.DeepEqual(p.Views[1].View, view) {
		t.Errorf("views: %q, %s, %+v", got, p.ActiveViewID, p.Views)
	}
	view.AccountIDs, view.By, view.MostChanged = []string{"card", "checking", "card"}, reports.ByTag, false
	if p := page(t, api, view); p.ActiveViewID != "v1" {
		t.Errorf("the same filters in another order: %q", p.ActiveViewID)
	}
	view.BankID = ""
	if p := page(t, api, view); p.ActiveViewID != "" {
		t.Errorf("other filters: %q", p.ActiveViewID)
	}
	if p := page(t, api, reports.View{}); p.ActiveViewID != "v2" {
		t.Errorf("a view without a time is saved with the usual one: %q", p.ActiveViewID)
	}
	ok(api.SaveView(ctx, "v3", "wo\x00rk\n", view))
	if got := names(page(t, api, march).Views); !slices.Equal(got, []string{"v2 All", "v1 work"}) {
		t.Errorf("the same name: %q", got)
	}
	if _, err := api.SaveView(ctx, "v2", "Other", view); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("an id twice: %v", err)
	}
	var invalid *kernel.InvalidError
	for _, name := range []string{" ", "\u200b"} {
		if _, err := api.SaveView(ctx, "v4", name, view); !errors.As(err, &invalid) || invalid.Problems[0].Code != reports.ProblemName {
			t.Errorf("without a name: %v", err)
		}
	}
	f.Identity.Become(domain.RoleViewer)
	if got := page(t, api, march).Views; len(got) != 0 {
		t.Errorf("the views of somebody else: %q", names(got))
	}
	if _, err := api.ForgetView(ctx, "v1"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("forgetting that of somebody else: %v", err)
	}
	f.Identity.Become(domain.RoleOwner)
	ok(api.ForgetView(ctx, "v1"))
	if got := names(page(t, api, march).Views); !slices.Equal(got, []string{"v2 All"}) {
		t.Errorf("after forgetting: %q", got)
	}
}

func TestEarlierTimes(t *testing.T) {
	for raw, want := range map[string]struct {
		time    reports.Time
		against reports.Against
	}{
		`{"preset":"trailing-12"}`:                                                           {reports.Time{Kind: reports.Months, Months: 12}, reports.YearBefore},
		`{"preset":"trailing-6","compare":"prior"}`:                                          {reports.Time{Kind: reports.Months, Months: 6}, reports.TimeBefore},
		`{"preset":"trailing-3","compare":"none"}`:                                           {reports.Time{Kind: reports.Months, Months: 3}, reports.Nothing},
		`{"preset":"ytd","compare":"last-year"}`:                                             {reports.Time{Kind: reports.Year, From: on(1, 1)}, reports.YearBefore},
		`{"preset":"last-year"}`:                                                             {reports.Time{Kind: reports.Year, From: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}, reports.YearBefore},
		`{"preset":"custom","customStart":"2026-01","customEnd":"2026-02"}`:                  {reports.Time{Kind: reports.Days, From: on(1, 1), To: on(2, 28)}, reports.YearBefore},
		`{"preset":"custom","customStart":"2026-05","customEnd":"2026-02","compare":"none"}`: {reports.Time{Kind: reports.Months, Months: 12}, reports.Nothing},
	} {
		f, api := household(t)
		value(t, f, kernel.SettingValues, "cashflux:report-range", raw)
		if p := page(t, api, reports.View{}); p.Span.Time != want.time || p.Against != want.against {
			t.Errorf("%s: %+v against %s", raw, p.Span.Time, p.Against)
		}
	}
}

func TestEarlierViews(t *testing.T) {
	f, api := household(t)
	value(t, f, kernel.Values, "cashflux:saved-reports", `[
		{"id":"a","name":"A","res":"month","from":"2026-02-01T00:00:00Z","to":"2026-02-01T00:00:00Z","scope":{}},
		{"id":"b","name":"B","res":"quarter","from":"2026-01-01T00:00:00Z","to":"2026-01-01T00:00:00Z","scope":{"AccountIDs":["euro"]},"reportRange":{"preset":"trailing-6","compare":"prior"}},
		{"id":"c","name":"C","res":"month","from":"2026-01-01T00:00:00Z","to":"2026-03-01T00:00:00Z","scope":{"AccountIDs":["gone"]},"reportRange":{"preset":"trailing-3","compare":"none"}},
		{"id":"d","name":"D","res":"year","from":"2025-01-01T00:00:00Z","to":"2025-01-01T00:00:00Z","scope":{"Types":["savings"]},"reportRange":{"preset":"ytd"}},
		{"id":"e","name":"E","res":"month","from":"2025-12-01T00:00:00Z","to":"2026-02-01T00:00:00Z","scope":{}}]`)
	value(t, f, kernel.SettingValues, "cashflux:saved-scopes", `{"s":"{\"id\":\"s\",\"name\":\"Scope\",\"scope\":{\"AccountIDs\":[\"card\"]}}"}`)
	year := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	want := []reports.SavedView{
		{ID: "a", Name: "A", View: reports.View{Time: reports.Time{Kind: reports.Month, From: on(2, 1)}}},
		{ID: "b", Name: "B", View: reports.View{Time: reports.Time{Kind: reports.Months, Months: 6}, Against: reports.TimeBefore, AccountIDs: []string{"euro"}}},
		{ID: "c", Name: "C", View: reports.View{Time: reports.Time{Kind: reports.Months, Months: 3}, Against: reports.Nothing, AccountIDs: []string{reports.None}}},
		{ID: "d", Name: "D", View: reports.View{Time: reports.Time{Kind: reports.Year, From: year}, Against: reports.YearBefore, AccountIDs: []string{"euro"}}},
		{ID: "e", Name: "E", View: reports.View{Time: reports.Time{Kind: reports.Days, From: time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC), To: on(2, 28)}}},
		{ID: "s", Name: "Scope", View: reports.View{AccountIDs: []string{"card"}}},
	}
	got := page(t, api, march).Views
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	must[kernel.Receipt](t)(api.ForgetView(t.Context(), "b"))
	if got := names(page(t, api, march).Views); !slices.Equal(got, []string{"a A", "c C", "d D", "e E", "s Scope"}) {
		t.Errorf("after forgetting one: %q", got)
	}
}

func TestCopies(t *testing.T) {
	f, api := household(t)
	if copies := must[[]reports.Copy](t)(api.Copies(t.Context())); copies != nil {
		t.Errorf("none yet: %+v", copies)
	}
	value(t, f, kernel.Values, "cashflux:report-snapshots", `[
		{"id":"1","takenAt":"2026-01-31T10:00:00Z","periodLabel":"Jan 2026","base":"USD","income":500,"expense":700,"categories":[{"label":"Food","amount":700},{"label":"","amount":5}]},
		{"id":"2","takenAt":"2026-02-28T10:00:00Z","periodLabel":"Feb 2026","scopeLabel":"Ann","base":"EUR","income":9,"expense":2,"payees":[{"label":"Mart","amount":2}]}]`)
	copies := must[[]reports.Copy](t)(api.Copies(t.Context()))
	if len(copies) != 2 || copies[0].Name != "Feb 2026 · Ann" || copies[0].Left.Amount != 7 || copies[0].Left.Currency != "EUR" ||
		copies[1].Left != usd(-200) || text(copies[1].Categories) != "Food 7.00\n<none> 0.05\n" || copies[0].Shops[0].Name != "Mart" {
		t.Errorf("copies: %+v", copies)
	}
	kerneltest.Seed(t, f, kernel.Transactions, paid("feb-food", on(2, 10), -1, "food"), paid("older", on(1, 20), -99900, "food"))
	if again := must[[]reports.Copy](t)(api.Copies(t.Context())); !reflect.DeepEqual(again, copies) {
		t.Errorf("another past changes a copy: %+v", again)
	}
	if n := page(t, api, march).Copies; n != 2 {
		t.Errorf("the page counts %d", n)
	}
	must[kernel.Receipt](t)(api.RemoveCopy(t.Context(), "1"))
	if _, err := api.RemoveCopy(t.Context(), "1"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("again: %v", err)
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.RemoveCopy(t.Context(), "2"); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer: %v", err)
	}
	if copies := must[[]reports.Copy](t)(api.Copies(t.Context())); len(copies) != 1 || copies[0].ID != "2" {
		t.Errorf("left: %+v", copies)
	}
}

func TestDamagedValuesCloseNoPage(t *testing.T) {
	ctx := t.Context()
	for key, space := range map[string]kernel.Keyspace{
		"cashflux:reports": kernel.Values, "cashflux:saved-reports": kernel.Values, "cashflux:report-snapshots": kernel.Values,
		"cashflux:report-range": kernel.SettingValues, "cashflux:saved-scopes": kernel.SettingValues, "cashflux:review-resolutions": kernel.SettingValues,
	} {
		f, api := household(t)
		value(t, f, space, key, "{broken")
		if page, err := api.Page(ctx, march); err != nil || len(page.Views) != 0 {
			t.Errorf("%s: %+v, %v", key, page.Views, err)
		}
	}
	for _, key := range []string{"cashflux:taxes", "cashflux:tax-plan"} {
		f, api := household(t)
		value(t, f, kernel.SettingValues, key, "{broken")
		tax, err := api.Tax(ctx, 0)
		if err != nil {
			t.Errorf("%s: %v", key, err)
		}
		// What was entered for the taxes is more than an arrangement, so nothing is written over it.
		if _, err := api.EditTax(ctx, reports.TaxEdit{TaxDraft: reports.TaxDraft{Year: 2026}, Stamp: tax.Stamp}); err == nil {
			t.Errorf("%s: no error when editing", key)
		}
	}
	f, api := household(t)
	value(t, f, kernel.Values, "cashflux:reports", `{"member-owner":{"time":{"kind":"days","from":"soon"},"views":[{"id":"v","name":"V","time":{"to":"later"}}]}}`)
	if page, err := api.Page(ctx, reports.View{}); err != nil || page.Span.From.IsZero() || len(page.Views) != 0 {
		t.Errorf("days that are none: %+v, %v", page.Span, err)
	}
	value(t, f, kernel.Values, "cashflux:reports", "{broken")
	value(t, f, kernel.Values, "cashflux:report-snapshots", "{broken")
	if _, err := api.RemoveCopy(ctx, "1"); err == nil {
		t.Error("a copy was removed from a list that nobody can read")
	}
	if _, err := api.ForgetView(ctx, "v"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("a view was forgotten that nobody can read: %v", err)
	}
	// Whoever arranges the reports anew has them that way, and an Undo brings the old text back.
	before := f.Store.Dump()
	receipt := must[kernel.Receipt](t)(api.SaveView(ctx, "v", "V", march))
	if page := must[reports.Page](t)(api.Page(ctx, march)); len(page.Views) != 1 {
		t.Errorf("after saving: %+v", page.Views)
	}
	if receipt.EntryID != "" {
		must[kernel.Receipt](t)(f.Undo(ctx, receipt))
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Error("the undo does not bring the text back")
		}
	}
}

// A day that could not be read again would leave Reports closed for good.
func TestADayThatCannotBeReadAgainIsRefused(t *testing.T) {
	_, api := household(t)
	far := time.Date(12026, time.March, 1, 0, 0, 0, 0, time.UTC)
	for _, days := range []reports.Time{{Kind: reports.Days, From: far, To: far}, {Kind: reports.Days, From: on(3, 1), To: far}} {
		_, chosen := api.Choose(t.Context(), days, reports.Nothing)
		_, saved := api.SaveView(t.Context(), "v", "Far away", reports.View{Time: days})
		for _, err := range []error{chosen, saved} {
			var invalid *kernel.InvalidError
			if !errors.As(err, &invalid) || invalid.Problems[0].Code != kernel.ProblemDay {
				t.Errorf("got %v, want %s", err, kernel.ProblemDay)
			}
		}
	}
	page(t, api, reports.View{})
}
