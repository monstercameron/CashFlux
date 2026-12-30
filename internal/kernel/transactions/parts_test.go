// SPDX-License-Identifier: MIT

package transactions_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

func share(hundredths int) *int { return &hundredths }

func splitForm(t testing.TB, api transactions.API, id string) transactions.SplitForm {
	t.Helper()
	out, err := api.SplitForm(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSplit(t *testing.T) {
	f, api := household(t)
	fresh := splitForm(t, api, "mystery")
	same(t, "two empty lines", []any{len(fresh.Lines), fresh.Lines[0].Amount == nil, fresh.Amount, fresh.IsSplit, fresh.AsBefore, len(fresh.Categories)}, []any{2, true, usd(12_00), false, false, 3})
	split := fresh.Split
	split.Lines = []transactions.SplitLine{{ID: "1", CategoryID: "food", Amount: size(5_00)}, {ID: "2", CategoryID: "fun", MemberID: "ana"}}
	check, err := api.CheckSplit(t.Context(), split)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "check", check, transactions.SplitCheck{Amounts: []money.Money{usd(5_00), usd(7_00)}, Rest: usd(7_00), Over: usd(0), Balanced: true})
	done(t)(api.Split(t.Context(), split))
	got := record(t, f, kernel.Transactions, "mystery")
	same(t, "saved", got.Splits, []domain.CategorySplit{{CategoryID: "food", Amount: usd(-5_00)}, {CategoryID: "fun", MemberID: "ana", Amount: usd(-7_00)}})
	same(t, "looked at", []any{got.Reviewed, got.CategoryID}, []any{true, ""})
	again := splitForm(t, api, "mystery")
	same(t, "as saved", []any{again.IsSplit, *again.Lines[1].Amount}, []any{true, usd(7_00)})

	again.Split.Lines = nil
	done(t)(api.Split(t.Context(), again.Split))
	got = record(t, f, kernel.Transactions, "mystery")
	same(t, "taken apart", []any{got.CategoryID, len(got.Splits)}, []any{"food", 0})

	next := spent("costco-2", "Costco", "", day(17), 50_00)
	kerneltest.Seed(t, f, kernel.Transactions, next)
	before := splitForm(t, api, "costco-2")
	same(t, "as before", []any{before.AsBefore, before.Lines[0].CategoryID, *before.Lines[0].Amount, before.Lines[1].MemberID, *before.Lines[1].Amount}, []any{true, "groceries", usd(30_00), "ben", usd(20_00)})
}

func TestSplitProblems(t *testing.T) {
	_, api := household(t)
	line := func(category string, amount *money.Money) transactions.SplitLine {
		return transactions.SplitLine{CategoryID: category, Amount: amount}
	}
	tests := map[string]struct {
		lines []transactions.SplitLine
		want  []string
	}{
		"one line":               {[]transactions.SplitLine{line("food", size(12_00))}, []string{transactions.ProblemSplitLines}},
		"two empty":              {[]transactions.SplitLine{line("food", nil), line("fun", nil)}, []string{transactions.ProblemSplitRest}},
		"short":                  {[]transactions.SplitLine{line("food", size(1_00)), line("fun", size(2_00))}, []string{transactions.ProblemSplitShort}},
		"over":                   {[]transactions.SplitLine{line("food", size(10_00)), line("fun", size(2_01))}, []string{transactions.ProblemSplitOver}},
		"nothing left":           {[]transactions.SplitLine{line("food", size(12_00)), line("fun", nil)}, []string{transactions.ProblemSplitZero}},
		"no category":            {[]transactions.SplitLine{line("", size(10_00)), line("pay", size(2_00))}, []string{transactions.ProblemCategory, transactions.ProblemDirection}},
		"negative amount":        {[]transactions.SplitLine{line("food", size(13_00)), line("fun", size(-1_00))}, []string{transactions.ProblemSplitZero}},
		"negative sums to whole": {[]transactions.SplitLine{line("food", size(-10_00)), line("fun", size(22_00))}, []string{transactions.ProblemSplitZero}},
		"negative and over":      {[]transactions.SplitLine{line("food", size(-10_00)), line("fun", size(30_00))}, []string{transactions.ProblemSplitZero}},
		"negative and short":     {[]transactions.SplitLine{line("food", size(-10_00)), line("fun", size(15_00))}, []string{transactions.ProblemSplitZero}},
		"zero amount":            {[]transactions.SplitLine{line("food", size(0)), line("fun", size(12_00))}, []string{transactions.ProblemSplitZero}},
		"over with empty line":   {[]transactions.SplitLine{line("food", size(15_00)), line("fun", nil)}, []string{transactions.ProblemSplitOver}},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			split := transactions.Split{Ref: refs(t, api, "mystery")[0], Lines: test.lines}
			refused(t, test.want...)(api.Split(t.Context(), split))
			if check, err := api.CheckSplit(t.Context(), split); err != nil || check.Balanced && test.want[0] != transactions.ProblemCategory {
				t.Errorf("balanced: %v %v", check, err)
			}
		})
	}
	two := []transactions.SplitLine{line("food", size(1_00)), {CategoryID: "fun", MemberID: "gone"}}
	refused(t, transactions.ProblemMember)(api.Split(t.Context(), transactions.Split{Ref: refs(t, api, "mystery")[0], Lines: two}))
	refused(t, transactions.ProblemSplitBalance)(api.Split(t.Context(), transactions.Split{Ref: refs(t, api, "out")[0], Lines: two}))
	if _, err := api.CheckSplit(t.Context(), transactions.Split{}); err == nil {
		t.Error("checked nothing")
	}
}

// Whatever the shares and the amount, the parts add up to it, and too much is always told.
func TestSharesAddUp(t *testing.T) {
	f, api := household(t)
	state := uint64(1)
	below := func(n int) int { // the same numbers every time
		state = state*6364136223846793005 + 1442695040888963407
		return int(state>>33) % n
	}
	for range 150 {
		amount := int64(below(1_000_00) + 10)
		x := spent("random", "Random", "", day(17), amount)
		kerneltest.Seed(t, f, kernel.Transactions, x)
		left, split := 100_00, transactions.Split{Ref: refs(t, api, "random")[0], ByShare: true}
		for range below(4) + 1 {
			part := below(left/2) + 1
			left -= part
			split.Lines = append(split.Lines, transactions.SplitLine{CategoryID: "food", Share: share(part)})
		}
		split.Lines = append(split.Lines, transactions.SplitLine{CategoryID: "fun"})
		if below(2) == 0 {
			split.Lines[len(split.Lines)-1].Share = share(left)
		}
		check, err := api.CheckSplit(t.Context(), split)
		if err != nil {
			t.Fatal(err)
		}
		sum := int64(0)
		for _, m := range check.Amounts {
			sum += m.Amount
		}
		if sum != amount || !check.Over.IsZero() {
			t.Fatalf("%v of %d: %v", split.Lines, amount, check)
		}
		if !check.Balanced {
			continue // a part of less than a cent
		}
		done(t)(api.Split(t.Context(), split))
		if saved := record(t, f, kernel.Transactions, "random"); !saved.SplitsReconcile() {
			t.Fatalf("does not add up: %v", saved.Splits)
		}
	}
	split := transactions.Split{Ref: refs(t, api, "mystery")[0], ByShare: true, Lines: []transactions.SplitLine{{CategoryID: "food", Share: share(60_00)}, {CategoryID: "fun", Share: share(50_00)}}}
	check, err := api.CheckSplit(t.Context(), split)
	if err != nil || check.Over != usd(1_20) || check.Balanced {
		t.Errorf("a hundred and ten percent: %v %v", check, err)
	}
	split.Lines[0].Share, split.Lines[1].Share = share(33_33), share(33_33)
	if check, err = api.CheckSplit(t.Context(), split); err != nil || check.Rest != usd(4_00) {
		t.Errorf("a third is missing: %v %v", check, err)
	}
}

func counterparts(t testing.TB, api transactions.API, id string) transactions.Counterparts {
	t.Helper()
	out, err := api.Counterparts(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestCounterparts(t *testing.T) {
	f, api := household(t)
	other := spent("savings-in", "From elsewhere", "", day(13), -60_00)
	other.AccountID = "savings"
	euro := spent("euro-in", "Exchange", "", day(12), 0)
	euro.AccountID, euro.Amount = "euro", money.New(55_00, "EUR") // 60.50, within three percent
	far := spent("far", "Too late", "", on(3, 18), -60_00)
	far.AccountID = "savings"
	kerneltest.Seed(t, f, kernel.Transactions, other, euro, far)
	named := record(t, f, kernel.Transactions, "card-out")
	named.Desc = "VISA payment"
	kerneltest.Seed(t, f, kernel.Transactions, named)
	got := counterparts(t, api, "card-out")
	var ids []string
	for _, l := range got.Likely {
		ids = append(ids, l.ID)
	}
	same(t, "likely", ids, []string{"card-back", "savings-in", "euro-in"})
	same(t, "days", []any{got.Likely[0].Days, got.Likely[0].SameAmount, got.Likely[2].SameAmount, got.ComesIn}, []any{1, true, false, false})
	same(t, "accounts", len(got.Accounts), 4)
	same(t, "paired already", counterparts(t, api, "out").Likely, []transactions.Likely(nil))
}

func TestMakeAndEndTransfer(t *testing.T) {
	f, api := household(t)
	worth := func() int64 {
		total := int64(0)
		for _, x := range kerneltest.All(t, f, kernel.Transactions) {
			if x.Amount.Currency == "USD" {
				total += x.Amount.Amount
			}
		}
		return total
	}
	before := worth()
	pair := refs(t, api, "card-out", "card-back")
	done(t)(api.MakeTransfer(t.Context(), transactions.Pairing{Transaction: pair[0], Other: &pair[1]}))
	out, in := record(t, f, kernel.Transactions, "card-out"), record(t, f, kernel.Transactions, "card-back")
	same(t, "joined", []any{out.TransferAccountID, in.TransferAccountID, out.TransferGroupID == in.TransferGroupID, out.TransferGroupID != ""}, []any{"card", "checking", true, true})
	same(t, "the same money", worth(), before)
	same(t, "one row", page(t, api, transactions.View{}).Count, 15)

	done(t)(api.EndTransfer(t.Context(), refs(t, api, "card-back")[0]))
	out, in = record(t, f, kernel.Transactions, "card-out"), record(t, f, kernel.Transactions, "card-back")
	same(t, "two payments", []any{out.IsTransfer(), in.IsTransfer(), worth()}, []any{false, false, before})

	// Refund-linked rows cannot become a transfer until the refund link is removed.
	refused(t, transactions.ProblemPairTaken)(api.MakeTransfer(t.Context(), transactions.Pairing{Transaction: refs(t, api, "shoes-back")[0], NewID: "new", AccountID: "savings"}))
	same(t, "refund kept", exists(t, f, kernel.TxnLinks, "refund-shoes-back"), true)
	done(t)(api.Unlink(t.Context(), transactions.Link{Kind: transactions.LinkRefund, Transaction: refs(t, api, "shoes-back")[0], RecordID: "shoes"}))
	same(t, "no refund", exists(t, f, kernel.TxnLinks, "refund-shoes-back"), false)
	done(t)(api.MakeTransfer(t.Context(), transactions.Pairing{Transaction: refs(t, api, "shoes-back")[0], NewID: "new", AccountID: "savings"}))
	created := record(t, f, kernel.Transactions, "new")
	same(t, "created", []any{created.Amount, created.TransferAccountID, created.Payee, created.Date}, []any{usd(-30_00), "checking", "Checking", day(12)})
	same(t, "nothing counts twice", page(t, api, transactions.View{Shop: "Shoe Shop"}).Answer.Spent.Amount, usd(80_00))
}

func TestMakeTransferProblems(t *testing.T) {
	_, api := household(t)
	at := func(id string) transactions.Ref { return refs(t, api, id)[0] }
	pair := func(id, other string) transactions.Pairing {
		x := at(other)
		return transactions.Pairing{Transaction: at(id), Other: &x}
	}
	tests := map[string]struct {
		pairing transactions.Pairing
		want    string
	}{
		"paired":           {pair("out", "card-back"), transactions.ProblemPairTaken},
		"other is paired":  {pair("card-back", "out"), transactions.ProblemPairTaken},
		"one account":      {pair("mystery", "pay"), transactions.ProblemPairSame},
		"one way":          {pair("mystery", "cafe"), transactions.ProblemPairWay},
		"two amounts":      {pair("mystery", "card-back"), transactions.ProblemPairAmount},
		"account is gone":  {transactions.Pairing{Transaction: at("mystery"), NewID: "n", AccountID: "gone"}, transactions.ProblemAccount},
		"the same account": {transactions.Pairing{Transaction: at("mystery"), NewID: "n", AccountID: "checking"}, transactions.ProblemPairSame},
		"what arrived":     {transactions.Pairing{Transaction: at("mystery"), NewID: "n", AccountID: "euro"}, transactions.ProblemReceived},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) { refused(t, test.want)(api.MakeTransfer(t.Context(), test.pairing)) })
	}
	if _, err := api.MakeTransfer(t.Context(), transactions.Pairing{Transaction: at("mystery"), NewID: "pay", AccountID: "savings"}); err == nil {
		t.Error("the id of another transaction was used")
	}
}
