// SPDX-License-Identifier: MIT

package documents

import (
	"encoding/json"
	"slices"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/extract"
	"github.com/monstercameron/CashFlux/internal/importdraft"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/ruleapply"
)

// plan fills in what each new line will be booked as. The review shows it and Add books it, so that
// they cannot differ.
func (w *world) plan(in *imported, verdicts []verdict) {
	account := w.account[in.AccountID]
	var without []*verdict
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
			Amount: money.New(v.booked, account.Currency), Source: domain.TxnSourceImported, SourceDocID: in.ID,
		}
		if v.line.Number == 0 {
			v.plan.Source = domain.TxnSourceManual
		}
		if other := v.other(w); other != nil {
			v.plan.TransferAccountID, v.plan.Payee, v.plan.TransferGroupID = other.ID, other.Name, "import-group-"+hash(v.key)
			v.plan.Reviewed = true
			continue
		}
		w.categorize(v, account)
		if v.waiting != nil {
			v.bare, v.plan = v.plan, w.divide(v.plan, v.waiting.bought)
			continue
		}
		if v.plan.CategoryID == "" && v.line.CategoryID == nil && ruleapply.Concerns(v.plan) && !v.plan.ExcludeFromReports {
			without = append(without, v)
		}
	}
	w.suggest(without, account)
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
		v.plan.CategoryID = *v.line.CategoryID
		if *v.line.CategoryID != "" {
			v.plan.Reviewed = true
		}
	case importdraft.IsLikelyCardRepayment(account, v.said.Text, v.said.Amount):
		// Money that pays off a card is no income, also while its other side is not known (#276).
		v.plan.ExcludeFromReports, v.plan.CategoryID = true, ""
		if !slices.Contains(v.plan.Tags, cardPayment) {
			v.plan.Tags = append(slices.Clone(v.plan.Tags), cardPayment)
		}
	case v.plan.CategoryID == "" && v.said.Category != "":
		v.plan.CategoryID = w.categoryNamed(v.said.Category, v.said.Amount)
	}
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

// suggest finds categories by how similar payments were filed before.
func (w *world) suggest(verdicts []*verdict, account domain.Account) {
	if len(verdicts) == 0 {
		return
	}
	decimals := currency.Decimals(account.Currency)
	rows := make([]extract.Row, len(verdicts))
	for i, v := range verdicts {
		rows[i] = extract.Row{ID: strconv.Itoa(i), Description: v.said.Text, Amount: money.FormatMinor(v.said.Amount, decimals)}
	}
	categories := make([]domain.Category, 0, len(w.category))
	for _, c := range w.category {
		categories = append(categories, c)
	}
	slices.SortFunc(categories, func(a, b domain.Category) int { return compareBool(a.ID > b.ID, a.ID < b.ID) })
	for i, row := range importdraft.SuggestLocal(rows, nil, categories, w.all, decimals) {
		if row.Category != "" {
			verdicts[i].plan.CategoryID = w.categoryNamed(row.Category, verdicts[i].said.Amount)
		}
	}
}

// cardPayment is the tag of a payment on a card whose other side is not known.
const cardPayment = "card-payment"

// print sums up what a person can change about a transaction, to notice that they did.
func print(t domain.Transaction) string {
	raw, err := json.Marshal([]any{
		t.AccountID, day(t.Date), t.Payee, t.Desc, t.CategoryID, t.Amount, t.Splits, t.TransferAccountID, t.Tags, t.Owners(),
		t.Note, t.Custom, t.GoalID, t.ExcludeFromReports,
	})
	if err != nil {
		return "" // A value that cannot be written cannot have been read either.
	}
	return hash(string(raw))
}
