// SPDX-License-Identifier: MIT

package keep

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
)

// Household is the open household in the memory of this window. *device.Device is one.
type Household interface {
	// Save writes it to the Place, and returns false when nothing has changed.
	Save(ctx context.Context) (bool, error)
	// Enter shows another state in its place and counts it as saved. Nil is an empty household.
	Enter(ctx context.Context, dataset []byte) error
	// Follow does the same, unless something is not saved: then it returns device.ErrUnsaved. True means
	// that it gave up work of the app's own, which has to be done again.
	Follow(ctx context.Context, dataset []byte) (again bool, err error)
	// Hand gives write the household, which counts as saved when write returns no error.
	Hand(ctx context.Context, write func(dataset []byte) error) error
	// Window returns a copy of it as a file.
	Window(ctx context.Context) (settings.File, error)
}

// ErrUnsaved is what Open and OpenSaved return when changes would be lost that no copy has.
var ErrUnsaved = errors.New("keep: there are changes that no copy has")

// Waits. A save starts when nothing has changed for a moment, and in any case after longest.
// pause clears the closing drawer transition (--fw-duration-slow, 240 ms) and post-commit query
// repaint before single-threaded WASM storage encryption runs.
const (
	pause    = 600 * time.Millisecond
	longest  = 2 * time.Second
	firstTry = 2 * time.Second
	lastTry  = time.Minute
)

// Options are the parts of a Keeper that depend on where it runs.
type Options struct {
	// After runs f later, and never inside the call. Nil means time.AfterFunc.
	After func(wait time.Duration, f func()) (stop func())
	// Now is the time by which the waits are measured. Nil means time.Now.
	Now func() time.Time
	// Tell hears every new Status, one after the other. It must not call the Keeper.
	Tell func(settings.SavingStatus)
	// Again looks what the app has to do by itself, such as booking what is due, and does it. It is
	// called when this window has given up such work because another one saved first. Whoever lets the
	// app work by itself brings it; without one that work waits for the next time.
	Again func(ctx context.Context)
	// Saved hears that changes that commands made are on the device now. It must not call the Keeper.
	Saved func()
	// Ready returns when this window may write, and with an error only when ctx ends before. A version that
	// was just installed writes nothing before its start is noted, so that the one before can still come
	// back. Nil means that it may write at once.
	Ready func(ctx context.Context) error
	Log   *slog.Logger
}

// Keeper saves the household after each change, one save at a time, and lets a window follow what
// another one has saved. It is an observer of the kernel and of the device.
type Keeper struct {
	place *Place
	o     Options

	// turn is held by whoever saves, reads or replaces the household, so that these never overlap.
	turn sync.Mutex
	home Household // under turn, nil before the first Open

	mu      sync.Mutex
	status  settings.SavingStatus
	changes int // of this window since it opened
	saved   int // how many of them are on the device
	copied  int // how many of them the last copy has
	first   time.Time
	stop    func() // the save that waits, or nil
	tries   int    // failed saves in a row
	lacks   bool   // see Lacks
	erased  bool   // the device was erased; nothing more is written
	telling sync.Mutex
}

var (
	_ kernel.Observer = (*Keeper)(nil)
	_ settings.Saving = (*Keeper)(nil)
)

// New returns a Keeper for the household on place. It saves nothing before Open.
func New(place *Place, o Options) *Keeper {
	if o.After == nil {
		o.After = func(wait time.Duration, f func()) func() {
			timer := time.AfterFunc(wait, f)
			return func() { timer.Stop() }
		}
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	place.now, place.begin = o.Now, o.Ready
	return &Keeper{place: place, o: o, status: settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleUnread}}
}

// Open shows in home the household that lies on the device, and saves home from now on. It returns false when there is
// none: then the window keeps what it shows and saves that. When the household cannot be
// opened, saving stays off, nothing can be written, and Status says why. Changes of this window that no
// copy has are not given up for it: then Open returns ErrUnsaved.
//
// When saved changes are missing in it, it is not shown either, and Open returns ErrMissing. The person then
// decides, see OpenRest.
func (k *Keeper) Open(ctx context.Context, home Household) (bool, error) {
	k.turn.Lock()
	defer k.turn.Unlock()
	return k.open(ctx, home, false)
}

// open is Open with turn held. rest says that the person knows what is missing.
func (k *Keeper) open(ctx context.Context, home Household, rest bool) (bool, error) {
	if k.isErased() {
		return false, ErrErased
	}
	k.home = home
	k.mu.Lock()
	k.lacks = false
	k.mu.Unlock()
	seen, err := k.place.Open(ctx)
	if errors.Is(err, ErrErased) {
		k.Stop()
		return false, err
	}
	if err == nil && seen.Dataset != nil && k.holds() {
		return false, fmt.Errorf("keep: open the household: %w", ErrUnsaved)
	}
	if err == nil && seen.unread && !rest {
		k.o.Log.WarnContext(ctx, "a part of the saved household cannot be read", "saves", seen.missing)
		k.set(func() { k.status = k.asks(seen) })
		return false, ErrMissing
	}
	through := k.count()
	if err == nil && seen.Dataset != nil {
		if err = k.home.Enter(ctx, seen.Dataset); err != nil {
			err = fmt.Errorf("%w: %w", errUnusable, err)
		}
	}
	if err != nil {
		k.o.Log.ErrorContext(ctx, "the saved household was not opened", "err", err)
		k.set(func() { k.status = settings.SavingStatus{State: settings.SavingUnopened, Trouble: unopened(err)} })
		return false, err
	}
	k.place.Take(seen)
	k.set(func() {
		k.clean(through)
		k.lacks = seen.lacks
		if seen.Dataset == nil || seen.broken != nil {
			k.plan(0) // what the window shows, if that is anything, or the repair
		}
	})
	return seen.Dataset != nil, nil
}

// Lacks reports whether the household was damaged when Open read it, and something that was saved may be
// missing in what this window shows. It is false after a repair that has everything, and true when nobody
// can tell. With Options.Ready nothing of the damaged household is written over before that returns, so
// another version may still read more of it. Tell hears of Open when this is known already.
func (k *Keeper) Lacks() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.lacks
}

// errUnusable means that the household was read and the window cannot show it.
var errUnusable = errors.New("keep: the household was read and cannot be opened")

func unopened(err error) settings.Trouble {
	for _, known := range []struct {
		err     error
		trouble settings.Trouble
	}{{ErrNewer, settings.TroubleNewer}, {ErrEarlier, settings.TroubleEarlier}, {ErrServer, settings.TroubleServer}, {ErrOwner, settings.TroubleOwner}, {errUnusable, settings.TroubleUnusable}, {ErrPending, settings.TroublePending}, {ErrLocked, settings.TroubleLocked}, {ErrPasscode, settings.TroublePasscode}, {ErrDamaged, settings.TroubleDamaged}} {
		if errors.Is(err, known.err) {
			return known.trouble
		}
	}
	return settings.TroubleUnread
}

// clean is used in set: this window holds what is on the device, and the first through changes are in it.
// What came after them is not saved.
func (k *Keeper) clean(through int) {
	if k.erased {
		return
	}
	if k.stop != nil {
		k.stop()
		k.stop = nil
	}
	k.status, k.saved, k.copied, k.tries = settings.SavingStatus{}, through, through, 0
	if k.changes > through {
		k.plan(pause)
	}
}

// count returns how many changes there were until now. Whoever replaces what this window holds takes it
// before, since a command may come before the new state is noted.
func (k *Keeper) count() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.changes
}

// holds reports whether this window has changes that are neither saved nor in a copy.
func (k *Keeper) holds() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.changes > max(k.saved, k.copied)
}

// StartOver saves what this window shows, now and from now on, although the household on the device is
// damaged. A copy of that stays on the device. Only a person may decide this.
func (k *Keeper) StartOver(ctx context.Context) error {
	k.turn.Lock()
	defer k.turn.Unlock()
	if k.isErased() {
		return ErrErased
	}
	switch status := k.Status(); {
	case status.State != settings.SavingUnopened:
		return nil
	case status.Trouble != settings.TroubleDamaged:
		return ErrClosed
	}
	if err := k.place.await(ctx); err != nil {
		return err
	}
	through := k.count()
	if err := k.home.Hand(ctx, func(dataset []byte) error { return k.place.StartOver(ctx, dataset) }); err != nil {
		return err
	}
	k.set(func() { k.clean(through) })
	return nil
}

// Status says how saving is going.
func (k *Keeper) Status() settings.SavingStatus {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.now()
}

// now completes the status. The caller holds mu.
func (k *Keeper) now() settings.SavingStatus {
	out := k.status
	out.Unsaved, out.Copied = k.changes-k.saved, k.copied >= k.changes
	if out.State == settings.SavingStopped && (out.Trouble == "" || out.Trouble == settings.TroubleGone) {
		out.Unsaved = max(1, out.Unsaved) // this window holds changes, or the last copy of the household
	}
	return out
}

// set changes the state under mu and tells what is new.
func (k *Keeper) set(change func()) {
	k.telling.Lock()
	defer k.telling.Unlock()
	k.mu.Lock()
	before := k.now()
	change()
	after := k.now()
	k.mu.Unlock()
	if before != after && k.o.Tell != nil && (before.State != settings.SavingQuiet || after.State != settings.SavingQuiet) {
		k.o.Tell(after)
	}
}

// Committed implements kernel.Observer.
func (k *Keeper) Committed(_ context.Context, receipt kernel.Receipt) {
	if receipt.Command == device.CommandErase {
		k.Stop()
		return
	}
	if receipt.Command == device.CommandEnter || receipt.Command == device.CommandFollow {
		return // it came from the device
	}
	k.set(func() {
		if k.erased {
			return
		}
		k.changes++
		if k.status.State != settings.SavingQuiet {
			return // a retry is waiting, or the person has to decide
		}
		now := k.o.Now()
		if k.stop == nil {
			k.first = now
		} else {
			k.stop()
		}
		k.plan(max(0, min(pause, longest-now.Sub(k.first))))
	})
}

// plan lets a save start later. The caller holds mu.
func (k *Keeper) plan(wait time.Duration) {
	if k.erased {
		return
	}
	if k.stop != nil {
		k.stop()
	}
	k.stop = k.o.After(wait, func() { _ = k.Save(context.Background()) })
}

// Save saves now what is not saved. While another save runs it waits, and then saves what came after.
// The app also calls it from time to time, for changes that no command has made. Once it has begun it goes
// on to the end: a person who leaves the page that asked for it wants to keep what they did.
func (k *Keeper) Save(ctx context.Context) error {
	if err := k.await(ctx); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	k.turn.Lock()
	defer k.turn.Unlock()
	return k.save(ctx)
}

// Alone saves and then runs do, during which this window neither saves nor follows another one. What
// changes meanwhile is saved afterwards. It is for Place.ChangeLock, and fails with ErrUnsaved when this
// window may not save.
func (k *Keeper) Alone(ctx context.Context, do func() error) error {
	if err := k.await(ctx); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	k.turn.Lock()
	defer k.turn.Unlock()
	if err := k.save(ctx); err != nil {
		return err
	}
	err := do()
	if errors.Is(err, ErrPending) {
		k.set(func() { k.failed(settings.TroublePending) })
	}
	return err
}

// save is Save with turn held.
func (k *Keeper) save(ctx context.Context) error {
	k.mu.Lock()
	erased, state, through := k.erased, k.status.State, k.changes
	if k.stop != nil {
		k.stop()
		k.stop = nil
	}
	k.mu.Unlock()
	if erased {
		return ErrErased
	}
	if state == settings.SavingStopped || state == settings.SavingUnopened {
		return ErrUnsaved
	}
	err := k.place.Settle(ctx)
	if err == nil {
		_, err = k.home.Save(ctx)
	}
	if errors.Is(err, ErrErased) {
		k.Stop()
		return ErrErased
	}
	if errors.Is(err, ErrGone) {
		k.gone()
		return ErrGone
	}
	if err != nil && problem(err) == device.ProblemElsewhere {
		if other, followErr := k.follow(ctx); other || followErr != nil {
			if followErr == nil && k.isErased() {
				return ErrErased
			}
			return followErr
		}
		// Nothing else is there after all. The next save shows whether that is so.
	}
	news := false
	k.set(func() {
		if k.erased {
			return
		}
		if errors.Is(err, ErrNewer) || errors.Is(err, ErrServer) {
			k.halt(unopened(err)) // a change of the passcode that this version must not finish
			return
		}
		if err != nil {
			k.failed(trouble(err))
			return
		}
		// What came while it was saving is not saved: its command has planned the next save.
		news = through > k.saved
		k.saved, k.tries, k.status = max(k.saved, through), 0, settings.SavingStatus{}
		if k.changes > k.saved && k.stop == nil {
			k.plan(pause)
		}
	})
	if k.isErased() {
		return ErrErased
	}
	if news && k.o.Saved != nil {
		k.o.Saved()
	}
	if err != nil {
		k.o.Log.ErrorContext(ctx, "the household is not saved", "err", err)
	}
	return err
}

// failed is used in set.
func (k *Keeper) failed(why settings.Trouble) {
	if k.erased {
		return
	}
	k.status = settings.SavingStatus{State: settings.SavingFails, Trouble: why}
	wait := min(lastTry, firstTry<<min(k.tries, 5))
	k.tries++
	k.plan(wait)
}

// lookLater is used in set: this window could not look at what is saved, and has nothing unsaved. Then nobody
// has to hear of it, but the window must not go on showing what is old. A change that comes meanwhile is
// saved instead, and that looks as well. While CashFlux is locked it does not look: unlocking does.
func (k *Keeper) lookLater(err error) {
	if k.erased || errors.Is(err, ErrLocked) || errors.Is(err, ErrClosed) {
		return
	}
	if k.stop != nil {
		k.stop()
	}
	wait := min(lastTry, firstTry<<min(k.tries, 5))
	k.tries++
	k.stop = k.o.After(wait, func() { _ = k.Elsewhere(context.Background()) })
}

func trouble(err error) settings.Trouble {
	switch problem(err) {
	case settings.ProblemNoRoom:
		return settings.TroubleNoRoom
	case device.ProblemRefused:
		return settings.TroubleRefused
	}
	switch {
	case errors.Is(err, ErrPending):
		return settings.TroublePending
	case errors.Is(err, ErrLocked):
		return settings.TroubleLocked
	}
	return settings.TroubleOther
}

// problem returns the code of the problem that the household gives when it is not saved, or "". The Place
// itself says it with an error.
func problem(err error) string {
	var invalid *kernel.InvalidError
	if errors.As(err, &invalid) && len(invalid.Problems) > 0 {
		return invalid.Problems[0].Code
	}
	switch {
	case errors.Is(err, device.ErrElsewhere):
		return device.ProblemElsewhere
	case errors.Is(err, device.ErrNoRoom):
		return settings.ProblemNoRoom
	case errors.Is(err, device.ErrRefused):
		return device.ProblemRefused
	}
	return ""
}

// Try does now what did not work: it opens the household or saves it.
func (k *Keeper) Try(ctx context.Context) error {
	if k.isErased() {
		return ErrErased
	}
	if k.Status().State != settings.SavingUnopened {
		return k.Save(ctx)
	}
	k.turn.Lock()
	home := k.home
	k.turn.Unlock()
	if home == nil {
		return ErrClosed
	}
	_, err := k.Open(ctx, home)
	return err
}

// Rescue returns a file with everything that the device holds of the household, also of what cannot be
// read. It is not made for opening, but nothing in it is lost.
func (k *Keeper) Rescue(ctx context.Context) (settings.File, error) {
	raw, err := k.place.Rescue(ctx)
	return settings.File{Name: "cashflux-damaged-" + k.o.Now().Format(time.DateOnly) + ".json", Type: "application/json", Data: raw}, err
}

// Elsewhere looks whether another window has saved something. The app calls it when the storage says so
// and when the window comes back into view. Without changes of its own the window follows. Otherwise it
// stops saving, and the person decides. Like Save it does not stop halfway when a page is left, which says
// nothing about the storage.
func (k *Keeper) Elsewhere(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx = context.WithoutCancel(ctx)
	k.turn.Lock()
	defer k.turn.Unlock()
	if k.isErased() {
		return nil
	}
	if state := k.Status().State; state == settings.SavingStopped || state == settings.SavingUnopened {
		return nil
	}
	_, err := k.follow(ctx)
	return err
}

// follow reports whether another window has saved something. It is called with turn held.
func (k *Keeper) follow(ctx context.Context) (bool, error) {
	seen, other, err := k.place.Look(ctx)
	if errors.Is(err, ErrErased) {
		k.Stop()
		return true, nil
	}
	if errors.Is(err, ErrGone) {
		k.o.Log.WarnContext(ctx, "what was saved on the device is gone")
		k.gone()
		return true, ErrGone
	}
	if err == nil && !other {
		k.set(func() { k.tries = 0 })
		return false, nil
	}
	if err == nil && seen.unread {
		// This window can have more than what is left there, so it keeps what it shows until the person decides.
		k.set(func() { k.halt("") })
		return true, ErrUnsaved
	}
	again, through := false, k.count()
	if err == nil {
		again, err = k.home.Follow(ctx, seen.Dataset)
	}
	switch {
	case errors.Is(err, device.ErrUnsaved):
		k.set(func() { k.halt("") })
		return true, ErrUnsaved
	case errors.Is(err, ErrNewer), errors.Is(err, ErrServer), errors.Is(err, ErrEarlier):
		// Trying again would not help: this version can not save the household any more.
		k.o.Log.WarnContext(ctx, "this window stops saving", "err", err)
		k.set(func() { k.halt(unopened(err)) })
		return true, err
	case err != nil:
		k.o.Log.ErrorContext(ctx, "what the other window saved was not read", "err", err)
		k.set(func() {
			if k.changes == k.saved {
				k.lookLater(err)
				return
			}
			k.failed(settings.TroubleUnread)
		})
		return other, err
	}
	k.place.Take(seen)
	k.set(func() { k.clean(through) })
	if again && k.o.Again != nil {
		k.o.After(0, func() { k.o.Again(context.WithoutCancel(ctx)) })
	}
	return true, nil
}

// halt is used in set: this window saves nothing until the person has decided.
func (k *Keeper) halt(why settings.Trouble) {
	if k.erased {
		return
	}
	if k.stop != nil {
		k.stop()
		k.stop = nil
	}
	k.status = settings.SavingStatus{State: settings.SavingStopped, Trouble: why}
}

// Copy returns a file with the household as this window holds it. Call Copied when the person has it.
func (k *Keeper) Copy(ctx context.Context) (settings.File, int, error) {
	through := k.count()
	file, err := k.home.Window(ctx)
	return file, through, err
}

// Copied notes that the person has the file that Copy returned together with through.
func (k *Keeper) Copied(through int) {
	k.set(func() { k.copied = max(k.copied, through) })
}

// OpenSaved shows what is on the device in place of this window's household, and saves again. Changes
// that no copy has are only given up when the person is sure; without that it returns ErrUnsaved.
func (k *Keeper) OpenSaved(ctx context.Context, sure bool) error {
	k.turn.Lock()
	defer k.turn.Unlock()
	if k.isErased() {
		return ErrErased
	}
	status := k.Status()
	if status.State != settings.SavingStopped {
		return nil
	}
	if !status.Copied && !sure {
		return ErrUnsaved
	}
	seen, err := k.place.Read(ctx)
	if err != nil {
		return err
	}
	if seen.unread {
		k.set(func() { k.status = k.asks(seen) })
		return nil
	}
	through := k.count()
	if err := k.home.Enter(ctx, seen.Dataset); err != nil {
		return err
	}
	k.place.Take(seen)
	k.set(func() { k.clean(through) })
	return nil
}
