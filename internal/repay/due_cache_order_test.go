// SPDX-License-Identifier: MIT

package repay

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// TestRandomQuestionOrderAgainstFreshBookAndHousehold asks random questions in random orders on a
// reused Household.Remembering() and Book, comparing every single answer with a freshly constructed
// uncached one. Catches stale or incomplete incremental extensions such as assigning.extend losing
// a completed older due date when assigning.older advances oldest past it.
func TestRandomQuestionOrderAgainstFreshBookAndHousehold(t *testing.T) {
	rng := rand.New(rand.NewPCG(20261229, 700101))
	dueDays := []int{1, 5, 10, 15, 28, 29, 30, 31}

	for trial := range 60 {
		dueDay := dueDays[rng.IntN(len(dueDays))]
		opening := int64(5_000_00 + rng.IntN(25_000_00))
		apr := float64(300+rng.IntN(1200)) / 100.0
		minPay := int64(400_00 + rng.IntN(400_00))
		loan := dueLoan(fmt.Sprintf("rnd-%d", trial), opening, minPay, apr, dueDay)
		if rng.IntN(2) == 0 {
			loan.BalanceAsOf = day(2026, time.Month(2+rng.IntN(3)), 1+rng.IntN(25))
		}
		if rng.IntN(3) == 0 {
			inc := money.New(int64(25_00+rng.IntN(75_00)), "USD")
			loan.PaymentIncludes = &inc
		}
		if rng.IntN(3) == 0 {
			loan = loan.WithRateChange(float64(300+rng.IntN(1200))/100.0, day(2026, time.Month(3+rng.IntN(4)), 1))
		}

		var rows []domain.Transaction
		now := day(2026, 8, 15)
		nPays := 2 + rng.IntN(5)
		cur := day(2026, 1, 15)
		for p := range nPays {
			cur = cur.AddDate(0, 0, 10+rng.IntN(40))
			amt := minPay
			switch rng.IntN(4) {
			case 0:
				amt = minPay / 2
			case 1:
				amt = minPay + 100_00
			}
			row := payRow(fmt.Sprintf("p%d", p), loan.ID, cur, amt)
			var err error
			rows, err = PreviewAdded(loan, rows, []domain.Transaction{row}, now, nil)
			if err != nil {
				t.Fatalf("trial %d setup: %v", trial, err)
			}
		}

		today := day(2026, 6, 15)
		var items []domain.Recurring
		if rng.IntN(2) == 0 {
			items = append(items, domain.Recurring{
				ID: "b1", Label: "Loan payment", Amount: money.New(-minPay, "USD"),
				Cadence: domain.CadenceMonthly, NextDue: bills.NextDue(dueDay, day(2026, 5, 1)),
				AccountID: "chk", PaysAccountID: loan.ID,
				Autopost: rng.IntN(2) == 0,
			})
		}
		chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
		makeH := func(at time.Time) Household {
			accts := []domain.Account{loan, chk}
			accts, lent := WithBills(accts, items, currency.Rates{})
			return Household{
				Accounts: accts, Items: items, Lent: lent,
				Rows: func(id string) []domain.Transaction {
					if id == loan.ID {
						return slices.Clone(rows)
					}
					return nil
				},
				Stated: func(a domain.Account) (int64, bool) {
					if a.ID != loan.ID {
						return 100_000_00, true
					}
					b, err := ledger.BalanceThrough(a, rows, at)
					return reconcile.Stated(b.Amount, reconcile.ConventionFor(a)), err == nil
				},
				Today: at, Now: at,
				Dealt: func(string, time.Time) (bool, error) { return false, nil },
			}
		}

		reused := makeH(today).Remembering()
		fresh := makeH(today)

		probeDues := []time.Time{
			bills.NextDue(dueDay, day(2026, 4, 1)),
			bills.NextDue(dueDay, day(2026, 6, 1)),
			bills.NextDue(dueDay, day(2026, 7, 1)),
			bills.NextDue(dueDay, day(2026, 9, 1)),
			bills.NextDue(dueDay, day(2026, 6, 1)),
		}
		ops := []int{0, 1, 2, 3, 4, 5, 6, 7}
		rng.Shuffle(len(ops), func(i, j int) { ops[i], ops[j] = ops[j], ops[i] })

		for _, op := range ops {
			switch op {
			case 0:
				got, okG, err := reused.Begin(loan, loan.MinPayment)
				want, okW, errW := fresh.Begin(loan, loan.MinPayment)
				if err != nil || errW != nil || okG != okW || !reflect.DeepEqual(got, want) {
					t.Fatalf("trial %d Begin mismatch: got=(%+v,%v,%v) want=(%+v,%v,%v)", trial, got, okG, err, want, okW, errW)
				}
			case 1:
				for _, d := range probeDues {
					got, err := reused.Opening(loan, loan.MinPayment, d, dueDay, 0)
					want, errW := fresh.Opening(loan, loan.MinPayment, d, dueDay, 0)
					if err != nil || errW != nil || !reflect.DeepEqual(got, want) {
						t.Fatalf("trial %d Opening(%s) mismatch: got=(%+v,%v) want=(%+v,%v)", trial, d.Format(time.DateOnly), got, err, want, errW)
					}
				}
			case 2:
				for _, amt := range []int64{minPay / 2, minPay, minPay * 2} {
					got, err := reused.Charges(loan, money.New(amt, "USD"))
					want, errW := fresh.Charges(loan, money.New(amt, "USD"))
					if err != nil || errW != nil || got != want {
						t.Fatalf("trial %d Charges(%d) mismatch: got=(%+v,%v) want=(%+v,%v)", trial, amt, got, err, want, errW)
					}
				}
			case 3:
				for _, d := range probeDues {
					got, err := reused.Done(loan, d)
					want, errW := fresh.Done(loan, d)
					if err != nil || errW != nil || got != want {
						t.Fatalf("trial %d Done(%s) mismatch: got=(%v,%v) want=(%v,%v)", trial, d.Format(time.DateOnly), got, err, want, errW)
					}
				}
			case 4:
				for _, d := range probeDues {
					got, err := reused.NothingLeft(loan.ID, d)
					want, errW := fresh.NothingLeft(loan.ID, d)
					if err != nil || errW != nil || got != want {
						t.Fatalf("trial %d NothingLeft(%s) mismatch: got=(%v,%v) want=(%v,%v)", trial, d.Format(time.DateOnly), got, err, want, errW)
					}
				}
			case 5:
				openBills := []bills.Bill{
					{AccountID: loan.ID, Amount: loan.MinPayment, DueDate: bills.NextDue(dueDay, day(2026, 7, 1)), Scheduled: bills.NextDue(dueDay, day(2026, 7, 1))},
					{AccountID: loan.ID, Amount: loan.MinPayment, DueDate: bills.NextDue(dueDay, day(2026, 8, 1)), Scheduled: bills.NextDue(dueDay, day(2026, 8, 1))},
				}
				added := []domain.Transaction{
					payRow("fut-1", loan.ID, day(2026, 7, 5), minPay/2),
				}
				got, err := reused.OnTheirDays(loan, openBills, added)
				want, errW := fresh.OnTheirDays(loan, openBills, added)
				if err != nil || errW != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("trial %d OnTheirDays mismatch: got=(%+v,%v) want=(%+v,%v)", trial, got, err, want, errW)
				}
			case 6:
				got, err := reused.Given()
				want, errW := fresh.Given()
				if err != nil || errW != nil || !reflect.DeepEqual(got, want) {
					t.Fatalf("trial %d Given mismatch: got=(%+v,%v) want=(%+v,%v)", trial, got, err, want, errW)
				}
			case 7:
				b := NewBook(loan, rows, today).AskedBy(&reused)
				dates := []time.Time{today, today.AddDate(0, 3, 0), today, today.AddDate(0, -2, 0), today}
				for _, dt := range dates {
					gotM, err := b.Missing(dt)
					fb := NewBook(loan, rows, today).AskedBy(&fresh)
					wantM, errW := fb.Missing(dt)
					if err != nil || errW != nil || gotM != wantM {
						t.Fatalf("trial %d Missing(%s) mismatch: got=(%d,%v) want=(%d,%v)", trial, dt.Format(time.DateOnly), gotM, err, wantM, errW)
					}
					due := bills.NextDue(dueDay, dt)
					gotR, err := b.ratesFor(dt, due)
					wantR, errW := fb.ratesFor(dt, due)
					if err != nil || errW != nil || !reflect.DeepEqual(gotR, wantR) {
						t.Fatalf("trial %d ratesFor(%s) mismatch: got=(%v,%v) want=(%v,%v)", trial, dt.Format(time.DateOnly), gotR, err, wantR, errW)
					}
				}
			}
		}
	}
}

// TestExtendDuePlanMatchesFreshOnMarkedLaterPayment checks that extendDuePlan includes the newly
// added payment in extP.moves so paidOnDay sees it when an older due date was marked paid on that day.
func TestExtendDuePlanMatchesFreshOnMarkedLaterPayment(t *testing.T) {
	loan := dueLoan("marked", 10_000_00, 500_00, 12.0, 10)
	now := day(2026, 5, 1)
	p1 := payRow("p1", "marked", day(2026, 2, 10), 500_00)
	p2 := payRow("p2", "marked", day(2026, 4, 12), 500_00) // pays late-marked March 10 on April 12
	rows1, err := PreviewAdded(loan, nil, []domain.Transaction{p1}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	baseH := Household{
		Accounts: []domain.Account{loan},
		Rows:     func(id string) []domain.Transaction { return rows1 },
		Stated:   func(domain.Account) (int64, bool) { return -9_600_00, true },
		Today:    day(2026, 4, 12),
		Now:      day(2026, 4, 12),
		Dealt: func(billID string, due time.Time) (bool, error) {
			return billID == loan.ID && due.Equal(day(2026, 3, 10)), nil
		},
		DealtOn: func(billID string, due time.Time) (time.Time, error) {
			if billID == loan.ID && due.Equal(day(2026, 3, 10)) {
				return day(2026, 4, 12), nil
			}
			return time.Time{}, nil
		},
	}
	cachedH := baseH.Remembering()
	basePlan, err := cachedH.baseDuePlan(loan, rows1, false)
	if err != nil {
		t.Fatal(err)
	}
	gotRows, _, err := previewAddedWithPlan(loan, rows1, []domain.Transaction{p2}, now, &cachedH, &cachedH, basePlan)
	if err != nil {
		t.Fatal(err)
	}
	wantRows, err := PreviewAdded(loan, rows1, []domain.Transaction{p2}, now, &baseH)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotRows, wantRows) {
		t.Fatalf("extendDuePlan with late-marked due date diverged from fresh:\ngot  %+v\nwant %+v", gotRows, wantRows)
	}
}

// TestHouseholdRememberingTwoLoansAndOrderParity verifies that Household.Remembering() matches an
// uncached Household when Charges is queried with modified debt terms, when two loans interact in
// OnTheirDays (one paid from the other's account), and when named payments are dated after unnamed ones.
func TestHouseholdRememberingTwoLoansAndOrderParity(t *testing.T) {
	today := day(2026, 4, 15)
	rates := currency.Rates{
		Base:  "USD",
		Rates: map[string]money.Rate{"EUR": currency.Quote(1.1)},
	}
	l1 := dueLoan("loan1", 10_000_00, 400_00, 6.0, 10)
	l2 := dueLoan("loan2", 8_000_00, 300_00, 9.0, 20)
	l2.Currency = "EUR"
	l2.OpeningBalance = money.New(-8_000_00, "EUR")
	l2.MinPayment = money.New(300_00, "EUR")

	billL1 := domain.Recurring{
		ID: "bill-l1", Label: "Loan 1 Bill", Amount: money.New(-350_00, "EUR"),
		Cadence: domain.CadenceMonthly, NextDue: day(2026, 5, 10),
		AccountID: "loan2", PaysAccountID: "loan1", Autopost: true,
	}
	billL2 := domain.Recurring{
		ID: "bill-l2", Label: "Loan 2 Bill", Amount: money.New(-300_00, "EUR"),
		Cadence: domain.CadenceMonthly, NextDue: day(2026, 4, 20),
		AccountID: "chk-eur", PaysAccountID: "loan2",
	}
	chkEUR := domain.Account{ID: "chk-eur", Name: "EUR Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"}

	rowsByAcct := map[string][]domain.Transaction{
		"loan1": {
			{ID: "t1-in", AccountID: "loan1", TransferAccountID: "loan2", TransferGroupID: "g1", Date: day(2026, 3, 10), Amount: money.New(400_00, "USD")},
			{ID: "loan-interest-loan1-2026-03", AccountID: "loan1", Date: day(2026, 3, 10), Amount: money.New(-50_00, "USD")},
			{ID: "t2-in", AccountID: "loan1", TransferAccountID: "loan2", TransferGroupID: "g2", Date: day(2026, 4, 10), Amount: money.New(400_00, "USD")},
			{ID: "loan-interest-loan1-2026-04", AccountID: "loan1", Date: day(2026, 4, 10), Amount: money.New(-48_25, "USD")},
		},
		"loan2": {
			{ID: "t1-out", AccountID: "loan2", TransferAccountID: "loan1", TransferGroupID: "g1", Date: day(2026, 3, 10), Amount: money.New(-360_00, "EUR")},
			{ID: "t2-out", AccountID: "loan2", TransferAccountID: "loan1", TransferGroupID: "g2", Date: day(2026, 4, 10), Amount: money.New(-360_00, "EUR")},
			{ID: "p2-1", AccountID: "loan2", TransferAccountID: "chk-eur", TransferGroupID: "g3", Date: day(2026, 3, 20), Amount: money.New(300_00, "EUR")},
			{ID: "loan-interest-loan2-2026-03", AccountID: "loan2", Date: day(2026, 3, 20), Amount: money.New(-60_00, "EUR")},
		},
		"chk-eur": {
			{ID: "p2-1-out", AccountID: "chk-eur", TransferAccountID: "loan2", TransferGroupID: "g3", Date: day(2026, 3, 20), Amount: money.New(-300_00, "EUR")},
		},
	}

	makeHousehold := func() Household {
		accts := []domain.Account{l1, l2, chkEUR}
		items := []domain.Recurring{billL1, billL2}
		accts, lent := WithBills(accts, items, rates)
		return Household{
			Accounts: accts, Items: items, Lent: lent,
			Rows: func(id string) []domain.Transaction { return slices.Clone(rowsByAcct[id]) },
			Stated: func(a domain.Account) (int64, bool) {
				b, err := ledger.BalanceThrough(a, rowsByAcct[a.ID], today)
				return reconcile.Stated(b.Amount, reconcile.ConventionFor(a)), err == nil
			},
			Today: today, Now: today,
			Dealt: func(string, time.Time) (bool, error) { return false, nil },
			Rates: rates,
		}
	}

	cached := makeHousehold().Remembering()
	plain := makeHousehold()

	l1HigherAPR := l1
	apr18 := 18.0
	l1HigherAPR.InterestRateAPR = &apr18
	l1WithEscrow := l1
	esc := money.New(100_00, "USD")
	l1WithEscrow.PaymentIncludes = &esc

	for _, tc := range []struct {
		name string
		acct domain.Account
		amt  money.Money
	}{
		{"l1 base", l1, money.New(400_00, "USD")},
		{"l1 higher APR", l1HigherAPR, money.New(400_00, "USD")},
		{"l1 with escrow", l1WithEscrow, money.New(400_00, "USD")},
		{"l1 base again", l1, money.New(400_00, "USD")},
		{"l2 base", l2, money.New(300_00, "EUR")},
	} {
		got, err := cached.Charges(tc.acct, tc.amt)
		if err != nil {
			t.Fatalf("cached.Charges(%s): %v", tc.name, err)
		}
		want, err := plain.Charges(tc.acct, tc.amt)
		if err != nil {
			t.Fatalf("plain.Charges(%s): %v", tc.name, err)
		}
		if got != want {
			t.Fatalf("Charges(%s) mismatch:\ngot  %+v\nwant %+v", tc.name, got, want)
		}
	}

	openL1 := []bills.Bill{
		{AccountID: bills.RecurringBill("bill-l1"), Amount: money.New(350_00, "EUR"), DueDate: day(2026, 5, 10), Scheduled: day(2026, 5, 10)},
		{AccountID: bills.RecurringBill("bill-l1"), Amount: money.New(350_00, "EUR"), DueDate: day(2026, 6, 10), Scheduled: day(2026, 6, 10)},
	}
	futureXfer := []domain.Transaction{
		{ID: "fut-in", AccountID: "loan1", TransferAccountID: "loan2", TransferGroupID: "gf", Date: day(2026, 5, 5), Amount: money.New(200_00, "USD")},
		{ID: "fut-out", AccountID: "loan2", TransferAccountID: "loan1", TransferGroupID: "gf", Date: day(2026, 5, 5), Amount: money.New(-180_00, "EUR")},
	}
	gotDays, err := cached.OnTheirDays(l1, openL1, futureXfer)
	if err != nil {
		t.Fatalf("cached.OnTheirDays: %v", err)
	}
	wantDays, err := plain.OnTheirDays(l1, openL1, futureXfer)
	if err != nil {
		t.Fatalf("plain.OnTheirDays: %v", err)
	}
	if !reflect.DeepEqual(gotDays, wantDays) {
		t.Fatalf("OnTheirDays mismatch:\ngot  %+v\nwant %+v", gotDays, wantDays)
	}
}

// TestBookBeforeAndReuseClearsStaleCachedPlan checks that Book.Before, Book.AskedBy, Book.FreeWith,
// and reusing a Book after Follow / FollowAll never return stale answers from cachedPlan.
func TestBookBeforeAndReuseClearsStaleCachedPlan(t *testing.T) {
	loan := dueLoan("reuse", 10_000_00, 500_00, 12.0, 10)
	now := day(2026, 6, 30)
	p1 := payRow("p1", "reuse", day(2026, 2, 10), 500_00)
	p2 := payRow("p2", "reuse", day(2026, 3, 10), 500_00)
	p3 := payRow("p3", "reuse", day(2026, 4, 10), 500_00)

	b := NewBook(loan, []domain.Transaction{p1}, now)
	if _, err := b.Follow(InterestPart, []Change{{After: &p1}}, Scope{}); err != nil {
		t.Fatalf("first Follow: %v", err)
	}
	rowsAfterP1 := slices.Clone(b.Rows)

	b.Rows = append(b.Rows, p2)
	got2, err := b.Follow(InterestPart, []Change{{After: &p2}}, Scope{})
	if err != nil {
		t.Fatalf("second Follow: %v", err)
	}
	fresh := NewBook(loan, append(slices.Clone(rowsAfterP1), p2), now)
	want2, err := fresh.Follow(InterestPart, []Change{{After: &p2}}, Scope{})
	if err != nil {
		t.Fatalf("fresh second Follow: %v", err)
	}
	if !reflect.DeepEqual(got2, want2) || !reflect.DeepEqual(b.Rows, fresh.Rows) {
		t.Fatalf("reused Book after add differs from fresh")
	}

	p2Moved := p2
	p2Moved.Date = day(2026, 5, 10)
	b.Rows[b.Find(p2.ID)] = p2Moved
	b.Rows = append(b.Rows, p3)
	if _, err := b.Follow(InterestPart, []Change{{Before: &p2, After: &p2Moved}, {After: &p3}}, Scope{}); err != nil {
		t.Fatalf("third Follow: %v", err)
	}

	p2MovedIntID := ShareID(InterestPrefix, loan.ID, day(2026, 5, 10))
	p2MovedInt := b.Rows[b.Find(p2MovedIntID)]
	before := b.Before([]Change{{After: &p2Moved}, {After: &p2MovedInt}})
	gotRates, err := before.ratesFor(day(2026, 5, 10), day(2026, 5, 10))
	if err != nil {
		t.Fatalf("before.ratesFor: %v", err)
	}
	freshBefore := NewBook(loan, before.Rows, now)
	wantRates, err := freshBefore.ratesFor(day(2026, 5, 10), day(2026, 5, 10))
	if err != nil {
		t.Fatalf("freshBefore.ratesFor: %v", err)
	}
	if !reflect.DeepEqual(gotRates, wantRates) {
		t.Fatalf("before.ratesFor = %v, want %v", gotRates, wantRates)
	}
}

// TestHouseholdRememberingConcurrentMultiCurrency exercises concurrent readers calling Given,
// Charges, Begin, OnTheirDays, and Done on a single Remembering() Household with multi-currency bills.
func TestHouseholdRememberingConcurrentMultiCurrency(t *testing.T) {
	today := day(2026, 12, 15)
	rates := currency.Rates{
		Base:  "USD",
		Rates: map[string]money.Rate{"EUR": currency.Quote(1.1)},
	}
	loan := dueLoan("mc-loan", 20_000_00, 400_00, 6.0, 10)
	chkEUR := domain.Account{ID: "chk-eur", Name: "EUR Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "EUR"}
	bill := domain.Recurring{
		ID: "bill-eur", Label: "Loan EUR Bill", Amount: money.New(-350_00, "EUR"),
		Cadence: domain.CadenceMonthly, NextDue: day(2026, 1, 10),
		AccountID: "chk-eur", PaysAccountID: "mc-loan",
	}
	var loanRows, chkRows []domain.Transaction
	for m := 1; m <= 12; m++ {
		d := day(2026, time.Month(m), 10)
		gid := fmt.Sprintf("g-%d", m)
		loanRows = append(loanRows, domain.Transaction{
			ID: fmt.Sprintf("in-%d", m), AccountID: "mc-loan", TransferAccountID: "chk-eur",
			TransferGroupID: gid, Date: d, Amount: money.New(400_00, "USD"),
		})
		chkRows = append(chkRows, domain.Transaction{
			ID: fmt.Sprintf("out-%d", m), AccountID: "chk-eur", TransferAccountID: "mc-loan",
			TransferGroupID: gid, Date: d, Amount: money.New(-350_00, "EUR"),
		})
	}
	accts, lent := WithBills([]domain.Account{loan, chkEUR}, []domain.Recurring{bill}, rates)
	conc := Household{
		Accounts: accts, Items: []domain.Recurring{bill}, Lent: lent,
		Rows: func(id string) []domain.Transaction {
			if id == "mc-loan" {
				return slices.Clone(loanRows)
			}
			return slices.Clone(chkRows)
		},
		Stated: func(a domain.Account) (int64, bool) {
			if a.ID == "mc-loan" {
				return -15_200_00, true
			}
			return 50_000_00, true
		},
		Today: today, Now: today,
		Dealt: func(string, time.Time) (bool, error) { return false, nil },
		Rates: rates,
	}.Remembering()

	var wg sync.WaitGroup
	errs := make(chan error, 512)
	for g := range 16 {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for step := range 16 {
				switch (worker + step) % 4 {
				case 0:
					if _, err := conc.Given(); err != nil {
						errs <- fmt.Errorf("Given: %w", err)
					}
				case 1:
					if _, err := conc.Charges(loan, money.New(400_00, "USD")); err != nil {
						errs <- fmt.Errorf("Charges: %w", err)
					}
				case 2:
					if _, _, err := conc.Begin(loan, loan.MinPayment); err != nil {
						errs <- fmt.Errorf("Begin: %w", err)
					}
				case 3:
					if _, err := conc.Done(loan, day(2026, 12, 10)); err != nil {
						errs <- fmt.Errorf("Done: %w", err)
					}
				}
			}
		}(g)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent multi-currency error: %v", err)
	}
}

// TestExtendDuePlanFallsBackWhenPaymentMatchesEarlierMarkedDay verifies two bugs surfaced by
// randomtest seed 33:
//  1. Adding a payment on a day where an earlier due date was already marked paid flips paidOnDay
//     for that marked day from false to true, so canExtendDuePlan must fall back to a fresh build.
//  2. When a partially paid open due date already has booked interest in its own month, Begin must
//     run bookedWithPlan (restate) so the preview matches what booking produces.
func TestExtendDuePlanFallsBackWhenPaymentMatchesEarlierMarkedDay(t *testing.T) {
	loan := dueLoan("marked-flip", 25_000_00, 625_00, 11.0, 6)
	now := day(2026, 4, 6)
	// Payment 1 on 04-04 paid half of April's due (04-06) after March's due (03-06) was marked paid
	// on 04-06 without a payment on 04-06 yet.
	p1 := payRow("p1", loan.ID, day(2026, 2, 6), 625_00)
	p2 := payRow("p2", loan.ID, day(2026, 4, 4), 200_00)
	p3 := payRow("p3", loan.ID, day(2026, 4, 6), 425_00)

	baseH := Household{
		Accounts: []domain.Account{loan},
		Stated:   func(domain.Account) (int64, bool) { return -24_000_00, true },
		Today:    now,
		Now:      now,
		Dealt: func(billID string, due time.Time) (bool, error) {
			return billID == loan.ID && due.Equal(day(2026, 3, 6)), nil
		},
		DealtOn: func(billID string, due time.Time) (time.Time, error) {
			if billID == loan.ID && due.Equal(day(2026, 3, 6)) {
				return day(2026, 4, 6), nil
			}
			return time.Time{}, nil
		},
	}
	rows, err := PreviewAdded(loan, nil, []domain.Transaction{p1, p2}, now, &baseH)
	if err != nil {
		t.Fatal(err)
	}
	baseH.Rows = func(string) []domain.Transaction { return slices.Clone(rows) }
	cachedH := baseH.Remembering()

	basePlan, err := cachedH.baseDuePlan(loan, rows, false)
	if err != nil {
		t.Fatal(err)
	}
	gotRows, _, err := previewAddedWithPlan(loan, rows, []domain.Transaction{p3}, now, &cachedH, &cachedH, basePlan)
	if err != nil {
		t.Fatal(err)
	}
	wantRows, err := PreviewAdded(loan, rows, []domain.Transaction{p3}, now, &baseH)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotRows, wantRows) {
		t.Fatalf("previewAddedWithPlan diverged when adding payment on earlier marked day:\ngot  %+v\nwant %+v", gotRows, wantRows)
	}

	gotOpen, _, err := cachedH.Begin(loan, p3.Amount)
	if err != nil {
		t.Fatal(err)
	}
	wantOpen, _, err := baseH.Begin(loan, p3.Amount)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotOpen, wantOpen) {
		t.Fatalf("Begin cached=%+v vs fresh=%+v", gotOpen, wantOpen)
	}
	if gotOpen.Interest == nil {
		t.Fatalf("expected Begin to compute Interest, got nil (%+v)", gotOpen)
	}
	// Verify Begin's interest delta equals actual booked delta for p3.
	sumInt := func(rs []domain.Transaction) int64 {
		var s int64
		for _, r := range rs {
			if r.ID == InterestPrefix+loan.ID+"-2026-02" || r.ID == InterestPrefix+loan.ID+"-2026-03" || r.ID == InterestPrefix+loan.ID+"-2026-04" {
				s += -r.Amount.Amount
			}
		}
		return s
	}
	bookedDelta := sumInt(wantRows) - sumInt(rows)
	if *gotOpen.Interest != bookedDelta {
		t.Fatalf("Begin showed interest %d, booked delta %d", *gotOpen.Interest, bookedDelta)
	}
}

// TestRememberingPaymentsAndAskedValidateDebtTerms verifies that Household.Remembering() does not
// reuse cached Payments, asked, or monthCache entries when called with modified debt terms.
func TestRememberingPaymentsAndAskedValidateDebtTerms(t *testing.T) {
	today := day(2026, 4, 15)
	loan := dueLoan("terms-cache", 10_000_00, 400_00, 6.0, 10)
	rows := []domain.Transaction{
		payRow("p1", loan.ID, day(2026, 4, 10), 400_00),
	}
	makeH := func() Household {
		return Household{
			Accounts: []domain.Account{loan},
			Rows:     func(id string) []domain.Transaction { return slices.Clone(rows) },
			Stated:   func(a domain.Account) (int64, bool) { return -9_600_00, true },
			Today:    today, Now: today,
			Dealt: func(string, time.Time) (bool, error) { return false, nil },
		}
	}
	cached := makeH().Remembering()
	plain := makeH()

	// Warm caches with original loan (DueDayOfMonth=10, MinPayment=$400).
	if _, err := cached.Payments(loan); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cached.Begin(loan, loan.MinPayment); err != nil {
		t.Fatal(err)
	}

	// Query with modified terms (same due day 10, higher MinPayment=$800) so Done must be false,
	// proving Payments cache validates debt terms rather than reusing the $400 Payments.
	higherMin := loan
	higherMin.MinPayment = money.New(800_00, "USD")
	gotHigher, err := cached.Done(higherMin, day(2026, 4, 10))
	if err != nil {
		t.Fatal(err)
	}
	wantHigher, err := plain.Done(higherMin, day(2026, 4, 10))
	if err != nil {
		t.Fatal(err)
	}
	if gotHigher != wantHigher || gotHigher {
		t.Fatalf("Done(higherMin) = %v, want %v (false)", gotHigher, wantHigher)
	}

	// Query with modified terms (DueDayOfMonth=25, MinPayment=$800): cached must match plain.
	modified := loan
	modified.DueDayOfMonth = 25
	modified.MinPayment = money.New(800_00, "USD")

	gotDone, err := cached.Done(modified, day(2026, 4, 25))
	if err != nil {
		t.Fatal(err)
	}
	wantDone, err := plain.Done(modified, day(2026, 4, 25))
	if err != nil {
		t.Fatal(err)
	}
	if gotDone != wantDone {
		t.Fatalf("Done(modified) = %v, want %v (stale cached Payments reused)", gotDone, wantDone)
	}

	gotBegin, okG, err := cached.Begin(modified, modified.MinPayment)
	if err != nil {
		t.Fatal(err)
	}
	wantBegin, okW, err := plain.Begin(modified, modified.MinPayment)
	if err != nil {
		t.Fatal(err)
	}
	if okG != okW || !reflect.DeepEqual(gotBegin, wantBegin) {
		t.Fatalf("Begin(modified) mismatch:\ngot  (%+v, %v)\nwant (%+v, %v)", gotBegin, okG, wantBegin, okW)
	}
}

// TestBookHasNoStalePlanAfterDirectRowsMutation verifies that mutating Book.Rows directly after
// Follow never causes a later ratesFor call to read a stale plan.
func TestBookHasNoStalePlanAfterDirectRowsMutation(t *testing.T) {
	loan := dueLoan("direct-mut", 10_000_00, 500_00, 12.0, 10)
	now := day(2026, 5, 1)
	p1 := payRow("p1", loan.ID, day(2026, 2, 10), 500_00)
	p2 := payRow("p2", loan.ID, day(2026, 3, 10), 500_00)

	b := NewBook(loan, []domain.Transaction{p1}, now)
	if _, err := b.Follow(InterestPart, []Change{{After: &p1}}, Scope{}); err != nil {
		t.Fatal(err)
	}
	// Mutate exported Rows directly (no Book method called).
	b.Rows = append(b.Rows, p2)

	got, err := b.ratesFor(day(2026, 3, 10), day(2026, 3, 10))
	if err != nil {
		t.Fatal(err)
	}
	want, err := NewBook(loan, b.Rows, now).ratesFor(day(2026, 3, 10), day(2026, 3, 10))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ratesFor after direct Rows mutation = %v, want %v", got, want)
	}
}

// TestCanExtendDuePlanChecksAllDebtTerms verifies that extendDuePlan refuses to extend when
// debt terms (APR, PastPayments.Includes, or row count) differ between before and after.
func TestCanExtendDuePlanChecksAllDebtTerms(t *testing.T) {
	loan := dueLoan("ext-terms", 10_000_00, 500_00, 6.0, 10)
	inc1 := money.New(50_00, "USD")
	inc2 := money.New(75_00, "USD")
	loan.PastPayments = []domain.PastPayment{{Until: day(2026, 2, 1), Amount: money.New(500_00, "USD"), Includes: &inc1}}
	now := day(2026, 5, 1)
	p1 := payRow("p1", loan.ID, day(2026, 2, 10), 500_00)
	p2 := payRow("p2", loan.ID, day(2026, 3, 10), 500_00)

	beforeBook := NewBook(loan, []domain.Transaction{p1}, now)
	beforePlan, err := beforeBook.newDuePlan()
	if err != nil {
		t.Fatal(err)
	}

	// Changed APR must reject extension.
	higherAPR := loan.WithRateAPR(18.0)
	bAPR := NewBook(higherAPR, []domain.Transaction{p1, p2}, now)
	if _, ok := bAPR.canExtendDuePlan(beforePlan, p2); ok {
		t.Fatalf("canExtendDuePlan accepted changed APR")
	}

	// Changed PastPayments.Includes value (even with identical slices length) must reject.
	diffInc := loan
	diffInc.PastPayments = []domain.PastPayment{{Until: day(2026, 2, 1), Amount: money.New(500_00, "USD"), Includes: &inc2}}
	bInc := NewBook(diffInc, []domain.Transaction{p1, p2}, now)
	if _, ok := bInc.canExtendDuePlan(beforePlan, p2); ok {
		t.Fatalf("canExtendDuePlan accepted changed PastPayments.Includes")
	}

	// Same PastPayments.Includes value in a distinct pointer must still be accepted by sameDebtTerms.
	inc1Copy := money.New(50_00, "USD")
	sameInc := loan
	sameInc.PastPayments = []domain.PastPayment{{Until: day(2026, 2, 1), Amount: money.New(500_00, "USD"), Includes: &inc1Copy}}
	bSame := NewBook(sameInc, []domain.Transaction{p1, p2}, now)
	if _, ok := bSame.canExtendDuePlan(beforePlan, p2); !ok {
		t.Fatalf("canExtendDuePlan rejected equal PastPayments.Includes with distinct pointer")
	}
}

// TestSameDebtTermsCoversEveryAccountField guarantees that every field on domain.Account is either
// explicitly checked by sameDebtTerms (verified by mutating it and asserting sameDebtTerms returns
// false) or explicitly classified as irrelevant to repay calculations. Adding a new field to
// domain.Account fails this test until it is consciously placed on one side.
func TestSameDebtTermsCoversEveryAccountField(t *testing.T) {
	nonRepay := map[string]bool{
		"Name": true, "OwnerID": true, "OwnershipShares": true, "Scope": true,
		"Institution": true, "Mask": true, "InstitutionID": true, "DocRefs": true,
		"BeneficiaryNote": true, "DebtRepair": true, "KnownSince": true, "VarName": true,
		"CreditLimit": true, "Lender": true, "IncludeInPayoff": true, "APY": true,
		"ExpectedReturnAPR": true, "LiquidityScore": true, "StabilityScore": true,
		"LockUntil": true, "MonthlySavings": true, "RevalueDays": true,
		"SaidBalances": true, "StatementSince": true, "FreshnessExempt": true,
		"FreshnessSnoozeUntil": true, "ExcludeFromNetWorth": true, "Custom": true, "Notes": true,
	}
	base := dueLoan("field-guard", 10_000_00, 500_00, 6.0, 10)
	base.StatementDay = 1
	base.TermMonths = 60
	base.OriginationDate = day(2025, 1, 10)
	base.BalanceAsOf = day(2026, 1, 10)
	inc := money.New(50_00, "USD")
	base.PaymentIncludes = &inc
	base.PastPayments = []domain.PastPayment{{Until: day(2025, 12, 31), Amount: money.New(450_00, "USD")}}
	base.RateHistory = []domain.RateChange{{From: day(2025, 6, 1), APR: 7.0}}
	base.PastConfirmed = []time.Time{day(2025, 6, 10)}
	base.Reconciliations = []domain.Reconciliation{{At: day(2026, 1, 10), StatementDate: day(2026, 1, 1), StatementBalance: money.New(-9_000_00, "USD")}}

	mutations := map[string]func(*domain.Account){
		"ID":              func(a *domain.Account) { a.ID = "other" },
		"Archived":        func(a *domain.Account) { a.Archived = true },
		"Class":           func(a *domain.Account) { a.Class = domain.ClassAsset },
		"Type":            func(a *domain.Account) { a.Type = domain.TypeMortgage },
		"Currency":        func(a *domain.Account) { a.Currency = "EUR" },
		"LiabilitySign":   func(a *domain.Account) { a.LiabilitySign = domain.LiabilityPositiveOwed },
		"OpeningBalance":  func(a *domain.Account) { a.OpeningBalance = money.New(-9_000_00, "USD") },
		"DueDayOfMonth":   func(a *domain.Account) { a.DueDayOfMonth = 15 },
		"StatementDay":    func(a *domain.Account) { a.StatementDay = 2 },
		"TermMonths":      func(a *domain.Account) { a.TermMonths = 72 },
		"MinPayment":      func(a *domain.Account) { a.MinPayment = money.New(600_00, "USD") },
		"OriginationDate": func(a *domain.Account) { a.OriginationDate = day(2025, 2, 10) },
		"BalanceAsOf":     func(a *domain.Account) { a.BalanceAsOf = day(2026, 2, 10) },
		"InterestRateAPR": func(a *domain.Account) { v := 8.0; a.InterestRateAPR = &v },
		"PaymentIncludes": func(a *domain.Account) { v := money.New(60_00, "USD"); a.PaymentIncludes = &v },
		"PastPayments":    func(a *domain.Account) { a.PastPayments = nil },
		"RateHistory":     func(a *domain.Account) { a.RateHistory = nil },
		"PastConfirmed":   func(a *domain.Account) { a.PastConfirmed = nil },
		"Reconciliations": func(a *domain.Account) { a.Reconciliations = nil },
	}

	rt := reflect.TypeFor[domain.Account]()
	for i := range rt.NumField() {
		name := rt.Field(i).Name
		if nonRepay[name] {
			continue
		}
		mutate, ok := mutations[name]
		if !ok {
			t.Errorf("domain.Account.%s is neither checked by sameDebtTerms nor listed in nonRepay", name)
			continue
		}
		cp := base
		mutate(&cp)
		if sameDebtTerms(&base, &cp) {
			t.Errorf("sameDebtTerms returned true after mutating domain.Account.%s", name)
		}
	}
}

// TestPlannedPaymentUsesCurrentRateAfterSameDayRateDrop verifies that simulated future payments
// (~planned, created by Begin/payingWithPlan at today's current FX rate) are valued at today's
// current rate rather than an earlier superseded rate from the same day (randomtest debts seed 72).
func TestPlannedPaymentUsesCurrentRateAfterSameDayRateDrop(t *testing.T) {
	today := day(2027, 1, 1)
	// KWD rate dropped on 2027-01-01 from 3.25 to 2.90 USD/KWD.
	rates := currency.Rates{
		Base:  "USD",
		Rates: map[string]money.Rate{"KWD": currency.Quote(2.9)},
		Past: []currency.Past{
			{Until: today, Base: "USD", Rates: map[string]money.Rate{"KWD": currency.Quote(3.25)}},
		},
	}
	loan := dueLoan("kwd-loan", 13_293_770, 332_308, 6.0, 27)
	loan.Currency = "KWD"
	loan.OpeningBalance = money.New(-13_293_770, "KWD")
	loan.MinPayment = money.New(332_308, "KWD")
	chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD"}
	items := []domain.Recurring{
		{ID: "a", Label: "First", Amount: money.New(-360_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(2026, 11, 20), AccountID: "chk", PaysAccountID: "kwd-loan"},
		{ID: "b", Label: "Second", Amount: money.New(-360_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(2026, 11, 7), AccountID: "chk", PaysAccountID: "kwd-loan"},
		{ID: "c", Label: "Third", Amount: money.New(-360_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: day(2026, 11, 2), AccountID: "chk", PaysAccountID: "kwd-loan"},
	}
	// Nov fully paid + Dec bills c & b paid, leaving only Dec bill a (2026-12-20, $360) late on 2027-01-01.
	loanRows := []domain.Transaction{
		{ID: "t1-in", AccountID: "kwd-loan", TransferAccountID: "chk", TransferGroupID: "g1", Date: day(2026, 11, 1), Amount: money.New(221_538, "KWD")},
		{ID: "t2-in", AccountID: "kwd-loan", TransferAccountID: "chk", TransferGroupID: "g2", Date: day(2026, 11, 4), Amount: money.New(122_154, "KWD")},
		{ID: "t3-in", AccountID: "kwd-loan", TransferAccountID: "chk", TransferGroupID: "g3", Date: day(2026, 11, 10), Amount: money.New(36_923, "KWD")},
		{ID: "t4-in", AccountID: "kwd-loan", TransferAccountID: "chk", TransferGroupID: "g4", Date: day(2026, 11, 14), Amount: money.New(110_769, "KWD")},
		{ID: "t5-in", AccountID: "kwd-loan", TransferAccountID: "chk", TransferGroupID: "g5", Date: day(2026, 12, 20), Amount: money.New(73_846, "KWD")},
		{ID: InterestPrefix + "kwd-loan-2026-11", AccountID: "kwd-loan", Date: day(2026, 11, 1), Amount: money.New(-66_469, "KWD")},
		{ID: InterestPrefix + "kwd-loan-2026-12", AccountID: "kwd-loan", Date: day(2026, 12, 20), Amount: money.New(-64_344, "KWD")},
	}
	chkRows := []domain.Transaction{
		{ID: "t1-out", AccountID: "chk", TransferAccountID: "kwd-loan", TransferGroupID: "g1", Date: day(2026, 11, 1), Amount: money.New(-720_00, "USD")},
		{ID: "t2-out", AccountID: "chk", TransferAccountID: "kwd-loan", TransferGroupID: "g2", Date: day(2026, 11, 4), Amount: money.New(-397_00, "USD")},
		{ID: "t3-out", AccountID: "chk", TransferAccountID: "kwd-loan", TransferGroupID: "g3", Date: day(2026, 11, 10), Amount: money.New(-120_00, "USD")},
		{ID: "t4-out", AccountID: "chk", TransferAccountID: "kwd-loan", TransferGroupID: "g4", Date: day(2026, 11, 14), Amount: money.New(-360_00, "USD")},
		{ID: "t5-out", AccountID: "chk", TransferAccountID: "kwd-loan", TransferGroupID: "g5", Date: day(2026, 12, 20), Amount: money.New(-240_00, "USD")},
	}
	accts, lent := WithBills([]domain.Account{loan, chk}, items, rates)
	h := Household{
		Accounts: accts, Items: items, Lent: lent, Rates: rates,
		Rows: func(id string) []domain.Transaction {
			if id == "kwd-loan" {
				return slices.Clone(loanRows)
			}
			return slices.Clone(chkRows)
		},
		Stated: func(a domain.Account) (int64, bool) {
			if a.ID == "chk" {
				return 1_000_000_00, true
			}
			b, err := ledger.BalanceThrough(a, loanRows, today)
			return reconcile.Stated(b.Amount, reconcile.ConventionFor(a)), err == nil
		},
		Today: today, Now: today,
		Dealt: func(billID string, due time.Time) (bool, error) {
			return billID == "recurring:b" && due.Equal(day(2026, 12, 7)), nil
		},
		DealtOn: func(billID string, due time.Time) (time.Time, error) {
			if billID == "recurring:b" && due.Equal(day(2026, 12, 7)) {
				return day(2026, 12, 20), nil
			}
			return time.Time{}, nil
		},
	}.Remembering()

	open, ok, err := h.Begin(loan, money.New(372_414, "KWD"))
	if err != nil || !ok {
		t.Fatalf("Begin: ok=%v err=%v", ok, err)
	}
	// Line 0 pays late Dec 20 bill ($360 = 124,138 KWD) on 2027-01-01; Dec interest is already booked,
	// so Line 0 must carry 0 interest and Line 1 (2027-01-02) carries Jan interest on (12,859,353 - 124,138) * 0.5% = 63,676 KWD.
	if len(open.Lines) < 2 {
		t.Fatalf("expected at least 2 open lines, got %+v", open.Lines)
	}
	if open.Lines[0].Interest != 0 || open.Lines[1].Interest != 63_676 {
		t.Fatalf("open lines interest = [%d, %d], want [0, 63676] (total %v)", open.Lines[0].Interest, open.Lines[1].Interest, open.Interest)
	}
}

// TestBeginMatchesBookedWhenPaymentAlreadyExistsToday verifies that when a loan already has a
// payment on open.At (today) that paid an earlier due date, Begin still computes open.Interest via
// bookedWithPlan so what is shown before paying matches what Follow books on today (randomtest debts seed 101).
func TestBeginMatchesBookedWhenPaymentAlreadyExistsToday(t *testing.T) {
	today := day(2026, 7, 20)
	loan := dueLoan("same-day-begin", 4_300_730, 107_463, 3.0, 13)
	loan.Currency = "JPY"
	loan.OpeningBalance = money.New(-4_300_730, "JPY")
	loan.MinPayment = money.New(107_463, "JPY")
	chk := domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "JPY"}
	item := domain.Recurring{
		ID: "a", Label: "Monthly", Amount: money.New(-107_463, "JPY"),
		Cadence: domain.CadenceMonthly, NextDue: day(2026, 5, 13),
		AccountID: "chk", PaysAccountID: loan.ID,
	}
	baseH := Household{
		Accounts: []domain.Account{loan, chk},
		Items:    []domain.Recurring{item},
		Today:    today, Now: today,
		Dealt: func(billID string, due time.Time) (bool, error) {
			return billID == "recurring:a" && (due.Equal(day(2026, 5, 13)) || due.Equal(day(2026, 6, 13))), nil
		},
		DealtOn: func(billID string, due time.Time) (time.Time, error) {
			if billID == "recurring:a" && due.Equal(day(2026, 5, 13)) {
				return today, nil
			}
			if billID == "recurring:a" && due.Equal(day(2026, 6, 13)) {
				return day(2026, 6, 11), nil
			}
			return time.Time{}, nil
		},
	}
	p1 := domain.Transaction{ID: "p1", AccountID: loan.ID, TransferAccountID: "chk", Date: day(2026, 5, 29), Amount: money.New(35_821, "JPY")}
	p2 := domain.Transaction{ID: transfer.RowID(bills.BookingID("a", day(2026, 6, 13)), "in"), AccountID: loan.ID, TransferAccountID: "chk", Date: day(2026, 6, 11), Amount: money.New(107_463, "JPY")}
	p3 := domain.Transaction{ID: "p3", AccountID: loan.ID, TransferAccountID: "chk", Date: day(2026, 6, 19), Amount: money.New(35_821, "JPY")}
	p4 := domain.Transaction{ID: transfer.RowID(bills.BookingID("a", day(2026, 5, 13)), "in"), AccountID: loan.ID, TransferAccountID: "chk", Date: today, Amount: money.New(35_821, "JPY")}
	rows, err := PreviewAdded(loan, nil, []domain.Transaction{p1, p2, p3, p4}, today, &baseH)
	if err != nil {
		t.Fatal(err)
	}
	accts, lent := WithBills([]domain.Account{loan, chk}, []domain.Recurring{item}, currency.Rates{})
	baseH.Accounts, baseH.Lent = accts, lent
	baseH.Rows = func(id string) []domain.Transaction {
		if id == loan.ID {
			return slices.Clone(rows)
		}
		return nil
	}
	baseH.Stated = func(a domain.Account) (int64, bool) {
		if a.ID == "chk" {
			return 10_000_000, true
		}
		b, err := ledger.BalanceThrough(a, rows, today)
		return reconcile.Stated(b.Amount, reconcile.ConventionFor(a)), err == nil
	}
	open, ok, err := baseH.Remembering().Begin(loan, loan.MinPayment)
	if err != nil || !ok {
		t.Fatalf("Begin: ok=%v err=%v", ok, err)
	}
	if open.Interest == nil {
		t.Fatalf("expected Begin to compute open.Interest when a payment already exists on open.At (%s), got nil", open.At.Format(time.DateOnly))
	}
	// Compare shown interest against actual booked interest if July's payment is made today.
	p5 := domain.Transaction{ID: "p5", AccountID: loan.ID, TransferAccountID: "chk", Date: today, Amount: money.New(open.Lines[0].Amount, "JPY")}
	afterRows, err := PreviewAdded(loan, rows, []domain.Transaction{p5}, today, &baseH)
	if err != nil {
		t.Fatal(err)
	}
	sumInt := func(rs []domain.Transaction) int64 {
		var s int64
		for _, r := range rs {
			if len(r.ID) > len(InterestPrefix) && r.ID[:len(InterestPrefix)] == InterestPrefix {
				s -= r.Amount.Amount
			}
		}
		return s
	}
	bookedDelta := sumInt(afterRows) - sumInt(rows)
	if *open.Interest != bookedDelta {
		t.Fatalf("Begin showed interest %d, booked delta %d", *open.Interest, bookedDelta)
	}
}

func TestOnTheirDaysSkipsDuePlanForSingleBillWithoutTransfers(t *testing.T) {
	today := day(2026, 6, 1)
	loan := dueLoan("car", 1_000_000, 50_000, 6.0, 15)
	rows := []domain.Transaction{
		{ID: "p-may", AccountID: loan.ID, TransferAccountID: "chk", Date: day(2026, 5, 15), Amount: money.New(50_000, "USD")},
	}
	h := Household{
		Accounts: []domain.Account{loan},
		Rows: func(id string) []domain.Transaction {
			if id == loan.ID {
				return rows
			}
			return nil
		},
		Stated: func(a domain.Account) (int64, bool) {
			b, err := ledger.BalanceThrough(a, rows, today)
			return reconcile.Stated(b.Amount, reconcile.ConventionFor(a)), err == nil
		},
		Today: today, Now: today,
		Dealt: func(string, time.Time) (bool, error) { return false, nil },
	}.Remembering()

	open := []bills.Bill{{AccountID: loan.ID, Amount: money.New(50_000, "USD"), DueDate: day(2026, 6, 15)}}
	got, err := h.OnTheirDays(loan, open, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Amount != 50_000 {
		t.Fatalf("OnTheirDays = %+v, want [50000]", got)
	}
	if len(h.cache.duePlans) != 0 {
		t.Fatalf("OnTheirDays built %d duePlans for a single bill without transfers, want 0", len(h.cache.duePlans))
	}
}

func TestMonthCacheDoesNotLeakJudgeMutation(t *testing.T) {
	today := day(2026, 6, 20)
	loan := dueLoan("car", 1_000_000, 50_000, 6.0, 15)
	loan.BalanceAsOf = day(2026, 6, 20)
	h := Household{
		Accounts: []domain.Account{loan},
		Rows:     func(string) []domain.Transaction { return nil },
		Stated:   func(domain.Account) (int64, bool) { return -1_000_000, true },
		Today:    today, Now: today,
		Dealt: func(string, time.Time) (bool, error) { return false, nil },
	}.Remembering()
	p, err := h.Payments(loan)
	if err != nil {
		t.Fatal(err)
	}
	judged, err := p.month(day(2026, 5, 15))
	if err != nil {
		t.Fatal(err)
	}
	if !judged.asks[0].over {
		t.Fatalf("expected May due date before confirmation to be judged over")
	}
	cached, err := h.cache.monthsCache.monthOf(h, loan, day(2026, 5, 15), nil)
	if err != nil {
		t.Fatal(err)
	}
	if cached.asks[0].over {
		t.Fatalf("monthCache entry was mutated by Payments.judge")
	}
}
