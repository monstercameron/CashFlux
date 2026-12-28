// SPDX-License-Identifier: MIT

package accounts

import (
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/counted"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

// refunds are the pairs of a purchase and the money back for it, with their entries in all accounts.
type refunds struct {
	links []domain.TxnLink
	rows  []domain.Transaction
	today time.Time
}

// readRefunds reads the linked refunds of the household. Without a debt to report on it reads nothing.
func readRefunds(r kernel.Reader, today time.Time, needed bool) (refunds, error) {
	out := refunds{today: today}
	if !needed {
		return out, nil
	}
	links, err := kernel.List(r, kernel.TxnLinks)
	if err != nil {
		return out, err
	}
	seen := map[string]bool{}
	for _, link := range links {
		if link.Kind != domain.TxnLinkRefundPair {
			continue
		}
		out.links = append(out.links, link)
		for _, id := range link.TxnIDs {
			if seen[id] {
				continue
			}
			seen[id] = true
			row, found, err := kernel.Get(r, kernel.Transactions, id)
			if err != nil {
				return out, err
			}
			if found {
				out.rows = append(out.rows, row)
			}
		}
	}
	return out, nil
}

// elsewhere returns the entries outside these rows that count for something else when the rows change:
// the other sides of their refunds, and what is linked to those.
func (back refunds) elsewhere(rows []domain.Transaction) []domain.Transaction {
	if len(back.links) == 0 {
		return nil
	}
	own := make(map[string]bool, len(rows))
	for _, row := range rows {
		own[row.ID] = true
	}
	touched := map[string]bool{}
	of := func(id string) bool { return own[id] || touched[id] }
	for grew := true; grew; {
		grew = false
		for _, link := range back.links {
			if !slices.ContainsFunc(link.TxnIDs, of) {
				continue
			}
			for _, id := range link.TxnIDs {
				if !of(id) {
					touched[id], grew = true, true
				}
			}
		}
	}
	var out []domain.Transaction
	for _, row := range back.rows {
		if touched[row.ID] {
			out = append(out, row)
		}
	}
	return out
}

// corrected leaves out the links that the conversion of was into now ends, as transactions.unlink does.
func (back refunds) corrected(was, now, others []domain.Transaction) refunds {
	byID, turned := make(map[string]domain.Transaction), map[string]bool{}
	for _, row := range others {
		byID[row.ID] = row
	}
	for i, row := range now {
		byID[row.ID], turned[row.ID] = row, domain.CorrectsSign(was[i], row)
	}
	back.links = slices.DeleteFunc(slices.Clone(back.links), func(link domain.TxnLink) bool {
		return len(link.TxnIDs) == 2 && (turned[link.TxnIDs[0]] || turned[link.TxnIDs[1]]) && !txnlinks.RefundHolds(byID[link.TxnIDs[0]], byID[link.TxnIDs[1]])
	})
	return back
}

// changedMonths counts the rows that differ, and compares the months whose spending or income they
// change. A month whose sums are too large to compare is left out.
func (back refunds) changedMonths(was, now []domain.Transaction, base string) (entries int, months []DebtRepairMonth) {
	for i, row := range now {
		if row.Amount != was[i].Amount {
			entries++
		}
	}
	if entries == 0 {
		return 0, nil
	}
	others := back.elsewhere(now)
	before := back.monthsOf(slices.Concat(was, others), base)
	after := back.corrected(was, now, others).monthsOf(slices.Concat(now, others), base)
	for month, a := range after {
		b := before[month]
		if a.tooLarge || b.tooLarge || a == b {
			continue
		}
		months = append(months, DebtRepairMonth{Month: month, EarnedBefore: money.New(b.earned, base), EarnedAfter: money.New(a.earned, base),
			SpentBefore: money.New(b.spent, base), SpentAfter: money.New(a.spent, base)})
	}
	slices.SortFunc(months, func(a, b DebtRepairMonth) int { return a.Month.Compare(b.Month) })
	return entries, months
}

// countedMonth is what one month counts, in the smallest unit of the currency.
type countedMonth struct {
	earned, spent int64
	tooLarge      bool
}

// monthsOf adds up what the rows count for by month. An entry in another currency came after the
// conversion, or there would have been none, so it is left out.
func (back refunds) monthsOf(rows []domain.Transaction, base string) map[time.Time]countedMonth {
	counter := counted.NewAsOf(rows, back.links, currency.Rates{Base: base}, back.today)
	out := map[time.Time]countedMonth{}
	for _, row := range rows {
		if !strings.EqualFold(row.Amount.Currency, base) {
			continue
		}
		month := dateutil.MonthStart(row.Date)
		sum := out[month]
		entry, err := counter.Count(row)
		if err == nil {
			switch entry.Kind {
			case counted.Income:
				sum.earned, err = money.Add(sum.earned, entry.Own.Amount)
			case counted.Spent:
				sum.spent, err = money.Sub(sum.spent, entry.Own.Amount)
			}
		}
		sum.tooLarge = sum.tooLarge || err != nil
		out[month] = sum
	}
	return out
}
