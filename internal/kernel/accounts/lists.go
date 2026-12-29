// SPDX-License-Identifier: MIT

package accounts

import (
	"cmp"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/balancesheet"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	// searchFrom is how many accounts it takes before looking one up is quicker than reading.
	searchFrom = 10
	// mostConcerns is how many concerns the page shows.
	mostConcerns = 3
)

func (b *books) page(view View, canEdit bool) (Page, error) {
	seen := func(list []domain.Account) []domain.Account {
		return slices.DeleteFunc(slices.Clone(list), func(a domain.Account) bool { return !a.InViewOf(view.MemberID) })
	}
	inUse, away := seen(b.inUse), seen(b.away)
	page := Page{
		Today: b.today, CanEdit: canEdit, Accounts: len(inUse), CanSearch: len(inUse) >= searchFrom,
		HasGroups: len(b.groups) > 0, By: view.By, PutAway: len(away),
	}
	page.CanTransfer = canEdit && b.canTransfer()
	for _, m := range b.members {
		page.Members = append(page.Members, Owner{ID: m.ID, Name: m.Name})
	}

	concerns, err := b.concerns(inUse)
	if err != nil {
		return Page{}, err
	}
	concerns = withoutNeeded(concerns, len(b.sweeps.Overdrawn) > 0)
	concerns = toldTo(concerns, canEdit)
	page.Concerns = concerns[:min(len(concerns), mostConcerns)]
	if page.Opening, err = b.opening(inUse, concerns, view.MemberID != ""); err != nil {
		return Page{}, err
	}
	if page.Own, page.Owe, err = b.shares(inUse); err != nil {
		return Page{}, err
	}
	if page.By == "" {
		if page.By, err = b.grouping(); err != nil {
			return Page{}, err
		}
	}
	search := strings.ToLower(strings.TrimSpace(view.Search))
	if page.Sides, err = b.sides(page.By, found(b.rows(inUse, concerns), search), search != ""); err != nil {
		return Page{}, err
	}
	if view.Archived || search != "" {
		page.Archived = found(b.rows(away, nil), search)
	}
	return page, nil
}

// withoutNeeded leaves out spare money that is needed: that of an account which will run short itself, and all of it
// while another one is overdrawn. Nobody is asked to put it elsewhere then.
func withoutNeeded(concerns []Concern, overdrawn bool) []Concern {
	short := map[string]bool{}
	for _, c := range concerns {
		short[c.AccountID] = short[c.AccountID] || c.Kind == WillRunShort
	}
	return slices.DeleteFunc(concerns, func(c Concern) bool { return c.Kind == Spare && (overdrawn || short[c.AccountID]) })
}

// found leaves the rows that have the text in their name or bank. It is in small letters, and empty for all of them.
func found(rows []Row, text string) []Row {
	return slices.DeleteFunc(rows, func(row Row) bool {
		return !strings.Contains(strings.ToLower(row.Name), text) && !strings.Contains(strings.ToLower(row.Bank), text)
	})
}

// rows describes accounts with how their balances came about, see bySize.
func (b *books) rows(list []domain.Account, concerns []Concern) []Row {
	pasts := b.pasts(list)
	out := make([]Row, 0, len(list))
	for _, account := range list {
		row := b.row(account, concerns)
		if row.Amount != nil {
			row.Past = pasts[account.ID]
		}
		out = append(out, row)
	}
	b.bySize(out)
	return out
}

// plainRows are the accounts in use without what takes long to work out: their pasts and concerns.
func (b *books) plainRows() []Row {
	out := make([]Row, 0, len(b.inUse))
	for _, account := range b.inUse {
		out = append(out, b.row(account, nil))
	}
	b.bySize(out)
	return out
}

// row describes an account without its past.
func (b *books) row(account domain.Account, concerns []Concern) Row {
	row := Row{
		AccountID: account.ID, Name: account.Name, Type: account.Type, Kind: accountkind.Of(account, b.today), Bank: b.bank(account),
		Owner: b.owner(account), LeftOut: !account.Archived && !accountkind.Counts(account), Checked: b.checked(account), Old: !account.Archived && b.old(account),
	}
	if amount, ok := b.stated(account); ok {
		row.Amount = &amount
		row.InFavor = account.IsLiability() && amount.IsPositive()
		if converted, ok := b.inBase(amount); ok && amount.Currency != b.rates.Base {
			row.InBase = &converted
		}
	}
	for _, c := range concerns {
		if c.AccountID == account.ID && c.Kind.NeedsMoney() {
			row.Worst = c.Kind
			break
		}
	}
	return row
}

// bySize puts the largest amount first and those that cannot be compared last.
func (b *books) bySize(rows []Row) {
	slices.SortStableFunc(rows, func(x, y Row) int {
		if x.Amount == nil || y.Amount == nil {
			return rank(x.Amount == nil) - rank(y.Amount == nil)
		}
		return b.rates.HighestFirst(*x.Amount, *y.Amount)
	})
}

// sides puts rows into the lists of the page.
func (b *books) sides(by Grouping, rows []Row, searching bool) ([]Side, error) {
	switch by {
	case ByBank:
		return b.oneSide(b.byBank(rows), searching)
	case ByGroup:
		return b.oneSide(b.byOwnGroup(rows), searching)
	}
	var own, owe []Row
	for _, row := range rows {
		var stated int64
		if row.Amount != nil {
			stated = row.Amount.Amount
		}
		if owned, _ := balancesheet.SideOf(b.accounts[row.AccountID], stated); owned {
			own = append(own, row)
			continue
		}
		debtRow, err := owed(row)
		if err != nil {
			return nil, err
		}
		owe = append(owe, debtRow)
	}
	// What is owed is above zero by now, so what is owed most comes first, as it does on the other side.
	b.bySize(owe)
	var out []Side
	for _, side := range []struct {
		kind SideKind
		rows []Row
	}{{YouOwn, own}, {YouOwe, owe}} {
		if len(side.rows) == 0 {
			continue
		}
		built, err := b.side(side.kind, byKind(side.kind, side.rows), searching)
		if err != nil {
			return nil, err
		}
		out = append(out, built)
	}
	return out, nil
}

// owed turns the amounts of a debt around, so that money owed is positive.
func owed(row Row) (Row, error) {
	if row.Amount != nil {
		amount, err := row.Amount.NegChecked()
		if err != nil {
			return Row{}, err
		}
		row.Amount = &amount
	}
	if row.InBase != nil {
		amount, err := row.InBase.NegChecked()
		if err != nil {
			return Row{}, err
		}
		row.InBase = &amount
	}
	past := slices.Clone(row.Past)
	for i := range past {
		amount, err := past[i].Amount.NegChecked()
		if err != nil {
			return Row{}, err
		}
		past[i].Amount = amount
	}
	row.Past = past
	return row, nil
}

func (b *books) oneSide(groups []Group, searching bool) ([]Side, error) {
	if len(groups) == 0 {
		return nil, nil
	}
	side, err := b.side(Everything, groups, searching)
	return []Side{side}, err
}

// side adds up its groups and says which are folded.
func (b *books) side(kind SideKind, groups []Group, searching bool) (Side, error) {
	out := Side{Kind: kind, Groups: groups}
	whole, err := kernel.NewSummer(b.r)
	if err != nil {
		return Side{}, err
	}
	for i := range groups {
		if err := b.addUp(&groups[i], whole); err != nil {
			return Side{}, err
		}
		for _, row := range groups[i].Rows {
			if row.LeftOut {
				out.LeftOut = append(out.LeftOut, row.Name)
			}
		}
		if searching {
			continue
		}
		folded, _, err := kernel.Value(b.r, kernel.SettingValues, domain.AccountGroupCollapsedKey(groups[i].ID))
		if err != nil {
			return Side{}, err
		}
		groups[i].Folded = folded == isFolded
	}
	out.Total = whole.Total()
	return out, nil
}

// addUp works out what a group holds, and adds it to the whole list.
func (b *books) addUp(group *Group, whole *kernel.Summer) error {
	sum, err := kernel.NewSummer(b.r)
	if err != nil {
		return err
	}
	parts := map[string]money.Money{}
	counted := false
	for _, row := range group.Rows {
		if row.Amount == nil || row.LeftOut {
			continue
		}
		part, ok := parts[row.Amount.Currency]
		if !ok {
			part = money.Zero(row.Amount.Currency)
		}
		if part, err = part.Add(*row.Amount); err != nil {
			return err
		}
		parts[part.Currency] = part
		if err := sum.Add(*row.Amount); err != nil {
			return err
		}
		if err := whole.Add(*row.Amount); err != nil {
			return err
		}
		if _, ok := b.inBase(*row.Amount); ok {
			counted = true
		}
	}
	for _, part := range parts {
		group.Parts = append(group.Parts, part)
	}
	slices.SortFunc(group.Parts, func(x, y money.Money) int {
		return cmp.Or(rank(x.Currency != b.rates.Base)-rank(y.Currency != b.rates.Base), cmp.Compare(x.Currency, y.Currency))
	})
	if counted {
		total := sum.Total()
		group.Total = &total
	}
	return nil
}

func rank(last bool) int {
	if last {
		return 1
	}
	return 0
}

// kindGroupID is the id of the accounts of one kind. Both sides can have a kind, so its side is part of the id.
func kindGroupID(side SideKind, kind accountkind.Kind) string {
	return string(side) + ":" + string(kind)
}

// bankGroupID is the id of the accounts in one bank, or of those without one.
func bankGroupID(bank string) string { return "bank:" + strings.ToLower(bank) }

// byKind groups rows by the kind of account.
func byKind(side SideKind, rows []Row) []Group {
	var out []Group
	for _, kind := range accountkind.All() {
		group := Group{ID: kindGroupID(side, kind), Kind: kind}
		for _, row := range rows {
			if row.Kind == kind {
				group.Rows = append(group.Rows, row)
			}
		}
		if len(group.Rows) > 0 {
			out = append(out, group)
		}
	}
	return out
}

// byBank groups rows by where the account is held, by name, and those without a bank last.
func (b *books) byBank(rows []Row) []Group {
	groups := map[string]*Group{}
	for _, row := range rows {
		key := bankGroupID(row.Bank)
		if groups[key] == nil {
			groups[key] = &Group{ID: key, Name: row.Bank}
		}
		groups[key].Rows = append(groups[key].Rows, row)
	}
	out := make([]Group, 0, len(groups))
	for _, group := range groups {
		out = append(out, *group)
	}
	slices.SortFunc(out, func(x, y Group) int {
		return cmp.Or(rank(x.Name == "")-rank(y.Name == ""), cmp.Compare(x.ID, y.ID))
	})
	return out
}

// byOwnGroup groups rows as the household has it, in its order, and the others last.
func (b *books) byOwnGroup(rows []Row) []Group {
	left := slices.Clone(rows)
	var out []Group
	for _, own := range b.groups {
		group := Group{ID: own.ID, OwnGroupID: own.ID, Name: own.Name}
		for _, id := range own.AccountIDs {
			if i := slices.IndexFunc(left, func(row Row) bool { return row.AccountID == id }); i >= 0 {
				group.Rows = append(group.Rows, left[i])
				left = slices.Delete(left, i, i+1)
			}
		}
		if len(group.Rows) > 0 {
			out = append(out, group)
		}
	}
	if len(left) > 0 {
		out = append(out, Group{Rows: left})
	}
	return out
}

// opening picks what to say about the accounts.
func (b *books) opening(inUse []domain.Account, concerns []Concern, forMember bool) (Opening, error) {
	var out Opening
	var cash, cards, owned, owes tally
	var cashShared, cardsShared, ownedShared, owesShared bool
	for _, account := range inUse {
		if accountkind.Confirmable(account) {
			out.Counted++
			if b.old(account) {
				out.Old++
			}
		}
		if !accountkind.Counts(account) {
			out.LeftOut = append(out.LeftOut, account.Name)
			continue
		}
		amount, ok := b.stated(account)
		if !ok {
			out.Unknown = append(out.Unknown, account.Name)
			continue
		}
		shared := forMember && account.IsShared() && b.anyRate(tally{amount})
		if mine, _ := balancesheet.SideOf(account, amount.Amount); mine {
			owned = append(owned, amount)
			ownedShared = ownedShared || shared
			if accountkind.Spendable(account, amount.Amount, b.today) {
				cash = append(cash, amount)
				cashShared = cashShared || shared
			}
		} else {
			debt, err := amount.NegChecked()
			if err != nil {
				return Opening{}, err
			}
			owes = append(owes, debt)
			owesShared = owesShared || shared
			if accountkind.Of(account, b.today) == accountkind.Cards {
				cards = append(cards, debt)
				cardsShared = cardsShared || shared
			}
		}
	}
	out.MostlyOld = out.Old*2 > out.Counted
	overdrawn := slices.IndexFunc(concerns, func(c Concern) bool { return c.Kind == Overdrawn })
	switch {
	case len(inUse) == 0:
		return out, nil
	case overdrawn >= 0:
		c := concerns[overdrawn]
		out.Case, out.AccountID, out.Account, out.Short = OneOverdrawn, c.AccountID, c.Account, c.Amount
	case len(cash) > 0:
		out.Case = CashOnly
	case len(owned) > 0:
		out.Case = OnlyOwned
	default:
		out.Case = OnlyOwed
	}
	for _, sum := range []struct {
		of   tally
		into *kernel.Total
	}{{cash, &out.Cash}, {cards, &out.Cards}, {owned, &out.Owned}, {owes, &out.Owed}} {
		var err error
		if *sum.into, err = b.total(sum.of); err != nil {
			return Opening{}, err
		}
	}
	switch {
	case !b.anyRate(slices.Concat(owned, owes)):
		out.Case = NoRates
	case out.Case == CashOnly && out.Cards.Amount.IsPositive():
		out.Case = CashAndCards
	}
	out.IncludesShared = sharedInFigure(out.Case, cashShared, cardsShared, ownedShared, owesShared)
	return out, nil
}

func sharedInFigure(c Case, cash, cards, owned, owes bool) bool {
	switch c {
	case CashOnly, OneOverdrawn:
		return cash
	case CashAndCards:
		return cash || cards
	case OnlyOwned:
		return owned
	case OnlyOwed:
		return owes
	}
	return false
}

type tally []money.Money

func (b *books) total(amounts tally) (kernel.Total, error) {
	sum, err := kernel.NewSummer(b.r)
	if err != nil {
		return kernel.Total{}, err
	}
	for _, amount := range amounts {
		if err := sum.Add(amount); err != nil {
			return kernel.Total{}, err
		}
	}
	return sum.Total(), nil
}

// anyRate reports whether at least one of the amounts can be counted.
func (b *books) anyRate(amounts tally) bool {
	return len(amounts) == 0 || slices.ContainsFunc(amounts, func(m money.Money) bool { _, ok := b.inBase(m); return ok })
}
