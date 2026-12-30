// SPDX-License-Identifier: MIT

package websync

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/monstercameron/CashFlux/internal/conflictcheckpoint"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/syncengine"
	"github.com/monstercameron/CashFlux/internal/workspace"
)

// The server's copy opens with one passcode. When somebody chooses another one on a device, that device goes on
// with the one of before (Code) until the server has everything sealed with the new one (Reseal). The other
// devices find the mark of that in the log and ask for the new passcode once. formal/sync/Reseal.tla has the
// sequence, and each of the four checks there stands here, in syncengine.Reseal or in the server.

// PasscodeJudge is implemented by *lock.Lock. Neither method waits for another command of the lock.
type PasscodeJudge interface {
	// PassphraseProblem is that of settings for the passcode that CashFlux is open with, or empty when it is locked.
	PassphraseProblem() string
	// Is reports whether CashFlux is open with passcode.
	Is(passcode string) bool
}

// maxResealTries is how often one sync tries it when other devices send changes at the same time.
const maxResealTries = 3

// serverCode is the passcode of the server's copy when it is another than the one of this device.
func (s *Sync) serverCode() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return cmp.Or(s.passcode, s.persisted.Code)
}

func (s *Sync) ownPasscodeProblem() string {
	if judge, ok := s.o.Lock.(PasscodeJudge); ok {
		return judge.PassphraseProblem()
	}
	return ""
}

func (s *Sync) isOwn(passcode string) bool {
	judge, ok := s.o.Lock.(PasscodeJudge)
	return ok && judge.Is(passcode)
}

func (s *Sync) unlessOwn(passcode string) string {
	if s.isOwn(passcode) {
		return ""
	}
	return passcode
}

// protection says how well the server's copy of a household that is synced is protected.
func (s *Sync) protection(st persistedState) settings.SyncProtection {
	own := s.ownPasscodeProblem()
	problem := own
	if st.Code != "" {
		problem = settings.PassphraseProblem(st.Code)
	}
	switch {
	case st.Reseal && own == "" && !s.isOwn(st.Code):
		return settings.ProtectionWaits
	case problem != "":
		return settings.ProtectionShort
	}
	return settings.ProtectionFine
}

// SyncingAny reports whether sync is on for a household of this device, open or not. One that a server was only
// told to make counts too, because it may be there.
func (s *Sync) SyncingAny() bool {
	if !s.o.AllowUpload {
		return false
	}
	books, err := s.syncedBooks()
	return err != nil || len(books) > 0
}

// syncedBooks are the states of the households that are on a server, by their id on this device.
func (s *Sync) syncedBooks() (map[string]persistedState, error) {
	raw, err := s.o.Drawer.Get(booksKey)
	if err != nil {
		return nil, err
	}
	ids := []string{defaultBookID}
	if strings.TrimSpace(raw) != "" {
		var list workspace.Registry
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			return nil, fmt.Errorf("websync: read the households: %w", err)
		}
		for _, book := range list.Workspaces {
			ids = append(ids, book.ID)
		}
	}
	out := map[string]persistedState{}
	for _, id := range ids {
		st, ok, err := s.loadBookState(id)
		if err != nil {
			return nil, err
		}
		if ok && (st.Enabled && st.WorkspaceID != "" || st.Begun.WorkspaceID != "") {
			out[id] = st
		}
	}
	return out, nil
}

// PasscodeChanges is told by the lock before the passcode changes from old to one that is long enough. It writes
// down with which one the server's copies open until they are sealed anew. When the change then fails, both are
// the same, and resealLocked finds nothing to do.
func (s *Sync) PasscodeChanges(_ context.Context, old string) error {
	if old == "" || !s.o.AllowUpload {
		return nil
	}
	s.takeTurn()
	defer s.turn.Unlock()
	return s.changeBooksLocked(func(st persistedState) persistedState {
		if st.Code != "" && st.Code != old && settings.PassphraseProblem(st.Code) == "" {
			return st // somebody chose that one on another device, and it stays
		}
		st.Code, st.Reseal = cmp.Or(st.Code, old), true
		return st
	})
}

// LockGoes stops sync for every household, because nothing leaves a device without a passcode.
func (s *Sync) LockGoes(ctx context.Context) error {
	if err := s.stopSyncLocal(ctx); err != nil || !s.o.AllowUpload {
		return err
	}
	s.takeTurn()
	defer s.turn.Unlock()
	return s.changeBooksLocked(func(st persistedState) persistedState {
		st.Begun = begunHousehold{}
		return st.stopped()
	})
}

// changeBooksLocked changes the states of all households that are on a server in one step. Caller holds s.turn.
func (s *Sync) changeBooksLocked(change func(persistedState) persistedState) error {
	books, err := s.syncedBooks()
	if err != nil || len(books) == 0 {
		return err
	}
	values := map[string]string{}
	for id, st := range books {
		books[id] = change(st)
		raw, err := json.Marshal(books[id])
		if err != nil {
			return err
		}
		values[s.stateKeyFor(id)] = string(raw)
	}
	if err := s.o.Drawer.Set(values); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := books[s.activeBook]; ok && s.stateKnown {
		s.persisted = st
	}
	return nil
}

// readProtection reads again what this window forgot when it was locked, or another one has changed.
func (s *Sync) readProtection() {
	s.mu.Lock()
	book, known := s.activeBook, s.stateKnown
	s.mu.Unlock()
	if !known {
		return
	}
	st, ok, err := s.loadBookState(book)
	if !ok || err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.persisted.Code, s.persisted.Reseal = st.Code, st.Reseal
}

// keepServerCode writes down that the server's copy opens with passcode.
func (s *Sync) keepServerCode(passcode string) error {
	s.mu.Lock()
	next := s.persisted
	s.mu.Unlock()
	next.Code, next.Reseal = s.unlessOwn(passcode), false
	if err := s.savePersisted(next); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.passcode, s.wrongPasscode = "", false
	s.clearLabelCacheLocked()
	return nil
}

// sealedWithOwnLocked writes down that the server's copy opens with the passcode of this device.
func (s *Sync) sealedWithOwnLocked() error {
	s.mu.Lock()
	next := s.persisted
	s.mu.Unlock()
	next.Code, next.Reseal = "", false
	if err := s.savePersisted(next); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.passcode, s.cannotReseal = "", false
	s.clearLabelCacheLocked()
	return nil
}

func (s *Sync) resealDue() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.persisted.Reseal
}

// heardSealLocked is for a device that the server's copy does not open for any more: perhaps the server has the
// seal of this device, and only its answer was lost.
func (s *Sync) heardSealLocked(ctx context.Context, eng *syncengine.Engine) bool {
	if !s.resealDue() {
		return false
	}
	if heard, err := eng.NextOpens(ctx, ownCipher{s: s}); err != nil || !heard {
		return false
	}
	return s.sealedWithOwnLocked() == nil
}

// resealLocked seals the server's copy with the passcode of this device when that is due. Everything is synced by
// then, so what stops it is not an error of the sync: the copy opens with the passcode of before, and the next
// sync tries again.
func (s *Sync) resealLocked(ctx context.Context, eng *syncengine.Engine, scope conflictcheckpoint.Scope) error {
	s.mu.Lock()
	due, code := s.persisted.Reseal && s.passcode == "", s.persisted.Code // somebody is entering the server's passcode
	cannot := s.cannotReseal
	s.mu.Unlock()
	if !due || cannot || !s.canEdit() || !s.ownCipherReady() {
		return nil
	}
	if code == "" || s.isOwn(code) {
		return s.sealedWithOwnLocked()
	}
	if s.ownPasscodeProblem() != "" {
		return nil // the change that this was for did not happen
	}
	name := s.activeHouseholdName()
	label, err := s.sealLabel(ctx, name, ownCipher{s: s})
	if err != nil {
		return nil
	}
	for range maxResealTries {
		err = eng.Reseal(ctx, ownCipher{s: s}, label)
		if !errors.Is(err, syncengine.ErrNotYetSealed) {
			break
		}
		if err := s.syncRoundLocked(ctx, eng, scope); err != nil {
			return err
		}
	}
	if err != nil {
		s.o.Log.Warn("the server's copy keeps the passcode of before for now", "err", err)
		s.mu.Lock()
		s.cannotReseal = errors.Is(err, syncengine.ErrCannotReseal)
		s.mu.Unlock()
		return nil
	}
	if err := s.sealedWithOwnLocked(); err != nil {
		return err
	}
	s.persistAgreedLabel(strings.TrimSpace(name))
	return s.syncRoundLocked(ctx, eng, scope) // reads the mark
}

// Reprotect implements settings.Sync.
func (s *Sync) Reprotect(ctx context.Context) error {
	if err := s.requireEdit(); err != nil {
		return err
	}
	if s.ownPasscodeProblem() != "" {
		return invalid("", settings.ProblemSyncPasscode, settings.LeastPassphrase)
	}
	if err := s.markReseal(); err != nil {
		return err
	}
	return s.SyncNow(ctx)
}

func (s *Sync) markReseal() error {
	s.turn.Lock()
	defer s.turn.Unlock()
	if err := s.syncBook(); err != nil {
		return err
	}
	s.mu.Lock()
	next := s.persisted
	s.cannotReseal = false
	s.mu.Unlock()
	if !next.Enabled || next.Code == "" {
		return nil // it has the passcode of this device
	}
	next.Reseal = true
	return s.savePersisted(next)
}

// ownCipher seals with the passcode of this device.
type ownCipher struct{ s *Sync }

func (s *Sync) ownCipherReady() bool { return (ownCipher{s: s}).Ready() == nil }

func (c ownCipher) Ready() error {
	if lc, ok := c.s.o.Lock.(LockCloser); ok && lc.HasPasscode() {
		return nil
	}
	return syncengine.ErrDatasetLocked
}

func (c ownCipher) Encrypt(_ context.Context, plain []byte) ([]byte, error) {
	if err := c.Ready(); err != nil {
		return nil, err
	}
	return c.s.o.Lock.(LockCloser).Close(plain)
}

func (c ownCipher) Decrypt(_ context.Context, ciphertext []byte) ([]byte, error) {
	if err := c.Ready(); err != nil {
		return nil, err
	}
	plain, err := c.s.o.Lock.Open(ciphertext)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", syncengine.ErrWrongPasscode, err)
	}
	return plain, nil
}
