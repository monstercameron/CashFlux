// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package design_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"

	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// A page that cannot show one member is not asked to.
func TestForMember(t *testing.T) {
	for to, want := range map[string]string{
		"/":                          "/?member=ana+b",
		"/goals":                     "/goals?member=ana+b",
		"/goals?open=aside":          "/goals?open=aside&member=ana+b",
		"/networth":                  "/networth?member=ana+b",
		"/debt?view=credit":          "/debt?view=credit&member=ana+b",
		"/debt":                      "/debt",
		"/recurring":                 "/recurring",
		"/recurring?pay=x":           "/recurring?pay=x",
		"/planning":                  "/planning",
		"/settings?view=currencies":  "/settings?view=currencies",
		"/investments?account=broke": "/investments?account=broke",
	} {
		if got := design.ForMember(to, "ana b"); got != want {
			t.Errorf("%s leads to %s, want %s", to, got, want)
		}
		if got := design.ForMember(to, ""); got != to {
			t.Errorf("%s for everyone leads to %s", to, got)
		}
		if design.ShowsMember(to) != (want != to) {
			t.Errorf("%s: %v", to, design.ShowsMember(to))
		}
	}
}

func TestMemberFilterClearsUnknownMemberWithZeroMembers(t *testing.T) {
	var at *router.Context
	loaded := rx.NewEqual[[]design.MemberChoice](nil, nil)
	s := webuitest.New(t).Open(t, "/debt", "/debt?view=credit&member=ghost", func(ctx context.Context, rc *router.Context) h.Node {
		at = rc
		return design.MemberFilter(ctx, rc, loaded.Get)
	}, design.Copy)

	// While not loaded yet (nil slice), keep the query param intact.
	if got := at.PeekQuery(design.MemberKey); got != "ghost" {
		t.Fatalf("nil members must not clear ?member prematurely: got %q", got)
	}

	// Once loaded with 0 members (non-nil empty slice), clear unknown ?member=ghost.
	loaded.Set([]design.MemberChoice{})
	s.WaitFor("unknown member cleared for 0-member household", func() bool {
		return at.PeekQuery(design.MemberKey) == ""
	})
}
