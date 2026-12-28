// SPDX-License-Identifier: MIT

package assistant

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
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
	// One undo takes all of it back, shows the proposal as undone, and lets the person decide again.
	must(h.Undo(t.Context(), receipt))(t)
	if back := must(h.Proposal(t.Context(), got.ID))(t); back.State != Undone || back.Made != 0 || len(kerneltest.All(t, h.Fixture, kernel.Tasks)) != 0 {
		t.Errorf("%+v", back)
	}
}

// The service repeats an amount as the person wrote it, in Spanish with a comma before the cents. It counts as in an
// amount field, and what could mean two amounts is not proposed.
func TestAmountsWithAComma(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, account("kwd", "Zz dinars", domain.TypeSavings, money.New(100000, "KWD")))
	// The accounts are in the order of their ids: chk, kwd, then the savings and the card.
	for text, want := range map[string]money.Money{
		"12,50": usd(1250), "1.234,56": usd(123456), "1,234.56": usd(123456), "1,234": usd(123400), "$12,5": usd(1250), "1.234": {}, "1,2,3": {},
	} {
		h.proposesAmount(t, "a1", text, want)
	}
	for text, want := range map[string]money.Money{"12,5": money.New(12500, "KWD"), "1.234": money.New(1234, "KWD"), "1,234": {}} {
		h.proposesAmount(t, "a2", text, want)
	}
}

// proposesAmount has the service propose a payment and a balance of an amount. Nothing is proposed when it is zero.
func (h *home) proposesAmount(t *testing.T, ref, text string, want money.Money) {
	t.Helper()
	got := h.propose(t, ref+text, Detail, call("add_task", `{"title":"Always there"}`),
		call("add_payment", `{"name":"Baker","amount":"`+text+`","day":"2026-03-17","account":"`+ref+`"}`),
		call("set_balance", `{"account":"`+ref+`","amount":"`+text+`"}`))
	var amounts []money.Money
	for _, change := range got.Changes[1:] {
		amounts = append(amounts, change.Says.Amount)
	}
	if !want.IsZero() && !slices.Equal(amounts, []money.Money{want, want}) || want.IsZero() && len(amounts) != 0 {
		t.Errorf("%q: %+v, not %+v", text, amounts, want)
	}
}

func TestChangesThatMakeNoSense(t *testing.T) {
	h := household(t)
	h.value(t, kernel.SettingValues, keyStanding, standing.Book{Instructions: []standing.Instruction{{ID: "i", Kind: standing.NeverDrawFrom, Subject: "sav"}}}.Marshal())
	got := h.propose(t, "q", Detail,
		call("add_task", `{"title":"The only one"}`), call("add_task", `{"title":"The only one"}`),
		call("add_task", `{"title":" "}`), call("add_task", `{"title":"x","day":"soon"}`), call("add_task", `{"title":"x","day":"1826-03-01"}`),
		call("add_payment", `{"name":"Baker","amount":"0","day":"2026-03-17","account":"a1"}`),
		// Money in another currency than the account is never recorded as that of the account.
		call("add_payment", `{"name":"Baker","amount":"5000","currency":"JPY","day":"2026-03-17","account":"a1"}`),
		call("add_income", `{"name":"Baker","amount":"€12","day":"2026-03-17","account":"a1"}`),
		call("add_payment", `{"name":"Baker","amount":"12.34,56","day":"2026-03-17","account":"a1"}`),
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
	h.put(t, "c2", "q2", unknownQuestion)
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
		call("set_category", `{"payment":"p6","category":"Fun"}`)) // the shop in February; p5 is the salary, which is never filed under spending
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

// Undoing an approved proposal from Activity shows it as undone in the conversation and in the
// proposal drawer, and redoing it shows it as approved again (#845).
func TestProposalUndoneAndRedoneFromActivity(t *testing.T) {
	reverse := func(t *testing.T, h *home, entryID string) kernel.Receipt {
		t.Helper()
		return must(h.Kernel.Reverse(t.Context(), entryID, func(*kernel.Tx, kernel.Reversal) error { return nil }))(t)
	}

	t.Run("undo_and_redo", func(t *testing.T) {
		h := household(t)
		got := h.propose(t, "q", Totals, call("add_task", `{"title":"Call bank"}`))
		receipt := must(h.Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: []string{got.Changes[0].ID}, Stamp: got.Stamp}))(t)
		if line := h.message(t, "c-q", "q-a").Proposal; line == nil || line.State != Approved || line.Made != 1 {
			t.Fatalf("after approve: message proposal = %+v", line)
		}

		// Undo the approval entry from Activity.
		undoReceipt := reverse(t, h, receipt.EntryID)
		if len(kerneltest.All(t, h.Fixture, kernel.Tasks)) != 0 {
			t.Fatal("task was not reverted by Activity undo")
		}
		if line := h.message(t, "c-q", "q-a").Proposal; line == nil || line.State != Undone || line.Made != 0 {
			t.Errorf("after Activity undo: message proposal = %+v, want state undone and made 0", line)
		}
		if prop := must(h.Proposal(t.Context(), got.ID))(t); prop.State != Undone || prop.Made != 0 || prop.Changes[0].Made {
			t.Errorf("after Activity undo: proposal = %+v, want state undone and made 0", prop)
		}

		// Redo the approval entry from Activity.
		reverse(t, h, receipt.EntryID)
		if len(kerneltest.All(t, h.Fixture, kernel.Tasks)) != 1 {
			t.Fatal("task was not restored by Activity redo")
		}
		if line := h.message(t, "c-q", "q-a").Proposal; line == nil || line.State != Approved || line.Made != 1 {
			t.Errorf("after Activity redo: message proposal = %+v, want state approved and made 1", line)
		}
		if prop := must(h.Proposal(t.Context(), got.ID))(t); prop.State != Approved || prop.Made != 1 || !prop.Changes[0].Made {
			t.Errorf("after Activity redo: proposal = %+v, want state approved and made 1", prop)
		}

		// Undo again, then redo by reversing the undo entry itself.
		reverse(t, h, receipt.EntryID)
		if line := h.message(t, "c-q", "q-a").Proposal; line == nil || line.State != Undone || line.Made != 0 {
			t.Errorf("after second undo: message proposal = %+v, want state undone", line)
		}
		reverse(t, h, undoReceipt.EntryID)
		if line := h.message(t, "c-q", "q-a").Proposal; line == nil || line.State != Approved || line.Made != 1 {
			t.Errorf("after reversing undo entry: message proposal = %+v, want state approved", line)
		}
	})

	t.Run("reapprove_and_decline_after_undo", func(t *testing.T) {
		h := household(t)
		got := h.propose(t, "q", Totals, call("add_task", `{"title":"Call bank"}`))
		first := must(h.Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: []string{got.Changes[0].ID}, Stamp: got.Stamp}))(t)
		reverse(t, h, first.EntryID)
		undone := must(h.Proposal(t.Context(), got.ID))(t)
		if undone.State != Undone || undone.Made != 0 {
			t.Fatalf("after undo: proposal = %+v", undone)
		}
		// Re-approving creates a newer active approval entry, so the proposal shows approved again.
		h.Clock.Set(h.Clock.Now().Add(time.Minute))
		second := must(h.Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: []string{got.Changes[0].ID}, Stamp: undone.Stamp}))(t)
		if line := h.message(t, "c-q", "q-a").Proposal; line == nil || line.State != Approved || line.Made != 1 {
			t.Errorf("after re-approve: message proposal = %+v, want state approved and made 1", line)
		}
		// Undoing the re-approval shows undone, and declining after that takes precedence.
		reverse(t, h, second.EntryID)
		if line := h.message(t, "c-q", "q-a").Proposal; line == nil || line.State != Undone || line.Made != 0 {
			t.Errorf("after second undo: message proposal = %+v, want state undone and made 0", line)
		}
		must(h.Decline(t.Context(), got.ID))(t)
		if line := h.message(t, "c-q", "q-a").Proposal; line == nil || line.State != Declined || line.Made != 0 {
			t.Errorf("after decline: message proposal = %+v, want state declined and made 0", line)
		}
	})

	t.Run("legacy_approval_value_not_reverted", func(t *testing.T) {
		h := household(t)
		got := h.propose(t, "q", Totals, call("add_task", `{"title":"Legacy task"}`))
		task := domain.Task{ID: "t-legacy", Title: "Legacy task", Status: domain.StatusOpen}
		stored := must(kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (domain.AIProposal, error) {
			return requireProposal(r, got.ID)
		}))(t)
		stored.Decided = string(Approved)
		stored.Changes[0].Made = true
		propRaw, err := json.Marshal(stored)
		if err != nil {
			t.Fatal(err)
		}
		kerneltest.Seed(t, h.Fixture, kernel.Tasks, task)
		h.Store.Write(t, "appkv", keyProposal+stored.ID, string(propRaw))
		taskRaw := json.RawMessage(h.Store.Dump()[kernel.Tasks.Table()][task.ID])
		entry := auditlog.Entry{
			ID:         "legacy-approve-only-task",
			At:         h.Clock.Now().Add(-time.Minute),
			Actor:      "user",
			Action:     "added",
			EntityType: "task",
			EntityID:   task.ID,
			Summary:    task.Title,
			Command:    "assistant.approve",
			Needs:      "records",
			MemberID:   h.Identity.Actor().MemberID,
			Cause:      string(kernel.CauseAssistant),
			CauseID:    got.ID,
			Changes:    kernel.Describe([]kernel.Change{{Table: kernel.Tasks.Table(), ID: task.ID, After: taskRaw}}),
		}
		kerneltest.Seed(t, h.Fixture, kernel.History, entry)

		reverse(t, h, entry.ID)
		before := h.Store.Dump()
		if len(kerneltest.All(t, h.Fixture, kernel.Tasks)) != 0 {
			t.Fatal("legacy task was not reverted")
		}
		if line := h.message(t, "c-q", "q-a").Proposal; line == nil || line.State != Undone || line.Made != 0 {
			t.Errorf("legacy undone: message proposal = %+v, want state undone and made 0", line)
		}
		prop := must(h.Proposal(t.Context(), got.ID))(t)
		if prop.State != Undone || prop.Made != 0 || prop.Changes[0].Made {
			t.Errorf("legacy undone: proposal = %+v, want state undone and made 0", prop)
		}
		if gotStore := h.Store.Dump(); strings.Compare(toJSON(t, gotStore), toJSON(t, before)) != 0 {
			t.Error("reading undone legacy proposal mutated the store")
		}
		if _, err := h.Approve(t.Context(), Approval{ProposalID: got.ID, ChangeIDs: []string{got.Changes[0].ID}, Stamp: prop.Stamp}); !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("Approve legacy undone = %v, want ErrConflict", err)
		}
		if _, err := h.Decline(t.Context(), got.ID); !errors.Is(err, kernel.ErrConflict) {
			t.Errorf("Decline legacy undone = %v, want ErrConflict", err)
		}

		reverse(t, h, entry.ID)
		if line := h.message(t, "c-q", "q-a").Proposal; line == nil || line.State != Approved || line.Made != 1 {
			t.Errorf("legacy redone: message proposal = %+v, want state approved and made 1", line)
		}
		if prop := must(h.Proposal(t.Context(), got.ID))(t); prop.State != Approved || prop.Made != 1 || !prop.Changes[0].Made {
			t.Errorf("legacy redone: proposal = %+v, want state approved and made 1", prop)
		}
	})
}

func toJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestObstacleHandlesEmptyCategoryTransactionIDs(t *testing.T) {
	h := household(t)
	b := must(kernel.Query(t.Context(), h.Kernel, func(r kernel.Reader) (*books, error) {
		return readBooks(r, h.Clock.Now())
	}))(t)
	prob, err := b.obstacle(domain.AIChange{Says: storedFact(Fact{Kind: ChangeCategory})})
	if err != nil || prob == nil || prob.Code != ProblemGone {
		t.Errorf("obstacle = (%+v, %v), want %s", prob, err, ProblemGone)
	}
}

// Moving money into an account in another currency says what arrives there. Without an exchange rate it is
// not proposed, and a rate that changed since overtakes the proposal.
func TestATransferBetweenCurrenciesSaysWhatArrives(t *testing.T) {
	h := household(t)
	kerneltest.Seed(t, h.Fixture, kernel.Accounts, account("eur", "Zz euros", domain.TypeSavings, money.New(100000, "EUR")), account("chf", "Zz francs", domain.TypeSavings, money.New(100000, "CHF")))
	got := h.propose(t, "q", Detail,
		// The accounts are in the order of their ids: chf, chk, eur, then the savings and the card.
		call("move_money", `{"from":"a2","to":"a3","amount":"50.00","day":"2026-03-18"}`),
		call("move_money", `{"from":"a2","to":"a1","amount":"50.00","day":"2026-03-18"}`), // no rate
		call("move_money", `{"from":"a1","to":"a2","amount":"50.00","day":"2026-03-18"}`), // nor back
		call("move_money", `{"from":"a2","to":"a4","amount":"50.00","day":"2026-03-18"}`))
	if len(got.Changes) != 2 {
		t.Fatalf("%+v", got.Changes)
	}
	if says := got.Changes[0].Says; says.Other != "Zz euros" || says.Amount != usd(5000) || says.Than != money.New(4000, "EUR") || got.Changes[0].Problem != nil {
		t.Errorf("into euros: %+v", got.Changes[0])
	}
	if says := got.Changes[1].Says; says.Other != "Rainy day 12345678" || !says.Than.IsZero() || got.Changes[1].Problem != nil {
		t.Errorf("in one currency: %+v", got.Changes[1])
	}
	h.set(t, func(s *settings.Settings) { s.FXRates = currency.Quotes(map[string]float64{"EUR": 2}) })
	now := must(h.Proposal(t.Context(), got.ID))(t)
	if p := now.Changes[0].Problem; p == nil || p.Code != ProblemChanged || now.Changes[1].Problem != nil {
		t.Errorf("after another rate: %+v", now.Changes)
	}
}

// Transactions refuses a category for the other direction, and with it everything that was ticked beside
// it. Such a change is not proposed.
func TestACategoryForTheOtherDirectionIsNotProposed(t *testing.T) {
	h := household(t)
	h.do(t, func(tx *kernel.Tx) error {
		return errors.Join(kernel.Put(tx, kernel.Transactions, pay("spent", day(3, 18), "Baker", "", -700)),
			kernel.Put(tx, kernel.Transactions, pay("came", day(3, 17), "Aunt", "", 900)))
	})
	got := h.propose(t, "q", Detail,
		call("set_category", `{"payment":"p1","category":"Salary"}`), call("set_category", `{"payment":"p1","category":"Fun"}`),
		call("set_category", `{"payment":"p2","category":"Fun"}`), call("set_category", `{"payment":"p2","category":"Salary"}`))
	var says []string
	for _, change := range got.Changes {
		says = append(says, change.Says.Name+": "+change.Says.Other)
	}
	if want := []string{"Baker: Fun", "Aunt: Salary"}; !slices.Equal(says, want) {
		t.Errorf("%q, want %q", says, want)
	}
	h.do(t, func(tx *kernel.Tx) error { // The payment turns out to be money that came in.
		return kernel.Put(tx, kernel.Transactions, pay("came", day(3, 17), "Aunt", "", -900))
	})
	if p := must(h.Proposal(t.Context(), got.ID))(t).Changes[1].Problem; p == nil || p.Code != ProblemChanged {
		t.Errorf("%+v", p)
	}
}
