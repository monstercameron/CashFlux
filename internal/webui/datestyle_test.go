// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package webui

import (
	"context"
	"html"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	words "github.com/monstercameron/CashFlux/internal/i18n"
	"github.com/monstercameron/CashFlux/internal/kernel"
	homes "github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	boards "github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernelcopy"
	"github.com/monstercameron/CashFlux/internal/prefs"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	"github.com/monstercameron/CashFlux/internal/webui/pages/accounts"
	"github.com/monstercameron/CashFlux/internal/webui/pages/settings"
)

// alsoWithDays are the pages, views and drawers besides those of alwaysOpen, so that every page is there.
var alsoWithDays = map[string][]string{
	"more-1": {"/transactions?open=new", "/transactions?open=split", "/transactions?open=shoes", "/transactions?from=2026-02-03&to=2026-03-09", "/accounts?view=owner", "/accounts?open=visa",
		"/recurring?open=new", "/recurring?open=stream", "/budgets?open=b-dine", "/goals?open=g-bike", "/goals?open=new", "/debt?open=car", "/debt?view=credit&open=mc", "/debt?view=loans&open=car"},
	"more-2": {"/investments?open=h-dog", "/settings?view=fields", "/settings?view=appearance", "/settings?view=alerts", "/settings?view=ai", "/settings?view=data", "/settings?view=cloud",
		"/settings?view=workspaces", "/settings?view=erase", "/studio?view=workflows", "/studio?view=figures", "/help", "/about", "/setup", "/plans", "/admin", "/p/trips"},
	"more-3": {"/networth?open=chk", "/networth?open=brk", "/activity?open={edit}", "/activity?undo={edit}", "/household?view=split&open=se1", "/household?view=split&open=set1", "/todo?open=k3",
		"/todo?open=k-new", "/budgets?open=b-rent", "/goals?open=g-swiss", "/events?open=ev1&choose=1", "/transactions?open=back-free", "/recurring?open=ins", "/recurring?day=2026-03-24&view=calendar",
		"/recurring?month=2026-04&view=calendar", "/debt?open=visa", "/accounts?open=sav", "/accounts?open=house"},
}

func everyAddress() map[string][]string {
	all := map[string][]string{}
	for _, lists := range []map[string][]string{alwaysOpen, alsoWithDays} {
		for part, addresses := range lists {
			all[part] = slices.Clone(addresses)
		}
	}
	return all
}

// withDays is the household of the check, with changes that Activity has days of, and a page of its own. edit is one
// of the changes.
func withDays(t *testing.T) (c *lived, edit string) {
	books := livedBooks()
	again := books.Transactions[slices.IndexFunc(books.Transactions, func(one domain.Transaction) bool { return one.ID == "nocat" })]
	again.ID = "nocat-again" // somebody entered it twice
	books.Transactions = append(books.Transactions, again)
	c = settledIn(t, books)
	c.start()
	add := tasks.Draft{ID: "k-new", Fields: tasks.Fields{Title: "Renew passport", Due: dayOf(2026, 5, 23)}}
	done(t, func(ctx context.Context) (kernel.Receipt, error) { return c.host.Tasks.Add(ctx, add) })
	form := must[tasks.Details](t)(c.host.Tasks.Open(t.Context(), "k-new"))
	form.Edit.Due = dayOf(2027, 1, 30)
	change := done(t, func(ctx context.Context) (kernel.Receipt, error) { return c.host.Tasks.Edit(ctx, form.Edit) })
	done(t, func(ctx context.Context) (kernel.Receipt, error) {
		return c.host.Pages.Add(ctx, boards.Draft{ID: "p-trips", Name: "Trips"})
	})
	// An alert is kept with its words, and its day is written for whoever reads it.
	note := kernel.Notice{Code: "routines.bill.text", Args: []any{"Piano", dayOf(2026, 3, 9)}}
	english := words.DefaultBundle()
	text := kernelcopy.Text(note, func(key string, args ...any) string { return english.T(words.English, key, args...) })
	done(t, func(ctx context.Context) (kernel.Receipt, error) {
		return c.host.Notifications.Post(ctx, notifications.Note{ID: "routine:piano", Severity: notifications.Warning, Title: text, Body: text})
	})
	return c, change.EntryID
}

// setDates chooses a style for the household.
func (c *lived) setDates(t *testing.T, style prefs.DateStyle) {
	t.Helper()
	t.Cleanup(func() { design.SetDates(prefs.DateLong) })
	done(t, func(ctx context.Context) (kernel.Receipt, error) { return c.host.Settings.SetDateStyle(ctx, style) })
}

// speakAlso sets the language of the household, and gives the one of the tests back at the end.
func (c *lived) speakAlso(t *testing.T, tongue string) {
	t.Helper()
	spoken := design.Language()
	t.Cleanup(func() { design.SetLanguage(spoken) })
	if _, err := c.host.Settings.SetLanguage(t.Context(), tongue); err != nil {
		t.Fatal(err)
	}
}

var (
	unseen = regexp.MustCompile(`(?s)<(style|script)[^>]*>.*?</(style|script)>`)
	// Days along a chart stay in words. They are hidden from screen readers, which have the points.
	alongChart = regexp.MustCompile(`<span[^>]* data-(?:slim|end)="[^"]*"[^>]*>[^<]*</span>`)
	// The browser writes a day in a date field, from a value that is always 2026-03-14.
	dayField  = regexp.MustCompile(`<input[^>]*type="date"[^>]*>`)
	wordsIn   = regexp.MustCompile(`\s(?:aria-label|aria-description|aria-valuetext|aria-placeholder|title|placeholder|alt|label|value|content)="([^"]*)"`)
	betweenIt = regexp.MustCompile(`>([^<]+)<`)
)

// allWords is every text on a page, also those that only screen readers and tooltips have, without the choices
// of a style, which show all of them.
func allWords(source string) []string {
	for _, out := range []*regexp.Regexp{unseen, alongChart, dayField} {
		source = out.ReplaceAllString(source, "")
	}
	source = noDateStyles.ReplaceAllString(source, "")
	var texts []string
	for _, find := range []*regexp.Regexp{wordsIn, betweenIt} {
		for _, m := range find.FindAllStringSubmatch(source, -1) {
			if text := plain(m[1]); text != "" {
				texts = append(texts, text)
			}
		}
	}
	return texts
}

func plain(text string) string {
	text = strings.NewReplacer("\u2060", "", "\u00a0", " ", "\u202f", " ").Replace(html.UnescapeString(text))
	return strings.Join(strings.Fields(text), " ")
}

// noDateStyles are the options of the choice itself.
var noDateStyles = regexp.MustCompile(`<option[^>]* value="(?:long|us|eu|iso)"[^>]*>[^<]*</option>`)

// The ways to write a day of the month. monthWords is every month, in words, in English and in Spanish.
const monthWords = `(?i:jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|june?|july?|aug(?:ust)?|sept?(?:ember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?|` +
	`ene(?:ro)?|febrero|marzo|abr(?:il)?|mayo|junio|julio|ago(?:sto)?|septiembre|octubre|noviembre|dic(?:iembre)?)`

var (
	inWords   = regexp.MustCompile(`\b` + monthWords + `\.? \d{1,2}\b|\b\d{1,2} (?:de )?` + monthWords + `\b`)
	withDash  = regexp.MustCompile(`\b\d{4}-\d{2}-\d{2}\b`)
	withSlash = regexp.MustCompile(`\b(\d{1,2})/(\d{1,2})/\d{4}\b`)
)

// daysOf returns the days in a text that are written in style, and those that are not.
func daysOf(text string, style prefs.DateStyle) (right, wrong []string) {
	take := func(found []string, isRight bool) {
		if isRight {
			right = append(right, found...)
		} else {
			wrong = append(wrong, found...)
		}
	}
	take(inWords.FindAllString(text, -1), style == prefs.DateLong)
	take(withDash.FindAllString(text, -1), style == prefs.DateISO)
	for _, m := range withSlash.FindAllStringSubmatch(text, -1) {
		monthFirst, dayFirst := m[1] <= "12", m[2] <= "12"
		take(m[:1], style == prefs.DateUS && monthFirst || style == prefs.DateEU && dayFirst)
	}
	return right, wrong
}

// The check itself knows a day in every style.
func TestDaysOfFindsEveryStyle(t *testing.T) {
	for text, style := range map[string]prefs.DateStyle{
		"due Mar 14": prefs.DateLong, "Monday, March 14": prefs.DateLong, "el 14 de marzo": prefs.DateLong, "14 mar 2026": prefs.DateLong,
		"on 2026-03-14.": prefs.DateISO, "03/14/2026": prefs.DateUS, "14/03/2026": prefs.DateEU,
	} {
		for _, other := range prefs.DateStyles() {
			right, wrong := daysOf(text, other)
			if other == style && (len(right) != 1 || len(wrong) != 0) || other != style && len(wrong) != 1 {
				t.Errorf("%q in style %s: %q, and not %q", text, other, right, wrong)
			}
		}
	}
	for _, text := range []string{"March 2026", "May", "Dec 2025 to Mar 2026", "marzo de 2026", "3 marks", "1/2 done"} {
		if right, wrong := daysOf(text, prefs.DateLong); len(right)+len(wrong) != 0 {
			t.Errorf("%q has no day of the month, but %q %q", text, right, wrong)
		}
	}
}

// Every page of the app is in the lists, so that none can keep its own way to write a day.
func TestEveryPageIsLookedAtForItsDays(t *testing.T) {
	c := newLived(t, livedBooks(), dayOf(2026, 3, 18))
	looked := map[string]bool{}
	for _, addresses := range everyAddress() {
		for _, address := range addresses {
			path, _, _ := strings.Cut(address, "?")
			looked[path] = true
		}
	}
	for _, p := range pages(c.host, accounts.Device{}, settings.Device{}, false, false) {
		if !looked[strings.Replace(p.path, "{slug}", "trips", 1)] {
			t.Errorf("%s is in no list: add it, with its views and drawers", p.path)
		}
	}
}

// opens is an address with a drawer.
var opens = regexp.MustCompile(`[?&](?:open|undo|choose)=`)

// chosen are the languages and styles that somebody chooses one after the other, while the pages are open. At the
// end everything is as it was at first. Every page has each style and each language: that is enough to find one
// that does not follow, because design.DateText alone writes days, and TestDateTextFollowsTheStyle has each style
// in each language.
var chosen = []struct {
	tongue string
	style  prefs.DateStyle
	// fresh compares each page with one that is opened now.
	fresh bool
}{
	{"en", prefs.DateEU, false}, {"en", prefs.DateISO, true}, {"es", prefs.DateUS, false}, {"es", prefs.DateLong, false}, {"en", prefs.DateLong, false},
}

// Somebody chooses a style while every page is open. Each page then writes every day of the month in it at
// once, and says what a newly opened one says.
func TestEveryPageWritesDaysInTheChosenStyle(t *testing.T) {
	for part, addresses := range everyAddress() {
		t.Run(part, func(t *testing.T) {
			c, edit := withDays(t)
			var open []*livedScreen
			var was []string
			for i, address := range addresses {
				addresses[i] = strings.Replace(address, "{edit}", edit, 1)
				s := c.open(t, addresses[i], "en")
				if opens.MatchString(address) && !strings.Contains(s.HTML(), `role="dialog"`) {
					t.Errorf("%s opens no drawer", address)
				}
				open, was = append(open, s), append(was, s.said())
			}
			style := prefs.DateLong
			for _, now := range chosen {
				c.speakAlso(t, now.tongue)
				if now.style != style {
					c.setDates(t, now.style)
				}
				style = now.style
				written := 0
				for i, s := range open {
					s.settle()
					written += s.daysAre(t, addresses[i]+" in "+now.tongue, now.style)
				}
				if written == 0 {
					t.Errorf("no day of the month on any page in %s and style %s", now.tongue, now.style)
				}
				for i, s := range open {
					if !now.fresh {
						break
					}
					if said, want := s.said(), c.open(t, addresses[i], now.tongue).said(); said != want {
						t.Errorf("%s, open when %s and style %s were chosen:\n%s", addresses[i], now.tongue, now.style, differs(said, want))
					}
				}
			}
			for i, s := range open {
				if now := s.said(); now != was[i] && !strings.HasPrefix(addresses[i], "/activity") {
					t.Errorf("%s is not as it was at first:\n%s", addresses[i], differs(now, was[i]))
				}
			}
		})
	}
}

// daysAre finds no day of the month on the screen in another style, and returns how many are in this one.
func (s *livedScreen) daysAre(t *testing.T, where string, style prefs.DateStyle) (written int) {
	t.Helper()
	for _, text := range allWords(s.HTML()) {
		right, wrong := daysOf(text, style)
		written += len(right)
		if len(wrong) > 0 {
			t.Errorf("%s in style %s: %q in %q", where, style, wrong, text)
		}
	}
	return written
}

// Whoever chose a style of their own has it, whatever the household chose, and the next person has theirs.
func TestAPersonsOwnDateStyleComesFirst(t *testing.T) {
	c := settledHome(t)
	page := must[homes.Page](t)(c.host.Household.Page(t.Context(), homes.View{}))
	first, second := page.People[0].ID, page.People[1].ID
	s := c.open(t, "/todo?open=k2", "en")
	shows := func(when, want string) {
		t.Helper()
		s.settle()
		if text := strings.Join(allWords(s.HTML()), "\n"); !strings.Contains(text, want) {
			t.Errorf("%s: no %q in\n%s", when, want, text)
		}
		again := c.open(t, "/todo?open=k2", "en")
		if now, fresh := s.said(), again.said(); now != fresh {
			t.Errorf("%s:\n%s", when, differs(now, fresh))
		}
	}
	own := func(person, style string) kernel.Receipt {
		t.Helper()
		form := must[homes.PersonForm](t)(c.host.Household.PersonForm(t.Context(), person))
		form.Edit.DateStyle = style
		return done(t, func(ctx context.Context) (kernel.Receipt, error) { return c.host.Household.EditPerson(ctx, form.Edit) })
	}
	shows("at first", "Mar 25")
	c.setDates(t, prefs.DateEU)
	shows("the household chose", "25/03/2026")
	change := own(first, "iso")
	shows("the person chose", "2026-03-25")
	undone := must[kernel.Receipt](t)(c.host.Kernel.Undo(t.Context(), change))
	shows("the person took it back", "25/03/2026")
	must[kernel.Receipt](t)(c.host.Kernel.Undo(t.Context(), undone))
	shows("the person put it back", "2026-03-25")
	own(second, "us")
	shows("somebody else chose", "2026-03-25")
	use := func(person string) {
		t.Helper()
		if err := c.host.Household.Use(t.Context(), person, ""); err != nil {
			t.Fatal(err)
		}
	}
	use(second)
	shows("somebody else uses the app", "03/25/2026")
	use(first)
	shows("the first is back", "2026-03-25")
	own(second, "")
	use(second)
	shows("somebody without a style of their own", "25/03/2026")
}

// The style follows Undo and Redo, right after and from Activity, and reaches another window and a copy that is
// brought in.
func TestTheDateStyleFollowsItsUndoAndOtherWindows(t *testing.T) {
	const address = "/todo?open=k2"
	inStyle := map[prefs.DateStyle]string{prefs.DateLong: "Mar 25", prefs.DateEU: "25/03/2026"}
	shows := func(t *testing.T, s *livedScreen, when string, style prefs.DateStyle) {
		t.Helper()
		s.settle()
		text := strings.Join(allWords(s.HTML()), "\n")
		if _, wrong := daysOf(text, style); len(wrong) > 0 || !strings.Contains(text, inStyle[style]) {
			t.Errorf("%s: %q is written in another style than %s:\n%s", when, wrong, style, text)
		}
	}
	c := settledHome(t)
	s := c.open(t, address, "en")
	wasSaved := c.saved(t)
	shows(t, s, "at first", prefs.DateLong)
	t.Cleanup(func() { design.SetDates(prefs.DateLong) })
	receipt := done(t, func(ctx context.Context) (kernel.Receipt, error) {
		return c.host.Settings.SetDateStyle(ctx, prefs.DateEU)
	})
	isSaved := c.saved(t)
	shows(t, s, "chosen", prefs.DateEU)
	undone := must[kernel.Receipt](t)(c.host.Kernel.Undo(t.Context(), receipt))
	shows(t, s, "undone", prefs.DateLong)
	must[kernel.Receipt](t)(c.host.Kernel.Undo(t.Context(), undone))
	shows(t, s, "put back", prefs.DateEU)
	c.undo(t, receipt.EntryID)
	shows(t, s, "undone from Activity", prefs.DateLong)
	c.undo(t, receipt.EntryID)
	shows(t, s, "put back from Activity", prefs.DateEU)

	for when, bring := range map[string]func(*lived, []byte) error{
		"in another window": func(to *lived, raw []byte) error { _, err := to.device.Follow(t.Context(), raw); return err },
		"brought in":        func(to *lived, raw []byte) error { return to.device.Enter(t.Context(), raw) },
	} {
		other := settledHome(t)
		must[bool](t)(true, other.device.Enter(t.Context(), wasSaved))
		window := other.open(t, address, "en")
		shows(t, window, when+", before", prefs.DateLong)
		must[bool](t)(true, bring(other, isSaved))
		shows(t, window, when, prefs.DateEU)
		must[bool](t)(true, bring(other, wasSaved))
		shows(t, window, when+", taken back", prefs.DateLong)
	}
}

// Only internal/webui/design writes days for people. A page that formats one by itself, or asks for a day in
// words whatever the style, would not follow the person.
func TestNoPageWritesDaysItself(t *testing.T) {
	inWordsOnly := map[string]string{
		"design/dates.go":            "it is there",
		"design/figure_days.go":      "the days along a chart",
		"pages/settings/calendar.go": "the example of the style in words",
	}
	forPeople := regexp.MustCompile(`\.(?:Format|AppendFormat)\((?:[^)"]*, )?"[^"]*(?:Jan|Mon|/|\b2\b|_2)[^"]*"\)|\.FormatDate\(|DateStyle\w*\.Write\(|\.Format\(time\.(?:RFC\d|Stamp|ANSIC|UnixDate|DateTime)`)
	err := filepath.WalkDir(".", func(path string, entry fs.DirEntry, err error) error {
		name := filepath.ToSlash(path)
		if err != nil || entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return err
		}
		// These are shown to nobody who uses the app.
		if strings.HasPrefix(name, "pages/specimen/") || strings.HasPrefix(name, "webuitest/") || strings.HasSuffix(name, "example_preview.go") {
			return nil
		}
		source, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if found := forPeople.FindString(string(source)); found != "" && name != "design/dates.go" {
			t.Errorf("%s writes a day itself: %s. Use design.Day, design.DaySaid or design.DateText", name, found)
		}
		if strings.Contains(string(source), "DateWords(") && inWordsOnly[name] == "" {
			t.Errorf("%s writes a day in words whatever the style of the person. Use design.DateText", name)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
