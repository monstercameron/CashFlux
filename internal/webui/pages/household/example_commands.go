// SPDX-License-Identifier: MIT

package household

import (
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/money"
)

func (e *example) Open(_ context.Context, id string) (household.Details, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if i := e.person(id); i >= 0 {
		person := e.people[i]
		person.HasPIN = e.pins[id] != ""
		_, person.Debts = e.leaving(id)
		person.Standing, person.Open = standing(id, person.Debts)
		return household.Details{Person: &person}, nil
	}
	i := e.find(id)
	if i < 0 {
		return household.Details{}, kernel.ErrNotFound
	}
	entry := e.entry(e.entries[i])
	if entry.Kind == household.Payment {
		return household.Details{Payment: &entry}, nil
	}
	return household.Details{Cost: &household.CostDetails{Entry: entry, TransactionID: e.entries[i].TransactionID, Parts: e.entries[i].parts}}, nil
}

// standing says how the debts of a person add up. Theirs all go one way within a currency.
func standing(id string, debts []household.Debt) (household.Standing, money.Money) {
	if len(debts) == 0 {
		return household.IsEven, money.Money{}
	}
	out, open := household.Owed, money.Zero(debts[0].Amount.Currency)
	if debts[0].From.ID == id {
		out = household.Owes
	}
	for _, debt := range debts {
		sum, err := open.Add(debt.Amount)
		if err != nil {
			return household.Mixed, money.Money{}
		}
		open = sum
	}
	return out, open
}

func (e *example) find(id string) int {
	return slices.IndexFunc(e.entries, func(x exampleEntry) bool { return x.ID == id })
}

func (e *example) CostForm(_ context.Context, id string) (household.CostForm, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	form := household.CostForm{People: e.names(), Currencies: []string{"USD", "EUR", "JPY"}}
	if id != "" {
		i := e.find(id)
		if i < 0 {
			return form, kernel.ErrNotFound
		}
		form.Edit.CostDraft, form.AsSaved = e.entries[i].CostDraft, e.entries[i].How == household.AsSaved
		form.Edit.SharedBy = nil
		for _, part := range e.entries[i].parts {
			form.Edit.SharedBy = append(form.Edit.SharedBy, part.Who.ID)
			if part.Who.Left {
				form.People = append(form.People, part.Who)
			}
		}
		return form, nil
	}
	form.Edit.CostDraft = household.CostDraft{PayerID: e.using, Currency: "USD", How: household.Equally}
	for _, person := range form.People {
		form.Edit.SharedBy = append(form.Edit.SharedBy, person.ID)
	}
	return form, nil
}

func (e *example) Parts(_ context.Context, d household.CostDraft) ([]household.Part, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.partsOf(d)
}

func (e *example) partsOf(d household.CostDraft) ([]household.Part, error) {
	var problems kernel.Problems
	if d.Amount == nil || !d.Amount.IsPositive() {
		problems.Add("amount", household.ProblemAmount)
	}
	if len(d.SharedBy) == 0 {
		problems.Add("sharedBy", household.ProblemSharedBy)
	}
	if d.Day.After(exampleToday) {
		problems.Add("day", household.ProblemFutureDay)
	}
	if err := problems.Err(); err != nil {
		return nil, err
	}
	if i := e.find(d.ID); i >= 0 && d.How == household.AsSaved {
		if saved := e.entries[i]; *saved.Amount != *d.Amount || len(saved.parts) != len(d.SharedBy) {
			problems.Add("how", household.ProblemDivision)
		}
		return e.entries[i].parts, problems.Err()
	}
	parts := e.divide(d)
	if len(parts) == 0 {
		problems.Add("parts."+d.SharedBy[0], household.ProblemPartsNone)
	} else if !slices.ContainsFunc(parts, func(p household.Part) bool { return p.Who.ID != d.PayerID && !p.Amount.IsZero() }) {
		problems.Add("sharedBy", household.ProblemOnlyPayer)
	}
	return parts, problems.Err()
}

// change runs a command. The receipt is empty: there is nothing a kernel could undo.
func (e *example) change(do func() error) (kernel.Receipt, error) {
	e.mu.Lock()
	err := do()
	refresh := e.refresh
	e.mu.Unlock()
	if err == nil && refresh != nil {
		refresh()
	}
	return kernel.Receipt{}, err
}

func (e *example) Split(ctx context.Context, d household.CostDraft) (kernel.Receipt, error) {
	return e.EditCost(ctx, household.CostEdit{CostDraft: d})
}

func (e *example) EditCost(_ context.Context, edit household.CostEdit) (kernel.Receipt, error) {
	return e.change(func() error {
		parts, err := e.partsOf(edit.CostDraft)
		if err != nil {
			return err
		}
		if edit.Day.IsZero() {
			edit.Day = exampleToday
		}
		saved := exampleEntry{CostDraft: edit.CostDraft, parts: parts}
		if i := e.find(edit.ID); i >= 0 {
			e.entries[i] = saved
		} else {
			e.entries = append(e.entries, saved)
		}
		return nil
	})
}

func (e *example) Pay(_ context.Context, p household.PaymentDraft) (kernel.Receipt, error) {
	return e.change(func() error {
		var problems kernel.Problems
		_, debts := e.settle()
		i := slices.IndexFunc(debts, func(d household.Debt) bool { return d.ID == p.DebtID })
		if i < 0 {
			problems.Add("", household.ProblemPaid)
			return problems.Err()
		}
		amount := debts[i].Amount
		if p.Amount != nil && p.Amount.Amount > amount.Amount {
			problems.Add("amount", household.ProblemTooMuch, amount)
			return problems.Err()
		} else if p.Amount != nil {
			amount = *p.Amount
		}
		e.pay("payment-"+p.DebtID, debts[i].From.ID, debts[i].To.ID, amount.Amount, amount.Currency, 0)
		return nil
	})
}

func (e *example) RemoveEntry(_ context.Context, id string) (kernel.Receipt, error) {
	return e.change(func() error {
		i := e.find(id)
		if i < 0 {
			return kernel.ErrNotFound
		}
		e.entries = slices.Delete(e.entries, i, i+1)
		return nil
	})
}

func (e *example) Export(context.Context) (household.File, error) {
	return household.File{Name: "shared-costs.csv", MIME: "text/csv", Data: []byte("day,what for,paid by,for,part,currency\n")}, nil
}

func (e *example) PersonForm(_ context.Context, id string) (household.PersonForm, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	form := household.PersonForm{DateStyles: []string{"long", "iso", "us", "eu"}, Accounts: []household.Choice{{ID: "joint", Name: "Joint checking"}, {ID: "card", Name: "Travel card"}}}
	form.Edit.Role = admin
	if id == "" {
		return form, nil
	}
	i := e.person(id)
	if i < 0 {
		return form, kernel.ErrNotFound
	}
	form.Edit.PersonDraft = household.PersonDraft{ID: id, Name: e.people[i].Name, Role: e.people[i].Role}
	return form, nil
}

func (e *example) AddPerson(ctx context.Context, d household.PersonDraft) (kernel.Receipt, error) {
	return e.EditPerson(ctx, household.PersonEdit{PersonDraft: d})
}

func (e *example) EditPerson(_ context.Context, edit household.PersonEdit) (kernel.Receipt, error) {
	return e.change(func() error {
		var problems kernel.Problems
		edit.Name = strings.TrimSpace(edit.Name)
		if slices.ContainsFunc(e.people, func(p household.PersonDetails) bool { return p.ID != edit.ID && strings.EqualFold(p.Name, edit.Name) }) {
			problems.Add("name", household.ProblemNameTaken, edit.Name)
		}
		if edit.ID == "marcus" && edit.Role != owner {
			problems.Add("role", household.ProblemLastOwner, edit.Name)
		}
		if err := problems.Err(); err != nil {
			return err
		}
		if i := e.person(edit.ID); i >= 0 {
			e.people[i].Name, e.people[i].Role = edit.Name, edit.Role
		} else {
			person := examplePerson(edit.ID, edit.Name, string(edit.Role), 0, 0, 0)
			person.Accounts, person.Budgets, person.Goals = 0, 0, 0
			e.people = append(e.people, person)
		}
		return nil
	})
}

func (e *example) UseForNew(_ context.Context, id string) (kernel.Receipt, error) {
	return e.change(func() error {
		for i := range e.people {
			e.people[i].Default = e.people[i].ID == id
		}
		return nil
	})
}

func (e *example) leaving(id string) (heirs []household.Choice, debts []household.Debt) {
	for _, person := range e.people {
		if person.ID != id {
			heirs = append(heirs, household.Choice{ID: person.ID, Name: person.Name})
		}
	}
	_, all := e.settle()
	for _, debt := range all {
		if debt.From.ID == id || debt.To.ID == id {
			debts = append(debts, debt)
		}
	}
	return heirs, debts
}

func (e *example) Leaving(_ context.Context, id string) (household.Leaving, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	i := e.person(id)
	if i < 0 {
		return household.Leaving{}, kernel.ErrNotFound
	}
	out := household.Leaving{ID: id, Name: e.people[i].Name, LastOwner: id == "marcus", Nothing: e.people[i].Accounts == 0}
	out.Heirs, out.Debts = e.leaving(id)
	if !out.Nothing {
		out.Accounts = []household.Holding{{Name: "Student account", Percent: 100}, {Name: "Joint savings", Percent: 60}}
		out.Budgets, out.Goals, out.Transactions, out.Tasks = []string{"Books and lessons"}, []string{"Bicycle"}, 128, 1
	}
	return out, nil
}

func (e *example) RemovePerson(_ context.Context, id, _ string) (kernel.Receipt, error) {
	return e.change(func() error {
		e.people = slices.DeleteFunc(e.people, func(p household.PersonDetails) bool { return p.ID == id })
		return nil
	})
}

func (e *example) Using(context.Context) (household.Using, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := household.Using{PersonID: e.using}
	for _, p := range e.people {
		out.People = append(out.People, household.User{ID: p.ID, Name: p.Name, Role: p.Role, AsksPIN: e.pins[p.ID] != ""})
	}
	return out, nil
}

func (e *example) Use(_ context.Context, id, pin string) error {
	_, err := e.change(func() error {
		if e.pins[id] != pin {
			return wrongPIN("pin")
		}
		e.using = id
		return nil
	})
	return err
}

func (e *example) SetPIN(_ context.Context, id, _, pin string) error {
	_, err := e.change(func() error {
		if len(pin) < 4 {
			return &kernel.InvalidError{Problems: []kernel.Problem{{Field: "pin", Code: household.ProblemPINShort, Args: []any{4}}}}
		}
		e.pins[id] = pin
		return nil
	})
	return err
}

func (e *example) ClearPIN(_ context.Context, id, _ string) error {
	_, err := e.change(func() error { delete(e.pins, id); return nil })
	return err
}

func wrongPIN(field string) error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: field, Code: household.ProblemPINWrong}}}
}
