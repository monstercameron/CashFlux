// SPDX-License-Identifier: MIT

package websync_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/connection"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/websync"
)

// comes gives the tab a recovery code, as a late answer does.
func (f *unitTab) comes(code string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.recovery = connection.Recovery{Server: "https://sync.example", Account: "ana", Code: connection.NewSecret(code)}
}

// The pages hear of a recovery code however it came, and it goes only when the person has saved this one.
func TestARecoveryCodeReachesThePerson(t *testing.T) {
	s, tab, news := newSilentSync(t)
	ctx := t.Context()
	if code, err := s.RecoveryCode(ctx); err != nil || code != (settings.RecoveryCode{}) {
		t.Errorf("without a code: %+v, %v", code, err)
	}
	tab.comes("CODE")
	s.NotifyAuthChanged()
	s.NotifyAuthChanged() // the news of something else
	if n := news.count("sync.recoveryCode"); n != 1 {
		t.Errorf("the page hears %d times of the code", n)
	}
	if now, err := s.SyncStatus(ctx); err != nil || !now.NewCode {
		t.Errorf("the status says %v, %v", now.NewCode, err)
	}
	seen, err := s.RecoveryCode(ctx)
	if want := (settings.RecoveryCode{Server: "sync.example", Account: "ana", Code: "CODE"}); err != nil || seen != want {
		t.Errorf("the code of %q at %q is %q, %v", seen.Account, seen.Server, seen.Code, err)
	}
	if text := fmt.Sprintf("%v %+v %#v", seen, seen, seen); strings.Contains(text, "CODE") {
		t.Errorf("a log would have the code: %s", text)
	}
	if err := s.RecoverySaved(ctx, seen, false); !errors.Is(err, kernel.ErrInvalid) || !tab.Now().Recovery {
		t.Errorf("without having saved it: %v", err)
	}
	tab.comes("NEWER")
	if err := s.RecoverySaved(ctx, seen, true); err != nil || !tab.Now().Recovery {
		t.Errorf("a newer code went with the one before, %v", err)
	}
	seen.Code = "NEWER"
	if err := s.RecoverySaved(ctx, seen, true); err != nil || tab.Now().Recovery {
		t.Errorf("the code stays after it was saved, %v", err)
	}
	tab.comes("")
	if err := s.RecoverySaved(ctx, settings.RecoveryCode{Server: "sync.example", Account: "ana"}, false); err != nil || tab.Now().Recovery {
		t.Errorf("one that was lost needs no saving: %v", err)
	}
}

func TestARecoveryCodeIsForWhoeverMayChangeSync(t *testing.T) {
	tab := newUnitTab(newUnitServer())
	tab.comes("CODE")
	for name, o := range map[string]websync.Options{
		"locked": {Lock: &unitLock{on: true, locked: true}}, "a viewer": {CanEdit: func() bool { return false }},
	} {
		o.Tab, o.Drawer = tab, newUnitDrawer("Family")
		s := websync.New(o)
		t.Cleanup(s.Close)
		if code, err := s.RecoveryCode(t.Context()); err == nil || code.Code != "" {
			t.Errorf("%s: %q, %v", name, code.Code, err)
		}
	}
}
