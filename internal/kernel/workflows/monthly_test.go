// SPDX-License-Identifier: MIT

package workflows_test

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

func preferences(t *testing.T, f *kerneltest.Fixture, raw string) {
	t.Helper()
	f.Store.Write(t, "settingskv", "cashflux:prefs", raw)
}

func TestARoundUpIsAWorkflowOfItsOwn(t *testing.T) {
	f, api := members(t)
	preferences(t, f, `{"theme":"dark"}`)
	kerneltest.Seed(t, f, kernel.Transactions, purchase("march", "Shop", -150))
	february := purchase("february", "Shop", -1230)
	february.Date = day(time.February, 10)
	kerneltest.Seed(t, f, kernel.Transactions, february)
	draft := formOf(t, api, workflows.Seed{ReadyID: workflows.RoundUpID}).Draft
	if draft.ID != workflows.RoundUpID || !draft.Start.FirstDay.Equal(day(time.April, 1)) || draft.Actions[0].Step != 1 {
		t.Errorf("got %+v", draft)
	}
	draft.Name, draft.Actions[0].FromAccountID, draft.Actions[0].ToAccountID = " Coins ", "checking", "euro"
	same(t, "a try", acts(must[workflows.Run](t)(api.Try(t.Context(), draft))), []string{"roundUp|would|Checking > Euro account|70 USD|56 EUR"})
	must[kernel.Receipt](t)(api.Add(t.Context(), draft))
	if again := must[kernel.Receipt](t)(api.Add(t.Context(), draft)); len(again.Changes) != 0 {
		t.Error("pressing twice changed something")
	}
	other := draft
	other.Name = "Other"
	if _, err := api.Add(t.Context(), other); !errors.Is(err, kernel.ErrExists) {
		t.Errorf("got %v", err)
	}
	p := lists(t, api)
	if len(p.On) != 1 || p.On[0].Name != "Coins" || !p.On[0].NextDay.Equal(day(time.April, 1)) || !p.On[0].CanRun {
		t.Errorf("got %+v", p)
	}
	if ready := formOf(t, api, workflows.Seed{}).Ready; slices.Contains(ready, workflows.RoundUpID) {
		t.Errorf("a second one is offered: %q", ready)
	}
	if _, err := api.Form(t.Context(), workflows.Seed{ReadyID: workflows.RoundUpID}); !slices.Equal(codes(t, err), []string{"ready " + workflows.ProblemReady}) {
		t.Errorf("got %v", err)
	}

	form := formOf(t, api, workflows.Seed{WorkflowID: workflows.RoundUpID})
	draft.Name = "Coins"
	if !reflect.DeepEqual(form.Draft, draft) {
		t.Errorf("got  %+v\nwant %+v", form.Draft, draft)
	}
	form.Draft.Actions[0].Step, form.Draft.Actions[0].ToAccountID = 10, "savings"
	edit := workflows.Edit{Draft: form.Draft, Stamp: form.Stamp}
	must[kernel.Receipt](t)(api.Edit(t.Context(), edit))
	if _, err := api.Edit(t.Context(), edit); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("got %v", err)
	}
	details := detailsOf(t, api, workflows.RoundUpID)
	same(t, "what it would do", acts(details.Now), []string{"roundUp|would|Checking > Savings|770 USD"})

	ran := must[workflows.Ran](t)(api.Run(t.Context(), workflows.RoundUpID, "press"))
	same(t, "by hand", acts(ran.Run), []string{"roundUp|done|Checking > Savings|770 USD"})
	again := must[workflows.Ran](t)(api.Run(t.Context(), workflows.RoundUpID, "another press"))
	same(t, "again in the same month", acts(again.Run), []string{"roundUp|skipped|alreadyMoved|Checking > Savings|770 USD"})
	if got := len(kerneltest.All(t, f, kernel.Transactions)); got != 4 {
		t.Errorf("%d transactions", got)
	}
	if last := lists(t, api).On[0]; !last.LastDay.Equal(day(time.March, 18)) || !last.NextDay.Equal(day(time.April, 1)) {
		t.Errorf("got %+v", last)
	}
	if _, err := f.Kernel.Undo(t.Context(), ran.Receipt); err != nil || len(kerneltest.All(t, f, kernel.Transactions)) != 2 {
		t.Errorf("undo: %v", err)
	}

	removed := must[kernel.Receipt](t)(api.Remove(t.Context(), workflows.RoundUpID))
	if raw := f.Store.Dump()["settingskv"]["cashflux:prefs"]; !strings.Contains(raw, "dark") || strings.Contains(raw, "Coins") {
		t.Errorf("got %s", raw)
	}
	for _, err := range []error{second(api.Remove(t.Context(), workflows.RoundUpID)), second(api.Edit(t.Context(), edit))} {
		if !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("got %v", err)
		}
	}
	if _, err := f.Kernel.Undo(t.Context(), removed); err != nil || len(lists(t, api).On) != 1 {
		t.Errorf("undo: %v", err)
	}
}

func second[T any](_ T, err error) error { return err }

func TestARoundUpHasOneShape(t *testing.T) {
	f, api := members(t)
	good := func() workflows.Draft {
		d := formOf(t, api, workflows.Seed{ReadyID: workflows.RoundUpID}).Draft
		d.Actions[0].FromAccountID, d.Actions[0].ToAccountID = "checking", "savings"
		return d
	}
	for name, test := range map[string]struct {
		change func(*workflows.Draft)
		want   []string
	}{
		"long name":     {func(d *workflows.Draft) { d.Name = strings.Repeat("x", 61) }, []string{"name nameLong"}},
		"start":         {func(d *workflows.Draft) { d.Start.Kind = workflow.TriggerManual }, []string{"start.kind roundUp"}},
		"rhythm":        {func(d *workflows.Draft) { d.Start.Every = domain.CadenceWeekly }, []string{"start.every roundUp"}},
		"comparison":    {func(d *workflows.Draft) { d.Only = &workflows.Clause{} }, []string{"only.name roundUp"}},
		"formula":       {func(d *workflows.Draft) { d.Formula = "1 > 0" }, []string{"formula roundUp"}},
		"more actions":  {func(d *workflows.Draft) { d.Actions = append(d.Actions, d.Actions[0]) }, []string{"actions roundUp"}},
		"step":          {func(d *workflows.Draft) { d.Actions[0].Step = 7 }, []string{"actions.0.step roundUp"}},
		"first day":     {func(d *workflows.Draft) { d.Start.FirstDay = day(time.March, 18) }, []string{"start.firstDay roundUp"}},
		"same account":  {func(d *workflows.Draft) { d.Actions[0].ToAccountID = "checking" }, []string{"actions.0.toAccountId transferSame"}},
		"no source":     {func(d *workflows.Draft) { d.Actions[0].FromAccountID = "" }, []string{"actions.0.fromAccountId transferFrom"}},
		"no target":     {func(d *workflows.Draft) { d.Actions[0].ToAccountID = "" }, []string{"actions.0.toAccountId transferTo"}},
		"source gone":   {func(d *workflows.Draft) { d.Actions[0].FromAccountID = "gone" }, []string{"actions.0.fromAccountId accountGone"}},
		"target gone":   {func(d *workflows.Draft) { d.Actions[0].ToAccountID = "gone" }, []string{"actions.0.toAccountId accountGone"}},
		"source closed": {func(d *workflows.Draft) { d.Actions[0].FromAccountID = "old" }, []string{"actions.0.fromAccountId accountUnusable"}},
		"target closed": {func(d *workflows.Draft) { d.Actions[0].ToAccountID = "old" }, []string{"actions.0.toAccountId accountUnusable"}},
		"no rate":       {func(d *workflows.Draft) { d.Actions[0].ToAccountID = "yen" }, []string{"actions.0.toAccountId noRate"}},
	} {
		draft := good()
		test.change(&draft)
		_, err := api.Add(t.Context(), draft)
		var got []string
		for _, one := range codes(t, err) {
			got = append(got, strings.Replace(one, "workflows.problem.", "", 1))
		}
		same(t, name, got, test.want)
	}
	// On the first of a month it can start at once, and a yen is counted in hundreds.
	f.Clock.Set(at(time.April, 1))
	draft := good()
	draft.Start.FirstDay = day(time.April, 1)
	draft.Actions[0] = workflows.Action{Kind: workflows.ActionRoundUp, FromAccountID: "yen", ToAccountID: "more", Step: 5}
	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{ID: "more", Name: "More yen", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "JPY"})
	ramen := purchase("1", "Ramen", 0)
	ramen.AccountID, ramen.Amount = "yen", money.New(-1230, "JPY")
	kerneltest.Seed(t, f, kernel.Transactions, ramen)
	must[kernel.Receipt](t)(api.Add(t.Context(), draft))
	got := detailsOf(t, api, workflows.RoundUpID)
	same(t, "yen", acts(got.Now), []string{"roundUp|would|Yen account > More yen|270 JPY"})
	if !got.NextDay.Equal(day(time.April, 1)) || got.Draft.Actions[0].Step != 5 {
		t.Errorf("got %+v", got)
	}
	// While it is off, the month passes. Turned on again, it waits for the next one.
	must[kernel.Receipt](t)(api.SetOn(t.Context(), workflows.RoundUpID, false))
	if p := lists(t, api); len(p.Off) != 1 || !p.Off[0].NextDay.IsZero() {
		t.Errorf("got %+v", p)
	}
	must[kernel.Receipt](t)(api.SetOn(t.Context(), workflows.RoundUpID, true))
	if again := must[kernel.Receipt](t)(api.SetOn(t.Context(), workflows.RoundUpID, true)); len(again.Changes) != 0 {
		t.Error("turning it on twice changed something")
	}
	if p := lists(t, api); len(p.On) != 1 || !p.On[0].NextDay.Equal(day(time.May, 1)) {
		t.Errorf("got %+v", p)
	}
	form := formOf(t, api, workflows.Seed{WorkflowID: workflows.RoundUpID})
	form.Draft.Actions[0].Step = 7
	if _, err := api.Edit(t.Context(), workflows.Edit{Draft: form.Draft, Stamp: form.Stamp}); len(codes(t, err)) != 1 {
		t.Errorf("got %v", err)
	}
}

func TestSpareMoneyIsListedButSetUpElsewhere(t *testing.T) {
	f, api := members(t)
	preferences(t, f, `{"sweepEnabled":true,"sweepFromAccountId":"checking","sweepToAccountId":"savings","sweepBufferMinor":20000,"sweepLastPeriod":"2026-02"}`)
	kerneltest.Seed(t, f, kernel.Transactions, purchase("1", "Pay", 100000))
	got := detailsOf(t, api, workflows.SpareMoneyID)
	keep := usd(20000)
	if got.Name != "" || !got.On || !got.NextDay.Equal(day(time.March, 18)) || !got.CanRun ||
		!reflect.DeepEqual(got.Draft.Actions, []workflows.Action{{Kind: workflows.ActionSpareMoney, FromAccountID: "checking", ToAccountID: "savings", Amount: &keep}}) {
		t.Errorf("got %+v", got)
	}
	same(t, "what it would do", acts(got.Now), []string{"spareMoney|would|Checking > Savings|80000 USD"})
	draft := got.Draft
	for name, err := range map[string]error{
		"form": second(api.Form(t.Context(), workflows.Seed{WorkflowID: workflows.SpareMoneyID})), "add": second(api.Add(t.Context(), draft)),
		"edit": second(api.Edit(t.Context(), workflows.Edit{Draft: draft})), "remove": second(api.Remove(t.Context(), workflows.SpareMoneyID)),
	} {
		if !slices.Equal(codes(t, err), []string{"id " + workflows.ProblemElsewhere}) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if err := second(api.Form(t.Context(), workflows.Seed{CopyID: workflows.SpareMoneyID})); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("got %v", err)
	}
	ran := must[workflows.Ran](t)(api.Run(t.Context(), workflows.SpareMoneyID, "press"))
	same(t, "by hand", acts(ran.Run), []string{"spareMoney|done|Checking > Savings|80000 USD"})
	must[kernel.Receipt](t)(api.SetOn(t.Context(), workflows.SpareMoneyID, false))
	must[kernel.Receipt](t)(api.SetOn(t.Context(), workflows.SpareMoneyID, true))
	if row := lists(t, api).On[0]; !row.NextDay.Equal(day(time.April, 1)) {
		t.Errorf("got %+v", row)
	}

	// Without anything to spare nothing moves, and without a target it cannot run.
	f.Clock.Set(at(time.April, 2))
	nothing := must[workflows.Ran](t)(api.Run(t.Context(), workflows.SpareMoneyID, "april"))
	same(t, "nothing left", acts(nothing.Run), []string{"spareMoney|skipped|nothingToMove|Checking > Savings"})
	savings := find(t, f, kernel.Accounts, "savings")
	savings.Archived = true
	put(t, f, kernel.Accounts, savings)
	p := lists(t, api)
	if len(p.Failed) != 1 || p.Failed[0].Reason != workflows.ProblemAccountUnusable || p.On[0].CanRun {
		t.Errorf("got %+v", p)
	}
	closed := must[workflows.Ran](t)(api.Run(t.Context(), workflows.SpareMoneyID, "closed"))
	same(t, "a closed account", acts(closed.Run), []string{"failed ", "spareMoney|failed|accountUnusable|Checking > Savings"})
	must[kernel.Receipt](t)(api.SetOn(t.Context(), workflows.SpareMoneyID, false))
	if _, err := api.SetOn(t.Context(), workflows.SpareMoneyID, true); !slices.Equal(codes(t, err), []string{"actions.0.toAccountId " + workflows.ProblemAccountUnusable}) {
		t.Errorf("got %v", err)
	}
}

// The workflow moved what a bill of the same month needed, and Goals said at the same time that it was not free.
func TestSpareMoneyLeavesWhatIsStillToPay(t *testing.T) {
	f, api := members(t)
	preferences(t, f, `{"sweepEnabled":true,"sweepFromAccountId":"checking","sweepToAccountId":"savings","sweepBufferMinor":20000,"sweepLastPeriod":"2026-02"}`)
	rent := domain.Recurring{ID: "rent", Label: "Rent", Amount: usd(-30000), Cadence: domain.CadenceYearly, NextDue: day(time.March, 28), AccountID: "checking"}
	kerneltest.Seed(t, f, kernel.Transactions, purchase("1", "Pay", 100000))
	put(t, f, kernel.Recurring, rent)
	same(t, "with a bill", acts(detailsOf(t, api, workflows.SpareMoneyID).Now), []string{"spareMoney|would|Checking > Savings|50000 USD"})
	rent.Amount = money.New(-30000, "JPY")
	put(t, f, kernel.Recurring, rent)
	same(t, "with a bill that has no rate", acts(detailsOf(t, api, workflows.SpareMoneyID).Now), []string{"failed ", "spareMoney|failed|noBalance|Checking > Savings"})
}

// Accounts moves the money when the app starts and keeps no run. The transactions tell.
func TestWhatAccountsMovedIsListed(t *testing.T) {
	f, api := members(t)
	preferences(t, f, `{"roundUpEnabled":true,"roundUpFromAccountId":"checking","roundUpToAccountId":"euro","roundUpGranularityMinor":100,"roundUpLastPeriod":"2026-03"}`)
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.25})}
	rows, err := transfer.Build(find(t, f, kernel.Accounts, "checking"), find(t, f, kernel.Accounts, "euro"),
		transfer.Details{ID: "monthly-round-up|2026-02", Amount: 500, Date: day(time.February, 3)}, rates)
	if err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, f, kernel.Transactions, rows.All()...)
	runs := must[workflows.Runs](t)(api.Runs(t.Context(), 10))
	if len(runs.Runs) != 1 || runs.Runs[0].WorkflowID != workflows.RoundUpID || !runs.Runs[0].Day.Equal(day(time.February, 3)) {
		t.Fatalf("got %+v", runs)
	}
	same(t, "what it moved", acts(runs.Runs[0]), []string{"roundUp|done|Checking > Euro account|500 USD|400 EUR"})
	if row := lists(t, api).On[0]; !row.LastDay.Equal(day(time.February, 3)) {
		t.Errorf("got %+v", row)
	}
}

func TestConditionsAreTakenApartAndPutTogether(t *testing.T) {
	amount := func(minor int64) *money.Money { m := usd(minor); return &m }
	number := func(hundredths int) *int { return &hundredths }
	for condition, want := range map[string]*workflows.Clause{
		"":                                   nil,
		"txn_abs > 500.00":                   {Name: "txn_abs", Is: workflows.More, Amount: amount(50000)},
		"net_worth < -12.50":                 {Name: "net_worth", Is: workflows.Less, Amount: amount(-1250)},
		"net_worth == 3.00":                  {Name: "net_worth", Is: workflows.Equal, Amount: amount(300)},
		"txn_vs_typical > 1.15":              {Name: "txn_vs_typical", Is: workflows.More, Hundredths: number(115)},
		"cf_txn_miles < 10.00":               {Name: "cf_txn_miles", Is: workflows.Less, Hundredths: number(1000)},
		`contains(txn_payee, "Shop")`:        {Name: "txn_payee", Is: workflows.Contains, Text: "Shop"},
		`lower(cf_txn_trip) == lower("Rom")`: {Name: "cf_txn_trip", Is: workflows.Equal, Text: "Rom"},
		// What a form cannot show stays a formula.
		"net_worth > liquid_cash":               nil,
		"5 < net_worth":                         nil,
		"net_worth >= 5":                        nil,
		"net_worth > 5.001":                     nil,
		"txn_vs_typical > 1.155":                nil,
		`txn_payee == "Shop"`:                   nil,
		`contains(txn_payee, " ")`:              nil,
		`contains(txn_payee, txn_desc)`:         nil,
		`lower(txn_payee) == "shop"`:            nil,
		"if(net_worth > 1, 1, 0)":               nil,
		"net_worth > 1 && txn_abs > 1":          nil,
		"abs(txn_amount) > 5":                   nil,
		`contains(net_worth, "x")`:              nil,
		"month == 3":                            nil,
		`lower(txn_payee) == lower("a") && 1>0`: nil,
	} {
		f, api := members(t, flow("w", workflow.TriggerTxnAdded, when(condition), notify("x")))
		kerneltest.Seed(t, f, kernel.CustomFields,
			customfields.Def{ID: "1", EntityType: "transaction", Key: "trip", Label: "Trip", Type: customfields.TypeText},
			customfields.Def{ID: "2", EntityType: "transaction", Key: "miles", Label: "Miles", Type: customfields.TypeNumber},
			customfields.Def{ID: "3", EntityType: "transaction", Key: "work", Label: "Work", Type: customfields.TypeBool})
		form := formOf(t, api, workflows.Seed{WorkflowID: "w"})
		formula := condition
		if want != nil {
			formula = ""
		}
		if !reflect.DeepEqual(form.Draft.Only, want) || form.Draft.Formula != formula {
			t.Errorf("%s: got %+v and %q", condition, form.Draft.Only, form.Draft.Formula)
			continue
		}
		if want == nil {
			continue
		}
		form.Draft.Name = "Other"
		must[kernel.Receipt](t)(api.Edit(t.Context(), workflows.Edit{Draft: form.Draft, Stamp: form.Stamp}))
		if got := find(t, f, kernel.Workflows, "w").Condition; got != condition {
			t.Errorf("%s was saved as %s", condition, got)
		}
	}
}

func TestAComparisonNeedsAValue(t *testing.T) {
	_, api := members(t)
	euro, five := money.New(5, "EUR"), 500
	for want, clause := range map[string]workflows.Clause{
		"only.name unknown":         {Name: "gone", Is: workflows.More},
		"only.amount condition":     {Name: "net_worth", Is: workflows.More, Amount: &euro},
		"only.hundredths condition": {Name: "txn_vs_typical", Is: workflows.More},
		"only.is condition":         {Name: "txn_vs_typical", Is: workflows.Contains, Hundredths: &five},
		"only.text condition":       {Name: "txn_payee", Is: workflows.Equal, Text: `a "b"`},
	} {
		draft := workflows.Draft{ID: "x", Name: "X", Start: workflows.Start{Kind: workflow.TriggerTxnAdded}, Only: &clause,
			Actions: []workflows.Action{{Kind: workflow.ActionNotify, Text: "x"}}}
		if _, err := api.Add(t.Context(), draft); !slices.Equal(codes(t, err), []string{strings.Replace(want, " ", " workflows.problem.", 1)}) {
			t.Errorf("%s: got %v", want, err)
		}
	}
	words := workflows.Draft{ID: "x", Name: "X", Start: workflows.Start{Kind: workflow.TriggerTxnAdded}, Only: &workflows.Clause{Name: "txn_payee", Is: workflows.More, Text: "a"},
		Actions: []workflows.Action{{Kind: workflow.ActionNotify, Text: "x"}}}
	if _, err := api.Add(t.Context(), words); !slices.Equal(codes(t, err), []string{"only.is " + workflows.ProblemCondition}) {
		t.Errorf("got %v", err)
	}
}

func TestAFormOffersWhatItsFieldsCanChoose(t *testing.T) {
	f, api := members(t, flow("pay", workflow.TriggerManual, move("checking", "old", 5, "")))
	kerneltest.Seed(t, f, kernel.Molecules, domain.Molecule{Name: "cushion", Title: "Our cushion", Formula: "liquid_cash - 100"})
	kerneltest.Seed(t, f, kernel.CustomFields, customfields.Def{ID: "1", EntityType: "transaction", Key: "trip", Label: "Trip", Type: customfields.TypeText})
	tagged := purchase("1", "Shop", -5)
	tagged.Tags = []string{"zoo", " Art ", "zoo", ""}
	kerneltest.Seed(t, f, kernel.Transactions, tagged)
	form := formOf(t, api, workflows.Seed{})
	names := func(list []workflows.Choice) []string {
		var out []string
		for _, one := range list {
			out = append(out, strings.TrimSpace(one.Name+" "+one.Currency))
		}
		return out
	}
	same(t, "accounts", names(form.Accounts), []string{"Checking USD", "Euro account EUR", "Savings USD", "Yen account JPY"})
	same(t, "categories", names(form.Categories), []string{"Food", "Fun"})
	same(t, "tags", form.Tags, []string{"Art", "zoo"})
	found := map[string]workflows.Compared{}
	for _, one := range form.Figures {
		if _, twice := found[one.Name]; twice {
			t.Errorf("%s is there twice", one.Name)
		}
		found[one.Name] = one
	}
	for _, want := range []workflows.Compared{
		{Name: "net_worth", Code: "studio.figure.net_worth", Kind: workflows.Amount},
		{Name: "budget_food_spent", Code: "studio.figure.budget.spent", Args: []any{"Food"}, Kind: workflows.Amount},
		{Name: "cushion", Title: "Our cushion", Kind: workflows.Amount},
		{Name: "txn_abs", Code: "workflows.figure.txn_abs", Args: []any{"USD"}, Kind: workflows.Amount, OfTransaction: true},
		{Name: "txn_payee", Code: "workflows.figure.txn_payee", Kind: workflows.Words, OfTransaction: true},
		{Name: "cf_txn_trip", Title: "Trip", Kind: workflows.Words, OfTransaction: true},
	} {
		if got := found[want.Name]; !reflect.DeepEqual(got, want) {
			t.Errorf("got  %+v\nwant %+v", got, want)
		}
	}
	if _, there := found["month"]; there {
		t.Error("a month cannot be compared with a value")
	}
	if named := formOf(t, api, workflows.Seed{WorkflowID: "pay"}); len(named.Accounts) != 5 {
		t.Errorf("the account it names is missing: %+v", named.Accounts)
	}
	twin := formOf(t, api, workflows.Seed{CopyID: "pay"})
	if twin.Draft.ID == "pay" || twin.Draft.Name != "Name of pay" || !twin.Draft.On || twin.Stamp != "" {
		t.Errorf("got %+v", twin.Draft)
	}
	for _, seed := range []workflows.Seed{{WorkflowID: "nobody"}, {CopyID: "nobody"}, {WorkflowID: workflows.RoundUpID}} {
		if _, err := api.Form(t.Context(), seed); !errors.Is(err, kernel.ErrNotFound) {
			t.Errorf("%+v: got %v", seed, err)
		}
	}
}

// A dinar has a thousand fils, so that rounding up to 5 dinars is rounding up to 5000.
func TestARoundUpCountsInTheUnitsOfTheAccount(t *testing.T) {
	f, api := members(t)
	f.Clock.Set(at(time.April, 1))
	kerneltest.Seed(t, f, kernel.Accounts,
		domain.Account{ID: "dinar", Name: "Dinar", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "KWD", OpeningBalance: money.New(90_000, "KWD")},
		domain.Account{ID: "more", Name: "More dinar", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "KWD"})
	lunch := purchase("1", "Lunch", 0)
	lunch.AccountID, lunch.Amount = "dinar", money.New(-3250, "KWD")
	kerneltest.Seed(t, f, kernel.Transactions, lunch)
	draft := formOf(t, api, workflows.Seed{ReadyID: workflows.RoundUpID}).Draft
	draft.Start.FirstDay = day(time.April, 1)
	draft.Actions[0] = workflows.Action{Kind: workflows.ActionRoundUp, FromAccountID: "dinar", ToAccountID: "more", Step: 5}
	must[kernel.Receipt](t)(api.Add(t.Context(), draft))
	got := detailsOf(t, api, workflows.RoundUpID)
	same(t, "dinar", acts(got.Now), []string{"roundUp|would|Dinar > More dinar|1750 KWD"})
	if got.Draft.Actions[0].Step != 5 {
		t.Errorf("the size came back as %d", got.Draft.Actions[0].Step)
	}
}
