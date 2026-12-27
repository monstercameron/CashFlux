// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package allocate_test

import (
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernelread/fixstep"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// household has 2,000 dollars in checking and saves for a trip. With the card it owes 300 dollars at 22%.
func household(t *testing.T, withCard bool) (*webuitest.App, allocation.API) {
	t.Helper()
	app := webuitest.New(t)
	if _, err := app.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"})
	}}); err != nil {
		t.Fatal(err)
	}
	account := func(id, name string, kind domain.AccountType, class domain.AccountClass, cents int64) domain.Account {
		return domain.Account{ID: id, Name: name, Type: kind, Class: class, Currency: "USD", OpeningBalance: usd(cents), OwnerID: domain.GroupOwnerID,
			Scope: domain.ScopeShared, BalanceAsOf: kerneltest.Now}
	}
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, account("checking", "Checking", domain.TypeChecking, domain.ClassAsset, 2_000_00))
	if withCard {
		card := account("card", "Blue Card", domain.TypeCreditCard, domain.ClassLiability, -300_00)
		card.InterestRateAPR, card.LiabilitySign = domain.APR(22), domain.LiabilityNegativeOwed
		kerneltest.Seed(t, app.Fixture, kernel.Accounts, card)
	}
	kerneltest.Seed(t, app.Fixture, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared,
		TargetAmount: usd(900_00), CurrentAmount: usd(0)})
	return app, allocation.New(app.Kernel)
}

func earmarks(t *testing.T, app *webuitest.App) []domain.Earmark {
	t.Helper()
	all, err := kernel.Query(t.Context(), app.Kernel, func(r kernel.Reader) ([]domain.Earmark, error) { return kernel.List(r, kernel.Earmarks) })
	if err != nil {
		t.Fatal(err)
	}
	return all
}

const question = "One question in Fix my finances may still change this order."

func TestShareOutInTheKernel(t *testing.T) {
	app, api := household(t, true)
	if _, err := api.LeaveOut(t.Context(), "account:checking", true); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/allocate")
	s.WaitFor("all that is free", has(s, "You have $2,000 free, and Blue Card comes first."))
	if has(s, question)() {
		t.Error("the debt comes first, whatever the answers are, and the page still speaks of a question")
	}
	s.Fill("How much?", "600")
	s.WaitFor("the picture of the amount", has(s, "All of $600 finds a place"))
	s.WaitFor("what happens", has(s, "Money for goals is set aside at once. You make the transfers yourself"))
	s.Press("button", "Share out $600")
	s.WaitFor("the message", has(s, "Shared out $600"))
	s.WaitFor("the transfer on the list", has(s, "Still to transfer"))
	waits := earmarks(t, app)
	if len(waits) != 1 || waits[0].DestinationID != "card" || waits[0].FromID != "checking" || !waits[0].Amount.IsPositive() || waits[0].Amount.Amount > 300_00 {
		t.Fatalf("the transfers to make: %+v", waits)
	}
	trip, err := kernel.Query(t.Context(), app.Kernel, func(r kernel.Reader) ([]domain.Goal, error) { return kernel.List(r, kernel.Goals) })
	if err != nil || len(trip) != 1 || len(trip[0].Allocations) != 1 || trip[0].Allocations[0].Amount.Amount != 600_00-waits[0].Amount.Amount {
		t.Fatalf("the goal got %+v, %v", trip, err)
	}
	s.WaitFor("what is free after it", has(s, "You have $1,400 free"))
	s.Press("button", "Undo")
	s.WaitFor("the list to be empty", hasNot(s, "Still to transfer"))
	if waits = earmarks(t, app); len(waits) != 0 {
		t.Errorf("after Undo there still wait %+v", waits)
	}
}

// Without a dear debt the step is a question that nobody has answered.
func TestTheOpenQuestionHasItsLink(t *testing.T) {
	app, api := household(t, false)
	s := open(t, app, api, "/allocate")
	s.WaitFor("the question that is open", has(s, question))
	if href, _ := s.Find("link", "Answer it").Attr("href"); !strings.HasPrefix(href, "/plan?open=") {
		t.Errorf("the question is at %q", href)
	}
}

// What stays in the account has its own end, and no part is above what its place needs.
func TestThePictureNamesWhatStays(t *testing.T) {
	app, api := household(t, true)
	if _, err := api.LeaveOut(t.Context(), "account:checking", true); err != nil {
		t.Fatal(err)
	}
	s := open(t, app, api, "/allocate?amount=1500.00")
	s.WaitFor("the message", has(s, "$300 of $1,500 stays where it is"))
	s.WaitFor("the ends", func() bool { return len(parts(s)) >= 3 })
	all := strings.Join(parts(s), "\n")
	for _, end := range []string{"Blue Card $300.00", "Trip $900.00", "Stays where it is $300.00"} {
		if !strings.Contains(all, end) {
			t.Errorf("%q is not among\n%s", end, all)
		}
	}
}

func TestStayOnlyHidesShareButton(t *testing.T) {
	app := webuitest.New(t)
	if _, err := app.Do(t.Context(), kernel.Command{Name: "test.settings", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		if err := kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD"}); err != nil {
			return err
		}
		return kernel.SetValue(tx, kernel.Values, fixstep.AnswerKey(fixstep.Deductibles), string(fixstep.No))
	}}); err != nil {
		t.Fatal(err)
	}
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, domain.Account{
		ID: "checking", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
		Currency: "USD", OpeningBalance: usd(2_300_00), OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, BalanceAsOf: kerneltest.Now,
	})
	api := allocation.New(app.Kernel)
	s := open(t, app, api, "/allocate?amount=500.00")
	s.WaitFor("nothing to move notice", has(s, "Nothing to move. Keep it for your insurance deductible."))
	if has(s, "Share out $500")() {
		t.Errorf("Share out button should not appear when everything stays: %s", s.Text())
	}
	if href, _ := s.Find("link", "Add a savings goal").Attr("href"); href != "/goals?open=new" {
		t.Errorf("Add a savings goal href = %q, want /goals?open=new", href)
	}
}

func TestPlaceReasonNamesStepAndOpenQuestion(t *testing.T) {
	app, api := household(t, true)
	s := open(t, app, api, "/allocate?open=account:card")
	s.WaitFor("reason names debt step", has(s, "Fix my finances pays off expensive debt with spare money."))
	s.WaitFor("reason mentions open question", has(s, "The insurance deductibles question in Fix my finances is still open and could change this."))

	// After answering No to deductibles, Checking serves the deductibles step and names it.
	if _, err := app.Do(t.Context(), kernel.Command{Name: "test.answer", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.SetValue(tx, kernel.Values, fixstep.AnswerKey(fixstep.Deductibles), string(fixstep.No))
	}}); err != nil {
		t.Fatal(err)
	}
	s2 := open(t, app, api, "/allocate?open=account:checking")
	s2.WaitFor("reason names deductibles step", has(s2,
		"Fix my finances keeps spare money for your insurance deductibles first.",
	))
}
