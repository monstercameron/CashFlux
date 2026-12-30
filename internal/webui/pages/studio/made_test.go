// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package studio_test

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/studio"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// somePages remembers what was asked of it. It has two pages.
// noted is what a page did, which it writes in one goroutine and a test reads in another.
type noted[T any] struct {
	mu  sync.Mutex
	all []T
}

func (n *noted[T]) add(one T) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.all = append(n.all, one)
}

func (n *noted[T]) list() []T {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.all)
}

type somePages struct {
	pages.API
	moved, removed, changed noted[string]
	added                   noted[pages.Draft]
}

func (s *somePages) List(context.Context) (pages.List, error) {
	return pages.List{CanEdit: true, Pages: []pages.Row{
		{Draft: pages.Draft{ID: "side", Name: "Side hustle"}, Slug: "side-hustle", Tiles: 5, Below: "trip"},
		{Draft: pages.Draft{ID: "trip", Name: "Portugal", Hidden: true}, Slug: "portugal", Tiles: 1, Above: "side"},
	}}, nil
}

func (s *somePages) Address(_ context.Context, name, _ string) (string, error) {
	return strings.ToLower(name), nil
}

func (s *somePages) Add(_ context.Context, draft pages.Draft) (kernel.Receipt, error) {
	s.added.add(draft)
	return kernel.Receipt{Changes: []kernel.Change{{ID: draft.ID, After: []byte("{}")}}}, nil
}

func (s *somePages) Edit(_ context.Context, edit pages.Edit) (kernel.Receipt, error) {
	if edit.Hidden {
		s.changed.add("hide " + edit.ID)
	} else {
		s.changed.add("show " + edit.ID)
	}
	return kernel.Receipt{}, nil
}

func (s *somePages) Move(_ context.Context, id, neighbour string) (kernel.Receipt, error) {
	s.moved.add(id + " to " + neighbour)
	return kernel.Receipt{}, nil
}

func (s *somePages) Remove(_ context.Context, id string) (kernel.Receipt, error) {
	s.removed.add(id)
	return kernel.Receipt{}, nil
}

func leadsTo(t *testing.T, s *webuitest.Screen, href string) {
	t.Helper()
	if len(s.QueryAll(`a[href="`+href+`"]`)) == 0 {
		t.Errorf("nothing leads to %s", href)
	}
}

// Somebody who has never made a tile sees a finished one, and its own form is one press away.
func TestFinishedTiles(t *testing.T) {
	s := open(t, page.Example(), "/studio")
	s.WaitFor("a finished tile", has(s, "a day until the end of the month"))
	leadsTo(t, s, "/studio?edit=new&from=daily")
	s.User.Click(s.Find("button", "Largest payments this month"))
	s.WaitFor("another one", func() bool { return len(s.QueryAll(`a[href="/studio?edit=new&from=largest"]`)) == 1 })
	s = open(t, watched{page.Example()}, "/studio")
	s.WaitFor("the answer", has(s, "You have made 13 tiles."))
	if strings.Contains(s.Text(), "Start from a finished tile") {
		t.Error("somebody who may only look can start a tile")
	}
}

// Every tile says in words what its figures count. One of the household's own without words says it
// of what it is made of.
func TestWhatItCounts(t *testing.T) {
	for address, want := range map[string]string{
		"/studio?edit=month": "What was spent this month, less refunds.",
		"/studio?edit=large": "refunds and what you left out of reports are not listed.",
		"/studio?edit=where": "the five largest categories",
		"/studio?edit=new&from=figure&figure=eating_out_daily": "Today counts.",
		"/studio?view=figures&open=eating_out_daily":           "Today counts.",
		"/studio?view=figures&open=income":                     "What came in this month, without transfers.",
	} {
		s := open(t, page.Example(), address)
		s.WaitFor("what it counts at "+address, has(s, want))
	}
	s := open(t, page.Example(), "/studio?view=figures")
	s.WaitFor("a figure nobody explained", has(s, "Open it to see what it is made of."))
}

// slowPreview holds back what a tile in the form would look like.
type slowPreview struct {
	studio.API
	hold chan struct{}
}

func (a slowPreview) Preview(ctx context.Context, draft studio.Draft, view studio.View) (studio.Shown, error) {
	select {
	case <-a.hold:
		return a.API.Preview(ctx, draft, view)
	case <-ctx.Done():
		return studio.Shown{}, ctx.Err()
	}
}

// What a chart counts stands below its picture. Before the picture it would be pushed down by all of it.
func TestWhatItCountsComesWithTheTile(t *testing.T) {
	area := slowPreview{page.Example(), make(chan struct{})}
	s := open(t, area, "/studio?edit=month")
	s.WaitFor("the form", func() bool { return hasButton(s, "Save tile") || hasButton(s, "Save") })
	s.Flush()
	if has(s, "What it counts")() {
		t.Error("what it counts stands there before the tile above it")
	}
	close(area.hold)
	s.WaitFor("what it counts", has(s, "What was spent this month, less refunds."))
}

func TestPages(t *testing.T) {
	made := &somePages{}
	s := webuitest.New(t).Open(t, "/studio", "/studio?view=pages", page.Page(page.Areas{Made: page.Example(), Pages: made}), page.Copy)
	s.WaitFor("the pages", has(s, "You have 2 pages of your own."))
	for _, want := range []string{"5 tiles", "1 tile", "Not in the menu"} {
		if !strings.Contains(s.Text(), want) {
			t.Errorf("the list does not say %q", want)
		}
	}
	leadsTo(t, s, "/p/side-hustle")
	if strings.Contains(s.Text(), "needs an exchange rate") {
		t.Error("the pages speak of the tiles")
	}
	choose := func(row int, entry string) {
		menus := s.QueryAll(`[aria-haspopup="menu"]`)
		s.User.Click(menus[len(menus)-2+row])
		s.User.Click(s.Find("menuitem", entry))
	}
	choose(0, "Move down")
	s.WaitFor("the move", func() bool { return slices.Equal(made.moved.list(), []string{"side to trip"}) })
	choose(1, "Put in the menu")
	s.WaitFor("the menu", func() bool { return slices.Equal(made.changed.list(), []string{"show trip"}) })
	choose(1, "Delete")
	s.WaitFor("the removal", func() bool { return slices.Equal(made.removed.list(), []string{"trip"}) })
}

func TestAddPage(t *testing.T) {
	made := &somePages{}
	s := webuitest.New(t).Open(t, "/studio", "/studio?view=pages&open=new", page.Page(page.Areas{Made: page.Example(), Pages: made}), page.Copy)
	s.Fill("Name", "Garden")
	s.Press("button", "Save and add tiles")
	// The message comes after the form has led to the new page, so nothing runs any more when the test ends.
	s.WaitFor("the message", has(s, "Page added"))
	if len(made.added.list()) != 1 || made.added.list()[0].Name != "Garden" || made.added.list()[0].ID == "" {
		t.Errorf("added %+v", made.added.list())
	}
}

// Without the area of pages there is no view for them.
func TestWithoutPages(t *testing.T) {
	s := webuitest.New(t).Open(t, "/studio", "/studio", page.Page(page.Areas{Made: page.Example()}), page.Copy)
	s.WaitFor("the answer", has(s, "You have made 13 tiles."))
	for _, tab := range s.QueryAll(`[role="tab"]`) {
		if strings.TrimSpace(tab.Text()) == "Pages" {
			t.Error("there is a view for pages")
		}
	}
}

// rate has a chart of a percentage that fell.
type rate struct{ studio.API }

func (rate) Preview(context.Context, studio.Draft, studio.View) (studio.Shown, error) {
	month := func(month time.Month, hundredths int64) studio.Point {
		return studio.Point{Day: time.Date(2026, month+1, 0, 0, 0, 0, 0, time.UTC), Value: &studio.Value{Kind: studio.Percent, Hundredths: hundredths}}
	}
	first, last := month(time.January, 6853), month(time.March, 2584)
	return studio.Shown{
		Title: "Savings rate", Kind: studio.Chart, Points: []studio.Point{first, {Day: time.Date(2026, 2, 28, 0, 0, 0, 0, time.UTC)}, last},
		Says: studio.Message{Kind: studio.Fell, From: *first.Value, Value: *last.Value, Since: first.Day, Day: last.Day, Change: studio.Value{Kind: studio.Percent, Hundredths: 4269}},
	}, nil
}

// A percentage that fell by 43 points did not fall by 43%, so the sentence names both ends.
func TestPercentagesNameBothEnds(t *testing.T) {
	s := open(t, rate{page.Example()}, "/studio?edit=months")
	s.WaitFor("both ends", has(s, "From 69% in January 2026 to 26% in March 2026."))
}

// marked has a note with everything its text can be marked with.
type marked struct{ studio.API }

func (marked) Preview(context.Context, studio.Draft, studio.View) (studio.Shown, error) {
	return studio.Shown{Title: "Note", Kind: studio.Note, Text: []studio.Block{
		{Kind: studio.Paragraph, Words: []studio.Words{{Text: "Open since "}, {Text: "April", Strong: true}, {Text: "gladly", Stressed: true}}},
		{Kind: studio.Quote, Words: []studio.Words{{Text: "Spend less."}}},
	}}, nil
}

func TestMarkedWords(t *testing.T) {
	s := open(t, marked{page.Example()}, "/studio?edit=months")
	for tag, want := range map[string]string{"strong": "April", "em": "gladly", "blockquote": "Spend less."} {
		s.WaitFor("the words in "+tag, func() bool {
			for _, found := range s.QueryAll(tag) {
				if found.Text() == want {
					return true
				}
			}
			return false
		})
	}
}
