// SPDX-License-Identifier: MIT

package artifacts

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/fileuse"
)

type service struct {
	k *kernel.Kernel

	mu sync.Mutex
	// read is what reading the contents of a file showed, until they are written again.
	read map[string]reading
}

// New returns the artifacts area on k. Contents are kept in the kernel's Files.
func New(k *kernel.Kernel) API { return &service{k: k, read: map[string]reading{}} }

// book is the records the area works with, as the member may see them.
type book struct {
	now      time.Time
	today    time.Time
	memberID string
	canEdit  bool
	uses     map[string][]fileuse.Use
	places   artifacts.Places // what the device has noted about files that it does not have
}

func placesOf(r kernel.Reader) (artifacts.Places, error) {
	saved, _, err := kernel.Value(r, kernel.Values, artifacts.PlacesKey)
	return artifacts.ReadPlaces(saved), err
}

// gone says what became of contents that are not on this device.
func (b *book) gone(fileID string) State {
	switch b.places.Of(fileID) {
	case artifacts.WasHere:
		return Missing
	case artifacts.CameAlone:
		return Elsewhere
	}
	return NotHere
}

var fileUsesDeps = []string{
	kernel.Accounts.Table(),
	kernel.Transactions.Table(),
	kernel.Goals.Table(),
	kernel.Placements.Table(),
	kernel.CustomPages.Table(),
	kernel.Categories.Table(),
	kernel.Artifacts.Table(),
	kernel.Molecules.Table(),
	kernel.Values.Table(),
}

func cloneFileUses(in map[string][]fileuse.Use) map[string][]fileuse.Use {
	if in == nil {
		return nil
	}
	out := make(map[string][]fileuse.Use, len(in))
	for k, list := range in {
		cloned := make([]fileuse.Use, len(list))
		for i, u := range list {
			if u.Amount != nil {
				amt := *u.Amount
				u.Amount = &amt
			}
			cloned[i] = u
		}
		out[k] = cloned
	}
	return out
}

func cachedFileUses(r kernel.Reader, now time.Time) (map[string][]fileuse.Use, error) {
	return kernel.Cached(r, "artifacts.fileUses", dateutil.DayZoneKey(now), fileUsesDeps, cloneFileUses, func() (map[string][]fileuse.Use, error) {
		return fileuse.Of(r, now)
	})
}

func (s *service) book(r kernel.Reader) (*book, error) {
	now, today := s.k.Now(), s.k.Today()
	if tx, ok := r.(*kernel.Tx); ok {
		now, today = tx.Now(), tx.Today()
	}
	places, err := placesOf(r)
	if err != nil {
		return nil, err
	}
	uses, err := cachedFileUses(r, now)
	return &book{now: now, today: today, memberID: s.k.Actor().MemberID, canEdit: s.k.Allows(kernel.EditRecords), uses: uses, places: places}, err
}

func (s *service) bookFile(r kernel.Reader, fileID string) (*book, error) {
	now, today := s.k.Now(), s.k.Today()
	if tx, ok := r.(*kernel.Tx); ok {
		now, today = tx.Now(), tx.Today()
	}
	b := &book{now: now, today: today, memberID: s.k.Actor().MemberID, canEdit: s.k.Allows(kernel.EditRecords)}
	if fileID == "" {
		return b, nil
	}
	uses, err := cachedFileUses(r, now)
	if err != nil {
		return b, err
	}
	if b.places, err = placesOf(r); err != nil {
		return b, err
	}
	if list := uses[fileID]; len(list) > 0 {
		b.uses = map[string][]fileuse.Use{fileID: list}
	}
	return b, nil
}

// seen returns the uses of a file that the member may see, and how many others there are.
func (b *book) seen(fileID string) (shown []fileuse.Use, hidden int) {
	for _, use := range b.uses[fileID] {
		if use.SeenBy(b.memberID) {
			shown = append(shown, use)
		} else {
			hidden++
		}
	}
	return shown, hidden
}

// sees reports whether the file exists for the member.
func (b *book) sees(fileID string) bool {
	shown, hidden := b.seen(fileID)
	return len(shown) > 0 || hidden == 0
}

// require returns a file that the member may see.
func (b *book) require(r kernel.Reader, fileID string) (domain.Artifact, error) {
	file, err := kernel.Require(r, kernel.Artifacts, fileID)
	if err == nil && !b.sees(fileID) {
		err = fmt.Errorf("%w: file %q", kernel.ErrNotFound, fileID)
	}
	return file, err
}

// change runs a command on one file that the member may see.
func (s *service) change(ctx context.Context, name, fileID string, plan func(tx *kernel.Tx, b *book, file domain.Artifact) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "artifacts." + name, Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		b, err := s.book(tx)
		if err != nil {
			return err
		}
		file, err := b.require(tx, fileID)
		if err != nil {
			return err
		}
		return plan(tx, b, file)
	}})
}

// refuse returns the error for one problem with what was asked.
func refuse(field, code string, args ...any) error {
	var problems kernel.Problems
	problems.Add(field, code, args...)
	return problems.Err()
}

// known is one file with everything that the records say about it.
type known struct {
	domain.Artifact
	stamp  kernel.Stamp
	uses   []fileuse.Use
	hidden int
}

// one reads a file that the member may see.
func (s *service) one(ctx context.Context, fileID string) (*book, known, error) {
	type found struct {
		*book
		known
	}
	out, err := kernel.Query(ctx, s.k, func(r kernel.Reader) (found, error) {
		b, err := s.bookFile(r, fileID)
		if err != nil {
			return found{}, err
		}
		file, err := b.require(r, fileID)
		if err != nil {
			return found{}, err
		}
		stamp, err := kernel.StampOf(r, kernel.Artifacts, fileID)
		shown, hidden := b.seen(fileID)
		return found{b, known{Artifact: file, stamp: stamp, uses: shown, hidden: hidden}}, err
	})
	return out.book, out.known, err
}

// use turns a use into what a page shows.
func (b *book) use(u fileuse.Use) Use {
	return Use{
		Target: Target{Kind: UseKind(u.Kind), RecordID: u.RecordID}, Name: u.Name, Slug: u.Slug, Account: u.Account, Amount: u.Amount,
		Day: u.Day, Until: u.Until, CanDetach: b.canEdit && (u.Kind == fileuse.Transaction || u.Kind == fileuse.Account),
	}
}

// soon is how many days ahead a paper that runs out counts as Soon.
const soon = 30

// until returns the day the paper runs out: the next one of its uses, or else the last that is over.
func (b *book) until(uses []fileuse.Use) time.Time {
	var next, over time.Time
	for _, use := range uses {
		switch {
		case use.Until.IsZero():
		case use.Until.Before(b.today):
			if use.Until.After(over) {
				over = use.Until
			}
		case next.IsZero() || use.Until.Before(next):
			next = use.Until
		}
	}
	if next.IsZero() {
		return over
	}
	return next
}

func has(uses []fileuse.Use, kinds ...fileuse.Kind) bool {
	return slices.ContainsFunc(uses, func(u fileuse.Use) bool { return slices.Contains(kinds, u.Kind) })
}
