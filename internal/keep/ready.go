// SPDX-License-Identifier: MIT

package keep

import (
	"bytes"
	"context"
	"errors"
	"fmt"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/saved"
)

// broken is a household of which a part could not be read, and what it is repaired with.
type broken struct {
	at      found
	dataset []byte
}

// await waits until this window may write; see Options.Ready. Whoever calls it holds nothing that the page
// needs to be drawn.
func (p *Place) await(ctx context.Context) error {
	if p.begin == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if err := p.begin(ctx); err != nil {
		return fmt.Errorf("keep: this version has not started yet: %w", err)
	}
	return nil
}

// lock is mu.Lock for writing: it waits until this window may write, and returns ErrClosed at once when the
// household is not open. After an error the caller holds nothing.
func (p *Place) lock(ctx context.Context) error {
	p.mu.Lock()
	if p.erased {
		p.mu.Unlock()
		return ErrErased
	}
	if p.gone {
		p.mu.Unlock()
		return ErrGone
	}
	open := p.open
	p.mu.Unlock()
	if !open {
		return ErrClosed
	}
	if err := p.await(ctx); err != nil {
		return err
	}
	p.mu.Lock()
	if p.erased {
		p.mu.Unlock()
		return ErrErased
	}
	if p.gone {
		p.mu.Unlock()
		return ErrGone
	}
	if !p.open {
		p.mu.Unlock()
		return ErrClosed
	}
	return nil
}

// mend writes the repaired household when Open has left that for later. It comes before any other write,
// which would lose what is damaged. ErrChanged means that there is another household by now, and Look
// returns that.
func (p *Place) mend(ctx context.Context) error {
	if p.erased {
		return ErrErased
	}
	if !p.open || p.seen.broken == nil {
		return nil
	}
	for range 3 {
		seen, err := p.repair(ctx, p.seen, p.seen.broken.at, p.seen.broken.dataset)
		if err == nil {
			p.hold(seen)
			return nil
		}
		if !errors.Is(err, ErrChanged) {
			return fmt.Errorf("keep: repair the household: %w", err)
		}
		now, _, err := p.look(ctx)
		if err != nil {
			return fmt.Errorf("keep: repair the household: %w", err)
		}
		if p.had() && now.Dataset == nil {
			p.open, p.gone = false, true
			return ErrGone
		}
		if now.Workspace != p.seen.Workspace || !bytes.Equal(now.Dataset, p.seen.broken.dataset) {
			break
		}
		// It is still what this window shows. Another window has repaired it, or changed the name of a workspace.
		if p.hold(now); now.broken == nil {
			return nil
		}
	}
	p.seen.known = map[string]string{saved.GenerationKey: "another one"} // so that Look does not take it for this one
	return fmt.Errorf("keep: repair the household: %w", ErrChanged)
}

// unchanged reports whether now has under names what this window has read or written last. What is damaged
// and not repaired yet counts as the same while it cannot be read.
func (p *Place) unchanged(names []string, now Contents) bool {
	for _, name := range names {
		unread := p.seen.broken != nil && p.seen.broken.at.contents.Errors[name] != nil
		if unread != (now.Errors[name] != nil) || p.seen.known[name] != now.Values[name] {
			return false
		}
	}
	return true
}

// await waits until this window may write, unless it saves nothing anyway. It comes before turn is taken,
// because the page may have to look what another window has saved before it is drawn. When the page that asked
// is left meanwhile, nothing is wrong with the storage: the save comes a little later by itself.
func (k *Keeper) await(ctx context.Context) error {
	if !k.saves() {
		return nil
	}
	err := k.place.await(ctx)
	if err != nil && errors.Is(ctx.Err(), context.Canceled) {
		k.set(func() {
			if k.stop == nil && k.changes > k.saved {
				k.plan(pause)
			}
		})
		return err
	}
	if err != nil {
		k.o.Log.WarnContext(ctx, "the household is not saved yet", "err", err)
		k.set(func() {
			if k.status.State == settings.SavingQuiet || k.status.State == settings.SavingFails {
				k.failed(settings.TroubleOther)
			}
		})
	}
	return err
}

// saves reports whether this window saves, or tries to.
func (k *Keeper) saves() bool {
	if k.isErased() {
		return false
	}
	state := k.Status().State
	return state != settings.SavingStopped && state != settings.SavingUnopened
}
