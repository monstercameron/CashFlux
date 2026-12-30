// SPDX-License-Identifier: MIT

package rules

import (
	"cmp"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/integrity"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
	"github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/settings"
)

// oldLoad reproduces rules.load prior to 7261ed7a2.
func oldLoad(r kernel.Reader, now time.Time) (*household, error) {
	in, err := kernelread.Rules(r)
	if err != nil {
		return nil, err
	}
	all, err := kernel.List(r, kernel.Transactions)
	if err != nil {
		return nil, err
	}
	today := dateutil.CalendarDayUTC(now)
	h := &household{
		Household: in, filer: ruleapply.New(in),
		now: now, today: today, since: yearAgo(today),
		categories: make(map[string]domain.Category, len(in.Categories)),
		accounts:   make(map[string]string, len(in.Accounts)),
		members:    make(map[string]string, len(in.Members)),
	}
	slices.SortFunc(h.Rules, rules.Compare)
	for _, c := range in.Categories {
		h.categories[c.ID] = c
	}
	for _, a := range in.Accounts {
		h.accounts[a.ID] = a.Name
	}
	for _, m := range in.Members {
		h.members[m.ID] = m.Name
	}
	for _, t := range all {
		if ruleapply.Concerns(t) && !h.day(t).After(today) {
			h.transactions = append(h.transactions, t)
		}
	}
	slices.SortFunc(h.transactions, func(a, b domain.Transaction) int {
		return cmp.Or(h.day(b).Compare(h.day(a)), b.Date.Compare(a.Date), strings.Compare(b.ID, a.ID))
	})
	return h, nil
}

// oldPage reproduces rules.Page prior to 7261ed7a2.
func oldPage(r kernel.Reader, h *household, now time.Time, canEdit bool, view View) (Page, error) {
	page := Page{Today: h.today, Since: h.since, CanEdit: canEdit, Count: len(h.Rules)}
	if canEdit {
		var err error
		if page.Suggestions, err = suggestions(r, h, now); err != nil {
			return Page{}, err
		}
	}
	// Old tally (without explicit ruleapply.Past guard).
	var st Standing
	decided, chosen := make(map[string]int), make(map[string]int)
	hand, open := 0, 0
	for _, t := range h.lately() {
		st.Counted++
		needs := t.NeedsCategory(h.exists)
		if needs {
			st.Uncategorized++
			if filed, _ := h.filer.Refile(t, ruleapply.FillIn, ""); filed.CategoryID != t.CategoryID {
				st.Fillable++
			}
		}
		d := h.filer.Decide(t)
		switch r := d.By(rules.SetsCategory); {
		case r != nil && r.ID != "":
			st.Covered++
			chosen[r.ID]++
		case needs:
			open++
		default:
			hand++
		}
		for id := range d.Deciders() {
			decided[id]++
		}
	}
	st.Parts = append(h.chosen(chosen), some(PartHand, hand)...)
	st.Parts = append(st.Parts, some(PartOpen, open)...)
	switch {
	case len(h.Rules) == 0:
		st.Case = NoRules
	case st.Counted == 0:
		st.Case = Waiting
	case len(decided) == 0:
		st.Case = Nothing
	case st.Covered == st.Counted:
		st.Case = Every
	default:
		st.Case = Some
	}
	st.Ready = len(page.Suggestions)
	page.Standing = st

	// Old trouble.
	oldTrouble := func(at int) *Trouble {
		list := h.filer.Rules()
		rule := list[at]
		l := rule.Limits(h.Currency)
		out := Trouble{RuleID: rule.ID, Rule: l.Text}
		switch {
		case h.category(rule.SetCategoryID).Gone:
			out.Kind = CategoryGone
		case choice(h.accounts, rule.SetBillAccountID).Gone, choice(h.accounts, l.AccountID).Gone, slices.ContainsFunc(l.Kept, func(k rules.Kept) bool {
			return k.Kind == KeptOther && choice(h.accounts, k.Text).Gone
		}):
			out.Kind = AccountGone
		case choice(h.members, rule.SetMemberID).Gone:
			out.Kind = MemberGone
		case !l.Readable():
			out.Kind = Unreadable
		default:
			for _, other := range list[:at] {
				switch {
				case rules.Same(other, rule):
					out.Kind = Double
				case rules.Hides(other, rule):
					out.Kind = Hidden
				default:
					continue
				}
				out.OtherID, out.Other = other.ID, other.Limits(h.Currency).Text
				return &out
			}
			return nil
		}
		return &out
	}

	in := categorytree.Descendants(h.Categories, view.CategoryID)
	for i, rule := range h.Rules {
		stamp, err := kernel.StampOf(r, kernel.Rules, rule.ID)
		if err != nil {
			return Page{}, err
		}
		limits := rule.Limits(h.Currency)
		row := Row{
			ID: rule.ID, Stamp: stamp, Text: limits.Text, Limits: h.limits(limits), Decided: decided[rule.ID], Trouble: oldTrouble(i),
			Does: Does{
				Category: h.category(rule.SetCategoryID),
				Member:   choice(h.members, rule.SetMemberID),
				Pays:     choice(h.accounts, rule.SetBillAccountID),
				Tags:     slices.Clone(rule.SetTags), Rename: rule.RenameDesc,
				Reviewed: rule.SetReviewed, LeaveOut: rule.SetExcludeFromReports,
			},
		}
		if i > 0 {
			row.Up, row.Top = &h.Rules[i-1].ID, &h.Rules[0].ID
		}
		switch i + 1 {
		case len(h.Rules):
		case len(h.Rules) - 1:
			row.Down = new(string)
		default:
			row.Down = &h.Rules[i+2].ID
		}
		if row.Trouble != nil {
			page.Troubles = append(page.Troubles, *row.Trouble)
		}
		if row.matches(view.Search) && (view.CategoryID == "" || in[rule.SetCategoryID]) {
			page.Rules = append(page.Rules, row)
		}
	}
	page.Matching = len(page.Rules)
	// Old used (linear slices.Contains).
	var used []Choice
	for _, rule := range h.Rules {
		c := h.path(rule.SetCategoryID)
		if !c.Gone && !slices.Contains(used, c) {
			used = append(used, c)
		}
	}
	slices.SortFunc(used, byName)
	page.Categories = used
	slices.SortStableFunc(page.Troubles, func(a, b Trouble) int { return weight(a.Kind) - weight(b.Kind) })
	return page, nil
}

// TestRulesParityMatchesOriginal compares oldLoad/oldPage against the new load/Page across random
// households with multi-currency accounts, duplicate/hidden/broken rules, splits, reviewed rows,
// transfers, equal dates, ties, and future dates.
func TestRulesParityMatchesOriginal(t *testing.T) {
	currencies := []string{"USD", "EUR", "JPY"}
	payees := []string{"amazon", "amazon prime", "coffee", "market", "rent", "bakery", ""}
	for seed := range uint64(20) {
		rng := rand.New(rand.NewPCG(427+seed, 2026))
		f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
		f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.1, "JPY": 0.007})})
		today := f.Today()

		cats := []domain.Category{
			{ID: "c1", Name: "Food", Kind: domain.KindExpense},
			{ID: "c2", Name: "Groceries", Kind: domain.KindExpense, ParentID: "c1"},
			{ID: "c3", Name: "Bills", Kind: domain.KindExpense},
			{ID: "c4", Name: "Income", Kind: domain.KindIncome},
		}
		accts := []domain.Account{
			{ID: "a1", Name: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
			{ID: "a2", Name: "EUR", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"},
			{ID: "a3", Name: "JPY", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "JPY"},
		}
		members := []domain.Member{{ID: "m1", Name: "Ana"}, {ID: "m2", Name: "Ben"}}
		kerneltest.Seed(t, f, kernel.Categories, cats...)
		kerneltest.Seed(t, f, kernel.Accounts, accts...)
		kerneltest.Seed(t, f, kernel.Members, members...)

		var rs []rules.Rule
		for i := range 12 + rng.IntN(10) {
			catID := []string{"c1", "c2", "c3", "c4", "gone", ""}[rng.IntN(6)]
			acctID := []string{"a1", "a2", "gone", ""}[rng.IntN(4)]
			memberID := []string{"m1", "gone", ""}[rng.IntN(3)]
			rs = append(rs, rules.Rule{
				ID:               fmt.Sprintf("r%02d", i),
				Order:            i % 7, // force order ties
				Match:            payees[rng.IntN(len(payees))],
				SetCategoryID:    catID,
				SetBillAccountID: acctID,
				SetMemberID:      memberID,
			})
		}
		kerneltest.Seed(t, f, kernel.Rules, rs...)

		hasOrphan := false
		var txns []domain.Transaction
		for i := range 45 + rng.IntN(30) {
			acct := accts[rng.IntN(len(accts))]
			amt := int64(rng.IntN(14)-10) * 1500
			if amt == 0 {
				amt = -500
			}
			tx := domain.Transaction{
				ID:         fmt.Sprintf("t%03d", i),
				AccountID:  acct.ID,
				CategoryID: []string{"", "c1", "c2", "gone"}[rng.IntN(4)],
				Payee:      payees[rng.IntN(len(payees))],
				Date:       today.AddDate(0, 0, rng.IntN(420)-20), // future + equal dates
				Amount:     money.New(amt, acct.Currency),
				Reviewed:   rng.IntN(4) == 0,
			}
			if rng.IntN(10) == 0 {
				tx.TransferAccountID = "a1"
				tx.TransferGroupID = fmt.Sprintf("tg%03d", i)
				hasOrphan = true
			} else if rng.IntN(8) == 0 {
				tx.Splits = []domain.CategorySplit{
					{CategoryID: "c1", Amount: money.New(amt/2, acct.Currency)},
					{CategoryID: "c2", Amount: money.New(amt-amt/2, acct.Currency)},
				}
			}
			txns = append(txns, tx)
		}
		if hasOrphan {
			f.Broken("parity test includes orphan transfer records", integrity.CheckTransferOrphan)
		}
		f.Broken("parity test includes legacy categorized transfers and splits", integrity.CheckTransferExtras, integrity.CheckSplitCategory)
		_ = currencies
		kerneltest.Seed(t, f, kernel.Transactions, txns...)

		api := New(f.Kernel)
		now, canEdit := f.Kernel.Now(), f.Kernel.Allows(kernel.EditRecords)
		for _, view := range []View{{}, {Search: "ama"}, {CategoryID: "c1"}} {
			got, gotErr := api.Page(t.Context(), view)
			var want Page
			var wantErr error
			_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
				oldH, err := oldLoad(r, now)
				if err != nil {
					wantErr = err
					return 0, nil
				}
				want, wantErr = oldPage(r, oldH, now, canEdit, view)
				newH, err := load(r, now, dateutil.DayStart(now))
				if err != nil {
					t.Fatalf("seed %d: new load failed: %v", seed, err)
				}
				if !reflect.DeepEqual(newH.transactions, oldH.transactions) {
					t.Fatalf("seed %d: sorted transactions mismatch", seed)
				}
				return 0, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if (gotErr == nil) != (wantErr == nil) || (gotErr != nil && gotErr.Error() != wantErr.Error()) {
				t.Fatalf("seed %d view %+v: err got=%v want=%v", seed, view, gotErr, wantErr)
			}
			if gotErr == nil && !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d view %+v: Page mismatch\ngot:  %+v\nwant: %+v", seed, view, got, want)
			}
		}
	}
}
