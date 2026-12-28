// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package artifacts_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/device"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/artifacts"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// fake answers with what a test says, and with the examples otherwise.
type fake struct {
	artifacts.API
	page func(artifacts.View, *artifacts.Page)
	file func(*artifacts.File)
	fail error
}

func (f fake) Page(ctx context.Context, view artifacts.View) (artifacts.Page, error) {
	out, err := f.API.Page(ctx, view)
	if f.page != nil {
		f.page(view, &out)
	}
	return out, err
}

func (f fake) File(ctx context.Context, fileID string) (artifacts.File, error) {
	out, err := f.API.File(ctx, fileID)
	if f.file != nil {
		f.file(&out)
	}
	return out, err
}

func (f fake) Add(ctx context.Context, draft artifacts.Draft) (kernel.Receipt, error) {
	if f.fail != nil {
		return kernel.Receipt{}, f.fail
	}
	return f.API.Add(ctx, draft)
}

func open(t *testing.T, api artifacts.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/artifacts", address, page.Page(api), page.Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func hasNot(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

func drawers(s *webuitest.Screen) int { return len(s.QueryAll(`[role="dialog"]`)) }

func TestAnswers(t *testing.T) {
	for name, c := range map[string]struct {
		opening artifacts.Opening
		want    string
	}{
		"all open":          {artifacts.Opening{Files: 23, Bytes: 41_000_000, Unused: 4, UnusedBytes: 12_000_000}, "Your 23 files take up 41 MB. Nothing uses 4 of the files. They take up 12 MB."},
		"one":               {artifacts.Opening{Files: 1, Bytes: 2_100_000}, "Your one file takes up 2.1 MB. It is used."},
		"no use":            {artifacts.Opening{Files: 3, Bytes: 2_100_000, Unused: 3}, "Your 3 files take up 2.1 MB. Nothing uses any of them yet."},
		"some lost":         {artifacts.Opening{Files: 23, Broken: 2}, "2 of your 23 files cannot be opened on this device."},
		"all lost":          {artifacts.Opening{Files: 23, Broken: 23}, "None of your 23 files can be opened on this device."},
		"one lost":          {artifacts.Opening{Files: 1, Broken: 1}, "Your one file cannot be opened on this device."},
		"elsewhere":         {artifacts.Opening{Files: 24, Elsewhere: 24, Unused: 2}, "24 of your 24 files are on another device. Nothing uses 2 of the files."},
		"one elsewhere":     {artifacts.Opening{Files: 24, Elsewhere: 1}, "1 of your 24 files is on another device. Each of them is used."},
		"only one":          {artifacts.Opening{Files: 1, Elsewhere: 1}, "Your one file is on another device. It is used."},
		"nobody knows":      {artifacts.Opening{Files: 24, Elsewhere: 3, NotHere: 2}, "5 of your 24 files are not on this device. Each of them is used."},
		"only one, unknown": {artifacts.Opening{Files: 1, NotHere: 1}, "Your one file is not on this device."},
		"some of each":      {artifacts.Opening{Files: 24, Broken: 2, Elsewhere: 3}, "2 of your 24 files cannot be opened on this device. 3 of your 24 files are on another device."},
		"closed":            {artifacts.Opening{Files: 23, Closed: true}, "You have 23 files. This browser does not let CashFlux open them."},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t, fake{API: examples(), page: func(_ artifacts.View, p *artifacts.Page) { p.Opening = c.opening }}, "/artifacts")
			s.WaitFor("the answer", has(s, c.want))
			if adds := has(s, "Add files")(); adds == c.opening.Closed {
				t.Errorf("offers to add files: %v", adds)
			}
		})
	}
}

func TestAttentionLeadsToTheFiles(t *testing.T) {
	s := open(t, fake{API: examples(), page: func(_ artifacts.View, p *artifacts.Page) {
		p.Alerts = []artifacts.Alert{{Kind: artifacts.AlertMissing, Count: 1, FileID: "lease", Name: "Garage lease"}, {Kind: artifacts.AlertFull}}
	}}, "/artifacts")
	s.WaitFor("the missing file", has(s, "Garage lease is missing from this device."))
	s.WaitFor("the full device", has(s, "This device is nearly full."))
	s.Press("button", "Show")
	s.WaitFor("its drawer", has(s, "It was on this device, and its contents are gone."))
}

// Files on another device are nothing to be alarmed about: no alert and no warning colour, and the way to
// have one here is in its menu.
func TestFilesOnAnotherDeviceAreCalm(t *testing.T) {
	for state, says := range map[artifacts.State][2]string{
		artifacts.Elsewhere: {"On another device", "This file is on another device."},
		artifacts.NotHere:   {"Not here", "The file itself is not on this device."},
	} {
		api := fake{API: examples(), page: func(_ artifacts.View, p *artifacts.Page) {
			p.Opening = artifacts.Opening{Files: 22, Elsewhere: 22}
			for i := range p.Groups {
				for j := range p.Groups[i].Rows {
					p.Groups[i].Rows[j].State = state
					p.Groups[i].Rows[j].Over = false // a lease that ran out is told in red
				}
			}
		}, file: func(f *artifacts.File) { f.State = state }}
		s := open(t, api, "/artifacts")
		s.WaitFor("the state", has(s, says[0]))
		if bad := len(s.QueryAll(`[data-row] [data-tone="bad"], [data-answer] [data-tone="bad"], [role="alert"]`)); bad != 0 {
			t.Errorf("%s: %d things are alarming", state, bad)
		}
		s = open(t, api, "/artifacts?open=lease")
		s.WaitFor("where it is", has(s, says[1]))
		for _, button := range s.QueryAll("button") {
			if button.Text() == "Choose again" {
				t.Errorf("%s: choosing it again is asked for", state)
			}
		}
		s.Press("button", "More")
		s.Press("menuitem", "Choose again")
		s.WaitFor("the drawer", func() bool { return len(s.QueryAll(`input[type="file"]`)) == 1 })
	}
}

func TestList(t *testing.T) {
	s := open(t, examples(), "/artifacts")
	for _, text := range []string{"December 2026", "Not used yet", "Greenfield Market", "and 2 more", "Runs out", "Ran out", "Missing", "Damaged", "File without a name", "Photo of Portugal", "On Side hustle"} {
		s.WaitFor(text, has(s, text))
	}
	if rows, marks := len(s.QueryAll("[data-row]")), len(s.QueryAll("[data-row] [data-picture]")); marks != rows {
		t.Errorf("%d of %d files have a picture or a mark", marks, rows)
	}
	s.Press("button", "Show 2 more")
	s.WaitFor("all files", hasNot(s, "Show 2 more"))
}

// On a phone a button would take a line of its own in every row, so it is only in the menu.
func TestRowsOnAPhone(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	build := page.Page(examples())
	s := webuitest.New(t).Open(t, "/artifacts", "/artifacts", func(ctx context.Context, rc *router.Context) h.Node {
		return build(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	s.WaitFor("the files", has(s, "Greenfield Market"))
	if len(s.QueryAll(`[data-row] [data-control="menu"]`)) == 0 {
		t.Fatal("the rows have no menu")
	}
	for _, button := range s.QueryAll("[data-row] button") {
		if strings.TrimSpace(button.Text()) == "Attach" {
			t.Error("a row has the button Attach")
		}
	}
}

func TestFiltersInTheAddress(t *testing.T) {
	s := open(t, examples(), "/artifacts?show=goal")
	s.WaitFor("only the goal's file", func() bool { return has(s, "Coast")() && hasNot(s, "Home insurance")() })
	s = open(t, examples(), "/artifacts?sort=size")
	s.WaitFor("the order as heading", has(s, "Largest first"))
	s = open(t, examples(), "/artifacts?q=nowhere")
	s.WaitFor("no match", has(s, "No file matches"))
	if said := s.QueryAll(`[role="status"][aria-live="polite"]`); !slices.ContainsFunc(said, func(el *testkit.TestEl) bool { return strings.Contains(el.Text(), "No file matches") }) {
		t.Error("a screen reader is not told that nothing matches")
	}
	s.Press("button", "Clear filters")
	s.WaitFor("all files", has(s, "Home insurance"))
}

func TestEmpty(t *testing.T) {
	s := open(t, fake{API: examples(), page: func(_ artifacts.View, p *artifacts.Page) { *p = artifacts.Page{CanEdit: true} }}, "/artifacts")
	s.WaitFor("the empty page", has(s, "Keep receipts and papers here"))
	s.Press("button", "Add files")
	s.WaitFor("the drawer", has(s, "up to 20 MB each"))
}

func TestOneFile(t *testing.T) {
	for id, want := range map[string]string{
		"market":    "This is for Greenfield Market, ",
		"insurance": "This is kept with Joint Savings. It runs out",
		"lease":     "It ran out",
		"coast":     "This is the photo of your goal Portugal.",
		"hours":     "This is shown on your page Side hustle.",
		"statement": "This is a statement you imported",
		"photo":     "This is not used for anything yet.",
		"warranty":  "Its contents are damaged and cannot be opened.",
		"gone":      "This no longer exists",
	} {
		t.Run(id, func(t *testing.T) {
			s := open(t, examples(), "/artifacts?open="+id)
			s.WaitFor("the answer", has(s, want))
		})
	}
}

func TestTable(t *testing.T) {
	s := open(t, examples(), "/artifacts?open=statement")
	s.WaitFor("the beginning", has(s, "The first 4 of 312 rows"))
	s = open(t, examples(), "/artifacts?open=hours")
	s.WaitFor("all of it", has(s, "All 3 rows"))
}

func TestTakeOffThenDelete(t *testing.T) {
	s := open(t, examples(), "/artifacts?open=market")
	s.Press("button", "Take off: Greenfield Market")
	s.WaitFor("no use left", has(s, "This is not used for anything yet."))
	s.Press("button", "More")
	s.Press("menuitem", "Delete")
	s.WaitFor("the drawer to close", func() bool { return drawers(s) == 0 })
	s.WaitFor("the file to go", hasNot(s, "greenfield-receipt"))
}

func TestDeleteWithItsPlaces(t *testing.T) {
	s := open(t, examples(), "/artifacts?open=deed")
	s.Press("button", "More")
	s.Press("menuitem", "Delete")
	s.WaitFor("the places", has(s, "It is used in 3 places, which stay without the file."))
	for _, place := range []string{"/transactions?open=notary", "/accounts?open=mortgage", "/transactions?open=market"} {
		if len(s.QueryAll(`[role="dialog"] a[href="`+place+`"]`)) != 1 {
			t.Errorf("no link to %s", place)
		}
	}
	s.Press("button", "Delete the file")
	s.WaitFor("both drawers to close", func() bool { return drawers(s) == 0 })
	s.WaitFor("the file to go", hasNot(s, "Purchase contract"))
}

func TestDeleteWhatAPageNeeds(t *testing.T) {
	s := open(t, examples(), "/artifacts?remove=hours")
	s.WaitFor("why not", has(s, "A page, a tile or an import still needs it"))
	if has(s, "Delete the file")() {
		t.Error("offers to delete it")
	}
	s.Press("button", "Keep it")
	s.WaitFor("the drawer to close", func() bool { return drawers(s) == 0 })
}

func TestKinds(t *testing.T) {
	s := open(t, examples(), "/artifacts")
	s.WaitFor("the picture", has(s, "PDFs take up the most space"))
	s.Press("button", "Show only these")
	s.WaitFor("only PDFs", func() bool { return hasNot(s, "Coast")() && has(s, "Home insurance")() })
}

func TestRename(t *testing.T) {
	s := open(t, examples(), "/artifacts?open=photo")
	s.Press("button", "Rename")
	s.Fill("Name", " ")
	s.Press("button", "Save name")
	s.WaitFor("the refusal", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	s.Fill("Name", "Dentist")
	s.Press("button", "Save name")
	s.WaitFor("the file under its new name", func() bool {
		return drawers(s) == 1 && has(s, "This is not used for anything yet.")() && has(s, "Dentist")()
	})
}

func TestAttach(t *testing.T) {
	s := open(t, examples(), "/artifacts?attach=photo")
	s.WaitFor("the question", has(s, "What is IMG_2231 for?"))
	s.Press("radio", "An account")
	s.WaitFor("the accounts", func() bool { // they replace the transactions a moment later
		if len(s.QueryAll(`[role="option"]`)) == 0 {
			s.User.Press(s.Field("Which one"), "ArrowDown")
		}
		for _, option := range s.QueryAll(`[role="option"]`) {
			if option.Text() == "Joint Savings" {
				s.User.Click(option)
				return true
			}
		}
		return false
	})
	for _, button := range s.QueryAll(`[role="dialog"] button`) {
		if button.Text() == "Attach" { // the row behind the drawer has one too
			s.User.Click(button)
		}
	}
	s.WaitFor("the form to close", func() bool { return drawers(s) == 0 })
	s.WaitFor("a file less that nothing uses", func() bool { return strings.Count(s.Text(), "Not used yet") == 1 })
}

// choose puts files into the drawer's field, as the browser's picker does.
func choose(s *webuitest.Screen, files ...device.File) {
	s.Flush()
	s.QueryAll(`input[type="file"]`)[0].SelectFiles(files...)
}

func TestAddSeveral(t *testing.T) {
	s := open(t, examples(), "/artifacts?open=new")
	s.WaitFor("the drawer", func() bool { return len(s.QueryAll(`input[type="file"]`)) == 1 })
	choose(s, device.NewMemoryFile("rent.pdf", "application/pdf", []byte("a")), device.NewMemoryFile("shoes.jpg", "image/jpeg", []byte("b")))
	s.WaitFor("both files", func() bool { return strings.Count(s.Text(), "Say what it is for") == 2 })
	s.Press("button", "Done")
	s.WaitFor("them in the list", func() bool { return drawers(s) == 0 && has(s, "shoes")() })
}

func TestDropOnThePage(t *testing.T) {
	s := open(t, examples(), "/artifacts")
	s.WaitFor("the list", has(s, "Home insurance"))
	s.DispatchWindowEventData("dragenter", testkit.EventData{})
	s.WaitFor("the veil", has(s, "Drop to add"))
	s.QueryAll(`[data-veil]`)[0].DropFiles(device.NewMemoryFile("dropped.pdf", "application/pdf", []byte("a")))
	s.WaitFor("it in the list", func() bool { return drawers(s) == 0 && has(s, "dropped")() })
}

func TestSayWhatItIsFor(t *testing.T) {
	s := open(t, examples(), "/artifacts?open=new")
	s.WaitFor("the drawer", func() bool { return len(s.QueryAll(`input[type="file"]`)) == 1 })
	choose(s, device.NewMemoryFile("rent.pdf", "application/pdf", []byte("a")))
	s.Press("button", "Say what it is for")
	s.WaitFor("the question", has(s, "What is rent for?"))
}

func TestAddRefused(t *testing.T) {
	refused := &kernel.InvalidError{Problems: []kernel.Problem{{Code: artifacts.ProblemType}}}
	s := open(t, fake{API: examples(), fail: refused}, "/artifacts?open=new")
	s.WaitFor("the drawer", func() bool { return len(s.QueryAll(`input[type="file"]`)) == 1 })
	choose(s, device.NewMemoryFile("page.html", "text/html", []byte("a")))
	s.WaitFor("another try", has(s, "Try again"))
}

func TestChooseAgain(t *testing.T) {
	s := open(t, examples(), "/artifacts?open=lease")
	s.Press("button", "Choose again")
	s.WaitFor("the drawer", func() bool { return len(s.QueryAll(`input[type="file"]`)) == 1 })
	choose(s, device.NewMemoryFile("lease.pdf", "application/pdf", []byte("a")))
	s.WaitFor("the file to be back", func() bool { return s.Find("button", "Download") != nil })
}

func TestViewersOnlyLook(t *testing.T) {
	viewer := fake{API: examples(), page: func(_ artifacts.View, p *artifacts.Page) { p.CanEdit = false }}
	s := open(t, viewer, "/artifacts?open=lease")
	s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
	s.WaitFor("the reason in the answer", has(s, "It was on this device, and its contents are gone."))
	for _, name := range []string{"Add files", "Attach", "Rename", "Choose again", "Select", "Delete"} {
		for _, button := range s.QueryAll("button") {
			if button.Text() == name {
				t.Errorf("a viewer is offered %q", name)
			}
		}
	}
}

func TestViewerBlockedFromDirectDrawerURLs(t *testing.T) {
	viewer := fake{API: examples(), page: func(_ artifacts.View, p *artifacts.Page) { p.CanEdit = false }}
	for _, addr := range []string{"/artifacts?open=new", "/artifacts?open=leftovers"} {
		t.Run(addr, func(t *testing.T) {
			s := open(t, viewer, addr)
			s.WaitFor("view-only message", has(s, "You can look at this page, but not change it."))
			if len(s.QueryAll(`input[type="file"]`)) != 0 {
				t.Errorf("viewer on %s sees file upload input", addr)
			}
		})
	}
}
