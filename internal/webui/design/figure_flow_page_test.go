// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

func TestFlowNamesItsEndsAndOpensThem(t *testing.T) {
	var opened []string
	end := func(id, name, note string, cents int64, kind design.FlowKind, opens bool) design.FlowEnd {
		return design.FlowEnd{ID: id, Name: name, Note: note, Amount: money.New(cents, "USD"), Kind: kind, Opens: opens}
	}
	s := showpiece(t, design.ShowpieceOpts{Choose: func(id string) { opened = append(opened, id) }, Picture: design.FlowPicture(design.FlowOpts{
		From:    rx.Const([]design.FlowEnd{end("pay", "Salary", "", 500000, design.FlowPlain, true)}),
		Through: rx.Const(end("in", "Came in", "", 500000, design.FlowPlain, false)),
		To: rx.Const([]design.FlowEnd{
			end("dining", "Dining out", "$12 more", 200000, design.FlowPlain, true), end("rest", "Everything else", "", 100000, design.FlowRest, false),
			end("kept", "Kept", "", 200000, design.FlowKept, true),
		}),
	})})
	reads := s.QueryAll("[data-reads]")[0]
	if got := reads.Text(); got != "Came in$5,000.00" {
		t.Errorf("at rest it says %q", got)
	}
	s.Find("button", "Dining out $2,000.00 $12 more").DispatchEventData("focus", testkit.EventData{})
	s.Flush()
	if got := reads.Text(); got != "Dining out$2,000.00$12 more" {
		t.Errorf("at an end it says %q", got)
	}
	s.Press("button", "Dining out $2,000.00 $12 more")
	s.Press("button", "Kept $2,000.00")
	if got := strings.Join(opened, " "); got != "dining kept" {
		t.Errorf("opened %q", got)
	}
	if got := len(s.QueryAll("li button")); got != 3 {
		t.Errorf("%d ends can be opened, want 3", got)
	}
	// A ribbon that is added to a drawing later does not show, so each has a drawing of its own.
	if got := len(s.QueryAll("[data-showpiece] svg > path[data-press]")); got != 4 {
		t.Errorf("%d drawings with ribbons, want 4", got)
	}
}
