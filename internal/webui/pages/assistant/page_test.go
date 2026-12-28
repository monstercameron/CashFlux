// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package assistant_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/rx"
	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/assistant"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// watched is the example with a record of what was sent, and with answers of a test's own.
type watched struct {
	assistant.API
	// page, talk and preview change what the example answers. They are set before the page opens.
	page    func(*assistant.Page)
	talk    func(*assistant.Conversation)
	preview func(*assistant.Preview)
	month   func(*assistant.Insights)
	refuse  error
	hold    bool // an answer stays at its first word until it is stopped

	mu   sync.Mutex
	sent []assistant.Sending
	made []assistant.Approval
}

func (w *watched) Page(ctx context.Context, view assistant.View) (assistant.Page, error) {
	out, err := w.API.Page(ctx, view)
	if w.page != nil {
		w.page(&out)
	}
	return out, err
}

func (w *watched) Conversation(ctx context.Context, id string) (assistant.Conversation, error) {
	out, err := w.API.Conversation(ctx, id)
	if w.talk != nil && err == nil {
		w.talk(&out)
	}
	return out, err
}

func (w *watched) Preview(ctx context.Context, id string, share assistant.Share) (assistant.Preview, error) {
	out, err := w.API.Preview(ctx, id, share)
	if w.preview != nil && err == nil {
		w.preview(&out)
	}
	return out, err
}

func (w *watched) Insights(ctx context.Context) (assistant.Insights, error) {
	out, err := w.API.Insights(ctx)
	if w.month != nil {
		w.month(&out)
	}
	return out, err
}

func (w *watched) Ask(ctx context.Context, q assistant.Question) (assistant.Asked, error) {
	if w.refuse != nil {
		return assistant.Asked{}, w.refuse
	}
	return w.API.Ask(ctx, q)
}

func (w *watched) Send(ctx context.Context, s assistant.Sending, words func(string)) (assistant.Message, error) {
	w.mu.Lock()
	w.sent = append(w.sent, s)
	w.mu.Unlock()
	return w.API.Send(ctx, s, func(text string) {
		words(text)
		if w.hold {
			<-ctx.Done()
		}
	})
}

func (w *watched) Approve(ctx context.Context, a assistant.Approval) (kernel.Receipt, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.made = append(w.made, a)
	if w.refuse != nil {
		return kernel.Receipt{}, w.refuse
	}
	return w.API.Approve(ctx, a)
}

func (w *watched) sendings() []assistant.Sending {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.sent)
}

func open(t *testing.T, api assistant.API, address string) *webuitest.Screen {
	t.Helper()
	return webuitest.New(t).Open(t, "/assistant", address, page.Page(api), page.Copy)
}

// has reports whether the page shows all of these texts.
func has(s *webuitest.Screen, texts ...string) func() bool {
	return func() bool {
		shown := s.Text()
		return !slices.ContainsFunc(texts, func(text string) bool { return !strings.Contains(shown, text) })
	}
}

func lacks(s *webuitest.Screen, text string) func() bool {
	return func() bool { return !strings.Contains(s.Text(), text) }
}

// box is the field for a question. While a conversation is open its name is only heard.
func box(s *webuitest.Screen) *testkit.TestEl { return s.Find("textbox", "Your question") }

func TestStart(t *testing.T) {
	s := open(t, page.Example(), "/assistant")
	s.WaitFor("the worst finding", has(s, "7 things are worth a look. First: Netflix was charged 2 times, $15.49 each time."))
	s.WaitFor("where a question goes", has(s, "Stays on this device"))
	s.WaitFor("who can read along", has(s, "Everybody in the household can read these."))
	s.Press("button", "Show 6 more")
	s.WaitFor("the oldest conversation", has(s, "School fees"))
	if s.Title() != "Assistant" {
		t.Errorf("title %q", s.Title())
	}
}

func TestAnswers(t *testing.T) {
	limit := money.New(500, "USD")
	for name, c := range map[string]struct {
		change func(*assistant.Page)
		want   string
	}{
		"one":     {func(p *assistant.Page) { p.Findings = 1 }, "One thing is worth a look: Netflix"},
		"none":    {func(p *assistant.Page) { p.Findings, p.First, p.Unchecked = 0, nil, nil }, "Nothing looks unusual in your accounts right now."},
		"partial": {func(p *assistant.Page) { p.Findings, p.First = 0, nil }, "There is no exchange rate for CHF."},
		"limit":   {func(p *assistant.Page) { p.Service.State, p.Service.Limit = assistant.LimitReached, &limit }, "You have used the $5 you allow for AI this month."},
		"key":     {func(p *assistant.Page) { p.Service.State = assistant.KeyRefused }, "OpenAI did not accept your key."},
		"empty":   {func(p *assistant.Page) { *p = assistant.Page{Today: p.Today, Empty: true, CanEdit: true} }, "Add an account first."},
		"viewer":  {func(p *assistant.Page) { p.CanEdit = false }, "You can look at this page, but not change it."},
	} {
		t.Run(name, func(t *testing.T) {
			s := open(t, &watched{API: page.Example(), page: c.change}, "/assistant")
			s.WaitFor(c.want, has(s, c.want))
		})
	}
}

func TestSuggestionStaysOnTheDevice(t *testing.T) {
	api := &watched{API: page.Example()}
	s := open(t, api, "/assistant")
	s.Press("button", "Which bills are due?")
	s.WaitFor("the answer", has(s, "3 bills are due until Dec 31, $218.40 together."))
	s.WaitFor("where it came from", has(s, "Worked out on this device"))
	if sent := api.sendings(); len(sent) != 0 {
		t.Errorf("sent %v", sent)
	}
	s.Press("button", "How I got this")
	s.WaitFor("the reassurance", has(s, "Nothing left this device."))
}

func TestNothingIsSentWithoutAPress(t *testing.T) {
	api := &watched{API: page.Example()}
	s := open(t, api, "/assistant")
	s.Fill("Your question", "Should we move?")
	s.Press("button", "Ask")
	s.WaitFor("what would be sent", has(s, "14 category names"))
	s.WaitFor("what stays", has(s, "Notes, files and account numbers"))
	s.WaitFor("the cost", has(s, "Costs $0.02 at most."))
	s.Press("radio", "Payments and shops too")
	s.WaitFor("the new cost", has(s, "Costs $0.07 at most."))
	if sent := api.sendings(); len(sent) != 0 {
		t.Fatalf("sent %v before anybody agreed", sent)
	}
	s.Press("button", "Send to OpenAI")
	s.WaitFor("the answer", has(s, "would save about $90 a month"))
	s.WaitFor("what it saw", has(s, "From OpenAI, which saw payments and shops"))
	s.WaitFor("what holds from now on", has(s, "Sends payments and shops to OpenAI"))
	if sent := api.sendings(); len(sent) != 1 || sent[0].Share != assistant.Detail || sent[0].Stamp == "" {
		t.Errorf("sent %+v", sent)
	}
}

// A question opens its conversation and what would be sent on this page, and closing that stays here.
func TestAQuestionStaysOnThePage(t *testing.T) {
	var at *router.Context
	shown := page.Page(page.Example())
	s := webuitest.New(t).Open(t, "/assistant", "/assistant?view=ask", func(ctx context.Context, rc *router.Context) h.Node {
		at = rc
		return shown(ctx, rc)
	}, page.Copy)
	path := func(when string) {
		t.Helper()
		if got := at.Location(rx.Untracked()).Path; got != "/assistant" {
			t.Errorf("%s the address is on %q", when, got)
		}
	}
	s.Fill("Your question", "Should we move?")
	s.Press("button", "Ask")
	s.WaitFor("what would be sent", has(s, "14 category names"))
	path("after a question")
	s.Press("button", "Not now")
	s.WaitFor("the drawer to close", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
	path("after the drawer closed")
}

func TestNotNow(t *testing.T) {
	api := &watched{API: page.Example()}
	s := open(t, api, "/assistant?open=car&send=car-2")
	s.Press("button", "Not now")
	s.WaitFor("the drawer to close", func() bool { return len(s.QueryAll(`[role="dialog"]`)) == 0 })
	s.WaitFor("the way back", has(s, "Ask OpenAI"))
	if len(api.sendings()) != 0 {
		t.Error("something was sent")
	}
}

func TestTooDear(t *testing.T) {
	api := &watched{API: page.Example(), preview: func(p *assistant.Preview) {
		p.Problem = &kernel.Problem{Code: assistant.ProblemCost, Args: []any{money.New(700, "USD"), money.New(458, "USD")}}
	}}
	s := open(t, api, "/assistant?open=car&send=car-2")
	s.WaitFor("the reason", has(s, "This could cost $7, more than the $4.58 left this month."))
	if _, off := s.Find("button", "Send to OpenAI").Attr("disabled"); !off {
		t.Error("it can be sent all the same")
	}
}

func TestStopAndAskAgain(t *testing.T) {
	s := open(t, &watched{API: page.Example(), hold: true}, "/assistant?open=failed")
	s.WaitFor("the reason", has(s, "OpenAI did not answer. Your question is kept."))
	s.Press("button", "Ask again")
	s.Press("button", "Stop")
	s.WaitFor("the end", has(s, "Response stopped"))
	if has(s, "would save about $90 a month")() {
		t.Error("it went on")
	}
}

// A question that got no answer says why, and not that the service would have to see more.
func TestAFailedAnswerAsksForNothing(t *testing.T) {
	s := open(t, &watched{API: page.Example(), talk: func(c *assistant.Conversation) {
		for i := range c.Messages {
			if c.Messages[i].ID == "failed-2" {
				c.Messages[i].Needs = assistant.Totals
			}
		}
	}}, "/assistant?open=failed")
	s.WaitFor("the reason", has(s, "OpenAI did not answer. Your question is kept."))
	if has(s, "To say more I would need")() {
		t.Error("it asks to see more")
	}
}

// With AI off nothing is sent, whatever the conversation allowed before, and an answer from then keeps
// the name of its service.
func TestAConversationWhileAIIsOff(t *testing.T) {
	for service, from := range map[string]string{"Example AI": "From Example AI, which saw", "": "From an AI service"} {
		s := open(t, &watched{API: page.Example(), talk: func(c *assistant.Conversation) {
			c.Share, c.Service = assistant.Totals, assistant.Service{State: assistant.Off}
			for i := range c.Messages {
				c.Messages[i].Service = service
			}
		}}, "/assistant?open=year")
		s.WaitFor("who answered", has(s, from))
		if !has(s, "Stays on this device")() || has(s, "Sends totals")() {
			t.Errorf("it says that something is sent: %s", s.Text())
		}
	}
}

func TestEditQuestion(t *testing.T) {
	s := open(t, page.Example(), "/assistant?open=old-0")
	s.WaitFor("the answer", has(s, "in cash and savings"))
	s.Press("button", "More actions")
	s.Press("menuitem", "Edit question")
	if got := box(s).Value(); got != "Kept answers" {
		t.Errorf("the box holds %q", got)
	}
	s.User.Clear(box(s))
	s.User.Type(box(s), "Which bills are due?")
	s.Press("button", "Send")
	s.WaitFor("the new answer", has(s, "3 bills are due"))
	s.WaitFor("the old one to go", lacks(s, "in cash and savings"))
}

func TestARefusedQuestionIsKept(t *testing.T) {
	s := open(t, &watched{API: page.Example(), refuse: errors.New("disk")}, "/assistant")
	s.Fill("Your question", "Should we move?")
	s.Press("button", "Ask")
	s.WaitFor("the question to return", func() bool { return s.Field("Your question").Value() == "Should we move?" })
}

func TestNoService(t *testing.T) {
	for state, want := range map[assistant.ServiceState]string{
		assistant.NoService: "Set up an AI service", assistant.Offline: "You are offline.", assistant.LimitReached: "Change limit",
	} {
		s := open(t, &watched{API: page.Example(), talk: func(c *assistant.Conversation) { c.Service.State = state }}, "/assistant?open=car")
		s.WaitFor(string(state), has(s, want))
		if has(s, "Ask OpenAI")() {
			t.Errorf("%s: the service is offered", state)
		}
	}
}

func TestProposal(t *testing.T) {
	api := &watched{API: page.Example()}
	s := open(t, api, "/assistant?open=tidy")
	s.WaitFor("the proposal", has(s, "4 changes to check"))
	s.Press("button", "Check them")
	s.WaitFor("what is not possible", has(s, "It was deleted meanwhile."))
	s.Press("checkbox", "Include the change to Costco Wholesale, Mountain View")
	s.Press("button", "Make 2 changes")
	s.WaitFor("the outcome", has(s, "2 of 4 changes made"))
	if len(api.made) != 1 || !slices.Equal(api.made[0].ChangeIDs, []string{"aldi", "rule"}) || api.made[0].Stamp != "1" {
		t.Errorf("approved %+v", api.made)
	}
}

func TestProposalChangedMeanwhile(t *testing.T) {
	s := open(t, &watched{API: page.Example(), refuse: kernel.ErrConflict}, "/assistant?open=tidy&review=plan")
	s.Press("button", "Make 3 changes")
	s.WaitFor("the explanation", has(s, "Your data changed meanwhile. Look at the changes again."))
	s.WaitFor("the button to stay", has(s, "Make 3 changes"))
}

func TestDecline(t *testing.T) {
	s := open(t, page.Example(), "/assistant?open=tidy&review=plan")
	s.Press("button", "Change nothing")
	s.WaitFor("the outcome", has(s, "Nothing was changed"))
}

// A proposal whose approval was undone shows as undone in the conversation and drawer, and as
// approved again once redone (#845).
func TestProposalUndone(t *testing.T) {
	proposal := &proposalOverride{API: page.Example(), state: assistant.Undone}
	s := open(t, proposal, "/assistant?open=tidy")
	s.WaitFor("the undone notice", has(s, "Approved changes were undone"))
	if has(s, "changes to check")() || has(s, "change made")() || has(s, "changes made")() {
		t.Errorf("undone proposal still showed open or approved text: %s", s.Text())
	}
	s.Press("button", "See them")
	s.WaitFor("the drawer text", func() bool { return len(s.QueryAll(`[role="dialog"]`)) > 0 && has(s, "Approved changes were undone")() })
	for _, b := range s.QueryAll(`[role="dialog"] button`) {
		if strings.Contains(b.Text(), "Change nothing") || strings.Contains(b.Text(), "Make ") {
			t.Errorf("undone proposal drawer offered decision button %q", b.Text())
		}
	}

	proposal.set(assistant.Approved, 2)
	s = open(t, proposal, "/assistant?open=tidy")
	s.WaitFor("the redone outcome", has(s, "2 of 4 changes made"))
}

type proposalOverride struct {
	assistant.API
	mu    sync.Mutex
	state assistant.ProposalState
	made  int
}

func (p *proposalOverride) set(state assistant.ProposalState, made int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state, p.made = state, made
}

func (p *proposalOverride) current() (assistant.ProposalState, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.state, p.made
}

func (p *proposalOverride) Conversation(ctx context.Context, id string) (assistant.Conversation, error) {
	out, err := p.API.Conversation(ctx, id)
	if err == nil {
		state, made := p.current()
		for i := range out.Messages {
			if out.Messages[i].Proposal != nil {
				line := *out.Messages[i].Proposal
				line.State, line.Made = state, made
				out.Messages[i].Proposal = &line
			}
		}
	}
	return out, err
}

func (p *proposalOverride) Proposal(ctx context.Context, id string) (assistant.Proposal, error) {
	out, err := p.API.Proposal(ctx, id)
	if err == nil {
		state, made := p.current()
		out.State, out.Made = state, made
		for i := range out.Changes {
			out.Changes[i].Made = i < made && state == assistant.Approved
		}
	}
	return out, err
}

func TestRenameAndDelete(t *testing.T) {
	s := open(t, page.Example(), "/assistant?open=food")
	s.WaitFor("the title", func() bool { return s.Title() == "How to save on food" })
	s.Press("button", "More")
	s.Press("menuitem", "Rename")
	s.Fill("Name", "Food")
	s.Press("button", "Rename")
	s.WaitFor("the new title", func() bool { return s.Title() == "Food" })
	s.Press("button", "More")
	s.Press("menuitem", "Delete")
	s.WaitFor("the list", has(s, "What can we spend?"))
	s.WaitFor("it to be gone", lacks(s, "How to save on food"))
}

func TestInsights(t *testing.T) {
	s := open(t, page.Example(), "/assistant?view=insights")
	s.WaitFor("the month", has(s, "You have spent $2,310.47 this month, $140.12 more than by Nov 22. Eating out rose most. That leaves out amounts in CHF"))
	s.WaitFor("the habit", has(s, "You spend $31.50 more a day on weekends."))
	if link := s.Find("link", "Record payment: Rent, $1,845, was due Dec 1 and has not come out of any account."); link != nil {
		if href, _ := link.Attr("href"); href != "/recurring?due=2026-12-01&pay=rent" {
			t.Errorf("paying goes to %q", href)
		}
	}
	s.Press("button", "Each of these: 3 balances need confirming.")
	s.WaitFor("one of three", has(s, "The balance of Cash at home was last confirmed Oct 11."))
}

func TestInsightsOfferNoChangeToSomebodyWhoMayOnlyLook(t *testing.T) {
	s := open(t, &watched{API: page.Example(), month: func(v *assistant.Insights) { v.CanEdit = false }}, "/assistant?view=insights")
	s.WaitFor("the bill", has(s, "See the bill"))
	if links := s.QueryAll(`a[href="/recurring?open=rent"]`); len(links) != 1 {
		t.Errorf("%d links to the rent, want 1", len(links))
	}
	for _, change := range []string{"Record payment", "Confirm balance", "Choose categories"} {
		if has(s, change)() {
			t.Errorf("%q is offered", change)
		}
	}
}

// The picture has the categories that have a usual amount, and choosing one leads to its payments.
func TestThisMonthAndTheUsual(t *testing.T) {
	api := &watched{API: page.Example(), month: func(v *assistant.Insights) {
		v.Shifts = slices.Clone(v.Shifts) // the example hands out the same list each time
		v.Shifts[1].Usual = money.Zero("USD")
	}}
	s := open(t, api, "/assistant?view=insights")
	s.WaitFor("the largest difference", has(s, "Eating out is $120.40 above its usual amount"))
	s.WaitFor("both amounts", has(s, "$412.60, usually $292.20"))
	s.WaitFor("what is left out", has(s, "without amounts in CHF, which have no exchange rate"))
	if has(s, "$239, usually")() || has(s, "$239.00, usually")() {
		t.Error("a category without a usual amount is compared with one")
	}
}

func TestMonthSentences(t *testing.T) {
	for want, change := range map[string]func(*assistant.Month){
		"$140.12 less than by Nov 22.":                             func(m *assistant.Month) { m.Compared = assistant.Less },
		"the same as by Nov 22.":                                   func(m *assistant.Month) { m.Compared = assistant.Same },
		"There is no earlier month to compare it with yet.":        func(m *assistant.Month) { m.Compared = assistant.NotCompared; m.Spent.Missing = nil },
		"Months cannot be compared until an exchange rate is set.": func(m *assistant.Month) { m.Compared = assistant.NotCompared },
		"Nothing is spent yet this month.":                         func(m *assistant.Month) { *m = assistant.Month{Spent: kernel.Total{Amount: money.Zero("USD")}} },
	} {
		s := open(t, &watched{API: page.Example(), month: func(v *assistant.Insights) { change(&v.Month) }}, "/assistant?view=insights")
		s.WaitFor(want, has(s, want))
	}
}

// isOn reports what the switch of a helper or a check shows.
func isOn(s *webuitest.Screen, name string) func() bool {
	return func() bool {
		on, _ := s.Find("switch", name).Attr("aria-checked")
		return on == "true"
	}
}

func TestAutomations(t *testing.T) {
	s := open(t, page.Example(), "/assistant?view=automations")
	s.WaitFor("what runs", has(s, "1 helper sends data to OpenAI by itself. AI has cost $0.42 this month, of the $5 you allow."))
	s.Press("switch", "Look back at the week")
	s.WaitFor("what it would send", has(s, "When this runs by itself, it sends this to OpenAI each time."))
	s.Press("button", "Allow and switch on")
	s.WaitFor("it to be on", isOn(s, "Look back at the week"))
	s.WaitFor("both", has(s, "2 helpers send data to OpenAI by themselves."))
	s.Press("switch", "Look back at the week")
	s.WaitFor("it to be off", func() bool { return !isOn(s, "Look back at the week")() })
}

// The page says what leaves the device without being asked: routines.Routines runs what is due.
func TestWhatSendsByItself(t *testing.T) {
	for want, change := range map[string]func(*assistant.Automations){
		"Nothing here sends anything by itself.":                        func(a *assistant.Automations) { a.On = 0 },
		"What you allowed here waits until the AI service can be used.": func(a *assistant.Automations) { a.Service.State = assistant.NoService },
	} {
		s := open(t, changedRuns{page.Example(), change}, "/assistant?view=automations")
		s.WaitFor(want, has(s, want, "They come as a notification, while CashFlux is open."))
	}
}

type changedRuns struct {
	assistant.API
	change func(*assistant.Automations)
}

func (c changedRuns) Automations(ctx context.Context) (assistant.Automations, error) {
	out, err := c.API.Automations(ctx)
	c.change(&out)
	return out, err
}

// Where there is no room for the list beside a conversation, a button leads back to it.
func TestBackToAllConversations(t *testing.T) {
	s := open(t, page.Example(), "/assistant?open=food")
	s.WaitFor("the answer", has(s, "more than from Oct 1 to Oct 30"))
	s.Press("button", "All conversations")
	s.WaitFor("the start", has(s, "What can we spend?"))
	s.WaitFor("the conversation to close", lacks(s, "more than from Oct 1 to Oct 30"))
}

// A question that comes while an answer is on its way stays in the box.
func TestOneQuestionAtATime(t *testing.T) {
	s := open(t, &watched{API: page.Example(), hold: true}, "/assistant?open=failed")
	s.Press("button", "Ask again")
	s.WaitFor("the answer to begin", func() bool { return s.Find("button", "Stop") != nil })
	s.User.Type(box(s), "Which bills are due?")
	s.Press("button", "Send")
	s.Flush()
	if got := box(s).Value(); got != "Which bills are due?" {
		t.Errorf("the box holds %q", got)
	}
	s.Press("button", "Stop")
}

func TestQuestionFromAnotherPage(t *testing.T) {
	api := &watched{API: page.Example()}
	s := open(t, api, "/assistant?about=budget:food")
	s.WaitFor("the question", func() bool {
		return s.Field("Your question").Value() == "How can we keep to the budget Netflix?"
	})
	if len(api.sendings()) != 0 || has(s, "You asked")() {
		t.Error("it was asked without a press")
	}
}

func TestGone(t *testing.T) {
	for _, address := range []string{"?open=nothing", "?open=food&why=nothing", "?open=food&review=nothing", "?open=food&send=nothing"} {
		s := open(t, page.Example(), "/assistant"+address)
		s.WaitFor(address, has(s, "This no longer exists"))
	}
}

// What the kernel can say about paying for something, with and without a month, and its figures.
func TestSentencesOfTheKernel(t *testing.T) {
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	march, may := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC), time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	for want, fact := range map[string]assistant.Fact{
		"Yes. After paying $900 in May 2026 there would still be $20 to spend.":     {Kind: assistant.SayAfford, Amount: usd(90000), Than: usd(2000), Day: may},
		"Yes. After paying $900 now there would still be $20 to spend until Mar 31": {Kind: assistant.SayAfford, Amount: usd(90000), Than: usd(2000), Until: march},
		"No. To pay $900 in May 2026, $20 is missing.":                              {Kind: assistant.SayNotAfford, Amount: usd(90000), Than: usd(2000), Day: may},
		"Not now. To pay $900, $20 is missing until Mar 31":                         {Kind: assistant.SayNotAfford, Amount: usd(90000), Than: usd(2000), Until: march},
		"It fits in May 2026, with $20 left to spend, and later it would not.":      {Kind: assistant.SayAffordSooner, Amount: usd(90000), Than: usd(2000), Day: may},
		"It fits now, with $20 left to spend until Mar 31, and later it would not.": {Kind: assistant.SayAffordSooner, Amount: usd(90000), Than: usd(2000), Until: march},
		"It fits in May 2026.":                                                      {Kind: assistant.SayAffordBy, Amount: usd(90000), Day: may},
		"Until then there is no usual month to go by.":                              {Kind: assistant.SayNoPace, Day: may},
		"With its part every month it is reached in May 2026.":                      {Kind: assistant.SayGoalBy, Day: may},
		"Can we afford $900?":                                                       {Kind: assistant.StartAfford, Amount: usd(90000)},
		"2 bills that are late":                                                     {Kind: assistant.FigureLate, Count: 2},
		"1 overdrawn account":                                                       {Kind: assistant.FigureOverdrawn, Count: 1},
		"2 overdrawn accounts":                                                      {Kind: assistant.FigureOverdrawn, Count: 2},
		"1 subscription, a month":                                                   {Kind: assistant.FigureSubscriptions, Count: 1},
		"Set aside for goals":                                                       {Kind: assistant.FigureAside},
		"Shared out, still to be moved":                                             {Kind: assistant.FigurePlanned},
		"Left to spend after paying $900":                                           {Kind: assistant.FigureAfter, Amount: usd(90000)},
		"Gym, $50, was due Mar 31 and has not come out of any account.":             {Kind: assistant.SayLate, Name: "Gym", Amount: usd(5000), Count: 1, Day: march},
		"Gym, $50, was due Mar 31 and may still come out of an account.":            {Kind: assistant.SayBillSince, Name: "Gym", Amount: usd(5000), Day: march},
		"Checking is overdrawn by $50.":                                             {Kind: assistant.SayOverdrawn, Name: "Checking", Amount: usd(5000)},
		"2 bills are late, $50 together. The oldest is Gym, which was due Mar 31.":  {Kind: assistant.SayLate, Name: "Gym", Amount: usd(5000), Count: 2, Day: march},
		"You own $900 and owe $20.":                                                 {Kind: assistant.SayMadeOf, Amount: usd(90000), Than: usd(2000)},
		"Most went to Food: $900.":                                                  {Kind: assistant.SayMost, Name: "Food", Amount: usd(90000), Day: march, Until: may},
		"Most went to payments without a category: $900.":                           {Kind: assistant.SayMost, Amount: usd(90000), Day: march, Until: may},
		"The budget Trip still needs $20 until May 1.":                              {Kind: assistant.SayBudgetShort, Name: "Trip", Amount: usd(2000), Until: may},
		"The budget Trip has all it needs: $20 is set aside.":                       {Kind: assistant.SayBudgetMet, Name: "Trip", Amount: usd(2000)},
		"At the end of Mar 31, $20 was left of the budget Food.":                    {Kind: assistant.SayBudgetWas, Name: "Food", Amount: usd(2000), Day: march},
		"At the end of Mar 31, the budget Food was $20 over.":                       {Kind: assistant.SayBudgetWasOver, Name: "Food", Amount: usd(2000), Day: march},
		"At the end of Mar 31, the budget Trip still needed $20.":                   {Kind: assistant.SayBudgetWasShort, Name: "Trip", Amount: usd(2000), Day: march},
		"the budget Trip had all it needed: $20 was set aside.":                     {Kind: assistant.SayBudgetWasMet, Name: "Trip", Amount: usd(2000), Day: march},
		"There are no figures for March 2026.":                                      {Kind: assistant.SayNoFigures, Day: march},
		"You have no budgets yet.":                                                  {Kind: assistant.SayNoBudgets},
		"You have no goals yet.":                                                    {Kind: assistant.SayNoGoals},
		"Trip has $20. It has no target yet.":                                       {Kind: assistant.SayGoalOpen, Name: "Trip", Amount: usd(2000)},
		"The largest payment was Landlord, $900, Mar 31.":                           {Kind: assistant.SayLargest, Name: "Landlord", Amount: usd(90000), Day: march},
		"The largest payment was $900, Mar 31.":                                     {Kind: assistant.SayLargest, Amount: usd(90000), Day: march},
		"You spent $900 in all from Mar 31 to May 1.":                               {Kind: assistant.SayOutOf, Amount: usd(90000), Day: march, Until: may},
		"There is no exchange rate for USD, so some payments could not be checked.": {Kind: assistant.SayUnchecked, Currencies: []string{"USD"}},
		"You paid CHF 9: Bakery, Mar 31.":                                           {Kind: assistant.SayPaid, Name: "Bakery", Amount: money.New(900, "CHF"), Day: march},
		"You paid $9, Mar 31.":                                                      {Kind: assistant.SayPaid, Amount: usd(900), Day: march},
		"You got $9: Aunt, Mar 31.":                                                 {Kind: assistant.SayReceived, Name: "Aunt", Amount: usd(900), Day: march},
		"You got $9, Mar 31.":                                                       {Kind: assistant.SayReceived, Amount: usd(900), Day: march},
		"Your money health is 82 out of 100, and that is excellent.":                {Kind: assistant.SayHealth, Count: 82, Other: "excellent"},
		"Your money health is 70 out of 100, and that is good.":                     {Kind: assistant.SayHealth, Count: 70, Other: "good"},
		"Your money health is 55 out of 100, and that is fair.":                     {Kind: assistant.SayHealth, Count: 55, Other: "fair"},
		"Your money health is 40 out of 100, and that is low.":                      {Kind: assistant.SayHealth, Count: 40, Other: "weak"},
		"Your money health is 0 out of 100, and that is very low.":                  {Kind: assistant.SayHealth, Other: "critical"},
		"Your money health is 82 out of 100.":                                       {Kind: assistant.SayHealth, Count: 82, Other: "splendid"},
		"There will be one from May 1 on.":                                          {Kind: assistant.SayNoHealth, Day: may},
		"no score for your money health yet, because there is too little":           {Kind: assistant.SayNoHealth},
		"Payment, Mar 31":                                                           {Kind: assistant.FigurePayment, Day: march},
	} {
		s := open(t, &watched{API: page.Example(), talk: func(c *assistant.Conversation) {
			c.Messages = []assistant.Message{{ID: "m", By: assistant.ByDevice, State: assistant.Done, Says: []assistant.Fact{fact}}}
		}}, "/assistant?open=food")
		s.WaitFor(want, has(s, want))
	}
}

// explained is the example with figures of a test's own behind each answer.
type explained struct {
	assistant.API
	figures []assistant.Figure
}

func (e explained) Explain(ctx context.Context, id string) (assistant.Explanation, error) {
	out, err := e.API.Explain(ctx, id)
	out.Figures = e.figures
	return out, err
}

// Where there are no budgets or goals the answer leads to their page.
func TestAnAnswerAboutNothing(t *testing.T) {
	for kind, want := range map[assistant.FactKind][2]string{assistant.SayNoBudgets: {"Go to Budgets", "/budgets"}, assistant.SayNoGoals: {"Go to Goals", "/goals"}} {
		s := open(t, &watched{API: page.Example(), talk: func(c *assistant.Conversation) {
			c.Messages = []assistant.Message{{ID: "m", By: assistant.ByDevice, State: assistant.Done, Says: []assistant.Fact{{Kind: kind}}}}
		}}, "/assistant?open=food")
		if href, _ := s.Find("link", want[0]).Attr("href"); href != want[1] {
			t.Errorf("%s leads to %q", kind, href)
		}
	}
}

// A payment behind an answer opens that payment, not a category.
func TestAPaymentBehindAnAnswer(t *testing.T) {
	day := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	s := open(t, explained{page.Example(), []assistant.Figure{{
		Says: assistant.Fact{Kind: assistant.FigurePayment, Name: "Landlord", Day: day}, Total: kernel.Total{Amount: money.New(90000, "USD")},
		Owner: assistant.OfTransactions, ID: "rent-12", From: day, To: day,
	}}}, "/assistant?open=food&why=food-2")
	if href, _ := s.Find("link", "Landlord, Dec 2").Attr("href"); href != "/transactions?open=rent-12" {
		t.Errorf("it leads to %q", href)
	}
}

// A conversation that a helper began has the name of the helper until somebody gives it another.
func TestConversationOfAHelper(t *testing.T) {
	api := &watched{API: page.Example(), talk: func(c *assistant.Conversation) { c.Title, c.Helper = "", assistant.HelperWeek }}
	s := open(t, api, "/assistant?open=food")
	s.WaitFor("the title", func() bool { return s.Title() == "Look back at the week" })
}

// Every line in the conversation list has discernible link text, including kept answers and untitled entries.
type keptTalkAPI struct{ assistant.API }

func (k keptTalkAPI) Conversation(ctx context.Context, id string) (assistant.Conversation, error) {
	if id == "kept-answers" {
		return assistant.Conversation{ID: "kept-answers", Kept: true, Messages: []assistant.Message{{ID: "m1", By: assistant.ByKept, Text: "Saved note", State: assistant.Done}}}, nil
	}
	return k.API.Conversation(ctx, id)
}

func TestEveryConversationLineHasAName(t *testing.T) {
	at := time.Date(2026, time.December, 1, 9, 0, 0, 0, time.UTC)
	api := keptTalkAPI{&watched{
		API: page.Example(),
		page: func(p *assistant.Page) {
			p.Conversations = []assistant.Line{
				{ID: "kept-answers", Kept: true, At: at},
				{ID: "helper-week", Helper: assistant.HelperWeek, At: at},
				{ID: "untitled", At: at},
			}
			p.Total = len(p.Conversations)
		},
	}}
	s := open(t, api, "/assistant")
	s.WaitFor("the kept answers link", has(s, "Kept answers"))
	for _, want := range []struct{ href, name string }{
		{"/assistant?open=kept-answers", "Kept answers"},
		{"/assistant?open=helper-week", "Look back at the week"},
		{"/assistant?open=untitled", "Conversation"},
	} {
		link := s.Find("link", want.name)
		if href, _ := link.Attr("href"); href != want.href {
			t.Errorf("link %q has href %q, want %q", want.name, href, want.href)
		}
	}
	for _, link := range s.QueryAll("a") {
		href, _ := link.Attr("href")
		if !strings.Contains(href, "?open=") {
			continue
		}
		aria, _ := link.Attr("aria-label")
		if strings.TrimSpace(link.Text()) == "" && strings.TrimSpace(aria) == "" {
			t.Errorf("conversation link %q has no accessible name", href)
		}
	}
	s = open(t, api, "/assistant?open=kept-answers")
	s.WaitFor("the kept answers heading", func() bool { return s.Title() == "Kept answers" })
}

// What holds for everything that is sent is beside what is sent now.
func TestPromises(t *testing.T) {
	s := open(t, page.Example(), "/assistant?open=car&send=car-2")
	s.WaitFor("the heading", has(s, "What the assistant sends, and what it never sends"))
	s.WaitFor("who gets it", has(s, "This is about the assistant only. What it sends goes to the address set in Settings"))
	s.WaitFor("what never goes along", has(s, "Notes, files, and the internal names of your records."))
}

// Whoever lets a helper run by itself can see afterwards when it ran and what it sent.
func TestWhatAHelperSent(t *testing.T) {
	s := open(t, page.Example(), "/assistant?view=automations")
	s.WaitFor("when it ran", has(s, "It last ran Dec 1, 9:00 AM."))
	if href, _ := s.Find("link", "See what it sent: Look back at the month").Attr("href"); href != "/assistant?open=year&why=year-2" {
		t.Errorf("it leads to %q", href)
	}
	s = open(t, page.Example(), "/assistant?open=year&why=year-2")
	s.WaitFor("what was sent", has(s, "What was sent"))
}

func TestViewerRenameDrawerShowsGone(t *testing.T) {
	s := open(t, &watched{API: page.Example(), talk: func(c *assistant.Conversation) { c.CanEdit = false }}, "/assistant?open=food&edit=food")
	s.WaitFor("view-only notice", has(s, "You can look at this page, but not change it."))
}

// An answer from an AI service never loads external pictures or runs scripts, while links inside the app keep working (#829).
func TestServiceAnswerNeverLoadsImagesAndKeepsAppLinks(t *testing.T) {
	const reply = "Check [Budgets](/budgets?month=2) and ![beacon](https://evil.example/p.png) <img src=\"https://evil.example/x.png\" onerror=\"alert(1)\"><script>alert(1)</script> [bad](javascript:alert(1)) [proto](//evil.example/a)."
	s := open(t, &watched{API: page.Example(), talk: func(c *assistant.Conversation) {
		c.Messages = []assistant.Message{{ID: "m", By: assistant.ByService, State: assistant.Done, Service: "OpenAI", Text: reply}}
	}}, "/assistant?open=food")
	s.WaitFor("the answer", has(s, "Check"))
	if imgs := s.QueryAll("img"); len(imgs) != 0 {
		t.Errorf("service answer rendered %d <img> elements", len(imgs))
	}
	if scripts := s.QueryAll("script"); len(scripts) != 0 {
		t.Errorf("service answer rendered %d <script> elements", len(scripts))
	}
	if href, _ := s.Find("link", "Budgets").Attr("href"); href != "/budgets?month=2" {
		t.Errorf("in-app link leads to %q, want /budgets?month=2", href)
	}
	for _, link := range s.QueryAll("a") {
		href, _ := link.Attr("href")
		lower := strings.ToLower(href)
		if strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "//") {
			t.Errorf("unsafe link %q survived in service answer", href)
		}
	}
}

type gatedSplitAPI struct {
	assistant.API
	once     sync.Once
	called   chan struct{}
	gate     chan struct{}
	mu       sync.Mutex
	asked    []assistant.Question
	failOnce error
	calls    int
	canceled chan struct{}
}

func (g *gatedSplitAPI) PageWithoutFindings(ctx context.Context, view assistant.View) (assistant.Page, error) {
	out, err := g.API.Page(ctx, view)
	out.Findings, out.First, out.Unchecked = 0, nil, nil
	return out, err
}

func (g *gatedSplitAPI) FindingsSummary(ctx context.Context) (assistant.Page, error) {
	g.once.Do(func() { close(g.called) })
	g.mu.Lock()
	g.calls++
	fail := g.failOnce
	g.failOnce = nil
	g.mu.Unlock()
	if g.gate != nil {
		select {
		case <-g.gate:
		case <-ctx.Done():
			if g.canceled != nil {
				close(g.canceled)
			}
			return assistant.Page{}, ctx.Err()
		}
	}
	if fail != nil {
		return assistant.Page{}, fail
	}
	return g.API.Page(ctx, assistant.View{})
}

func (g *gatedSplitAPI) Ask(ctx context.Context, q assistant.Question) (assistant.Asked, error) {
	g.mu.Lock()
	g.asked = append(g.asked, q)
	g.mu.Unlock()
	return g.API.Ask(ctx, q)
}

func (g *gatedSplitAPI) askedTexts() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := make([]string, len(g.asked))
	for i, q := range g.asked {
		out[i] = q.Text
	}
	return out
}

func TestAskWhileFindingsPendingKeepsTextAndGetsCompleteAnswer(t *testing.T) {
	t.Run("typing while findings arrive", func(t *testing.T) {
		api := &gatedSplitAPI{API: page.Example(), called: make(chan struct{}), gate: make(chan struct{})}
		s := open(t, api, "/assistant")
		defer func() {
			select {
			case <-api.gate:
			default:
				close(api.gate)
			}
		}()
		s.WaitFor("placeholder opening", has(s, "Checking your records…"))
		<-api.called

		boxBefore := s.QueryAllHandles("textarea")
		if len(boxBefore) != 1 {
			t.Fatalf("expected 1 textarea, got %d", len(boxBefore))
		}
		field := s.Field("Your question")
		s.User.Type(field, "Which bills")
		focusBefore := s.FocusedID()
		if focusBefore == "" {
			t.Fatal("expected question box to hold focus")
		}

		close(api.gate)
		s.WaitFor("findings answer", has(s, "Netflix"))

		boxAfter := s.QueryAllHandles("textarea")
		if !slices.Equal(boxAfter, boxBefore) {
			t.Fatalf("textarea DOM handle changed when findings arrived: before=%v after=%v", boxBefore, boxAfter)
		}
		if got := s.FocusedID(); got != focusBefore {
			t.Fatalf("focus moved when findings arrived: got %q, want %q", got, focusBefore)
		}
		if got := field.Value(); got != "Which bills" {
			t.Fatalf("draft lost when findings arrived: got %q, want %q", got, "Which bills")
		}
	})

	t.Run("sending while findings are still pending", func(t *testing.T) {
		api := &gatedSplitAPI{API: page.Example(), called: make(chan struct{}), gate: make(chan struct{})}
		s := open(t, api, "/assistant")
		defer func() {
			select {
			case <-api.gate:
			default:
				close(api.gate)
			}
		}()
		s.WaitFor("placeholder opening", has(s, "Checking your records…"))
		<-api.called

		s.Fill("Your question", "Which bills are due?")
		s.Press("button", "Ask")
		s.WaitFor("complete answer while findings stay blocked", has(s, "3 bills are due until Dec 31, $218.40 together."))
		if got := api.askedTexts(); !slices.Equal(got, []string{"Which bills are due?"}) {
			t.Fatalf("Ask received %v, want [\"Which bills are due?\"]", got)
		}
		close(api.gate)
	})
}

func TestFindingsFailureRetryAndUnmount(t *testing.T) {
	t.Run("failure shows error, keeps page working, and retries", func(t *testing.T) {
		api := &gatedSplitAPI{API: page.Example(), called: make(chan struct{}), failOnce: errors.New("disk offline")}
		s := open(t, api, "/assistant")
		s.WaitFor("error notice", has(s, "This could not be loaded"))
		if strings.Contains(s.Text(), "Checking your records…") {
			t.Fatal("page stayed on Checking your records… after FindingsSummary failed")
		}
		if s.Find("button", "Try again") == nil {
			t.Fatal("missing Try again button")
		}
		// Question box and tabs remain usable while findings are failed.
		field := s.Field("Your question")
		s.User.Type(field, "Still works")
		if got := field.Value(); got != "Still works" {
			t.Fatalf("question box value %q, want %q", got, "Still works")
		}
		s.Press("tab", "Insights")
		s.Press("tab", "Ask")
		s.WaitFor("error still visible on Ask", has(s, "This could not be loaded"))
		s.Press("button", "Try again")
		s.WaitFor("findings after retry", has(s, "Netflix"))
		if strings.Contains(s.Text(), "This could not be loaded") {
			t.Fatal("error notice stayed after successful retry")
		}
	})

	t.Run("leaving page while findings are pending cancels without updating", func(t *testing.T) {
		api := &gatedSplitAPI{API: page.Example(), called: make(chan struct{}), gate: make(chan struct{}), canceled: make(chan struct{})}
		app := webuitest.New(t)
		shown := rx.New(true)
		p := page.Page(api)
		s := app.Open(t, "/assistant", "/assistant", func(ctx context.Context, rc *router.Context) h.Node {
			return h.If(shown.Get, func(ctx context.Context) h.Node { return p(ctx, rc) })
		}, page.Copy)
		s.WaitFor("placeholder opening", has(s, "Checking your records…"))
		<-api.called
		shown.Set(false)
		s.Flush()
		select {
		case <-api.canceled:
		case <-time.After(3 * time.Second):
			t.Fatal("expected FindingsSummary context to be canceled on unmount")
		}
		close(api.gate)
		s.Flush()
	})
}

func TestInsightsShowsFindingsBeforeChart(t *testing.T) {
	s := open(t, page.Example(), "/assistant?view=insights")
	s.WaitFor("findings and chart", has(s, "Worth a look", "What changed"))
	text := s.Text()
	findingsPos := strings.Index(text, "Worth a look")
	usualPos := strings.Index(text, "vs. your usual")
	if usualPos < 0 {
		usualPos = strings.Index(text, "What changed")
	}
	if findingsPos < 0 || usualPos < 0 || findingsPos > usualPos {
		t.Fatalf("findings (pos %d) should appear before chart/shifts (pos %d)", findingsPos, usualPos)
	}
}

// TestOpeningInsideActiveTabPanel pins R7-13-1 and R7-13-2: Assistant places its tabs via PageOpts.Tabs
// so switching between Ask, Insights and Automations keeps the tab strip still.
func TestOpeningInsideActiveTabPanel(t *testing.T) {
	s := open(t, page.Example(), "/assistant")
	s.WaitFor("assistant answer", func() bool { return len(s.QueryAll("[data-answer]")) == 1 })
	if len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-answer]`)) != 1 || len(s.QueryAll("header[data-opening-head]")) != 0 {
		t.Fatal("expected assistant opening answer inside active tabpanel")
	}
}

type gatedSecondaryAPI struct {
	assistant.API
	insightsGate  chan struct{}
	runsGate      chan struct{}
	mu            sync.Mutex
	insightsCalls int
	runsCalls     int
}

func (g *gatedSecondaryAPI) Insights(ctx context.Context) (assistant.Insights, error) {
	g.mu.Lock()
	g.insightsCalls++
	g.mu.Unlock()
	if g.insightsGate != nil {
		select {
		case <-g.insightsGate:
		case <-ctx.Done():
			return assistant.Insights{}, ctx.Err()
		}
	}
	return g.API.Insights(ctx)
}

func (g *gatedSecondaryAPI) Automations(ctx context.Context) (assistant.Automations, error) {
	g.mu.Lock()
	g.runsCalls++
	g.mu.Unlock()
	if g.runsGate != nil {
		select {
		case <-g.runsGate:
		case <-ctx.Done():
			return assistant.Automations{}, ctx.Err()
		}
	}
	return g.API.Automations(ctx)
}

// TestSecondaryTabsHoldSpaceWhileLoadingAndKeepDataOnRevisit ensures switching from Ask to
// Insights or Automations reserves opening height (data-pending=true) and shows skeletons instead
// of empty panels while loading, and retains loaded data when switching away and back.
func TestSecondaryTabsHoldSpaceWhileLoadingAndKeepDataOnRevisit(t *testing.T) {
	api := &gatedSecondaryAPI{
		API:          page.Example(),
		insightsGate: make(chan struct{}),
		runsGate:     make(chan struct{}),
	}
	defer func() {
		select {
		case <-api.insightsGate:
		default:
			close(api.insightsGate)
		}
		select {
		case <-api.runsGate:
		default:
			close(api.runsGate)
		}
	}()
	s := open(t, api, "/assistant")
	s.WaitFor("ask loaded", has(s, "7 things are worth a look"))

	s.Press("tab", "Insights")
	s.WaitFor("insights pending opening", func() bool {
		return len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-pending="true"]`)) == 1
	})
	if strings.Contains(s.Text(), "Worth a look") {
		t.Fatal("Insights flashed empty panels before loading finished")
	}
	close(api.insightsGate)
	s.WaitFor("insights loaded", has(s, "Worth a look", "You have spent $2,310.47"))

	s.Press("tab", "Automations")
	s.WaitFor("automations pending opening", func() bool {
		return len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-pending="true"]`)) == 1
	})
	if strings.Contains(s.Text(), "One that is on asks by itself") {
		t.Fatal("Automations flashed empty Helpers panel before loading finished")
	}
	close(api.runsGate)
	s.WaitFor("automations loaded", has(s, "sends data to OpenAI by itself", "Look back at the week"))

	// Revisiting Insights must not wipe loaded data or re-query Insights.
	s.Press("tab", "Insights")
	s.WaitFor("insights still loaded", has(s, "Worth a look", "You have spent $2,310.47"))
	api.mu.Lock()
	calls := api.insightsCalls
	api.mu.Unlock()
	if calls != 1 {
		t.Fatalf("Insights was re-queried %d times on tab revisit, want 1", calls)
	}
}

// slowStart never says how the page begins.
type slowStart struct{ assistant.API }

func (slowStart) Page(ctx context.Context, _ assistant.View) (assistant.Page, error) {
	<-ctx.Done()
	return assistant.Page{}, ctx.Err()
}

// The answer of Insights waited for the start of the page, which it does not need, came after the list
// and pushed it down by 150 pixels.
func TestInsightsDoNotWaitForTheStart(t *testing.T) {
	s := open(t, slowStart{page.Example()}, "/assistant?view=insights")
	s.WaitFor("the answer above the list", has(s, "You have spent $2,310.47", "Worth a look"))
}

// Before the start of the page is read, there is room for what it says first.
func TestThePageKeepsRoomForItsStart(t *testing.T) {
	s := open(t, slowStart{page.Example()}, "/assistant")
	s.WaitFor("the room", func() bool {
		return len(s.QueryAll(`[role="tabpanel"][data-active="true"] [data-pending="true"]`)) == 1
	})
}
