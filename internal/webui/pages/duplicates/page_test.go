// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package duplicates_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/testkit"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"

	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/duplicates"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// area is the example with answers that a test can change and merges that it can look at.
type area struct {
	duplicates.API
	page     func(*duplicates.Page)
	compare  func(*duplicates.Comparison)
	pageErr  error
	mergeErr error

	lock   sync.Mutex
	merged []duplicates.Merge
}

func (a *area) Page(ctx context.Context, view duplicates.View) (duplicates.Page, error) {
	out, err := a.API.Page(ctx, view)
	if a.page != nil {
		a.page(&out)
	}
	return out, errors.Join(err, a.pageErr)
}

func (a *area) Compare(ctx context.Context, id string, ticked []string) (duplicates.Comparison, error) {
	out, err := a.API.Compare(ctx, id, ticked)
	if a.compare != nil {
		a.compare(&out)
	}
	return out, err
}

func (a *area) Merge(ctx context.Context, m duplicates.Merge) (kernel.Receipt, error) {
	a.lock.Lock()
	a.merged = append(a.merged, m)
	a.lock.Unlock()
	if a.mergeErr != nil {
		return kernel.Receipt{}, a.mergeErr
	}
	return a.API.Merge(ctx, m)
}

func (a *area) last(t *testing.T) duplicates.Merge {
	t.Helper()
	a.lock.Lock()
	defer a.lock.Unlock()
	if len(a.merged) == 0 {
		t.Fatal("nothing was merged")
	}
	return a.merged[len(a.merged)-1]
}

func example() *area { return &area{API: &madeUp{groups: made()}} }

func open(t *testing.T, a duplicates.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/duplicates", address, page.Page(a), page.Copy)
}

func has(s *webuitest.Screen, text string) func() bool {
	return func() bool { return strings.Contains(s.Text(), text) }
}

func lacks(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

func TestAnswerAndRows(t *testing.T) {
	s := open(t, example(), "/duplicates")
	s.WaitFor("the answer", has(s, "4 probable duplicates make your balances $12,518.49 too low. Amounts in JPY are left out, because there is no exchange rate for them."))
	for _, text := range []string{
		"Probably entered twice", "DoorDash Wingstop", "Might both be real", "Everyday Checking to Rainy Day Savings", "Jun 30 and Jul 3", "3 entries", "Kept as separate", "Open now",
	} {
		s.WaitFor(text, has(s, text))
	}
	if !lacks(s, "Metro fare")() {
		t.Error("the settled groups should start folded")
	}
}

func TestAnswers(t *testing.T) {
	only := func(c duplicates.Case, pick func(duplicates.Page) duplicates.Group, off duplicates.Off) func(*duplicates.Page) {
		return func(p *duplicates.Page) {
			p.Answer = duplicates.Answer{Case: c, Count: 1, Extra: duplicates.Extra{Off: off}}
			if pick != nil {
				p.Answer.First = pick(*p)
			}
		}
	}
	several := func(off duplicates.Off, missing ...string) func(*duplicates.Page) {
		return func(p *duplicates.Page) { p.Answer.Extra.Off, p.Answer.Extra.Total.Missing = off, missing }
	}
	unclear := func(i int) func(duplicates.Page) duplicates.Group {
		return func(p duplicates.Page) duplicates.Group { return p.Unclear[i] }
	}
	for name, test := range map[string]struct {
		page func(*duplicates.Page)
		want string
	}{
		"one likely":    {only(duplicates.Likely, func(p duplicates.Page) duplicates.Group { return p.Likely[3] }, duplicates.TooLow), "DoorDash Wingstop was probably entered twice."},
		"too high":      {several(duplicates.TooHigh), "4 probable duplicates make your balances $12,518.49 too high."},
		"even":          {several(duplicates.Even), "4 payments were probably entered more than once. Back to transactions"},
		"no rate":       {several(duplicates.Unknown, "JPY"), "4 payments were probably entered more than once. How much that changes your balances is not known, because there is no exchange rate for JPY."},
		"twice":         {only(duplicates.Unclear, unclear(1), ""), "Blue Bottle Coffee may have been entered twice."},
		"three times":   {only(duplicates.Unclear, unclear(3), ""), "Corner Market may have been entered 3 times."},
		"only settled":  {only(duplicates.Settled, nil, ""), "Nothing looks entered twice."},
		"nothing there": {only(duplicates.None, nil, ""), "Two entries count as copies when"},
	} {
		t.Run(name, func(t *testing.T) {
			a := example()
			a.page = test.page
			s := open(t, a, "/duplicates")
			squeezed := func(text string) string { return strings.Join(strings.Fields(text), "") }
			s.WaitFor(test.want, func() bool { return strings.Contains(squeezed(s.Text()), squeezed(test.want)) })
		})
	}
}

// card waits until a group is on the card.
func card(s *webuitest.Screen, title string) {
	s.WaitFor(title+" on the card", func() bool {
		cards := s.QueryAll("#pair h2")
		return len(cards) == 1 && strings.Contains(cards[0].Text(), title)
	})
}

// press types a letter anywhere on the page.
func press(s *webuitest.Screen, letter string) {
	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: letter})
}

// decide presses one of the buttons of the card, once it can be pressed.
func decide(s *webuitest.Screen, id string) {
	s.WaitFor("the button "+id, func() bool {
		found := s.QueryAll("#" + id)
		if len(found) != 1 {
			return false
		}
		busy, _ := found[0].Attr("aria-busy")
		_, disabled := found[0].Attr("disabled")
		return busy != "true" && !disabled
	})
	s.User.Click(s.QueryAll("#" + id)[0])
}

func TestMergeTwo(t *testing.T) {
	a := example()
	s := open(t, a, "/duplicates?open=wings-2") // any entry of a group opens it
	card(s, "DoorDash Wingstop, \u2212\u2060$38.49")
	for _, text := range []string{
		"4 of 9", "Same account, amount and name, on the same day. One was typed in, the other came from June.csv.",
		"You owe $1,848.20 on Rewards Card now, and $1,809.71 after merging.",
		"What only one of them has is kept as well: tag work, 1 receipt, ticked as cleared.",
	} {
		s.WaitFor(text, has(s, text))
	}
	s.Press("button", "Category: Groceries, from entry 2")
	s.WaitFor("the other value to be marked", func() bool {
		pressed, _ := s.Find("button", "Category: Groceries, from entry 2").Attr("aria-pressed")
		return pressed == "true"
	})
	decide(s, "merge")
	card(s, "Osteria Lucia") // the next one
	s.WaitFor("the group to go", lacks(s, "DoorDash Wingstop"))
	s.WaitFor("the new answer", has(s, "3 probable duplicates"))
	got := a.last(t)
	if !slices.Equal(got.TickedIDs, []string{"wings-1", "wings-2"}) || len(got.Group) != 2 || got.Right[duplicates.FieldCategory] != "wings-2" {
		t.Errorf("merged %+v", got)
	}
}

func TestMergeSome(t *testing.T) {
	a := example()
	s := open(t, a, "/duplicates?open=market-1")
	s.WaitFor("the suggestion", has(s, "Everyday Checking holds $18,431.18 now, and $18,462.93 after merging."))
	s.Press("checkbox", "Entry 3 is the same payment")
	s.WaitFor("three merged", has(s, "and $18,494.68 after merging."))
	s.WaitFor("the button", has(s, "Merge 3 into one"))
	s.Press("checkbox", "Entry 1 is the same payment")
	s.WaitFor("two ticked", has(s, "Merge 2 into one"))
	s.Press("checkbox", "Entry 2 is the same payment")
	s.WaitFor("the hint", has(s, "Tick at least two entries to merge them."))
	s.WaitFor("no balance below two", lacks(s, "after merging."))
	s.Press("checkbox", "Entry 1 is the same payment")
	s.WaitFor("two again", has(s, "Merge 2 into one"))
	decide(s, "merge")
	card(s, "City Parking")
	if got := a.last(t).TickedIDs; !slices.Equal(got, []string{"market-1", "market-3"}) {
		t.Errorf("merged %v", got)
	}
}

func TestEffects(t *testing.T) {
	for id, wants := range map[string][]string{
		"rent-1": {"New roof gets $12,480 back.", "The balance of Everyday Checking was typed in on Jul 2. Check it after merging.", "Split: Home repair, Insurance", "Counts in budgets and reports", "a note, paid Roof repair."},
		"pay-1":  {"The balance of Everyday Checking stays as it is today. On Friday it will be $2,940 lower than planned now."},
		"moved-1": {"Same two accounts and same amount, on the same day.", "Everyday Checking holds $18,431.18 now, and $18,681.18 after merging.",
			"Rainy Day Savings holds $9,120 now, and $8,870 after merging."},
		"parking-1": {"The match of Rewards Card with your Jun 30 statement counts these entries. Merging opens that match again.", "On the statement of"},
		"pasta-1":   {"on Jun 30 and on Jul 3.", "Where they differ, the marked value stays."},
		"coffee-1":  {"Both entries have the same details. Check whether you paid more than once."},
	} {
		t.Run(id, func(t *testing.T) {
			s := open(t, example(), "/duplicates?open="+id)
			for _, want := range wants {
				s.WaitFor(want, has(s, want))
			}
		})
	}
}

// TestTwoNames has a bill and a payment under another name, which may well be two payments.
func TestTwoNames(t *testing.T) {
	a := example()
	called := func(g *duplicates.Group) { g.Name, g.OtherName, g.Remembers = "Fiberline", "Shell", true }
	a.page = func(p *duplicates.Page) {
		for i := range p.Unclear {
			if p.Unclear[i].ID == "pasta-1" {
				called(&p.Unclear[i])
				p.Answer = duplicates.Answer{Case: duplicates.Unclear, Count: 1, First: p.Unclear[i]}
			}
		}
	}
	a.compare = func(c *duplicates.Comparison) {
		if c.ID != "pasta-1" {
			return
		}
		called(&c.Group)
		c.Why = duplicates.WhyBillDays
		c.Lines = append(c.Lines, duplicates.Line{Field: duplicates.FieldDescription, Match: duplicates.MatchDiffers, Values: []duplicates.Value{{Text: "Fiberline"}, {Text: "Shell"}}})
	}
	s := open(t, a, "/duplicates?open=pasta-1")
	for _, want := range []string{"Same account and amount, on Jun 30 and on Jul 3. Their descriptions differ, so look at them closely.",
		"Fiberline and Shell may be the same payment.", "Fiberline and Shell, \u2212$64.20", "If you keep both, we won't ask again about Fiberline and Shell."} {
		s.WaitFor(want, has(s, want))
	}
	decide(s, "keep")
	s.WaitFor("it among the kept ones", has(s, "Kept as separate 2"))
}

// TestTheSameTwoNames has three of nine groups with the same two names. Keeping one of them settles all.
func TestTheSameTwoNames(t *testing.T) {
	groups := made()
	var waits []*sample
	for _, g := range groups {
		if !g.Kept {
			waits = append(waits, g)
		}
	}
	for _, g := range waits[:3] {
		g.Name, g.OtherName, g.Remembers = "Fiberline", "Shell", true
	}
	first, fourth := waits[0].Entries[0].TransactionID, waits[3].Name
	s := open(t, &area{API: &madeUp{groups: groups}}, "/duplicates?open="+first)
	s.WaitFor("the card", has(s, "1 of 9"))
	decide(s, "keep")
	s.WaitFor("the fourth one", has(s, "1 of 6"))
	card(s, fourth)
}

// TestOnlyTheSameTwoNames has nothing left after that. No card of a settled one may stay.
func TestOnlyTheSameTwoNames(t *testing.T) {
	groups := made()[:3]
	for _, g := range groups {
		g.Kept, g.Name, g.OtherName, g.Remembers = false, "Fiberline", "Shell", true
	}
	s := open(t, &area{API: &madeUp{groups: groups}}, "/duplicates?open="+groups[1].Entries[0].TransactionID)
	s.WaitFor("the card", has(s, "of 3"))
	decide(s, "keep")
	s.WaitFor("the end", has(s, "Nothing looks entered twice."))
	s.WaitFor("the card to go", func() bool { return len(s.QueryAll("#pair")) == 0 })
	s.WaitFor("all of them among the kept ones", has(s, "Kept as separate 3"))
}

// TestOnAPhone has the name of a detail above its values, to be seen once and heard with each.
func TestOnAPhone(t *testing.T) {
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, true)
	s := webuitest.New(t).Open(t, "/duplicates", "/duplicates?open=wings-1", func(ctx context.Context, rc *router.Context) h.Node {
		return page.Page(example())(observers.WithMocks(ctx, window), rc)
	}, page.Copy)
	card(s, "DoorDash Wingstop")
	s.WaitFor("two columns", func() bool { return len(s.QueryAll("#pair thead th")) == 2 })
	cells := s.QueryAll("#pair tbody td")
	if len(cells) < 2 || cells[0].Text() != "Came fromTyped in" || !strings.HasPrefix(cells[1].Text(), "Came from") {
		t.Errorf("%d cells", len(cells))
	}
	if strings.Contains(s.QueryAll("#pair h2")[0].Text(), "4 of 9") {
		t.Errorf("phone heading should not crowd the title with the count badge: %q", s.QueryAll("#pair h2")[0].Text())
	}
	if !has(s, "4 of 9")() {
		t.Error("phone card should still show its position")
	}
	if _, shown := s.QueryAll("#merge")[0].Attr("aria-keyshortcuts"); shown {
		t.Error("phone merge button should hide the visual shortcut hint")
	}
	window.SetMediaQuery(ds.BelowMD, false)
	s.WaitFor("a column of names", func() bool { return len(s.QueryAll("#pair thead th")) == 3 })
	s.WaitFor("the count badge beside the heading", func() bool { return strings.Contains(s.QueryAll("#pair h2")[0].Text(), "4 of 9") })
	if sc, _ := s.QueryAll("#merge")[0].Attr("aria-keyshortcuts"); sc != "M" {
		t.Errorf("desktop merge button aria-keyshortcuts = %q, want M", sc)
	}
}

// TestOneKeyDecides walks down the list with the keyboard alone.
func TestOneKeyDecides(t *testing.T) {
	a := example()
	s := open(t, a, "/duplicates")
	card(s, "Halden Design payroll")
	press(s, "s")
	card(s, "Northwestern Regional")
	s.DispatchDocumentEventData("keydown", testkit.EventData{Key: "m", Repeat: true}) // a key that is held down
	press(s, "k")
	card(s, "Hotel Kawabata Kyoto")
	press(s, "m")
	card(s, "DoorDash Wingstop")
	if got := a.last(t); !slices.Equal(got.TickedIDs, []string{"hotel-1", "hotel-2"}) || len(a.merged) != 1 {
		t.Errorf("merged %+v", a.merged)
	}
	s.WaitFor("the answer to follow", has(s, "2 probable duplicates"))
}

func TestOneSwipeDecides(t *testing.T) {
	a := example()
	s := open(t, a, "/duplicates")
	card(s, "Halden Design payroll")
	swipeCard(s, 60) // not far enough
	swipeCard(s, -140)
	card(s, "Northwestern Regional")
	if len(a.merged) != 0 {
		t.Errorf("merged %+v before anybody did", a.merged)
	}
	swipeCard(s, 140)
	card(s, "Hotel Kawabata Kyoto")
	if len(a.merged) != 1 {
		t.Errorf("merged %+v, want one", a.merged)
	}
	s.WaitFor("the answer to follow", has(s, "2 probable duplicates"))
}

// TestTakenBack has a decision taken back elsewhere, which is what Undo does: the group waits again.
func TestTakenBack(t *testing.T) {
	s := open(t, example(), "/duplicates?open=coffee-1")
	card(s, "Blue Bottle Coffee")
	decide(s, "keep")
	card(s, "Everyday Checking to Rainy Day Savings")
	s.Press("button", "Kept as separate 2")
	s.WaitFor("the settled ones", has(s, "Metro fare"))
	for _, button := range s.QueryAll(`[data-row="coffee-1"] button`) {
		button.Click()
	}
	card(s, "Blue Bottle Coffee")
	s.WaitFor("it to wait again", has(s, "6 of 9"))
}

func TestTheLastOne(t *testing.T) {
	a := example()
	a.page = func(p *duplicates.Page) {
		p.Likely = nil
		p.Unclear = slices.DeleteFunc(p.Unclear, func(g duplicates.Group) bool { return g.Name != "Blue Bottle Coffee" })
		p.Answer = duplicates.Answer{Case: duplicates.Settled}
		if len(p.Unclear) > 0 {
			p.Answer = duplicates.Answer{Case: duplicates.Unclear, Count: 1, First: p.Unclear[0]}
		}
	}
	s := open(t, a, "/duplicates")
	card(s, "Blue Bottle Coffee")
	if !lacks(s, "Decide later")() {
		t.Error("there is no other one to go to")
	}
	decide(s, "keep")
	s.WaitFor("the end", has(s, "Nothing looks entered twice."))
	s.WaitFor("the card to go", func() bool { return len(s.QueryAll("#pair")) == 0 })
}

func TestSomebodyElseChangedIt(t *testing.T) {
	a := example()
	a.mergeErr = kernel.ErrConflict
	s := open(t, a, "/duplicates?open=wings-1")
	s.Press("button", "Category: Groceries, from entry 2")
	decide(s, "merge")
	s.WaitFor("the explanation", has(s, "One of these entries was changed just now."))
	decide(s, "merge")
	s.WaitFor("the second try", func() bool { a.lock.Lock(); defer a.lock.Unlock(); return len(a.merged) == 2 })
	if got := a.last(t).Right[duplicates.FieldCategory]; got != "wings-2" {
		t.Errorf("the choice was lost: %q", got)
	}
}

func TestViewersOnlyLook(t *testing.T) {
	a := example()
	a.page = func(p *duplicates.Page) { p.CanEdit = false }
	a.compare = func(c *duplicates.Comparison) { c.CanEdit = false }
	s := open(t, a, "/duplicates?open=wings-1")
	s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
	s.WaitFor("what differs", has(s, "Groceries"))
	if !lacks(s, "after merging")() {
		t.Error("a viewer cannot merge, so the balance after it says nothing")
	}
	for _, control := range s.QueryAll("button, input") {
		if name := control.Text(); name == "Ask again" || strings.HasPrefix(name, "Keep ") || strings.HasPrefix(name, "Merge") {
			t.Errorf("a viewer is offered %q", name)
		}
	}
	if inputs := s.QueryAll("input"); len(inputs) > 0 {
		t.Errorf("a viewer is offered %d inputs", len(inputs))
	}
	press(s, "m")
	swipeCard(s, 140)
	decide(s, "skip")
	card(s, "Osteria Lucia")
	if len(a.merged) > 0 {
		t.Error("a viewer merged")
	}
}

func TestOneFile(t *testing.T) {
	s := open(t, example(), "/duplicates?document=june")
	s.WaitFor("the answer", has(s, "This is about June.csv only."))
	for name, want := range map[string]string{"Back to June.csv": "/documents?open=june", "Show all duplicates": "/duplicates"} {
		if href, _ := s.Find("link", name).Attr("href"); href != want {
			t.Errorf("%s goes to %q", name, href)
		}
	}
	s.Press("link", "Osteria Lucia")
	card(s, "Osteria Lucia")
	s.WaitFor("the focus on the card", func() bool { return s.FocusedID() == "pair" })
}

func TestSettledElsewhere(t *testing.T) {
	s := open(t, example(), "/duplicates?open=gone")
	s.WaitFor("the explanation", has(s, "This is settled"))
	s.Press("button", "Go on")
	card(s, "Halden Design payroll")
}

func TestManyGroups(t *testing.T) {
	a := example()
	a.page = func(p *duplicates.Page) {
		g := p.Unclear[1]
		p.Unclear = nil
		for i := range 45 {
			g.ID = "many-" + strconv.Itoa(i)
			g.Entries = []duplicates.Entry{{TransactionID: g.ID}, {TransactionID: g.ID + "b"}}
			p.Unclear = append(p.Unclear, g)
		}
	}
	s := open(t, a, "/duplicates")
	rows := func(n int) func() bool {
		return func() bool {
			many := 0
			for _, row := range s.QueryAll("li") {
				if id, _ := row.Attr("data-row"); strings.HasPrefix(id, "many-") {
					many++
				}
			}
			return many == n
		}
	}
	s.WaitFor("the first ones", rows(20))
	s.Press("button", "Show 20 more of 25")
	s.WaitFor("more of them", rows(40))
	s.Press("button", "Show 5 more of 5")
	s.WaitFor("all of them", rows(45))
}

func TestLoadingFails(t *testing.T) {
	a := example()
	a.pageErr = errors.New("no")
	s := open(t, a, "/duplicates")
	s.WaitFor("the reason", has(s, "This could not be loaded"))
}

// TestEveryKindHasWords fails when the contract grows a kind the page cannot name.
func TestEveryKindHasWords(t *testing.T) {
	keys := map[string][]string{
		"from": {"manual", "imported", "scanned", "recurring", "assistant", "unknown"},
		"why": {string(duplicates.WhyTypedAndFile), string(duplicates.WhyTwoFiles), string(duplicates.WhyBillAndFile), string(duplicates.WhyBillAndTyped),
			string(duplicates.WhyAssistant), string(duplicates.WhyMatched), string(duplicates.WhyBills), string(duplicates.WhyTransfers), string(duplicates.WhyTransferAndFile),
			string(duplicates.WhyDays), string(duplicates.WhyBillDays), string(duplicates.WhyOtherName), string(duplicates.WhyBillTyped), string(duplicates.WhySameFile), string(duplicates.WhyTyped), string(duplicates.WhyMixed), string(duplicates.WhyUnknown)},
		"effect": {string(duplicates.Unworkable), string(duplicates.Unworkable) + "Low", string(duplicates.Planned), string(duplicates.Planned) + "Low",
			string(duplicates.Holds), string(duplicates.Owes), string(duplicates.Turns)},
		"field": {string(duplicates.FieldDay), string(duplicates.FieldDescription), string(duplicates.FieldCategory), string(duplicates.FieldMembers),
			string(duplicates.FieldGoal), string(duplicates.FieldHolding), string(duplicates.FieldBill), string(duplicates.FieldReports), string(duplicates.FieldMoneyBack), string(duplicates.FieldNote), string(duplicates.FieldTags), string(duplicates.FieldReceipts)},
		"kept": {string(duplicates.CarriedValue), string(duplicates.CarriedNote), string(duplicates.CarriedTag), string(duplicates.CarriedReceipts), string(duplicates.CarriedCleared),
			string(duplicates.CarriedEvent), string(duplicates.CarriedBill), string(duplicates.CarriedDebt), string(duplicates.CarriedRefund), string(duplicates.CarriedOrder),
			string(duplicates.CarriedStatement)},
		"line": {string(duplicates.CarriedCleared), string(duplicates.CarriedEvent), string(duplicates.CarriedRefund), string(duplicates.CarriedOrder)},
	}
	for _, key := range []string{duplicates.ProblemFew, duplicates.ProblemRight} {
		if page.Copy.Messages[key] == "" {
			t.Errorf("no words for %s", key)
		}
	}
	for part, names := range keys {
		for _, name := range names {
			key := "web.duplicates." + part + "." + name
			if _, plural := page.Copy.Plurals[key]; !plural && page.Copy.Messages[key] == "" {
				t.Errorf("no words for %s", key)
			}
		}
	}
}

// swipeCard moves a finger over the card, to the right above zero.
func swipeCard(s *webuitest.Screen, far float64) {
	at := func(x float64) testkit.EventData {
		return testkit.EventData{PointerID: 1, PointerType: "touch", ClientX: x}
	}
	pair := s.QueryAll("#pair")[0]
	pair.DispatchEventData("pointerdown", at(0))
	pair.DispatchEventData("pointermove", at(far))
	pair.DispatchEventData("pointerup", at(far))
}

type slowCompareAPI struct {
	duplicates.API
	gate chan struct{}
}

func (s slowCompareAPI) Compare(ctx context.Context, id string, ticked []string) (duplicates.Comparison, error) {
	select {
	case <-s.gate:
	case <-ctx.Done():
		return duplicates.Comparison{}, ctx.Err()
	}
	return s.API.Compare(ctx, id, ticked)
}

// TestListWaitsForFirstCard pins R7-13-2 and R7-7-7: while the first pair card is still loading,
// the list of duplicate groups waits so narrow screens do not paint the list and then push it off screen.
func TestListWaitsForFirstCard(t *testing.T) {
	slow := slowCompareAPI{API: example(), gate: make(chan struct{})}
	s := open(t, slow, "/duplicates")
	s.WaitFor("the answer", has(s, "4 probable duplicates"))
	if got := len(s.QueryAll("[data-row]")); got != 0 {
		close(slow.gate)
		t.Fatalf("rendered %d duplicate rows before first card loaded", got)
	}
	close(slow.gate)
	s.WaitFor("card and rows together", func() bool {
		return len(s.QueryAll("#pair")) == 1 && len(s.QueryAll("[data-row]")) > 0
	})
}
