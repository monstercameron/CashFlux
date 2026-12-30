// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/dashboard"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

const (
	showOnHome  = "Show on Home"
	takeOffHome = "Take off Home"
	filtersOpen = "/transactions?q=corner&open=filters"
)

// savedCorner is the household with the search for "corner" saved as "Eating in".
func savedCorner(t *testing.T) (*webuitest.App, transactions.API) {
	t.Helper()
	app := household(t)
	area := transactions.New(app.Kernel)
	if _, err := area.SaveView(t.Context(), "v", "Eating in", transactions.View{Search: "corner"}); err != nil {
		t.Fatal(err)
	}
	return app, area
}

func withHome(t *testing.T, app *webuitest.App, home page.Home) *webuitest.Screen {
	t.Helper()
	return app.Open(t, "/transactions", filtersOpen, page.New(transactions.New(app.Kernel), page.Receipts{}, home), page.Copy)
}

// offers waits until the button beside "Forget this view" has this name, and only this one.
func offers(s *webuitest.Screen, name, not string) {
	s.WaitFor("the button "+name, func() bool { return has(s, "Forget this view", name)() && without(s, not)() })
}

func pinned(t *testing.T, app *webuitest.App) []string {
	t.Helper()
	ids, err := dashboard.New(app.Kernel).PinnedViews(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

func TestShowAViewOnHome(t *testing.T) {
	app, _ := savedCorner(t)
	s := withHome(t, app, dashboard.New(app.Kernel))
	offers(s, showOnHome, takeOffHome)
	s.Press("button", showOnHome)
	offers(s, takeOffHome, showOnHome)
	s.WaitFor("the message", has(s, "Shows on Home"))
	if got := pinned(t, app); !slices.Equal(got, []string{"v"}) {
		t.Errorf("on Home: %q", got)
	}
	s.Press("button", "Undo")
	offers(s, showOnHome, takeOffHome)
	if got := pinned(t, app); len(got) != 0 {
		t.Errorf("on Home after Undo: %q", got)
	}
}

func TestTakeAViewOffHome(t *testing.T) {
	app, _ := savedCorner(t)
	home := dashboard.New(app.Kernel)
	if _, err := home.PinView(t.Context(), "us:tile", "v", "Eating in"); err != nil {
		t.Fatal(err)
	}
	s := withHome(t, app, home)
	offers(s, takeOffHome, showOnHome)
	s.Press("button", takeOffHome)
	offers(s, showOnHome, takeOffHome)
	s.WaitFor("the message", has(s, "Taken off Home"))
	if got := pinned(t, app); len(got) != 0 {
		t.Errorf("on Home: %q", got)
	}
	s.Press("button", "Undo")
	offers(s, takeOffHome, showOnHome)
	if got := pinned(t, app); !slices.Equal(got, []string{"v"}) {
		t.Errorf("on Home after Undo: %q", got)
	}
}

// A tile that is hidden on Home does not show there, so the button brings it back.
func TestShowAHiddenTileAgain(t *testing.T) {
	app, _ := savedCorner(t)
	home := dashboard.New(app.Kernel)
	if _, err := home.PinView(t.Context(), "us:tile", "v", "Eating in"); err != nil {
		t.Fatal(err)
	}
	if _, err := home.SetHidden(t.Context(), []string{"us:tile"}, true); err != nil {
		t.Fatal(err)
	}
	s := withHome(t, app, home)
	offers(s, showOnHome, takeOffHome)
	s.Press("button", showOnHome)
	offers(s, takeOffHome, showOnHome)
	if got := pinned(t, app); !slices.Equal(got, []string{"v"}) {
		t.Errorf("on Home: %q", got)
	}
}

// The tile belongs to the view and not to its name.
func TestAViewOnHomeGetsAnotherName(t *testing.T) {
	app, area := savedCorner(t)
	s := withHome(t, app, dashboard.New(app.Kernel))
	s.Press("button", showOnHome)
	offers(s, takeOffHome, showOnHome)
	if _, err := area.SaveView(t.Context(), "v", "Lunch", transactions.View{Search: "corner"}); err != nil {
		t.Fatal(err)
	}
	s = withHome(t, app, dashboard.New(app.Kernel))
	s.WaitFor("the new name", has(s, "Lunch"))
	offers(s, takeOffHome, showOnHome)
	s.Press("button", takeOffHome)
	offers(s, showOnHome, takeOffHome)
}

// Home says that the view is gone and offers to delete the tile, so forgetting leaves the tile alone.
// Undo brings back the view, and it still shows there.
func TestForgetAViewThatIsOnHome(t *testing.T) {
	app, _ := savedCorner(t)
	s := withHome(t, app, dashboard.New(app.Kernel))
	s.Press("button", showOnHome)
	offers(s, takeOffHome, showOnHome)
	s.Press("button", "Forget this view")
	s.WaitFor("no button for a view that is gone", func() bool {
		return has(s, "View forgotten")() && without(s, "Forget this view")() && without(s, takeOffHome)() && without(s, showOnHome)()
	})
	if got := pinned(t, app); !slices.Equal(got, []string{"v"}) {
		t.Errorf("on Home: %q", got)
	}
	s.Press("button", "Undo")
	offers(s, takeOffHome, showOnHome)
}

func TestAViewerCannotChangeHome(t *testing.T) {
	app, _ := savedCorner(t)
	home := dashboard.New(app.Kernel)
	if _, err := home.PinView(t.Context(), "us:tile", "v", "Eating in"); err != nil {
		t.Fatal(err)
	}
	app.Identity.Become(domain.RoleViewer)
	s := withHome(t, app, home)
	s.WaitFor("the view in use", has(s, "Forget this view"))
	if !without(s, showOnHome)() || !without(s, takeOffHome)() {
		t.Error("a viewer can change Home")
	}
}

// Somebody may lose the right to change things while the page is open.
func TestHomeRefusesTheView(t *testing.T) {
	app, _ := savedCorner(t)
	s := withHome(t, app, dashboard.New(app.Kernel))
	offers(s, showOnHome, takeOffHome)
	app.Identity.Become(domain.RoleViewer)
	s.Press("button", showOnHome)
	s.WaitFor("why not", has(s, "but not change them"))
	if !without(s, "Shows on Home")() || !without(s, takeOffHome)() {
		t.Errorf("the page says it worked: %s", s.Text())
	}
	if len(kerneltest.All(t, app.Fixture, kernel.Placements)) != 0 {
		t.Error("Home was changed")
	}
}

// noHome is a Home that cannot be read.
type noHome struct{ page.Home }

func (noHome) PinnedViews(context.Context) ([]string, error) { return nil, errors.New("unreadable") }

// The page works without Home, only without the button.
func TestWithoutHome(t *testing.T) {
	for name, home := range map[string]page.Home{"none": nil, "one that cannot be read": noHome{}} {
		app, _ := savedCorner(t)
		s := withHome(t, app, home)
		s.WaitFor("the view in use", has(s, "Forget this view", "Corner Market"))
		if strings.Contains(s.Text(), showOnHome) || strings.Contains(s.Text(), takeOffHome) {
			t.Errorf("%s: the page offers it", name)
		}
	}
}

// A link that names a member who left the household opens the saved view for everybody.
func TestASavedViewOfAMemberWhoLeftOpens(t *testing.T) {
	app, _ := savedCorner(t)
	s := app.Open(t, "/transactions", "/transactions?saved=v&member=gone", page.Page(transactions.New(app.Kernel)), page.Copy)
	s.WaitFor("the saved view", has(s, "Corner"))
	if text := s.Text(); strings.Contains(text, "no longer exists") {
		t.Errorf("the page says %q", text)
	}
}
