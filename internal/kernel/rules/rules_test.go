// SPDX-License-Identifier: MIT

package rules_test

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/money"
	engine "github.com/monstercameron/CashFlux/internal/rules"
)

// today is the household's day: kerneltest.Now is late in the evening west of UTC.
var today = day(2026, time.March, 18)

func day(year int, month time.Month, d int) time.Time {
	return time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
}

func spent(id string, on time.Time, payee, category string, cents int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: "bank", Date: on, Payee: payee, Desc: payee, CategoryID: category, Amount: money.New(-cents, "USD")}
}

func usd(cents int64) *money.Money { return &money.Money{Amount: cents, Currency: "USD"} }

// household has two rules, and transactions on both sides of each end of the last 12 months.
func household(t *testing.T) (*kerneltest.Fixture, rules.API) {
	t.Helper()
	f := kerneltest.New(t)
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "bank", Name: "Checking", Currency: "USD"}, domain.Account{ID: "savings", Name: "Savings", Currency: "EUR"},
		domain.Account{ID: "bank2", Name: "Second", Currency: "USD"}, domain.Account{ID: "old", Name: "Closed", Currency: "JPY", Archived: true})
	kerneltest.Seed(t, f, kernel.Members, domain.Member{ID: "ana", Name: "Ana"}, domain.Member{ID: "ben", Name: "Ben"})
	kerneltest.Seed(t, f, kernel.Categories,
		domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense},
		domain.Category{ID: "out", Name: "Eating out", Kind: domain.KindExpense, ParentID: "food"},
		domain.Category{ID: "ride", Name: "Getting around", Kind: domain.KindExpense},
		domain.Category{ID: "pay", Name: "Pay", Kind: domain.KindIncome})
	kerneltest.Seed(t, f, kernel.Rules,
		engine.Rule{ID: "uber", Match: "Uber", SetCategoryID: "ride"},
		engine.Rule{ID: "shell", Match: "Shell", SetCategoryID: "ride", SetTags: []string{"car"}, Order: 1})
	kerneltest.Seed(t, f, kernel.Transactions,
		spent("too-old", day(2025, time.March, 31), "Uber", "ride", 100),
		spent("oldest", day(2025, time.April, 1), "Uber", "", 200),
		spent("eats", day(2026, time.March, 10), "Uber Eats", "out", 300),
		spent("fuel", day(2026, time.March, 11), "Shell 47", "ride", 400),
		spent("bean", today, "Bean", "", 500),
		spent("tomorrow", day(2026, time.March, 19), "Uber", "", 600),
		domain.Transaction{ID: "correction", AccountID: "bank", Date: today, Desc: "Uber", Amount: money.New(900, "USD"), BalanceCheckpointAt: today},
		domain.Transaction{ID: "from", AccountID: "bank", Date: today, Payee: "Uber", Amount: money.New(-7, "USD"), TransferAccountID: "bank2"},
		domain.Transaction{ID: "to", AccountID: "bank2", Date: today, Payee: "Uber", Amount: money.New(7, "USD"), TransferAccountID: "bank"})
	return f, rules.New(f.Kernel)
}

// must returns a function that unwraps a result and fails the test on an error.
func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func page(t *testing.T, api rules.API, view rules.View) rules.Page {
	t.Helper()
	return must[rules.Page](t)(api.Page(t.Context(), view))
}

func order(p rules.Page) string {
	var ids []string
	for _, r := range p.Rules {
		ids = append(ids, r.ID)
	}
	return strings.Join(ids, " ")
}

func codes(err error) []string {
	var invalid *kernel.InvalidError
	var out []string
	if errors.As(err, &invalid) {
		for _, p := range invalid.Problems {
			out = append(out, p.Code)
		}
	}
	return out
}

func stored(t *testing.T, f *kerneltest.Fixture, id string) domain.Transaction {
	t.Helper()
	all := kerneltest.All(t, f, kernel.Transactions)
	return all[slices.IndexFunc(all, func(x domain.Transaction) bool { return x.ID == id })]
}

func rule(t *testing.T, f *kerneltest.Fixture, id string) engine.Rule {
	t.Helper()
	for _, r := range kerneltest.All(t, f, kernel.Rules) {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("there is no rule %q", id)
	return engine.Rule{}
}

func TestPageCountsTheLastTwelveMonths(t *testing.T) {
	_, api := household(t)
	p := page(t, api, rules.View{})
	want := rules.Standing{Case: rules.Some, Covered: 3, Counted: 4, Uncategorized: 2, Fillable: 1, Parts: []rules.Part{
		{Kind: rules.PartRule, RuleID: "uber", Text: "Uber", Category: ride, Count: 2}, {Kind: rules.PartRule, RuleID: "shell", Text: "Shell", Category: ride, Count: 1},
		{Kind: rules.PartOpen, Count: 1},
	}}
	if !reflect.DeepEqual(p.Standing, want) || !p.Today.Equal(today) || !p.Since.Equal(day(2025, time.April, 1)) || !p.CanEdit || p.Count != 2 || p.Matching != 2 {
		t.Errorf("got %+v", p)
	}
	uber, shell := p.Rules[0], p.Rules[1]
	if uber.Decided != 2 || shell.Decided != 1 || uber.Text != "Uber" || uber.Does.Category.Name != "Getting around" || !slices.Equal(shell.Does.Tags, []string{"car"}) {
		t.Errorf("got %+v and %+v", uber, shell)
	}
	if uber.Up != nil || uber.Top != nil || *uber.Down != "" || *shell.Up != "uber" || *shell.Top != "uber" || shell.Down != nil {
		t.Errorf("wrong ways to go: %+v and %+v", uber, shell)
	}
}

func TestStandingCases(t *testing.T) {
	uber := engine.Rule{ID: "uber", Match: "Uber", SetCategoryID: "ride"}
	tests := map[string]struct {
		rules []engine.Rule
		payee string
		want  rules.Case
	}{
		"no rules":        {nil, "Uber", rules.NoRules},
		"no transactions": {[]engine.Rule{uber}, "", rules.Waiting},
		"nothing fits":    {[]engine.Rule{uber}, "Shell", rules.Nothing},
		"every":           {[]engine.Rule{uber}, "Uber", rules.Every},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			f := kerneltest.New(t)
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "bank", Name: "Checking", Currency: "USD"})
			kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "ride", Name: "Getting around", Kind: domain.KindExpense})
			kerneltest.Seed(t, f, kernel.Rules, test.rules...)
			if test.payee != "" {
				kerneltest.Seed(t, f, kernel.Transactions, spent("a", today, test.payee, "ride", 1))
			}
			if got := page(t, rules.New(f.Kernel), rules.View{}).Standing.Case; got != test.want {
				t.Errorf("got %q, want %q", got, test.want)
			}
		})
	}
}

func TestPageSearchAndCategory(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Rules, engine.Rule{ID: "cafe", SetCategoryID: "out", SetMemberID: "ana", Order: 2,
		Conditions: []engine.RuleCondition{{Field: engine.ConditionFieldPayee, Op: engine.ConditionOpContains, Value: "Bean"}, {Field: engine.ConditionFieldDescription, Op: engine.ConditionOpContains, Value: "Latte"}}})
	for view, want := range map[rules.View]string{
		{Search: " uber "}:                    "uber",
		{Search: "getting"}:                   "uber shell",
		{Search: "CAR"}:                       "shell",
		{Search: "ana"}:                       "cafe",
		{Search: "latte"}:                     "cafe",
		{CategoryID: "food"}:                  "cafe",
		{CategoryID: "ride", Search: "shell"}: "shell",
		{CategoryID: "pay"}:                   "",
		{Search: "nothing says this"}:         "",
	} {
		p := page(t, api, view)
		if order(p) != want || p.Count != 3 || p.Matching != len(p.Rules) {
			t.Errorf("%+v: got %q of %d, want %q", view, order(p), p.Count, want)
		}
	}
	if got := page(t, api, rules.View{}).Categories; len(got) != 2 || got[0].Name != "Food > Eating out" {
		t.Errorf("got the categories %+v", got)
	}
}

func TestTroubles(t *testing.T) {
	f, api := household(t)
	condition := func(field engine.ConditionField, op engine.ConditionOp, value string) []engine.RuleCondition {
		return []engine.RuleCondition{{Field: field, Op: op, Value: value}}
	}
	kerneltest.Seed(t, f, kernel.Rules,
		engine.Rule{ID: "a-hidden", Match: "Uber Eats", SetCategoryID: "out", Order: 2},
		engine.Rule{ID: "b-double", Match: "uber", SetCategoryID: "ride", Order: 3},
		engine.Rule{ID: "c-limit", SetCategoryID: "out", Order: 4, Conditions: condition(engine.ConditionFieldAmount, engine.ConditionOpGt, "ten")},
		engine.Rule{ID: "d-member", Match: "d", SetMemberID: "gone", Order: 5},
		engine.Rule{ID: "e-account", SetTags: []string{"x"}, Order: 6, Conditions: condition(engine.ConditionFieldAccount, engine.ConditionOpIsNot, "gone")},
		engine.Rule{ID: "f-pays", Match: "f", SetBillAccountID: "gone", Order: 7},
		engine.Rule{ID: "g-category", Match: "g", SetCategoryID: "gone", Order: 8},
	)
	want := []rules.Trouble{
		{Kind: rules.CategoryGone, RuleID: "g-category", Rule: "g"},
		{Kind: rules.AccountGone, RuleID: "e-account"},
		{Kind: rules.AccountGone, RuleID: "f-pays", Rule: "f"},
		{Kind: rules.MemberGone, RuleID: "d-member", Rule: "d"},
		{Kind: rules.Unreadable, RuleID: "c-limit"},
		{Kind: rules.Hidden, RuleID: "a-hidden", Rule: "Uber Eats", OtherID: "uber", Other: "Uber"},
		{Kind: rules.Double, RuleID: "b-double", Rule: "uber", OtherID: "uber", Other: "Uber"},
	}
	if got := page(t, api, rules.View{}).Troubles; !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	// The way out of "hidden" is to move it above the other one.
	must[kernel.Receipt](t)(api.Move(t.Context(), "a-hidden", "uber"))
	for _, trouble := range page(t, api, rules.View{}).Troubles {
		if trouble.Kind == rules.Hidden {
			t.Errorf("still hidden: %+v", trouble)
		}
	}
}

func TestRuleSaysWhatItDecided(t *testing.T) {
	_, api := household(t)
	got := must[rules.Details](t)(api.Rule(t.Context(), "uber", 1))
	if got.Total != 3 || got.Count != 2 || got.Decided != 2 || !got.Last.Equal(day(2026, time.March, 10)) || got.ID != "uber" {
		t.Errorf("got %+v", got)
	}
	want := []rules.Transaction{{ID: "eats", Payee: "Uber Eats", Day: day(2026, time.March, 10), Amount: money.New(-300, "USD"), Category: rules.Choice{ID: "out", Name: "Eating out"}}}
	if !reflect.DeepEqual(got.Transactions, want) {
		t.Errorf("got %+v", got.Transactions)
	}
	if _, err := api.Rule(t.Context(), "gone", 1); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func eats() rules.Draft {
	return rules.Draft{ID: "new", Text: " Uber Eats ", Currency: "USD", Category: "out"}
}

func TestAddGoesAboveWhatWouldHideIt(t *testing.T) {
	f, api := household(t)
	trial := must[rules.Trial](t)(api.Try(t.Context(), eats()))
	if want := (rules.Trial{Fits: 1, Names: []string{"Uber Eats"}, Above: "Uber", Fitting: []rules.Transaction{saw("eats", "Uber Eats", day(2026, time.March, 10), 300, "out", "Eating out")}}); !reflect.DeepEqual(trial, want) {
		t.Errorf("got %+v", trial)
	}
	receipt := must[kernel.Receipt](t)(api.Add(t.Context(), eats()))
	if got := order(page(t, api, rules.View{})); got != "new uber shell" || len(receipt.Changes) != 1 {
		t.Errorf("got %q with %d changes", got, len(receipt.Changes))
	}
	if got := rule(t, f, "new"); got.Match != "Uber Eats" || got.Conditions != nil {
		t.Errorf("stored %+v", got)
	}
	before := f.Store.Dump()
	if again := must[kernel.Receipt](t)(api.Add(t.Context(), eats())); again.Changed() || !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a repeated submit changed something")
	}
	other := eats()
	other.Text = "Something else"
	if _, err := api.Add(t.Context(), other); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("got %v", err)
	}
}

// Issue #562: an amount in a rule was a bare number that also fitted yen and euros.
func TestAmountLimitsHaveACurrency(t *testing.T) {
	f, api := household(t)
	d := rules.Draft{ID: "big", Flow: rules.GoingOut, From: usd(300), To: usd(500), Currency: "USD", Tags: []string{"big"}}
	yen := spent("yen", today, "Kiosk", "", 400)
	yen.Amount.Currency, yen.AccountID = "JPY", "old"
	kerneltest.Seed(t, f, kernel.Transactions, yen)
	if got := must[rules.Trial](t)(api.Try(t.Context(), d)); got.Fits != 3 {
		t.Errorf("fits %d, want the three from $3.00 to $5.00, both included", got.Fits)
	}
	must[kernel.Receipt](t)(api.Add(t.Context(), d))
	for _, c := range rule(t, f, "big").Conditions {
		if c.Field == engine.ConditionFieldAmount && c.Currency != "USD" {
			t.Errorf("stored %+v without its currency", c)
		}
	}
	form := must[rules.Form](t)(api.Form(t.Context(), rules.Seed{RuleID: "big"}))
	if *form.Draft.From != *usd(300) || *form.Draft.To != *usd(500) || form.Draft.Flow != rules.GoingOut {
		t.Errorf("the form shows %+v", form.Draft)
	}
}

func TestDraftProblems(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Rules, engine.Rule{ID: "odd", SetCategoryID: "deleted", Order: 9,
		Conditions: []engine.RuleCondition{{Field: engine.ConditionFieldAmount, Op: engine.ConditionOpGt, Value: "ten"}}})
	tests := map[string]struct {
		change func(*rules.Draft)
		want   []string
	}{
		"nothing":            {func(d *rules.Draft) { *d = rules.Draft{ID: "x"} }, []string{rules.ProblemLimits}},
		"no effect":          {func(d *rules.Draft) { d.Category = " " }, []string{rules.ProblemDoes}},
		"blank tags":         {func(d *rules.Draft) { d.Category, d.Tags, d.Rename = "", []string{" "}, " " }, []string{rules.ProblemDoes}},
		"below nothing":      {func(d *rules.Draft) { d.From = usd(-1) }, []string{rules.ProblemAmount}},
		"another currency":   {func(d *rules.Draft) { d.To = &money.Money{Amount: 1, Currency: "EUR"} }, []string{rules.ProblemCurrency}},
		"no currency":        {func(d *rules.Draft) { d.To, d.Currency = &money.Money{Amount: 1}, "" }, []string{rules.ProblemCurrency}},
		"beyond counting":    {func(d *rules.Draft) { d.To = usd(money.MaxMinor + 1) }, []string{rules.ProblemTooLarge}},
		"no such currency":   {func(d *rules.Draft) { d.To, d.Currency = &money.Money{Amount: 1, Currency: "QQQ"}, "QQQ" }, []string{rules.ProblemCurrency}},
		"wrong way round":    {func(d *rules.Draft) { d.From, d.To = usd(2), usd(1) }, []string{rules.ProblemOrder}},
		"ends before":        {func(d *rules.Draft) { d.FirstDay, d.LastDay = today, today.AddDate(0, 0, -1) }, []string{rules.ProblemLastDay}},
		"account gone":       {func(d *rules.Draft) { d.AccountID = "gone" }, []string{rules.ProblemAccount}},
		"member and account": {func(d *rules.Draft) { d.MemberID, d.PaysID = "gone", "gone" }, []string{rules.ProblemMember, rules.ProblemPays}},
		"a deleted category": {func(d *rules.Draft) { d.Category = "0123456789abcdef0123456789abcdef" }, []string{rules.ProblemCategory}},
	}
	before := f.Store.Dump()
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			d := eats()
			test.change(&d)
			if _, err := api.Add(t.Context(), d); !slices.Equal(codes(err), test.want) || !errors.Is(err, kernel.ErrInvalid) {
				t.Errorf("got %v, want %v", err, test.want)
			}
		})
	}
	form := must[rules.Form](t)(api.Form(t.Context(), rules.Seed{RuleID: "odd"}))
	if form.Draft.Category != "" || len(form.Kept) != 1 || form.Kept[0].Kind != rules.KeptUnknown {
		t.Errorf("the form shows %+v, %+v", form.Draft, form.Kept)
	}
	form.Draft.Category = "deleted"
	if _, err := api.Edit(t.Context(), form.Draft); !slices.Equal(codes(err), []string{rules.ProblemKept, rules.ProblemCategory}) {
		t.Errorf("got %v", err)
	}
	form.Draft.Kept = []string{"no such limit"}
	if _, err := api.Edit(t.Context(), form.Draft); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("got %v", err)
	}
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("a refused draft was saved")
	}
}

func TestANewCategoryComesWithTheRule(t *testing.T) {
	f, api := household(t)
	d := eats()
	d.Category, d.Past = " Take  away ", rules.Change
	if trial := must[rules.Trial](t)(api.Try(t.Context(), d)); counts(trial.Past) != "1 change, 1 replaced, 0 categories, 0 fillable" {
		t.Errorf("got %+v", trial.Past)
	}
	must[kernel.Receipt](t)(api.Add(t.Context(), d))
	id := rule(t, f, "new").SetCategoryID
	if got := stored(t, f, "eats").CategoryID; got != id || id == "" {
		t.Errorf("filed into %q, want %q", got, id)
	}
	if again := must[kernel.Receipt](t)(api.Add(t.Context(), d)); again.Changed() {
		t.Error("a repeated submit changed something")
	}
	// Another new name in an edit makes another category, of the kind the direction asks for.
	form := must[rules.Form](t)(api.Form(t.Context(), rules.Seed{RuleID: "new"}))
	form.Draft.Category, form.Draft.Flow = "Money back", rules.ComingIn
	must[kernel.Receipt](t)(api.Edit(t.Context(), form.Draft))
	var made []string
	for _, c := range kerneltest.All(t, f, kernel.Categories) {
		if strings.HasPrefix(c.ID, "new") {
			made = append(made, c.Name+" "+string(c.Kind))
		}
	}
	if !slices.Equal(made, []string{"Take away expense", "Money back income"}) {
		t.Errorf("got the categories %v", made)
	}
	// A name that is there already is that category.
	d = eats()
	d.ID, d.Text, d.Category = "again", "Deli", "eating OUT"
	must[kernel.Receipt](t)(api.Add(t.Context(), d))
	if got := rule(t, f, "again").SetCategoryID; got != "out" {
		t.Errorf("files into %q", got)
	}
}

// Issue #565: editing lost what the form had no field for.
func TestEditKeepsEverythingTheFormShows(t *testing.T) {
	f, api := household(t)
	full := engine.Rule{ID: "full", Match: "zz", Order: 7, HitCount: 3, SetCategoryID: "out", SetTags: []string{"a", "b"}, RenameDesc: "Lunch",
		SetMemberID: "ana", SetBillAccountID: "savings", SetReviewed: true, SetExcludeFromReports: true,
		Conditions: []engine.RuleCondition{
			{Field: engine.ConditionFieldPayee, Op: engine.ConditionOpContains, Value: "zz"},
			{Field: engine.ConditionFieldAmount, Op: engine.ConditionOpGt, Value: "500", Currency: "EUR"},
			{Field: engine.ConditionFieldAmount, Op: engine.ConditionOpNeq, Value: "700", Currency: "EUR"},
			{Field: engine.ConditionFieldAccount, Op: engine.ConditionOpIsNot, Value: "bank"},
			{Field: engine.ConditionFieldDate, Op: engine.ConditionOpInMonth, Value: "2026-02"},
		}}
	kerneltest.Seed(t, f, kernel.Rules, full)
	open := func() rules.Form { return must[rules.Form](t)(api.Form(t.Context(), rules.Seed{RuleID: "full"})) }
	form := open()
	d := form.Draft
	if d.Currency != "EUR" || d.From.Amount != 501 || !d.LastDay.Equal(day(2026, time.February, 28)) || len(d.Kept) != 2 || form.Kept[1].Text != "Checking" || !d.LeaveOut {
		t.Errorf("the form shows %+v, %+v", d, form.Kept)
	}
	d.Rename = "Dinner"
	must[kernel.Receipt](t)(api.Edit(t.Context(), d))
	got := rule(t, f, "full")
	if a, b := got.Limits("USD"), full.Limits("USD"); !reflect.DeepEqual(a, b) {
		t.Errorf("the limits became %+v, were %+v", a, b)
	}
	got.Conditions, got.RenameDesc = full.Conditions, full.RenameDesc
	if !reflect.DeepEqual(got, full) {
		t.Errorf("got %+v", got)
	}
	if _, err := api.Edit(t.Context(), d); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("an outdated form was saved: %v", err)
	}
	if _, err := api.Form(t.Context(), rules.Seed{RuleID: "gone"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	// Unticking a limit removes it, and a changed text is looked for at the start of words.
	d = open().Draft
	d.Kept, d.Text = d.Kept[1:], "Deli"
	must[kernel.Receipt](t)(api.Edit(t.Context(), d))
	if l := rule(t, f, "full").Limits("USD"); len(l.Kept) != 1 || l.Fit != engine.AtWord {
		t.Errorf("got %+v", l)
	}
	d = open().Draft
	d.Exact = true
	must[kernel.Receipt](t)(api.Edit(t.Context(), d))
	if row := must[rules.Details](t)(api.Rule(t.Context(), "full", 0)); !row.Limits.Exact {
		t.Errorf("got %+v", row.Limits)
	}
}

func TestFormStarts(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.PayeeAliases, domain.PayeeAlias{ID: "n", RawPayee: "bean", Display: "Bean & Co"})
	split := spent("split", today, "", "", 100)
	split.Desc = "Two things"
	split.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: money.New(-60, "USD")}, {CategoryID: "ride", Amount: money.New(-40, "USD")}}
	kerneltest.Seed(t, f, kernel.Transactions, split)
	for seed, want := range map[rules.Seed]rules.Draft{
		{}:                                  {Currency: "USD"},
		{Text: " Deli ", CategoryID: "out"}: {Text: "Deli", Category: "out", Currency: "USD"},
		{Text: "Deli", CategoryID: "gone"}:  {Text: "Deli", Currency: "USD"},
		{TransactionID: "fuel"}:             {Text: "Shell", Category: "ride", Currency: "USD"},
		{TransactionID: "bean"}:             {Text: "Bean & Co", Currency: "USD"},
		{TransactionID: "split"}:            {Text: "Two things", Currency: "USD"},
	} {
		form := must[rules.Form](t)(api.Form(t.Context(), seed))
		if !reflect.DeepEqual(form.Draft, want) {
			t.Errorf("%+v: got %+v, want %+v", seed, form.Draft, want)
		}
		if seed.TransactionID != "" {
			if trial := must[rules.Trial](t)(api.Try(t.Context(), form.Draft)); trial.Fits == 0 {
				t.Errorf("%+v: the rule does not fit the transaction it came from", seed)
			}
		}
	}
	form := must[rules.Form](t)(api.Form(t.Context(), rules.Seed{}))
	if form.Merchants[0].Name != "Uber" || len(form.Merchants) != 5 || !slices.Equal(form.Currencies, []string{"USD", "EUR"}) {
		t.Errorf("got %+v, %v", form.Merchants, form.Currencies)
	}
	if len(form.Accounts) != 3 || form.Accounts[0].Name != "Checking" || len(form.Members) != 2 || form.Categories[1].Path != "Food > Eating out" {
		t.Errorf("got %+v, %+v, %+v", form.Accounts, form.Members, form.Categories)
	}
	if _, err := api.Form(t.Context(), rules.Seed{TransactionID: "gone"}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestMove(t *testing.T) {
	f, api := household(t)
	receipt := must[kernel.Receipt](t)(api.Move(t.Context(), "shell", "uber"))
	if got := order(page(t, api, rules.View{})); got != "shell uber" {
		t.Errorf("got %q", got)
	}
	if again := must[kernel.Receipt](t)(api.Move(t.Context(), "shell", "uber")); again.Changed() {
		t.Error("the same move twice changed something")
	}
	must[kernel.Receipt](t)(f.Undo(t.Context(), receipt))
	must[kernel.Receipt](t)(api.Move(t.Context(), "uber", ""))
	if got := order(page(t, api, rules.View{})); got != "shell uber" {
		t.Errorf("got %q", got)
	}
	for _, ids := range [][2]string{{"gone", "uber"}, {"uber", "gone"}, {"", ""}} {
		if _, err := api.Move(t.Context(), ids[0], ids[1]); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%v: got %v", ids, err)
		}
	}
}

// A date with a time of day belongs to its day where the person is: the pass takes what is of today
// (stored at 00:00 UTC or with a time of day, west or east of UTC, and across clock changes) and
// leaves tomorrow (#761).
func TestFilePastTakesTheWholeOfToday(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	nz, err := time.LoadLocation("Pacific/Auckland")
	if err != nil {
		t.Fatal(err)
	}

	// Default fixture clock is late evening on March 18 in a zone west of UTC (New York).
	f, api := household(t)
	f.Clock.Set(time.Date(2026, time.March, 18, 22, 30, 0, 0, ny))
	kerneltest.Seed(t, f, kernel.Transactions,
		spent("stored-today", today, "Uber", "", 1),
		spent("ny-evening", time.Date(2026, time.March, 18, 22, 0, 0, 0, ny), "Uber", "", 1),
		spent("ny-evening-utc", time.Date(2026, time.March, 18, 22, 0, 0, 0, ny).UTC(), "Uber", "", 1),
		spent("after-midnight", today.AddDate(0, 0, 1), "Uber", "", 1),
		spent("ny-tomorrow-utc", time.Date(2026, time.March, 19, 0, 30, 0, 0, ny).UTC(), "Uber", "", 1))
	must[kernel.Receipt](t)(api.FilePast(t.Context(), rules.Past{How: rules.Fill}))
	for _, id := range []string{"stored-today", "ny-evening", "ny-evening-utc"} {
		if got := stored(t, f, id).CategoryID; got != "ride" {
			t.Errorf("west of UTC %s is in %q, want ride", id, got)
		}
	}
	for _, id := range []string{"after-midnight", "ny-tomorrow-utc"} {
		if got := stored(t, f, id).CategoryID; got != "" {
			t.Errorf("west of UTC tomorrow %s is in %q already", id, got)
		}
	}

	// East of UTC: 01:00 on March 18 in Auckland is March 17 in UTC; 01:00 on March 19 is March 18 in UTC.
	fEast, apiEast := household(t)
	fEast.Clock.Set(time.Date(2026, time.March, 18, 1, 30, 0, 0, nz))
	kerneltest.Seed(t, fEast, kernel.Transactions,
		spent("nz-stored-today", today, "Uber", "", 1),
		spent("nz-morning", time.Date(2026, time.March, 18, 1, 0, 0, 0, nz), "Uber", "", 1),
		spent("nz-morning-utc", time.Date(2026, time.March, 18, 1, 0, 0, 0, nz).UTC(), "Uber", "", 1),
		spent("nz-tomorrow-utc", time.Date(2026, time.March, 19, 1, 0, 0, 0, nz).UTC(), "Uber", "", 1),
		spent("nz-stored-tomorrow", today.AddDate(0, 0, 1), "Uber", "", 1))
	must[kernel.Receipt](t)(apiEast.FilePast(t.Context(), rules.Past{How: rules.Fill}))
	for _, id := range []string{"nz-stored-today", "nz-morning", "nz-morning-utc"} {
		if got := stored(t, fEast, id).CategoryID; got != "ride" {
			t.Errorf("east of UTC %s is in %q, want ride", id, got)
		}
	}
	for _, id := range []string{"nz-tomorrow-utc", "nz-stored-tomorrow"} {
		if got := stored(t, fEast, id).CategoryID; got != "" {
			t.Errorf("east of UTC tomorrow %s is in %q already", id, got)
		}
	}

	// Across clock changes in New York: spring forward (March 8) and fall back (Nov 1).
	for name, tc := range map[string]struct {
		now, todayMoment, tomorrowMoment time.Time
		storedToday, storedTomorrow      time.Time
	}{
		"spring forward": {
			now:            time.Date(2026, time.March, 8, 22, 30, 0, 0, ny),
			todayMoment:    time.Date(2026, time.March, 8, 22, 0, 0, 0, ny).UTC(),
			tomorrowMoment: time.Date(2026, time.March, 9, 0, 30, 0, 0, ny).UTC(),
			storedToday:    day(2026, time.March, 8),
			storedTomorrow: day(2026, time.March, 9),
		},
		"fall back": {
			now:            time.Date(2026, time.November, 1, 22, 30, 0, 0, ny),
			todayMoment:    time.Date(2026, time.November, 1, 22, 0, 0, 0, ny).UTC(),
			tomorrowMoment: time.Date(2026, time.November, 2, 0, 30, 0, 0, ny).UTC(),
			storedToday:    day(2026, time.November, 1),
			storedTomorrow: day(2026, time.November, 2),
		},
	} {
		t.Run(name, func(t *testing.T) {
			fDST, apiDST := household(t)
			fDST.Clock.Set(tc.now)
			kerneltest.Seed(t, fDST, kernel.Transactions,
				spent("dst-stored-today", tc.storedToday, "Uber", "", 1),
				spent("dst-today-utc", tc.todayMoment, "Uber", "", 1),
				spent("dst-tomorrow-utc", tc.tomorrowMoment, "Uber", "", 1),
				spent("dst-stored-tomorrow", tc.storedTomorrow, "Uber", "", 1))
			must[kernel.Receipt](t)(apiDST.FilePast(t.Context(), rules.Past{How: rules.Fill}))
			for _, id := range []string{"dst-stored-today", "dst-today-utc"} {
				if got := stored(t, fDST, id).CategoryID; got != "ride" {
					t.Errorf("%s %s is in %q, want ride", name, id, got)
				}
			}
			for _, id := range []string{"dst-tomorrow-utc", "dst-stored-tomorrow"} {
				if got := stored(t, fDST, id).CategoryID; got != "" {
					t.Errorf("%s tomorrow %s is in %q already", name, id, got)
				}
			}
		})
	}
}

// Issue #564: four ways to use rules on saved transactions gave four results.
func TestFilePast(t *testing.T) {
	f, api := household(t)
	seen := spent("seen", today, "Uber", "out", 1)
	seen.Reviewed = true
	kerneltest.Seed(t, f, kernel.Transactions, seen)
	tests := []struct {
		past  rules.Past
		trial string
		filed string
	}{
		{rules.Past{}, "0 change, 0 replaced, 0 categories, 2 fillable", ""},
		{rules.Past{How: rules.Fill}, "2 change, 0 replaced, 0 categories, 2 fillable", "fuel:ride oldest:ride"},
		{rules.Past{How: rules.Fill, Since: rules.ThisYear}, "1 change, 0 replaced, 0 categories, 1 fillable", "fuel:ride"},
		{rules.Past{How: rules.Fill, Since: rules.LastTwelveMonths, RuleID: "uber"}, "1 change, 0 replaced, 0 categories, 1 fillable", "oldest:ride"},
		{rules.Past{How: rules.Change, RuleID: "uber"}, "2 change, 1 replaced, 0 categories, 1 fillable", "eats:ride oldest:ride"},
	}
	for _, test := range tests {
		trial := must[rules.PastTrial](t)(api.TryPast(t.Context(), test.past))
		if got := counts(trial); got != test.trial {
			t.Errorf("%+v: got %s, want %s", test.past, got, test.trial)
		}
		before, saved := f.Store.Dump(), kerneltest.All(t, f, kernel.Transactions)
		receipt := must[kernel.Receipt](t)(api.FilePast(t.Context(), test.past))
		var filed []string
		for _, c := range receipt.Changes {
			filed = append(filed, c.ID+":"+stored(t, f, c.ID).CategoryID)
		}
		slices.Sort(filed)
		if got := strings.Join(filed, " "); got != test.filed || len(filed) != trial.Changes {
			t.Errorf("%+v: filed %q, want %q", test.past, got, test.filed)
		}
		asListed(t, f, trial.List, saved)
		if again := must[kernel.Receipt](t)(api.FilePast(t.Context(), test.past)); again.Changed() {
			t.Errorf("%+v: twice changed something", test.past)
		}
		if receipt.Changed() {
			must[kernel.Receipt](t)(f.Undo(t.Context(), receipt))
		}
		if !reflect.DeepEqual(before, f.Store.Dump()) {
			t.Errorf("%+v: undo left something behind", test.past)
		}
	}
	gone := rules.Past{RuleID: "gone", How: rules.Fill}
	_, err := api.FilePast(t.Context(), gone)
	_, errTry := api.TryPast(t.Context(), gone)
	if !errors.Is(err, kernel.ErrNotFound) || !errors.Is(errTry, kernel.ErrNotFound) {
		t.Errorf("got %v and %v", err, errTry)
	}
}

func TestATrialWarnsOfAWideRule(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense})
	for i, category := range []string{"food", "out", "ride"} {
		kerneltest.Seed(t, f, kernel.Transactions, spent(fmt.Sprint("mart", i), today, "Mart", category, 1))
	}
	// An income category never overwrites expenses.
	if incomeTry := must[rules.Trial](t)(api.Try(t.Context(), rules.Draft{Text: "Mart", Category: "pay", Past: rules.Change})); incomeTry.Past.Changes != 0 {
		t.Errorf("income category rule would change expenses: %+v", incomeTry.Past)
	}
	got := must[rules.Trial](t)(api.Try(t.Context(), rules.Draft{Text: "Mart", Category: "shop", Past: rules.Change}))
	if got.Fits != 3 || !slices.Equal(got.Names, []string{"Mart"}) || counts(got.Past) != "3 change, 3 replaced, 3 categories, 0 fillable" {
		t.Errorf("got %+v", got)
	}
	// An edited rule is tried in its place, and without an effect yet a draft still counts.
	form := must[rules.Form](t)(api.Form(t.Context(), rules.Seed{RuleID: "uber"}))
	form.Draft.Category = ""
	if got := must[rules.Trial](t)(api.Try(t.Context(), form.Draft)); got.Fits != 2 || got.Above != "" || counts(got.Past) != "0 change, 0 replaced, 0 categories, 0 fillable" {
		t.Errorf("got %+v", got)
	}
	if _, err := api.Try(t.Context(), rules.Draft{}); !slices.Equal(codes(err), []string{rules.ProblemLimits}) {
		t.Errorf("got %v", err)
	}
}

func TestSuggestions(t *testing.T) {
	f, api := household(t)
	for i := range 3 {
		kerneltest.Seed(t, f, kernel.Transactions, spent(fmt.Sprint("deli", i), today, "SQ *DELI #47", "out", 1), spent(fmt.Sprint("gym", i), today, "Gym", "ride", 1))
	}
	p := page(t, api, rules.View{})
	want := rules.Suggestion{Key: "deli|out", Text: "Deli", Category: rules.Choice{ID: "out", Name: "Eating out"}, Agree: 3, Seen: 3}
	if len(p.Suggestions) != 2 || p.Suggestions[0] != want || p.Standing.Ready != 2 {
		t.Fatalf("got %+v", p.Suggestions)
	}
	receipt := must[kernel.Receipt](t)(api.Accept(t.Context(), "deli|out", "r1"))
	if again := must[kernel.Receipt](t)(api.Accept(t.Context(), "deli|out", "r1")); again.Changed() {
		t.Error("a repeated submit changed something")
	}
	if _, err := api.Accept(t.Context(), "deli|out", "r2"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	must[kernel.Receipt](t)(api.Dismiss(t.Context(), "gym|ride"))
	if again := must[kernel.Receipt](t)(api.Dismiss(t.Context(), "gym|ride")); again.Changed() {
		t.Error("dismissing twice changed something")
	}
	if got := page(t, api, rules.View{}).Suggestions; len(got) != 0 {
		t.Errorf("got %+v", got)
	}
	must[kernel.Receipt](t)(f.Undo(t.Context(), receipt))
	if got := page(t, api, rules.View{}).Suggestions; len(got) != 1 || got[0].Key != "deli|out" {
		t.Errorf("after undo: %+v", got)
	}
	f.Clock.Set(kerneltest.Now.Add(30 * 24 * time.Hour))
	if got := page(t, api, rules.View{}).Suggestions; len(got) != 2 {
		t.Errorf("after thirty days: %+v", got)
	}
	f.Store.Write(t, "appkv", "cashflux:rulesuggest:dismissed", "damaged")
	if got := page(t, api, rules.View{}).Suggestions; len(got) != 2 {
		t.Errorf("with a damaged value: %+v", got)
	}
}

// commands is every command of the area with input it accepts.
func commands(t *testing.T, api rules.API) map[string]func() (kernel.Receipt, error) {
	ctx := t.Context()
	form := must[rules.Form](t)(api.Form(ctx, rules.Seed{RuleID: "uber"}))
	form.Draft.Category, form.Draft.Past = "New one", rules.Change
	return map[string]func() (kernel.Receipt, error){
		"add":      func() (kernel.Receipt, error) { return api.Add(ctx, eats()) },
		"edit":     func() (kernel.Receipt, error) { return api.Edit(ctx, form.Draft) },
		"remove":   func() (kernel.Receipt, error) { return api.Remove(ctx, "uber") },
		"move":     func() (kernel.Receipt, error) { return api.Move(ctx, "shell", "uber") },
		"filePast": func() (kernel.Receipt, error) { return api.FilePast(ctx, rules.Past{How: rules.Fill}) },
		"accept":   func() (kernel.Receipt, error) { return api.Accept(ctx, "deli|out", "r1") },
		"dismiss":  func() (kernel.Receipt, error) { return api.Dismiss(ctx, "deli|out") },
		"saveName": func() (kernel.Receipt, error) {
			return api.SaveName(ctx, rules.NameDraft{ID: "n2", Raw: "Bean", Shown: "The Bean"})
		},
		"removeName": func() (kernel.Receipt, error) { return api.RemoveName(ctx, "n") },
	}
}

func ready(t *testing.T) (*kerneltest.Fixture, rules.API) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.PayeeAliases, domain.PayeeAlias{ID: "n", RawPayee: "SHELL 47", Display: "Shell"})
	for i := range 3 {
		kerneltest.Seed(t, f, kernel.Transactions, spent(fmt.Sprint("deli", i), today, "Deli", "out", 1))
	}
	return f, api
}

func TestEveryCommand(t *testing.T) {
	_, api := ready(t)
	for name := range commands(t, api) {
		t.Run(name, func(t *testing.T) {
			f, api := ready(t)
			run := commands(t, api)[name]
			before := f.Store.Dump()
			f.Identity.Become(domain.RoleViewer)
			if _, err := run(); !errors.Is(err, kernel.ErrForbidden) {
				t.Errorf("a viewer got %v", err)
			}
			f.Identity.Become(domain.RoleOwner)
			f.Store.FailCommits(errors.New("disk full"))
			if _, err := run(); err == nil || !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Errorf("a failed commit left something behind, or was hidden: %v", err)
			}
			f.Store.FailCommits(nil)
			receipt, err := run()
			if err != nil || !receipt.Changed() || receipt.Command != "rules."+name {
				t.Fatalf("got %+v, %v", receipt, err)
			}
			must[kernel.Receipt](t)(f.Undo(t.Context(), receipt))
			if !reflect.DeepEqual(before, f.Store.Dump()) {
				t.Error("undo did not bring everything back")
			}
		})
	}
}

func TestViewersSeeWithoutSuggestions(t *testing.T) {
	f, api := ready(t)
	f.Identity.Become(domain.RoleViewer)
	if p := page(t, api, rules.View{}); p.CanEdit || p.Suggestions != nil || len(p.Rules) != 2 {
		t.Errorf("got %+v", p)
	}
	if n := must[rules.Names](t)(api.Names(t.Context(), "")); n.CanEdit {
		t.Error("a viewer may edit names")
	}
}

func TestRemoveLeavesTransactions(t *testing.T) {
	f, api := household(t)
	must[kernel.Receipt](t)(api.Remove(t.Context(), "uber"))
	if got := stored(t, f, "too-old").CategoryID; got != "ride" {
		t.Errorf("the category became %q", got)
	}
	if _, err := api.Remove(t.Context(), "uber"); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
}

func TestDamagedRecordsAreReported(t *testing.T) {
	for _, table := range []string{"rules", "transactions", "payeealiases", "categories", "accounts", "members"} {
		f, api := ready(t)
		f.Store.Write(t, table, "broken", 7)
		ctx := t.Context()
		_, err := api.Page(ctx, rules.View{})
		_, errRule := api.Rule(ctx, "uber", 1)
		_, errForm := api.Form(ctx, rules.Seed{})
		_, errTry := api.Try(ctx, eats())
		_, errPast := api.TryPast(ctx, rules.Past{})
		_, errAdd := api.Add(ctx, eats())
		_, errAccept := api.Accept(ctx, "deli|out", "r1")
		_, errFile := api.FilePast(ctx, rules.Past{How: rules.Fill})
		_, errName := api.Name(ctx, "")
		for i, err := range []error{err, errRule, errForm, errTry, errPast, errAdd, errAccept, errFile, errName} {
			if err == nil {
				t.Errorf("%s: call %d hid the damage", table, i)
			}
		}
		if table == "transactions" || table == "payeealiases" {
			_, errNames := api.Names(ctx, "")
			_, errTryName := api.TryName(ctx, rules.NameDraft{Raw: "a", Shown: "b"})
			if errNames == nil || errTryName == nil {
				t.Errorf("%s: names hid the damage", table)
			}
		}
		mend(t, f, table)
	}
}

// mend takes a damaged record away again, because the books of the household are read after the test.
func mend(t *testing.T, f *kerneltest.Fixture, table string) {
	t.Helper()
	version, _ := f.Store.Version(t.Context())
	if _, err := f.Store.Commit(t.Context(), version, []kernel.Change{{Table: table, ID: "broken"}}); err != nil {
		t.Fatal(err)
	}
}

// A rule for past payments that files a refund under spending also takes it out of the income. The trial says
// so before, and Undo gives it back.
func TestFilePastMarksMoneyBack(t *testing.T) {
	f, api := household(t)
	back := spent("back", today, "Uber", "", 1)
	back.Amount = money.New(12_00, back.Amount.Currency)
	kerneltest.Seed(t, f, kernel.Transactions, back)
	past := rules.Past{How: rules.Fill, RuleID: "uber"}
	trial := must[rules.PastTrial](t)(api.TryPast(t.Context(), past))
	said := false
	for _, change := range trial.List {
		if change.Does.MoneyBack != (change.Transaction.ID == "back") {
			t.Errorf("the trial says %+v", change)
		}
		said = said || change.Does.MoneyBack
	}
	if !said {
		t.Error("the trial does not say that a payment is money back from now on")
	}
	before := f.Store.Dump()
	receipt := must[kernel.Receipt](t)(api.FilePast(t.Context(), past))
	if got := stored(t, f, "back"); got.CategoryID != "ride" || !got.MoneyBack {
		t.Errorf("filed: %+v", got)
	}
	must[kernel.Receipt](t)(f.Undo(t.Context(), receipt))
	if !reflect.DeepEqual(before, f.Store.Dump()) {
		t.Error("Undo left something behind")
	}
}
