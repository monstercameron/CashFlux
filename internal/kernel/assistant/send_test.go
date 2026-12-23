// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	autorules "github.com/monstercameron/CashFlux/internal/rules"
	"github.com/monstercameron/CashFlux/internal/settings"
)

const unknownQuestion = "why is the sky blue"

func itemsOf(items []Item) map[ItemKind]int {
	out := map[ItemKind]int{}
	for _, item := range items {
		out[item.Kind] = item.Count
	}
	return out
}

func sentText(r aidesk.Talk) string {
	text := r.Rules + r.Data
	for _, turn := range r.Turns {
		text += "\n" + turn.Text
	}
	return text
}

// What the preview lists is what is sent, and nothing that stays is in it.
func TestTotalsHoldNoPayment(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	p := must(h.Preview(t.Context(), "q-a", Nothing))(t)
	if p.For != ForMessage || p.Share != Totals || p.Least != Totals || p.Problem != nil || p.Stamp == "" || !p.AtMost.Known || p.AtMost.Amount.Amount < 1 || p.Left != nil {
		t.Errorf("%+v", p)
	}
	sends, stays := itemsOf(p.Sends), itemsOf(p.Stays)
	if sends[ItemTotals] != 4 || sends[ItemCategories] != 4 || sends[ItemBudgets] != 1 || sends[ItemGoals] != 1 {
		t.Errorf("sends %+v", p.Sends)
	}
	if _, ok := sends[ItemQuestion]; !ok || stays[ItemAccounts] != 3 || stays[ItemPayments] != 13 || stays[ItemBills] != 1 {
		t.Errorf("sends %+v, stays %+v", p.Sends, p.Stays)
	}
	if _, ok := stays[ItemPrivate]; !ok {
		t.Error("notes, files and account numbers always stay")
	}
	got := h.send(t, "q-a", Totals)
	if got.By != ByService || got.Text != "You spent $400." || got.State != Done || got.Share != Totals || got.Needs != Nothing || len(got.Says) != 0 {
		t.Errorf("%+v", got)
	}
	// The answer keeps the name of its service, also when there is none any more.
	asked := h.service.connection.Name
	h.service.connection = aidesk.Connection{State: Off}
	if m := must(h.Conversation(t.Context(), "c"))(t).Messages; asked == "" || m[0].Service != "" || m[1].Service != asked {
		t.Errorf("%q answered, and the messages say %+v", asked, m)
	}
	text := sentText(h.service.asked[0])
	for _, private := range []string{"Fishmonger", "Corner shop", "Landlord", "Everyday", "Rainy", "Blue card", "12345678", "Power", "b-food", "g-trip", "feast"} {
		if strings.Contains(text, private) {
			t.Errorf("%q was sent as a total", private)
		}
	}
	for _, needed := range []string{"Groceries", `"amount":"400.00"`, "Food", "Trip", unknownQuestion} {
		if !strings.Contains(text, needed) {
			t.Errorf("%q was not sent: %s", needed, text)
		}
	}
}

func TestDetailHidesNumbersOfAccounts(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	h.send(t, "q-a", Detail)
	text := sentText(h.service.asked[0])
	for _, needed := range []string{"Fishmonger", "Everyday", "Rainy day …", "Power", `"-300.00"`} {
		if !strings.Contains(text, needed) {
			t.Errorf("%q was not sent: %s", needed, text)
		}
	}
	for _, private := range []string{"12345678", "feast", `"chk"`, "b-food"} {
		if strings.Contains(text, private) {
			t.Errorf("%q was sent", private)
		}
	}
	if len(itemsOf(must(h.Preview(t.Context(), "c", Detail))(t).Stays)) != 1 {
		t.Error("only what is private stays")
	}
}

// Nobody is asked before a person has seen what is sent, as it is now.
func TestSendingNeedsConsent(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	_, err := h.Send(t.Context(), Sending{MessageID: "q-a", Share: Totals}, nil)
	isError(t, err, kernel.ErrConflict)
	_, err = h.Send(t.Context(), Sending{MessageID: "q-a"}, nil)
	refused(t, err, ProblemShare)
	totals := must(h.Preview(t.Context(), "q-a", Totals))(t)
	_, err = h.Send(t.Context(), Sending{MessageID: "q-a", Share: Detail, Stamp: totals.Stamp}, nil)
	isError(t, err, kernel.ErrConflict)
	// The figures changed since.
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, pay("late", day(3, 15), "Baker", "food", -700))
	_, err = h.Send(t.Context(), Sending{MessageID: "q-a", Share: Totals, Stamp: totals.Stamp}, nil)
	isError(t, err, kernel.ErrConflict)
	// It would go somewhere else.
	totals = must(h.Preview(t.Context(), "q-a", Totals))(t)
	h.service.connection.Address = "https://example.org"
	_, err = h.Send(t.Context(), Sending{MessageID: "q-a", Share: Totals, Stamp: totals.Stamp}, nil)
	isError(t, err, kernel.ErrConflict)
	if len(h.service.asked) != 0 {
		t.Fatal("something was sent")
	}
	h.send(t, "q-a", Totals)
	// The conversation has agreed now, and only to totals.
	_, asked := h.put(t, "c", "q2", unknownQuestion)
	if !asked.Agreed {
		t.Errorf("%+v", asked)
	}
	must(h.Send(t.Context(), Sending{MessageID: "q2-a", Share: Totals}, nil))(t)
	if _, asked := h.put(t, "c", "q3", "what did we spend at the Fishmonger"); asked.Agreed || asked.Needs != Detail {
		t.Errorf("%+v", asked)
	}
	_, err = h.Send(t.Context(), Sending{MessageID: "q3-a", Share: Totals}, nil)
	refused(t, err, ProblemShare)
	if len(h.service.asked) != 2 {
		t.Errorf("asked %d times", len(h.service.asked))
	}
	// Another conversation has not.
	if _, asked := h.put(t, "other", "q4", unknownQuestion); asked.Agreed {
		t.Error("consent belongs to one conversation")
	}
}

// While AI is off nothing leaves the device, whatever is asked for.
func TestNothingIsSentWhileOff(t *testing.T) {
	for state, code := range map[ServiceState]string{Off: ProblemSetup, NoService: ProblemSetup, Offline: ProblemOffline} {
		h := household(t)
		h.put(t, "c", "q", unknownQuestion)
		h.service.answer = says("Look.", call("add_task", `{"title":"Secret plan"}`))
		h.send(t, "q-a", Totals)
		h.put(t, "c", "q2", unknownQuestion)
		must(h.Allow(t.Context(), string(HelperWeek), Totals))(t)
		must(h.SetHelper(t.Context(), string(HelperWeek), Daily))(t)
		h.Clock.Set(h.Clock.Now().AddDate(0, 0, 9))
		h.service.connection.State = state
		p := must(h.Preview(t.Context(), "q2-a", Totals))(t)
		if p.Problem == nil || p.Problem.Code != code {
			t.Errorf("%s: %+v", state, p.Problem)
		}
		_, err := h.Send(t.Context(), Sending{MessageID: "q2-a", Share: Totals, Stamp: p.Stamp}, nil)
		refused(t, err, code)
		if err := h.RunDue(t.Context()); err != nil {
			t.Fatal(err)
		}
		if asked := must(h.AskWorkflow(t.Context(), "none", ""))(t); asked {
			t.Error("a workflow was asked for")
		}
		if len(h.service.asked) != 1 {
			t.Errorf("%s: asked %d times", state, len(h.service.asked))
		}
		if strings.Contains(sentText(h.service.asked[0]), "Secret plan") {
			t.Error("a proposal was sent")
		}
	}
}

func TestLimit(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	free := must(h.Preview(t.Context(), "q-a", Totals))(t)
	h.set(t, func(s *settings.Settings) { s.AISpendCapUSD = 0.001 })
	low := must(h.Preview(t.Context(), "q-a", Totals))(t)
	if low.Problem == nil || low.Problem.Code != ProblemCost || low.Problem.Args[0] != free.AtMost.Amount || low.Problem.Args[1] != usd(0) || *low.Left != usd(0) {
		t.Errorf("%+v", low.Problem)
	}
	_, err := h.Send(t.Context(), Sending{MessageID: "q-a", Share: Totals, Stamp: low.Stamp}, nil)
	refused(t, err, ProblemCost)
	h.set(t, func(s *settings.Settings) { s.AISpendCapUSD = 1 })
	h.send(t, "q-a", Totals)
	if left := must(h.Preview(t.Context(), "c", Totals))(t).Left; *left != usd(99) {
		t.Errorf("%v is left", left)
	}
	h.service.connection.Price = nil
	unpriced := must(h.Preview(t.Context(), "c", Totals))(t)
	if unpriced.Problem == nil || unpriced.Problem.Code != ProblemPrice || unpriced.AtMost.Known {
		t.Errorf("%+v", unpriced)
	}
	h.set(t, func(s *settings.Settings) { s.AISpendCapUSD = 0.0001 })
	if got := must(h.Preview(t.Context(), "c", Totals))(t); got.Problem == nil || got.Problem.Code != ProblemLimit || got.Service.State != LimitReached || *got.Service.Limit != usd(0) {
		t.Errorf("%+v", got)
	}
}

// Two pages send at once, and there is only enough left for one of them.
func TestTheLastOfTheLimitIsUsedOnce(t *testing.T) {
	h := household(t)
	h.put(t, "one", "q1", unknownQuestion)
	h.put(t, "two", "q2", unknownQuestion)
	h.set(t, func(s *settings.Settings) { s.AISpendCapUSD = 0.015 })
	first, second := must(h.Preview(t.Context(), "q1-a", Totals))(t), must(h.Preview(t.Context(), "q2-a", Totals))(t)
	if first.Problem != nil || second.Problem != nil {
		t.Fatalf("%+v, %+v", first.Problem, second.Problem)
	}
	h.service.answer = func(ctx context.Context, r aidesk.Talk, words func(string)) (aidesk.Answer, error) {
		_, err := h.Send(ctx, Sending{MessageID: "q2-a", Share: Totals, Stamp: second.Stamp}, nil)
		refused(t, err, ProblemCost)
		_, err = h.Send(ctx, Sending{MessageID: "q1-a", Share: Totals, Stamp: first.Stamp}, nil)
		isError(t, err, kernel.ErrConflict)
		return says("fine")(ctx, r, words)
	}
	must(h.Send(t.Context(), Sending{MessageID: "q1-a", Share: Totals, Stamp: first.Stamp}, nil))(t)
	if len(h.service.asked) != 1 {
		t.Errorf("asked %d times", len(h.service.asked))
	}
	cost := must(h.Automations(t.Context()))(t).Cost
	if cost.Total != usd(1) || len(cost.Uses) != 1 || cost.Uses[0] != (Use{Kind: UseQuestions, Amount: usd(1), Count: 1}) {
		t.Errorf("%+v", cost)
	}
}

// Whatever becomes of the answer, what was asked is in the record.
func TestRequestsThatEndOtherwise(t *testing.T) {
	broken := errors.New("broken")
	atMost := func(h *home) int64 { return h.spending(t).Booked }
	for name, c := range map[string]struct {
		reply  aidesk.Answer
		err    error
		state  MessageState
		code   string
		booked bool
	}{
		"offline":      {err: aidesk.ErrOffline, state: Failed, code: ProblemOffline},
		"key":          {err: aidesk.ErrKey, state: Failed, code: ProblemKey},
		"not sent":     {err: aidesk.ErrNotSent, state: Failed, code: ProblemSetup},
		"no credit":    {err: fmt.Errorf("%w: %w", aidesk.ErrDeclined, aidesk.ErrCredit), state: Failed, code: ProblemCredit},
		"declined":     {err: fmt.Errorf("busy: %w", aidesk.ErrDeclined), state: Failed, code: ProblemAnswer},
		"broken":       {reply: aidesk.Answer{Text: "You"}, err: broken, state: Failed, code: ProblemAnswer, booked: true},
		"empty":        {reply: aidesk.Answer{Text: " "}, state: Failed, code: ProblemAnswer, booked: true},
		"nonsense":     {reply: aidesk.Answer{Calls: []aidesk.Call{call("add_task", `{`), call("rm", `{}`)}}, state: Failed, code: ProblemAnswer, booked: true},
		"not counted":  {reply: aidesk.Answer{Text: "You"}, state: Done, booked: true},
		"switched off": {reply: aidesk.Answer{Text: "You"}, err: fmt.Errorf("sending: %w", aidesk.ErrStopped), state: Stopped, booked: true},
	} {
		h := household(t)
		h.put(t, "c", "q", unknownQuestion)
		h.service.answer = func(context.Context, aidesk.Talk, func(string)) (aidesk.Answer, error) { return c.reply, c.err }
		got := h.send(t, "q-a", Totals)
		if got.State != c.state || (got.Problem != nil) != (c.code != "") || got.Problem != nil && got.Problem.Code != c.code || got.Text != c.reply.Text {
			t.Errorf("%s: %+v", name, got)
		}
		if (atMost(h) > 0) != c.booked || h.spending(t).Open != 0 {
			t.Errorf("%s: %+v", name, h.spending(t))
		}
		if c.state == Failed { // It can be sent again.
			h.service.answer = says("Because.")
			if got := h.send(t, "q-a", Totals); got.State != Done || got.Text != "Because." || got.Problem != nil {
				t.Errorf("%s: %+v", name, got)
			}
			if again := must(h.Send(t.Context(), Sending{MessageID: "q-a", Share: Totals}, nil))(t); again.Text != "Because." || len(h.service.asked) != 2 {
				t.Errorf("%s: %+v after %d", name, again, len(h.service.asked))
			}
		}
	}
}

func (h *home) spending(t *testing.T) aibudget.Spending {
	t.Helper()
	return must(kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (aibudget.Spending, error) { return aibudget.Read(r, h.Now()) }))(t)
}

func TestStopping(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	ctx, stop := context.WithCancel(t.Context())
	h.service.answer = func(ctx context.Context, _ aidesk.Talk, words func(string)) (aidesk.Answer, error) {
		words("Beca")
		stop()
		return aidesk.Answer{Text: "Beca"}, ctx.Err()
	}
	var heard []string
	p := must(h.Preview(t.Context(), "q-a", Totals))(t)
	got := must(h.Send(ctx, Sending{MessageID: "q-a", Share: Totals, Stamp: p.Stamp}, func(soFar string) { heard = append(heard, soFar) }))(t)
	if got.State != Stopped || got.Text != "Beca" || !slices.Equal(heard, []string{"Beca"}) || h.spending(t).Booked == 0 {
		t.Errorf("%+v", got)
	}
}

// The conversation goes away, or the request is given up on, while the service works on it.
func TestAnswersThatComeTooLate(t *testing.T) {
	for name, during := range map[string]func(h *home){
		"removed": func(h *home) { must(h.Remove(t.Context(), "c"))(t) },
		"given up": func(h *home) {
			h.Clock.Set(h.Clock.Now().Add(time.Hour))
			h.service.answer = says("Second.")
			h.send(t, "other-a", Totals)
		},
	} {
		h := household(t)
		h.put(t, "c", "q", unknownQuestion)
		h.put(t, "d", "other", unknownQuestion)
		p := must(h.Preview(t.Context(), "q-a", Totals))(t)
		h.service.answer = func(ctx context.Context, r aidesk.Talk, words func(string)) (aidesk.Answer, error) {
			during(h)
			return says("First.")(ctx, r, words)
		}
		_, err := h.Send(t.Context(), Sending{MessageID: "q-a", Share: Totals, Stamp: p.Stamp}, nil)
		if !errors.Is(err, kernel.ErrNotFound) && !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("%s: %v", name, err)
		}
		if got := h.spending(t); got.Open != 0 || got.Booked < 2_000_000 {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestSharingLess(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", "what did we spend at the Fishmonger")
	h.service.answer = says("You spent $200 at the Fishmonger.")
	h.send(t, "q-a", Detail)
	must(h.Allow(t.Context(), "c", Totals))(t)
	h.put(t, "c", "q2", unknownQuestion)
	h.service.answer = says("Because.")
	h.send(t, "q2-a", Totals)
	if text := sentText(h.service.asked[1]); strings.Contains(text, "$200") || strings.Contains(text, "You spent") {
		t.Errorf("an answer from payments was sent again: %s", text)
	}
	h.put(t, "c", "q3", "which bills are due")
	h.put(t, "c", "q4", "what is our net worth")
	h.put(t, "c", "q5", unknownQuestion)
	h.send(t, "q5-a", Totals)
	if text := sentText(h.service.asked[2]); strings.Contains(text, "Power") || !strings.Contains(text, string(SayWorth)) || !strings.Contains(text, "Because.") {
		t.Errorf("%s", text)
	}
	_, err := h.Allow(t.Context(), "c", "everything")
	isError(t, err, kernel.ErrInvalid)
	_, err = h.Preview(t.Context(), "c", "everything")
	isError(t, err, kernel.ErrInvalid)
	_, err = h.Allow(t.Context(), "gone", Totals)
	isError(t, err, kernel.ErrNotFound)
	_, err = h.Preview(t.Context(), "gone", Totals)
	isError(t, err, kernel.ErrNotFound)
	_, err = h.Preview(t.Context(), "q5", Totals)
	isError(t, err, kernel.ErrConflict)
}

// Text from payments cannot make the service see more: only the person can.
func TestTheServiceAsksToSeeMore(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	h.service.answer = says("", call(needsPayments, `{}`))
	got := h.send(t, "q-a", Totals)
	if got.Needs != Detail || got.State != Done || got.Says[0].Kind != CannotSay || must(h.Conversation(t.Context(), "c"))(t).Share != Totals {
		t.Errorf("%+v", got)
	}
	_, err := h.Send(t.Context(), Sending{MessageID: "q-a", Share: Totals}, nil)
	refused(t, err, ProblemShare)
	h.service.answer = says("At the Fishmonger.")
	if got := h.send(t, "q-a", Detail); got.Needs != Nothing || got.Share != Detail || got.Text != "At the Fishmonger." {
		t.Errorf("%+v", got)
	}
	if tools := mapped(h.service.asked[1].Tools, func(t aidesk.Tool) string { return t.Name }); slices.Contains(tools, needsPayments) || !slices.Contains(tools, "set_category") {
		t.Errorf("%v", tools)
	}
}

func TestQuestionsAboutARecord(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, feastAgain())
	kerneltest.Seed(t, h.Fixture, kernel.Rules, autorules.Rule{ID: "r", Match: "fish", SetCategoryID: "food"})
	h.do(t, func(tx *kernel.Tx) error {
		card, err := kernel.Require(tx, kernel.Accounts, "visa")
		card.CreditLimit = usd(100000)
		return errors.Join(err, kernel.Put(tx, kernel.Accounts, card))
	})
	h.value(t, kernel.SettingValues, keyInstructions, "Be brief.")
	h.value(t, kernel.SettingValues, keyMemory, `{"facts":["We have a dog."]}`)
	finding := must(h.Insights(t.Context()))(t).Findings[0]
	for about, c := range map[string]struct {
		id, has string
		needs   Share
	}{
		AboutBudget:  {"b-food", `"about":{"budget":"b1"}`, Totals},
		AboutFinding: {finding.ID, `"looks unusual"`, Detail},
		AboutCredit:  {"", `"credit limit":"1000.00"`, Detail},
		AboutRules:   {"", `"payments with":"fish"`, Detail},
		AboutHealth:  {"", `"totals"`, Totals},
	} {
		asked := must(h.Ask(t.Context(), Question{ID: about, AnswerID: about + "-a", ConversationID: "c-" + about, Text: "And now?", About: about, AboutID: c.id}))(t)
		if asked.Needs != c.needs {
			t.Errorf("%s needs %q", about, asked.Needs)
		}
		named := itemsOf(must(h.Preview(t.Context(), about+"-a", c.needs))(t).Sends)
		if (named[ItemLimits] == 1) != (about == AboutCredit) || (named[ItemRules] == 1) != (about == AboutRules) {
			t.Errorf("%s: %+v does not name what goes along", about, named)
		}
		h.send(t, about+"-a", c.needs)
		if last := h.service.asked[len(h.service.asked)-1]; !strings.Contains(last.Data, c.has) || !strings.Contains(last.Rules, "Be brief.") || !strings.Contains(last.Data, "We have a dog.") {
			t.Errorf("%s: %s", about, last.Data)
		}
	}
	if _, ok := itemsOf(must(h.Preview(t.Context(), "c-rules", Totals))(t).Sends)[ItemOwn]; !ok {
		t.Error("the person's own instructions go along, and are not named")
	}
}
