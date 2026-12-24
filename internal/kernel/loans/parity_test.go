// SPDX-License-Identifier: MIT

package loans

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// oldLoan reproduces books.loan prior to reusing the schedule from ComingPlan (calling Coming and
// then out.terms.With(0) separately).
func oldLoan(b *books, account domain.Account) (loan, error) {
	out := loan{account: account, hasPlan: true}
	out.AccountID, out.Name, out.LeftOut = account.ID, account.Name, account.ExcludeFromNetWorth
	out.Checked, out.Old = b.Checked(account)
	amount := func(minor int64) money.Money { return money.New(minor, account.Currency) }
	out.Interest, out.Favor, out.Payment = amount(0), amount(0), amount(max(0, account.MinPayment.Amount))
	var err error
	if out.terms, err = b.Coming(account); err != nil {
		return loan{}, err
	}
	if _, known := b.Stated(account); !known {
		out.State = Unknown
		return out, nil
	}
	owed := amount(out.terms.Owed)
	out.Owed, out.Favor = &owed, amount(out.terms.Favor)
	if out.terms.WorkedOut {
		out.Payment.Amount = out.terms.Payment + kernelread.Includes(account)
	}
	switch out.terms.Standing {
	case repay.PaidOff:
		out.State = PaidOff
	case repay.InFavor:
		out.State = InFavor
	case repay.NeedsRate:
		out.State = NeedsRate
	case repay.NeedsPayment:
		out.State = NeedsPayment
	case repay.Never:
		out.State = NeverEnds
	default:
		out.State = Ends
		if out.plan, err = out.terms.With(0); err != nil {
			return loan{}, err
		}
		out.Ends, out.Interest.Amount = last(out.plan), out.plan.Interest
	}
	return out, nil
}

func oldPage(b *books, view View) (Page, error) {
	out := Page{Today: b.Today, CanEdit: b.canEdit, Member: domain.OwnerName(b.members, view.MemberID)}
	var listed []loan
	for _, account := range b.InUse {
		out.CanPay = out.CanPay || b.canEdit && !account.IsLiability() && transfer.CanReceive(account)
		if !account.IsInstallment() || !shows(view.MemberID, account) {
			continue
		}
		l, err := oldLoan(b, account)
		if err != nil {
			return Page{}, err
		}
		listed = append(listed, l)
	}
	slices.SortStableFunc(listed, func(x, y loan) int { return x.Ends.Compare(y.Ends) })
	var owing []loan
	for _, l := range listed {
		if l.owes() {
			owing, out.Loans = append(owing, l), append(out.Loans, l.Row)
		} else {
			out.PaidOff = append(out.PaidOff, l.Row)
		}
	}
	var err error
	if out.Owed, err = b.owed(owing); err != nil {
		return Page{}, err
	}
	var one *loan
	if view.AccountID != "" {
		account, found := b.find(view.AccountID)
		if out.Gone = !found; found {
			l, err := oldLoan(b, account)
			if err != nil {
				return Page{}, err
			}
			one = &l
		}
	} else if len(listed) == 1 {
		one = &listed[0]
	}
	if one == nil {
		if out.Concerns, err = b.concerns(owing, false); err != nil {
			return Page{}, err
		}
		out.Answer, err = b.answer(listed)
		return out, err
	}
	if out.Concerns, err = b.concerns([]loan{*one}, true); err != nil {
		return Page{}, err
	}
	if out.Answer, err = one.answer(); err != nil {
		return Page{}, err
	}
	out.Loan, err = b.full(*one, view.Extra)
	return out, err
}

// TestLoansParityMatchesOriginal compares oldLoan/oldPage (which called Coming + With(0) separately)
// against the new ComingPlan-backed loan/page across random loans covering paid off, in favor,
// needs rate, needs payment, never ends, worked-out payments, escrow PaymentIncludes, due-day
// payments already done this month (exercising LaterPlan), future origination dates, and
// multiple currencies.
func TestLoansParityMatchesOriginal(t *testing.T) {
	currencies := []string{"USD", "EUR", "JPY"}
	loanTypes := []domain.AccountType{domain.TypeMortgage, domain.TypeLoan, domain.TypePersonalLoan}
	for seed := range uint64(25) {
		rng := rand.New(rand.NewPCG(479+seed, 2026))
		f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
		f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD", FXRates: currency.Quotes(map[string]float64{"EUR": 1.1, "JPY": 0.007})})
		today := f.Today()

		var accts []domain.Account
		var txns []domain.Transaction
		accts = append(accts, domain.Account{
			ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD",
			OpeningBalance: money.New(5_000_000, "USD"),
		})
		nLoans := 2 + rng.IntN(5)
		for i := range nLoans {
			cur := currencies[rng.IntN(len(currencies))]
			id := fmt.Sprintf("l%d", i)
			a := domain.Account{
				ID:            id,
				Name:          fmt.Sprintf("Loan %d", i%3), // force name ties
				Class:         domain.ClassLiability,
				Type:          loanTypes[rng.IntN(len(loanTypes))],
				Currency:      cur,
				LiabilitySign: domain.LiabilityNegativeOwed,
				DueDayOfMonth: []int{0, 1, today.Day(), 15, 28}[rng.IntN(5)],
			}
			// Opening balance states: unknown, paid off, in favor, owed.
			switch rng.IntN(6) {
			case 0:
				// unknown (no OpeningBalance)
			case 1:
				zero := money.Zero(cur)
				a.OpeningBalance = zero
				a.BalanceAsOf = today.AddDate(0, -1, 0)
			case 2:
				a.OpeningBalance = money.New(50_000, cur)
				a.BalanceAsOf = today.AddDate(0, -1, 0)
			default:
				a.OpeningBalance = money.New(-int64(100_000+rng.IntN(2_000_000)), cur)
				a.BalanceAsOf = today.AddDate(0, -2, 0)
			}
			// Rate: missing, 0%, or positive APR.
			switch rng.IntN(5) {
			case 0:
			case 1:
				z := 0.0
				a.InterestRateAPR = &z
			default:
				r := 2.5 + float64(rng.IntN(12))
				a.InterestRateAPR = &r
			}
			// Term & origination date (including future origination).
			if rng.IntN(3) != 0 {
				a.TermMonths = []int{12, 24, 60, 120, 360}[rng.IntN(5)]
				a.OriginationDate = today.AddDate(0, rng.IntN(24)-20, 0)
			}
			// Payment: missing, tiny (never ends), normal, or with escrow PaymentIncludes.
			switch rng.IntN(5) {
			case 0:
			case 1:
				a.MinPayment = money.New(100, cur)
			default:
				a.MinPayment = money.New(int64(25_000+rng.IntN(150_000)), cur)
				if rng.IntN(3) == 0 {
					inc := money.New(5_000, cur)
					a.PaymentIncludes = &inc
				}
			}
			accts = append(accts, a)

			// Seed a payment on the current month's due day to exercise repay.LaterPlan.
			if rng.IntN(2) == 0 && a.DueDayOfMonth > 0 && a.MinPayment.IsPositive() && !a.OpeningBalance.IsZero() {
				txns = append(txns, domain.Transaction{
					ID:        fmt.Sprintf("p%d", i),
					AccountID: id,
					Date:      time.Date(today.Year(), today.Month(), min(a.DueDayOfMonth, 28), 0, 0, 0, 0, time.UTC),
					Amount:    a.MinPayment,
				})
			}
		}
		kerneltest.Seed(t, f, kernel.Accounts, accts...)
		if len(txns) > 0 {
			kerneltest.Seed(t, f, kernel.Transactions, txns...)
		}

		svc := service{k: f.Kernel}
		views := []View{{}, {AccountID: "l0"}, {AccountID: "l0", Extra: "100"}, {AccountID: "missing"}}
		for _, view := range views {
			got, gotErr := svc.Page(t.Context(), view)
			var want Page
			var wantErr error
			_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (int, error) {
				b, err := svc.read(r)
				if err != nil {
					wantErr = err
					return 0, nil
				}
				want, wantErr = oldPage(b, view)
				return 0, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if (gotErr == nil) != (wantErr == nil) || (gotErr != nil && gotErr.Error() != wantErr.Error()) {
				t.Fatalf("seed %d view %+v: err got=%v want=%v", seed, view, gotErr, wantErr)
			}
			if gotErr == nil && !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d view %+v: Page mismatch\ngot:  %+v\nwant: %+v", seed, view, got, want)
			}
		}
	}
}

// TestLoansListDoesNotBuildSchedules verifies that rendering a list of long loans allocates far
// fewer objects than building their full amortization schedules.
func TestLoansListDoesNotBuildSchedules(t *testing.T) {
	f := kerneltest.New(t, func(c *kernel.Config) { c.VerifyReads = false })
	f.Store.Write(t, "settings", "app", settings.Settings{BaseCurrency: "USD"})
	today := f.Today()
	rate := 6.0
	accts := make([]domain.Account, 10)
	for i := range accts {
		accts[i] = domain.Account{
			ID: fmt.Sprintf("m%d", i), Name: fmt.Sprintf("Mortgage %d", i),
			Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD",
			OpeningBalance: money.New(-400_000_00, "USD"), LiabilitySign: domain.LiabilityNegativeOwed,
			BalanceAsOf: today.AddDate(0, -1, 0), InterestRateAPR: &rate,
			TermMonths: 360, OriginationDate: today.AddDate(-1, 0, 0), DueDayOfMonth: 15,
			MinPayment: money.New(2_400_00, "USD"),
		}
	}
	kerneltest.Seed(t, f, kernel.Accounts, accts...)
	svc := service{k: f.Kernel}
	listAllocs := testing.AllocsPerRun(5, func() {
		p, err := svc.Page(t.Context(), View{})
		if err != nil || len(p.Loans) != len(accts) || p.Loan != nil {
			t.Fatalf("unexpected list result: len=%d loan=%v err=%v", len(p.Loans), p.Loan, err)
		}
	})
	oldListAllocs := testing.AllocsPerRun(5, func() {
		if _, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (Page, error) {
			b, err := svc.read(r)
			if err != nil {
				return Page{}, err
			}
			return oldPage(b, View{})
		}); err != nil {
			t.Fatal(err)
		}
	})
	if listAllocs >= oldListAllocs {
		t.Errorf("expected list view allocs (%.0f) < full-schedule list allocs (%.0f)", listAllocs, oldListAllocs)
	}
}
