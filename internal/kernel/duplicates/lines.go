// SPDX-License-Identifier: MIT

package duplicates

import (
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/reconcile"
)

// lines returns the details of the ticked entries side by side.
func (p *plan) lines() []Line {
	at := len(p.choices) - len(p.names.own)
	rows := slices.Clone(p.choices[:at])
	for _, f := range keptFields() {
		rows = append(rows, p.choose(f, ""))
	}
	var out []Line
	for _, c := range append(rows, p.choices[at:]...) {
		if len(c.options) == 0 ||
			c.name == FieldReports && !slices.ContainsFunc(p.versions, func(v version) bool { return v.row.ExcludeFromReports }) ||
			c.name == FieldMoneyBack && !slices.ContainsFunc(p.versions, func(v version) bool { return moneyBackEligible(v.row) && v.row.MoneyBack }) {
			continue
		}
		line := Line{Field: c.name, Label: c.label, Match: p.match(c)}
		for _, v := range p.versions {
			value := Value{}
			if len(c.says(v)) > 0 {
				value = c.show(v)
			}
			line.Values = append(line.Values, value)
		}
		out = append(out, line)
	}
	return out
}

func (p *plan) match(c choice) Match {
	switch {
	case len(c.options) > 1:
		return MatchDiffers
	case len(c.options[0]) < len(p.ticked):
		return MatchSome
	case c.name != FieldBill:
		return MatchSame
	}
	// One entry can say more about what it paid, such as which due date. That is carried.
	first := c.says(p.versions[0])
	if slices.ContainsFunc(p.versions, func(v version) bool { return !maps.Equal(first, c.says(v)) }) {
		return MatchSome
	}
	return MatchSame
}

// keptFields are the details of which merging keeps all. They are never chosen, so they set nothing.
func keptFields() []field {
	notes := func(t domain.Transaction) []string { return []string{t.Note} }
	tags := func(t domain.Transaction) []string { return domain.PersonTags(t.Tags) }
	receipts := func(t domain.Transaction) []string {
		ids := make([]string, len(t.Attachments))
		for i, a := range t.Attachments {
			ids[i] = a.ArtifactID
		}
		return ids
	}
	of := func(name Field, texts func(domain.Transaction) []string, show func([]string) Value) field {
		return field{name: name, agree: func(a, b parts) bool { return maps.Equal(a, b) },
			says: func(v version) parts {
				out := parts{}
				for _, text := range distinct(v, texts) {
					out[strings.ToLower(text)] = ""
				}
				return out
			},
			show: func(v version) Value { return show(distinct(v, texts)) }}
	}
	return []field{
		of(FieldNote, notes, func(said []string) Value { return Value{Text: strings.Join(said, "\n")} }),
		of(FieldTags, tags, func(said []string) Value { return Value{Names: said} }),
		of(FieldReceipts, receipts, func(said []string) Value { return Value{Count: len(said)} }),
	}
}

// distinct returns the texts of both sides of an entry, each once.
func distinct(v version, texts func(domain.Transaction) []string) []string {
	var out []string
	for _, row := range v.Rows() {
		for _, text := range texts(row) {
			text = strings.TrimSpace(text)
			if text != "" && !slices.ContainsFunc(out, func(said string) bool { return strings.EqualFold(said, text) }) {
				out = append(out, text)
			}
		}
	}
	return out
}

// statements returns the matches with a statement that the entry that stays is still part of.
func (p *plan) statements() ([]Carried, error) {
	var out []Carried
	for _, row := range p.stays.Rows() {
		account := p.b.accounts[row.AccountID]
		rows, err := p.b.rowsOf(account.ID)
		if err != nil {
			return nil, err
		}
		after, _, _, err := p.afterRows(account, rows)
		if err != nil {
			return nil, err
		}
		_, day := p.matches(account, rows, after)
		if day.IsZero() {
			continue
		}
		kept := Carried{Kind: CarriedStatement, Value: Value{Day: dateutil.CalendarDayUTC(day)}}
		for _, e := range p.ticked {
			if slices.ContainsFunc(e.Rows(), func(t domain.Transaction) bool {
				return t.AccountID == account.ID && reconcile.Covers(domain.Reconciliation{StatementDate: day}, t)
			}) {
				kept.TransactionIDs = append(kept.TransactionIDs, e.ID())
			}
		}
		out = append(out, kept)
	}
	return out, nil
}
