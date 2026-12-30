// SPDX-License-Identifier: MIT

// Package update keeps a release of the app on the device, so that it starts without a network, and
// asks before a new version takes its place (#755). cmd/cashflux-web/sw.js does the storing, and
// formal/offline is the model of both. A build that is no release does none of this.
package update

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/app"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/cache"
	"github.com/monstercameron/GoWebFrameWerks/web/pwa"
	"github.com/monstercameron/GoWebFrameWerks/web/realtime"

	"github.com/monstercameron/CashFlux/internal/stopgap"
)

// The names that sw.js uses as well.
const (
	oldPrefix   = "cashflux-" // of the app before this one
	storePrefix = oldPrefix + "web-"
	note        = storePrefix + "note"
	chosenPath  = "/chosen"
	beforePath  = "/before"
	badPath     = "/bad"
	askedPath   = "/asked"
	failedPath  = "/failed"
	wholePath   = "/whole"
)

// servedFor is how long the server may take to say which build it has. This window does not look again
// before that has ended.
const servedFor = 30 * time.Second

// Options are what Updates needs from the app.
type Options struct {
	// Running is the id of this release. A build that is none has "", and then nothing is ever asked or
	// stored.
	Running string
	// Served returns the id of the build that the server has now, and Now the time. A release needs both.
	Served func(ctx context.Context) (string, error)
	Now    func() time.Time
	// Save saves what this window holds, and Unsaved reports whether something is left to save. Without
	// Save nobody is asked to open a new version, because loading the page again would lose everything.
	// It then takes over once all windows are closed.
	Save    func(ctx context.Context) error
	Unsaved func() bool
	// Typing reports that a form holds something that would be lost. Without it the forms of
	// the page that Frame drew last are asked.
	Typing func() bool
	// Reload loads the page again.
	Reload func()
	// Alone runs do while no other window changes which version windows get.
	Alone func(ctx context.Context, do func()) error

	// Answer is how long other windows have to answer, and Patience how long the new version has to take
	// over. Zero means a good time for a browser.
	Answer, Patience time.Duration
}

// Held is why an update did not happen.
type Held string

const (
	// HeldTyping means that a form in this window holds something.
	HeldTyping Held = "typing"
	// HeldElsewhere means that another window has a form open or something to save.
	HeldElsewhere Held = "elsewhere"
	// HeldUnsaved means that this window could not save.
	HeldUnsaved Held = "unsaved"
	// HeldFailed means that the new version did not take over.
	HeldFailed Held = "failed"
)

// Status is what the person sees.
type Status struct {
	Ready bool // a new version can open now
	Busy  bool // it is on its way
	Held  Held // why the last try did not work, or ""
}

// Stored says whether the app starts without a network.
type Stored string

const (
	// StoredYes means that it does.
	StoredYes Stored = "yes"
	// StoredNotYet means that it is being stored, or that nobody has asked for it yet.
	StoredNotYet Stored = "notYet"
	// StoredNoRoom means that the device is too full.
	StoredNoRoom Stored = "noRoom"
	// StoredFailed means that storing did not work. It is tried again.
	StoredFailed Stored = "failed"
	// StoredNever means that this browser cannot do it, or that this build is no release.
	StoredNever Stored = "never"
)

// Updates looks for new versions.
type Updates struct {
	Options
	status *rx.Signal[Status]
	stored *rx.Signal[Stored]

	looking sync.Mutex // one look at a time

	mu     sync.Mutex
	asked  string            // the build whose worker was registered last
	served string            // the build that the server has
	worker *pwa.Registration // nil when this browser has none
	never  bool              // it cannot have one
	looked time.Time
	peers  *realtime.TypedChannel[message]
	busy   func()      // is told that another window is busy
	forms  func() bool // reports that a form on the page holds something
}

// New returns Updates that do nothing before Look.
func New(o Options) *Updates {
	if o.Alone == nil {
		o.Alone = func(_ context.Context, do func()) error { do(); return nil }
	}
	if o.Unsaved == nil {
		o.Unsaved = func() bool { return false }
	}
	if o.Answer == 0 {
		o.Answer = 2 * time.Second
	}
	if o.Patience == 0 {
		o.Patience = 20 * time.Second
	}
	initial := StoredNotYet
	if o.Running == "" {
		initial = StoredNever
	}
	return &Updates{Options: o, status: rx.New(Status{}), stored: rx.New(initial)}
}

// release reports whether this build is one. Another must not store itself.
func (u *Updates) release() bool { return u.Running != "" }

func (u *Updates) isTyping() bool {
	typing := u.Typing
	if typing == nil {
		u.mu.Lock()
		typing = u.forms
		u.mu.Unlock()
	}
	return typing != nil && typing()
}

// Status is how it is going.
func (u *Updates) Status(t *rx.Track) Status { return u.status.Get(t) }

// StoredNow reports whether this version starts without a network, as last checked.
func (u *Updates) StoredNow(t *rx.Track) Stored { return u.stored.Get(t) }

// RefreshStored re-reads whether this version starts without a network and updates StoredNow.
func (u *Updates) RefreshStored(ctx context.Context) {
	u.stored.Set(u.Stored(ctx))
}

// Look asks the server which version it has, and has the browser store it when it is new. Without a
// network it only finds what another window has brought.
func (u *Updates) Look(ctx context.Context) {
	if !u.release() || !u.looking.TryLock() {
		return
	}
	defer u.looking.Unlock()
	u.mu.Lock()
	u.looked = u.Now()
	u.mu.Unlock()
	waits, stop := context.WithTimeout(ctx, servedFor)
	defer stop()
	if build, err := u.Served(waits); err == nil {
		u.store(ctx, build)
	}
	u.refresh(ctx)
}

// LookAgain looks when the last time is a while ago.
func (u *Updates) LookAgain(ctx context.Context, while time.Duration) {
	if !u.release() {
		return
	}
	u.mu.Lock()
	elapsed := u.Now().Sub(u.looked)
	early := !u.looked.IsZero() && elapsed >= 0 && elapsed < while
	u.mu.Unlock()
	if !early {
		u.Look(ctx)
	}
}

func (u *Updates) store(ctx context.Context, build string) {
	u.mu.Lock()
	u.served = build
	again := build == u.asked
	u.mu.Unlock()
	// A device that was full is asked again when the app starts the next time: it is a large download.
	if why, _, _ := read(ctx, note, failedPath); again && why != "other" {
		return
	}
	worker, err := pwa.Register(ctx, stopgap.BasePrefix()+"/sw.js?build="+build)
	u.mu.Lock()
	u.never = errors.Is(err, pwa.ErrUnavailable)
	if err == nil {
		u.asked, u.worker = build, worker
	}
	u.mu.Unlock()
	u.RefreshStored(ctx)
	if err != nil {
		return
	}
	rx.WatchSync(ctx, func(t *rx.Track) {
		if worker.IsUpdateAvailable(t) {
			app.Go(ctx, u.refresh)
		}
	})
}

// refresh finds out whether a new version could open.
func (u *Updates) refresh(ctx context.Context) {
	ready := u.ready(ctx)
	u.change(func(s *Status) { s.Ready = ready })
	u.RefreshStored(ctx)
}

func (u *Updates) change(do func(*Status)) {
	u.mu.Lock()
	now := u.status.Peek()
	do(&now)
	u.mu.Unlock()
	u.status.Set(now)
}

func (u *Updates) ready(ctx context.Context) bool {
	if u.Save == nil {
		return false
	}
	chosen := chosen(ctx)
	if chosen != "" && chosen != storePrefix+u.Running {
		return true // another window has agreed already
	}
	u.mu.Lock()
	build, worker := u.served, u.worker
	u.mu.Unlock()
	bad, _, _ := read(ctx, note, badPath)
	asked, _, _ := read(ctx, note, askedPath)
	switch {
	case build == "" || build == u.Running || bad == storePrefix+build || asked == storePrefix+build:
		return false
	case whole(ctx, storePrefix+build):
		return true
	case worker != nil:
		return worker.IsUpdateAvailable(rx.Untracked()) && isOld(ctx, build)
	}
	return chosen == "" // nothing is stored, so that the page comes from the server
}

// Stored says whether this version starts without a network.
func (u *Updates) Stored(ctx context.Context) Stored {
	if !u.release() {
		return StoredNever
	}
	if whole(ctx, storePrefix+u.Running) {
		return StoredYes
	}
	u.mu.Lock()
	never := u.never
	u.mu.Unlock()
	why, failed, _ := read(ctx, note, failedPath)
	switch {
	case never:
		return StoredNever
	case why == "room":
		return StoredNoRoom
	case failed:
		return StoredFailed
	}
	return StoredNotYet
}

// Update opens the new version, if nothing is lost by that in any window. When it returns, the page is
// being loaded again or Status says what holds it.
func (u *Updates) Update(ctx context.Context) {
	started := false
	u.change(func(s *Status) {
		started = !s.Busy
		s.Busy, s.Held = true, ""
	})
	if !started {
		return
	}
	held := u.update(ctx)
	u.change(func(s *Status) { s.Busy, s.Held = false, held })
	if held == "" && u.Reload != nil {
		u.Reload()
	}
}

func (u *Updates) update(ctx context.Context) Held {
	if u.isTyping() {
		return HeldTyping
	}
	if u.Save == nil || u.Save(ctx) != nil {
		return HeldUnsaved
	}
	if u.othersBusy(ctx) {
		return HeldElsewhere
	}
	if !u.takeOver(ctx) {
		return HeldFailed
	}
	// Something may have been entered in the meantime.
	if u.isTyping() {
		return HeldTyping
	}
	if u.Unsaved() && (u.Save(ctx) != nil || u.Unsaved()) {
		return HeldUnsaved
	}
	return ""
}

// takeOver has windows get the new version from now on, and reports whether they do. The worker that is
// there hands it out as well. The new one is not told to take its place, because a page that is loaded
// at that moment can stay empty (cmd/cashflux-web/sw.js). Only that of the app before this one has to.
func (u *Updates) takeOver(ctx context.Context) bool {
	mine := storePrefix + u.Running
	u.mu.Lock()
	build, worker := u.served, u.worker
	u.mu.Unlock()
	before := chosen(ctx)
	if worker == nil && before == "" {
		return true // the server has it
	}
	// done means that windows get another version, or that the worker of the app before this one is
	// there, which clears the note away. An empty note counts as gone (read may have opened it right
	// after the old worker deleted it), while a cache error never counts as taken over.
	done := func() bool {
		name, present, err := read(ctx, note, chosenPath)
		if err != nil {
			return false
		}
		if !present {
			return before != ""
		}
		return name != mine && strings.HasPrefix(name, storePrefix) && whole(ctx, name)
	}
	if done() {
		return true
	}
	if build != "" && build != u.Running && whole(ctx, storePrefix+build) {
		var err error
		if alone := u.Alone(ctx, func() { err = choose(ctx, mine, storePrefix+build) }); alone != nil || err != nil {
			return false
		}
	} else if build != "" && build != u.Running && worker != nil && worker.IsUpdateAvailable(rx.Untracked()) && isOld(ctx, build) {
		_ = worker.ApplyUpdate(ctx)
	} else {
		return false
	}
	patience := time.After(u.Patience)
	for {
		if done() {
			return true
		}
		select {
		case <-patience:
			return false
		case <-ctx.Done():
			return false
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// ---- The other windows

// message is what windows tell each other: "ask" before an update, and "busy" from one that would lose
// something.
type message string

const (
	ask  message = "ask"
	busy message = "busy"
)

// Listen answers the other windows for as long as ctx lives.
func (u *Updates) Listen(ctx context.Context) {
	if !u.release() {
		return
	}
	peers, err := realtime.OpenTypedChannel(ctx, "cashflux-update",
		func(m message) ([]byte, error) { return []byte(m), nil },
		func(raw []byte) (message, error) { return message(raw), nil })
	if err != nil {
		return // without it a window that is left behind keeps its changes and says so
	}
	u.mu.Lock()
	u.peers = peers
	u.mu.Unlock()
	peers.OnMessage(func(m message) {
		switch m {
		case ask:
			if u.isTyping() || u.Unsaved() {
				_ = peers.Post(busy)
			}
		case busy:
			u.mu.Lock()
			tell := u.busy
			u.mu.Unlock()
			if tell != nil {
				tell()
			}
		}
	})
}

// othersBusy asks the other windows. One that does not answer is taken to have nothing to lose.
func (u *Updates) othersBusy(ctx context.Context) bool {
	answers := make(chan struct{}, 1)
	u.mu.Lock()
	peers := u.peers
	u.busy = func() {
		select {
		case answers <- struct{}{}:
		default:
		}
	}
	u.mu.Unlock()
	if peers == nil || peers.Post(ask) != nil {
		return false
	}
	select {
	case <-answers:
		return true
	case <-time.After(u.Answer):
	case <-ctx.Done():
	}
	return false
}

// ---- The stores

var (
	storeOpsMu sync.RWMutex
	listStores = cache.CacheNames
	openStore  = cache.Open
)

func cacheNames(ctx context.Context) ([]string, error) {
	storeOpsMu.RLock()
	fn := listStores
	storeOpsMu.RUnlock()
	return fn(ctx)
}

func openCache(ctx context.Context, store string) (*cache.Cache, error) {
	storeOpsMu.RLock()
	fn := openStore
	storeOpsMu.RUnlock()
	return fn(ctx, store)
}

// exists reports whether there is such a store. Opening one would make it.
func exists(ctx context.Context, store string) (bool, error) {
	names, err := cacheNames(ctx)
	if err != nil {
		return false, err
	}
	return slices.Contains(names, store), nil
}

// isOld reports whether a build is one of the app before this one. That has no mark for a whole store,
// but its worker waits only with one.
func isOld(ctx context.Context, build string) bool {
	names, err := cacheNames(ctx)
	return err == nil && slices.ContainsFunc(names, func(name string) bool {
		return strings.HasPrefix(name, oldPrefix) && !strings.HasPrefix(name, storePrefix) && strings.HasSuffix(name, "-"+build)
	})
}

func read(ctx context.Context, store, path string) (string, bool, error) {
	found, err := exists(ctx, store)
	if err != nil || !found {
		return "", false, err
	}
	c, err := openCache(ctx, store)
	if err != nil {
		return "", false, err
	}
	entry, ok, err := c.Match(ctx, path)
	if err != nil || !ok {
		return "", false, err
	}
	return string(entry.Body), true, nil
}

func write(ctx context.Context, store, path, text string) error {
	c, err := cache.Open(ctx, store)
	if err != nil {
		return err
	}
	return c.Put(ctx, path, cache.Entry{Status: http.StatusOK, Body: []byte(text)})
}

var errNotChosen = errors.New("update: version cannot take over")

// choose gives windows another store. The one so far stays until the new version has started, as in
// sw.js. When that one never started either, the one before it stays. It refuses a version that could
// not start or already asked the one before, and leaves a store that another window already chose.
func choose(ctx context.Context, mine, store string) error {
	now := chosen(ctx)
	if now != "" && now != mine {
		return nil
	}
	if store == mine || !whole(ctx, store) {
		return errNotChosen
	}
	bad, _, err := read(ctx, note, badPath)
	if err != nil || bad == store {
		return errNotChosen
	}
	asked, _, err := read(ctx, note, askedPath)
	if err != nil || asked == store {
		return errNotChosen
	}
	c, err := cache.Open(ctx, note)
	if err != nil {
		return err
	}
	if _, err := c.Delete(ctx, askedPath); err != nil {
		return err // or the version that asked would come back instead of the one before
	}
	switch before, _, _ := read(ctx, note, beforePath); {
	case before == store:
		if _, err := c.Delete(ctx, beforePath); err != nil {
			return err
		}
	case now != "" && now != store && !whole(ctx, before):
		if err := write(ctx, note, beforePath, now); err != nil {
			return err
		}
	}
	return write(ctx, note, chosenPath, store)
}

func whole(ctx context.Context, store string) bool {
	_, ok, _ := read(ctx, store, wholePath)
	return ok
}

// chosen is the store that windows get, or "" when they get what the server has.
func chosen(ctx context.Context) string {
	name, _, _ := read(ctx, note, chosenPath)
	if !strings.HasPrefix(name, storePrefix) || !whole(ctx, name) {
		return ""
	}
	return name
}
