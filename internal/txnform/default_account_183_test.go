package txnform

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
)

func TestEffectiveDefaultAccount183(t *testing.T) {
	accts := []domain.Account{
		{ID: "chk", Name: "Joint Checking"},
		{ID: "cc", Name: "Rewards Credit Card"},
		{ID: "old", Name: "Closed Card", Archived: true},
	}
	if got := EffectiveDefaultAccount(accts, "chk", "cc"); got != "cc" {
		t.Fatalf("expected active card filter to win, got %q", got)
	}
	if got := EffectiveDefaultAccount(accts, "chk", ""); got != "chk" {
		t.Fatalf("expected household default when unfiltered, got %q", got)
	}
	if got := EffectiveDefaultAccount(accts, "chk", "old"); got != "chk" {
		t.Fatalf("expected archived account to fall back to default, got %q", got)
	}
	if got := EffectiveDefaultAccount(accts, "chk", "missing"); got != "chk" {
		t.Fatalf("expected unknown account to fall back to default, got %q", got)
	}
}
