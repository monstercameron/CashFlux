// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package duplicates_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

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

func example() *area { return &area{API: page.Example()} }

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
	s.WaitFor("the answer", has(s, "4 transactions were probably entered more than once. They make your balances $12,518.49 too low. That leaves out amounts in JPY, which have no exchange rate."))
	for _, text := range []string{
		"Probably entered twice", "DoorDash Wingstop", "One was typed in, the other came from June.csv.",
		"Might both be real", "Everyday Checking to Rainy Day Savings", "Jun 30 and Jul 3", "3 entries", "Kept as separate",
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
		"one likely":    {only(duplicates.Likely, func(p duplicates.Page) duplicates.Group { return p.Likely[3] }, duplicates.TooLow), "DoorDash Wingstop, $38.49 on Jun 21, was probably entered twice."},
		"too high":      {several(duplicates.TooHigh), "They make your balances $12,518.49 too high."},
		"even":          {several(duplicates.Even), "4 transactions were probably entered more than once. Transactions"},
		"no rate":       {several(duplicates.Unknown, "JPY"), "How much that changes your balances is not known, because JPY has no exchange rate."},
		"days apart":    {only(duplicates.Unclear, unclear(0), ""), "Osteria Lucia is there on Jun 30 and on Jul 3. Both may be real."},
		"twice":         {only(duplicates.Unclear, unclear(1), ""), "Blue Bottle Coffee is there twice on Jul 2. Both may be real."},
		"three times":   {only(duplicates.Unclear, unclear(3), ""), "Corner Market is there 3 times on Jun 28. All of them may be real."},
		"only settled":  {only(duplicates.Settled, nil, ""), "Nothing looks entered twice."},
		"nothing there": {only(duplicates.None, nil, ""), "Two entries count as copies when"},
	} {
		t.Run(name, func(t *testing.T) {
			a := example()
			a.page = test.page
			s := open(t, a, "/duplicates")
			words := strings.Fields(test.want)
			s.WaitFor(test.want, func() bool {
				return strings.Contains(strings.Join(strings.Fields(s.Text()), ""), strings.Join(words, ""))
			})
		})
	}
}

func TestMergeTwo(t *testing.T) {
	a := example()
	s := open(t, a, "/duplicates?open=wings-2") // any entry of a group opens it
	s.WaitFor("the balance", has(s, "You owe $1,848.20 on Rewards Card now, and $1,809.71 after merging."))
	for _, text := range []string{"Which one is right?", "Kept from both", "Tag work", "1 receipt", "From entry 1", "From June.csv"} {
		s.WaitFor(text, has(s, text))
	}
	s.Press("radio", "Groceries")
	s.Press("button", "Merge into one")
	s.WaitFor("the group to go", lacks(s, "DoorDash Wingstop"))
	s.WaitFor("the new answer", has(s, "3 transactions were probably entered more than once."))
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
	s.Press("button", "Merge 2 into one")
	s.WaitFor("the drawer to close", lacks(s, "Which ones are the same payment?"))
	if got := a.last(t).TickedIDs; !slices.Equal(got, []string{"market-1", "market-3"}) {
		t.Errorf("merged %v", got)
	}
}

func TestEffects(t *testing.T) {
	for id, wants := range map[string][]string{
		"rent-1":    {"New roof gets $12,480 back.", "You set this balance yourself on Jul 2.", "Split: Home repair, Insurance", "Counts in budgets and reports", "Paid Roof repair"},
		"pay-1":     {"The balance of Everyday Checking stays as it is today. On Friday it will be $2,940 lower than planned now."},
		"moved-1":   {"Everyday Checking holds $18,431.18 now, and $18,681.18 after merging.", "Rainy Day Savings holds $9,120 now, and $8,870 after merging."},
		"parking-1": {"Merging opens that match again.", "Ticked on the Jun 30 statement"},
		"pasta-1":   {"Which one is right?", "Jul 3", "The entries say the same about everything else."},
		"coffee-1":  {"The entries say the same about everything."},
	} {
		t.Run(id, func(t *testing.T) {
			s := open(t, example(), "/duplicates?open="+id)
			for _, want := range wants {
				s.WaitFor(want, has(s, want))
			}
		})
	}
}

func TestKeepAndAskAgain(t *testing.T) {
	s := open(t, example(), "/duplicates?open=coffee-1")
	s.WaitFor("the drawer", has(s, "The entries"))
	for _, button := range s.QueryAll(`[role="dialog"] button`) {
		if button.Text() == "Keep both" {
			button.Click()
		}
	}
	s.WaitFor("the drawer to close", lacks(s, "The entries"))
	s.WaitFor("it to be settled", lacks(s, "Blue Bottle Coffee"))
	s.Press("button", "Kept as separate 2")
	s.WaitFor("the settled ones", has(s, "Blue Bottle Coffee"))
	s.Press("link", "Blue Bottle Coffee")
	s.WaitFor("the drawer", has(s, "The entries"))
	for _, button := range s.QueryAll(`[role="dialog"] button`) {
		if button.Text() == "Ask again" {
			button.Click()
		}
	}
	s.WaitFor("the drawer to close", lacks(s, "The entries"))
	s.WaitFor("it to be back", has(s, "A bank lists each payment once."))
}

func TestSomebodyElseChangedIt(t *testing.T) {
	a := example()
	a.mergeErr = kernel.ErrConflict
	s := open(t, a, "/duplicates?open=wings-1")
	s.Press("radio", "Groceries")
	s.Press("button", "Merge into one")
	s.WaitFor("the explanation", has(s, "One of these entries was changed just now."))
	s.Press("button", "Merge into one")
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
	s.WaitFor("what differs", has(s, "Dining in entry 1"))
	if !lacks(s, "after merging")() {
		t.Error("a viewer cannot merge, so the balance after it says nothing")
	}
	for _, control := range s.QueryAll("button, input") {
		if name := control.Text(); name == "Compare" || name == "Ask again" || strings.HasPrefix(name, "Keep ") || strings.HasPrefix(name, "Merge") {
			t.Errorf("a viewer is offered %q", name)
		}
	}
	if inputs := s.QueryAll("input"); len(inputs) > 0 {
		t.Errorf("a viewer is offered %d inputs", len(inputs))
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
	s.WaitFor("the drawer", has(s, "The entries"))
}

func TestSettledElsewhere(t *testing.T) {
	s := open(t, example(), "/duplicates?open=gone")
	s.WaitFor("the explanation", has(s, "This is settled"))
	s.WaitFor("the drawer", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 1 })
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
			string(duplicates.WhyDays), string(duplicates.WhyBillDays), string(duplicates.WhySameFile), string(duplicates.WhyTyped), string(duplicates.WhyMixed), string(duplicates.WhyUnknown)},
		"effect": {string(duplicates.Unworkable), string(duplicates.Unworkable) + "Low", string(duplicates.Planned), string(duplicates.Planned) + "Low",
			string(duplicates.Holds), string(duplicates.Owes), string(duplicates.Turns)},
		"field": {string(duplicates.FieldDay), string(duplicates.FieldDescription), string(duplicates.FieldCategory), string(duplicates.FieldMembers),
			string(duplicates.FieldGoal), string(duplicates.FieldHolding), string(duplicates.FieldBill), string(duplicates.FieldReports)},
		"kept": {string(duplicates.CarriedValue), string(duplicates.CarriedNote), string(duplicates.CarriedTag), string(duplicates.CarriedReceipts), string(duplicates.CarriedCleared),
			string(duplicates.CarriedEvent), string(duplicates.CarriedBill), string(duplicates.CarriedDebt), string(duplicates.CarriedRefund), string(duplicates.CarriedOrder)},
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
