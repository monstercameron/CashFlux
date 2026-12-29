// SPDX-License-Identifier: MIT

package documents

import (
	"slices"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importdraft"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/moneyback"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
)

// plan fills in what each new line will be booked as. The review shows it and Add books it, so that
// they cannot differ.
func (w *world) plan(in *imported, verdicts []verdict) {
	account := w.account[in.AccountID]
	for i := range verdicts {
		v := &verdicts[i]
		if in.Kind != Statement {
			w.planPurchase(in, v)
			continue
		}
		if v.state != StateNew {
			continue
		}
		v.plan = domain.Transaction{
			ID: bookedID(v.key), AccountID: account.ID, Date: v.said.Day, Desc: v.said.Text,
			Amount: money.New(v.booked, v.said.Currency), Source: domain.TxnSourceImported, SourceDocID: in.ID,
		}
		if v.line.Number == 0 {
			v.plan.Source = domain.TxnSourceManual
		}
		if other := v.other(w); other != nil {
			v.plan.Payee = other.Name
			v.plan.JoinTransfer(other.ID, "import-group-"+hash(v.key))
			v.plan.Reviewed = true
			continue
		}
		if v.waiting != nil {
			w.categorize(v, account)
			v.bare, v.plan = v.plan, w.divide(v.plan, v.waiting.bought)
			continue
		}
		w.file(v, account)
	}
}

// file categorizes a payment, or files it where a person always did.
func (w *world) file(v *verdict, account domain.Account) {
	w.categorize(v, account)
	if v.plan.CategoryID == "" && v.line.CategoryID == nil && ruleapply.Concerns(v.plan) && !v.plan.ExcludeFromReports {
		w.suggest(v)
	}
}

// planPurchase fills in what a receipt or an order does to its payment, or books when a person said
// from which account it was paid. An order that was charged in parts divides none of them, because
// nothing says what was in which.
func (w *world) planPurchase(in *imported, v *verdict) {
	switch {
	case len(v.pay) == 1:
		v.after = []domain.Transaction{w.divide(v.pay[0], v.bought)}
	case v.payer != nil:
		source := domain.TxnSourceImported
		if in.Kind == Receipt {
			source = domain.TxnSourceScanned
		}
		v.booked = v.said.Amount * v.payer.InflowSign()
		t := domain.Transaction{
			ID: bookedID(v.key), AccountID: v.payer.ID, Date: v.said.Day, Desc: v.said.Text, Source: source, SourceDocID: in.ID,
			Amount: money.New(v.booked, v.payer.Currency),
		}
		t, _ = w.filer.File(t)
		v.plan = w.divide(t, v.bought)
	}
}

// other returns the account on the other side of a transfer, or nil.
func (v *verdict) other(w *world) *domain.Account {
	if v.with != nil {
		if a, ok := w.account[v.with.AccountID]; ok {
			return &a
		}
	}
	return v.to
}

// categorize uses what the person chose, then what the household's rules say, then the category in the
// file if the household has one of that name.
func (w *world) categorize(v *verdict, account domain.Account) {
	if v.line.CategoryID != nil {
		v.plan.CategoryID = *v.line.CategoryID
	}
	v.plan, _ = w.filer.File(v.plan)
	switch {
	case v.line.CategoryID != nil:
		v.plan.CategoryID, v.plan.MoneyBack = "", false
		w.under(&v.plan, *v.line.CategoryID)
		v.plan.MoneyBack = v.plan.MoneyBack && !v.line.AsIncome
		if *v.line.CategoryID != "" {
			v.plan.Reviewed = true
		}
	case importdraft.IsLikelyCardRepayment(account, v.said.Text, v.said.Amount):
		// Money that pays off a card is no income, also while its other side is not known (#276).
		v.plan.ExcludeFromReports, v.plan.CategoryID, v.plan.MoneyBack = true, "", false
		if !slices.Contains(v.plan.Tags, cardPayment) {
			v.plan.Tags = append(slices.Clone(v.plan.Tags), cardPayment)
		}
	case v.plan.CategoryID == "" && v.said.Category != "":
		w.under(&v.plan, w.categoryNamed(v.said.Category, v.said.Amount))
	}
	if cat, ok := w.category[v.plan.CategoryID]; ok && !v.plan.CategoryFits(cat.Kind) {
		v.plan.CategoryID = ""
	}
}

// under files a payment that is not in the books yet. What comes in under a category for spending is money back.
func (w *world) under(t *domain.Transaction, categoryID string) {
	moneyback.File(t, categoryID, w.account[t.AccountID], func(id string) (income, exists bool) {
		category, exists := w.category[id]
		return category.Kind == domain.KindIncome, exists
	})
}

// categoryNamed returns the category of a name that takes money going that way, or nothing.
func (w *world) categoryNamed(name string, amount int64) string {
	kind := domain.KindExpense
	if amount > 0 {
		kind = domain.KindIncome
	}
	best := ""
	for id, c := range w.category {
		if words(c.Name) == words(name) && c.Kind == kind && (best == "" || id < best) {
			best = id
		}
	}
	return best
}

// suggest files a line where a person always filed this payee. When that is not sure, the line has no
// category and waits for one: a guess here would be booked without anybody having said so.
func (w *world) suggest(v *verdict) {
	if habit, ok := w.habits.Of(v.plan); ok && habit.Sure {
		w.under(&v.plan, habit.CategoryID)
	}
}

// cardPayment is the tag of a payment on a card whose other side is not known.
const cardPayment = domain.CardPaymentTag

// print sums up what a person can change about a transaction, to notice that they did.
func print(t domain.Transaction) string { return importtrail.Print(t) }
