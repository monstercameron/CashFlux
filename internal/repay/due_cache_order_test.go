// SPDX-License-Identifier: MIT

package repay

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/reconcile"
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
	basePlan, err := cachedH.baseDuePlan(loan, rows1)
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
