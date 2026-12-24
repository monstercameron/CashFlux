// SPDX-License-Identifier: MIT

package documents

import (
	"math"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/dedupe"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/staging"
)

// The page before this one kept no lines. Since #617 it leaves a staging.Trail for an import: which
// line of the file became which transaction. A file that overlaps one of its imports is compared with
// that, so that a payment is known although its name, day or amount was corrected since.

func readTrail(r kernel.Reader, importID string) (staging.Trail, error) {
	text, _, err := kernel.Value(r, kernel.Values, staging.TrailPrefix+importID)
	if err != nil || text == "" {
		return nil, err
	}
	return staging.ReadTrail(text)
}

// follow adds the trails of the imports from before.
func (m *memory) follow(r kernel.Reader, heads []head, old []domain.Document) error {
	add := func(importID string, photo bool) error {
		trail, err := readTrail(r, importID)
		if err != nil || len(trail) == 0 {
			return err
		}
		m.trails = append(m.trails, trail)
		for _, e := range trail {
			if e.LinkedBefore != nil {
				continue
			}
			m.known[e.ID] = true
			m.lines[e.ID] = m.lines[e.ID] || !photo // A photo can be a receipt, whose payment is still to come.
		}
		return nil
	}
	for _, h := range heads {
		if h.Old {
			if err := add(h.ID, h.Kind != Statement); err != nil {
				return err
			}
		}
	}
	for _, d := range old {
		if err := add(d.ID, d.Kind == domain.DocImage); err != nil {
			return err
		}
	}
	return nil
}

// forgetBooked takes out of a trail what is not there any more, because its import was taken back. Then the
// file can be imported again.
func forgetBooked(tx *kernel.Tx, importID string) error {
	trail, err := readTrail(tx, importID)
	if err != nil || len(trail) == 0 {
		return err
	}
	there, err := kernel.ByID(tx, kernel.Transactions)
	if err != nil {
		return err
	}
	exists := func(id string) bool { _, ok := there[id]; return ok }
	left := staging.Trail{}
	for _, e := range trail {
		if e.LinkedBefore != nil {
			continue
		}
		_, _, ok, err := importtrail.Follow(e.ID, exists, gone(tx))
		if err != nil {
			return err
		}
		if ok {
			left = append(left, e)
		}
	}
	text, err := left.Text()
	if err != nil {
		return err
	}
	return kernel.SetValue(tx, kernel.Values, staging.TrailPrefix+importID, text)
}

// earlierKeys names the lines as a trail does: with the sign that the file has, whatever a person said
// about it since. A line that cannot be read or is not from the file has no name.
func (in *imported) earlierKeys(s said, code string) []string {
	out := make([]string, len(in.lines))
	next := 0
	for i, l := range in.lines {
		if l.Number == 0 {
			continue
		}
		read := s.file[next]
		next++
		if read.Flaw != "" || !read.HasAmount || read.Amount == math.MinInt64 {
			continue
		}
		if s.reading.Turned {
			read.Amount = -read.Amount
		}
		out[i] = dedupe.Key(domain.Transaction{AccountID: in.AccountID, Date: read.Day, Desc: read.Text, Amount: money.New(read.Amount, code)})
	}
	return out
}

// earlier is a transaction that a line of an earlier import stands for.
type earlier struct {
	id   string // the one that stands for it now, or "" when it was deleted
	at   time.Time
	used bool
	// taken: nothing of its import is left, and nobody noted that it was deleted. Then the data from
	// before the import was restored.
	taken bool
}

// earlierLines returns what the trails know, by the name of the line. Each transaction is there once,
// however many files had it.
func (c *court) earlierLines() (map[string][]*earlier, error) {
	exists := func(id string) bool { _, ok := c.byID[id]; return ok }
	all, out := map[string]*earlier{}, map[string][]*earlier{}
	for _, trail := range c.memory.trails {
		var of []*earlier
		for _, e := range trail {
			found := all[e.ID]
			if found == nil {
				now, at, _, err := importtrail.Follow(e.ID, exists, gone(c.r))
				if err != nil {
					return nil, err
				}
				found = &earlier{id: now, at: at, taken: true}
				all[e.ID] = found
			}
			if of = append(of, found); !slices.Contains(out[e.Key], found) {
				out[e.Key] = append(out[e.Key], found)
			}
		}
		if slices.ContainsFunc(of, func(e *earlier) bool { return e.id != "" }) {
			for _, e := range of {
				e.taken = false
			}
		}
	}
	return out, nil
}

// recognizeEarlier finds the lines that an import from before had. Equal lines are several payments, so
// each line takes one of them. What is there comes before what was deleted.
func (c *court) recognizeEarlier(s said) error {
	if len(c.memory.trails) == 0 {
		return nil
	}
	lines, err := c.earlierLines()
	if err != nil {
		return err
	}
	names := c.in.earlierKeys(s, c.account.Currency)
	take := func(name string, fits func(*earlier) bool) *earlier {
		for _, e := range lines[name] {
			if !e.used && fits(e) {
				e.used = true
				return e
			}
		}
		return nil
	}
	deleted := func(e *earlier) bool { return e.id == "" && (!e.taken || !e.at.IsZero()) }
	for i, v := range c.verdicts {
		if v.state == StateHere {
			take(names[i], func(e *earlier) bool { return e.id == v.id })
		}
	}
	for i := range c.verdicts {
		if v := &c.verdicts[i]; v.state == "" {
			if e := take(names[i], func(e *earlier) bool { return e.id != "" }); e != nil {
				c.here(v, e.id)
				v.known = true
			}
		}
	}
	for i, v := range c.verdicts {
		if v.state == StateLeft { // What was left out is not one that is there.
			take(names[i], deleted)
		}
	}
	for i := range c.verdicts {
		if v := &c.verdicts[i]; v.state == "" && v.doubt == "" {
			if e := take(names[i], deleted); e != nil {
				v.doubt, v.deleted = DoubtDeleted, e.at
			}
		}
	}
	return nil
}
