// SPDX-License-Identifier: MIT

package keep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Key opens the device's storage. The records in it stay as they are when it changes.
type Key interface {
	// Set makes the passcode open the storage, or this device alone for "". The storage is open and
	// stays so. Setting the same again does no harm: that happens after the app has stopped in between.
	Set(ctx context.Context, passcode string) error
	// Ready gets the record of the lock and returns ErrPasscode when the passcode has to be asked for
	// before the household opens, although the storage is open. That is so after early versions.
	Ready(lock string) error
	// Open opens what was closed with the passcode by itself, and returns ErrPasscode while the passcode
	// still has to be asked for.
	Open(closed []byte) ([]byte, error)
}

// ErrPending means that a change of the passcode has begun and is not finished. Until it is, either
// passcode may be the one that opens the storage, and nothing else is saved.
var ErrPending = errors.New("keep: a change of the passcode is not finished")

// ChangeLock puts everything that depends on the passcode under another one. prepare gets what lies on
// the device and returns what replaces it; see saved.NewLockChange. This window must have saved
// everything, and saves nothing meanwhile: see Keeper.Alone. After ErrPending the next Settle goes on.
// formal/saved/LockChange.tla is the model.
func (p *Place) ChangeLock(ctx context.Context, prepare func(now map[string]string, dataset, generation string) (*saved.LockChange, error)) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if err := p.lock(ctx); err != nil {
		return err
	}
	defer p.mu.Unlock()
	if p.key == nil {
		return ErrClosed
	}
	if err := p.settle(ctx); err != nil {
		return err
	}
	if err := p.mend(ctx); err != nil {
		return err
	}
	seen, at, err := p.look(ctx)
	if err != nil {
		return err
	}
	if p.had() && seen.Dataset == nil {
		p.open, p.gone = false, true
		return ErrGone
	}
	if at.repair || !same(p.seen.known, seen.known) {
		return ErrChanged
	}
	locks, err := p.disk.Read(ctx, saved.LockNames(), []string{saved.ParkedPrefix})
	if err != nil {
		return err
	}
	now := make(map[string]string, 11+len(locks.Values))
	for _, name := range saved.LockNames() {
		if err := locks.Errors[name]; err != nil {
			switch {
			case name == saved.AIKey && !errors.Is(err, ErrNewer):
				return fmt.Errorf("keep: read %s: %w: %w", name, saved.ErrAIKey, err)
			case name == saved.SignInsKey && !errors.Is(err, ErrNewer):
				return fmt.Errorf("keep: read %s: %w: %w", name, saved.ErrSignIns, err)
			default:
				return fmt.Errorf("keep: read %s: %w", name, err)
			}
		}
		now[name] = locks.Values[name]
	}
	for name, readErr := range locks.Errors {
		if strings.HasPrefix(name, saved.ParkedPrefix) {
			if errors.Is(readErr, ErrNewer) {
				return fmt.Errorf("keep: read %s: %w", name, readErr)
			}
			return fmt.Errorf("keep: read %s: %w: %w", name, saved.ErrParked, readErr)
		}
	}
	for name, val := range locks.Values {
		if strings.HasPrefix(name, saved.ParkedPrefix) && val != "" {
			now[name] = val
		}
	}
	maps.Copy(now, seen.known)
	now[saved.WorkspacesKey] = at.contents.Values[saved.WorkspacesKey]
	change, err := prepare(now, string(seen.Dataset), id.New())
	if err != nil {
		return err
	}
	raw, err := json.Marshal(change)
	if err != nil {
		return fmt.Errorf("keep: prepare the change of the passcode: %w", err)
	}
	// A newer household is found when the change is finished, and one with a change is not begun twice.
	if err := p.disk.Write(ctx, map[string]string{saved.LockChangeKey: string(raw)}, map[string]string{saved.LockChangeKey: ""}); err != nil {
		return err
	}
	p.pending = true
	return p.settle(ctx)
}

// Settle does what Open has left for later and has to come before the next save: it finishes a change of the
// passcode that has begun, also one that the app was stopped in, and repairs what is damaged.
func (p *Place) Settle(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	p.mu.Lock()
	err, broken := p.settle(ctx), p.open && p.seen.broken != nil
	p.mu.Unlock()
	if err != nil || !broken {
		return err
	}
	if err := p.await(ctx); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := p.mend(ctx); err != nil {
		return refusal(err)
	}
	return nil
}

func (p *Place) settle(ctx context.Context) error {
	if p.erased {
		return ErrErased
	}
	if !p.pending {
		return nil
	}
	if err := p.finish(ctx); err != nil {
		return fmt.Errorf("%w: %w", ErrPending, err)
	}
	p.pending = false
	return nil
}

// finish leaves alone what this version must not write, and reads the household for that as well.
func (p *Place) finish(ctx context.Context) error {
	now, err := p.disk.Read(ctx, append([]string{saved.LockChangeKey}, household...), nil)
	if err != nil {
		return err
	}
	// This comes before the change is read, since a newer version may have given that another form as well.
	if newer(now) || saved.Newer(now.Values[saved.DatasetKey]) {
		return ErrNewer
	}
	if now.Values[saved.OwnerKey] != "" {
		return ErrServer
	}
	if err := now.Errors[saved.LockChangeKey]; err != nil {
		return err
	}
	raw := now.Values[saved.LockChangeKey]
	if raw == "" {
		return nil // another window has finished it
	}
	change, old, err := saved.ReadLockChange(raw)
	if err != nil {
		return err
	}
	if saved.Newer(change.Values[saved.DatasetKey]) {
		return ErrNewer
	}
	if old {
		if err := change.Renew(now.Values[saved.HeadKey], now.Values[saved.GenerationKey]); err != nil {
			return err
		}
		change.Values[saved.GenerationKey] = id.New()
	}
	if p.key == nil {
		return ErrClosed
	}
	if err := p.key.Set(ctx, change.Passcode); err != nil {
		return err
	}
	values, expected := change.Finish(raw)
	if err := p.whole(ctx, pick(now.Values), values); err != nil {
		return err
	}
	err = p.disk.Write(ctx, values, expected)
	if errors.Is(err, ErrChanged) {
		around, compared, ok := change.FinishAround(raw)
		if !ok {
			return err
		}
		values, err = around, p.disk.Write(ctx, around, compared)
	}
	if err != nil {
		return err
	}
	p.replaced(values)
	return nil
}

// whole completes the household in values: with its backup, and without the changes that were kept beside
// it, which are in it now. known are the records that it replaces. A change that comes meanwhile has another
// head, and then nothing is written. A household from an earlier version stays in that form, so that the
// version before this one can still come back. The first save makes the copy then.
func (p *Place) whole(ctx context.Context, known, values map[string]string) error {
	workspace, err := saved.Workspace(values[saved.WorkspacesKey])
	if err != nil {
		return err
	}
	prefix := saved.WorkspacePrefix(workspace)
	now, err := p.disk.Read(ctx, nil, []string{prefix})
	if err != nil {
		return err
	}
	journal := slices.Collect(maps.Keys(now.Values))
	journal = slices.AppendSeq(journal, maps.Keys(now.Errors))
	dataset, generation := values[saved.DatasetKey], values[saved.GenerationKey]
	if dataset == "" || cryptobox.IsEnvelope([]byte(dataset)) {
		maps.Copy(values, saved.Erased(journal))
		values[saved.DatasetKey], values[saved.GenerationKey] = dataset, generation
		return nil
	}
	if older(saved.Version(dataset)) && saved.Version(known[saved.DatasetKey]) != store.SchemaVersion {
		maps.Copy(values, saved.WholeAsItWas(workspace, values[saved.OwnerKey], generation, []byte(dataset), journal))
		return nil
	}
	maps.Copy(values, saved.Whole(workspace, values[saved.OwnerKey], generation, []byte(dataset), journal))
	return p.copyBefore(ctx, workspace, known, values)
}

// replaced notes what finish has written.
func (p *Place) replaced(values map[string]string) {
	p.cache.forgetMap(values)
	for _, name := range saved.LockNames() {
		p.others[name] = values[name]
	}
	if _, whole := values[saved.DatasetKey]; !whole || !p.open {
		return // what is there now is found as something new
	}
	owner := p.seen.known[saved.OwnerKey]
	p.seen.known, p.seen.journal, p.seen.broken, p.base = pick(values), nil, nil, nil
	p.seen.known[saved.OwnerKey] = owner
}
