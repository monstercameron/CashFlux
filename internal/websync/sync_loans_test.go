// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// The interest of a month follows from every payment before it, and from the terms of the loan. Two devices without a
// connection each book it from what they know. After a sync a loan has what it has on one device where somebody did
// the same, and nobody is asked about an entry that the app books by itself.

// newLoanRun starts two devices with a loan of 20,000 dollars at 6 percent, of which 400 is paid each month and 50 of
// that for insurance.
func newLoanRun(t *testing.T, ctx context.Context, name string) *fundsRun {
	ds, err := store.Import(seedReviewHouseholdWithLoan(t))
	if err != nil {
		t.Fatal(err)
	}
	part := money.New(50_00, "USD")
	ds.Accounts[len(ds.Accounts)-1].PaymentIncludes = &part
	return newPairRun(t, ctx, name, reviewDay(0), ds, loanHeld)
}

// loanHeld is what a household has of its loan: the terms, the payments, and what the app booked next to them.
func loanHeld(ctx context.Context, h *apphost.Host, _ time.Time, _ bool) (string, error) {
	return kernel.Query(ctx, h.Kernel, func(q kernel.Reader) (string, error) {
		loan, err := kernel.Require(q, kernel.Accounts, "loan")
		if err != nil {
			return "", err
		}
		rate, err := json.Marshal([]any{loan.InterestRateAPR, loan.RateHistory, loan.PaymentIncludes})
		if err != nil {
			return "", err
		}
		rows, err := kernel.List(q, kernel.Transactions)
		if err != nil {
			return "", err
		}
		var lines []string
		for _, row := range rows {
			if row.AccountID == "loan" {
				lines = append(lines, fmt.Sprintf("%s %s %d", row.Date.Format("2006-01-02"), row.ID, row.Amount.Amount))
			}
		}
		slices.Sort(lines)
		return fmt.Sprintf("    %s\n    %s\n", rate, strings.Join(lines, "\n    ")), nil
	})
}

func loanPay(id string, cents int64, day time.Time) fundsDo {
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		out, err := p.host.Accounts.Transfer(ctx, accounts.Transfer{ID: id, FromAccountID: "chk", ToAccountID: "loan", Amount: *booksUSD(cents), Day: day})
		return out.Receipt, err
	}
}

func loanTerms(change func(*loans.Terms)) fundsDo {
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		form, err := p.host.Loans.Form(ctx, "loan")
		if err != nil {
			return kernel.Receipt{}, err
		}
		change(&form.Terms)
		return p.host.Loans.SetTerms(ctx, form.Edit)
	}
}

func loanRate(percent int64, kind loans.RateKind, from time.Time) fundsDo {
	return loanTerms(func(t *loans.Terms) {
		rate, err := money.NewRate(percent, 100)
		if err != nil {
			panic(err)
		}
		t.Rate, t.RateKind, t.RateFrom = &rate, kind, from
	})
}

func loanIncludes(cents int64) fundsDo {
	return loanTerms(func(t *loans.Terms) {
		t.Includes = booksUSD(cents)
	})
}

func loanEstimate(month time.Time) fundsDo {
	return func(ctx context.Context, p *fundsParty) (kernel.Receipt, error) {
		return p.host.Loans.UseEstimate(ctx, "loan", month)
	}
}

// randomLoan does one random thing with the loan on a device.
func (r *fundsRun) randomLoan(rng *rand.Rand, device int) {
	p := r.parties[device]
	raw, err := p.app.ExportJSON()
	r.devs[device].must("export", err)
	var ds struct {
		Transactions []domain.Transaction `json:"transactions"`
	}
	r.devs[device].must("read", json.Unmarshal(raw, &ds))
	var paid, booked []string
	for _, x := range ds.Transactions {
		switch {
		case strings.HasPrefix(x.ID, "loan-interest-"):
			booked = append(booked, x.ID)
		default:
			for _, s := range slices.Concat(r.before, r.steps) {
				if s.about != "" && x.ID == transfer.RowID(s.about, "in") && !slices.Contains(paid, s.about) {
					paid = append(paid, s.about)
				}
			}
		}
	}
	id := fmt.Sprintf("p%d-%d", r.asked, r.clock().UnixNano()%1_000_000_007)
	back := func() int { return r.today - rng.IntN(105) }
	day, cents := back(), []int64{200_00, 400_00, 400_00, 700_00}[rng.IntN(4)]
	switch n := rng.IntN(20); {
	case n < 8 || len(paid) == 0:
		r.on(device, fmt.Sprintf("%s pays %d on %s", id, cents/100, r.date(day).Format("01-02")), loanPay(id, cents, r.date(day)))
	case n < 10:
		of := pickOne(rng, paid)
		r.on(device, "remove "+of, fundsRemove(transfer.RowID(of, "in")))
	case n < 13:
		of, amount := pickOne(rng, paid), rng.IntN(2) == 0
		what := fmt.Sprintf("edit %s to be on %s", of, r.date(day).Format("01-02"))
		if amount {
			what = fmt.Sprintf("edit %s to be %d", of, cents/100)
		}
		r.on(device, what, fundsEdit(transfer.RowID(of, "in"), func(d *transactions.Draft) {
			if amount {
				d.Amount = booksUSD(cents)
			} else {
				d.Day = r.date(day)
			}
		}))
	case n < 15:
		percent, kind := int64(1+rng.IntN(9)), []loans.RateKind{loans.RateWasWrong, loans.RateChanged}[rng.IntN(2)]
		what := fmt.Sprintf("rate %d was wrong", percent)
		if kind == loans.RateChanged {
			what = fmt.Sprintf("rate %d from %s", percent, r.date(day).Format("01-02"))
		}
		r.on(device, what, loanRate(percent, kind, r.date(day)))
	case n < 16:
		r.on(device, fmt.Sprintf("includes %d", cents/800), loanIncludes(cents/8))
	case n < 17 && len(booked) > 0:
		of := pickOne(rng, booked)
		r.on(device, fmt.Sprintf("edit %s to be %d", of, cents/1000), fundsEdit(of, func(d *transactions.Draft) { d.Amount = booksUSD(cents / 10) }))
	case n < 18 && len(booked) > 0:
		of := pickOne(rng, booked)
		if rng.IntN(2) == 0 {
			r.on(device, "remove "+of, fundsRemove(of))
			return
		}
		month, err := time.Parse("2006-01", of[len("loan-interest-loan-"):])
		r.devs[device].must("read the month", err)
		r.on(device, "estimate "+of, loanEstimate(month))
	default:
		for _, s := range slices.Backward(slices.Concat(r.before, r.steps)) {
			if s.device == device {
				r.undo(device, s.at)
				return
			}
		}
	}
}

// TestLoansAreTheSameAfterSyncAsOnOneDevice lets two devices pay a loan, correct payments and terms, and change
// their minds, and holds the loan after every sync against one device. Set SYNC_LOANS_SEEDS and SYNC_LOANS_FROM for
// other households.
func TestLoansAreTheSameAfterSyncAsOnOneDevice(t *testing.T) {
	seeds, from := envIntOr("SYNC_LOANS_SEEDS", 12), envIntOr("SYNC_LOANS_FROM", 0)
	for seed := from; seed < from+seeds; seed++ {
		t.Run(fmt.Sprintf("%04d", seed), func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 3*time.Minute, func(ctx context.Context) {
				rng := rand.New(rand.NewPCG(uint64(seed), 1716))
				r := newLoanRun(t, ctx, fmt.Sprintf("loans-%d", seed))
				for range 6 {
					for range 1 + rng.IntN(4) {
						r.randomLoan(rng, rng.IntN(2))
					}
					r.today += rng.IntN(2)
					if t.Failed() {
						return
					}
					r.meet(rng.IntN(2))
				}
			})
		})
	}
}

// TestBothDevicesPayTheSameLoan has the cases that people meet: nobody is asked, and both payments stay.
func TestBothDevicesPayTheSameLoan(t *testing.T) {
	month := func(back, day int) time.Time {
		now := reviewDay(0)
		return time.Date(now.Year(), now.Month()-time.Month(back), day, 0, 0, 0, 0, time.UTC)
	}
	type steps = func(r *fundsRun)
	pays := func(device int, id string, dollars int64, day time.Time) steps {
		return func(r *fundsRun) { r.on(device, fmt.Sprintf("%s pays %d", id, dollars), loanPay(id, dollars*100, day)) }
	}
	old := func(r *fundsRun) { pays(0, "p-old", 400, month(3, 10))(r) }
	later := func(r *fundsRun) {
		pays(1, "p-2", 400, month(2, 10))(r)
		pays(1, "p-1", 400, month(1, 10))(r)
	}
	edit := func(what string, do fundsDo) steps {
		return func(r *fundsRun) {
			if _, ok := r.on(0, what, do); !ok {
				r.t.Fatalf("%s was refused", what)
			}
		}
	}
	for name, c := range map[string]struct{ before, a, b steps }{
		"parts of the same month": {a: pays(0, "p-a", 200, month(1, 10)), b: pays(1, "p-b", 200, month(1, 12))},
		"the same day":            {a: pays(0, "p-a", 400, month(1, 10)), b: pays(1, "p-b", 400, month(1, 10))},
		"different months":        {a: pays(0, "p-a", 400, month(2, 10)), b: pays(1, "p-b", 400, month(1, 12))},
		"an older amount": {old, edit("edit p-old to be 900", fundsEdit(transfer.RowID("p-old", "in"), func(d *transactions.Draft) {
			d.Amount = booksUSD(900_00)
		})), later},
		"an older payment goes":  {old, edit("remove p-old", fundsRemove(transfer.RowID("p-old", "in"))), later},
		"an older payment comes": {a: pays(0, "p-old", 900, month(3, 10)), b: later},
		"the rate was wrong":     {old, edit("rate 9", loanRate(9, loans.RateWasWrong, time.Time{})), later},
		"the rate changed":       {old, edit("rate 9 from", loanRate(9, loans.RateChanged, month(2, 1))), later},
		"less insurance":         {old, edit("includes 20", loanIncludes(20_00)), later},
		"deleted interest is brought back": {pays(0, "p-1", 400, month(1, 10)), pays(0, "p-old", 900, month(3, 10)), func(r *fundsRun) {
			id := "loan-interest-loan-" + month(1, 1).Format("2006-01")
			if _, ok := r.on(1, "remove "+id, fundsRemove(id)); !ok {
				r.t.Fatal("the interest was not deleted")
			}
			r.undo(1, r.steps[len(r.steps)-1].at)
		}},
		"the older one is undone": {a: func(r *fundsRun) {
			old(r)
			r.undo(0, 0)
			r.undo(0, 1)
		}, b: later},
		"the later one is undone": {old, edit("remove p-old", fundsRemove(transfer.RowID("p-old", "in"))), func(r *fundsRun) {
			later(r)
			r.undo(1, r.steps[len(r.steps)-1].at)
		}},
	} {
		for first := range 2 {
			t.Run(fmt.Sprintf("%s, %c first", name, 'a'+first), func(t *testing.T) {
				t.Parallel()
				r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
					r := newLoanRun(t, ctx, "both-pay")
					if c.before != nil {
						c.before(r)
						r.meet(0)
					}
					c.a(r)
					c.b(r)
					done := len(r.steps)
					r.meet(first)
					if r.asked > 0 {
						t.Errorf("somebody had to choose\n%s", r.story(nil))
					}
					// Either device can take its last step back, and the loan follows on both.
					for device := range 2 {
						for _, s := range slices.Backward(r.before) {
							if s.device == device && s.undoes < 0 && len(r.before)-s.at <= done {
								r.undo(device, s.at)
								break
							}
						}
					}
					r.meet(first)
					if r.asked > 0 {
						t.Errorf("somebody had to choose after an Undo\n%s", r.story(nil))
					}
				})
			})
		}
	}
}

// A legacy household whose interest was booked per calendar month (two months in 2027-01 because
// November held both Nov 10 and early Nov 28 for Dec 10) syncs across two devices without dropping
// December's interest or double-charging it when one device adds Feb 10 and the other adds an older
// extra payment on Nov 12.
func TestLegacyTwoMonthsInOneEntrySyncsWithoutDoubleOrLostMonth(t *testing.T) {
	r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
		ds, err := store.Import(seedReviewHouseholdWithLoan(t))
		if err != nil {
			t.Fatal(err)
		}
		apr := 12.0
		opened := time.Date(2026, time.November, 1, 0, 0, 0, 0, time.UTC)
		for i := range ds.Accounts {
			if ds.Accounts[i].ID == "loan" {
				ds.Accounts[i].OpeningBalance = money.New(-10_000_00, "USD")
				ds.Accounts[i].BalanceAsOf = opened
				ds.Accounts[i].InterestRateAPR = &apr
				ds.Accounts[i].MinPayment = money.New(500_00, "USD")
				ds.Accounts[i].DueDayOfMonth = 10
			}
		}
		ds.Transactions = append(ds.Transactions,
			domain.Transaction{ID: "pNov-out", AccountID: "chk", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-500_00, "USD"), TransferAccountID: "loan", TransferGroupID: "g1"},
			domain.Transaction{ID: "pNov", AccountID: "loan", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(500_00, "USD"), TransferAccountID: "chk", TransferGroupID: "g1"},
			domain.Transaction{ID: "loan-interest-loan-2026-11", AccountID: "loan", Date: time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-100_00, "USD"), Desc: "Interest, estimated"},
			domain.Transaction{ID: "pDec-out", AccountID: "chk", Date: time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC), Amount: money.New(-500_00, "USD"), TransferAccountID: "loan", TransferGroupID: "g2"},
			domain.Transaction{ID: "pDec", AccountID: "loan", Date: time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC), Amount: money.New(500_00, "USD"), TransferAccountID: "chk", TransferGroupID: "g2"},
			domain.Transaction{ID: "pJan-out", AccountID: "chk", Date: time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-500_00, "USD"), TransferAccountID: "loan", TransferGroupID: "g3"},
			domain.Transaction{ID: "pJan", AccountID: "loan", Date: time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(500_00, "USD"), TransferAccountID: "chk", TransferGroupID: "g3"},
			domain.Transaction{ID: "loan-interest-loan-2027-01", AccountID: "loan", Date: time.Date(2027, 1, 10, 0, 0, 0, 0, time.UTC), Amount: money.New(-182_00, "USD"), Desc: "Interest, estimated"},
		)
		r := newPairRun(t, ctx, "legacy-2in1", time.Date(2027, time.February, 10, 12, 0, 0, 0, time.UTC), ds, loanHeld)
		r.on(0, "pay Feb 10", loanPay("pFeb", 500_00, time.Date(2027, 2, 10, 0, 0, 0, 0, time.UTC)))
		r.on(1, "pay Nov 12 extra", loanPay("pOldExtra", 50_00, time.Date(2026, 11, 12, 0, 0, 0, 0, time.UTC)))
		r.meet(0)
		if r.asked > 0 {
			t.Fatalf("unexpected sync conflict on legacy 2-in-1 loan\n%s", r.story(nil))
		}
		// Both devices must agree with one-device execution (Nov -$100, Jan -$181 for Dec+Jan, Feb -$87.31 on $8,731).
		for dev := range 2 {
			bal, err := r.parties[dev].host.Accounts.Balance(ctx, "loan")
			if err != nil {
				t.Fatal(err)
			}
			// Owed: 10000 + 100 - 500 - 50 - 500 + 181 - 500 + 87.31 - 500 = 8318.31 -> -831831 cents.
			if bal.Now.Amount != -8_318_31 {
				t.Fatalf("device %d balance = %v, want -$8,318.31\n%s", dev, bal.Now, r.story(nil))
			}
		}
	})
}
