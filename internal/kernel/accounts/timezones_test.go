// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

func mustZone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("load zone %s: %v", name, err)
	}
	return loc
}

// Household clock in another time zone than UTC/device, crossing midnight and year boundary.
func TestHouseholdTimeZoneAcrossYearChange(t *testing.T) {
	zones := []struct {
		name    string
		zone    string
		wantDay string
		nextDay string
	}{
		{"New York Dec 31 23:30 (already Jan 1 in UTC)", "America/New_York", "2026-12-31", "2027-01-01"},
		{"New York Jan 1 00:30", "America/New_York", "2027-01-01", "2027-01-02"},
		{"Kiritimati Jan 1 00:30 (still Dec 31 in UTC)", "Pacific/Kiritimati", "2027-01-01", "2027-01-02"},
		{"Pago Pago Dec 31 23:30 (already Jan 1 in UTC)", "Pacific/Pago_Pago", "2026-12-31", "2027-01-01"},
		{"Auckland Jan 1 00:15 (still Dec 31 in UTC)", "Pacific/Auckland", "2027-01-01", "2027-01-02"},
	}

	for _, tc := range zones {
		t.Run(tc.name, func(t *testing.T) {
			loc := mustZone(t, tc.zone)
			wantDay, _ := dateutil.ParseDate(tc.wantDay)
			var now time.Time
			if tc.wantDay == "2026-12-31" {
				now = time.Date(2026, 12, 31, 23, 30, 0, 0, loc)
			} else {
				now = time.Date(2027, 1, 1, 0, 30, 0, 0, loc)
			}
			f := kerneltest.New(t)
			f.Clock.Set(now)
			api := accounts.New(f.Kernel)
			ctx := t.Context()

			acctID := "acct-tz"
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
				ID: acctID, Name: "Zone Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
				Currency: "USD", OpeningBalance: money.New(500_00, "USD"), BalanceAsOf: now,
			})
			kerneltest.Seed(t, f, kernel.Transactions,
				domain.Transaction{
					ID: "tx-dec31", AccountID: acctID, Date: time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC),
					Amount: money.New(100_00, "USD"), Payee: "Year End Bonus",
				},
				domain.Transaction{
					ID: "tx-jan01", AccountID: acctID, Date: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
					Amount: money.New(200_00, "USD"), Payee: "New Year Gift",
				},
			)

			details, err := api.Details(ctx, acctID, 3)
			if err != nil {
				t.Fatalf("Details: %v", err)
			}
			wantBalance := int64(600_00)
			wantIn := int64(100_00)
			if tc.wantDay == "2027-01-01" {
				wantBalance = 800_00
				wantIn = 200_00
			}
			if details.Amount == nil || details.Amount.Amount != wantBalance {
				t.Fatalf("balance on %s (%s) = %v, want %d", tc.wantDay, tc.zone, details.Amount, wantBalance)
			}
			if details.In.Amount != wantIn {
				t.Fatalf("monthly In on %s (%s) = %d, want %d", tc.wantDay, tc.zone, details.In.Amount, wantIn)
			}
			if !details.Checked.Equal(wantDay) {
				t.Fatalf("Checked = %s, want %s", details.Checked.Format(time.DateOnly), tc.wantDay)
			}

			// Document attached at this hour must show household's local calendar day, not UTC's.
			if _, err := api.AttachDocument(ctx, accounts.DocumentDraft{
				AccountID: acctID, FileID: "doc-tz", Name: "stmt.pdf", MIME: "application/pdf",
				Data: []byte("%PDF-1.4\nhello"),
			}, accounts.RenewalTask{Title: func(s string) string { return s }}); err != nil {
				t.Fatalf("AttachDocument: %v", err)
			}
			docs, err := api.Documents(ctx, acctID)
			if err != nil || len(docs.Rows) != 1 {
				t.Fatalf("Documents: %+v, err=%v", docs, err)
			}
			if !docs.Rows[0].FiledOn.Equal(wantDay) {
				t.Fatalf("FiledOn = %s, want household day %s", docs.Rows[0].FiledOn.Format(time.DateOnly), tc.wantDay)
			}

			// Balance update for household's tomorrow must be refused as future; today must succeed.
			tomorrow, _ := dateutil.ParseDate(tc.nextDay)
			if _, err := api.SetBalance(ctx, acctID, accounts.BalanceUpdate{
				EntryID: "upd-future", Target: money.New(900_00, "USD"), Day: tomorrow,
			}); !errors.Is(err, kernel.ErrInvalid) {
				t.Fatalf("SetBalance for household tomorrow (%s) = %v, want ErrInvalid", tc.nextDay, err)
			}
			if _, err := api.SetBalance(ctx, acctID, accounts.BalanceUpdate{
				EntryID: "upd-today", Target: money.New(wantBalance+50_00, "USD"), Day: wantDay,
			}); err != nil {
				t.Fatalf("SetBalance for household today (%s): %v", tc.wantDay, err)
			}

			// Statement for household's tomorrow must be refused; today must succeed.
			if _, err := api.KeepStatement(ctx, acctID, accounts.Statement{
				Balance: new(money.New(wantBalance+50_00, "USD")), Day: tomorrow,
			}); !errors.Is(err, kernel.ErrInvalid) {
				t.Fatalf("KeepStatement for household tomorrow = %v, want ErrInvalid", err)
			}
			if _, err := api.KeepStatement(ctx, acctID, accounts.Statement{
				Balance: new(money.New(wantBalance+50_00, "USD")), Day: wantDay,
			}); err != nil {
				t.Fatalf("KeepStatement for household today: %v", err)
			}
		})
	}
}

// DST spring-forward (23h day, including midnight-DST Chile) and fall-back (25h day, repeated hour).
func TestDSTSpringForwardAndFallBack(t *testing.T) {
	ny := mustZone(t, "America/New_York")
	santiago := mustZone(t, "America/Santiago")
	madrid := mustZone(t, "Europe/Madrid")

	cases := []struct {
		name    string
		now     time.Time
		wantDay string
	}{
		{"NY spring forward before jump", time.Date(2026, 3, 8, 1, 45, 0, 0, ny), "2026-03-08"},
		{"NY spring forward after jump", time.Date(2026, 3, 8, 3, 15, 0, 0, ny), "2026-03-08"},
		{"NY fall back first 01:30 EDT", time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC).In(ny), "2026-11-01"},
		{"NY fall back second 01:30 EST", time.Date(2026, 11, 1, 6, 30, 0, 0, time.UTC).In(ny), "2026-11-01"},
		{"Madrid spring forward", time.Date(2026, 3, 29, 3, 10, 0, 0, madrid), "2026-03-29"},
		{"Madrid fall back repeated hour", time.Date(2026, 10, 25, 1, 30, 0, 0, time.UTC).In(madrid), "2026-10-25"},
		{"Santiago midnight DST jump", time.Date(2026, 9, 6, 1, 5, 0, 0, santiago), "2026-09-06"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := kerneltest.New(t)
			f.Clock.Set(tc.now)
			api := accounts.New(f.Kernel)
			ctx := t.Context()
			wantDay, _ := dateutil.ParseDate(tc.wantDay)

			acctID := "dst-acct"
			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
				ID: acctID, Name: "DST Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
				Currency: "USD", OpeningBalance: money.New(100_00, "USD"), BalanceAsOf: tc.now.AddDate(0, 0, -40),
			})
			if _, err := api.ConfirmBalances(ctx, acctID); err != nil {
				t.Fatalf("ConfirmBalances: %v", err)
			}
			details, err := api.Details(ctx, acctID, 3)
			if err != nil {
				t.Fatalf("Details: %v", err)
			}
			if !details.Checked.Equal(wantDay) {
				t.Fatalf("Checked = %s, want %s (now=%s)", details.Checked.Format(time.DateOnly), tc.wantDay, tc.now)
			}
			if details.Old {
				t.Fatalf("account still marked old right after ConfirmBalances at %s", tc.now)
			}
			nextBegins := dateutil.DayBegins(tc.now, 1)
			wantNext := wantDay.AddDate(0, 0, 1)
			if !dateutil.CalendarDayUTC(nextBegins).Equal(wantNext) {
				t.Fatalf("DayBegins(%s, 1) = %s (day %s), want day %s", tc.now, nextBegins, dateutil.CalendarDayUTC(nextBegins).Format(time.DateOnly), wantNext.Format(time.DateOnly))
			}
		})
	}
}

// Confirming a balance in a timezone west of UTC at the exact second of UTC midnight (e.g. 20:00:00 EDT
// = 00:00:00 UTC next day) must record today's local calendar day, not tomorrow.
func TestConfirmAtExactUTCMidnightWestOfUTCRecordsLocalDay(t *testing.T) {
	ny := mustZone(t, "America/New_York")
	now := time.Date(2026, 3, 18, 20, 0, 0, 0, ny) // 2026-03-19T00:00:00Z
	wantDay := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)

	f := kerneltest.New(t)
	f.Clock.Set(now)
	api := accounts.New(f.Kernel)
	ctx := t.Context()

	kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
		ID: "ny-chk", Name: "NY Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
		Currency: "USD", OpeningBalance: money.New(100_00, "USD"), BalanceAsOf: now.AddDate(0, 0, -5),
	})
	if _, err := api.ConfirmBalances(ctx, "ny-chk"); err != nil {
		t.Fatalf("ConfirmBalances: %v", err)
	}
	details, err := api.Details(ctx, "ny-chk", 3)
	if err != nil {
		t.Fatalf("Details: %v", err)
	}
	if !details.Checked.Equal(wantDay) {
		t.Fatalf("Checked = %s, want %s (now=%s)", details.Checked.Format(time.DateOnly), wantDay.Format(time.DateOnly), now)
	}
}
