// SPDX-License-Identifier: MIT

package documents

import (
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/statement"
)

// The same line of a bank is the same payment, whatever kind of file it is in, and also when the
// payment was typed in on another day, moved or renamed since. So a line is compared with what the files
// before it said, and not with what became of the payment. importtrail.Match has the rule.

// saying is what one file says of a transaction.
type saying struct {
	importtrail.Said
	format   string
	added    time.Time // when that file was
	from, to time.Time // the days that it covers
}

// trace is a finished import as the next file is compared with it.
func (in *imported) trace() importtrail.File {
	out := importtrail.File{ID: in.ID, AccountID: in.AccountID, Format: in.format(), From: in.From, To: in.To}
	for _, l := range in.lines {
		done := l.Done
		if done == nil {
			continue
		}
		kept := importtrail.Line{Says: done.Says()}
		switch {
		case done.State == StateLeft && done.CalledOff != "":
			continue // It never happened, so the same amount in the next file is another payment.
		case done.State == StateLeft:
			kept.Left = in.live()
		case done.Stands(in.live(), done.State == StateNew):
			kept.ID = done.TransactionID
		}
		if len(kept.Says) > 0 && (kept.Left || kept.ID != "") {
			out.Lines = append(out.Lines, kept)
		}
	}
	return out
}

// format names the way the file is written. What a service read, or a person pasted, is a way of its own.
func (in *imported) format() string {
	width := 0
	if len(in.Header) == 0 {
		for _, l := range in.lines {
			if l.Number > 0 && in.Separator != 0 {
				width = len((&statement.Source{Separator: in.Separator, Spreadsheet: in.Spreadsheet}).Cut(l.Raw))
				break
			}
		}
	}
	return importtrail.FormatOf(importtrail.Written{
		ImportID: in.ID, Bank: in.Bank, ReadBy: in.ReadBy, MIME: in.MIME, Separator: in.Separator, Spreadsheet: in.Spreadsheet,
		Header: in.Header, Width: width,
	})
}

// unedited is what the file said about a line that a person corrected, or nil.
func (v *verdict) unedited() *importtrail.Said {
	b := v.before
	if v.line.Edit == nil || b.Day.IsZero() || !b.HasAmount || b.Flaw != "" && b.Flaw != statement.NoText {
		return nil
	}
	return &importtrail.Said{Day: b.Day, Text: b.Text, Amount: b.Amount, BankID: b.BankID, Pending: b.Pending}
}

// says is the line of a verdict as other files are compared with it, with what the file said first.
func (v *verdict) says() []importtrail.Said {
	var out []importtrail.Said
	if file := v.unedited(); file != nil {
		out = append(out, *file)
	}
	if v.said.Flaw == "" && v.said.HasAmount && !v.said.Day.IsZero() {
		out = append(out, importtrail.Said{Day: v.said.Day, Text: v.said.Text, Amount: v.said.Amount, BankID: v.said.BankID, Pending: v.said.Pending})
	}
	return out
}

// fate is what became of a transaction: the one that stands for it now, or when it was deleted.
type fate struct {
	id string
	at time.Time
}

// filesBefore returns the finished imports of the account as this one is compared with them, and what became
// of the transactions in them. Amounts that have the sign of a file get the one of this import.
func (c *court) filesBefore(turned bool) ([]importtrail.File, map[string]fate, error) {
	fates, there := map[string]fate{}, map[string]bool{} // by transaction, and by import
	exists := func(id string) bool { _, ok := c.byID[id]; return ok }
	var out []importtrail.File
	for _, f := range c.memory.files {
		if f.AccountID != c.account.ID && !f.Earlier {
			continue
		}
		for _, l := range f.Lines {
			if l.ID == "" {
				continue
			}
			found, known := fates[l.ID]
			if !known {
				now, at, _, err := importtrail.Follow(l.ID, exists, kernelread.Gone(c.r))
				if err != nil {
					return nil, nil, err
				}
				found = fate{now, at}
				fates[l.ID] = found
			}
			there[f.ID] = there[f.ID] || found.id != ""
		}
		if f.AccountID == c.account.ID {
			out = append(out, f)
		}
	}
	for i, f := range out {
		if f.Earlier {
			out[i] = earlierFile(f, fates, there[f.ID], turned)
		}
	}
	return out, fates, nil
}

// earlierFile is an import from before the lines were kept. When nothing of it is left and nobody noted
// that something was deleted, the data from before it was restored, and its lines are new.
func earlierFile(f importtrail.File, fates map[string]fate, there, turned bool) importtrail.File {
	lines := make([]importtrail.Line, 0, len(f.Lines))
	for _, l := range f.Lines {
		if !there && fates[l.ID].at.IsZero() {
			continue
		}
		if turned {
			l.Says = slices.Clone(l.Says)
			for i := range l.Says {
				neg, err := money.Neg(l.Says[i].Amount)
				if err != nil {
					l.Says = nil // no amount is that large
					break
				}
				l.Says[i].Amount = neg
			}
		}
		lines = append(lines, l)
	}
	f.Lines = lines
	return f
}

// hear reads what the files before this one say.
func (c *court) hear(turned bool) error {
	var err error
	if c.earlier, c.fates, err = c.filesBefore(turned); err != nil {
		return err
	}
	c.world.said = c.listen(c.earlier, c.fates)
	return nil
}

// remembered finds the lines that a file before this one had, in whatever format it was written. What is
// there comes before what was deleted, and that before what a person left out.
func (c *court) remembered() {
	mine := make([]importtrail.Line, len(c.verdicts))
	for i := range c.verdicts {
		if v := &c.verdicts[i]; v.line.Number > 0 {
			mine[i].Says = v.says()
		}
	}
	for _, f := range c.earlier {
		merged := map[string]int{} // how many lines of this file one transaction stands for
		for _, l := range f.Lines {
			if id := c.fates[l.ID].id; id != "" {
				merged[id]++
			}
		}
		for _, p := range importtrail.Match(mine, f.Lines, c.rank(f.Lines)) {
			v, l := &c.verdicts[p.Mine], f.Lines[p.Theirs]
			if v.state != "" {
				continue
			}
			became := c.fates[l.ID]
			switch {
			case l.Left:
				v.was = true
			case became.id == "":
				if v.doubt == "" || became.at.After(v.deleted) {
					v.doubt, v.deleted = DoubtDeleted, became.at
				}
			case c.claimed[became.id] && merged[became.id] < 2:
			case !c.anotherNumber(v, c.byID[became.id]) && !v.beside(c.byID[became.id]):
				c.here(v, became.id)
				v.known = p.Exact
			}
		}
	}
}

// rank says which lines go together first: those that are known to be the same, and last those that a
// person leaves out with those that are there, because another line may be it. Of lines that look the
// same, what is there goes first.
func (c *court) rank(theirs []importtrail.Line) func(mine, other int) (first, then int) {
	return func(mine, other int) (int, int) {
		v, l := &c.verdicts[mine], theirs[other]
		id := c.fates[l.ID].id
		switch {
		case id != "" && v.state == StateHere && v.id == id:
			return 0, 0
		case id != "" && v.state == StateLeft:
			return 2, 0
		case id != "":
			return 1, 0
		case l.Left:
			return 1, 3
		case v.state == StateLeft:
			return 1, 1
		}
		return 1, 2
	}
}

// listen collects what the files say of each transaction that is there.
func (w *world) listen(files []importtrail.File, fates map[string]fate) map[string][]saying {
	out := map[string][]saying{}
	for _, f := range files {
		for _, l := range f.Lines {
			if id := fates[l.ID].id; id != "" {
				for _, s := range l.Says {
					out[id] = append(out[id], saying{s, f.Format, w.memory.added[f.ID], f.From, f.To})
				}
			}
		}
	}
	return out
}

func (c *court) saidOf(t domain.Transaction) []saying { return c.world.said[t.ID] }

// listed reports whether a transaction can be the payment that the bank has on the day of a line: no file
// is known to have it, or one has the same amount on that day.
func (c *court) listed(v *verdict, t domain.Transaction) bool {
	all := c.saidOf(t)
	return len(all) == 0 || slices.ContainsFunc(all, func(s saying) bool { return s.Amount == v.said.Amount && daysApart(s.Day, v.said.Day) == 0 })
}

// apart returns how many days lie between a line and a transaction that may be its payment. ok is false
// when it is too far away, or when that is certainly another payment: files that are written the same way
// give a payment the same day, so another day counts only when this file has nothing on the first one
// although it covers it.
func (c *court) apart(v *verdict, t domain.Transaction) (days int, ok bool) {
	take := func(n int) {
		if !ok || n < days {
			days, ok = n, true
		}
	}
	if t.AccountID == c.account.ID && t.Amount.Amount == v.booked {
		if n := daysApart(v.said.Day, t.Date); n == 0 || n <= nearDays && !c.fromFile(t) {
			take(n)
		}
	}
	for _, s := range c.saidOf(t) {
		if n := daysApart(v.said.Day, s.Day); s.Amount == v.said.Amount && n <= nearDays && (n == 0 || s.format != c.format || c.covers(s.Day)) {
			take(n)
		}
	}
	return days, ok
}

// covers reports whether the file would have a payment of a day.
func (c *court) covers(day time.Time) bool {
	return !c.from.IsZero() && !day.Before(c.from) && !day.After(c.until)
}

// span returns the first and the last day that the file covers: those it states, and those of its lines.
func (c *court) span() (from, until time.Time) {
	days := make([]time.Time, 0, len(c.verdicts)+2)
	for i := range c.verdicts {
		for _, s := range c.verdicts[i].says() {
			days = append(days, s.Day)
		}
	}
	if !c.in.Cut {
		days = append(days, c.in.Begin, c.in.Until)
	}
	for _, d := range days {
		if d.IsZero() {
			continue
		}
		if from.IsZero() || d.Before(from) {
			from = d
		}
		if d.After(until) {
			until = d
		}
	}
	return from, until
}
