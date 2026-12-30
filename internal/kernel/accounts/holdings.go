// SPDX-License-Identifier: MIT

package accounts

import (
	"errors"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/kernelread/goalbook"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/waiting"
)

// holdings are the balances of accounts and what has to stay in them, worked out when asked for.
type holdings struct {
	accounts     map[string]domain.Account
	accountList  []domain.Account
	rates        currency.Rates
	transactions []domain.Transaction
	goals        []domain.Goal
	earmarks     []domain.Earmark
	through      time.Time
	// stored are the balances through that day as they are booked, of the accounts for which they were
	// worked out. One whose balance cannot be worked out is missing.
	stored map[string]money.Money
	// dues is everything that is to come. Not everybody who asks for balances needs it, see readDues.
	dues dues.Book
}

func readHoldings(r kernel.Reader, today time.Time) (holdings, error) {
	h := holdings{accounts: map[string]domain.Account{}, through: dateutil.CalendarDayUTC(today)}
	settings, err := kernel.Settings(r)
	if err != nil {
		return h, err
	}
	h.rates = settings.RatesIn(settings.BaseCurrency)
	if h.accountList, err = kernel.List(r, kernel.Accounts); err != nil {
		return h, err
	}
	for _, account := range h.accountList {
		h.accounts[account.ID] = account
	}
	if h.transactions, err = kernel.List(r, kernel.Transactions); err != nil {
		return h, err
	}
	if h.goals, err = goalbook.All(r, h.through); err != nil {
		return h, err
	}
	earmarks, err := kernel.List(r, kernel.Earmarks)
	if err != nil {
		return h, err
	}
	h.earmarks, err = waiting.Open(earmarks, h.accountList, h.transactions, h.rates, h.through)
	return h, err
}

// readDues is dues.Read for somebody who has the accounts and the transactions already.
func (h holdings) readDues(r kernel.Reader, now time.Time) (dues.Book, error) {
	items, err := kernelread.Recurring(r)
	if err != nil {
		return dues.Book{}, err
	}
	debts, err := kernelread.ReadDebtsShared(r, now, h.accountList, h.transactions, items)
	if err != nil {
		return dues.Book{}, err
	}
	return dues.ReadFromDebts(r, now, debts)
}

// of says what an account holds and what of it has to stay, or why nobody can tell. Books that cannot be read are an
// error, and no reason.
func (h holdings) of(account domain.Account) (dues.Held, *kernel.Problem, error) {
	held, err := h.dues.HeldIn(account, h.goals, h.earmarks)
	var rate *dues.NoRateError
	switch {
	case err == nil:
		return held, nil, nil
	case errors.As(err, &rate):
		return held, &kernel.Problem{Field: "from", Code: ProblemComingRate, Args: []any{account.Name, strings.Join(rate.Missing, ", ")}}, nil
	case errors.Is(err, dues.ErrReserved):
		return held, &kernel.Problem{Field: "from", Code: ProblemReservedUnknown, Args: []any{account.Name}}, nil
	case errors.Is(err, dues.ErrBalance), errors.Is(err, money.ErrOverflow):
		return held, &kernel.Problem{Field: "from", Code: ProblemBalanceUnknown, Args: []any{account.Name}}, nil
	}
	return held, nil, err
}
