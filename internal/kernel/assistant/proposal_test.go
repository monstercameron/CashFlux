// SPDX-License-Identifier: MIT

package assistant

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/standing"
)

// propose lets the service propose changes, and returns the proposal. At Detail the payments of the
// household are p1 (the newest) to p13, its accounts a1 (Everyday), a2 (Rainy day) and a3 (Blue card).
func (h *home) propose(t *testing.T, id string, share Share, calls ...aidesk.Call) Proposal {
	t.Helper()
	h.put(t, "c-"+id, id, unknownQuestion)
	h.service.answer = says("Here.", calls...)
	line := h.send(t, id+"-a", share).Proposal
	if line == nil {
		t.Fatal("nothing was proposed")
	}
	got := must(h.Proposal(t.Context(), line.ID))(t)
	if got.ProposalLine != *line {
		t.Errorf("%+v is not %+v", got.ProposalLine, *line)
	}
	return got
}

func TestEveryChange(t *testing.T) {
	h := household(t)
	h.do(t, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, feastAgain())
	})
	h.do(t, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, pay("newest", day(3, 18), "Baker", "", -700))
	})
	got := h.propose(t, "q", Detail,
		call("add_task", `{"title":" Call  the bank ","day":"2026-03-20"}`),
		call("add_payment", `{"name":"Baker","amount":"12.50","day":"2026-03-17","account":"a1"}`),
		call("add_income", `{"name":"Aunt","amount":"100","day":"2026-03-17","account":"a2"}`),
		call("set_category", `{"payment":"p1","category":"groceries"}`),
		call("merge_payments", `{"payments":["p2","p3"]}`),
		call("add_rule", `{"name":"baker","category":"Groceries"}`),
		call("move_money", `{"from":"a1","to":"a2","amount":"50.00","day":"2026-03-18"}`),
		call("set_balance", `{"account":"a2","amount":"2100.00"}`),
		call("set_balance", `{"account":"a3","amount":"-250.00"}`),
		call("set_aside", `{"goal":"g1","account":"a2","amount":"20"}`))
	want := []Fact{
		{Kind: ChangeTask, Name: "Call the bank", Day: day(3, 20)},
		{Kind: ChangePayment, Name: "Baker", Other: "Everyday", Amount: usd(1250), Day: day(3, 17)},
		{Kind: ChangeIncome, Name: "Aunt", Other: "Rainy day 12345678", Amount: usd(10000), Day: day(3, 17)},
		{Kind: ChangeCategory, Name: "Baker", Other: "Groceries", Amount: usd(700), Day: day(3, 18)},
		{Kind: ChangeMerge, Name: "Fishmonger", Amount: usd(20000), Count: 2, Day: day(3, 14)},
		{Kind: ChangeRule, Name: "baker", Other: "Groceries"},
		{Kind: ChangeTransfer, Name: "Everyday", Other: "Rainy day 12345678", Amount: usd(5000), Day: day(3, 18)},
		{Kind: ChangeBalance, Name: "Rainy day 12345678", Amount: usd(210000), Than: usd(200000)},
		{Kind: ChangeBalance, Name: "Blue card", Amount: usd(25000), Than: usd(30000)},
		{Kind: ChangeGoal, Name: "Trip", Other: "Rainy day 12345678", Amount: usd(2000)},
	}
	if len(got.Changes) != len(want) {
		t.Fatalf("%+v", got.Changes)
	}
	var ids []string
	for i, change := range got.Changes {
		a, _ := json.Marshal(change.Says)
		b, _ := json.Marshal(want[i])
		if string(a) != string(b) || change.Problem != nil || change.Made {
			t.Errorf("%+v, not %s", change, b)
		}
		ids = append(ids, change.ID)
	}
	if got.State != Open || got.Count != 10 || got.Made != 0 || !got.CanEdit || len(h.made) != 0 {
		t.Errorf("%+v", got.ProposalLine)
	}
	receipt := must(h.Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: ids[:9], Stamp: got.Stamp}))(t)
	done := must(h.Proposal(t.Context(), got.ID))(t)
	if done.State != Approved || done.Made != 9 || done.Changes[9].Made || len(h.made) != 9 {
		t.Errorf("%+v", done.ProposalLine)
	}
	if m := h.made[4]; len(m.TransactionIDs) != 2 || m.ID != ids[4] || h.made[6].ToAccountID != "sav" || h.made[3].CategoryID != "food" {
		t.Errorf("%+v", h.made)
	}
	if again, err := h.Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: ids[9:], Stamp: done.Stamp}); !errors.Is(err, kernel.ErrConflict) {
		t.Errorf("%+v, %v", again, err)
	}
	// One undo takes all of it back, and the person can decide again.
	must(h.Undo(t.Context(), receipt))(t)
	if back := must(h.Proposal(t.Context(), got.ID))(t); back.State != Open || back.Made != 0 || len(kerneltest.All(t, h.Fixture, kernel.Tasks)) != 0 {
		t.Errorf("%+v", back)
	}
}

func TestChangesThatMakeNoSense(t *testing.T) {
	h := household(t)
	h.value(t, kernel.SettingValues, keyStanding, standing.Book{Instructions: []standing.Instruction{{ID: "i", Kind: standing.NeverDrawFrom, Subject: "sav"}}}.Marshal())
	got := h.propose(t, "q", Detail,
		call("add_task", `{"title":"The only one"}`), call("add_task", `{"title":"The only one"}`),
		call("add_task", `{"title":" "}`), call("add_task", `{"title":"x","day":"soon"}`), call("add_task", `{"title":"x","day":"1826-03-01"}`),
		call("add_payment", `{"name":"Baker","amount":"0","day":"2026-03-17","account":"a1"}`),
		call("add_payment", `{"name":"Baker","amount":"1.999","day":"2026-03-17","account":"a1"}`),
		call("add_payment", `{"name":"Baker","amount":"5","day":"2026-03-17","account":"a9"}`),
		call("add_payment", `{"name":"Baker","amount":"5","day":"2026-03-17","account":"g1"}`),
		call("set_category", `{"payment":"p1","category":"Groceries"}`),
		call("set_category", `{"payment":"a1","category":"Fun"}`), call("set_category", `{"payment":"p1","category":"Travel"}`),
		call("merge_payments", `{"payments":["p1","p2"]}`), call("merge_payments", `{"payments":["p1","p1"]}`), call("merge_payments", `{"payments":["p1"]}`),
		call("add_rule", `{"name":"","category":"Fun"}`),
		call("move_money", `{"from":"a2","to":"a1","amount":"5","day":"2026-03-18"}`), // never to be taken from
		call("move_money", `{"from":"a1","to":"a1","amount":"5","day":"2026-03-18"}`),
		call("set_balance", `{"account":"a2","amount":"2000.00"}`), call("set_balance", `{"account":"a2","amount":"-5"}`), call("set_balance", `{"account":"a2","amount":"lots"}`),
		call("set_aside", `{"goal":"a1","account":"a1","amount":"5"}`), call("set_aside", `{"goal":"g1","account":"a3","amount":"5"}`),
		call("delete_everything", `{}`))
	if len(got.Changes) != 1 || got.Changes[0].Says.Name != "The only one" {
		t.Errorf("%+v", got.Changes)
	}
	var many []aidesk.Call
	for i := range 30 {
		many = append(many, call("add_task", `{"title":"`+strings.Repeat("x", 300+i)+`"}`))
	}
	if got := h.propose(t, "many", Totals, many...); got.Count != mostChanges || len(got.Changes[0].Says.Name) != longestName {
		t.Errorf("%+v", got.ProposalLine)
	}
}

// What was not offered cannot be asked for: with totals no payment changes, and one who only looks is
// offered no change at all.
func TestOnlyWhatWasOffered(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	h.service.answer = says("Done!", call("move_money", `{"from":"a1","to":"a2","amount":"5","day":"2026-03-18"}`))
	if got := h.send(t, "q-a", Totals); got.Proposal != nil || got.Text != "Done!" {
		t.Errorf("%+v", got)
	}
	h.Identity.Become(domain.RoleViewer)
	h.put(t, "c", "q2", unknownQuestion)
	h.service.answer = says("Done!", call("add_task", `{"title":"x"}`))
	if got := h.send(t, "q2-a", Detail); got.Proposal != nil || len(h.service.asked[1].Tools) != 0 {
		t.Errorf("%+v", got)
	}
}

// Under Totals, only the explicitly allowed tools are offered, and any detail-only or unknown tool
// call from the service is ignored (#834).
func TestTotalsOffersOnlyAllowlistedTools(t *testing.T) {
	h := household(t)
	h.put(t, "c", "q", unknownQuestion)
	h.service.answer = says("Done.",
		call("add_payment", `{"name":"Baker","amount":"12.50","day":"2026-03-17","account":"a1"}`),
		call("add_income", `{"name":"Aunt","amount":"100","day":"2026-03-17","account":"a2"}`),
		call("set_category", `{"payment":"p1","category":"groceries"}`),
		call("merge_payments", `{"payments":["p1","p2"]}`),
		call("add_rule", `{"name":"baker","category":"Groceries"}`),
		call("move_money", `{"from":"a1","to":"a2","amount":"5","day":"2026-03-18"}`),
		call("set_balance", `{"account":"a2","amount":"2100.00"}`),
		call("set_aside", `{"goal":"g1","account":"a2","amount":"20"}`),
		call("brand_new_tool", `{"any":"value"}`),
	)
	got := h.send(t, "q-a", Totals)
	if got.Proposal != nil {
		t.Errorf("Totals accepted unoffered or unknown tools: %+v", got.Proposal)
	}
	var names []string
	for _, tool := range h.service.asked[0].Tools {
		names = append(names, tool.Name)
	}
	if want := []string{needsPayments, "add_task"}; !slices.Equal(names, want) {
		t.Errorf("Totals offered %q, want %q", names, want)
	}
}

func TestApproving(t *testing.T) {
	h := household(t)
	got := h.propose(t, "q", Detail, call("set_category", `{"payment":"p1","category":"Fun"}`), call("add_task", `{"title":"Look"}`))
	ids := []string{got.Changes[0].ID, got.Changes[1].ID}
	_, err := h.Approve(t.Context(), Approval{ProposalID: got.ID, Stamp: got.Stamp})
	refused(t, err, ProblemChoice)
	_, err = h.Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: []string{"other"}, Stamp: got.Stamp})
	refused(t, err, ProblemChoice)
	_, err = h.Approve(t.Context(), Approval{ProposalID: "gone", ChangeIDs: ids})
	isError(t, err, kernel.ErrNotFound)
	// When one change is refused, none is made.
	h.refuse = problem("day", "transactions.problem.day")
	_, err = h.Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: ids, Stamp: got.Stamp})
	refused(t, err, "transactions.problem.day")
	h.refuse = nil
	// Somebody edits the payment while the proposal is open.
	h.do(t, func(tx *kernel.Tx) error {
		payment, err := kernel.Require(tx, kernel.Transactions, "feast")
		payment.Amount = usd(-100)
		return errors.Join(err, kernel.Put(tx, kernel.Transactions, payment))
	})
	_, err = h.Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: ids, Stamp: got.Stamp})
	isError(t, err, kernel.ErrConflict)
	seen := must(h.Proposal(t.Context(), got.ID))(t)
	if p := seen.Changes[0].Problem; p == nil || p.Code != ProblemChanged || seen.Changes[1].Problem != nil {
		t.Errorf("%+v", seen.Changes)
	}
	_, err = h.Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: ids, Stamp: seen.Stamp})
	refused(t, err, ProblemChanged)
	if len(h.made) != 0 || len(kerneltest.All(t, h.Fixture, kernel.Tasks)) != 0 {
		t.Errorf("%+v", h.made)
	}
	h.Identity.Become(domain.RoleViewer)
	_, err = h.Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: ids[1:], Stamp: seen.Stamp})
	isError(t, err, kernel.ErrForbidden)
	_, err = h.Decline(t.Context(), got.ID)
	isError(t, err, kernel.ErrForbidden)
	h.Identity.Become(domain.RoleOwner)
	must(h.Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: ids[1:], Stamp: seen.Stamp}))(t)
	if done := must(h.Proposal(t.Context(), got.ID))(t); done.Made != 1 || done.Changes[0].Made || done.Changes[0].Problem != nil {
		t.Errorf("%+v", done)
	}
	_, err = h.Decline(t.Context(), got.ID)
	isError(t, err, kernel.ErrConflict)
	_, err = New(h.Kernel).Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: ids, Stamp: seen.Stamp})
	isError(t, err, kernel.ErrInternal)
}

func TestChangesThatWereOvertaken(t *testing.T) {
	h := household(t)
	h.do(t, func(tx *kernel.Tx) error {
		return kernel.Put(tx, kernel.Transactions, feastAgain())
	})
	got := h.propose(t, "q", Detail,
		call("set_category", `{"payment":"p4","category":"Fun"}`), // the rent of March
		call("merge_payments", `{"payments":["p1","p2"]}`),
		call("move_money", `{"from":"a1","to":"a2","amount":"5","day":"2026-03-18"}`),
		call("set_balance", `{"account":"a3","amount":"-250.00"}`),
		call("set_balance", `{"account":"a1","amount":"1"}`),
		call("set_category", `{"payment":"p5","category":"Fun"}`))
	h.do(t, func(tx *kernel.Tx) error {
		done, err := kernel.Require(tx, kernel.Transactions, got.Changes[0].transaction(t, h, got.ID, 0))
		done.CategoryID = "fun"
		card, err2 := kernel.Require(tx, kernel.Accounts, "visa")
		card.OpeningBalance = usd(25000)
		_, err3 := kernel.Delete(tx, kernel.Transactions, got.Changes[0].transaction(t, h, got.ID, 5))
		return errors.Join(err, err2, err3, kernel.Put(tx, kernel.Transactions, done), kernel.Put(tx, kernel.Accounts, card),
			kernel.Put(tx, kernel.Transactions, pay("spent", day(3, 18), "Baker", "food", -100)),
			kernel.SetValue(tx, kernel.SettingValues, keyStanding, standing.Book{Instructions: []standing.Instruction{{ID: "i", Kind: standing.NeverDrawFrom, Subject: "chk"}}}.Marshal()))
	})
	var codes []string
	for _, change := range must(h.Proposal(t.Context(), got.ID))(t).Changes {
		code := ""
		if change.Problem != nil {
			code = change.Problem.Code
		}
		codes = append(codes, code)
	}
	if want := []string{ProblemDone, "", ProblemChanged, ProblemDone, ProblemChanged, ProblemGone}; !slices.Equal(codes, want) {
		t.Errorf("%q", codes)
	}
}

// transaction is the id of the payment that a change of a proposal is about.
func (Change) transaction(t *testing.T, h *home, proposalID string, i int) string {
	t.Helper()
	stored := must(kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.AIProposal, error) { return requireProposal(r, proposalID) }))(t)
	return stored.Changes[i].TransactionIDs[0]
}

func TestDecline(t *testing.T) {
	h := household(t)
	got := h.propose(t, "q", Totals, call("add_task", `{"title":"Look"}`))
	must(h.Decline(t.Context(), got.ID))(t)
	must(h.Decline(t.Context(), got.ID))(t)
	if done := must(h.Proposal(t.Context(), got.ID))(t); done.State != Declined || h.message(t, "c-q", "q-a").Proposal.State != Declined {
		t.Errorf("%+v", done)
	}
	_, err := h.Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: []string{got.Changes[0].ID}, Stamp: got.Stamp})
	isError(t, err, kernel.ErrConflict)
	_, err = h.Decline(t.Context(), "gone")
	isError(t, err, kernel.ErrNotFound)
}

// A proposal holds data of the household. It goes with its conversation and with everything else,
// and comes back when the removal is undone (#580).
func TestProposalsGoAway(t *testing.T) {
	h := household(t)
	got := h.propose(t, "q", Totals, call("add_task", `{"title":"Look"}`))
	receipt := must(h.Remove(t.Context(), "c-q"))(t)
	if receipt.Final != "" {
		t.Errorf("%+v", receipt)
	}
	for table, records := range h.Store.Dump() {
		for id := range records {
			if strings.HasPrefix(id, keyProposal) {
				t.Errorf("%s of %s is left in %s", id, got.ID, table)
			}
		}
	}
	must(h.Undo(t.Context(), receipt))(t)
	if back := must(h.Proposal(t.Context(), got.ID))(t); back.ID != got.ID {
		t.Errorf("proposal did not come back: %+v", back)
	}
}
