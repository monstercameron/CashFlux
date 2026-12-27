// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package setup

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/setup"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// pretend answers with a made-up household for the tests of the page. It starts empty, as every
// household does.
func pretend() setup.API { return &example{skipped: map[setup.Step]bool{}} }

type example struct {
	mu      sync.Mutex
	commits *rx.Signal[uint64]
	today   time.Time

	currency   string
	fixed      bool // the currency, before there is any amount
	week       setup.WeekStart
	sample     bool
	own        setup.Own
	viewer     bool
	skipped    map[setup.Step]bool
	accounts   []accounts.Draft
	pay, bills []recurring.Draft
	people     []setup.Person
	categories []setup.Starter
	saves      bool
	// spend takes the place of the simple sum of Spendable.
	spend *dashboard.Spendable
}

var (
	regions = map[string]string{"US": "USD", "GB": "GBP", "CA": "CAD", "AU": "AUD", "JP": "JPY", "CH": "CHF", "DE": "EUR", "FR": "EUR", "MX": "MXN"}
	kinds   = []setup.Kind{
		{Type: "checking", Asks: setup.AsksHeld, Turns: true}, {Type: "debit", Asks: setup.AsksHeld, Turns: true},
		{Type: "savings", Asks: setup.AsksHeld, Turns: true}, {Type: "cash", Asks: setup.AsksHeld},
		{Type: "credit_card", Asks: setup.AsksOwed, Turns: true}, {Type: "line_of_credit", Asks: setup.AsksOwed, Turns: true},
		{Type: "loan", Asks: setup.AsksOwed, Turns: true}, {Type: "personal_loan", Asks: setup.AsksOwed, Turns: true}, {Type: "mortgage", Asks: setup.AsksOwed, Turns: true},
		{Type: "investment", Asks: setup.AsksHeld}, {Type: "retirement", Asks: setup.AsksHeld}, {Type: "crypto", Asks: setup.AsksHeld},
		{Type: "property", Asks: setup.AsksWorth}, {Type: "vehicle", Asks: setup.AsksWorth}, {Type: "other", Asks: setup.AsksWorth},
	}
)

func (e *example) IsSample(context.Context) (bool, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.sample, nil
}

func (e *example) Page(ctx context.Context, view setup.View) (setup.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	runtime := design.Use(ctx)
	e.commits, e.today = runtime.Commits, runtime.Kernel.Today()
	page := setup.Page{
		Today: e.today, CanEdit: !e.viewer, Sample: e.sample, Own: e.own, Currency: e.currency, WeekStart: e.week, Kinds: kinds,
		CurrencyFixed: e.fixed || len(e.accounts)+len(e.pay)+len(e.bills) > 0,
		PayRhythms:    []setup.Rhythm{"biweekly", "weekly", "semimonthly", "monthly"},
		BillRhythms:   []setup.Rhythm{"monthly", "weekly", "quarterly", "yearly"},
		Pay:           regularsOf(e.pay), Bills: regularsOf(e.bills), People: slices.Clone(e.people),
	}
	if e.currency == "" {
		page.Currency, page.WeekStart = suggestion(view.Languages)
	}
	page.Currencies = slices.DeleteFunc(currency.Codes(), func(code string) bool { return code == page.Currency })
	if page.Currency != "" {
		page.Currencies = append([]string{page.Currency}, page.Currencies...)
	}
	for _, a := range e.accounts {
		choice := setup.Choice{AccountID: a.ID, Name: a.Name, Currency: a.Start.Amount.Currency}
		switch a.Type {
		case "checking", "debit", "savings", "cash":
			page.PaidInto, page.PaidFrom = append(page.PaidInto, choice), append(page.PaidFrom, choice)
		case "credit_card":
			page.PaidFrom = append(page.PaidFrom, choice)
		}
	}
	if len(e.categories) == 0 && page.CanEdit {
		page.Starters = slices.Clone(starters)
	}
	page.Steps, page.Next = e.steps()
	if !page.CanEdit {
		page.Steps, page.Next = nil, ""
	}
	page.Ahead = []setup.FirstStep{setup.FirstTransaction, setup.FirstBudget, setup.FirstGoal}
	return page, nil
}

var starters = []setup.Starter{
	{Key: "salary", Name: "Salary", Income: true}, {Key: "groceries", Name: "Groceries"}, {Key: "eating-out", Name: "Eating out"}, {Key: "travel", Name: "Travel"},
}

func suggestion(languages []string) (string, setup.WeekStart) {
	for _, language := range languages {
		if _, region, found := strings.Cut(language, "-"); found && regions[region] != "" {
			if region == "US" || region == "CA" {
				return regions[region], "sunday"
			}
			return regions[region], "monday"
		}
	}
	return "", "sunday"
}

func (e *example) steps() ([]setup.StepState, setup.Step) {
	steps := []setup.StepState{
		{Step: setup.Currency, Done: e.currency != "" || len(e.accounts) > 0},
		{Step: setup.Accounts, Done: len(e.accounts) > 0, Count: len(e.accounts)},
		{Step: setup.Bills, Done: len(e.bills) > 0, Count: len(e.bills)},
		{Step: setup.Pay, Done: len(e.pay) > 0, Count: len(e.pay)},
		{Step: setup.Categories, Done: len(e.categories) > 0, Count: len(e.categories)},
		{Step: setup.People, Done: len(e.people) > 1, Count: len(e.people)},
	}
	var next setup.Step
	for i, s := range steps {
		steps[i].Skipped = !s.Done && e.skipped[s.Step]
		if open := !s.Done && (!e.skipped[s.Step] || s.Step == setup.Accounts); open && next == "" {
			next = s.Step
		}
	}
	return steps, next
}

func regularsOf(drafts []recurring.Draft) []setup.Regular {
	out := make([]setup.Regular, len(drafts))
	for i, d := range drafts {
		out[i] = setup.Regular{ID: d.ID, Name: d.Name, Amount: d.Amount, Next: d.NextDue, Every: d.Cadence}
	}
	slices.SortStableFunc(out, func(a, b setup.Regular) int { return a.Next.Compare(b.Next) })
	return out
}

// Accounts sorts the accounts by what they hold, as the area does: what is owed is shown as a
// positive amount on its own side. Everything outside the household's currency lacks a rate here.
func (e *example) Accounts(context.Context) (accounts.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	base := cmp.Or(e.currency, "USD")
	own, owe := accounts.Side{Kind: accounts.YouOwn}, accounts.Side{Kind: accounts.YouOwe}
	opening := accounts.Opening{Cash: sum(base, nil), Cards: sum(base, nil), Owned: sum(base, nil), Owed: sum(base, nil)}
	var owned, owed, cash, cards []money.Money
	for _, a := range e.accounts {
		amount := a.Start.Amount
		group := accounts.Group{Rows: []accounts.Row{{AccountID: a.ID, Name: a.Name, Type: a.Type, Amount: &amount}}}
		card := a.Type == "credit_card" || a.Type == "line_of_credit"
		spendable := slices.Contains([]string{"checking", "debit", "savings", "cash"}, string(a.Type))
		if a.Start.Owed {
			owe.Groups, owed = append(owe.Groups, group), append(owed, amount)
			if card {
				cards = append(cards, amount)
			}
			if spendable {
				opening.Case, opening.Account, opening.Short = accounts.OneOverdrawn, a.Name, amount
			}
			continue
		}
		own.Groups, owned = append(own.Groups, group), append(owned, amount)
		if spendable {
			cash = append(cash, amount)
		}
	}
	opening.Cash, opening.Cards, opening.Owned, opening.Owed = sum(base, cash), sum(base, cards), sum(base, owned), sum(base, owed)
	switch {
	case opening.Case != "" || len(e.accounts) == 0:
	case len(cash) > 0 && len(cards) > 0:
		opening.Case = accounts.CashAndCards
	case len(cash) > 0:
		opening.Case = accounts.CashOnly
	case len(owned) > 0:
		opening.Case = accounts.OnlyOwned
	default:
		opening.Case = accounts.OnlyOwed
	}
	page := accounts.Page{Today: e.today, CanEdit: true, Accounts: len(e.accounts), Opening: opening}
	for _, side := range []accounts.Side{own, owe} {
		if len(side.Groups) > 0 {
			page.Sides = append(page.Sides, side)
		}
	}
	return page, nil
}

func (e *example) Kept() bool { return e.saves }

// Spendable takes all bills off the cash. What really counts is the business of the kernel.
func (e *example) Spendable(ctx context.Context) (dashboard.Spendable, error) {
	books, err := e.Accounts(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	if err != nil {
		return dashboard.Spendable{}, err
	}
	if e.spend != nil {
		return *e.spend, nil
	}
	// Page may not have been read yet, so the day is not taken from there.
	today := design.Use(ctx).Kernel.Today()
	out := dashboard.Spendable{State: dashboard.Unknown, Until: today.AddDate(0, 1, -today.Day()), Cash: books.Opening.Cash, Left: books.Opening.Cash, Lacking: money.Zero(books.Opening.Cash.Amount.Currency)}
	for _, a := range e.accounts {
		if a.Type == "checking" || a.Type == "savings" {
			out.State = dashboard.Fine
		}
	}
	for _, bill := range e.bills {
		out.Left.Amount, _ = out.Left.Amount.Add(bill.Amount.Neg())
	}
	if out.State == dashboard.Fine && !out.Left.Amount.IsPositive() {
		out.State, out.Lacking = dashboard.Short, out.Left.Amount.Neg()
	}
	return out, nil
}

func sum(base string, amounts []money.Money) kernel.Total {
	total := kernel.Total{Amount: money.Zero(base)}
	for _, amount := range amounts {
		if next, err := total.Amount.Add(amount); err == nil {
			total.Amount = next
		} else if !slices.Contains(total.Missing, amount.Currency) {
			total.Missing = append(total.Missing, amount.Currency)
		}
	}
	return total
}

func (e *example) AccountForm(context.Context) (accounts.Form, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	form := accounts.Form{CanEdit: true}
	form.Type, form.Currency = "checking", cmp.Or(e.currency, "USD")
	return form, nil
}

// do changes the household, unless something is wrong with what was typed. A made-up change has
// nothing in its receipt, so there is no message and no Undo.
func (e *example) do(problems []kernel.Problem, change func()) (kernel.Receipt, error) {
	if len(problems) > 0 {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: problems}
	}
	e.mu.Lock()
	change()
	commits := e.commits
	e.mu.Unlock()
	if commits != nil {
		commits.Update(func(n uint64) uint64 { return n + 1 })
	}
	return kernel.Receipt{}, nil
}

func (e *example) SetCurrency(_ context.Context, code string, week setup.WeekStart) (kernel.Receipt, error) {
	return e.do(nil, func() { e.currency, e.week = code, week })
}

func (e *example) Skip(_ context.Context, step setup.Step) (kernel.Receipt, error) {
	return e.do(nil, func() { e.skipped[step] = true })
}

func (e *example) StartOwn(_ context.Context, mark string) (kernel.Receipt, error) {
	if mark != e.own.Mark {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Code: setup.ProblemOwn}}}
	}
	return e.do(nil, func() {
		e.own = setup.Own{}
		e.sample, e.currency, e.skipped = false, "", map[setup.Step]bool{}
		e.accounts, e.pay, e.bills, e.people, e.categories = nil, nil, nil, nil, nil
	})
}

func (e *example) LoadSample(context.Context) (kernel.Receipt, error) {
	return e.do(nil, func() { e.sample = true })
}

func (e *example) AddAccount(_ context.Context, draft accounts.Draft) (kernel.Receipt, error) {
	var problems []kernel.Problem
	if draft.Start == nil {
		problems = append(problems, kernel.Problem{Field: "opening", Code: accounts.ProblemMissing})
	} else if draft.Start.Amount.IsNegative() {
		problems = append(problems, kernel.Problem{Field: "opening", Code: accounts.ProblemNegative})
	}
	return e.do(problems, func() { e.accounts = append(e.accounts, draft) })
}

func (e *example) AddFirstAccount(ctx context.Context, week setup.WeekStart, draft accounts.Draft) (kernel.Receipt, error) {
	if draft.Start == nil || draft.Start.Amount.IsNegative() {
		return e.AddAccount(ctx, draft)
	}
	e.mu.Lock()
	refused := e.fixed && draft.Currency != e.currency
	if !refused {
		e.currency, e.week = draft.Currency, week
	}
	e.mu.Unlock()
	if refused {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "currency", Code: setup.ProblemCurrencyFixed}}}
	}
	return e.AddAccount(ctx, draft)
}

// has reports whether so many pays and bills were added. A page adds them in another goroutine.
func (e *example) has(pays, bills int) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.pay) == pays && len(e.bills) == bills
}

func (e *example) AddPay(_ context.Context, draft recurring.Draft) (kernel.Receipt, error) {
	return e.do(regularProblems(draft), func() { e.settle(draft); e.pay = append(e.pay, draft) })
}

func (e *example) AddBill(_ context.Context, draft recurring.Draft) (kernel.Receipt, error) {
	return e.do(regularProblems(draft), func() { e.settle(draft); e.bills = append(e.bills, draft) })
}

// settle makes the currency of a first amount the one of the household.
func (e *example) settle(draft recurring.Draft) {
	if !e.fixed && len(e.accounts)+len(e.pay)+len(e.bills) == 0 {
		e.currency = draft.Amount.Currency
	}
}

func regularProblems(draft recurring.Draft) []kernel.Problem {
	if !draft.Amount.IsPositive() {
		return []kernel.Problem{{Field: "amount", Code: recurring.ProblemAmount}}
	}
	return nil
}

// AddCategories refuses what the kernel refuses, as far as the page has to show it.
func (e *example) AddCategories(_ context.Context, picked []setup.Starter) (kernel.Receipt, error) {
	var problems []kernel.Problem
	if len(picked) == 0 {
		problems = append(problems, kernel.Problem{Code: setup.ProblemNoCategory})
	}
	for i, p := range picked {
		if slices.ContainsFunc(picked[:i], func(other setup.Starter) bool { return other.Name == p.Name }) {
			problems = append(problems, kernel.Problem{Field: p.Key, Code: setup.ProblemCategoryTwice, Args: []any{p.Name}})
		}
	}
	return e.do(problems, func() { e.categories = slices.Clone(picked) })
}

func (e *example) AddPerson(_ context.Context, id, name string) (kernel.Receipt, error) {
	return e.do(nil, func() { e.people = append(e.people, setup.Person{ID: id, Name: name}) })
}
