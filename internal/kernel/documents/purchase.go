// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/receiptsplit"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// purchase is one purchase as a receipt or a list of orders tells it. An import of a receipt has one
// line with a purchase, a list of orders one for each order. Amounts are above zero for something
// bought.
type purchase struct {
	Shop string `json:"shop,omitempty"`
	// Goods is what an order is called: the first things in it.
	Goods    string    `json:"goods,omitempty"`
	Number   string    `json:"number,omitempty"` // of the order
	Day      time.Time `json:"day,omitzero"`
	Total    int64     `json:"total"`
	Currency string    `json:"currency"`
	Parts    []part    `json:"parts,omitempty"`
}

// part is one line of a receipt or one article of an order.
type part struct {
	ID         string  `json:"id"`
	Text       string  `json:"text,omitempty"`
	Amount     int64   `json:"amount"`
	CategoryID *string `json:"category,omitempty"` // as a person chose it
	ProposedID string  `json:"proposed,omitempty"` // proposed by an AI service, not accepted yet
}

func (p purchase) name() string { return cmp.Or(p.Shop, p.Goods) }

// rest is what the parts leave open up to the total.
func (p purchase) rest() (int64, error) {
	sum := int64(0)
	for _, x := range p.Parts {
		var err error
		if sum, err = money.Add(sum, x.Amount); err != nil {
			return 0, err
		}
	}
	return money.Sub(p.Total, sum)
}

func (p *purchase) part(id string) *part {
	at := slices.IndexFunc(p.Parts, func(x part) bool { return x.ID == id })
	if at < 0 {
		return nil
	}
	return &p.Parts[at]
}

// bought returns the purchase of a line after a person corrected it.
func (in *imported) bought(l line) purchase {
	p := purchase{Currency: in.Currency}
	if l.Purchase != nil {
		p = *l.Purchase
	}
	if l.Edit != nil {
		p.Day, p.Total = l.Edit.Day, -l.Edit.Amount
		if in.Kind == Receipt {
			p.Shop = l.Edit.Text
		} else {
			p.Goods = l.Edit.Text
		}
	}
	return p
}

// brought returns the purchase of a receipt, or the one payment that another import brought in.
func (in *imported) brought() *purchase {
	if in.Kind == Receipt && len(in.lines) == 1 {
		p := in.bought(in.lines[0])
		return &p
	}
	out := in.Only
	for _, l := range in.lines {
		if l.Done == nil || l.Done.State != StateNew || l.Done.Amount == nil {
			continue
		}
		if out != nil {
			return nil
		}
		out = &purchase{Shop: l.Done.Text, Day: l.Done.Day, Total: -*l.Done.Amount, Currency: l.Done.Currency}
		if in.Kind == Statement { // It is in the currency of the account, whatever else the file said.
			out.Currency = l.Done.Foreign
		}
	}
	return out
}

// tell adds the one payment of the import, or nil. Its currency is only kept when it is not the given one,
// that of the account.
func (r *Row) tell(p *purchase, currency string) {
	if p == nil {
		return
	}
	r.Shop = p.name()
	if code := cmp.Or(p.Currency, currency); p.Total != 0 && code != "" {
		total := money.New(p.Total, code)
		r.Total = &total
	}
}

// sayPurchases is say for receipts and orders. Money that was spent leaves an account.
func (in *imported) sayPurchases() said {
	out := said{code: in.Currency}
	for _, l := range in.lines {
		p := in.bought(l)
		amount, err := money.Neg(p.Total)
		flaw := l.Bad
		if err != nil && flaw == "" {
			flaw = statement.BadAmount
		}
		read := statement.Line{
			Raw: l.Raw, Day: p.Day, Text: p.name(), Amount: amount, HasAmount: err == nil && p.Total != 0, Currency: p.Currency, Flaw: flaw,
		}
		switch {
		case l.Edit != nil:
			read.Flaw = ""
		case read.Flaw != "":
		case p.Total <= 0:
			read.Flaw = statement.BadAmount
		case p.Day.IsZero():
			read.Flaw = statement.BadDay
		case strings.TrimSpace(p.name()) == "":
			read.Flaw = statement.NoText
		}
		out.lines = append(out.lines, read)
	}
	return out
}

// purchaseKey names a purchase so that it gets the same name in another file: an order by its number,
// a receipt by its shop, day and total.
func (l line) purchaseKey(importID string) []string {
	p := l.Purchase
	switch {
	case l.Number == 0:
		return []string{"added", importID, l.ID}
	case p == nil:
		return []string{"purchase", "raw", words(l.Raw)}
	case p.Number != "":
		return []string{"purchase", "order", words(p.Shop), words(p.Number)}
	}
	return []string{"purchase", words(p.name()), day(p.Day), strconv.FormatInt(p.Total, 10), p.Currency}
}

// partCategory is what a person chose for a part, else what the household's rules say about it.
func (w *world) partCategory(x part, code string) string {
	if x.CategoryID != nil {
		id := *x.CategoryID
		if cat, ok := w.category[id]; ok && !domain.CategoryFits(cat.Kind, false, false) {
			return ""
		}
		return id
	}
	abs, err := money.Abs(x.Amount)
	if err != nil {
		return w.categoryNamed(x.Text, -1)
	}
	neg, err := money.Neg(abs)
	if err != nil {
		return w.categoryNamed(x.Text, -1)
	}
	filed, _ := w.filer.File(domain.Transaction{Desc: x.Text, Amount: money.New(neg, code)})
	return cmp.Or(filed.CategoryID, w.categoryNamed(x.Text, -1))
}

// partChoseCategory reports whether a person chose or accepted categoryID on any part of p.
func partChoseCategory(p purchase, categoryID string) bool {
	for _, x := range p.Parts {
		if x.CategoryID != nil && *x.CategoryID == categoryID {
			return true
		}
	}
	return false
}

// divide files a payment by the parts of a purchase. What the parts leave open, and parts without a
// category, stay in the category of the payment, so that the parts always come to its amount
// (receiptsplit.Propose).
func (w *world) divide(t domain.Transaction, p purchase) domain.Transaction {
	if strings.TrimSpace(t.Payee) == "" {
		t.Payee = p.Shop
	}
	before := t
	t.Reviewed = true
	items := make([]receiptsplit.LineItem, 0, len(p.Parts))
	for _, x := range p.Parts {
		items = append(items, receiptsplit.LineItem{Name: x.Text, CategoryID: w.partCategory(x, p.Currency), Amount: money.New(x.Amount, p.Currency)})
	}
	proposal, ok := receiptsplit.Propose(items, receiptsplit.Target{Amount: t.Amount, CategoryID: t.CategoryID}, nil)
	switch {
	case !ok:
	case len(proposal.Splits) == 1:
		t.SetCategory(proposal.Splits[0].CategoryID)
		if t.CategoryID != "" && !partChoseCategory(p, t.CategoryID) {
			t.Reviewed = before.Reviewed && t.CategoryID == before.CategoryID
		}
	default:
		t.SetSplits(proposal.Splits)
	}
	return t
}

// sheet is a receipt as a page shows it.
func (c compared) sheet(in *imported) *ReceiptSheet {
	if in.Kind != Receipt || len(in.lines) == 0 {
		return nil
	}
	p := in.bought(in.lines[0])
	out := &ReceiptSheet{Shop: p.Shop, Day: p.Day, Total: money.New(p.Total, p.Currency), Rest: money.Zero(p.Currency)}
	if rest, err := p.rest(); err == nil {
		out.Rest = money.New(rest, p.Currency)
	}
	for _, x := range p.Parts {
		l := ReceiptLine{ID: x.ID, Text: x.Text, CategoryID: c.world.partCategory(x, p.Currency), Amount: money.New(x.Amount, p.Currency)}
		l.Category = c.world.category[l.CategoryID].Name
		if l.CategoryID == "" && x.ProposedID != "" {
			if cat, ok := c.world.category[x.ProposedID]; ok {
				l.ProposedCategoryID, l.ProposedCategory = cat.ID, cat.Name
			}
		}
		out.Lines = append(out.Lines, l)
	}
	return out
}

// spent returns how much a transaction took out of its account, above zero for a payment.
func (w *world) spent(t domain.Transaction) (int64, bool) {
	account, ok := w.account[t.AccountID]
	out, err := money.Mul(t.Amount.Amount, -account.InflowSign())
	return out, ok && err == nil && out > 0
}
