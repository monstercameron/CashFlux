// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Example answers with made-up records, so that the page can be built and looked at before the
// kernel has the area. Only the preview shows it, and it goes away with the first real answer.
func Example() documents.API {
	return &example{imports: exampleImports()}
}

// example keeps imports in memory. It invents what is in a file and reads nothing.
type example struct {
	mu      sync.Mutex
	imports []*sample
}

// sample is one import, finished or not.
type sample struct {
	documents.Review
	done   bool
	detail documents.Details
}

func (e *example) find(id string, done bool) (*sample, error) {
	for _, s := range e.imports {
		if s.ID == id && s.done == done {
			return s, nil
		}
	}
	return nil, kernel.ErrNotFound
}

// change runs a command on an unfinished import.
func (e *example) change(id string, do func(*sample) error) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, err := e.find(id, false)
	if err != nil {
		return kernel.Receipt{}, err
	}
	if err := do(s); err != nil {
		return kernel.Receipt{}, err
	}
	s.count()
	return kernel.Receipt{Command: "documents.example"}, nil
}

func refuse(field, code string, args ...any) error {
	return &kernel.InvalidError{Problems: []kernel.Problem{{Field: field, Code: code, Args: args}}}
}

func (e *example) Page(_ context.Context, view documents.View) (documents.Page, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	p := documents.Page{
		Kinds: []documents.Kind{documents.Statement, documents.Receipt, documents.Orders},
		Reaches: []documents.Reach{
			{AccountID: "card", Account: "Sapphire Card", Through: exampleDay(11, 4), Behind: true},
			{AccountID: "checking", Account: "Everyday Checking", Through: exampleDay(12, 14)},
		},
		Today: exampleDay(12, 20), CanEdit: true, Accounts: exampleAccounts, Limits: documents.Limits{Bytes: 20_000_000, Lines: 20000, Files: 10},
		Answer: documents.Answer{Case: documents.Behind, Account: "Sapphire Card", AccountID: "card", Through: exampleDay(11, 4), Others: exampleDay(12, 14)},
		Concerns: []documents.Concern{
			{Kind: documents.ConcernShort, ImportID: "may", File: "May.pdf", Amount: exampleUSD(1240)},
			{Kind: documents.ConcernGap, AccountID: "card", Name: "Sapphire Card", Amount: exampleUSD(-31875), From: exampleDay(9, 4), To: exampleDay(10, 5)},
		},
	}
	for _, s := range e.imports {
		if view.AccountID != "" && s.AccountID != view.AccountID || view.Kind != "" && s.Kind != view.Kind || !strings.Contains(strings.ToLower(s.File+" "+s.Account), strings.ToLower(view.Search)) {
			continue
		}
		if s.done {
			p.Done = append(p.Done, s.Row)
		} else {
			p.Open = append(p.Open, s.Row)
		}
	}
	p.DoneCount = len(p.Done)
	if n := len(p.Open); n > 0 {
		first := p.Open[0]
		p.Answer = documents.Answer{Case: documents.Waiting, Count: n, File: first.File, Lines: first.Counts.Lines, Need: first.Counts.Need}
	}
	return p, nil
}

func (e *example) Review(_ context.Context, id string) (documents.Review, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, err := e.find(id, false)
	if err != nil {
		return documents.Review{}, err
	}
	return s.Review, nil
}

func (e *example) Details(_ context.Context, id string) (documents.Details, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, err := e.find(id, true)
	if err != nil {
		return documents.Details{}, err
	}
	s.detail.Row, s.detail.Lines, s.detail.Check, s.detail.AccountID, s.detail.CanEdit = s.Row, s.Lines, s.Check, s.AccountID, true
	return s.detail, nil
}

func (e *example) Read(_ context.Context, id string, file documents.File) (documents.Outcome, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.imports {
		if file.Name != "" && s.File == file.Name && !s.TakenBack {
			return documents.Outcome{ImportID: s.ID, Known: s.At, Finished: s.done}, nil
		}
	}
	if len(file.Data) == 0 && file.FileID == "" {
		return documents.Outcome{}, refuse("file", documents.ProblemEmpty, file.Name)
	}
	fresh := &sample{Review: exampleReview(id, file.Name, file.AccountID)}
	switch strings.ToLower(path.Ext(file.Name)) {
	case ".jpg", ".jpeg", ".png", ".heic", ".webp":
		fresh.Unread, fresh.Lines, fresh.Kind = true, documents.Lines{}, documents.Receipt
	case "", ".csv", ".ofx", ".qfx", ".pdf", ".xlsx", ".txt":
	default:
		return documents.Outcome{}, refuse("file", documents.ProblemKind, file.Name)
	}
	fresh.count()
	e.imports = append([]*sample{fresh}, e.imports...)
	return documents.Outcome{ImportID: id, NeedsService: fresh.Unread, ServiceToo: strings.EqualFold(path.Ext(file.Name), ".pdf")}, nil
}

func (e *example) Offer(_ context.Context, id string, ask documents.Ask) (documents.Offer, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, err := e.find(id, false)
	cost := exampleUSD(1)
	if err != nil {
		return documents.Offer{}, err
	}
	out := documents.Offer{Agreed: "yes", Ask: ask, File: s.File, Service: "OpenAI", Through: documents.OwnKey, Picture: s.Unread, Size: 1_240_000, Lines: s.NoCategory, Cost: &cost}
	if ask == documents.AskRead && !s.Unread {
		out.Read, out.Lines = true, s.Counts.Lines
	}
	return out, nil
}

// AskSmart asks nobody: the example has its proposals already.
func (e *example) AskSmart(context.Context, string) (int, error) { return 0, nil }

func (e *example) ReadWithService(_ context.Context, id string, _ documents.Agreed) (documents.Outcome, error) {
	receipt, err := e.change(id, func(s *sample) error {
		if !s.Unread {
			for i := range s.Lines.New {
				if s.Lines.New[i].CategoryID == "" {
					s.Lines.New[i].CategoryID, s.Lines.New[i].Category = "shopping", "Shopping"
				}
			}
			return nil
		}
		read := exampleReceipt(id, s.File)
		s.Review = read
		return nil
	})
	return documents.Outcome{Receipt: receipt, ImportID: id}, err
}

func (e *example) Answer(_ context.Context, id string, question documents.QuestionKind, choice string) (kernel.Receipt, error) {
	return e.change(id, func(s *sample) error {
		for i := range s.Questions {
			if s.Questions[i].Kind == question {
				s.Questions[i].Chosen, s.Questions[i].Open = choice, false
			}
		}
		if question == documents.QuestionAccount {
			s.AccountID, s.Account = choice, nameOf(exampleAccounts, choice)
		}
		return nil
	})
}

func (e *example) SetColumns(_ context.Context, id string, columns map[documents.Column]int) (kernel.Receipt, error) {
	return e.change(id, func(s *sample) error {
		for i := range s.Columns {
			s.Columns[i].Is = ""
		}
		for column, at := range columns {
			s.Columns[at].Is = column
		}
		s.ColumnsOpen = false
		return nil
	})
}

func (e *example) SetStatement(_ context.Context, id string, start, end *money.Money) (kernel.Receipt, error) {
	return e.change(id, func(s *sample) error {
		s.Check = &documents.Check{Start: start, End: end, From: s.From, To: s.To}
		return nil
	})
}

func (e *example) Decide(_ context.Context, id string, decision documents.Decision, lineIDs ...string) (kernel.Receipt, error) {
	state := map[documents.DecisionKind]documents.State{
		documents.Same: documents.StateHere, documents.Leave: documents.StateLeft, documents.Again: documents.StateNew,
	}[decision.Kind]
	return e.change(id, func(s *sample) error {
		for _, lineID := range lineIDs {
			line, found := s.take(lineID)
			if !found {
				return kernel.ErrNotFound
			}
			line.State, line.TransactionID, line.Doubt = state, decision.TransactionID, ""
			if state == "" || s.Kind != documents.Statement && decision.Kind != documents.Leave {
				line.State = documents.StateNew
			}
			s.put(line)
		}
		return nil
	})
}

func (e *example) EditLine(_ context.Context, id string, edit documents.LineEdit) (kernel.Receipt, error) {
	return e.change(id, func(s *sample) error {
		if edit.Amount == nil || edit.Amount.IsZero() {
			return refuse("amount", documents.ProblemAmount)
		}
		line, _ := s.take(edit.ID)
		line.ID, line.Day, line.Text, line.Amount, line.FromAccountID = edit.ID, edit.Day, edit.Text, edit.Amount, edit.FromAccountID
		line.CategoryID, line.Category = edit.CategoryID, nameOf(exampleCategories, edit.CategoryID)
		line.ProposedCategoryID, line.ProposedCategory = "", ""
		line.MoneyBack = s.MoneyBack(edit) && !edit.AsIncome
		line.State, line.Doubt, line.Problem = documents.StateNew, "", ""
		s.put(line)
		return nil
	})
}

func (e *example) Categorize(_ context.Context, id, categoryID string, lineIDs ...string) (kernel.Receipt, error) {
	name := nameOf(exampleCategories, categoryID)
	return e.change(id, func(s *sample) error {
		for i, line := range s.Lines.New {
			if slices.Contains(lineIDs, line.ID) {
				s.Lines.New[i].CategoryID, s.Lines.New[i].Category = categoryID, name
				s.Lines.New[i].ProposedCategoryID, s.Lines.New[i].ProposedCategory = "", ""
			}
		}
		if s.Receipt != nil {
			for i, line := range s.Receipt.Lines {
				if slices.Contains(lineIDs, line.ID) {
					s.Receipt.Lines[i].CategoryID, s.Receipt.Lines[i].Category = categoryID, name
					s.Receipt.Lines[i].ProposedCategoryID, s.Receipt.Lines[i].ProposedCategory = "", ""
				}
			}
		}
		return nil
	})
}

func (e *example) FileRest(_ context.Context, id, categoryID string) (kernel.Receipt, error) {
	return e.change(id, func(s *sample) error {
		s.Receipt.Lines = append(s.Receipt.Lines, documents.ReceiptLine{ID: "rest", Text: "Tax", CategoryID: categoryID, Category: nameOf(exampleCategories, categoryID), Amount: s.Receipt.Rest})
		s.Receipt.Rest = exampleUSD(0)
		return nil
	})
}

func (e *example) Add(_ context.Context, id string, _ kernel.Stamp) (kernel.Receipt, error) {
	return e.change(id, func(s *sample) error {
		if s.Counts.Need > 0 {
			return refuse("lines", documents.ProblemOpen, s.Counts.Need)
		}
		s.done, s.At, s.detail.CanTakeBack = true, exampleDay(12, 20), true
		return nil
	})
}

func (e *example) TakeBack(_ context.Context, id string, changed documents.Changed) (kernel.Receipt, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, err := e.find(id, true)
	switch {
	case err != nil:
		return kernel.Receipt{}, err
	case changed == documents.ChangedAsk && s.detail.Changed+s.detail.Ticked > 0:
		return kernel.Receipt{}, refuse("changed", documents.ProblemChanged, s.detail.Changed)
	}
	s.TakenBack, s.detail.TakenBackAt, s.detail.CanTakeBack = true, exampleDay(12, 20), false
	return kernel.Receipt{}, nil
}

func (e *example) Discard(_ context.Context, id string) (kernel.Receipt, error) {
	return e.change(id, func(gone *sample) error {
		e.imports = slices.DeleteFunc(e.imports, func(s *sample) bool { return s == gone })
		return nil
	})
}
