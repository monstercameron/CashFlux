// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package rules_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	engine "github.com/monstercameron/CashFlux/internal/rules"
)

func TestDeletedCategoryFactUsesCopyKey(t *testing.T) {
	app, api := empty(t)
	kerneltest.Seed(t, app.Fixture, kernel.Rules, engine.Rule{ID: "gone-rule", Match: "Ghost", SetCategoryID: "missing"})
	s := open(t, app, api, "/rules")
	s.WaitFor("gone category text", has(s, "Goes to a category that is gone"))
	if strings.Contains(s.Text(), "web.rules.does.gone") {
		t.Fatalf("rendered raw copy key in page text:\n%s", s.Text())
	}
}

func TestMerchantNameHrefKeepsNamesView(t *testing.T) {
	app, api := empty(t)
	kerneltest.Seed(t, app.Fixture, kernel.PayeeAliases, domain.PayeeAlias{ID: "a1", RawPayee: "SQ *COFFEE", Display: "Coffee"})
	s := open(t, app, api, "/rules?view=names")
	s.WaitFor("merchant link", func() bool {
		return len(s.QueryAll(`a[href="/rules?open=a1&view=names"]`)) == 1
	})
}

func TestViewerDirectDrawerURLsRefused(t *testing.T) {
	app, api := household(t, uber())
	app.Identity.Become(domain.RoleViewer)
	for _, addr := range []string{"/rules?open=new", "/rules?edit=uber", "/rules?apply=uber", "/rules?open=past", "/rules?open=order", "/rules?view=names&open=new"} {
		t.Run(addr, func(t *testing.T) {
			s := open(t, app, api, addr)
			s.WaitFor("view-only message", func() bool {
				dialogs := s.QueryAll(`[role="dialog"]`)
				return len(dialogs) == 1 && strings.Contains(dialogs[0].Text(), "You can look at this page, but not change it.")
			})
			if strings.Contains(s.Text(), "This could not be loaded") {
				t.Errorf("viewer saw 'This could not be loaded' at %s", addr)
			}
			if len(s.QueryAll(`[role="dialog"] form`)) > 0 {
				t.Errorf("viewer should not see an edit form at %s", addr)
			}
		})
	}
}

func TestCurrencySelectOmitsChooseOne(t *testing.T) {
	app, api := empty(t)
	for _, code := range []string{"EUR", "GBP", "CAD", "JPY", "AUD"} {
		kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{ID: "acc-" + code, Name: code, Currency: code})
	}
	s := open(t, app, api, "/rules?open=new")
	s.WaitFor("rule form", has(s, "When a transaction says"))
	s.Press("button", "Only when")
	s.WaitFor("currency select", func() bool { return s.Field("Currency") != nil })
	if strings.Contains(s.Field("Currency").Text(), "Choose one") {
		t.Errorf("currency select should not show redundant 'Choose one': %q", s.Field("Currency").Text())
	}
}

func TestSuggestionAndTroubleButtonsHaveEntityLabels(t *testing.T) {
	app, api := empty(t)
	kerneltest.Seed(t, app.Fixture, kernel.Rules, engine.Rule{ID: "gone-rule", Match: "Ghost", SetCategoryID: "missing"})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		spent("t1", 1, "Coffee", "out", 500),
		spent("t2", 2, "Coffee", "out", 500),
		spent("t3", 3, "Coffee", "out", 500),
	)
	s := open(t, app, api, "/rules")
	s.WaitFor("trouble aria-label", func() bool {
		return len(s.QueryAll(`[aria-label="Choose another: Ghost"]`)) == 1
	})
	s.WaitFor("suggestion aria-labels", func() bool {
		return len(s.QueryAll(`button[aria-label="Add: Coffee"]`)) == 1 &&
			len(s.QueryAll(`button[aria-label="Not now: Coffee"]`)) == 1
	})
}

func TestMerchantNamesTabShowsAddButtonAfterTabSwitch(t *testing.T) {
	app, api := empty(t)
	s := open(t, app, api, "/rules")
	s.WaitFor("rules tab", has(s, "Merchant names"))
	s.Press("tab", "Merchant names")
	s.WaitFor("add a name button", func() bool {
		return len(s.QueryAll(`button`)) > 0 && has(s, "Add a name")()
	})
}

func TestUntouchedTagWithCommaStaysWhole(t *testing.T) {
	app, api := empty(t)
	kerneltest.Seed(t, app.Fixture, kernel.Rules, engine.Rule{ID: "trip", Match: "Hotel", SetTags: []string{"Paris, 2026"}})
	s := open(t, app, api, "/rules?edit=trip")
	s.WaitFor("rule form", has(s, "Save changes"))
	s.Fill("When a transaction says", "Hotel Paris")
	s.Press("button", "Save changes")
	s.WaitFor("saved", has(s, "Changes saved"))
	got := kerneltest.All(t, app.Fixture, kernel.Rules)
	if len(got) != 1 || !slices.Equal(got[0].SetTags, []string{"Paris, 2026"}) {
		t.Fatalf("rule tags = %q, want [\"Paris, 2026\"]", got[0].SetTags)
	}
}
