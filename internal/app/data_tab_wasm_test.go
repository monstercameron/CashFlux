// SPDX-License-Identifier: MIT

//go:build js && wasm

package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/artifacts"
	"github.com/monstercameron/CashFlux/internal/browserstore"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/uistate"
	. "github.com/monstercameron/GoWebComponents/v8/html/shorthand"
	"github.com/monstercameron/GoWebComponents/v8/state"
	"github.com/monstercameron/GoWebComponents/v8/testkit/render"
	uic "github.com/monstercameron/GoWebComponents/v8/ui"
)

func TestDataTabUsesSharedHeroCardsAndPreservesContracts(t *testing.T) {
	backupCalls, restoreCalls, wipeCalls, sqliteExportCalls, recoveryCalls := 0, 0, 0, 0, 0
	props := settingsRightProps{
		OnBackupAll:     func() { backupCalls++ },
		OnRestoreAll:    func() { restoreCalls++ },
		OnWipe:          func() { wipeCalls++ },
		OnExportSQLite:  func() { sqliteExportCalls++ },
		OnRecoverSQLite: func() { recoveryCalls++ },
	}
	f := cloudTestFixture(t, uic.CreateElement(settingsDataPane, props))

	if cloudTestID(f, "section", "data-status-card") == nil {
		t.Fatal("Data tab missing StatusHero root (data-status-card)")
	}
	if cloudTestID(f, "span", "last-backup") == nil {
		t.Fatal("Data tab missing last-backup status pill")
	}
	if cloudTestID(f, "button", "export-emergency-pack") == nil {
		t.Fatal("Data tab missing export-emergency-pack button")
	}
	if cloudTestID(f, "section", "checkpoints-section") == nil {
		t.Fatal("Data tab missing checkpoints-section Card")
	}

	clickByLabel := func(label string) {
		t.Helper()
		for _, btn := range f.AllByTag("button") {
			if btn.Text() == label {
				btn.Click()
				f.Stabilize()
				return
			}
		}
		t.Fatalf("button %q not found in redesigned Data tab", label)
	}
	clickByLabel(uistate.T("settings.backupAll"))
	clickByLabel(uistate.T("replace.restoreBtn"))
	clickByLabel(uistate.T("settings.exportSQLite"))
	clickByLabel(uistate.T("settings.recoverSQLite"))
	clickByLabel(uistate.T("settings.wipe"))
	if backupCalls != 1 || restoreCalls != 1 || sqliteExportCalls != 1 || recoveryCalls != 1 || wipeCalls != 1 {
		t.Fatalf("callbacks = (backup:%d, restore:%d, sqlite:%d, recovery:%d, wipe:%d), want 1 each", backupCalls, restoreCalls, sqliteExportCalls, recoveryCalls, wipeCalls)
	}
}

type blockingBlobStore struct {
	mu    sync.Mutex
	onGet func(id string) (string, []byte, bool, error)
}

func (b *blockingBlobStore) Put(id, mime string, data []byte) error { return nil }
func (b *blockingBlobStore) Delete(id string) error                 { return nil }
func (b *blockingBlobStore) Usage() (int64, error)                  { return 0, nil }
func (b *blockingBlobStore) Get(id string) (string, []byte, bool, error) {
	b.mu.Lock()
	fn := b.onGet
	b.mu.Unlock()
	if fn != nil {
		return fn(id)
	}
	return "", nil, false, nil
}

func waitUntilWASM(t *testing.T, f *render.Fixture, timeout time.Duration, pred func() bool) bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		f.Stabilize()
		if pred() {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.Stabilize()
	return pred()
}

func TestDataTabMissingFilesLoadsAsyncWithoutBlockingRender(t *testing.T) {
	prevApp := appstate.Default
	t.Cleanup(func() { appstate.Default = prevApp })

	a, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	appstate.Default = a

	// Seed a binary artifact whose bytes live in the blob store (Bytes == nil).
	art := domain.Artifact{
		ID:        "art-saved-1",
		Name:      "receipt.png",
		Kind:      artifacts.KindImage,
		MIME:      "image/png",
		Size:      4,
		CreatedAt: time.Now(),
	}
	if err := a.PutArtifact(art); err != nil {
		t.Fatalf("PutArtifact: %v", err)
	}

	firstStarted := make(chan struct{}, 1)
	firstRelease := make(chan struct{})
	secondStarted := make(chan struct{}, 1)
	secondRelease := make(chan struct{})
	var callNum atomic.Int32

	blobs := &blockingBlobStore{
		onGet: func(id string) (string, []byte, bool, error) {
			n := callNum.Add(1)
			if n == 1 {
				select {
				case firstStarted <- struct{}{}:
				default:
				}
				<-firstRelease
				// First (stale) check reports the file missing.
				return "", nil, false, nil
			}
			select {
			case secondStarted <- struct{}{}:
			default:
			}
			<-secondRelease
			// Newer check reports the file present with exact size.
			return "image/png", []byte{1, 2, 3, 4}, true, nil
		},
	}
	a.SetBlobStore(blobs)

	wipeClicks := 0
	props := settingsRightProps{
		OnWipe: func() { wipeClicks++ },
	}

	f := render.New(t)
	t.Cleanup(f.Cleanup)

	// Render and stabilize MUST complete while Get() is blocked on firstRelease.
	f.Render(Body(ID("data-async-body"), uic.CreateElement(settingsDataPane, props)))
	f.Stabilize()

	// While the first async check is still in flight, the Data tab must already be
	// rendered, answer clicks, and show a "checking" state (never silently claiming nothing missing).
	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected async missing-files check to start in a goroutine")
	}
	f.Stabilize()
	if cloudTestID(f, "span", "data-missing-files-checking") == nil {
		t.Fatal("expected data-missing-files-checking pill while missing-files check is in flight")
	}
	if cloudTestID(f, "span", "data-missing-files-pill") != nil {
		t.Fatal("unexpected missing-files pill before check completed")
	}
	for _, btn := range f.AllByTag("button") {
		if btn.Text() == uistate.T("settings.wipe") {
			btn.Click()
			f.Stabilize()
			break
		}
	}
	if wipeClicks != 1 {
		t.Fatalf("wipeClicks = %d while blob read was pending, want 1", wipeClicks)
	}

	// Now trigger a newer revision BEFORE the first check finishes, so we have two
	// overlapping checks: #1 (stale, missing) and #2 (newer, all present).
	if err := a.PutArtifact(domain.Artifact{
		ID:        "art-saved-1",
		Name:      "receipt-updated.png",
		Kind:      artifacts.KindImage,
		MIME:      "image/png",
		Size:      4,
		CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("PutArtifact update: %v", err)
	}
	f.Render(Body(ID("data-async-body"), uic.CreateElement(settingsDataPane, props)))
	f.Stabilize()

	select {
	case <-secondStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected newer missing-files check to start after revision change")
	}

	// Finish the NEWER check (#2, all files present) FIRST.
	close(secondRelease)
	if !waitUntilWASM(t, f, 2*time.Second, func() bool {
		return cloudTestID(f, "span", "data-missing-files-checking") == nil
	}) {
		t.Fatal("checking pill did not clear after newer check completed")
	}
	if cloudTestID(f, "span", "data-missing-files-pill") != nil {
		t.Fatal("unexpected missing-files pill when newer check found all files present")
	}

	// Now finish the STALE check (#1, which returns missing). It MUST NOT overwrite #2.
	close(firstRelease)
	time.Sleep(50 * time.Millisecond)
	f.Stabilize()
	if cloudTestID(f, "span", "data-missing-files-pill") != nil || cloudTestID(f, "div", "data-missing-attachments") != nil {
		t.Fatal("stale missing-files answer overwrote newer check result")
	}
}

func TestDataTabMissingFilesShowsResultWhenAsyncCheckFindsMissing(t *testing.T) {
	prevApp := appstate.Default
	t.Cleanup(func() { appstate.Default = prevApp })

	a, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatalf("appstate.New: %v", err)
	}
	appstate.Default = a
	if err := a.PutArtifact(domain.Artifact{
		ID:        "art-missing-1",
		Name:      "lost-receipt.png",
		Kind:      artifacts.KindImage,
		MIME:      "image/png",
		Size:      10,
		CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("PutArtifact: %v", err)
	}

	release := make(chan struct{})
	a.SetBlobStore(&blockingBlobStore{
		onGet: func(id string) (string, []byte, bool, error) {
			<-release
			return "", nil, false, nil
		},
	})

	f := render.New(t)
	t.Cleanup(f.Cleanup)

	f.Render(Body(ID("data-missing-body"), uic.CreateElement(settingsDataPane, settingsRightProps{})))
	f.Stabilize()

	if cloudTestID(f, "span", "data-missing-files-checking") == nil {
		t.Fatal("expected checking pill before async result arrives")
	}

	close(release)
	if !waitUntilWASM(t, f, 2*time.Second, func() bool {
		return cloudTestID(f, "span", "data-missing-files-pill") != nil
	}) {
		t.Fatal("expected data-missing-files-pill once async check reported a missing file")
	}
	if cloudTestID(f, "span", "data-missing-files-checking") != nil {
		t.Fatal("checking pill remained visible after missing-files check completed")
	}
	if notice := cloudTestID(f, "div", "data-missing-attachments"); notice == nil || !strings.Contains(notice.Text(), "lost-receipt.png") {
		t.Fatalf("expected missing-files callout naming lost-receipt.png, got %v", notice)
	}
}

type blockingVersionTransport struct {
	mu    sync.Mutex
	onReq func(r *http.Request) (*http.Response, error)
}

func (rt *blockingVersionTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	rt.mu.Lock()
	fn := rt.onReq
	rt.mu.Unlock()
	return fn(r)
}

func TestSyncConflictArchivesCardLoadsScopeAsyncWithoutBlockingRender(t *testing.T) {
	prevTransport := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = prevTransport })

	const endpoint = "https://archives-async.example.test"
	const accountID = "acct-async-1"
	wsID := activeWorkspaceID()
	if wsID == "" {
		wsID = defaultWSID
	}

	// Preserve and restore browserstore / cache / auth / prefs state.
	prevPrefsVal := uistate.LoadPrefs()
	prevPrefs := browserstore.GetString("cashflux:prefs")
	prevUser := browserstore.GetString(syncUserIDKey)
	prevToken := browserstore.GetString("cashflux:token")
	t.Cleanup(func() {
		uistate.PersistPrefs(prevPrefsVal)
		browserstore.SetMemory("cashflux:prefs", prevPrefs)
		browserstore.SetMemory(syncUserIDKey, prevUser)
		browserstore.SetMemory("cashflux:token", prevToken)
		datasetServerIDCache.Lock()
		delete(datasetServerIDCache.ids, endpoint)
		datasetServerIDCache.Unlock()
	})

	datasetServerIDCache.Lock()
	delete(datasetServerIDCache.ids, endpoint)
	datasetServerIDCache.Unlock()

	p := prefs.Default()
	p.ServerURL = endpoint
	p.ServerToken = "tok-async-1"
	p.BackendDisabled = false
	p = p.Normalize()
	rawPrefs, _ := json.Marshal(p)
	browserstore.SetMemory("cashflux:prefs", string(rawPrefs))
	uistate.PersistPrefs(p)
	browserstore.SetMemory(syncUserIDKey, accountID)

	// Seed a saved archive for the server ID that the second (newer) lookup will resolve to.
	newerScope := conflictcheckpoint.Scope{ServerID: "srv-new", AccountID: accountID, WorkspaceID: wsID}
	staleScope := conflictcheckpoint.Scope{ServerID: "srv-stale", AccountID: accountID, WorkspaceID: wsID}
	newerIdxKey := v2ArchiveScopeKey(v2ArchiveIndexPrefix, newerScope)
	staleIdxKey := v2ArchiveScopeKey(v2ArchiveIndexPrefix, staleScope)
	prevNewer := browserstore.GetString(newerIdxKey)
	prevStale := browserstore.GetString(staleIdxKey)
	t.Cleanup(func() {
		browserstore.SetMemory(newerIdxKey, prevNewer)
		browserstore.SetMemory(staleIdxKey, prevStale)
	})
	staleMeta, _ := json.Marshal([]v2ArchiveMeta{{ID: "arch-stale", At: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}})
	newerMeta, _ := json.Marshal([]v2ArchiveMeta{{ID: "arch-new", At: time.Date(2026, 2, 2, 12, 0, 0, 0, time.UTC)}})
	browserstore.SetMemory(staleIdxKey, string(staleMeta))
	browserstore.SetMemory(newerIdxKey, string(newerMeta))

	firstStarted := make(chan struct{}, 1)
	firstRelease := make(chan struct{})
	secondStarted := make(chan struct{}, 1)
	secondRelease := make(chan struct{})
	var callNum atomic.Int32

	rt := &blockingVersionTransport{
		onReq: func(r *http.Request) (*http.Response, error) {
			n := callNum.Add(1)
			if n == 1 {
				select {
				case firstStarted <- struct{}{}:
				default:
				}
				<-firstRelease
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Body:       io.NopCloser(bytes.NewBufferString(`{"serverId":"srv-stale"}`)),
				}, nil
			}
			select {
			case secondStarted <- struct{}{}:
			default:
			}
			<-secondRelease
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     make(http.Header),
				Body:       io.NopCloser(bytes.NewBufferString(`{"serverId":"srv-new"}`)),
			}, nil
		},
	}
	http.DefaultTransport = rt

	f := render.New(t)
	t.Cleanup(f.Cleanup)

	var revAtom state.Atom[int]
	host := func() uic.Node {
		revAtom = state.UseAtom(syncRevAtomID, 0)
		return Body(ID("archives-async-body"), syncConflictArchivesSection())
	}

	// Render and stabilize MUST complete while /v1/version is blocked on firstRelease.
	f.Render(uic.CreateElement(host))
	f.Stabilize()

	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected async /v1/version lookup to start in a goroutine")
	}
	f.Stabilize()
	if cloudTestID(f, "div", "sync-conflict-archives-checking") == nil && cloudTestID(f, "section", "sync-conflict-archives-checking") == nil {
		t.Fatal("expected sync-conflict-archives-checking state while scope lookup is in flight")
	}

	// Trigger a newer lookup (bump syncRevAtomID) while #1 is still pending,
	// clearing cache so #2 also fetches.
	datasetServerIDCache.Lock()
	delete(datasetServerIDCache.ids, endpoint)
	datasetServerIDCache.Unlock()
	revAtom.Set(revAtom.Get() + 1)
	f.Stabilize()

	select {
	case <-secondStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected newer scope lookup to start after syncRev bump")
	}

	// Finish NEWER lookup (#2 -> srv-new, Feb 2) FIRST.
	close(secondRelease)
	if !waitUntilWASM(t, f, 2*time.Second, func() bool {
		card := cloudTestID(f, "section", "sync-conflict-archives")
		return card != nil && strings.Contains(card.Text(), "Feb 2, 2026")
	}) {
		t.Fatal("expected sync-conflict-archives card with Feb 2, 2026 row after newer lookup completed")
	}

	// Finish STALE lookup (#1 -> srv-stale, Jan 1) SECOND. It MUST NOT overwrite Feb 2.
	close(firstRelease)
	time.Sleep(50 * time.Millisecond)
	f.Stabilize()
	card := cloudTestID(f, "section", "sync-conflict-archives")
	if card == nil || !strings.Contains(card.Text(), "Feb 2, 2026") || strings.Contains(card.Text(), "Jan 1, 2026") {
		t.Fatalf("stale scope lookup overwrote newer archive card: %v", card)
	}

	// Clicking "Download local copy" with a cold server-ID cache must also run
	// off the click callback (click returns while /v1/version is blocked on downloadRelease).
	datasetServerIDCache.Lock()
	delete(datasetServerIDCache.ids, endpoint)
	datasetServerIDCache.Unlock()
	downloadReqStarted := make(chan struct{}, 1)
	downloadRelease := make(chan struct{})
	rt.mu.Lock()
	rt.onReq = func(r *http.Request) (*http.Response, error) {
		select {
		case downloadReqStarted <- struct{}{}:
		default:
		}
		<-downloadRelease
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       io.NopCloser(bytes.NewBufferString(`{"serverId":"srv-new"}`)),
		}, nil
	}
	rt.mu.Unlock()
	clicked := false
	for _, btn := range f.AllByTag("button") {
		if btn.Text() == uistate.T("sync.archiveLocal") {
			btn.Click()
			f.Stabilize()
			clicked = true
			break
		}
	}
	if !clicked {
		t.Fatal("Download local copy button not found in sync-conflict-archives card")
	}
	select {
	case <-downloadReqStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("expected syncArchiveRow download to resolve scope asynchronously in a goroutine")
	}
	close(downloadRelease)
}
