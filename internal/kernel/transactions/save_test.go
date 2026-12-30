// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rules"
)

func TestAdd(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Rules, rules.Rule{ID: "cinema", Match: "cinema", SetCategoryID: "fun", SetTags: []string{"Out"}})
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "trip", Name: "Paris", Start: day(9)})
	draft := transactions.Draft{ID: "new", Amount: size(9_50), Payee: " Cinema ", AccountID: "checking", Day: day(17), Note: " late ",
		Tags: []string{"a", " A", ""}, MemberIDs: []string{"ana"}, EventID: "trip", Cleared: true}
	done(t)(api.Add(t.Context(), draft))
	got := record(t, f, kernel.Transactions, "new")
	same(t, "saved", []any{got.Amount, got.Payee, got.Desc, got.CategoryID, got.Note, got.Source, got.Owners(), got.Cleared, got.ClearedAt.IsZero(), got.Reviewed},
		[]any{usd(-9_50), "Cinema", "Cinema", "fun", "late", domain.TxnSourceManual, []string{"ana"}, true, false, false})
	same(t, "tags", got.Tags, []string{"a"}) // the rule has others, and a person chose these
	same(t, "event", exists(t, f, kernel.TxnLinks, "event-trip-new"), true)

	// Saving it again is no second transaction, and a changed one is not saved over it.
	done(t)(api.Add(t.Context(), draft))
	draft.Amount = size(10_00)
	if _, err := api.Add(t.Context(), draft); err == nil {
		t.Error("the id was used twice")
	}

	// What a person chose stays, and what always went to one category goes there again.
	done(t)(api.Add(t.Context(), transactions.Draft{ID: "chosen", Amount: size(8_00), Payee: "Cinema", CategoryID: "food", AccountID: "checking", Day: day(17)}))
	same(t, "chosen", record(t, f, kernel.Transactions, "chosen").CategoryID, "food")
	done(t)(api.Add(t.Context(), transactions.Draft{ID: "again", Amount: size(8_00), Payee: "whole foods", AccountID: "checking", Day: day(17)}))
	same(t, "again", record(t, f, kernel.Transactions, "again").CategoryID, "groceries")
	done(t)(api.Add(t.Context(), transactions.Draft{ID: "nameless", Amount: size(8_00), CategoryID: "pay", ComesIn: true, AccountID: "card", Day: day(17)}))
	got = record(t, f, kernel.Transactions, "nameless")
	same(t, "nameless", []any{got.Desc, got.Amount, got.Reviewed}, []any{"Salary", usd(8_00), true})
}

func TestAddProblems(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.CustomFields, customfields.Def{ID: "f", EntityType: "transaction", Key: "trip", Label: "Trip", Type: customfields.TypeText, Required: true})
	good := transactions.Draft{ID: "new", Amount: size(1_00), Payee: "Shop", CategoryID: "food", AccountID: "checking", Day: day(17), Custom: map[string]any{"trip": "x"}}
	tests := map[string]struct {
		change func(*transactions.Draft)
		want   string
	}{
		"no amount":        {func(d *transactions.Draft) { d.Amount = nil }, transactions.ProblemAmount},
		"nothing":          {func(d *transactions.Draft) { d.Amount = size(0) }, transactions.ProblemAmount},
		"no day":           {func(d *transactions.Draft) { d.Day = time.Time{} }, transactions.ProblemDay},
		"no payee":         {func(d *transactions.Draft) { d.Payee, d.CategoryID = " ", "" }, transactions.ProblemPayee},
		"no account":       {func(d *transactions.Draft) { d.AccountID = "gone" }, transactions.ProblemAccount},
		"archived account": {func(d *transactions.Draft) { d.AccountID = "old" }, transactions.ProblemAccount},
		"other currency":   {func(d *transactions.Draft) { d.AccountID = "euro" }, transactions.ProblemCurrency},
		"no category":      {func(d *transactions.Draft) { d.CategoryID = "" }, transactions.ProblemCategory},
		"gone category":    {func(d *transactions.Draft) { d.CategoryID = "gone" }, transactions.ProblemCategory},
		"income category":  {func(d *transactions.Draft) { d.CategoryID = "pay" }, transactions.ProblemDirection},
		"member":           {func(d *transactions.Draft) { d.MemberIDs = []string{"gone"} }, transactions.ProblemMember},
		"event":            {func(d *transactions.Draft) { d.EventID = "gone" }, transactions.ProblemEvent},
		"nameless event":   {func(d *transactions.Draft) { d.NewEvent = &transactions.Choice{ID: "e", Name: " "} }, transactions.ProblemEventName},
		"own field":        {func(d *transactions.Draft) { d.Custom = nil }, transactions.ProblemCustom},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			draft := good
			test.change(&draft)
			refused(t, test.want)(api.Add(t.Context(), draft))
		})
	}
	same(t, "nothing saved", exists(t, f, kernel.Transactions, "new"), false)
}

func form(t testing.TB, api transactions.API, id string) transactions.Form {
	t.Helper()
	out, err := api.Form(t.Context(), id, transactions.Seed{})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEdit(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "trip", Name: "Paris", Start: day(9)}, domain.Event{ID: "home", Name: "Home", Start: day(9)})
	edit := form(t, api, "whole-1")
	before := f.Store.Dump()
	same(t, "saved as it was", len(done(t)(api.Edit(t.Context(), edit.Edit)).Changes), 0)
	same(t, "nothing changed", f.Store.Dump(), before)

	edit.Payee, edit.EventID, edit.Draft.Tags = "Corner shop", "trip", []string{"new"}
	done(t)(api.Edit(t.Context(), edit.Edit))
	got := record(t, f, kernel.Transactions, "whole-1")
	same(t, "what the bank wrote stays", []any{got.Payee, got.Desc, got.Amount, got.Tags}, []any{"Corner shop", "WHOLEFDS 123", usd(-40_00), []string{"new"}})
	if _, err := api.Edit(t.Context(), edit.Edit); err == nil {
		t.Error("an old form was saved")
	}
	edit = form(t, api, "whole-1")
	same(t, "event", edit.EventID, "trip")
	edit.EventID = "home"
	done(t)(api.Edit(t.Context(), edit.Edit))
	same(t, "one event", []bool{exists(t, f, kernel.TxnLinks, "event-trip-whole-1"), exists(t, f, kernel.TxnLinks, "event-home-whole-1")}, []bool{false, true})
	edit = form(t, api, "whole-1")
	edit.EventID = ""
	done(t)(api.Edit(t.Context(), edit.Edit))
	same(t, "no event", exists(t, f, kernel.TxnLinks, "event-home-whole-1"), false)
	same(t, "taken out of both", []bool{exists(t, f, kernel.TxnLinks, "notevent-trip-whole-1"), exists(t, f, kernel.TxnLinks, "notevent-home-whole-1")}, []bool{true, true})

	split := form(t, api, "split")
	same(t, "a split", split.Split, true)
	split.Amount = size(50_01)
	done(t)(api.Edit(t.Context(), split.Edit))
	got = record(t, f, kernel.Transactions, "split")
	same(t, "parts", []any{got.Splits[0].Amount.Amount + got.Splits[1].Amount.Amount, got.Splits[1].Amount}, []any{int64(-50_01), usd(-20_00)})

	other := form(t, api, "mystery")
	other.Payee, other.CategoryID = "Gift shop", "fun"
	done(t)(api.Edit(t.Context(), other.Edit))
	same(t, "written by hand", record(t, f, kernel.Transactions, "mystery").Desc, "Gift shop")
	refused(t, transactions.ProblemAmount, transactions.ProblemDay)(func() (kernel.Receipt, error) {
		bad := form(t, api, "mystery").Edit
		bad.Amount, bad.Day = nil, time.Time{}
		return api.Edit(t.Context(), bad)
	}())
}

func TestEditKeepsOwnFieldsThatTheFormDoesNotShow(t *testing.T) {
	f, api := household(t)
	x := record(t, f, kernel.Transactions, "mystery")
	x.ID, x.Custom = "custom", map[string]any{"hidden": "kept", "shown": "old", "gone": "old"}
	kerneltest.Seed(t, f, kernel.Transactions, x)
	edit := form(t, api, "custom")
	edit.Custom, edit.CategoryID = map[string]any{"shown": "new", "gone": nil}, "fun"
	done(t)(api.Edit(t.Context(), edit.Edit))
	same(t, "custom", record(t, f, kernel.Transactions, "custom").Custom, map[string]any{"hidden": "kept", "shown": "new"})
}

func TestEditTransfer(t *testing.T) {
	f, api := household(t)
	edit := form(t, api, "in") // the form shows the side the money left
	same(t, "form", []any{edit.ID, edit.Transfer, edit.OtherAccount, edit.TwoCurrency, *edit.Amount}, []any{"out", true, "Savings", false, usd(100_00)})
	edit.Amount, edit.Day, edit.Note, edit.Cleared, edit.LeftOut = size(120_00), day(9), "more", true, true
	done(t)(api.Edit(t.Context(), edit.Edit))
	out, in := record(t, f, kernel.Transactions, "out"), record(t, f, kernel.Transactions, "in")
	same(t, "both", []any{out.Amount, in.Amount, out.Date, in.Date, in.Note, in.Cleared, in.ExcludeFromReports}, []any{usd(-120_00), usd(120_00), day(9), day(9), "more", true, true})

	edit = form(t, api, "out")
	edit.AccountID = "savings"
	refused(t, transactions.ProblemPairSame)(api.Edit(t.Context(), edit.Edit))
	edit.AccountID = "card"
	done(t)(api.Edit(t.Context(), edit.Edit))
	out, in = record(t, f, kernel.Transactions, "out"), record(t, f, kernel.Transactions, "in")
	same(t, "from the card", []any{out.AccountID, out.Amount, in.TransferAccountID, in.Amount}, []any{"card", usd(-120_00), "card", usd(120_00)})

	lone := form(t, api, "lone")
	lone.Amount = size(30_00)
	done(t)(api.Edit(t.Context(), lone.Edit))
	same(t, "without a side", record(t, f, kernel.Transactions, "lone").Amount, usd(-30_00))
}

func TestEditTransferNoteKeepsOtherSideCleared(t *testing.T) {
	t.Run("reconciled incoming side stays cleared when editing note", func(t *testing.T) {
		f, api := household(t)
		in := record(t, f, kernel.Transactions, "in")
		in = in.MarkCleared(true, day(10))
		kerneltest.Seed(t, f, kernel.Transactions, in)
		sav := record(t, f, kernel.Accounts, "savings")
		sav.Reconciliations = []domain.Reconciliation{{At: day(11), StatementDate: day(10), StatementBalance: usd(100_00)}}
		kerneltest.Seed(t, f, kernel.Accounts, sav)

		edit := form(t, api, "in")
		same(t, "form cleared from leaving side", edit.Cleared, false)
		edit.Note = "Emergency buffer"
		done(t)(api.Edit(t.Context(), edit.Edit))

		gotOut := record(t, f, kernel.Transactions, "out")
		gotIn := record(t, f, kernel.Transactions, "in")
		same(t, "cleared preserved", []bool{gotOut.Cleared, gotIn.Cleared}, []bool{false, true})
		same(t, "note synced", []string{gotOut.Note, gotIn.Note}, []string{"Emergency buffer", "Emergency buffer"})
		same(t, "reconciliation intact", len(record(t, f, kernel.Accounts, "savings").Reconciliations), 1)
	})

	t.Run("uncleared incoming side stays uncleared when outgoing side is cleared", func(t *testing.T) {
		f, api := household(t)
		out := record(t, f, kernel.Transactions, "out")
		out = out.MarkCleared(true, day(10))
		kerneltest.Seed(t, f, kernel.Transactions, out)

		edit := form(t, api, "out")
		same(t, "form cleared", edit.Cleared, true)
		edit.Note = "Checked"
		done(t)(api.Edit(t.Context(), edit.Edit))

		gotOut := record(t, f, kernel.Transactions, "out")
		gotIn := record(t, f, kernel.Transactions, "in")
		same(t, "cleared preserved", []bool{gotOut.Cleared, gotIn.Cleared}, []bool{true, false})
	})
}

func TestEditTransferBetweenCurrencies(t *testing.T) {
	f, api := household(t)
	done(t)(api.MakeTransfer(t.Context(), transactions.Pairing{Transaction: refs(t, api, "mystery")[0], NewID: "euros", AccountID: "euro", Received: eur(11_00)}))
	edit := form(t, api, "mystery")
	same(t, "form", []any{edit.TwoCurrency, *edit.Received}, []any{true, *eur(11_00)})
	edit.Amount, edit.Received = size(24_00), nil
	refused(t, transactions.ProblemReceived)(api.Edit(t.Context(), edit.Edit))
	edit.Received = eur(22_00)
	done(t)(api.Edit(t.Context(), edit.Edit))
	same(t, "received", record(t, f, kernel.Transactions, "euros").Amount, *eur(22_00))
}

func eur(minor int64) *money.Money { m := money.New(minor, "EUR"); return &m }

func TestNewForm(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Events, domain.Event{ID: "trip", Name: "Paris", Start: day(9)})
	blank := form(t, api, "")
	same(t, "blank", []any{blank.AccountID, blank.Day, blank.Amount == nil, len(blank.Accounts), len(blank.Spending), len(blank.Income), blank.Payees[0].Name},
		[]any{"checking", day(18), true, 5, 3, 1, "Concert"})
	seed := transactions.Seed{AccountID: "card", CategoryID: "pay", EventID: "trip", MemberIDs: []string{"ana", "gone"}, Payee: "Boss", Amount: size(-5_00), Day: day(2)}
	filled, err := api.Form(t.Context(), "", seed)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "seeded", []any{filled.AccountID, filled.CategoryID, filled.EventID, filled.MemberIDs, filled.Payee, *filled.Amount, filled.ComesIn, filled.Day},
		[]any{"card", "pay", "trip", []string{"ana"}, "Boss", usd(5_00), false, day(2)})
	filled, err = api.Form(t.Context(), "", transactions.Seed{Line: "12.50 whole foods yesterday", AccountID: "gone", EventID: "gone"})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "from a line", []any{*filled.Amount, filled.Payee, filled.Day, filled.AccountID, filled.EventID}, []any{usd(12_50), "Whole Foods", day(17), "checking", ""})
	filled, err = api.Form(t.Context(), "", transactions.Seed{Amount: size(5_00), AccountID: "euro"})
	if err != nil || filled.Amount != nil {
		t.Errorf("an amount of another currency was filled in: %v %v", filled.Amount, err)
	}
	if _, err := api.Form(t.Context(), "gone", transactions.Seed{}); err == nil {
		t.Error("a transaction that is gone has a form")
	}
}

func TestReadAndAddLine(t *testing.T) {
	f, api := household(t)
	got, err := api.Read(t.Context(), "42 whole foods yesterday")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "read", got, transactions.Reading{Amount: size(42_00), Payee: "Whole Foods", Day: day(17), Category: "Groceries", Account: "Checking"})
	if got, err = api.Read(t.Context(), "whole foods"); err != nil || got.Amount != nil {
		t.Errorf("read an amount: %v %v", got, err)
	}
	done(t)(api.AddLine(t.Context(), "line", "42 whole foods yesterday", false))
	line := record(t, f, kernel.Transactions, "line")
	same(t, "added", []any{line.Amount, line.Payee, line.Date, line.CategoryID}, []any{usd(-42_00), "Whole Foods", day(17), "groceries"})
	kerneltest.Seed(t, f, kernel.Rules, rules.Rule{ID: "sam", Match: "uncle sam", SetCategoryID: "fun"})
	done(t)(api.AddLine(t.Context(), "typed", "7 Uncle Sam yesterday", true))
	typed := record(t, f, kernel.Transactions, "typed")
	same(t, "as typed", []any{typed.Amount, typed.Payee, typed.Date}, []any{usd(-7_00), "Uncle Sam yesterday", day(18)})
	refused(t, transactions.ProblemNoAmount)(api.AddLine(t.Context(), "none", "whole foods", false))
}

// TestEditCurrencyConsistencyRefused verifies Edit and Split refuse cross-currency changes rather
// than creating unbalanced books or silently ignoring account changes.
func TestEditCurrencyConsistencyRefused(t *testing.T) {
	f, api := household(t)

	// 1. Paired USD transfer moved to a EUR account must be refused without touching either leg.
	paired := form(t, api, "out").Edit
	paired.AccountID, paired.Amount = "euro", eur(100_00)
	refused(t, transactions.ProblemCurrency)(api.Edit(t.Context(), paired))
	same(t, "paired out unchanged", record(t, f, kernel.Transactions, "out").Amount, usd(-100_00))
	same(t, "paired in unchanged", record(t, f, kernel.Transactions, "in").Amount, usd(100_00))

	// 2. Unpaired USD transfer moved to a EUR account must be refused without relabeling currency.
	lone := form(t, api, "lone").Edit
	lone.AccountID, lone.Amount = "euro", eur(25_00)
	refused(t, transactions.ProblemCurrency)(api.Edit(t.Context(), lone))
	gotLone := record(t, f, kernel.Transactions, "lone")
	same(t, "lone unchanged", []any{gotLone.AccountID, gotLone.Amount}, []any{"checking", usd(-25_00)})

	// Unpaired transfer moved to its own other account is refused; same-currency move updates account.
	lone = form(t, api, "lone").Edit
	lone.AccountID = "savings"
	refused(t, transactions.ProblemPairSame)(api.Edit(t.Context(), lone))
	lone.AccountID = "card"
	done(t)(api.Edit(t.Context(), lone))
	same(t, "lone moved same currency", record(t, f, kernel.Transactions, "lone").AccountID, "card")

	// 3. Split USD transaction moved to a EUR account must be refused with parts intact in USD.
	split := form(t, api, "split").Edit
	split.AccountID, split.Amount = "euro", eur(100_00)
	refused(t, transactions.ProblemCurrency)(api.Edit(t.Context(), split))
	gotSplit := record(t, f, kernel.Transactions, "split")
	same(t, "split unchanged", []any{gotSplit.AccountID, gotSplit.Amount, gotSplit.Splits[0].Amount}, []any{"checking", usd(-100_00), usd(-60_00)})

	// 4. Refunded USD purchase and USD refund moved to a EUR account must be refused.
	purchase := form(t, api, "shoes").Edit
	purchase.AccountID, purchase.Amount = "euro", eur(80_00)
	refused(t, transactions.ProblemLinkCurrency)(api.Edit(t.Context(), purchase))
	same(t, "purchase unchanged", record(t, f, kernel.Transactions, "shoes").AccountID, "checking")

	refund := form(t, api, "shoes-back").Edit
	refund.AccountID, refund.Amount, refund.CategoryID = "euro", eur(30_00), "fun"
	refused(t, transactions.ProblemLinkCurrency)(api.Edit(t.Context(), refund))
	same(t, "refund unchanged", record(t, f, kernel.Transactions, "shoes-back").AccountID, "checking")

	// 5. Split line in a foreign currency must be refused by both CheckSplit and Split.
	badSplit := transactions.Split{
		Ref: refs(t, api, "mystery")[0],
		Lines: []transactions.SplitLine{
			{ID: "a", CategoryID: "food", Amount: size(6_00)},
			{ID: "b", CategoryID: "fun", Amount: eur(6_00)},
		},
	}
	if _, err := api.CheckSplit(t.Context(), badSplit); err == nil {
		t.Error("CheckSplit accepted a line in EUR for a USD transaction")
	}
	refused(t, transactions.ProblemCurrency)(api.Split(t.Context(), badSplit))
	same(t, "mystery not split", len(record(t, f, kernel.Transactions, "mystery").Splits), 0)
}

func TestSeedAmountText(t *testing.T) {
	_, api := household(t)
	usdForm, err := api.Form(t.Context(), "", transactions.Seed{AccountID: "checking", AmountText: "12.50"})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "usd amount text", *usdForm.Amount, usd(12_50))

	eurForm, err := api.Form(t.Context(), "", transactions.Seed{AccountID: "euro", AmountText: "12.50"})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "eur amount text", *eurForm.Amount, *eur(12_50))

	for _, raw := range []string{"", "not-a-number", "0", "-5"} {
		got, err := api.Form(t.Context(), "", transactions.Seed{AccountID: "checking", AmountText: raw})
		if err != nil {
			t.Fatal(err)
		}
		if got.Amount != nil {
			t.Errorf("AmountText=%q produced %v, want nil", raw, *got.Amount)
		}
	}

	explicit, err := api.Form(t.Context(), "", transactions.Seed{AccountID: "checking", Amount: size(99_00), AmountText: "12.50"})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "explicit amount wins", *explicit.Amount, usd(99_00))
}

func TestFormDirectionAndPayeeHelpers(t *testing.T) {
	_, api := household(t)
	// Normal payment keeps spending category when toggled to incoming money (for shop refunds).
	normal := form(t, api, "whole-1")
	same(t, "normal IsRefund", normal.IsRefund, false)
	normal.SetDirection(&normal.Draft, true)
	same(t, "kept expense on income refund", normal.CategoryID, "groceries")

	// Linked refund keeps expense categories when ComesIn is true.
	refund := form(t, api, "shoes-back")
	same(t, "refund IsRefund", refund.IsRefund, true)
	refund.CategoryID = "fun"
	refund.SetDirection(&refund.Draft, true)
	same(t, "kept expense on refund", refund.CategoryID, "fun")
	hasFun := false
	for _, c := range refund.Categories(true) {
		if c.ID == "fun" {
			hasFun = true
		}
	}
	same(t, "refund income choices include expense", hasFun, true)

	// ApplyPayee fills unchanged fields and preserves fields the person already changed.
	blank := form(t, api, "")
	blank.Payees = []transactions.Payee{{Name: "Market", CategoryID: "groceries", AccountID: "card", ComesIn: false}}
	filled := transactions.Payee{CategoryID: blank.CategoryID, AccountID: blank.AccountID, ComesIn: blank.ComesIn}
	blank.AccountID = "savings" // user picked savings
	blank.ApplyPayee(&blank.Draft, filled, "Market")
	same(t, "payee applied", []any{blank.Payee, blank.CategoryID, blank.AccountID, blank.ComesIn}, []any{"Market", "groceries", "savings", false})
}

// Money that comes in under a category for spending counted as income unless somebody also used the switch
// or linked the purchase.
func TestACategoryForSpendingMeansMoneyBack(t *testing.T) {
	_, api := household(t)
	f := form(t, api, "")
	marked := func(what string, want bool) {
		t.Helper()
		same(t, what, []any{f.CategoryID, f.MoneyBack}, []any{f.CategoryID, want})
	}
	f.SetCategory(&f.Draft, "groceries")
	marked("a purchase", false)
	f.SetDirection(&f.Draft, true)
	marked("turned round", true)
	f.SetMoneyBack(&f.Draft, false)
	marked("switched off by a person", false)
	f.SetCategory(&f.Draft, "fun")
	marked("another category for spending", true)
	f.SetCategory(&f.Draft, "pay")
	marked("pay", false)
	f.Payees = []transactions.Payee{{Name: "Market", CategoryID: "groceries", ComesIn: true}}
	f.ApplyPayee(&f.Draft, transactions.Payee{CategoryID: f.CategoryID, AccountID: f.AccountID, ComesIn: f.ComesIn}, "Market")
	marked("as the last time from this shop", true)

	linked := form(t, api, "shoes-back")
	linked.SetCategory(&linked.Draft, "fun")
	same(t, "a linked refund needs no mark", linked.MoneyBack, false)
}

// A line that is typed is filed as the last time from the same shop, and counts as the form would count it.
func TestALineAboutARefundIsMoneyBack(t *testing.T) {
	f, api := household(t)
	done(t)(api.Add(t.Context(), transactions.Draft{
		ID: "first", AccountID: "checking", Day: day(10), Payee: "Boot Barn", CategoryID: "fun", Amount: size(30_00), ComesIn: true, MoneyBack: true,
	}))
	done(t)(api.AddLine(t.Context(), "second", "+12 Boot Barn", false))
	got := record(t, f, kernel.Transactions, "second")
	same(t, "the line", []any{got.Amount, got.CategoryID, got.MoneyBack}, []any{usd(12_00), "fun", true})
}

func TestAddIncomingRefundWithSpendingCategory(t *testing.T) {
	f, api := household(t)
	draft := transactions.Draft{
		ID:         "refund-1",
		Amount:     size(42_50),
		ComesIn:    true,
		Payee:      "Corner Shop",
		CategoryID: "fun",
		AccountID:  "checking",
		Day:        day(17),
	}
	done(t)(api.Add(t.Context(), draft))
	got := record(t, f, kernel.Transactions, "refund-1")
	same(t, "refund saved", []any{got.Amount, got.CategoryID}, []any{usd(42_50), "fun"})
}

func TestEditSplitIncomeToExpenseRefused(t *testing.T) {
	f, api := household(t)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "bonus", Name: "Bonus", Kind: domain.KindIncome})
	done(t)(api.Add(t.Context(), transactions.Draft{
		ID: "pay-split", AccountID: "checking", Day: day(10), Payee: "Employer",
		CategoryID: "pay", Amount: size(100_00), ComesIn: true,
	}))
	done(t)(api.Split(t.Context(), transactions.Split{
		Ref: refs(t, api, "pay-split")[0],
		Lines: []transactions.SplitLine{
			{ID: "1", CategoryID: "pay", Amount: size(60_00)},
			{ID: "2", CategoryID: "bonus", Amount: size(40_00)},
		},
	}))
	edit := form(t, api, "pay-split")
	edit.ComesIn = false
	refused(t, transactions.ProblemDirection)(api.Edit(t.Context(), edit.Edit))
	got := record(t, f, kernel.Transactions, "pay-split")
	if !got.Amount.IsPositive() {
		t.Fatalf("refused edit still flipped amount: %+v", got)
	}
}
