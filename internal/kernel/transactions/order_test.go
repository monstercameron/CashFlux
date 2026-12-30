// SPDX-License-Identifier: MIT

package transactions_test

import (
	"cmp"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// table asks for one list with every match of all days.
func table(by transactions.Sort, down bool) transactions.View {
	return transactions.View{Time: allDays, Table: true, Sort: by, Down: down, Limit: 1000}
}

func TestTableInTheUsualOrder(t *testing.T) {
	_, api := household(t)
	p := page(t, api, table(transactions.SortUsual, false))
	same(t, "one list", []any{len(p.Groups), p.Groups[0].ID, p.Left}, []any{1, transactions.GroupAll, 0})
	rows := p.Groups[0].Rows
	filed := slices.IndexFunc(rows, func(r transactions.Row) bool { return !r.NoCategory })
	if filed <= 0 {
		t.Fatalf("the first payment with a category is in place %d", filed)
	}
	for i, r := range rows {
		same(t, r.ID+" needs a category", r.NoCategory, i < filed)
		if i != 0 && i != filed && r.Day.After(rows[i-1].Day) {
			t.Errorf("%s is newer than %s above it", r.ID, rows[i-1].ID)
		}
	}
	for _, r := range rows {
		if r.ID == "out" || r.ID == "lone" || r.ID == "split" {
			same(t, r.ID+" needs no category", r.NoCategory, false)
		}
	}
	same(t, "turned round", rowIDs(page(t, api, table(transactions.SortUsual, true))), rowIDs(p))
	same(t, "ids", p.IDs, rowIDs(p))
}

func TestTableSorted(t *testing.T) {
	_, api := household(t)
	// known says that a row has something to sort by. The francs have no exchange rate.
	keys := map[transactions.Sort]struct {
		known   func(transactions.Row) bool
		compare func(a, b transactions.Row) int
	}{
		transactions.SortDay: {func(transactions.Row) bool { return true }, func(a, b transactions.Row) int { return a.Day.Compare(b.Day) }},
		transactions.SortPayee: {func(r transactions.Row) bool { return r.Payee+r.Other != "" }, func(a, b transactions.Row) int {
			name := func(r transactions.Row) string { return strings.ToLower(cmp.Or(r.Other, r.Payee)) }
			return strings.Compare(name(a), name(b))
		}},
		transactions.SortCategory: {func(r transactions.Row) bool { return r.Category != "" }, func(a, b transactions.Row) int {
			return strings.Compare(strings.ToLower(a.Category), strings.ToLower(b.Category))
		}},
		transactions.SortAccount: {func(transactions.Row) bool { return true }, func(a, b transactions.Row) int {
			return strings.Compare(strings.ToLower(a.Account), strings.ToLower(b.Account))
		}},
		transactions.SortAmount: {func(r transactions.Row) bool { return r.Amount.Currency != "CHF" }, func(a, b transactions.Row) int {
			if a.Amount.Currency != "USD" || b.Amount.Currency != "USD" {
				return 0
			}
			return cmp.Compare(a.Amount.Amount, b.Amount.Amount)
		}},
	}
	all := rowIDs(page(t, api, table(transactions.SortUsual, false)))
	slices.Sort(all)
	for by, key := range keys {
		for _, down := range []bool{false, true} {
			rows := page(t, api, table(by, down)).Groups[0].Rows
			name, ended := string(by), false
			for i, r := range rows {
				if !key.known(r) {
					ended = true
					continue
				}
				if ended {
					t.Errorf("%s, down %t: %s comes after one with nothing to sort by", name, down, r.ID)
				}
				if i == 0 {
					continue
				}
				order := key.compare(rows[i-1], r)
				if down {
					order = -order
				}
				if order > 0 {
					t.Errorf("%s, down %t: %s comes before %s", name, down, rows[i-1].ID, r.ID)
				}
				if order == 0 && by != transactions.SortAmount && r.Day.After(rows[i-1].Day) {
					t.Errorf("%s, down %t: %s is newer than %s above it", name, down, r.ID, rows[i-1].ID)
				}
			}
			ids := make([]string, len(rows))
			for i, r := range rows {
				ids[i] = r.ID
			}
			slices.Sort(ids)
			same(t, name+" keeps every row", ids, all)
		}
	}
}

func TestTableTakesItsPart(t *testing.T) {
	_, api := household(t)
	view := table(transactions.SortAmount, false)
	whole := page(t, api, view)
	view.Limit = 3
	p := page(t, api, view)
	same(t, "the first three", rowIDs(p), rowIDs(whole)[:3])
	same(t, "left, all ids", []any{p.Left, p.IDs}, []any{whole.Count - 3, whole.IDs})
	// The sum above the list is of all matches, whatever is on screen and in whichever order.
	same(t, "the answer", p.Answer, whole.Answer)

	one := page(t, api, transactions.View{Table: true, AccountIDs: []string{"checking"}, Time: allDays, Sort: transactions.SortDay})
	same(t, "balances", one.Balances, true)
}

func TestTableIsDownloadedInItsOrder(t *testing.T) {
	_, api := household(t)
	first := func(view transactions.View) string {
		t.Helper()
		file, err := api.Export(t.Context(), view, nil)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(file.Data), "\n")
		return lines[1]
	}
	if up, down := first(table(transactions.SortDay, false)), first(table(transactions.SortDay, true)); up == down {
		t.Errorf("both files begin with %q", up)
	}
}

func TestSortIsKeptInASavedView(t *testing.T) {
	_, api := household(t)
	view := table(transactions.SortPayee, true)
	if _, err := api.SaveView(t.Context(), "v", "By payee", view); err != nil {
		t.Fatal(err)
	}
	p := page(t, api, view)
	same(t, "in use", p.ActiveViewID, "v")
	same(t, "kept", []any{p.Views[0].View.Sort, p.Views[0].View.Down, p.Views[0].View.Table}, []any{transactions.SortPayee, true, false})
	view.Down = false
	same(t, "another order is another view", page(t, api, view).ActiveViewID, "")
}

func TestPages(t *testing.T) {
	_, api := household(t)
	for name, view := range map[string]transactions.View{
		"table":     {Time: allDays, Table: true, Sort: transactions.SortPayee},
		"by day":    {Time: allDays},
		"by amount": {Time: allDays, By: transactions.ByAmount},
	} {
		whole := view
		whole.Limit = 1000
		all := rowIDs(page(t, api, whole))
		view.Limit = 4
		var seen []string
		for view.Skip = 0; view.Skip < len(all); view.Skip += view.Limit {
			p := page(t, api, view)
			rows := rowIDs(p)
			seen = append(seen, rows...)
			same(t, name+" says where it is", []int{p.Skipped, p.Left, p.Count}, []int{view.Skip, len(all) - view.Skip - len(rows), len(all)})
			same(t, name+" has every id", p.IDs, all)
		}
		same(t, name+" loses nothing between its pages", seen, all)

		last := page(t, api, view)
		same(t, name+" past the end", []any{last.Skipped, rowIDs(last)}, []any{(len(all) - 1) / 4 * 4, all[(len(all)-1)/4*4:]})
		view.Skip = -3
		same(t, name+" before the start", page(t, api, view).Skipped, 0)
	}
	none := page(t, api, transactions.View{Search: "nothing is called this", Table: true, Skip: 50})
	same(t, "nothing found", []int{none.Skipped, none.Left, none.Count}, []int{0, 0, 0})
}

func TestTableSortMemberHouseholdFirst(t *testing.T) {
	f, api := household(t)
	// Use a name before "g" (Alex) and one after "g" (Sam) so sorting cannot rely on "group".
	kerneltest.Seed(t, f, kernel.Members,
		domain.Member{ID: "alex", Name: "Alex"},
		domain.Member{ID: "sam", Name: "Sam"},
	)
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "own", Name: "Alex Checking", OwnerID: "alex", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
	})
	add := func(id, payee, acct string, who []string) {
		tx := spent(id, payee, "", day(12), 10_00)
		tx.AccountID, tx.MemberIDs = acct, who
		kerneltest.Seed(t, f, kernel.Transactions, tx)
	}
	// Put member-assigned rows on the shared checking account so Alex-only counts as "For Alex",
	// and household-only on Alex's own account so it counts as "For the household" (not default).
	add("for-alex", "Alex Shop", "checking", []string{"alex"})
	add("for-alex-both", "Alex Both", "checking", []string{"alex", domain.GroupOwnerID})
	add("for-sam", "Sam Shop", "checking", []string{"sam"})
	add("for-sam-both", "Sam Both", "checking", []string{"sam", domain.GroupOwnerID})
	add("for-house", "House Shop", "own", []string{domain.GroupOwnerID})
	add("for-owner", "Owner Shop", "own", nil)

	wantAsc := []string{"House Shop", "Alex Shop", "Alex Both", "Sam Shop", "Sam Both"}
	wantDesc := slices.Clone(wantAsc)
	slices.Reverse(wantDesc)

	for _, tc := range []struct {
		down bool
		want []string
	}{
		{false, wantAsc},
		{true, wantDesc},
	} {
		p := page(t, api, transactions.View{Time: allDays, Table: true, Sort: transactions.SortMember, Down: tc.down, Limit: 100})
		var gotPage []string
		for _, r := range p.Groups[0].Rows {
			gotPage = append(gotPage, r.Payee)
		}
		if len(gotPage) < len(tc.want)+1 || !slices.Equal(gotPage[:len(tc.want)], tc.want) {
			t.Errorf("Page SortMember down=%v order = %q, want prefix %q", tc.down, gotPage, tc.want)
		}
		if idx := slices.Index(gotPage, "Owner Shop"); idx < len(tc.want) {
			t.Errorf("Page SortMember down=%v placed Owner Shop at %d, want >= %d (%q)", tc.down, idx, len(tc.want), gotPage)
		}

		rev, err := api.Review(t.Context(), transactions.View{Time: allDays, Table: true, Sort: transactions.SortMember, Down: tc.down, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		var gotRev []string
		for _, r := range rev.Rows {
			gotRev = append(gotRev, r.Payee)
		}
		if len(gotRev) < len(tc.want)+1 || !slices.Equal(gotRev[:len(tc.want)], tc.want) {
			t.Errorf("Review SortMember down=%v order = %q, want prefix %q", tc.down, gotRev, tc.want)
		}
		if idx := slices.Index(gotRev, "Owner Shop"); idx < len(tc.want) {
			t.Errorf("Review SortMember down=%v placed Owner Shop at %d, want >= %d (%q)", tc.down, idx, len(tc.want), gotRev)
		}
	}
}
