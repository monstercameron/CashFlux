// SPDX-License-Identifier: MIT

package keep

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// most is how many records may lie beside the household. Writing a large household takes seconds on a
// phone, so while somebody works only the changes are written. With saved.JournalLimit records it is
// written whole when nobody looks (see Keeper.Tidy), and with this many in any case.
const most = 1000

var (
	_ device.Recorder       = (*Place)(nil)
	_ device.ValuesRecorder = (*Place)(nil)
)

// Add is that of device.Recorder. The changes lie beside the household in the form of the current app.
func (p *Place) Add(changes []store.RecordChange) (bool, error) {
	return p.AddWith(changes, nil)
}

// AddWith is Add that writes values in the same transaction as the changes. Values may not name a
// record of the household or its journal. It writes only over values that Get has returned or Set
// or AddWith has written, and otherwise returns device.ErrElsewhere without writing anything.
func (p *Place) AddWith(changes []store.RecordChange, values map[string]string) (bool, error) {
	for name := range values {
		if slices.Contains(household, name) || strings.HasPrefix(name, saved.RecordPrefix) {
			return false, fmt.Errorf("keep: %s belongs to the household", name)
		}
	}
	if len(changes) == 0 && len(values) > 0 {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	if err := p.lock(ctx); err != nil {
		return false, err
	}
	defer p.mu.Unlock()
	if err := p.mend(ctx); err != nil {
		return false, refusal(err)
	}
	if err := p.rebase(ctx); err != nil {
		return false, err
	}
	if !p.base.Wrapped || p.base.Generation == "" || saved.Version(p.base.Checkpoint) != store.SchemaVersion || len(p.seen.journal)+len(changes) >= most {
		return false, nil
	}
	save, err := p.base.Changes(changes, id.New(), func() { time.Sleep(time.Millisecond) })
	if err != nil {
		return false, err
	}
	// Whoever writes the household gives it another generation, so it need not be read to compare it.
	delete(save.Expected, saved.DatasetKey)
	for name, value := range values {
		save.Values[name] = value
		if name == saved.AIKey && p.lost {
			continue
		}
		if known, read := p.others[name]; read || value != "" {
			save.Expected[name] = known
		}
	}
	if err := p.disk.Write(ctx, save.Values, save.Expected); err != nil {
		return false, refusal(err)
	}
	next := Seen{Workspace: p.seen.Workspace, journal: slices.Clone(p.seen.journal), known: map[string]string{
		saved.DatasetKey: save.Next.Checkpoint, saved.GenerationKey: save.Next.Generation, saved.HeadKey: save.Next.Head, saved.OwnerKey: save.Next.Owner,
	}}
	for name := range save.Values {
		if strings.HasPrefix(name, saved.RecordPrefix) {
			next.journal = append(next.journal, name)
		}
	}
	p.hold(next)
	p.base = &save.Next
	for name, value := range values {
		p.others[name] = value
		p.lost = p.lost && name != saved.AIKey
	}
	return true, nil
}

// prepare does rebase now, because it takes long for a large household: when that was read or written anyway
// and not while somebody works. If it fails, the next change tries again.
func (p *Place) prepare() {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	_ = p.rebase(ctx)
}

// rebase finds out what the next change builds on, unless that is known from the last one. When what lies
// beside the household cannot be followed, base is one that nothing can be added to.
func (p *Place) rebase(ctx context.Context) error {
	if p.base != nil {
		return nil
	}
	var journal Contents
	if p.seen.known[saved.HeadKey] != "" {
		var err error
		if journal, err = p.disk.Read(ctx, nil, []string{saved.WorkspacePrefix(p.seen.Workspace)}); err != nil {
			return err
		}
	}
	base, err := saved.BaseOf(p.seen.Workspace, p.seen.known, p.snapshot(p.seen.Workspace, journal).Read)
	if err != nil {
		base = saved.Base{}
	}
	p.base = &base
	return nil
}

// Long reports whether so many changes lie beside the household that it should be written whole.
func (p *Place) Long() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.open && len(p.seen.journal) >= saved.JournalLimit
}

// Tidy writes the household whole when many changes lie beside it, so that it opens quickly the next time.
// It takes long for a large one. The app calls it when nobody looks at the window.
func (k *Keeper) Tidy(ctx context.Context) error {
	if k.isErased() || !k.place.Long() {
		return nil
	}
	if err := k.place.await(ctx); err != nil {
		return err
	}
	k.turn.Lock()
	defer k.turn.Unlock()
	if k.isErased() || k.Status().State != settings.SavingQuiet || !k.place.Long() {
		return nil
	}
	through := k.count()
	if err := k.home.Hand(ctx, func(dataset []byte) error {
		return k.place.Set(map[string]string{saved.DatasetKey: string(dataset)})
	}); err != nil {
		if errors.Is(err, ErrErased) {
			k.Stop()
			return ErrErased
		}
		if errors.Is(err, ErrGone) {
			k.gone()
			return ErrGone
		}
		if problem(err) == device.ProblemElsewhere {
			_, followErr := k.follow(ctx)
			if errors.Is(followErr, ErrGone) {
				return ErrGone
			}
			if k.isErased() {
				return ErrErased
			}
		}
		k.o.Log.WarnContext(ctx, "the changes stay beside the household", "err", err)
		return err // they are saved, and the next save says whether something is wrong
	}
	k.set(func() { k.clean(through) })
	return nil
}

// refusal returns err in the words of device.Drawer.
func refusal(err error) error {
	for _, known := range []struct{ here, there error }{{ErrChanged, device.ErrElsewhere}, {ErrNewer, device.ErrElsewhere}, {ErrServer, device.ErrElsewhere}, {ErrEarlier, device.ErrElsewhere}, {ErrFull, device.ErrNoRoom}, {ErrRefused, device.ErrRefused}} {
		if errors.Is(err, known.here) {
			return fmt.Errorf("%w: %w", known.there, err)
		}
	}
	return err
}
