// SPDX-License-Identifier: MIT

package documents

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

const (
	// countsDays is how long ago a file may have filled an account that the answer still counts.
	countsDays = 400
	// behindDays is by how many days an account has to end before every other one to be behind.
	behindDays = 14
	// waitsDays is after how many days a receipt without its payment is worth a look.
	waitsDays = 14
	// maxConcerns is how many concerns a page shows.
	maxConcerns = 3
	// doneShown is how many finished imports a page shows at first.
	doneShown = 25
)

func (s service) Page(ctx context.Context, view View) (Page, error) {
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (Page, error) {
		w, err := readListWorld(r, s.k.Now())
		if err != nil {
			return Page{}, err
		}
		out := Page{Today: w.today, CanEdit: s.k.Allows(kernel.EditRecords), Accounts: w.usable(), Limits: limits}
		var open []Row
		var done []Row
		for _, h := range w.heads {
			if h.finished() {
				done = append(done, w.finishedRow(h))
				continue
			}
			in, err := openReview(r, h.ID)
			if err != nil {
				return Page{}, err
			}
			if err := w.ensureCompare(); err != nil {
				return Page{}, err
			}
			c, err := w.compare(in)
			if err != nil {
				return Page{}, err
			}
			open = append(open, c.row(in))
		}
		old := w.oldRows()
		reaches := w.reaches()
		out.Reaches = endsOf(reaches)
		out.Answer, out.Concerns = w.answer(open, len(old), reaches), w.concerns()
		out.Answer.Last = w.last(s.k.Now())
		out.Kinds = kinds(open, done, old)
		latest := func(a, b Row) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(a.ID, b.ID)) }
		out.Open = slices.DeleteFunc(open, func(row Row) bool { return !w.matches(row, view) })
		out.Done = slices.DeleteFunc(append(done, old...), func(row Row) bool { return !w.matches(row, view) })
		slices.SortFunc(out.Open, latest)
		slices.SortFunc(out.Done, latest)
		if view.Done <= 0 {
			view.Done = doneShown
		}
		out.DoneCount = len(out.Done)
		out.Done = out.Done[:min(view.Done, len(out.Done))]
		return out, nil
	})
	if err != nil {
		return Page{}, err
	}
	// Report setup problems that apply before any file is chosen, without reading a file or calling a service.
	if s.desk != nil {
		if terms, terr := s.desk.Terms(ctx, aidesk.Job{Kind: aidesk.KindFile, For: spentOn}); terr == nil {
			switch terms.Blocked {
			case BlockedOff, BlockedKey, BlockedRefused, BlockedOffline, BlockedLimit:
				out.ServiceBlocked = terms.Blocked
			}
		}
	}
	return out, nil
}

func (w *world) finishedRow(h head) Row {
	account := w.account[h.AccountID]
	out := h.row(account.Name)
	out.tell(w.memory.brought[h.ID], account.Currency)
	if h.live() && h.Check != nil && h.Check.Off != nil && *h.Check.Off != 0 {
		off := money.New(*h.Check.Off, account.Currency)
		out.Off = &off
	}
	return out
}

func (w *world) oldRows() []Row {
	if len(w.old) == 0 {
		return nil
	}
	var out []Row
	booked := bookedBy(w.all)
	for _, d := range w.old {
		out = append(out, before{d, w.account[d.AccountID], w.base, w.units, booked[d.ID]}.row())
	}
	return out
}

// last is the day of the newest import that was not taken back.
func (w *world) last(now time.Time) time.Time {
	var out time.Time
	for _, h := range w.heads {
		if day := dateutil.RecordedDay(h.Added, now); h.live() && day.After(out) {
			out = day
		}
	}
	for _, d := range w.old {
		if day := dateutil.RecordedDay(d.UploadedAt, now); day.After(out) {
			out = day
		}
	}
	return out
}

func kinds(lists ...[]Row) []Kind {
	rows := slices.Concat(lists...)
	return slices.DeleteFunc([]Kind{Statement, Receipt, Orders}, func(kind Kind) bool {
		return !slices.ContainsFunc(rows, func(row Row) bool { return row.Kind == kind })
	})
}

func (w *world) matches(row Row, view View) bool {
	if view.AccountID != "" && w.accountOf(row.ID) != view.AccountID {
		return false
	}
	if view.Kind != "" && row.Kind != view.Kind {
		return false
	}
	search := words(view.Search)
	return search == "" || strings.Contains(words(row.File), search) || strings.Contains(words(row.Account), search)
}

func (w *world) headOf(importID string) head {
	if at, ok := w.headIdx[importID]; ok {
		return w.heads[at]
	}
	return head{}
}

func (w *world) accountOf(importID string) string {
	if h := w.headOf(importID); h.ID != "" {
		return h.AccountID
	}
	if d, ok, err := kernel.Get(w.r, kernel.Documents, importID); err == nil && ok {
		return d.AccountID
	}
	return ""
}

// reach is the last day the files of an account cover.
type reach struct {
	account domain.Account
	through time.Time
}

// reaches lists the accounts that files filled, the one that ends first in front. Only when no file
// is recent do older ones count.
func (w *world) reaches() []reach {
	list := func(since time.Time) []reach {
		last := map[string]time.Time{}
		for _, h := range w.heads {
			if h.live() && h.Kind == Statement && !h.To.IsZero() && !h.Added.Before(since) && h.To.After(last[h.AccountID]) {
				last[h.AccountID] = h.To
			}
		}
		var out []reach
		for _, a := range w.accounts {
			if through := last[a.ID]; !a.Archived && !through.IsZero() {
				out = append(out, reach{a, through})
			}
		}
		slices.SortStableFunc(out, func(a, b reach) int { return a.through.Compare(b.through) })
		return out
	}
	if out := list(w.today.AddDate(0, 0, -countsDays)); len(out) > 0 {
		return out
	}
	return list(time.Time{})
}

// isBehind reports whether the first of them ends well before every other one.
func isBehind(r []reach) bool {
	return len(r) > 1 && daysApart(r[0].through, r[1].through) >= behindDays
}

func endsOf(r []reach) []Reach {
	var out []Reach
	for i, x := range r {
		out = append(out, Reach{AccountID: x.account.ID, Account: x.account.Name, Through: x.through, Behind: i == 0 && isBehind(r)})
	}
	return out
}

func (w *world) answer(open []Row, old int, r []reach) Answer {
	if len(open) > 0 {
		out := Answer{Case: Waiting, Count: len(open)}
		if len(open) == 1 {
			one := open[0]
			out.File, out.Account, out.Lines, out.Need, out.Asks = one.File, one.Account, one.Counts.Lines, one.Counts.Need, one.Asks
		}
		return out
	}
	if len(r) > 0 {
		if isBehind(r) {
			return Answer{Case: Behind, Account: r[0].account.Name, AccountID: r[0].account.ID, Through: r[0].through, Others: r[1].through, Count: len(r)}
		}
		out := Answer{Case: Current, Through: r[0].through, Count: len(r)}
		if len(r) == 1 {
			out.Account, out.AccountID = r[0].account.Name, r[0].account.ID
		}
		return out
	}
	receipts := 0
	for _, h := range w.heads {
		if h.live() && h.Kind != Statement {
			receipts++
		}
	}
	switch {
	case receipts > 0:
		return Answer{Case: Receipts, Count: receipts}
	case old > 0:
		return Answer{Case: Unknown, Count: old}
	}
	return Answer{Case: Empty}
}

// concerns lists what does not add up, the newest first.
func (w *world) concerns() []Concern {
	var out []Concern
	byAccount := map[string][]head{}
	for _, h := range w.heads {
		if !h.live() || h.Check == nil {
			continue
		}
		account := w.account[h.AccountID]
		byAccount[h.AccountID] = append(byAccount[h.AccountID], h)
		if h.Check.Off == nil || *h.Check.Off == 0 {
			continue
		}
		c := Concern{
			Kind: ConcernOver, ImportID: h.ID, File: h.File, AccountID: h.AccountID, Name: account.Name,
			Amount: money.New(*h.Check.Off, account.Currency), From: h.From, To: h.To,
		}
		if c.Amount.IsNegative() {
			neg, err := c.Amount.NegChecked()
			if err != nil {
				continue
			}
			c.Kind, c.Amount = ConcernShort, neg
		}
		out = append(out, c)
	}
	for _, waits := range w.memory.waiting {
		h := w.headOf(waits.importID)
		if h.Kind == Receipt && daysApart(w.today, h.Added) >= waitsDays {
			out = append(out, Concern{
				Kind: ConcernReceipt, ImportID: h.ID, File: h.File, Name: waits.bought.Shop,
				Amount: money.New(waits.bought.Total, waits.bought.Currency), From: waits.bought.Day, To: waits.bought.Day,
			})
		}
	}
	for _, id := range sortedKeys(byAccount) {
		out = append(out, gaps(w.account[id], byAccount[id])...)
	}
	slices.SortStableFunc(out, func(a, b Concern) int { return b.To.Compare(a.To) })
	return out[:min(len(out), maxConcerns)]
}

// gaps finds statements that do not begin with the balance the one before ended with.
func gaps(account domain.Account, files []head) []Concern {
	files = slices.DeleteFunc(files, func(h head) bool { return h.Check.Start == nil && h.Check.End == nil })
	slices.SortStableFunc(files, func(a, b head) int { return cmp.Or(a.From.Compare(b.From), a.To.Compare(b.To)) })
	var out []Concern
	for i := 1; i < len(files); i++ {
		before, next := files[i-1], files[i]
		if before.Check.End == nil || next.Check.Start == nil || !next.From.After(before.To) {
			continue
		}
		if moved, err := money.Sub(*next.Check.Start, *before.Check.End); err == nil && moved != 0 {
			out = append(out, Concern{
				Kind: ConcernGap, ImportID: next.ID, File: next.File, AccountID: account.ID, Name: account.Name,
				Amount: money.New(moved, account.Currency), From: before.To, To: next.From,
			})
		}
	}
	return out
}
