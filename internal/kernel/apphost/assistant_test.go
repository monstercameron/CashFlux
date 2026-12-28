// SPDX-License-Identifier: MIT

package apphost

import (
	"context"
	"encoding/json"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/duplicates"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// aiService is an AI service that asks for the same changes each time.
type aiService struct {
	aidesk.Worker // it gets no jobs here

	state assistant.ServiceState
	calls []aidesk.Call
	asked int
	data  string // what the last request sent
}

func (s *aiService) Connection(context.Context) (aidesk.Connection, error) {
	return aidesk.Connection{State: s.state, Name: "Test", Address: "https://ai.example", Model: "small", Price: &aidesk.Price{In: 1, Out: 1}}, nil
}

func (s *aiService) Ask(_ context.Context, talk aidesk.Talk, _ func(string)) (aidesk.Answer, error) {
	s.asked, s.data = s.asked+1, talk.Data
	return aidesk.Answer{Text: "Here.", Calls: s.calls, Counted: true, In: 10, Out: 10}, nil
}

func assistedHost(t *testing.T, sample bool, service *aiService) (*appstate.App, *Host) {
	t.Helper()
	app, err := appstate.New(io.Discard, sample)
	if err != nil {
		t.Fatal(err)
	}
	host, err := New(app, Options{AI: service})
	if err != nil {
		t.Fatal(err)
	}
	return app, host
}

func toolCall(tool, input string) aidesk.Call {
	return aidesk.Call{Tool: tool, Input: json.RawMessage(input)}
}

// proposed asks a question the device cannot answer, and returns what the service proposes.
func proposed(t *testing.T, h *Host, id string) assistant.Proposal {
	t.Helper()
	if _, err := h.Assistant.Ask(t.Context(), assistant.Question{ID: id, AnswerID: id + "-a", ConversationID: id + "-c", Text: "why is the sky blue"}); err != nil {
		t.Fatal(err)
	}
	seen, err := h.Assistant.Preview(t.Context(), id+"-a", assistant.Detail)
	if err != nil {
		t.Fatal(err)
	}
	message, err := h.Assistant.Send(t.Context(), assistant.Sending{MessageID: id + "-a", Share: assistant.Detail, Stamp: seen.Stamp}, nil)
	if err != nil || message.Proposal == nil {
		t.Fatalf("%+v, %v", message, err)
	}
	out, err := h.Assistant.Proposal(t.Context(), message.Proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// recordsOf is everything the household has, without the log.
func recordsOf(t *testing.T, app *appstate.App) store.Dataset {
	t.Helper()
	out, err := app.Store().Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	out.AuditEntries = nil
	return out
}

func addAll[T any](tx *kernel.Tx, c kernel.Collection[T], values []T) error {
	for _, value := range values {
		if err := kernel.Put(tx, c, value); err != nil {
			return err
		}
	}
	return nil
}

// isKept says whether a proposal is still stored.
func isKept(app *appstate.App, id string) bool {
	_, kept := app.GetKV("cashflux:proposal:" + id)
	return kept
}

// Every change of the assistant is made by the area that owns the record, all of them in one commit, and
// one undo takes all of them back.
func TestTheAssistantChangesThroughTheAreas(t *testing.T) {
	service := &aiService{state: assistant.Ready}
	app, h := assistedHost(t, false, service)
	today := h.Kernel.Today()
	day := today.Format(time.DateOnly)
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	entry := func(id, shop, category string, minor int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "chk", Date: today.AddDate(0, 0, -3), Payee: shop, Desc: shop, CategoryID: category, Amount: usd(minor)}
	}
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, a := range []domain.Account{{ID: "chk", Name: "Everyday", Type: domain.TypeChecking, OpeningBalance: usd(100000)}, {ID: "sav", Name: "Savings", Type: domain.TypeSavings, OpeningBalance: usd(50000)}} {
			a.Currency, a.Class, a.OwnerID, a.BalanceAsOf = "USD", domain.ClassAsset, domain.GroupOwnerID, today
			if err := kernel.Put(tx, kernel.Accounts, a); err != nil {
				return err
			}
		}
		if err := addAll(tx, kernel.Categories, []domain.Category{{ID: "food", Name: "Groceries", Kind: domain.KindExpense}, {ID: "fun", Name: "Fun", Kind: domain.KindExpense}}); err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(100000), CurrentAmount: usd(0), OwnerID: domain.GroupOwnerID}); err != nil {
			return err
		}
		newest := entry("newest", "Baker", "fun", -700)
		newest.Date = today
		return addAll(tx, kernel.Transactions, []domain.Transaction{newest, entry("one", "Fishmonger", "food", -2000), entry("two", "Fishmonger", "food", -2000)})
	}}); err != nil {
		t.Fatal(err)
	}
	service.calls = []aidesk.Call{
		toolCall("add_task", `{"title":"Call the bank","day":"`+day+`"}`),
		toolCall("add_payment", `{"name":"Baker","amount":"12.50","day":"`+day+`","account":"a1"}`),
		toolCall("add_income", `{"name":"Aunt","amount":"100","day":"`+day+`","account":"a1"}`),
		toolCall("set_category", `{"payment":"p1","category":"Groceries"}`),
		toolCall("merge_payments", `{"payments":["p2","p3"]}`),
		toolCall("add_rule", `{"name":"baker","category":"Groceries"}`),
		toolCall("move_money", `{"from":"a1","to":"a2","amount":"50.00","day":"`+day+`"}`),
		toolCall("set_aside", `{"goal":"g1","account":"a2","amount":"20"}`),
	}
	before := recordsOf(t, app)
	got := proposed(t, h, "q")
	if len(got.Changes) != len(service.calls) {
		t.Fatalf("%+v", got.Changes)
	}
	var ids []string
	for _, change := range got.Changes {
		ids = append(ids, change.ID)
	}
	receipt, err := h.Assistant.Approve(t.Context(), assistant.Approval{ProposalID: got.ID, ChangeIDs: ids, Stamp: got.Stamp})
	if err != nil {
		t.Fatal(err)
	}
	after := recordsOf(t, app)
	filed := ""
	for _, transaction := range after.Transactions {
		if transaction.ID == "newest" {
			filed = transaction.CategoryID
		}
	}
	// A payment, an income and both sides of a transfer are new, and one of two copies is gone.
	if len(after.Tasks) != 1 || len(after.Rules) != 1 || len(after.Transactions) != len(before.Transactions)+4-1 || filed != "food" || reflect.DeepEqual(after.Goals, before.Goals) && reflect.DeepEqual(after.Earmarks, before.Earmarks) {
		t.Errorf("%+v", after)
	}
	history, err := kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (int, error) {
		all, err := kernel.List(r, kernel.History)
		return len(all), err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Kernel.Undo(t.Context(), receipt); err != nil {
		t.Fatal(err)
	}
	back := recordsOf(t, app)
	if !reflect.DeepEqual(back.Transactions, before.Transactions) || len(back.Tasks) != 0 || len(back.Rules) != 0 || !reflect.DeepEqual(back.Goals, before.Goals) || !reflect.DeepEqual(back.Earmarks, before.Earmarks) {
		t.Errorf("one undo left something (%d entries in the history)", history)
	}
	// The balance of an account is set with the command of Accounts.
	service.calls = []aidesk.Call{toolCall("set_balance", `{"account":"a2","amount":"600.00"}`)}
	set := proposed(t, h, "balance")
	if _, err := h.Assistant.Approve(t.Context(), assistant.Approval{ProposalID: set.ID, ChangeIDs: []string{set.Changes[0].ID}, Stamp: set.Stamp}); err != nil {
		t.Fatal(err)
	}
	if again, err := h.Assistant.Proposal(t.Context(), set.ID); err != nil || again.Made != 1 {
		t.Errorf("%+v, %v", again, err)
	}
	h.Assistant.Ask(t.Context(), assistant.Question{ID: "b", AnswerID: "b-a", ConversationID: "b-c", Text: "what is the balance of savings"})
	said, err := h.Assistant.Conversation(t.Context(), "b-c")
	if err != nil || said.Messages[1].Says[0].Amount != usd(60000) {
		t.Errorf("%+v, %v", said.Messages, err)
	}
}

// A proposal holds data of the household, so it goes when the household's data goes.
func TestProposalsGoWithTheHousehold(t *testing.T) {
	for name, clear := range map[string]func(*appstate.App, *Host) error{
		"wipe everything":  func(app *appstate.App, _ *Host) error { return app.Wipe() },
		"load the example": func(app *appstate.App, _ *Host) error { return app.LoadSample() },
		"delete the conversation": func(_ *appstate.App, h *Host) error {
			_, err := h.Assistant.Remove(context.Background(), "q-c")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			app, h := assistedHost(t, true, &aiService{state: assistant.Ready, calls: []aidesk.Call{toolCall("add_task", `{"title":"Call the bank"}`)}})
			got := proposed(t, h, "q")
			if !isKept(app, got.ID) {
				t.Fatal("the proposal was not stored")
			}
			if err := clear(app, h); err != nil {
				t.Fatal(err)
			}
			if isKept(app, got.ID) {
				t.Error("the proposal is still there")
			}
		})
	}
}

// While AI is off nothing is sent, neither a proposal nor a question nor what a helper asks.
func TestNothingIsAskedWhileAIIsOff(t *testing.T) {
	service := &aiService{state: assistant.Ready, calls: []aidesk.Call{toolCall("add_task", `{"title":"Call the bank"}`)}}
	_, h := assistedHost(t, true, service)
	got := proposed(t, h, "q")
	if _, err := h.Assistant.Allow(t.Context(), string(assistant.HelperWeek), assistant.Totals); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Assistant.SetHelper(t.Context(), string(assistant.HelperWeek), assistant.Daily); err != nil {
		t.Fatal(err)
	}
	service.state, service.asked = assistant.Off, 0
	if _, err := h.Assistant.Ask(t.Context(), assistant.Question{ID: "next", AnswerID: "next-a", ConversationID: "q-c", Text: "and why is it blue"}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Assistant.Send(t.Context(), assistant.Sending{MessageID: "next-a", Share: assistant.Detail}, nil); err == nil {
		t.Error("a question was sent")
	}
	if err := h.Assistant.RunDue(t.Context()); err != nil {
		t.Error(err)
	}
	if _, err := h.Assistant.Proposal(t.Context(), got.ID); err != nil {
		t.Error(err)
	}
	if _, err := h.Assistant.Decline(t.Context(), got.ID); err != nil {
		t.Error(err)
	}
	if service.asked != 0 {
		t.Errorf("%d requests were made", service.asked)
	}
}

func TestAffordingIsAskedOfPlanning(t *testing.T) {
	_, h := assistedHost(t, true, &aiService{state: assistant.NoService})
	for i, text := range []string{"can we afford $5", "can we afford $900000", "can we afford $5 next month"} {
		id := string(rune('a' + i))
		asked, err := h.Assistant.Ask(t.Context(), assistant.Question{ID: id, AnswerID: id + "-a", ConversationID: id + "-c", Text: text})
		want := assistant.Nothing
		if h.Planning == nil {
			want = assistant.Totals // only Planning can tell, and it has no area yet
		}
		if err != nil || asked.Needs != want {
			t.Errorf("%q: %+v, %v", text, asked, err)
		}
	}
}

// What the assistant adds says so, whatever the account is: a charge raises what is owed on a card, and
// an entry of the same payment from a file is found.
func TestWhatTheAssistantAddsSaysSo(t *testing.T) {
	service := &aiService{state: assistant.Ready}
	app, h := assistedHost(t, false, service)
	today := h.Kernel.Today()
	owed := money.New(-10000, "USD")
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		card := domain.Account{ID: "card", Name: "Visa", Type: domain.TypeCreditCard, Class: domain.ClassLiability, LiabilitySign: domain.LiabilityNegativeOwed,
			Currency: "USD", OwnerID: domain.GroupOwnerID, OpeningBalance: owed, BalanceAsOf: today, DebtRepair: &domain.DebtRepair{At: today, Copy: "c"}}
		return kernel.Put(tx, kernel.Accounts, card)
	}}); err != nil {
		t.Fatal(err)
	}
	service.calls = []aidesk.Call{toolCall("add_payment", `{"name":"Baker","amount":"12.50","day":"`+today.Format(time.DateOnly)+`","account":"a1"}`)}
	proposal := proposed(t, h, "q")
	if _, err := h.Assistant.Approve(t.Context(), assistant.Approval{ProposalID: proposal.ID, ChangeIDs: []string{proposal.Changes[0].ID}, Stamp: proposal.Stamp}); err != nil {
		t.Fatal(err)
	}
	added := app.Transactions()
	if len(added) != 1 || added[0].Source != domain.TxnSourceAssistant || added[0].Amount != money.New(-1250, "USD") || added[0].DebtMark == nil || added[0].DebtMark.Read != domain.DebtNew {
		t.Fatalf("%+v", added)
	}
	owing, err := h.Accounts.Balance(t.Context(), "card")
	if err != nil || owing.Now != money.New(-11250, "USD") {
		t.Errorf("%+v, %v", owing, err)
	}
	copied := added[0]
	copied.ID, copied.Source, copied.SourceDocID, copied.DebtMark = "file", domain.TxnSourceImported, "march", nil
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.import", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, copied)
	}}); err != nil {
		t.Fatal(err)
	}
	found, err := h.Duplicates.Page(t.Context(), duplicates.View{})
	if err != nil || len(found.Likely) != 1 || found.Likely[0].Why != duplicates.WhyAssistant {
		t.Errorf("%+v, %v", found.Likely, err)
	}
}
