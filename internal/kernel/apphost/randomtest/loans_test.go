// SPDX-License-Identifier: MIT

package randomtest

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"maps"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/repay"
	"github.com/monstercameron/CashFlux/internal/store"
)

// TestRandomLoansAndBillsAddUp makes households with a loan in dollars and a bill for it in dollars or euros, and
// pays it for months in every way there is: in parts, late, ahead, from both currencies, with Pay in Bills, with a
// transfer for the bill, with a plain one, and dated back. The test keeps its own list of payments. After every
// step it works out from it what is still due on each day, what the loan was charged and what is owed, and holds
// Bills, Loans, Debt and the form for a transfer against that. Undo brings back every record, and so does Redo.
//
// CASHFLUX_LOANS_SEEDS says how many households there are, and CASHFLUX_LOANS_SEED with which seed they begin:
//
//	CASHFLUX_LOANS_SEEDS=500 go test -run RandomLoans ./internal/kernel/apphost/randomtest
func TestRandomLoansAndBillsAddUp(t *testing.T) {
	first, count := loanSeeds(24)
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) { newLoanHome(t, seed).run(30) })
	}
}

func loanSeeds(usual int) (first, count int) {
	number := func(key string, usual int) int {
		if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
			return n
		}
		return usual
	}
	return number("CASHFLUX_LOANS_SEED", 1), number("CASHFLUX_LOANS_SEEDS", usual)
}

// loanPaid is a payment in the test's own list.
type loanPaid struct {
	id  string
	day time.Time
	// arrives are the dollars that came to the loan, and counts what that is in the currency of the bill.
	arrives, counts int64
	// due is the due date that the payment names, or zero.
	due time.Time
}

// loanAmount is what the bill asked for, and the last day on which it did.
type loanAmount struct {
	until  time.Time
	amount int64
}

type loanHome struct {
	t      *testing.T
	app    *appstate.App
	h      *apphost.Host
	random *rand.Rand
	seed   int
	now    time.Time
	// day is the day of the month on which the bill is due, asks what it asks for, and first its first due date.
	day         int
	asks, least money.Money
	// before has what the bill asked for until it was changed, the earliest first.
	before    []loanAmount
	first     time.Time
	apr, rate int64 // in percent, and in hundredths of a dollar for a euro
	opening   int64
	taxes     int64 // part of every payment
	paid      []loanPaid
	// marked has the due dates that are dealt with, and the day on which that was.
	marked map[time.Time]time.Time
	made   int
	last   string
}

func newLoanHome(t *testing.T, seed int) *loanHome {
	h := &loanHome{t: t, random: rand.New(rand.NewPCG(uint64(seed), 15)), seed: seed, now: in2026(time.March, 1).Add(12 * time.Hour), rate: 125,
		opening: 30_000_00, marked: map[time.Time]time.Time{}, last: "at the start"}
	h.day, h.apr = 1+h.random.IntN(31), []int64{0, 6, 9}[h.random.IntN(3)]
	h.first = dueIn(2026, time.March, h.day)
	// $625.00 are €500.00. The lender may ask for less than the bill.
	h.least, h.asks = money.New([]int64{625_00, 200_00}[h.random.IntN(2)], "USD"), money.New(625_00, "USD")
	if h.random.IntN(2) == 0 {
		h.asks = money.New(500_00, "EUR")
	}
	app, err := appstate.New(io.Discard, false)
	h.must(err)
	app.SetClock(func() time.Time { return h.now })
	h.app = app
	h.h, err = apphost.New(app, apphost.Options{Settings: noDevice{}})
	h.must(err)
	apr := float64(h.apr) // float: the rate as the account stores it
	account := func(id, code string, amount int64) domain.Account {
		return domain.Account{ID: id, Name: id, OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, Class: domain.ClassAsset, Type: domain.TypeChecking, Currency: code, OpeningBalance: money.New(amount, code)}
	}
	loan := account("loan", "USD", -h.opening)
	loan.Class, loan.Type, loan.MinPayment, loan.DueDayOfMonth, loan.InterestRateAPR = domain.ClassLiability, domain.TypeLoan, h.least, h.day, &apr
	from := map[string]string{"USD": "dollars", "EUR": "euros"}[h.asks.Currency]
	_, err = h.h.Kernel.Do(t.Context(), kernel.Command{Name: "test.household", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		euro, err := money.NewRate(h.rate, 100)
		if err == nil {
			err = kernel.PutSettings(tx, store.Settings{BaseCurrency: "USD", FXRates: map[string]money.Rate{"EUR": euro}})
		}
		if err != nil {
			return err
		}
		for _, a := range []domain.Account{account("dollars", "USD", 90_000_00), account("euros", "EUR", 90_000_00), loan} {
			if err := kernel.Put(tx, kernel.Accounts, a); err != nil {
				return err
			}
		}
		return kernel.Put(tx, kernel.Recurring, domain.Recurring{ID: "bill", Label: "Loan payment", Amount: h.asks.Neg(), Cadence: domain.CadenceMonthly,
			NextDue: h.first, AccountID: from, PaysAccountID: "loan", CreatedAt: h.now})
	}})
	h.must(err)
	return h
}

func dueIn(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, min(day, time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()), 0, 0, 0, 0, time.UTC)
}

// dueDates are the due dates from the first one to a day.
func (h *loanHome) dueDates(to time.Time) []time.Time {
	var out []time.Time
	for i := time.Month(0); ; i++ {
		due := dueIn(2026, h.first.Month()+i, h.day)
		if due.After(to) {
			return out
		}
		out = append(out, due)
	}
}

func (h *loanHome) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatalf("seed %d, step %d on %s, %s: %v", h.seed, h.made, h.now.Format(time.DateOnly), h.last, err)
	}
}

// left is what is still due on each day up to another one, worked out from the list of payments: a payment is for
// the due date that it names, else for the oldest ones that the bill still lists, however late, each with what it lacks, and what is
// left of it for the due date in whose days it falls. Those begin when the days of grace after the one before end.
// A due date that is dealt with takes late money up to the payment that did it, also when the next one was due by
// then, and none without such a payment. One from before the bill began takes late money from before it was added
// that is not nearer to the next one, when the smallest payment of the lender did not come in time. What comes in
// the days of a due date that is paid already is for the one after it, and of a day the largest payment counts first. Each asks for what the bill came to then.
// assign maps every payment to the due dates it pays, returning the amounts given to each due date
// and, for each payment id, the due dates it pays without passing ahead from an already-paid window.
func (h *loanHome) assign(to time.Time) (map[time.Time]int64, []time.Time, []loanPaid, [][]time.Time) {
	const unlisted = 4
	var dues []time.Time
	for back := time.Month(unlisted); back > 0; back-- {
		dues = append(dues, dueIn(2026, h.first.Month()-back, h.day))
	}
	horizon := to // a bill can be open for months
	if h.now.After(horizon) {
		horizon = h.now
	}
	for _, p := range h.paid {
		if p.day.After(horizon) {
			horizon = p.day
		}
	}
	dues = append(dues, h.dueDates(horizon.AddDate(0, 3, 0))...)
	least := h.least.Amount
	if h.asks.Currency == "EUR" {
		least = least * 100 / h.rate
	}
	list := slices.Clone(h.paid)
	slices.SortStableFunc(list, func(a, b loanPaid) int {
		return cmp.Or(a.day.Compare(b.day), cmp.Compare(b.counts, a.counts), cmp.Compare(a.id, b.id))
	})
	given, targets := map[time.Time]int64{}, make([][]time.Time, len(list))
	paidUp := func(due, day time.Time) bool {
		if given[due] >= h.asksOn(due) {
			return true
		}
		dealt, isDealt := h.marked[due]
		return isDealt && given[due] > 0 && day.After(dealt) && slices.ContainsFunc(list, func(p loanPaid) bool {
			return p.day.Equal(dealt) && (p.due.IsZero() || p.due.Equal(due)) || p.due.Equal(due)
		})
	}
	wants := map[time.Time]bool{}
	for at, p := range list {
		if !p.due.IsZero() {
			given[p.due] += p.counts
			targets[at] = append(targets[at], p.due)
		}
	}
	plain := func(day time.Time) bool {
		return slices.ContainsFunc(list, func(p loanPaid) bool { return p.due.IsZero() && p.day.Equal(day) })
	}
	for at := range list {
		p := list[at]
		if !p.due.IsZero() {
			continue
		}
		i := 0
		for i+1 < len(dues) && p.day.After(dues[i].AddDate(0, 0, repay.GraceDays)) {
			i++
		}
		rest := p.counts
		dealt, isDealt := time.Time{}, false
		if i > 0 {
			if dealt, isDealt = h.marked[dues[i-1]]; !plain(dealt) && !slices.ContainsFunc(list, func(p loanPaid) bool { return p.due.Equal(dues[i-1]) && p.day.Equal(dealt) }) {
				dealt = time.Time{}
			}
		}
		takes := !isDealt || !p.day.After(dealt)
		if i > 0 && i <= unlisted && p.day.Before(dues[i]) {
			if _, asked := wants[dues[i-1]]; !asked {
				wants[dues[i-1]] = given[dues[i-1]] < least
			}
			takes = wants[dues[i-1]] && p.day.Before(in2026(time.March, 1)) && p.day.Sub(dues[i-1]) <= dues[i].Sub(p.day)
		}
		for j := unlisted; j < i; j++ {
			on, isDealt := h.marked[dues[j]]
			settled := isDealt && !p.day.After(on) && !on.Before(dues[j+1]) && slices.ContainsFunc(list, func(q loanPaid) bool {
				return q.day.Equal(on) && q.due.IsZero() || q.due.Equal(dues[j])
			})
			if !isDealt || settled {
				if late := min(rest, max(0, h.asksOn(dues[j])-given[dues[j]])); late > 0 {
					given[dues[j]] += late
					rest -= late
					targets[at] = append(targets[at], dues[j])
				}
			}
		}
		if i > 0 && p.day.Before(dues[i]) && takes {
			if late := min(rest, max(0, h.asksOn(dues[i-1])-given[dues[i-1]])); late > 0 {
				given[dues[i-1]] += late
				rest -= late
				targets[at] = append(targets[at], dues[i-1])
			}
		}
		if rest > 0 {
			targets[at] = append(targets[at], dues[i])
			if paidUp(dues[i], p.day) {
				i++
			}
			given[dues[i]] += rest
		}
	}
	return given, dues[unlisted:], list, targets
}

func (h *loanHome) left(to time.Time) map[time.Time]int64 {
	given, listed, _, _ := h.assign(to)
	out := map[time.Time]int64{}
	for _, due := range listed {
		if rest := h.asksOn(due) - given[due]; rest > 0 && !due.After(to) {
			if _, isDealt := h.marked[due]; !isDealt {
				out[due] = rest
			}
		}
	}
	return out
}

// charged is the due-date interest of each payment, and what is owed after all of them.
func (h *loanHome) charged() (interest map[string]int64, owed int64) {
	_, _, list, targets := h.assign(h.now)
	type anchor struct {
		firstDue time.Time
		due      time.Time
		day      time.Time
		id       string
		from     []int
	}
	byDue := map[time.Time][]int{}
	for idx := range list {
		for _, due := range targets[idx] {
			byDue[due] = append(byDue[due], idx)
		}
	}
	var anchors []anchor
	byPay := map[int]int{}
	for _, due := range slices.SortedFunc(maps.Keys(byDue), time.Time.Compare) {
		from := byDue[due]
		slices.SortFunc(from, func(a, b int) int {
			return cmp.Or(list[a].day.Compare(list[b].day), strings.Compare(list[a].id, list[b].id), cmp.Compare(a, b))
		})
		first := from[0]
		if pos, ok := byPay[first]; ok {
			anchors[pos].due = due
			anchors[pos].from = append(anchors[pos].from, from...)
			continue
		}
		byPay[first] = len(anchors)
		anchors = append(anchors, anchor{firstDue: due, due: due, day: list[first].day, id: list[first].id, from: from})
	}
	slices.SortFunc(anchors, func(x, y anchor) int {
		return cmp.Or(x.day.Compare(y.day), x.due.Compare(y.due), strings.Compare(x.id, y.id))
	})
	order := make([]int, len(list))
	for i := range list {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		return cmp.Or(list[a].day.Compare(list[b].day), strings.Compare(list[a].id, list[b].id), cmp.Compare(a, b))
	})
	interest, owed = map[string]int64{}, h.opening
	chargedDue := map[time.Time]bool{}
	var earliestDue time.Time
	deducted := map[int]bool{}
	pi := 0
	for ai, a := range anchors {
		for pi < len(order) && list[order[pi]].day.Before(a.day) {
			if !deducted[order[pi]] {
				deducted[order[pi]] = true
				owed -= list[order[pi]].arrives - h.taxes
			}
			pi++
		}
		if !chargedDue[a.due] {
			start := a.firstDue
			if !earliestDue.IsZero() && earliestDue.Before(start) {
				start = earliestDue
			}
			months := int64(1)
			for d := start; d.Before(a.due); d = dueIn(d.Year(), d.Month()+1, h.day) {
				if !chargedDue[d] && !d.After(a.day) {
					months++
					chargedDue[d] = true
				}
			}
			chargedDue[a.due] = true
			if earliestDue.IsZero() || start.Before(earliestDue) {
				earliestDue = start
			}
			if owed > 0 {
				cost := (owed*h.apr*months + 600) / 1200
				if cost > 0 {
					interest[a.due.Format("2006-01")] = cost
					owed += cost
				}
			}
		}
		if ai+1 < len(anchors) && anchors[ai+1].day.Equal(a.day) {
			for _, idx := range a.from {
				if list[idx].day.Equal(a.day) && !deducted[idx] {
					deducted[idx] = true
					owed -= list[idx].arrives - h.taxes
				}
			}
		} else {
			for pi < len(order) && !list[order[pi]].day.After(a.day) {
				if !deducted[order[pi]] {
					deducted[order[pi]] = true
					owed -= list[order[pi]].arrives - h.taxes
				}
				pi++
			}
		}
	}
	for pi < len(order) {
		if !deducted[order[pi]] {
			deducted[order[pi]] = true
			owed -= list[order[pi]].arrives - h.taxes
		}
		pi++
	}
	maps.DeleteFunc(interest, func(_ string, amount int64) bool { return amount == 0 })
	return interest, owed
}

func (h *loanHome) run(steps int) {
	for i := range h.random.IntN(4) { // paid before anybody added the bill on March 1
		h.transfer(accounts.Transfer{ID: fmt.Sprintf("o%02d", i), FromAccountID: "dollars", ToAccountID: "loan",
			Day: in2026(time.January, 1).AddDate(0, 0, h.random.IntN(59)), Amount: h.sum("dollars", h.asks)}, time.Time{})
		h.check()
	}
	for h.made < steps && !h.t.Failed() {
		h.now = h.now.AddDate(0, 0, 1+h.random.IntN(14))
		before, paid, marked, asks, amounts := h.dump(), slices.Clone(h.paid), maps.Clone(h.marked), h.asks, h.before
		receipt := h.step()
		h.made++
		h.check()
		after := h.dump()
		if h.t.Failed() {
			return
		}
		back, err := h.h.Kernel.Undo(h.t.Context(), receipt)
		h.must(err)
		if !bytes.Equal(before, h.dump()) {
			h.t.Fatalf("seed %d: Undo of %s leaves other records", h.seed, h.last)
		}
		if h.random.IntN(6) == 0 { // some are undone for good
			h.paid, h.marked, h.asks, h.before = paid, marked, asks, amounts
			h.last += ", undone"
			h.check()
			continue
		}
		_, err = h.h.Kernel.Undo(h.t.Context(), back)
		h.must(err)
		if !bytes.Equal(after, h.dump()) {
			h.t.Fatalf("seed %d: Redo of %s leaves other records", h.seed, h.last)
		}
	}
}

// dump is every record but the history, which keeps what was done.
func (h *loanHome) dump() []byte {
	h.t.Helper()
	all, err := dumpStorage(h.t.Context(), h.app, false)
	h.must(err)
	return all.raw
}

// step pays or marks something, and writes it down.
func (h *loanHome) step() kernel.Receipt {
	h.t.Helper()
	today := h.now.Truncate(24 * time.Hour)
	open := slices.SortedFunc(maps.Keys(h.left(today.AddDate(0, 0, 40))), time.Time.Compare)
	id := fmt.Sprintf("p%02d", h.made)
	switch kind := h.random.IntN(11); {
	case kind == 10:
		return h.newAmount(today)
	case kind < 2 && len(open) > 0: // Pay in Bills, all that is left or a part of the next bill or the one after
		due := open[h.random.IntN(min(2, len(open)))]
		rest := h.left(due)[due]
		h.last = fmt.Sprintf("Pay of %s", due.Format(time.DateOnly))
		p := recurring.Payment{ID: "bill", Due: due}
		done, err := h.h.Recurring.Pay(h.t.Context(), p)
		h.must(err)
		arrives := rest
		if h.asks.Currency == "EUR" {
			arrives = (rest*h.rate + 50) / 100
		}
		h.paid = append(h.paid, loanPaid{id: "bill", day: today, arrives: arrives, counts: rest, due: due})
		h.marked[due] = today
		return done.Receipt
	case kind < 3 && len(open) > 0:
		due := open[0]
		h.last = fmt.Sprintf("MarkPaid of %s", due.Format(time.DateOnly))
		receipt, err := h.h.Recurring.MarkPaid(h.t.Context(), "recurring:bill", due)
		h.must(err)
		h.marked[due] = today
		return receipt
	case kind < 6: // a transfer for the bill that the form offers
		from := []string{"dollars", "euros"}[h.random.IntN(2)]
		form, err := h.h.Accounts.TransferForm(h.t.Context(), from, "loan")
		h.must(err)
		if form.Bill != nil {
			move := accounts.Transfer{ID: id, FromAccountID: from, ToAccountID: "loan", Day: today, Bill: &form.Bill.BillDue}
			move.Amount = h.sum(from, form.Bill.Amount)
			due := time.Time{}
			seen, err := h.h.Accounts.PreviewTransfer(h.t.Context(), move)
			h.must(err)
			if form.Bill.LeftAfter(move.Amount, seen.Arrives).IsZero() {
				due = form.Bill.Day
			}
			return h.transfer(move, due)
		}
	}
	from := []string{"dollars", "euros"}[h.random.IntN(2)]
	on := today
	if h.random.IntN(4) == 0 { // entered later
		on = today.AddDate(0, 0, -h.random.IntN(12))
	}
	return h.transfer(accounts.Transfer{ID: id, FromAccountID: from, ToAccountID: "loan", Day: on, Amount: h.sum(from, h.asks)}, time.Time{})
}

// asksOn is what the bill came to on a due date.
func (h *loanHome) asksOn(due time.Time) int64 {
	for _, before := range h.before {
		if !due.After(before.until) {
			return before.amount
		}
	}
	return h.asks.Amount
}

// newAmount changes what the bill asks for from today on, never to less than the lender does. What was due before,
// or is paid today, keeps what it asked for.
func (h *loanHome) newAmount(today time.Time) kernel.Receipt {
	h.t.Helper()
	until, from := today.AddDate(0, 0, -1), h.first
	if day, open := today.Day(), h.left(today); len(open) == 0 || open[today] == 0 {
		if day == dueIn(2026, today.Month(), h.day).Day() {
			until = today // it is paid
		}
	}
	if n := len(h.before); n > 0 {
		from = h.before[n-1].until.AddDate(0, 0, 1)
	}
	if slices.ContainsFunc(h.dueDates(until), func(due time.Time) bool { return !due.Before(from) }) {
		h.before = append(slices.Clip(h.before), loanAmount{until, h.asks.Amount})
	}
	euros := 500_00 + h.random.Int64N(200)*100
	h.asks.Amount = euros
	if h.asks.Currency == "USD" {
		h.asks.Amount = euros * h.rate / 100
	}
	h.last = fmt.Sprintf("the new amount %v", h.asks)
	form, err := h.h.Recurring.Form(h.t.Context(), "bill")
	h.must(err)
	form.Amount = h.asks.Neg()
	receipt, err := h.h.Recurring.Edit(h.t.Context(), form)
	h.must(err)
	return receipt
}

// sum is what is sent: all of an amount, a part of it, or more. Dollars come in steps of $1.25, a whole euro.
func (h *loanHome) sum(from string, all money.Money) money.Money {
	euros := all.Amount
	if all.Currency == "USD" {
		euros = (all.Amount*100 + h.rate - 1) / h.rate
	}
	euros = (euros + 99) / 100 * 100
	switch h.random.IntN(4) {
	case 0:
		euros = max(100, euros/2/100*100)
	case 1:
		euros = max(100, h.random.Int64N(euros/100+1)*100)
	case 2:
		euros += h.random.Int64N(200) * 100
	}
	if from == "euros" {
		return money.New(euros, "EUR")
	}
	return money.New(euros*h.rate/100, "USD")
}

func (h *loanHome) transfer(move accounts.Transfer, due time.Time) kernel.Receipt {
	h.t.Helper()
	arrives := move.Amount.Amount
	if move.Amount.Currency == "EUR" {
		arrives = arrives * h.rate / 100
	}
	counts := arrives
	if h.asks.Currency == "EUR" {
		counts = arrives * 100 / h.rate
	}
	h.last = fmt.Sprintf("transfer of %v dated %s", move.Amount, move.Day.Format(time.DateOnly))
	if !due.IsZero() {
		h.last += " for the bill of " + due.Format(time.DateOnly)
	}
	receipt, err := h.h.Accounts.Transfer(h.t.Context(), move)
	h.must(err)
	h.paid = append(h.paid, loanPaid{id: move.ID, day: move.Day, arrives: arrives, counts: counts})
	if !due.IsZero() {
		h.marked[due] = move.Day
	}
	return receipt.Receipt
}

// check holds the pages against the list.
func (h *loanHome) check() {
	h.t.Helper()
	fail := func(format string, args ...any) {
		h.t.Helper()
		h.t.Errorf("seed %d, step %d on %s after %s: %s\npaid %s, marked %v, due on day %d", h.seed, h.made, h.now.Format(time.DateOnly), h.last, fmt.Sprintf(format, args...),
			h.list(), slices.Collect(maps.Keys(h.marked)), h.day)
	}
	today := h.now.Truncate(24 * time.Hour)
	if err := checkIntegrity(h.t.Context(), h.h.Kernel, today); err != nil {
		fail("%v", err)
	}
	to := today.AddDate(0, 0, 40)
	want := map[string]int64{}
	left, late := h.left(to), 0
	for _, due := range slices.SortedFunc(maps.Keys(left), time.Time.Compare) {
		if due.Before(today) {
			if late++; late > 1 {
				continue // a bill that is behind is listed once
			}
		}
		want[due.Format(time.DateOnly)] = left[due]
	}
	ahead, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) ([]dues.Due, error) {
		book, err := dues.Read(r, h.now)
		if err != nil {
			return nil, err
		}
		return book.Ahead(to)
	})
	h.must(err)
	got := map[string]int64{}
	for _, due := range ahead {
		if due.BillID != "" {
			got[due.Day.Format(time.DateOnly)] = due.Amount.Abs().Amount
			if due.Day.Before(today) && due.Missed != late-1 {
				fail("%d more are missed, want %d", due.Missed, late-1)
			}
			if due.Amount.Currency != h.asks.Currency {
				fail("a bill in %s", due.Amount.Currency)
			}
		}
	}
	if !maps.Equal(got, want) {
		fail("Bills lists %v, want %v", got, want)
	}

	rows, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
	h.must(err)
	interest, owed := h.charged()
	booked := map[string]int64{}
	for _, row := range rows {
		if month, ok := strings.CutPrefix(row.ID, repay.InterestPrefix+"loan-"); ok {
			booked[month] = -row.Amount.Amount
		}
	}
	if !maps.Equal(booked, interest) {
		fail("the interest is %v, want %v", booked, interest)
	}
	saved, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) (domain.Recurring, error) { return kernel.Require(r, kernel.Recurring, "bill") })
	h.must(err)
	if saved.Amount != h.asks.Neg() {
		fail("the bill was changed to %v", saved.Amount)
	}
	page, err := h.h.Loans.Page(h.t.Context(), loans.View{AccountID: "loan"})
	h.must(err)
	if page.Loan == nil || page.Loan.Owed == nil || page.Loan.Owed.Amount != owed {
		fail("Loans says that %v is owed, want %d", page.Loan, owed)
		return
	}
	h.shown(fail)
}

func (h *loanHome) list() string {
	var out []string
	for _, p := range h.paid {
		text := fmt.Sprintf("%s %d", p.day.Format("01-02"), p.counts)
		if !p.due.IsZero() {
			text += " for " + p.due.Format("01-02")
		}
		out = append(out, text)
	}
	return strings.Join(out, ", ")
}

// TestRandomRegularPaymentsAreChargedOnce pays a mortgage once for every due date, on any day on which it counts for
// that one: weeks ahead, late, twice in a month or not at all in one. Every payment contains taxes and insurance
// once, every month is charged once, and no due date but the coming ones is left open.
func TestRandomRegularPaymentsAreChargedOnce(t *testing.T) {
	first, count := loanSeeds(24)
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		h := newLoanHome(t, seed)
		h.least, h.asks, h.taxes = usd(1_500_00), usd(1_500_00), 200_00
		h.must(h.change(func(tx *kernel.Tx) error {
			loan, err := kernel.Require(tx, kernel.Accounts, "loan")
			if err != nil {
				return err
			}
			part := usd(h.taxes)
			loan.MinPayment, loan.PaymentIncludes, loan.BalanceAsOf = h.least, &part, in2026(time.March, 1)
			if err := kernel.Put(tx, kernel.Accounts, loan); err != nil {
				return err
			}
			bill, err := kernel.Require(tx, kernel.Recurring, "bill")
			bill.Amount, bill.AccountID = h.asks.Neg(), "dollars"
			if err != nil {
				return err
			}
			return kernel.Put(tx, kernel.Recurring, bill)
		}))
		var on []time.Time
		for i := range 8 {
			due := dueIn(2026, h.first.Month()+time.Month(i), h.day)
			from := dueIn(2026, h.first.Month()+time.Month(i)-1, h.day).AddDate(0, 0, repay.GraceDays+1)
			if i > 0 && on[i-1].After(from) {
				from = on[i-1]
			} else if start := in2026(time.March, 2); i == 0 && from.Before(start) {
				from = start // what is owed was confirmed the day before
			}
			to := due.AddDate(0, 0, 20)
			day := from.AddDate(0, 0, h.random.IntN(int(to.Sub(from).Hours()/24)+1))
			on, h.now = append(on, day), day.Add(12*time.Hour)
			h.transfer(accounts.Transfer{ID: fmt.Sprint("p", i), FromAccountID: "dollars", ToAccountID: "loan", Day: day, Amount: h.asks}, time.Time{})
			h.made++
			if left := slices.SortedFunc(maps.Keys(h.left(due)), time.Time.Compare); len(left) > 0 {
				t.Fatalf("seed %d: the test's own list leaves %v open", seed, left)
			}
		}
		rows, err := kernel.Query(t.Context(), h.h.Kernel, func(r kernel.Reader) ([]domain.Transaction, error) { return kernel.List(r, kernel.Transactions) })
		h.must(err)
		taxes, owed, booked := 0, h.opening, map[string]int64{}
		for _, row := range rows {
			if row.AccountID == "loan" {
				owed -= row.Amount.Amount
			}
			if strings.HasPrefix(row.ID, repay.IncludedPrefix) {
				taxes++
			}
			if month, ok := strings.CutPrefix(row.ID, repay.InterestPrefix+"loan-"); ok {
				booked[month] = -row.Amount.Amount
			}
		}
		interest, wanted := h.charged()
		if taxes != len(on) || owed != wanted || !maps.Equal(booked, interest) {
			t.Errorf("seed %d: %d entries for taxes and insurance, interest %v and %d owed, want %d, %v and %d, with payments of day %d on %v", seed, taxes, booked, owed, len(on), interest, wanted, h.day, on)
		}
	}
}

func (h *loanHome) change(plan func(tx *kernel.Tx) error) error {
	_, err := h.h.Kernel.Do(h.t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: plan})
	return err
}
