// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// entries are the names in the menu that is open.
func entries(s *webuitest.Screen) []string {
	var out []string
	for _, entry := range s.QueryAll("[role=menuitem]") {
		out = append(out, strings.TrimSpace(entry.Text()))
	}
	return out
}

func openTracking(t *testing.T, area transactions.API, address string, phone bool) (*webuitest.Screen, func() string) {
	t.Helper()
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, phone)
	build := page.Page(area)
	app := webuitest.New(t)
	var rcRef *router.Context
	s := app.Open(t, "/transactions", address, func(ctx context.Context, rc *router.Context) h.Node {
		rcRef = rc
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	return s, func() string {
		if rcRef == nil {
			return ""
		}
		loc := rcRef.Location(rx.Untracked())
		if loc.RawQuery == "" {
			return loc.Path
		}
		return loc.Path + "?" + loc.RawQuery
	}
}

func TestImportsComeFirstInTheMenu(t *testing.T) {
	s := open(t, page.Example(), "/transactions")
	s.WaitFor("the list", has(s, "Greenleaf Foods"))
	menus := s.QueryAll("header button[aria-haspopup=menu]")
	if len(menus) != 1 {
		t.Fatalf("the page has %d menus beside its button", len(menus))
	}
	s.User.Click(menus[0])
	// On desktop the header button already offers Smart+ import, so the menu omits the duplicate.
	want := []string{"Import a CSV, PDF or photo", "Take an import back"}
	got := entries(s)
	if len(got) < 2 || !slices.Equal(got[:2], want) {
		t.Fatalf("the menu starts with %q, want %q", got, want)
	}
	for _, item := range got {
		if strings.Contains(item, "Smart+") {
			t.Errorf("desktop menu duplicates Smart+ entry: %q", item)
		}
	}
}

func TestSmartImportButtonInHeadAndPhoneMenu(t *testing.T) {
	s := open(t, page.Example(), "/transactions")
	s.WaitFor("the list", has(s, "Greenleaf Foods"))
	buttons := s.QueryAll("header [data-actions] button")
	// Expected order in head actions: [Add transaction], [Import statement], [... menu]
	var labels []string
	for _, b := range buttons {
		labels = append(labels, strings.TrimSpace(b.Text()))
	}
	if len(buttons) != 3 || labels[0] != "Add transaction" || labels[1] != "Import statement" {
		t.Fatalf("head buttons = %q, want Add transaction, Import statement, menu", labels)
	}
	if popup, _ := buttons[2].Attr("aria-haspopup"); popup != "menu" {
		t.Errorf("last head button aria-haspopup = %q, want menu", popup)
	}
	smartBtn := buttons[1]
	if smart, _ := smartBtn.Attr("data-smart"); smart != "true" {
		t.Error("Import statement button lacks data-smart")
	}
	if title, _ := smartBtn.Attr("title"); title != "Reads your bank statement with Smart+" {
		t.Errorf("Import statement title = %q, want Reads your bank statement with Smart+", title)
	}
	if !strings.Contains(smartBtn.Text(), "Import statement") {
		t.Errorf("accessible text %q does not contain Import statement", smartBtn.Text())
	}

	// Phone: no button in head, Smart+ entry is first in menu and appears only once.
	phone, _ := openTracking(t, page.Example(), "/transactions", true)
	phone.WaitFor("the list", has(phone, "Greenleaf Foods"))
	if len(phone.QueryAll("header [data-actions] button#import-smart")) != 0 {
		t.Error("phone head still renders Import statement button")
	}
	phone.User.Click(phone.QueryAll("header button[aria-haspopup=menu]")[0])
	got := entries(phone)
	want := []string{"Import a statement with Smart+", "Import a CSV, PDF or photo", "Take an import back"}
	if len(got) < 3 || !slices.Equal(got[:3], want) {
		t.Fatalf("phone menu starts with %q, want %q", got, want)
	}
	count := 0
	for _, item := range got {
		if strings.Contains(item, "Smart+") {
			count++
		}
	}
	if count != 1 {
		t.Errorf("Smart+ entry appears %d times in phone menu", count)
	}
}

func TestSmartImportCarriesAccountFilterAndHidesForViewer(t *testing.T) {
	// Viewer cannot see Import statement button or menu entries.
	f := examples()
	f.page = func(p *transactions.Page) { p.CanEdit = false }
	viewer := open(t, f, "/transactions")
	viewer.WaitFor("the list", has(viewer, "Greenleaf Foods"))
	if len(viewer.QueryAll("header button#import-smart")) != 0 {
		t.Error("a viewer sees Import statement button")
	}
	viewer.User.Click(viewer.QueryAll("header button[aria-haspopup=menu]")[0])
	for _, item := range entries(viewer) {
		if strings.Contains(item, "Import") {
			t.Errorf("a viewer sees menu entry %q", item)
		}
	}

	// Clicking Import statement with one account filtered navigates with smart=yes&account=checking.
	var last string
	s, getURL := openTracking(t, page.Example(), "/transactions?account=checking", false)
	s.WaitFor("the list", has(s, "Lakeside Design Studio"))
	s.Press("button", "Import statement")
	s.WaitFor("navigation to documents", func() bool {
		last = getURL()
		return strings.HasPrefix(last, "/documents")
	})
	if last != "/documents?open=new&smart=yes&account=checking" {
		t.Errorf("button navigated to %q, want /documents?open=new&smart=yes&account=checking", last)
	}

	// Same via the phone menu entry (where the header button is hidden).
	m, getMenuURL := openTracking(t, page.Example(), "/transactions?account=checking", true)
	m.WaitFor("the list", has(m, "Lakeside Design Studio"))
	m.User.Click(m.QueryAll("header button[aria-haspopup=menu]")[0])
	m.Press("menuitem", "Import a statement with Smart+")
	m.WaitFor("menu navigation to documents", func() bool {
		last = getMenuURL()
		return strings.HasPrefix(last, "/documents")
	})
	if last != "/documents?open=new&smart=yes&account=checking" {
		t.Errorf("menu navigated to %q, want /documents?open=new&smart=yes&account=checking", last)
	}
}

func TestEmptyOffersSmartImportBesideCurrentActions(t *testing.T) {
	f := examples()
	f.page = func(p *transactions.Page) { *p = transactions.Page{Today: p.Today, CanEdit: true, Empty: true} }
	s, getURL := openTracking(t, f, "/transactions", false)
	s.WaitFor("the invitation", has(s, "Add what you paid last", "Add transaction", "Import from your bank"))

	// The empty state offers only Add transaction and Import from your bank (no duplicate Smart+ button).
	var actionButtons []string
	for _, el := range s.QueryAll("a, button") {
		label := strings.TrimSpace(el.Text())
		if label == "Add transaction" || label == "Import from your bank" || label == "Import statement" {
			actionButtons = append(actionButtons, label)
		}
	}
	if strings.Join(actionButtons, "|") != "Add transaction|Import from your bank" {
		t.Fatalf("empty actions = %v, want [Add transaction, Import from your bank]", actionButtons)
	}
	// On the empty state MainWhen hides the header buttons, so Smart+ stays reachable in the header menu.
	more := s.QueryAll(`header button[aria-haspopup="menu"]`)
	if len(more) != 1 {
		t.Fatalf("expected 1 header menu button, got %d", len(more))
	}
	s.User.Click(more[0])
	s.WaitFor("smart import in menu", has(s, "Import a statement with Smart+"))
	s.Press("menuitem", "Import a statement with Smart+")
	s.WaitFor("navigation to smart documents drawer", func() bool {
		return getURL() == "/documents?open=new&smart=yes"
	})
}

func TestTheTransactionsOfOneImportCanBeTakenBack(t *testing.T) {
	link := func(s *webuitest.Screen) string {
		for _, a := range s.QueryAll("a") {
			if strings.TrimSpace(a.Text()) == "Take this import back" {
				href, _ := a.Attr("href")
				return href
			}
		}
		return ""
	}
	f := examples()
	s := open(t, f, "/transactions?document=june")
	s.WaitFor("the way back", func() bool { return link(s) == "/documents?takeback=june" })
	viewer := examples()
	viewer.page = func(p *transactions.Page) { p.CanEdit = false }
	s = open(t, viewer, "/transactions?document=june")
	s.WaitFor("the search", func() bool { return len(s.QueryAll("input[type=search], [role=searchbox]")) > 0 })
	if link(s) != "" {
		t.Error("a viewer is offered to take the import back")
	}
}

func TestImportOpensInPlaceDrawerWithoutNavigating(t *testing.T) {
	var gotSmart bool
	var gotAccount string
	var opened int
	importer := func(ctx context.Context, smart bool, accountID string, onImported, close func()) h.Node {
		opened++
		gotSmart, gotAccount = smart, accountID
		return h.Div(h.ID("in-place-import"), h.T("In-place import drawer"))
	}
	window := observers.NewMocks()
	build := page.WithImporter(page.Example(), page.Receipts{}, nil, importer)
	var rcRef *router.Context
	s := webuitest.New(t).Open(t, "/transactions", "/transactions?account=checking", func(ctx context.Context, rc *router.Context) h.Node {
		rcRef = rc
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	loc := func() string {
		l := rcRef.Location(rx.Untracked())
		if l.RawQuery == "" {
			return l.Path
		}
		return l.Path + "?" + l.RawQuery
	}

	s.WaitFor("the list", has(s, "Lakeside Design Studio"))
	if opened != 0 {
		t.Fatalf("importer called %d times on initial load, want 0", opened)
	}

	// Desktop "Import statement" opens Smart+ drawer in place on /transactions with account preserved.
	s.Press("button", "Import statement")
	s.WaitFor("in-place smart drawer", has(s, "In-place import drawer"))
	if !gotSmart || gotAccount != "checking" {
		t.Errorf("got smart=%v account=%q, want true checking", gotSmart, gotAccount)
	}
	if !strings.HasPrefix(loc(), "/transactions?") || !strings.Contains(loc(), "account=checking") {
		t.Errorf("URL left /transactions or dropped filter: %q", loc())
	}

	// Closing drawer stays on /transactions with account filter intact.
	s.Press("button", "Close")
	s.WaitFor("drawer closed", func() bool { return !strings.Contains(loc(), "open=import") })
	if loc() != "/transactions?account=checking" {
		t.Errorf("URL after close = %q, want /transactions?account=checking", loc())
	}

	// Menu "Import a CSV, PDF or photo" opens non-Smart drawer in place.
	s.User.Click(s.QueryAll("header button[aria-haspopup=menu]")[0])
	s.Press("menuitem", "Import a CSV, PDF or photo")
	s.WaitFor("in-place file drawer", has(s, "In-place import drawer"))
	if gotSmart || gotAccount != "checking" {
		t.Errorf("file import got smart=%v account=%q, want false checking", gotSmart, gotAccount)
	}
	if !strings.HasPrefix(loc(), "/transactions?") || !strings.Contains(loc(), "account=checking") {
		t.Errorf("URL left /transactions: %q", loc())
	}
}
