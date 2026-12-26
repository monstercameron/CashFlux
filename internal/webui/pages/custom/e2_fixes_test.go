// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package custom_test

import (
	"testing"

	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/custom"
)

func TestBrokenOpeningAttentionUsesDistinctID(t *testing.T) {
	area := changed{API: page.Example(), with: func(p *pages.Page) error {
		p.CanEdit = true
		p.Opening.State = pages.Failed
		return nil
	}}
	s := open(t, area, "/p/garden")
	s.WaitFor("change button", func() bool { return s.Find("button", "Change it") != nil })
	if len(s.QueryAll("#opening")) != 0 {
		t.Fatal("custom opening error collides with #opening splash ID")
	}
	if len(s.QueryAll("#page-opening")) != 1 {
		t.Fatal("expected #page-opening attention ID")
	}
}
