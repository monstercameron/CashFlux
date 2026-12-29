// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Regression test for R7-specialist-9-3: /transactions?bill=<id> shows the bill's payments,
// its removable filter chip, and the "About this bill" link back to /recurring?open=<id>.
func TestBillFilterShowsChipPaymentsAndAboutLink(t *testing.T) {
	app := household(t)
	oct12 := time.Date(2026, time.October, 12, 0, 0, 0, 0, time.UTC)

	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{
		ID: "rec-proptax-fall", Label: "Property tax (fall installment)", Amount: money.New(-150000, "USD"),
		Cadence: domain.CadenceYearly, NextDue: oct12, AccountID: "checking", CategoryID: "food",
	})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{
			ID: "tx-tax", AccountID: "checking", CategoryID: "food", Date: oct12,
			Payee: "County Tax Collector", Desc: "County Tax Collector", Amount: money.New(-150000, "USD"),
		},
		domain.Transaction{
			ID: "tx-other", AccountID: "checking", CategoryID: "food", Date: march(10),
			Payee: "Corner Coffee", Amount: money.New(-500, "USD"),
		},
	)
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks, domain.BillLink("rec-proptax-fall", oct12, "tx-tax", oct12))

	// Opening without months=all still defaults to all dates so October's payment appears.
	s := real(t, app, "/transactions?bill=rec-proptax-fall")
	s.WaitFor("bill payments and chip", has(s,
		"County Tax Collector",
		"Bill: Property tax (fall installment)",
		"About this bill",
	))
	if strings.Contains(s.Text(), "Corner Coffee") {
		t.Errorf("unrelated payment should not appear under bill=rec-proptax-fall")
	}
	if links := s.QueryAll(`a[href="/recurring?open=rec-proptax-fall"]`); len(links) != 1 {
		t.Fatalf("expected 1 link to /recurring?open=rec-proptax-fall, got %d", len(links))
	}

	// Opening the filter drawer includes the Bill filter with the bill option.
	s.User.Click(s.QueryAll(`#filters-open`)[0])
	s.WaitFor("bill filter in drawer", has(s, "Bill", "Property tax (fall installment)"))

	// Closing the drawer and removing the chip clears the bill filter so Corner Coffee appears.
	s.User.Click(s.Find("button", "Close"))
	s.User.Click(s.Find("button", "Remove Bill: Property tax (fall installment)"))
	s.WaitFor("filter cleared", has(s, "Corner Coffee"))
}

func TestTimeFilterWithBillShowsAllDatesAndCanPickThisMonth(t *testing.T) {
	app := household(t)
	oct12 := time.Date(2025, time.October, 12, 0, 0, 0, 0, time.UTC)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{
		ID: "rec-car", Label: "Car payment", Amount: money.New(-40000, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: march(20), AccountID: "checking", CategoryID: "food",
	})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tx-car-oct", AccountID: "checking", CategoryID: "food", Date: oct12, Payee: "Auto Finance Oct", Desc: "Auto Finance Oct", Amount: money.New(-40000, "USD")},
		domain.Transaction{ID: "tx-car-mar", AccountID: "checking", CategoryID: "food", Date: march(11), Payee: "Auto Finance Mar", Desc: "Auto Finance Mar", Amount: money.New(-40000, "USD")},
	)
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks,
		domain.BillLink("rec-car", oct12, "tx-car-oct", oct12),
		domain.BillLink("rec-car", march(11), "tx-car-mar", march(11)),
	)

	s := real(t, app, "/transactions?bill=rec-car&open=filters")
	s.WaitFor("bill payments loaded", has(s, "Auto Finance Oct", "Auto Finance Mar", "Show 2 transactions"))
	if got := s.Field("Time").Value(); got != "all" {
		t.Fatalf("Time filter value with bare bill = %q, want %q (All dates)", got, "all")
	}

	s.Field("Time").Change("this")
	s.WaitFor("narrowed to this month", has(s, "Show 1 transaction"))
	if q := s.Router().PeekQuery("months"); q != "this" {
		t.Fatalf("months query after picking This month = %q, want %q", q, "this")
	}
	s.User.Click(s.Find("button", "Show 1 transaction"))
	s.WaitFor("only March payment shown", func() bool {
		return has(s, "Auto Finance Mar")() && !strings.Contains(s.Text(), "Auto Finance Oct")
	})

	// Save the view with months=this, and another with no time (All dates).
	s.User.Click(s.QueryAll("#filters-open")[0])
	s.Press("button", "Save this view")
	s.Fill("Name", "Car this month")
	s.Press("button", "Save")
	s.WaitFor("view saved", has(s, "View saved"))

	// Switching Time back to All dates removes months= and shows both payments.
	s.Field("Time").Change("all")
	s.WaitFor("back to all dates", has(s, "Show 2 transactions"))
	if q := s.Router().PeekQuery("months"); q != "" {
		t.Fatalf("months query after picking All dates = %q, want empty", q)
	}
	s.Press("button", "Save this view")
	s.Fill("Name", "Car all dates")
	s.Press("button", "Save")
	s.WaitFor("all-dates view saved", has(s, "Car all dates"))

	// Reopening both saved views preserves their respective time scopes.
	s.Field("Saved views").Change("Car this month")
	s.WaitFor("saved view this month", has(s, "Show 1 transaction"))
	if q := s.Router().PeekQuery("months"); q != "this" {
		t.Fatalf("months after choosing 'Car this month' = %q, want %q", q, "this")
	}
	s.Field("Saved views").Change("Car all dates")
	s.WaitFor("saved view all dates", has(s, "Show 2 transactions"))

	// Opening a saved view with months=this directly by ?saved=<id> keeps months=this.
	views, err := transactions.New(app.Kernel).Page(t.Context(), transactions.View{})
	if err != nil {
		t.Fatal(err)
	}
	var thisID, allID string
	for _, v := range views.Views {
		switch v.Name {
		case "Car this month":
			thisID = v.ID
		case "Car all dates":
			allID = v.ID
		}
	}
	if thisID == "" || allID == "" {
		t.Fatalf("missing saved views: %+v", views.Views)
	}
	sThis := real(t, app, "/transactions?saved="+thisID)
	sThis.WaitFor("saved this-month link", func() bool {
		return has(sThis, "Auto Finance Mar")() && !strings.Contains(sThis.Text(), "Auto Finance Oct")
	})
	sAll := real(t, app, "/transactions?saved="+allID)
	sAll.WaitFor("saved all-dates link", has(sAll, "Auto Finance Mar", "Auto Finance Oct"))

	// Clearing removes both bill and months.
	s.Field("Saved views").Change("Car this month")
	s.WaitFor("narrowed again", has(s, "Show 1 transaction"))
	s.User.Click(s.Find("button", "Show 1 transaction"))
	s.User.Click(s.Find("button", "Clear filters"))
	s.WaitFor("cleared to bare /transactions", func() bool {
		return s.Router().PeekQuery("bill") == "" && s.Router().PeekQuery("months") == ""
	})

	// Bare /transactions defaults to this month with no months= parameter.
	s.User.Click(s.QueryAll("#filters-open")[0])
	s.WaitFor("bare Time filter", func() bool { return s.Field("Time").Value() == "" })

	// Bare /transactions?event=<id> defaults to all dates and shows All dates in Time.
	kerneltest.Seed(t, app.Fixture, kernel.Events, domain.Event{ID: "trip", Name: "Trip", Start: oct12, End: march(11)})
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks,
		domain.EventLink("trip", "tx-car-oct", oct12),
		domain.EventLink("trip", "tx-car-mar", march(11)),
	)
	sEvent := real(t, app, "/transactions?event=trip&open=filters")
	sEvent.WaitFor("event all dates", has(sEvent, "Auto Finance Oct", "Auto Finance Mar", "Show 2 transactions"))
	if got := sEvent.Field("Time").Value(); got != "all" {
		t.Fatalf("Time filter value with bare event = %q, want %q", got, "all")
	}
	sEvent.Field("Time").Change("this")
	sEvent.WaitFor("event narrowed to this month", has(sEvent, "Show 1 transaction"))
	if q := sEvent.Router().PeekQuery("months"); q != "this" {
		t.Fatalf("event months after picking This month = %q, want %q", q, "this")
	}
}
