// SPDX-License-Identifier: MIT

// Package device is what the settings page can do with the device CashFlux runs on: backups and other
// files, copies of the household, workspaces, and the AI service. It is the Host of
// internal/kernel/settings on the real dataset.
//
// It has no lock and no sync of its own. Options brings them; without them their commands are refused
// with settings.ProblemNotHere, and nothing says that they are on.
package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

// What the device keeps, under the names of earlier versions.
const (
	booksKey    = "cashflux:workspaces"
	bookPrefix  = "cashflux:ws-data:"
	copiesKey   = "cashflux:checkpoints"
	copyPrefix  = "cashflux:checkpoint-data:"
	stateKey    = "cashflux:device-state"
	datasetKey  = "cashflux:dataset"
	prefsKey    = "cashflux:prefs"
	firstBookID = "default"
)

// ErrNoRoom is what a Drawer returns when the device has no room for a value.
var ErrNoRoom = errors.New("device: there is no room")

// ErrBookChanged means the open household changed before a sync operation finished.
var ErrBookChanged = errors.New("device: another household is open now")

// Drawer keeps values on the device. A real one encrypts them, because they hold whole households and,
// when the person asked for that, the key of the AI service.
type Drawer interface {
	// Get returns "" for what is not there.
	Get(name string) (string, error)
	// Set writes all values or none. An empty one is deleted.
	Set(values map[string]string) error
}

// Options are the parts that depend on the platform. Everything may be left out.
type Options struct {
	// Drawer keeps things for the next time. Without one they are gone when the app closes.
	Drawer Drawer
	// Observers are told after each command, so that pages read again.
	Observers []kernel.Observer
	Sync      settings.Sync
	Lock      settings.Lock
	// Called is the name of this device on the server, or empty when it is not known. Nil means the same.
	Called func() string
	// Files keeps the contents of files outside the records. Backups and exports take them from here. Nil
	// means that nothing is kept outside.
	Files kernel.Files
	// AI reaches the AI service.
	AI AIService
	// Outside asks for messages outside CashFlux. Nil means that the device cannot show any.
	Outside func(ctx context.Context, on bool) (settings.Permission, error)
	// Lasting says whether the browser keeps what the app stores when the device runs low on space, and asks
	// it to with ask. Nil means that nobody can say.
	Lasting func(ctx context.Context, ask bool) (settings.Permission, error)
	// Update looks for a newer version, and Version is the one in use.
	Update  func(ctx context.Context) (string, error)
	Version string
	// Leave deletes what the app keeps outside the Drawer, such as files, and returns the address where
	// it goes on. Nil leads to the start.
	Leave func(ctx context.Context) (string, error)
	// KeepUnsent adds unsent sync changes into values so they are written in one atomic step with the
	// household. The returned release function is called after the write completes or fails.
	KeepUnsent func(bookID string, changes []store.RecordChange, whole bool, values map[string]string) (release func(), err error)
}

// Device is the Host. Its methods may be used at the same time.
type Device struct {
	settings.Sync
	settings.Lock
	app     *appstate.App
	options Options

	mu     sync.Mutex
	reads  *incoming           // the last file that was read
	handed map[string]bool     // backups that were made, and whether they are encrypted
	sizes  map[string]contents // of the workspaces that are not open
	// typed is what is known about the AI service while its key is only in this window. Nil means that the
	// Drawer has everything there is.
	typed *aiState
	// typedSince is state.Since when typed was set.
	typedSince time.Time
	// typedJev is what is known about Jev, which is always kept for this window only.
	typedJev *jevState
	// typedJevSince is state.Since when typedJev was set.
	typedJevSince time.Time
	// webKeyLeft says whether something else than the open household holds webKey. Nil means that nobody
	// has looked since a workspace or a copy was saved.
	webKeyLeft *bool
	// savedThrough is the place among the changes that Save has reached.
	savedThrough uint64
	// guard is the rule about replacing a household. Nil lets everybody.
	guard settings.Guard
	// turned says that the running command has put another household in place of the open one.
	turned bool
	// began is the place among the changes at which the running command began to read.
	began uint64
}

var _ settings.Host = (*Device)(nil)

// New returns the device of app.
func New(app *appstate.App, options Options) *Device {
	if options.Drawer == nil {
		options.Drawer = &memory{values: make(map[string]string)}
	}
	d := &Device{app: app, options: options, handed: make(map[string]bool), sizes: make(map[string]contents)}
	d.Sync, d.Lock = options.Sync, options.Lock
	if d.Sync == nil {
		d.Sync = noSync{d}
	}
	if d.Lock == nil {
		d.Lock = noLock{app}
	}
	return d
}

// Guard is that of settings.Host.
func (d *Device) Guard(rule settings.Guard) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.guard = rule
}

// guarded refuses with code when the person may not replace a workspace with the one after.
func (d *Device) guarded(open bool, before, after store.Dataset, code string) error {
	if d.guard == nil {
		return nil
	}
	may, err := d.guard(open, before.Members, after.Members)
	if err != nil || may {
		return err
	}
	return invalid("", code)
}

// forgets reports whether everything the device keeps is gone when the app closes.
func (d *Device) forgets() bool {
	_, gone := d.options.Drawer.(*memory)
	return gone
}

// memory is a Drawer that forgets.
type memory struct {
	mu     sync.Mutex
	values map[string]string
}

func (m *memory) Get(name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.values[name], nil
}

func (m *memory) Set(values map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for name, value := range values {
		if value == "" {
			delete(m.values, name)
			continue
		}
		m.values[name] = value
	}
	return nil
}

// state is what else the device remembers.
type state struct {
	// BackedUp is the last backup of all workspaces that the browser took.
	BackedUp  time.Time           `json:"backedUp,omitzero"`
	Encrypted bool                `json:"encrypted,omitempty"`
	Outside   settings.Permission `json:"outside,omitempty"`
	AI        aiState             `json:"ai,omitzero"`
	// Asked: the browser was asked to keep the data, or the person did not want that.
	Asked bool `json:"lastingAsked,omitempty"`
	// SwitchedSeen: the person dismissed the welcome notice after switching from an earlier version.
	SwitchedSeen bool `json:"switchedSeen,omitempty"`
	// Since is when the first key was entered that stays in its window. Erase deletes it with everything
	// else, so that such a key is gone from the other windows too.
	Since time.Time `json:"since,omitzero"`
}

// load reads a value of the drawer into to. It leaves to alone without one.
func (d *Device) load(name string, to any) error {
	raw, err := d.options.Drawer.Get(name)
	if err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	if raw == "" {
		return nil
	}
	if err := json.Unmarshal([]byte(raw), to); err != nil {
		return fmt.Errorf("read %s: %w", name, err)
	}
	return nil
}

func (d *Device) save(values map[string]string) error {
	for name := range values {
		if strings.HasPrefix(name, bookPrefix) || strings.HasPrefix(name, copyPrefix) {
			d.webKeyLeft = nil
		}
	}
	return refused(d.options.Drawer.Set(values))
}

// refused returns an error of the Drawer as one that a person can do something about, if it is.
func refused(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNoRoom):
		return invalid("", settings.ProblemNoRoom)
	case errors.Is(err, ErrRefused):
		return invalid("", ProblemRefused)
	case errors.Is(err, ErrElsewhere):
		return invalid("", ProblemElsewhere)
	default:
		return fmt.Errorf("save on the device: %w", err)
	}
}

func (d *Device) state() (state, error) {
	var out state
	return out, d.load(stateKey, &out)
}

func (d *Device) setState(change func(*state)) error {
	now, err := d.state()
	if err != nil {
		return err
	}
	change(&now)
	return d.save(map[string]string{stateKey: encode(now)})
}

// books returns the workspaces. There is always one, and it is open.
func (d *Device) books() (workspace.Registry, error) {
	var out workspace.Registry
	if err := d.load(booksKey, &out); err != nil {
		return out, err
	}
	if len(out.Workspaces) == 0 {
		out = workspace.Registry{}.Add(firstBookID, "Household")
	}
	if active, ok := out.Active(); ok {
		out.ActiveID = active.ID
	}
	return out, nil
}

// doTries is how often a command begins again because somebody changed the household that it was about to
// put another one in place of.
const doTries = 5

// do runs a command alone and then tells the observers.
func (d *Device) do(ctx context.Context, name string, command func() error) error {
	d.mu.Lock()
	d.turned = false
	err := d.attempt(command)
	whole := d.turned
	d.mu.Unlock()
	if err != nil {
		return err
	}
	d.tell(ctx, kernel.Receipt{Command: "device." + name, At: d.app.ClockNow(), Whole: whole})
	return nil
}

// attempt runs a command. It begins again when enter finds that the household has changed since, so that
// what was entered meanwhile is in the copy or the workspace that the command keeps.
func (d *Device) attempt(command func() error) error {
	for range doTries {
		var err error
		if d.began, err = d.app.Store().ChangeCursor(); err != nil {
			return fmt.Errorf("read the household: %w", err)
		}
		if err = command(); !errors.Is(err, store.ErrStaleCommit) {
			return err
		}
	}
	return kernel.ErrConflict
}

// ask runs a query alone.
func ask[T any](d *Device, query func() (T, error)) (T, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return query()
}

// SetOutside is that of settings.Device.
func (d *Device) SetOutside(ctx context.Context, on bool) (settings.Permission, error) {
	if d.options.Outside == nil {
		return settings.PermissionNone, nil
	}
	got, err := d.options.Outside(ctx, on)
	if err != nil {
		return got, err
	}
	return got, d.do(ctx, "setOutside", func() error { return d.setState(func(s *state) { s.Outside = got }) })
}

// Outside is that of settings.Host.
func (d *Device) Outside(context.Context) (settings.Permission, error) {
	if d.options.Outside == nil {
		return settings.PermissionNone, nil
	}
	now, err := ask(d, d.state)
	return now.Outside, err
}

func invalid(field, code string, args ...any) error {
	var problems kernel.Problems
	problems.Add(field, code, args...)
	return problems.Err()
}

// encode writes a value that is made of texts, numbers and lists, which always works.
func encode(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(raw)
}

func newID() string { return id.New() }
