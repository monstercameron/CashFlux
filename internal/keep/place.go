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
	// ErrMissing means that the household can be read, but not everything that was saved in it.
	ErrMissing = errors.New("keep: a part of the saved household cannot be read")
	// ErrClosed is what a Place returns for writing before the household was opened.
	ErrClosed = errors.New("keep: the saved household is not open")
	// ErrServer means that the household belongs to an account on a server. What this app saved would not
	// be sent there, and the server's older state would replace it, so it does not save such a household.
	ErrServer = errors.New("keep: the saved household is kept on a server")
	// ErrOwner means that the record is unreadable that says whether the household belongs to an account
	// on a server. It is treated as one that may.
	ErrOwner = errors.New("keep: nobody can read whose household this is")
	// ErrPasscode means that an early version closed the household with a passcode that is needed first.
	ErrPasscode = errors.New("keep: the saved household needs its passcode")
)

// errList means that nobody can read which workspace is open. It is always ErrDamaged as well.
var errList = errors.New("keep: the list of workspaces is damaged")

// limit is how long the device may take for one transaction.
const limit = 90 * time.Second

// household are the records that say which household lies on the device, and in which state. The first one is
// the large one.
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
	// broken is what has to be repaired before anything else is written, or nil.
	broken *broken
	// lacks means that it was damaged and something may be missing in it.
	lacks bool
	// unread means that these are saved changes, and not only the names of the workspaces. missing is how many at
	// least, or 0 when nobody can tell.
	unread  bool
	missing int
}

// Place is where the open household and the device's other values lie. It is the device.Drawer of the
// new app. It writes only over what this window has read or written itself.
type Place struct {
	disk Disk
	// unlock undoes the passcode encryption of early versions. See saved.Snapshot.Open.
	unlock func(raw string) (string, error)
	key    Key
	now    func() time.Time
	// begin is Options.Ready, or nil.
	begin func(ctx context.Context) error

	mu          sync.Mutex
	open        bool
	erased      bool
	gone        bool
	fromEarlier bool // Open read a household written by an earlier schema version
	seen        Seen
	// base is what the next change builds on, or nil when nobody has looked yet.
	base *saved.Base
	// others are the values besides the household as this window has read or written them last.
	others map[string]string
	// lost says that the record of the AI key was damaged when it was last read. A new one replaces it.
	lost bool
	// pending says that a change of the passcode is not finished.
	pending bool
	// cache remembers opt-in small non-household records when cross-tab invalidation is wired.
	cache readCache
}

var _ device.Drawer = (*Place)(nil)

// NewPlace returns the place on disk. unlock undoes the passcode encryption of early versions, and
// returns ErrPasscode while it cannot. Without one a household closed that way is not opened.
func NewPlace(disk Disk, unlock func(raw string) (string, error)) *Place {
	return &Place{disk: disk, unlock: unlock, others: make(map[string]string), now: time.Now}
}

// WithKey lets the passcode be changed with key, and changes be finished that the app was stopped in.
// It returns p.
func (p *Place) WithKey(key Key) *Place {
	p.key = key
	return p
}

// Open reads the household. This window may write nothing until it shows the household and calls Take.
// What is damaged is repaired as far as possible, and a copy of the original is kept. With Options.Ready
// that waits for the first write, and so it does when saved changes are missing, because a person decides
// about that. A change of the passcode that has begun is finished first, with ErrPending if that does not
// work. That does not wait, since the household cannot be read before, and leaves the household in the form
// of the version that began it.
func (p *Place) Open(ctx context.Context) (Seen, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cache.clear()
	if p.erased {
		return Seen{}, ErrErased
	}
	p.open, p.fromEarlier = false, false
	begun, err := p.disk.Read(ctx, []string{saved.LockChangeKey}, nil)
	if err != nil {
		return Seen{}, err
	}
	p.pending = begun.Values[saved.LockChangeKey] != "" || begun.Errors[saved.LockChangeKey] != nil
	if err := p.settle(ctx); err != nil {
		return Seen{}, err
	}
	if err := p.ready(ctx); err != nil {
		return Seen{}, err
	}
	for range 3 {
		seen, _, err := p.look(ctx)
		if err != nil {
			return Seen{}, err
		}
		if seen.broken != nil && !seen.unread && p.begin == nil {
			seen, err = p.repair(ctx, seen, seen.broken.at, seen.Dataset)
			if errors.Is(err, ErrChanged) {
				continue
			}
			if err != nil {
				return Seen{}, fmt.Errorf("keep: repair the household: %w", err)
			}
		}
		p.fromEarlier = seen.Dataset != nil && older(saved.Version(p.plain(seen.known[saved.DatasetKey])))
		return seen, nil
	}
	return Seen{}, fmt.Errorf("keep: open the household: %w", ErrChanged)
}

// FromEarlier reports whether Open read a household written by an earlier schema version.
func (p *Place) FromEarlier() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fromEarlier
}

func (p *Place) ready(ctx context.Context) error {
	if p.key == nil {
		return nil
	}
	now, err := p.disk.Read(ctx, []string{saved.LockKey}, nil)
	if err != nil {
		return err
	}
	if err := now.Errors[saved.LockKey]; err != nil {
		return fmt.Errorf("keep: read %s: %w", saved.LockKey, err)
	}
	return p.key.Ready(now.Values[saved.LockKey])
}

// StartOver puts dataset in place of a household that cannot be read, and lets this window write from
// now on. A copy of everything that was there is kept in the same transaction. Only a person may decide
// this, and never for what a newer version has saved, or what belongs to a server or may do so.
//
// When nobody can say which workspace was open, the dataset goes into a new one, and all others are listed
// again, so that none of them is lost.
func (p *Place) StartOver(ctx context.Context, dataset []byte) error {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	if err := p.await(ctx); err != nil {
		return err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cache.clear()
	if p.erased {
		return ErrErased
	}
	workspace, contents, err := p.read(ctx, true)
	if errors.Is(err, errList) {
		workspace = ""
		contents, err = p.disk.Read(ctx, everything(), []string{saved.RecordPrefix})
	}
	if err != nil {
		return err
	}
	if err := foreign(contents); err != nil {
		return fmt.Errorf("keep: start over: %w", err)
	}
	at := p.found(workspace, contents)
	if workspace == "" && !at.lost {
		return fmt.Errorf("keep: start over: %w", ErrChanged)
	}
	probe := at.snapshot
	if workspace == "" {
		var backup saved.Backup
		_ = json.Unmarshal([]byte(contents.Values[saved.BackupKey]), &backup)
		probe.Workspace = backup.Workspace // so that a newer backup is recognised
	}
	if _, _, _, err := probe.Recover(); errors.Is(err, store.ErrNewer) {
		return fmt.Errorf("keep: start over: %w", ErrNewer)
	}
	seen, err := p.repair(ctx, Seen{Workspace: workspace}, at, dataset)
	if err != nil {
		return fmt.Errorf("keep: start over: %w", err)
	}
	p.hold(seen)
	return nil
}

// Rescue returns a copy of everything that is on the device of all workspaces, also of what cannot be
// read. It fails only when the device hands out nothing. Keys, sign-ins and the app lock are not in it.
func (p *Place) Rescue(ctx context.Context) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	contents, err := p.disk.Read(ctx, everything(), []string{saved.RecordPrefix, saved.ParkedPrefix, saved.RecoveryPrefix, saved.BeforePrefix})
	if err != nil {
		return nil, err
	}
	workspace, err := active(contents)
	if err != nil {
		workspace = "" // the copy says that nobody knows it
	}
	return []byte(p.snapshot(workspace, contents).Copy()), nil
}

// Read returns the household on the device, whoever has written it.
func (p *Place) Read(ctx context.Context) (Seen, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.again(ctx)
}

// Look returns the household on the device if it is no longer the one that this window has read or
// written last, and false if it is. Take makes it the one that this window may write over.
func (p *Place) Look(ctx context.Context) (Seen, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.erased {
		return Seen{}, false, ErrErased
	}
	if p.gone {
		return Seen{}, false, ErrGone
	}
	if !p.open {
		return Seen{}, false, ErrClosed
	}
	// Most of the time it is only this window's own write that was announced.
	// The household itself is large. Whoever writes it changes its generation as well.
	names := household
	if p.seen.known[saved.GenerationKey] != "" {
		names = household[1:]
	}
	now, err := p.disk.Read(ctx, names, nil)
	if err != nil {
		return Seen{}, false, err
	}
	if p.unchanged(names, now) {
		return Seen{}, false, nil
	}
	p.cache.clear()
	seen, err := p.again(ctx)
	if errors.Is(err, ErrNewer) || errors.Is(err, ErrServer) || errors.Is(err, ErrEarlier) {
		p.open = false // not even a setting is written beside it
	}
	return seen, err == nil, err
}

// Take makes seen the household that this window may write over. The window must show it.
func (p *Place) Take(seen Seen) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.erased {
		return
	}
	p.hold(seen)
	p.prepare()
}

// hold makes seen the household that is known. Its export is only for those who show it.
func (p *Place) hold(seen Seen) {
	seen.Dataset = nil
	p.seen, p.base, p.open, p.gone = seen, nil, true, false
}

func same(known, now map[string]string) bool {
	return !slices.ContainsFunc(household, func(name string) bool { return known[name] != now[name] })
}

// found is what look found besides the household.
type found struct {
	contents Contents
	snapshot saved.Snapshot
	repair   bool
	// lost means that the list of workspaces cannot be read and has to be written anew.
	lost bool
}

func (p *Place) found(workspace string, contents Contents) found {
	_, err := active(contents)
	return found{contents: contents, snapshot: p.snapshot(workspace, contents), lost: err != nil}
}

// everything returns the names of the open household and of the list of workspaces.
func everything() []string {
	return append([]string{saved.WorkspacesKey, saved.BackupKey}, household...)
}

// active returns the workspace that is open by the list, or errList.
func active(c Contents) (string, error) {
	err := c.Errors[saved.WorkspacesKey]
	if err == nil {
		var workspace string
		if workspace, err = saved.Workspace(c.Values[saved.WorkspacesKey]); err == nil {
			return workspace, nil
		}
	}
	return "", fmt.Errorf("%w: %w: %w", ErrDamaged, errList, err)
}

// foreign returns why this version may not write a household, however damaged it is.
func foreign(c Contents) error {
	switch owner := c.Errors[saved.OwnerKey]; {
	case newer(c):
		return ErrNewer
	case owner != nil:
		return fmt.Errorf("%w: %w", ErrOwner, owner)
	case c.Values[saved.OwnerKey] != "":
		return ErrServer
	}
	return nil
}

// look reads the household without changing anything.
func (p *Place) look(ctx context.Context) (Seen, found, error) {
	// The backup is as large as the household, so it is read only when it is needed.
	for _, backup := range []bool{false, true} {
		workspace, contents, err := p.read(ctx, backup)
		if !backup && errors.Is(err, errList) {
			continue // the backup may say which workspace it is
		}
		if err != nil {
			return Seen{}, found{}, err
		}
		if err := foreign(contents); err != nil {
			return Seen{}, found{}, err
		}
		at := p.found(workspace, contents)
		seen := Seen{Workspace: workspace, known: pick(contents.Values)}
		for name, value := range contents.Values {
			if value != "" && strings.HasPrefix(name, saved.WorkspacePrefix(workspace)) {
				seen.journal = append(seen.journal, name)
			}
		}
		if backup && nothing(at.snapshot) {
			return seen, at, nil
		}
		if err := p.closed(contents.Values[saved.DatasetKey]); err != nil {
			return Seen{}, found{}, err
		}
		read, err := at.snapshot.Recovered()
		switch {
		case errors.Is(err, store.ErrNewer):
			return Seen{}, found{}, fmt.Errorf("%w: %w", ErrNewer, err)
		case (err != nil || read.Repair) && !backup:
			continue
		case errors.Is(err, saved.ErrNoCheckpoint):
			return Seen{}, found{}, fmt.Errorf("%w: %w", ErrDamaged, err)
		case err != nil:
			return Seen{}, found{}, err
		}
		seen.Dataset, at.repair = []byte(read.Dataset), read.Repair || at.lost
		if at.repair {
			seen.broken = &broken{at: at, dataset: seen.Dataset}
			seen.unread, seen.missing = read.Lacks, read.Missing
			seen.lacks = read.Lacks || at.lost // the names of the workspaces
		}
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

// read reads all records of the household that is open according to the device. When the list of
// workspaces is damaged and backup is true, the backup says which one that is, if it can.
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
		now, err := active(contents)
		if err != nil {
			if err := foreign(contents); err != nil {
				return "", Contents{}, err
			}
			if now = saved.Origin(contents.Values[saved.DatasetKey], contents.Values[saved.BackupKey]); now == "" {
				return "", Contents{}, err
			}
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
	prefix, compared, list := saved.WorkspacePrefix(seen.Workspace), everything(), ""
	if seen.Workspace == "" {
		prefix = saved.RecordPrefix // it may have been any of them
	}
	if at.lost {
		var err error
		if seen.Workspace, list, err = p.relist(ctx, seen.Workspace); err != nil {
			return Seen{}, err
		}
	}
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
	if at.lost {
		values[saved.WorkspacesKey] = list
	}
	p.addBefore(at.snapshot.Workspace, at.contents.Values, values)
	if err := p.disk.Repair(ctx, values, at.contents, compared); err != nil {
		return Seen{}, err
	}
	p.cache.forgetMap(values)
	out := Seen{Dataset: dataset, Workspace: seen.Workspace, known: pick(values), lacks: seen.lacks}
	out.known[saved.OwnerKey] = owner
	return out, nil
}

// relist returns a new list of the workspaces that lie on the device, with open as the open one. If open is
// "", it is a new one.
func (p *Place) relist(ctx context.Context, open string) (string, string, error) {
	// Whoever adds one changes the list as well, and Repair compares that.
	contents, err := p.disk.Read(ctx, []string{saved.WorkspacesKey}, []string{saved.ParkedPrefix})
	if err != nil {
		return "", "", err
	}
	var parked []string
	for name, value := range contents.Values {
		if value != "" && name != saved.WorkspacesKey {
			parked = append(parked, name)
		}
	}
	for name := range contents.Errors {
		if name != saved.WorkspacesKey {
			parked = append(parked, name)
		}
	}
	if open == "" {
		if open = saved.DefaultWorkspace; slices.Contains(parked, saved.ParkedPrefix+open) {
			open = id.New()
		}
	}
	return open, saved.Listed(open, parked), nil
}

// Get is that of device.Drawer. The household comes back as a plain export.
func (p *Place) Get(name string) (string, error) {
	if value, ok := p.cache.lookup(name); ok {
		return value, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.erased {
		return "", ErrErased
	}
	if value, ok := p.cache.lookup(name); ok {
		return value, nil
	}
	if name == saved.DatasetKey {
		seen, _, err := p.look(ctx)
		return string(seen.Dataset), err
	}
	gen, cacheable := p.cache.token(name)
	now, err := p.disk.Read(ctx, []string{name}, nil)
	if name == saved.AIKey {
		return p.aiKey(now, err)
	}
	if err != nil {
		return "", err
	}
	if err := now.Errors[name]; err != nil {
		return "", err
	}
	p.others[name] = now.Values[name]
	if cacheable {
		p.cache.store(name, gen, now.Values[name])
	}
	return now.Values[name], nil
}

// Set is that of device.Drawer. A value under the name of the household is a plain export. It writes only
// over values that Get has returned or Set has written: one that was never read counts as not there, and
// if it is, nothing is written and the error is device.ErrElsewhere. Only deleting needs no look before.
func (p *Place) Set(values map[string]string) error {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	if err := p.lock(ctx); err != nil {
		return err
	}
	defer p.mu.Unlock()
	if err := p.mend(ctx); err != nil {
		return refusal(err)
	}
	write, expected, next := make(map[string]string, len(values)+4), make(map[string]string), p.seen
	for name, value := range values {
		if name == saved.DatasetKey {
			continue
		}
		write[name] = value
		if name == saved.AIKey && p.lost {
			continue
		}
		if known, read := p.others[name]; read || value != "" {
			expected[name] = known // who deletes a value without having read it wants it gone, whatever it is
		}
	}
	put, err := p.beside, error(nil)
	if raw, ok := values[saved.DatasetKey]; ok {
		if next, err = p.next(raw, values, write); err != nil {
			return err
		}
		maps.Copy(expected, p.seen.known)
		put = p.disk.Write
	}
	// Drop cached entries before writing so a failed or interrupted write never leaves stale values.
	cacheGen, cacheDropped := p.cache.forgetMap(values)
	if err = p.keepBefore(ctx, values, write); err == nil {
		err = put(ctx, write, expected)
	}
	if err != nil {
		return refusal(err)
	}
	if raw, ok := values[saved.DatasetKey]; ok && raw == "" {
		p.close()
		clear(p.others)
		return nil
	}
	if cacheDropped {
		p.cache.replace(values, cacheGen)
	}
	p.hold(next)
	if put, ok := values[saved.DatasetKey]; ok && put != "" {
		p.prepare()
	}
	for name, value := range values {
		if name != saved.DatasetKey {
			p.others[name] = value
			p.lost = p.lost && name != saved.AIKey
		}
	}
	return nil
}

// beside writes values without the household. Another window may have saved that meanwhile, which is no
// reason against a setting, unless it is one that this version must not touch.
func (p *Place) beside(ctx context.Context, write, expected map[string]string) error {
	known := p.seen.known[saved.GenerationKey]
	for range 3 {
		expected[saved.GenerationKey] = known
		err := p.disk.Write(ctx, write, expected)
		if !errors.Is(err, ErrChanged) {
			return err
		}
		seen, lookErr := p.again(ctx)
		if lookErr != nil {
			return lookErr
		}
		if seen.known[saved.GenerationKey] == known {
			return err // it is one of the values
		}
		known = seen.known[saved.GenerationKey]
	}
	return ErrChanged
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
