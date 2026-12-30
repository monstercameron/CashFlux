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

// Five-city audit of RecordedDay (NY, LA, Madrid, Kolkata, Auckland): exact UTC midnight,
// late-evening confirmation followed by earlier/next-day SetBalance (KnownSince must not shift),
// month/year boundaries, imported records, cross-timezone sync, and restored old backups.
func TestFiveCitiesRecordedDayAcrossLifecycle(t *testing.T) {
	cities := []struct {
		name string
		zone string
	}{
		{"New York", "America/New_York"},
		{"Los Angeles", "America/Los_Angeles"},
		{"Madrid", "Europe/Madrid"},
		{"Kolkata", "Asia/Kolkata"},
		{"Auckland", "Pacific/Auckland"},
	}

	// 1. Exact UTC midnight + late evening confirmation followed by next-day and earlier-day SetBalance.
	for _, city := range cities {
		t.Run(city.name+" confirm then date-only update", func(t *testing.T) {
			loc := mustZone(t, city.zone)
			// 2026-03-19T00:00:00Z in local time (Mar 18 in NY/LA, Mar 19 in Madrid/Kolkata/Auckland).
			confirmAt := time.Date(2026, 3, 19, 0, 0, 0, 0, time.UTC).In(loc)
			confirmDay := dateutil.CalendarDayUTC(confirmAt)
			nextDay := confirmDay.AddDate(0, 0, 1)
			laterNow := time.Date(nextDay.Year(), nextDay.Month(), nextDay.Day()+2, 12, 0, 0, 0, loc)

			f := kerneltest.New(t)
			f.Clock.Set(confirmAt)
			api := accounts.New(f.Kernel)
			ctx := t.Context()

			kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
				ID: "chk", Name: "Checking", Type: domain.TypeChecking, Class: domain.ClassAsset,
				Currency: "USD", OpeningBalance: money.New(1_000_00, "USD"), BalanceAsOf: confirmAt,
			})
			// Confirm again two days later, then update balance for nextDay (which is AFTER confirmDay).
			f.Clock.Set(laterNow)
			if _, err := api.ConfirmBalances(ctx, "chk"); err != nil {
				t.Fatalf("ConfirmBalances: %v", err)
			}
			if _, err := api.SetBalance(ctx, "chk", accounts.BalanceUpdate{
				EntryID: "upd-next", Target: money.New(1_050_00, "USD"), Day: nextDay,
			}); err != nil {
				t.Fatalf("SetBalance(%s): %v", nextDay.Format(time.DateOnly), err)
			}
			stored, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (domain.Account, error) {
				return kernel.Require(r, kernel.Accounts, "chk")
			})
			if err != nil {
				t.Fatal(err)
			}
			gotFirst := dateutil.RecordedDay(stored.KnownFrom(), laterNow)
			if !gotFirst.Equal(confirmDay) {
				t.Fatalf("%s: KnownFrom moved to %s, want original %s (KnownSince=%v BalanceAsOf=%v)",
					city.name, gotFirst.Format(time.DateOnly), confirmDay.Format(time.DateOnly), stored.KnownSince, stored.BalanceAsOf)
			}
		})
	}

	// 2. Old backup (date-only Z timestamps and non-UTC offset timestamps) and cross-timezone sync:
	// a date-only record ("2026-01-31T00:00:00Z") must stay on 2026-01-31 in all 5 cities,
	// and a local moment synced from Auckland (2026-04-30 23:30 NZST) must stay on its local moment's day
	// when read in each city without mutating date-only transactions or month totals.
	auckland := mustZone(t, "Pacific/Auckland")
	ny := mustZone(t, "America/New_York")
	syncedConfirm := time.Date(2026, 4, 30, 23, 30, 0, 0, auckland) // 2026-04-30 11:30Z = 07:30 EDT in NY (still Apr 30)
	oldBackupDateOnly := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)

	for _, city := range cities {
		t.Run(city.name+" old backup and synced record", func(t *testing.T) {
			loc := mustZone(t, city.zone)
			now := time.Date(2026, 4, 30, 15, 0, 0, 0, loc)
			f := kerneltest.New(t)
			f.Clock.Set(now)
			api := accounts.New(f.Kernel)
			ctx := t.Context()

			kerneltest.Seed(t, f, kernel.Accounts,
				domain.Account{
					ID: "old-backup", Name: "Old Backup", Type: domain.TypeChecking, Class: domain.ClassAsset,
					Currency: "USD", OpeningBalance: money.New(500_00, "USD"), BalanceAsOf: oldBackupDateOnly,
				},
				domain.Account{
					ID: "synced", Name: "Synced", Type: domain.TypeChecking, Class: domain.ClassAsset,
					Currency: "USD", OpeningBalance: money.New(800_00, "USD"), BalanceAsOf: syncedConfirm,
				},
			)
			// Imported transaction dated on month-end 2026-04-30 (date-only UTC midnight).
			kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
				ID: "imp-1", AccountID: "old-backup", Date: time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC),
				Amount: money.New(25_00, "USD"), Payee: "Bank CSV",
			})
			dOld, err := api.Details(ctx, "old-backup", 3)
			if err != nil {
				t.Fatal(err)
			}
			if !dOld.Checked.Equal(oldBackupDateOnly) {
				t.Fatalf("%s: old backup date-only Checked=%s, want 2026-01-31", city.name, dOld.Checked.Format(time.DateOnly))
			}
			if dOld.Amount == nil || dOld.Amount.Amount != 525_00 || dOld.In.Amount != 25_00 {
				t.Fatalf("%s: imported month-end txn shifted: Amount=%v In=%v", city.name, dOld.Amount, dOld.In)
			}
			dSync, err := api.Details(ctx, "synced", 3)
			if err != nil {
				t.Fatal(err)
			}
			wantSyncDay := dateutil.CalendarDayUTC(syncedConfirm.In(loc))
			if !dSync.Checked.Equal(wantSyncDay) {
				t.Fatalf("%s: synced Checked=%s, want %s", city.name, dSync.Checked.Format(time.DateOnly), wantSyncDay.Format(time.DateOnly))
			}
		})
	}

	// 3. New York late-evening (22:00 EDT = 02:00Z next day) confirmation followed by next-day SetBalance.
	t.Run("New York 22:00 EDT confirm then next-day SetBalance", func(t *testing.T) {
		first := time.Date(2026, 3, 17, 22, 0, 0, 0, ny) // 2026-03-18T02:00:00Z, NY day Mar 17
		mar17 := time.Date(2026, 3, 17, 0, 0, 0, 0, time.UTC)
		mar18 := time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)
		mar20 := time.Date(2026, 3, 20, 12, 0, 0, 0, ny)

		f := kerneltest.New(t)
		f.Clock.Set(first)
		api := accounts.New(f.Kernel)
		ctx := t.Context()
		kerneltest.Seed(t, f, kernel.Accounts, domain.Account{
			ID: "ny-late", Name: "NY Late", Type: domain.TypeChecking, Class: domain.ClassAsset,
			Currency: "USD", OpeningBalance: money.New(1_000_00, "USD"), BalanceAsOf: first,
		})
		f.Clock.Set(mar20)
		if _, err := api.ConfirmBalances(ctx, "ny-late"); err != nil {
			t.Fatal(err)
		}
		if _, err := api.SetBalance(ctx, "ny-late", accounts.BalanceUpdate{
			EntryID: "upd-mar18", Target: money.New(1_100_00, "USD"), Day: mar18,
		}); err != nil {
			t.Fatal(err)
		}
		stored, err := kernel.Query(ctx, f.Kernel, func(r kernel.Reader) (domain.Account, error) {
			return kernel.Require(r, kernel.Accounts, "ny-late")
		})
		if err != nil {
			t.Fatal(err)
		}
		if got := dateutil.RecordedDay(stored.KnownFrom(), mar20); !got.Equal(mar17) {
			t.Fatalf("NY late evening KnownFrom moved to %s, want 2026-03-17 (KnownSince=%v BalanceAsOf=%v)",
				got.Format(time.DateOnly), stored.KnownSince, stored.BalanceAsOf)
		}
	})
}
