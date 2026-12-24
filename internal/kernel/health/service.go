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
		page := Page{Today: dateutil.DayStart(now), CanEdit: s.k.Allows(kernel.EditRecords)}
		h, err := read(r, now)
		if err != nil {
			return page, err
		}
		if page.Empty = h.empty; page.Empty {
			return page, nil
		}
		h.judge(&page)
		h.explain(&page)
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
	})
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
	// now are the figures of today, and missing the currencies left out of each of them.
	now     healthscore.Measures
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
	h.now = h.on(h.today, false)
	return h, nil
}

// on works out the figures of a day. closed says that it is the last of a month that is over.
func (h *household) on(day time.Time, closed bool) healthscore.Measures {
	m := healthscore.MeasureOn(h.records, day, closed)
	if h.unread != nil {
		m.Budgets = healthscore.Measure{Why: healthscore.Unread, Err: h.unread}
	}
	return m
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
	book, err := dues.Read(r, now)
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
