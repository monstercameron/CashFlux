// SPDX-License-Identifier: MIT

package health

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/cashflow"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/healthscore"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the health area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) Page(ctx context.Context) (Page, error) {
	now := s.k.Now()
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		page, err := cachedPage(r, now, func() (Page, error) {
			return buildPage(r, now)
		})
		if err != nil {
			return page, err
		}
		page.CanEdit = s.k.Allows(kernel.EditRecords)
		return page, nil
	})
}

func buildPage(r kernel.Reader, now time.Time) (Page, error) {
	page := Page{Today: dateutil.DayStart(now)}
	h, err := read(r, now)
	if err != nil {
		return page, err
	}
	if page.Empty = h.empty; page.Empty {
		return page, nil
	}
	h.judge(&page)
	if err := h.explain(&page); err != nil {
		return page, err
	}
	if page.Kept != nil {
		if err := h.lookBack(page.Kept); err != nil {
			return page, err
		}
		if err := h.bills(r, now, page.Kept); err != nil {
			return page, err
		}
		page.Factors[slices.IndexFunc(page.Factors, isKept)].Missing = h.missing[KeptFactor]
	}
	h.remember(&page)
	page.Shocks, page.Basis = h.shocks()
	for _, codes := range h.missing {
		page.Missing = append(page.Missing, codes...)
	}
	slices.Sort(page.Missing)
	page.Missing = slices.Compact(page.Missing)
	return page, nil
}

// household is what the page is worked out from.
type household struct {
	today   time.Time
	rates   currency.Rates
	records healthscore.Records
	// inUse are the accounts that are not archived, and empty means that there are none.
	inUse []domain.Account
	empty bool
	// unread is why the budgets could not be read.
	unread error
	// now are the figures of today, prior those of the preceding month ends, and missing the currencies left out of each of them.
	now     healthscore.Measures
	prior   []healthscore.Measures
	missing map[FactorKind][]string
}

func read(r kernel.Reader, now time.Time) (*household, error) {
	h := &household{today: dateutil.DayStart(now), missing: map[FactorKind][]string{}}
	var err error
	if h.records.Accounts, err = kernel.List(r, kernel.Accounts); err != nil {
		return nil, err
	}
	for _, account := range h.records.Accounts {
		if !account.Archived {
			h.inUse = append(h.inUse, account)
		}
	}
	if h.empty = len(h.inUse) == 0; h.empty {
		return h, nil
	}
	if h.records.View, err = kernelread.Budgets(r, now); err != nil {
		return nil, err
	}
	h.rates = h.records.View.Rates
	h.records.Budgets, h.unread = kernel.List(r, kernel.Budgets)
	// Index enough history for the 12-month sparkline plus a prior-period/quarterly margin.
	h.records.PrepareIndex(dateutil.AddMonths(dateutil.MonthStart(h.today), -(readings + 6)))
	month := dateutil.MonthStart(h.today)
	points := make([]healthscore.DayPoint, 0, readings)
	for back := readings - 2; back >= 0; back-- {
		points = append(points, healthscore.DayPoint{Day: dateutil.AddMonths(month, -back).AddDate(0, 0, -1), Closed: true})
	}
	points = append(points, healthscore.DayPoint{Day: h.today})
	all := healthscore.MeasureSeries(h.records, points)
	if h.unread != nil {
		for i := range all {
			all[i].Budgets = healthscore.Measure{Why: healthscore.Unread, Err: h.unread}
		}
	}
	h.prior, h.now = all[:len(all)-1], all[len(all)-1]
	return h, nil
}

// ready returns the day after the first whole month, while that is what a score waits for.
func (h *household) ready() time.Time {
	if h.now.Typical.Known() || h.now.Kept.Err != nil {
		return time.Time{}
	}
	first, ok := cashflow.FirstWholeMonth(h.records.View.Transactions)
	if !ok {
		return time.Time{}
	}
	return dateutil.AddMonths(first, 1)
}

// bills adds what the repeating payments cost.
func (h *household) bills(r kernel.Reader, now time.Time, kept *Kept) error {
	debts, err := kernelread.ReadDebtsShared(r, now, h.records.Accounts, h.records.View.Transactions, h.records.View.Recurring)
	if err != nil {
		return err
	}
	book, err := dues.ReadFromDebts(r, now, debts)
	if err != nil {
		return err
	}
	_, out, err := book.Regular()
	if err != nil {
		return err
	}
	kept.Bills = out.Month
	h.add(KeptFactor, kept.Bills.Missing)
	return nil
}

// add names more currencies that a factor leaves out.
func (h *household) add(kind FactorKind, codes []string) {
	all := slices.Concat(h.missing[kind], codes)
	slices.Sort(all)
	h.missing[kind] = slices.Compact(all)
}
