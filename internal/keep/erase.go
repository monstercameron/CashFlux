// SPDX-License-Identifier: MIT

package keep

import (
	"context"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
)

var (
	// ErrErased means that the device was erased. Nothing more is written to it from this window.
	ErrErased = errors.New("keep: the device was erased")
	// ErrGone means that what was saved on the device vanished without this window knowing that somebody
	// erased it. Nothing is written by itself until the person chooses SaveAgain.
	ErrGone = errors.New("keep: what was saved on the device is gone")
)

// Close stops this Place from writing anything more, after the device is erased.
func (p *Place) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.close()
}

// close marks the device erased with mu held.
func (p *Place) close() {
	p.cache.clear()
	p.open, p.erased, p.gone, p.base, p.pending = false, true, false, nil, false
}

// had reports whether this window has already seen a saved household on the device. The caller holds mu.
// A generation key alone can come from settings or lock changes on an empty device, so only a saved
// dataset (or a damaged one awaiting repair) counts as a household that could vanish.
func (p *Place) had() bool {
	return p.seen.known[saved.DatasetKey] != "" || p.seen.broken != nil
}

// SaveAgain writes dataset onto an empty device after what was saved there vanished (ErrGone), and lets
// this window save again. It fails with ErrChanged if anything appeared on the device in the meantime,
// and with ErrErased if the device was erased. Only a person may decide this.
func (p *Place) SaveAgain(ctx context.Context, dataset []byte) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if err := p.await(ctx); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.erased {
		return ErrErased
	}
	seen, at, err := p.look(ctx)
	if err != nil {
		return fmt.Errorf("keep: save again: %w", err)
	}
	if seen.Dataset != nil {
		return fmt.Errorf("keep: save again: %w", ErrChanged)
	}
	workspace := seen.Workspace
	if workspace == "" {
		workspace = saved.DefaultWorkspace
	}
	values := saved.Whole(workspace, at.contents.Values[saved.OwnerKey], id.New(), dataset, nil)
	expected := map[string]string{
		saved.DatasetKey:    "",
		saved.GenerationKey: at.contents.Values[saved.GenerationKey],
		saved.HeadKey:       at.contents.Values[saved.HeadKey],
		saved.BackupKey:     at.contents.Values[saved.BackupKey],
		saved.OwnerKey:      at.contents.Values[saved.OwnerKey],
		saved.WorkspacesKey: at.contents.Values[saved.WorkspacesKey],
	}
	if err := p.disk.Write(ctx, values, expected); err != nil {
		return fmt.Errorf("keep: save again: %w", err)
	}
	next := Seen{Workspace: workspace, known: pick(values)}
	clear(p.others)
	p.hold(next)
	p.prepare()
	return nil
}

// Stop stops this window from saving anything more, after the device is erased.
func (k *Keeper) Stop() {
	k.place.Close()
	k.set(func() {
		if k.stop != nil {
			k.stop()
			k.stop = nil
		}
		k.erased = true
		k.saved, k.copied, k.tries, k.lacks = k.changes, k.changes, 0, false
		k.status = settings.SavingStatus{}
	})
}

func (k *Keeper) isErased() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.erased
}

// gone stops saving with TroubleGone and marks the household as not yet copied so closing warns.
func (k *Keeper) gone() {
	k.set(func() {
		k.halt(settings.TroubleGone)
		if !k.erased {
			k.copied = min(k.copied, k.changes-1)
		}
	})
}

// SaveAgain implements settings.Saving: writes what this window holds onto the empty device again after
// TroubleGone, and resumes saving. Only a person may decide this.
func (k *Keeper) SaveAgain(ctx context.Context) error {
	k.turn.Lock()
	defer k.turn.Unlock()
	if k.isErased() {
		return ErrErased
	}
	switch status := k.Status(); {
	case status.State == settings.SavingQuiet:
		return nil
	case status.State != settings.SavingStopped || status.Trouble != settings.TroubleGone:
		return ErrClosed
	}
	if err := k.place.await(ctx); err != nil {
		return err
	}
	through := k.count()
	if err := k.home.Hand(ctx, func(dataset []byte) error { return k.place.SaveAgain(ctx, dataset) }); err != nil {
		return err
	}
	k.set(func() { k.clean(through) })
	return nil
}

// Leave saves what is not saved before the window closes, and reports whether there is anything. The
// device may be slower than the window, so the app warns when it is true.
func (k *Keeper) Leave() bool {
	if !k.Unsaved() {
		return false
	}
	if k.Status().State != settings.SavingStopped {
		go func() { _ = k.Save(context.Background()) }()
	}
	return true
}

// Unsaved reports whether changes that commands made (or the last copy of a household whose saved data
// vanished) would be lost if the window closed now. SaveAll also finds what changed without a command.
func (k *Keeper) Unsaved() bool {
	k.mu.Lock()
	erased, status := k.erased, k.now()
	k.mu.Unlock()
	return !erased && status.State != settings.SavingUnopened && status.Unsaved > 0 && (status.State != settings.SavingStopped || !status.Copied)
}

// SaveAll returns nil when nothing would be lost if the page were loaded again now. That can also be true
// of a window that saves nothing: it could not open the household, or another one has stopped it, and
// it has no changes that no copy has. Loading a newer version is often what helps there.
func (k *Keeper) SaveAll(ctx context.Context) error {
	for range 3 {
		if k.isErased() {
			return nil
		}
		if state := k.Status().State; (state == settings.SavingUnopened || state == settings.SavingStopped) && !k.Unsaved() {
			return nil
		}
		if err := k.Save(ctx); err != nil {
			if errors.Is(err, ErrErased) {
				return nil
			}
			return err
		}
		if !k.Unsaved() {
			return nil
		}
	}
	return ErrUnsaved // somebody goes on changing something
}
