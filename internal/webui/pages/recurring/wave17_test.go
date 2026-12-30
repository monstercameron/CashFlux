// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package recurring_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/money"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/recurring"
)

func TestStoppedCancelUsesCancelItem(t *testing.T) {
	subA := item("sub-a", "Cloud Backup", -9_99, day(3, 20), func(r *domain.Recurring) { r.CategoryID = "subscriptions" })
	subB := item("sub-b", "Cloud Backup", -19_99, day(3, 25), func(r *domain.Recurring) { r.CategoryID = "subscriptions" })
	app := household(t, 2_380_00, subA, subB)
	api := dupFindingsAPI{
		API: recurring.New(app.Kernel),
		rev: recurring.Review{
			Count:   1,
			Stopped: []recurring.Stopped{{ItemID: "sub-a", Name: "Cloud Backup", Last: day(1, 20), Missed: 2}},
		},
	}

	s := app.Open(t, "/recurring", "/recurring?open=check", page.Page(api), page.Copy)
	s.WaitFor("stopped row", has(s, "Cloud Backup", "I cancelled this"))
	s.Press("button", "I cancelled this: Cloud Backup")
	s.WaitFor("cancelled toast", has(s, "marked as cancelled"))

	cancels := kerneltest.All(t, app.Fixture, kernel.Cancellations)
	if len(cancels) != 1 || cancels[0].ItemID != "sub-a" {
		t.Fatalf("expected item-scoped cancellation for sub-a only, got %+v", cancels)
	}
}

func TestStillChargingUncancelUsesItemID(t *testing.T) {
	subA := item("sub-a", "Cloud Backup", -9_99, day(4, 1), func(r *domain.Recurring) { r.CategoryID = "subscriptions" })
	subB := item("sub-b", "Cloud Backup", -19_99, day(4, 5), func(r *domain.Recurring) { r.CategoryID = "subscriptions" })
	app := household(t, 2_380_00, subA, subB)
	kerneltest.Seed(t, app.Fixture, kernel.Cancellations,
		domain.SubscriptionCancellation{ID: "cancelled:item:sub-a", ItemID: "sub-a", SubName: "Cloud Backup", CancelledOn: day(1, 10)},
		domain.SubscriptionCancellation{ID: "cancelled:item:sub-b", ItemID: "sub-b", SubName: "Cloud Backup", CancelledOn: day(1, 20)},
	)
	api := dupFindingsAPI{
		API: recurring.New(app.Kernel),
		rev: recurring.Review{
			Count: 1,
			Charging: []recurring.StillCharging{{
				ItemID: "sub-a", Name: "Cloud Backup", CancelledOn: day(1, 10), Count: 2, Total: kernel.Total{Amount: usd(19_98)}, Last: day(3, 10),
			}},
		},
	}

	s := app.Open(t, "/recurring", "/recurring?open=check", page.Page(api), page.Copy)
	s.WaitFor("still charging row", has(s, "Cloud Backup", "I still have it"))
	s.Press("button", "I still have it: Cloud Backup")
	s.WaitFor("uncancelled toast", has(s, "back on your list"))

	left := kerneltest.All(t, app.Fixture, kernel.Cancellations)
	if len(left) != 1 || left[0].ItemID != "sub-b" {
		t.Fatalf("expected only sub-b cancellation left, got %+v", left)
	}
}

func TestLegacyCancelCanBeUndoneFromItemDetails(t *testing.T) {
	subA := item("sub-a", "Cloud Backup", -9_99, day(4, 1), func(r *domain.Recurring) { r.CategoryID = "subscriptions" })
	subB := item("sub-b", "Cloud Backup", -19_99, day(4, 5), func(r *domain.Recurring) { r.CategoryID = "subscriptions" })
	app := household(t, 2_380_00, subA, subB)
	kerneltest.Seed(t, app.Fixture, kernel.Cancellations,
		domain.SubscriptionCancellation{ID: "legacy-cloud", SubName: "Cloud Backup", CancelledOn: day(2, 1)},
		domain.SubscriptionCancellation{ID: "cancelled:item:sub-b", ItemID: "sub-b", SubName: "Cloud Backup", CancelledOn: day(2, 15)},
	)

	s := open(t, app, "/recurring?open=sub-a")
	s.WaitFor("sub-a cancelled", has(s, "You cancelled it "))
	fromMenu(s, "I still have it")
	s.WaitFor("sub-a uncancelled", lacks(s, "You cancelled it "))

	left := kerneltest.All(t, app.Fixture, kernel.Cancellations)
	if len(left) != 1 || left[0].ItemID != "sub-b" {
		t.Fatalf("expected legacy cleared and sibling sub-b preserved, got %+v", left)
	}
}

func TestOpeningPrioritizesUnknownRateOverUnprovenShortfall(t *testing.T) {
	t.Run("unrated paycheck before projected shortfall", func(t *testing.T) {
		pay := item("jpy-pay", "Tokyo Pay", 0, day(3, 20), func(r *domain.Recurring) {
			r.Amount = money.New(500_000, "JPY")
			r.AccountID = ""
		})
		rent := item("rent", "Rent", -3_000_00, day(3, 25))
		app := household(t, 2_380_00, pay, rent)
		s := open(t, app, "/recurring")
		s.WaitFor("untilUnknown shown", has(s, "Covered until Friday, when Tokyo Pay (JPY) has no exchange rate."))
		if strings.Contains(s.Text(), "You will be ") {
			t.Fatalf("unproven shortfall after unrated paycheck was presented as certain: %s", s.Text())
		}
		if href, _ := s.Find("link", "Add exchange rate").Attr("href"); href != "/settings?view=currencies" {
			t.Fatalf("Add exchange rate href = %q, want /settings?view=currencies", href)
		}
	})

	t.Run("synthetic CaseRunsOut with Short on or after StopsOn prioritizes untilUnknown", func(t *testing.T) {
		app := household(t, 2_380_00, bills()...)
		api := syntheticOpeningAPI{
			API: recurring.New(app.Kernel),
			opening: recurring.Opening{
				Case:          recurring.CaseRunsOut,
				Until:         day(3, 22),
				Short:         recurring.Balance{Day: day(3, 25), Amount: usd(500_00)},
				StopsOn:       day(3, 22),
				StopsBill:     "Tokyo Pay",
				StopsCurrency: "JPY",
			},
		}
		s := app.Open(t, "/recurring", "/recurring", page.Page(api), page.Copy)
		s.WaitFor("untilUnknown shown", has(s, "Covered until Sunday, when Tokyo Pay (JPY) has no exchange rate."))
		if strings.Contains(s.Text(), "You will be ") {
			t.Fatalf("synthetic unproven shortfall was presented as certain: %s", s.Text())
		}
	})
}

type syntheticOpeningAPI struct {
	recurring.API
	opening recurring.Opening
}

func (a syntheticOpeningAPI) Page(ctx context.Context, view recurring.View) (recurring.Page, error) {
	p, err := a.API.Page(ctx, view)
	p.Opening = a.opening
	return p, err
}

func TestPriceRiseDrawerShowsChargesAndHonestReviewLink(t *testing.T) {
	app := household(t, 2_380_00, bills()...)

	t.Run("unlinked merchant-matched price rise uses search link and shows charge links", func(t *testing.T) {
		api := dupFindingsAPI{
			API: recurring.New(app.Kernel),
			rev: recurring.Review{
				Count: 1,
				Prices: []recurring.PriceRise{{
					ItemID: "netflix", Name: "Netflix", Old: usd(15_99), New: usd(17_99), Times: 2,
					Linked: false,
					Charges: []recurring.Seen{
						{TransactionID: "n1", Payee: "NETFLIX.COM", Day: day(2, 23), Amount: usd(-17_99)},
						{TransactionID: "n2", Payee: "NETFLIX.COM", Day: day(3, 23), Amount: usd(-17_99)},
					},
				}},
			},
		}
		p := app.Open(t, "/recurring", "/recurring?price=netflix", page.Page(api), page.Copy)
		p.WaitFor("charges shown", has(p, "Payments", "NETFLIX.COM", "Review payments"))
		if href, _ := p.Find("link", "Review payments").Attr("href"); href != "/transactions?search=Netflix&months=all" {
			t.Fatalf("Review payments href = %q, want /transactions?search=Netflix&months=all", href)
		}
		var chargeHrefs []string
		for _, el := range p.QueryAll("a") {
			if href, ok := el.Attr("href"); ok && strings.HasPrefix(href, "/transactions?open=") {
				chargeHrefs = append(chargeHrefs, href)
			}
		}
		slices.Sort(chargeHrefs)
		if !slices.Equal(chargeHrefs, []string{"/transactions?open=n1", "/transactions?open=n2"}) {
			t.Fatalf("charge links = %v, want [/transactions?open=n1 /transactions?open=n2]", chargeHrefs)
		}
	})

	t.Run("linked price rise uses bill link", func(t *testing.T) {
		api := dupFindingsAPI{
			API: recurring.New(app.Kernel),
			rev: recurring.Review{
				Count: 1,
				Prices: []recurring.PriceRise{{
					ItemID: "netflix", Name: "Netflix", Old: usd(15_99), New: usd(17_99), Times: 2,
					Linked: true,
					Charges: []recurring.Seen{
						{TransactionID: "n1", Payee: "Netflix", Day: day(2, 23), Amount: usd(-17_99)},
					},
				}},
			},
		}
		p := app.Open(t, "/recurring", "/recurring?price=netflix", page.Page(api), page.Copy)
		p.WaitFor("review link", has(p, "Review payments"))
		if href, _ := p.Find("link", "Review payments").Attr("href"); href != "/transactions?bill=netflix&months=all" {
			t.Fatalf("Review payments href = %q, want /transactions?bill=netflix&months=all", href)
		}
	})
}
