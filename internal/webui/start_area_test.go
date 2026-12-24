// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"io"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
)

// What the first view shows of the example is what Home says once the example is open, and showing it
// leaves the open household as it was.
func TestTheExampleIsShownAsItIs(t *testing.T) {
	state, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	host, err := apphost.New(state, apphost.Options{})
	if err != nil {
		t.Fatal(err)
	}
	begin := newStart(host, false)
	shown, err := begin.Example(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if shown.Cash == nil || shown.Spendable.State == "" || shown.Empty {
		t.Fatalf("the example has nothing to show: %+v", shown.Spendable)
	}
	if now, err := host.Dashboard.Page(t.Context(), dashboard.View{}); err != nil || !now.Empty {
		t.Fatalf("the open household is no longer empty (%v)", err)
	}
	if is, err := begin.IsExample(t.Context()); err != nil || is {
		t.Errorf("the empty household counts as the example (%v)", err)
	}
	if _, err := begin.OpenExample(t.Context()); err != nil {
		t.Fatal(err)
	}
	open, err := host.Dashboard.Page(t.Context(), dashboard.View{})
	if err != nil {
		t.Fatal(err)
	}
	if !open.Spendable.Left.Amount.Equal(shown.Spendable.Left.Amount) || open.Spendable.State != shown.Spendable.State {
		t.Errorf("shown %+v, open %+v", shown.Spendable, open.Spendable)
	}
	if is, err := begin.IsExample(t.Context()); err != nil || !is {
		t.Errorf("the open example does not say that it is one (%v)", err)
	}
	if _, err := begin.OpenExample(t.Context()); err == nil {
		t.Error("the example can be opened over a household that has something in it")
	}
}
