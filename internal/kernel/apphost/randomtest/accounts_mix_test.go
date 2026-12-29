// SPDX-License-Identifier: MIT

package randomtest

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/credit"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/debt"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/networth"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
)

// TestRandomAccountsHouseholdMix exercises households that combine all major Accounts scenarios
// at once: two loans (one USD mortgage with taxes & insurance, one foreign-currency loan with
// changing interest rates and FX rates), a credit card with a statement day, confirmed balances
// in the middle of history, moved loan share entries, and marked/skipped bills. After every step
// Accounts (Page by kind/bank/group, Details, Checks), NetWorth, Dashboard, Credit, Loans, Debt,
// integrity, and Undo/Redo must all agree.
//
// CASHFLUX_ACCOUNTS_MIX_SEED and CASHFLUX_ACCOUNTS_MIX_SEEDS choose the seeds.
func TestRandomAccountsHouseholdMix(t *testing.T) {
	number := func(key string, usual int) int {
		if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
			return n
		}
		return usual
	}
	first, count := number("CASHFLUX_ACCOUNTS_MIX_SEED", 1), number("CASHFLUX_ACCOUNTS_MIX_SEEDS", 24)
	seen := map[string]int{}
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) {
			newAccountsMixHome(t, seed, seen).run(16)
		})
	}
	if t.Failed() || count < 24 {
		return
	}
	for _, what := range []string{"pay loanA", "pay loanB", "pay card", "confirm balance", "move share", "mark bill", "rate change", "fx change"} {
		if seen[what] == 0 {
			t.Errorf("no household exercised: %s", what)
		}
	}
}

type mixHome struct {
	t      *testing.T
	seed   int
	r      *rand.Rand
	app    *appstate.App
	h      *apphost.Host
	now    time.Time
	fxCode string
	seen   map[string]int
	made   int
	last   string
	log    []string
}

func newAccountsMixHome(t *testing.T, seed int, seen map[string]int) *mixHome {
	r := rand.New(rand.NewPCG(uint64(seed), 8200))
	fxCode := []string{"EUR", "JPY", "KWD"}[r.IntN(3)]
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	aprA := []float64{4.5, 6.0, 7.25}[r.IntN(3)]
	aprB := []float64{3.0, 5.5, 8.0}[r.IntN(3)]
	aprC := 19.99
	dueA, dueB, dueC := 1+r.IntN(28), 1+r.IntN(28), 1+r.IntN(28)
	stmtC := 1 + r.IntN(28)
	incA := money.New(250_00, "USD")
	balB := map[string]int64{"EUR": -20_000_00, "JPY": -2_500_000, "KWD": -6_000_000}[fxCode]
	minB := map[string]int64{"EUR": 600_00, "JPY": 80_000, "KWD": 200_000}[fxCode]

	ds := store.Dataset{
		Settings: store.Settings{
			BaseCurrency: "USD",
			FXRates:      currency.Quotes(map[string]float64{"EUR": 1.10, "JPY": 0.0067, "KWD": 3.25}),
		},
		Accounts: []domain.Account{
			{ID: "chk", Name: "Checking", Institution: "First Bank", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: "USD", OpeningBalance: money.New(80_000_00, "USD")},
			{ID: "fxchk", Name: "Foreign Cash", Institution: "Global Bank", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: fxCode, OpeningBalance: money.New(-balB*2, fxCode)},
			{ID: "loanA", Name: "Home Mortgage", Institution: "First Bank", Class: domain.ClassLiability, Type: domain.TypeMortgage, Currency: "USD", OpeningBalance: money.New(-120_000_00, "USD"), InterestRateAPR: &aprA, MinPayment: money.New(1_400_00, "USD"), PaymentIncludes: &incA, DueDayOfMonth: dueA, OriginationDate: time.Date(2025, 1, dueA, 0, 0, 0, 0, time.UTC), TermMonths: 180},
			{ID: "loanB", Name: "Foreign Loan", Institution: "Global Bank", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: fxCode, OpeningBalance: money.New(balB, fxCode), InterestRateAPR: &aprB, MinPayment: money.New(minB, fxCode), DueDayOfMonth: dueB, OriginationDate: time.Date(2025, 1, dueB, 0, 0, 0, 0, time.UTC), TermMonths: 60},
			{ID: "card", Name: "Visa", Institution: "Card Co", Class: domain.ClassLiability, Type: domain.TypeCreditCard, Currency: "USD", OpeningBalance: money.New(-3_200_00, "USD"), CreditLimit: money.New(10_000_00, "USD"), InterestRateAPR: &aprC, MinPayment: money.New(150_00, "USD"), DueDayOfMonth: dueC, StatementDay: stmtC},
		},
		AccountGroups: []domain.AccountGroup{
			{ID: "g1", Name: "Daily", AccountIDs: []string{"chk", "card"}},
			{ID: "g2", Name: "Long term", AccountIDs: []string{"loanA", "loanB", "fxchk"}},
		},
		Categories: []domain.Category{{ID: "cat", Name: "Other", Kind: domain.KindExpense}},
		Recurring: []domain.Recurring{
			{ID: "billA", Label: "Mortgage bill", Amount: money.New(-1_400_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: dueIn(2026, time.March, dueA), AccountID: "chk", PaysAccountID: "loanA", CreatedAt: now},
			{ID: "billC", Label: "Visa bill", Amount: money.New(-150_00, "USD"), Cadence: domain.CadenceMonthly, NextDue: dueIn(2026, time.March, dueC), AccountID: "chk", PaysAccountID: "card", CreatedAt: now},
		},
	}
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	h := &mixHome{t: t, seed: seed, r: r, app: app, now: now, fxCode: fxCode, seen: seen}
	app.SetClock(func() time.Time { return h.now })
	if err := app.Store().Load(ds); err != nil {
		t.Fatal(err)
	}
	if h.h, err = apphost.New(app, apphost.Options{Settings: noDevice{}}); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *mixHome) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatalf("seed %d step %d (%s): %v\nhistory:\n%s", h.seed, h.made, h.last, err, strings.Join(h.log, "\n"))
	}
}

func (h *mixHome) fail(format string, args ...any) {
	h.t.Helper()
	h.t.Fatalf("seed %d step %d (%s): %s\nhistory:\n%s", h.seed, h.made, h.last, fmt.Sprintf(format, args...), strings.Join(h.log, "\n"))
}

func (h *mixHome) dump() []byte {
	h.t.Helper()
	all, err := dumpStorage(h.t.Context(), h.app, false)
	h.must(err)
	return all.raw
}

func (h *mixHome) run(steps int) {
	h.check()
	for h.made < steps && !h.t.Failed() {
		h.now = h.now.AddDate(0, 0, 2+h.r.IntN(16))
		before := h.dump()
		receipt := h.step()
		h.made++
		h.log = append(h.log, fmt.Sprintf("  %d %s: %s", h.made, h.now.Format("01-02"), h.last))
		h.check()
		if len(receipt.Changes) == 0 {
			continue
		}
		after := h.dump()
		back, err := h.h.Kernel.Undo(h.t.Context(), receipt)
		h.must(err)
		if got := h.dump(); !bytes.Equal(before, got) {
			h.fail("Undo left other records: %s", difference(before, got))
		}
		if h.r.IntN(7) == 0 {
			continue
		}
		_, err = h.h.Kernel.Undo(h.t.Context(), back)
		h.must(err)
		if got := h.dump(); !bytes.Equal(after, got) {
			h.fail("Redo left other records: %s", difference(after, got))
		}
	}
}

func (h *mixHome) step() kernel.Receipt {
	ctx, today := h.t.Context(), h.now.Truncate(24*time.Hour)
	switch h.r.IntN(8) {
	case 0:
		amt := []int64{700_00, 1_400_00, 1_650_00}[h.r.IntN(3)]
		h.last = fmt.Sprintf("pay loanA %d", amt)
		h.seen["pay loanA"]++
		res, err := h.h.Accounts.Transfer(ctx, accounts.Transfer{ID: fmt.Sprintf("m%d", h.made), FromAccountID: "chk", ToAccountID: "loanA", Amount: money.New(amt, "USD"), Day: today})
		h.must(err)
		return res.Receipt
	case 1:
		amt := map[string]int64{"EUR": 600_00, "JPY": 80_000, "KWD": 200_000}[h.fxCode]
		if h.r.IntN(2) == 0 {
			amt /= 2
		}
		h.last = fmt.Sprintf("pay loanB %d %s", amt, h.fxCode)
		h.seen["pay loanB"]++
		res, err := h.h.Accounts.Transfer(ctx, accounts.Transfer{ID: fmt.Sprintf("m%d", h.made), FromAccountID: "fxchk", ToAccountID: "loanB", Amount: money.New(amt, h.fxCode), Day: today})
		h.must(err)
		return res.Receipt
	case 2:
		amt := []int64{100_00, 150_00, 400_00}[h.r.IntN(3)]
		h.last = fmt.Sprintf("pay card %d", amt)
		h.seen["pay card"]++
		res, err := h.h.Accounts.Transfer(ctx, accounts.Transfer{ID: fmt.Sprintf("m%d", h.made), FromAccountID: "chk", ToAccountID: "card", Amount: money.New(amt, "USD"), Day: today})
		h.must(err)
		return res.Receipt
	case 3:
		return h.confirmStep(ctx, today)
	case 4:
		return h.moveShareStep(ctx)
	case 5:
		return h.markBillStep(ctx, today)
	case 6:
		return h.rateChangeStep(ctx, today)
	default:
		return h.fxChangeStep(ctx)
	}
}

func (h *mixHome) confirmStep(ctx context.Context, today time.Time) kernel.Receipt {
	id := []string{"loanA", "loanB", "card", "chk"}[h.r.IntN(4)]
	if h.r.IntN(2) == 0 {
		h.last = "confirm " + id
		h.seen["confirm balance"]++
		r, err := h.h.Accounts.ConfirmBalances(ctx, id)
		h.must(err)
		return r
	}
	bal, err := h.h.Accounts.Balance(ctx, id)
	h.must(err)
	delta := int64(25_00)
	if bal.Now.Currency == "JPY" {
		delta = 5_000
	} else if bal.Now.Currency == "KWD" {
		delta = 10_000
	}
	target := money.New(bal.Now.Amount+delta, bal.Now.Currency)
	owed := false
	if bal.Debt && target.Amount < 0 {
		target.Amount, owed = -target.Amount, true
	}
	h.last = fmt.Sprintf("setBalance %s -> %v", id, target)
	h.seen["confirm balance"]++
	r, err := h.h.Accounts.SetBalance(ctx, id, accounts.BalanceUpdate{EntryID: fmt.Sprintf("adj%d", h.made), Target: target, Owed: owed, Day: today, Description: "Check", CategoryID: "cat"})
	h.must(err)
	return r
}

func (h *mixHome) moveShareStep(ctx context.Context) kernel.Receipt {
	txns, err := kernel.Query(ctx, h.h.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
	h.must(err)
	for _, row := range txns {
		if (row.AccountID == "loanA" || row.AccountID == "loanB") && repay.IsShare(row.AccountID, row.ID) && !row.Cleared {
			form, err := h.h.Transactions.Form(ctx, row.ID, transactions.Seed{})
			h.must(err)
			if row.ShareSource == domain.ShareByPerson {
				h.last = "useEstimate " + row.ID
				h.seen["move share"]++
				r, err := h.h.Loans.UseEstimate(ctx, row.AccountID, row.Date)
				h.must(err)
				return r
			}
			edit := form.Edit
			edit.Day = edit.Day.AddDate(0, 0, -1)
			edit.CategoryID = "cat"
			h.last = "move share " + row.ID
			h.seen["move share"]++
			r, err := h.h.Transactions.Edit(ctx, edit)
			h.must(err)
			return r
		}
	}
	h.last = "no share yet"
	return kernel.Receipt{}
}

func (h *mixHome) markBillStep(ctx context.Context, today time.Time) kernel.Receipt {
	billID := []string{"recurring:billA", "recurring:billC"}[h.r.IntN(2)]
	recID := strings.TrimPrefix(billID, "recurring:")
	item, err := kernel.Query(ctx, h.h.Kernel, func(r kernel.Reader) (domain.Recurring, error) { return kernel.Require(r, kernel.Recurring, recID) })
	h.must(err)
	due := dueIn(today.Year(), today.Month(), item.NextDue.Day())
	if due.Before(item.NextDue) {
		due = item.NextDue
	}
	h.last = fmt.Sprintf("markPaid %s %s", billID, due.Format("01-02"))
	h.seen["mark bill"]++
	r, err := h.h.Recurring.MarkPaid(ctx, billID, due)
	h.must(err)
	return r
}

func (h *mixHome) rateChangeStep(ctx context.Context, today time.Time) kernel.Receipt {
	id := []string{"loanA", "loanB"}[h.r.IntN(2)]
	form, err := h.h.Loans.Form(ctx, id)
	h.must(err)
	rate, err := money.Percent([]float64{3.5, 5.25, 6.75, 8.5}[h.r.IntN(4)])
	h.must(err)
	edit := form.Edit
	edit.Rate = &rate
	if form.PastInterest.HasBookedInterest {
		if h.r.IntN(2) == 0 {
			edit.RateKind = loans.RateWasWrong
		} else {
			edit.RateKind, edit.RateFrom = loans.RateChanged, today
		}
	}
	h.last = fmt.Sprintf("rate %s -> %v (%s)", id, rate, edit.RateKind)
	h.seen["rate change"]++
	r, err := h.h.Loans.SetTerms(ctx, edit)
	h.must(err)
	return r
}

func (h *mixHome) fxChangeStep(ctx context.Context) kernel.Receipt {
	page, err := h.h.Settings.Currencies(ctx)
	h.must(err)
	var stamp kernel.Stamp
	for _, r := range page.Rates {
		if r.Code == h.fxCode {
			stamp = r.Stamp
			break
		}
	}
	var quote string
	switch h.fxCode {
	case "EUR":
		quote = fmt.Sprintf("1.%02d", 5+h.r.IntN(20))
	case "JPY":
		quote = fmt.Sprintf("0.00%02d", 60+h.r.IntN(18))
	default:
		quote = fmt.Sprintf("3.%02d", 15+h.r.IntN(25))
	}
	h.last = fmt.Sprintf("fx %s -> %s", h.fxCode, quote)
	h.seen["fx change"]++
	r, err := h.h.Settings.SetRate(ctx, settings.RateEdit{
		RateDraft: settings.RateDraft{Code: h.fxCode, Worth: quote, Day: h.now.Truncate(24 * time.Hour)},
		Stamp:     stamp,
	})
	h.must(err)
	return r
}

func (h *mixHome) check() {
	ctx, today := h.t.Context(), h.now.Truncate(24*time.Hour)
	if err := checkBalancesAndTransfers(ctx, h.h, today); err != nil {
		h.fail("%v", err)
	}
	byKind, err := h.h.Accounts.Page(ctx, accounts.View{By: accounts.ByKind})
	h.must(err)
	byBank, err := h.h.Accounts.Page(ctx, accounts.View{By: accounts.ByBank})
	h.must(err)
	byGroup, err := h.h.Accounts.Page(ctx, accounts.View{By: accounts.ByGroup})
	h.must(err)
	for name, p := range map[string]accounts.Page{"bank": byBank, "group": byGroup} {
		if p.Opening.Owned.Amount != byKind.Opening.Owned.Amount || p.Opening.Owed.Amount != byKind.Opening.Owed.Amount ||
			p.Opening.Cash.Amount != byKind.Opening.Cash.Amount || p.Opening.Cards.Amount != byKind.Opening.Cards.Amount {
			h.fail("Accounts %s opening %+v != kind %+v", name, p.Opening, byKind.Opening)
		}
	}
	h.checkShares("Own", byKind.Own, byKind.Opening.Owned)
	h.checkShares("Owe", byKind.Owe, byKind.Opening.Owed)
	h.checkCrossPages(ctx, today, byKind)
}

func (h *mixHome) checkShares(label string, shares accounts.Shares, total kernel.Total) {
	if len(shares) == 0 {
		return
	}
	sumPct, sumAmt := 0, int64(0)
	for _, s := range shares.WithRate() {
		sumPct += s.Percent
		sumAmt += s.Amount.Amount
	}
	if sumPct != 100 {
		h.fail("Accounts %s shares sum to %d%%, want 100%%: %+v", label, sumPct, shares)
	}
	if len(total.Missing) == 0 && sumAmt != total.Amount.Amount {
		h.fail("Accounts %s shares amount %d != opening %v", label, sumAmt, total.Amount)
	}
}

func (h *mixHome) checkCrossPages(ctx context.Context, today time.Time, ap accounts.Page) {
	nw, err := h.h.NetWorth.Page(ctx, networth.View{Months: 12})
	h.must(err)
	if ap.Opening.Owned.Amount != nw.Own.Total.Amount || ap.Opening.Owed.Amount != nw.Owe.Total.Amount {
		h.fail("Accounts owned/owed (%v / %v) != NetWorth (%v / %v)", ap.Opening.Owned, ap.Opening.Owed, nw.Own.Total, nw.Owe.Total)
	}
	if ap.Opening.Owned.Amount.Amount-ap.Opening.Owed.Amount.Amount != nw.Net.Amount.Amount {
		h.fail("Accounts owned-owed (%d) != NetWorth.Net (%v)", ap.Opening.Owned.Amount.Amount-ap.Opening.Owed.Amount.Amount, nw.Net.Amount)
	}
	cr, err := h.h.Credit.Page(ctx, credit.View{})
	h.must(err)
	if ap.Opening.Cards.Amount != cr.Answer.Owed.Amount {
		h.fail("Accounts Cards %v != Credit.Owed %v", ap.Opening.Cards.Amount, cr.Answer.Owed.Amount)
	}
	dash, err := h.h.Dashboard.Page(ctx, dashboard.View{})
	h.must(err)
	if ap.Opening.Cash.Amount != dash.Spendable.Cash.Amount {
		h.fail("Accounts Cash %v != Dashboard.Spendable.Cash %v", ap.Opening.Cash.Amount, dash.Spendable.Cash.Amount)
	}
	for _, id := range []string{"loanA", "loanB"} {
		lp, err := h.h.Loans.Page(ctx, loans.View{AccountID: id})
		h.must(err)
		dd, err := h.h.Debt.Detail(ctx, id, debt.View{})
		h.must(err)
		if lp.Loan.Owed.Amount != dd.Owed.Amount {
			h.fail("%s: Loans.Owed %v != Debt.Owed %v", id, lp.Loan.Owed, dd.Owed)
		}
		if lp.Loan.Next != nil && dd.Next.AccountID != "" {
			lpTotal := lp.Loan.Next.Payment.Amount + lp.Loan.Next.Includes.Amount
			ddTotal := dd.Next.Amount.Amount + dd.Next.Includes.Amount
			if !lp.Loan.Next.Day.Equal(dd.Next.Day) || lpTotal != ddTotal {
				h.fail("%s: Loans.Next (%s, %d) != Debt.Next (%s, %d)", id, lp.Loan.Next.Day.Format(time.DateOnly), lpTotal, dd.Next.Day.Format(time.DateOnly), ddTotal)
			}
		}
		if lp.Loan.State == loans.Ends && dd.State == debt.InPlan && (dd.Done.After(lp.Loan.Ends) || dd.Interest.Amount > lp.Loan.Interest.Amount) {
			h.fail("%s: avalanche Debt (%s, %v) worse than standalone Loans (%s, %v)", id, dd.Done.Format(time.DateOnly), dd.Interest, lp.Loan.Ends.Format(time.DateOnly), lp.Loan.Interest)
		}
	}
	for _, side := range ap.Sides {
		for _, g := range side.Groups {
			for _, row := range g.Rows {
				det, err := h.h.Accounts.Details(ctx, row.AccountID, 6)
				h.must(err)
				if det.Amount == nil || row.Amount == nil || *det.Amount != *row.Amount {
					h.fail("%s: Details.Amount %v != Page.Row.Amount %v", row.AccountID, det.Amount, row.Amount)
				}
				if len(det.Past) == 0 || !det.Past[len(det.Past)-1].Day.Equal(today) || det.Past[len(det.Past)-1].Amount != *det.Amount {
					h.fail("%s: Details.Past tail mismatch on %s: %+v vs %v", row.AccountID, today.Format(time.DateOnly), det.Past, det.Amount)
				}
				if row.AccountID == "card" && len(cr.Cards) == 1 && det.LimitUsed != nil && *det.LimitUsed != cr.Cards[0].Percent {
					h.fail("card LimitUsed %d != Credit.Percent %d", *det.LimitUsed, cr.Cards[0].Percent)
				}
			}
		}
	}
}
