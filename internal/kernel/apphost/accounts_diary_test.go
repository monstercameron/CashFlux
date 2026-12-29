// SPDX-License-Identifier: MIT

package apphost

import (
	"fmt"
	"math/big"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/prefs"
)

// A diary is what somebody would write down about the ninety days to come: which bill is due when, what comes in, what
// is entered for a later day, and what the app was told to move by itself. The course of an account, its lowest day, the
// first day short, and what can leave it are worked out from the diary alone.
type diary struct {
	balance  map[string]int64
	items    []diaryItem
	flows    []diaryFlow
	entered  []diaryLine
	change   int64 // what rounding up the bills that were booked this month comes to, and shopped the same of the purchases
	shopped  int64
	rounding bool
	reserved map[string]int64
	decided  []diaryLine // Account gives, To gets
}

type diaryItem struct {
	Name, Account, To, Currency string
	Amount                      int64
	Every                       domain.RecurringCadence
	First                       time.Time
	Itself                      bool
}

// diaryFlow is a transfer that a workflow makes. Without a cadence it makes one with every bill.
type diaryFlow struct {
	From, To string
	Amount   int64
	Every    domain.RecurringCadence
	First    time.Time
}

type diaryLine struct {
	Day         time.Time
	Account, To string
	Amount      int64
	Apart       bool // a bill of the card that other payments on it leave as it is
}

// days lists the days of a rhythm. A month that is too short has it on its last day.
func days(first time.Time, every domain.RecurringCadence, until time.Time) []time.Time {
	var out []time.Time
	for i := 0; ; i++ {
		var day time.Time
		switch every {
		case domain.CadenceWeekly:
			day = first.AddDate(0, 0, 7*i)
		case domain.CadenceBiweekly:
			day = first.AddDate(0, 0, 14*i)
		case domain.CadenceQuarterly:
			day = monthsOn(first, 3*i)
		default:
			day = monthsOn(first, i)
		}
		if day.After(until) {
			return out
		}
		out = append(out, day)
	}
}

func monthsOn(first time.Time, n int) time.Time {
	last := time.Date(first.Year(), first.Month()+time.Month(n)+1, 0, 0, 0, 0, 0, time.UTC)
	return time.Date(last.Year(), last.Month(), min(first.Day(), last.Day()), 0, 0, 0, 0, time.UTC)
}

type diaryHousehold struct {
	*books
	rnd   *rand.Rand
	d     diary
	seen  map[string]int
	rates table
	money map[string]string // the currency of each account
}

func (h *diaryHousehold) today() time.Time {
	y, m, d := h.now.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func (h *diaryHousehold) swap(amount int64, from, to string) int64 {
	rate, _ := h.rates.between(from, to)
	return halfAway(new(big.Rat).Mul(big.NewRat(amount, 1), rate))
}

// lines are all that is known to move accounts from today up to a day.
func (h *diaryHousehold) lines(until time.Time) []diaryLine {
	today, bills, out := h.today(), []diaryLine(nil), []diaryLine(nil)
	asked := []diaryLine(nil) // bills that somebody pays by hand and that pay a card
	for _, item := range h.d.items {
		late := false
		for _, day := range days(item.First, item.Every, until) {
			line := diaryLine{Day: day, Account: item.Account, To: item.To, Amount: h.swap(item.Amount, item.Currency, h.money[item.Account]), Apart: item.Every == domain.CadenceQuarterly}
			switch {
			case item.Itself && !day.After(today), day.Before(today) && (late || item.Amount > 0):
				continue // it is booked, or counts once, or did not come
			case day.Before(today):
				late = true
				h.seen["late"]++
				out = append(out, line)
				continue
			}
			if item.Amount < 0 {
				bills = append(bills, line)
			}
			// A bill that comes four times a year is no payment of a card that asks for none itself.
			if item.To != "" && !item.Itself && !line.Apart {
				asked = append(asked, line)
			} else {
				out = append(out, line)
			}
		}
	}
	slices.SortFunc(asked, func(a, b diaryLine) int { return a.Day.Compare(b.Day) })
	for _, flow := range h.d.flows {
		var turns []time.Time
		if flow.Every == "" {
			for _, bill := range bills {
				turns = append(turns, bill.Day)
			}
		} else {
			turns = days(flow.First, flow.Every, until)
		}
		for _, day := range turns {
			if !day.After(today) {
				continue // it is made
			}
			out = append(out, diaryLine{Day: day, Account: flow.From, Amount: -flow.Amount}, diaryLine{Day: day, Account: flow.To, Amount: h.swap(flow.Amount, h.money[flow.From], h.money[flow.To])})
			h.pays(asked, flow, day)
		}
	}
	out = append(out, asked...)
	for _, line := range h.d.entered {
		if line.Day.After(today) && !line.Day.After(until) {
			out = append(out, line)
		}
	}
	if first := monthsOn(today.AddDate(0, 0, 1-today.Day()), 1); h.d.rounding && h.d.change+h.d.shopped > 0 && !first.After(until) {
		out = append(out, diaryLine{Day: first, Account: "chk", Amount: -h.d.change - h.d.shopped}, diaryLine{Day: first, Account: "sav", Amount: h.d.change + h.d.shopped})
		h.seen["change"]++
	}
	return out
}

// pays takes a transfer to the card off the bills of the month that it is for, by day. What is more than those ask for pays
// no later one.
func (h *diaryHousehold) pays(asked []diaryLine, flow diaryFlow, day time.Time) {
	at := slices.IndexFunc(h.d.items, func(item diaryItem) bool { return item.To == flow.To })
	if at < 0 {
		return
	}
	month, left := h.monthPaidOn(h.d.items[at], day), flow.Amount
	for i := range asked {
		if asked[i].To != flow.To || !monthStart(asked[i].Day).Equal(month) || asked[i].Day.Before(day) {
			continue
		}
		paid := min(left, -asked[i].Amount)
		asked[i].Amount, left = asked[i].Amount+paid, left-paid
		h.seen["a workflow pays a bill"]++
	}
}

// monthPaidOn is the month for whose bills a payment on a day is. The days of a month begin with its first bill, or before
// that when five days have passed since the last one of the month before.
func (h *diaryHousehold) monthPaidOn(item diaryItem, day time.Time) time.Time {
	month := monthsOn(monthStart(day), 1)
	begins := func() time.Time {
		first, _ := h.duesIn(item, month)
		_, last := h.duesIn(item, monthsOn(month, -1))
		if over := last.AddDate(0, 0, 6); over.Before(first) {
			return over
		}
		return first
	}
	for day.Before(begins()) {
		month = monthsOn(month, -1)
	}
	return month
}

// duesIn are the first and the last day on which a bill for the card is due in a month. In a month before the bill begins
// that is the last day of its rhythm: nobody saved a day for the card itself.
func (h *diaryHousehold) duesIn(item diaryItem, month time.Time) (first, last time.Time) {
	until := monthsOn(month, 1).AddDate(0, 0, -1)
	in := slices.DeleteFunc(days(item.First, item.Every, until), func(day time.Time) bool { return day.Before(month) })
	if len(in) > 0 {
		return in[0], in[len(in)-1]
	}
	last = item.First
	for n := 1; last.After(until); n++ {
		switch item.Every {
		case domain.CadenceWeekly:
			last = item.First.AddDate(0, 0, -7*n)
		case domain.CadenceBiweekly:
			last = item.First.AddDate(0, 0, -14*n)
		default:
			last = monthsOn(item.First, -n)
		}
	}
	return last, last
}

func monthStart(day time.Time) time.Time { return day.AddDate(0, 0, 1-day.Day()) }

// course is what an account holds at the end of each day.
func (h *diaryHousehold) course(id string) []int64 {
	until := h.today().AddDate(0, 0, 90)
	out := make([]int64, 91)
	all := h.lines(until)
	for i := range out {
		out[i] = h.d.balance[id]
		for _, line := range all {
			if line.Account == id && !line.Day.After(h.today().AddDate(0, 0, i)) {
				out[i] += line.Amount
			}
		}
	}
	return out
}

// leaves is what goes out of an account until the end of this month. toCard is what of it bills take to the card, which
// the decision to pay the card is about, too.
func (h *diaryHousehold) leaves(id string) (dues, decided int64) {
	today := h.today()
	var toCard int64
	for _, line := range h.lines(monthsOn(today.AddDate(0, 0, 1-today.Day()), 1).AddDate(0, 0, -1)) {
		if line.Account == id && line.Amount < 0 {
			dues -= line.Amount
			if line.To == "visa" && !line.Apart {
				toCard -= line.Amount
			}
		}
	}
	for _, line := range h.d.decided {
		if line.Account != id {
			continue
		}
		if line.To == "visa" && !line.Apart {
			decided += max(0, line.Amount-toCard)
		} else {
			decided += line.Amount
		}
	}
	return dues, decided
}

func (h *diaryHousehold) settle() {
	h.rate("EUR", []string{"1.0837", "1.25", "0.913"}[h.rnd.IntN(3)])
	h.rates, h.money = h.table(), map[string]string{"chk": "USD", "sav": "USD", "nest": "USD", "eur": "EUR", "euronest": "EUR", "visa": "USD", "amex": "USD"}
	h.d = diary{balance: map[string]int64{"chk": 1 + h.rnd.Int64N(900_000), "sav": h.rnd.Int64N(500_000), "nest": 100_00, "eur": 1 + h.rnd.Int64N(500_000), "euronest": 50_00, "visa": -9_000_000, "amex": -400_000}, reserved: map[string]int64{}}
	for _, id := range []string{"chk", "sav", "nest", "eur", "euronest", "visa", "amex"} {
		kind := domain.TypeSavings
		switch {
		case id == "chk":
			kind = domain.TypeChecking
		case h.d.balance[id] < 0:
			kind = domain.TypeCreditCard
		}
		h.account(id, id, kind, h.money[id], h.d.balance[id])
	}
	form, err := h.h.Accounts.Form(h.ctx, "visa")
	h.ok(err)
	form.Edit.APR = new(22.0) // Allocate offers a debt that costs something
	_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
	h.ok(err)
	form, err = h.h.Accounts.Form(h.ctx, "amex")
	h.ok(err)
	form.Edit.MinPayment, form.Edit.DueDay = dollars(60_00), 1+h.rnd.IntN(28) // it is owed, but nobody knows from which account
	_, err = h.h.Accounts.Edit(h.ctx, form.Edit)
	h.ok(err)
}

func (h *diaryHousehold) cadence() domain.RecurringCadence {
	return []domain.RecurringCadence{domain.CadenceWeekly, domain.CadenceBiweekly, domain.CadenceMonthly, domain.CadenceMonthly, domain.CadenceQuarterly}[h.rnd.IntN(5)]
}

func (h *diaryHousehold) item(name, account, to string, itself bool, amount int64, code string) {
	category := "c-food"
	if amount > 0 {
		category = "c-pay"
	}
	first := h.today().AddDate(0, 0, h.rnd.IntN(40))
	item := diaryItem{Name: name, Account: account, To: to, Currency: code, Amount: amount, Every: h.cadence(), First: first, Itself: itself}
	_, err := h.h.Recurring.Add(h.ctx, recurring.Draft{ID: name, Name: name, Amount: money.New(amount, code), Cadence: item.Every, NextDue: first, AccountID: account,
		CategoryID: category, PostsItself: itself, PaysAccountID: to, PaysNoDebt: to == "" && amount < 0})
	h.ok(err)
	h.d.items = append(h.d.items, item)
}

func (h *diaryHousehold) flow(name, from, to string, amount int64, withBills, really bool) {
	flow := diaryFlow{From: from, To: to, Amount: amount}
	start := workflows.Start{Kind: workflows.StartBillDue}
	if !withBills {
		flow.Every, flow.First = h.cadence(), h.today().AddDate(0, 0, 1+h.rnd.IntN(40))
		start = workflows.Start{Kind: workflows.StartScheduled, Every: flow.Every, FirstDay: flow.First}
	}
	draft := workflows.Draft{ID: name, Name: name, On: really || h.rnd.IntN(2) == 0, Start: start,
		Actions: []workflows.Action{{Kind: workflows.ActionTransfer, FromAccountID: from, ToAccountID: to, Amount: new(money.New(amount, h.money[from]))}}}
	if !really && draft.On {
		draft.Formula = "net_worth < -90000000"
	}
	_, err := h.h.Workflows.Add(h.ctx, draft)
	h.ok(err)
	if really {
		h.d.flows = append(h.d.flows, flow)
	}
}

// plans is everything that is known to come.
func (h *diaryHousehold) plans() {
	some := func(most int64) int64 { return 1 + h.rnd.Int64N(most) }
	h.item("pay", "chk", "", h.rnd.IntN(2) == 0, some(200_000), "USD")
	h.item("rent", "chk", "", h.rnd.IntN(2) == 0, -10_000-some(150_000), "USD")
	h.item("abroad", "chk", "", false, -20_000-some(30_000), "EUR")
	h.item("euro rent", "eur", "", h.rnd.IntN(2) == 0, -some(60_000), "EUR")
	if h.rnd.IntN(2) == 0 {
		h.flow("save", "chk", "sav", some(20_000), false, true)
	}
	if h.rnd.IntN(3) == 0 {
		h.flow("with bills", "chk", "sav", some(9_000), true, true)
		h.seen["with bills"]++
	}
	if h.rnd.IntN(3) == 0 {
		h.flow("over the sea", "chk", "eur", some(20_000), false, true)
	}
	h.flow("never", "chk", "sav", some(99_000), false, false)
}

func (h *diaryHousehold) purchases() {
	h.d.rounding = h.rnd.IntN(2) == 0
	if h.d.rounding {
		h.ok(h.app.Store().SetSettingKV(prefs.StorageKey, fmt.Sprintf(`{"roundUpEnabled":true,"roundUpFromAccountId":"chk","roundUpToAccountId":"sav","roundUpLastPeriod":%q}`, h.today().Format("2006-01"))))
		h.ok(h.app.AfterReversal())
	}
	for i := range 6 {
		day, size := h.today().AddDate(0, 0, h.rnd.IntN(60)-25), 1+h.rnd.Int64N(9_000)
		_, err := h.add(fmt.Sprint("shop", i), "chk", "c-food", dollars(size), false, day)
		h.ok(err)
		if day.After(h.today()) {
			h.d.entered = append(h.d.entered, diaryLine{Day: day, Account: "chk", Amount: -size})
		} else {
			h.d.balance["chk"] -= size
		}
		if day.Year() == h.today().Year() && day.Month() == h.today().Month() {
			h.d.shopped += (100 - size%100) % 100
		}
	}
	for i := range h.rnd.IntN(3) {
		day, size := h.today().AddDate(0, 0, 1+h.rnd.IntN(80)), 1+h.rnd.Int64N(40_000)
		gets := h.swap(size, "USD", "EUR")
		_, err := h.h.Accounts.Transfer(h.ctx, accounts.Transfer{ID: fmt.Sprint("later", i), FromAccountID: "chk", ToAccountID: "eur", Amount: dollars(size), Day: day})
		h.ok(err)
		h.d.entered = append(h.d.entered, diaryLine{Day: day, Account: "chk", Amount: -size}, diaryLine{Day: day, Account: "eur", Amount: gets})
	}
}

// waits lets days go by while the app does what it was told to, and nobody pays the bills by hand.
func (h *diaryHousehold) waits(n int) {
	for range n {
		h.runDue()
		h.now = h.now.AddDate(0, 0, 1)
	}
	h.runDue()
	h.d.change = h.booked()
	for _, id := range []string{"chk", "sav", "eur", "visa"} {
		h.d.balance[id] = h.balance(id).Amount
	}
}

// booked is the change of the bills that the app booked this month.
func (h *diaryHousehold) booked() (change int64) {
	for _, item := range h.d.items {
		for _, day := range days(item.First, item.Every, h.today()) {
			if item.Itself && item.Account == "chk" && item.To == "" && item.Amount < 0 && day.Month() == h.today().Month() {
				change += (100 + item.Amount%100) % 100
			}
		}
	}
	return change
}

func TestADiaryOfWhatIsToComeAgreesWithThePages(t *testing.T) {
	seen := map[string]int{}
	from, seeds := notebookSeeds()
	for seed := from; seed < from+seeds; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			h := &diaryHousehold{books: newBooks(t), rnd: rand.New(rand.NewPCG(seed, 0xD1A)), seen: seen}
			h.settle()
			h.now = h.now.AddDate(0, 0, h.rnd.IntN(20))
			h.plans()
			h.waits(h.rnd.IntN(25))
			h.purchases()
			card := h.rnd.IntN(3)
			if card > 0 {
				h.item("card bill", "chk", "visa", h.rnd.IntN(3) == 0, -10_000-h.rnd.Int64N(50_000), "USD")
			}
			if card > 1 {
				h.flow("card", "chk", "visa", 1+h.rnd.Int64N(20_000), false, true)
			}
			h.waits(0)
			h.compareCourse()
			h.decides(card < 2)
			h.compareSpare()
			h.sweeps()
		})
	}
	t.Logf("seen: %v", seen)
}

// decides sets money aside for a goal and shares some out on Allocate.
func (h *diaryHousehold) decides(toCard bool) {
	h.goal("trip", "Trip", 1_000_000)
	aside := h.free("chk") / 5
	if aside > 0 {
		_, err := h.h.Goals.SetAside(h.ctx, goals.SetAside{ID: "a1", GoalID: "trip", AccountID: "chk", Amount: new(dollars(aside)), Day: h.today()})
		h.ok(err)
		h.d.reserved["chk"] = aside
		h.seen["reserved"]++
	}
	for _, to := range []string{"nest", "visa"} {
		amount := h.free("chk") / 4
		if amount <= 0 || h.rnd.IntN(2) == 0 || to == "visa" && !toCard {
			continue
		}
		ask := allocation.Ask{Amount: new(dollars(amount)), FromAccountID: "chk", Fixed: map[string]money.Money{"account:" + to: dollars(amount)}}
		plan, err := h.h.Allocation.Plan(h.ctx, ask)
		h.ok(err)
		_, err = h.h.Allocation.Share(h.ctx, allocation.Share{ID: "share" + to, Ask: ask, Stamp: plan.Stamp})
		h.ok(err)
		h.d.decided = append(h.d.decided, diaryLine{Account: "chk", To: to, Amount: amount})
		h.seen["decided "+to]++
	}
}

func (h *diaryHousehold) free(id string) int64 {
	dues, decided := h.leaves(id)
	return max(0, h.d.balance[id]-h.d.reserved[id]-dues-decided)
}

func (h *diaryHousehold) compareCourse() {
	h.t.Helper()
	for _, id := range []string{"chk", "sav", "eur"} {
		want := h.course(id)
		got, err := h.h.Accounts.Details(h.ctx, id, 6)
		h.ok(err)
		if len(got.Ahead) == 0 && slices.Max(want) == slices.Min(want) {
			continue
		}
		if len(got.Ahead) == 90 { // today is the last day of the past
			want = want[1:]
		} else if len(got.Ahead) != 91 {
			h.t.Fatalf("%s has %d days ahead: %+v", id, len(got.Ahead), h.d)
		}
		for i, day := range got.Ahead {
			if day.Amount != money.New(want[i], h.money[id]) {
				h.t.Fatalf("%s on %s is %v on its page and %d in the diary\n%+v", id, day.Day.Format(time.DateOnly), day.Amount, want[i], h.d)
			}
		}
		h.compareLow(id, got)
	}
}

func (h *diaryHousehold) compareLow(id string, got accounts.Details) {
	h.t.Helper()
	want := h.course(id)
	low := slices.Min(want)
	switch {
	case low >= h.d.balance[id]:
		if got.Low != nil {
			h.t.Fatalf("%s has the low day %+v, and never goes below today", id, got.Low)
		}
	case got.Low == nil || got.Low.Amount.Amount != low || !got.Low.Day.Equal(h.today().AddDate(0, 0, slices.Index(want, low))):
		h.t.Fatalf("%s has the low day %+v, want %d on day %d\n%+v", id, got.Low, low, slices.Index(want, low), h.d)
	default:
		h.seen["low"]++
	}
	short := slices.IndexFunc(want[:31], func(v int64) bool { return v < 0 })
	at := slices.IndexFunc(got.Concerns, func(c accounts.Concern) bool { return c.Kind == accounts.WillRunShort })
	switch {
	case h.d.balance[id] < 0 || short < 0:
		if at >= 0 {
			h.t.Fatalf("%s is said to run short: %+v\n%v", id, got.Concerns[at], want[:31])
		}
	case at < 0 || got.Concerns[at].Amount.Amount != -want[short] || !got.Concerns[at].Day.Equal(h.today().AddDate(0, 0, short)):
		h.t.Fatalf("%s runs short on day %d by %d, and its page says %+v", id, short, -want[short], got.Concerns)
	default:
		h.seen["short"]++
	}
}

// compareSpare looks at what is free on Allocate and at what a rule that keeps an amount moves.
func (h *diaryHousehold) compareSpare() {
	h.t.Helper()
	sources, err := h.h.Allocation.Sources(h.ctx, "")
	h.ok(err)
	for _, source := range sources {
		if want := h.free(source.AccountID); source.Free.Amount != want {
			h.t.Fatalf("%v is free in %s on Allocate, and %d in the diary\n%+v", source.Free, source.AccountID, want, h.d)
		}
		h.seen["source"]++
	}
}

func (h *diaryHousehold) sweeps() {
	h.t.Helper()
	for _, rule := range [][2]string{{"chk", "nest"}, {"eur", "euronest"}} {
		id := rule[0]
		keep := h.rnd.Int64N(1 + max(0, h.d.balance[id])/3)
		_, err := h.h.Accounts.AddSweepRule(h.ctx, accounts.SweepDraft{ID: "keep " + id, FromAccountID: id, ToAccountID: rule[1], Keep: money.New(keep, h.money[id])})
		h.ok(err)
		dues, decided := h.leaves(id)
		stays := max(0, dues+decided, h.d.balance[id]-slices.Min(h.course(id))+decided)
		want := max(0, h.d.balance[id]-keep-h.d.reserved[id]-stays)
		now, err := h.h.Accounts.Sweeps(h.ctx)
		h.ok(err)
		at := slices.IndexFunc(now.Suggestions, func(s accounts.SweepSuggestion) bool { return s.FromAccountID == id })
		if want == 0 {
			if at >= 0 {
				h.t.Fatalf("%+v is suggested, and nothing is free\n%+v", now.Suggestions[at], h.d)
			}
			continue
		}
		if at < 0 {
			h.t.Fatalf("nothing is suggested, and %d is free in %s\n%+v", want, id, h.d)
		}
		got := now.Suggestions[at]
		if got.Amount.Amount != want || got.Coming.Amount != stays || got.Reserved.Amount != h.d.reserved[id] || got.Balance.Amount != h.d.balance[id] || got.Keep.Amount != keep {
			h.t.Fatalf("%+v, want %d with %d to stay\n%+v", got, want, stays, h.d)
		}
		h.seen["swept"]++
		_, err = h.h.Accounts.ApproveSweep(h.ctx, got, "Spare")
		h.ok(err)
		h.d.balance[id] -= want
		page, err := h.h.Accounts.Details(h.ctx, id, 6)
		h.ok(err)
		if low := slices.Min(h.course(id)); low < keep+h.d.reserved[id]+decided || page.Low != nil && page.Low.Amount.Amount != low {
			h.t.Fatalf("after moving %d out of %s it goes down to %d (%+v), and %d has to stay", want, id, low, page.Low, keep+h.d.reserved[id]+decided)
		}
		h.d.balance[rule[1]] += want
	}
	h.compareCourse()
}
