// SPDX-License-Identifier: MIT

package setup

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	firststeps "github.com/monstercameron/CashFlux/internal/setup"
)

// steps are the questions in the order to ask them.
var steps = []Step{Currency, Accounts, Bills, Pay, Categories, People}

func page(r kernel.Reader, view View, today time.Time, canEdit, canManage bool) (Page, error) {
	f, err := readShown(r)
	if err != nil {
		return Page{}, err
	}
	out := Page{Today: today, CanEdit: canEdit, Sample: f.sample, CurrencyFixed: f.fixed, Kinds: kinds(),
		PayRhythms: rhythms(domain.CadenceBiweekly), BillRhythms: rhythms(domain.CadenceMonthly)}
	if f.sample {
		if out.Own, err = own(r); err != nil {
			return Page{}, err
		}
	}
	out.Currency, out.WeekStart = f.settings.BaseCurrency, f.prefs.WeekStart
	suggested, week := suggestion(view.Languages)
	if !f.chosen() {
		out.Currency = suggested
	}
	if !f.weekChosen() {
		out.WeekStart = week
	}
	out.Currencies = offered(out.Currency)
	out.PaidInto, out.PaidFrom = f.choices()
	if out.Pay, out.Bills, err = f.regulars(); err != nil {
		return Page{}, err
	}
	for _, m := range f.members {
		if unnamed(m) {
			out.Unnamed = m.ID
		} else {
			out.People = append(out.People, Person{ID: m.ID, Name: m.Name})
		}
	}
	if canEdit {
		out.Steps, out.Next = f.steps(canManage, out)
		if f.records[kernel.Categories.Table()] == 0 {
			out.Starters = slices.Clone(starters)
		}
	}
	budgets, err := kernelread.BudgetsInForce(r, f.records[kernel.Budgets.Table()], today)
	if err != nil {
		return Page{}, err
	}
	for _, step := range firststeps.FirstSteps(f.accounts, f.records[kernel.Transactions.Table()], budgets, f.records[kernel.Goals.Table()]) {
		if !step.Done && step.ID != firststeps.FirstAccount {
			out.Ahead = append(out.Ahead, FirstStep(step.ID))
		}
	}
	return out, nil
}

// suggestion returns what people in the region of the languages use. A currency that CashFlux does not
// know is no suggestion.
func suggestion(languages []string) (string, WeekStart) {
	region := firststeps.Region(languages)
	code := firststeps.CurrencyOf(region)
	if !slices.Contains(currency.Codes(), code) {
		code = ""
	}
	return code, firststeps.WeekStartOf(region)
}

// offered returns the currencies to choose from, the present one first even when CashFlux does not
// know it.
func offered(present string) []string {
	codes := slices.Sorted(slices.Values(currency.Codes()))
	if present == "" {
		return codes
	}
	return append([]string{present}, slices.DeleteFunc(codes, func(code string) bool { return code == present })...)
}

func (f facts) steps(canManage bool, p Page) (list []StepState, next Step) {
	inUse, categories := firststeps.InUse(f.accounts), f.records[kernel.Categories.Table()]
	list = []StepState{
		{Step: Currency, Done: f.chosen()},
		{Step: Accounts, Done: inUse > 0, Count: inUse},
		{Step: Bills, Done: len(p.Bills) > 0, Count: len(p.Bills)},
		{Step: Pay, Done: len(p.Pay) > 0, Count: len(p.Pay)},
		{Step: Categories, Done: categories > 0, Count: categories},
	}
	if canManage {
		list = append(list, StepState{Step: People, Done: len(p.People) > 1, Count: len(p.People)})
	}
	for i := range list {
		s := &list[i]
		s.Skipped = !s.Done && (slices.Contains(f.skipped, s.Step) || s.Step == Categories && f.inUse())
		if next == "" && !s.Done && (!s.Skipped || s.Step == Accounts) {
			next = s.Step
		}
	}
	return list, next
}

// kinds returns every kind of account in the one order the app has.
func kinds() []Kind {
	out := make([]Kind, 0, len(domain.AllAccountTypes))
	for _, t := range domain.AllAccountTypes {
		kind := Kind{Type: t, Asks: AsksWorth}
		switch {
		case t.IsLiability():
			kind.Asks, kind.Turns = AsksOwed, true
		case spendable(t):
			kind.Asks, kind.Turns = AsksHeld, true
		case t.IsInvestment():
			kind.Asks = AsksHeld
		}
		out = append(out, kind)
	}
	return out
}

func spendable(t domain.AccountType) bool {
	return slices.Contains([]domain.AccountType{domain.TypeChecking, domain.TypeDebit, domain.TypeSavings, domain.TypeCash}, t)
}

// rhythms returns the usual one and then the others from often to rare. Nobody is paid or billed every
// day.
func rhythms(usual Rhythm) []Rhythm {
	others := slices.DeleteFunc(domain.Cadences(), func(c Rhythm) bool { return c == usual || c == domain.CadenceDaily })
	slices.SortStableFunc(others, func(a, b Rhythm) int { return cmp.Compare(b.TimesAYear(), a.TimesAYear()) })
	return append([]Rhythm{usual}, others...)
}

// choices returns the accounts pay can go to and those a bill can be paid from.
func (f facts) choices() (into, from []Choice) {
	accounts := slices.DeleteFunc(slices.Clone(f.accounts), func(a domain.Account) bool {
		return a.Archived || !spendable(a.Type) && !a.Type.IsRevolving()
	})
	slices.SortFunc(accounts, func(a, b domain.Account) int {
		return cmp.Or(cmp.Compare(f.turn(a), f.turn(b)), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	for _, a := range accounts {
		choice := Choice{AccountID: a.ID, Name: a.Name, Currency: cmp.Or(a.Currency, f.settings.BaseCurrency)}
		if spendable(a.Type) {
			into = append(into, choice)
		}
		from = append(from, choice)
	}
	return into, from
}

// turn says how early an account is offered: the household's default account, then those for every day,
// then other cash. Cards are last, also when one is the default account: a bill that is charged to a card
// does not lower what can be spent, so a card has to be somebody's choice.
func (f facts) turn(a domain.Account) int {
	switch {
	case !spendable(a.Type):
		return 3
	case a.ID == f.settings.DefaultAccountID:
		return 0
	case a.Type == domain.TypeChecking || a.Type == domain.TypeDebit:
		return 1
	default:
		return 2
	}
}

// regulars returns what comes in and what goes out again and again, the soonest due first.
func (f facts) regulars() (pay, bills []Regular, err error) {
	for _, item := range f.recurring {
		if !item.Active() || item.Amount.IsZero() {
			continue
		}
		amount, err := money.Abs(item.Amount.Amount)
		if err != nil {
			return nil, nil, err
		}
		regular := Regular{ID: item.ID, Name: item.Label, Amount: money.New(amount, item.Amount.Currency), Next: item.NextDue, Every: item.Cadence}
		if item.Amount.IsPositive() {
			pay = append(pay, regular)
		} else {
			bills = append(bills, regular)
		}
	}
	for _, list := range [][]Regular{pay, bills} {
		slices.SortFunc(list, func(a, b Regular) int {
			return cmp.Or(a.Next.Compare(b.Next), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
		})
	}
	return pay, bills, nil
}
