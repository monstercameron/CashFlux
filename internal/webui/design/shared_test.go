// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// While a part is drawn anew two of them speak, in any order. The one that stays is heard.
func TestSharedKeepsTheNewestPart(t *testing.T) {
	said := design.NewShared[string]()
	which, says := rx.New("a"), map[string]func(string){}
	s := draw(t, webuitest.New(t), func(context.Context) h.Node {
		return h.Key(which.Get, func(ctx context.Context, name string) h.Node {
			says[name] = said.From(ctx)
			says[name](name)
			return h.T(name)
		})
	})
	if got := said.Peek(); got != "a" {
		t.Fatalf("got %q", got)
	}
	old := says["a"]
	which.Set("b")
	s.WaitFor("the second part", func() bool { return said.Peek() == "b" })
	old("a, too late")
	if got := said.Peek(); got != "b" {
		t.Errorf("a part that is gone says %q", got)
	}
	says["b"]("")
	if got := said.Peek(); got != "" {
		t.Errorf("nobody has a value, and it is %q", got)
	}
}
