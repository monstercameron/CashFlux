// SPDX-License-Identifier: MIT

package budgeting

import (
	"errors"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestCommittedRecognizesPaidTransferBills(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	start := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	budget := domain.Budget{
		ID:         "bud-transport",
		Name:       "Transportation",
		CategoryID: "cat-transport",
		Period:     domain.PeriodMonthly,
		Limit:      usd(130000),
	}
	recurrings := []domain.Recurring{
		{ID: "rec-carpay-m", Label: "Car payment (Marcus)", Amount: usd(-62000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-transport"},
		{ID: "rec-carpay-p", Label: "Car payment (Priya)", Amount: usd(-48000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-transport"},
	}
	posted := []domain.Transaction{
		// Matching outgoing transfer legs (as sample household records auto loan payments).
		{ID: "tx-car-m-out", AccountID: "chk", TransferAccountID: "loan-m", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000)},
		{ID: "tx-car-p-out", AccountID: "chk", TransferAccountID: "loan-p", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(-48000)},
	}
	rates := currency.Rates{Base: "USD"}
	got, err := CommittedWithRates(budget, recurrings, posted, usd(130000), start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Required.IsZero() || len(got.Items) != 0 {
		t.Errorf("paid car transfer legs should settle both commitments, got %+v", got)
	}
	if got.PaidByTransfer != usd(110000) || got.Committed != usd(0) || got.Free != usd(20000) {
		t.Errorf("transfer-paid bills must stay deducted from Free: got PaidByTransfer=%v Committed=%v Free=%v, want $1,100 / $0 / $200",
			got.PaidByTransfer, got.Committed, got.Free)
	}
	if got.Committed.Amount+got.PaidByTransfer.Amount+got.Free.Amount != 130000 {
		t.Errorf("conservation failed: %d + %d + %d != 130000", got.Committed.Amount, got.PaidByTransfer.Amount, got.Free.Amount)
	}

	// Unrelated Checking -> Savings transfer of the exact same amount must NOT settle the car loan bill.
	unrelated := []domain.Transaction{
		{ID: "tx-sav-out", AccountID: "chk", TransferAccountID: "sav", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Transfer to Savings", Payee: "Savings", Amount: usd(-62000)},
	}
	gotUnrelated, err := CommittedWithRates(budget, recurrings[:1], unrelated, usd(130000), start, end, rates)
	if err != nil {
		t.Fatal(err)
	}
	if gotUnrelated.Required != usd(62000) || !gotUnrelated.PaidByTransfer.IsZero() {
		t.Errorf("unrelated transfer should not settle car loan bill: got %+v, want Required=$620 PaidByTransfer=$0", gotUnrelated)
	}

	// PostedRecurring (used by ProjectBudgetPace) must NOT include transfer legs so pace forecasts
	// never subtract a payment that was not counted in status.Spent.
	postedRec, err := PostedRecurring(budget, recurrings, posted, start, end, "USD", rates)
	if err != nil {
		t.Fatal(err)
	}
	if !postedRec.IsZero() {
		t.Errorf("PostedRecurring should exclude transfer legs, got %v", postedRec)
	}
	now := time.Date(2026, time.December, 16, 12, 0, 0, 0, time.UTC)
	status := Status{Budget: budget, Limit: usd(130000), Spent: usd(20000), Remaining: usd(110000)}
	scheduled, err := got.Required.Add(got.PaidByTransfer)
	if err != nil {
		t.Fatal(err)
	}
	pace := ProjectBudgetPace(status, postedRec, scheduled, 2, start, end, now)
	if pace.Error != nil {
		t.Fatal(pace.Error)
	}
	if pace.Committed != usd(110000) {
		t.Errorf("ProjectBudgetPace Committed = %v, want $1,100 (transfer-paid bills remain in fixed commitment)", pace.Committed)
	}
}

func TestTransferPaidBillsPreserveFreeCoverAndPaceParityWithExpenses(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	anchor := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	now := time.Date(2026, time.December, 26, 12, 0, 0, 0, time.UTC)
	categories := []domain.Category{
		{ID: "cat-transport", Name: "Transportation", Kind: domain.KindExpense},
		{ID: "cat-autoloan", Name: "Auto loans", Kind: domain.KindExpense, ParentID: "cat-transport"},
		{ID: "cat-dining", Name: "Dining", Kind: domain.KindExpense},
	}
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
		{ID: "car-m", Name: "Marcus Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"},
		{ID: "car-p", Name: "Priya Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"},
	}
	transport := domain.Budget{
		ID: "bud-transport", Name: "Transportation", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: usd(130000),
	}
	dining := domain.Budget{
		ID: "bud-dining", Name: "Dining", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		CategoryID: "cat-dining", Period: domain.PeriodMonthly, Limit: usd(30000),
	}
	recurrings := []domain.Recurring{
		{ID: "rec-carpay-m", Label: "Car payment (Marcus)", Amount: usd(-62000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan"},
		{ID: "rec-carpay-p", Label: "Car payment (Priya)", Amount: usd(-48000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan"},
	}
	baseIn := ViewInput{
		Base:       "USD",
		Rates:      currency.Rates{Base: "USD"},
		Period:     ViewPeriod{Anchor: anchor, Now: now, WeekStart: time.Monday},
		Categories: categories,
		Accounts:   accounts,
		Recurring:  recurrings,
	}

	// 1. Not paid: Spent $0, Bills due $1,100, Free $200.
	unpaidView := EvaluateViewBudget(transport, baseIn)
	if !unpaidView.Valid || unpaidView.Status.Spent != usd(0) || unpaidView.Committed.Required != usd(110000) ||
		unpaidView.Committed.PaidByTransfer != usd(0) || unpaidView.FreeAfterCommitted != usd(20000) {
		t.Fatalf("unpaid view = %+v", unpaidView)
	}

	// 2. Paid as expense: Spent $1,100, Bills due $0, Free $200.
	expIn := baseIn
	expIn.Transactions = []domain.Transaction{
		{ID: "exp-m", AccountID: "chk", CategoryID: "cat-autoloan", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000)},
		{ID: "exp-p", AccountID: "chk", CategoryID: "cat-autoloan", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(-48000)},
	}
	expView := EvaluateViewBudget(transport, expIn)
	expFunds, err := CoverSourceFunds(transport, expIn)
	if err != nil {
		t.Fatal(err)
	}

	// 3. Paid by transfer: Spent $0, Bills due $0, PaidByTransfer $1,100, Free $200 (NEVER $1,300!).
	txIn := baseIn
	txIn.Transactions = []domain.Transaction{
		{ID: "tx-m-out", AccountID: "chk", TransferAccountID: "car-m", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000)},
		{ID: "tx-m-in", AccountID: "car-m", TransferAccountID: "chk", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(62000)},
		{ID: "tx-p-out", AccountID: "chk", TransferAccountID: "car-p", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(-48000)},
		{ID: "tx-p-in", AccountID: "car-p", TransferAccountID: "chk", Date: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(48000)},
	}
	txView := EvaluateViewBudget(transport, txIn)
	txFunds, err := CoverSourceFunds(transport, txIn)
	if err != nil {
		t.Fatal(err)
	}

	if !txView.Valid || txView.CommitmentError != nil {
		t.Fatalf("transfer view failed: %+v", txView)
	}
	if txView.Status.Spent != usd(0) || txView.Committed.Required != usd(0) || txView.Committed.PaidByTransfer != usd(110000) {
		t.Errorf("transfer view figures = spent:%v req:%v paidTx:%v, want $0 / $0 / $1,100",
			txView.Status.Spent, txView.Committed.Required, txView.Committed.PaidByTransfer)
	}
	if txView.FreeAfterCommitted != usd(20000) || txView.Committed.Free != usd(20000) {
		t.Errorf("transfer view Free = %v / meter %v, want $200 (must not jump back to $1,300)",
			txView.FreeAfterCommitted, txView.Committed.Free)
	}
	if txView.FreeAfterCommitted != expView.FreeAfterCommitted ||
		txView.Committed.Free != expView.Committed.Free ||
		txView.RestPerDay != expView.RestPerDay ||
		txView.Projection.Projected != expView.Projection.Projected ||
		txView.Projection.Committed != expView.Projection.Committed {
		t.Errorf("transfer vs expense parity mismatch:\n  transfer: free=%v meterFree=%v perDay=%d proj=%v paceCom=%v\n  expense:  free=%v meterFree=%v perDay=%d proj=%v paceCom=%v",
			txView.FreeAfterCommitted, txView.Committed.Free, txView.RestPerDay, txView.Projection.Projected, txView.Projection.Committed,
			expView.FreeAfterCommitted, expView.Committed.Free, expView.RestPerDay, expView.Projection.Projected, expView.Projection.Committed)
	}
	if txFunds.Movable != expFunds.Movable || txFunds.Committed != expFunds.Committed || txFunds.Free != expFunds.Free || txFunds.Free != usd(20000) {
		t.Errorf("CoverSourceFunds mismatch: transfer=%+v expense=%+v, want Free=$200", txFunds, expFunds)
	}

	// PlanCover MUST reject moving the already-paid $1,100 (or even $201) out of Transportation.
	if _, err := PlanCover([]domain.Budget{transport, dining}, []CoverRequest{{
		DestinationID: dining.ID,
		Shares:        map[string]money.Money{transport.ID: usd(110000)},
	}}, txIn); !errors.Is(err, ErrInsufficientSource) {
		t.Fatalf("PlanCover allowed moving transfer-paid $1,100: err=%v, want ErrInsufficientSource", err)
	}
	if _, err := PlanCover([]domain.Budget{transport, dining}, []CoverRequest{{
		DestinationID: dining.ID,
		Shares:        map[string]money.Money{transport.ID: usd(20001)},
	}}, txIn); !errors.Is(err, ErrInsufficientSource) {
		t.Fatalf("PlanCover allowed moving $200.01 when only $200 free: err=%v, want ErrInsufficientSource", err)
	}
	if _, err := PlanCover([]domain.Budget{transport, dining}, []CoverRequest{{
		DestinationID: dining.ID,
		Shares:        map[string]money.Money{transport.ID: usd(20000)},
	}}, txIn); err != nil {
		t.Fatalf("PlanCover rejected moving genuinely free $200: %v", err)
	}

	// 4. Discretionary spend ($150 gas) on top of transfer-paid bills must match expense-paid pace & Free ($50).
	gas := domain.Transaction{ID: "gas-1", AccountID: "chk", CategoryID: "cat-transport", Date: time.Date(2026, time.December, 18, 0, 0, 0, 0, time.UTC), Desc: "Gas", Amount: usd(-15000)}
	expWithGas := expIn
	expWithGas.Transactions = append(append([]domain.Transaction(nil), expIn.Transactions...), gas)
	txWithGas := txIn
	txWithGas.Transactions = append(append([]domain.Transaction(nil), txIn.Transactions...), gas)
	vExpGas, vTxGas := EvaluateViewBudget(transport, expWithGas), EvaluateViewBudget(transport, txWithGas)
	if vTxGas.FreeAfterCommitted != usd(5000) || vTxGas.FreeAfterCommitted != vExpGas.FreeAfterCommitted ||
		vTxGas.Projection.Projected != vExpGas.Projection.Projected || vTxGas.RestPerDay != vExpGas.RestPerDay {
		t.Errorf("with gas mismatch: tx=(free=%v proj=%v perDay=%d) exp=(free=%v proj=%v perDay=%d)",
			vTxGas.FreeAfterCommitted, vTxGas.Projection.Projected, vTxGas.RestPerDay,
			vExpGas.FreeAfterCommitted, vExpGas.Projection.Projected, vExpGas.RestPerDay)
	}

	// 5. Partial transfer payment (only Marcus $620 paid, Priya $480 still due): Free stays $200, Required=$480.
	partialIn := baseIn
	partialIn.Transactions = txIn.Transactions[:2]
	partialView := EvaluateViewBudget(transport, partialIn)
	partialFunds, err := CoverSourceFunds(transport, partialIn)
	if err != nil {
		t.Fatal(err)
	}
	if partialView.Committed.Required != usd(48000) || partialView.Committed.PaidByTransfer != usd(62000) ||
		partialView.Committed.Committed != usd(48000) || partialView.Committed.Free != usd(20000) ||
		partialView.FreeAfterCommitted != usd(20000) || partialFunds.Free != usd(20000) {
		t.Errorf("partial transfer view=%+v funds=%+v", partialView.Committed, partialFunds)
	}
}

func TestTightenedTransferToBillMatchingRejectsSavingsAndPartialLabels(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	start := time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC)
	rates := currency.Rates{Base: "USD"}
	budget := domain.Budget{
		ID: "bud-transport", Name: "Transportation", CategoryID: "cat-autoloan",
		Period: domain.PeriodMonthly, Limit: usd(130000),
	}
	bill := domain.Recurring{
		ID: "rec-carpay", Label: "Car payment", Amount: usd(-62000),
		Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC),
		AccountID: "chk", CategoryID: "cat-autoloan",
	}
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		{ID: "sav", Name: "Savings", Class: domain.ClassAsset, Type: domain.TypeSavings, Currency: "USD"},
		{ID: "loan", Name: "Auto Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"},
	}

	// Regression: transfer to savings described only as "Car" must NEVER clear "Car payment"
	// (neither with account metadata nor without it).
	savingsCar := []domain.Transaction{
		{ID: "tx-sav-car", AccountID: "chk", TransferAccountID: "sav", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car", Amount: usd(-62000)},
	}
	for _, withAccounts := range []bool{false, true} {
		var accts []domain.Account
		if withAccounts {
			accts = accounts
		}
		got, err := CommittedWithAccounts(budget, []domain.Recurring{bill}, savingsCar, Known{Accounts: accts}, usd(130000), start, end, rates, nil)
		if err != nil {
			t.Fatal(err)
		}
		if got.Required != usd(62000) || !got.PaidByTransfer.IsZero() || len(got.Items) != 1 {
			t.Errorf("withAccounts=%v: transfer to savings described as 'Car' cleared 'Car payment': %+v", withAccounts, got)
		}
	}

	// Even with the exact full bill label, a transfer to a non-liability savings account
	// without an explicit category or bill link must NOT settle the debt bill.
	savingsExactLabel := []domain.Transaction{
		{ID: "tx-sav-full", AccountID: "chk", TransferAccountID: "sav", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(-62000)},
	}
	gotSavFull, err := CommittedWithAccounts(budget, []domain.Recurring{bill}, savingsExactLabel, Known{Accounts: accounts}, usd(130000), start, end, rates, nil)
	if err != nil {
		t.Fatal(err)
	}
	if gotSavFull.Required != usd(62000) || !gotSavFull.PaidByTransfer.IsZero() {
		t.Errorf("unlinked transfer to savings account must not settle bill: %+v", gotSavFull)
	}

	// An explicitly categorized transfer to savings DOES settle the bill and stays deducted from Free.
	savingsExplicitCat := []domain.Transaction{
		{ID: "tx-sav-cat", AccountID: "chk", TransferAccountID: "sav", CategoryID: "cat-autoloan", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car fund", Amount: usd(-62000)},
	}
	gotSavCat, err := CommittedWithAccounts(budget, []domain.Recurring{bill}, savingsExplicitCat, Known{Accounts: accounts}, usd(130000), start, end, rates, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !gotSavCat.Required.IsZero() || gotSavCat.PaidByTransfer != usd(62000) || gotSavCat.Free != usd(68000) {
		t.Errorf("explicitly categorized transfer should settle and stay deducted: %+v", gotSavCat)
	}

	// Word-boundary check: bill labeled "Car" must NOT match "Card payment".
	shortBill := bill
	shortBill.Label = "Car"
	cardTransfer := []domain.Transaction{
		{ID: "tx-card", AccountID: "chk", TransferAccountID: "loan", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Card payment", Amount: usd(-62000)},
	}
	gotCard, err := CommittedWithAccounts(budget, []domain.Recurring{shortBill}, cardTransfer, Known{Accounts: accounts}, usd(130000), start, end, rates, nil)
	if err != nil {
		t.Fatal(err)
	}
	if gotCard.Required != usd(62000) || !gotCard.PaidByTransfer.IsZero() {
		t.Errorf("'Card payment' must not match bill labeled 'Car': %+v", gotCard)
	}

	// Transfer from an unrelated source account must not settle a bill bound to checking.
	wrongSource := []domain.Transaction{
		{ID: "tx-wrong-src", AccountID: "sav", TransferAccountID: "loan", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(-62000)},
	}
	gotWrongSrc, err := CommittedWithAccounts(budget, []domain.Recurring{bill}, wrongSource, Known{Accounts: accounts}, usd(130000), start, end, rates, nil)
	if err != nil {
		t.Fatal(err)
	}
	if gotWrongSrc.Required != usd(62000) || !gotWrongSrc.PaidByTransfer.IsZero() {
		t.Errorf("transfer from wrong source account must not settle bill: %+v", gotWrongSrc)
	}

	// Transfer excluded from reports must not settle the bill.
	excluded := []domain.Transaction{
		{ID: "tx-excl", AccountID: "chk", TransferAccountID: "loan", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(-62000), ExcludeFromReports: true},
	}
	gotExcl, err := CommittedWithAccounts(budget, []domain.Recurring{bill}, excluded, Known{Accounts: accounts}, usd(130000), start, end, rates, nil)
	if err != nil {
		t.Fatal(err)
	}
	if gotExcl.Required != usd(62000) || !gotExcl.PaidByTransfer.IsZero() {
		t.Errorf("report-excluded transfer must not settle bill: %+v", gotExcl)
	}

	// Transfer explicitly linked to a DIFFERENT bill account must not settle this bill.
	otherBillLink := []domain.Transaction{
		{ID: "tx-other-bill", AccountID: "chk", TransferAccountID: "loan", BillAccountID: "other-loan", Date: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment", Amount: usd(-62000)},
	}
	gotOtherLink, err := CommittedWithAccounts(budget, []domain.Recurring{bill}, otherBillLink, Known{Accounts: accounts}, usd(130000), start, end, rates, nil)
	if err != nil {
		t.Fatal(err)
	}
	if gotOtherLink.Required != usd(62000) || !gotOtherLink.PaidByTransfer.IsZero() {
		t.Errorf("transfer linked to another bill account must not settle bill: %+v", gotOtherLink)
	}
}

func TestPeriodLeftAndEndedPeriodTransferBills(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }

	if got, err := PeriodLeft(usd(118203), usd(110000)); err != nil || got != usd(8203) {
		t.Fatalf("PeriodLeft($1,182.03, $1,100) = %v, %v; want $82.03", got, err)
	}
	if got, err := PeriodLeft(usd(40000), money.Money{}); err != nil || got != usd(40000) {
		t.Fatalf("PeriodLeft with empty zero paid = %v, %v; want $400", got, err)
	}
	if _, err := PeriodLeft(usd(40000), usd(-1)); err == nil {
		t.Fatalf("PeriodLeft accepted negative paidByTransfer")
	}
	if _, err := PeriodLeft(usd(40000), money.New(100, "EUR")); err == nil {
		t.Fatalf("PeriodLeft accepted mismatched currency")
	}
	if _, err := StatusLeft(Status{Remaining: usd(40000), Error: &BudgetEvaluationError{BudgetID: "b1"}}); err == nil {
		t.Fatalf("StatusLeft ignored Status.Error")
	}
	if _, err := StatusLeft(Status{Remaining: usd(40000), CommitmentError: &BudgetEvaluationError{BudgetID: "b1"}}); err == nil {
		t.Fatalf("StatusLeft ignored Status.CommitmentError")
	}

	// Ended period: bills still to come must be zero, while transfer-paid bills remain known.
	categories := []domain.Category{
		{ID: "cat-transport", Name: "Transportation", Kind: domain.KindExpense},
		{ID: "cat-autoloan", Name: "Auto loans", Kind: domain.KindExpense, ParentID: "cat-transport"},
	}
	accounts := []domain.Account{
		{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"},
		{ID: "car", Name: "Car Loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: "USD"},
	}
	budget := domain.Budget{
		ID: "bud-transport", Name: "Transportation", Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID,
		CategoryID: "cat-transport", Period: domain.PeriodMonthly, Limit: usd(130000),
	}
	recurrings := []domain.Recurring{
		{ID: "rec-carpay-m", Label: "Car payment (Marcus)", Amount: usd(-62000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 15, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan"},
		{ID: "rec-carpay-p", Label: "Car payment (Priya)", Amount: usd(-48000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-autoloan"},
		// Unpaid bill in ended period must NOT show up as Required/Items.
		{ID: "rec-unpaid", Label: "Parking pass", Amount: usd(-5000), Cadence: domain.CadenceMonthly, NextDue: time.Date(2026, time.December, 20, 0, 0, 0, 0, time.UTC), AccountID: "chk", CategoryID: "cat-transport"},
	}
	txns := []domain.Transaction{
		{ID: "tx-gas", AccountID: "chk", CategoryID: "cat-transport", Date: time.Date(2026, time.November, 8, 0, 0, 0, 0, time.UTC), Amount: usd(-11797)},
		{ID: "tx-cm", AccountID: "chk", TransferAccountID: "car", Date: time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Marcus)", Amount: usd(-62000)},
		{ID: "tx-cp", AccountID: "chk", TransferAccountID: "car", Date: time.Date(2026, time.November, 17, 0, 0, 0, 0, time.UTC), Desc: "Car payment (Priya)", Amount: usd(-48000)},
	}
	in := ViewInput{
		Base: "USD", Rates: currency.Rates{Base: "USD"},
		Period:     ViewPeriod{Anchor: time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC), Now: time.Date(2026, time.December, 27, 12, 0, 0, 0, time.UTC), WeekStart: time.Monday},
		Categories: categories, Accounts: accounts, Recurring: recurrings, Transactions: txns,
	}
	v := EvaluateViewBudget(budget, in)
	if !v.Valid {
		t.Fatalf("ended period failed: %+v", v.Error)
	}
	if !v.Committed.Required.IsZero() || len(v.Committed.Items) != 0 {
		t.Errorf("ended period still reports upcoming bills: Required=%v Items=%+v", v.Committed.Required, v.Committed.Items)
	}
	if v.Committed.PaidByTransfer != usd(110000) {
		t.Errorf("ended period PaidByTransfer = %v, want $1,100", v.Committed.PaidByTransfer)
	}
	if left, err := StatusLeft(v.Status); err != nil || left != usd(8203) {
		t.Errorf("ended period StatusLeft = %v, %v; want $82.03", left, err)
	}
}
