// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package allocate_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/GoWebFrameWerks/testkit"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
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
	s.WaitFor("what comes first", has(s, "Your next money does most on Blue Card, which costs you 22% a year."))
	s.WaitFor("the picture of what can be spared", has(s, "If you shared out the $"))
	if has(s, question)() {
		t.Error("the debt comes first, whatever the answers are, and the page still speaks of a question")
	}
	s.Fill("How much?", "600")
	s.WaitFor("the picture of the amount", has(s, "All of $600 finds a place"))
	s.Press("button", "Check and share out")
	s.WaitFor("what a person has to do", has(s, "You transfer it from Checking"))
	s.WaitFor("what happens at once", has(s, "Set aside in Checking"))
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

func TestThePictureOpensAPlace(t *testing.T) {
	app := webuitest.New(t)
	s := open(t, app, newFake(app), "/allocate?amount=500.00")
	s.WaitFor("the message of the picture", has(s, "All of $500 finds a place"))
	s.WaitFor("the places that get less", has(s, "2 more places"))
	var steps []string
	for _, step := range s.QueryAll(`[data-showpiece="split"] li`) {
		steps = append(steps, step.Text())
	}
	if len(steps) != 8 || !strings.HasPrefix(steps[0], "You share out") || !strings.HasPrefix(steps[7], "Stays where it is") {
		t.Fatalf("the steps are %q", steps)
	}
	at := slices.IndexFunc(s.QueryAll(`[data-showpiece="split"] li button`), func(b *testkit.TestEl) bool { return strings.HasPrefix(b.Text(), "Sapphire Card") })
	if at < 0 {
		t.Fatal("the card is no button")
	}
	s.QueryAll(`[data-showpiece="split"] li button`)[at].Click()
	s.WaitFor("the place", has(s, "What decides: 60 of 100"))
}
