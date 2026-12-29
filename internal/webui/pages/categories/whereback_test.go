// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package categories_test

import (
	"context"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"

	page "github.com/monstercameron/CashFlux/internal/webui/pages/categories"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// A form that another page opened left whoever was done with it on this page. New categories close their drawer, and a
// changed one shows the category: both lead back.
func TestAFormLeadsBackToThePageItCameFrom(t *testing.T) {
	for _, address := range []string{"/categories?open=new", "/categories?edit=food"} {
		for _, press := range []string{"Cancel", "Close"} {
			s := webuitest.New(t).OpenAmong(t, map[string]router.PageFunc{
				"/categories": page.Page(examples()),
				"/budgets":    func(context.Context, *router.Context) h.Node { return h.P(h.T("What you plan")) },
			}, "/budgets", page.Copy)
			s.Router().Navigate(address)
			s.WaitFor("the form", func() bool { return len(s.QueryAll(`[role="dialog"] form`)) > 0 })
			s.Press("button", press)
			s.WaitFor(address+", "+press+": the page it came from", has(s, "What you plan"))
		}
	}
}

func TestBackAfterEditDoesNotReopenEditForm(t *testing.T) {
	for _, action := range []string{"Save changes", "Cancel", "Close"} {
		t.Run(action, func(t *testing.T) {
			s := open(t, examples(), "/categories")
			s.WaitFor("list", has(s, "Food"))
			s.Router().Navigate("/categories?open=food")
			s.WaitFor("category drawer", has(s, "In it"))
			press(s, "Edit")
			s.WaitFor("edit form", has(s, "Edit Food"))
			if action == "Close" {
				s.Press("button", "Close")
			} else {
				press(s, action)
			}
			s.WaitFor("back at category drawer", func() bool {
				return s.Router().PeekQuery("open") == "food" && s.Router().PeekQuery("edit") == ""
			})
			s.Router().Back()
			s.Flush()
			if openID, editID := s.Router().PeekQuery("open"), s.Router().PeekQuery("edit"); openID != "" || editID != "" {
				t.Fatalf("after Back: open=%q edit=%q, want both empty", openID, editID)
			}
		})
	}
}

func TestCancelEditFromRowMenuReturnsToList(t *testing.T) {
	s := open(t, examples(), "/categories")
	s.WaitFor("list", has(s, "Food"))
	s.Press("button", "More for Food")
	s.Press("menuitem", "Edit")
	s.WaitFor("edit form", has(s, "Edit Food"))
	press(s, "Cancel")
	s.WaitFor("drawer closed", func() bool {
		return s.Router().PeekQuery("open") == "" && s.Router().PeekQuery("edit") == "" && len(s.QueryAll(`[role="dialog"]`)) == 0
	})
}
