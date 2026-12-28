// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/assistant"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
)

// wished is what the service gets to propose with one call, or nil when the app does not take it up.
func (s *aiService) wished(t *testing.T, h *Host, id string, call aidesk.Call) *assistant.Proposal {
	t.Helper()
	s.calls = []aidesk.Call{call}
	if _, err := h.Assistant.Ask(t.Context(), assistant.Question{ID: id, AnswerID: id + "-a", ConversationID: id + "-c", Text: "why is the sky blue"}); err != nil {
		t.Fatal(err)
	}
	seen, err := h.Assistant.Preview(t.Context(), id+"-a", assistant.Detail)
	if err != nil {
		t.Fatal(err)
	}
	message, err := h.Assistant.Send(t.Context(), assistant.Sending{MessageID: id + "-a", Share: assistant.Detail, Stamp: seen.Stamp}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if message.Proposal == nil {
		return nil
	}
	out, err := h.Assistant.Proposal(t.Context(), message.Proposal.ID)
	if err != nil {
		t.Fatal(err)
	}
	return &out
}

func approve(t *testing.T, h *Host, p *assistant.Proposal) error {
	t.Helper()
	_, err := h.Assistant.Approve(t.Context(), assistant.Approval{ProposalID: p.ID, ChangeIDs: []string{p.Changes[0].ID}, Stamp: p.Stamp})
	return err
}

// formBooks are payments of every kind, each called like its id.
func formBooks(t *testing.T) (*aiService, *appstate.App, *Host) {
	t.Helper()
	service := &aiService{state: assistant.Ready}
	app, h := assistedHost(t, false, service)
	today := h.Kernel.Today()
	usd := func(minor int64) money.Money { return money.New(minor, "USD") }
	row := func(days int, id, category string, minor int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: "chk", Date: today.AddDate(0, 0, -days), Payee: id, Desc: id, CategoryID: category, Amount: usd(minor)}
	}
	split := row(5, "Split", "", -1000)
	split.Splits = []domain.CategorySplit{{CategoryID: "food", Amount: usd(-400)}, {CategoryID: "fun", Amount: usd(-600)}}
	back := row(6, "MoneyBack", "", 900)
	back.MoneyBack = true
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.seed", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Accounts, domain.Account{ID: "chk", Name: "Everyday", Type: domain.TypeChecking, Class: domain.ClassAsset,
			OwnerID: domain.GroupOwnerID, Currency: "USD", OpeningBalance: usd(100000), BalanceAsOf: today}); err != nil {
			return err
		}
		if err := addAll(tx, kernel.Categories, []domain.Category{{ID: "food", Name: "Groceries", Kind: domain.KindExpense},
			{ID: "fun", Name: "Fun", Kind: domain.KindExpense}, {ID: "pay", Name: "Salary", Kind: domain.KindIncome}}); err != nil {
			return err
		}
		if err := kernel.Put(tx, kernel.TxnLinks, domain.TxnLink{ID: "l", Kind: domain.TxnLinkRefundPair, TxnIDs: []string{"Boots", "Refund"}, CreatedAt: h.Kernel.Now()}); err != nil {
			return err
		}
		return addAll(tx, kernel.Transactions, []domain.Transaction{row(1, "Shoes", "fun", -5000), row(1, "Boots", "fun", -4000), row(2, "Refund", "", 5000), row(3, "Employer", "", 90000),
			row(4, "Baker", "", -700), split, back})
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Accounts.SetBalance(t.Context(), "chk", accounts.BalanceUpdate{EntryID: "Correction", Target: usd(250000)}); err != nil {
		t.Fatal(err)
	}
	return service, app, h
}

// The assistant offers a payment the categories that its drawer in Transactions has, and what it offers can be approved.
func TestTheAssistantOffersTheCategoriesOfTheForm(t *testing.T) {
	service, _, h := formBooks(t)
	names := []string{"Fun", "Groceries", "Salary"}
	service.wished(t, h, "first", toolCall("add_task", `{"title":""}`))
	var sheet struct {
		Payments []struct{ Ref, Name, Category string }
	}
	if err := json.Unmarshal([]byte(service.data), &sheet); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, payment := range sheet.Payments {
		if payment.Name == "Split" {
			continue // the form warns that the parts are lost, which a proposal cannot
		}
		seen++
		var last *assistant.Proposal
		for _, name := range names {
			drawer, err := h.Transactions.Filing(t.Context(), payment.Name, transactions.View{})
			if err != nil {
				t.Fatalf("%s: %v", payment.Name, err)
			}
			listed := slices.ContainsFunc(drawer.Categories, func(c transactions.Choice) bool { return c.Name == name })
			p := service.wished(t, h, payment.Name+name, toolCall("set_category", fmt.Sprintf(`{"payment":%q,"category":%q}`, payment.Ref, name)))
			if (p != nil) != (listed && name != payment.Category) {
				t.Errorf("%s for %s: the drawer lists it: %v, the assistant offers it: %v", name, payment.Name, listed, p != nil)
			}
			if p != nil {
				last = p
			}
		}
		if last == nil {
			t.Errorf("no category is offered for %s", payment.Name)
		} else if err := approve(t, h, last); err != nil {
			t.Errorf("%+v is offered for %s and cannot be approved: %v", last.Changes[0].Says, payment.Name, err)
		}
	}
	if seen != 5 {
		t.Errorf("only %d payments were sent: %+v", seen, sheet.Payments)
	}
}

// A rule that is there already is refused by the form, so the assistant does not offer it.
func TestTheAssistantOffersNoRuleThatIsThere(t *testing.T) {
	service, _, h := formBooks(t)
	call := toolCall("add_rule", `{"name":"baker","category":"Groceries"}`)
	first := service.wished(t, h, "one", call)
	if first == nil {
		t.Fatal("no rule is offered")
	}
	if _, err := h.Rules.Add(t.Context(), rules.Draft{ID: "r", Text: "Baker", Category: "food"}); err != nil {
		t.Fatal(err)
	}
	if now, err := h.Assistant.Proposal(t.Context(), first.ID); err != nil || now.Changes[0].Problem == nil || now.Changes[0].Problem.Code != assistant.ProblemDone {
		t.Errorf("the rule was added by hand since, and the proposal says %+v, %v", now.Changes[0], err)
	}
	if again := service.wished(t, h, "two", call); again != nil {
		err := approve(t, h, again)
		var invalid *kernel.InvalidError
		t.Errorf("a rule that is there is offered; approving it says %v (%v)", err, errors.As(err, &invalid))
	}
}

// Of three entries, two are from one file, which lists no payment twice. The form suggests to merge one of them with the one
// that was typed in.
func TestTheAssistantMergesWhatTheFormSuggests(t *testing.T) {
	service, _, h := formBooks(t)
	amount := money.New(1300, "USD")
	for _, id := range []string{"typed", "file-1", "file-2"} {
		if _, err := h.Transactions.Add(t.Context(), transactions.Draft{ID: id, AccountID: "chk", Payee: "Cinema", CategoryID: "fun", Amount: &amount, Day: h.Kernel.Today()}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Kernel.Do(t.Context(), kernel.Command{Name: "test.file", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		for _, id := range []string{"file-1", "file-2"} {
			row, err := kernel.Require(tx, kernel.Transactions, id)
			if err != nil {
				return err
			}
			row.Source, row.SourceDocID = domain.TxnSourceImported, "bank"
			if err := kernel.Put(tx, kernel.Transactions, row); err != nil {
				return err
			}
		}
		return kernel.Put(tx, kernel.Documents, domain.Document{ID: "bank", Filename: "bank.csv"})
	}}); err != nil {
		t.Fatal(err)
	}
	group, err := h.Duplicates.Compare(t.Context(), "typed", nil)
	if err != nil || len(group.Entries) != 3 || len(group.Ticked) != 2 {
		t.Fatalf("the form suggests %v of %d entries, %v", group.Ticked, len(group.Entries), err)
	}
	ref := map[string]string{}
	for i := 1; i <= 4; i++ {
		for _, other := range []int{i + 1, i + 2} {
			p := service.wished(t, h, fmt.Sprint("m", i, other), toolCall("merge_payments", fmt.Sprintf(`{"payments":["p%d","p%d"]}`, i, other)))
			if p != nil {
				ref[fmt.Sprint(i, other)] = p.ID
				if err := approve(t, h, p); err != nil {
					t.Errorf("merging what the form suggests is refused: %v", err)
				}
				return
			}
		}
	}
	t.Error("merging the two that the form suggests is not offered")
}
