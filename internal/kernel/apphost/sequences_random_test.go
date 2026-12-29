// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/budgeting"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/widgetcfg"
)

// saidRate is a rate somebody saved: for all days, or from a day on.
type saidRate struct {
	from time.Time
	bp   int64 // hundredths of a percent a year
}

// rateAt is the slow model of a dated rate: the last one that was said for the day.
func rateAt(said []saidRate, day time.Time) int64 {
	var bp int64
	for _, s := range said {
		if !s.from.After(day) {
			bp = s.bp
		}
	}
	return bp
}

// TestLoanRateSequencesRandom changes the rate of a loan five times in a row, wrong ones and ones that begin on
// a day before, between or after the payments. After each change every booked month has to be what a plain list
// of rates gives, and the preview has to be what was saved, also after Undo, Redo and a reload.
func TestLoanRateSequencesRandom(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for seed := range uint64(40) {
		rng := rand.New(rand.NewPCG(4242, seed))
		cur := []string{"USD", "JPY", "KWD"}[rng.IntN(3)]
		scale := map[string]int64{"USD": 100, "JPY": 1, "KWD": 1000}[cur]
		year := []int{2024, 2026}[rng.IntN(2)]
		sign := []domain.LiabilitySign{domain.LiabilityNegativeOwed, domain.LiabilityPositiveOwed}[rng.IntN(2)]
		today := time.Date(year, 8, 20, 23, 30, 0, 0, time.FixedZone("", []int{-8, 0, 9}[rng.IntN(3)]*3600))
		app, h := emptyHost(t)
		app.SetClock(func() time.Time { return today })
		s := app.Settings()
		s.BaseCurrency = cur
		_ = app.PutSettings(s)
		principal, pay := (rng.Int64N(300)+100)*100*scale+rng.Int64N(scale*100), (rng.Int64N(30)+20)*10*scale
		opening := -principal
		if sign == domain.LiabilityPositiveOwed {
			opening = principal
		}
		first := int64(rng.IntN(1200) + 50)
		said := []saidRate{{bp: first}}
		apr := float64(first) / 100
		_ = app.PutAccount(domain.Account{ID: "chk", Name: "C", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(principal*5, cur)})
		inc := money.New(0, cur)
		var incp *money.Money
		if rng.IntN(2) == 0 {
			inc = money.New(pay/5, cur)
			incp = &inc
		}
		_ = app.PutAccount(domain.Account{ID: "loan", Name: "L", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(opening, cur), LiabilitySign: sign, MinPayment: money.New(pay, cur), DueDayOfMonth: 10, InterestRateAPR: &apr, PaymentIncludes: incp})
		var days, dues []time.Time
		for m := time.February; m <= time.August; m++ {
			d := utcDay(year, m, rng.IntN(15)+1)
			if m == time.August {
				d = utcDay(year, m, 15)
			}
			days = append(days, d)
			dues = append(dues, utcDay(year, m, 10))
			if _, err := h.Accounts.Transfer(ctx, accounts.Transfer{ID: fmt.Sprint("p", m), FromAccountID: "chk", ToAccountID: "loan", Amount: money.New(pay, cur), Day: d, Description: "p"}); err != nil {
				t.Fatal(err)
			}
		}
		rows := func() map[string]int64 {
			out := map[string]int64{}
			for _, x := range app.Transactions() {
				if strings.HasPrefix(x.ID, repay.InterestPrefix+"loan-") || strings.HasPrefix(x.ID, repay.IncludedPrefix+"loan-") {
					out[x.ID] = x.Amount.Abs().Amount
				}
			}
			return out
		}
		want := func(includes int64) map[string]int64 {
			out := map[string]int64{}
			owed := principal
			for k, d := range days {
				due := dues[k]
				key := due.Format("2006-01")
				i := roundHalfAway(owed, rateAt(said, due), 120000)
				out[repay.InterestPrefix+"loan-"+key] = i
				if includes > 0 {
					out[repay.IncludedPrefix+"loan-"+d.Format("2006-01")] = includes
				}
				owed += i + includes - pay
			}
			return out
		}
		check := func(at string, includes int64) bool {
			got, w := rows(), want(includes)
			ok := len(got) == len(w)
			for k, v := range w {
				ok = ok && got[k] == v
			}
			if !ok {
				t.Errorf("seed %d %s (%s): got %v\nwant %v\nsaid %v", seed, at, cur, got, w, said)
			}
			return ok
		}
		if !check("booked", inc.Amount) {
			continue
		}
		for n := range 5 {
			f, err := h.Loans.Form(ctx, "loan")
			if err != nil {
				t.Fatal(err)
			}
			terms := f.Terms
			bp := int64(rng.IntN(1450) + 50)
			r := mustRate(bp, 10000)
			next := saidRate{bp: bp}
			terms.Rate = &r
			label := fmt.Sprintf("step %d", n)
			switch rng.IntN(4) {
			case 0:
				terms.RateKind = loans.RateWasWrong
				label += " wrong"
			default:
				terms.RateKind, terms.RateFrom = loans.RateChanged, utcDay(year, time.Month(rng.IntN(10)+1), rng.IntN(28)+1)
				next.from = terms.RateFrom
				label += " from " + next.from.Format(time.DateOnly)
			}
			before, beforeTables := rows(), dumpNonHistoryTables(t, ctx, app)
			pv, err := h.Loans.PreviewTerms(ctx, terms)
			if err != nil {
				t.Fatal(label, err)
			}
			rec, err := h.Loans.SetTerms(ctx, loans.Edit{Stamp: f.Stamp, Terms: terms})
			if err != nil {
				t.Fatal(label, err)
			}
			if next.from.IsZero() {
				said = []saidRate{next}
			} else {
				kept := said[:0:0]
				for _, x := range said {
					if x.from.Before(next.from) {
						kept = append(kept, x)
					}
				}
				said = append(kept, next)
			}
			after := rows()
			months, delta := map[string]bool{}, int64(0)
			for id := range before {
				if before[id] != after[id] {
					months[id[len(id)-len("2026-01"):]] = true
					delta += after[id] - before[id]
				}
			}
			if pv.Months != len(months) || pv.OwedChange.Amount != delta {
				t.Errorf("seed %d %s: the preview says %d months and %d, saved were %d and %d", seed, label, pv.Months, pv.OwedChange.Amount, len(months), delta)
			}
			if !check(label, inc.Amount) {
				break
			}
			if n == 4 {
				assertUndoRedoAndReload(t, ctx, app, h, label, beforeTables, rec)
			}
		}
	}
}

// slowBudget is a monthly budget worked out month by month.
type slowBudget struct {
	first int       // the month it begins in
	base  [13]int64 // the usual amount of each month
	boost [13]int64
	spent [13]int64
	carry bool
	most  int64 // how many usual amounts are carried over at most, 0 for no limit
}

func (m *slowBudget) month(at int) (carried, limit, left int64) {
	for k := m.first; k <= at; k++ {
		if carried = 0; m.carry && k > m.first {
			if carried = left; m.most > 0 {
				carried = min(carried, m.most*m.base[k])
			}
		}
		limit = m.base[k] + m.boost[k] + carried
		left = limit - m.spent[k]
	}
	return carried, limit, left
}

// TestBudgetCommandSequencesRandom adds a budget in the middle of a month and gives it five raises, new amounts,
// plans, percentages or other weeks, for this month or for good, in months that are over as well. After each one
// every month has to be what a plain calculation gives, also after Undo, Redo and a reload.
func TestBudgetCommandSequencesRandom(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	for seed := range uint64(80) {
		rng := rand.New(rand.NewPCG(777, seed))
		cur := []string{"USD", "JPY", "KWD"}[rng.IntN(3)]
		unit := map[string]int64{"USD": 100, "JPY": 1, "KWD": 1000}[cur]
		first := rng.IntN(3) + 1
		last := first + rng.IntN(4)
		now := utcDay(2026, time.Month(last+1), 0).Add(12 * time.Hour)
		app, h := hostWithSettings(t)
		app.SetClock(func() time.Time { return now })
		s := app.Settings()
		s.BaseCurrency = cur
		if err := app.PutSettings(s); err != nil {
			t.Fatal(err)
		}
		must(t, app.PutAccount(domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(1e9, cur)}))
		must(t, app.PutCategory(domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}))
		usual := (rng.Int64N(60) + 20) * 10 * unit
		m := &slowBudget{first: first, carry: rng.IntN(2) == 0, most: int64(rng.IntN(3))}
		for k := range m.base {
			m.base[k] = usual
		}
		if _, err := h.Budgets.Add(ctx, budgets.Draft{
			ID: "b", Name: "Food", OwnerID: budgets.Shared, CategoryIDs: []string{"food"}, Period: budgets.Monthly, Amount: money.New(usual, cur),
			Day: utcDay(2026, time.Month(first), rng.IntN(27)+1), CarryOver: m.carry, CarryPeriods: int(m.most),
		}); err != nil {
			t.Fatal(err)
		}
		for k := first; k <= last; k++ {
			for i := range 3 {
				amount := (rng.Int64N(25) + 1) * 10 * unit
				back := rng.IntN(5) == 0
				if back {
					amount = -amount
				}
				m.spent[k] += amount
				must(t, app.PutTransaction(domain.Transaction{ID: fmt.Sprint("t", k, i), AccountID: "chk", CategoryID: "food", Payee: "Shop", Desc: "Shop", Date: utcDay(2026, time.Month(k), rng.IntN(27)+1), Amount: money.New(-amount, cur), MoneyBack: back}))
			}
		}
		check := func(after string) {
			t.Helper()
			for k := first; k <= last; k++ {
				p, err := h.Budgets.Page(ctx, budgets.View{From: utcDay(2026, time.Month(k), 1), To: utcDay(2026, time.Month(k+1), 0)})
				if err != nil || len(p.Budgets) != 1 {
					t.Fatalf("seed %d after %s: %d budgets (%v)", seed, after, len(p.Budgets), err)
				}
				l := p.Budgets[0]
				carried, limit, left := m.month(k)
				got := [5]int64{l.Base.Amount, l.CarriedIn.Amount, l.Limit.Amount, l.Spent.Amount, l.Left.Amount}
				if want := [5]int64{m.base[k], carried, limit, m.spent[k], left}; got != want {
					t.Fatalf("seed %d (%s, %+v) after %s: month %d has base, carried, limit, spent, left %v, want %v", seed, cur, *m, after, k, got, want)
				}
			}
		}
		check("adding")
		for n := range 5 {
			k := first + rng.IntN(last-first+1)
			day := utcDay(2026, time.Month(k), rng.IntN(27)+1)
			f, err := h.Budgets.Form(ctx, "b", day)
			if err != nil {
				t.Fatal(err)
			}
			before, was := dumpNonHistoryTables(t, ctx, app), *m
			amount := (rng.Int64N(30) + 1) * 10 * unit
			from := func(v int64) {
				for x := k; x < len(m.base); x++ {
					m.base[x] = v
				}
			}
			var rec kernel.Receipt
			var what string
			switch rng.IntN(6) {
			case 0:
				what = "a raise for good"
				rec, err = h.Budgets.Raise(ctx, budgets.Raise{ID: "b", Stamp: f.Stamp, Day: day, Amount: money.New(amount, cur), ForGood: true})
				from(m.base[k] + amount)
			case 1:
				what = "a raise for the month"
				rec, err = h.Budgets.Raise(ctx, budgets.Raise{ID: "b", Stamp: f.Stamp, Day: day, Amount: money.New(amount, cur)})
				m.boost[k] += amount
			case 2:
				what = "an edit"
				f.Draft.Amount = money.New(amount, cur)
				rec, err = h.Budgets.Edit(ctx, budgets.Edit{Draft: f.Draft, Stamp: f.Stamp})
				if amount != m.base[k] {
					from(amount)
				}
			case 3:
				what = "a plan"
				rec, err = h.Budgets.SavePlan(ctx, budgets.Plan{Day: day, Changes: []budgets.Change{{ID: "b", Stamp: f.Stamp, Amount: money.New(amount, cur)}}})
				if amount != m.base[k] {
					from(amount)
				}
			case 4:
				what = "10% more for good"
				var done budgets.Adjusted
				done, err = h.Budgets.AdjustAll(ctx, budgets.Adjustment{Day: day, Hundredths: 1000, ForGood: true, Stamps: map[string]kernel.Stamp{"b": f.Stamp}})
				rec = done.Receipt
				from(roundHalfAway(m.base[k], 11, 10))
				if _, limit, _ := m.month(k); limit < 1 { // It refuses a budget that is left with nothing.
					if err == nil {
						t.Fatalf("seed %d: %s left a limit of %d", seed, what, limit)
					}
					*m = was
					assertTablesEqual(t, "a refused "+what, before, dumpNonHistoryTables(t, ctx, app))
					continue
				}
			case 5:
				what = "another first day of the week"
				rec, err = h.Settings.SetWeekStart(ctx, []settings.WeekStart{settings.WeekMonday, settings.WeekSaturday, settings.WeekSunday}[rng.IntN(3)])
			}
			if err != nil {
				t.Fatalf("seed %d, %s: %v", seed, what, err)
			}
			check(what)
			if n == 4 && rec.Changed() {
				assertUndoRedoAndReload(t, ctx, app, h, fmt.Sprintf("seed %d %s", seed, what), before, rec)
			}
		}
	}
}

// TestBudgetsBeginOnPeriodsRandom changes periods, weeks and paydays at random. A budget has to begin on the first
// day of one of its periods all the time: loading a household moves any other first day, and with it the limits.
func TestBudgetsBeginOnPeriodsRandom(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	periods := []budgets.Period{budgets.Weekly, budgets.EveryTwoWeeks, budgets.TwiceAMonth, budgets.Monthly, budgets.Quarterly, budgets.Yearly}
	for seed := range uint64(40) {
		rng := rand.New(rand.NewPCG(778, seed))
		now := utcDay(2026, time.Month(rng.IntN(9)+3), rng.IntN(28)+1).Add(12 * time.Hour)
		app, h := hostWithSettings(t)
		app.SetClock(func() time.Time { return now })
		s := app.Settings()
		s.BaseCurrency = "USD"
		must(t, app.PutSettings(s))
		must(t, app.PutCategory(domain.Category{ID: "food", Name: "Food", Kind: domain.KindExpense}))
		if _, err := h.Budgets.Add(ctx, budgets.Draft{
			ID: "b", Name: "Food", OwnerID: budgets.Shared, CategoryIDs: []string{"food"}, Period: periods[rng.IntN(len(periods))],
			Amount: money.New(rng.Int64N(50000)+100, "USD"), Day: now.AddDate(0, 0, rng.IntN(80)-60), CarryOver: rng.IntN(2) == 0,
		}); err != nil {
			t.Fatal(err)
		}
		for n := range 8 {
			var err error
			what := "another period"
			switch rng.IntN(4) {
			case 0:
				what = "another first day of the week"
				_, err = h.Settings.SetWeekStart(ctx, []settings.WeekStart{settings.WeekMonday, settings.WeekSaturday, settings.WeekSunday}[rng.IntN(3)])
			case 1:
				what = "another payday"
				_, err = h.Settings.SetPayday(ctx, now.AddDate(0, 0, -rng.IntN(30)))
			default:
				day := now.AddDate(0, 0, rng.IntN(40)-20)
				var f budgets.Form
				if f, err = h.Budgets.Form(ctx, "b", day); err == nil {
					f.Draft.Period, f.Draft.Amount.Amount = periods[rng.IntN(len(periods))], rng.Int64N(50000)+100
					_, err = h.Budgets.Edit(ctx, budgets.Edit{Draft: f.Draft, Stamp: f.Stamp})
				}
			}
			if err != nil {
				t.Fatalf("seed %d, %s: %v", seed, what, err)
			}
			p, err := kernelPreferences(ctx, h)
			if err != nil {
				t.Fatal(err)
			}
			b := app.Budgets()[0]
			start, _ := budgeting.RangeOn(b, b.EffectiveFrom, p.WeekStartWeekday(), p.PayAnchor())
			if !start.Equal(b.EffectiveFrom) {
				t.Fatalf("seed %d after change %d, %s: a %s budget begins on %s, within a period from %s", seed, n, what, budgeting.RhythmOn(b, b.EffectiveFrom), b.EffectiveFrom.Format(time.DateOnly), start.Format(time.DateOnly))
			}
			cold, _ := cloneColdHost(t, app, func() time.Time { return now }, "")
			assertTablesEqual(t, fmt.Sprintf("seed %d after change %d, %s, and a reload", seed, n, what), dumpNonHistoryTables(t, ctx, app), dumpNonHistoryTables(t, ctx, cold))
		}
	}
}

func kernelPreferences(ctx context.Context, h *Host) (prefs.Prefs, error) {
	return kernel.Query(ctx, h.Kernel, func(r kernel.Reader) (prefs.Prefs, error) { return kernelread.Preferences(r) })
}

// TestTransferPaidBillsInBudgetStateRandom pays a bill of a budget by transfer. The budget page and Home have to
// call the budget over or nearly used by what was spent and paid together, with the same percentage.
func TestTransferPaidBillsInBudgetStateRandom(t *testing.T) {
	ctx := t.Context()
	seen := map[budgets.State]int{}
	for seed := range uint64(60) {
		rng := rand.New(rand.NewPCG(779, seed))
		cur := []string{"USD", "JPY", "KWD"}[rng.IntN(3)]
		unit := map[string]int64{"USD": 100, "JPY": 1, "KWD": 1000}[cur]
		app, h := emptyHost(t)
		app.SetClock(func() time.Time { return utcDay(2026, time.April, 28).Add(12 * time.Hour) })
		s := app.Settings()
		s.BaseCurrency = cur
		must(t, app.PutSettings(s))
		limit, bill := (rng.Int64N(50)+50)*10*unit, (rng.Int64N(60)+1)*10*unit
		spent := rng.Int64N(500 * unit)
		must(t, app.PutAccount(domain.Account{ID: "chk", Name: "Checking", Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(1e9, cur)}))
		must(t, app.PutAccount(domain.Account{ID: "loan", Name: "Car loan", Class: domain.ClassLiability, Type: domain.TypeLoan, Currency: cur, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.New(-1e8, cur), LiabilitySign: domain.LiabilityNegativeOwed}))
		must(t, app.PutCategory(domain.Category{ID: "car", Name: "Car", Kind: domain.KindExpense}))
		must(t, app.PutBudget(domain.Budget{ID: "b", Name: "Car", CategoryID: "car", Period: domain.PeriodMonthly, Limit: money.New(limit, cur), Scope: domain.ScopeShared, OwnerID: domain.GroupOwnerID}))
		must(t, app.PutRecurring(domain.Recurring{ID: "r", Label: "Car loan", AccountID: "chk", CategoryID: "car", Amount: money.New(-bill, cur), Cadence: domain.CadenceMonthly, NextDue: utcDay(2026, time.April, 2)}))
		for _, x := range []domain.Transaction{
			{ID: "out", AccountID: "chk", TransferAccountID: "loan", TransferGroupID: "g", Payee: "Car loan", Desc: "Car loan", Amount: money.New(-bill, cur)},
			{ID: "in", AccountID: "loan", TransferAccountID: "chk", TransferGroupID: "g", Payee: "Car loan", Desc: "Car loan", Amount: money.New(bill, cur)},
			{ID: "gas", AccountID: "chk", CategoryID: "car", Payee: "Gas", Desc: "Gas", Amount: money.New(-spent-1, cur)},
		} {
			x.Date = utcDay(2026, time.April, 2)
			must(t, app.PutTransaction(x))
		}
		gone := spent + 1 + bill
		want := budgets.OnTrack
		switch {
		case gone > limit:
			want = budgets.Over
		case gone*100 >= limit*80:
			want = budgets.Near
		}
		p, err := h.Budgets.Page(ctx, budgets.View{From: utcDay(2026, time.April, 1), To: utcDay(2026, time.April, 30)})
		must(t, err)
		home, err := h.Dashboard.Page(ctx, dashboard.View{Tiles: map[string]widgetcfg.Config{dashboard.TileBudgets: nil}})
		must(t, err)
		line, row := p.Budgets[0], home.Tiles.Budgets.Rows[0]
		percent := int(gone * 100 / limit)
		if line.State != want || line.Percent != row.Percent || line.Percent < percent || line.Percent > percent+1 || row.Spent.Amount != gone ||
			(row.State == budgeting.StateOver) != (want == budgets.Over) || (row.State == budgeting.StateNear) != (want == budgets.Near) {
			t.Errorf("seed %d: %d of %d %s is gone: the page says %s and %d%%, Home %s and %d%%, want %s", seed, gone, limit, cur, line.State, line.Percent, row.State, row.Percent, want)
		}
		seen[want]++
	}
	if len(seen) != 3 {
		t.Errorf("not every state came up: %v", seen)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func hostWithSettings(t *testing.T) (*appstate.App, *Host) {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	must(t, err)
	host, err := New(app, Options{Settings: device.New(app, device.Options{})})
	must(t, err)
	return app, host
}
