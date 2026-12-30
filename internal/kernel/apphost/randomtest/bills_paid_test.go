// SPDX-License-Identifier: MIT

package randomtest

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// TestRandomBillsAreOpenOnEveryPageAlike makes households with bills for weeks, two weeks and months, some in euros,
// charged to a card, collected by the biller or booked by the app, and pays them on their day, early, late, twice, two at once, in parts and for a day to come, marks them, skips them, moves them,
// changes what they ask for, books them on Bills, and corrects or deletes payments. After every step no money for a bill lies unused while the bill is
// open, and Bills, Budgets, Home and Planning say the same of what is open, with each of the four methods. Undo and
// Redo of each step bring back every record.
//
// CASHFLUX_BILLS_SEED and CASHFLUX_BILLS_SEEDS choose the households.
func TestRandomBillsAreOpenOnEveryPageAlike(t *testing.T) {
	number := func(key string, usual int) int {
		if n, err := strconv.Atoi(os.Getenv(key)); err == nil {
			return n
		}
		return usual
	}
	seen := map[string]int{}
	first, count := number("CASHFLUX_BILLS_SEED", 1), number("CASHFLUX_BILLS_SEEDS", 12)
	for seed := first; seed < first+count && !t.Failed(); seed++ {
		t.Run(fmt.Sprint("seed=", seed), func(t *testing.T) { newBillHome(t, seed, seen).run(14) })
	}
	for _, what := range []string{"on its day", "early", "late", "two at once", "a part", "a day to come", "Pay", "MarkPaid", "Skip", "deleted", "corrected", "moved", "another amount", "collected", "books itself", "on a card", "in euros", "overdue", "entered", "in USD", "in JPY", "in KWD"} {
		if !t.Failed() && count >= 12 && seen[what] == 0 {
			t.Errorf("no household had: %s", what)
		}
	}
	t.Log(seen)
}

// billHome is a household whose bills are paid in every way.
type billHome struct {
	t      *testing.T
	app    *appstate.App
	h      *apphost.Host
	random *rand.Rand
	seed   int
	now    time.Time
	bills  []domain.Recurring
	paid   []string // the ids of the payments that somebody entered
	made   int
	story  string
	seen   map[string]int
	main   string // the main currency: with cents, without any (yen), or with three places (dinar)
}

// own is an amount in the main currency of the household.
func (h *billHome) own(minor int64) money.Money { return money.New(minor, h.main) }

// mains are the main currencies, and what one euro is worth in each.
var mains = []struct {
	code         string
	euro, across int64
}{{"USD", 125, 100}, {"JPY", 16237, 100}, {"KWD", 335, 1000}}

func newBillHome(t *testing.T, seed int, seen map[string]int) *billHome {
	h := &billHome{t: t, random: rand.New(rand.NewPCG(uint64(seed), 16)), seed: seed, now: in2026(time.September, 1).Add(12 * time.Hour), seen: seen}
	main := mains[(seed/2)%len(mains)]
	h.main = main.code
	h.seen["in "+h.main]++
	app, err := appstate.New(io.Discard, false)
	h.must(err)
	app.SetClock(func() time.Time { return h.now })
	h.app = app
	h.h, err = apphost.New(app, apphost.Options{Settings: noDevice{}})
	h.must(err)
	cadences := []domain.RecurringCadence{domain.CadenceMonthly, domain.CadenceMonthly, domain.CadenceWeekly, domain.CadenceBiweekly,
		domain.CadenceFourWeeks, domain.CadenceTwiceAYear, domain.CadenceSemimonthly, domain.CadenceQuarterly}
	h.do(func(tx *kernel.Tx) error {
		euro, err := money.NewRate(main.euro, main.across)
		if err == nil {
			err = kernel.PutSettings(tx, store.Settings{BaseCurrency: h.main, FXRates: map[string]money.Rate{"EUR": euro}})
		}
		if err != nil {
			return err
		}
		for _, a := range []domain.Account{{ID: "checking", Type: domain.TypeChecking, Class: domain.ClassAsset, OpeningBalance: h.own(40_000_00)},
			{ID: "euros", Type: domain.TypeChecking, Class: domain.ClassAsset, OpeningBalance: money.New(40_000_00, "EUR")},
			{ID: "card", Type: domain.TypeCreditCard, Class: domain.ClassLiability, OpeningBalance: h.own(0)}} {
			a.Name, a.OwnerID, a.Scope, a.Currency = a.ID, domain.GroupOwnerID, domain.ScopeShared, a.OpeningBalance.Currency
			if err := kernel.Put(tx, kernel.Accounts, a); err != nil {
				return err
			}
		}
		for i, name := range []string{"Rent", "Gym", "Phone", "Lessons"} {
			category := []string{"home", "fun", "home", "school"}[i] // two bills in one budget
			class := []domain.CategoryClass{domain.ClassFixed, domain.ClassFlex}[h.random.IntN(2)]
			if err := kernel.Put(tx, kernel.Categories, domain.Category{ID: category, Name: category, Kind: domain.KindExpense, CategoryClass: class}); err != nil {
				return err
			}
			if err := kernel.Put(tx, kernel.Budgets, domain.Budget{ID: "b-" + category, Name: category, CategoryID: category, Period: domain.PeriodMonthly, Limit: h.own(9_000_00), Scope: domain.ScopeShared,
				OwnerID: domain.GroupOwnerID, EffectiveFrom: in2026(time.August, 1)}); err != nil {
				return err
			}
			bill := domain.Recurring{ID: name, Label: name, Amount: h.own(-[]int64{1200_00, 45_00, 80_00, 150_00}[i]), Cadence: cadences[h.random.IntN(len(cadences))], NextDue: in2026(time.September, 1+h.random.IntN(30)),
				AccountID: "checking", CategoryID: category, CreatedAt: h.now}
			switch kind := h.random.IntN(8); {
			case i == 0:
				bill.Cadence = domain.CadenceMonthly
			case kind == 0:
				bill.Autopay = true
				h.seen["collected"]++
			case kind == 1:
				bill.Autopost = true
				h.seen["books itself"]++
			case kind == 2:
				bill.AccountID = "card"
				h.seen["on a card"]++
			case kind == 3:
				bill.AccountID, bill.Amount.Currency = "euros", "EUR"
				h.seen["in euros"]++
			}
			h.bills = append(h.bills, bill)
			if err := kernel.Put(tx, kernel.Recurring, bill); err != nil {
				return err
			}
		}
		return nil
	})
	_, err = h.h.Budgets.SetFlexAmount(t.Context(), budgets.FlexAmount{Day: in2026(time.September, 1), Amount: h.own(900_00), ForGood: true})
	h.must(err)
	for _, b := range h.bills {
		h.story += fmt.Sprintf("\n%s of %v is due on %s, %s, from %s, collected %v, books itself %v", b.Label, b.Amount, day(b.NextDue), b.Cadence, b.AccountID, b.Autopay, b.Autopost)
	}
	return h
}

func (h *billHome) must(err error) {
	h.t.Helper()
	if err != nil {
		h.t.Fatalf("seed %d, on %s%s: %v", h.seed, day(h.now), h.story, err)
	}
}

func (h *billHome) fail(format string, args ...any) {
	h.t.Helper()
	h.t.Errorf("seed %d, on %s%s\n%s", h.seed, day(h.now), h.story, fmt.Sprintf(format, args...))
}

func (h *billHome) do(plan func(*kernel.Tx) error) kernel.Receipt {
	h.t.Helper()
	receipt, err := h.h.Kernel.Do(h.t.Context(), kernel.Command{Name: "test.change", Needs: kernel.EditRecords, Plan: plan})
	h.must(err)
	return receipt
}

func (h *billHome) dump() []byte {
	h.t.Helper()
	all, err := dumpStorage(h.t.Context(), h.app, false)
	h.must(err)
	return all.raw
}

func (h *billHome) run(steps int) {
	for h.made < steps && !h.t.Failed() {
		h.now = h.now.AddDate(0, 0, h.random.IntN(13))
		_, err := h.h.Recurring.Match(h.t.Context()) // the app does both by itself when a day begins
		h.must(err)
		_, err = h.h.Recurring.PostDue(h.t.Context())
		h.must(err)
		before := h.dump()
		receipt := h.step()
		h.made++
		after := h.dump()
		h.check()
		if h.t.Failed() || bytes.Equal(before, after) {
			continue
		}
		back, err := h.h.Kernel.Undo(h.t.Context(), receipt)
		h.must(err)
		if !bytes.Equal(before, h.dump()) {
			h.fail("Undo leaves other records")
		}
		if h.random.IntN(6) == 0 {
			h.story += ", undone"
			h.check()
			continue
		}
		_, err = h.h.Kernel.Undo(h.t.Context(), back)
		h.must(err)
		if !bytes.Equal(after, h.dump()) {
			h.fail("Redo leaves other records")
		}
	}
}

// step does something with one bill, by what it asks for at the moment.
func (h *billHome) step() kernel.Receipt {
	h.t.Helper()
	ctx, today, bill := h.t.Context(), h.now.Truncate(24*time.Hour), h.bills[h.random.IntN(len(h.bills))]
	now, err := kernel.Query(ctx, h.h.Kernel, func(r kernel.Reader) (domain.Recurring, error) { return kernel.Require(r, kernel.Recurring, bill.ID) })
	h.must(err)
	bill.Amount = now.Amount
	did := func(what, format string, args ...any) {
		h.seen[what]++
		h.story += fmt.Sprintf("\n%s: ", day(h.now)) + fmt.Sprintf(format, args...)
	}
	asked := slices.DeleteFunc(h.asked(today.AddDate(0, 0, -60), today.AddDate(0, 0, 30)), func(d recurring.Due) bool { return d.ItemID != bill.ID || d.State == dues.Entered })
	switch kind := h.random.IntN(19); {
	case kind < 7 && len(asked) > 0:
		due := asked[h.random.IntN(min(2, len(asked)))]
		schedule := due.Day
		if !due.MovedFrom.IsZero() {
			schedule = due.MovedFrom
		}
		switch kind {
		case 0:
			on := today.AddDate(0, 0, max(0, h.random.IntN(16)-8))
			did("Pay", "%s of %s booked on Bills for %s", bill.ID, day(schedule), day(on))
			paid, err := h.h.Recurring.Pay(ctx, recurring.Payment{ID: bill.ID, Due: schedule, On: on})
			h.must(err)
			return paid.Receipt
		case 1:
			did("MarkPaid", "%s of %s marked", bill.ID, day(schedule))
			receipt, err := h.h.Recurring.MarkPaid(ctx, "recurring:"+bill.ID, schedule)
			h.must(err)
			return receipt
		case 2:
			did("Skip", "%s of %s skipped", bill.ID, day(schedule))
			receipt, err := h.h.Recurring.Skip(ctx, bill.ID, schedule)
			h.must(err)
			return receipt
		}
		if !due.Day.After(today) { // entered with the day it was due on
			did("on its day", "%s paid for %s on its day", bill.ID, day(due.Day))
			return h.pay(bill, bill.Amount.Amount, due.Day)
		}
	case kind == 7 && len(h.paid) > 0:
		i := h.random.IntN(len(h.paid))
		id := h.paid[i]
		did("deleted", "payment %s deleted", id)
		return h.do(func(tx *kernel.Tx) error {
			_, err := kernel.Delete(tx, kernel.Transactions, id)
			return err
		})
	case kind == 8 && len(h.paid) > 0:
		id, off := h.paid[h.random.IntN(len(h.paid))], h.random.IntN(15)-7
		did("corrected", "payment %s was %d days later", id, off)
		return h.do(func(tx *kernel.Tx) error {
			t, ok, err := kernel.Get(tx, kernel.Transactions, id)
			if err != nil || !ok {
				return err
			}
			t.Date = t.Date.AddDate(0, 0, off)
			return kernel.Put(tx, kernel.Transactions, t)
		})
	case kind == 9:
		did("two at once", "%s paid twice today", bill.ID)
		return h.pay(bill, bill.Amount.Amount, today, today)
	case kind == 10:
		did("a part", "a part of %s paid today", bill.ID)
		return h.pay(bill, bill.Amount.Amount/3/100*100, today)
	case kind == 16:
		detail, err := h.h.Recurring.Item(ctx, bill.ID)
		h.must(err)
		if m := detail.Movable; m != nil && m.To.After(m.From) {
			to := m.From.AddDate(0, 0, h.random.IntN(1+int(m.To.Sub(m.From).Hours()/24)))
			did("moved", "%s of %s moved to %s", bill.ID, day(m.Due), day(to))
			receipt, err := h.h.Recurring.Move(ctx, bill.ID, m.Due, to)
			h.must(err)
			return receipt
		}
	case kind == 17:
		form, err := h.h.Recurring.Form(ctx, bill.ID)
		h.must(err)
		form.Amount.Amount = form.Amount.Amount * int64(80+h.random.IntN(60)) / 100
		did("another amount", "%s asks for %v from now on", bill.ID, form.Amount)
		receipt, err := h.h.Recurring.Edit(ctx, form)
		h.must(err)
		return receipt
	case kind == 11:
		on := today.AddDate(0, 0, 1+h.random.IntN(20))
		did("a day to come", "%s entered for %s", bill.ID, day(on))
		return h.pay(bill, bill.Amount.Amount, on)
	}
	on := today
	if h.random.IntN(3) == 0 {
		on = today.AddDate(0, 0, -h.random.IntN(12))
	}
	what := "early"
	if len(asked) > 0 && asked[0].Day.Before(on) {
		what = "late"
	}
	did(what, "%s paid on %s", bill.ID, day(on))
	return h.pay(bill, bill.Amount.Amount, on)
}

// pay enters payments with the name of a bill.
func (h *billHome) pay(bill domain.Recurring, amount int64, days ...time.Time) kernel.Receipt {
	h.t.Helper()
	return h.do(func(tx *kernel.Tx) error {
		for i, on := range days {
			id := fmt.Sprintf("p%02d-%d", h.made, i)
			h.paid = append(h.paid, id)
			if err := kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: id, AccountID: bill.AccountID, CategoryID: bill.CategoryID, Desc: bill.Label, Payee: bill.Label, Date: on, Amount: money.New(amount, bill.Amount.Currency)}); err != nil {
				return err
			}
		}
		return nil
	})
}

// listed are all due dates of some days on Bills, and what is entered for later.
func (h *billHome) listed(from, to time.Time) []recurring.Due {
	h.t.Helper()
	page, err := h.h.Recurring.Page(h.t.Context(), recurring.View{From: from, To: to, SkipReview: true})
	h.must(err)
	return page.Agenda.Dues
}

// asked are those that are still to be paid.
func (h *billHome) asked(from, to time.Time) []recurring.Due {
	h.t.Helper()
	var out []recurring.Due
	for _, d := range h.listed(from, to) {
		switch d.State {
		case dues.Open, dues.Overdue, dues.Waiting, dues.Entered:
			out = append(out, d)
		}
	}
	return out
}

// check holds the pages against Bills, with every method.
func (h *billHome) check() {
	h.t.Helper()
	today := h.now.Truncate(24 * time.Hour)
	if err := checkIntegrity(h.t.Context(), h.h.Kernel, today); err != nil {
		h.fail("%v", err)
	}
	h.nothingUnused()
	h.home(today)
	for _, method := range allMethods {
		receipt, err := h.h.Budgets.SetMethod(h.t.Context(), method)
		h.must(err)
		h.budgets(today, method)
		_, err = h.h.Kernel.Undo(h.t.Context(), receipt)
		h.must(err)
	}
}

// nothingUnused looks for payments once more: the app has found what there is when they were entered.
func (h *billHome) nothingUnused() {
	h.t.Helper()
	before, known := h.dump(), h.links()
	_, err := h.h.Recurring.Match(h.t.Context())
	h.must(err)
	if !bytes.Equal(before, h.dump()) {
		h.fail("a payment lay unused: known were\n%v, and another look finds\n%v", known, h.links())
	}
}

// links says which payment pays which due date.
func (h *billHome) links() []string {
	h.t.Helper()
	out, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) ([]string, error) {
		links, err := kernel.List(r, kernel.TxnLinks)
		var out []string
		for _, link := range links {
			out = append(out, link.RecurringID+" "+day(link.OccurrenceDate)+": "+link.Primary())
		}
		return out, err
	})
	h.must(err)
	return out
}

// forBill has the bill that each payment is for, by the id of the payment.
func (h *billHome) forBill() map[string]string {
	h.t.Helper()
	out, err := kernel.Query(h.t.Context(), h.h.Kernel, func(r kernel.Reader) (map[string]string, error) {
		out := map[string]string{}
		links, err := kernel.List(r, kernel.TxnLinks)
		if err != nil {
			return nil, err
		}
		for _, link := range links {
			out[link.Primary()] = link.RecurringID
		}
		all, err := kernel.List(r, kernel.Transactions)
		for _, t := range all {
			if t.Source == domain.TxnSourceRecurring {
				out[t.ID] = t.Desc
			}
		}
		return out, err
	})
	h.must(err)
	return out
}

// home holds Home and Planning against Bills.
func (h *billHome) home(today time.Time) {
	h.t.Helper()
	ctx := h.t.Context()
	bills, err := h.h.Recurring.Page(ctx, recurring.View{SkipReview: true})
	h.must(err)
	last := time.Date(today.Year(), today.Month()+1, 0, 0, 0, 0, 0, time.UTC)
	forBill := h.forBill()
	var line []string
	open := int64(0)
	for _, d := range bills.Forecast.Events {
		h.seen[string(d.State)]++
		line = append(line, fmt.Sprint(d.ItemID, " ", day(d.Day), " ", d.State == dues.Overdue, " ", *d.Value))
		if !d.Day.After(last) && (d.State != dues.Entered || forBill[d.TransactionID] != "") { // what is entered for no bill can still be moved
			open -= d.Value.Amount
		}
	}
	if len(line) == 0 {
		h.seen["nothing open"]++
	}
	home, err := h.h.Dashboard.Page(ctx, dashboard.View{})
	h.must(err)
	if got := home.Spendable.Late.Amount.Amount + home.Spendable.Bills.Amount.Amount; got != open {
		h.fail("Home takes %v off, and Bills asks for %v: %v", h.own(got), h.own(open), line)
	}
	cash, err := h.h.Planning.Cash(ctx, 30)
	h.must(err)
	var moves []string
	for _, m := range cash.Moves {
		moves = append(moves, fmt.Sprint(m.ItemID, " ", day(m.Day), " ", m.Overdue, " ", m.Amount))
	}
	slices.Sort(line)
	slices.Sort(moves)
	if !slices.Equal(line, moves) {
		h.fail("Planning counts\n%v, and Bills\n%v", moves, line)
	}
	free, err := h.h.Planning.Purchase(ctx, planning.PurchaseTry{})
	h.must(err)
	if free.Free.Amount != home.Spendable.Left.Amount {
		h.fail("Planning has %v to spend, and Home %v", free.Free.Amount, home.Spendable.Left.Amount)
	}
}

// budgets holds what Budgets keeps back for bills against Bills, for this month and the next one.
func (h *billHome) budgets(today time.Time, method budgets.Method) {
	h.t.Helper()
	forBill := h.forBill()
	for ahead := range time.Month(2) {
		from := time.Date(today.Year(), today.Month()+ahead, 1, 0, 0, 0, 0, time.UTC)
		to := from.AddDate(0, 1, -1)
		category := map[string]string{}
		for _, b := range h.bills {
			category[b.ID] = b.CategoryID
		}
		want, days := map[string]int64{}, map[string][]string{}
		for _, d := range h.asked(from, to) {
			id := d.ItemID
			if d.State == dues.Entered {
				id = forBill[d.TransactionID]
			}
			c := category[id]
			if c == "" {
				continue
			}
			want[c] -= d.Value.Amount
			days[c] = append(days[c], fmt.Sprint(d.ItemID, " ", day(d.Day), " ", d.State, " ", d.Amount))
		}
		page, err := h.h.Budgets.Page(h.t.Context(), budgets.View{From: from, To: to})
		h.must(err)
		for _, l := range page.Budgets {
			c := l.ID[len("b-"):]
			if l.BillsDue.Amount.Amount != want[c] || l.Free != money.New(l.Left.Amount-l.PaidByTransfer.Amount-want[c], h.main) {
				h.fail("%s, %s: Budgets holds %v back for %+v and has %v free of %v, and Bills asks for %v", method, from.Month(), l.BillsDue.Amount, l.Bills, l.Free, l.Left, days[c])
			}
		}
		if page.Pool == nil {
			continue
		}
		for _, f := range page.Pool.Fixed {
			if f.Done != (want[f.CategoryID] == 0) && f.Expected.IsPositive() {
				h.fail("%s: Flex says %s is done: %v, and Bills asks for %v", from.Month(), f.CategoryID, f.Done, days[f.CategoryID])
			}
			expected, entered := int64(0), false
			var all []string
			for _, d := range h.listed(from, to) {
				entered = entered || d.State == dues.Entered || d.PaidOn.After(today) // it stands on the day of the payment
				if category[d.ItemID] == f.CategoryID && d.State != dues.Skipped {
					expected -= d.Value.Amount
					all = append(all, fmt.Sprint(d.ItemID, " ", day(d.Day), " ", d.State, " ", d.Amount))
				}
			}
			if !entered && f.Expected.Amount != expected {
				h.fail("%s: Flex expects %v for %s, and Bills lists %v", from.Month(), f.Expected, f.CategoryID, all)
			}
		}
	}
}
