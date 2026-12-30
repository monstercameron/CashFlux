// SPDX-License-Identifier: MIT

package assistant

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/kernelread/dues"
	"github.com/monstercameron/CashFlux/internal/money"
)

func TestAnsweredOnTheDevice(t *testing.T) {
	march, february := day(3, 31), day(2, 28)
	for text, want := range map[string][]Fact{
		"How much did we spend on groceries this month?": {{Kind: SaySpent, Name: "Groceries", Amount: usd(40000), Day: day(3, 1), Until: day(3, 18)},
			{Kind: SayMore, Amount: usd(20000), Day: day(2, 1), Until: day(2, 18)}},
		"What did we spend last month?": {{Kind: SaySpent, Amount: usd(120000), Day: day(2, 1), Until: february},
			{Kind: SaySame, Amount: usd(0), Day: day(1, 1), Until: day(1, 31)}},
		"which bills are due":                 {{Kind: SayBills, Amount: usd(8000), Count: 1, Until: march}, {Kind: SayBill, Name: "Power", Amount: usd(8000), Day: day(3, 25)}},
		"How is my food budget?":              {{Kind: SayBudget, Name: "Food", Amount: usd(10000), Until: march}},
		"what is our net worth":               {{Kind: SayWorth, Amount: usd(1370000)}, {Kind: SayMadeOf, Amount: usd(1400000), Than: usd(30000)}},
		"any tasks open?":                     {{Kind: SayTasks}},
		"can we afford $300":                  {{Kind: SayAfford, Amount: usd(30000), Than: usd(70000), Until: march}},
		"why is the sky blue":                 {{Kind: CannotSay}},
		"what did we spend at the Fishmonger": {{Kind: CannotSay}},
	} {
		t.Run(text, func(t *testing.T) {
			h := household(t)
			got, asked := h.put(t, "c", "q", text)
			if !reflect.DeepEqual(got.Says, want) {
				t.Errorf("says %+v", got.Says)
			}
			if got.By != ByDevice || got.State != Done || (got.Needs != Nothing) != (want[0].Kind == CannotSay) || asked.Needs != got.Needs || asked.Agreed {
				t.Errorf("%+v, %+v", got, asked)
			}
			if len(h.service.asked) > 0 {
				t.Error("asking sent something")
			}
		})
	}
}

// An answer without a conversation is the same one, and leaves nothing behind.
func TestAnswerKeepsNothing(t *testing.T) {
	h := household(t)
	before := must(h.Page(t.Context(), View{}))(t)
	for _, text := range []string{"what is our net worth", "can we afford $300", "why is the sky blue"} {
		got := must(h.Answer(t.Context(), " "+text+" "))(t)
		if after := must(h.Page(t.Context(), View{}))(t); !reflect.DeepEqual(before, after) {
			t.Errorf("%s: the page became %+v", text, after)
		}
		if said, _ := household(t).put(t, "c", "q", text); !reflect.DeepEqual(got, said.Says) {
			t.Errorf("%s: %+v, but in a conversation %+v", text, got, said.Says)
		}
	}
	if len(h.service.asked) > 0 {
		t.Error("something was sent")
	}
	_, err := h.Answer(t.Context(), " ")
	refused(t, err, ProblemQuestion)
}

func TestAskingAgainChangesNothing(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", "what did we spend")
	first := must(h.Conversation(t.Context(), "c"))(t)
	h.Clock.Set(h.Clock.Now().Add(time.Hour))
	receipt := must(h.Ask(t.Context(), Question{ID: "q", AnswerID: "other", ConversationID: "c", Text: "something else"}))(t)
	if len(receipt.Changes) > 0 {
		t.Errorf("%+v", receipt.Changes)
	}
	if again := must(h.Conversation(t.Context(), "c"))(t); !reflect.DeepEqual(first, again) {
		t.Errorf("%+v became %+v", first, again)
	}
	if first.Title != "what did we spend" || len(first.Messages) != 2 || !first.CanEdit || first.Messages[0].By != ByPerson {
		t.Errorf("%+v", first)
	}
}

// A question of a million letters stopped the browser for a minute before anything was sent.
func TestAQuestionThatIsFarTooLongIsRefused(t *testing.T) {
	h := household(t)
	before := h.Store.Dump()
	long := strings.Repeat("what ", longestQuestion/5) + "?"
	_, err := h.Answer(t.Context(), long)
	refused(t, err, ProblemLong)
	_, err = h.Ask(t.Context(), Question{ID: "q", AnswerID: "a", ConversationID: "c", Text: long})
	if p := refused(t, err, ProblemLong); p.Field != "text" || !reflect.DeepEqual(p.Args, []any{longestQuestion}) {
		t.Errorf("%+v", p)
	}
	if !reflect.DeepEqual(before, h.Store.Dump()) || len(h.service.asked) > 0 {
		t.Error("a refused question was kept or sent")
	}
	must(h.Answer(t.Context(), long[:longestQuestion]))(t)
}

func TestQuestionsThatAreRefused(t *testing.T) {
	h := household(t)
	_, err := h.Ask(t.Context(), Question{ID: "q", AnswerID: "a", ConversationID: "c", Text: "  "})
	if p := refused(t, err, ProblemQuestion); p.Field != "text" {
		t.Errorf("%+v", p)
	}
	for _, q := range []Question{{Text: "a"}, {ID: "q", AnswerID: "q", ConversationID: "c", Text: "a"}, {ID: "q", AnswerID: "a", ConversationID: "c", Text: "a", About: "secrets"}} {
		_, err := h.Ask(t.Context(), q)
		isError(t, err, kernel.ErrInvalid)
	}
	_, err = h.Ask(t.Context(), Question{ID: "q", AnswerID: "a", ConversationID: "c", Text: "a", Replaces: "nothing"})
	isError(t, err, kernel.ErrNotFound)
}

func TestRenameMaxLength(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", "what did we spend")
	conv := must(h.Conversation(t.Context(), "c"))(t)
	if _, err := h.Rename(t.Context(), Title{ConversationID: "c", Title: "   ", Stamp: conv.Stamp}); err == nil {
		t.Fatal("expected empty title to be refused")
	} else if p := refused(t, err, ProblemTitle); p.Field != "title" {
		t.Errorf("got %+v", p)
	}
	tooLong := strings.Repeat("a", maxTitleRunes+1)
	if _, err := h.Rename(t.Context(), Title{ConversationID: "c", Title: tooLong, Stamp: conv.Stamp}); err == nil {
		t.Fatal("expected long title to be refused")
	} else if p := refused(t, err, ProblemTitleLong); p.Field != "title" {
		t.Errorf("got %+v", p)
	}
	exact := strings.Repeat("é", maxTitleRunes)
	if _, err := h.Rename(t.Context(), Title{ConversationID: "c", Title: exact, Stamp: conv.Stamp}); err != nil {
		t.Fatalf("expected %d-rune title to succeed, got %v", maxTitleRunes, err)
	}
}

// A question that is asked anew takes everything after it away, with what waits there.
func TestReplacing(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q1", "why is the sky blue")
	h.service.answer = says("Add it.", call("add_task", `{"title":"Look up"}`))
	h.send(t, "q1-a", Totals)
	h.put(t, "c", "q2", "what did we spend")
	proposal := h.message(t, "c", "q1-a").Proposal.ID
	must(h.Proposal(t.Context(), proposal))(t)
	must(h.Ask(t.Context(), Question{ID: "q3", AnswerID: "a3", ConversationID: "c", Text: "what is our net worth", Replaces: "q1"}))(t)
	got := must(h.Conversation(t.Context(), "c"))(t)
	if len(got.Messages) != 2 || got.Messages[0].ID != "q3" || got.Title != "what is our net worth" {
		t.Errorf("%+v", got)
	}
	_, err := h.Proposal(t.Context(), proposal)
	isError(t, err, kernel.ErrNotFound)
}

// Removing a conversation and replacing a question both return a receipt with Undo, so the
// conversation and its open proposals come back (#580). When a request to the AI service is under
// way, removing settles its cost and stays final.
func TestRemoveAndReplaceCanBeUndone(t *testing.T) {
	t.Run("remove and undo", func(t *testing.T) {
		h := household(t)
		got := h.propose(t, "q", Totals, call("add_task", `{"title":"Look up"}`))
		before := must(h.Conversation(t.Context(), "c-q"))(t)
		receipt := must(h.Remove(t.Context(), "c-q"))(t)
		if receipt.Final != "" {
			t.Fatalf("final %q, want undoable receipt", receipt.Final)
		}
		_, err := h.Conversation(t.Context(), "c-q")
		isError(t, err, kernel.ErrNotFound)
		_, err = h.Proposal(t.Context(), got.ID)
		isError(t, err, kernel.ErrNotFound)
		must(h.Undo(t.Context(), receipt))(t)
		if after := must(h.Conversation(t.Context(), "c-q"))(t); !reflect.DeepEqual(after, before) {
			t.Errorf("restored %+v, not %+v", after, before)
		}
		if restored := must(h.Proposal(t.Context(), got.ID))(t); restored.ID != got.ID || restored.Count != 1 {
			t.Errorf("proposal %+v", restored)
		}
	})
	t.Run("remove while sending stays final", func(t *testing.T) {
		h := household(t)
		h.put(t, "c", "q", unknownQuestion)
		p := must(h.Preview(t.Context(), "q-a", Totals))(t)
		var receipt kernel.Receipt
		h.service.answer = func(ctx context.Context, r aidesk.Talk, words func(string)) (aidesk.Answer, error) {
			receipt = must(h.Remove(t.Context(), "c"))(t)
			return says("Late.")(ctx, r, words)
		}
		_, _ = h.Send(t.Context(), Sending{MessageID: "q-a", Share: Totals, Stamp: p.Stamp}, nil)
		if receipt.Final != FinalRemoved {
			t.Fatalf("final %q, want %q", receipt.Final, FinalRemoved)
		}
		_, err := h.Undo(t.Context(), receipt)
		refused(t, err, FinalRemoved)
	})
	t.Run("replace and undo", func(t *testing.T) {
		h := household(t)
		h.put(t, "c", "q1", "why is the sky blue")
		h.service.answer = says("Add it.", call("add_task", `{"title":"Look up"}`))
		h.send(t, "q1-a", Totals)
		h.put(t, "c", "q2", "what did we spend")
		before := must(h.Conversation(t.Context(), "c"))(t)
		proposal := h.message(t, "c", "q1-a").Proposal.ID
		asked := must(h.Ask(t.Context(), Question{ID: "q3", AnswerID: "a3", ConversationID: "c", Text: "what is our net worth", Replaces: "q1"}))(t)
		must(h.Undo(t.Context(), asked.Receipt))(t)
		if after := must(h.Conversation(t.Context(), "c"))(t); !reflect.DeepEqual(after, before) {
			t.Errorf("restored %+v, not %+v", after, before)
		}
		if restored := must(h.Proposal(t.Context(), proposal))(t); restored.ID != proposal {
			t.Errorf("proposal %+v", restored)
		}
	})
}

func TestWhoMayChangeAConversation(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Members, domain.Member{ID: "ann", Name: "Ann"}, domain.Member{ID: "ben", Name: "Ben"})
	h.put(t, "owner's", "q", "what did we spend")
	h.Identity.Become(domain.RoleViewer)
	h.put(t, "own", "v", "what is our net worth")
	theirs, own := must(h.Conversation(t.Context(), "owner's"))(t), must(h.Conversation(t.Context(), "own"))(t)
	if h.Actor().MemberID != "" && (theirs.CanEdit || !own.CanEdit) {
		t.Errorf("%v, %v", theirs.CanEdit, own.CanEdit)
	}
	_, err := h.Rename(t.Context(), Title{ConversationID: "owner's", Title: "Mine", Stamp: theirs.Stamp})
	isError(t, err, kernel.ErrForbidden)
	_, err = h.Remove(t.Context(), "owner's")
	isError(t, err, kernel.ErrForbidden)
	_, err = h.Ask(t.Context(), Question{ID: "x", AnswerID: "y", ConversationID: "owner's", Text: "a", Replaces: "q"})
	isError(t, err, kernel.ErrForbidden)
	if page := must(h.Page(t.Context(), View{}))(t); !page.Shared || page.CanEdit || page.Total != 2 {
		t.Errorf("%+v", page)
	}
}

func TestRename(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", "what did we spend")
	seen := must(h.Conversation(t.Context(), "c"))(t)
	_, err := h.Rename(t.Context(), Title{ConversationID: "c", Title: " ", Stamp: seen.Stamp})
	refused(t, err, ProblemTitle)
	h.put(t, "c", "q2", "what is our net worth") // An answer is not in the way.
	must(h.Rename(t.Context(), Title{ConversationID: "c", Title: " Money  talk ", Stamp: seen.Stamp}))(t)
	if got := must(h.Conversation(t.Context(), "c"))(t); got.Title != "Money talk" {
		t.Errorf("%q", got.Title)
	}
	_, err = h.Rename(t.Context(), Title{ConversationID: "c", Title: "Other", Stamp: seen.Stamp})
	isError(t, err, kernel.ErrConflict)
	must(h.Rename(t.Context(), Title{ConversationID: "c", Title: "Money talk", Stamp: seen.Stamp}))(t)
	_, err = h.Rename(t.Context(), Title{ConversationID: "gone", Title: "Other"})
	isError(t, err, kernel.ErrNotFound)
}

func TestPage(t *testing.T) {
	h := household(t)
	h.put(t, "one", "q1", "what did we spend")
	h.Clock.Set(h.Clock.Now().Add(time.Minute))
	h.put(t, "two", "q2", "How is my food budget?")
	h.Clock.Set(h.Clock.Now().Add(time.Minute))
	h.put(t, "one", "q3", strings.Repeat("long ago ", 10)+"we went to Lisbon "+strings.Repeat("and back ", 10))
	page := must(h.Page(t.Context(), View{}))(t)
	if got := mapped(page.Conversations, func(l Line) string { return l.ID }); !slices.Equal(got, []string{"one", "two"}) || page.Total != 2 || page.Shared || page.Empty || !page.CanEdit {
		t.Errorf("%+v", page)
	}
	if got := kinds(page.Starters); !slices.Equal(got, []FactKind{StartSpendable, StartBills, StartCategory}) {
		t.Errorf("starters %+v", got)
	}
	for words, want := range map[string]string{"LISBON": "…", "food": "", " spend ": "", "Food": ""} {
		page := must(h.Page(t.Context(), View{Words: words}))(t)
		if len(page.Conversations) != 1 || !strings.HasPrefix(page.Conversations[0].Found, want) || want != "" && !strings.Contains(page.Conversations[0].Found, "went to Lisbon and") {
			t.Errorf("%q: %+v", words, page.Conversations)
		}
	}
	if page := must(h.Page(t.Context(), View{Words: "Madrid"}))(t); len(page.Conversations) != 0 || page.Total != 2 {
		t.Errorf("%+v", page)
	}
	empty := New(kerneltest.New(t).Kernel)
	if page := must(empty.Page(t.Context(), View{}))(t); !page.Empty || page.Service.State != NoService || page.First != nil || len(page.Starters) != 0 {
		t.Errorf("%+v", page)
	}
}

// Every question that is offered can be answered without the service.
func TestStartersAreAnswered(t *testing.T) {
	h := household(t)
	h.value(t, kernel.Values, dues.ConfirmedKey, `["power"]`)
	starters := append(must(h.Page(t.Context(), View{}))(t).Starters, Fact{Kind: StartSubscriptions}, Fact{Kind: StartAfford, Amount: usd(100), Day: day(5, 1)})
	for i, starter := range starters {
		id := string(rune('a' + i))
		asked := must(h.Ask(t.Context(), Question{ID: id, AnswerID: id + "-a", ConversationID: "c", Text: "¿Qué?", Means: &starter}))(t)
		if got := h.message(t, "c", id+"-a"); asked.Needs != Nothing || len(got.Says) == 0 || got.Says[0].Kind == CannotSay {
			t.Errorf("%s: %+v", starter.Kind, got)
		}
	}
}

func TestStarter(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Transactions, feastAgain())
	finding := must(h.Insights(t.Context()))(t).Findings[0]
	for _, c := range []struct {
		about, id string
		want      Fact
	}{
		{AboutBudget, "b-food", Fact{Kind: StartBudget, Name: "Food"}},
		{AboutGoal, "g-trip", Fact{Kind: StartGoal, Name: "Trip"}},
		{AboutFinding, finding.ID, Fact{Kind: StartFinding, Name: finding.Says.Name, Count: finding.Says.Count}},
		{AboutCredit, "", Fact{Kind: StartCredit}}, {AboutRules, "", Fact{Kind: StartRules}}, {AboutHealth, "", Fact{Kind: StartHealth}}, {AboutReport, "", Fact{Kind: StartReport}}, {AboutAllocate, "", Fact{Kind: StartAllocate}},
	} {
		if got := must(h.Starter(t.Context(), c.about, c.id))(t); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v", c.about, got)
		}
	}
	for _, about := range []string{AboutBudget, AboutGoal, AboutFinding} {
		_, err := h.Starter(t.Context(), about, "gone")
		isError(t, err, kernel.ErrNotFound)
	}
	_, err := h.Starter(t.Context(), "secrets", "")
	isError(t, err, kernel.ErrInvalid)
}

func TestAfford(t *testing.T) {
	h := household(t)
	for name, c := range map[string]struct {
		says Afforded
		want []FactKind
	}{
		"later":   {Afforded{State: AffordLater, Short: usd(100), Until: day(3, 31), By: day(5, 1)}, []FactKind{SayNotAfford, SayAffordBy}},
		"not":     {Afforded{State: AffordNot, Short: usd(100), Until: day(3, 31), Ready: day(6, 1), Missing: []string{"CHF"}}, []FactKind{SayNotAfford, SayNoPace, SayMissing}},
		"sooner":  {Afforded{State: AffordNot, Short: usd(100), Until: day(3, 31), Sooner: &Sooner{Left: usd(5000)}}, []FactKind{SayNotAfford, SayAffordSooner}},
		"unclear": {Afforded{State: AffordUnclear, Ready: day(6, 1)}, []FactKind{SayNoPace}},
		"no cash": {Afforded{State: AffordNoCash}, []FactKind{CannotSay}},
		"too far": {Afforded{State: AffordTooFar}, []FactKind{CannotSay}},
	} {
		h.afford = func(price money.Money, month time.Time) Afforded {
			if price != usd(30050) || !month.Equal(day(5, 1)) {
				t.Errorf("%v in %s", price, month)
			}
			return c.says
		}
		if got, _ := h.put(t, "c", name, "Can we afford a $300.50 bike in May?"); !slices.Equal(kinds(got.Says), c.want) {
			t.Errorf("%s: %+v", name, got.Says)
		}
	}
	broken := errors.New("broken")
	api := NewWith(h.Kernel, Outside{Afford: func(context.Context, money.Money, time.Time) (Afforded, error) { return Afforded{}, broken }})
	_, err := api.Ask(t.Context(), Question{ID: "x", AnswerID: "y", ConversationID: "c", Text: "can we afford $5"})
	isError(t, err, broken)
	_, err = api.Answer(t.Context(), "can we afford $5")
	isError(t, err, broken)
}

func TestExplain(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", "How much did we spend on groceries this month?")
	got := must(h.Explain(t.Context(), "q-a"))(t)
	want := Figure{Says: Fact{Kind: FigureSpent, Name: "Groceries"}, Total: kernel.Total{Amount: usd(40000)}, Owner: OfTransactions, ID: "food", From: day(3, 1), To: day(3, 18)}
	if got.Sent != nil || len(got.Figures) == 0 || !reflect.DeepEqual(got.Figures[0], want) {
		t.Errorf("%+v", got)
	}
	h.put(t, "c", "s", "why is the sky blue")
	h.send(t, "s-a", Totals)
	if got := must(h.Explain(t.Context(), "s-a"))(t); got.Sent == nil || got.Sent.Service != "OpenAI" || got.Sent.Cost != (Cost{Amount: usd(1), UnderCent: true, Known: true}) || len(got.Sent.Items) == 0 {
		t.Errorf("%+v", got.Sent)
	}
	kerneltest.Seed(t, h.Fixture, kernel.Conversations, domain.Conversation{ID: "old", Title: "Old", Messages: []domain.ChatMessage{
		{ID: "o1", Role: "user", Text: "hi"}, {ID: "o2", Role: "assistant", Text: "hello", Tokens: 10}, {ID: "o3", Role: "assistant", Text: "from here"}}})
	if got := must(h.Explain(t.Context(), "o2"))(t); got.Sent == nil || got.Sent.Cost.Known {
		t.Errorf("%+v", got.Sent)
	}
	if got := must(h.Explain(t.Context(), "o3"))(t); got.Sent != nil {
		t.Errorf("%+v", got.Sent)
	}
	old := must(h.Conversation(t.Context(), "old"))(t).Messages
	if old[1].By != ByService || old[1].Share != Detail || old[2].By != ByDevice {
		t.Errorf("%+v", old)
	}
	_, err := h.Explain(t.Context(), "gone")
	isError(t, err, kernel.ErrNotFound)
}
