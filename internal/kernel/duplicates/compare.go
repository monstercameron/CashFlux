// SPDX-License-Identifier: MIT

package duplicates

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/txnlinks"
)

func (s service) Compare(ctx context.Context, transactionID string, tickedIDs []string) (Comparison, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Comparison, error) {
		copies, err := groupOf(r, transactionID)
		if err != nil {
			return Comparison{}, err
		}
		b, err := readBooks(r, s.k.Now(), s.k.Today())
		if err != nil {
			return Comparison{}, err
		}
		out := Comparison{Today: b.today, CanEdit: s.k.Allows(kernel.EditRecords), Likely: copies.Likely && !copies.Apart, Kept: copies.Apart}
		if out.Group, err = b.group(copies); err != nil {
			return Comparison{}, err
		}
		for i, e := range copies.Entries {
			out.Copies = append(out.Copies, b.copyOf(out.Entries[i], e))
		}
		everyone, err := b.plan(copies.Entries, nil)
		if err != nil {
			return Comparison{}, err
		}
		out.Lines = everyone.lines()
		ticked := suggested(copies.Entries)
		if tickedIDs != nil {
			ticked = pick(copies.Entries, tickedIDs)
		}
		out.Ticked = entryIDs(ticked)
		if len(ticked) < 2 {
			return out, nil
		}
		p, err := b.plan(ticked, nil)
		if err != nil {
			return Comparison{}, err
		}
		if out.Effects, err = p.effects(); err != nil {
			return Comparison{}, err
		}
		if out.Funds, err = p.funds(); err != nil {
			return Comparison{}, err
		}
		out.Questions = p.questions()
		kept, err := p.kept()
		for _, c := range kept {
			if len(c.TransactionIDs) < len(p.ticked) || c.Kind == CarriedReceipts {
				out.Carried = append(out.Carried, c)
			} else {
				out.Shared = append(out.Shared, c)
			}
		}
		return out, err
	})
}

func (b *books) copyOf(entry Entry, e dedupe.Entry) Copy {
	out := Copy{Entry: entry, Day: dateutil.CalendarDayUTC(e.From.Date), Transfer: e.To != nil, Source: e.From.Source}
	for _, row := range e.Rows() {
		out.File = cmp.Or(out.File, b.files[row.SourceDocID])
		out.Cleared = out.Cleared || row.Cleared
		for _, match := range b.accounts[row.AccountID].Reconciliations {
			if reconcile.Covers(match, row) && match.Through().After(out.Statement) {
				out.Statement = match.Through()
			}
		}
	}
	return out
}

// suggested are the entries that are ticked at first. Of three or more, one of each origin: a file does
// not list a payment twice, so further ones from it are probably payments of their own.
func suggested(entries []dedupe.Entry) []dedupe.Entry {
	if len(entries) < 3 {
		return entries
	}
	seen := map[string]bool{}
	var out []dedupe.Entry
	for _, e := range entries {
		origin := cmp.Or(e.From.SourceDocID, "by "+string(e.From.Source))
		if !seen[origin] {
			seen[origin] = true
			out = append(out, e)
		}
	}
	if len(out) < 2 {
		return entries
	}
	return out
}

func (p *plan) idsOf(o option) []string {
	ids := make([]string, len(o))
	for i, at := range o {
		ids[i] = p.ticked[at].ID()
	}
	return ids
}

func (p *plan) questions() []Question {
	var out []Question
	for _, c := range p.choices {
		if len(c.options) < 2 {
			continue
		}
		question := Question{Field: c.name, Label: c.label, Chosen: p.ticked[c.options[0][0]].ID()}
		for _, o := range c.options {
			question.Options = append(question.Options, Option{TransactionIDs: p.idsOf(o), Value: c.show(p.versions[o[0]])})
		}
		out = append(out, question)
	}
	return out
}

// kept returns what the entries have that the one that stays will have, with the entries it is from.
// A value that all of them have is left out.
func (p *plan) kept() ([]Carried, error) {
	var out []Carried
	for _, c := range p.choices {
		if len(c.options) == 1 && len(c.options[0]) < len(p.ticked) && c.name != FieldBill {
			o := c.options[0]
			out = append(out, Carried{Kind: CarriedValue, Field: c.name, Label: c.label, Value: c.show(p.versions[o[0]]), TransactionIDs: p.idsOf(o)})
		}
	}
	out = append(out, p.some(CarriedNote, false, func(t domain.Transaction) []string { return []string{t.Note} })...)
	out = append(out, p.some(CarriedTag, false, func(t domain.Transaction) []string { return t.Tags })...)
	for i, e := range p.ticked {
		have := map[string]bool{}
		for _, row := range e.Rows() {
			for _, a := range row.Attachments {
				have[a.ArtifactID] = true
			}
		}
		if len(have) > 0 {
			out = append(out, Carried{Kind: CarriedReceipts, Count: len(have), TransactionIDs: p.idsOf(option{i})})
		}
	}
	out = append(out, p.some(CarriedCleared, true, func(t domain.Transaction) []string {
		if t.Cleared {
			return []string{"cleared"}
		}
		return nil
	})...)
	links, err := p.keptLinks()
	if err != nil {
		return nil, err
	}
	matches, err := p.statements()
	return slices.Concat(out, links, matches), err
}

// some returns each text the entries have, once. mute leaves the text out.
func (p *plan) some(kind CarriedKind, mute bool, of func(domain.Transaction) []string) []Carried {
	var out []Carried
	seen := map[string]int{}
	for _, e := range p.ticked {
		for _, row := range e.Rows() {
			for _, text := range of(row) {
				text = strings.TrimSpace(text)
				if text == "" {
					continue
				}
				at, known := seen[strings.ToLower(text)]
				if !known {
					at = len(out)
					seen[strings.ToLower(text)] = at
					out = append(out, Carried{Kind: kind, Value: Value{Text: text}})
					if mute {
						out[at].Value = Value{}
					}
				}
				if !slices.Contains(out[at].TransactionIDs, e.ID()) {
					out[at].TransactionIDs = append(out[at].TransactionIDs, e.ID())
				}
			}
		}
	}
	return out
}

// keptLinks returns what the entries are linked with.
func (p *plan) keptLinks() ([]Carried, error) {
	type linked struct {
		Carried
		key string
	}
	var found []linked
	add := func(key string, ids []string, c Carried) {
		for _, e := range p.ticked {
			if !slices.ContainsFunc(ids, e.Has) {
				continue
			}
			at := slices.IndexFunc(found, func(l linked) bool { return l.Kind == c.Kind && l.key == key })
			if at < 0 {
				at = len(found)
				found = append(found, linked{Carried: c, key: key})
			}
			if !slices.Contains(found[at].TransactionIDs, e.ID()) {
				found[at].TransactionIDs = append(found[at].TransactionIDs, e.ID())
			}
		}
	}
	for _, link := range p.links {
		switch link.Kind {
		case domain.TxnLinkEventTxn:
			add(link.EventID, link.TxnIDs, Carried{Kind: CarriedEvent, Value: Value{Text: p.names.events[link.EventID]}})
		case domain.TxnLinkRefundPair:
			if err := p.refund(link, add); err != nil {
				return nil, err
			}
		case domain.TxnLinkOrderGroup:
			add("order", link.TxnIDs, Carried{Kind: CarriedOrder})
		}
	}
	if !p.asked(FieldBill) {
		p.bills(add)
	}
	order := []CarriedKind{CarriedEvent, CarriedBill, CarriedDebt, CarriedRefund, CarriedOrder}
	slices.SortStableFunc(found, func(a, b linked) int { return slices.Index(order, a.Kind) - slices.Index(order, b.Kind) })
	var out []Carried
	for _, l := range found {
		out = append(out, l.Carried)
	}
	return out, nil
}

func (p *plan) refund(link domain.TxnLink, add func(string, []string, Carried)) error {
	if len(link.TxnIDs) != 2 || !p.involved(link.TxnIDs) {
		return nil
	}
	purchase, bought, err := kernel.Get(p.b.r, kernel.Transactions, link.TxnIDs[0])
	if err != nil {
		return err
	}
	back, came, err := kernel.Get(p.b.r, kernel.Transactions, link.TxnIDs[1])
	if err != nil || !bought || !came {
		return err
	}
	add(link.ID, link.TxnIDs, Carried{Kind: CarriedRefund, Amount: txnlinks.RefundNet(link, purchase, back)})
	return nil
}

// asked reports whether the entries disagree about a field.
func (p *plan) asked(name Field) bool {
	return slices.ContainsFunc(p.choices, func(c choice) bool { return c.name == name && len(c.options) > 1 })
}

// bills adds what the entries paid.
func (p *plan) bills(add func(string, []string, Carried)) {
	for _, v := range p.versions {
		if v.due != nil {
			add(domain.OccurrenceKey(v.due.RecurringID, v.due.OccurrenceDate), []string{v.ID()},
				Carried{Kind: CarriedBill, Value: Value{Text: p.names.bills[v.due.RecurringID]}})
		}
		if v.row.SubscriptionName != "" {
			add("subscription "+words(v.row.SubscriptionName), []string{v.ID()}, Carried{Kind: CarriedBill, Value: Value{Text: v.row.SubscriptionName}})
		}
		debt := v.row.BillAccountID
		if v.debt != nil {
			debt = v.debt.DebtAccountID
		}
		if account, there := p.b.accounts[debt]; there {
			add(debt, []string{v.ID()}, Carried{Kind: CarriedDebt, Value: Value{Text: account.Name}})
		}
	}
}
