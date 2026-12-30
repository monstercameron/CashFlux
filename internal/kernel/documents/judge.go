// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/statement"
	"github.com/monstercameron/CashFlux/internal/transferpair"
)

// nearDays is how many days may lie between a payment as somebody wrote it down and as the bank
// booked it.
const nearDays = 5

// verdict is what becomes of one line, the way things are now. Model: formal/documents/Import.tla,
// whose Judge is judge.
type verdict struct {
	line   *line
	said   statement.Line
	before statement.Line // what the file said before a person corrected it
	key    string
	booked int64 // the amount as the account books it

	state   State
	doubt   Doubt
	problem Unreadable
	deleted time.Time
	others  []domain.Transaction
	id      string // the transaction it is
	// known: an earlier import had this very line, so it can never be a payment of its own. was says that
	// a person left it out of one.
	known, was bool
	// answer is the decision that holds, or nil.
	answer *decided
	// with is the transaction that becomes the other side of a transfer, and to the account where
	// that side is still to be booked.
	with *domain.Transaction
	to   *domain.Account
	// amends is the payment that is there when the line gives it another amount, as it is without that. keeps is
	// there with DoubtSettled: it is the line that has the older amount.
	amends *domain.Transaction
	keeps  bool
	// plan is the transaction to book for a new line, and bare the same before a receipt divided it.
	plan, bare domain.Transaction

	// waiting is the receipt that waited for this line, and receipts are those it may be.
	waiting  *waiting
	receipts []waiting

	// For a receipt or an order: what was bought, the payments it is for, those payments after it
	// divided them, the account it was paid from, and whether it waits for its payment.
	bought purchase
	pay    []domain.Transaction
	after  []domain.Transaction
	payer  *domain.Account
	waits  bool

	// back is there for a line that the bank called off while its payment is in the books, and denied for a payment
	// that another file says was called off.
	back   *tookBack
	denied *denied
}

// court decides about the lines of one import.
type court struct {
	*world
	in       *imported
	account  domain.Account
	verdicts []verdict
	claimed  map[string]bool // transactions that are one of the lines already
	from     time.Time       // the first day that the file covers
	until    time.Time       // and the last one
	format   string
	// earlier are the files before this one, and fates what became of the transactions in them.
	earlier []importtrail.File
	fates   map[string]fate
}

// judge compares every line with what is there. What is certain goes first, for all lines, so that no
// line is asked about a transaction that is another one. What is there comes before what was
// deleted: somebody may have deleted an entry and typed the payment in again.
func (w *world) judge(in *imported, s said) ([]verdict, error) {
	if in.Kind != Statement {
		return w.judgePurchases(in, s)
	}
	c := &court{world: w, in: in, account: w.account[in.AccountID], claimed: map[string]bool{}}
	_, known := w.account[in.AccountID]
	keys := in.keys(s)
	c.verdicts = make([]verdict, len(in.lines))
	for i := range in.lines {
		l := &in.lines[i]
		saidLine := s.lines[i]
		if saidLine.Flaw == "" && money.New(saidLine.Amount, c.account.Currency).ExceedsMax() {
			saidLine.Flaw = statement.BadAmount
		}
		v := verdict{line: l, said: saidLine, before: s.before[i], key: keys[i], booked: saidLine.Amount * c.account.InflowSign()}
		if d := l.Decided; d != nil && d.Said == signature(v.said) {
			v.answer = d
		}
		switch {
		case v.answer != nil && v.answer.Kind == Leave:
			v.state = StateLeft
		case !known && v.said.Flaw == "":
			v.state = StateNew // There is nothing to compare it with, and the account is a question.
		}
		c.verdicts[i] = v
	}
	if err := c.recognize(); err != nil {
		return nil, err
	}
	c.calledOff()
	c.from, c.until = c.span()
	c.format = in.format()
	if err := c.hear(s.reading.Turned); err != nil {
		return nil, err
	}
	c.unreadable()
	c.obey()
	c.remembered()
	c.equal()
	c.near()
	c.settling()
	c.rest()
	c.takenBack()
	c.world.unsettled = c.unsettled()
	return c.verdicts, nil
}

func (c *court) open(yield func(*verdict) bool) {
	for i := range c.verdicts {
		if c.verdicts[i].state == "" && !yield(&c.verdicts[i]) {
			return
		}
	}
}

func (c *court) here(v *verdict, id string) {
	v.state, v.doubt, v.id = StateHere, "", id
	c.claimed[id] = true
}

// recognize finds the lines that an earlier import had. A transaction is the line it was booked as
// before it is one that was only found to be it.
func (c *court) recognize() error {
	for v := range c.open {
		if own := bookedID(v.key); c.byID[own].ID != "" {
			c.here(v, own)
			v.known = true
		}
	}
	for v := range c.open {
		id, gone, at, err := c.became(v.key, c.claimed)
		if err != nil {
			return err
		}
		if id != "" {
			c.here(v, id)
			v.known = true
		} else if gone {
			v.doubt, v.deleted = DoubtDeleted, at // unless it is there under another id
		}
	}
	return nil
}

// calledOff leaves out what the bank itself says did not happen, such as a declined payment, unless a person
// says that it did.
func (c *court) calledOff() {
	for v := range c.open {
		if v.said.CalledOff != "" && (v.answer == nil || v.answer.Kind == TakeOut) && v.line.Edit == nil {
			v.state, v.doubt = StateLeft, ""
		}
	}
}

// unreadable asks about the lines that cannot be read, unless a person dealt with them before.
func (c *court) unreadable() {
	for v := range c.open {
		switch {
		case v.said.Flaw == "":
		case c.memory.left[v.key]:
			v.state = StateLeft
		default:
			v.state, v.doubt, v.problem = StateNeed, DoubtUnreadable, Unreadable(v.said.Flaw)
		}
	}
}

// obey follows what a person answered, as long as that is still possible.
func (c *court) obey() {
	for v := range c.open {
		if v.answer == nil {
			continue
		}
		t, there := c.byID[v.answer.TransactionID]
		there = there && !c.claimed[t.ID]
		switch v.answer.Kind {
		case Same:
			if found := c.waitingFor(v, v.answer.WaitingID); found != nil {
				v.state, v.waiting = StateNew, found
				c.claimed[found.id()] = true
				continue
			}
			if there && c.fits(v, t) {
				c.here(v, t.ID)
				continue
			}
			if _, keeps, ok := c.replaced(v, t); there && ok {
				c.settles(v, t, keeps)
				continue
			}
		case Transfer:
			if there && c.opposite(v, t) {
				v.state, v.with = StateNew, &t
				c.claimed[t.ID] = true
				continue
			}
			if to, ok := c.world.account[v.answer.AccountID]; ok && v.answer.TransactionID == "" && c.otherAccount(to) {
				v.state, v.to = StateNew, &to
				continue
			}
		case Separate:
			continue // It is compared with what came since, and new when nothing did.
		}
		v.answer = nil
	}
}

// fits reports whether a transaction can be the payment of a line: it has the amount, or a line of a file
// that it is had it.
func (c *court) fits(v *verdict, t domain.Transaction) bool {
	return !t.IsBalanceCheckpoint() && (t.AccountID == c.account.ID && t.Amount == money.New(v.booked, c.account.Currency) ||
		slices.ContainsFunc(c.saidOf(t), func(s saying) bool { return s.Amount == v.said.Amount }))
}

// beside reports whether a person said that a line is another payment than this one.
func (v *verdict) beside(t domain.Transaction) bool {
	return v.answer != nil && slices.Contains(v.answer.Beside, t.ID)
}

// seen returns the transactions that a person was asked about when they said that a line is a payment of
// its own, now or before. Another one that could be it was not shown, so it is still a question.
func (v *verdict) seen() []string {
	var out []string
	if v.answer != nil {
		out = slices.Clone(v.answer.Beside)
	}
	for _, t := range v.others {
		if !slices.Contains(out, t.ID) {
			out = append(out, t.ID)
		}
	}
	return out
}

// opposite reports whether a transaction can be the other side of a transfer with a line: the same
// money in another account, the other way, and not part of a transfer yet. Between two currencies it is about
// the same, as in the record of a payment.
func (c *court) opposite(v *verdict, t domain.Transaction) bool {
	other, ok := c.world.account[t.AccountID]
	if !ok || other.ID == c.account.ID || t.IsTransfer() || t.IsBalanceCheckpoint() || t.HasSplits() ||
		(t.Amount.Amount*other.InflowSign() > 0) == (v.said.Amount > 0) {
		return false
	}
	_, near, err := transferpair.Near(t.Amount, money.New(v.said.Amount, c.account.Currency), c.rates)
	return err == nil && near
}

func (c *court) otherAccount(a domain.Account) bool {
	return a.ID != c.account.ID && !a.Archived && a.Currency == c.account.Currency
}

func (c *court) names(t domain.Transaction) []string {
	out := []string{words(t.Desc)}
	if payee := words(t.Payee); payee != "" {
		out = append(out, payee)
	}
	return out
}

// anotherNumber reports whether the bank itself says that two lines are not the same payment.
func (c *court) anotherNumber(v *verdict, t domain.Transaction) bool {
	numbers := c.memory.banks[t.ID]
	return v.said.BankID != "" && len(numbers) > 0 && !slices.Contains(numbers, v.said.BankID)
}

// equal finds the lines that are there with the same day, amount and text. What a file has on another day
// is another payment, although somebody moved it to this one. Of lines that look the same,
// one whose transaction a person deleted comes last: it is asked about, and a new one would not be.
func (c *court) equal() {
	there := map[string][]domain.Transaction{}
	for _, t := range c.all {
		if t.AccountID == c.account.ID && !c.claimed[t.ID] && !t.IsBalanceCheckpoint() {
			for _, name := range c.names(t) {
				at := day(t.Date) + "|" + name
				there[at] = append(there[at], t)
			}
		}
	}
	for _, deleted := range []bool{false, true} {
		for v := range c.open {
			if (v.doubt == DoubtDeleted) != deleted {
				continue
			}
			for _, t := range there[day(v.said.Day)+"|"+words(v.said.Text)] {
				if !c.claimed[t.ID] && c.fits(v, t) && c.listed(v, t) && !c.anotherNumber(v, t) && !v.beside(t) {
					c.here(v, t.ID)
					break
				}
			}
		}
	}
}

// near finds the transactions that may be the payment of a line, as apart says. Each is offered to one
// line at a time, the nearest.
func (c *court) near() {
	byAmount := map[int64][]domain.Transaction{} // of the account or, where a file said it, of the line
	for _, t := range c.all {
		if c.claimed[t.ID] {
			continue
		}
		var amounts []int64
		if t.AccountID == c.account.ID && t.Amount.Currency == c.account.Currency {
			amounts = append(amounts, t.Amount.Amount)
		}
		for _, s := range c.saidOf(t) {
			amounts = append(amounts, s.Amount*c.account.InflowSign())
		}
		slices.Sort(amounts)
		for _, amount := range slices.Compact(amounts) {
			byAmount[amount] = append(byAmount[amount], t)
		}
	}
	var found []candidate
	for v := range c.open {
		for _, t := range byAmount[v.booked] {
			if days, ok := c.apart(v, t); ok && c.fits(v, t) && !v.beside(t) {
				found = append(found, candidate{v: v, t: t, days: days, named: slices.Contains(c.names(t), words(v.said.Text)), at: len(found)})
			}
		}
	}
	offer(DoubtSame, found)
}

// rest decides about the lines that are not there.
func (c *court) rest() {
	denied := c.deniedElsewhere()
	for v := range c.open {
		switch {
		case v.answer != nil && v.answer.Kind == Separate:
			v.state, v.doubt = StateNew, ""
		case v.doubt == DoubtDeleted:
			v.state = StateNeed
		case c.memory.left[v.key] || v.was:
			v.state = StateLeft
		case v.line.Number == 0:
			v.state = StateNew
		case c.isDenied(v, &denied):
			v.state, v.doubt = StateNeed, DoubtCalledOff
		case v.line.FromID != "":
			v.state = StateNew
		default:
			if v.receipts = c.receipts(v); len(v.receipts) > 0 {
				v.state, v.doubt = StateNeed, DoubtReceipt
			} else if v.others = c.transfers(v); len(v.others) > 0 {
				v.state, v.doubt = StateNeed, DoubtTransfer
			} else {
				v.state = StateNew
			}
		}
	}
	for i := range c.verdicts {
		if v := &c.verdicts[i]; v.state == StateNew && v.to == nil && v.with == nil && v.line.FromID != "" {
			if from, ok := c.world.account[v.line.FromID]; ok && c.otherAccount(from) {
				v.to = &from
			}
		}
	}
}

// transfers returns what may be the other side of a transfer. What has exactly the amount comes first.
func (c *court) transfers(v *verdict) []domain.Transaction {
	var out []domain.Transaction
	for _, t := range c.all {
		if !c.claimed[t.ID] && daysApart(v.said.Day, t.Date) <= nearDays && c.opposite(v, t) {
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(a, b domain.Transaction) int {
		return cmp.Or(compareBool(a.Amount.Currency != c.account.Currency, b.Amount.Currency != c.account.Currency),
			daysApart(v.said.Day, a.Date)-daysApart(v.said.Day, b.Date))
	})
	out = out[:min(len(out), 3)]
	if len(out) > 0 {
		c.claimed[out[0].ID] = true // The next line is asked about another one.
	}
	return out
}

func daysApart(a, b time.Time) int {
	days := int(a.Truncate(24*time.Hour).Sub(b.Truncate(24*time.Hour)) / (24 * time.Hour))
	return max(days, -days)
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// stamp names everything a review says, so that adding notices when it would say something else.
func stamp(in *imported, verdicts []verdict) string {
	parts := []string{in.ID, in.AccountID}
	for _, v := range verdicts {
		others := make([]string, len(v.others))
		for i, t := range v.others {
			others[i] = t.ID
		}
		for _, r := range v.receipts {
			others = append(others, r.id())
		}
		for _, t := range v.after {
			others = append(others, t.ID, print(t))
		}
		if v.amends != nil {
			others = append(others, print(*v.amends), "becomes", strconv.FormatInt(v.booked, 10))
		}
		if v.waits {
			others = append(others, "waits")
		}
		if v.denied != nil {
			others = append(others, v.denied.key)
		}
		parts = append(parts, v.line.ID, string(v.state), string(v.doubt), v.id, print(v.plan), strings.Join(others, ","), v.back.stamp())
	}
	return hash(parts...)
}
