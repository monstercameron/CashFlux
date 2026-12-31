// SPDX-License-Identifier: MIT

package transactions

import (
	"context"
	"slices"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
)

// put fills a made-up record in from a form.
func (e *example) put(r *transactions.Row, d transactions.Draft) {
	r.Payee, r.Day, r.Cleared, r.LeftOut, r.MoneyBack = d.Payee, d.Day, d.Cleared, d.LeftOut, d.ComesIn && d.MoneyBack
	r.Amount = *d.Amount
	if r.Flow != transactions.Moved {
		r.Flow = transactions.In
		if !d.ComesIn {
			r.Flow, r.Amount = transactions.Out, d.Amount.Neg()
		}
	}
	r.CategoryID, r.Category, r.AccountID, r.Account = d.CategoryID, exampleCategories[d.CategoryID], d.AccountID, exampleAccounts[d.AccountID]
	r.Waiting, r.Members = d.CategoryID == "", nil
	for _, id := range d.MemberIDs {
		r.Members = append(r.Members, exampleMembers[id])
	}
}

func (e *example) Add(_ context.Context, draft transactions.Draft) (kernel.Receipt, error) {
	if draft.Amount == nil {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Field: "amount", Code: transactions.ProblemAmount}}}
	}
	e.mu.Lock()
	e.rows = append([]transactions.Row{{Ref: transactions.Ref{ID: draft.ID, Stamp: "1"}}}, e.rows...)
	e.mu.Unlock()
	return e.change([]transactions.Ref{{ID: draft.ID}}, func(r *transactions.Row) { e.put(r, draft) })
}

func (e *example) AddLine(ctx context.Context, id, line string, _ bool) (kernel.Receipt, error) {
	read, _ := e.Read(ctx, line)
	if read.Amount == nil {
		return kernel.Receipt{}, &kernel.InvalidError{Problems: []kernel.Problem{{Code: transactions.ProblemNoAmount}}}
	}
	return e.Add(ctx, transactions.Draft{ID: id, Amount: read.Amount, Payee: read.Payee, Day: read.Day, AccountID: "card"})
}

func (e *example) Edit(_ context.Context, edit transactions.Edit) (kernel.Receipt, error) {
	if now, err := e.find(edit.ID); err != nil || now.Stamp != edit.Stamp {
		return kernel.Receipt{}, kernel.ErrConflict
	}
	return e.change([]transactions.Ref{{ID: edit.ID}}, func(r *transactions.Row) { e.put(r, edit.Draft) })
}

func (e *example) Remove(_ context.Context, refs []transactions.Ref) (kernel.Receipt, error) {
	return e.change(refs, func(r *transactions.Row) { r.ID = "" })
}

func (e *example) Categorize(_ context.Context, choice transactions.Categorized) (kernel.Receipt, error) {
	return e.change(choice.Transactions, func(r *transactions.Row) {
		r.CategoryID, r.Category, r.Waiting, r.Suggested, r.Parts = choice.CategoryID, exampleCategories[choice.CategoryID], false, nil, 0
	})
}

func (e *example) CategorizeAll(ctx context.Context, choices []transactions.Categorized) (kernel.Receipt, error) {
	for _, choice := range choices {
		if _, err := e.Categorize(ctx, choice); err != nil {
			return kernel.Receipt{}, err
		}
	}
	return e.nothing()
}

// AskSmart asks nobody: the example has its suggestions already.
func (e *example) AskSmart(context.Context) (int, error) { return 0, nil }

func (e *example) Accept(_ context.Context, refs []transactions.Ref) (kernel.Receipt, error) {
	return e.change(refs, func(r *transactions.Row) { r.Waiting = false })
}

func (e *example) Unfile(_ context.Context, refs []transactions.Ref) (kernel.Receipt, error) {
	return e.change(refs, func(r *transactions.Row) {
		r.CategoryID, r.Category, r.Waiting, r.NoCategory, r.ByItself = "", "", true, true, false
	})
}

func (e *example) FileOld(context.Context) (transactions.OldFiled, error) {
	return transactions.OldFiled{}, nil
}

func (e *example) Snooze(ctx context.Context, refs []transactions.Ref) (kernel.Receipt, error) {
	return e.Accept(ctx, refs)
}

func (e *example) MakeTransfer(_ context.Context, pair transactions.Pairing) (kernel.Receipt, error) {
	return e.change([]transactions.Ref{pair.Transaction}, func(r *transactions.Row) {
		r.Flow, r.Other, r.Mark, r.Waiting, r.CategoryID, r.Category = transactions.Moved, "Rainy Day Savings", transactions.NoMark, false, "", ""
	})
}

func (e *example) MakeTransfers(_ context.Context, pairs []transactions.Pairing) (kernel.Receipt, error) {
	refs := make([]transactions.Ref, 0, len(pairs))
	for _, pair := range pairs {
		refs = append(refs, pair.Transaction)
	}
	return e.change(refs, func(r *transactions.Row) {
		r.Flow, r.Other, r.Mark, r.Waiting, r.CategoryID, r.Category = transactions.Moved, "Rainy Day Savings", transactions.NoMark, false, "", ""
	})
}

func (e *example) EndTransfer(_ context.Context, ref transactions.Ref) (kernel.Receipt, error) {
	return e.change([]transactions.Ref{ref}, func(r *transactions.Row) { r.Flow, r.Payee, r.Other, r.Waiting = transactions.Out, r.Other, "", true })
}

func (e *example) PreviewChange(_ context.Context, change transactions.Change) (transactions.ChangePreview, error) {
	out := transactions.ChangePreview{
		Of: len(change.Transactions), Categories: choicesOf(exampleCategories), Members: choicesOf(exampleMembers),
		Accounts: []transactions.AccountChoice{{ID: "checking", Name: "Everyday Checking", Currency: "USD"}, {ID: "savings", Name: "Rainy Day Savings", Currency: "USD"}},
	}
	if change.CategoryID != nil || change.Cleared != nil || change.LeftOut != nil || change.MoneyBack != nil || change.Adjustment != nil || change.MemberIDs != nil || len(change.AddTags) > 0 {
		out.Changed = out.Of
	}
	for _, ref := range change.Transactions {
		if r, err := e.find(ref.ID); err == nil && r.Flow == transactions.Moved && change.CategoryID != nil {
			out.Transfers, out.Changed = out.Transfers+1, out.Changed-1
		}
	}
	return out, nil
}

func (e *example) Change(_ context.Context, change transactions.Change) (kernel.Receipt, error) {
	return e.change(change.Transactions, func(r *transactions.Row) {
		if change.CategoryID != nil && r.Flow != transactions.Moved {
			r.CategoryID, r.Category = *change.CategoryID, exampleCategories[*change.CategoryID]
		}
		if change.LeftOut != nil {
			r.LeftOut = *change.LeftOut
		}
		if change.MoneyBack != nil && r.Flow == transactions.In {
			r.MoneyBack = *change.MoneyBack
		}
	})
}

func (e *example) SetLeftOut(_ context.Context, ref transactions.Ref, leftOut bool) (kernel.Receipt, error) {
	return e.change([]transactions.Ref{ref}, func(r *transactions.Row) { r.LeftOut = leftOut })
}

func (e *example) SetMoneyBack(_ context.Context, ref transactions.Ref, moneyBack bool) (kernel.Receipt, error) {
	return e.change([]transactions.Ref{ref}, func(r *transactions.Row) { r.MoneyBack = moneyBack })
}

func (e *example) SetAdjustment(_ context.Context, ref transactions.Ref, adjustment bool) (kernel.Receipt, error) {
	return e.change([]transactions.Ref{ref}, func(r *transactions.Row) {
		if adjustment {
			r.Flow, r.LeftOut, r.CategoryID, r.Category = transactions.Correction, false, "", ""
		} else if r.Flow == transactions.Correction {
			r.Flow = transactions.Out
			if r.Amount.IsPositive() {
				r.Flow = transactions.In
			}
		}
	})
}

func (e *example) Templates(context.Context) ([]transactions.Template, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return slices.Clone(e.saved), nil
}

func (e *example) SaveTemplate(_ context.Context, id, transactionID string) (kernel.Receipt, error) {
	r, _ := e.find(transactionID)
	amount := r.Amount.Abs()
	e.mu.Lock()
	e.saved = append(e.saved, transactions.Template{ID: id, Name: r.Payee, Amount: &amount, Category: r.Category})
	e.mu.Unlock()
	return e.nothing()
}

func (e *example) RemoveTemplate(_ context.Context, id string) (kernel.Receipt, error) {
	e.mu.Lock()
	e.saved = slices.DeleteFunc(e.saved, func(t transactions.Template) bool { return t.ID == id })
	e.mu.Unlock()
	return e.nothing()
}

func (e *example) SaveView(_ context.Context, id, name string, view transactions.View) (kernel.Receipt, error) {
	e.mu.Lock()
	e.views = append(e.views, transactions.SavedView{ID: id, Name: name, View: view})
	e.mu.Unlock()
	return e.nothing()
}

func (e *example) ForgetView(_ context.Context, id string) (kernel.Receipt, error) {
	e.mu.Lock()
	e.views = slices.DeleteFunc(e.views, func(v transactions.SavedView) bool { return v.ID == id })
	e.mu.Unlock()
	return e.nothing()
}

// nothing answers what leaves the made-up transactions as they are.
func (e *example) nothing() (kernel.Receipt, error) { return e.change(nil, nil) }

func (e *example) Link(context.Context, transactions.Link) (kernel.Receipt, error) {
	return e.nothing()
}
func (e *example) Unlink(context.Context, transactions.Link) (kernel.Receipt, error) {
	return e.nothing()
}
func (e *example) Group(context.Context, string, []transactions.Ref) (kernel.Receipt, error) {
	return e.nothing()
}
func (e *example) AttachReceipt(context.Context, string, transactions.Receipt) (kernel.Receipt, error) {
	return e.nothing()
}
func (e *example) TakeOffReceipt(context.Context, string, string) (kernel.Receipt, error) {
	return e.nothing()
}
func (e *example) RemoveLimit(context.Context, string) (kernel.Receipt, error) { return e.nothing() }
