// SPDX-License-Identifier: MIT

package assistant

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/catname"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/customfields"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/goalplan"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/plainname"
	ruledata "github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

const (
	// mostChanges is how many changes one proposal can have, and longestName how many letters a name in it.
	mostChanges, longestName = 20, 200
	// farthest is how many years from today the day of a proposed change can be.
	farthest = 5

	addPayment, addIncome = "add_payment", "add_income"
)

// wish is what the service fills in for a tool. Records are named by the refs of the sheet.
type wish struct {
	Title    string   `json:"title"`
	Day      string   `json:"day"`
	Amount   string   `json:"amount"`
	Name     string   `json:"name"`
	Category string   `json:"category"`
	Account  string   `json:"account"`
	Currency string   `json:"currency"`
	From     string   `json:"from"`
	To       string   `json:"to"`
	Goal     string   `json:"goal"`
	Payment  string   `json:"payment"`
	Payments []string `json:"payments"`
}

// offered are the changes the service can propose, with what they need to see. The texts are for a model.
var offered = []struct {
	name, says string
	needs      Share
	fields     []string
	optional   string
	// plan turns a wish into a change, and says false when it does not make sense.
	plan func(*books, draft, wish) (domain.AIChange, bool, error)
}{
	{"add_task", "Propose a to-do.", Totals, []string{"title"}, "day", (*books).planTask},
	{addPayment, "Propose to record money that was spent. The amount is above zero, in the currency that the person named. Choose an account in that currency, and ask when there is none.", Detail, []string{"name", "amount", "currency", "day", "account"}, "", (*books).planPayment},
	{addIncome, "Propose to record money that came in. The amount is above zero, in the currency that the person named. Choose an account in that currency, and ask when there is none.", Detail, []string{"name", "amount", "currency", "day", "account"}, "", (*books).planIncome},
	{"set_category", "Propose another category for a payment.", Detail, []string{"payment", "category"}, "", (*books).planCategory},
	{"merge_payments", "Propose to keep only one of several entries of the same payment.", Detail, []string{"payments"}, "", (*books).planMerge},
	{"add_rule", "Propose to always put payments whose name contains some words into a category.", Detail, []string{"name", "category"}, "", (*books).planRule},
	{"move_money", "Propose to record a transfer between two own accounts. The amount is in the currency of the first.", Detail, []string{"from", "to", "amount", "day"}, "", (*books).planTransfer},
	{"set_balance", "Propose to correct the balance of an account, written as in the data.", Detail, []string{"account", "amount"}, "", (*books).planBalance},
	{"set_aside", "Propose to set money of an account aside for a goal. The amount is in the currency of the account.", Detail, []string{"goal", "account", "amount"}, "", (*books).planAside},
}

var fieldSays = map[string]string{
	"title": "What to do, in the language of the person", "day": "A day as YYYY-MM-DD", "amount": "A decimal number such as 12.50", "currency": "The three-letter code of the currency of the amount",
	"name": "The name of the shop or person", "category": "The name of a category in the data", "account": "The ref of an account",
	"from": "The ref of an account", "to": "The ref of an account", "goal": "The ref of a goal", "payment": "The ref of a payment",
	"payments": "The refs of the payments",
}

// tools lists what the service may ask for, which is never more than what it is allowed to see.
func (b *books) tools(s subject) ([]aidesk.Tool, error) {
	if s.kind == ForHelper {
		return nil, nil
	}
	entries, err := b.takesEntries()
	if err != nil {
		return nil, err
	}
	var out []aidesk.Tool
	if s.share == Totals {
		out = append(out, aidesk.Tool{Name: needsPayments, Says: "Say that the question needs single payments, bills or accounts.", Input: schema(nil, "")})
	}
	for _, t := range offered {
		if s.proposes && covers(s.share, t.needs) && (entries || t.name != addPayment && t.name != addIncome) {
			out = append(out, aidesk.Tool{Name: t.name, Says: t.says, Input: schema(t.fields, t.optional)})
		}
	}
	return out, nil
}

// takesEntries reports whether a payment can be added with what a proposal says of it. When the household
// has a field of its own that every payment needs, only a person can fill it in.
func (b *books) takesEntries() (bool, error) {
	fields, err := kernel.List(b.r, kernel.CustomFields)
	return !slices.ContainsFunc(fields, func(d customfields.Def) bool { return d.EntityType == "transaction" && d.Required }), err
}

func schema(fields []string, optional string) json.RawMessage {
	properties := map[string]any{}
	all := fields
	if optional != "" {
		all = append(slices.Clone(fields), optional)
	}
	for _, field := range all {
		one := map[string]any{"type": "string", "description": fieldSays[field]}
		if field == "payments" {
			one = map[string]any{"type": "array", "items": map[string]string{"type": "string"}, "description": fieldSays[field]}
		}
		properties[field] = one
	}
	required := fields
	if required == nil {
		required = []string{}
	}
	raw, err := json.Marshal(map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false})
	if err != nil {
		return nil // strings and lists always have a JSON form
	}
	return raw
}

// propose turns what the service asked for into a proposal. What makes no sense, what was not offered
// and what is there twice is left out. needsMore says that it asked to see single payments.
func (b *books) propose(d draft, conversationID string, calls []aidesk.Call) (out domain.AIProposal, needsMore bool, err error) {
	out = domain.AIProposal{ID: kernel.NewID(), ConversationID: conversationID}
	seen := map[string]bool{}
	for _, call := range calls {
		if !slices.ContainsFunc(d.request.Tools, func(t aidesk.Tool) bool { return t.Name == call.Tool }) {
			continue
		}
		if call.Tool == needsPayments {
			needsMore = true
			continue
		}
		var w wish
		if key := call.Tool + string(call.Input); seen[key] || len(out.Changes) == mostChanges || json.Unmarshal(call.Input, &w) != nil {
			continue
		} else {
			seen[key] = true
		}
		for _, t := range offered {
			if t.name != call.Tool {
				continue
			}
			change, ok, err := t.plan(b, d, w)
			if err != nil {
				return out, false, err
			}
			if !ok {
				continue
			}
			change.ID = kernel.NewID()
			if change.Seen, err = b.see(change); err != nil {
				return out, false, err
			}
			out.Changes = append(out.Changes, change)
		}
	}
	return out, needsMore, nil
}

// line makes a name the service wrote fit for one line.
func line(text string) string {
	text = strings.Join(strings.Fields(plainname.Clean(text)), " ")
	if letters := []rune(text); len(letters) > longestName {
		text = string(letters[:longestName])
	}
	return text
}

func (b *books) dayOf(text string) (time.Time, bool) {
	day, err := time.Parse(time.DateOnly, strings.TrimSpace(text))
	near := err == nil && day.After(b.Today.AddDate(-farthest, 0, 0)) && day.Before(b.Today.AddDate(farthest, 0, 0))
	return day, near
}

// minorOf reads an amount as every amount field does. The service writes it as the person did, so "12,50" is an amount
// too. One that could mean two amounts or has the sign of another currency is none.
func (b *books) minorOf(text, code string) (int64, error) {
	units := b.Rates.TwoDecimals
	pointed, err := money.PointDecimals(text, units.Decimals(code))
	if err != nil {
		return 0, err
	}
	return units.ReadTyped(pointed, code)
}

// priceOf reads an amount above zero in a currency.
func (b *books) priceOf(text, code string) (money.Money, bool) {
	minor, err := b.minorOf(text, code)
	amount := money.New(minor, code)
	return amount, err == nil && amount.IsPositive() && !amount.ExceedsMax()
}

func (b *books) accountOf(d draft, ref string) (domain.Account, bool) {
	if !strings.HasPrefix(ref, "a") {
		return domain.Account{}, false
	}
	account, ok := b.Account(d.refs[ref])
	return account, ok && !account.Archived
}

func (b *books) paymentOf(d draft, ref string) (domain.Transaction, bool) {
	if !strings.HasPrefix(ref, "p") {
		return domain.Transaction{}, false
	}
	return b.transaction(d.refs[ref])
}

func (b *books) transaction(id string) (domain.Transaction, bool) {
	at := slices.IndexFunc(b.Transactions, func(t domain.Transaction) bool { return t.ID == id })
	if at < 0 || id == "" {
		return domain.Transaction{}, false
	}
	return b.Transactions[at], true
}

// categoryOf returns the only category that is sent under a name.
func (b *books) categoryOf(name string) (domain.Category, bool) {
	var found domain.Category
	n := 0
	for _, c := range b.categories {
		if catname.EqualNames(clean(c.Name), name) {
			found = c
			n++
		}
	}
	return found, n == 1
}

func (b *books) planTask(_ draft, w wish) (domain.AIChange, bool, error) {
	fact := Fact{Kind: ChangeTask, Name: line(w.Title)}
	ok := fact.Name != ""
	if w.Day != "" {
		var near bool
		fact.Day, near = b.dayOf(w.Day)
		ok = ok && near
	}
	return domain.AIChange{Says: storedFact(fact)}, ok, nil
}

func (b *books) planPayment(d draft, w wish) (domain.AIChange, bool, error) {
	return b.planEntry(ChangePayment, d, w)
}

func (b *books) planIncome(d draft, w wish) (domain.AIChange, bool, error) {
	return b.planEntry(ChangeIncome, d, w)
}

func (b *books) planEntry(kind FactKind, d draft, w wish) (domain.AIChange, bool, error) {
	account, ok := b.accountOf(d, w.Account)
	if !ok || w.Currency != "" && !currency.Fits(w.Currency, account.Currency) {
		return domain.AIChange{}, false, nil
	}
	amount, priced := b.priceOf(w.Amount, account.Currency)
	day, near := b.dayOf(w.Day)
	name := line(w.Name)
	return domain.AIChange{Says: storedFact(Fact{Kind: kind, Name: name, Other: account.Name, Amount: amount, Day: day}), AccountID: account.ID},
		priced && near && name != "", nil
}

func (b *books) planCategory(d draft, w wish) (domain.AIChange, bool, error) {
	t, found := b.paymentOf(d, w.Payment)
	category, known := b.categoryOf(w.Category)
	if !found || !known || len(t.Splits) > 0 || t.CategoryID == category.ID || !b.offers(t, category) {
		return domain.AIChange{}, false, nil
	}
	amount, err := t.Amount.AbsChecked()
	return domain.AIChange{TransactionIDs: []string{t.ID}, CategoryID: category.ID, Says: storedFact(Fact{Kind: ChangeCategory, Name: shop(t),
		Other: category.Name, Was: b.names[t.CategoryID], Amount: amount, Day: dateutil.CalendarDayUTC(t.Date)})}, err == nil, nil
}

// offers says whether Transactions offers a category for a payment.
func (b *books) offers(t domain.Transaction, category domain.Category) bool {
	return t.TakesCategory() && slices.Contains(t.CategoryKinds(domain.IsRefund(b.links, t.ID)), category.Kind)
}

// planMerge only takes the entries that Duplicates suggests to merge.
func (b *books) planMerge(d draft, w wish) (domain.AIChange, bool, error) {
	var ids []string
	for _, ref := range w.Payments {
		t, ok := b.paymentOf(d, ref)
		if !ok || slices.Contains(ids, t.ID) {
			return domain.AIChange{}, false, nil
		}
		ids = append(ids, t.ID)
	}
	first, ok, err := b.copies(ids)
	if err != nil || !ok {
		return domain.AIChange{}, false, err
	}
	amount, err := first.Amount.AbsChecked()
	return domain.AIChange{TransactionIDs: ids, Says: storedFact(Fact{Kind: ChangeMerge, Name: shop(first), Amount: amount, Count: len(ids),
		Day: dateutil.CalendarDayUTC(first.Date)})}, err == nil, nil
}

// copies says whether entries are those that Duplicates suggests to merge of an open group, and returns the
// first of them.
func (b *books) copies(ids []string) (domain.Transaction, bool, error) {
	all, err := kernelread.KeptCopies(b.r)
	if err != nil {
		return domain.Transaction{}, false, err
	}
	for _, group := range kernelread.Open(all) {
		var of []string
		suggested := group.Suggested()
		for _, entry := range suggested {
			of = append(of, entry.ID())
		}
		if len(of) == len(ids) && len(ids) > 1 && !slices.ContainsFunc(ids, func(id string) bool { return !slices.Contains(of, id) }) {
			return suggested[0].From, true, nil
		}
	}
	return domain.Transaction{}, false, nil
}

// planRule leaves out a rule that is there already, as the form of a rule refuses it.
func (b *books) planRule(_ draft, w wish) (domain.AIChange, bool, error) {
	category, known := b.categoryOf(w.Category)
	name := line(w.Name)
	if !known || name == "" {
		return domain.AIChange{}, false, nil
	}
	there, err := b.hasRule(name, category.ID)
	return domain.AIChange{CategoryID: category.ID, Says: storedFact(Fact{Kind: ChangeRule, Name: name, Other: category.Name})}, !there, err
}

// hasRule reports whether a rule puts what has some words in its name into a category.
func (b *books) hasRule(words, categoryID string) (bool, error) {
	all, err := kernel.List(b.r, kernel.Rules)
	return err == nil && ruledata.Known(all, ruledata.Rule{SetCategoryID: categoryID}.WithLimits(ruledata.Limits{Text: words})), err
}

func (b *books) planTransfer(d draft, w wish) (domain.AIChange, bool, error) {
	from, ok := b.accountOf(d, w.From)
	to, there := b.accountOf(d, w.To)
	if !ok || !there || from.ID == to.ID || !transfer.CanReceive(from) || !transfer.CanReceive(to) {
		return domain.AIChange{}, false, nil
	}
	may, err := b.mayLeave(from.ID)
	if err != nil {
		return domain.AIChange{}, false, err
	}
	amount, priced := b.priceOf(w.Amount, from.Currency)
	day, near := b.dayOf(w.Day)
	if !may || !priced || !near {
		return domain.AIChange{}, false, nil
	}
	arrives, ok, err := b.arrives(amount, to)
	return domain.AIChange{AccountID: from.ID, ToAccountID: to.ID, Says: storedFact(Fact{Kind: ChangeTransfer, Name: from.Name, Other: to.Name, Amount: amount, Than: arrives, Day: day})},
		ok, err
}

// arrives is what comes into an account in another currency at the saved rate, and zero into one of the
// same. It is false without a rate, and when so little is moved that nothing would arrive: then the
// money cannot be moved without a person who says what arrived.
func (b *books) arrives(amount money.Money, to domain.Account) (money.Money, bool, error) {
	if amount.Currency == to.Currency {
		return money.Money{}, true, nil
	}
	if !b.Rates.Has(amount.Currency) || !b.Rates.Has(to.Currency) {
		return money.Money{}, false, nil
	}
	out, err := b.Rates.Convert(amount, to.Currency)
	return out, err == nil && out.IsPositive() && !out.ExceedsMax(), err
}

// planBalance reads a balance as it is written in the data, where what is owed is below zero.
func (b *books) planBalance(d draft, w wish) (domain.AIChange, bool, error) {
	account, ok := b.accountOf(d, w.Account)
	minor, err := b.minorOf(w.Amount, account.Currency)
	if !ok || err != nil {
		return domain.AIChange{}, false, nil
	}
	now, err := b.size(account)
	if err != nil {
		return domain.AIChange{}, false, err
	}
	target := money.New(minor, account.Currency)
	if target.ExceedsMax() {
		return domain.AIChange{}, false, nil
	}
	if account.IsLiability() {
		target, err = target.NegChecked()
		if err != nil {
			return domain.AIChange{}, false, err
		}
	}
	return domain.AIChange{AccountID: account.ID, Says: storedFact(Fact{Kind: ChangeBalance, Name: account.Name, Amount: target, Than: now})},
		!target.IsNegative() && !now.IsNegative() && target.Amount != now.Amount, nil
}

// size is the balance of an account, or what is owed on it. It is below zero for an overdrawn account and
// for a debt that was paid too much.
func (b *books) size(account domain.Account) (money.Money, error) {
	balance, err := b.stated(account)
	if err != nil || !account.IsLiability() {
		return balance, err
	}
	return balance.NegChecked()
}

func (b *books) planAside(d draft, w wish) (domain.AIChange, bool, error) {
	account, ok := b.accountOf(d, w.Account)
	goal, found := b.Goal(d.refs[w.Goal])
	if !ok || !found || !strings.HasPrefix(w.Goal, "g") {
		return domain.AIChange{}, false, nil
	}
	amount, priced := b.priceOf(w.Amount, account.Currency)
	return domain.AIChange{AccountID: account.ID, GoalID: goal.ID, Says: storedFact(Fact{Kind: ChangeGoal, Name: goal.Name, Other: account.Name, Amount: amount})},
		priced && b.takesAside(goal.Goal, account), nil
}

// takesAside reports whether Goals lets somebody set money of an account aside for a goal: it saves and does
// not pay off a debt, the account can hold money for goals, and there is a rate between the two. How much the
// account can give is left to the command, because a change before it can bring the money.
func (b *books) takesAside(goal domain.Goal, account domain.Account) bool {
	holder, holds := b.Holder(account.ID)
	_, pays := goalplan.DebtOf(goal, b.Accounts)
	_, err := b.Rates.Convert(money.Zero(account.Currency), goal.TargetAmount.Currency)
	return holds && len(holder.Room.Missing) == 0 && !goal.Archived && !pays && err == nil
}
