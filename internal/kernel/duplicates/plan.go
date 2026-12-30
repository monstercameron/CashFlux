// SPDX-License-Identifier: MIT

package duplicates

import (
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

// plan is what merging the ticked entries of a group does. The page shows it and Merge writes it, so
// that both say the same.
type plan struct {
	b        *books
	names    namesOf
	ticked   []dedupe.Entry
	versions []version // of the ticked entries, in their order
	choices  []choice
	links    []domain.TxnLink
	debts    []domain.DebtPaymentLink

	stays dedupe.Entry // as it is before
	// before and after are the transactions of the ticked entries, and of the one that stays.
	before, after []domain.Transaction
	merged        version           // the one the group is about, as it will be
	into          map[string]string // from a transaction that goes away to the one that has its place
}

// choice is what the ticked entries say in one field.
type choice struct {
	field
	// options are the different values. An entry that says nothing is in none.
	options []option
	chosen  int
}

// option are the entries with one value, by their place among the ticked ones. The first says all of it.
type option []int

func (b *books) plan(ticked []dedupe.Entry, right map[Field]string) (*plan, error) {
	p := &plan{b: b, ticked: ticked, stays: stays(ticked), into: map[string]string{}}
	var err error
	if p.names, err = readNames(b.r); err != nil {
		return nil, err
	}
	links, err := kernel.List(b.r, kernel.TxnLinks)
	if err != nil {
		return nil, err
	}
	if p.links, _, err = kernelread.WorkedOutRefunds(b.r, links); err != nil {
		return nil, err
	}
	if p.debts, err = kernel.List(b.r, kernel.DebtPayments); err != nil {
		return nil, err
	}
	for _, e := range ticked {
		p.versions = append(p.versions, p.version(e))
		p.before = append(p.before, e.Rows()...)
		if e.ID() != p.stays.ID() {
			for _, row := range e.Rows() {
				p.into[row.ID] = placeOf(p.stays, row).ID
			}
		}
	}
	for _, f := range b.fields(p.names, p.stays.To != nil) {
		p.choices = append(p.choices, p.choose(f, right[f.name]))
	}
	p.merge()
	return p, nil
}

// stays returns the entry that the others are merged into. A transfer keeps its two sides. Otherwise one
// that somebody wrote down stays, so that taking an import back never takes it away.
func stays(ticked []dedupe.Entry) dedupe.Entry {
	rank := func(e dedupe.Entry) int {
		switch {
		case e.To != nil:
			return 0
		case e.From.Source != "" && e.From.Source != domain.TxnSourceImported:
			return 1
		}
		return 2
	}
	return slices.MinFunc(ticked, func(a, b dedupe.Entry) int { return rank(a) - rank(b) })
}

// placeOf returns the row of an entry on the account of another one.
func placeOf(e dedupe.Entry, row domain.Transaction) domain.Transaction {
	if e.To != nil && e.To.AccountID == row.AccountID {
		return *e.To
	}
	return e.From
}

func (p *plan) version(e dedupe.Entry) version {
	v := version{Entry: e, row: focus(p.ticked, e)}
	for i, link := range p.links {
		if _, _, ok := link.OccurrenceRef(); ok && v.due == nil && slices.ContainsFunc(link.TxnIDs, e.Has) {
			v.due = &p.links[i]
		}
	}
	for i, payment := range p.debts {
		if v.debt == nil && slices.ContainsFunc(payment.TransactionIDs, e.Has) {
			v.debt = &p.debts[i]
		}
	}
	return v
}

// choose sorts what the entries say in a field into its different values, the suggested one first. right
// is an entry that has the right one, or empty.
func (p *plan) choose(f field, right string) choice {
	out := choice{field: f}
	for _, at := range p.order(f.name) {
		says := f.says(p.versions[at])
		if len(says) == 0 {
			continue
		}
		place := slices.IndexFunc(out.options, func(o option) bool {
			return !slices.ContainsFunc(o, func(member int) bool { return !f.agreed(says, f.says(p.versions[member])) })
		})
		if place < 0 {
			out.options = append(out.options, option{at})
			continue
		}
		o := out.options[place]
		if len(says) > len(f.says(p.versions[o[0]])) {
			o = append(option{at}, o...)
		} else {
			o = append(o, at)
		}
		out.options[place] = o
	}
	for i, o := range out.options {
		if slices.ContainsFunc(o, func(at int) bool { return p.ticked[at].Has(right) }) {
			out.chosen = i
		}
	}
	return out
}

// order returns the places of the entries whose value is suggested first. A bank knows the day,
// money back stays suggested over income until a person chooses otherwise, and a person knows the rest.
func (p *plan) order(name Field) []int {
	var first, rest []int
	if name == FieldDay {
		for i, v := range p.versions {
			if dedupe.FromFile(v.row) {
				first = append(first, i)
			} else {
				rest = append(rest, i)
			}
		}
		return append(first, rest...)
	}
	for _, e := range known(p.ticked) {
		first = append(first, slices.IndexFunc(p.ticked, func(t dedupe.Entry) bool { return t.ID() == e.ID() }))
	}
	if name != FieldMoneyBack {
		return first
	}
	var back, income []int
	for _, i := range first {
		if p.versions[i].row.MoneyBack {
			back = append(back, i)
		} else {
			income = append(income, i)
		}
	}
	return append(back, income...)
}

// merge works out the entry that stays, both sides of it when it is a transfer.
func (p *plan) merge() {
	about := focus(p.ticked, p.stays)
	for _, row := range p.stays.Rows() {
		side := p.settle(row, row.ID == about.ID)
		chosenBack := side.row.MoneyBack
		for _, e := range p.ticked {
			for _, other := range e.Rows() {
				if p.into[other.ID] == row.ID {
					gather(&side.row, other)
				}
			}
		}
		// gather preserves MoneyBack for standalone callers; the settled choice wins here.
		if moneyBackEligible(side.row) {
			side.row.MoneyBack = chosenBack
		}
		if side.row.IsTransfer() {
			side.row.ClearTransferExtras()
		}
		if row.ID == about.ID {
			p.merged = side
		}
		p.after = append(p.after, side.row)
	}
	p.date()
	p.merged.row = placeOf(dedupe.Entry{From: p.after[0], To: &p.after[len(p.after)-1]}, about)
}

// settle gives one side of the entry that stays the chosen values, and those that only other entries have.
func (p *plan) settle(row domain.Transaction, about bool) version {
	side := func(at int) (version, bool) {
		if about {
			return p.versions[at], true
		}
		e := p.ticked[at]
		return version{Entry: e, row: placeOf(e, row)}, e.To != nil // the other side of a transfer
	}
	out, _ := side(slices.IndexFunc(p.ticked, func(e dedupe.Entry) bool { return e.ID() == p.stays.ID() }))
	for _, c := range p.choices {
		if len(c.options) == 0 {
			continue
		}
		fill := false
		take := func(o option) {
			for _, at := range o {
				if from, there := side(at); there {
					c.set(&out, from, fill)
				}
				fill = true
			}
		}
		take(c.options[c.chosen])
		for i, o := range c.options {
			if i != c.chosen {
				take(o)
			}
		}
	}
	return out
}

// date gives the sides the day that is right. The other side of a transfer moves along when nothing says
// otherwise.
func (p *plan) date() {
	days := p.choices[slices.IndexFunc(p.choices, func(c choice) bool { return c.name == FieldDay })]
	right := p.versions[days.options[days.chosen][0]]
	was := focus(p.ticked, p.stays)
	for i := range p.after {
		row := &p.after[i]
		switch {
		case row.ID == was.ID:
			row.Date = right.row.Date
		case right.To != nil:
			row.Date = placeOf(right.Entry, *row).Date
		case row.Date.Equal(was.Date) && !dedupe.FromFile(*row):
			row.Date = right.row.Date
		}
	}
	if len(p.after) == 2 && p.after[0].TransferGroupID == "" {
		// Without a name of their own two sides only go together on one day.
		p.after[0].TransferGroupID, p.after[1].TransferGroupID = "merged-"+p.stays.ID(), "merged-"+p.stays.ID()
	}
}

// gather adds to a transaction what only another one of the same payment has. What they can disagree
// about is chosen before.
func gather(to *domain.Transaction, from domain.Transaction) {
	for _, tag := range from.Tags {
		if !slices.ContainsFunc(to.Tags, func(t string) bool { return strings.EqualFold(t, tag) }) {
			to.Tags = append(slices.Clone(to.Tags), tag)
		}
	}
	for _, a := range from.Attachments {
		if !slices.ContainsFunc(to.Attachments, func(b domain.AttachmentRef) bool { return a.ArtifactID == b.ArtifactID }) {
			to.Attachments = append(slices.Clone(to.Attachments), a)
		}
	}
	if note := strings.TrimSpace(from.Note); note != "" && !slices.Contains(strings.Split(to.Note, "\n"), note) && strings.TrimSpace(to.Note) != note {
		to.Note = strings.TrimPrefix(to.Note+"\n"+note, "\n")
	}
	if from.Cleared && (!to.Cleared || from.ClearedAt.Before(to.ClearedAt)) {
		to.Cleared, to.ClearedAt = true, from.ClearedAt
	}
	to.Reviewed = to.Reviewed || from.Reviewed
	if dedupe.FromFile(from) && !dedupe.FromFile(*to) {
		if to.Source == domain.TxnSourceScanned || to.Source == "" {
			to.Source = from.Source
		}
		to.SourceDocID = from.SourceDocID
	}
	for key, value := range from.Custom {
		if _, there := to.Custom[key]; !there && value != nil {
			custom := map[string]any{key: value}
			for k, v := range to.Custom {
				custom[k] = v
			}
			to.Custom = custom
		}
	}
	if to.DebtMark == nil {
		to.DebtMark = from.DebtMark
	}
	if !to.IsTransfer() && !to.IsBalanceCheckpoint() && to.Amount.IsPositive() {
		to.MoneyBack = to.MoneyBack || from.MoneyBack
	}
}

func (p *plan) gone(id string) bool { _, gone := p.into[id]; return gone }

// later reports whether a transaction is dated after today.
func (p *plan) later(t domain.Transaction) bool {
	return dateutil.CalendarDayUTC(t.Date).After(p.b.today)
}
