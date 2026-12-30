// SPDX-License-Identifier: MIT

package investments

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/holdings"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
)

// asked is a question about the older records of an account, with what is needed to answer it.
type asked struct {
	Unclear
	then func(code string) []string // what the household can have counted in, for an answer with a currency
}

// unclear returns the accounts with holdings or sales that do not say in which currency they are.
func (b *books) unclear(accounts []domain.Account) []asked {
	var out []asked
	for _, account := range accounts {
		if question, ok := b.ask(account); ok {
			out = append(out, question)
		}
	}
	return out
}

// ask returns the question about an account. When some records were entered while the household counted in another
// currency than for the others, those whose currency comes later in the alphabet are asked about once the first are
// answered.
func (b *books) ask(account domain.Account) (asked, bool) {
	groups := map[string]*Unclear{}
	told := map[string]bool{}
	add := func(stored string) *Unclear {
		entered := cmp.Or(stored, b.rates.First())
		if groups[entered] == nil {
			groups[entered] = &Unclear{AccountID: account.ID, Account: account.Name, Entered: entered, Currency: account.Currency}
			told[entered] = true
		}
		told[entered] = told[entered] && (stored != "" || b.rates.First() != b.rates.Base)
		return groups[entered]
	}
	for _, h := range b.heldIn([]domain.Account{account}) {
		if h.unclear {
			group := add(h.Entered)
			group.HoldingIDs = append(group.HoldingIDs, h.ID)
		}
	}
	for _, sale := range b.sales {
		if _, known := b.currencyOf(sale); !known && sale.AccountID == account.ID {
			group := add(sale.Entered)
			group.SaleIDs = append(group.SaleIDs, sale.ID)
		}
	}
	if len(groups) == 0 {
		return asked{}, false
	}
	first := slices.Min(slices.Collect(maps.Keys(groups)))
	known := mainmoney.Known(b.rates, b.unread, b.allAccounts)
	return asked{Unclear: *groups[first], then: func(code string) []string {
		return mainmoney.Then(code, first, told[first], known)
	}}, true
}

// questions are those of the accounts, with what every answer leads to: first the answers that the account and the
// books name, then those with every other currency.
func (b *books) questions(accounts []domain.Account) []Unclear {
	var out []Unclear
	known := mainmoney.Known(b.rates, b.unread, b.allAccounts)
	for _, question := range b.unclear(accounts) {
		codes := []string{question.Currency, question.Entered}
		likely := codes
		if len(question.then(question.Currency)) > len(codes) { // the books do not say what it was
			likely = slices.Concat(codes, known)
		}
		seen := map[string]bool{}
		for _, code := range slices.Concat(likely, currency.Codes()) {
			if seen[code] {
				continue
			}
			seen[code] = true
			for _, answer := range mainmoney.Answers(code, question.then(code), b.rates.TwoDecimals) {
				if reading, ok := b.reading(question.Unclear, answer); ok {
					reading.Likely = slices.Contains(likely, code)
					question.Readings = append(question.Readings, reading)
				}
			}
		}
		out = append(out, question.Unclear)
	}
	return out
}

// reading works out what an answer leads to. ok is false when an amount would be too large to be meant.
func (b *books) reading(question Unclear, answer Answer) (Reading, bool) {
	out := Reading{Answer: answer}
	add := func(to **money.Money, minor int64) bool {
		if *to == nil {
			*to = amountOf(0, answer.Currency)
		}
		sum, err := money.Add((*to).Amount, minor)
		(*to).Amount = sum
		return err == nil
	}
	for _, h := range b.held {
		if !slices.Contains(question.HoldingIDs, h.ID) {
			continue
		}
		record, err := holdings.Reread(h.Holding, answer.Then, answer.Currency, b.rates.TwoDecimals)
		if err != nil {
			return out, false
		}
		position, err := holdings.Read(record, answer.Currency, b.rates.TwoDecimals)
		if err != nil {
			return out, false
		}
		if position.Cost != nil && !add(&out.Cost, *position.Cost) {
			return out, false
		}
		if value, priced, err := position.Value(); err != nil || priced && !add(&out.Value, value.Amount) {
			return out, false
		}
	}
	for _, sale := range b.sales {
		if !slices.Contains(question.SaleIDs, sale.ID) {
			continue
		}
		record, err := holdings.RereadSale(sale, answer.Then, answer.Currency, b.rates.TwoDecimals)
		if err != nil || !add(&out.Received, record.ProceedsMinor) || !record.CostUnknown && !add(&out.Gain, record.GainMinor) {
			return out, false
		}
	}
	return out, true
}

// setCurrency writes the answer of a person into the records it was asked about.
func (p plan) setCurrency(accountID string, answer Answer) error {
	i := slices.IndexFunc(p.allAccounts, func(a domain.Account) bool { return a.ID == accountID })
	if i < 0 {
		return notFound(kernel.Accounts, accountID)
	}
	answer = Answer{Currency: strings.ToUpper(strings.TrimSpace(answer.Currency)), Then: strings.ToUpper(strings.TrimSpace(answer.Then))}
	if !currency.Valid(answer.Currency) || answer.Then != "" && !currency.Valid(answer.Then) {
		return problem("currency", ProblemUnknown)
	}
	question, ok := p.ask(p.allAccounts[i])
	if !ok {
		return nil
	}
	answer, settled := answer.Settled(question.then(answer.Currency), p.rates.TwoDecimals)
	if !settled {
		return problem("then", ProblemThen)
	}
	for _, id := range question.HoldingIDs {
		if err := reread(p, kernel.Holdings, id, answer, holdings.Reread); err != nil {
			return err
		}
	}
	for _, id := range question.SaleIDs {
		if err := reread(p, kernel.RealizedSales, id, answer, holdings.RereadSale); err != nil {
			return err
		}
	}
	return nil
}

func reread[T any](p plan, c kernel.Collection[T], id string, a Answer, again func(record T, then, to string, units currency.Units) (T, error)) error {
	record, err := kernel.Require(p.tx, c, id)
	if err != nil {
		return err
	}
	if record, err = again(record, a.Then, a.Currency, p.rates.TwoDecimals); err != nil {
		return tooLarge(err)
	}
	return kernel.Put(p.tx, c, record)
}
