// SPDX-License-Identifier: MIT

package documents

import (
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/importtrail"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread"
	"github.com/monstercameron/CashFlux/internal/staging"
)

// The page before this one kept no lines. Since #617 it leaves a staging.Trail for an import: which
// line of the file became which transaction. A file that overlaps one of its imports is compared with
// that like with any other import; see remembered.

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
		m.files = append(m.files, trail.Files(importID)...)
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
		_, _, ok, err := importtrail.Follow(e.ID, exists, kernelread.Gone(tx))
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
