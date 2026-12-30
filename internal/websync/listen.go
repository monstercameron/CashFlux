// SPDX-License-Identifier: MIT

package websync

import (
	"context"
	"errors"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/monstercameron/CashFlux/internal/backendrpc"
	"github.com/monstercameron/CashFlux/internal/backoff"
	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/rpcprotocol"
	"github.com/monstercameron/CashFlux/internal/serverlink"
	"github.com/monstercameron/CashFlux/internal/syncengine"
)

const (
	listenLockName     = "cashflux:sync-listen"
	listenRetryBase    = time.Second
	listenRetryCap     = time.Minute
	listenHealthyAfter = 30 * time.Second
	listenHiddenGrace  = time.Minute
	listenJitterFrac   = 0.3
)

// EventStream reads server-pushed events until io.EOF or an error.
// *serverlink.Stream satisfies EventStream.
type EventStream interface {
	Next(out any) error
	Close() error
}

// listenState holds listener lifecycle state. Its mutex is a leaf lock:
// never hold it while acquiring Sync.mu or Sync.turn or performing I/O.
type listenState struct {
	// deciding lets one caller at a time look whether to listen and act on it, so that an older look
	// never stops what a newer one started. Nothing else is asked for while mu is held.
	deciding      sync.Mutex
	mu            sync.Mutex
	active        bool
	gen           uint64
	scope         conflictcheckpoint.Scope
	who           connection.Who
	cancel        context.CancelFunc
	done          chan struct{}
	hidden        bool
	hiddenExpired bool
	hiddenGen     uint64
	stopHidden    func()
	refused       bool
	refusedScope  conflictcheckpoint.Scope
	refusalGen    uint64
}

type refusalOutcome uint8

const (
	refusalNone refusalOutcome = iota
	refusalRecorded
	refusalCleared
	refusalStale
)

// NotifyHidden records that the app window is hidden. After listenHiddenGrace
// it stops listening and releases the single-window lock so a visible window
// can take over.
func (s *Sync) NotifyHidden() {
	s.listen.mu.Lock()
	if s.listen.hidden && (s.listen.stopHidden != nil || s.listen.hiddenExpired) {
		s.listen.mu.Unlock()
		return
	}
	s.listen.hidden = true
	if s.listen.hiddenExpired {
		s.listen.mu.Unlock()
		s.stopListener()
		return
	}
	s.listen.hiddenGen++
	gen := s.listen.hiddenGen
	oldStop := s.listen.stopHidden
	s.listen.stopHidden = nil
	s.listen.mu.Unlock()
	if oldStop != nil {
		oldStop()
	}

	var stop func()
	stop = s.listenAfter(listenHiddenGrace, func() {
		s.listen.mu.Lock()
		if !s.listen.hidden || s.listen.hiddenGen != gen {
			s.listen.mu.Unlock()
			return
		}
		s.listen.hiddenExpired = true
		s.listen.stopHidden = nil
		s.listen.mu.Unlock()
		s.stopListener()
	})
	s.listen.mu.Lock()
	if s.listen.hidden && s.listen.hiddenGen == gen && !s.listen.hiddenExpired {
		s.listen.stopHidden = stop
		stop = nil
	}
	s.listen.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// NotifyAuthChanged re-evaluates whether listening should continue or start
// after a sign-in change reported by connection.Tab (for example from another tab).
// When sign-in is confirmed and saved changes wait, it schedules an immediate sync.
func (s *Sync) NotifyAuthChanged() {
	s.tellRecovery(s.bgCtx)
	if err := s.lateSignIn(s.bgCtx); err != nil {
		s.o.Log.Warn("websync: a late sign-in could not be taken over", "err", err)
	}
	s.mu.Lock()
	unlocking := s.unlocking > 0
	s.mu.Unlock()
	if !unlocking && s.canAutoSync() && s.hasWaiting() {
		s.scheduleSync(0)
	}
	s.ensureListening()
}

func (s *Sync) hasWaiting() bool {
	scope, err := s.matchingScope()
	if err != nil {
		return false
	}
	if s.unsent.Waits(scope) {
		return true
	}
	entries, err := (drawerStore{drawer: s.o.Drawer}).LoadOutbox()
	return err == nil && len(syncengine.OutboxForScope(entries, scope)) > 0
}

func (s *Sync) notifyVisible() {
	s.listen.mu.Lock()
	s.listen.hidden = false
	s.listen.hiddenExpired = false
	s.listen.hiddenGen++
	stop := s.listen.stopHidden
	s.listen.stopHidden = nil
	s.listen.mu.Unlock()
	if stop != nil {
		stop()
	}
	if s.canAutoSync() {
		s.scheduleSync(0)
	}
	s.ensureListening()
}

func (s *Sync) closeListener() {
	s.listen.mu.Lock()
	s.listen.hiddenGen++
	stopHidden := s.listen.stopHidden
	s.listen.stopHidden = nil
	s.listen.mu.Unlock()
	if stopHidden != nil {
		stopHidden()
	}
	s.stopListener()
}

func (s *Sync) resetListenRefusal() {
	s.listen.mu.Lock()
	s.listen.refused = false
	s.listen.refusedScope = conflictcheckpoint.Scope{}
	s.listen.refusalGen++
	s.listen.mu.Unlock()
}

func (s *Sync) currentRefusalGen() uint64 {
	s.listen.mu.Lock()
	gen := s.listen.refusalGen
	s.listen.mu.Unlock()
	return gen
}

// recordListenRefusal records a permanent watch refusal and marks the listener
// generation inactive under s.listen.mu before anything observes the stream as
// closed. A refusal caused only by canceling this listener, or from a
// generation whose refusal was cleared by Start or SignIn, is not recorded.
func (s *Sync) recordListenRefusal(gen, refusalGen uint64, scope conflictcheckpoint.Scope, err error) refusalOutcome {
	if !isPermanentWatchError(err) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return refusalNone
	}
	s.listen.mu.Lock()
	if s.listen.gen != gen || (s.bgCtx != nil && s.bgCtx.Err() != nil) {
		s.listen.mu.Unlock()
		return refusalStale
	}
	if s.listen.refusalGen != refusalGen {
		s.listen.mu.Unlock()
		return refusalCleared
	}
	s.listen.refused = true
	s.listen.refusedScope = scope
	s.listen.active = false
	s.listen.gen++
	s.listen.scope = conflictcheckpoint.Scope{}
	s.listen.who = connection.Who{}
	s.listen.cancel = nil
	s.listen.done = nil
	s.listen.mu.Unlock()
	if isWorkspaceDeleted(err) {
		s.markWorkspaceDeleted()
		s.notify(s.bgCtx, "sync.status")
	}
	s.o.Log.Info("websync: watch refused; polling continues", "reason", safeListenErrReason(err))
	return refusalRecorded
}

func (s *Sync) stopListener() {
	s.listen.mu.Lock()
	cancel := s.listen.cancel
	s.listen.active = false
	s.listen.gen++
	s.listen.scope = conflictcheckpoint.Scope{}
	s.listen.who = connection.Who{}
	s.listen.cancel = nil
	s.listen.done = nil
	s.listen.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Sync) listenTarget() (conflictcheckpoint.Scope, connection.Who, bool) {
	if err := s.syncBook(); err != nil {
		return conflictcheckpoint.Scope{}, connection.Who{}, false
	}
	s.mu.Lock()
	known := s.stateKnown
	st := s.persisted
	offline := s.offline
	closed := s.closed
	deleted := s.isWorkspaceDeletedLocked()
	s.mu.Unlock()
	if closed || offline || deleted || !known || !s.o.AllowUpload || !st.Enabled || st.WorkspaceID == "" {
		return conflictcheckpoint.Scope{}, connection.Who{}, false
	}
	if s.isSample() || !s.hasUsablePasscode() {
		return conflictcheckpoint.Scope{}, connection.Who{}, false
	}
	tabState := s.o.Tab.Now()
	who := s.o.Tab.Who()
	signedIn := tabState.Kind == connection.SignedIn || tabState.Kind == connection.Unreachable
	if !signedIn || who == (connection.Who{}) || s.identityMismatch(st, tabState) {
		return conflictcheckpoint.Scope{}, connection.Who{}, false
	}
	scope := conflictcheckpoint.Scope{
		ServerID:    st.Server.ID,
		AccountID:   st.AccountID,
		WorkspaceID: st.WorkspaceID,
	}
	if scope.Validate() != nil {
		return conflictcheckpoint.Scope{}, connection.Who{}, false
	}
	s.listen.mu.Lock()
	blocked := s.listen.hiddenExpired || (s.listen.refused && s.listen.refusedScope == scope)
	s.listen.mu.Unlock()
	if blocked {
		return conflictcheckpoint.Scope{}, connection.Who{}, false
	}
	return scope, who, true
}

func (s *Sync) listenMatches(scope conflictcheckpoint.Scope, who connection.Who) bool {
	gotScope, gotWho, ok := s.listenTarget()
	return ok && gotScope == scope && gotWho == who
}

func (s *Sync) ensureListening() {
	s.listen.deciding.Lock()
	defer s.listen.deciding.Unlock()
	scope, who, ok := s.listenTarget()
	if !ok {
		s.stopListener()
		return
	}
	s.listen.mu.Lock()
	if s.listen.active && s.listen.scope == scope && s.listen.who == who {
		s.listen.mu.Unlock()
		return
	}
	oldCancel := s.listen.cancel
	s.listen.gen++
	gen := s.listen.gen
	ctx, cancel := context.WithCancel(s.bgCtx)
	done := make(chan struct{})
	s.listen.active = true
	s.listen.scope = scope
	s.listen.who = who
	s.listen.cancel = cancel
	s.listen.done = done
	s.listen.mu.Unlock()

	if oldCancel != nil {
		oldCancel()
	}
	go s.runListener(ctx, gen, scope, who, done)
}

func (s *Sync) runListener(ctx context.Context, gen uint64, scope conflictcheckpoint.Scope, who connection.Who, done chan struct{}) {
	defer func() {
		s.listen.mu.Lock()
		if s.listen.gen == gen {
			s.listen.active = false
			s.listen.scope = conflictcheckpoint.Scope{}
			s.listen.who = connection.Who{}
			s.listen.cancel = nil
			s.listen.done = nil
		}
		s.listen.mu.Unlock()
		close(done)
	}()

	failures := 0
	for ctx.Err() == nil && s.listenMatches(scope, who) {
		if s.o.ListenAlone == nil {
			s.listenLoop(ctx, gen, scope, who)
			return
		}
		err := s.o.ListenAlone(ctx, listenLockName, func() {
			s.listenLoop(ctx, gen, scope, who)
		})
		if ctx.Err() != nil || !s.listenMatches(scope, who) {
			return
		}
		if err == nil {
			return
		}
		failures++
		wait := s.listenBackoff(failures - 1)
		s.o.Log.Warn("websync: could not take listener turn; retrying", "reason", safeListenErrReason(err))
		if !s.waitListen(ctx, wait) {
			return
		}
	}
}

func (s *Sync) listenLoop(ctx context.Context, gen uint64, scope conflictcheckpoint.Scope, who connection.Who) {
	failures := 0
	authRefusals := 0
	for {
		if ctx.Err() != nil || !s.listenMatches(scope, who) {
			return
		}
		refusalGen := s.currentRefusalGen()
		openedAt := s.o.Now()
		stream, err := s.openWatchStream(ctx, who, backendrpc.WatchRequest{
			Workspace: scope.WorkspaceID,
			Since:     s.appliedSeq(scope),
		})
		if err != nil {
			switch s.recordListenRefusal(gen, refusalGen, scope, err) {
			case refusalRecorded, refusalStale:
				return
			case refusalCleared:
				failures = 0
				authRefusals = 0
				continue
			}
			if ctx.Err() != nil || !s.listenMatches(scope, who) {
				return
			}
			// Real serverlink.Calls.Open already renewed once on Unauthenticated;
			// custom OpenStream hooks may need Tab.Check explicitly.
			allowCheck := s.o.OpenStream != nil
			wait, stop := s.handleListenFailure(ctx, err, allowCheck, &failures, &authRefusals)
			if stop {
				return
			}
			if wait > 0 && !s.waitListen(ctx, wait) {
				return
			}
			continue
		}

		var healthy atomic.Bool
		stopHealthy := s.listenAfter(listenHealthyAfter, func() {
			healthy.Store(true)
		})
		streamErr, outcome := s.consumeWatchStream(ctx, gen, refusalGen, scope, who, stream)
		stopHealthy()
		_ = stream.Close()

		switch outcome {
		case refusalRecorded, refusalStale:
			return
		case refusalCleared:
			failures = 0
			authRefusals = 0
			continue
		}
		if ctx.Err() != nil || !s.listenMatches(scope, who) {
			return
		}
		if healthy.Load() || s.o.Now().Sub(openedAt) >= listenHealthyAfter {
			failures = 0
			authRefusals = 0
		}
		wait, stop := s.handleListenFailure(ctx, streamErr, true, &failures, &authRefusals)
		if stop {
			return
		}
		if wait > 0 && !s.waitListen(ctx, wait) {
			return
		}
	}
}

func (s *Sync) consumeWatchStream(ctx context.Context, gen, refusalGen uint64, scope conflictcheckpoint.Scope, who connection.Who, stream EventStream) (error, refusalOutcome) {
	stopClose := context.AfterFunc(ctx, func() { _ = stream.Close() })
	defer stopClose()

	for {
		var ev backendrpc.WatchEvent
		if err := stream.Next(&ev); err != nil {
			if isPermanentWatchError(err) {
				return err, s.recordListenRefusal(gen, refusalGen, scope, err)
			}
			return err, refusalNone
		}
		if ctx.Err() != nil || !s.listenMatches(scope, who) {
			return context.Canceled, refusalNone
		}
		if ev.Workspace != scope.WorkspaceID {
			continue
		}
		s.handleWatchHead(ctx, scope, who, ev.Head)
	}
}

// handleWatchHead serializes the cursor comparison with Sync.turn so an echo
// of this device's own append sees the saved AppliedSeq and skips syncing.
func (s *Sync) handleWatchHead(ctx context.Context, scope conflictcheckpoint.Scope, who connection.Who, head int64) {
	if head <= s.appliedSeq(scope) {
		return
	}
	s.turn.Lock()
	defer s.turn.Unlock()
	if ctx.Err() != nil || !s.listenMatches(scope, who) {
		return
	}
	if head <= s.appliedSeq(scope) {
		return
	}
	s.backgroundSyncLocked(s.bgCtx)
}

func (s *Sync) handleListenFailure(
	ctx context.Context,
	err error,
	allowCheck bool,
	failures, authRefusals *int,
) (wait time.Duration, stop bool) {
	if errors.Is(err, connection.ErrChanged) || errors.Is(err, connection.ErrExpired) {
		return 0, true
	}
	if isAuthWatchError(err) {
		*authRefusals++
		if allowCheck && s.o.Tab != nil {
			st, checkErr := s.o.Tab.Check(ctx)
			if ctx.Err() != nil {
				return 0, true
			}
			if checkErr == nil {
				if st.Kind != connection.SignedIn && st.Kind != connection.Unreachable {
					return 0, true
				}
				if st.Kind == connection.SignedIn && *authRefusals == 1 {
					return 0, false
				}
			}
		}
	}
	*failures++
	delay := s.listenBackoff(*failures - 1)
	s.o.Log.Debug("websync: watch ended; retrying", "reason", safeListenErrReason(err), "wait", delay)
	return delay, false
}

func (s *Sync) openWatchStream(ctx context.Context, who connection.Who, req backendrpc.WatchRequest) (EventStream, error) {
	if s.o.OpenStream != nil {
		return s.o.OpenStream(ctx, who, backendrpc.MethodBlobSyncWatch, req)
	}
	return (serverlink.Calls{Door: s.o.Tab}).Open(ctx, who, backendrpc.MethodBlobSyncWatch, req)
}

func (s *Sync) appliedSeq(scope conflictcheckpoint.Scope) int64 {
	cur, err := (drawerStore{drawer: s.o.Drawer}).LoadCursor(scope)
	if err != nil {
		return 0
	}
	return cur.AppliedSeq
}

func (s *Sync) listenBackoff(attempt int) time.Duration {
	base := backoff.Delay(attempt, listenRetryBase, listenRetryCap)
	rnd := rand.Float64() // #nosec G404 -- spreads the attempts of many devices, guards nothing
	if s.o.Random != nil {
		rnd = s.o.Random()
	}
	return backoff.Jitter(base, listenJitterFrac, rnd)
}

func (s *Sync) listenAfter(wait time.Duration, f func()) func() {
	if s.o.ListenAfter != nil {
		return s.o.ListenAfter(wait, f)
	}
	timer := time.AfterFunc(wait, f)
	return func() { timer.Stop() }
}

func (s *Sync) waitListen(ctx context.Context, wait time.Duration) bool {
	if ctx.Err() != nil {
		return false
	}
	ch := make(chan struct{})
	stop := s.listenAfter(wait, func() { close(ch) })
	defer stop()
	select {
	case <-ctx.Done():
		return false
	case <-ch:
		return ctx.Err() == nil
	}
}

func isPermanentWatchError(err error) bool {
	if errors.Is(err, connection.ErrSuspended) {
		return true
	}
	var rpcErr *rpcprotocol.Error
	if !errors.As(err, &rpcErr) {
		return false
	}
	switch rpcErr.Code {
	case "Unimplemented", "PermissionDenied", "FailedPrecondition", "InvalidArgument", "NotFound":
		return true
	}
	return false
}

func isAuthWatchError(err error) bool {
	if errors.Is(err, connection.ErrRefused) {
		return true
	}
	var rpcErr *rpcprotocol.Error
	return errors.As(err, &rpcErr) && rpcErr.Code == "Unauthenticated"
}

func safeListenErrReason(err error) string {
	switch {
	case err == nil:
		return "ended"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, connection.ErrChanged):
		return "changed"
	case errors.Is(err, connection.ErrExpired):
		return "expired"
	case errors.Is(err, connection.ErrSuspended):
		return "suspended"
	case errors.Is(err, connection.ErrRefused):
		return "refused"
	}
	var rpcErr *rpcprotocol.Error
	if errors.As(err, &rpcErr) && rpcErr.Code != "" {
		if rpcErr.Reason != "" {
			return rpcErr.Code + ":" + rpcErr.Reason
		}
		return rpcErr.Code
	}
	return "lost"
}
