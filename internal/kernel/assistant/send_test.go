// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aibudget"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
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

// What somebody agreed to is what the drawer named. A question whose answer needs more, such as the limits of cards or the
// rules, asks again, once.
func TestConsentCoversOnlyWhatItNamed(t *testing.T) {
	for about, kind := range map[string]ItemKind{AboutCredit: ItemLimits, AboutRules: ItemRules} {
		t.Run(about, func(t *testing.T) {
			h := household(t)
			card := account("visa", "Visa", domain.TypeCreditCard, usd(-100_00))
			card.CreditLimit = usd(1000_00)
			kerneltest.Seed(t, h.Fixture, kernel.Accounts, card)
			kerneltest.Seed(t, h.Fixture, kernel.Rules, autorules.Rule{ID: "r", Match: "fish", SetCategoryID: "food"})
			put := func(id, about string) bool {
				t.Helper()
				return must(h.Ask(t.Context(), Question{ID: id, AnswerID: id + "-a", ConversationID: "c", Text: "And now, please?", About: about}))(t).Agreed
			}
			unseen := func(id string) {
				t.Helper()
				sent := len(h.service.asked)
				_, err := h.Send(t.Context(), Sending{MessageID: id + "-a", Share: Detail}, nil)
				isError(t, err, kernel.ErrConflict)
				if named := itemsOf(must(h.Preview(t.Context(), id+"-a", Detail))(t).Sends); len(h.service.asked) != sent || named[kind] != 1 {
					t.Errorf("sent %d, and the preview names %v", len(h.service.asked)-sent, named)
				}
			}
			put("first", "")
			h.send(t, "first-a", Detail)
			if !put("same", "") {
				t.Error("another question of the kind asks again")
			}
			must(h.Send(t.Context(), Sending{MessageID: "same-a", Share: Detail}, nil))(t)
			if put("more", about) {
				t.Error("what the drawer never named counts as agreed")
			}
			unseen("more")
			h.send(t, "more-a", Detail)
			if !put("again", about) || !put("plain", "") {
				t.Error("it asks more than once")
			}
			// Taken back and given again for the conversation, which names what every question sends.
			must(h.Allow(t.Context(), "c", Nothing))(t)
			must(h.Preview(t.Context(), "c", Detail))(t)
			must(h.Allow(t.Context(), "c", Detail))(t)
			if !put("later", "") || put("latest", about) {
				t.Error("a new consent covers something else than it named")
			}
			unseen("latest")
		})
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

// The answer to a request that was given up on arrives while the next one for the same question is on its
// way. It is not taken for the answer to that one (#394).
func TestTheAnswerToAnEarlierRequest(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	first, begun, arrives := make(chan error, 1), make(chan struct{}), make(chan struct{})
	h.service.answer = func(ctx context.Context, r aidesk.Talk, words func(string)) (aidesk.Answer, error) {
		close(begun)
		<-arrives
		return says("First.")(ctx, r, words)
	}
	p := must(h.Preview(t.Context(), "q-a", Totals))(t)
	go func() {
		_, err := h.Send(t.Context(), Sending{MessageID: "q-a", Share: Totals, Stamp: p.Stamp}, nil)
		first <- err
	}()
	<-begun
	h.Clock.Set(h.Clock.Now().Add(time.Hour))
	h.service.answer = func(ctx context.Context, r aidesk.Talk, words func(string)) (aidesk.Answer, error) {
		close(arrives)
		isError(t, <-first, kernel.ErrConflict)
		return says("Second.")(ctx, r, words)
	}
	h.send(t, "q-a", Totals)
	if got := h.message(t, "c", "q-a"); got.Text != "Second." || h.spending(t).Open != 0 {
		t.Errorf("%+v", got)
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

// The service is told of a goal whose amounts nobody knows, and why, instead of hearing nothing of it.
func TestAGoalWithoutARateIsSentAsUnknown(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Goals, domain.Goal{ID: "g-oslo", Name: "Oslo", TargetAmount: money.New(100000, "NOK"), CurrentAmount: money.New(100000, "NOK")})
	must(h.Ask(t.Context(), Question{ID: "q", AnswerID: "a", ConversationID: "c", Text: "why is the sky blue"}))(t)
	h.send(t, "a", Totals)
	sent := h.service.asked[len(h.service.asked)-1].Data
	if !strings.Contains(sent, `"name":"Oslo","target":"1000.00","currency":"NOK","has_is_unknown_without_a_rate_for":["NOK"]}`) {
		t.Errorf("sent %s", sent)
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
		AboutBudget:   {"b-food", `"about":{"budget":"b1"}`, Totals},
		AboutGoal:     {"g-trip", `"about":{"goal":"g1"}`, Totals},
		AboutFinding:  {finding.ID, `"looks unusual"`, Detail},
		AboutCredit:   {"", `"credit limit":"1000.00"`, Detail},
		AboutRules:    {"", `"payments with":"fish"`, Detail},
		AboutHealth:   {"", `"totals"`, Totals},
		AboutAllocate: {"", `"totals"`, Totals},
	} {
		asked := must(h.Ask(t.Context(), Question{ID: about, AnswerID: about + "-a", ConversationID: "c-" + about, Text: "And now?", About: about, AboutID: c.id}))(t)
		if asked.Needs != c.needs {
			t.Errorf("%s needs %q", about, asked.Needs)
		}
		preview := must(h.Preview(t.Context(), about+"-a", c.needs))(t)
		named := itemsOf(preview.Sends)
		stays := itemsOf(preview.Stays)
		if (named[ItemLimits] == 1) != (about == AboutCredit) || (named[ItemRules] == 1) != (about == AboutRules) {
			t.Errorf("%s: %+v does not name what goes along", about, named)
		}
		if _, ok := named[ItemOwn]; !ok {
			t.Errorf("%s: preview sends %+v missing ItemOwn", about, named)
		}
		_, memSent := named[ItemMemory]
		_, memStays := stays[ItemMemory]
		if memSent != (c.needs == Detail) || memStays != (c.needs == Totals) {
			t.Errorf("%s (%s): memory sends=%v stays=%v", about, c.needs, memSent, memStays)
		}
		h.send(t, about+"-a", c.needs)
		last := h.service.asked[len(h.service.asked)-1]
		if !strings.Contains(last.Data, c.has) || !strings.Contains(last.Rules, "Be brief.") {
			t.Errorf("%s: %s", about, last.Data)
		}
		if hasFact := strings.Contains(last.Data, "We have a dog."); hasFact != (c.needs == Detail) {
			t.Errorf("%s (%s): remembered fact sent=%v, want %v", about, c.needs, hasFact, c.needs == Detail)
		}
	}
	preview := must(h.Preview(t.Context(), "c-rules", Totals))(t)
	if _, ok := itemsOf(preview.Sends)[ItemOwn]; !ok {
		t.Error("the person's own instructions go along, and are not named")
	}
	if _, ok := itemsOf(preview.Sends)[ItemMemory]; ok {
		t.Error("remembered facts are named as sent under Totals")
	}
	if _, ok := itemsOf(preview.Stays)[ItemMemory]; !ok {
		t.Error("remembered facts stay on the device under Totals, and are not named")
	}
}

func TestRememberedFactsStayOutOfTotalsAndReturnWithDetail(t *testing.T) {
	h := household(t)
	h.value(t, kernel.SettingValues, keyMemory, `{"facts":["We have a dog named Rex."]}`)

	// Turn 1 under Detail: remembered fact goes along and the answer repeats it.
	h.put(t, "c", "q1", unknownQuestion)
	h.service.answer = says("Since you have a dog named Rex, set money aside for vet visits.")
	h.send(t, "q1-a", Detail)
	if raw, err := json.Marshal(h.service.asked[0]); err != nil || !strings.Contains(string(raw), "We have a dog named Rex.") {
		t.Fatalf("Detail request omitted remembered fact: %v %s", err, raw)
	}

	// Switch to Totals: the remembered fact appears nowhere in the whole request,
	// not in Data, not in Rules, and not through earlier Detail answers.
	must(h.Allow(t.Context(), "c", Totals))(t)
	h.put(t, "c", "q2", unknownQuestion)
	pTotals := must(h.Preview(t.Context(), "q2-a", Totals))(t)
	if _, sent := itemsOf(pTotals.Sends)[ItemMemory]; sent {
		t.Errorf("Totals preview claimed remembered facts are sent: %+v", pTotals.Sends)
	}
	if _, stays := itemsOf(pTotals.Stays)[ItemMemory]; !stays {
		t.Errorf("Totals preview did not list remembered facts as staying: %+v", pTotals.Stays)
	}
	h.service.answer = says("Totals only answer.")
	h.send(t, "q2-a", Totals)
	rawTotals, err := json.Marshal(h.service.asked[1])
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"We have a dog named Rex.", "Rex", "vet visits"} {
		if strings.Contains(string(rawTotals), secret) {
			t.Errorf("Totals request contained %q:\n%s", secret, rawTotals)
		}
	}

	// Switch back to Detail: remembered facts are sent again and named in Preview.Sends.
	must(h.Allow(t.Context(), "c", Detail))(t)
	h.put(t, "c", "q3", unknownQuestion)
	pDetail := must(h.Preview(t.Context(), "q3-a", Detail))(t)
	if _, sent := itemsOf(pDetail.Sends)[ItemMemory]; !sent {
		t.Errorf("Detail preview omitted remembered facts from Sends: %+v", pDetail.Sends)
	}
	if _, stays := itemsOf(pDetail.Stays)[ItemMemory]; stays {
		t.Errorf("Detail preview listed remembered facts under Stays: %+v", pDetail.Stays)
	}
	h.service.answer = says("Back in Detail.")
	h.send(t, "q3-a", Detail)
	if raw, err := json.Marshal(h.service.asked[2]); err != nil || !strings.Contains(string(raw), "We have a dog named Rex.") {
		t.Fatalf("Detail request after switching back omitted remembered fact: %v %s", err, raw)
	}
}

func TestPreviewMatchesOwnInstructionsAndMemoryInAllFourCases(t *testing.T) {
	for _, tc := range []struct {
		name         string
		instructions string
		memory       string
		hasInstr     bool
		hasFacts     bool
	}{
		{"none", "", "", false, false},
		{"instructions_only", "Be brief.", "", true, false},
		{"facts_only", "", `{"facts":["We have a dog."]}`, false, true},
		{"both", "Be brief.", `{"facts":["We have a dog."]}`, true, true},
	} {
		for _, share := range []Share{Totals, Detail} {
			t.Run(tc.name+"/"+string(share), func(t *testing.T) {
				h := household(t)
				if tc.instructions != "" {
					h.value(t, kernel.SettingValues, keyInstructions, tc.instructions)
				}
				if tc.memory != "" {
					h.value(t, kernel.SettingValues, keyMemory, tc.memory)
				}
				h.put(t, "c", "q", unknownQuestion)
				p := must(h.Preview(t.Context(), "q-a", share))(t)
				sends, stays := itemsOf(p.Sends), itemsOf(p.Stays)

				_, ownSent := sends[ItemOwn]
				_, ownStays := stays[ItemOwn]
				_, memSent := sends[ItemMemory]
				_, memStays := stays[ItemMemory]

				wantMemSent := tc.hasFacts && share == Detail
				wantMemStays := tc.hasFacts && share == Totals
				if ownSent != tc.hasInstr || ownStays {
					t.Errorf("ItemOwn sends=%v stays=%v, want sends=%v stays=false", ownSent, ownStays, tc.hasInstr)
				}
				if memSent != wantMemSent || memStays != wantMemStays {
					t.Errorf("ItemMemory sends=%v stays=%v, want sends=%v stays=%v", memSent, memStays, wantMemSent, wantMemStays)
				}

				h.service.answer = says("Ok.")
				h.send(t, "q-a", share)
				req := h.service.asked[0]
				raw, err := json.Marshal(req)
				if err != nil {
					t.Fatal(err)
				}
				if gotInstr := strings.Contains(req.Rules, "Be brief."); gotInstr != ownSent {
					t.Errorf("request Rules has instructions=%v, preview ItemOwn sends=%v", gotInstr, ownSent)
				}
				if gotFact := strings.Contains(string(raw), "We have a dog."); gotFact != memSent {
					t.Errorf("request has remembered fact=%v, preview ItemMemory sends=%v", gotFact, memSent)
				}
			})
		}
	}
}

func TestTotalsOnlyResendsVerifiedTotalsAnswers(t *testing.T) {
	h := household(t)
	h.do(t, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Conversations, domain.Conversation{
			ID: "c", Title: "History", CreatedAt: day(3, 18), UpdatedAt: day(3, 18),
			ConversationDetails: domain.ConversationDetails{Share: string(Totals), Service: "openai"},
			Messages: []domain.ChatMessage{
				{ID: "u0", Role: "user", Text: "Earlier question", CreatedAt: day(3, 18), MessageDetails: domain.MessageDetails{By: string(ByPerson)}},
				// Pre-change Totals service answer: WithoutDetail is false because remembered facts could have been sent.
				{ID: "old-totals", Role: "assistant", Text: "Old totals answer naming Rex.", CreatedAt: day(3, 18),
					MessageDetails: domain.MessageDetails{By: string(ByService), Saw: string(Totals),
						Request: &domain.AIRequest{Service: "OpenAI", At: day(3, 18)}}},
				// Legacy service answer from today's app (no By, no Request, has Tokens).
				{ID: "legacy-service", Role: "assistant", Text: "Legacy service answer naming Rex.", Tokens: 42, CreatedAt: day(3, 18)},
				// Legacy untagged plain-text answer from today's app (no By, no Tokens, no Says).
				{ID: "legacy-plain", Role: "assistant", Text: "Legacy untagged answer naming Rex.", CreatedAt: day(3, 18)},
			},
		})
	})

	// Send a post-change Totals answer (records WithoutDetail: true) and an aggregate device answer.
	h.put(t, "c", "q1", unknownQuestion)
	h.service.answer = says("Safe post-change totals answer.")
	h.send(t, "q1-a", Totals)
	h.put(t, "c", "q2", "what is our net worth")

	// The person still sees every earlier answer in the conversation.
	conv := must(h.Conversation(t.Context(), "c"))(t)
	var visible strings.Builder
	for _, m := range conv.Messages {
		visible.WriteString(m.Text)
		visible.WriteByte('\n')
	}
	for _, kept := range []string{"Old totals answer naming Rex.", "Legacy service answer naming Rex.", "Legacy untagged answer naming Rex.", "Safe post-change totals answer."} {
		if !strings.Contains(visible.String(), kept) {
			t.Errorf("conversation hid earlier answer %q from the person", kept)
		}
	}

	// Ask another question under Totals: only the verified post-change Totals answer and aggregate device answer go along.
	h.put(t, "c", "q3", unknownQuestion)
	preview := must(h.Preview(t.Context(), "q3-a", Totals))(t)
	h.service.answer = says("Final.")
	h.send(t, "q3-a", Totals)
	req := h.service.asked[1]
	raw, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	payload := string(raw)
	for _, blocked := range []string{"Old totals answer", "Legacy service answer", "Legacy untagged answer", "Rex"} {
		if strings.Contains(payload, blocked) {
			t.Errorf("Totals request re-sent unverified earlier answer %q:\n%s", blocked, payload)
		}
	}
	for _, want := range []string{"Safe post-change totals answer.", string(SayWorth)} {
		if !strings.Contains(payload, want) {
			t.Errorf("Totals request omitted verified earlier answer %q:\n%s", want, payload)
		}
	}
	if gotTalk := itemsOf(preview.Sends)[ItemTalk]; gotTalk != len(req.Turns)-1 {
		t.Errorf("preview ItemTalk = %d, want %d (earlier turns sent)", gotTalk, len(req.Turns)-1)
	}
}

// The assistant is asked to write days as the person who asks reads them everywhere else. The data stays as it is.
func TestTheAssistantWritesDaysInTheStyleOfThePerson(t *testing.T) {
	h := household(t)
	ask := func(id string) aidesk.Talk {
		t.Helper()
		h.put(t, "c-"+id, id, unknownQuestion)
		h.send(t, id+"-a", Totals)
		return h.service.asked[len(h.service.asked)-1]
	}
	plain := ask("q1")
	if strings.Contains(plain.Rules, "every day of the month") {
		t.Errorf("days in words need no rule: %s", plain.Rules)
	}
	h.value(t, kernel.SettingValues, "cashflux:prefs", `{"dateStyle":"eu"}`)
	if got := ask("q2"); !strings.Contains(got.Rules, "March 14, 2026 is 14/03/2026.") || got.Data != plain.Data {
		t.Errorf("the household has days as 14/03/2026: %s", got.Rules)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Members, domain.Member{ID: "member-owner", Name: "Kim", Prefs: domain.MemberPrefs{DateStyle: "iso"}})
	if got := ask("q3"); !strings.Contains(got.Rules, "March 14, 2026 is 2026-03-14.") {
		t.Errorf("the person has days as 2026-03-14: %s", got.Rules)
	}
}
