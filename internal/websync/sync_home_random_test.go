// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// random does one random thing on a device.
func (r *homeRun) random(rng *rand.Rand, dev int) {
	r.n++
	id := fmt.Sprintf("n%d", r.n)
	money1 := pickOne(rng, []struct{ acc, cur string }{{"chk", "USD"}, {"chk", "USD"}, {"eur", "EUR"}, {"jpy", "JPY"}, {"kwd", "KWD"}, {"spare", "USD"}})
	amount := int64(1+rng.IntN(60)) * 7_31
	cat := pickOne(rng, []string{"c0", "c1", "c1", "c2", "c3", "c4"})
	day := r.first.AddDate(0, 0, r.day+rng.IntN(8)-5)
	var mine, ofLoans []string
	for _, x := range r.devs[dev].data().Transactions {
		switch {
		case strings.HasPrefix(x.ID, "loan-"):
		case x.AccountID == "loan" || x.AccountID == "eloan":
			ofLoans = append(ofLoans, x.ID)
		case x.TransferAccountID == "":
			mine = append(mine, x.ID)
		}
	}
	slices.Sort(mine)
	n := rng.IntN(48)
	if r.does != nil {
		n = pickOne(rng, r.does)
	}
	if n >= 5 && n < 10 && n != 7 && slices.Equal(r.does, homeLoans) {
		if mine = ofLoans; len(mine) == 0 {
			return
		}
		slices.Sort(mine)
	}
	switch {
	case n < 5:
		r.on(dev, fmt.Sprintf("%s: buy %d %s of %s from %s on %s", id, amount, money1.cur, cat, money1.acc, day.Format("01-02")), homeBuy(id, money1.acc, money1.cur, cat, amount, day))
	case n < 7:
		of := pickOne(rng, mine)
		r.on(dev, fmt.Sprintf("edit %s to cost %d", of, amount), homeEdit(of, func(d *transactions.Draft) { d.Amount = homeAmount(amount, d.Amount.Currency) }))
	case n < 8:
		of := pickOne(rng, mine)
		r.on(dev, "edit "+of+" to be for "+cat, homeEdit(of, func(d *transactions.Draft) { d.CategoryID = cat }))
	case n < 10:
		of := pickOne(rng, mine)
		r.on(dev, "remove "+of, homeRemove(of))
	case n < 12:
		from, to := pickOne(rng, []string{"chk", "sav"}), pickOne(rng, []string{"eur", "jpy", "spare", "bill"})
		r.on(dev, fmt.Sprintf("%s: move %d from %s to %s", id, amount, from, to), homeMove(id, from, "USD", to, amount, nil, day))
	case n < 14:
		r.on(dev, fmt.Sprintf("%s: pay %d to the loan on %s", id, amount, day.Format("01-02")), homeMove(id, "chk", "USD", "loan", amount, nil, day))
	case n < 15:
		r.on(dev, fmt.Sprintf("%s: pay %d to the euro loan on %s", id, amount, day.Format("01-02")), homeMove(id, "eur", "EUR", "eloan", amount, nil, day))
	case n < 18:
		bill := pickOne(rng, []string{"r0", "r1", "r2", "r3", "rl"})
		var due time.Time
		for _, b := range r.devs[dev].data().Recurring {
			if b.ID == bill {
				due = b.NextDue
			}
		}
		r.on(dev, fmt.Sprintf("pay bill %s due %s", bill, due.Format("01-02")), homePay(bill, due, money.Money{}, time.Time{}))
	case n < 20:
		b, to := fmt.Sprintf("bc%d", rng.IntN(4)), int64(1+rng.IntN(9))*50_00
		r.on(dev, fmt.Sprintf("budget %s is %d", b, to), homeBudget(b, homeToday, func(d *budgets.Draft) { d.Amount = money.New(to, "USD") }))
	case n < 21:
		b, p := fmt.Sprintf("bc%d", rng.IntN(4)), pickOne(rng, []budgets.Period{budgets.Weekly, budgets.Monthly, budgets.Quarterly})
		r.on(dev, fmt.Sprintf("budget %s is %s", b, p), homeBudget(b, homeToday, func(d *budgets.Draft) { d.Period = p }))
	case n < 23:
		goal := pickOne(rng, []struct{ id, acc, cur string }{{"f0", "sav", "USD"}, {"f1", "sav", "USD"}, {"f2", "eur", "EUR"}, {"f3", "sav", "USD"}})
		r.on(dev, fmt.Sprintf("%s: set %d aside for %s", id, amount, goal.id), homeAside(id, goal.id, goal.acc, goal.cur, amount))
	case n < 24:
		r.on(dev, id+": take 10 out of f0", homeOut(id, "f0", "sav", "USD", 10_00))
	case n < 25:
		from, into := pickOne(rng, []string{"c3", "c4", "c5"}), pickOne(rng, []string{"c0", "c1", "c6"})
		r.on(dev, "merge "+from+" into "+into, homeMerge(from, into))
	case n < 26:
		who := pickOne(rng, []string{"p1", "p2"})
		of := pickOne(rng, mine)
		r.on(dev, "edit "+of+" to be of "+who, homeEdit(of, func(d *transactions.Draft) { d.MemberIDs = []string{who} }))
	case n < 27:
		who := pickOne(rng, []string{"p1", "p2"})
		r.on(dev, "remove person "+who, func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Household.RemovePerson(ctx, who, "owner")
		})
	case n < 28:
		g := pickOne(rng, []string{"f0", "f1", "f2"})
		r.on(dev, "delete goal "+g, func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			out, err := h.Goals.Remove(ctx, g)
			return out.Receipt, err
		})
	case n < 31:
		of := pickOne(rng, mine)
		r.on(dev, fmt.Sprintf("%s: %d comes back for %s", id, amount, of), homeBack(id, of, amount, day))
	case n < 33:
		var back []string
		for _, x := range r.devs[dev].data().Transactions {
			if x.IsMoneyBack() {
				back = append(back, x.ID)
			}
		}
		if len(back) == 0 {
			return
		}
		of, refund := pickOne(rng, mine), pickOne(rng, back)
		r.on(dev, fmt.Sprintf("link money back %s to %s", refund, of), homeLink(of, refund))
	case n < 35:
		of, second := pickOne(rng, mine), pickOne(rng, []string{"c1", "c2", "c5"})
		r.on(dev, fmt.Sprintf("split %s: 3.33 to %s", of, second), homeSplit(of, second))
	case n < 37:
		from, to := fmt.Sprintf("bc%d", rng.IntN(4)), fmt.Sprintf("bc%d", rng.IntN(4))
		r.on(dev, fmt.Sprintf("move 25 from %s to %s", from, to), homeCover(from, to, 25_00))
	case n < 38:
		ids := []string{pickOne(rng, mine), pickOne(rng, mine), pickOne(rng, mine)}
		r.on(dev, fmt.Sprintf("bulk %v to %s", ids, cat), func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			refs, err := h.Transactions.Refs(ctx, slices.Compact(slices.Sorted(slices.Values(ids))))
			if err != nil {
				return kernel.Receipt{}, err
			}
			return h.Transactions.Change(ctx, transactions.Change{Transactions: refs, CategoryID: &cat, AddTags: []string{"t" + id}})
		})
	case n < 39:
		r.on(dev, "remove account spare", func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Accounts.Remove(ctx, "spare")
		})
	case n < 40:
		b := fmt.Sprintf("bc%d", rng.IntN(6))
		r.on(dev, "remove budget "+b, func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			f, err := h.Budgets.Form(ctx, b, h.Kernel.Now())
			if err != nil {
				return kernel.Receipt{}, err
			}
			return h.Budgets.Remove(ctx, b, f.Stamp)
		})
	case n < 41:
		bill := pickOne(rng, []string{"r1", "r2", "r3"})
		r.on(dev, fmt.Sprintf("bill %s costs %d", bill, amount), func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			f, err := h.Recurring.Form(ctx, bill)
			if err != nil {
				return kernel.Receipt{}, err
			}
			f.Amount = money.New(-amount, f.Amount.Currency)
			return h.Recurring.Edit(ctx, f)
		})
	case n < 42:
		bill := pickOne(rng, []string{"r2", "r3"})
		r.on(dev, "remove bill "+bill, func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			return h.Recurring.Remove(ctx, bill)
		})
	case n < 43:
		who := pickOne(rng, []string{"p1", "p2"})
		r.on(dev, "goal f0 is of "+who, func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
			g, err := h.Goals.Goal(ctx, "f0")
			if err != nil {
				return kernel.Receipt{}, err
			}
			g.Form.OwnerID = who
			return h.Goals.Edit(ctx, goals.Edit(g.Form))
		})
	case n < 46 && len(r.older) > 0:
		of := pickOne(rng, r.older)
		for _, s := range r.steps {
			if s.what == "undo on Activity "+of.what {
				return // a second one puts it back
			}
		}
		r.on(dev, "undo on Activity "+of.what, r.activity(of.entry))
	default:
		for _, s := range slices.Backward(r.steps) {
			if s.dev == dev && s.undoes < 0 && s.entry != "routine" {
				r.undo(dev, s.at)
				return
			}
		}
	}
}

// TestDevicesOfAHouseholdAreLikeOne lets devices do random things apart and compares every meeting with one device that
// did it all. Each seed has other days, and takes the ways below in turn. SYNC_HOME_FROM and SYNC_HOME_SEEDS choose the
// seeds, SYNC_HOME_WAY one way. SYNC_HOME_TRACE=1 tells each step, and SYNC_HOME_SKIP=2,5 leaves some out.
func TestDevicesOfAHouseholdAreLikeOne(t *testing.T) {
	seeds, from := envIntOr("SYNC_HOME_SEEDS", len(homeWays)), envIntOr("SYNC_HOME_FROM", 0)
	for seed := from; seed < from+seeds; seed++ {
		way := homeWays[seed%len(homeWays)]
		if only := envIntOr("SYNC_HOME_WAY", -1); only >= 0 {
			way = homeWays[only]
		}
		t.Run(fmt.Sprintf("%s-%d", way.name, seed), func(t *testing.T) {
			t.Parallel()
			r2WithTimeout(t, 90*time.Second, func(ctx context.Context) { homeSeed(t, ctx, way, seed) })
		})
	}
}

// homeWay is what a random household is about.
type homeWay struct {
	name            string
	devices         int
	rounds, work    int   // meetings, and what each device does before one
	does            []int // of homeRun.random, or everything
	clocks, choices bool  // clocks that are hours apart, and "mine" and "theirs" next to "Combine both"
	breaks          bool  // the line breaks, and the app is closed there
}

var (
	homeGoals = []int{0, 1, 5, 7, 8, 21, 22, 23, 24, 27, 28, 29, 30, 31, 32, 33, 34, 15, 44, 47}
	homeLoans = []int{5, 6, 8, 9, 12, 12, 13, 13, 14, 15, 16, 17, 44, 45, 46, 47}
	homeNames = []int{0, 5, 18, 20, 21, 24, 25, 26, 27, 34, 35, 36, 37, 38, 39, 40, 41, 42, 44, 47}
	homeWays  = []homeWay{
		{name: "all", devices: 2, rounds: 2, work: 3},
		{name: "goals", devices: 2, rounds: 2, work: 3, does: homeGoals, choices: true},
		{name: "loans", devices: 2, rounds: 2, work: 3, does: homeLoans, choices: true},
		{name: "goals of three", devices: 3, rounds: 2, work: 3, does: homeGoals, clocks: true, choices: true},
		{name: "names", devices: 2, rounds: 2, work: 2, does: homeNames, choices: true, breaks: true},
		{name: "loans of three", devices: 3, rounds: 2, work: 3, does: homeLoans, clocks: true},
		{name: "all clocks", devices: 2, rounds: 2, work: 4, clocks: true},
		{name: "goals often", devices: 2, rounds: 3, work: 3, does: homeGoals},
	}
)

func homeSeed(t *testing.T, ctx context.Context, way homeWay, seed int) {
	rng := rand.New(rand.NewPCG(uint64(seed), 606))
	first := time.Date(2026, time.Month(1+rng.IntN(12)), 1+rng.IntN(28), 0, 0, 0, 0, time.UTC)
	skew, hour := make([]time.Duration, way.devices), 12*time.Hour
	if way.clocks {
		hour = time.Duration(rng.IntN(24)) * time.Hour
		for i := range skew {
			skew[i] = time.Duration(rng.IntN(29)-14) * time.Hour
		}
	}
	r := homeNewAt(t, ctx, fmt.Sprintf("home-%d", seed), first, hour, homeHouse(t, first), skew...)
	r.does, r.again = way.does, true
	if way.choices {
		r.choose = func() settings.Resolution {
			return pickOne(rng, []settings.Resolution{settings.ResolveCombine, settings.ResolveHere, settings.ResolveServer})
		}
	}
	if way.breaks {
		r.breaks = rand.New(rand.NewPCG(uint64(seed), 607))
	}
	for range way.rounds {
		for range way.devices * way.work {
			r.random(rng, rng.IntN(way.devices))
		}
		r.day += rng.IntN(4)
		if rng.IntN(3) > 0 {
			for i := range way.devices {
				r.open(i)
			}
		}
		asked := r.meet(rng.Perm(way.devices)...)
		r.missing, r.unlike = nil, ""
		diff := r.asOne()
		if len(diff) > 0 && r.unlike != "" {
			t.Logf("not compared, %s", r.unlike)
			return
		}
		if len(r.missing) > 0 && len(r.drops) == 0 {
			diff = append(diff, fmt.Sprintf("gone without a word: %v", r.missing))
		}
		if len(diff) > 0 {
			t.Fatalf("asked %v %v\n%s    %s", asked, r.drops, r.story(), strings.Join(diff[:min(len(diff), 12)], "\n    "))
		}
		r.mark()
		r.drops = nil
	}
}
