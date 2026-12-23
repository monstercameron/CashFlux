// SPDX-License-Identifier: MIT

package keep

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/cryptobox"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/store"
)

// Why a household could not be opened. Nothing is written over it.
var (
	// ErrDamaged means that neither the household nor its backup can be read.
	ErrDamaged = errors.New("keep: the saved household is damaged")
	// ErrClosed is what a Place returns for writing before the household was opened.
	ErrClosed = errors.New("keep: the saved household is not open")
	// ErrServer means that the household belongs to an account on a server. What this app saved would not
	// be sent there, and the server's older state would replace it, so it does not save such a household.
	ErrServer = errors.New("keep: the saved household is kept on a server")
	// ErrPasscode means that an early version closed the household with a passcode that is needed first.
	ErrPasscode = errors.New("keep: the saved household needs its passcode")
)

// limit is how long the device may take for one transaction.
const limit = 90 * time.Second

// household are the records that say which household lies on the device, and in which state.
var household = []string{saved.DatasetKey, saved.GenerationKey, saved.HeadKey, saved.OwnerKey}

// Seen is a household as it lies on the device.
type Seen struct {
	// Dataset is the export, or nil if there is none.
	Dataset []byte
	// Workspace is the one it belongs to.
	Workspace string
	// known are the values of household, and journal the names of the records that go with them.
	known   map[string]string
	journal []string
}

// Place is where the open household and the device's other values lie. It is the device.Drawer of the
// new app. It writes only over what this window has read or written itself.
type Place struct {
	disk Disk
	// unlock undoes the passcode encryption of early versions. See saved.Snapshot.Open.
	unlock func(raw string) (string, error)

	mu   sync.Mutex
	open bool
	seen Seen
	// others are the values besides the household as this window has read or written them last.
	others map[string]string
}

var _ device.Drawer = (*Place)(nil)

// NewPlace returns the place on disk. unlock undoes the passcode encryption of early versions, and
// returns ErrPasscode while it cannot. Without one a household closed that way is not opened.
func NewPlace(disk Disk, unlock func(raw string) (string, error)) *Place {
	return &Place{disk: disk, unlock: unlock, others: make(map[string]string)}
}

// Open reads the household. This window may write nothing until it shows the household and calls Take.
// What is damaged is repaired as far as possible, and a copy of the original is kept.
func (p *Place) Open(ctx context.Context) (Seen, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.open = false
	for range 3 {
		seen, found, err := p.look(ctx)
		if err != nil {
			return Seen{}, err
		}
		if found.repair {
			seen, err = p.repair(ctx, seen, found, seen.Dataset)
			if errors.Is(err, ErrChanged) {
				continue
			}
			if err != nil {
				return Seen{}, fmt.Errorf("keep: repair the household: %w", err)
			}
		}
		return seen, nil
	}
	return Seen{}, fmt.Errorf("keep: open the household: %w", ErrChanged)
}

// StartOver puts dataset in place of a household that cannot be read, and lets this window write from
// now on. A copy of everything that was there is kept in the same transaction. Only a person may decide
// this, and never for what a newer version has saved.
func (p *Place) StartOver(ctx context.Context, dataset []byte) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	workspace, contents, err := p.read(ctx, true)
	if err != nil {
		return err
	}
	at := found{contents: contents, snapshot: p.snapshot(workspace, contents)}
	if _, _, _, err := at.snapshot.Recover(); errors.Is(err, store.ErrNewer) || newer(contents) {
		return fmt.Errorf("keep: start over: %w", ErrNewer)
	}
	if contents.Values[saved.OwnerKey] != "" {
		return fmt.Errorf("keep: start over: %w", ErrServer)
	}
	seen, err := p.repair(ctx, Seen{Workspace: workspace}, at, dataset)
	if err != nil {
		return fmt.Errorf("keep: start over: %w", err)
	}
	p.hold(seen)
	return nil
}

// Rescue returns a copy of everything that is on the device of a household, also of what cannot be read.
func (p *Place) Rescue(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	workspace, contents, err := p.read(ctx, true)
	if err != nil {
		return nil, err
	}
	return []byte(p.snapshot(workspace, contents).Copy()), nil
}

// Read returns the household on the device, whoever has written it.
func (p *Place) Read(ctx context.Context) (Seen, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	seen, _, err := p.look(ctx)
	return seen, err
}

// Look returns the household on the device if it is no longer the one that this window has read or
// written last, and false if it is. Take makes it the one that this window may write over.
func (p *Place) Look(ctx context.Context) (Seen, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.open {
		return Seen{}, false, ErrClosed
	}
	// Most of the time it is only this window's own write that was announced.
	now, err := p.disk.Read(ctx, household, nil)
	if err != nil {
		return Seen{}, false, err
	}
	if len(now.Errors) == 0 && same(p.seen.known, now.Values) {
		return Seen{}, false, nil
	}
	seen, _, err := p.look(ctx)
	if errors.Is(err, ErrNewer) || errors.Is(err, ErrServer) {
		p.open = false // not even a setting is written beside it
	}
	return seen, err == nil, err
}

// Take makes seen the household that this window may write over. The window must show it.
func (p *Place) Take(seen Seen) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.hold(seen)
}

// hold makes seen the household that is known. Its export is only for those who show it.
func (p *Place) hold(seen Seen) {
	seen.Dataset = nil
	p.seen, p.open = seen, true
}

func same(known, now map[string]string) bool {
	return !slices.ContainsFunc(household, func(name string) bool { return known[name] != now[name] })
}

// found is what look found besides the household.
type found struct {
	contents Contents
	snapshot saved.Snapshot
	repair   bool
}

// look reads the household without changing anything.
func (p *Place) look(ctx context.Context) (Seen, found, error) {
	// The backup is as large as the household, so it is read only when it is needed.
	for _, backup := range []bool{false, true} {
		workspace, contents, err := p.read(ctx, backup)
		if err != nil {
			return Seen{}, found{}, err
		}
		at := found{contents: contents, snapshot: p.snapshot(workspace, contents)}
		seen := Seen{Workspace: workspace, known: pick(contents.Values)}
		for name, value := range contents.Values {
			if value != "" && strings.HasPrefix(name, saved.WorkspacePrefix(workspace)) {
				seen.journal = append(seen.journal, name)
			}
		}
		switch {
		case newer(contents):
			return Seen{}, found{}, ErrNewer
		case contents.Values[saved.OwnerKey] != "":
			return Seen{}, found{}, ErrServer
		case backup && nothing(at.snapshot):
			return seen, at, nil
		}
		if err := p.closed(contents.Values[saved.DatasetKey]); err != nil {
			return Seen{}, found{}, err
		}
		dataset, _, repair, err := at.snapshot.Recover()
		switch {
		case errors.Is(err, store.ErrNewer):
			return Seen{}, found{}, fmt.Errorf("%w: %w", ErrNewer, err)
		case (err != nil || repair) && !backup:
			continue
		case errors.Is(err, saved.ErrNoCheckpoint):
			return Seen{}, found{}, fmt.Errorf("%w: %w", ErrDamaged, err)
		case err != nil:
			return Seen{}, found{}, err
		}
		seen.Dataset, at.repair = []byte(dataset), repair
		return seen, at, nil
	}
	return Seen{}, found{}, ErrDamaged // not reached: the second round returns
}

// newer reports whether a newer version wrote one of the records that belong to the household.
func newer(c Contents) bool {
	for _, err := range c.Errors {
		if errors.Is(err, ErrNewer) {
			return true
		}
	}
	return false
}

// closed returns why a household with the passcode encryption of early versions cannot be read. It is
// not damaged.
func (p *Place) closed(raw string) error {
	if !cryptobox.IsEnvelope([]byte(raw)) {
		return nil
	}
	if p.unlock == nil {
		return ErrPasscode
	}
	_, err := p.unlock(raw)
	return err
}

// nothing reports whether no household was ever saved here, or it was deleted on purpose.
func nothing(s saved.Snapshot) bool {
	return len(s.Errors) == 0 && s.Values[saved.DatasetKey] == "" && s.Values[saved.BackupKey] == "" && s.Values[saved.HeadKey] == "" && !s.HasUnclaimed(nil)
}

func pick(values map[string]string) map[string]string {
	out := make(map[string]string, len(household))
	for _, name := range household {
		out[name] = values[name]
	}
	return out
}

func (p *Place) snapshot(workspace string, c Contents) saved.Snapshot {
	return saved.Snapshot{Values: c.Values, Errors: c.Errors, Workspace: workspace, Open: p.unlock, Stored: c.Stored}
}

// read reads all records of the household that is open according to the device.
func (p *Place) read(ctx context.Context, backup bool) (string, Contents, error) {
	workspace := p.seen.Workspace
	if workspace == "" {
		workspace = saved.DefaultWorkspace
	}
	names := append([]string{saved.WorkspacesKey}, household...)
	if backup {
		names = append(names, saved.BackupKey)
	}
	for range 3 {
		contents, err := p.disk.Read(ctx, names, []string{saved.WorkspacePrefix(workspace)})
		if err != nil {
			return "", Contents{}, err
		}
		// Without these nobody knows whose household it is.
		for _, name := range []string{saved.WorkspacesKey, saved.OwnerKey} {
			if err := contents.Errors[name]; err != nil {
				return "", Contents{}, fmt.Errorf("%w: %s: %w", ErrDamaged, name, err)
			}
		}
		now, err := saved.Workspace(contents.Values[saved.WorkspacesKey])
		if err != nil {
			return "", Contents{}, fmt.Errorf("%w: %w", ErrDamaged, err)
		}
		if now == workspace {
			return workspace, contents, nil
		}
		workspace = now
	}
	return "", Contents{}, fmt.Errorf("keep: the workspace changes all the time: %w", ErrChanged)
}

// repair writes dataset in place of what was found, and keeps a copy of that.
func (p *Place) repair(ctx context.Context, seen Seen, at found, dataset []byte) (Seen, error) {
	prefix, compared := saved.WorkspacePrefix(seen.Workspace), append([]string{saved.WorkspacesKey, saved.BackupKey}, household...)
	var journal []string
	for name, value := range at.contents.Values {
		if strings.HasPrefix(name, prefix) {
			compared = append(compared, name)
			if value != "" {
				journal = append(journal, name)
			}
		}
	}
	for name := range at.contents.Errors {
		if strings.HasPrefix(name, prefix) {
			journal, compared = append(journal, name), append(compared, name)
		}
	}
	owner := at.contents.Values[saved.OwnerKey]
	values := saved.Whole(seen.Workspace, owner, id.New(), dataset, journal)
	values[saved.RecoveryPrefix+id.New()] = at.snapshot.Copy()
	if err := p.disk.Repair(ctx, values, at.contents, compared); err != nil {
		return Seen{}, err
	}
	out := Seen{Dataset: dataset, Workspace: seen.Workspace, known: pick(values)}
	out.known[saved.OwnerKey] = owner
	return out, nil
}

// Get is that of device.Drawer. The household comes back as a plain export.
func (p *Place) Get(name string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	if name == saved.DatasetKey {
		seen, _, err := p.look(ctx)
		return string(seen.Dataset), err
	}
	now, err := p.disk.Read(ctx, []string{name}, nil)
	if err != nil {
		return "", err
	}
	if err := now.Errors[name]; err != nil {
		return "", err
	}
	p.others[name] = now.Values[name]
	return now.Values[name], nil
}

// Set is that of device.Drawer. A value under the name of the household is a plain export.
func (p *Place) Set(values map[string]string) error {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.open {
		return ErrClosed
	}
	write, expected, next := make(map[string]string, len(values)+4), make(map[string]string), p.seen
	for name, value := range values {
		if name == saved.DatasetKey {
			continue
		}
		write[name] = value
		if known, ok := p.others[name]; ok {
			expected[name] = known
		}
	}
	if raw, ok := values[saved.DatasetKey]; ok {
		var err error
		if next, err = p.next(raw, values, write); err != nil {
			return err
		}
		maps.Copy(expected, p.seen.known)
	}
	if err := p.disk.Write(ctx, write, expected); err != nil {
		return refusal(err)
	}
	p.hold(next)
	for name, value := range values {
		if name != saved.DatasetKey {
			p.others[name] = value
		}
	}
	return nil
}

// next adds to write what puts raw on the device as the open household, and returns what is there then.
func (p *Place) next(raw string, values, write map[string]string) (Seen, error) {
	next, owner := Seen{Workspace: p.seen.Workspace}, p.seen.known[saved.OwnerKey]
	if list, ok := values[saved.WorkspacesKey]; ok {
		var err error
		if next.Workspace, err = saved.Workspace(list); err != nil {
			return Seen{}, err
		}
	}
	whole := saved.Erased(p.seen.journal)
	if raw != "" {
		whole = saved.Whole(next.Workspace, owner, id.New(), []byte(raw), p.seen.journal)
	}
	maps.Copy(write, whole)
	next.known = pick(whole)
	next.known[saved.OwnerKey] = owner
	return next, nil
}

// refusal returns err in the words of device.Drawer.
func refusal(err error) error {
	for _, known := range []struct{ here, there error }{{ErrChanged, device.ErrElsewhere}, {ErrFull, device.ErrNoRoom}, {ErrRefused, device.ErrRefused}} {
		if errors.Is(err, known.here) {
			return fmt.Errorf("%w: %w", known.there, err)
		}
	}
	return err
}
