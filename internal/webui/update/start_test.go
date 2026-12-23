// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package update_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/webui/update"
)

// household is one that a version has just found, and what happened to the version.
type household struct {
	*update.Start
	mu     sync.Mutex
	status settings.SavingStatus
	lacks  bool
	reads  int      // how often Status or Lacks was read
	other  bool     // another version takes over when it is asked
	calls  []string // in turn
}

func find(trouble settings.Trouble) *household {
	b := &household{status: settings.SavingStatus{State: settings.SavingUnopened, Trouble: trouble}}
	b.Start = update.NewStart(update.StartOptions{
		Status: func() settings.SavingStatus { b.mu.Lock(); defer b.mu.Unlock(); b.reads++; return b.status },
		Lacks:  func() bool { b.mu.Lock(); defer b.mu.Unlock(); b.reads++; return b.lacks },
		CanAsk: func(damaged bool) bool {
			b.calls = append(b.calls, map[bool]string{true: "damaged", false: "foreign"}[damaged])
			return b.other
		},
		Note: func() {
			if b.isReady() {
				b.calls = append(b.calls, "saved too early")
			}
			b.calls = append(b.calls, "noted")
		},
	})
	return b
}

func (b *household) becomes(status settings.SavingStatus) {
	b.opens(status, false)
}

func (b *household) opens(status settings.SavingStatus, lacks bool) {
	b.mu.Lock()
	b.status, b.lacks = status, lacks
	b.mu.Unlock()
	b.Look()
}

// isReady reports whether this version may save now.
func (b *household) isReady() bool {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for range 20 { // select takes any of two that are there
		if b.Ready(ctx) == nil {
			return true
		}
	}
	return false
}

func (b *household) want(t *testing.T, ready bool, calls ...string) {
	t.Helper()
	synctest.Wait()
	if b.isReady() != ready || !slices.Equal(b.calls, calls) {
		t.Errorf("ready %v after %v, want %v after %v", b.isReady(), b.calls, ready, calls)
	}
}

func TestAVersionThatSavesNothingHasStartedOnceItsPageIsThere(t *testing.T) {
	noted := 0
	s := update.NewStart(update.StartOptions{Note: func() { noted++ }})
	s.Look()
	if noted != 0 {
		t.Error("it was noted before the page was there")
	}
	if s.Drawn(t.Context()); noted != 1 || s.Ready(t.Context()) != nil {
		t.Errorf("noted %d times", noted)
	}
}

func TestAVersionSavesOnceTheHouseholdIsOpen(t *testing.T) {
	for _, trouble := range []settings.Trouble{settings.TroubleUnread, settings.TroubleLocked, settings.TroublePasscode, settings.TroublePending} {
		synctest.Test(t, func(t *testing.T) {
			b := find(trouble)
			b.want(t, false)
			go b.Drawn(t.Context())
			b.want(t, false)
			b.Look() // nothing is new
			b.want(t, false)
			b.becomes(settings.SavingStatus{})
			b.want(t, true, "noted")
		})
	}
}

func TestAHouseholdThatOpensBeforeThePageIsThereWaitsForThePage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := find(settings.TroubleUnread)
		b.becomes(settings.SavingStatus{})
		b.want(t, false)
		go b.Drawn(t.Context())
		b.want(t, true, "noted")
	})
}

func TestAnotherVersionIsAskedAboutAHouseholdThatDoesNotOpen(t *testing.T) {
	for trouble, asked := range map[settings.Trouble]string{
		settings.TroubleDamaged: "damaged", settings.TroubleUnusable: "damaged",
		settings.TroubleNewer: "foreign", settings.TroubleEarlier: "foreign", settings.TroubleServer: "foreign", settings.TroubleOwner: "foreign",
	} {
		synctest.Test(t, func(t *testing.T) {
			alone := find(trouble)
			go alone.Drawn(t.Context())
			alone.want(t, true, asked, "noted") // the person sees the ways out, and they may write

			other := find(trouble)
			other.other = true
			go other.Drawn(t.Context())
			other.want(t, false, asked)
			other.Look()
			other.want(t, false, asked)
		})
	}
}

func TestAHouseholdMayTurnOutDamagedAfterThePasscode(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := find(settings.TroubleLocked)
		b.other = true
		go b.Drawn(t.Context())
		b.becomes(settings.SavingStatus{State: settings.SavingUnopened, Trouble: settings.TroubleDamaged})
		b.want(t, false, "damaged")
	})
}

func TestAWindowThatClosesNotesNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := find(settings.TroubleLocked)
		ctx, cancel := context.WithCancel(t.Context())
		go b.Drawn(ctx)
		synctest.Wait()
		cancel()
		b.want(t, false)
	})
}

func TestLookDoesNotReadTheHouseholdBeforeDrawn(t *testing.T) {
	b := find(settings.TroubleUnread)
	b.opens(settings.SavingStatus{}, true)
	b.Look()
	b.mu.Lock()
	reads := b.reads
	b.mu.Unlock()
	if reads != 0 {
		t.Errorf("Status or Lacks was called %d times before Drawn", reads)
	}
}

func TestARepairedHouseholdThatLacksNothingCountsAsOpen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := find(settings.TroubleUnread)
		b.other = true
		go b.Drawn(t.Context())
		b.want(t, false)
		b.opens(settings.SavingStatus{}, false)
		b.want(t, true, "noted")
	})
}

func TestAHouseholdThatMayLackSomethingAsksTheVersionBefore(t *testing.T) {
	t.Run("lacking only in the new one", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			newer := find(settings.TroubleUnread)
			newer.other = true
			newer.opens(settings.SavingStatus{}, true)
			go newer.Drawn(t.Context())
			newer.want(t, false, "damaged")

			before := find(settings.TroubleUnread)
			before.other = true
			before.opens(settings.SavingStatus{}, false)
			go before.Drawn(t.Context())
			before.want(t, true, "noted")
		})
	})

	t.Run("lacking in both versions", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			newer := find(settings.TroubleUnread)
			newer.other = true
			newer.opens(settings.SavingStatus{}, true)
			go newer.Drawn(t.Context())
			newer.want(t, false, "damaged")

			before := find(settings.TroubleUnread)
			before.other = true
			before.opens(settings.SavingStatus{}, true)
			go before.Drawn(t.Context())
			before.want(t, false, "damaged")

			back := find(settings.TroubleUnread)
			back.other = false
			back.opens(settings.SavingStatus{}, true)
			go back.Drawn(t.Context())
			back.want(t, true, "damaged", "noted")
		})
	})
}
