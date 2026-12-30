// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package accounts_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

// texts are what the elements in the open drawer say.
func texts(s *webuitest.Screen, elements string) []string {
	var out []string
	for _, one := range s.QueryAll(elements) {
		if text := strings.TrimSpace(one.Text()); text != "" && text != "×" {
			out = append(out, text)
		}
	}
	return out
}

// An account has a heading for what there is, and none above nothing.
func TestAnAccountHasNoEmptyParts(t *testing.T) {
	app, api := household(t, checking(), savings())
	kerneltest.Seed(t, app.Fixture, kernel.Goals, domain.Goal{ID: "trip", Name: "Trip", TargetAmount: usd(500_00), CurrentAmount: usd(60_00),
		Allocations: []domain.GoalAllocation{{AccountID: "savings", Amount: usd(60_00)}}})
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{ID: "gym", Label: "Gym", AccountID: "savings", Amount: usd(-20_00), Cadence: domain.CadenceMonthly, NextDue: day(25)})
	filed := asset("filed", "Filed", domain.TypeSavings, 5_00)
	filed.DocRefs = []domain.AccountDocRef{{ArtifactID: "policy", Label: "Car policy", AttachedAt: noon(2)}}
	kerneltest.Seed(t, app.Fixture, kernel.Accounts, filed)
	parts := []string{"Coming up", "Balance over time", "Set aside", "Details", "Documents"}
	for id, want := range map[string][]string{"checking": {parts[1], parts[3]}, "savings": parts[:4], "filed": {parts[1], parts[3], parts[4]}} {
		s := open(t, app, api, "/accounts?open="+id)
		s.WaitFor("the account", has(s, "Details"))
		others := func(heading string) bool { return !slices.Contains(parts, heading) } // the picture has one of its own
		if got := slices.DeleteFunc(texts(s, `[role="dialog"] h3`), others); !slices.Equal(got, want) {
			t.Errorf("%s has %q, want %q", id, got, want)
		}
	}
}

// The details of an account are what somebody has filled in, and nothing else.
func TestTheDetailsNameOnlyWhatIsKnown(t *testing.T) {
	bare := card("bare", "Bare card", 0)
	bare.CreditLimit = usd(0)
	full := bare.WithRateAPR(19.5)
	full.ID, full.Name, full.CreditLimit, full.MinPayment = "full", "Full card", usd(5_000_00), usd(35_00)
	full.DueDayOfMonth, full.StatementDay, full.Lender, full.ExcludeFromNetWorth = 1, 1, "Harbor", true
	lost := checking()
	lost.ID, lost.OwnershipShares = "shared", map[string]int{"ana": 100, "ben": 0}
	app, api := household(t, checking(), bare, full, lost)
	for id, want := range map[string][]string{
		"checking": {"Kind", "Whose"},
		"bare":     {"Kind", "Whose"},
		"full":     {"Kind", "Whose", "Limit used", "Interest per year", "Minimum payment", "Payment day", "Statement day", "Lender", "Net worth"},
		"shared":   {"Kind", "Whose"},
	} {
		s := open(t, app, api, "/accounts?open="+id)
		s.WaitFor("the account", has(s, "Details"))
		if got := texts(s, `[role="dialog"] dt`); !slices.Equal(got, want) {
			t.Errorf("%s has %q, want %q", id, got, want)
		}
		if pays := has(s, "See how to pay it off")(); pays != (id == "bare" || id == "full") {
			t.Errorf("%s: how to pay it off is offered: %v", id, pays)
		}
		if id == "shared" && has(s, "Ben 0")() {
			t.Errorf("somebody without a share is named: %s", s.Text())
		}
	}
}

// Whoever has no account to move money from looks at the transactions instead. The alert offers them, so that the
// buttons below it do not do so again.
func TestAnOverdraftThatNoMoneyCanCover(t *testing.T) {
	overdrawn := checking()
	overdrawn.OpeningBalance = usd(-85_00)
	for alone, want := range map[bool]string{true: "Transactions", false: "Move money"} {
		list := []domain.Account{overdrawn}
		if !alone {
			list = append(list, savings())
		}
		app, api := household(t, list...)
		s := open(t, app, api, "/accounts?open=checking")
		s.WaitFor("the alert", has(s, "Balance over time"))
		offered := texts(s, `[role="dialog"] button, [role="dialog"] a`)
		if n := len(slices.DeleteFunc(slices.Clone(offered), func(name string) bool { return name != want })); n != 1 {
			t.Errorf("alone %v: %q is offered %d times: %q", alone, want, n, offered)
		}
	}
}

// Setting where new transactions start, and taking it back, each say what they did.
func TestTheAccountForNewTransactionsIsSetAndTakenBack(t *testing.T) {
	app, api := household(t, checking(), savings())
	kerneltest.Seed(t, app.Fixture, kernel.Members, domain.Member{ID: "member-owner", Name: "Sam"})
	s := open(t, app, api, "/accounts?open=checking")
	press := func() {
		t.Helper()
		inDrawer(s, "More")
		for _, entry := range s.QueryAll(`[role="menuitemcheckbox"]`) {
			if strings.Contains(entry.Text(), "Use for my new transactions") {
				s.User.Click(entry)
				return
			}
		}
		t.Fatalf("it is not offered: %s", s.Text())
	}
	press()
	s.WaitFor("that it is set", has(s, "Used for new transactions"))
	press()
	s.WaitFor("that it is taken back", has(s, "No longer used for new transactions"))
}

// What is special about an account stands on its line in the list.
func TestALineSaysWhatIsSpecial(t *testing.T) {
	left, over := savings(), card("over", "Paid over", -25_00)
	left.ExcludeFromNetWorth = true
	app, api := household(t, checking(), left, over)
	s := open(t, app, api, "/accounts?view=kind")
	s.WaitFor("the lines", has(s, "Paid over"))
	for _, line := range s.QueryAll("li") {
		for name, fact := range map[string]string{"Rainy Day Savings": "Not in the totals", "Paid over": "In your favor"} {
			if got, want := strings.Contains(line.Text(), fact), strings.HasPrefix(strings.TrimSpace(line.Text()), name); got != want {
				t.Errorf("%q says %q: %v", line.Text(), fact, got)
			}
		}
	}
}

// Entries that are left out of reports are named under the figures of the month, when there are any.
func TestEntriesThatTheMonthLeavesOut(t *testing.T) {
	app, api := household(t, checking())
	says := "1 entry is left out of reports and is not in this."
	for _, there := range []bool{false, true} {
		if there {
			kerneltest.Seed(t, app.Fixture, kernel.Transactions, domain.Transaction{ID: "gift", AccountID: "checking", Date: day(17), Amount: usd(-5_00), Desc: "Gift", ExcludeFromReports: true})
		}
		s := open(t, app, api, "/accounts?open=checking")
		s.WaitFor("the account", has(s, "Details"))
		if has(s, says)() != there || has(s, "left out of reports")() != there {
			t.Errorf("with one %v: %s", there, s.Text())
		}
	}
}

// The "Balance over time" chart for a debt uses debt ink and words ("you owe", "in your favor")
// on its mark, axis, readout, and table instead of a raw minus when the card crosses into credit.
func TestDebtBalanceOverTimeChartSaysWordsNotMinus(t *testing.T) {
	c := card("card", "Sapphire Card", 400_00)
	app, api := household(t, checking(), c)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "buy", AccountID: "card", Date: day(1), Amount: usd(-100_00), Desc: "Buy"},
		domain.Transaction{ID: "pay", AccountID: "card", Date: day(8), Amount: usd(500_00), Desc: "Pay"},
		domain.Transaction{ID: "refund", AccountID: "card", Date: day(15), Amount: usd(200_00), Desc: "Refund"},
	)
	s := open(t, app, api, "/accounts?open=card")
	s.WaitFor("the chart", has(s, "Balance over time"))
	s.WaitFor("mark in your favor", has(s, "Mar 18, $200 in your favor"))
	if len(s.QueryAll(`[role="dialog"] [data-plot][data-ink="3"]`)) != 1 {
		t.Error("debt Balance over time chart is not using OwedInk (data-ink=3)")
	}
	slider := s.QueryAll(`[role="dialog"] [role="slider"]`)
	if len(slider) == 0 {
		t.Fatal("missing chart slider")
	}
	if got, _ := slider[0].Attr("aria-valuetext"); !strings.Contains(got, "$200.00 in your favor") || strings.Contains(got, "−") {
		t.Errorf("slider at rest aria-valuetext = %q, want '$200.00 in your favor' without minus", got)
	}
	slider[0].KeyDown("Home")
	s.Flush()
	if got, _ := slider[0].Attr("aria-valuetext"); !strings.Contains(got, "you owe $500.00") || strings.Contains(got, "−") {
		t.Errorf("slider at Home aria-valuetext = %q, want 'you owe $500.00' without minus", got)
	}
	if dialog := s.QueryAll(`[role="dialog"]`)[0].Text(); strings.Contains(dialog, "−") {
		t.Errorf("debt drawer chart still contains minus sign: %s", dialog)
	}
}

// On the scale of a debt chart, owed amounts are bare figures; "you owe" stays on the mark and
// slider, and "in your favor" stays on negative rules below zero.
func TestDebtChartScaleUsesBareAmountsForOwed(t *testing.T) {
	c := card("card", "Rewards Card", 12000_00)
	app, api := household(t, checking(), c)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "buy", AccountID: "card", Date: day(1), Amount: usd(-1500_00), Desc: "Flight"},
		domain.Transaction{ID: "pay", AccountID: "card", Date: day(8), Amount: usd(3000_00), Desc: "Payment"},
	)
	s := open(t, app, api, "/accounts?open=card")
	s.WaitFor("the chart", has(s, "Balance over time"))
	s.WaitFor("the last point", has(s, "you owe $10,500"))
	rules := s.QueryAll(`[role="dialog"] [data-plot] span[data-said]`)
	if len(rules) == 0 {
		t.Fatal("missing chart scale amounts")
	}
	var seenBare bool
	for _, rule := range rules {
		text := strings.TrimSpace(rule.Text())
		if strings.Contains(text, "you owe") {
			t.Errorf("scale amount %q repeats 'you owe'", text)
		}
		if strings.Contains(text, "$") {
			seenBare = true
		}
	}
	if !seenBare {
		t.Error("expected at least one bare dollar amount on the scale")
	}
	slider := s.QueryAll(`[role="dialog"] [role="slider"]`)
	if len(slider) == 0 {
		t.Fatal("missing chart slider")
	}
	if got, _ := slider[0].Attr("aria-valuetext"); !strings.Contains(got, "you owe $10,500.00") {
		t.Errorf("slider aria-valuetext = %q, want 'you owe $10,500.00'", got)
	}
	t.Run("below zero keeps in your favor", func(t *testing.T) {
		over := card("over", "Overpaid Card", 1000_00)
		app2, api2 := household(t, checking(), over)
		kerneltest.Seed(t, app2.Fixture, kernel.Transactions,
			domain.Transaction{ID: "pay", AccountID: "over", Date: day(1), Amount: usd(6000_00), Desc: "Pay"},
		)
		s2 := open(t, app2, api2, "/accounts?open=over")
		s2.WaitFor("the chart", has(s2, "Balance over time"))
		s2.WaitFor("mark in your favor", has(s2, "$5,000 in your favor"))
		var sawFavor bool
		for _, rule := range s2.QueryAll(`[role="dialog"] [data-plot] span[data-said]`) {
			text := strings.TrimSpace(rule.Text())
			if strings.Contains(text, "you owe") {
				t.Errorf("scale amount %q repeats 'you owe'", text)
			}
			if strings.Contains(text, "in your favor") {
				sawFavor = true
			}
		}
		if !sawFavor {
			t.Error("expected a negative scale amount to keep 'in your favor'")
		}
	})
}
