// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/storage"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/activity"
	homes "github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/menu"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/webui/design"
)

// did is what a command answers.
type did = func(context.Context) (kernel.Receipt, error)

// aSetting is a change of one setting and the page where a person sees it.
type aSetting struct {
	at     string
	before func(t *testing.T, c *lived) // what has to be there first
	change func(t *testing.T, c *lived) did
}

// lookFields are the parts of the look, each with another value than the standard. A part that is not here
// fails TestNoSettingIsForgotten.
var lookFields = map[string]func(*settings.Look){
	"Theme": func(l *settings.Look) { l.Theme = "carbon" }, "Accent": func(l *settings.Look) { l.Accent = "#3f7fc4" },
	"Scale": func(l *settings.Look) { l.Scale = 125 }, "Compact": func(l *settings.Look) { l.Compact = true },
	"Corners": func(l *settings.Look) { l.Corners = settings.CornersRound }, "Typeface": func(l *settings.Look) { l.Typeface = settings.TypefaceSerif },
	"Still": func(l *settings.Look) { l.Still = true },
	"Own": func(l *settings.Look) {
		l.Own = &settings.OwnColours{
			Light: settings.Palette{Page: "#ffffff", Panel: "#ffffff", Text: "#000000", Quiet: "#444444", MoneyIn: "#006400", Wrong: "#8b0000"},
			Dark:  settings.Palette{Page: "#000000", Panel: "#111111", Text: "#ffffff", Quiet: "#bbbbbb", MoneyIn: "#90ee90", Wrong: "#ffa0a0"},
		}
	},
}

func ownGroup(name string) menu.Draft {
	return menu.Draft{ID: "mine", Name: name, Entries: []menu.DraftEntry{{ID: "debt"}, {ID: "goals"}}}
}

// theSettings are the commands on settings and on the menu, by the name of the area and the method. SetLook is
// tried once for each part of the look.
func theSettings() map[string]aSetting {
	simple := func(at string, do func(*lived) did) aSetting {
		return aSetting{at: at, change: func(_ *testing.T, c *lived) did { return do(c) }}
	}
	grouped := func(t *testing.T, c *lived) {
		done(t, func(ctx context.Context) (kernel.Receipt, error) { return c.host.Menu.AddGroup(ctx, ownGroup("Mine")) })
	}
	unseen := func(t *testing.T, c *lived) {
		done(t, func(ctx context.Context) (kernel.Receipt, error) {
			return c.host.Menu.Hide(ctx, menu.Place{Group: firstGroup(t, c)}, true)
		})
	}
	ofGroup := func(do func(ctx context.Context, m menu.API, group menu.Group) (kernel.Receipt, error)) aSetting {
		return aSetting{at: "/", change: func(t *testing.T, c *lived) did {
			all := must[menu.Menu](t)(c.host.Menu.Menu(t.Context()))
			return func(ctx context.Context) (kernel.Receipt, error) {
				return do(ctx, c.host.Menu, all.Groups[len(all.Groups)-1])
			}
		}}
	}
	out := map[string]aSetting{
		"Settings.SetRate": {at: "/settings?view=currencies", change: func(t *testing.T, c *lived) did {
			edit := settings.RateEdit{RateDraft: settings.RateDraft{Code: "EUR", Worth: "1.2", Day: dayOf(2026, 3, 18)}, Stamp: rateOf(t, c, "EUR").Stamp}
			return func(ctx context.Context) (kernel.Receipt, error) { return c.host.Settings.SetRate(ctx, edit) }
		}},
		"Settings.RemoveRate": {at: "/settings?view=currencies", change: func(t *testing.T, c *lived) did {
			stamp := rateOf(t, c, "EUR").Stamp
			return func(ctx context.Context) (kernel.Receipt, error) {
				return c.host.Settings.RemoveRate(ctx, "EUR", stamp)
			}
		}},
		"Settings.SaveProposals": {at: "/settings?view=currencies", change: func(t *testing.T, c *lived) did {
			all := []settings.Proposal{{Code: "EUR", Worth: livedRate("1.3"), Base: "USD", Day: dayOf(2026, 3, 18), Stamp: rateOf(t, c, "EUR").Stamp}}
			return func(ctx context.Context) (kernel.Receipt, error) { return c.host.Settings.SaveProposals(ctx, all) }
		}},
		"Settings.SetBase": {at: "/settings?view=currencies", change: func(t *testing.T, c *lived) did {
			draft := settings.BaseDraft{Code: "EUR"}
			change := must[settings.BaseChange](t)(c.host.Settings.PreviewBase(t.Context(), draft))
			return func(ctx context.Context) (kernel.Receipt, error) {
				return c.host.Settings.SetBase(ctx, draft, change.Stamp)
			}
		}},
		"Settings.SetWeekStart": simple("/settings?view=calendar", func(c *lived) did {
			return func(ctx context.Context) (kernel.Receipt, error) {
				return c.host.Settings.SetWeekStart(ctx, settings.WeekMonday)
			}
		}),
		"Settings.SetPayday": simple("/settings?view=calendar", func(c *lived) did {
			return func(ctx context.Context) (kernel.Receipt, error) {
				return c.host.Settings.SetPayday(ctx, dayOf(2026, 3, 13))
			}
		}),
		"Settings.SetDateStyle": simple("/settings?view=calendar", func(c *lived) did {
			return func(ctx context.Context) (kernel.Receipt, error) { return c.host.Settings.SetDateStyle(ctx, "iso") }
		}),
		"Settings.SetLanguage": simple("/budgets", func(c *lived) did {
			return func(ctx context.Context) (kernel.Receipt, error) { return c.host.Settings.SetLanguage(ctx, "es") }
		}),
		"Settings.SetPageHidden": simple("/debt", func(c *lived) did {
			return func(ctx context.Context) (kernel.Receipt, error) {
				return c.host.Settings.SetPageHidden(ctx, "debt", true)
			}
		}),
		"Settings.AddField": simple("/settings?view=fields", func(c *lived) did { return addField(c, "Branch") }),
		"Settings.EditField": {at: "/settings?view=fields", before: withField, change: func(t *testing.T, c *lived) did {
			field := must[settings.Fields](t)(c.host.Settings.Fields(t.Context())).Groups[0].Fields[0]
			edit := settings.FieldEdit{FieldDraft: field.FieldDraft, Stamp: field.Stamp}
			edit.Name = "Office"
			return func(ctx context.Context) (kernel.Receipt, error) { return c.host.Settings.EditField(ctx, edit) }
		}},
		"Settings.RemoveField": {at: "/settings?view=fields", before: withField, change: func(_ *testing.T, c *lived) did {
			return func(ctx context.Context) (kernel.Receipt, error) { return c.host.Settings.RemoveField(ctx, "f-new") }
		}},
		"Settings.SwitchAlert": simple("/settings?view=alerts", func(c *lived) did {
			return func(ctx context.Context) (kernel.Receipt, error) {
				return c.host.Settings.SwitchAlert(ctx, settings.AlertBudgets, false)
			}
		}),
		"Settings.SetAlert": {at: "/settings?view=alerts", change: func(t *testing.T, c *lived) did {
			limit := money.New(25000, "USD")
			var stamp kernel.Stamp
			for _, rule := range must[settings.Alerts](t)(c.host.Settings.Alerts(t.Context())).Rules {
				if rule.Kind == settings.AlertLow {
					stamp = rule.Stamp
				}
			}
			return func(ctx context.Context) (kernel.Receipt, error) {
				return c.host.Settings.SetAlert(ctx, settings.AlertEdit{Kind: settings.AlertLow, On: true, Limit: &limit, Stamp: stamp})
			}
		}},
		"Settings.SetQuiet": simple("/settings?view=alerts", func(c *lived) did {
			return func(ctx context.Context) (kernel.Receipt, error) {
				return c.host.Settings.SetQuiet(ctx, settings.Quiet{On: true, From: 1320, Until: 420})
			}
		}),
		"Settings.SetAge": simple("/settings?open=ages&view=alerts", func(c *lived) did {
			return func(ctx context.Context) (kernel.Receipt, error) { return c.host.Settings.SetAge(ctx, "checking", 90) }
		}),
		"Settings.SetAILimit": simple("/settings?view=ai", func(c *lived) did {
			limit := money.New(1050, "USD")
			return func(ctx context.Context) (kernel.Receipt, error) { return c.host.Settings.SetAILimit(ctx, &limit) }
		}),
		"Settings.SetAIText": simple("/settings?view=ai", func(c *lived) did {
			return func(ctx context.Context) (kernel.Receipt, error) {
				return c.host.Settings.SetAIText(ctx, settings.AIText{Instructions: "Be short.", Facts: []string{"Rent is due on the 1st"}})
			}
		}),

		"Menu.Hide": ofGroup(func(ctx context.Context, m menu.API, group menu.Group) (kernel.Receipt, error) {
			return m.Hide(ctx, menu.Place{Group: group.ID}, true)
		}),
		"Menu.Favourite": ofGroup(func(ctx context.Context, m menu.API, group menu.Group) (kernel.Receipt, error) {
			return m.Favourite(ctx, menu.Place{Group: group.ID}, true)
		}),
		"Menu.Move": ofGroup(func(ctx context.Context, m menu.API, group menu.Group) (kernel.Receipt, error) {
			return m.Move(ctx, menu.Place{Group: group.ID, Entry: group.Entries[0].ID}, group.Entries[1].ID)
		}),
		"Menu.Arrange": ofGroup(func(ctx context.Context, m menu.API, group menu.Group) (kernel.Receipt, error) {
			return m.Arrange(ctx, group.ID, menu.Tiles)
		}),
		"Menu.AddGroup": ofGroup(func(ctx context.Context, m menu.API, _ menu.Group) (kernel.Receipt, error) {
			return m.AddGroup(ctx, ownGroup("Mine"))
		}),
	}
	with := func(before func(*testing.T, *lived), s aSetting) aSetting { s.before = before; return s }
	out["Menu.ShowAll"] = with(unseen, ofGroup(func(ctx context.Context, m menu.API, _ menu.Group) (kernel.Receipt, error) { return m.ShowAll(ctx, "") }))
	out["Menu.EditGroup"] = with(grouped, ofGroup(func(ctx context.Context, m menu.API, _ menu.Group) (kernel.Receipt, error) {
		return m.EditGroup(ctx, ownGroup("Ours"))
	}))
	out["Menu.RemoveGroup"] = with(grouped, ofGroup(func(ctx context.Context, m menu.API, _ menu.Group) (kernel.Receipt, error) {
		return m.RemoveGroup(ctx, "mine")
	}))
	out["Menu.Reset"] = with(grouped, ofGroup(func(ctx context.Context, m menu.API, _ menu.Group) (kernel.Receipt, error) { return m.Reset(ctx) }))
	for name, put := range lookFields {
		out["Settings.SetLook/"+name] = aSetting{at: "/settings?view=appearance", change: func(t *testing.T, c *lived) did {
			look := must[settings.Appearance](t)(c.host.Settings.Appearance(t.Context())).Look
			put(&look)
			return func(ctx context.Context) (kernel.Receipt, error) { return c.host.Settings.SetLook(ctx, look) }
		}}
	}
	return out
}

func must[T any](t *testing.T) func(T, error) T {
	return func(value T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
}

func done(t *testing.T, do did) kernel.Receipt {
	t.Helper()
	receipt := must[kernel.Receipt](t)(do(t.Context()))
	if !receipt.Changed() {
		t.Fatal("nothing changed")
	}
	return receipt
}

func firstGroup(t *testing.T, c *lived) string {
	return must[menu.Menu](t)(c.host.Menu.Menu(t.Context())).Groups[0].ID
}

func rateOf(t *testing.T, c *lived, code string) settings.Rate {
	t.Helper()
	rates := must[settings.Currencies](t)(c.host.Settings.Currencies(t.Context())).Rates
	i := slices.IndexFunc(rates, func(r settings.Rate) bool { return r.Code == code })
	if i < 0 {
		t.Fatalf("%s is not listed", code)
	}
	return rates[i]
}

func addField(c *lived, name string) did {
	return func(ctx context.Context) (kernel.Receipt, error) {
		return c.host.Settings.AddField(ctx, settings.FieldDraft{ID: "f-new", For: "account", Name: name, Kind: settings.FieldText})
	}
}

func withField(t *testing.T, c *lived) { done(t, addField(c, "Branch")) }

// saved is the household as it is written to the device.
func (c *lived) saved(t *testing.T) []byte {
	t.Helper()
	return must[[]byte](t)(store.Export(must[store.Dataset](t)(c.state.Store().Snapshot())))
}

// seen is everything a person has of the app: the page with its styles, and what the browser keeps for the
// next start.
func (s *livedScreen) seen() string {
	s.settle()
	lang, _ := s.env.Storage().RawGet(storage.AreaLocal, "cashflux.lang")
	page := partNames.ReplaceAllStringFunc(s.HTML(), func(id string) string { return partNumbers.ReplaceAllString(id, "-0") })
	page = strings.ReplaceAll(countedUp.ReplaceAllString(page, "$1"), " selected>", ">")
	page = noMessages.ReplaceAllString(tabStop.ReplaceAllString(page, ""), "")
	for _, list := range s.QueryAll("select") {
		page += "\n" + list.Value() // what is chosen is no part of the source
	}
	return "keeps " + lang + "\nspeaks " + design.Language() + "\n" + strings.ReplaceAll(page, "><", ">\n<")
}

// The parts of a page are numbered as they are made, so another drawing has other numbers.
var (
	partNames   = regexp.MustCompile(`\s(?:id|for|name|data-walk|data-menu|data-showpiece|aria-[a-z]+)="[^"]*"`)
	partNumbers = regexp.MustCompile(`-\d+`)
	// Where Tab stops in a row of buttons is the last one that was pressed or drawn.
	tabStop = regexp.MustCompile(` tabindex="[^"]*"`)
	// The place for messages stands at the end of the document, before the drawer of a page or after it: whichever
	// was drawn first. That depends on how soon the page has its data. Nobody notices, because the design says what
	// lies above what (--fw-z-toast and --fw-z-overlay).
	noMessages = regexp.MustCompile(`<div[^>]* id="kit-toaster-\d+"[^>]*></div>`)
	// An amount that counted up when its page came has two elements more around it.
	countedUp = regexp.MustCompile(`<span class="[^"]*"><span class="[^"]*" data-covered="false">([^<]*)</span></span>`)
)

// settledHome is the one of the check, with somebody who uses the app and a service that can be asked.
func settledHome(t *testing.T) *lived { return settledIn(t, livedBooks()) }

func settledIn(t *testing.T, books store.Dataset) *lived {
	c := newLivedWith(t, books, dayOf(2026, 3, 18).Add(12*time.Hour), noAnswer{})
	page := must[homes.Page](t)(c.host.Household.Page(t.Context(), homes.View{}))
	if err := c.host.Household.Use(t.Context(), page.People[0].ID, ""); err != nil {
		t.Fatal(err)
	}
	return c
}

// noAnswer is an AI service that nobody asks here.
type noAnswer struct{ device.AIService }

// wide opens an address in a window with room for the menu.
func (c *lived) wide(t *testing.T, address string) *livedScreen {
	return c.openOn(t, address, "en", func(env *testkit.Env) {
		env.Observers().SetMediaQuery("(min-width: "+ds.Value("--fw-bp-split")+")", true)
	})
}

// undo takes a change back from Activity, or puts one back that was undone.
func (c *lived) undo(t *testing.T, id string) kernel.Receipt {
	t.Helper()
	plan := must[activity.Plan](t)(c.host.Activity.Plan(t.Context(), id))
	if plan.Blocked != activity.NotBlocked {
		t.Fatalf("Activity refuses it: %s", plan.BlockedBy)
	}
	return must[kernel.Receipt](t)(c.host.Activity.Undo(t.Context(), id, plan.Stamp))
}

// Every setting is seen at once, and gone at once when it is taken back: with the Undo right after, from
// Activity, with Redo, in another window, after another copy of the household was brought in, and after a
// reload. Nothing that the app keeps beside the stored value may stay behind.
func TestEverySettingFollowsItsUndo(t *testing.T) {
	all := theSettings()
	for _, name := range slices.Sorted(maps.Keys(all)) {
		t.Run(name, func(t *testing.T) {
			spoken := design.Language()
			t.Cleanup(func() { design.SetLanguage(spoken) })
			c, s := settledHome(t), all[name]
			if s.before != nil {
				s.before(t, c)
			}
			screen := c.wide(t, s.at)
			was, wasSaved := screen.seen(), c.saved(t)
			reloaded := func(when, want string) {
				t.Helper()
				again := c.wide(t, s.at)
				differ(t, when+", after a reload", want, again.seen())
			}

			receipt := done(t, s.change(t, c))
			is, isSaved := screen.seen(), c.saved(t)
			if is == was {
				t.Fatalf("nobody sees it on %s", s.at)
			}
			reloaded("changed", is)
			undone := must[kernel.Receipt](t)(c.host.Kernel.Undo(t.Context(), receipt))
			differ(t, "undone right after", was, screen.seen())
			must[kernel.Receipt](t)(c.host.Kernel.Undo(t.Context(), undone))
			differ(t, "put back right after", is, screen.seen())

			c.undo(t, receipt.EntryID)
			differ(t, "undone from Activity", was, screen.seen())
			reloaded("undone from Activity", was)
			c.undo(t, receipt.EntryID)
			differ(t, "put back from Activity", is, screen.seen())
			reloaded("put back from Activity", is)

			for when, bring := range map[string]func(*lived, []byte) error{
				"in another window": func(to *lived, raw []byte) error { _, err := to.device.Follow(t.Context(), raw); return err },
				"brought in":        func(to *lived, raw []byte) error { return to.device.Enter(t.Context(), raw) },
			} {
				other := settledHome(t)
				must[bool](t)(true, other.device.Enter(t.Context(), wasSaved))
				window := other.wide(t, s.at)
				differ(t, when+", before", was, window.seen())
				must[bool](t)(true, bring(other, isSaved))
				differ(t, when, is, window.seen())
				must[bool](t)(true, bring(other, wasSaved))
				differ(t, when+", taken back", was, window.seen())
			}
		})
	}
}

// differ says in which lines a person sees something else than they should.
func differ(t *testing.T, when, want, got string) {
	t.Helper()
	if want == got {
		return
	}
	a, b := strings.Split(want, "\n"), strings.Split(got, "\n")
	short := func(from, without []string) string {
		var out []string
		for _, line := range from {
			if !slices.Contains(without, line) && len(out) < 4 {
				out = append(out, line[:min(len(line), 400)])
			}
		}
		return strings.Join(out, "\n    ")
	}
	missing, more := short(a, b), short(b, a)
	if missing == "" && more == "" {
		missing, more = firstPlace(a, b), firstPlace(b, a)
	}
	t.Errorf("%s, it does not follow:\n  missing\n    %s\n  too much\n    %s", when, missing, more)
}

// firstPlace shows lines where it first differs from other, for two pages that have the same lines in another
// order or another number of times.
func firstPlace(lines, other []string) string {
	at := 0
	for at < min(len(lines), len(other)) && lines[at] == other[at] {
		at++
	}
	out := []string{fmt.Sprintf("the same lines in another order or number, %d of them, from line %d:", len(lines), at+1)}
	for _, line := range lines[max(0, at-3):min(len(lines), at+5)] {
		out = append(out, line[:min(len(line), 300)])
	}
	return strings.Join(out, "\n    ")
}

// without are the commands that this test leaves out, with the reason.
var without = map[string]string{
	"Settings.NameAssumed": "writes the currency into older records and is no setting, see TestNamingAssumedAmounts",
	"Settings.Renew":       "has a damaged list before it, which Activity does not bring back; for the Undo right after see TestStartingAfreshIsTakenBack",
}

// Whoever adds a setting, a part of the look, or something that the browser keeps, has to say here how it
// follows an Undo.
func TestNoSettingIsForgotten(t *testing.T) {
	all := theSettings()
	answer := reflect.TypeFor[kernel.Receipt]()
	for area, of := range map[string]reflect.Type{"Settings": reflect.TypeFor[settings.API](), "Menu": reflect.TypeFor[menu.API]()} {
		for i := range of.NumMethod() {
			m := of.Method(i)
			name := area + "." + m.Name
			if m.Type.NumOut() == 0 || m.Type.Out(0) != answer || without[name] != "" || name == "Settings.SetLook" {
				continue
			}
			if _, ok := all[name]; !ok {
				t.Errorf("%s changes something, and theSettings does not try whether that follows an Undo", name)
			}
		}
	}
	look := reflect.TypeFor[settings.Look]()
	for i := range look.NumField() {
		if lookFields[look.Field(i).Name] == nil {
			t.Errorf("lookFields does not try the part %s of the look", look.Field(i).Name)
		}
	}

	// What the browser keeps beside the household. An Undo changes nothing here, so nothing of this may be a
	// copy of a stored setting, except the one that follows it.
	kept := map[string]string{
		"cashflux.lang":         "a copy of the language for the page that opens the app: shell.speak",
		"cashflux.mode":         "light or dark, a choice for this browser",
		"cashflux.menu":         "which menus are folded in this browser",
		"cashflux.singleKeys":   "a choice for this browser",
		"cashflux.stamps":       "which movements were shown",
		"cashflux.studio.tiles": "how the list was looked at last",
	}
	keeps := regexp.MustCompile(`(?:LocalSignal|SessionSignal)\((?:\w|\[|\])*[^"\n]*"([^"]+)"|StorageKey:\s*"([^"]+)"`)
	calls := regexp.MustCompile(`\.(?:LocalSignal|SessionSignal)\(|StorageKey:`)
	seen := map[string]bool{}
	for _, root := range []string{".", "../../cmd/cashflux-web"} {
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			found := keeps.FindAllStringSubmatch(string(raw), -1)
			if n := len(calls.FindAllString(string(raw), -1)); n != len(found) {
				t.Errorf("%s keeps something in the browser under a name that this test cannot read", path)
			}
			for _, m := range found {
				name := m[1] + m[2]
				if seen[name] = true; kept[name] == "" {
					t.Errorf("%s keeps %q in the browser: say here whose it is and how it follows an Undo", path, name)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for name := range kept {
		if !seen[name] {
			t.Errorf("nothing keeps %q any more", name)
		}
	}
}
