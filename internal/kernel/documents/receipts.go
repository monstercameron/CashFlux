// SPDX-License-Identifier: MIT

package documents

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// wasDivided is what a payment was before a receipt divided it, and Print how it was divided.
type wasDivided struct {
	ID         string                 `json:"id"`
	Payee      string                 `json:"payee,omitempty"`
	CategoryID string                 `json:"category,omitempty"`
	Splits     []domain.CategorySplit `json:"splits,omitempty"`
	Reviewed   bool                   `json:"reviewed,omitempty"`
	Print      string                 `json:"print"`
	Named      string                 `json:"named,omitempty"` // the payee that the receipt gave
}

func dividedPrint(t domain.Transaction) string {
	raw, err := json.Marshal([]any{t.CategoryID, t.Splits, t.Amount})
	if err != nil {
		return ""
	}
	return hash(string(raw))
}

// put stores a payment as a receipt divides it and returns what it was.
func put(tx *kernel.Tx, before, after domain.Transaction) (wasDivided, error) {
	was := wasDivided{
		ID: before.ID, Payee: before.Payee, CategoryID: before.CategoryID, Splits: before.Splits, Reviewed: before.Reviewed,
		Print: dividedPrint(after), Named: after.Payee,
	}
	return was, kernel.Put(tx, kernel.Transactions, after)
}

// undo gives a payment back what it was. What a person changed since stays, and kept says so.
func (was wasDivided) undo(tx *kernel.Tx) (kept bool, err error) {
	t, ok, err := kernel.Get(tx, kernel.Transactions, was.ID)
	if err != nil || !ok {
		return false, err
	}
	if dividedPrint(t) != was.Print {
		return true, nil
	}
	t.CategoryID, t.Splits, t.Reviewed = was.CategoryID, was.Splits, was.Reviewed
	if t.Payee == was.Named {
		t.Payee = was.Payee
	}
	return false, kernel.Put(tx, kernel.Transactions, t)
}

// bookPurchase divides the payment of a receipt or an order, or ties the payments of an order that
// was charged in parts.
func (v *verdict) bookPurchase(tx *kernel.Tx, done *outcome) error {
	for i, after := range v.after {
		was, err := put(tx, v.pay[i], after)
		if err != nil {
			return err
		}
		done.Divided = append(done.Divided, was)
	}
	if len(v.pay) < 2 {
		return nil
	}
	link := domain.TxnLink{
		ID: "import-order-" + hash(v.key), Kind: domain.TxnLinkOrderGroup, Note: v.bought.Number,
		EnteredTotal: money.New(v.bought.Total, v.bought.Currency),
	}
	for _, t := range v.pay {
		link.TxnIDs = append(link.TxnIDs, t.ID)
	}
	done.LinkID = link.ID
	return kernel.Put(tx, kernel.TxnLinks, link)
}

// arrived finishes a receipt that waited for a payment: t, which its import just booked.
func (w waiting) arrived(tx *kernel.Tx, t domain.Transaction, before domain.Transaction) error {
	in, err := open(tx, w.importID)
	if err != nil {
		return err
	}
	l := in.line(w.lineID)
	if l == nil || l.Done == nil || !l.Done.Waits {
		return fmt.Errorf("%w: receipt %q", kernel.ErrConflict, w.id())
	}
	l.Done.State, l.Done.Waits, l.Done.TransactionID = StateHere, false, t.ID
	l.Done.Divided = []wasDivided{{
		ID: t.ID, Payee: before.Payee, CategoryID: before.CategoryID, Reviewed: before.Reviewed, Print: dividedPrint(t), Named: t.Payee,
	}}
	in.Counts.Left--
	in.Counts.Here++
	in.Waiting--
	if in.AccountID == "" && in.Kind == Receipt {
		in.AccountID = t.AccountID
	}
	return in.save(tx)
}

// waitAgain lets receipts and orders wait whose payments are taken back with another import.
func waitAgain(tx *kernel.Tx, except string, gone map[string]bool) error {
	all, _, err := heads(tx)
	if err != nil {
		return err
	}
	for _, h := range all {
		if h.Kind == Statement || h.ID == except || !h.live() {
			continue
		}
		in, err := open(tx, h.ID)
		if err != nil {
			return err
		}
		before := in.Waiting
		for _, l := range in.lines {
			if done := l.Done; done != nil && done.State == StateHere && gone[done.TransactionID] {
				done.State, done.Waits, done.TransactionID, done.Divided, done.LinkID = StateLeft, true, "", nil, ""
				in.Counts.Left++
				in.Counts.Here--
				in.Waiting++
			}
		}
		if in.Waiting > before {
			if err := in.save(tx); err != nil {
				return err
			}
		}
	}
	return nil
}

// unbook takes back what a receipt or an order did to payments that were there, and returns how many
// stay as somebody has left them since.
func (done *outcome) unbook(tx *kernel.Tx) (kept int, err error) {
	for _, was := range done.Divided {
		stays, err := was.undo(tx)
		if err != nil {
			return 0, err
		}
		if stays {
			kept++
		}
	}
	if done.LinkID == "" {
		return kept, nil
	}
	_, err = kernel.Delete(tx, kernel.TxnLinks, done.LinkID)
	return kept, err
}

func (s service) FileRest(ctx context.Context, importID, categoryID string) (kernel.Receipt, error) {
	return s.change(ctx, "documents.file-rest", importID, func(tx *kernel.Tx, in *imported) error {
		if in.Kind != Receipt || len(in.lines) == 0 {
			return refuse("", ProblemDecision)
		}
		if err := categoryExists(tx, categoryID); err != nil {
			return err
		}
		l := &in.lines[0]
		rest, err := in.bought(*l).rest()
		if err != nil || rest == 0 {
			return err
		}
		p := in.purchaseOf(l)
		p.Parts = append(p.Parts, part{ID: l.ID + ".rest" + strconv.Itoa(len(p.Parts)+1), Amount: rest, CategoryID: &categoryID})
		return nil
	})
}

// purchaseOf returns the purchase of a line to change it.
func (in *imported) purchaseOf(l *line) *purchase {
	if l.Purchase == nil {
		l.Purchase = &purchase{Currency: in.Currency}
	}
	return l.Purchase
}

// partOf returns the part of a purchase with this id, or nil.
func (in *imported) partOf(id string) *part {
	for i := range in.lines {
		if p := in.lines[i].Purchase; p != nil {
			if x := p.part(id); x != nil {
				return x
			}
		}
	}
	return nil
}

func categoryExists(r kernel.Reader, id string) error {
	if id == "" {
		return nil
	}
	_, ok, err := kernel.Get(r, kernel.Categories, id)
	if err == nil && !ok {
		return refuse("category", ProblemCategory)
	}
	return err
}

// editPurchase changes a receipt, one of its parts, or an order. A new id adds a part to a receipt.
// A part has the sign it has on the receipt, and the whole purchase is money that leaves.
func (in *imported) editPurchase(w *world, e LineEdit) error {
	l := in.line(e.ID)
	if l == nil && in.Kind == Orders || strings.TrimSpace(e.ID) == "" {
		return fmt.Errorf("%w: line %q", kernel.ErrNotFound, e.ID)
	}
	whole := l != nil
	code := in.Currency
	if whole {
		code = in.bought(*l).Currency
	} else if len(in.lines) > 0 {
		code = in.bought(in.lines[0]).Currency
	}
	check := e
	check.FromAccountID = ""
	if !whole {
		check.Day = w.today // A part has no day of its own.
	}
	if err := w.checkEdit(domain.Account{Currency: code}, check); err != nil {
		return err
	}
	if !whole && e.CategoryID != "" {
		if cat, ok := w.category[e.CategoryID]; ok && !domain.CategoryFits(cat.Kind, false, false) {
			return refuse("category", ProblemCategory)
		}
	}
	text, category := strings.Join(strings.Fields(e.Text), " "), e.CategoryID
	if whole {
		if e.Amount.Amount > 0 {
			return refuse("amount", ProblemAmount)
		}
		l.Edit, l.Decided = &edit{Day: dateutil.CalendarDayUTC(e.Day), Text: text, Amount: e.Amount.Amount}, nil
		return nil
	}
	x := in.partOf(e.ID)
	if x == nil {
		p := in.purchaseOf(&in.lines[0])
		p.Parts = append(p.Parts, part{ID: e.ID})
		x = &p.Parts[len(p.Parts)-1]
	}
	x.Text, x.Amount, x.CategoryID, x.ProposedID = text, e.Amount.Amount, &category, ""
	return nil
}
