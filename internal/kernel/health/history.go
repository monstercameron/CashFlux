// SPDX-License-Identifier: MIT

package health

import (
	"cmp"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/categorytree"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/healthscore"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	// readings is how many scores History has at most.
	readings = 12
	// usualMonths is how many months what is usual is taken from, and fewestMonths how many it needs.
	usualMonths, fewestMonths = 12, 6
	// noticed is how many units of the base currency a category has to cost more to be worth a line.
	noticed = 20
	// habits is how many of them there are at most.
	habits = 3
)

// remember fills in the scores at the ends of the last months, worked out from the records.
func (h *household) remember(page *Page) {
	month := dateutil.MonthStart(h.today)
	last := month.AddDate(0, 0, -1)
	for _, then := range h.prior {
		result := healthscore.Evaluate(then.Inputs(true))
		if result.Band == healthscore.BandNoData {
			continue
		}
		for _, part := range parts {
			h.add("", part.of(then).Missing)
		}
		page.History = append(page.History, Reading{Day: then.Day, Points: result.Score})
	}
	if page.Score != nil {
		if n := len(page.History); n > 0 && page.History[n-1].Day.Equal(last) {
			change := page.Score.Points - page.History[n-1].Points
			page.Change = Change{Way: way(change), Points: max(change, -change)}
		}
		page.History = append(page.History, Reading{Day: h.today, Points: page.Score.Points})
	}
	if len(page.History) < 2 {
		page.History = nil
	}
}

// lookBack finds the main categories that cost more than usual lately.
func (h *household) lookBack(kept *Kept) error {
	transactions := *h.records.View.Ledger
	first, ok := cashflow.FirstWholeMonth(transactions)
	end := dateutil.MonthStart(h.today)
	start := dateutil.AddMonths(end, -usualMonths)
	if ok && first.After(start) {
		start = first
	}
	var bounds []time.Time
	for month := start; !month.After(end); month = dateutil.AddMonths(month, 1) {
		bounds = append(bounds, month)
	}
	if !ok || len(bounds)-1 < fewestMonths {
		return nil
	}
	counted := []domain.Transaction(transactions)
	for i := range transactions {
		d := transactions[i].Date
		if d.Before(start) || !d.Before(end) {
			continue
		}
		if !h.rates.Has(transactions[i].Amount.Currency) {
			var missing []string
			counted, missing = ledger.ConvertibleBetween(transactions, h.rates, start, end)
			h.add(KeptFactor, missing)
			break
		}
	}
	spent, err := ledger.CategorySpendSeries(counted, bounds, h.rates)
	if err != nil {
		return err
	}
	flows := h.now.Typical.Flows
	for _, main := range categorytree.Build(h.records.View.Categories) {
		habit := Habit{CategoryID: main.Category.ID, Name: main.Category.Name, From: flows[0].From, To: flows[len(flows)-1].To}
		months := make([]int64, len(bounds)-1)
		if err := addUp(months, main, spent); err != nil {
			return err
		}
		recent, usual, err := compare(months, len(flows))
		if err != nil {
			return err
		}
		threshold, err := money.Mul(noticed, h.rates.TwoDecimals.Whole(h.rates.Base))
		if err != nil {
			return err
		}
		diff, err := money.Sub(recent, usual)
		if err != nil {
			return err
		}
		if habit.Recent, habit.Usual = money.New(recent, h.rates.Base), money.New(usual, h.rates.Base); diff >= threshold {
			kept.Higher = append(kept.Higher, habit)
		}
	}
	slices.SortStableFunc(kept.Higher, func(a, b Habit) int {
		diffA, errA := money.Sub(a.Recent.Amount, a.Usual.Amount)
		diffB, errB := money.Sub(b.Recent.Amount, b.Usual.Amount)
		if errA != nil || errB != nil {
			return cmp.Compare(b.Recent.Amount, a.Recent.Amount)
		}
		return cmp.Compare(diffB, diffA)
	})
	kept.Higher = kept.Higher[:min(len(kept.Higher), habits)]
	return nil
}

// addUp adds what was spent in a category and in those below it to each month.
func addUp(months []int64, node categorytree.Node, spent map[string][]int64) error {
	for i, amount := range spent[node.Category.ID] {
		var err error
		if months[i], err = money.Add(months[i], amount); err != nil {
			return err
		}
	}
	for _, child := range node.Children {
		if err := addUp(months, child, spent); err != nil {
			return err
		}
	}
	return nil
}

// compare returns the average of the last few months and the median of all, none of them below zero.
func compare(months []int64, last int) (recent, usual int64, err error) {
	for _, amount := range months[len(months)-last:] {
		if recent, err = money.Add(recent, amount); err != nil {
			return 0, 0, err
		}
	}
	if recent, err = money.MulDiv(recent, 1, int64(last), money.RoundHalfAwayFromZero); err != nil {
		return 0, 0, err
	}
	sorted := slices.Sorted(slices.Values(months))
	low, high := sorted[(len(sorted)-1)/2], sorted[len(sorted)/2]
	span, err := money.Sub(high, low)
	if err != nil {
		return 0, 0, err
	}
	half, err := money.MulDiv(span, 1, 2, money.RoundHalfAwayFromZero)
	if err != nil {
		return 0, 0, err
	}
	usual, err = money.Add(low, half)
	return recent, usual, err
}

// rateOf returns the yearly rate of a card, unless nobody entered one that can be a rate.
func rateOf(account domain.Account) (rate money.Rate, ok bool) {
	percent, entered := account.RateAPR()
	if !entered {
		return rate, false
	}
	rate, err := money.Percent(percent)
	return rate, err == nil && rate.Sign() >= 0
}
