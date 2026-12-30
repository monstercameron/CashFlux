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
	"github.com/monstercameron/CashFlux/internal/kernelread"
)

func (s service) Page(ctx context.Context, view View) (Page, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		b, err := readBooks(r, s.k.Now(), s.k.Today())
		if err != nil {
			return Page{}, err
		}
		page := Page{Today: b.today, CanEdit: s.k.Allows(kernel.EditRecords), File: b.files[view.DocumentID]}
		all, err := kernelread.KeptCopies(r)
		if err != nil {
			return Page{}, err
		}
		if err := b.readStamps(all, view.DocumentID); err != nil {
			return Page{}, err
		}
		var likely []dedupe.Copies
		for _, copies := range all {
			if view.DocumentID != "" && !from(copies, view.DocumentID) {
				if !copies.Apart {
					page.Others++
				}
				continue
			}
			group, err := b.group(copies)
			if err != nil {
				return Page{}, err
			}
			switch {
			case copies.Apart:
				page.Kept = append(page.Kept, group)
			case copies.Likely:
				page.Likely = append(page.Likely, group)
				likely = append(likely, copies)
			default:
				page.Unclear = append(page.Unclear, group)
			}
		}
		for _, list := range [][]Group{page.Likely, page.Unclear, page.Kept} {
			if err := b.sort(list); err != nil {
				return Page{}, err
			}
		}
		page.Answer, err = b.answer(page, likely)
		return page, err
	})
}

// readStamps reads the stamps of the entries that the page has in one go.
func (b *books) readStamps(all []dedupe.Copies, documentID string) error {
	var ids []string
	for _, copies := range all {
		if documentID != "" && !from(copies, documentID) {
			continue
		}
		for _, e := range copies.Entries {
			for _, row := range e.Rows() {
				ids = append(ids, row.ID)
			}
		}
	}
	var err error
	b.stamps, err = kernel.StampsOf(b.r, kernel.Transactions, ids)
	return err
}

// answer picks what the page says first.
func (b *books) answer(page Page, likely []dedupe.Copies) (Answer, error) {
	switch {
	case len(page.Likely) > 0:
		extra, err := b.extra(likely)
		return Answer{Case: Likely, Count: len(page.Likely), First: page.Likely[0], Extra: extra}, err
	case len(page.Unclear) > 0:
		return Answer{Case: Unclear, Count: len(page.Unclear), First: page.Unclear[0]}, nil
	case len(page.Kept) > 0:
		return Answer{Case: Settled, Count: len(page.Kept), First: page.Kept[0]}, nil
	}
	return Answer{Case: None}, nil
}

// extra adds up what the copies beyond the first do to the balances up to today.
func (b *books) extra(likely []dedupe.Copies) (Extra, error) {
	sum, err := kernel.NewSummer(b.r)
	if err != nil {
		return Extra{}, err
	}
	converted := false
	for _, copies := range likely {
		for _, e := range copies.Entries[1:] {
			if dateutil.CalendarDayUTC(e.From.Date).After(b.today) || e.From.Amount.IsZero() {
				continue
			}
			amount, err := b.held(e.From.AccountID, e.From.Amount)
			if err != nil {
				return Extra{}, err
			}
			if err := sum.Add(amount); err != nil {
				return Extra{}, err
			}
			converted = converted || b.rates.Has(amount.Currency)
		}
	}
	out := Extra{Total: sum.Total(), Off: Even}
	switch {
	case out.Total.Amount.IsNegative():
		out.Off = TooLow
	case out.Total.Amount.IsPositive():
		out.Off = TooHigh
	case !converted && !out.Total.Complete():
		out.Off = Unknown
	}
	out.Total.Amount, err = out.Total.Amount.AbsChecked()
	return out, err
}

// group describes entries that may be the same payment.
func (b *books) group(copies dedupe.Copies) (Group, error) {
	entries := copies.Entries
	about := known(entries)[0]
	first := focus(entries, entries[0])
	out := Group{
		ID: entries[0].ID(), Name: b.payee(focus(entries, about)),
		AccountID: first.AccountID, Account: b.accounts[first.AccountID].Name,
		Day:     dateutil.CalendarDayUTC(first.Date),
		LastDay: dateutil.CalendarDayUTC(focus(entries, entries[len(entries)-1]).Date),
		Why:     Why(copies.Reason), Statement: copies.Statement,
		Remembers: len(copies.Names) > 0,
	}
	var err error
	if out.Amount, err = b.held(first.AccountID, first.Amount); err != nil {
		return Group{}, err
	}
	if to := entries[0].To; to != nil && !slices.ContainsFunc(entries, func(e dedupe.Entry) bool { return e.To == nil }) {
		out.Name, out.ToID, out.To = "", to.AccountID, b.accounts[to.AccountID].Name
		if out.Amount, err = out.Amount.AbsChecked(); err != nil {
			return Group{}, err
		}
	}
	if out.LastDay.Before(out.Day) { // the sides of a transfer can have days of their own
		out.Day, out.LastDay = out.LastDay, out.Day
	}
	for _, e := range entries {
		stamp, err := b.stampOf(e)
		if err != nil {
			return Group{}, err
		}
		out.Entries = append(out.Entries, Entry{TransactionID: e.ID(), Stamp: stamp})
	}
	out.File, out.OtherFile = b.filesOf(copies)
	if len(entries) == 2 && out.Name != "" {
		for _, e := range entries {
			if name := b.payee(focus(entries, e)); !strings.EqualFold(name, out.Name) {
				out.OtherName = name
			}
		}
	}
	return out, nil
}

// filesOf returns the names of the imports that the reason speaks of.
func (b *books) filesOf(copies dedupe.Copies) (file, other string) {
	entries := copies.Entries
	switch copies.Reason {
	case dedupe.TwoFiles:
		return b.files[entries[0].From.SourceDocID], b.files[entries[1].From.SourceDocID]
	case dedupe.TypedAndFile, dedupe.BillAndFile, dedupe.SameFile, dedupe.Days, dedupe.BillDays, dedupe.OtherName, dedupe.TransferAndFile:
		for _, e := range entries {
			if e.To == nil && e.From.SourceDocID != "" {
				file = b.files[e.From.SourceDocID]
			}
		}
	}
	return file, ""
}

// sort puts the newest first, then the larger amount, then by name. What has no exchange rate comes last
// within its day.
func (b *books) sort(groups []Group) error {
	size := make(map[string]int64, len(groups))
	for _, g := range groups {
		amount, ok, err := b.inBase(g.Amount)
		if err != nil {
			return err
		}
		if !ok {
			amount = -1
		}
		size[g.ID] = amount
	}
	name := func(g Group) string { return strings.ToLower(cmp.Or(g.Name, g.Account)) }
	slices.SortFunc(groups, func(x, y Group) int {
		return cmp.Or(y.Day.Compare(x.Day), cmp.Compare(size[y.ID], size[x.ID]), cmp.Compare(name(x), name(y)), cmp.Compare(x.ID, y.ID))
	})
	return nil
}

// from reports whether an entry of the group came from an import.
func from(copies dedupe.Copies, documentID string) bool {
	return slices.ContainsFunc(copies.Entries, func(e dedupe.Entry) bool {
		return slices.ContainsFunc(e.Rows(), func(t domain.Transaction) bool { return t.SourceDocID == documentID })
	})
}
