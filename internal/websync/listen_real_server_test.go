// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"net/http/cookiejar"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/lock"
	"github.com/monstercameron/CashFlux/internal/serverlink"
	"github.com/monstercameron/CashFlux/internal/websync"
)

func newRealWatchRig(t *testing.T, srv *realSyncServer, devID string) (*realDeviceRig, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	ctx := t.Context()

	app, err := appstate.New(nil, false)
	if err != nil {
		t.Fatal(err)
	}
	box := newRealDiskBox()
	var lck *lock.Lock
	place := keep.NewPlace(box, func(raw string) (string, error) { return lck.Undo(raw) })
	keeper := keep.New(place, keep.Options{Log: app.Log(), After: func(time.Duration, func()) func() { return func() {} }})

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	const page = "https://app.example"
	pageURL, _ := url.Parse(page)
	ck := &memConnKeeper{}

	var listCalls, watchOpens atomic.Int32
	caller := &countingCaller{
		base:       srv.calls,
		listCalls:  &listCalls,
		watchOpens: &watchOpens,
	}
	link := serverlink.New(serverlink.Options{
		Caller:    caller,
		Transport: originRT{page: page, next: srv.secure.Client().Transport},
		Jar:       jar,
		Page:      page,
		Device:    devID,
		Cookie: func(name string) string {
			for _, c := range jar.Cookies(pageURL) {
				if c.Name == name {
					return c.Value
				}
			}
			return ""
		},
	})
	var ids atomic.Int64
	tab := connection.NewTab(connection.Ports{
		Keeper:  ck,
		Turn:    ck,
		Backend: link,
		Clock:   time.Now,
		NewID:   func() string { return "id-" + strconv.FormatInt(ids.Add(1), 10) },
	})
	if err := tab.Start(ctx); err != nil {
		t.Fatal(err)
	}

	var saltSeq atomic.Int64
	var syncer *websync.Sync
	lck = lock.New(lock.Options{
		Place:   place,
		Keeper:  keeper,
		Vault:   box,
		Cipher:  realBoxCipher{},
		Tries:   box,
		Account: func(string) (string, bool) { return "", false },
		Tell: func(locked bool) {
			if syncer != nil {
				if locked {
					syncer.ForgetPasscode()
				} else {
					syncer.NotifyUnlocked()
				}
			}
		},
		Syncing:  func() bool { return syncer != nil && syncer.Syncing() },
		StopSync: func(c context.Context) error { return syncer.StopSync(c) },
		Observers: []kernel.Observer{obsFunc(func(c context.Context, r kernel.Receipt) {
			if syncer != nil {
				syncer.Committed(c, r)
			}
		})},
		Now:  time.Now,
		Salt: func() (string, error) { return "salt-" + strconv.FormatInt(saltSeq.Add(1), 10), nil },
	})
	place.WithKey(lck)

	var dev *device.Device
	syncer = websync.New(websync.Options{
		App:          app,
		Tab:          tab,
		Drawer:       place,
		Lock:         lck,
		Cipher:       realBoxCipher{},
		Copies:       lateCopies{dev: &dev},
		Household:    lateHousehold{dev: &dev},
		Save:         keeper.Save,
		Alone:        keeper.Alone,
		AllowUpload:  true,
		DeviceID:     devID,
		PollInterval: 10 * time.Minute,
		After:        func(time.Duration, func()) {}, // polling cannot deliver the update
	})
	t.Cleanup(syncer.Close)

	dev = device.New(app, device.Options{
		Drawer:     place,
		Lock:       lck,
		Sync:       syncer,
		KeepUnsent: syncer.KeepUnsent,
		Observers:  []kernel.Observer{keeper, syncer},
	})
	if _, err := keeper.Open(ctx, dev); err != nil {
		t.Fatalf("keeper.Open: %v", err)
	}
	if _, err := dev.Books(ctx); err != nil {
		t.Fatalf("dev.Books: %v", err)
	}
	if err := lck.SetPasscode(ctx, settings.PasscodeDraft{New: realPasscode}); err != nil {
		t.Fatalf("lck.SetPasscode: %v", err)
	}
	rig := &realDeviceRig{
		t:      t,
		app:    app,
		box:    box,
		place:  place,
		keeper: keeper,
		lck:    lck,
		dev:    dev,
		tab:    tab,
		syncer: syncer,
	}
	return rig, &listCalls, &watchOpens
}

type countingCaller struct {
	base       serverlink.Caller
	listCalls  *atomic.Int32
	watchOpens *atomic.Int32
}

func (c *countingCaller) Invoke(ctx context.Context, endpoint, token, method string, request, response any) error {
	if method == backendrpc.MethodBlobSyncListChanges {
		c.listCalls.Add(1)
	}
	return c.base.Invoke(ctx, endpoint, token, method, request, response)
}

func (c *countingCaller) InvokeWithBinaryRequest(ctx context.Context, endpoint, token, method string, request, response any, file []byte) error {
	return c.base.InvokeWithBinaryRequest(ctx, endpoint, token, method, request, response, file)
}

func (c *countingCaller) InvokeWithBinaryResponse(ctx context.Context, endpoint, token, method string, request, response any) ([]byte, error) {
	return c.base.InvokeWithBinaryResponse(ctx, endpoint, token, method, request, response)
}

func (c *countingCaller) UploadBlob(ctx context.Context, endpoint, token, method string, header, response any, file []byte) error {
	return c.base.UploadBlob(ctx, endpoint, token, method, header, response, file)
}

func (c *countingCaller) DownloadBlob(ctx context.Context, endpoint, token, method string, request any) ([]byte, error) {
	return c.base.DownloadBlob(ctx, endpoint, token, method, request)
}

func (c *countingCaller) Stream(ctx context.Context, endpoint, token, method string, request any) (serverlink.Events, error) {
	if method == backendrpc.MethodBlobSyncWatch {
		c.watchOpens.Add(1)
	}
	return c.base.Stream(ctx, endpoint, token, method, request)
}

func TestRealServerWatchDeliversFastNoLoopAndNoOwnEcho(t *testing.T) {
	forBothWays(t, testRealServerWatchDeliversFastNoLoopAndNoOwnEcho)
}

func testRealServerWatchDeliversFastNoLoopAndNoOwnEcho(t *testing.T, useWire bool) {
	ctx := t.Context()
	srv := newRealSyncServer(t, useWire)

	var totalMu sync.Mutex
	counts := map[string]int{}
	srv.calls.mu.Lock()
	srv.calls.onCall = func(method string) {
		totalMu.Lock()
		counts[method]++
		totalMu.Unlock()
	}
	srv.calls.mu.Unlock()
	getCount := func(method string) int {
		totalMu.Lock()
		defer totalMu.Unlock()
		return counts[method]
	}

	devA, listA, watchA := newRealWatchRig(t, srv, "dev-watch-a")
	putTestAccount(t, devA.app, "acc-1", "Main", 10000, "USD")
	if err := devA.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.SignIn(ctx, settings.SignInDraft{Name: "watchuser", Password: realPassword, New: true}); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	if err := devA.syncer.StartSync(ctx, ""); err != nil {
		t.Fatal(err)
	}

	devB, listB, watchB := newRealWatchRig(t, srv, "dev-watch-b")
	if err := devB.syncer.FindServer(ctx, srv.secure.URL); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.SignIn(ctx, settings.SignInDraft{Name: "watchuser", Password: realPassword}); err != nil {
		t.Fatal(err)
	}
	if err := devB.syncer.Unlock(ctx, realPasscode); err != nil {
		t.Fatal(err)
	}
	households := waitServerHouseholds(t, ctx, devB)
	if len(households) != 1 {
		t.Fatalf("devB households = %d, want 1", len(households))
	}
	if err := devB.syncer.StartSync(ctx, households[0].ID); err != nil {
		t.Fatal(err)
	}

	// Wait until both Watch streams have opened before measuring push latency.
	waitFor(t, "both Watch streams opened", func() bool {
		return watchA.Load() >= 1 && watchB.Load() >= 1
	})
	// Allow serverlink's stream open patience / subscription setup to settle.
	time.Sleep(100 * time.Millisecond)

	beforeListA := listA.Load()
	beforeListB := listB.Load()

	started := time.Now()
	putTestAccount(t, devA.app, "acc-live", "Live Push Account", 42000, "USD")
	devA.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})
	if err := devA.syncer.SyncNow(ctx); err != nil {
		t.Fatalf("devA SyncNow: %v", err)
	}

	// Device B must receive acc-live via Watch in well under 5 seconds.
	waitFor(t, "devB receives live change via Watch", func() bool {
		for _, a := range devB.app.Accounts() {
			if a.ID == "acc-live" {
				return true
			}
		}
		return false
	})
	if took := time.Since(started); took >= 5*time.Second {
		t.Fatalf("Watch delivery took %v, want < 5s", took)
	}

	// Device A's SyncNow does 1 ListChanges (pull step inside SyncOnce). Its own
	// Watch echo must NOT trigger another sync (so delta on A is exactly 1, not >=2).
	time.Sleep(250 * time.Millisecond)
	if deltaA := listA.Load() - beforeListA; deltaA != 1 {
		t.Fatalf("devA ListChanges delta = %d, want 1 (own echo must not trigger sync)", deltaA)
	}
	if deltaB := listB.Load() - beforeListB; deltaB != 1 {
		t.Fatalf("devB ListChanges delta = %d, want 1", deltaB)
	}

	// Verify no request loop while idle.
	idleList := getCount(backendrpc.MethodBlobSyncListChanges)
	idleAppend := getCount(backendrpc.MethodBlobSyncAppendChanges)
	idleWatch := getCount(backendrpc.MethodBlobSyncWatch)
	time.Sleep(300 * time.Millisecond)
	if getCount(backendrpc.MethodBlobSyncListChanges) != idleList ||
		getCount(backendrpc.MethodBlobSyncAppendChanges) != idleAppend ||
		getCount(backendrpc.MethodBlobSyncWatch) != idleWatch {
		t.Fatalf("unexpected idle loop: list %d->%d append %d->%d watch %d->%d",
			idleList, getCount(backendrpc.MethodBlobSyncListChanges),
			idleAppend, getCount(backendrpc.MethodBlobSyncAppendChanges),
			idleWatch, getCount(backendrpc.MethodBlobSyncWatch))
	}
}

// TestRealServerJoinedFromSampleHearsOfChanges: a device that showed the sample when it joined gets
// what another device changes, and the other way round, long before the next poll.
func TestRealServerJoinedFromSampleHearsOfChanges(t *testing.T) {
	forBothWays(t, testRealServerJoinedFromSampleHearsOfChanges)
}

func testRealServerJoinedFromSampleHearsOfChanges(t *testing.T, useWire bool) {
	ctx := t.Context()
	srv := newRealSyncServer(t, useWire)
	enter := func(rig *realDeviceRig, fresh bool) {
		t.Helper()
		if err := rig.syncer.FindServer(ctx, srv.secure.URL); err != nil {
			t.Fatal(err)
		}
		if err := rig.syncer.SignIn(ctx, settings.SignInDraft{Name: "joiner", Password: realPassword, New: fresh}); err != nil {
			t.Fatal(err)
		}
		if err := rig.syncer.Unlock(ctx, realPasscode); err != nil {
			t.Fatal(err)
		}
	}
	devA, _, watchA := newRealWatchRig(t, srv, "dev-join-a")
	putTestAccount(t, devA.app, "acc-1", "Main", 10000, "USD")
	enter(devA, true)
	if err := devA.syncer.StartSync(ctx, ""); err != nil {
		t.Fatal(err)
	}

	devB, _, watchB := newRealWatchRig(t, srv, "dev-join-b")
	loadSampleOnRig(t, devB, "Household", "Sample marker")
	enter(devB, false)
	if err := devB.syncer.StartSync(ctx, waitServerHouseholds(t, ctx, devB)[0].ID); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "both devices listen", func() bool { return watchA.Load() >= 1 && watchB.Load() >= 1 })

	for _, way := range []struct {
		from, to *realDeviceRig
		id       string
	}{{devA, devB, "acc-from-a"}, {devB, devA, "acc-from-b"}} {
		putTestAccount(t, way.from.app, way.id, "Live "+way.id, 42000, "USD")
		way.from.syncer.Committed(ctx, kernel.Receipt{Command: "account.put"})
		if err := way.from.syncer.SyncNow(ctx); err != nil {
			t.Fatal(err)
		}
		waitFor(t, way.id+" arrives", func() bool {
			return slices.ContainsFunc(way.to.app.Accounts(), func(a domain.Account) bool { return a.ID == way.id })
		})
	}
}
