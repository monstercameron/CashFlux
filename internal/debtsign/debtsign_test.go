// SPDX-License-Identifier: MIT

package debtsign_test

import (
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func on(day int) time.Time { return time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC) }

// card owes 1,000.00 and stores it as a positive amount.
func card() domain.Account {
	return domain.Account{ID: "card", Name: "Card", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD",
		OpeningBalance: usd(1000_00), LiabilitySign: domain.LiabilityPositiveOwed}
}

func row(id string, day int, minor int64, change ...func(*domain.Transaction)) domain.Transaction {
	t := domain.Transaction{ID: id, AccountID: "card", Date: on(day), Desc: id, Amount: usd(minor)}
	for _, c := range change {
		c(&t)
	}
	return t
}

func from(source domain.TxnSource) func(*domain.Transaction) {
	return func(t *domain.Transaction) { t.Source = source }
}

func transfer(t *domain.Transaction) { t.TransferAccountID, t.TransferGroupID = "bank", "g-"+t.ID }

func cleared(t *domain.Transaction) { t.Cleared = true }

func correction(t *domain.Transaction) {
	t.BalanceCheckpointAt, t.Source, t.ExcludeFromReports = t.Date, domain.TxnSourceManual, true
}

var (
	typed     = from(domain.TxnSourceManual)
	bill      = from(domain.TxnSourceRecurring)
	statement = from(domain.TxnSourceScanned)
	imported  = from(domain.TxnSourceImported)
)

func matched(day int) domain.Reconciliation {
	return domain.Reconciliation{StatementDate: on(day), StatementBalance: usd(-1), At: on(28)}
}

// converted is what Convert leads to, with the note the caller leaves on the account.
func converted(t *testing.T, in debtsign.Records, reading debtsign.Reading) debtsign.Result {
	t.Helper()
	out := debtsign.Convert(in, reading)
	if out.Outcome != debtsign.Converted {
		t.Fatalf("outcome %q, %q, open %v", out.Outcome, out.Reason, out.Open)
	}
	out.Account.DebtRepair = &domain.DebtRepair{At: on(30), Copy: "copy", Before: out.Before.Amount, After: out.After.Amount}
	if again := debtsign.Convert(out.Records, reading); again.Outcome != debtsign.Unchanged || !reflect.DeepEqual(again.Records, out.Records) {
		t.Fatalf("converting twice: %q changed the records", again.Outcome)
	}
	return out
}

func amounts(rows []domain.Transaction) []int64 {
	var out []int64
	for _, r := range rows {
		out = append(out, r.Amount.Amount)
	}
	return out
}

func TestEveryKindOfEntry(t *testing.T) {
	for name, tt := range map[string]struct {
		history       []domain.Reconciliation
		rows          []domain.Transaction
		want          []int64
		before, after int64
	}{
		"nothing on it": {before: -1000_00, after: -1000_00},
		"a typed charge had lowered the debt": {
			rows: []domain.Transaction{row("a", 5, -50_00, typed)}, want: []int64{-50_00}, before: -950_00, after: -1050_00},
		"so had a bill": {
			rows: []domain.Transaction{row("a", 5, -50_00, bill)}, want: []int64{-50_00}, before: -950_00, after: -1050_00},
		"the app gives a bill that books itself an id like that of a transfer": {
			rows: []domain.Transaction{row("transfer-1-transaction", 5, -50_00, bill)}, want: []int64{-50_00}, before: -950_00, after: -1050_00},
		"estimated interest and taxes next to a payment followed the account": {
			rows: []domain.Transaction{row("loan-interest-card-2026-01", 5, 10_00), row("loan-included-card-2026-01", 5, 5_00)},
			want: []int64{-10_00, -5_00}, before: -1015_00, after: -1015_00},
		"a payment and what was read from a statement followed the account": {
			rows: []domain.Transaction{row("a", 5, -200_00, transfer), row("b", 6, 30_00, statement)},
			want: []int64{200_00, -30_00}, before: -830_00, after: -830_00},
		"the fee of a transfer has no other side": {
			rows: []domain.Transaction{row("transfer-1-fee", 5, 3_00)}, want: []int64{-3_00}, before: -1003_00, after: -1003_00},
		"a correction makes up for what is before it": {
			rows: []domain.Transaction{row("a", 5, -50_00, typed), row("unknown", 5, -7_00), row("fix", 9, 100_00, correction), row("b", 12, -10_00, typed)},
			want: []int64{-50_00, -7_00, 14_00, -10_00}, before: -1033_00, after: -1053_00},
		"a statement that matched proves the entries on it": {
			history: []domain.Reconciliation{matched(10)},
			rows:    []domain.Transaction{row("a", 5, 40_00, cleared), row("b", 6, -15_00, typed, cleared), row("c", 12, -20_00, typed, cleared)},
			want:    []int64{-40_00, 15_00, -20_00}, before: -1005_00, after: -1045_00},
		"an entry that was ticked after the match is not on that statement": {
			history: []domain.Reconciliation{matched(10)},
			rows: []domain.Transaction{row("a", 5, -50_00, typed, cleared, func(t *domain.Transaction) { t.ClearedAt = on(29) }),
				row("b", 6, -15_00, typed, cleared, func(t *domain.Transaction) { t.ClearedAt = on(27) })},
			want: []int64{-50_00, 15_00}, before: -935_00, after: -1035_00},
		"an adjustment made up for the entries on its statement": {
			history: []domain.Reconciliation{matched(10)},
			rows:    []domain.Transaction{row("a", 5, -50_00, typed, cleared), row("reconcile-adjust-1", 10, 100_00, cleared)},
			want:    []int64{-50_00, 0}, before: -1050_00, after: -1050_00},
	} {
		t.Run(name, func(t *testing.T) {
			account := card()
			account.Reconciliations = tt.history
			in := debtsign.Records{Account: account, Rows: tt.rows, Snapshots: []domain.BalanceSnapshot{{ID: "s", AccountID: "card", BalanceMinor: 1000_00}}}
			out := converted(t, in, debtsign.Undecided)
			if got := amounts(out.Rows); !slices.Equal(got, tt.want) {
				t.Errorf("amounts %v, want %v", got, tt.want)
			}
			if out.Before != usd(tt.before) || out.After != usd(tt.after) {
				t.Errorf("before %v, after %v", out.Before, out.After)
			}
			if out.Account.OpeningBalance != usd(-1000_00) || out.Account.LiabilitySign != domain.LiabilityNegativeOwed || out.Snapshots[0].BalanceMinor != -1000_00 {
				t.Errorf("account %+v, snapshots %+v", out.Account, out.Snapshots)
			}
			if in.Snapshots[0].BalanceMinor != 1000_00 || len(tt.rows) > 0 && tt.rows[0].DebtMark != nil {
				t.Error("the records that came in were changed")
			}
		})
	}
}

func TestTheRowsOfASplitTurnTogether(t *testing.T) {
	split := row("a", 5, 40_00, transfer, func(t *domain.Transaction) {
		t.Splits = []domain.CategorySplit{{CategoryID: "x", Amount: usd(30_00)}, {CategoryID: "y", Amount: usd(10_00)}}
	})
	out := converted(t, debtsign.Records{Account: card(), Rows: []domain.Transaction{split}}, debtsign.Undecided)
	if got := out.Rows[0].Splits; got[0].Amount != usd(-30_00) || got[1].Amount != usd(-10_00) || split.Splits[0].Amount != usd(30_00) {
		t.Errorf("parts %v, original %v", got, split.Splits)
	}
}

// Where nothing settles how an entry was booked, there are two balances to choose from.
func TestAPersonDecides(t *testing.T) {
	sameDay := []domain.Transaction{row("a", 9, -50_00, typed), row("fix", 9, 20_00, correction)}
	for name, tt := range map[string]struct {
		rows         []domain.Transaction
		open         []string
		now          int64
		shown, typed []int64
		other        int64
	}{
		"an entry that does not say where it came from": {rows: []domain.Transaction{row("a", 5, 50_00)}, open: []string{"a"},
			now: -1050_00, shown: []int64{-50_00}, typed: []int64{50_00}, other: -950_00},
		"a file": {rows: []domain.Transaction{row("a", 5, -50_00, imported)}, open: []string{"a"},
			now: -950_00, shown: []int64{50_00}, typed: []int64{-50_00}, other: -1050_00},
		"money in that somebody typed": {rows: []domain.Transaction{row("a", 5, 50_00, typed)}, open: []string{"a"},
			now: -1050_00, shown: []int64{-50_00}, typed: []int64{50_00}, other: -950_00},
		"a receipt": {rows: []domain.Transaction{row("a", 5, -50_00, statement, func(t *domain.Transaction) {
			t.Attachments = []domain.AttachmentRef{{ArtifactID: "photo"}}
		})}, open: []string{"a"}, now: -950_00, shown: []int64{50_00}, typed: []int64{-50_00}, other: -1050_00},
		"a transfer that somebody marked later": {rows: []domain.Transaction{row("a", 5, -50_00, func(t *domain.Transaction) { t.TransferAccountID = "bank" })},
			open: []string{"a"}, now: -950_00, shown: []int64{50_00}, typed: []int64{-50_00}, other: -1050_00},
		"an entry of the day the balance was set": {rows: sameDay, open: []string{"a"},
			now: -970_00, shown: []int64{-50_00, 80_00}, typed: []int64{-50_00, -20_00}, other: -1070_00},
	} {
		t.Run(name, func(t *testing.T) {
			in := debtsign.Records{Account: card(), Rows: tt.rows}
			out := debtsign.Convert(in, debtsign.Undecided)
			if out.Outcome != debtsign.Ask || out.Reason != debtsign.UnknownEntries || !slices.Equal(out.Open, tt.open) || !reflect.DeepEqual(out.Records, in) {
				t.Fatalf("not asked: %+v", out)
			}
			shown, typed := converted(t, in, debtsign.AsShown), converted(t, in, debtsign.AsTyped)
			if !slices.Equal(amounts(shown.Rows), tt.shown) || shown.After != usd(tt.now) || shown.Before != usd(tt.now) {
				t.Errorf("as shown: %v, %v", amounts(shown.Rows), shown.After)
			}
			if !slices.Equal(amounts(typed.Rows), tt.typed) || typed.After != usd(tt.other) {
				t.Errorf("as typed: %v, %v", amounts(typed.Rows), typed.After)
			}
		})
	}
}

// A statement was adjusted and somebody set the balance before its last day. Whichever of the two
// makes up for the ticked entry, the other balance does not stay.
func TestACheckedBalanceThatWouldNotStayIsAskedAbout(t *testing.T) {
	in := debtsign.Records{Account: card(), Rows: []domain.Transaction{row("a", 5, -50_00, typed, cleared), row("fix", 8, 30_00, correction),
		row("reconcile-adjust-1", 10, 10_00, cleared)}}
	for _, reading := range []debtsign.Reading{debtsign.Undecided, debtsign.AsTyped} {
		if out := debtsign.Convert(in, reading); out.Outcome != debtsign.Ask || out.Reason != debtsign.CheckedDiffers || !reflect.DeepEqual(out.Records, in) {
			t.Errorf("%q: %+v", reading, out)
		}
	}
	if out := converted(t, in, debtsign.AsShown); !slices.Equal(amounts(out.Rows), []int64{50_00, -30_00, -10_00}) || out.After != out.Before {
		t.Errorf("as shown: %v", amounts(out.Rows))
	}
}

// Until other devices were heard, an expense on its own is not taken for a purchase. What a checked
// balance settles, and what shows by itself how it was booked, does not have to wait.
func TestAnExpenseWaitsForOtherDevices(t *testing.T) {
	settled := []domain.Transaction{row("a", 5, -50_00, typed), row("fix", 9, 100_00, correction), row("b", 12, 30_00, statement), row("c", 13, -200_00, transfer)}
	in := debtsign.Records{Account: card(), Rows: settled, Unsynced: true}
	if out := converted(t, in, debtsign.Undecided); out.Alone != nil {
		t.Errorf("waits for %v", out.Alone)
	}
	in.Rows = append(slices.Clone(settled), row("shop", 14, -20_00, typed), row("bill", 15, -10_00, bill), row("pay", 16, -200_00, typed))
	in.Payments = map[string]bool{"pay": true}
	out := debtsign.Convert(in, debtsign.Undecided)
	if out.Outcome != debtsign.Ask || out.Reason != debtsign.UnknownEntries || !slices.Equal(out.Alone, []string{"shop", "bill"}) || !slices.Equal(out.Open, []string{"pay"}) {
		t.Fatalf("%+v", out)
	}
	// Both answers are about the payment. The others are purchases then, and a person said so.
	for reading, want := range map[debtsign.Reading]int64{debtsign.AsShown: 200_00, debtsign.AsTyped: -200_00} {
		out := converted(t, in, reading)
		if got := amounts(out.Rows)[4:]; !slices.Equal(got, []int64{-20_00, -10_00, want}) {
			t.Errorf("%s: %v", reading, got)
		}
		for _, r := range out.Rows {
			if chosen := r.ID == "shop" || r.ID == "bill" || r.ID == "pay"; r.DebtMark.Chosen != chosen {
				t.Errorf("%s: %s was chosen: %v", reading, r.ID, r.DebtMark.Chosen)
			}
		}
	}
	in.Rows = append(slices.Clone(settled), row("shop", 14, -20_00, typed))
	if out := debtsign.Convert(in, debtsign.Undecided); out.Outcome != debtsign.Ask || out.Reason != debtsign.Unsynced || !reflect.DeepEqual(out.Records, in) {
		t.Errorf("not left alone: %+v", out)
	}
	in.Unsynced = false
	if out := converted(t, in, debtsign.Undecided); out.Rows[4].Amount != usd(-20_00) || out.Rows[4].DebtMark.Chosen {
		t.Errorf("after the sync: %+v", out.Rows[4])
	}
}

// The app read an expense as a purchase, and then the other side of a payment comes in. That is a
// question again, once.
func TestAPurchaseThatTurnsOutToBeAPayment(t *testing.T) {
	in := debtsign.Records{Account: card(), Rows: []domain.Transaction{row("pay", 5, -200_00, typed)}}
	out := converted(t, in, debtsign.Undecided)
	late := out.Records
	late.Payments = map[string]bool{"pay": true}
	asked := debtsign.Convert(late, debtsign.Undecided)
	if asked.Outcome != debtsign.Ask || asked.Reason != debtsign.UnknownEntries || !slices.Equal(asked.Open, []string{"pay"}) || !reflect.DeepEqual(asked.Records, late) {
		t.Fatalf("not asked: %+v", asked)
	}
	for reading, want := range map[debtsign.Reading]int64{debtsign.AsShown: 200_00, debtsign.AsTyped: -200_00} {
		answered := debtsign.Convert(late, reading)
		if got := answered.Rows[0]; answered.Outcome != debtsign.Converted || got.Amount != usd(want) || !got.DebtMark.Chosen || answered.After != usd(-1000_00+want) {
			t.Errorf("%s: %+v", reading, answered)
		}
		if again := debtsign.Convert(answered.Records, debtsign.Undecided); again.Outcome != debtsign.Unchanged {
			t.Errorf("%s: asked twice: %+v", reading, again)
		}
	}
	for name, settle := range map[string]func(*debtsign.Records){
		"a person decided":       func(in *debtsign.Records) { in.Rows[0].DebtMark.Chosen = true },
		"a person corrected it":  func(in *debtsign.Records) { in.Rows[0].Amount = usd(-150_00) },
		"a correction covers it": func(in *debtsign.Records) { in.Rows[0].DebtMark.CoveredBy = "gone" },
		"a statement agreed with it": func(in *debtsign.Records) {
			in.Rows[0].Cleared = true
			in.Account.Reconciliations = []domain.Reconciliation{{StatementDate: on(10), StatementBalance: usd(-1200_00), At: on(28)}}
		},
	} {
		in := late
		mark := *late.Rows[0].DebtMark
		in.Rows = slices.Clone(late.Rows)
		in.Rows[0].DebtMark = &mark
		settle(&in)
		if out := debtsign.Convert(in, debtsign.Undecided); out.Outcome != debtsign.Unchanged {
			t.Errorf("%s: %+v", name, out)
		}
	}
}

func TestWhatIsNotConverted(t *testing.T) {
	asset, fine := card(), card()
	asset.Class, asset.Type, asset.LiabilitySign = domain.ClassAsset, domain.TypeChecking, ""
	fine.LiabilitySign = domain.LiabilityNegativeOwed
	for _, account := range []domain.Account{asset, fine} {
		in := debtsign.Records{Account: account, Rows: []domain.Transaction{row("a", 5, 50_00)}}
		if out := debtsign.Convert(in, debtsign.Undecided); out.Outcome != debtsign.Unchanged || !reflect.DeepEqual(out.Records, in) {
			t.Errorf("%+v", out)
		}
	}
	for name, in := range map[string]debtsign.Records{
		"the sum":      {Account: card(), Rows: []domain.Transaction{row("a", 5, math.MaxInt64, transfer)}},
		"one amount":   {Account: card(), Rows: []domain.Transaction{row("a", 5, math.MinInt64, transfer)}},
		"a correction": {Account: card(), Rows: []domain.Transaction{row("a", 5, -math.MaxInt64+1, typed), row("fix", 6, 5, correction)}},
	} {
		if out := debtsign.Convert(in, debtsign.Undecided); out.Outcome != debtsign.Ask || out.Reason != debtsign.OutOfRange || !reflect.DeepEqual(out.Records, in) {
			t.Errorf("%s: %+v", name, out)
		}
	}
}

func TestMark(t *testing.T) {
	account := card()
	if debtsign.Mark(row("a", 1, 1), nil, account).DebtMark != nil || debtsign.MarkSnapshot(domain.BalanceSnapshot{ID: "s"}, account).DebtMark != nil {
		t.Error("marked on an account that was not converted")
	}
	account.DebtRepair = &domain.DebtRepair{}
	turned := row("a", 1, 1)
	turned.DebtMark = &domain.DebtMark{ID: "a", Read: domain.DebtTurned, Was: -1}
	if got := debtsign.Mark(turned, nil, account); got.DebtMark.Read != domain.DebtTurned {
		t.Error("an edit lost what the conversion did")
	}
	turned.ID = "copy"
	if got := debtsign.Mark(turned, nil, account); got.DebtMark.ID != "copy" || got.DebtMark.Read != domain.DebtNew {
		t.Errorf("a copy says %+v", got.DebtMark)
	}
	late := row("late", 1, 1)
	edited := late
	edited.CategoryID = "food"
	if got := debtsign.Mark(edited, &late, account); got.DebtMark != nil {
		t.Error("an edit hid that a row still has its old sign")
	}
	edited.Amount = usd(2)
	if got := debtsign.Mark(edited, &late, account); got.DebtMark == nil {
		t.Error("an amount that a person typed has an old sign")
	}
	if got := debtsign.MarkSnapshot(domain.BalanceSnapshot{ID: "s"}, account); got.DebtMark.Read != domain.DebtNew {
		t.Errorf("a balance says %+v", got.DebtMark)
	}
}

// What a person changes on converted entries stays, however often the conversion runs.
func TestLaterEditsStay(t *testing.T) {
	out := converted(t, debtsign.Records{Account: card(), Rows: []domain.Transaction{
		row("a", 5, -50_00, typed), row("b", 6, -10_00, typed), row("fix", 9, 100_00, correction)}}, debtsign.Undecided)
	in := out.Records
	in.Rows = slices.Clone(in.Rows)
	in.Rows[0].Amount, in.Rows[0].Date = usd(-60_00), on(20)
	in.Rows[2].Amount = usd(7_00)
	in.Rows = append(slices.Delete(in.Rows, 1, 2), debtsign.Mark(row("new", 3, -5_00, typed), nil, in.Account))
	if again := debtsign.Convert(in, debtsign.Undecided); again.Outcome != debtsign.Unchanged {
		t.Errorf("%q: %v", again.Outcome, amounts(again.Rows))
	}
}

func TestOtherCurrencyAsksAndLeavesAccountAlone(t *testing.T) {
	foreign := row("fx", 5, -50_00, typed)
	foreign.Amount = money.New(-50_00, "EUR")
	in := debtsign.Records{Account: card(), Rows: []domain.Transaction{foreign}}
	out := debtsign.Convert(in, debtsign.Undecided)
	if out.Outcome != debtsign.Ask || out.Reason != debtsign.OtherCurrency || !reflect.DeepEqual(out.Records, in) {
		t.Errorf("other currency: %+v", out)
	}
}

func TestCrossCurrencyPaymentToleranceBoundary(t *testing.T) {
	bank := domain.Account{ID: "bank", Name: "Bank", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"}
	rates := currency.Rates{Base: "USD", Rates: currency.Quotes(map[string]float64{"EUR": 1.0})}
	debtPay := row("pay", 10, -100_00, typed)

	// Exactly 5% difference (105 EUR vs 100 USD at parity) matches as a suspected payment.
	atLimit := domain.Transaction{ID: "out-at", AccountID: "bank", Date: on(10), Amount: money.New(-105_00, "EUR")}
	h := debtsign.Household{Accounts: []domain.Account{card(), bank}, Rows: []domain.Transaction{debtPay, atLimit}, Rates: rates}
	if got := h.Payments(); !got["pay"] {
		t.Errorf("exact 5%% cross-currency match not detected: %v", got)
	}

	// Just past 5% (105.01 EUR vs 100 USD) does not match as a payment.
	pastLimit := domain.Transaction{ID: "out-past", AccountID: "bank", Date: on(10), Amount: money.New(-105_01, "EUR")}
	h.Rows = []domain.Transaction{debtPay, pastLimit}
	if got := h.Payments(); got["pay"] {
		t.Errorf("cross-currency difference >5%% falsely detected as payment: %v", got)
	}
}

func TestFlowBookedScannedCardKeepsPurchaseAndPaymentSigns(t *testing.T) {
	shopCat := domain.Category{ID: "shop", Name: "Shopping", Kind: domain.KindExpense}
	withCat := func(t *domain.Transaction) { t.CategoryID = "shop" }
	payDesc := func(t *domain.Transaction) { t.Desc = "Credit card payment"; t.ExcludeFromReports = true }
	// Positive-owed card whose scanned statement rows already used flow signs (negative charges,
	// positive payments) followed by a balance checkpoint bringing the balance to $350.00 owed.
	rows := []domain.Transaction{
		row("buy1", 5, -500_00, statement, withCat),
		row("buy2", 8, -150_00, statement, withCat),
		row("pay1", 10, 400_00, statement, payDesc),
		row("chk", 20, -400_00, correction),
	}
	acct := card() // openingBalance = +1000_00; sum = 1000 - 500 - 150 + 400 - 400 = +350_00 owed
	h := debtsign.Household{
		Accounts:   []domain.Account{acct},
		Rows:       rows,
		Categories: []domain.Category{shopCat},
	}
	flow := h.FlowScanned()
	if !flow[acct.ID] {
		t.Fatalf("FlowScanned() = %v, want card marked true", flow)
	}
	out := converted(t, debtsign.Records{
		Account:     acct,
		Rows:        rows,
		Payments:    h.Payments(),
		FlowScanned: flow[acct.ID],
	}, debtsign.Undecided)
	// Purchases stay negative, payment stays positive, checkpoint absorbs the sign shift,
	// and the ending balance stays -$350.00 ($350.00 owed).
	if got := amounts(out.Rows[:3]); !slices.Equal(got, []int64{-500_00, -150_00, 400_00}) {
		t.Fatalf("scanned amounts flipped: got %v, want [-50000 -15000 40000]", got)
	}
	if out.After != usd(-350_00) || out.Before != usd(-350_00) {
		t.Fatalf("balance before=%v after=%v, want -35000 USD", out.Before, out.After)
	}
	// Idempotency: FlowScanned still detects the converted account identically on a second pass.
	h2 := debtsign.Household{Accounts: []domain.Account{out.Account}, Rows: out.Rows, Categories: []domain.Category{shopCat}}
	if !h2.FlowScanned()[acct.ID] {
		t.Fatal("FlowScanned() should remain true after conversion")
	}

	// Contrast: a traditional positive-owed scanned card (positive charges, negative refund) stays false.
	oldStyle := []domain.Transaction{
		row("c1", 5, 200_00, statement, withCat),
		row("c2", 6, 100_00, statement, withCat),
		row("ref", 7, -30_00, statement, withCat),
	}
	hOld := debtsign.Household{Accounts: []domain.Account{acct}, Rows: oldStyle, Categories: []domain.Category{shopCat}}
	if hOld.FlowScanned()[acct.ID] {
		t.Fatal("positive-charge scanned card must not be flagged as FlowScanned")
	}
}
