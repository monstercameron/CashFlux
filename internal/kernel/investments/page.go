// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/freshness"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/ledger"
	"github.com/monstercameron/CashFlux/internal/money"
)

// mostBehind is how many accounts the page names whose holdings are worth more than their balance.
const mostBehind = 3

// scene is what one view of the page is about.
type scene struct {
	*books
	view View
	// shown are its active investment accounts, counted those of them that are part of the totals,
	// and historyAccounts are all accounts matching the view (including archived ones) for past sales.
	shown, counted, historyAccounts []domain.Account
	// held are the holdings of the counted accounts.
	held []held
}

func (b *books) page(view View) (Page, error) {
	out := Page{Today: b.today, Empty: len(b.accounts) == 0 && len(b.sales) == 0}
	shown, historyAccounts, name, err := b.shown(view)
	if err != nil {
		return Page{}, err
	}
	out.Name = name
	if out.Empty {
		return Page{Today: b.today, Empty: true}, nil
	}
	if err := b.readBalances(); err != nil {
		return Page{}, err
	}
	s := b.sceneOf(view, counting(shown))
	s.shown, s.historyAccounts = shown, historyAccounts
	for _, step := range []func(*Page) error{s.lists, s.development, s.opening, s.mix, s.fees, s.soldByYear} {
		if err := kernel.Turn(b.r); err != nil {
			return Page{}, err
		}
		if err := step(&out); err != nil {
			return Page{}, err
		}
	}
	return out, nil
}

func counting(accounts []domain.Account) []domain.Account {
	return slices.DeleteFunc(slices.Clone(accounts), func(a domain.Account) bool { return !accountkind.Counts(a) })
}

// sceneOf is a scene in which the given accounts count, and are the ones shown.
func (b *books) sceneOf(view View, counted []domain.Account) scene {
	return scene{books: b, view: view, shown: counted, counted: counted, held: b.heldIn(counted)}
}

func (b *books) heldIn(accounts []domain.Account) []held {
	in := make(map[string]bool, len(accounts))
	for _, account := range accounts {
		in[account.ID] = true
	}
	return slices.DeleteFunc(slices.Clone(b.held), func(h held) bool { return !in[h.account.ID] })
}

// lists fills in the accounts, their holdings, and what they are worth together.
func (s scene) lists(out *Page) error {
	var err error
	if out.Scopes, err = s.scopes(); err != nil {
		return err
	}
	total, err := s.summer()
	if err != nil {
		return err
	}
	for _, account := range s.shown {
		listed, err := s.listAccount(account)
		if err != nil {
			return err
		}
		if listed.Counted {
			if err := total.Add(listed.Balance); err != nil {
				return err
			}
		}
		out.Accounts = append(out.Accounts, listed)
	}
	out.Total = total.Total()
	slices.SortStableFunc(out.Accounts, func(x, y Account) int {
		return cmp.Or(cmp.Compare(rank(!x.Counted), rank(!y.Counted)), largest(s.comparable(x), s.comparable(y)))
	})
	if out.Behind, err = s.behind(s.shown); err != nil {
		return err
	}
	out.Behind = out.Behind[:min(len(out.Behind), mostBehind)]
	out.Unclear = s.questions(s.historyAccounts)
	for _, h := range s.heldIn(s.shown) {
		if h.wrong {
			out.Wrong = append(out.Wrong, Choice{ID: h.ID, Name: h.title()})
		}
	}
	out.ByGain, err = s.byGain()
	return err
}

// rank puts what is last behind everything else.
func rank(last bool) int {
	if last {
		return 1
	}
	return 0
}

// comparable is a balance in the base currency, nil without a rate.
func (s scene) comparable(a Account) *money.Money {
	if a.Balance.Currency == s.rates.Base {
		return &a.Balance
	}
	return a.InBase
}

func (b *books) listAccount(account domain.Account) (Account, error) {
	out := Account{ID: account.ID, Name: account.Name, Counted: accountkind.Counts(account), Balance: b.balances[account.ID]}
	var err error
	if account.Currency != b.rates.Base {
		if out.InBase, err = b.inBase(&out.Balance); err != nil {
			return out, err
		}
	}
	list := b.heldIn([]domain.Account{account})
	heldWorth, err := b.worth(account, list)
	if err != nil {
		return out, err
	}
	cash, err := out.Balance.Sub(heldWorth.Amount)
	if err != nil {
		return out, err
	}
	if !cash.IsNegative() {
		out.Cash = &cash
		out.CashMissing = heldWorth.Missing
		out.CashNoValue = heldWorth.NoValue
	}
	values := map[string]*money.Money{}
	for _, h := range list {
		if values[h.ID], err = b.inAccount(h); err != nil {
			return out, err
		}
	}
	slices.SortStableFunc(list, func(x, y held) int { return largest(values[x.ID], values[y.ID]) })
	out.Rows, err = b.rows(list)
	return out, err
}

// behind returns the accounts whose holdings are worth more than their balance, the largest gap first.
func (b *books) behind(accounts []domain.Account) ([]Behind, error) {
	var out []Behind
	gaps := map[string]*money.Money{}
	for _, account := range accounts {
		worth, err := b.worthOf(account)
		if err != nil {
			return nil, err
		}
		gap, err := b.exceeds(worth, account)
		if err != nil {
			return nil, err
		}
		if gap == nil {
			continue
		}
		if gaps[account.ID], err = b.inBase(gap); err != nil {
			return nil, err
		}
		out = append(out, Behind{AccountID: account.ID, Account: account.Name, Balance: b.balances[account.ID], Holdings: worth})
	}
	slices.SortStableFunc(out, func(x, y Behind) int { return largest(gaps[x.AccountID], gaps[y.AccountID]) })
	return out, nil
}

// byGain orders the holdings that count by what they gained in the base currency.
func (s scene) byGain() ([]Row, error) {
	list, gains := slices.Clone(s.held), map[string]*money.Money{}
	for _, h := range list {
		var err error
		if gains[h.ID], err = s.inBase(h.gain); err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(list, func(x, y held) int { return largest(gains[x.ID], gains[y.ID]) })
	return s.rows(list)
}

// opening says the first thing.
func (s scene) opening(out *Page) error {
	o := Opening{Worth: out.Total}
	gain, err := s.summer()
	if err != nil {
		return err
	}
	known := 0
	for _, h := range s.held {
		if h.gain == nil {
			o.Unknown++
			continue
		}
		known++
		if err := gain.Add(*h.gain); err != nil {
			return err
		}
	}
	o.Gain = gain.Total()
	switch {
	case len(s.shown) == 0 && s.view.MemberID != "" && s.view.MemberID != Household:
		o.Way = NoneOwned
	case len(s.counted) == 0:
		o.Way = NoneCounted
	case !out.Total.Complete() && len(ledger.Convertible(s.counted, s.rates)) == 0:
		o.Way = NoRates
	case len(s.held) == 0:
		o.Way = NoHoldings
		if o.LastYear, o.Months, err = s.lastYear(); err != nil {
			return err
		}
	case known == 0:
		o.Way = NoCost
	case o.Gain.Amount.IsNegative():
		o.Way = Down
	case o.Gain.Amount.IsPositive():
		o.Way = Up
	default:
		o.Way = Same
	}
	if o.Gain.Amount, err = o.Gain.Amount.AbsChecked(); err != nil {
		return err
	}
	for _, quote := range s.quotes(s.heldIn(s.shown)) {
		o.Prices++
		if quote.Price == nil || quote.Old {
			o.OldPrices++
		}
	}
	for _, account := range s.shown {
		if accountkind.Confirmable(account) && freshness.IsStale(account, s.windows, s.now) {
			o.OldBalances++
		}
	}
	out.Opening = o
	return nil
}

// fees adds up what the funds take each year.
func (s scene) fees(out *Page) error {
	sum, err := s.summer()
	if err != nil {
		return err
	}
	inBase := map[string]*money.Money{}
	for _, h := range s.held {
		if h.expired || h.wrong {
			continue
		}
		if h.Position.Fee == nil {
			if inBase[h.ID], err = s.inBase(h.value); err != nil {
				return err
			}
			out.Fees.Missing = append(out.Fees.Missing, Fee{HoldingID: h.ID, Name: h.title()})
			continue
		}
		fee, ok, err := h.FeeByYear()
		if err != nil {
			return err
		}
		if !ok {
			out.Fees.Unpriced = append(out.Fees.Unpriced, Fee{HoldingID: h.ID, Name: h.title(), Percent: Decimal(*h.Position.Fee)})
			continue
		}
		if err := sum.Add(fee); err != nil {
			return err
		}
		if inBase[h.ID], err = s.inBase(&fee); err != nil {
			return err
		}
		out.Fees.Rows = append(out.Fees.Rows, Fee{HoldingID: h.ID, Name: h.title(), Percent: Decimal(*h.Position.Fee), Yearly: fee})
	}
	for _, list := range [][]Fee{out.Fees.Rows, out.Fees.Missing} {
		slices.SortStableFunc(list, func(x, y Fee) int { return largest(inBase[x.HoldingID], inBase[y.HoldingID]) })
	}
	slices.SortStableFunc(out.Fees.Unpriced, func(x, y Fee) int {
		return cmp.Or(strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)), strings.Compare(x.HoldingID, y.HoldingID))
	})
	out.Fees.Unknown = len(out.Fees.Missing)
	out.Fees.Yearly = sum.Total()
	return nil
}

// soldByYear lists the sales of the accounts in the view, including archived accounts unless a
// single account is chosen.
func (s scene) soldByYear(out *Page) error {
	var list []domain.RealizedSale
	if s.view.AccountID == "" && s.view.GroupID == "" && s.view.MemberID == "" {
		list = slices.Clone(s.sales)
	} else {
		in := make(map[string]bool, len(s.historyAccounts))
		for _, account := range s.historyAccounts {
			in[account.ID] = true
		}
		list = slices.DeleteFunc(slices.Clone(s.sales), func(sale domain.RealizedSale) bool { return !in[sale.AccountID] })
	}
	latestFirst(list)
	for len(list) > 0 {
		year := dayOf(list[0].Date).Year()
		end := slices.IndexFunc(list, func(sale domain.RealizedSale) bool { return dayOf(sale.Date).Year() != year })
		if end < 0 {
			end = len(list)
		}
		sum, err := s.summer()
		if err != nil {
			return err
		}
		part := SaleYear{Year: year}
		for _, sale := range list[:end] {
			sold, err := s.sold(sale)
			if err != nil {
				return err
			}
			if sold.Gain == nil {
				part.Unknown++
			} else if err := sum.Add(*sold.Gain); err != nil {
				return err
			}
			part.Rows = append(part.Rows, sold)
		}
		part.Gain = sum.Total()
		out.Sales = append(out.Sales, part)
		list = list[end:]
	}
	return nil
}

func latestFirst(list []domain.RealizedSale) {
	slices.SortFunc(list, func(x, y domain.RealizedSale) int {
		return cmp.Or(dayOf(y.Date).Compare(dayOf(x.Date)), cmp.Compare(y.ID, x.ID))
	})
}

// sold describes a sale in a list.
func (b *books) sold(sale domain.RealizedSale) (Sold, error) {
	shares, err := sharesOf(sale.Shares)
	wrong := err != nil || shares < 0
	if wrong {
		shares = 0
	}
	code, known := b.currencyOf(sale)
	out := Sold{
		ID: sale.ID, HoldingID: sale.HoldingID, Name: cmp.Or(sale.Name, sale.Ticker),
		AccountID: sale.AccountID, Account: b.names[sale.AccountID], Day: dayOf(sale.Date),
		Shares: shares, Unit: units[b.soldType(sale)], Unclear: !known, Wrong: wrong, Received: money.Zero(code),
	}
	if known {
		out.Received.Amount = sale.ProceedsMinor
	}
	if known && !sale.CostUnknown {
		out.Gain = amountOf(sale.GainMinor, code)
	}
	return out, nil
}

// soldType is the type of what was sold. While there is a holding it is asked, because a type can be
// corrected after a sale.
func (b *books) soldType(sale domain.RealizedSale) domain.SecurityType {
	if i := slices.IndexFunc(b.held, func(h held) bool { return h.ID == sale.HoldingID }); i >= 0 {
		return b.held[i].SecurityType
	}
	if sale.SecurityType == "" && sale.Closed != nil {
		return sale.Closed.SecurityType
	}
	return sale.SecurityType
}

// currencyOf is the currency of a sale, and whether it is known. A sale whose account is gone cannot be
// asked about any more; it counts in the household's currency, as it always did.
func (b *books) currencyOf(sale domain.RealizedSale) (string, bool) {
	first := b.rates.First()
	return holdings.Currency(sale.Currency, sale.Entered, cmp.Or(b.currencies[sale.AccountID], first), first)
}
