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
