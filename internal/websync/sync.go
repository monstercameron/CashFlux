// SPDX-License-Identifier: MIT

// Package websync connects settings.Sync, internal/kernel/connection, internal/serverlink,
// internal/syncengine, and internal/routines for the new web app.
//
// It has no browser code: Options supplies the connection tab, drawer, lock, cipher, and
// upload gate. Until AllowUpload is true, nothing is ever uploaded to or
// deleted from a server.
package websync

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/id"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/serverlink"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/syncstate"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

const (
	statePrefix     = "cashflux:websync-state:"
	cursorPrefix    = "cashflux:websync-cursor:"
	outboxKey       = "cashflux:websync-outbox"
	conflictPrefix  = "cashflux:websync-conflict:"
	settledPrefix   = "cashflux:websync-settled:"
	unsentPrefix    = "cashflux:websync-unsent:"
	booksKey        = "cashflux:workspaces"
	sampleKey       = "cashflux:sampleActive"
	defaultBookID   = "default"
	unsyncedWait    = 5 * time.Second
	syncSettleDelay = time.Second
	// answerFor is how long a server may take to answer a question that carries no household.
	answerFor = 15 * time.Second
	// carryFor is how long it may take for one that carries the household, which can be large and the line slow.
	carryFor              = 10 * time.Minute
	defaultPollInterval   = 60 * time.Second
	statusRefreshInterval = 30 * time.Second
	statusRetryInterval   = 2 * time.Second
	maxLocalWaitingRetry  = 16
)

// Lock is the device passcode lock (*lock.Lock).
type Lock interface {
	LockStatus(ctx context.Context) (settings.LockStatus, error)
	Locked() bool
	Unlock(ctx context.Context, passcode string) error
	Verify(ctx context.Context, passcode string) error
	Open(closed []byte) ([]byte, error)
}

// LockCloser is implemented by *lock.Lock so sync can encrypt with the passcode
// that unlocked CashFlux without asking the person to enter it a second time.
type LockCloser interface {
	Close(plain []byte) ([]byte, error)
	HasPasscode() bool
}

// Cipher encrypts and decrypts sync payloads with a passcode (*webbox.Box in the browser).
type Cipher interface {
	Close(plain []byte, passcode string) ([]byte, error)
	Open(closed []byte, passcode string) ([]byte, error)
}

// Copies keeps safety copies of both sides of a sync conflict before resolution (*device.Device).
type Copies interface {
	KeepSyncCopies(ctx context.Context, localJSON, serverJSON []byte) error
	// KeepSample keeps the sample household before one from the server takes its place.
	KeepSample(ctx context.Context, sampleJSON []byte) error
}

// ConflictSyncCopies is optionally implemented by Copies (*device.Device) to scope conflict copy
// replacement to a single conflict ID within the active household.
type ConflictSyncCopies interface {
	KeepSyncConflictCopies(ctx context.Context, conflictID string, localJSON, serverJSON []byte) error
}

// SyncHousehold binds export and cursor-gated remote apply atomically to the active local
// household (*device.Device).
type SyncHousehold interface {
	ExportForSync(expectedBookID string) ([]byte, error)
	// ApplySyncAt verifies the store's change cursor still equals base inside the same SQLite
	// transaction and uses the exact returned post-write cursor so concurrent local edits are
	// never swallowed into savedThrough or pruned from the change journal.
	ApplySyncAt(ctx context.Context, expectedBookID string, checkWaiting func() bool, apply func(base uint64) (uint64, error)) error
}

// Options configures a Sync coordinator.
type Options struct {
	App          *appstate.App
	Tab          connection.Tab
	Drawer       device.Drawer
	Lock         Lock
	Cipher       Cipher
	Copies       Copies
	Household    SyncHousehold
	Save         func(ctx context.Context) error
	Alone        func(ctx context.Context, do func() error) error
	CanEdit      func() bool
	AllowUpload  bool
	SameSite     string
	DeviceID     string
	DeviceLabel  string
	Observers    []kernel.Observer
	OnSynced     func()
	After        func(wait time.Duration, f func())
	PollInterval time.Duration
	Now          func() time.Time
	NewID        func() string
	Log          *slog.Logger
	ListenAlone  func(ctx context.Context, name string, do func()) error
	OpenStream   func(ctx context.Context, who connection.Who, method string, in any) (EventStream, error)
	ListenAfter  func(wait time.Duration, f func()) (stop func())
	Random       func() float64 // float: random fraction in [0,1) for reconnect jitter
}

type persistedState struct {
	LocalBookID     string            `json:"localBookId,omitempty"`
	Server          connection.Server `json:"server,omitempty"`
	WorkspaceID     string            `json:"workspaceId,omitempty"`
	AccountID       string            `json:"accountId,omitempty"`
	DeviceID        string            `json:"deviceId,omitempty"`
	Enabled         bool              `json:"enabled,omitempty"`
	LastSyncedAt    time.Time         `json:"lastSyncedAt,omitempty"`
	AgreedLabelName string            `json:"agreedLabelName,omitempty"`
	Begun           begunHousehold    `json:"begun,omitzero"`
	// Code is the passcode of the server's copy when that is another than the one of this device. Reseal says
	// that this device has to seal that copy with its own, see protection.go.
	Code   string `json:"code,omitempty"`
	Reseal bool   `json:"reseal,omitempty"`
}

// stopped is the state once the household is no longer synced. The passcode of one that a server has been told
// to make is needed to try again.
func (p persistedState) stopped() persistedState {
	p.Enabled, p.WorkspaceID, p.AccountID, p.LastSyncedAt = false, "", "", time.Time{}
	if p.Begun.WorkspaceID == "" {
		p.Code, p.Reseal = "", false
	}
	return p
}

// begunHousehold is one that this device has told a server to make. It is written down before the server hears of
// it, because an answer can be lost: starting again, also after a reload, is then about the same one.
type begunHousehold struct {
	ServerID    string `json:"serverId,omitempty"`
	AccountID   string `json:"accountId,omitempty"`
	WorkspaceID string `json:"workspaceId,omitempty"`
}

// Sync implements settings.Sync and kernel.Observer.
type Sync struct {
	o Options

	// turn serializes sync operations and engine runs. Lock order is strictly
	// Lock.turn -> Sync.turn -> Engine.opMu -> Keeper.turn -> Device.mu -> Place.mu.
	// Never call any Lock.* method while holding turn.
	turn turn
	// callsEnd is over when the calls to the server must stop. New and takeTurn set it.
	callsEnd context.Context
	endCalls context.CancelFunc

	unsent *syncengine.UnsentBook

	bgCtx    context.Context
	bgCancel context.CancelFunc

	mu                   sync.Mutex
	activeBook           string
	stateKnown           bool
	persisted            persistedState
	starting             *persistedState
	recoveryTold         bool   // the pages know of the recovery code
	signInLate           bool   // SignIn has said that there is no answer yet, and one can still come
	passcode             string // only used when overriding with a separate server passcode or when Lock lacks Close
	wrongPasscode        bool
	cannotReseal         bool // the server is of a version that cannot take another passcode
	caughtUp             bool
	offline              bool
	scheduled            bool
	scheduledAt          time.Time
	schedGen             uint64
	stopTimer            func()
	polling              bool
	stopPoll             func()
	closed               bool
	unlocking            int
	fallbackCur          uint64 // used only in unit tests without Keeper/KeepUnsent
	lastStatus           syncengine.StatusSnapshot
	lastArrived          int
	lastReplaced         int
	lastReplacedNames    []settings.DroppedChange
	lastSettled          *settings.SyncSettled
	foundPaidTwice       []settings.PaidTwice // by the sync that runs, see notePaidTwice
	lastPaidTwice        []settings.PaidTwice // since the app was opened
	resolving            bool
	joiningSample        bool
	lastReason           string
	devices              []settings.SyncDevice
	devicesAt            time.Time
	devicesRefreshing    bool
	households           []settings.ServerHousehold
	householdsAt         time.Time
	householdsRefreshing bool
	householdsLoaded     bool
	householdsFailed     bool
	engine               *syncengine.Engine
	engineScope          conflictcheckpoint.Scope
	engineBook           string
	labelChecked         bool
	labelScope           conflictcheckpoint.Scope
	labelCache           map[[32]byte]labelCacheEntry
	labelCacheAge        uint64
	listen               listenState
}

var (
	_ settings.Sync   = (*Sync)(nil)
	_ kernel.Observer = (*Sync)(nil)
)

func isNilInterface(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Slice, reflect.Map, reflect.Func, reflect.Chan:
		return rv.IsNil()
	}
	return false
}

// New creates a Sync coordinator. It performs no network I/O and uploads nothing.
func New(o Options) *Sync {
	if isNilInterface(o.Drawer) {
		o.Drawer = &memDrawer{values: map[string]string{}}
	}
	if isNilInterface(o.Tab) {
		o.Tab = connection.NewTab(connection.Ports{})
	}
	if isNilInterface(o.Lock) {
		o.Lock = nil
	}
	if isNilInterface(o.Cipher) {
		o.Cipher = nil
	}
	if isNilInterface(o.Copies) {
		o.Copies = nil
	}
	if isNilInterface(o.Household) {
		o.Household = nil
	}
	if o.Now == nil {
		if o.App != nil {
			o.Now = o.App.ClockNow
		} else {
			o.Now = time.Now
		}
	}
	if o.NewID == nil {
		o.NewID = id.New
	}
	if o.PollInterval == 0 {
		o.PollInterval = defaultPollInterval
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.DeviceLabel == "" {
		o.DeviceLabel = "This browser"
	}
	bgCtx, bgCancel := context.WithCancel(context.Background())
	s := &Sync{o: o, bgCtx: bgCtx, bgCancel: bgCancel, turn: newTurn()}
	s.callsEnd, s.endCalls = context.WithCancel(bgCtx)
	s.unsent = &syncengine.UnsentBook{
		Read: func(scope conflictcheckpoint.Scope) (string, error) {
			return s.o.Drawer.Get(unsentPrefix + scopeHash(scope))
		},
		Replace: func(scope conflictcheckpoint.Scope, _, next string) error {
			return s.o.Drawer.Set(map[string]string{unsentPrefix + scopeHash(scope): next})
		},
		Household: func(scope conflictcheckpoint.Scope) ([]byte, error) {
			return s.exportForScope(scope)
		},
		MoveOutbox: s.moveUnsentToOutbox,
	}
	// Best-effort initial read; if the drawer is locked (e.g. before keeper.Open / Unlock),
	// stateKnown stays false and will be loaded once unlocked.
	_ = s.syncBook()
	if o.App != nil {
		if cur, err := o.App.Store().ChangeCursor(); err == nil {
			s.fallbackCur = cur
		}
	}
	return s
}

// Close stops future scheduled background sync and poll runs.
func (s *Sync) Close() {
	s.mu.Lock()
	s.closed = true
	stop := s.stopTimer
	s.stopTimer = nil
	stopP := s.stopPoll
	s.stopPoll = nil
	s.scheduled = false
	s.polling = false
	s.mu.Unlock()
	if s.bgCancel != nil {
		s.bgCancel()
	}
	s.closeListener()
	if stop != nil {
		stop()
	}
	if stopP != nil {
		stopP()
	}
}

// KeepUnsent implements device.Options.KeepUnsent. It records outbound changes for bookID
// into values so the household and its unsent sync batch are written in one atomic Drawer.Set.
// Never takes Sync.turn or Engine.opMu.
// S1: records regardless of active account mismatch or viewer switch, consults in-memory state
// during StartSync, and returns an error if sync state cannot be read.
func (s *Sync) KeepUnsent(bookID string, changes []store.RecordChange, whole bool, values map[string]string) (func(), error) {
	if !s.o.AllowUpload || s.isSample() {
		return func() {}, nil
	}
	if !whole {
		changes = appstate.ChangesForOthers(changes)
	}
	if !whole && len(changes) == 0 {
		return func() {}, nil
	}
	st, ok, err := s.loadBookState(bookID)
	if err != nil {
		return func() {}, err
	}
	if !ok || !st.Enabled || st.WorkspaceID == "" {
		return func() {}, nil
	}
	scope := conflictcheckpoint.Scope{
		ServerID:    st.Server.ID,
		AccountID:   st.AccountID,
		WorkspaceID: st.WorkspaceID,
	}
	if scope.Validate() != nil {
		return func() {}, nil
	}
	key := unsentPrefix + scopeHash(scope)
	return s.unsent.Add(scope, changes, whole, func(text string) {
		values[key] = text
	}), nil
}

// ForgetPasscode clears any cached override sync passcode, keys and opened household names from memory.
func (s *Sync) ForgetPasscode() {
	locked := s.lockLocked()
	s.mu.Lock()
	s.passcode = ""
	if locked {
		s.persisted.Code, s.persisted.Reseal = "", false // NotifyUnlocked reads them again
	}
	s.clearLabelCacheLocked()
	s.mu.Unlock()
	if box, ok := s.o.Cipher.(interface{ Forget() }); ok {
		box.Forget()
	}
	s.stopListener()
}

// NotifyUnlocked is called when the device lock screen unlocks CashFlux. It re-reads
// sync state that could not be read while locked and schedules an immediate sync if active.
func (s *Sync) NotifyUnlocked() {
	_ = s.syncBook()
	s.readProtection()
	s.mu.Lock()
	unlocking := s.unlocking > 0
	s.mu.Unlock()
	if unlocking {
		// Unlock itself runs the opening sync and then starts polling and listening;
		// starting a background listener mid-Unlock would race with it on first renewal.
		return
	}
	if s.canAutoSync() {
		s.scheduleSync(0)
		s.ensurePolling()
	}
	s.ensureListening()
}

// NotifyVisible is called when the app window returns to view, triggering a sync check.
func (s *Sync) NotifyVisible() {
	_ = s.syncBook()
	s.notifyVisible()
}

// NotifyOffline marks the device offline so automatic sync pauses until online again.
func (s *Sync) NotifyOffline() {
	s.mu.Lock()
	s.offline = true
	eng := s.engine
	deleted := s.isWorkspaceDeletedLocked()
	s.mu.Unlock()
	s.stopListener()
	if eng != nil && !deleted {
		eng.NotifyOffline()
	}
}

// NotifyOnline marks the device online and schedules an immediate sync run when sync is active.
func (s *Sync) NotifyOnline() {
	s.mu.Lock()
	s.offline = false
	eng := s.engine
	s.mu.Unlock()
	if eng != nil {
		eng.NotifyOnline()
	}
	if s.canAutoSync() {
		s.scheduleSync(0)
	}
	s.ensureListening()
}

// ensureTabStarted reads the saved sign-in record if Start has not run yet on a
// reopened window. It is a no-op once the connection tab already has a state.
func (s *Sync) ensureTabStarted(ctx context.Context) error {
	if !s.o.AllowUpload || s.o.Tab.Now().Kind != "" {
		return nil
	}
	return s.o.Tab.Start(ctx)
}

// Start loads saved sign-in and sync state and schedules an opening sync when active.
// It never uploads anything when AllowUpload is false.
func (s *Sync) Start(ctx context.Context) error {
	s.turn.Lock()
	defer s.turn.Unlock()
	if !s.o.AllowUpload {
		return nil
	}
	if err := s.o.Tab.Start(ctx); err != nil {
		return err
	}
	_ = s.syncBook()
	s.resetListenRefusal()
	if s.canAutoSync() {
		s.scheduleSync(0)
		s.ensurePolling()
	}
	s.ensureListening()
	return nil
}

// Syncing reports whether sync is turned on for the currently open household.
func (s *Sync) Syncing() bool {
	_ = s.syncBook()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.o.AllowUpload && s.stateKnown && s.persisted.Enabled && s.persisted.WorkspaceID != ""
}

// Unsynced implements routines.Options.Unsynced: it reports whether remote changes may still
// be arriving, an unresolved conflict is waiting, or this device has unsent/offline sync state.
// A zero wait means routines that only wait for a brief opening sync do not stall, while history
// trimming still holds off until sync is settled.
func (s *Sync) Unsynced() (bool, time.Duration) {
	if err := s.syncBook(); err != nil {
		return false, 0
	}
	s.mu.Lock()
	known := s.stateKnown
	st := s.persisted
	caughtUp := s.caughtUp
	offline := s.offline
	phase := s.lastStatus.Phase
	pending := s.lastStatus.Pending
	s.mu.Unlock()
	active := s.o.AllowUpload && known && st.Enabled && st.WorkspaceID != ""
	if !active || s.isSample() || s.lockLocked() {
		return false, 0
	}
	tabState := s.o.Tab.Now()
	if tabState.Kind != connection.SignedIn {
		if tabState.Kind == connection.Unreachable {
			return true, 0
		}
		return false, 0
	}
	if s.identityMismatch(st, tabState) {
		return false, 0
	}
	if offline || phase == syncstate.PhaseOffline || phase == syncstate.PhaseError {
		return true, 0
	}
	if phase == syncstate.PhaseConflict {
		return true, 0
	}
	if scope, err := s.matchingScope(); err == nil {
		if c, err := (drawerStore{drawer: s.o.Drawer}).LoadConflict(scope); err == nil && c != nil {
			return true, 0
		}
		if s.unsent.Waits(scope) {
			return true, unsyncedWait
		}
		if entries, err := (drawerStore{drawer: s.o.Drawer}).LoadOutbox(); err == nil && len(syncengine.OutboxForScope(entries, scope)) > 0 {
			return true, unsyncedWait
		}
	}
	if !caughtUp || phase == syncstate.PhaseSyncing || pending > 0 {
		return true, unsyncedWait
	}
	return false, 0
}

// Committed implements kernel.Observer. It never acquires Sync.turn or Engine.opMu and never
// performs network I/O: outbound changes are written atomically with the household in device.Save
// via KeepUnsent, and Committed only schedules a debounced background sync run.
func (s *Sync) Committed(_ context.Context, receipt kernel.Receipt) {
	if receipt.Command == "lock.set" || receipt.Command == "lock.remove" || receipt.Command == "lock.lock" {
		s.ForgetPasscode()
		if receipt.Command == "lock.set" {
			s.NotifyUnlocked() // the server's copy gets the new passcode as well
		}
		return
	}
	if receipt.Command == "history.trim" {
		return
	}
	if receipt.Command == device.CommandEnter || receipt.Command == device.CommandFollow || receipt.Command == device.CommandErase {
		// Opened from disk, erased, or followed another window / received sync: not a new local edit.
		if receipt.Command == device.CommandErase {
			s.erased()
		}
		if s.o.Save == nil && s.o.App != nil {
			if cur, err := s.o.App.Store().ChangeCursor(); err == nil {
				s.mu.Lock()
				s.fallbackCur = cur
				s.mu.Unlock()
			}
		}
		return
	}
	if !s.o.AllowUpload || s.o.App == nil || s.isSample() {
		return
	}
	if s.canAutoSync() {
		s.scheduleSync(syncSettleDelay)
	}
}

func (s *Sync) SyncStatus(ctx context.Context) (settings.SyncStatus, error) {
	syncErr := s.syncBook()
	now := s.o.Now()
	tabState := s.o.Tab.Now()

	s.mu.Lock()
	known := s.stateKnown
	st := s.persisted
	wrongCode := s.wrongPasscode
	caughtUp := s.caughtUp
	lastSnap := s.lastStatus
	lastArrived := s.lastArrived
	lastReplaced := s.lastReplaced
	lastReplacedNames := slices.Clone(s.lastReplacedNames)
	lastPaidTwice := slices.Clone(s.lastPaidTwice)
	var lastSettled *settings.SyncSettled
	if s.lastSettled != nil {
		cp := *s.lastSettled
		cp.Dropped = slices.Clone(cp.Dropped)
		lastSettled = &cp
	}
	lastReason := s.lastReason
	devices := append([]settings.SyncDevice(nil), s.devices...)
	households := append([]settings.ServerHousehold(nil), s.households...)
	householdsLoaded := s.householdsLoaded
	householdsFailed := s.householdsFailed
	s.mu.Unlock()

	server := st.Server
	if tabState.Server.Address != "" {
		server = tabState.Server
	}

	signedIn := tabState.Kind == connection.SignedIn || tabState.Kind == connection.Unreachable
	if signedIn && s.o.AllowUpload {
		s.maybeRefreshDevices(now, tabState)
	}

	out := settings.SyncStatus{
		Today:     dateutil.DayStart(now),
		Server:    displayServer(server.Address),
		Own:       server.Own,
		SameSite:  strings.TrimSpace(s.o.SameSite),
		Account:   tabState.Account.Name,
		NewCode:   tabState.Recovery,
		Devices:   devices,
		Household: s.activeHouseholdName(),
		Here:      s.openAmounts(),
	}

	// If the device is locked or the drawer could not be read yet, never report SyncOff or SyncDone.
	if s.lockLocked() {
		out.State = settings.SyncLocked
		return out, nil
	}
	if !known || syncErr != nil {
		out.State = settings.SyncFailed
		return out, nil
	}

	lockOn := s.lockOn(ctx)
	out.ShortPasscode = lockOn && s.ownPasscodeProblem() != ""
	sample := s.isSample()
	out.Sample = sample
	out.Empty = s.isBareHousehold()
	out.HouseholdsState = householdsState(householdsLoaded, householdsFailed)

	active := st.Enabled && st.WorkspaceID != ""
	if !active {
		steps := []settings.SyncStep{settings.StepServer, settings.StepSignIn}
		if !lockOn || out.ShortPasscode {
			steps = append(steps, settings.StepLock)
		}
		steps = append(steps, settings.StepStart)
		out.Steps = steps

		switch {
		case server.Address == "":
			out.Step = settings.StepServer
			out.State = settings.SyncOff
		case tabState.Kind == connection.Expired:
			out.Step = settings.StepSignIn
			out.State = settings.SyncSignedOut
		case !signedIn:
			out.Step = settings.StepSignIn
			out.State = settings.SyncSetup
		case !lockOn || out.ShortPasscode:
			out.Step = settings.StepLock
			out.State = settings.SyncSetup
		default:
			out.Step = settings.StepStart
			out.State = settings.SyncSetup
			if s.o.AllowUpload {
				s.maybeRefreshHouseholds(now, tabState)
			}
			out.Households = households
		}
		return out, nil
	}

	// Sync is active for this local household.
	out.On = true
	out.Protection = s.protection(st)
	out.Last = lastSnap.LastSyncedAt
	if out.Last.IsZero() {
		out.Last = st.LastSyncedAt
	}
	out.Waiting = lastSnap.Pending
	hasConflict := false
	mismatch := s.identityMismatch(st, tabState)
	if !mismatch {
		if scope, err := s.matchingScope(); err == nil {
			if entries, err := (drawerStore{drawer: s.o.Drawer}).LoadOutbox(); err == nil {
				out.Waiting = len(syncengine.OutboxForScope(entries, scope))
			}
			if rawUnsent, err := s.o.Drawer.Get(unsentPrefix + scopeHash(scope)); err == nil && rawUnsent != "" {
				out.Waiting += len(syncengine.ReadUnsent(rawUnsent).Batches)
			}
			if c, err := (drawerStore{drawer: s.o.Drawer}).LoadConflict(scope); err == nil && c != nil {
				hasConflict = true
			}
		}
	}

	switch {
	case sample:
		out.State = settings.SyncSample
	case tabState.Kind == connection.Expired || tabState.Kind == connection.SignedOut || tabState.Kind == connection.NoServer:
		out.State = settings.SyncSignedOut
		out.Steps, out.Step = []settings.SyncStep{settings.StepSignIn}, settings.StepSignIn
	case mismatch:
		out.State = settings.SyncOther
		out.Steps, out.Step = []settings.SyncStep{settings.StepStart}, settings.StepStart
		if s.o.AllowUpload {
			s.maybeRefreshHouseholds(now, tabState)
		}
		out.Households = households
	case wrongCode:
		out.State = settings.SyncOtherCode
	case hasConflict:
		out.State = settings.SyncConflict
	case !s.o.AllowUpload:
		out.State = settings.SyncOff
	case !s.hasUsablePasscode():
		out.State = settings.SyncLocked
	default:
		if lastSnap.Phase == "" && !caughtUp {
			// Never synced since this session started: do not report SyncDone yet.
			out.State = settings.SyncRunning
		} else {
			out.State = mapPhase(lastSnap.Phase)
			if out.State == settings.SyncDone {
				out.Arrived = lastArrived
				out.Replaced = lastReplaced
				out.ReplacedNames = lastReplacedNames
				out.Settled = lastSettled
				out.PaidTwice = lastPaidTwice
			}
			if out.State == settings.SyncFailed {
				out.Reason = lastReason
			}
		}
	}
	return out, nil
}

func (s *Sync) Plan(_ context.Context) (settings.Plan, error) {
	now := s.o.Now()
	st := s.o.Tab.Now()
	out := settings.Plan{Today: dateutil.DayStart(now)}
	if st.Kind == connection.NoServer || st.Kind == connection.SignedOut || st.Kind == "" {
		return out, nil
	}
	if !st.Checked.IsZero() {
		out.Checked = dateutil.DayStart(st.Checked)
	}
	out.Reachable = st.Kind != connection.Unreachable
	if st.Server.Own {
		out.State = settings.PlanOwnServer
		return out, nil
	}
	sub := st.Subscription
	if !sub.Until.IsZero() {
		out.Until = dateutil.DayStart(sub.Until)
	}
	out.Yearly = strings.Contains(strings.ToLower(sub.Plan), "year") || strings.Contains(strings.ToLower(sub.Plan), "annual")
	switch strings.ToLower(strings.TrimSpace(sub.Status)) {
	case "trialing", "trial":
		out.State = settings.PlanTrial
	case "active", "paid":
		out.State = settings.PlanPaid
	case "canceled", "cancelled", "canceling":
		if sub.Active {
			out.State = settings.PlanPaid
			out.Ends = true
		} else {
			out.State = settings.PlanEnded
		}
	case "past_due", "unpaid", "late":
		out.State = settings.PlanLate
	case "ended", "expired", "inactive", "revoked":
		out.State = settings.PlanEnded
	default:
		if sub.Active {
			out.State = settings.PlanPaid
		} else {
			out.State = settings.PlanUnknown
		}
	}
	return out, nil
}

func (s *Sync) FindServer(ctx context.Context, address string) error {
	if err := s.requireEdit(); err != nil {
		return err
	}
	s.turn.Lock()
	defer s.turn.Unlock()
	if err := s.syncBook(); err != nil {
		return err
	}

	address = strings.TrimSpace(address)
	if !validServerAddress(address) {
		return invalid("address", settings.ProblemAddress)
	}
	srv, err := s.o.Tab.Find(ctx, address, false)
	if err != nil {
		return mapConnectionError(err, "address")
	}
	s.mu.Lock()
	s.signInLate = false // looking for a server gives it up
	next := s.persisted
	changedServer := next.Server.Address != "" && !sameServer(next.Server, srv)
	next.Server = srv
	if changedServer {
		next = next.stopped()
	}
	s.devices = nil
	s.devicesAt = time.Time{}
	s.households = nil
	s.householdsAt = time.Time{}
	s.householdsLoaded = false
	s.householdsFailed = false
	s.mu.Unlock()
	if err := s.savePersisted(next); err != nil {
		return err
	}
	if changedServer {
		s.resetListenRefusal()
		s.stopListener()
		s.mu.Lock()
		s.engine = nil
		s.caughtUp = false
		s.wrongPasscode = false
		s.lastReason = ""
		s.lastStatus = syncengine.StatusSnapshot{}
		s.lastArrived = 0
		s.lastReplaced = 0
		s.lastReplacedNames = nil
		s.lastSettled = nil
		s.foundPaidTwice, s.lastPaidTwice = nil, nil
		s.passcode = ""
		s.clearLabelCacheLocked()
		s.mu.Unlock()
	}
	s.notify(ctx, "sync.findServer")
	return nil
}

func (s *Sync) SignIn(ctx context.Context, draft settings.SignInDraft) error {
	way, silent := connection.Way{Kind: connection.WithPassword, Name: strings.TrimSpace(draft.Name), Password: draft.Password}, settings.ProblemSilentSignIn
	if draft.New {
		way.Kind, silent = connection.WithNewAccount, settings.ProblemSilentAccount
	}
	switch {
	case way.Name == "":
		return invalid("name", settings.ProblemSignIn)
	case draft.Password == "":
		return invalid("password", settings.ProblemSignIn)
	}
	return s.signInWith(ctx, way, silent)
}

// ResetPassword signs in with the recovery code and a new password.
func (s *Sync) ResetPassword(ctx context.Context, draft settings.ResetDraft) error {
	way := connection.Way{Kind: connection.WithRecovery, Name: strings.TrimSpace(draft.Name), Code: draft.Code, Password: draft.New}
	switch {
	case way.Name == "":
		return invalid("name", settings.ProblemCodeRefused)
	case strings.TrimSpace(way.Code) == "":
		return invalid("code", settings.ProblemCodeRefused)
	}
	err := s.signInWith(ctx, way, settings.ProblemSilentReset)
	switch {
	case refusedWith(err, settings.ProblemSignIn):
		return invalid("code", settings.ProblemCodeRefused)
	case refusedWith(err, settings.ProblemPassword):
		return invalid("new", settings.ProblemPassword)
	case refusedWith(err, settings.ProblemPasswordLong):
		return invalid("new", settings.ProblemPasswordLong)
	}
	return err
}

// signInWith signs in at the server that was found. silent is the problem when that has heard it and has not answered.
func (s *Sync) signInWith(ctx context.Context, way connection.Way, silent string) error {
	if err := s.requireEdit(); err != nil {
		return err
	}
	s.turn.Lock()
	defer s.turn.Unlock()
	if err := s.syncBook(); err != nil {
		return err
	}

	s.mu.Lock()
	srv := s.persisted.Server
	s.mu.Unlock()
	if srv.Address == "" {
		srv = s.o.Tab.Now().Server
	}
	if srv.Address == "" {
		return invalid("", settings.ProblemNoServer)
	}
	state, err := s.o.Tab.SignIn(ctx, srv, way)
	if now := s.o.Tab.Now(); refusedWith(err, connection.ProblemSignedIn) && now.Account.Name == way.Name && sameServer(now.Server, srv) {
		state, err = now, nil // the late answer to the try before came first
	}
	if refusedWith(err, connection.ProblemSilent) {
		s.mu.Lock()
		s.signInLate = true
		s.mu.Unlock()
		return invalid("", silent)
	}
	if err != nil {
		return mapConnectionError(err, "password")
	}
	return s.signedInTo(ctx, state.Server)
}

// lateSignIn finishes a sign-in whose answer came after SignIn had said that there is none yet.
func (s *Sync) lateSignIn(ctx context.Context) error {
	late := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.signInLate && s.o.Tab.Now().Kind == connection.SignedIn
	}
	if !late() { // most news is about something else, and does not wait for a turn
		return nil
	}
	s.turn.Lock()
	defer s.turn.Unlock()
	if !late() {
		return nil
	}
	if err := s.syncBook(); err != nil {
		return err
	}
	return s.signedInTo(ctx, s.o.Tab.Now().Server)
}

// signedInTo starts afresh with the lists of the account that is signed in now. Caller holds s.turn.
func (s *Sync) signedInTo(ctx context.Context, server connection.Server) error {
	s.mu.Lock()
	s.signInLate = false
	next := s.persisted
	changedServer := next.Server.Address != "" && !sameServer(next.Server, server)
	next.Server = server
	if changedServer {
		next = next.stopped()
	}
	s.devices = nil
	s.devicesAt = time.Time{}
	s.households = nil
	s.householdsAt = time.Time{}
	s.householdsLoaded = false
	s.householdsFailed = false
	s.mu.Unlock()
	if err := s.savePersisted(next); err != nil {
		return err
	}
	s.resetListenRefusal()
	if changedServer {
		s.stopListener()
		s.mu.Lock()
		s.engine = nil
		s.caughtUp = false
		s.wrongPasscode = false
		s.lastReason = ""
		s.lastStatus = syncengine.StatusSnapshot{}
		s.lastArrived = 0
		s.lastReplaced = 0
		s.lastReplacedNames = nil
		s.lastSettled = nil
		s.foundPaidTwice, s.lastPaidTwice = nil, nil
		s.passcode = ""
		s.clearLabelCacheLocked()
		s.mu.Unlock()
	}
	s.notify(ctx, "sync.signIn")
	return nil
}

func (s *Sync) StartSync(ctx context.Context, householdID string) error {
	return s.start(ctx, householdID, "")
}

// JoinSync implements settings.Sync.
func (s *Sync) JoinSync(ctx context.Context, householdID, passcode string) error {
	if strings.TrimSpace(householdID) == "" {
		return kernel.ErrNotFound
	}
	if passcode == "" {
		return invalid("passcode", settings.ProblemPasscode)
	}
	return s.start(ctx, householdID, passcode)
}

// start syncs with a household on the server, or with a new one. code is its passcode when it is another than
// the one of this device.
func (s *Sync) start(ctx context.Context, householdID, code string) error {
	if err := s.requireEdit(); err != nil {
		return err
	}
	// Check Lock BEFORE acquiring Sync.turn (strict Lock.turn -> Sync.turn order, C4).
	if !s.lockOn(ctx) {
		return invalid("", settings.ProblemNoLock)
	}

	s.turn.Lock()
	defer s.turn.Unlock()
	if err := s.syncBook(); err != nil {
		return err
	}

	wsID := strings.TrimSpace(householdID)
	creating := wsID == ""
	joiningSample := s.isSample()
	if joiningSample && creating {
		return invalid("", settings.ProblemSample)
	}
	if !s.o.AllowUpload {
		return invalid("", settings.ProblemNotHere)
	}
	if err := s.ensureTabStarted(ctx); err != nil {
		return err
	}
	who := s.o.Tab.Who()
	tabState := s.o.Tab.Now()
	if who == (connection.Who{}) || (tabState.Kind != connection.SignedIn && tabState.Kind != connection.Unreachable) {
		return invalid("", settings.ProblemNoServer)
	}
	s.mu.Lock()
	bookID := s.activeBook
	prev, prevCode := s.persisted, s.passcode
	s.mu.Unlock()
	if goesOn := prev.Enabled && !creating && prev.WorkspaceID == wsID; !goesOn && s.ownPasscodeProblem() != "" {
		return invalid("", settings.ProblemSyncPasscode, settings.LeastPassphrase)
	}
	_, lockCloses := s.o.Lock.(LockCloser)
	if !creating && lockCloses {
		code = cmp.Or(code, prevCode) // somebody entered it after a try without it
	}

	prevScope := conflictcheckpoint.Scope{
		ServerID:    prev.Server.ID,
		AccountID:   prev.AccountID,
		WorkspaceID: prev.WorkspaceID,
	}

	if !creating {
		list, err := s.listServerHouseholds(ctx)
		if errors.Is(err, context.DeadlineExceeded) {
			return invalid("", settings.ProblemUnreachable)
		}
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(list, func(h settings.ServerHousehold) bool { return h.ID == wsID }) {
			return kernel.ErrNotFound
		}
	} else {
		begun, err := s.begin(prev, tabState)
		if err != nil {
			return err
		}
		prev, wsID = begun, begun.Begun.WorkspaceID
	}

	devID := s.deviceID()
	next := prev
	next.LocalBookID = bookID
	next.Server = tabState.Server
	next.AccountID = tabState.Account.ID
	next.WorkspaceID = wsID
	next.DeviceID = devID
	next.Enabled = true
	next.Begun = begunHousehold{}

	nextScope := conflictcheckpoint.Scope{
		ServerID:    next.Server.ID,
		AccountID:   next.AccountID,
		WorkspaceID: next.WorkspaceID,
	}
	sameActiveScope := prev.Enabled && prevScope == nextScope
	if !creating && !sameActiveScope {
		next.Code, next.Reseal = "", false
	}
	if code != "" {
		next.Code, next.Reseal = s.unlessOwn(code), false
	}
	// S2: drop any stale unsent/outbox entries left behind from an earlier StopSync/SignOut
	// BEFORE staging the current household or recording new changes during StartSync.
	// When sync is already on for the exact same scope, never clear its queue so closing the
	// window mid-StartSync (or restarting a household with waiting deletions) cannot lose changes.
	if !sameActiveScope {
		if err := s.clearScopeQueue(nextScope); err != nil {
			return err
		}
	}

	// S1(c): publish next in memory BEFORE network calls so any local edit saved during a
	// slow StartSync (creating or joining) is recorded into UnsentBook for nextScope.
	startingCopy := next
	s.mu.Lock()
	s.persisted = next
	if lockCloses {
		s.passcode = "" // next has it
	}
	s.starting = &startingCopy
	s.engine = nil
	s.wrongPasscode = false
	s.caughtUp = false
	s.householdsAt = time.Time{}
	s.mu.Unlock()

	rollbackStart := func() {
		s.mu.Lock()
		s.starting, s.passcode = nil, prevCode
		s.mu.Unlock()
		s.restorePersisted(prev)
		if sameActiveScope {
			return
		}
		// Record whole household for prevScope BEFORE clearing nextScope so there is never a
		// moment in which neither scope holds the changes.
		if prev.Enabled && prevScope.Validate() == nil {
			if err := s.recordWholeUnsent(prevScope); err != nil && s.o.Log != nil {
				s.o.Log.Warn("websync: record whole unsent on StartSync rollback failed", "err", err)
			}
		}
		_ = s.clearScopeQueue(nextScope)
	}

	if creating { // again for one that was begun, which changes nothing there
		localName := s.activeHouseholdName()
		if err := s.putSealedWorkspace(ctx, wsID, devID, localName); err != nil {
			rollbackStart()
			return s.startFailed(err, code)
		}
		next.AgreedLabelName = strings.TrimSpace(localName)
		s.mu.Lock()
		s.persisted.AgreedLabelName = next.AgreedLabelName
		s.labelChecked = true
		s.labelScope = nextScope
		s.mu.Unlock()
	} else if !creating && !sameActiveScope && !joiningSample {
		next.AgreedLabelName = strings.TrimSpace(s.activeHouseholdName())
		s.mu.Lock()
		s.persisted.AgreedLabelName = next.AgreedLabelName
		s.labelChecked = false
		s.mu.Unlock()
	} else if joiningSample {
		next.AgreedLabelName = ""
		s.mu.Lock()
		s.persisted.AgreedLabelName = ""
		s.labelChecked = false
		s.mu.Unlock()
	}

	eng, scope, err := s.ensureEngine()
	if err != nil {
		rollbackStart()
		return err
	}

	if joiningSample {
		if err := s.joinServerFromSample(ctx, eng, scope, next); err != nil {
			rollbackStart()
			return s.startFailed(err, code)
		}
		return nil
	}

	// A8 & A9: When joining an existing server workspace from a household that holds any data
	// (using device.IsBare across all tables), ALWAYS stage the current local household in the
	// outbox regardless of any stale cursor left from before StopSync/SignOut. If the server
	// did not change while sync was off, our changes are uploaded; if the server also changed,
	// syncengine asks the person with both copies. Skip when already syncing the exact same
	// scope so its existing UnsentBook batches remain intact.
	if !creating && !sameActiveScope && !s.isBareHousehold() {
		raw, expErr := s.exportForBook(next.LocalBookID)
		if expErr != nil {
			rollbackStart()
			return expErr
		}
		if len(raw) > 0 {
			if enqErr := eng.EnqueueSnapshot(s.o.NewID(), raw); enqErr != nil {
				rollbackStart()
				return enqErr
			}
		}
	}

	if err := s.runSyncOnceLocked(ctx, eng, scope); err != nil {
		rollbackStart()
		return s.startFailed(err, code)
	}
	if snap := eng.Status(); snap.Phase == syncstate.PhaseSynced && !snap.LastSyncedAt.IsZero() {
		next.LastSyncedAt = snap.LastSyncedAt
	}
	if err := s.savePersisted(next); err != nil {
		rollbackStart()
		return err
	}
	s.mu.Lock()
	s.starting = nil
	s.mu.Unlock()

	// S1(c): if a local change was made or saved while the first StartSync was in flight,
	// sync it immediately so it arrives without waiting for another edit.
	if s.o.Save != nil {
		_ = s.o.Save(ctx)
	}
	if s.unsent.Waits(scope) {
		if err := s.runSyncOnceLocked(ctx, eng, scope); err != nil {
			s.scheduleSync(0)
		}
	}

	s.afterSyncRun(eng)
	s.syncLabelIfNeeded(ctx, scope, devID, true)
	s.begun(ctx)
	return nil
}

// begin writes down which household the server is about to make: the one of an earlier try that never got an answer,
// or a new one. Caller holds s.turn.
func (s *Sync) begin(now persistedState, tab connection.State) (persistedState, error) {
	if b := now.Begun; b.WorkspaceID != "" && b.ServerID == tab.Server.ID && b.AccountID == tab.Account.ID {
		return now, nil
	}
	now.Begun = begunHousehold{ServerID: tab.Server.ID, AccountID: tab.Account.ID, WorkspaceID: s.o.NewID()}
	now.Code, now.Reseal = "", false
	return now, s.savePersisted(now)
}

// startFailed says why sync could not be started. Without an answer nobody knows how far the server got.
func (s *Sync) startFailed(err error, code string) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return invalid("", settings.ProblemSilentStart)
	}
	otherCode := code == "" && errors.Is(err, syncengine.ErrWrongPasscode)
	if err = s.classifySyncError(err); otherCode {
		return invalid("passcode", settings.ProblemOtherPasscode)
	}
	if errors.Is(err, syncengine.ErrWorkspaceDeleted) { // somewhere else, so the next try is about a new one
		s.mu.Lock()
		next := s.persisted
		s.mu.Unlock()
		next.Begun = begunHousehold{}
		return errors.Join(err, s.savePersisted(next))
	}
	return err
}

// begun keeps this device up to date from now on, however sync was started.
func (s *Sync) begun(ctx context.Context) {
	s.ensurePolling()
	s.resetListenRefusal()
	s.ensureListening()
	s.notify(ctx, "sync.start")
}

// SyncNow sends and fetches at once. Viewers may receive changes but never upload.
func (s *Sync) SyncNow(ctx context.Context) error {
	if s.lockLocked() {
		return invalid("passcode", settings.ProblemPasscode)
	}
	s.turn.Lock()
	defer s.turn.Unlock()
	if err := s.syncBook(); err != nil {
		return err
	}

	if s.isSample() {
		return invalid("", settings.ProblemSample)
	}
	if !s.o.AllowUpload {
		return invalid("", settings.ProblemNotHere)
	}
	if err := s.ensureTabStarted(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	active := s.persisted.Enabled && s.persisted.WorkspaceID != ""
	s.mu.Unlock()
	if !active {
		return invalid("", settings.ProblemOff)
	}
	if s.o.Tab.Who() == (connection.Who{}) {
		return invalid("", settings.ProblemNoServer)
	}
	if _, err := s.matchingScope(); err != nil {
		return err
	}

	eng, scope, err := s.ensureEngine()
	if err != nil {
		return err
	}
	if err := s.runSyncOnceLocked(ctx, eng, scope); err != nil {
		classified := s.classifySyncError(err)
		s.scheduleRetryIfNeeded(eng)
		return classified
	}
	s.afterSyncRun(eng)
	s.syncLabelIfNeeded(ctx, scope, s.deviceID(), true)
	s.notify(ctx, "sync.now")
	return nil
}

// Unlock verifies and stores the passcode protecting synced data. Viewers may unlock
// to open the device and receive updates.
func (s *Sync) Unlock(ctx context.Context, passcode string) error {
	if passcode == "" {
		return invalid("passcode", settings.ProblemPasscode)
	}

	// Check mismatch and Lock BEFORE acquiring Sync.turn (strict Lock.turn -> Sync.turn order, C4).
	_ = s.syncBook()
	s.mu.Lock()
	st0 := s.persisted
	wasWrong := s.wrongPasscode
	s.mu.Unlock()
	if st0.Enabled && st0.WorkspaceID != "" && s.identityMismatch(st0, s.o.Tab.Now()) {
		return kernel.ErrConflict
	}

	// Guard against Lock.Unlock firing Tell(false) -> NotifyUnlocked() -> ensureListening()
	// before Unlock finishes its own opening sync and renewal.
	s.mu.Lock()
	s.unlocking++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.unlocking--
		s.mu.Unlock()
	}()

	verifiedByLock := false
	if s.o.Lock != nil {
		if s.o.Lock.Locked() {
			if err := s.o.Lock.Unlock(ctx, passcode); err != nil {
				return invalid("passcode", settings.ProblemPasscode)
			}
			verifiedByLock = true
		} else if !wasWrong {
			if err := s.o.Lock.Verify(ctx, passcode); err != nil {
				var inv *kernel.InvalidError
				if errors.As(err, &inv) {
					return err
				}
				return invalid("passcode", settings.ProblemPasscode)
			}
			verifiedByLock = true
		}
	}

	s.turn.Lock()
	defer s.turn.Unlock()
	if err := s.syncBook(); err != nil {
		return err
	}
	if err := s.ensureTabStarted(ctx); err != nil {
		return err
	}

	s.mu.Lock()
	st := s.persisted
	prevCode := s.passcode
	wasWrong = s.wrongPasscode
	active := st.Enabled && st.WorkspaceID != ""
	s.mu.Unlock()

	if active && s.identityMismatch(st, s.o.Tab.Now()) {
		return kernel.ErrConflict
	}

	// If Lock supports Close/HasPasscode and just verified the device passcode (not SyncOtherCode),
	// rely on Lock's own passcode directly (A3, C3) so a network error never discards it.
	// Otherwise store the passcode in s.passcode (and restore prevCode on failure).
	_, lockCloses := s.o.Lock.(LockCloser)
	useOverride := !verifiedByLock || !lockCloses || wasWrong
	if useOverride {
		s.mu.Lock()
		if s.passcode != passcode {
			s.clearLabelCacheLocked()
		}
		s.passcode = passcode
		s.mu.Unlock()
	} else {
		s.mu.Lock()
		if s.passcode != "" {
			s.clearLabelCacheLocked()
		}
		s.passcode = ""
		s.mu.Unlock()
	}

	if active && s.o.AllowUpload && (wasWrong || s.o.Tab.Who() != (connection.Who{})) {
		eng, scope, err := s.ensureEngine()
		if err != nil {
			if useOverride && (!verifiedByLock || wasWrong) {
				s.mu.Lock()
				s.passcode = prevCode
				s.mu.Unlock()
			}
			return err
		}
		if err := s.runSyncOnceLocked(ctx, eng, scope); err != nil {
			if errors.Is(err, syncengine.ErrWrongPasscode) {
				if useOverride {
					s.mu.Lock()
					s.passcode = prevCode
					s.mu.Unlock()
				}
				s.mu.Lock()
				s.wrongPasscode = true
				s.clearLabelCacheLocked()
				s.mu.Unlock()
				return invalid("passcode", settings.ProblemPasscode)
			}
			if useOverride && (!verifiedByLock || wasWrong) {
				s.mu.Lock()
				s.passcode = prevCode
				s.mu.Unlock()
			}
			return s.classifySyncError(err)
		}
		if useOverride && lockCloses {
			if err := s.keepServerCode(passcode); err != nil {
				return err
			}
		}
		s.afterSyncRun(eng)
		s.ensurePolling()
		s.ensureListening()
	}
	s.notify(ctx, "sync.unlock")
	return nil
}

// SignOut leaves the server account. Viewers may also sign out.
func (s *Sync) SignOut(ctx context.Context) (settings.Exit, error) {
	s.takeTurn()
	defer s.turn.Unlock()
	_ = s.syncBook()

	s.mu.Lock()
	prev := s.persisted
	next := prev.stopped()
	s.mu.Unlock()
	if err := s.savePersisted(next); err != nil {
		return settings.Exit{}, err
	}
	if prev.Enabled && prev.WorkspaceID != "" {
		_ = s.clearScopeQueue(conflictcheckpoint.Scope{
			ServerID:    prev.Server.ID,
			AccountID:   prev.AccountID,
			WorkspaceID: prev.WorkspaceID,
		})
	}
	s.mu.Lock()
	s.engine = nil
	s.devices = nil
	s.devicesAt = time.Time{}
	s.households = nil
	s.householdsAt = time.Time{}
	s.householdsLoaded = false
	s.householdsFailed = false
	s.caughtUp = false
	s.wrongPasscode = false
	s.passcode = ""
	s.clearLabelCacheLocked()
	s.lastReason = ""
	s.lastStatus = syncengine.StatusSnapshot{}
	s.mu.Unlock()

	s.resetListenRefusal()
	s.stopListener()
	out, err := s.o.Tab.SignOut(ctx)
	s.notify(ctx, "sync.signOut")
	return settings.Exit(out), err
}

func (s *Sync) SignOutDevice(ctx context.Context, deviceID string) error {
	if err := s.requireEdit(); err != nil {
		return err
	}
	s.takeTurn()
	defer s.turn.Unlock()

	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return kernel.ErrNotFound
	}
	if err := s.o.Tab.SignOutDevice(ctx, deviceID); err != nil {
		return mapConnectionError(err, "")
	}
	s.mu.Lock()
	filtered := s.devices[:0]
	for _, d := range s.devices {
		if d.ID != deviceID {
			filtered = append(filtered, d)
		}
	}
	s.devices = filtered
	s.devicesAt = time.Time{}
	s.mu.Unlock()
	s.notify(ctx, "sync.signOutDevice")
	return nil
}

func (s *Sync) SetPassword(ctx context.Context, draft settings.PasswordDraft) error {
	if err := s.requireEdit(); err != nil {
		return err
	}
	s.takeTurn()
	defer s.turn.Unlock()

	if _, err := s.o.Tab.SetPassword(ctx, connection.PasswordDraft{
		Old: draft.Old,
		New: draft.New,
	}); err != nil {
		return mapPasswordError(err)
	}
	s.notify(ctx, "sync.setPassword")
	return nil
}

func (s *Sync) StopSync(ctx context.Context) error {
	if err := s.requireEdit(); err != nil {
		return err
	}
	return s.stopSyncLocal(ctx)
}

func (s *Sync) stopSyncLocal(ctx context.Context) error {
	s.takeTurn()
	defer s.turn.Unlock()
	_ = s.syncBook()

	s.mu.Lock()
	prev := s.persisted
	next := prev.stopped()
	s.mu.Unlock()
	if err := s.savePersisted(next); err != nil {
		return err
	}
	if prev.Enabled && prev.WorkspaceID != "" {
		_ = s.clearScopeQueue(conflictcheckpoint.Scope{
			ServerID:    prev.Server.ID,
			AccountID:   prev.AccountID,
			WorkspaceID: prev.WorkspaceID,
		})
	}
	s.mu.Lock()
	s.engine = nil
	s.caughtUp = false
	s.wrongPasscode = false
	s.passcode = ""
	s.clearLabelCacheLocked()
	s.lastReason = ""
	s.lastStatus = syncengine.StatusSnapshot{}
	s.mu.Unlock()
	s.stopListener()
	s.notify(ctx, "sync.stop")
	return nil
}

func (s *Sync) DeleteServerCopy(ctx context.Context, name string) error {
	if err := s.requireEdit(); err != nil {
		return err
	}
	s.takeTurn()
	defer s.turn.Unlock()
	if err := s.syncBook(); err != nil {
		return err
	}

	if !s.o.AllowUpload {
		return invalid("", settings.ProblemNotHere)
	}
	if err := s.ensureTabStarted(ctx); err != nil {
		return err
	}
	s.mu.Lock()
	prev := s.persisted
	wsID := prev.WorkspaceID
	active := prev.Enabled && wsID != ""
	s.mu.Unlock()
	if !active {
		return invalid("", settings.ProblemOff)
	}
	who := s.o.Tab.Who()
	if who == (connection.Who{}) {
		return invalid("", settings.ProblemNoServer)
	}
	if _, err := s.matchingScope(); err != nil {
		return err
	}
	activeName, err := s.activeHouseholdNameStrict()
	if err != nil {
		return err
	}
	if !sameName(activeName, name) {
		return invalid("name", settings.ProblemOtherName)
	}

	// Switch sync off locally FIRST so a later local save failure can never leave sync
	// enabled to re-upload the deleted household. Roll back if the server refuses.
	off := prev.stopped()
	if err := s.savePersisted(off); err != nil {
		return err
	}
	s.mu.Lock()
	prevPasscode := s.passcode
	prevReason := s.lastReason
	prevStatus := s.lastStatus
	prevCaughtUp := s.caughtUp
	prevWrong := s.wrongPasscode
	s.engine = nil
	s.caughtUp = false
	s.wrongPasscode = false
	s.passcode = ""
	s.householdsAt = time.Time{}
	s.lastReason = ""
	s.lastStatus = syncengine.StatusSnapshot{}
	s.mu.Unlock()
	s.stopListener()

	prevScope := conflictcheckpoint.Scope{
		ServerID:    prev.Server.ID,
		AccountID:   prev.AccountID,
		WorkspaceID: prev.WorkspaceID,
	}
	var v2Out backendrpc.BlobSyncDeleteWorkspaceResponse
	if err := s.question(ctx, who, backendrpc.MethodBlobSyncDelete, backendrpc.BlobSyncDeleteWorkspaceRequest{Workspace: wsID}, &v2Out); err != nil {
		if unanswered(err) {
			err = invalid("", settings.ProblemSilentDelete)
		}
		saveErr := s.savePersisted(prev)
		if saveErr != nil {
			s.restorePersisted(prev)
			if s.o.Log != nil {
				s.o.Log.Warn("websync: restore sync state on DeleteServerCopy rollback failed", "err", saveErr)
			}
		}
		s.mu.Lock()
		s.passcode = prevPasscode
		s.lastReason = prevReason
		s.lastStatus = prevStatus
		s.caughtUp = prevCaughtUp
		s.wrongPasscode = prevWrong
		s.mu.Unlock()
		if prev.Enabled && prevScope.Validate() == nil {
			if recErr := s.recordWholeUnsent(prevScope); recErr != nil && s.o.Log != nil {
				s.o.Log.Warn("websync: record whole unsent on DeleteServerCopy rollback failed", "err", recErr)
			}
		}
		s.ensureListening()
		if saveErr != nil {
			return errors.Join(err, saveErr)
		}
		return err
	}
	_ = s.clearScopeQueue(prevScope)
	s.notify(ctx, "sync.deleteServerCopy")
	return nil
}

// flushUnsent saves any unsaved household changes and moves UnsentBook entries into eng's outbox.
// S1(b): runs even if a viewer became active after an editor's change, so already-allowed edits
// are not stranded or overwritten by remote updates.
func (s *Sync) flushUnsent(ctx context.Context, eng *syncengine.Engine, scope conflictcheckpoint.Scope) error {
	if s.o.Save != nil {
		if err := s.o.Save(ctx); err != nil {
			return err
		}
	} else if err := s.captureFallbackIntoUnsent(scope); err != nil {
		return err
	}
	return s.unsent.Move(eng, scope)
}

// moveUnsentToOutbox writes entries into the outbox and removes moved batch IDs from the unsent
// record in one atomic Drawer.Set call. UnsentBook holds write while calling this.
func (s *Sync) moveUnsentToOutbox(scope conflictcheckpoint.Scope, entries []syncengine.OutboxEntry, moved map[string]bool, forOthers func([]store.RecordChange) []store.RecordChange) (int, string, bool, error) {
	unsentKey := unsentPrefix + scopeHash(scope)
	rawNow, err := s.o.Drawer.Get(unsentKey)
	if err != nil {
		return 0, "", false, err
	}
	nowUnsent := syncengine.ReadUnsent(rawNow)
	present := map[string]bool{}
	for _, b := range nowUnsent.Batches {
		if moved[b.ID] {
			present[b.ID] = true
		}
	}
	if len(present) == 0 {
		return 0, rawNow, false, nil
	}
	nextUnsent := nowUnsent.Without(present).String()

	outboxNow, err := (drawerStore{drawer: s.o.Drawer}).LoadOutbox()
	if err != nil {
		return 0, "", false, err
	}
	nextOutbox := make([]syncengine.OutboxEntry, 0, len(outboxNow)+len(entries))
	for _, entry := range outboxNow {
		if entry.Kind == syncengine.BatchKindRecords && forOthers != nil {
			if entry.Changes = forOthers(entry.Changes); len(entry.Changes) == 0 {
				continue
			}
		}
		nextOutbox = append(nextOutbox, entry)
	}
	added := 0
	for _, entry := range entries {
		if present[entry.ChangeID] {
			nextOutbox = syncengine.EnqueueOutbox(nextOutbox, entry)
			added++
		}
	}
	values := map[string]string{unsentKey: nextUnsent}
	if added > 0 {
		values[outboxKey], err = outboxText(nextOutbox)
		if err != nil {
			return 0, "", false, err
		}
	}
	if err := s.o.Drawer.Set(values); err != nil {
		return 0, "", false, err
	}
	return len(syncengine.OutboxForScope(nextOutbox, scope)), nextUnsent, true, nil
}

// clearScopeQueue drops leftover UnsentBook and outbox entries for scope in one atomic write so an
// earlier offline batch cannot overwrite a newer household snapshot after StopSync/SignOut/StartSync (S2).
// A question that nobody has answered goes too: it has a copy of the other side, and starting again asks anew.
func (s *Sync) clearScopeQueue(scope conflictcheckpoint.Scope) error {
	if scope.Validate() != nil {
		return nil
	}
	key := unsentPrefix + scopeHash(scope)
	values := map[string]string{}
	raw, err := s.o.Drawer.Get(key)
	if err != nil {
		return err
	}
	if raw != "" {
		values[key] = ""
	}
	for _, name := range []string{settledPrefix + scopeHash(scope), conflictPrefix + scopeHash(scope)} {
		if left, err := s.o.Drawer.Get(name); err == nil && left != "" {
			values[name] = ""
		}
	}
	ds := drawerStore{drawer: s.o.Drawer}
	entries, err := ds.LoadOutbox()
	if err != nil {
		return err
	}
	keep := make([]syncengine.OutboxEntry, 0, len(entries))
	removed := false
	for _, e := range entries {
		if e.ServerID == scope.ServerID && e.AccountID == scope.AccountID && e.WorkspaceID == scope.WorkspaceID {
			removed = true
			continue
		}
		keep = append(keep, e)
	}
	if removed {
		values[outboxKey], err = outboxText(keep)
		if err != nil {
			return err
		}
	}
	if len(values) == 0 {
		return nil
	}
	return s.o.Drawer.Set(values)
}

// recordWholeUnsent marks the whole household as unsent for scope so a failed StartSync rollback
// never strands edits that were queued for prevScope or saved while StartSync was in flight.
func (s *Sync) recordWholeUnsent(scope conflictcheckpoint.Scope) error {
	if scope.Validate() != nil || s.o.Drawer == nil {
		return nil
	}
	values := map[string]string{}
	key := unsentPrefix + scopeHash(scope)
	release := s.unsent.Add(scope, nil, true, func(text string) {
		values[key] = text
	})
	defer release()
	return s.o.Drawer.Set(values)
}

// runSyncOnceLocked flushes any unsaved local changes into UnsentBook (via Save or fallback),
// moves UnsentBook into eng's outbox OUTSIDE opMu, and runs eng.SyncOnce. If a local edit
// arrived concurrently during receive (ErrLocalWaiting), it retries cleanly.
func (s *Sync) runSyncOnceLocked(ctx context.Context, eng *syncengine.Engine, scope conflictcheckpoint.Scope) error {
	s.readProtection()
	err := s.syncRoundLocked(ctx, eng, scope)
	if errors.Is(err, syncengine.ErrWrongPasscode) && s.heardSealLocked(ctx, eng) {
		err = s.syncRoundLocked(ctx, eng, scope)
	}
	if err == nil {
		err = s.resealLocked(ctx, eng, scope)
	}
	return err
}

func (s *Sync) syncRoundLocked(ctx context.Context, eng *syncengine.Engine, scope conflictcheckpoint.Scope) error {
	for range maxLocalWaitingRetry {
		if err := s.flushUnsent(ctx, eng, scope); err != nil {
			return err
		}
		err := eng.SyncOnce(ctx)
		if errors.Is(err, syncengine.ErrLocalWaiting) {
			continue
		}
		return err
	}
	return syncengine.ErrLocalWaiting
}

// captureFallbackIntoUnsent is used only when no Keeper/KeepUnsent is wired (e.g., standalone unit tests).
// It runs at the start of a sync run, OUTSIDE Engine.opMu and NEVER inside Committed.
func (s *Sync) captureFallbackIntoUnsent(scope conflictcheckpoint.Scope) error {
	if s.o.App == nil || s.isSample() {
		return nil
	}
	s.mu.Lock()
	cur := s.fallbackCur
	s.mu.Unlock()

	nextCur, changes, err := s.o.App.Store().ChangesSince(cur)
	whole := false
	if errors.Is(err, store.ErrCaptureExpired) {
		var cErr error
		nextCur, cErr = s.o.App.Store().ChangeCursor()
		if cErr != nil {
			return cErr
		}
		whole = true
	} else if err != nil {
		return err
	}
	outbound := appstate.ChangesForOthers(changes)
	if !whole && len(outbound) == 0 {
		s.mu.Lock()
		s.fallbackCur = nextCur
		s.mu.Unlock()
		return nil
	}
	values := map[string]string{}
	key := unsentPrefix + scopeHash(scope)
	release := s.unsent.Add(scope, outbound, whole, func(text string) {
		values[key] = text
	})
	defer release()
	if err := s.o.Drawer.Set(values); err != nil {
		return err
	}
	s.mu.Lock()
	s.fallbackCur = nextCur
	s.mu.Unlock()
	return nil
}

func (s *Sync) canEdit() bool {
	return s.o.CanEdit == nil || s.o.CanEdit()
}

func (s *Sync) requireEdit() error {
	if !s.canEdit() {
		return kernel.ErrForbidden
	}
	return nil
}

func (s *Sync) stateKeyFor(bookID string) string {
	return statePrefix + cmp.Or(strings.TrimSpace(bookID), defaultBookID)
}

func (s *Sync) activeBookIDStrict() (string, error) {
	raw, err := s.o.Drawer.Get(booksKey)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(raw) == "" {
		return defaultBookID, nil
	}
	var reg workspace.Registry
	if err := json.Unmarshal([]byte(raw), &reg); err != nil {
		return "", err
	}
	if strings.TrimSpace(reg.ActiveID) == "" {
		return defaultBookID, nil
	}
	return reg.ActiveID, nil
}

// loadBookState reads the sync state for bookID, propagating drawer read or parse errors so
// they are never mistaken for "sync is off" (S1(d)), and consulting in-memory starting state
// while StartSync is in flight before savePersisted completes (S1(c)).
func (s *Sync) loadBookState(bookID string) (persistedState, bool, error) {
	bookID = cmp.Or(strings.TrimSpace(bookID), defaultBookID)
	if s.o.Drawer == nil {
		return persistedState{}, false, nil
	}
	raw, err := s.o.Drawer.Get(s.stateKeyFor(bookID))
	if err != nil {
		return persistedState{}, false, fmt.Errorf("websync: read sync state for %s: %w", bookID, err)
	}
	s.mu.Lock()
	starting := s.starting
	s.mu.Unlock()
	if starting != nil && starting.Enabled && starting.WorkspaceID != "" && starting.LocalBookID == bookID {
		return *starting, true, nil
	}
	if strings.TrimSpace(raw) == "" {
		return persistedState{}, false, nil
	}
	var st persistedState
	if err := json.Unmarshal([]byte(raw), &st); err != nil {
		if s.o.Log != nil {
			s.o.Log.Warn("websync: damaged sync state record treated as stopped", "book", bookID, "err", err)
		}
		s.mu.Lock()
		if s.activeBook == bookID {
			s.stateKnown = false
			s.persisted = persistedState{LocalBookID: bookID}
			s.engine = nil
		}
		s.mu.Unlock()
		return persistedState{}, false, nil
	}
	if st.LocalBookID != "" && st.LocalBookID != bookID {
		return persistedState{}, false, nil
	}
	st.LocalBookID = bookID
	return st, true, nil
}

// ThisDevice is the name of this device on the server, or empty when nobody has asked the server for it yet.
func (s *Sync) ThisDevice() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.devices {
		if d.This {
			return d.Name
		}
	}
	return ""
}

// maybeRefreshDevices starts at most one background refresh of signed-in devices every 30s (S4).
// Both successes and failures count toward the cooldown so offline callers never block or spam.
func (s *Sync) maybeRefreshDevices(now time.Time, tabState connection.State) {
	s.mu.Lock()
	if s.closed || s.devicesRefreshing || (!s.devicesAt.IsZero() && now.Sub(s.devicesAt) < statusRefreshInterval) {
		s.mu.Unlock()
		return
	}
	s.devicesRefreshing = true
	s.devicesAt = now
	s.mu.Unlock()

	srvID, acctID := tabState.Server.ID, tabState.Account.ID
	go func() {
		reqCtx, cancel := context.WithTimeout(s.bgCtx, 15*time.Second)
		list, err := s.o.Tab.Devices(reqCtx)
		cancel()

		var next []settings.SyncDevice
		if err == nil {
			next = make([]settings.SyncDevice, 0, len(list))
			for _, d := range list {
				next = append(next, settings.SyncDevice{ID: d.ID, Name: d.Name, This: d.This, Last: d.Last.In(now.Location())})
			}
		}

		changed := false
		cur := s.o.Tab.Now()
		sameIdentity := cur.Server.ID == srvID && cur.Account.ID == acctID && (cur.Kind == connection.SignedIn || cur.Kind == connection.Unreachable)
		s.mu.Lock()
		s.devicesRefreshing = false
		if !s.closed {
			s.devicesAt = s.o.Now()
			if err == nil && sameIdentity && !slices.Equal(s.devices, next) {
				s.devices = next
				changed = true
			}
		}
		s.mu.Unlock()
		if changed {
			s.notify(s.bgCtx, "sync.status")
		}
	}()
}

func (s *Sync) joinServerFromSample(ctx context.Context, eng *syncengine.Engine, scope conflictcheckpoint.Scope, next persistedState) error {
	serverJSON, head, snapSeq, err := eng.FetchRemote(ctx)
	if err != nil {
		return err
	}
	cleanJSON, err := withoutSampleFlag(serverJSON)
	if err != nil {
		return err
	}
	beforeSample, err := s.exportForBook(next.LocalBookID)
	if err != nil {
		return err
	}
	if s.o.Save != nil {
		if err := s.o.Save(ctx); err != nil {
			return err
		}
	} else if s.o.App != nil {
		if cur, cErr := s.o.App.Store().ChangeCursor(); cErr == nil {
			s.mu.Lock()
			s.fallbackCur = cur
			s.mu.Unlock()
		}
	}
	if err := s.keepEnteredSample(ctx, beforeSample); err != nil {
		return err
	}
	adapter := localAdapter{s: s, bookID: next.LocalBookID, scope: scope}
	s.mu.Lock()
	s.joiningSample = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.joiningSample = false
		s.mu.Unlock()
	}()
	if err := adapter.ApplyRemoteSnapshot(cleanJSON); err != nil {
		return err
	}
	restoreSample := func() { _ = adapter.ApplyRemoteSnapshot(beforeSample) }
	afterJSON, err := s.exportForBook(next.LocalBookID)
	if err != nil {
		restoreSample()
		return err
	}
	ds := drawerStore{drawer: s.o.Drawer}
	cur := syncengine.WorkspaceCursor{
		ServerID:       scope.ServerID,
		AccountID:      scope.AccountID,
		WorkspaceID:    scope.WorkspaceID,
		AppliedSeq:     head,
		SnapshotSeq:    snapSeq,
		LastSyncedHash: syncengine.HashBytes(afterJSON),
	}
	if err := ds.SaveCursor(cur); err != nil {
		restoreSample()
		return err
	}
	next.LastSyncedAt = s.o.Now()
	if err := s.savePersisted(next); err != nil {
		_ = ds.SaveCursor(syncengine.WorkspaceCursor{
			ServerID:    scope.ServerID,
			AccountID:   scope.AccountID,
			WorkspaceID: scope.WorkspaceID,
		})
		restoreSample()
		return err
	}
	s.mu.Lock()
	s.starting = nil
	s.caughtUp = true
	s.wrongPasscode = false
	s.lastReason = ""
	s.lastArrived = 0
	s.lastReplaced = 0
	s.lastReplacedNames = nil
	s.lastSettled = nil
	s.foundPaidTwice = nil
	s.lastPaidTwice = nil
	s.lastStatus = syncengine.StatusSnapshot{
		Phase:        syncstate.PhaseSynced,
		AppliedSeq:   head,
		LastSyncedAt: next.LastSyncedAt,
	}
	s.mu.Unlock()
	if s.o.OnSynced != nil {
		s.o.OnSynced()
	}
	s.begun(ctx)
	return nil
}

// keepEnteredSample keeps a copy of the sample when somebody entered something into it. Nobody misses an
// untouched one.
func (s *Sync) keepEnteredSample(ctx context.Context, sampleJSON []byte) error {
	sample, err := store.Import(sampleJSON)
	if err != nil {
		return err
	}
	if s.o.Copies == nil || !slices.ContainsFunc(sample.AuditEntries, byPerson) {
		return nil
	}
	if err := s.o.Copies.KeepSample(ctx, sampleJSON); err != nil {
		return fmt.Errorf("keep the sample: %w", err)
	}
	return nil
}

// byPerson says whether somebody did it, and not the app or the start of the sample. The entries that come
// with the sample tell its story and name no command.
func byPerson(entry auditlog.Entry) bool {
	return entry.Command != "" && entry.Command != "setup.loadSample" && kernel.AccessOf(entry, kernel.Actor{}) != kernel.Automatic
}

func withoutSampleFlag(serverJSON []byte) ([]byte, error) {
	var ds store.Dataset
	if len(serverJSON) == 0 {
		ds = store.EmptyDataset()
	} else {
		var err error
		ds, err = store.Import(serverJSON)
		if err != nil {
			return nil, err
		}
	}
	delete(ds.KV, sampleKey)
	delete(ds.SettingsKV, sampleKey)
	return store.Export(ds)
}

func householdsState(loaded, failed bool) settings.HouseholdsState {
	switch {
	case loaded:
		return settings.HouseholdsReady
	case failed:
		return settings.HouseholdsFailed
	default:
		return settings.HouseholdsUnknown
	}
}

// maybeRefreshHouseholds starts at most one background refresh of server households every 30s (S4),
// or after a shorter retry interval when the last lookup failed.
func (s *Sync) maybeRefreshHouseholds(now time.Time, tabState connection.State) {
	s.mu.Lock()
	wait := statusRefreshInterval
	if s.householdsFailed {
		wait = statusRetryInterval
	}
	if s.closed || s.householdsRefreshing || (!s.householdsAt.IsZero() && now.Sub(s.householdsAt) < wait) {
		s.mu.Unlock()
		return
	}
	s.householdsRefreshing = true
	s.householdsAt = now
	s.mu.Unlock()

	srvID, acctID := tabState.Server.ID, tabState.Account.ID
	go func() {
		reqCtx, cancel := context.WithTimeout(s.bgCtx, 15*time.Second)
		list, err := s.listServerHouseholds(reqCtx)
		cancel()

		changed := false
		cur := s.o.Tab.Now()
		sameIdentity := cur.Server.ID == srvID && cur.Account.ID == acctID && (cur.Kind == connection.SignedIn || cur.Kind == connection.Unreachable)
		s.mu.Lock()
		s.householdsRefreshing = false
		if !s.closed {
			s.householdsAt = s.o.Now()
			if sameIdentity {
				wasLoaded, wasFailed := s.householdsLoaded, s.householdsFailed
				if err == nil {
					changed = !wasLoaded || wasFailed || !slices.Equal(s.households, list)
					s.households = list
					s.householdsLoaded = true
					s.householdsFailed = false
				} else {
					changed = !wasFailed || wasLoaded
					s.householdsFailed = true
					s.householdsLoaded = false
				}
			}
		}
		s.mu.Unlock()
		if changed {
			s.notify(s.bgCtx, "sync.status")
		}
	}()
}

// syncBook ensures in-memory sync state matches the currently open local household.
// A2: if reading the drawer fails (for example while locked), stateKnown stays false and
// the error is returned so the state is never cached as "off" or "default".
func (s *Sync) syncBook() error {
	bookID, err := s.activeBookIDStrict()
	if err != nil {
		return err
	}
	s.mu.Lock()
	if s.stateKnown && s.activeBook == bookID {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	raw, err := s.o.Drawer.Get(s.stateKeyFor(bookID))
	if err != nil {
		return err
	}
	st := persistedState{LocalBookID: bookID}
	if strings.TrimSpace(raw) != "" {
		var parsed persistedState
		if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
			if s.o.Log != nil {
				s.o.Log.Warn("websync: damaged sync state record treated as stopped", "book", bookID, "err", err)
			}
		} else if parsed.LocalBookID == "" || parsed.LocalBookID == bookID {
			parsed.LocalBookID = bookID
			st = parsed
		}
	}

	// State from before AgreedLabelName existed treats the present local name as
	// agreed so upgrading never overwrites a household's name on the server.
	if st.Enabled && st.WorkspaceID != "" && st.AgreedLabelName == "" {
		st.AgreedLabelName = strings.TrimSpace(s.activeHouseholdName())
	}
	s.mu.Lock()
	switched := s.activeBook != bookID || !s.stateKnown
	s.activeBook = bookID
	s.stateKnown = true
	s.persisted = st
	if switched {
		s.engine = nil
		s.engineBook = ""
		s.caughtUp = false
		s.wrongPasscode = false
		s.clearLabelCacheLocked()
		s.lastReason = ""
		s.lastStatus = syncengine.StatusSnapshot{}
		s.lastArrived = 0
		s.lastReplaced = 0
		s.lastReplacedNames = nil
		s.lastSettled = nil
		s.foundPaidTwice, s.lastPaidTwice = nil, nil
	}
	s.mu.Unlock()

	if switched {
		s.stopListener()
	}
	if switched && s.o.Save == nil && s.o.App != nil {
		if cur, cErr := s.o.App.Store().ChangeCursor(); cErr == nil {
			s.mu.Lock()
			s.fallbackCur = cur
			s.mu.Unlock()
		}
	}
	return nil
}

func (s *Sync) savePersisted(next persistedState) error {
	s.mu.Lock()
	bookID := s.activeBook
	s.mu.Unlock()
	if bookID == "" {
		var err error
		bookID, err = s.activeBookIDStrict()
		if err != nil {
			return err
		}
	}
	next.LocalBookID = bookID
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := s.o.Drawer.Set(map[string]string{s.stateKeyFor(bookID): string(raw)}); err != nil {
		return err
	}
	s.mu.Lock()
	s.activeBook = bookID
	s.stateKnown = true
	s.persisted = next
	s.mu.Unlock()
	return nil
}

func (s *Sync) restorePersisted(prev persistedState) {
	s.mu.Lock()
	s.persisted = prev
	s.engine = nil
	s.engineBook = ""
	s.mu.Unlock()
}

func (s *Sync) deviceID() string {
	if strings.TrimSpace(s.o.DeviceID) != "" {
		return s.o.DeviceID
	}
	s.mu.Lock()
	if s.persisted.DeviceID == "" {
		s.persisted.DeviceID = s.o.NewID()
	}
	got := s.persisted.DeviceID
	s.mu.Unlock()
	return got
}

// identityMismatch reports whether the currently signed-in server or account differs from
// the server and account saved for the active synced household.
func (s *Sync) identityMismatch(st persistedState, tabState connection.State) bool {
	if !st.Enabled || st.WorkspaceID == "" {
		return false
	}
	if tabState.Kind == connection.NoServer || tabState.Kind == connection.SignedOut || tabState.Kind == "" {
		return false
	}
	if st.AccountID != "" && tabState.Account.ID != "" && st.AccountID != tabState.Account.ID {
		return true
	}
	if st.Server.ID != "" && tabState.Server.ID != "" && st.Server.ID != tabState.Server.ID {
		return true
	}
	if st.Server.Address != "" && tabState.Server.Address != "" && !sameServer(st.Server, tabState.Server) {
		return true
	}
	return false
}

// matchingScope returns the sync scope for the open household, refusing if the signed-in
// server or account does not match the saved sync target.
func (s *Sync) matchingScope() (conflictcheckpoint.Scope, error) {
	s.mu.Lock()
	known := s.stateKnown
	st := s.persisted
	s.mu.Unlock()
	if !known {
		return conflictcheckpoint.Scope{}, invalid("", settings.ProblemNoServer)
	}
	tabState := s.o.Tab.Now()
	if s.identityMismatch(st, tabState) {
		return conflictcheckpoint.Scope{}, kernel.ErrConflict
	}
	scope := conflictcheckpoint.Scope{
		ServerID:    st.Server.ID,
		AccountID:   st.AccountID,
		WorkspaceID: st.WorkspaceID,
	}
	if scope.Validate() != nil {
		return conflictcheckpoint.Scope{}, invalid("", settings.ProblemNoServer)
	}
	return scope, nil
}

func (s *Sync) hasUsablePasscode() bool {
	if s.lockLocked() {
		return false
	}
	if s.serverCode() != "" {
		return true
	}
	if lc, ok := s.o.Lock.(LockCloser); ok && lc.HasPasscode() {
		return true
	}
	return false
}

func (s *Sync) afterSyncRun(eng *syncengine.Engine) {
	snap := eng.Status()
	synced := snap.Phase == syncstate.PhaseSynced
	var pendingSettled *settings.SyncSettled
	if synced {
		if scope, err := s.matchingScope(); err == nil {
			pendingSettled = s.takePendingSettled(scope)
		}
	}
	s.mu.Lock()
	s.lastStatus = snap
	if synced {
		s.caughtUp = true
		s.wrongPasscode = false
		s.lastReason = ""
		if !snap.LastSyncedAt.IsZero() {
			s.persisted.LastSyncedAt = snap.LastSyncedAt
		}
		if snap.Arrived > 0 {
			s.lastArrived = snap.Arrived
		}
		for _, found := range s.foundPaidTwice { // what an earlier sync said may not have been read yet
			if !slices.Contains(s.lastPaidTwice, found) {
				s.lastPaidTwice = append(s.lastPaidTwice, found)
			}
		}
		s.foundPaidTwice = nil
		if pendingSettled != nil {
			s.lastSettled = pendingSettled
			s.lastReplaced = 0
			s.lastReplacedNames = nil
		}
	} else {
		s.caughtUp = false
	}
	s.mu.Unlock()
	if synced && s.o.OnSynced != nil {
		s.o.OnSynced()
	}
}

func (s *Sync) savePendingSettled(scope conflictcheckpoint.Scope, settled *settings.SyncSettled) {
	if settled == nil || scope.Validate() != nil || s.o.Drawer == nil {
		return
	}
	raw, err := json.Marshal(settled)
	if err != nil {
		return
	}
	_ = s.o.Drawer.Set(map[string]string{settledPrefix + scopeHash(scope): string(raw)})
}

func (s *Sync) clearPendingSettled(scope conflictcheckpoint.Scope) {
	if scope.Validate() != nil || s.o.Drawer == nil {
		return
	}
	key := settledPrefix + scopeHash(scope)
	if raw, err := s.o.Drawer.Get(key); err == nil && raw != "" {
		_ = s.o.Drawer.Set(map[string]string{key: ""})
	}
}

func (s *Sync) takePendingSettled(scope conflictcheckpoint.Scope) *settings.SyncSettled {
	if scope.Validate() != nil || s.o.Drawer == nil {
		return nil
	}
	key := settledPrefix + scopeHash(scope)
	raw, err := s.o.Drawer.Get(key)
	if err != nil || strings.TrimSpace(raw) == "" {
		return nil
	}
	var out settings.SyncSettled
	if json.Unmarshal([]byte(raw), &out) != nil {
		_ = s.o.Drawer.Set(map[string]string{key: ""})
		return nil
	}
	_ = s.o.Drawer.Set(map[string]string{key: ""})
	return &out
}

func (s *Sync) isWorkspaceDeletedLocked() bool {
	return s.lastStatus.Phase == syncstate.PhaseWorkspaceDeleted || s.lastReason == settings.ProblemWorkspaceDeleted
}

func (s *Sync) markWorkspaceDeleted() {
	s.mu.Lock()
	s.caughtUp = false
	s.lastReason = settings.ProblemWorkspaceDeleted
	s.lastStatus.Phase = syncstate.PhaseWorkspaceDeleted
	stop := s.stopTimer
	s.stopTimer = nil
	s.scheduled = false
	s.schedGen++
	s.mu.Unlock()
	if stop != nil {
		stop()
	}
}

func (s *Sync) canAutoSync() bool {
	if err := s.syncBook(); err != nil {
		return false
	}
	s.mu.Lock()
	known := s.stateKnown
	st := s.persisted
	offline := s.offline
	closed := s.closed
	deleted := s.isWorkspaceDeletedLocked()
	s.mu.Unlock()
	if closed || offline || deleted || !known || !s.o.AllowUpload || !st.Enabled || st.WorkspaceID == "" {
		return false
	}
	if s.isSample() || !s.hasUsablePasscode() {
		return false
	}
	tabState := s.o.Tab.Now()
	if tabState.Kind != connection.SignedIn || s.identityMismatch(st, tabState) {
		return false
	}
	return true
}

// scheduleSync schedules a background sync run after delay.
// C2: a sooner request supersedes a later pending run (e.g., online or a new edit after backoff).
func (s *Sync) scheduleSync(delay time.Duration) {
	now := s.o.Now()
	target := now.Add(delay)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	if s.scheduled && !target.Before(s.scheduledAt) {
		s.mu.Unlock()
		return
	}
	oldStop := s.stopTimer
	s.schedGen++
	gen := s.schedGen
	s.scheduled = true
	s.scheduledAt = target
	s.stopTimer = nil
	s.mu.Unlock()

	if oldStop != nil {
		oldStop()
	}

	fire := func() {
		s.mu.Lock()
		if s.closed || s.schedGen != gen {
			s.mu.Unlock()
			return
		}
		s.scheduled = false
		s.stopTimer = nil
		s.mu.Unlock()
		s.backgroundSync(context.Background())
	}

	if s.o.After != nil {
		s.o.After(delay, fire)
		return
	}
	timer := time.AfterFunc(delay, fire)
	s.mu.Lock()
	if s.schedGen == gen && !s.closed {
		s.stopTimer = func() { timer.Stop() }
	} else {
		timer.Stop()
	}
	s.mu.Unlock()
}

// ensurePolling keeps a periodic background sync check running while the app stays open (C1).
func (s *Sync) ensurePolling() {
	if s.o.PollInterval <= 0 {
		return
	}
	s.mu.Lock()
	if s.closed || s.polling {
		s.mu.Unlock()
		return
	}
	s.polling = true
	s.mu.Unlock()
	s.planPoll()
}

func (s *Sync) planPoll() {
	s.mu.Lock()
	if s.closed || !s.polling {
		s.mu.Unlock()
		return
	}
	interval := s.o.PollInterval
	s.mu.Unlock()

	tick := func() {
		s.mu.Lock()
		closed := s.closed || !s.polling
		s.stopPoll = nil
		s.mu.Unlock()
		if closed {
			return
		}
		if s.canAutoSync() {
			s.backgroundSync(context.Background())
		}
		s.planPoll()
	}

	if s.o.After != nil {
		// Do not flood custom test schedulers unless polling is explicitly enabled with a real timer.
		return
	}
	timer := time.AfterFunc(interval, tick)
	s.mu.Lock()
	if !s.closed && s.polling {
		s.stopPoll = func() { timer.Stop() }
	} else {
		timer.Stop()
	}
	s.mu.Unlock()
}

func (s *Sync) scheduleRetryIfNeeded(eng *syncengine.Engine) {
	if eng == nil {
		return
	}
	s.mu.Lock()
	deleted := s.isWorkspaceDeletedLocked()
	s.mu.Unlock()
	if deleted {
		return
	}
	snap := eng.Status()
	if snap.Phase != syncstate.PhaseError && snap.Phase != syncstate.PhaseOffline && snap.Phase != syncstate.PhaseSyncing {
		return
	}
	if delay := eng.NextRetryDelay(); delay > 0 {
		s.scheduleSync(delay)
	}
}

func (s *Sync) backgroundSync(ctx context.Context) {
	s.turn.Lock()
	defer s.turn.Unlock()
	s.backgroundSyncLocked(ctx)
}

func (s *Sync) backgroundSyncLocked(ctx context.Context) {
	if !s.canAutoSync() {
		return
	}
	scope, err := s.matchingScope()
	if err != nil {
		return
	}
	if c, err := (drawerStore{drawer: s.o.Drawer}).LoadConflict(scope); err == nil && c != nil {
		return
	}
	eng, scope, err := s.ensureEngine()
	if err != nil {
		return
	}
	if err := s.runSyncOnceLocked(ctx, eng, scope); err != nil {
		classified := s.classifySyncError(err)
		if errors.Is(classified, syncengine.ErrWorkspaceDeleted) {
			s.notify(ctx, "sync.status")
			return
		}
		s.scheduleRetryIfNeeded(eng)
		return
	}
	s.afterSyncRun(eng)
	s.syncLabelIfNeeded(ctx, scope, s.deviceID(), true)
	s.notify(ctx, "sync.auto")
}

func (s *Sync) lockOn(ctx context.Context) bool {
	if s.o.Lock == nil {
		return false
	}
	st, err := s.o.Lock.LockStatus(ctx)
	return err == nil && st.On
}

func (s *Sync) lockLocked() bool {
	return s.o.Lock != nil && s.o.Lock.Locked()
}

func (s *Sync) isSample() bool {
	if s.o.App == nil {
		return false
	}
	val, ok := s.o.App.GetKV(sampleKey)
	return ok && val == "1"
}

// isBareHousehold uses device.IsBare across all dataset tables (A9).
func (s *Sync) isBareHousehold() bool {
	if s.o.App == nil {
		return true
	}
	ds, err := s.o.App.Store().Snapshot()
	if err != nil {
		return false
	}
	return device.IsBare(ds)
}

func (s *Sync) activeHouseholdName() string {
	name, err := s.activeHouseholdNameStrict()
	if err != nil {
		return "Household"
	}
	return name
}

func (s *Sync) activeHouseholdNameStrict() (string, error) {
	raw, err := s.o.Drawer.Get(booksKey)
	if err != nil {
		return "", fmt.Errorf("read household list: %w", err)
	}
	if strings.TrimSpace(raw) == "" {
		// Single-household devices have not written cashflux:workspaces yet; device.Device defaults to "Household".
		return "Household", nil
	}
	var reg workspace.Registry
	if err := json.Unmarshal([]byte(raw), &reg); err != nil {
		return "", fmt.Errorf("parse household list: %w", err)
	}
	active, ok := reg.Active()
	if !ok || strings.TrimSpace(active.Name) == "" {
		return "", errors.New("websync: active household name is unavailable")
	}
	return active.Name, nil
}

func (s *Sync) openAmounts() settings.Amounts {
	if s.o.App == nil {
		return settings.Amounts{}
	}
	ds, err := s.o.App.Store().Snapshot()
	if err != nil {
		return settings.Amounts{}
	}
	return settings.Amounts{
		Accounts:     len(ds.Accounts),
		Transactions: len(ds.Transactions),
		Budgets:      len(ds.Budgets),
		Goals:        len(ds.Goals),
		Files:        len(ds.Artifacts),
	}
}

// question asks the server something that carries no household, and fails with context.DeadlineExceeded after answerFor.
func (s *Sync) question(ctx context.Context, who connection.Who, method string, in, out any) error {
	ctx, enough := s.limited(ctx, answerFor)
	defer enough()
	return serverlink.Calls{Door: s.o.Tab}.Invoke(ctx, who, method, in, out)
}

// unanswered tells whether nobody knows if the server did what the call that failed with err asked for.
func unanswered(err error) bool {
	var said *rpcprotocol.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || errors.As(err, &said) && said.MayHaveApplied
}

func (s *Sync) listServerHouseholds(ctx context.Context) ([]settings.ServerHousehold, error) {
	who := s.o.Tab.Who()
	if who == (connection.Who{}) {
		return nil, invalid("", settings.ProblemNoServer)
	}
	var resp backendrpc.ListSealedWorkspacesResponse
	if err := s.question(ctx, who, backendrpc.MethodBlobSyncListWorkspaces, backendrpc.ListSealedWorkspacesRequest{}, &resp); err != nil {
		return nil, err
	}
	out := make([]settings.ServerHousehold, 0, len(resp.Workspaces))
	for _, ws := range resp.Workspaces {
		if ws.Deleted {
			continue
		}
		name, _, _ := s.openLabel(ctx, ws)
		out = append(out, settings.ServerHousehold{ID: ws.ID, Name: name})
	}
	return out, nil
}

func (s *Sync) notify(ctx context.Context, command string) {
	receipt := kernel.Receipt{Command: command}
	for _, obs := range s.o.Observers {
		if obs != nil {
			obs.Committed(ctx, receipt)
		}
	}
}

func (s *Sync) classifySyncError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, syncengine.ErrWrongPasscode):
		s.mu.Lock()
		s.wrongPasscode = true
		s.mu.Unlock()
		return invalid("passcode", settings.ProblemPasscode)
	case errors.Is(err, syncengine.ErrDatasetLocked):
		return invalid("passcode", settings.ProblemPasscode)
	case errors.Is(err, syncengine.ErrDataProtectionRequired):
		return invalid("", settings.ProblemNoLock)
	case errors.Is(err, syncengine.ErrConflictCopyOutdated), errors.Is(err, syncengine.ErrNoActiveConflict), errors.Is(err, syncengine.ErrCombineUnavailable):
		return kernel.ErrConflict
	case isWorkspaceDeleted(err):
		s.markWorkspaceDeleted()
		s.stopListener()
		return syncengine.ErrWorkspaceDeleted
	default:
		s.mu.Lock()
		if errors.Is(err, syncengine.ErrNewerApp) {
			s.lastReason = settings.ProblemNewer
		}
		s.mu.Unlock()
		return err
	}
}

func isWorkspaceDeleted(err error) bool {
	if errors.Is(err, syncengine.ErrWorkspaceDeleted) {
		return true
	}
	var said *rpcprotocol.Error
	return errors.As(err, &said) && (said.Reason == "WORKSPACE_DELETED" ||
		(said.Code == "FailedPrecondition" && strings.Contains(strings.ToLower(said.Message), "workspace has been deleted")))
}

func mapPhase(phase syncstate.SyncPhase) settings.SyncState {
	switch phase {
	case syncstate.PhaseLocal, syncstate.PhaseSynced:
		return settings.SyncDone
	case "", syncstate.PhaseSyncing:
		return settings.SyncRunning
	case syncstate.PhaseOffline:
		return settings.SyncOffline
	case syncstate.PhaseConflict:
		return settings.SyncConflict
	case syncstate.PhaseLocked, syncstate.PhaseNeedsDataProtection:
		return settings.SyncLocked
	case syncstate.PhaseLockedDifferentPasscode:
		return settings.SyncOtherCode
	case syncstate.PhaseRebind:
		return settings.SyncOther
	case syncstate.PhaseIdentityUnknown:
		return settings.SyncSignedOut
	case syncstate.PhaseSampleData:
		return settings.SyncSample
	default:
		return settings.SyncFailed
	}
}

func sameServer(a, b connection.Server) bool {
	if a.ID != "" && b.ID != "" {
		return a.ID == b.ID
	}
	return strings.EqualFold(strings.TrimRight(strings.TrimSpace(a.Address), "/"), strings.TrimRight(strings.TrimSpace(b.Address), "/"))
}

func validServerAddress(address string) bool {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return false
	}
	if u.Scheme == "https" {
		return true
	}
	if u.Scheme == "http" {
		host := strings.ToLower(u.Hostname())
		return host == "localhost" || host == "127.0.0.1" || host == "::1"
	}
	return false
}

func displayServer(address string) string {
	address = strings.TrimRight(strings.TrimSpace(address), "/")
	address = strings.TrimPrefix(address, "https://")
	return address
}

func sameName(a, b string) bool {
	a, b = strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " ")
	return a != "" && strings.EqualFold(a, b)
}

func invalid(field, code string, args ...any) error {
	var problems kernel.Problems
	problems.Add(field, code, args...)
	return problems.Err()
}

func refusedWith(err error, code string) bool {
	var inv *kernel.InvalidError
	return errors.As(err, &inv) && len(inv.Problems) > 0 && inv.Problems[0].Code == code
}

func mapConnectionError(err error, defaultField string) error {
	var inv *kernel.InvalidError
	if !errors.As(err, &inv) || len(inv.Problems) == 0 {
		return err
	}
	p := inv.Problems[0]
	field := cmp.Or(p.Field, defaultField)
	switch p.Code {
	case connection.ProblemAddress, connection.ProblemPlain:
		return invalid("address", settings.ProblemAddress)
	case connection.ProblemUnreachable:
		return invalid(field, settings.ProblemUnreachable)
	case connection.ProblemNotServer, connection.ProblemOtherServer:
		return invalid(field, settings.ProblemNotServer)
	case connection.ProblemRefused:
		return invalid("password", settings.ProblemSignIn)
	case connection.ProblemTaken:
		return invalid("name", settings.ProblemTaken)
	case connection.ProblemPassword:
		return invalid("password", settings.ProblemPassword)
	case connection.ProblemPasswordLong:
		return invalid("password", settings.ProblemPasswordLong)
	case connection.ProblemName:
		return invalid("name", settings.ProblemSignIn)
	case connection.ProblemWay:
		return invalid("", settings.ProblemOtherWay)
	case connection.ProblemBusy:
		return invalid("", settings.ProblemBusy)
	case connection.ProblemSuspended:
		return invalid("", settings.ProblemSuspended)
	case connection.ProblemSignedIn:
		return invalid("", settings.ProblemSignedIn)
	case connection.ProblemNotSaved:
		return invalid("", settings.ProblemNotKept)
	default:
		return err
	}
}

func mapPasswordError(err error) error {
	if errors.Is(err, connection.ErrExpired) {
		return invalid("", settings.ProblemSignInAgain)
	}
	var inv *kernel.InvalidError
	if !errors.As(err, &inv) || len(inv.Problems) == 0 {
		return err
	}
	switch inv.Problems[0].Code {
	case connection.ProblemSilent:
		return invalid("", settings.ProblemSilentPassword)
	case connection.ProblemRefused:
		return invalid("old", settings.ProblemOldPassword)
	case connection.ProblemPassword:
		return invalid("new", settings.ProblemPassword)
	case connection.ProblemPasswordLong:
		return invalid("new", settings.ProblemPasswordLong)
	default:
		return mapConnectionError(err, "")
	}
}

// memDrawer is a fallback in-memory Drawer when Options.Drawer is nil.
type memDrawer struct {
	mu     sync.Mutex
	values map[string]string
}

func (m *memDrawer) Get(name string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.values[name], nil
}

func (m *memDrawer) Set(values map[string]string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for k, v := range values {
		if v == "" {
			delete(m.values, k)
		} else {
			m.values[k] = v
		}
	}
	return nil
}
