// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package planning_test

import (
	"context"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"
	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/planning"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func (b *books) openWithWidth(t *testing.T, address string, roomy bool) *webuitest.Screen {
	t.Helper()
	window := observers.NewMocks()
	window.SetMediaQuery("(min-width: "+ds.Value("--fw-bp-split")+")", roomy)
	build := page.Page(b)
	return b.app.Open(t, "/planning", address, func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
}

func TestUnifiedOpeningHeaderAndTabs(t *testing.T) {
	t.Run("desktop", func(t *testing.T) {
		b := household(t)
		b.retirement = func(v *planning.Retirement) { v.CountsFromToday = true }
		s := b.openWithWidth(t, "/planning", true)

		says(t, s, "You would be down to $754 on Feb 3, 2027")
		if len(s.QueryAll(`header[data-opening-head="true"]`)) != 1 {
			t.Fatalf("expected header[data-opening-head=true], got %d", len(s.QueryAll(`header[data-opening-head="true"]`)))
		}
		if len(s.QueryAll("header [data-lead] [data-answer]")) != 1 || len(s.QueryAll("[data-answer]")) != 1 {
			t.Errorf("cash answer placement wrong: header=%d total=%d", len(s.QueryAll("header [data-lead] [data-answer]")), len(s.QueryAll("[data-answer]")))
		}
		if len(s.QueryAll(`[role="tabpanel"] [data-answer]`)) != 0 {
			t.Error("answer must not be inside tabpanel")
		}
		if len(s.QueryAll("header [data-subrow] [data-links] a")) == 0 {
			t.Error("expected cash opening links in header sub-row")
		}
		if len(s.QueryAll("header [data-actions] a, header [data-actions] button")) != 0 {
			t.Error("expected no header actions on Cash tab")
		}

		s.Press("tab", "Purchase")
		says(t, s, "You can spend $1,284 until Dec 31.")
		if len(s.QueryAll("header [data-lead] [data-answer]")) != 1 || len(s.QueryAll("[data-answer]")) != 1 {
			t.Errorf("purchase answer placement wrong: header=%d total=%d", len(s.QueryAll("header [data-lead] [data-answer]")), len(s.QueryAll("[data-answer]")))
		}
		if strings.Contains(s.Text(), "You would be down to $754") {
			t.Error("stale cash answer remained after switching to Purchase")
		}

		s.Press("tab", "Year ahead")
		says(t, s, "Your net worth would be about $55,890 in December 2027.")
		if len(s.QueryAll("header [data-lead] [data-answer]")) != 1 || len(s.QueryAll("[data-answer]")) != 1 {
			t.Errorf("year answer placement wrong: header=%d total=%d", len(s.QueryAll("header [data-lead] [data-answer]")), len(s.QueryAll("[data-answer]")))
		}
		if actions := s.QueryAll("header [data-actions] a, header [data-actions] button"); len(actions) != 1 || actions[0].Text() != "Add plan" {
			t.Errorf("expected Add plan in header actions on Year tab, got %d", len(actions))
		}

		s.Press("tab", "Retirement")
		says(t, s, "after you stop working in 2051.")
		if len(s.QueryAll("header [data-lead] [data-answer]")) != 1 || len(s.QueryAll("[data-answer]")) != 1 {
			t.Errorf("retirement answer placement wrong: header=%d total=%d", len(s.QueryAll("header [data-lead] [data-answer]")), len(s.QueryAll("[data-answer]")))
		}
		if len(s.QueryAll("header #moving")) != 0 || len(s.QueryAll("[data-page] ul #moving")) != 1 {
			t.Error("retirement attention must render below the desktop header, not inside it")
		}
		if len(s.QueryAll("header [data-actions] a, header [data-actions] button")) != 0 {
			t.Error("expected no header actions on Retirement tab")
		}
	})

	t.Run("narrow", func(t *testing.T) {
		s := household(t).openWithWidth(t, "/planning", false)
		says(t, s, "You would be down to $754 on Feb 3, 2027")
		if len(s.QueryAll(`header[data-opening-head="false"]`)) != 1 {
			t.Fatalf("expected header[data-opening-head=false], got %d", len(s.QueryAll(`header[data-opening-head="false"]`)))
		}
		if len(s.QueryAll("header [data-lead], header [data-answer], header [data-subrow]")) != 0 {
			t.Error("narrow header must not contain desktop unified opening parts")
		}
		if len(s.QueryAll("[data-page] [data-answer]")) != 1 || len(s.QueryAll(`[role="tabpanel"] [data-answer]`)) != 0 {
			t.Error("narrow page must render one answer below header and outside tabpanel")
		}

		s.Press("tab", "Year ahead")
		says(t, s, "Your net worth would be about $55,890 in December 2027.")
		if len(s.QueryAll("[data-answer]")) != 1 || len(s.QueryAll("header [data-answer]")) != 0 {
			t.Error("narrow tab switch must keep one answer below header")
		}
	})
}
