// SPDX-License-Identifier: MIT

// Package routines starts what the app does by itself: it books what is due, carries out the
// workflows whose time has come, does the monthly transfers and the covers that repeat, reminds of documents
// that run out, looks for alerts, clears up the history and lets the helpers of the assistant ask.
//
// It only decides when to look. The kernel decides what is due, so looking twice, in two windows or after a
// crash does nothing twice.
package routines

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// Waits.
const (
	// settle lets several changes be answered at once, and nothing runs inside a change.
	settle = time.Second
	// between is how often it looks whether a new day has begun and tries what could not run. A timer that
	// is set to midnight would come late on a computer that slept.
	between = time.Minute
)

// commandCheck is the name of the command that looks for alerts. It needs no answer.
const commandCheck = "notifications.check"

// Saving is the part of keep.Keeper that is needed here.
type Saving interface {
	Status() settings.SavingStatus
	// Elsewhere takes over what another window has saved.
	Elsewhere(ctx context.Context) error
	// Save returns when everything is on the device, and an error when this window may not save.
	Save(ctx context.Context) error
}

// Options are the parts that depend on where it runs.
type Options struct {
	Saving Saving
	// Locked says that the app asks for its passcode. Nil means that it never does.
	Locked func() bool
	// Translate looks up the app's texts.
	Translate func(key string, args ...any) string
	// Errands does the work that workflows have left for other parts of the app. Nil means that there is none.
	Errands func(ctx context.Context) error
	// Alone runs do while no other window runs one of the same name, and does not run it when it returns an
	// error. Nil means that there is one window.
	Alone func(ctx context.Context, name string, do func()) error
	// Copies keeps the household as it was before debts are corrected. Without it none are.
	Copies Copies
	// TendFiles moves the contents of files that a restore left in the records to where files are kept, and
	// notes which files are on this device. It says whether the household has to be saved. Nil means that
	// neither is done.
	TendFiles func(ctx context.Context) (bool, error)
	// SealOlder stores one file of an early version anew, and says whether there are more. It changes
	// nothing in the household, so nothing has to be saved. Nil means that there are none.
	SealOlder func(ctx context.Context) (more bool, err error)
	// Unsynced says whether other devices can have sent something that is not here yet, and how long to wait
	// for it. Whoever sets it calls Look when everything has come in, also when that changed nothing. Nil means
	// that there is no sync.
	Unsynced func() (yes bool, wait time.Duration)
	// NewDay is called when a new day has begun, once the app's own work of that day is done or has to wait, so
	// that the pages are worked out again once and not after every step. It is also called when the app starts
	// and when Wake finds the same day; whoever listens compares. It may be nil.
	NewDay func()
	// Raised hears of new alerts once they are saved. It may be nil.
	Raised func(ctx context.Context, raised notifications.Raised)
	// After runs f later, and never inside the call. Nil means time.AfterFunc.
	After func(wait time.Duration, f func())
	Log   *slog.Logger
}

// Routines is an observer of the kernel and of the device. It does nothing before Start.
type Routines struct {
	o Options
	// turn is held by whoever is at work.
	turn sync.Mutex
	// stuck are the debts that could not be corrected. It belongs to whoever has the turn.
	stuck map[string]bool
	// unsynced and wait are what Options.Unsynced said when this turn began.
	unsynced bool
	wait     time.Duration

	mu          sync.Mutex
	host        *apphost.Host
	wanted      wanted
	planned     bool
	planGen     uint64
	waiting     bool      // there is a timer for what waits for sync
	waitsUntil  time.Time // when the app's own work no longer waits for sync, zero while it does not wait
	day         string    // on which it last looked for everything
	told        string    // the day that NewDay was last called for
	turning     string    // the day that NewDay is to be called for once the work is done
	turned      time.Time // when that was noticed
	cleared     string    // the day on which the history was last cleared up
	filesTidied string    // the day on which unused stored files were last tidied up
	asking      bool
	asked       time.Time // when the helpers were last let do what is due
}

// wanted is what has to be looked at.
type wanted struct {
	alerts bool
	files  bool // where the contents of files are
	older  bool // whether there are more files of an early version
	all    bool // everything else as well
}

func (w wanted) and(more wanted) wanted {
	return wanted{alerts: w.alerts || more.alerts, files: w.files || more.files, older: w.older || more.older, all: w.all || more.all}
}

var _ kernel.Observer = (*Routines)(nil)

// New returns Routines that wait for Start.
func New(o Options) *Routines {
	if o.Locked == nil {
		o.Locked = func() bool { return false }
	}
	if o.Errands == nil {
		o.Errands = func(context.Context) error { return nil }
	}
	if o.Alone == nil {
		o.Alone = func(_ context.Context, _ string, do func()) error { do(); return nil }
	}
	if o.Unsynced == nil {
		o.Unsynced = func() (bool, time.Duration) { return false, 0 }
	}
	if o.NewDay == nil {
		o.NewDay = func() {}
	}
	if o.After == nil {
		o.After = func(wait time.Duration, f func()) { time.AfterFunc(wait, f) }
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Routines{o: o, stuck: map[string]bool{}}
}

// Start works on host from now on. While the household is locked, not opened or not saved, everything waits.
func (r *Routines) Start(host *apphost.Host) {
	r.mu.Lock()
	r.host = host
	r.told = r.today()
	r.mu.Unlock()
	r.o.NewDay() // the pages may have been opened before midnight
	r.Look()
	r.lookAtHelpers()
	r.watch()
}

// Visit runs do under the same one-window lock as the app's own work, starting from what is on the device
// and saving its changes before releasing the lock.
func (r *Routines) Visit(ctx context.Context, do func(context.Context) (kernel.Receipt, error)) (kernel.Receipt, error) {
	return r.alone(ctx, aloneWork, true, do)
}

// Helper runs do under the same one-window lock as the assistant's helpers, starting from what is on the
// device and saving its changes before releasing the lock.
func (r *Routines) Helper(ctx context.Context, do func(context.Context) (kernel.Receipt, error)) (kernel.Receipt, error) {
	return r.alone(ctx, aloneHelpers, false, do)
}

func (r *Routines) alone(ctx context.Context, name string, holdTurn bool, do func(context.Context) (kernel.Receipt, error)) (kernel.Receipt, error) {
	if holdTurn {
		r.turn.Lock()
		defer r.turn.Unlock()
	} else if !r.idle() {
		return kernel.Receipt{}, errWaits
	}
	if !r.free() {
		return kernel.Receipt{}, errWaits
	}
	var receipt kernel.Receipt
	var doErr error
	err := r.o.Alone(ctx, name, func() {
		if err := r.o.Saving.Elsewhere(ctx); err != nil {
			doErr = err
			return
		}
		if err := r.o.Saving.Save(ctx); err != nil {
			doErr = err
			return
		}
		if !r.free() {
			doErr = errWaits
			return
		}
		receipt, doErr = do(ctx)
		if saveErr := r.o.Saving.Save(ctx); doErr == nil {
			doErr = saveErr
		}
	})
	if err != nil {
		return kernel.Receipt{}, err
	}
	return receipt, doErr
}

// Look looks soon for everything that is due.
func (r *Routines) Look() { r.want(wanted{alerts: true, all: true}) }

// Committed implements kernel.Observer. Records that came from elsewhere, another household and another
// person can all mean that something is due. Viewing or settling alerts never changes alert inputs.
// Undo, Redo, and whole-household kernel commands cancel pending follow-up work. An Undo and a Redo only have the
// alerts looked for: a bill whose payment is taken back is late again, and alerts are no part of the books.
func (r *Routines) Committed(_ context.Context, receipt kernel.Receipt) {
	if !receipt.MayFollowUp() {
		if receipt.Reverses || !strings.HasPrefix(receipt.Command, "device.") {
			r.clearPending()
			if !receipt.Whole && !strings.HasPrefix(receipt.Command, "notifications.") {
				r.want(wanted{alerts: true})
			}
			return
		}
	}
	switch receipt.Command {
	case commandCheck,
		"notifications.visit", "notifications.set-read", "notifications.snooze", "notifications.wake",
		"notifications.dismiss", "notifications.dismiss-all", "notifications.restore", "notifications.clear-history":
		return
	}
	files := slices.ContainsFunc(receipt.Changes, func(c kernel.Change) bool { return c.Table == kernel.Artifacts.Table() })
	r.want(wanted{alerts: true, files: files, all: receipt.Whole || !receipt.Changed()})
}

func (r *Routines) want(w wanted) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.wanted = r.wanted.and(w)
	if r.host == nil || r.planned {
		return
	}
	r.planned = true
	gen := r.planGen
	r.o.After(settle, func() { r.runPlanned(gen) })
}

func (r *Routines) clearPending() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.wanted = wanted{}
	r.planned = false
	r.planGen++
}

func (r *Routines) runPlanned(gen uint64) {
	r.mu.Lock()
	if r.planGen != gen {
		r.mu.Unlock()
		return
	}
	r.planned = false
	r.mu.Unlock()
	r.run()
}

// watch notices a new day and tries again what could not run.
func (r *Routines) watch() {
	r.o.After(between, func() {
		r.notice()
		r.watch()
	})
}

// Wake looks at the clock at once, for when somebody comes back to the window or the computer slept: the next
// look of watch can be a minute away then.
func (r *Routines) Wake() {
	r.mu.Lock()
	begun := r.host != nil && r.told != r.today() && r.turning != r.today()
	r.mu.Unlock()
	if begun {
		r.notice()
	}
}

// notice does what is waiting, and everything when a new day has begun.
func (r *Routines) notice() {
	r.mu.Lock()
	host := r.host
	today := r.today()
	filesPending := host != nil && r.filesTidied != today
	waits := r.wanted != wanted{} || r.cleared != today
	fresh := r.day != today
	// The pages hear of the day when its work has ended, but no later than a look afterwards, whatever that
	// work waits for.
	now := r.host.Kernel.Now()
	if r.told != today && r.turning != today {
		r.turning, r.turned = today, now
	}
	tell := r.turning == today && (!fresh || now.Sub(r.turned) >= between)
	r.mu.Unlock()
	if tell {
		r.tellDay()
	}
	if !waits && filesPending && host.Kernel.Files() != nil && host.Kernel.Allows(kernel.Automatic) {
		waits = true
	}
	switch {
	case fresh:
		r.Look()
	case waits:
		r.run()
	}
	r.lookAtHelpers()
}

// tellDay tells whoever shows something that a new day has begun, once for each.
func (r *Routines) tellDay() {
	r.mu.Lock()
	turning := r.turning != ""
	if turning {
		r.told, r.turning = r.turning, ""
	}
	r.mu.Unlock()
	if turning {
		r.o.NewDay()
	}
}

func (r *Routines) today() string { return r.host.Kernel.Now().Format(time.DateOnly) }

// run does what is wanted, if this window may. Otherwise it stays wanted.
func (r *Routines) run() {
	defer r.tellDay()
	r.turn.Lock()
	defer r.turn.Unlock()
	r.mu.Lock()
	r.planned = false
	r.mu.Unlock()
	if !r.free() {
		return
	}
	ctx := context.Background()
	if err := r.o.Alone(ctx, aloneWork, func() { r.work(ctx) }); err != nil {
		r.o.Log.WarnContext(ctx, "the app's own work waits", "err", err)
	}
}

func (r *Routines) free() bool {
	return !r.o.Locked() && r.o.Saving.Status().State == settings.SavingQuiet
}

// work starts from what is on the device and ends when its own changes are there, so that another window
// begins with them.
func (r *Routines) work(ctx context.Context) {
	if r.o.Saving.Elsewhere(ctx) != nil || r.o.Saving.Save(ctx) != nil || !r.free() {
		return
	}
	now, tidy, tidyFiles, today := r.take()
	may := r.host.Kernel.Allows(kernel.Automatic)
	if now.all && may {
		if left := r.waits(); left > 0 {
			r.putBack(now)
			r.lookAfter(left)
			return
		}
		r.everything(ctx)
	}
	if tidy && may {
		if unsynced, wait := r.o.Unsynced(); unsynced {
			// Do not prune history while unsent changes, an open conflict, or an unfinished
			// opening sync exist; retry once sync catches up.
			r.mu.Lock()
			r.cleared = ""
			r.mu.Unlock()
			if wait > 0 {
				r.lookAfter(wait)
			}
		} else if _, err := r.host.Kernel.TrimHistory(ctx); err != nil {
			r.o.Log.WarnContext(ctx, "the history was not cleared up", "err", err)
		}
	}
	var raised notifications.Raised
	if now.alerts {
		var err error
		if raised, err = r.host.Notifications.Check(ctx); err != nil {
			r.o.Log.WarnContext(ctx, "the alerts were not checked", "err", err)
		}
	}
	// Nobody is told of something that is not saved. The Keeper tries again by itself.
	saved := r.o.Saving.Save(ctx) == nil
	if saved && len(raised.New) > 0 && r.o.Raised != nil {
		r.o.Raised(ctx, raised)
	}
	if saved && (now.all || now.files) && may && r.free() {
		r.tendFiles(ctx)
	}
	// Delete unused file contents only after every change (including TrimHistory) is saved to disk.
	if saved && tidyFiles && may && r.free() {
		r.tidyFiles(ctx, today)
	}
	if saved && (now.all || now.older) && r.free() {
		r.sealOlder(ctx)
	}
}

// putBack leaves everything wanted that take has returned, because it has to wait. The alerts wait as well: they would
// warn of a bill that is booked a moment later. So do the helpers of the assistant, see idle.
func (r *Routines) putBack(w wanted) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.wanted, r.day = r.wanted.and(w), ""
}

// take returns what is wanted and whether the history and unused stored files are to be cleared up.
// Both come once a day, and not together with everything else, which is when the app opens.
func (r *Routines) take() (now wanted, tidy, tidyFiles bool, today string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	today = r.today()
	now, r.wanted = r.wanted, wanted{}
	hasFiles := r.host != nil && r.host.Kernel.Files() != nil
	if now.all {
		r.day = today
	} else if r.day == today && now != (wanted{older: true}) {
		if r.cleared != today {
			r.cleared, tidy = today, true
		}
		if hasFiles && r.filesTidied != today {
			tidyFiles = true
		}
	}
	return now, tidy, tidyFiles, today
}
