// SPDX-License-Identifier: MIT

package websync_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/backoff"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/websync"
)

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	nextID int
	timers []*fakeTimer
}

type fakeTimer struct {
	id      int
	fireAt  time.Time
	wait    time.Duration
	fn      func()
	stopped bool
	fired   bool
}

func newFakeClock(start time.Time) *fakeClock {
	return &fakeClock{now: start}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) After(wait time.Duration, fn func()) func() {
	c.mu.Lock()
	c.nextID++
	tm := &fakeTimer{id: c.nextID, fireAt: c.now.Add(wait), wait: wait, fn: fn}
	c.timers = append(c.timers, tm)
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		tm.stopped = true
		c.mu.Unlock()
	}
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	target := c.now.Add(d)
	for {
		var due *fakeTimer
		dueIdx := -1
		for i, tm := range c.timers {
			if tm.stopped || tm.fired || tm.fireAt.After(target) {
				continue
			}
			if due == nil || tm.fireAt.Before(due.fireAt) || (tm.fireAt.Equal(due.fireAt) && tm.id < due.id) {
				due = tm
				dueIdx = i
			}
		}
		if due == nil {
			c.now = target
			c.mu.Unlock()
			return
		}
		c.now = due.fireAt
		due.fired = true
		c.timers = slices.Delete(c.timers, dueIdx, dueIdx+1)
		fn := due.fn
		c.mu.Unlock()
		fn()
		c.mu.Lock()
	}
}

func (c *fakeClock) PendingWaits() []time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []time.Duration
	for _, tm := range c.timers {
		if !tm.stopped && !tm.fired {
			out = append(out, tm.wait)
		}
	}
	return out
}

type fakeWatchStream struct {
	events chan fakeStreamMsg
	closed atomic.Bool
	closeC chan struct{}
	once   sync.Once
}

type fakeStreamMsg struct {
	ev  backendrpc.WatchEvent
	err error
}

func newFakeWatchStream() *fakeWatchStream {
	return &fakeWatchStream{
		events: make(chan fakeStreamMsg, 8),
		closeC: make(chan struct{}),
	}
}

func (s *fakeWatchStream) Next(out any) error {
	select {
	case msg := <-s.events:
		if msg.err != nil {
			return msg.err
		}
		if out != nil {
			raw, _ := json.Marshal(msg.ev)
			return json.Unmarshal(raw, out)
		}
		return nil
	case <-s.closeC:
		return context.Canceled
	}
}

func (s *fakeWatchStream) Close() error {
	s.closed.Store(true)
	s.once.Do(func() { close(s.closeC) })
	return nil
}

func (s *fakeWatchStream) Send(ev backendrpc.WatchEvent) {
	s.events <- fakeStreamMsg{ev: ev}
}

func (s *fakeWatchStream) Fail(err error) {
	s.events <- fakeStreamMsg{err: err}
}

type listenTestTab struct {
	*unitTab
	mu           sync.Mutex
	checkCalls   int
	checkFn      func(context.Context) (connection.State, error)
	listCalls    atomic.Int32
	onListChange func()
}

func (t *listenTestTab) Check(ctx context.Context) (connection.State, error) {
	t.mu.Lock()
	t.checkCalls++
	fn := t.checkFn
	t.mu.Unlock()
	if fn != nil {
		return fn(ctx)
	}
	return t.Now(), nil
}

func (t *listenTestTab) Checks() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.checkCalls
}

func (t *listenTestTab) SetState(st connection.State, who connection.Who) {
	t.unitTab.mu.Lock()
	t.unitTab.state = st
	t.unitTab.who = who
	t.unitTab.mu.Unlock()
}

func (t *listenTestTab) Send(ctx context.Context, who connection.Who, req connection.Request) (connection.Answer, error) {
	if req.Path == backendrpc.MethodBlobSyncListChanges {
		t.listCalls.Add(1)
		if t.onListChange != nil {
			t.onListChange()
		}
	}
	return t.unitTab.Send(ctx, who, req)
}

type listenRig struct {
	t          *testing.T
	srv        *unitServer
	tab        *listenTestTab
	app        *appstate.App
	drawer     *memTestDrawer
	clock      *fakeClock
	logBuf     *bytes.Buffer
	syncer     *websync.Sync
	openMu     sync.Mutex
	openReqs   []backendrpc.WatchRequest
	openCh     chan *fakeWatchStream
	openFn     func(ctx context.Context, who connection.Who, method string, in any) (websync.EventStream, error)
	openCount  atomic.Int32
	activeOpen atomic.Int32
}

type memTestDrawer struct {
	mu     sync.Mutex
	values map[string]string
}

func newMemTestDrawer() *memTestDrawer {
	return &memTestDrawer{values: map[string]string{
		"cashflux:workspaces": `{"workspaces":[{"id":"default","name":"Secret Family Name"}],"activeId":"default"}`,
	}}
}

func (d *memTestDrawer) Get(name string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.values[name], nil
}

func (d *memTestDrawer) Set(values map[string]string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for k, v := range values {
		if v == "" {
			delete(d.values, k)
		} else {
			d.values[k] = v
		}
	}
	return nil
}

func newListenRig(t *testing.T, opts ...func(*websync.Options)) *listenRig {
	t.Helper()
	srv := newUnitServer()
	return newListenRigOnServer(t, srv, newMemTestDrawer(), "ana", opts...)
}

func newListenRigOnServer(t *testing.T, srv *unitServer, drawer *memTestDrawer, user string, opts ...func(*websync.Options)) *listenRig {
	t.Helper()
	app, err := newTestApp(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Store().Close() })
	ut := newUnitTab(srv)
	tab := &listenTestTab{unitTab: ut}
	clk := newFakeClock(time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC))
	var logMu sync.Mutex
	var rawBuf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&lockedWriter{mu: &logMu, buf: &rawBuf}, &slog.HandlerOptions{Level: slog.LevelDebug}))

	rig := &listenRig{
		t:      t,
		srv:    srv,
		tab:    tab,
		app:    app,
		drawer: drawer,
		clock:  clk,
		logBuf: &rawBuf,
		openCh: make(chan *fakeWatchStream, 16),
	}

	wo := websync.Options{
		App:          app,
		Tab:          tab,
		Drawer:       drawer,
		Lock:         &unitLock{on: true, passcode: "secret-pass"},
		Cipher:       unitCipher{},
		Copies:       &unitCopies{},
		AllowUpload:  true,
		DeviceID:     "dev-1",
		PollInterval: 10 * time.Minute,
		Now:          clk.Now,
		After:        func(time.Duration, func()) {},
		ListenAfter:  clk.After,
		Random:       func() float64 { return 0.5 }, // neutral jitter = 1.0x
		Log:          log,
		OpenStream: func(ctx context.Context, who connection.Who, method string, in any) (websync.EventStream, error) {
			rig.openCount.Add(1)
			rig.activeOpen.Add(1)
			if req, ok := in.(backendrpc.WatchRequest); ok {
				rig.openMu.Lock()
				rig.openReqs = append(rig.openReqs, req)
				rig.openMu.Unlock()
			}
			rig.openMu.Lock()
			fn := rig.openFn
			rig.openMu.Unlock()
			if fn != nil {
				st, err := fn(ctx, who, method, in)
				if err != nil {
					rig.activeOpen.Add(-1)
					return nil, err
				}
				return &trackingStream{inner: st, rig: rig}, nil
			}
			fs := newFakeWatchStream()
			rig.openCh <- fs
			return &trackingStream{inner: fs, rig: rig}, nil
		},
	}
	for _, fn := range opts {
		fn(&wo)
	}
	rig.syncer = websync.New(wo)
	t.Cleanup(rig.syncer.Close)

	ctx := t.Context()
	if err := rig.syncer.FindServer(ctx, "https://sync.example"); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.SignIn(ctx, settings.SignInDraft{Name: user, Password: "long-enough-password"}); err != nil {
		t.Fatal(err)
	}
	if err := rig.syncer.Unlock(ctx, "secret-pass"); err != nil {
		t.Fatal(err)
	}
	return rig
}

type lockedWriter struct {
	mu  *sync.Mutex
	buf *bytes.Buffer
}

func (w *lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.Write(p)
}

type trackingStream struct {
	inner websync.EventStream
	rig   *listenRig
	once  sync.Once
}

func (s *trackingStream) Next(out any) error { return s.inner.Next(out) }
func (s *trackingStream) Close() error {
	s.once.Do(func() { s.rig.activeOpen.Add(-1) })
	return s.inner.Close()
}

func waitStream(t *testing.T, ch <-chan *fakeWatchStream) *fakeWatchStream {
	t.Helper()
	select {
	case st := <-ch:
		return st
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Watch stream open")
		return nil
	}
}

func waitNoStream(t *testing.T, ch <-chan *fakeWatchStream) {
	t.Helper()
	select {
	case <-ch:
		t.Fatal("unexpected Watch stream opened")
	case <-time.After(50 * time.Millisecond):
	}
}

func waitFor(t *testing.T, msg string, fn func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		runtime.Gosched()
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", msg)
}

func startRig(t *testing.T, r *listenRig, wsID string) *fakeWatchStream {
	t.Helper()
	if err := r.syncer.StartSync(t.Context(), wsID); err != nil {
		t.Fatalf("StartSync: %v", err)
	}
	return waitStream(t, r.openCh)
}

func TestListenReconnectBackoffJitterAndHealthyReset(t *testing.T) {
	const rnd = 0.25 // mult = 1 + 0.3*(2*0.25-1) = 0.85
	rig := newListenRig(t, func(o *websync.Options) {
		o.Random = func() float64 { return rnd }
	})
	st := startRig(t, rig, "")

	wantDelays := []time.Duration{
		backoff.Jitter(1*time.Second, 0.3, rnd),
		backoff.Jitter(2*time.Second, 0.3, rnd),
		backoff.Jitter(4*time.Second, 0.3, rnd),
		backoff.Jitter(8*time.Second, 0.3, rnd),
		backoff.Jitter(16*time.Second, 0.3, rnd),
		backoff.Jitter(32*time.Second, 0.3, rnd),
		backoff.Jitter(60*time.Second, 0.3, rnd),
		backoff.Jitter(60*time.Second, 0.3, rnd),
	}
	for i, want := range wantDelays {
		st.Fail(io.EOF)
		waitFor(t, "backoff timer scheduled", func() bool {
			return slices.Contains(rig.clock.PendingWaits(), want)
		})
		rig.clock.Advance(want - time.Millisecond)
		if rig.openCount.Load() != int32(i+1) {
			t.Fatalf("attempt %d reconnected before backoff elapsed", i)
		}
		rig.clock.Advance(time.Millisecond)
		st = waitStream(t, rig.openCh)
	}

	// Keep the connection open for 30s -> next failure resets back to base delay (1s * jitter).
	rig.clock.Advance(30 * time.Second)
	st.Fail(io.EOF)
	waitFor(t, "reset backoff timer scheduled", func() bool {
		return slices.Contains(rig.clock.PendingWaits(), wantDelays[0])
	})
}

func TestListenTokenRefreshAndExpiryStop(t *testing.T) {
	rig := newListenRig(t)
	st := startRig(t, rig, "")

	// First Unauthenticated mid-stream triggers Tab.Check and reconnects immediately (no backoff wait).
	st.Fail(&rpcprotocol.Error{Code: "Unauthenticated", Message: "token expired"})
	st2 := waitStream(t, rig.openCh)
	if rig.tab.Checks() != 1 {
		t.Fatalf("Tab.Check calls = %d, want 1", rig.tab.Checks())
	}

	// Second Unauthenticated without healthy period backs off instead of spinning.
	st2.Fail(&rpcprotocol.Error{Code: "Unauthenticated", Message: "still expired"})
	waitFor(t, "auth backoff timer", func() bool {
		return slices.Contains(rig.clock.PendingWaits(), time.Second)
	})
	if rig.tab.Checks() != 2 {
		t.Fatalf("Tab.Check calls = %d, want 2", rig.tab.Checks())
	}

	// When Check reports Unreachable with nil error (e.g. another goroutine refreshed the token
	// while a concurrent call hit a transient network glitch), the listener must back off and
	// retry rather than stopping permanently.
	rig.tab.mu.Lock()
	rig.tab.checkFn = func(context.Context) (connection.State, error) {
		unreach := rig.tab.Now()
		unreach.Kind = connection.Unreachable
		rig.tab.SetState(unreach, rig.tab.Who())
		return unreach, nil
	}
	rig.tab.mu.Unlock()

	rig.clock.Advance(time.Second)
	stUnreach := waitStream(t, rig.openCh)
	stUnreach.Fail(&rpcprotocol.Error{Code: "Unauthenticated", Message: "token expired during glitch"})
	waitFor(t, "backoff timer after Unreachable Check", func() bool {
		return slices.Contains(rig.clock.PendingWaits(), 2*time.Second)
	})
	rig.clock.Advance(2 * time.Second)
	stAfterUnreach := waitStream(t, rig.openCh)
	// Stream broken off (ErrStreamLost -> Unavailable) also retries with backoff without signing out.
	stAfterUnreach.Fail(&rpcprotocol.Error{Code: "Unavailable", Message: "the stream broke off", MayHaveApplied: true})
	waitFor(t, "backoff timer after stream broke off", func() bool {
		return slices.Contains(rig.clock.PendingWaits(), 4*time.Second)
	})

	// When Check reports Expired, the listener stops immediately on next refusal.
	rig.tab.mu.Lock()
	rig.tab.checkFn = func(context.Context) (connection.State, error) {
		expired := rig.tab.Now()
		expired.Kind = connection.Expired
		rig.tab.SetState(expired, connection.Who{})
		return expired, nil
	}
	rig.tab.mu.Unlock()

	rig.clock.Advance(4 * time.Second)
	st3 := waitStream(t, rig.openCh)
	st3.Fail(&rpcprotocol.Error{Code: "Unauthenticated", Message: "dead refresh"})
	waitFor(t, "stream closed after Expired", func() bool {
		return rig.activeOpen.Load() == 0
	})
	rig.clock.Advance(2 * time.Minute)
	waitNoStream(t, rig.openCh)
}

func TestListenPermanentRefusalStopsUntilStartOrSignIn(t *testing.T) {
	for _, err := range []error{
		&rpcprotocol.Error{Code: "Unimplemented", Message: "no such method"},
		&rpcprotocol.Error{Code: "PermissionDenied", Message: "forbidden"},
		&rpcprotocol.Error{Code: "PermissionDenied", Reason: "BILLING_LAPSED", Message: "no sub"},
	} {
		t.Run(err.Error(), func(t *testing.T) {
			rig := newListenRig(t)
			st := startRig(t, rig, "")
			st.Fail(err)
			waitFor(t, "refused stream closed", func() bool {
				return rig.activeOpen.Load() == 0
			})

			// Online, visible, and clock advances do not re-ask a server that refused for good.
			rig.syncer.NotifyOffline()
			rig.syncer.NotifyOnline()
			rig.syncer.NotifyVisible()
			rig.clock.Advance(5 * time.Minute)
			waitNoStream(t, rig.openCh)

			// SignIn clears the refusal and asks again.
			if err := rig.syncer.SignIn(t.Context(), settings.SignInDraft{Name: "ana", Password: "long-enough-password"}); err != nil {
				t.Fatal(err)
			}
			rig.syncer.NotifyVisible()
			st2 := waitStream(t, rig.openCh)

			// Refuse again, then Start clears the refusal.
			st2.Fail(err)
			waitFor(t, "refused stream closed again", func() bool {
				return rig.activeOpen.Load() == 0
			})
			if err := rig.syncer.Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			_ = waitStream(t, rig.openCh)

			// No secret name or token should ever appear in logs.
			logs := rig.logBuf.String()
			for _, forbidden := range []string{"Secret Family Name", "long-enough-password", "secret-pass"} {
				if strings.Contains(logs, forbidden) {
					t.Fatalf("logs leaked %q:\n%s", forbidden, logs)
				}
			}
		})
	}
}

func TestListenStopsOnEveryCondition(t *testing.T) {
	cases := []struct {
		name string
		stop func(t *testing.T, r *listenRig)
	}{
		{"lock", func(_ *testing.T, r *listenRig) { r.syncer.ForgetPasscode() }},
		{"signOut", func(t *testing.T, r *listenRig) {
			if _, err := r.syncer.SignOut(t.Context()); err != nil {
				t.Fatal(err)
			}
		}},
		{"crossTabSignOut", func(t *testing.T, r *listenRig) {
			if _, err := r.tab.SignOut(t.Context()); err != nil {
				t.Fatal(err)
			}
			r.syncer.NotifyAuthChanged()
		}},
		{"stopSync", func(t *testing.T, r *listenRig) {
			if err := r.syncer.StopSync(t.Context()); err != nil {
				t.Fatal(err)
			}
		}},
		{"otherAccount", func(_ *testing.T, r *listenRig) {
			st := r.tab.Now()
			st.Account.ID = "acct-other"
			r.tab.SetState(st, connection.Who{Server: st.Server.ID, Account: "acct-other", SignIn: "sign-2"})
			r.syncer.NotifyAuthChanged()
		}},
		{"otherHousehold", func(t *testing.T, r *listenRig) {
			if err := r.drawer.Set(map[string]string{
				"cashflux:workspaces": `{"workspaces":[{"id":"default","name":"One"},{"id":"other","name":"Two"}],"activeId":"other"}`,
			}); err != nil {
				t.Fatal(err)
			}
			r.syncer.NotifyAuthChanged()
		}},
		{"offline", func(_ *testing.T, r *listenRig) { r.syncer.NotifyOffline() }},
		{"hiddenOverMinute", func(_ *testing.T, r *listenRig) {
			r.syncer.NotifyHidden()
			r.clock.Advance(59 * time.Second)
			if r.activeOpen.Load() != 1 {
				t.Fatal("listener stopped before 1-minute hidden grace elapsed")
			}
			r.clock.Advance(time.Second)
		}},
		{"sample", func(t *testing.T, r *listenRig) {
			if err := r.app.SetKV("cashflux:sampleActive", "1"); err != nil {
				t.Fatal(err)
			}
			r.syncer.NotifyAuthChanged()
		}},
		{"close", func(_ *testing.T, r *listenRig) { r.syncer.Close() }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rig := newListenRig(t)
			startRig(t, rig, "")
			// Capture baseline after listener is open.
			beforeStop := runtime.NumGoroutine()
			tc.stop(t, rig)
			waitFor(t, "listener closed on "+tc.name, func() bool {
				return rig.activeOpen.Load() == 0
			})
			waitFor(t, "listener goroutine exited on "+tc.name, func() bool {
				return runtime.NumGoroutine() < beforeStop
			})
		})
	}
}

func TestListenHiddenVisibleBeforeMinuteKeepsStream(t *testing.T) {
	rig := newListenRig(t)
	st := startRig(t, rig, "")
	rig.syncer.NotifyHidden()
	rig.clock.Advance(30 * time.Second)
	rig.syncer.NotifyVisible()
	rig.clock.Advance(2 * time.Minute)
	if st.closed.Load() || rig.openCount.Load() != 1 {
		t.Fatalf("closed=%v opens=%d, want stream kept open", st.closed.Load(), rig.openCount.Load())
	}
}

func TestListenIgnoresOtherWorkspaceAndOldHead(t *testing.T) {
	rig := newListenRig(t)
	st := startRig(t, rig, "")
	rig.openMu.Lock()
	wsID := rig.openReqs[0].Workspace
	rig.openMu.Unlock()

	before := rig.tab.listCalls.Load()
	st.Send(backendrpc.WatchEvent{Workspace: "someone-else", Head: 99})
	st.Send(backendrpc.WatchEvent{Workspace: wsID, Head: 0})
	time.Sleep(40 * time.Millisecond)
	if got := rig.tab.listCalls.Load(); got != before {
		t.Fatalf("ListChanges calls = %d, want %d (ignored events)", got, before)
	}

	// Head ahead triggers sync immediately.
	st.Send(backendrpc.WatchEvent{Workspace: wsID, Head: 2})
	waitFor(t, "ListChanges triggered by higher head", func() bool {
		return rig.tab.listCalls.Load() > before
	})
}

type fakeWindowLock struct {
	mu      sync.Mutex
	held    bool
	waiters []chan struct{}
}

func (l *fakeWindowLock) Run(ctx context.Context, name string, do func()) error {
	if name != "cashflux:sync-listen" {
		return errors.New("unexpected lock name: " + name)
	}
	l.mu.Lock()
	if !l.held {
		l.held = true
		l.mu.Unlock()
	} else {
		ch := make(chan struct{})
		l.waiters = append(l.waiters, ch)
		l.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			l.mu.Lock()
			l.waiters = slices.DeleteFunc(l.waiters, func(c chan struct{}) bool { return c == ch })
			l.mu.Unlock()
			return ctx.Err()
		}
	}
	defer func() {
		l.mu.Lock()
		if len(l.waiters) > 0 {
			next := l.waiters[0]
			l.waiters = l.waiters[1:]
			close(next)
		} else {
			l.held = false
		}
		l.mu.Unlock()
	}()
	do()
	return nil
}

func TestListenTwoWindowsOneListensAndOtherTakesOver(t *testing.T) {
	srv := newUnitServer()
	shared := newMemTestDrawer()
	winLock := &fakeWindowLock{}

	winA := newListenRigOnServer(t, srv, shared, "ana", func(o *websync.Options) {
		o.ListenAlone = winLock.Run
	})
	stA := startRig(t, winA, "")
	winA.openMu.Lock()
	wsID := winA.openReqs[0].Workspace
	winA.openMu.Unlock()

	// Window B opens on the same browser lock and shared drawer.
	winB := newListenRigOnServer(t, srv, shared, "ana", func(o *websync.Options) {
		o.ListenAlone = winLock.Run
	})
	if err := winB.syncer.StartSync(t.Context(), wsID); err != nil {
		t.Fatal(err)
	}
	waitNoStream(t, winB.openCh)

	// Window A hides for over 1 minute -> releases lock -> Window B takes over!
	winA.syncer.NotifyHidden()
	winA.clock.Advance(time.Minute)
	waitFor(t, "window A released stream", func() bool {
		return stA.closed.Load() && winA.activeOpen.Load() == 0
	})
	stB := waitStream(t, winB.openCh)
	if stB == nil {
		t.Fatal("window B did not take over")
	}

	// Verify window A stopping while waiting leaves no goroutine behind.
	winA.syncer.NotifyVisible()
	waitNoStream(t, winA.openCh)
	beforeCloseA := runtime.NumGoroutine()
	winA.syncer.Close()
	waitFor(t, "waiting window A goroutine exited", func() bool {
		return runtime.NumGoroutine() < beforeCloseA
	})
}

func TestListenScopePersistsAppliedSeqAcrossTakeover(t *testing.T) {
	// Ensure cursor written to shared drawer is sent as Since on takeover.
	srv := newUnitServer()
	shared := newMemTestDrawer()
	winLock := &fakeWindowLock{}
	winA := newListenRigOnServer(t, srv, shared, "ana", func(o *websync.Options) {
		o.ListenAlone = winLock.Run
	})
	_ = startRig(t, winA, "")
	winA.openMu.Lock()
	wsID := winA.openReqs[0].Workspace
	winA.openMu.Unlock()

	// Advance cursor via a real local edit and SyncNow on A.
	if err := winA.app.PutAccount(domain.Account{
		ID:             "acc-seq",
		Name:           "Seq Account",
		OwnerID:        domain.GroupOwnerID,
		Scope:          domain.ScopeShared,
		Currency:       "USD",
		Class:          domain.ClassAsset,
		Type:           domain.TypeChecking,
		OpeningBalance: money.New(1000, "USD"),
	}); err != nil {
		t.Fatalf("PutAccount: %v", err)
	}
	winA.syncer.Committed(t.Context(), kernel.Receipt{Command: "account.put"})
	if err := winA.syncer.SyncNow(t.Context()); err != nil {
		t.Fatalf("winA SyncNow: %v", err)
	}
	srv.mu.Lock()
	wantSince := int64(len(srv.changes[wsID]))
	srv.mu.Unlock()
	if wantSince < 1 {
		t.Fatalf("expected server changes >= 1, got %d", wantSince)
	}
	winA.syncer.Close()

	winB := newListenRigOnServer(t, srv, shared, "ana", func(o *websync.Options) {
		o.ListenAlone = winLock.Run
	})
	if err := winB.syncer.StartSync(t.Context(), wsID); err != nil {
		t.Fatal(err)
	}
	_ = waitStream(t, winB.openCh)
	winB.openMu.Lock()
	gotSince := winB.openReqs[0].Since
	winB.openMu.Unlock()
	if gotSince != wantSince {
		t.Fatalf("takeover Watch Since = %d, want %d", gotSince, wantSince)
	}
}

type hookedWatchStream struct {
	inner     *fakeWatchStream
	onNextErr func(error)
	onClose   func()
	closeOnce sync.Once
}

func (s *hookedWatchStream) Next(out any) error {
	err := s.inner.Next(out)
	if err != nil && s.onNextErr != nil {
		s.onNextErr(err)
	}
	return err
}

func (s *hookedWatchStream) Close() error {
	err := s.inner.Close()
	if s.onClose != nil {
		s.closeOnce.Do(s.onClose)
	}
	return err
}

func TestListenRefusalOrdering(t *testing.T) {
	permErr := &rpcprotocol.Error{Code: "PermissionDenied", Message: "forbidden"}

	t.Run("offlineOnStreamCloseKeepsRefusal", func(t *testing.T) {
		rig := newListenRig(t)
		done := make(chan struct{}, 1)
		rig.openMu.Lock()
		rig.openFn = func(context.Context, connection.Who, string, any) (websync.EventStream, error) {
			fs := newFakeWatchStream()
			rig.openCh <- fs
			return &hookedWatchStream{
				inner: fs,
				onClose: func() {
					rig.syncer.NotifyOffline()
					rig.syncer.NotifyOnline()
					rig.syncer.NotifyVisible()
					done <- struct{}{}
				},
			}, nil
		}
		rig.openMu.Unlock()

		st := startRig(t, rig, "")
		st.Fail(permErr)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for refused stream close")
		}
		rig.clock.Advance(5 * time.Minute)
		waitNoStream(t, rig.openCh)
		if got := rig.openCount.Load(); got != 1 {
			t.Fatalf("openCount = %d, want 1 (refusal lost across NotifyOffline)", got)
		}
	})

	t.Run("startOnStreamCloseOpensExactlyOneListener", func(t *testing.T) {
		rig := newListenRig(t)
		restarted := make(chan error, 1)
		var call atomic.Int32
		rig.openMu.Lock()
		rig.openFn = func(context.Context, connection.Who, string, any) (websync.EventStream, error) {
			n := call.Add(1)
			fs := newFakeWatchStream()
			rig.openCh <- fs
			if n == 1 {
				return &hookedWatchStream{
					inner: fs,
					onClose: func() {
						restarted <- rig.syncer.Start(t.Context())
					},
				}, nil
			}
			return fs, nil
		}
		rig.openMu.Unlock()

		st := startRig(t, rig, "")
		st.Fail(&rpcprotocol.Error{Code: "Unimplemented", Message: "no such method"})
		select {
		case err := <-restarted:
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for Start on stream close")
		}
		_ = waitStream(t, rig.openCh)
		waitFor(t, "replacement stream active", func() bool {
			return rig.activeOpen.Load() == 1
		})
		rig.clock.Advance(5 * time.Minute)
		waitNoStream(t, rig.openCh)
		if got := rig.openCount.Load(); got != 2 {
			t.Fatalf("openCount = %d, want 2", got)
		}
	})

	t.Run("startBeforeRefusalRecordedOpensExactlyOneListener", func(t *testing.T) {
		rig := newListenRig(t)
		restarted := make(chan error, 1)
		var call atomic.Int32
		rig.openMu.Lock()
		rig.openFn = func(context.Context, connection.Who, string, any) (websync.EventStream, error) {
			n := call.Add(1)
			fs := newFakeWatchStream()
			rig.openCh <- fs
			if n == 1 {
				return &hookedWatchStream{
					inner: fs,
					onNextErr: func(error) {
						restarted <- rig.syncer.Start(t.Context())
					},
				}, nil
			}
			return fs, nil
		}
		rig.openMu.Unlock()

		st := startRig(t, rig, "")
		st.Fail(permErr)
		select {
		case err := <-restarted:
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for Start before refusal recorded")
		}
		_ = waitStream(t, rig.openCh)
		waitFor(t, "replacement stream active", func() bool {
			return rig.activeOpen.Load() == 1
		})
		rig.clock.Advance(5 * time.Minute)
		waitNoStream(t, rig.openCh)
		if got := rig.openCount.Load(); got != 2 {
			t.Fatalf("openCount = %d, want 2", got)
		}
	})

	t.Run("startBeforeOpenRefusalRecordedOpensExactlyOneListener", func(t *testing.T) {
		rig := newListenRig(t)
		restarted := make(chan error, 1)
		var call atomic.Int32
		rig.openMu.Lock()
		rig.openFn = func(context.Context, connection.Who, string, any) (websync.EventStream, error) {
			if call.Add(1) == 1 {
				restarted <- rig.syncer.Start(t.Context())
				return nil, permErr
			}
			fs := newFakeWatchStream()
			rig.openCh <- fs
			return fs, nil
		}
		rig.openMu.Unlock()

		if err := rig.syncer.StartSync(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-restarted:
			if err != nil {
				t.Fatalf("Start: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for Start before open refusal")
		}
		_ = waitStream(t, rig.openCh)
		waitFor(t, "replacement stream active", func() bool {
			return rig.activeOpen.Load() == 1
		})
		if got := rig.openCount.Load(); got != 2 {
			t.Fatalf("openCount = %d, want 2", got)
		}
	})

	t.Run("ownCancelDoesNotRecordRefusal", func(t *testing.T) {
		rig := newListenRig(t)
		var call atomic.Int32
		rig.openMu.Lock()
		rig.openFn = func(context.Context, connection.Who, string, any) (websync.EventStream, error) {
			n := call.Add(1)
			fs := newFakeWatchStream()
			rig.openCh <- fs
			if n == 1 {
				return &cancelAsPermStream{inner: fs, err: permErr}, nil
			}
			return fs, nil
		}
		rig.openMu.Unlock()

		_ = startRig(t, rig, "")
		rig.syncer.NotifyOffline()
		waitFor(t, "canceled stream closed", func() bool {
			return rig.activeOpen.Load() == 0
		})
		rig.syncer.NotifyOnline()
		_ = waitStream(t, rig.openCh)
		if got := rig.openCount.Load(); got != 2 {
			t.Fatalf("openCount = %d, want 2", got)
		}
	})

	t.Run("wrappedCancelOnOpenDoesNotRecordRefusal", func(t *testing.T) {
		rig := newListenRig(t)
		var call atomic.Int32
		rig.openMu.Lock()
		rig.openFn = func(context.Context, connection.Who, string, any) (websync.EventStream, error) {
			if call.Add(1) == 1 {
				return nil, errors.Join(context.Canceled, permErr)
			}
			fs := newFakeWatchStream()
			rig.openCh <- fs
			return fs, nil
		}
		rig.openMu.Unlock()

		if err := rig.syncer.StartSync(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "first open returned", func() bool {
			return rig.openCount.Load() == 1 && rig.activeOpen.Load() == 0
		})
		waitFor(t, "wait before the second open", func() bool { return len(rig.clock.PendingWaits()) > 0 })
		rig.clock.Advance(2 * time.Second)
		_ = waitStream(t, rig.openCh)
		if got := rig.openCount.Load(); got != 2 {
			t.Fatalf("openCount = %d, want 2", got)
		}
	})

	t.Run("ownCancelOnOpenDoesNotRecordRefusal", func(t *testing.T) {
		rig := newListenRig(t)
		opened := make(chan struct{}, 1)
		var call atomic.Int32
		rig.openMu.Lock()
		rig.openFn = func(ctx context.Context, _ connection.Who, _ string, _ any) (websync.EventStream, error) {
			if call.Add(1) == 1 {
				opened <- struct{}{}
				<-ctx.Done()
				return nil, permErr
			}
			fs := newFakeWatchStream()
			rig.openCh <- fs
			return fs, nil
		}
		rig.openMu.Unlock()

		if err := rig.syncer.StartSync(t.Context(), ""); err != nil {
			t.Fatal(err)
		}
		select {
		case <-opened:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for first open")
		}
		rig.syncer.NotifyOffline()
		waitFor(t, "first open canceled and returned", func() bool {
			return rig.activeOpen.Load() == 0
		})
		rig.syncer.NotifyOnline()
		_ = waitStream(t, rig.openCh)
		if got := rig.openCount.Load(); got != 2 {
			t.Fatalf("openCount = %d, want 2", got)
		}
	})
}

type cancelAsPermStream struct {
	inner *fakeWatchStream
	err   error
}

func (s *cancelAsPermStream) Next(out any) error {
	if err := s.inner.Next(out); err != nil {
		return s.err
	}
	return nil
}

func (s *cancelAsPermStream) Close() error { return s.inner.Close() }
