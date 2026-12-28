// SPDX-License-Identifier: MIT

//go:build js && wasm

// Command cashflux-web is the new interface in the browser. It opens and saves the
// household of this browser, which is that of the current app, and starts with the sample household where
// there is none.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"syscall/js"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/scheduler"

	"github.com/monstercameron/CashFlux/internal/aiservice"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifactstore"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/cryptobox/webbox"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/heaproom"
	"github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/keep/browserdisk"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/lock"
	"github.com/monstercameron/CashFlux/internal/lock/browserlock"
	"github.com/monstercameron/CashFlux/internal/routines"
	"github.com/monstercameron/CashFlux/internal/saved"
	"github.com/monstercameron/CashFlux/internal/serverlink"
	"github.com/monstercameron/CashFlux/internal/signinstore"
	"github.com/monstercameron/CashFlux/internal/version"
	"github.com/monstercameron/CashFlux/internal/websync"
	"github.com/monstercameron/CashFlux/internal/webui"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/gate"
	"github.com/monstercameron/CashFlux/internal/webui/saving"
)

func main() {
	heaproom.Give()
	if err := run(); err != nil {
		os.Stderr.WriteString("cashflux-web: " + err.Error() + "\n")
		os.Exit(1)
	}
	select {}
}

func run() error {
	// A preview that starts empty neither opens nor saves anything. After a device erase, the app
	// still saves new changes but starts empty instead of seeding the sample household again.
	keeps := !startsEmpty()
	seedSample := keeps && !browserdisk.WasErased()
	state, err := appstate.New(os.Stderr, seedSample)
	if err != nil {
		return err
	}
	// Amounts are shown and typed in the decimals of the household that is open.
	state.Store().FollowUnits(func(units currency.Units) { currency.Show(units) })
	if seedSample {
		// Setup, Settings and Help tell a household of one's own from the sample by this.
		if err := state.SetKV("cashflux:sampleActive", "1"); err != nil {
			return err
		}
		if err := addExamples(state); err != nil {
			return err
		}
	}
	commits, words := design.NewCommits(), i18n.DefaultBundle()
	observers := []kernel.Observer{commits}
	// The AI service sends nothing until the person switched AI on in Settings, and then only to the
	// address there.
	service := aiservice.New()
	devices := device.Options{Version: version.Version, Texts: words.ExportJSON, AI: service, Outside: browserdisk.Outside}
	web := webui.Options{Specimen: isPreview, Translate: func(key string, args ...any) string { return words.T(i18n.English, key, args...) }}
	var keeper *keep.Keeper
	start := newStart(nil, nil)
	bg := newStartupWork(nil, nil)
	var passcode *lock.Lock
	var here *device.Device
	var host *apphost.Host
	var own *routines.Routines
	var errands func(context.Context) error
	var files kernel.Files = artifactstore.NewMemoryFiles(state.ClockNow)
	var sealOlder func(context.Context) (bool, error)
	var save func(context.Context) error
	var signIn connection.Tab = connection.NewTab(connection.Ports{})
	var syncer *websync.Sync
	beforeAt := rx.New(time.Time{})
	if keeps {
		browserstore.Init()
		start = newStart(func() settings.SavingStatus { return keeper.Status() }, func() bool { return keeper.Lacks() })
		bg = newStartupWork(start.Ready, afterBrowserPaint)
		observers = append(observers, bg)
		files = nil
		if kept, err := browserdisk.OpenFiles(state.ClockNow); err != nil {
			state.Log().Warn("file storage is unavailable; files cannot be kept on this device", "err", err)
		} else {
			kept.Ready = start.Ready
			files, sealOlder = kept, kept.SealOlder
		}
		offer, switched := rx.New(false), rx.New(false)
		var switchedChecked atomic.Bool
		var place *keep.Place
		checkSwitched := func() {
			ctx := context.Background()
			at, err := place.Before(ctx)
			if err != nil {
				state.Log().WarnContext(ctx, "could not read copy from before the switch", "err", err)
			} else {
				beforeAt.Set(at)
			}
			switched.Set(here.SwitchedDue(ctx, place.FromEarlier(), at))
		}
		place, status := keep.NewPlace(browserdisk.Disk{}, func(raw string) (string, error) { return passcode.Undo(raw) }), rx.New(settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleUnread})
		// Small records read on every kernel check (PINs, active member) or save/sync check stay in
		// memory and are dropped on local writes and cross-tab BroadcastChannel updates.
		browserdisk.Cache(place, "cashflux:member-pins", "cashflux:active-identity", saved.WorkspacesKey, saved.LockKey, "cashflux:device-state")
		tellStatus := func(now settings.SavingStatus) {
			status.Set(now)
			start.Look()
			if now.State == settings.SavingQuiet && switchedChecked.CompareAndSwap(false, true) {
				go checkSwitched()
			}
		}
		keeper = keep.New(place, keep.Options{Tell: tellStatus, Ready: bg.Ready, Log: state.Log(), Again: func(context.Context) { own.Look() }, Saved: func() {
			go func() {
				ctx := context.Background()
				offer.Set(here.LastingDue(ctx))
				if beforeAt.Peek().IsZero() {
					if at, err := place.Before(ctx); err == nil && !at.IsZero() {
						beforeAt.Set(at)
					}
				}
			}()
		}})
		save = keeper.Save
		locked, unsaved := rx.New(false), rx.New(false)
		tellLocked := func(isLocked bool) {
			locked.Set(isLocked)
			if syncer != nil {
				if isLocked {
					syncer.ForgetPasscode()
				} else {
					syncer.NotifyUnlocked()
				}
			}
		}
		passcode = newLock(
			state, place, keeper, []kernel.Observer{commits, lateSyncObserver{&syncer}},
			tellLocked, unsaved.Set,
			func() bool { return syncer != nil && syncer.Syncing() },
			func(ctx context.Context) error {
				if syncer == nil {
					return nil
				}
				return syncer.StopSync(ctx)
			},
		)
		locked.Set(passcode.Locked())
		place.WithKey(passcode)

		origin := pageOrigin()
		var tell func()
		signIn = connection.NewTab(connection.Ports{
			Keeper: signinstore.NewKeeper(),
			Turn:   signinstore.Turn{},
			Backend: serverlink.New(serverlink.Options{
				Caller: serverlink.Wire(serverlink.WithDeviceID(syncDeviceID)),
				Page:   origin,
				Cookie: browserCookie,
				Device: "This browser",
			}),
			Window: serverlink.Windows{Landing: origin + "/signed-in.html"},
			Tell: func() {
				if tell != nil {
					tell()
				}
			},
			Changed: func(connection.State) {
				if syncer != nil {
					go syncer.NotifyAuthChanged() // it asks signIn, which Changed must not do itself
				}
			},
			Clock: time.Now,
			NewID: kernel.NewID,
		})
		tell, _ = signinstore.Tabs(func() {
			if err := signIn.Heard(context.Background()); err != nil {
				state.Log().Warn("could not read updated sign-in", "err", err)
			}
		})

		syncer = newWebSync(websync.Options{
			App:         state,
			Tab:         signIn,
			Drawer:      place,
			Lock:        passcode,
			Cipher:      &webbox.Box{},
			Copies:      copies{&here},
			Household:   lateHousehold{&here},
			Save:        keeper.Save,
			Alone:       keeper.Alone,
			ListenAlone: listenOneWindow,
			CanEdit:     func() bool { return canEditHost(host) },
			AllowUpload: true,
			SameSite:    origin,
			Observers:   []kernel.Observer{commits},
			OnSynced:    func() { own.Look() },
		})

		own = routines.New(routines.Options{
			Saving: keeper, Locked: func() bool { return passcode.Locked() }, Translate: web.Translate, Log: state.Log(),
			Errands:   func(ctx context.Context) error { return errands(ctx) },
			Alone:     browserdisk.OneWindow,
			Copies:    copies{&here},
			Unsynced:  func() (bool, time.Duration) { return syncer.Unsynced() },
			NewDay:    commits.NewDay,
			Raised:    notifyOutside(&here, &passcode, webui.Translated(web.Translate)),
			TendFiles: func(ctx context.Context) (bool, error) { return here.TendFiles(ctx) },
			SealOlder: sealOlder,
		})
		// The page asks about old debts with the same knowledge that the routines correct them with.
		web.Unsynced = func() bool { waits, _ := syncer.Unsynced(); return waits }
		web.Visit, web.Helper = own.Visit, own.Helper
		observers, devices.Drawer = append(observers, keeper, own, syncer), place
		devices.Sync = syncer
		devices.KeepUnsent = syncer.KeepUnsent
		web.Saving = &saving.Options{
			Saving: keeper, Status: status.Get, Reload: browserdisk.Reload,
			Lasting:  askLasting(&here, offer),
			Switched: askSwitched(&here, switched, beforeAt),
		}
		devices.Lasting = browserdisk.Lasting
		devices.Leave = browserdisk.Leave
		devices.Lock, web.Gate = passcode, &gate.Options{
			Gate: passcode, Locked: locked.Get, Unsaved: unsaved.Get, Left: passcode.Left, Stay: passcode.Back,
			CanDeviceUnlock: passcode.CanDeviceUnlock, DeviceUnlock: passcode.UnlockWithDevice,
		}
	}
	devices.Observers, devices.Files = observers, files
	here = device.New(state, devices)
	service.Follow(here) // before anything else is made, so that nothing can ask while no answer says "off"
	web.Copies = here
	hosted := apphost.Options{
		Observers: observers,
		Files:     files,
		Save:      save,
		GiveTurn:  scheduler.Yield,
		Settings:  here,
		Device:    device.NewPeople(devices.Drawer),
		Server:    adminServer(signIn),
		AI:        service,
	}
	if own != nil {
		hosted.Keep = own.Keep
	}
	host, err = apphost.New(state, hosted)
	if err != nil {
		return err
	}
	connectServices(here)
	if keeper != nil {
		ctx := context.Background()
		opened, err := keeper.Open(ctx, here)
		if err != nil {
			state.Log().WarnContext(ctx, "the window saves nothing until the person decides", "err", err)
		}
		bg.SetOpened(opened)
		if syncer != nil {
			if err := syncer.Start(ctx); err != nil {
				state.Log().WarnContext(ctx, "could not start sync", "err", err)
			}
			attachSyncListeners(syncer)
		} else if err := signIn.Start(ctx); err != nil {
			state.Log().WarnContext(ctx, "could not read saved sign-in", "err", err)
		}
		errands = apphost.Automations(state, host).DoErrands
		bg.SetStartRoutines(func() { own.Start(host) })
		attachSaveOpenListeners(bg)
		attachWakeListeners(own.Wake)
		browserdisk.Attach(ctx, keeper)
		browserlock.Attach(ctx, passcode)
	}
	web.Update, web.Before, web.Drawn, web.Shared = newUpdates(keeper), beforeAt.Get, func() {
		go start.Drawn(context.Background())
		bg.Drawn()
	}, newSharedStore(save)
	return webui.New(host, commits, web).Mount("#app")
}

// askSwitched shows the one-time notice after switching from the earlier CashFlux.
func askSwitched(here **device.Device, offer *rx.Signal[bool], beforeAt *rx.Signal[time.Time]) *saving.Switched {
	return &saving.Switched{
		Offer: offer.Get,
		Kept:  func(t *rx.Track) bool { return !beforeAt.Get(t).IsZero() },
		Done: func(ctx context.Context) error {
			if err := (*here).MarkSwitchedSeen(ctx); err != nil {
				return err
			}
			offer.Set(false)
			return nil
		},
	}
}

// askLasting offers to ask the browser to keep the household. offer ends with the answer.
func askLasting(here **device.Device, offer *rx.Signal[bool]) *saving.Lasting {
	return &saving.Lasting{
		Offer: offer.Get,
		Ask: func(ctx context.Context) (settings.Permission, error) {
			defer offer.Set(false)
			return (*here).AskLasting(ctx)
		},
		Later: func(ctx context.Context) error {
			defer offer.Set(false)
			return (*here).LastingLater(ctx)
		},
	}
}

// newLock is the passcode of this browser. tell hears when it is asked for, and tellUnsaved when
// locking kept unsaved changes in this window.
func newLock(state *appstate.App, place *keep.Place, keeper *keep.Keeper, observers []kernel.Observer, tell, tellUnsaved func(bool), syncing func() bool, stopSync func(context.Context) error) *lock.Lock {
	box := &webbox.Box{}
	return lock.New(lock.Options{
		Place: place, Keeper: keeper, Vault: browserlock.Vault{Box: box}, Cipher: box, Tries: browserlock.Tries{},
		Account: func(id string) (string, bool) {
			for _, account := range state.Accounts() {
				if account.ID == id {
					return account.Name, true
				}
			}
			return "", false
		},
		Copy: browserlock.Copy, Syncing: syncing, StopSync: stopSync, Observers: observers,
		Tell: tell, TellUnsaved: tellUnsaved,
		Reload: browserdisk.Reload, NotifyLocked: browserlock.NotifyLocked, DeviceUnlock: browserlock.DeviceUnlock{},
		Now: time.Now, Salt: browserlock.Salt,
	})
}

// copies are those of a device that is made later than what uses them.
type copies struct{ of **device.Device }

func (c copies) KeepCopy(ctx context.Context, why settings.CopyWhy) (settings.Copy, error) {
	return (*c.of).KeepCopy(ctx, why)
}

func (c copies) RemoveCopy(ctx context.Context, copyID string) error {
	return (*c.of).RemoveCopy(ctx, copyID)
}

func (c copies) KeepSyncCopies(ctx context.Context, localJSON, serverJSON []byte) error {
	return (*c.of).KeepSyncCopies(ctx, localJSON, serverJSON)
}

func (c copies) KeepSample(ctx context.Context, sampleJSON []byte) error {
	return (*c.of).KeepSample(ctx, sampleJSON)
}

// lateHousehold forwards ExportForSync and ApplySyncAt to a device created later.
type lateHousehold struct{ of **device.Device }

var (
	_ websync.SyncHousehold = (*device.Device)(nil)
	_ websync.SyncHousehold = lateHousehold{}
)

func (h lateHousehold) ExportForSync(expectedBookID string) ([]byte, error) {
	return (*h.of).ExportForSync(expectedBookID)
}

func (h lateHousehold) ApplySyncAt(ctx context.Context, expectedBookID string, checkWaiting func() bool, apply func(base uint64) (uint64, error)) error {
	return (*h.of).ApplySyncAt(ctx, expectedBookID, checkWaiting, apply)
}

// lateSyncObserver forwards lock observer receipts to a Sync coordinator created later.
type lateSyncObserver struct{ of **websync.Sync }

func (o lateSyncObserver) Committed(ctx context.Context, r kernel.Receipt) {
	if *o.of != nil {
		(*o.of).Committed(ctx, r)
	}
}

// afterBrowserPaint waits for two animation frames (so the first painted heading is already on
// screen) and then starts a browser timer before running fn. Unlike time.AfterFunc started inside
// app.WithOnMount, the wait cannot expire before the initial synchronous WASM render finishes.
func afterBrowserPaint(wait time.Duration, fn func()) {
	win := js.Global()
	if !win.Truthy() || win.Get("requestAnimationFrame").Type() != js.TypeFunction || win.Get("setTimeout").Type() != js.TypeFunction {
		time.AfterFunc(wait, fn)
		return
	}
	ms := max(0, int(wait/time.Millisecond))
	var f1, f2, t js.Func
	t = js.FuncOf(func(js.Value, []js.Value) any {
		t.Release()
		go fn()
		return nil
	})
	f2 = js.FuncOf(func(js.Value, []js.Value) any {
		f2.Release()
		win.Call("setTimeout", t, ms)
		return nil
	})
	f1 = js.FuncOf(func(js.Value, []js.Value) any {
		f1.Release()
		win.Call("requestAnimationFrame", f2)
		return nil
	})
	win.Call("requestAnimationFrame", f1)
}

// attachSaveOpenListeners releases the deferred initial sample save immediately if the tab hides
// or closes during startupSettle so no save waits on a timer during unload.
func attachSaveOpenListeners(bg *startupWork) {
	win := js.Global()
	win.Call("addEventListener", "pagehide", js.FuncOf(func(js.Value, []js.Value) any {
		bg.OpenSave()
		return nil
	}))
	doc := win.Get("document")
	if !doc.Truthy() {
		return
	}
	doc.Call("addEventListener", "visibilitychange", js.FuncOf(func(js.Value, []js.Value) any {
		if vis := doc.Get("visibilityState"); vis.Type() == js.TypeString && vis.String() == "hidden" {
			bg.OpenSave()
		}
		return nil
	}))
}

// attachWakeListeners looks at the clock when somebody comes back to the window. The timers of a hidden window
// and of a computer that slept can be late, and the page would still say yesterday.
func attachWakeListeners(wake func()) {
	win := js.Global()
	hear := js.FuncOf(func(js.Value, []js.Value) any {
		if doc := win.Get("document"); !doc.Truthy() || doc.Get("visibilityState").String() == "visible" {
			go wake() // it can read saved data, which a callback must not wait for
		}
		return nil
	})
	win.Call("addEventListener", "focus", hear)
	win.Call("addEventListener", "pageshow", hear)
	if doc := win.Get("document"); doc.Truthy() {
		doc.Call("addEventListener", "visibilitychange", hear)
	}
}

// attachSyncListeners tells the syncer when the connection or the window comes and goes. Its answers read
// saved data, which the browser cannot hand over while one of its callbacks waits, so they go through
// websync.InOrder: calling them here directly stood the whole app still for 30 seconds.
func attachSyncListeners(syncer *websync.Sync) {
	win := js.Global()
	var row websync.InOrder
	hear := func(on js.Value, event string, do func()) {
		on.Call("addEventListener", event, js.FuncOf(func(js.Value, []js.Value) any {
			do()
			return nil
		}))
	}
	hear(win, "online", func() { row.Do(syncer.NotifyOnline) })
	hear(win, "offline", func() { row.Do(syncer.NotifyOffline) })
	if nav := win.Get("navigator"); nav.Truthy() {
		if online := nav.Get("onLine"); online.Type() == js.TypeBoolean && !online.Bool() {
			row.Do(syncer.NotifyOffline)
		}
	}
	doc := win.Get("document")
	if !doc.Truthy() {
		return
	}
	look := func() {
		if vis := doc.Get("visibilityState"); vis.Type() == js.TypeString && vis.String() == "visible" {
			row.Do(syncer.NotifyVisible)
		} else {
			row.Do(syncer.NotifyHidden)
		}
	}
	hear(doc, "visibilitychange", look)
	look()
}

// listenOneWindow holds a dedicated Web Lock for the sync listener so only one
// window per browser keeps a Watch stream open (HTTP/1.1 allows six connections
// per origin). Unlike browserdisk.OneWindow, it aborts the pending request when
// ctx ends so a hidden or stopped window leaves no goroutine waiting.
func listenOneWindow(ctx context.Context, name string, do func()) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	nav := js.Global().Get("navigator")
	if !nav.Truthy() {
		do()
		return nil
	}
	locks := nav.Get("locks")
	if !locks.Truthy() || locks.Get("request").Type() != js.TypeFunction {
		do()
		return nil
	}
	abortCtor := js.Global().Get("AbortController")
	if !abortCtor.Truthy() {
		return browserdisk.OneWindow(ctx, name, do)
	}
	options := js.Global().Get("Object").New()
	stop := abortCtor.New()
	options.Set("signal", stop.Get("signal"))
	got, over := make(chan js.Value, 1), make(chan error, 1)
	var hold js.Func
	granted := js.FuncOf(func(js.Value, []js.Value) any {
		hold = js.FuncOf(func(_ js.Value, args []js.Value) any {
			got <- args[0]
			return nil
		})
		return js.Global().Get("Promise").New(hold)
	})
	ended := js.FuncOf(func(js.Value, []js.Value) any { over <- nil; return nil })
	failed := js.FuncOf(func(js.Value, []js.Value) any {
		over <- errors.New("sync listener lock unavailable")
		return nil
	})
	release := func() {
		granted.Release()
		ended.Release()
		failed.Release()
		if hold.Truthy() {
			hold.Release()
		}
	}
	locks.Call("request", name, options, granted).Call("then", ended, failed)

	select {
	case done := <-got:
		do()
		done.Invoke()
		<-over
		release()
		return nil
	case err := <-over:
		release()
		return err
	case <-ctx.Done():
		stop.Call("abort")
		select {
		case done := <-got:
			done.Invoke()
			<-over
		case <-over:
		}
		release()
		return ctx.Err()
	}
}

// notifyOutside forwards new alerts to the browser when quiet hours are off, the app is unlocked,
// and alerts outside CashFlux are switched on. When an app lock is set up, content stays neutral.
func notifyOutside(here **device.Device, passcode **lock.Lock, translate func(string, ...any) string) func(context.Context, notifications.Raised) {
	return routines.NotifyOutside(routines.OutsideOptions{
		Outside: func(ctx context.Context) (settings.Permission, error) { return (*here).Outside(ctx) },
		Locked:  func() bool { return *passcode != nil && (*passcode).Locked() },
		Private: func(ctx context.Context) (bool, error) {
			if *passcode == nil {
				return false, nil
			}
			status, err := (*passcode).LockStatus(ctx)
			return err != nil || status.On, err
		},
		Translate: translate,
		Write:     []kernelcopy.Option{kernelcopy.Days(design.DayStored), kernelcopy.Months(design.Month)},
		Send:      func(a routines.OutsideAlert) { browserdisk.Notify(a.Title, a.Body, a.ID) },
	})
}

func pageOrigin() string {
	loc := js.Global().Get("location")
	if !loc.Truthy() {
		return ""
	}
	origin := loc.Get("origin")
	if origin.Type() != js.TypeString {
		return ""
	}
	return origin.String()
}

func browserCookie(name string) string {
	doc := js.Global().Get("document")
	if !doc.Truthy() {
		return ""
	}
	raw := doc.Get("cookie")
	if raw.Type() != js.TypeString {
		return ""
	}
	return cookieValue(raw.String(), name)
}

// syncDeviceID reuses the same stored key as internal/rpcworker so existing
// signed-in devices keep their refresh-token binding across the Wire switch.
const syncDeviceIDKey = "cashflux:sync-device-id"

func syncDeviceID() string {
	if id := strings.TrimSpace(browserstore.GetString(syncDeviceIDKey)); id != "" {
		return id
	}
	id := ""
	crypto := js.Global().Get("crypto")
	if !crypto.IsUndefined() && !crypto.IsNull() {
		func() {
			defer func() { _ = recover() }()
			candidate := crypto.Call("randomUUID")
			if candidate.Type() == js.TypeString {
				id = strings.TrimSpace(candidate.String())
			}
		}()
	}
	if id == "" {
		id = fmt.Sprintf("browser-%d", time.Now().UTC().UnixNano())
	}
	browserstore.Set(syncDeviceIDKey, id)
	return id
}
