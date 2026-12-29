// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package transactions_test

import (
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/i18n"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/design"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/transactions"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func seedMonthlyBill(t *testing.T) *webuitest.App {
	t.Helper()
	app := household(t)
	feb := march(11).AddDate(0, -1, 0)
	kerneltest.Seed(t, app.Fixture, kernel.Recurring, domain.Recurring{
		ID: "rec-car", Label: "Car payment", Amount: money.New(-40000, "USD"),
		Cadence: domain.CadenceMonthly, NextDue: march(20), AccountID: "checking", CategoryID: "food",
	})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tx-feb", AccountID: "checking", CategoryID: "food", Date: feb, Payee: "Auto Feb", Desc: "Auto Feb", Amount: money.New(-40000, "USD")},
		domain.Transaction{ID: "tx-mar", AccountID: "checking", CategoryID: "food", Date: march(11), Payee: "Auto Mar", Desc: "Auto Mar", Amount: money.New(-40000, "USD")},
	)
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks,
		domain.BillLink("rec-car", feb, "tx-feb", feb),
		domain.BillLink("rec-car", march(11), "tx-mar", march(11)),
	)
	return app
}

func TestBillThisMonthArrowsStepHeadingAndListTogether(t *testing.T) {
	app := seedMonthlyBill(t)
	s := real(t, app, "/transactions?bill=rec-car&months=this")
	s.WaitFor("march payment", has(s, "Auto Mar"))

	// Previous month must move heading, answer, and list to February, and hide the "Time: This month" chip.
	s.User.Click(s.Find("button", "Previous month"))
	s.WaitFor("february payment", func() bool {
		return has(s, "February 2026", "Auto Feb")() && !strings.Contains(s.Text(), "Auto Mar")
	})
	if got := s.Router().PeekQuery("month"); got != "2026-02" {
		t.Errorf("month query after Previous month = %q, want 2026-02", got)
	}
	if got := s.Router().PeekQuery("months"); got != "this" {
		t.Errorf("months query after Previous month = %q, want this", got)
	}
	if strings.Contains(s.Text(), "Time: This month") {
		t.Errorf("February view still shows contradicting chip 'Time: This month': %.500s", s.Text())
	}

	// Next month returns to March and keeps months=this so a bill stays on this month instead of all dates.
	s.User.Click(s.Find("button", "Next month"))
	s.WaitFor("back to march", func() bool {
		return has(s, "March 2026", "Auto Mar")() && !strings.Contains(s.Text(), "Auto Feb")
	})
	if got := s.Router().PeekQuery("month"); got != "" {
		t.Errorf("month query after returning to March = %q, want empty", got)
	}
	if got := s.Router().PeekQuery("months"); got != "this" {
		t.Errorf("months query after returning to March = %q, want this", got)
	}

	// Next month into April shows April with neither Feb nor Mar.
	s.User.Click(s.Find("button", "Next month"))
	s.WaitFor("april", func() bool {
		return has(s, "April 2026")() && !strings.Contains(s.Text(), "Auto Mar") && !strings.Contains(s.Text(), "Auto Feb")
	})
	if got := s.Router().PeekQuery("month"); got != "2026-04" {
		t.Errorf("month query in April = %q, want 2026-04", got)
	}
}

func TestPickingTimeClearsExplicitMonthAndYear(t *testing.T) {
	app := seedMonthlyBill(t)

	// Starting on February for a bill and picking "This month" clears month= and shows March.
	s := real(t, app, "/transactions?bill=rec-car&month=2026-02&open=filters")
	s.WaitFor("february in drawer", has(s, "Auto Feb", "Show 1 transaction"))
	s.Field("Time").Change("this")
	s.WaitFor("march after picking This month", func() bool {
		return s.Router().PeekQuery("month") == "" && s.Router().PeekQuery("months") == "this" && has(s, "Auto Mar")()
	})
	if strings.Contains(s.Text(), "Auto Feb") {
		t.Errorf("still lists Auto Feb after picking This month")
	}

	// Picking "All dates" clears both month= and months=.
	s.Router().SetQuery("month", "2026-02")
	s.WaitFor("back to feb", has(s, "Auto Feb"))
	s.Field("Time").Change("all")
	s.WaitFor("all dates", func() bool {
		return s.Router().PeekQuery("month") == "" && s.Router().PeekQuery("months") == "" && has(s, "Show 2 transactions")()
	})

	// Starting on year=2025 for a bill and picking "This month" clears year= and shows March.
	s.Router().SetQuery("year", "2025")
	s.WaitFor("year 2025", has(s, "2025"))
	s.Field("Time").Change("this")
	s.WaitFor("march after clearing year", func() bool {
		return s.Router().PeekQuery("year") == "" && s.Router().PeekQuery("months") == "this" && has(s, "Auto Mar")()
	})
}

func TestRemovingBillChipDropsStrayThisMonth(t *testing.T) {
	app := seedMonthlyBill(t)
	s := real(t, app, "/transactions?bill=rec-car&months=this")
	s.WaitFor("march payment", has(s, "Auto Mar"))
	s.User.Click(s.Find("button", "Remove Bill: Car payment"))
	s.WaitFor("stray months=this removed", func() bool {
		return s.Router().PeekQuery("bill") == "" && s.Router().PeekQuery("months") == ""
	})
	if strings.Contains(s.Text(), "Time: This month") {
		t.Errorf("chip 'Time: This month' remained after removing bill: %.500s", s.Text())
	}
}

func TestDirectThisMonthWithExplicitMonthMatchesEverywhere(t *testing.T) {
	app := seedMonthlyBill(t)
	// Add an unrelated February entry so February has a clear spending sentence.
	feb := march(11).AddDate(0, -1, 0)
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tx-feb-coffee", AccountID: "checking", CategoryID: "food", Date: feb, Payee: "Feb Bakery", Desc: "Feb Bakery", Amount: money.New(-1500, "USD")},
	)
	s := real(t, app, "/transactions?months=this&month=2026-02")
	s.WaitFor("february everywhere", func() bool {
		return has(s, "February 2026", "Feb Bakery")() && s.Router().PeekQuery("months") == ""
	})
	if strings.Contains(s.Text(), "So far in March") || strings.Contains(s.Text(), "Auto Mar") {
		t.Errorf("conflicting March text shown for month=2026-02: %.600s", s.Text())
	}
}

func TestEventAndImportThisMonthStepArrows(t *testing.T) {
	app := household(t)
	feb := march(11).AddDate(0, -1, 0)
	kerneltest.Seed(t, app.Fixture, kernel.Documents, domain.Document{ID: "imp-1", Filename: "march.csv"})
	kerneltest.Seed(t, app.Fixture, kernel.Events, domain.Event{ID: "trip", Name: "Spring trip", Start: feb, End: march(20)})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tx-ev-feb", AccountID: "checking", CategoryID: "food", Date: feb, Payee: "Event Feb", Desc: "Event Feb", Amount: money.New(-5000, "USD"), SourceDocID: "imp-1"},
		domain.Transaction{ID: "tx-ev-mar", AccountID: "checking", CategoryID: "food", Date: march(11), Payee: "Event Mar", Desc: "Event Mar", Amount: money.New(-6000, "USD"), SourceDocID: "imp-1"},
	)
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks,
		domain.EventLink("trip", "tx-ev-feb", feb),
		domain.EventLink("trip", "tx-ev-mar", march(11)),
	)
	for _, tc := range []struct {
		name string
		path string
	}{
		{"event", "/transactions?event=trip&months=this"},
		{"import", "/transactions?document=imp-1&months=this"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := real(t, app, tc.path)
			s.WaitFor("march", has(s, "Event Mar"))
			s.User.Click(s.Find("button", "Previous month"))
			s.WaitFor("february", func() bool {
				return has(s, "February 2026", "Event Feb")() && !strings.Contains(s.Text(), "Event Mar")
			})
			s.User.Click(s.Find("button", "Next month"))
			s.WaitFor("back to march", func() bool {
				return has(s, "March 2026", "Event Mar")() && !strings.Contains(s.Text(), "Event Feb")
			})
			// Confirm bare link (without months=this) still shows both months.
			bare := strings.TrimSuffix(tc.path, "&months=this")
			sBare := real(t, app, bare)
			sBare.WaitFor("all dates", has(sBare, "Event Feb", "Event Mar"))
		})
	}
	// Saved view with bill + months=this keeps months=this.
	api := transactions.New(app.Kernel)
	if _, err := api.SaveView(t.Context(), "sv-imp", "Import Mar", transactions.View{ImportID: "imp-1", Time: transactions.Time{Kind: transactions.ThisMonth}}); err != nil {
		t.Fatal(err)
	}
	sSaved := real(t, app, "/transactions?saved=sv-imp")
	sSaved.WaitFor("saved import this month", func() bool {
		return has(sSaved, "Event Mar")() && !strings.Contains(sSaved.Text(), "Event Feb") && sSaved.Router().PeekQuery("months") == "this"
	})
	_ = time.UTC
}

func TestStepArrowsIntoCurrentMonthKeepThisMonth(t *testing.T) {
	app := seedMonthlyBill(t)
	feb := march(11).AddDate(0, -1, 0)
	apr := march(11).AddDate(0, 1, 0)
	kerneltest.Seed(t, app.Fixture, kernel.Documents, domain.Document{ID: "imp-1", Filename: "march.csv"})
	kerneltest.Seed(t, app.Fixture, kernel.Events, domain.Event{ID: "trip", Name: "Spring trip", Start: feb, End: apr})
	kerneltest.Seed(t, app.Fixture, kernel.Transactions,
		domain.Transaction{ID: "tx-ev-feb", AccountID: "checking", CategoryID: "food", Date: feb, Payee: "Event Feb", Desc: "Event Feb", Amount: money.New(-5000, "USD"), SourceDocID: "imp-1"},
		domain.Transaction{ID: "tx-ev-mar", AccountID: "checking", CategoryID: "food", Date: march(11), Payee: "Event Mar", Desc: "Event Mar", Amount: money.New(-6000, "USD"), SourceDocID: "imp-1"},
		domain.Transaction{ID: "tx-ev-apr", AccountID: "checking", CategoryID: "food", Date: apr, Payee: "Event Apr", Desc: "Event Apr", Amount: money.New(-7000, "USD"), SourceDocID: "imp-1"},
		domain.Transaction{ID: "tx-wait-feb", AccountID: "checking", Date: feb, Payee: "Wait Feb", Desc: "Wait Feb", Amount: money.New(-1000, "USD")},
		domain.Transaction{ID: "tx-wait-mar", AccountID: "checking", Date: march(11), Payee: "Wait Mar", Desc: "Wait Mar", Amount: money.New(-1200, "USD")},
		domain.Transaction{ID: "tx-wait-apr", AccountID: "checking", Date: apr, Payee: "Wait Apr", Desc: "Wait Apr", Amount: money.New(-1400, "USD")},
	)
	kerneltest.Seed(t, app.Fixture, kernel.TxnLinks,
		domain.EventLink("trip", "tx-ev-feb", feb),
		domain.EventLink("trip", "tx-ev-mar", march(11)),
		domain.EventLink("trip", "tx-ev-apr", apr),
	)

	cases := []struct {
		name   string
		filter string
		feb    string
		mar    string
		apr    string
	}{
		{"bill", "bill=rec-car", "Auto Feb", "Auto Mar", "No transaction in April fits these filters"},
		{"event", "event=trip", "Event Feb", "Event Mar", "Event Apr"},
		{"import", "document=imp-1", "Event Feb", "Event Mar", "Event Apr"},
		{"review", "review=all", "Wait Feb", "Wait Mar", "Wait Apr"},
	}
	for _, tc := range cases {
		t.Run(tc.name+"_next_from_prev_month", func(t *testing.T) {
			s := real(t, app, "/transactions?month=2026-02&"+tc.filter)
			s.WaitFor("feb", has(s, "February 2026", tc.feb))
			s.User.Click(s.Find("button", "Next month"))
			s.WaitFor("march with months=this", func() bool {
				return s.Router().PeekQuery("months") == "this" && s.Router().PeekQuery("month") == "" && has(s, "March 2026", tc.mar)()
			})
			if strings.Contains(s.Text(), tc.feb) {
				t.Errorf("%s: still shows February row %q after stepping to March", tc.name, tc.feb)
			}
			s.Find("button", "Previous month")
		})
		t.Run(tc.name+"_prev_from_next_month", func(t *testing.T) {
			s := real(t, app, "/transactions?month=2026-04&"+tc.filter)
			s.WaitFor("apr", has(s, "April 2026", tc.apr))
			s.User.Click(s.Find("button", "Previous month"))
			s.WaitFor("march with months=this", func() bool {
				return s.Router().PeekQuery("months") == "this" && s.Router().PeekQuery("month") == "" && has(s, "March 2026", tc.mar)()
			})
			if strings.Contains(s.Text(), tc.feb) {
				t.Errorf("%s: still shows February row %q after stepping to March", tc.name, tc.feb)
			}
			s.Find("button", "Next month")
		})
		t.Run(tc.name+"_bare_stays_all_dates", func(t *testing.T) {
			s := real(t, app, "/transactions?"+tc.filter)
			s.WaitFor("all dates", has(s, tc.feb, tc.mar))
			if s.Router().PeekQuery("months") != "" {
				t.Errorf("%s: bare link got months=%q, want empty", tc.name, s.Router().PeekQuery("months"))
			}
		})
	}

	t.Run("bill_year_2025_next_keeps_this_month", func(t *testing.T) {
		s := real(t, app, "/transactions?bill=rec-car&year=2025")
		s.WaitFor("2025", has(s, "2025"))
		s.User.Click(s.Find("button", "Next year"))
		s.WaitFor("march with months=this", func() bool {
			return s.Router().PeekQuery("months") == "this" && s.Router().PeekQuery("year") == "" && has(s, "March 2026", "Auto Mar")()
		})
		if strings.Contains(s.Text(), "Auto Feb") {
			t.Errorf("still shows Auto Feb after stepping from year=2025 to current month")
		}
		s.Find("button", "Previous month")
	})

	t.Run("plain_next_from_prev_month_keeps_empty_query", func(t *testing.T) {
		s := real(t, app, "/transactions?month=2026-02")
		s.WaitFor("feb", has(s, "February 2026"))
		s.User.Click(s.Find("button", "Next month"))
		s.WaitFor("march without months", func() bool {
			return s.Router().PeekQuery("month") == "" && s.Router().PeekQuery("months") == "" && has(s, "March 2026")()
		})
		s.Find("button", "Previous month")
	})
}

func TestFilterDrawerShowsExplicitDateTime(t *testing.T) {
	app := seedMonthlyBill(t)
	selectOptions := func(s *webuitest.Screen) []string {
		var out []string
		for _, el := range s.QueryAll("#filter-months option") {
			out = append(out, el.Text())
		}
		return out
	}
	selectedLabel := func(s *webuitest.Screen) string {
		sel := s.Field("Time")
		val := sel.Value()
		for _, el := range s.QueryAll("#filter-months option") {
			if v, _ := el.Attr("value"); v == val {
				return el.Text()
			}
		}
		return ""
	}
	plain := func(s string) string { return strings.ReplaceAll(s, "\u00a0", " ") }

	// Explicit month, year, single day, and range in English.
	for _, tc := range []struct {
		name string
		path string
		want string
	}{
		{"month", "/transactions?month=2026-11&open=filters", "November 2026"},
		{"year", "/transactions?year=2025&open=filters", "2025"},
		{"day", "/transactions?from=2026-02-05&to=2026-02-05&open=filters", "Feb 5"},
		{"range", "/transactions?from=2026-01-01&to=2026-01-31&open=filters", "Jan 1 to Jan 31"},
	} {
		t.Run("en_"+tc.name, func(t *testing.T) {
			s := real(t, app, tc.path)
			s.WaitFor("explicit time option", func() bool {
				return plain(selectedLabel(s)) == tc.want
			})
			if n := len(selectOptions(s)); n != 5 {
				t.Errorf("Time options = %q (len %d), want 5", selectOptions(s), n)
			}
			// Choosing "This month" clears the explicit date and drops the extra entry.
			s.Field("Time").Change("")
			s.WaitFor("this month", func() bool {
				return s.Router().PeekQuery("month") == "" && s.Router().PeekQuery("year") == "" &&
					s.Router().PeekQuery("from") == "" && s.Router().PeekQuery("to") == "" &&
					len(selectOptions(s)) == 4 && selectedLabel(s) == "This month"
			})
		})
	}

	// Choosing "All dates" clears an explicit month on a plain view.
	t.Run("en_month_to_all", func(t *testing.T) {
		s := real(t, app, "/transactions?month=2026-11&open=filters")
		s.WaitFor("November 2026", func() bool { return plain(selectedLabel(s)) == "November 2026" })
		s.Field("Time").Change("all")
		s.WaitFor("all dates", func() bool {
			return s.Router().PeekQuery("month") == "" && s.Router().PeekQuery("months") == "all" &&
				len(selectOptions(s)) == 4 && selectedLabel(s) == "All dates"
		})
	})

	// Explicit month on a bill shows February 2026, not "All dates", and clears cleanly both ways.
	t.Run("en_bill_month", func(t *testing.T) {
		s := real(t, app, "/transactions?bill=rec-car&month=2026-02&open=filters")
		s.WaitFor("February 2026", func() bool { return plain(selectedLabel(s)) == "February 2026" })
		s.Field("Time").Change("all")
		s.WaitFor("bill all dates", func() bool {
			return s.Router().PeekQuery("month") == "" && s.Router().PeekQuery("months") == "" &&
				len(selectOptions(s)) == 4 && selectedLabel(s) == "All dates"
		})
		s.Router().SetQuery("month", "2026-02")
		s.WaitFor("February 2026 again", func() bool { return plain(selectedLabel(s)) == "February 2026" })
		s.Field("Time").Change("this")
		s.WaitFor("bill this month", func() bool {
			return s.Router().PeekQuery("month") == "" && s.Router().PeekQuery("months") == "this" &&
				len(selectOptions(s)) == 4 && selectedLabel(s) == "This month"
		})
	})

	// Without an explicit date there is no extra entry.
	for _, path := range []string{
		"/transactions?open=filters",
		"/transactions?months=3&open=filters",
		"/transactions?months=all&open=filters",
		"/transactions?bill=rec-car&months=this&open=filters",
	} {
		t.Run("no_extra_"+path, func(t *testing.T) {
			s := real(t, app, path)
			s.WaitFor("time select", func() bool { return len(selectOptions(s)) > 0 })
			if n := len(selectOptions(s)); n != 4 {
				t.Errorf("%s: Time options = %q (len %d), want 4", path, selectOptions(s), n)
			}
		})
	}

	// Spanish uses the app's existing date words.
	t.Run("es", func(t *testing.T) {
		before := design.Language()
		design.SetLanguage("es")
		defer design.SetLanguage(before)
		esCopy := design.JoinCopy(page.Copy, i18n.Catalog{Messages: map[string]string{
			"web.transactions.time":       "Periodo",
			"web.transactions.time.month": "Este mes",
			"web.transactions.time.all":   "Todas las fechas",
			"web.transactions.days":       "{from} a {to}",
		}})
		openEs := func(path string) *webuitest.Screen {
			return app.Open(t, "/transactions", path, page.Page(transactions.New(app.Kernel)), esCopy)
		}
		for _, tc := range []struct {
			path string
			want string
		}{
			{"/transactions?month=2026-11&open=filters", "Noviembre de 2026"},
			{"/transactions?year=2025&open=filters", "2025"},
			{"/transactions?from=2026-02-05&to=2026-02-05&open=filters", "5 feb"},
			{"/transactions?from=2026-01-01&to=2026-01-31&open=filters", "1 ene a 31 ene"},
		} {
			s := openEs(tc.path)
			s.WaitFor(tc.want, func() bool {
				val := s.Field("Periodo").Value()
				for _, el := range s.QueryAll("#filter-months option") {
					if v, _ := el.Attr("value"); v == val {
						return plain(el.Text()) == tc.want
					}
				}
				return false
			})
		}
	})
}
