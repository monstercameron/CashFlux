// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/quantity"
)

// oldPrice is after how many days a price is old.
const oldPrice = 30

// books are the records behind everything the area says.
type books struct {
	r          kernel.Reader
	now, today time.Time
	rates      currency.Rates
	unread     []string // the currencies with a rate that cannot be read
	windows    freshness.Windows
	// accounts are the investment accounts in use, by name. allAccounts holds every account,
	// including archived ones, so past sales and income stay visible after an account is archived.
	accounts    []domain.Account
	allAccounts []domain.Account
	balances    map[string]money.Money
	// held are their holdings by name, each with its exact numbers.
	held         []held
	transactions []domain.Transaction
	// sales are those of all accounts, and names and currencies are of all accounts too, because a
	// sale outlives the use of its account.
	sales      []domain.RealizedSale
	categories []domain.Category
	names      map[string]string
	currencies map[string]string
}

// held is a holding with its exact numbers.
type held struct {
	domain.Holding
	holdings.Position
	account domain.Account
	// unclear says that nobody knows in which currency its amounts are. They are left out of the
	// position then, so nothing can be worked out from them by mistake, and it must not be saved.
	unclear bool
	// wrong says that its numbers cannot be right, such as fewer shares than none. They are left out of the
	// position as well.
	wrong bool
	// expired says that it is an option whose last day is over. Its price stays in the record, and
	// counts for nothing.
	expired bool
	// value and gain are nil when they are not known.
	value, gain *money.Money
}

func readBooks(r kernel.Reader, now time.Time) (*books, error) {
	return readBooksOpts(r, now, true)
}

func readBooksForPrices(r kernel.Reader, now time.Time) (*books, error) {
	return readBooksOpts(r, now, false)
}

func readBooksOpts(r kernel.Reader, now time.Time, full bool) (*books, error) {
	settings, err := kernel.Settings(r)
	if err != nil {
		return nil, err
	}
	b := &books{
		r: r, now: now, today: dateutil.CalendarDayUTC(now),
		rates: kernelread.Rates(settings), unread: settings.Unreadable(), windows: kernelread.FreshnessWindows(settings),
		names: map[string]string{}, currencies: map[string]string{},
	}
	all, err := kernel.List(r, kernel.Accounts)
	if err != nil {
		return nil, err
	}
	b.allAccounts = all
	for _, account := range all {
		b.names[account.ID], b.currencies[account.ID] = account.Name, account.Currency
		if invested(account) {
			b.accounts = append(b.accounts, account)
		}
	}
	slices.SortFunc(b.accounts, func(x, y domain.Account) int {
		return cmp.Or(compareNames(x.Name, y.Name), cmp.Compare(x.ID, y.ID))
	})
	if full {
		if b.transactions, err = kernel.List(r, kernel.Transactions); err != nil {
			return nil, err
		}
		if b.sales, err = kernel.List(r, kernel.RealizedSales); err != nil {
			return nil, err
		}
		if b.categories, err = kernel.List(r, kernel.Categories); err != nil {
			return nil, err
		}
	}
	return b, b.readHoldings()
}

func (b *books) categoryName(id string) string {
	for _, c := range b.categories {
		if c.ID == id {
			return c.Name
		}
	}
	return ""
}

func (b *books) incomeCategory(id string) bool {
	if id == "" {
		return false
	}
	return slices.ContainsFunc(b.categories, func(c domain.Category) bool {
		return c.ID == id && c.Kind == domain.KindIncome
	})
}

func (b *books) incomeCategories() []Choice {
	var out []Choice
	for _, c := range b.categories {
		if c.Kind == domain.KindIncome {
			out = append(out, Choice{ID: c.ID, Name: c.Name})
		}
	}
	slices.SortFunc(out, func(x, y Choice) int {
		return cmp.Or(compareNames(x.Name, y.Name), cmp.Compare(x.ID, y.ID))
	})
	return out
}

func invested(account domain.Account) bool {
	return !account.Archived && accountkind.OfType(account.Type) == accountkind.Invested
}

// readBalances is for the queries that say what accounts are worth. A command changes no balance, so
// one that cannot be worked out does not keep anybody from recording a purchase.
func (b *books) readBalances() error {
	txns := b.transactions
	if txns == nil {
		want := make(map[string]bool, len(b.accounts))
		for _, a := range b.accounts {
			want[a.ID] = true
		}
		if err := kernel.Each(b.r, kernel.Transactions, func(tx domain.Transaction) error {
			if want[tx.AccountID] {
				txns = append(txns, tx)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	var err error
	if b.balances, err = ledger.BalancesThrough(b.accounts, txns, b.today); err == nil {
		return nil
	}
	var problems kernel.Problems
	for _, account := range b.accounts {
		if _, ok := b.balances[account.ID]; !ok {
			problems.Add("accounts", ProblemBalance, account.Name)
		}
	}
	return cmp.Or(problems.Err(), err)
}

func (b *books) readHoldings() error {
	stored, err := kernel.List(b.r, kernel.Holdings)
	if err != nil {
		return err
	}
	for _, holding := range stored {
		account, ok := b.account(holding.AccountID)
		if !ok {
			continue
		}
		h, err := newHeld(holding, account, b.rates.TwoDecimals)
		if err != nil || h.impossible() {
			b.held = append(b.held, h.withoutNumbers())
			continue
		}
		if _, known := holdings.Currency(holding.Currency, holding.Entered, account.Currency, b.rates.First()); !known {
			h.leaveOutAmounts()
		}
		if h.expired = h.Expired(b.today); h.expired {
			h.value, h.gain = nil, nil
		}
		b.held = append(b.held, h)
	}
	slices.SortFunc(b.held, func(x, y held) int {
		return cmp.Or(compareNames(x.title(), y.title()), cmp.Compare(x.ID, y.ID))
	})
	return nil
}

func newHeld(holding domain.Holding, account domain.Account, units currency.Units) (held, error) {
	h := held{Holding: holding, account: account}
	var err error
	if h.Position, err = holdings.Read(holding, account.Currency, units); err != nil {
		return h, err
	}
	if value, ok, err := h.Value(); err != nil {
		return h, fmt.Errorf("holding %s: %w", holding.ID, err)
	} else if ok {
		h.value = &value
	}
	if gain, ok, err := h.Position.Gain(); err != nil {
		return h, fmt.Errorf("holding %s: %w", holding.ID, err)
	} else if ok {
		h.gain = &gain
	}
	return h, nil
}

// impossible reports numbers that no form takes. They can only come from a file that somebody changed, or from a
// fault of an earlier version. One such holding must not keep the page from showing all others.
func (h held) impossible() bool {
	tooMuch := func(amount *money.Money) bool { return amount != nil && amount.ExceedsMax() }
	price := h.Position.Price
	return h.Position.Shares < 0 || price != nil && *price < 0 || tooMuch(h.value) ||
		h.Cost != nil && tooMuch(amountOf(*h.Cost, h.Position.Currency))
}

// withoutNumbers is a holding whose numbers cannot be right. It keeps only its name and its place.
func (h held) withoutNumbers() held {
	return held{
		Holding: h.Holding, account: h.account, wrong: true,
		Position: holdings.Position{Currency: h.Position.Currency, Units: h.Units},
	}
}

func (h *held) leaveOutAmounts() {
	h.unclear, h.value, h.gain, h.Cost, h.Position.Price = true, nil, nil, nil, nil
	for i := range h.Purchases {
		h.Purchases[i].Cost, h.Purchases[i].Known = 0, false
	}
	h.Undated.Cost, h.Undated.Known = 0, false
}

// title is what a list is sorted by.
func (h held) title() string { return cmp.Or(h.Name, h.Ticker) }

func (h held) priced() time.Time { return dayOf(h.PriceAsOf) }

func (b *books) old(h held) bool {
	return h.Position.Price != nil && !h.expired && b.oldDay(h.priced())
}

func (b *books) oldDay(day time.Time) bool {
	return day.IsZero() || dateutil.DaysBetween(day, b.today) > oldPrice
}

func (b *books) account(id string) (domain.Account, bool) {
	for _, account := range b.accounts {
		if account.ID == id {
			return account, true
		}
	}
	return domain.Account{}, false
}

// holding returns a holding of an investment account in use.
func (b *books) holding(id string) (held, error) {
	for _, h := range b.held {
		if h.ID == id {
			return h, nil
		}
	}
	return held{}, notFound(kernel.Holdings, id)
}

// clear returns a holding whose amounts have a currency and can be right, which is what a command needs.
func (b *books) clear(id string) (held, error) {
	h, err := b.holding(id)
	switch {
	case err != nil:
	case h.unclear:
		err = problem("currency", ProblemUnclear)
	case h.wrong:
		err = problem("shares", ProblemWrong, h.title())
	}
	return h, err
}

func notFound[T any](c kernel.Collection[T], id string) error {
	return fmt.Errorf("%w (%s %q)", kernel.ErrNotFound, c.Table(), id)
}

func (b *books) summer() (*kernel.Summer, error) { return kernel.NewSummer(b.r) }

func (b *books) base(amount int64) money.Money { return money.New(amount, b.rates.Base) }

// inBase converts an amount at the rate of today. It is nil without a rate.
func (b *books) inBase(amount *money.Money) (*money.Money, error) {
	if amount == nil || !b.rates.Has(amount.Currency) {
		return nil, nil
	}
	converted, err := b.rates.Convert(*amount, b.rates.Base)
	return &converted, err
}

// inAccount is what a holding is worth in the currency of its account. It is nil without a price or a
// rate.
func (b *books) inAccount(h held) (*money.Money, error) {
	if h.value == nil || h.value.Currency == h.account.Currency {
		return h.value, nil
	}
	if !b.rates.Has(h.value.Currency) || !b.rates.Has(h.account.Currency) {
		return nil, nil
	}
	converted, err := b.rates.Convert(*h.value, h.account.Currency)
	return &converted, err
}

// worthOf adds up what the holdings of an account are worth, in its currency.
func (b *books) worthOf(account domain.Account) (money.Money, error) {
	out, err := b.worth(account, b.heldIn([]domain.Account{account}))
	return out.Amount, err
}

// worth adds up what holdings are worth in the currency of an account, and says what is not in it.
func (b *books) worth(account domain.Account, list []held) (HeldWorth, error) {
	out := HeldWorth{Total: kernel.Total{Amount: money.Zero(account.Currency)}}
	for _, h := range list {
		value, err := b.inAccount(h)
		switch {
		case err != nil:
			return out, err
		case h.value == nil:
			out.NoValue++
			continue
		case value == nil:
			code := h.value.Currency
			if b.rates.Has(code) {
				code = account.Currency
			}
			out.Missing = append(out.Missing, code)
			continue
		}
		if out.Amount, err = out.Amount.Add(*value); err != nil {
			return out, err
		}
	}
	slices.Sort(out.Missing)
	out.Missing = slices.Compact(out.Missing)
	return out, nil
}

// exceeds returns by how much holdings are worth more than the balance of their account, and nil when they
// are not.
func (b *books) exceeds(worth money.Money, account domain.Account) (*money.Money, error) {
	gap, err := worth.Sub(b.balances[account.ID])
	if err != nil || worth.IsZero() || !gap.IsPositive() {
		return nil, err
	}
	return &gap, nil
}

// row describes a holding in a list.
func (b *books) row(h held) (Row, error) {
	out := Row{
		ID: h.ID, Name: h.Name, Ticker: h.Ticker, AccountID: h.account.ID, Account: h.account.Name,
		Shares: Decimal(h.Position.Shares), Price: priceOf(h.Position), Old: b.old(h), Unclear: h.unclear, Wrong: h.wrong, Value: h.value, Gain: h.gain,
		Unit: units[h.SecurityType], Expired: h.expired,
	}
	if !h.unclear {
		out.Currency = h.Position.Currency
	}
	if h.option() {
		out.Expires = dayOf(h.Expires)
	}
	if h.expired {
		out.Price = nil
	}
	if out.Price != nil {
		out.Priced = h.priced()
	}
	if h.Cost != nil {
		out.Cost = amountOf(*h.Cost, h.Position.Currency)
	}
	if out.Gain != nil {
		size, err := out.Gain.AbsChecked()
		if err != nil {
			return out, err
		}
		percent, ok, err := holdings.Share(size.Amount, out.Cost.Amount, 100)
		if err != nil {
			return out, err
		}
		if ok {
			out.Percent = &percent
		}
	}
	return out, nil
}

func (b *books) rows(list []held) ([]Row, error) {
	var out []Row
	for _, h := range list {
		row, err := b.row(h)
		if err != nil {
			return nil, err
		}
		out = append(out, row)
	}
	return out, nil
}

func priceOf(p holdings.Position) *Price {
	if p.Price == nil {
		return nil
	}
	return &Price{Units: Decimal(*p.Price), Currency: p.Currency}
}

func amountOf(amount int64, code string) *money.Money {
	out := money.New(amount, code)
	return &out
}

func decimalOf(value *quantity.Decimal) *Decimal {
	if value == nil {
		return nil
	}
	out := Decimal(*value)
	return &out
}

func dayOf(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return dateutil.CalendarDayUTC(t)
}

func compareNames(a, b string) int { return cmp.Compare(strings.ToLower(a), strings.ToLower(b)) }

// largest compares amounts so that the larger one comes first and an unknown one last.
func largest(a, b *money.Money) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}
	return cmp.Compare(b.Amount, a.Amount)
}
