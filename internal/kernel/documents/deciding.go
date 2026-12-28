// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// change runs a command that changes an unfinished import. A repeated command that changes nothing
// writes nothing.
func (s service) change(ctx context.Context, name, importID string, apply func(tx *kernel.Tx, in *imported) error) (kernel.Receipt, error) {
	return s.do(ctx, name, func(tx *kernel.Tx) error {
		in, err := openReview(tx, importID)
		if err != nil {
			return err
		}
		if err := apply(tx, in); err != nil {
			return err
		}
		return in.save(tx)
	})
}

func (s service) Answer(ctx context.Context, importID string, question QuestionKind, choice string) (kernel.Receipt, error) {
	return s.change(ctx, "documents.answer", importID, func(tx *kernel.Tx, in *imported) error {
		c, err := s.compare(tx, in, tx.Now())
		if err != nil {
			return err
		}
		at := slices.IndexFunc(c.questions, func(q Question) bool {
			return q.Kind == question && slices.ContainsFunc(q.Options, func(o Choice) bool { return o.ID == choice })
		})
		if at < 0 {
			return refuse(string(question), ProblemChoice)
		}
		switch question {
		case QuestionAccount:
			in.AccountID = choice
			return in.useFormat(tx)
		case QuestionReceipt:
			return in.readAs(tx, choice == Yes, cmp.Or(c.account.Currency, in.Currency, c.world.base), c.world.units)
		case QuestionSums:
			choice = strconv.FormatInt(c.miss(in), 10)
		case QuestionWord:
			means, word, _ := strings.Cut(choice, ":")
			question, choice = question+QuestionKind(":"+word), means
		}
		if in.Answers == nil {
			in.Answers = map[QuestionKind]string{}
		}
		in.Answers[question] = c.reads(question, choice)
		return nil
	})
}

// reads turns an example as it was chosen into the way to read all lines.
func (c compared) reads(question QuestionKind, choice string) string {
	switch question {
	case QuestionOrder:
		for _, order := range []statement.DateOrder{statement.MonthDay, statement.DayMonth} {
			if when, err := c.said.source.Day(c.said.doubts.Order.Example, order); err == nil && day(when) == choice {
				return string(order)
			}
		}
	case QuestionDecimal:
		for _, mark := range []rune{'.', ','} {
			if minor, ok := c.said.source.Amount(c.said.doubts.Decimal.Example, mark, c.said.units.Decimals(c.said.code)); ok && c.said.plain(minor, c.said.code) == choice {
				return string(mark)
			}
		}
	}
	return choice
}

func (s service) SetColumns(ctx context.Context, importID string, columns map[Column]int) (kernel.Receipt, error) {
	return s.change(ctx, "documents.set-columns", importID, func(tx *kernel.Tx, in *imported) error {
		c, err := s.compare(tx, in, tx.Now())
		if err != nil {
			return err
		}
		width, used := len(c.columns()), map[int]bool{}
		chosen := c.said.reading.Layout
		chosen.Day, chosen.Text, chosen.Amount, chosen.Out, chosen.In = -1, -1, -1, -1, -1
		for column, at := range columns {
			to, ok := map[Column]*int{
				ColumnDay: &chosen.Day, ColumnText: &chosen.Text, ColumnAmount: &chosen.Amount, ColumnOut: &chosen.Out, ColumnIn: &chosen.In,
			}[column]
			if !ok || at < 0 || at >= width || used[at] {
				return refuse("columns", ProblemColumns)
			}
			*to, used[at] = at, true
		}
		if !chosen.Usable() || chosen.Text < 0 || chosen.Amount >= 0 && (chosen.Out >= 0 || chosen.In >= 0) {
			return refuse("columns", ProblemColumns)
		}
		// A column can be one thing only, so what was found by its name gives way.
		for _, other := range []*int{&chosen.Balance, &chosen.Direction, &chosen.Currency, &chosen.Category, &chosen.Account} {
			if used[*other] {
				*other = -1
			}
		}
		in.Columns = &chosen
		return nil
	})
}

func (s service) SetStatement(ctx context.Context, importID string, start, end *money.Money) (kernel.Receipt, error) {
	return s.change(ctx, "documents.set-statement", importID, func(tx *kernel.Tx, in *imported) error {
		if in.Kind != Statement {
			return refuse("", ProblemDecision)
		}
		account, err := kernel.Require(tx, kernel.Accounts, in.AccountID)
		if err != nil {
			return err
		}
		read := func(field string, m *money.Money) (*int64, error) {
			if m == nil {
				return nil, nil
			}
			if m.Currency != account.Currency {
				return nil, refuse(field, ProblemCurrency, account.Currency)
			}
			if m.ExceedsMax() {
				return nil, refuse(field, ProblemAmount)
			}
			minor := m.Amount
			if account.IsLiability() { // The statement says what is owed.
				if minor, err = money.Neg(minor); err != nil {
					return nil, refuse(field, ProblemAmount)
				}
			}
			return &minor, nil
		}
		if in.Start, err = read("start", start); err != nil {
			return err
		}
		in.End, err = read("end", end)
		in.StartRaw, in.EndRaw = "", ""
		in.Printed = false
		return err
	})
}

func (s service) Decide(ctx context.Context, importID string, decision Decision, lineIDs ...string) (kernel.Receipt, error) {
	return s.change(ctx, "documents.decide", importID, func(tx *kernel.Tx, in *imported) error {
		for _, id := range lineIDs {
			// Each answer changes what the next line is compared with.
			c, err := s.compare(tx, in, tx.Now())
			if err != nil {
				return err
			}
			at := slices.IndexFunc(c.verdicts, func(v verdict) bool { return v.line.ID == id })
			if at < 0 {
				return fmt.Errorf("%w: line %q", kernel.ErrNotFound, id)
			}
			answer := c.decide
			if in.Kind != Statement {
				answer = func(v *verdict, d Decision) error { return c.decidePurchase(in, v, d) }
			}
			if decision.Kind != Leave && decision.Kind != Again && money.New(c.verdicts[at].said.Amount, "").ExceedsMax() {
				return refuse("", ProblemDecision)
			}
			if err := answer(&c.verdicts[at], decision); err != nil {
				return err
			}
		}
		return nil
	})
}

// court returns what decides about one line, knowing which transactions are other lines.
func (c compared) court(v *verdict) *court {
	out := &court{world: c.world, account: c.account, claimed: map[string]bool{}}
	for _, other := range c.verdicts {
		if other.line == v.line {
			continue
		}
		if other.id != "" {
			out.claimed[other.id] = true
		}
		if other.with != nil {
			out.claimed[other.with.ID] = true
		}
		if other.waiting != nil {
			out.claimed[other.waiting.id()] = true
		}
		for _, t := range other.pay {
			out.claimed[t.ID] = true
		}
	}
	return out
}

// decide writes an answer down if it fits the line.
func (c compared) decide(v *verdict, d Decision) error {
	court := c.court(v)
	answer := &decided{Kind: d.Kind, TransactionID: d.TransactionID, AccountID: d.AccountID, Said: signature(v.said)}
	readable, t := v.said.Flaw == "", c.world.byID[d.TransactionID]
	ok := false
	switch d.Kind {
	case Leave:
		ok, answer.TransactionID, answer.AccountID = true, "", ""
	case Again:
		if v.line.Decided == nil {
			v.line.Direction = ""
		}
		v.line.Decided = nil
		return nil
	case CameIn, WentOut:
		if v.said.Flaw != statement.Undirected {
			return refuse("", ProblemDecision)
		}
		v.line.Direction = map[DecisionKind]statement.Meaning{CameIn: statement.MeansIn, WentOut: statement.MeansOut}[d.Kind]
		return nil
	case TakeOut:
		ok = v.back != nil && v.back.payment != nil && (d.TransactionID == "" || d.TransactionID == v.back.payment.ID)
		if ok {
			answer.TransactionID, answer.AccountID = v.back.payment.ID, ""
		}
	case Separate:
		// A line an earlier import had can be booked again only when its transaction is gone.
		ok, answer.TransactionID, answer.AccountID = readable && !v.known, "", ""
		answer.Beside = v.seen()
	case Same:
		if len(v.receipts) > 0 && (d.TransactionID == "" || d.TransactionID == v.receipts[0].importID) {
			answer.TransactionID, answer.WaitingID = "", v.receipts[0].id()
			ok = court.waitingFor(v, answer.WaitingID) != nil
			break
		}
		if d.TransactionID == "" && len(v.others) > 0 && v.doubt == DoubtSame {
			t = v.others[0]
		}
		answer.TransactionID, answer.AccountID = t.ID, ""
		ok = readable && !v.known && t.ID != "" && !court.claimed[t.ID] && court.fits(v, t)
	case Transfer:
		if d.TransactionID == "" && d.AccountID == "" && len(v.others) > 0 && v.doubt == DoubtTransfer {
			t = v.others[0]
			answer.TransactionID = t.ID
		}
		if answer.TransactionID != "" {
			answer.AccountID = ""
			ok = readable && !v.known && !court.claimed[t.ID] && court.opposite(v, t)
		} else {
			to, found := c.world.account[d.AccountID]
			ok = readable && !v.known && found && court.otherAccount(to)
		}
	}
	if !ok {
		return refuse("", ProblemDecision)
	}
	v.line.Decided = answer
	return nil
}

func (s service) EditLine(ctx context.Context, importID string, e LineEdit) (kernel.Receipt, error) {
	return s.change(ctx, "documents.edit-line", importID, func(tx *kernel.Tx, in *imported) error {
		w, err := readWorld(tx, tx.Now())
		if err != nil {
			return err
		}
		if in.Kind != Statement {
			return in.editPurchase(w, e)
		}
		account, ok := w.account[in.AccountID]
		if !ok {
			return fmt.Errorf("%w: account %q", kernel.ErrNotFound, in.AccountID)
		}
		if err := w.checkEdit(account, e); err != nil {
			return err
		}
		l := in.line(e.ID)
		if l == nil {
			if strings.TrimSpace(e.ID) == "" {
				return fmt.Errorf("%w: a line without an id", kernel.ErrNotFound)
			}
			in.lines = append(in.lines, line{ID: e.ID})
			l = &in.lines[len(in.lines)-1]
		}
		l.Edit = &edit{Day: dateutil.CalendarDayUTC(e.Day), Text: strings.Join(strings.Fields(e.Text), " "), Amount: e.Amount.Amount}
		category := e.CategoryID
		l.CategoryID, l.ProposedID, l.FromID, l.Decided = &category, "", e.FromAccountID, nil
		l.AsIncome = e.AsIncome && Review{MoneyBackIn: w.moneyBackIn(account)}.MoneyBack(e)
		return nil
	})
}

func (w *world) checkEdit(account domain.Account, e LineEdit) error {
	var problems kernel.Problems
	if e.Day.IsZero() || e.Day.Year() < 1950 || e.Day.Year() > 2150 {
		problems.Add("day", ProblemDay)
	}
	if strings.TrimSpace(e.Text) == "" {
		problems.Add("text", ProblemText)
	}
	switch {
	case e.Amount == nil || e.Amount.IsZero() || e.Amount.Amount == math.MinInt64 || e.Amount.ExceedsMax():
		problems.Add("amount", ProblemAmount)
	case e.Amount.Currency != account.Currency:
		problems.Add("amount", ProblemCurrency, account.Currency)
	}
	if cat, ok := w.category[e.CategoryID]; e.CategoryID != "" && (!ok || e.Amount != nil && !domain.CategoryFits(cat.Kind, e.Amount.IsPositive(), false)) {
		problems.Add("category", ProblemCategory)
	}
	if from, ok := w.account[e.FromAccountID]; e.FromAccountID != "" && (!ok || !(&court{account: account}).otherAccount(from)) {
		problems.Add("from", ProblemFrom)
	}
	return problems.Err()
}

func (s service) Categorize(ctx context.Context, importID, categoryID string, lineIDs ...string) (kernel.Receipt, error) {
	return s.change(ctx, "documents.categorize", importID, func(tx *kernel.Tx, in *imported) error {
		if err := categoryExists(tx, categoryID); err != nil {
			return err
		}
		var cat domain.Category
		if categoryID != "" {
			var err error
			if cat, err = kernel.Require(tx, kernel.Categories, categoryID); err != nil {
				return err
			}
		}
		var verdicts map[string]verdict
		for _, id := range lineIDs {
			if x := in.partOf(id); x != nil {
				if categoryID != "" && !domain.CategoryFits(cat.Kind, false, false) {
					return refuse("category", ProblemCategory)
				}
				x.CategoryID, x.ProposedID = &categoryID, ""
				continue
			}
			l := in.line(id)
			if l == nil {
				return fmt.Errorf("%w: line %q", kernel.ErrNotFound, id)
			}
			if categoryID != "" && cat.Kind == domain.KindIncome {
				if verdicts == nil {
					c, err := s.compare(tx, in, tx.Now())
					if err != nil {
						return err
					}
					verdicts = make(map[string]verdict, len(c.verdicts))
					for _, v := range c.verdicts {
						verdicts[v.line.ID] = v
					}
				}
				if v, ok := verdicts[id]; ok && !domain.CategoryFits(cat.Kind, v.booked > 0, false) {
					return refuse("category", ProblemCategory)
				}
			}
			if l.CategoryID == nil || *l.CategoryID != categoryID {
				l.AsIncome = false // what somebody said about the category before
			}
			l.CategoryID, l.ProposedID = &categoryID, ""
		}
		return nil
	})
}

func (s service) Discard(ctx context.Context, importID string) (kernel.Receipt, error) {
	return s.do(ctx, "documents.discard", func(tx *kernel.Tx) error {
		if _, err := openReview(tx, importID); err != nil {
			return err
		}
		if err := forget(tx, importID); err != nil {
			return err
		}
		_, err := kernel.Delete(tx, kernel.Documents, importID)
		return err
	})
}
