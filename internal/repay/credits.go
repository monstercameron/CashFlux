// SPDX-License-Identifier: MIT

package repay

import (
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/payeealias"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// Credit is money that came in on a debt, in minor units of the debt, and nothing says whether it was
// a payment.
type Credit struct {
	ID     string
	Day    time.Time
	Amount int64
	// Name is who it came from, or what somebody wrote about it.
	Name string
}

// purchases are what was bought on a debt, by who it was bought from.
type purchases map[string][]move

// bought reads them. Money that was moved is no purchase, nor is a correction of the balance.
func bought(account domain.Account, rows []domain.Transaction) purchases {
	out := purchases{}
	convention := reconcile.ConventionFor(account)
	names := map[string]string{} // most shops come back many times
	for i := range rows {
		row := &rows[i]
		if row.AccountID != account.ID || row.IsTransfer() || corrects(*row) {
			continue
		}
		in := reconcile.Stated(row.Amount.Amount, convention)
		if in >= 0 {
			continue
		}
		text := name(*row)
		from, known := names[text]
		if !known {
			from = plain(text)
			names[text] = from
		}
		if from != "" {
			out[from] = append(out[from], move{day: dateutil.CalendarDayUTC(row.Date), in: in})
		}
	}
	return out
}

// refunds reports whether a credit gives back money from somebody the debt had bought from. A refund
// is never more than what was bought and never comes first. Without that, a payment under the name of
// the lender would be taken for a refund of the interest under the same name.
func (p purchases) refunds(row domain.Transaction, m move) bool {
	for _, buy := range p[payee(row)] {
		if !buy.day.After(m.day) && buy.in+m.in <= 0 {
			return true
		}
	}
	return false
}

// name is who an entry is with, or what somebody wrote about it.
func name(row domain.Transaction) string {
	if payee := strings.TrimSpace(row.Payee); payee != "" {
		return payee
	}
	return strings.TrimSpace(row.Desc)
}

// payee is the name without what a bank adds to it, to compare it with others.
func payee(row domain.Transaction) string {
	return plain(name(row))
}

func plain(name string) string { return strings.ToLower(payeealias.Normalize(name)) }

// Refunds returns the ids of the entries that somebody linked to a purchase as its refund.
func Refunds(links []domain.TxnLink) map[string]bool {
	out := map[string]bool{}
	for _, link := range links {
		if link.Kind == domain.TxnLinkRefundPair && len(link.TxnIDs) == 2 {
			out[link.TxnIDs[1]] = true
		}
	}
	return out
}

// corrects reports whether an entry only makes a balance match a statement.
func corrects(row domain.Transaction) bool {
	return row.IsBalanceCheckpoint() || strings.HasPrefix(row.ID, reconcile.AdjustmentPrefix)
}
