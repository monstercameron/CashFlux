// SPDX-License-Identifier: MIT

package ruleapply

import (
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
)

func home(rs ...rules.Rule) Household {
	return Household{
		Rules: rs, Currency: "USD",
		Categories: []domain.Category{{ID: "food", Name: "Food"}, {ID: "delivery", Name: "Food delivery"}, {ID: "travel", Name: "Getting around"}, {ID: "car", Name: "Car"}},
		Accounts:   []domain.Account{{ID: "card"}},
		Members:    []domain.Member{{ID: "ana"}, {ID: "ben"}},
		Names:      []domain.PayeeAlias{{ID: "n", RawPayee: "WEISS PRAXIS 0091", Display: "Dr. Weiss"}},
	}
}

func bought(payee, desc string) domain.Transaction {
	return domain.Transaction{ID: "t", Payee: payee, Desc: desc, AccountID: "main", Amount: money.New(-2340, "USD"), Date: time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)}
}

func TestFileFillsInWhatIsMissing(t *testing.T) {
	f := New(home(
		rules.Rule{ID: "tag", Match: "uber", SetTags: []string{"ride"}, Order: 1},
		rules.Rule{ID: "all", Match: "uber", SetCategoryID: "travel", SetTags: []string{"other"}, SetMemberID: "ana", SetBillAccountID: "card",
			RenameDesc: "Uber ride", SetReviewed: true, SetExcludeFromReports: true, Order: 2},
	))
	got, d := f.File(bought("Uber", "trip 4711"))
	want := bought("Uber", "Uber ride")
	want.CategoryID, want.Tags, want.MemberIDs, want.BillAccountID, want.Reviewed, want.ExcludeFromReports = "travel", []string{"ride"}, []string{"ana"}, "card", true, true
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if d.By(rules.AddsTags).ID != "tag" || d.By(rules.SetsCategory).ID != "all" {
		t.Error("the decision names the wrong rules")
	}
}

func TestFileKeepsWhatWasChosen(t *testing.T) {
	f := New(home(rules.Rule{ID: "r", Match: "uber", SetCategoryID: "travel", SetTags: []string{"ride"}, SetMemberID: "ana", SetBillAccountID: "card"}))
	chosen := bought("Uber", "")
	chosen.CategoryID, chosen.Tags, chosen.BillAccountID = "food", []string{"work"}, "other"
	chosen.SetOwners([]string{"ana", "ben"}) // issue 564: it went to one of the two
	if got, _ := f.File(chosen); !reflect.DeepEqual(got, chosen) {
		t.Errorf("got %+v, want it unchanged", got)
	}
	split := bought("Uber", "")
	split.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: money.New(-2340, "USD")}}
	if got, _ := f.File(split); got.CategoryID != "" {
		t.Errorf("a split transaction got the category %q nothing shows", got.CategoryID)
	}
	transfer := bought("Uber", "")
	transfer.TransferAccountID = "card"
	if got, d := f.File(transfer); !reflect.DeepEqual(got, transfer) || d.Decides("r") {
		t.Error("a transfer was filed")
	}
	correction := bought("Uber", "")
	correction.BalanceCheckpointAt = correction.Date
	if got, d := f.File(correction); !reflect.DeepEqual(got, correction) || d.Decides("r") {
		t.Error("a balance correction was filed")
	}
}

func TestCategoriesWorkAsRulesAfterAllOthers(t *testing.T) {
	f := New(home(rules.Rule{ID: "r", Match: "food delivery uber", SetCategoryID: "travel"}))
	for desc, want := range map[string]string{
		"food delivery uber": "travel",
		"food delivery":      "delivery",
		"food":               "food",
		"car wash":           "", // three letters are too few
	} {
		got, d := f.File(bought("", desc))
		if got.CategoryID != want {
			t.Errorf("%q went to %q, want %q", desc, got.CategoryID, want)
		}
		if by := d.By(rules.SetsCategory); by != nil && (by.ID == "") != (want != "travel") {
			t.Errorf("%q was filed by %q", desc, by.ID)
		}
	}
	if past, changed := f.Refile(bought("", "food"), Replace, ""); changed {
		t.Errorf("a category's name changed a past transaction: %+v", past)
	}
}

func TestNothingIsFiledIntoWhatIsGone(t *testing.T) {
	f := New(home(
		rules.Rule{ID: "narrow", Match: "uber eats", SetCategoryID: "gone", SetMemberID: "gone", SetBillAccountID: "gone", Order: 1},
		rules.Rule{ID: "wide", Match: "uber", SetCategoryID: "travel", SetMemberID: "ana", SetBillAccountID: "card", Order: 2},
	))
	got, d := f.File(bought("Uber Eats", ""))
	if got.CategoryID != "" || len(got.Owners()) != 0 || got.BillAccountID != "" || d.Decides("wide") || d.Decides("narrow") {
		t.Errorf("got %+v", got)
	}
}

// Issue 563: a rule for a name chosen under "Merchant names", and one in a currency, both count.
func TestDecideSeesTheChosenNameAndTheCurrency(t *testing.T) {
	yen := rules.RuleCondition{Field: rules.ConditionFieldAmount, Op: rules.ConditionOpGte, Value: "100", Currency: "JPY"}
	f := New(home(
		rules.Rule{ID: "name", Match: "dr. weiss", SetCategoryID: "food"},
		rules.Rule{ID: "yen", Conditions: []rules.RuleCondition{yen}, SetCategoryID: "travel"},
	))
	if !f.Decide(bought("Weiss Praxis 0091", "")).Decides("name") {
		t.Error("the chosen name is not seen")
	}
	ramen := bought("Ichiran", "")
	ramen.Amount = money.New(-980, "JPY")
	if !f.Decide(ramen).Decides("yen") {
		t.Error("the currency is not seen")
	}
}

func TestRefileFillsOrChanges(t *testing.T) {
	f := New(home(rules.Rule{ID: "r", Match: "uber", SetCategoryID: "travel", SetTags: []string{"ride", "Food"}, SetMemberID: "ana", RenameDesc: "Ride", SetReviewed: true}))
	old := bought("Uber", "4711")
	old.CategoryID, old.Tags = "food", []string{"Food"}
	filled, ok := f.Refile(old, FillIn, "")
	want := old
	want.Tags, want.MemberIDs = []string{"Food", "ride"}, []string{"ana"}
	if !ok || !reflect.DeepEqual(filled, want) {
		t.Errorf("filled in %+v", filled)
	}
	changed, ok := f.Refile(old, Replace, "r")
	want.CategoryID, want.Desc, want.Reviewed = "travel", "Ride", true
	if !ok || !reflect.DeepEqual(changed, want) {
		t.Errorf("changed %+v", changed)
	}
	if len(old.Tags) != 1 {
		t.Error("the transaction passed in was changed")
	}
	if _, ok := f.Refile(old, Replace, "another"); ok {
		t.Error("a rule that decides nothing changed something")
	}
	for name, leave := range map[string]func(*domain.Transaction){
		"reviewed": func(t *domain.Transaction) { t.Reviewed = true },
		"split":    func(t *domain.Transaction) { t.Splits = []domain.CategorySplit{{}} },
		"transfer": func(t *domain.Transaction) { t.TransferAccountID = "card" },
	} {
		kept := old
		leave(&kept)
		if got, ok := f.Refile(kept, Replace, ""); ok || !reflect.DeepEqual(got, kept) {
			t.Errorf("a %s transaction was changed", name)
		}
	}
}

// Issue 424: the first rule wins, and filing or going over transactions twice changes nothing.
func TestFilingTwiceChangesNothing(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	pick := func(from ...string) string { return from[rng.IntN(len(from))] }
	changes := 0
	for range 20000 {
		var rs []rules.Rule
		for i := range 4 {
			r := rules.Rule{ID: string(rune('a' + i)), Match: pick("uber", "eats", "taxi", "food"), Order: i,
				SetCategoryID: pick("", "food", "travel", "gone"), RenameDesc: pick("", "", "uber", "taxi", "food eats"),
				SetMemberID: pick("", "ana"), SetReviewed: rng.IntN(8) == 0}
			if rng.IntN(2) == 0 {
				r.SetTags = []string{pick("x", "y")}
			}
			rs = append(rs, r)
		}
		f := New(home(rs...))
		entry := bought(pick("", "Uber", "Eats"), pick("uber", "eats", "taxi", "food", "other"))
		entry.CategoryID = pick("", "food")
		filed, first := f.File(entry)
		again, second := f.File(filed)
		if !reflect.DeepEqual(filed, again) || first != second {
			t.Fatalf("filed as %+v, then %+v\nrules %+v", filed, again, rs)
		}
		for _, how := range []How{FillIn, Replace} {
			for _, only := range []string{"", "b"} {
				once, changed := f.Refile(entry, how, only)
				if changed {
					changes++
				}
				if changed == reflect.DeepEqual(once, entry) {
					t.Fatalf("reported %v for %+v to %+v", changed, entry, once)
				}
				if twice, more := f.Refile(once, how, only); more {
					t.Fatalf("%s %q: %+v, then %+v\nrules %+v", how, only, once, twice, rs)
				}
			}
		}
	}
	if changes < 1000 {
		t.Fatalf("only %d changes", changes)
	}
}

func TestRulesNeverPutIncomeCategoryOnExpenseOrMoneyBack(t *testing.T) {
	h := home(rules.Rule{ID: "sal", Match: "salary", SetCategoryID: "salary", SetTags: []string{"payroll"}})
	h.Categories = append(h.Categories, domain.Category{ID: "salary", Name: "Salary", Kind: domain.KindIncome})
	f := New(h)

	// Expense matching the rule keeps tag but does not receive the income category.
	exp := bought("Salary Advance", "")
	if got, _ := f.File(exp); got.CategoryID != "" {
		t.Errorf("expense received income category %q", got.CategoryID)
	}
	if got, _ := f.Refile(exp, Replace, ""); got.CategoryID != "" {
		t.Errorf("refiled expense received income category %q", got.CategoryID)
	}

	// Incoming non-money-back transaction receives the income category.
	inc := bought("Salary", "")
	inc.Amount = money.New(5000_00, "USD")
	if got, _ := f.File(inc); got.CategoryID != "salary" {
		t.Errorf("income got category %q, want salary", got.CategoryID)
	}

	// Money-back incoming transaction does not receive the income category.
	mb := inc
	mb.MoneyBack = true
	if got, _ := f.File(mb); got.CategoryID != "" {
		t.Errorf("money-back got income category %q", got.CategoryID)
	}
}

// A rule that filed a refund under a category for spending left it as income.
func TestARuleMarksMoneyBack(t *testing.T) {
	h := home(rules.Rule{ID: "r", Match: "uber", SetCategoryID: "travel"}, rules.Rule{ID: "s", Match: "salary", SetCategoryID: "salary"})
	h.Categories = append(h.Categories, domain.Category{ID: "salary", Name: "Pay", Kind: domain.KindIncome})
	f := New(h)
	in := bought("Uber", "")
	in.Amount = money.New(12_00, "USD")
	if got, _ := f.File(in); got.CategoryID != "travel" || !got.MoneyBack {
		t.Errorf("new: %+v", got)
	}
	named := in
	named.Payee = "Food delivery" // only the name of the category says it
	if got, _ := f.File(named); got.CategoryID != "delivery" || !got.MoneyBack {
		t.Errorf("by the name: %+v", got)
	}
	for _, how := range []How{FillIn, Replace} {
		if got, changed := f.Refile(in, how, "r"); !changed || got.CategoryID != "travel" || !got.MoneyBack {
			t.Errorf("%s: %+v", how, got)
		}
		said := in
		said.CategoryID = "travel" // and a person said that it is income
		if got, changed := f.Refile(said, how, ""); changed || got.MoneyBack {
			t.Errorf("%s changed what a person said: %+v", how, got)
		}
	}
	pay := in
	pay.Payee = "Salary"
	if got, _ := f.File(pay); got.CategoryID != "salary" || got.MoneyBack {
		t.Errorf("pay: %+v", got)
	}
	if got, _ := f.File(bought("Uber", "")); got.MoneyBack {
		t.Errorf("a purchase: %+v", got)
	}
}
