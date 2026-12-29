// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package household_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/household"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// open shows the page at an address. The tests run on the made-up records until the kernel has the
// area.
func open(t *testing.T, area household.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/household", address, page.Page(area), page.Copy)
}

func has(s *webuitest.Screen, texts ...string) func() bool {
	return func() bool {
		return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(s.Text(), text) })
	}
}

func hasNot(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

// fixed is the example with another page, for the states the made-up records do not reach.
type fixed struct {
	household.API
	change func(*household.Page)
}

func (f fixed) Page(ctx context.Context, view household.View) (household.Page, error) {
	now, err := f.API.Page(ctx, view)
	f.change(&now)
	return now, err
}

func TestAnswers(t *testing.T) {
	debt := household.Debt{ID: "d", From: household.Who{ID: "sam", Name: "Sam"}, To: household.Who{Name: ""}, Amount: money.New(12_050, "USD")}
	for name, c := range map[string]struct {
		opening household.Opening
		want    string
	}{
		"one":      {household.Opening{Case: household.One, Count: 1, Largest: debt, Costs: 1, Since: day(time.May, 4)}, "Sam owes Somebody who left $120.50. That is for one shared cost, May 4."},
		"several":  {household.Opening{Case: household.Several, Count: 3, Largest: debt, Costs: 7, Since: day(time.May, 4)}, "The largest: Sam pays Somebody who left $120.50. That is for 7 shared costs since May 4."},
		"no day":   {household.Opening{Case: household.One, Count: 1, Largest: debt, Costs: 2}, "$120.50. That is for 2 shared costs."},
		"no cost":  {household.Opening{Case: household.One, Count: 1, Largest: debt}, "Sam owes Somebody who left $120.50."},
		"no costs": {household.Opening{Case: household.NoCosts}, "Nobody owes anybody. No cost has been split yet."},
		"alone":    {household.Opening{Case: household.Alone, Name: "Marcus"}, "Only Marcus is here so far."},
		"unclear":  {household.Opening{Case: household.Unclear}, "2 costs cannot be read, so nobody can say who owes whom."},
		"nobody":   {household.Opening{Case: household.Nobody}, "Who shares this money?"},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t, fixed{page.Example(), func(now *household.Page) { now.Opening, now.Unclear = c.opening, make([]household.Entry, 2) }}, "/household")
			s.WaitFor("the answer", has(s, c.want))
			if owed := c.opening.Count > 0; owed != has(s, "Settle up")() {
				t.Errorf("a way to settle up: %v", !owed)
			}
		})
	}
	t.Run("even", func(t *testing.T) {
		s := open(t, fixed{page.Example(), func(now *household.Page) { now.Opening = household.Opening{Case: household.Even, LastSplit: now.Today} }}, "/household")
		s.WaitFor("the answer", has(s, "Nobody owes anybody. The last cost was split today."))
	})
}

func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func TestSettleUpFromTheAnswer(t *testing.T) {
	s := open(t, page.Example(), "/household")
	s.Press("link", "Settle up")
	s.WaitFor("the payments", has(s, "To settle", "Mark as paid"))
	s.WaitFor("no way to where one is", hasNot(s, "Settle up"))
}

// TestTabsKeepOpeningInsideActivePanel verifies Household uses PageOpts.Tabs so the People/Shared
// costs tab strip stays fixed above the opening answer and Settle up link when switching tabs.
func TestTabsKeepOpeningInsideActivePanel(t *testing.T) {
	s := open(t, page.Example(), "/household")
	s.WaitFor("the answer", has(s, "Settle up"))
	if len(s.QueryAll("header[data-opening-head]")) != 0 {
		t.Fatal("tabbed Household page must not lift opening into header")
	}
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)) != 1 || len(s.QueryAll("[data-answer]")) != 1 {
		t.Fatal("opening answer must stand inside the active People tabpanel")
	}
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-links] a`)) != 1 {
		t.Fatal("Settle up link must stand inside the active People tabpanel")
	}
	s.Press("tab", "Shared costs")
	s.WaitFor("shared costs", has(s, "To settle"))
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)) != 1 || len(s.QueryAll("[data-answer]")) != 1 {
		t.Fatal("opening answer must stand inside the active Shared costs tabpanel")
	}
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-links] a`)) != 0 {
		t.Fatal("Shared costs tabpanel must not show Settle up link")
	}
}

// While everybody may do everything, nothing is said about it.
func TestRolesOnlyWhereTheyDiffer(t *testing.T) {
	owners := fixed{page.Example(), func(now *household.Page) {
		for i := range now.People {
			now.People[i].Role = "owner"
		}
	}}
	s := open(t, owners, "/household")
	s.WaitFor("the people", has(s, "Marcus", "Priya"))
	if has(s, "Owner")() {
		t.Error("the list says that everybody is an owner")
	}
	s.Press("link", "Marcus")
	s.WaitFor("the person", has(s, "Spent last month"))
	if has(s, "What they can do")() {
		t.Error("the drawer says what everybody can do")
	}
	s = open(t, page.Example(), "/household?open=priya")
	s.WaitFor("what the role and the PIN are not", has(s, "Change everything but the people. This prevents changes by mistake. It hides nothing, and whoever has the sign-in of this household can still get to its data.", "It counts on this device only and does not protect the data"))
}

// The picture says what the month leaves, and names everybody on both sides of the line.
func TestHowTheMonthWent(t *testing.T) {
	s := open(t, page.Example(), "/household")
	s.WaitFor("the picture", has(s, "$3,006.85 is left of what came in this month so far", "Marcus got", "Priya spent", "Spent, without a person", "Amounts in ISK are left out"))
	last := func(kept int64) household.API {
		return fixed{page.Example(), func(now *household.Page) { now.Course.Kept[len(now.Course.Kept)-1] = money.New(kept, "USD") }}
	}
	s = open(t, last(-31_000), "/household")
	s.WaitFor("too much spent", has(s, "$310 more went out than came in this month so far"))
	s = open(t, last(0), "/household")
	s.WaitFor("even", has(s, "As much went out as came in this month so far"))
	s = open(t, fixed{page.Example(), func(now *household.Page) { now.Course = nil }}, "/household")
	s.WaitFor("only the list", has(s, "Marcus"))
	if has(s, "this month so far")() {
		t.Error("a picture of nothing")
	}
}

func TestPeople(t *testing.T) {
	s := open(t, page.Example(), "/household")
	s.WaitFor("the figures", has(s, "$1,467,000.35", "ithout ISK", "Spent $2,010.40 and got $4,250 this month", "New entries go to Marcus", "Can edit", "6 transactions this month"))
	if href, _ := s.Find("link", "Choose").Attr("href"); href != "/transactions?from=2026-06-01&member=none&to=2026-06-08" {
		t.Errorf("the transactions without a person are at %q", href)
	}
	s.Press("link", "Priya")
	s.WaitFor("the person", has(s, "Priya has $61,200 and is owed", "Spent last month", "3 accounts", "A PIN is set. "))
}

// partly is a household whose records began in the middle of last month.
type partly struct{ household.API }

func (p partly) Open(ctx context.Context, id string) (household.Details, error) {
	out, err := p.API.Open(ctx, id)
	if out.Person != nil {
		out.Person.LastFrom = time.Date(2026, 5, 20, 0, 0, 0, 0, time.UTC)
	}
	return out, err
}

func TestLastMonthInPart(t *testing.T) {
	s := open(t, partly{page.Example()}, "/household?open=priya")
	s.WaitFor("from when", has(s, "Spent last month, from May 20", "Came in last month, from May 20"))
}

func TestSplitACost(t *testing.T) {
	area := page.Example()
	s := open(t, area, "/household")
	s.Press("link", "Theo")
	s.WaitFor("nothing to settle", has(s, "Theo has $0."))
	s.Press("button", "Close")
	s.Press("button", "Split a cost")
	s.Fill("Amount", "100.01")
	s.WaitFor("the parts, to the cent", has(s, "What each one bears", "$25.01", "$25.00"))
	s.Press("button", "Split cost")
	s.WaitFor("the cost in the list", has(s, "Marcus paid, today", "$100.01"))
}

func TestARefusedCostKeepsWhatWasTyped(t *testing.T) {
	s := open(t, page.Example(), "/household?view=split&open=new&amount=12.50&title=Taxi&currency=EUR")
	s.WaitFor("the words of the address", func() bool { return s.Field("Amount").Value() == "12.50" && s.Field("What for").Value() == "Taxi" })
	s.Fill("Amount", "0")
	s.Press("button", "Split cost")
	s.WaitFor("the refusal", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	if got := s.Field("What for").Value(); got != "Taxi" {
		t.Errorf("the form lost what was typed: %q", got)
	}
}

func TestSettleUp(t *testing.T) {
	s := open(t, page.Example(), "/household?view=split")
	open := func() int {
		return strings.Count(s.Text(), "Mark as paid")
	}
	s.WaitFor("the payments", func() bool { return open() > 1 })
	for left := open(); left > 0; left = open() {
		var pay *testkit.TestEl
		for _, b := range s.QueryAll("button") {
			if strings.TrimSpace(b.Text()) == "Mark as paid" {
				pay = b
				break
			}
		}
		if pay == nil {
			t.Fatal("no Mark as paid button")
		}
		s.User.Click(pay)
		s.WaitFor("one payment fewer", func() bool { return open() < left })
	}
	s.WaitFor("the answer", has(s, "Nobody owes anybody."))
}

func TestPayAPart(t *testing.T) {
	s := open(t, page.Example(), "/household?view=split")
	var other *testkit.TestEl
	s.WaitFor("other amount button", func() bool {
		for _, b := range s.QueryAll("button") {
			if strings.TrimSpace(b.Text()) == "Other amount" {
				other = b
				return true
			}
		}
		return false
	})
	s.User.Click(other)
	s.Fill("Amount", "99999999")
	s.Press("button", "Save payment")
	s.WaitFor("too much to be refused", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	s.Fill("Amount", "10")
	s.Press("button", "Save payment")
	s.WaitFor("the payment in the list", func() bool { return has(s, "$10.00")() && len(s.QueryAll(`[role="dialog"]`)) == 0 })
}

// Every refusal and every way in has a drawer of its own.
func TestDrawers(t *testing.T) {
	for address, want := range map[string]string{
		"open=lake":            "Priya paid $12,480, May 26.",
		"open=back":            "Marcus gave Priya $4,000, Jun 3.",
		"open=nothing":         "This no longer exists",
		"pay=gone":             "This no longer exists",
		"edit=back":            "This no longer exists",
		"edit=phone":           "As it was saved",
		"edit=priya":           "Edit Priya",
		"pin=priya":            "Remove PIN",
		"remove=marcus":        "Marcus is the only owner.",
		"remove=priya":         "Settle up first.",
		"remove=theo":          "60% of Joint savings",
		"open=new":             "Change everything but the people.",
		"view=split&open=new":  "What each one bears",
		"view=split&open=jo":   "Jo (left)$45.00",
		"open=moving&pin=theo": "Save PIN",
	} {
		t.Run(address, func(t *testing.T) {
			s := open(t, page.Example(), "/household?"+address)
			if strings.HasSuffix(address, "split&open=new") {
				s.Fill("Amount", "10")
			}
			s.WaitFor("the drawer", has(s, want))
		})
	}
}

func TestAddChangeAndRemoveAPerson(t *testing.T) {
	area := page.Example()
	s := open(t, area, "/household")
	s.Press("button", "Add person")
	s.Fill("Name", "priya")
	save := func() { s.User.Click(s.QueryAll(`button[type="submit"]`)[0]) }
	save()
	s.WaitFor("the name to be refused", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	s.Fill("Name", "Alma")
	save()
	s.WaitFor("the new person", func() bool { return strings.Contains(s.Text(), "Alma") && len(s.QueryAll(`[role="dialog"]`)) == 0 })
	s = open(t, area, "/household?remove=theo")
	s.Press("button", "Remove Theo")
	s.WaitFor("Theo to go", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 && !strings.Contains(s.Text(), "Theo") })
}

func TestSetAPIN(t *testing.T) {
	s := open(t, page.Example(), "/household?pin=theo")
	s.Fill("New PIN", "12")
	s.Press("button", "Save PIN")
	s.WaitFor("the short PIN to be refused", func() bool { return len(s.QueryAll(`[aria-invalid="true"]`)) == 1 })
	s.Fill("New PIN", "7391")
	s.Press("button", "Save PIN")
	s.WaitFor("the message", has(s, "PIN set"))
}

func TestViewersOnlyLook(t *testing.T) {
	area := fixed{page.Example(), func(now *household.Page) { now.CanEdit, now.CanManage, now.CanSplit = false, false, false }}
	for _, address := range []string{"/household", "/household?view=split", "/household?open=lake"} {
		s := open(t, area, address)
		s.WaitFor("the note", has(s, "You can look at this page, but not change it."))
		for _, button := range s.QueryAll("button") {
			if slices.Contains([]string{"Split a cost", "Add person", "Mark as paid", "Other amount", "Edit", "Delete"}, button.Text()) {
				t.Errorf("%s: a viewer is offered %q", address, button.Text())
			}
		}
	}
}

func TestAConflictKeepsWhatWasTyped(t *testing.T) {
	s := open(t, &conflicting{API: page.Example()}, "/household?edit=phone")
	s.Fill("What for", "Phone bill")
	s.Press("button", "Save changes")
	s.WaitFor("the question", has(s, "Someone changed this while you were editing"))
	if got := s.Field("What for").Value(); got != "Phone bill" {
		t.Errorf("the form lost what was typed: %q", got)
	}
}

// conflicting is the example while somebody else edits the same cost.
type conflicting struct {
	household.API
	saved atomic.Bool
}

func (c *conflicting) CostForm(ctx context.Context, id string) (household.CostForm, error) {
	form, err := c.API.CostForm(ctx, id)
	if c.saved.Load() {
		form.Edit.What = "Internet"
	}
	return form, err
}

func (c *conflicting) EditCost(context.Context, household.CostEdit) (kernel.Receipt, error) {
	c.saved.Store(true)
	return kernel.Receipt{}, kernel.ErrConflict
}

func TestNewCostPrefillsPayer(t *testing.T) {
	s := open(t, page.Example(), "/household?view=split&open=new&title=Groceries&amount=42.10&currency=USD&day=2026-03-18&payer=theo")
	s.WaitFor("cost form", has(s, "Paid by"))
	var found bool
	for _, r := range s.QueryAll(`[role="dialog"] input[type="radio"]`) {
		if v, _ := r.Attr("value"); v == "theo" {
			_, checked := r.Attr("checked")
			found = checked
		}
	}
	if !found {
		t.Error("expected payer radio for theo to be checked")
	}
}

func TestNewCostFromJointTransactionLeavesPayerEmpty(t *testing.T) {
	s := open(t, page.Example(), "/household?view=split&open=new&transaction=tx-barbers&title=Main+Street+Barbers&amount=44.71&currency=USD&day=2026-03-18")
	s.WaitFor("cost form", has(s, "Paid by"))
	for _, r := range s.QueryAll(`[role="dialog"] input[type="radio"]`) {
		name, _ := r.Attr("name")
		if name != "payerId" {
			continue
		}
		if _, checked := r.Attr("checked"); checked {
			v, _ := r.Attr("value")
			t.Errorf("joint account split must leave payer empty, but %q is checked", v)
		}
	}
}

func TestCostDetailsLinksToPayment(t *testing.T) {
	api := withLinkedCost{API: page.Example(), costID: "lake", txnID: "tx-barbers"}
	s := open(t, api, "/household?open=lake")
	s.WaitFor("cost details", has(s, "Open payment"))
	links := s.QueryAll(`[role="dialog"] a[href="/transactions?open=tx-barbers"]`)
	if len(links) == 0 {
		t.Fatal("expected link to /transactions?open=tx-barbers in linked cost drawer")
	}
}

type withLinkedCost struct {
	household.API
	costID, txnID string
}

func (w withLinkedCost) Open(ctx context.Context, id string) (household.Details, error) {
	d, err := w.API.Open(ctx, id)
	if err == nil && d.Cost != nil && id == w.costID {
		d.Cost.TransactionID = w.txnID
	}
	return d, err
}

func TestViewerBlockedFromFormDrawers(t *testing.T) {
	area := fixed{page.Example(), func(now *household.Page) { now.CanEdit, now.CanManage, now.CanSplit = false, false, false }}
	for _, addr := range []string{"/household?view=split&open=new", "/household?edit=phone", "/household?open=new", "/household?remove=theo"} {
		s := open(t, area, addr)
		s.WaitFor("viewer notice", has(s, "You can look here, but not make this change."))
		if len(s.QueryAll(`[role="dialog"] button[type="submit"]`)) > 0 {
			t.Errorf("%s: viewer saw a submit button", addr)
		}
	}
}

func TestViewerBlockedFromOtherPINDrawer(t *testing.T) {
	s := open(t, &noPIN{API: page.Example()}, "/household?pin=marcus")
	s.WaitFor("viewer notice", has(s, "You can look here, but not make this change."))
	if len(s.QueryAll(`[role="dialog"] button[type="submit"]`)) > 0 {
		t.Error("viewer saw a submit button on owner's PIN drawer")
	}
}

type noPIN struct{ household.API }

func (n *noPIN) Open(ctx context.Context, id string) (household.Details, error) {
	d, err := n.API.Open(ctx, id)
	if d.Person != nil {
		d.Person.CanSetPIN = false
	}
	return d, err
}

func TestClearPINBlankShowsMissingAndSuccessDismissesToast(t *testing.T) {
	s := open(t, &pinStub{API: page.Example()}, "/household?pin=priya")
	s.WaitFor("PIN form", has(s, "Remove PIN"))
	s.Press("button", "Remove PIN")
	s.WaitFor("missing PIN message", has(s, "Enter the current PIN."))
	s.Fill("Present PIN", "0000")
	s.Press("button", "Remove PIN")
	s.WaitFor("wrong PIN toast", has(s, "This is not the right PIN."))
	s.Fill("Present PIN", "4711")
	s.Press("button", "Remove PIN")
	s.WaitFor("cleared toast", has(s, "PIN removed"))
	s.WaitFor("wrong PIN toast dismissed", hasNot(s, "This is not the right PIN."))
}

type pinStub struct{ household.API }

func (p *pinStub) Open(ctx context.Context, id string) (household.Details, error) {
	d, err := p.API.Open(ctx, id)
	if d.Person != nil {
		d.Person.HasPIN, d.Person.AsksPIN, d.Person.CanSetPIN = true, true, true
	}
	return d, err
}

func (p *pinStub) ClearPIN(_ context.Context, _, present string) error {
	if present != "4711" {
		var problems kernel.Problems
		problems.Add("present", household.ProblemPINWrong)
		return problems.Err()
	}
	return nil
}

func TestPersonMoneyTotalsUseStyledClientSideLinks(t *testing.T) {
	s := open(t, page.Example(), "/household?open=priya")
	s.WaitFor("person drawer", has(s, "Spent last month"))
	links := s.QueryAll(`[role="dialog"] a[href^="/transactions?member=priya&flow="]`)
	if len(links) == 0 {
		t.Fatal("expected spent/income links in person drawer")
	}
	for _, a := range links {
		if cls, ok := a.Attr("class"); !ok || strings.TrimSpace(cls) == "" {
			t.Errorf("money total link %q is missing design link styling class", a.Text())
		}
	}
}

// broken cannot be read.
type broken struct{ household.API }

func (broken) Page(context.Context, household.View) (household.Page, error) {
	return household.Page{}, errors.New("disk")
}

// The room for an answer goes when none will come, or the reason would stand below a hole.
func TestAFailedLoadKeepsNoRoomForAnAnswer(t *testing.T) {
	s := open(t, broken{page.Example()}, "/household")
	s.WaitFor("the reason", has(s, "Try again"))
	if got := len(s.QueryAll(`[data-pending="true"]`)); got != 0 {
		t.Errorf("%d answers still keep their room", got)
	}
	if got := len(s.QueryAll(`[data-answer]`)); got != 0 {
		t.Errorf("failed load rendered %d answer elements: %s", got, s.Text())
	}
}
