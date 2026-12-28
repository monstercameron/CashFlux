// SPDX-License-Identifier: MIT

package integrity

import (
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

func usd(minor int64) money.Money { return money.New(minor, "USD") }
func eur(minor int64) money.Money { return money.New(minor, "EUR") }

// household has an account in each of two currencies, a debt in either convention, a transfer between
// currencies, a bill that was booked and one that was matched.
func household() Input {
	booked := bills.BookingID("rent", d("2026-07-01"))
	in := cleanInput()
	in.Accounts = append(in.Accounts,
		domain.Account{ID: "euro", Name: "Euro", Currency: "EUR", Class: domain.ClassAsset, Type: domain.TypeSavings,
			OpeningBalance: eur(5000), OwnershipShares: map[string]int{"a": 60, "b": 40}},
		domain.Account{ID: "loan", Name: "Loan", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeLoan,
			OpeningBalance: usd(90000), LiabilitySign: domain.LiabilityPositiveOwed})
	in.Transactions = append(in.Transactions,
		domain.Transaction{ID: "fx-out", AccountID: "chk", TransferAccountID: "euro", TransferGroupID: "fx", Date: d("2026-07-20"), Amount: usd(-1100)},
		domain.Transaction{ID: "fx-in", AccountID: "euro", TransferAccountID: "chk", TransferGroupID: "fx", Date: d("2026-07-28"), Amount: eur(1000)},
		domain.Transaction{ID: "pay-out", AccountID: "chk", TransferAccountID: "loan", TransferGroupID: "pay", Date: d("2026-07-21"), Amount: usd(-300)},
		domain.Transaction{ID: "pay-in", AccountID: "loan", TransferAccountID: "chk", TransferGroupID: "pay", Date: d("2026-07-21"), Amount: usd(-300)},
		domain.Transaction{ID: transfer.RowID(booked, "transaction"), AccountID: "chk", Date: d("2026-07-01"), Amount: usd(-700)},
		domain.Transaction{ID: "gym", AccountID: "chk", Date: d("2026-07-03"), Amount: usd(-50)})
	in.Goals[0].Allocations = []domain.GoalAllocation{{AccountID: "euro", Amount: eur(6000)}}
	in.Recurring = []domain.Recurring{{ID: "rent", Label: "Rent"}, {ID: "gym", Label: "Gym"}}
	in.Links = []domain.TxnLink{{ID: "m", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"gym"}, RecurringID: "gym", OccurrenceDate: d("2026-07-03")}}
	in.Paid = map[string]int64{"recurring:rent|2026-07-01": 1, "card|2026-07-05": 1, "damaged": 1}
	in.Categories = []domain.Category{
		{ID: "a", Name: "Groceries", Kind: domain.KindExpense},
		{ID: "b", Name: "Home", Kind: domain.KindExpense},
		{ID: "salary", Name: "Salary", Kind: domain.KindIncome},
	}
	in.Rates = currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.1})}
	return in
}

func TestAHouseholdInOrderHasNoFindings(t *testing.T) {
	if got := Run(household()); len(got) != 0 {
		t.Fatalf("findings: %v", got)
	}
}

func row(in *Input, id string) *domain.Transaction {
	i := slices.IndexFunc(in.Transactions, func(t domain.Transaction) bool { return t.ID == id })
	return &in.Transactions[i]
}

func TestEveryBreachIsNamedWithBothFigures(t *testing.T) {
	cases := []struct {
		name    string
		breach  func(*Input)
		want    Check
		records []string
		is, was int64
	}{
		{"one side of a group is gone", func(in *Input) {
			in.Transactions = slices.DeleteFunc(in.Transactions, func(t domain.Transaction) bool { return t.ID == "pay-in" })
		}, CheckTransferOrphan, []string{"pay-out"}, -300, 0},
		{"one side was moved to another account", func(in *Input) { row(in, "pay-in").AccountID = "card" },
			CheckTransferMismatch, []string{"pay-in", "pay-out"}, -300, -300},
		{"three rows in one group", func(in *Input) {
			extra := *row(in, "pay-in")
			extra.ID = "pay-more"
			in.Transactions = append(in.Transactions, extra)
		}, CheckTransferMismatch, []string{"pay-in", "pay-more", "pay-out"}, -300, -300},
		{"sides of a group that is eight days apart", func(in *Input) {
			row(in, "pay-in").Date = d("2026-07-29")
			row(in, "pay-in").Amount = usd(-250)
		}, CheckTransferLegsDisagree, []string{"pay-in", "pay-out"}, -50, 0},
		{"both sides of an exchange take money out", func(in *Input) { row(in, "fx-in").Amount, in.Goals = eur(-1000), nil },
			CheckTransferLegsDisagree, []string{"fx-in", "fx-out"}, -1000, 0},
		{"the other side was never marked", func(in *Input) { row(in, "x-in").TransferAccountID = "" },
			CheckTransferUnlinked, []string{"x-out", "x-in"}, -1000, 0},
		{"a line of a split in another currency", func(in *Input) { row(in, "t2").Splits[0].Amount = eur(-2000) },
			CheckSplitCurrency, []string{"t2"}, -3000, -3000},
		{"a split that does not fit in an amount", func(in *Input) {
			row(in, "t2").Splits = []domain.CategorySplit{{Amount: usd(math.MinInt64)}, {Amount: usd(-1)}}
		}, CheckSplitSum, []string{"t2"}, math.MinInt64, -3000},
		{"an amount without a currency", func(in *Input) { row(in, "t1").Amount.Currency = "" },
			CheckCurrencyMismatch, []string{"t1"}, -2500, 0},
		{"shares that leave a part to nobody", func(in *Input) { in.Accounts[2].OwnershipShares = map[string]int{"a": 60, "b": 39} },
			CheckOwnership, []string{"euro"}, 99, 100},
		{"an opening balance in another currency", func(in *Input) { in.Accounts[1].OpeningBalance = eur(-5000) },
			CheckBalance, []string{"card"}, 0, -4000},
		{"a balance that does not fit", func(in *Input) {
			in.Accounts[2].OpeningBalance = eur(math.MaxInt64)
		}, CheckBalance, []string{"euro"}, 0, math.MaxInt64},
		{"two payments of one due date", func(in *Input) {
			in.Links = append(in.Links, domain.TxnLink{ID: "again", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"t1"}, RecurringID: "rent", OccurrenceDate: d("2026-07-01")})
		}, CheckPaidTwice, []string{"rent|2026-07-01", "t1", transfer.RowID(bills.BookingID("rent", d("2026-07-01")), "transaction")}, 2, 1},
		{"one payment for two due dates", func(in *Input) {
			in.Links = append(in.Links, domain.TxnLink{ID: "again", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"gym"}, RecurringID: "gym", OccurrenceDate: d("2026-08-03")})
		}, CheckPaysTwoDates, []string{"gym", "gym|2026-07-03", "gym|2026-08-03"}, 2, 1},
		{"more is set aside than there is", func(in *Input) { in.Goals[0].Allocations[0].Amount = eur(6001) },
			CheckReserved, []string{"euro", "g1"}, 6001, 6000},
		{"more is set aside than there is today", func(in *Input) { in.Today = d("2026-07-27") },
			CheckReserved, []string{"euro", "g1"}, 6000, 5000},
		{"money is set aside in an account that is gone", func(in *Input) { in.Goals[0].Allocations[0].AccountID = "gone" },
			CheckReserved, []string{"gone", "g1"}, 0, 0},
		{"an accepted difference that is another one now", func(in *Input) {
			r := &in.Accounts[0].Reconciliations[0]
			r.Forced, r.DifferenceMinor, r.StatementBalance = true, 5, usd(7504)
		}, CheckReconcileDrift, []string{"chk"}, 7500, 7499},
		{"a transfer side carrying money back", func(in *Input) {
			row(in, "x-in").MoneyBack = true
		}, CheckTransferExtras, []string{"x-in"}, 1000, 0},
		{"a split payment carrying a category of its own", func(in *Input) {
			row(in, "t2").CategoryID = "a"
		}, CheckSplitCategory, []string{"t2"}, -3000, 0},
		{"an expense filed in an income category", func(in *Input) {
			row(in, "t1").CategoryID = "salary"
		}, CheckCategoryDirection, []string{"t1"}, -2500, 0},
		{"a split expense with a line in an income category", func(in *Input) {
			row(in, "t2").Splits[0].CategoryID = "salary"
		}, CheckCategoryDirection, []string{"t2"}, -3000, 0},
		{"money back filed in an income category", func(in *Input) {
			in.Transactions = append(in.Transactions, domain.Transaction{
				ID: "mb-bad", AccountID: "chk", Date: d("2026-07-12"), Desc: "Refund",
				Amount: usd(500), CategoryID: "salary", MoneyBack: true,
			})
		}, CheckMoneyBackCategory, []string{"mb-bad"}, 500, 0},
		{"money back marked on outgoing payment", func(in *Input) {
			row(in, "t1").MoneyBack = true
		}, CheckMoneyBackCategory, []string{"t1"}, -2500, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := household()
			tc.breach(&in)
			got := Run(in)
			if len(got) != 1 {
				t.Fatalf("%d findings: %v", len(got), got)
			}
			f := got[0]
			if f.Check != tc.want || !slices.Equal(f.Records, tc.records) || f.AmountMinor != tc.is || f.OtherMinor != tc.was {
				t.Fatalf("got %v", f)
			}
			if text := f.String(); f.Detail == "" || !strings.Contains(text, tc.records[0]) || f.Name != "" && strings.Contains(text, f.Name) {
				t.Errorf("text: %s", text)
			}
			if !slices.Contains(Checks, f.Check) {
				t.Errorf("%s is not in Checks", f.Check)
			}
		})
	}
	if !slices.IsSorted(Checks) || len(Checks) != 23 {
		t.Errorf("Checks = %v", Checks)
	}
}

// Two transfers of different size between the same accounts on one day, from before rows had a group.
func TestOldTransfersArePairedByAmountFirst(t *testing.T) {
	in := household()
	add := func(id, account, other string, minor int64) {
		in.Transactions = append(in.Transactions, domain.Transaction{ID: id, AccountID: account, TransferAccountID: other, Date: d("2026-07-15"), Amount: usd(minor)})
	}
	add("a1", "chk", "card", -100)
	add("a2", "chk", "card", -200)
	add("b1", "card", "chk", 200)
	add("b2", "card", "chk", 100)
	if got := Run(in); len(got) != 0 {
		t.Fatalf("findings: %v", got)
	}
	add("a3", "chk", "card", -200) // three went out and two came in
	got := Run(in)
	if len(got) != 1 || !strings.HasPrefix(string(got[0].Check), "transfer-") {
		t.Fatalf("findings: %v", got)
	}
}

// A check written in July and cashed in August is ticked for the August statement. July still holds.
func TestAnEntryTickedLaterDoesNotUndoAnOlderMatch(t *testing.T) {
	in := household()
	july, august := d("2026-07-11"), d("2026-08-11")
	row(&in, "t1").ClearedAt = july
	*row(&in, "gym") = domain.Transaction{ID: "gym", AccountID: "chk", Date: d("2026-07-03"), Amount: usd(-50), Cleared: true, ClearedAt: august}
	in.Accounts[0].Reconciliations = []domain.Reconciliation{
		{At: july, StatementDate: d("2026-07-10"), StatementBalance: usd(7500)},
		{At: august, StatementDate: d("2026-08-10"), StatementBalance: usd(7450)},
	}
	if got := Run(in); len(got) != 0 {
		t.Fatalf("findings: %v", got)
	}
	// Somebody corrects an entry of July: that match and the next no longer hold, and the older is named.
	row(&in, "t1").Amount = usd(-2600)
	got := Run(in)
	if len(got) != 1 || got[0].Check != CheckReconcileDrift || got[0].OtherMinor != 7500 {
		t.Fatalf("findings: %v", got)
	}
	// Without the moment of ticking an older match is no evidence, and only the newest counts.
	row(&in, "t1").ClearedAt = time.Time{}
	if got = Run(in); len(got) != 1 || got[0].OtherMinor != 7450 || got[0].AmountMinor != 7350 {
		t.Fatalf("findings: %v", got)
	}
}

// A debt that is stored as a positive amount has a statement that says what is owed as less than zero.
func TestAStatementOfADebtInEitherConvention(t *testing.T) {
	in := household()
	row(&in, "pay-in").Cleared = true
	in.Accounts[3].Reconciliations = []domain.Reconciliation{{At: d("2026-08-01"), StatementDate: d("2026-07-31"), StatementBalance: usd(-89700)}}
	if got := Run(in); len(got) != 0 {
		t.Fatalf("findings: %v", got)
	}
	in.Accounts[3].Reconciliations[0].StatementBalance = usd(-89000)
	got := Run(in)
	if len(got) != 1 || got[0].AmountMinor != -89700 || got[0].OtherMinor != -89000 {
		t.Fatalf("findings: %v", got)
	}
}

func TestNetWorthLeavesOutWhatCannotBeConverted(t *testing.T) {
	in := household()
	in.Rates.Rates = nil
	for _, f := range Run(in) {
		if f.Check == CheckNetWorth {
			t.Errorf("finding: %v", f)
		}
	}
	in = household()
	in.Accounts[0].OpeningBalance = usd(math.MaxInt64)
	in.Accounts[1].OpeningBalance = usd(math.MaxInt64)
	in.Accounts[1].Class, in.Accounts[1].Type = domain.ClassAsset, domain.TypeSavings
	in.Accounts[1].Reconciliations, in.Accounts[0].Reconciliations = nil, nil
	in.Transactions = nil
	in.Links, in.Paid, in.Goals = nil, nil, nil
	got := Run(in)
	if len(got) != 1 || got[0].Check != CheckNetWorth || got[0].OtherMinor != math.MaxInt64 {
		t.Fatalf("findings: %v", got)
	}
}

func TestBookedTransferAfterEndTransfer(t *testing.T) {
	due := d("2026-07-21")
	nextDue := d("2026-08-21")
	booking := bills.BookingID("car", due)
	txnID := transfer.RowID(booking, "transaction")
	outID := transfer.RowID(booking, "out")
	inID := transfer.RowID(booking, "in")
	groupID := transfer.RowID(booking, "group")

	splitHousehold := func() Input {
		in := household()
		in.Recurring = append(in.Recurring, domain.Recurring{ID: "car", Label: "Car loan"})
		in.Transactions = append(in.Transactions,
			domain.Transaction{ID: outID, AccountID: "chk", Date: due, Desc: "Car loan", Amount: usd(-400)},
			domain.Transaction{ID: inID, AccountID: "loan", Date: due, Desc: "Car loan", Amount: usd(-400)},
		)
		in.Paid[domain.OccurrenceKey(bills.RecurringBill("car"), due)] = 1
		return in
	}

	t.Run("intact booked transfer has no findings", func(t *testing.T) {
		in := splitHousehold()
		row(&in, outID).TransferAccountID, row(&in, outID).TransferGroupID = "loan", groupID
		row(&in, inID).TransferAccountID, row(&in, inID).TransferGroupID = "chk", groupID
		if got := Run(in); len(got) != 0 {
			t.Fatalf("findings: %v", got)
		}
	})

	t.Run("split after EndTransfer counts as one payment", func(t *testing.T) {
		in := splitHousehold()
		if got := Run(in); len(got) != 0 {
			t.Fatalf("findings: %v", got)
		}
	})

	for _, side := range []struct {
		name, id string
	}{
		{"TxnLink naming -out after EndTransfer", outID},
		{"TxnLink naming -in after EndTransfer", inID},
	} {
		t.Run(side.name, func(t *testing.T) {
			in := splitHousehold()
			in.Links = append(in.Links, domain.TxnLink{
				ID: "match-same", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{side.id},
				RecurringID: "car", OccurrenceDate: due,
			})
			if got := Run(in); len(got) != 0 {
				t.Fatalf("findings: %v", got)
			}
		})
	}

	t.Run("split side joined with another transaction into a new transfer group", func(t *testing.T) {
		in := splitHousehold()
		row(&in, outID).TransferAccountID, row(&in, outID).TransferGroupID = "card", "repaired-group"
		in.Transactions = append(in.Transactions, domain.Transaction{
			ID: "repaired-peer", AccountID: "card", TransferAccountID: "chk", TransferGroupID: "repaired-group",
			Date: due, Desc: "Car loan", Amount: usd(400),
		})
		if got := Run(in); len(got) != 0 {
			t.Fatalf("findings: %v", got)
		}
	})

	t.Run("different transaction linked to booked date after EndTransfer still flags paid-twice", func(t *testing.T) {
		in := splitHousehold()
		in.Links = append(in.Links, domain.TxnLink{
			ID: "match-other", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{"t1"},
			RecurringID: "car", OccurrenceDate: due,
		})
		got := Run(in)
		if len(got) != 1 || got[0].Check != CheckPaidTwice || got[0].AmountMinor != 2 || got[0].OtherMinor != 1 {
			t.Fatalf("findings: %v", got)
		}
		if want := []string{"car|2026-07-21", "t1", outID}; !slices.Equal(got[0].Records, want) {
			t.Fatalf("records = %v, want %v", got[0].Records, want)
		}
	})

	for _, side := range []struct {
		name, id string
	}{
		{"-out linked to a second due date after EndTransfer flags pays-two-dates", outID},
		{"-in linked to a second due date after EndTransfer flags pays-two-dates", inID},
	} {
		t.Run(side.name, func(t *testing.T) {
			in := splitHousehold()
			in.Links = append(in.Links, domain.TxnLink{
				ID: "match-next", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{side.id},
				RecurringID: "car", OccurrenceDate: nextDue,
			})
			got := Run(in)
			if len(got) != 1 || got[0].Check != CheckPaysTwoDates || got[0].AmountMinor != 2 || got[0].OtherMinor != 1 {
				t.Fatalf("findings: %v", got)
			}
			if wantDates := []string{"car|2026-07-21", "car|2026-08-21"}; !slices.Equal(got[0].Records[1:], wantDates) {
				t.Fatalf("dates = %v, want %v", got[0].Records[1:], wantDates)
			}
		})
	}

	for _, c := range []struct {
		name, bill, income string      // the row that pays each
		other              money.Money // what the second item comes to
		fine               bool
	}{
		{"a bill and an income, each paid by its side", outID, inID, usd(400), true},
		{"a bill and an income, both paid by one side", outID, outID, usd(400), false},
		{"two bills, one on each side", outID, inID, usd(-400), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := splitHousehold()
			in.Paid = nil
			row(&in, outID).TransferAccountID, row(&in, outID).TransferGroupID = "loan", groupID
			row(&in, inID).TransferAccountID, row(&in, inID).TransferGroupID = "chk", groupID
			in.Recurring = append(in.Recurring, domain.Recurring{ID: "arrives", Label: "Arrives", Cadence: domain.CadenceMonthly, NextDue: nextDue, Amount: c.other, AccountID: "loan"})
			in.Links = append(in.Links,
				domain.TxnLink{ID: "one", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{c.bill}, RecurringID: "car", OccurrenceDate: due},
				domain.TxnLink{ID: "other", Kind: domain.TxnLinkBillMatch, TxnIDs: []string{c.income}, RecurringID: "arrives", OccurrenceDate: due})
			got := Run(in)
			if c.fine && len(got) != 0 || !c.fine && (len(got) != 1 || got[0].Check != CheckPaysTwoDates) {
				t.Fatalf("findings: %v", got)
			}
		})
	}

	for _, tc := range []struct {
		name   string
		intact bool
	}{
		{"transaction plus intact transfer of one booking flags paid-twice", true},
		{"transaction plus split transfer of one booking flags paid-twice", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := splitHousehold()
			if tc.intact {
				row(&in, outID).TransferAccountID, row(&in, outID).TransferGroupID = "loan", groupID
				row(&in, inID).TransferAccountID, row(&in, inID).TransferGroupID = "chk", groupID
			}
			in.Transactions = append(in.Transactions, domain.Transaction{
				ID: txnID, AccountID: "chk", Date: due, Desc: "Car loan", Amount: usd(-400),
			})
			got := Run(in)
			if len(got) != 1 || got[0].Check != CheckPaidTwice || got[0].AmountMinor != 2 || got[0].OtherMinor != 1 {
				t.Fatalf("findings: %v", got)
			}
			if want := []string{"car|2026-07-21", outID, txnID}; !slices.Equal(got[0].Records, want) {
				t.Fatalf("records = %v, want %v", got[0].Records, want)
			}
		})
	}
}
