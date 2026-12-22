// SPDX-License-Identifier: MIT

package kernelread

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/lookback"
)

// Lookback returns the household's transactions with what each counts for. Every total of what was
// spent, came in or was kept comes from it, so that it is the same on every page.
func Lookback(r kernel.Reader, today time.Time, asked lookback.Asked) (*lookback.Book, error) {
	household, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	var transactions []domain.Transaction
	var links []domain.TxnLink
	for _, load := range []func() error{
		into(r, kernel.Transactions, &transactions),
		into(r, kernel.TxnLinks, &links),
	} {
		if err := load(); err != nil {
			return nil, err
		}
	}
	return lookback.New(transactions, links, Rates(household), today, asked)
}
