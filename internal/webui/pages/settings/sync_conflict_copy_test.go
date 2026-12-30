// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package settings_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/GoWebFrameWerks/h"
	"github.com/monstercameron/GoWebFrameWerks/i18n"
	"github.com/monstercameron/GoWebFrameWerks/router"
	"github.com/monstercameron/GoWebFrameWerks/web/observers"
	"github.com/monstercameron/GoWebFrameWidgets/ds"

	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/webui/language"
	page "github.com/monstercameron/CashFlux/internal/webui/pages/settings"
	"github.com/monstercameron/CashFlux/internal/webui/webuitest"
)

func TestConflictDrawerPreviewDropsExpandAndNewOnOtherDevice(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)

	t.Run("shows first three dropped commands and expands the rest plus New on the other device", func(t *testing.T) {
		s, _ := open(t, "/settings?view=cloud", func(f *fake) {
			f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncConflict})
			f.conflict = &settings.Conflict{
				ID: "c-preview",
				Differences: []settings.Difference{
					{Record: "transaction", Name: "Fresh Bakery", NewThere: true},
					{Record: "transaction", Name: "Local Coffee", NewHere: true},
				},
				CombineDrops: []settings.DroppedChange{
					{Kind: "paid", Name: "Rent"},
					{Kind: "moved", Name: "Groceries"},
					{Kind: "updated", Name: "Electric"},
					{Kind: "deleted", Name: "Streaming"},
					{Kind: "bulk", Name: "Gas", Count: 5},
				},
			}
		})
		s.Find("button", "Choose").Click()
		s.WaitFor("drawer", has(s, "Combine both keeps everything except:"))
		text := s.Text()
		for _, want := range []string{
			"New on the other device",
			"New on this device",
			"Paid bill: Rent",
			"Moved budget money: Groceries",
			"Changed: Electric",
		} {
			if !strings.Contains(text, want) {
				t.Errorf("drawer text missing %q:\n%s", want, text)
			}
		}
		if strings.Contains(text, "Deleted: Streaming") {
			t.Errorf("4th dropped command shown before expanding:\n%s", text)
		}
		s.Find("button", "And 2 more").Click()
		s.WaitFor("expanded drops", has(s, "Deleted: Streaming"))
		if !strings.Contains(s.Text(), "Bulk change to 5 items") {
			t.Errorf("5th dropped command missing after expanding:\n%s", s.Text())
		}
	})

	t.Run("says keeps everything when Combine both drops nothing", func(t *testing.T) {
		s, _ := open(t, "/settings?view=cloud", func(f *fake) {
			f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncConflict})
			f.conflict = &settings.Conflict{
				ID:          "c-clean",
				Differences: []settings.Difference{{Record: "budget", Name: "Groceries"}},
			}
		})
		s.Find("button", "Choose").Click()
		s.WaitFor("keeps all", has(s, "Combine both keeps everything from both devices."))
	})
}

func TestSyncSettledAndLosingDeviceMessages(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)

	t.Run("deciding device reports kept and dropped commands", func(t *testing.T) {
		s, _ := open(t, "/settings?view=cloud", func(f *fake) {
			f.setStatus(&settings.SyncStatus{
				Today: today,
				State: settings.SyncDone,
				Last:  today,
				Settled: &settings.SyncSettled{
					How:     settings.ResolveCombine,
					Kept:    4,
					Dropped: []settings.DroppedChange{{Kind: "paid", Name: "Rent"}},
				},
			})
		})
		s.WaitFor("settled summary", has(s, "Paid bill: Rent"))
		text := s.Text()
		if !strings.Contains(text, "4") || !strings.Contains(text, "Backup and files") {
			t.Errorf("deciding device opening = %q, want kept count + Backup and files", text)
		}
		s.Find("link", "View saved copies")
	})

	t.Run("losing device names its dropped changes instead of older copy", func(t *testing.T) {
		s, _ := open(t, "/settings?view=cloud", func(f *fake) {
			f.setStatus(&settings.SyncStatus{
				Today:         today,
				State:         settings.SyncDone,
				Last:          today,
				Replaced:      2,
				ReplacedNames: []settings.DroppedChange{{Kind: "paid", Name: "Rent"}},
			})
		})
		s.WaitFor("dropped change", has(s, "Paid bill: Rent"))
		text := s.Text()
		if strings.Contains(text, "older copy") {
			t.Errorf("losing device still mentions 'older copy':\n%s", text)
		}
		if !strings.Contains(text, "Backup and files") {
			t.Errorf("losing device missing Backup and files:\n%s", text)
		}
		s.Find("link", "View saved copies")
	})

	t.Run("kept account due to concurrent use explains why deletion did not happen", func(t *testing.T) {
		s, _ := open(t, "/settings?view=cloud", func(f *fake) {
			f.setStatus(&settings.SyncStatus{
				Today:         today,
				State:         settings.SyncDone,
				Last:          today,
				Replaced:      1,
				ReplacedNames: []settings.DroppedChange{{Kind: "kept-account", Name: "Old account"}},
			})
		})
		s.WaitFor("kept account text", has(s, "Did not delete account Old account (still in use)"))
	})

	t.Run("singular kept change with drops uses proper singular grammar in English and Spanish", func(t *testing.T) {
		s, _ := open(t, "/settings?view=cloud", func(f *fake) {
			f.setStatus(&settings.SyncStatus{
				Today: today,
				State: settings.SyncDone,
				Last:  today,
				Settled: &settings.SyncSettled{
					How:     settings.ResolveCombine,
					Kept:    1,
					Dropped: []settings.DroppedChange{{Kind: "paid", Name: "Rent"}},
				},
			})
		})
		s.WaitFor("settled summary", has(s, "Paid bill: Rent"))
		if text := s.Text(); !strings.Contains(text, "Settled: kept 1 change, dropped:") {
			t.Errorf("English singular settled.dropped = %q, want 'Settled: kept 1 change, dropped:'", text)
		}
		texts, err := language.Read("es")
		if err != nil {
			t.Fatal(err)
		}
		bundle := i18n.NewBundle("es")
		bundle.AddCatalog("es", texts.Catalog())
		ctx := i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), "es")
		gotOne := i18n.Plural(ctx, "web.settings.sync.settled.dropped", 1, i18n.Int("count", 1), i18n.Str("dropped", "Factura pagada: Rent"))
		if !strings.Contains(gotOne, "se conservó 1 cambio") {
			t.Errorf("Spanish singular settled.dropped = %q, want 'se conservó 1 cambio'", gotOne)
		}
		gotTwo := i18n.Plural(ctx, "web.settings.sync.settled.dropped", 2, i18n.Int("count", 2), i18n.Str("dropped", "Factura pagada: Rent"))
		if !strings.Contains(gotTwo, "se conservaron 2 cambios") {
			t.Errorf("Spanish plural settled.dropped = %q, want 'se conservaron 2 cambios'", gotTwo)
		}
	})
}

func TestM2CombineBlockedHidesCombineButtonAndExplainsWhy(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	s, _ := open(t, "/settings?view=cloud", func(f *fake) {
		f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncConflict})
		f.conflict = &settings.Conflict{
			ID:             "c-blocked",
			CombineBlocked: true,
			Differences:    []settings.Difference{{Record: "transaction", Name: "Shop 1"}},
		}
	})
	s.Find("button", "Choose").Click()
	s.WaitFor("blocked copy", has(s, "no longer complete enough to combine safely"))
	text := s.Text()
	if strings.Contains(text, "Combine both") {
		t.Errorf("Combine both button should not be offered when CombineBlocked=true:\n%s", text)
	}
	s.Find("button", "Keep the server's")
	s.Find("button", "Keep this device's")
}

func TestM4ConflictDrawerUpdatesCalmlyOnRefresh(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	f := &fake{API: page.WholeExample()}
	f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncConflict})
	f.conflict = &settings.Conflict{
		ID:           "c-1",
		Differences:  []settings.Difference{{Record: "transaction", Name: "Rent"}},
		CombineDrops: []settings.DroppedChange{{Kind: "paid", Name: "Rent"}},
	}
	window := observers.NewMocks()
	window.SetMediaQuery(ds.BelowMD, false)
	draw := page.Page(f)
	app := webuitest.New(t)
	s := app.Open(t, "/settings", "/settings?view=cloud", func(ctx context.Context, rc *router.Context) h.Node {
		return draw(observers.WithMocks(ctx, window), rc)
	}, page.Copy)

	s.Find("button", "Choose").Click()
	s.WaitFor("initial drop", has(s, "Paid bill: Rent"))

	// Simulate a background sync renewing the open conflict with a second colliding change.
	f.mu.Lock()
	f.conflict = &settings.Conflict{
		ID: "c-2",
		Differences: []settings.Difference{
			{Record: "transaction", Name: "Rent"},
			{Record: "transaction", Name: "Electric"},
		},
		CombineDrops: []settings.DroppedChange{
			{Kind: "paid", Name: "Rent"},
			{Kind: "updated", Name: "Electric"},
		},
	}
	f.mu.Unlock()
	app.Tell(t.Context(), "sync.auto")
	s.WaitFor("updated drop list", has(s, "Changed: Electric"))
	s.Find("button", "Combine both")
}

func TestS5DrawerWordingImportedPostedBillsAndUnnamed(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	s, _ := open(t, "/settings?view=cloud", func(f *fake) {
		f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncConflict})
		f.conflict = &settings.Conflict{
			ID:          "c-s5",
			Differences: []settings.Difference{{Record: "transaction", Name: "Shop 1"}},
			CombineDrops: []settings.DroppedChange{
				{Kind: "imported", Name: "bank.csv"},
				{Kind: "posted-bills", Name: "Gym", Count: 6},
				{Kind: "posted-bills", Name: "Rent", Count: 1},
				{Kind: "other-unknown", Name: ""},
			},
		}
	})
	s.Find("button", "Choose").Click()
	s.WaitFor("imported drop", has(s, "Imported: bank.csv"))
	s.Find("button", "And 1 more").Click()
	s.WaitFor("unnamed drop", has(s, "A change"))
	text := s.Text()
	for _, want := range []string{
		"Imported: bank.csv",
		"Posted bills: Gym and 5 more",
		"Posted bill: Rent",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("drawer text missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "A change from the other device") {
		t.Errorf("drawer text still uses 'A change from the other device':\n%s", text)
	}
}

func TestConflictDrawerPreviewDropsAccessibility(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)

	t.Run("no empty preview heading when Combine both drops nothing", func(t *testing.T) {
		s, _ := open(t, "/settings?view=cloud", func(f *fake) {
			f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncConflict})
			f.conflict = &settings.Conflict{
				ID:          "c-no-drops",
				Differences: []settings.Difference{{Record: "budget", Name: "Groceries"}},
			}
		})
		s.Find("button", "Choose").Click()
		s.WaitFor("keeps all", has(s, "Combine both keeps everything from both devices."))
		for _, h3 := range s.QueryAll(`[role="dialog"] h3`) {
			if strings.Contains(h3.Text(), "Combine both") || strings.Contains(h3.Text(), "leave out") || strings.Contains(h3.Text(), "left out") || strings.Contains(h3.Text(), "drop") {
				t.Errorf("unexpected empty preview heading %q when CombineDrops is empty", h3.Text())
			}
		}
		if got := len(s.QueryAll(`[role="dialog"] section`)); got != 1 {
			t.Errorf("drawer has %d sections when CombineDrops is empty, want 1 (only Differences)", got)
		}
	})

	t.Run("expand toggle keeps focus and updates aria-expanded in place", func(t *testing.T) {
		s, _ := open(t, "/settings?view=cloud", func(f *fake) {
			f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncConflict})
			f.conflict = &settings.Conflict{
				ID:          "c-many-drops",
				Differences: []settings.Difference{{Record: "transaction", Name: "Shop"}},
				CombineDrops: []settings.DroppedChange{
					{Kind: "paid", Name: "Rent"},
					{Kind: "moved", Name: "Groceries"},
					{Kind: "updated", Name: "Electric"},
					{Kind: "deleted", Name: "Streaming"},
					{Kind: "deleted", Name: "Water"},
				},
			}
		})
		s.Find("button", "Choose").Click()
		s.WaitFor("more button", has(s, "And 2 more"))
		btn := s.Find("button", "And 2 more")
		if got, _ := btn.Attr("aria-expanded"); got != "false" {
			t.Errorf("aria-expanded before click = %q, want \"false\"", got)
		}
		beforeID, _ := btn.Attr("id")
		s.User.Click(btn)
		s.WaitFor("expanded", has(s, "Deleted: Water"))
		fewer := s.Find("button", "Show fewer")
		afterID, _ := fewer.Attr("id")
		if beforeID != "" && afterID != beforeID {
			t.Errorf("toggle button was replaced (id %q -> %q), dropping keyboard focus", beforeID, afterID)
		}
		if got := s.FocusedID(); got == "" || (afterID != "" && got != afterID) {
			t.Errorf("focus lost after expanding drops: focused=%q, want toggle button %q", got, afterID)
		}
		if got, _ := fewer.Attr("aria-expanded"); got != "true" {
			t.Errorf("aria-expanded after click = %q, want \"true\"", got)
		}
	})
}

// A bill was booked on one device and entered by hand on another one. The page names it with its day, says what became of
// the two payments, and leads to Duplicates only when both are there.
func TestABillThatTwoDevicesPaidIsNamed(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	due := time.Date(2026, time.December, 20, 0, 0, 0, 0, time.UTC)
	spanish := inSpanish(t)
	for what, want := range map[settings.Twice]struct{ says, spanish string }{
		settings.TwiceGone: {"The one that was entered stays, and the one from CashFlux is gone.", "Se queda el que se anotó"},
		settings.TwiceLess: {"CashFlux now only adds what is left to pay.", "solo añade lo que falta por pagar"},
		settings.TwiceBoth: {"Both payments are still there. If it was paid only once, merge them under Duplicates.", "únelos en Duplicados"},
	} {
		t.Run(string(what), func(t *testing.T) {
			s, _ := open(t, "/settings?view=cloud", func(f *fake) {
				f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncDone, Last: today,
					PaidTwice: []settings.PaidTwice{{Name: "Rent", Due: due, What: what}, {Name: "Power", Due: due.AddDate(0, 0, -5), What: what}}})
			})
			s.WaitFor("what became of the payments", has(s, want.says))
			text := s.Text()
			for _, name := range []string{"Rent (", "Power ("} {
				if !strings.Contains(text, name) {
					t.Errorf("%q is not named: %s", name, text)
				}
			}
			if linked := strings.Contains(text, "View duplicates"); linked != (what == settings.TwiceBoth) {
				t.Errorf("the link to Duplicates is there: %v", linked)
			}
			got := i18n.T(spanish, "web.settings.sync.twice."+string(what), i18n.Str("bills", "Alquiler (20 dic)"))
			if !strings.Contains(got, want.spanish) || !strings.Contains(got, "Alquiler (20 dic)") {
				t.Errorf("in Spanish: %q", got)
			}
		})
	}
}

// Two devices made the same transfer by themselves, or moved the spare money of two months. The page names each transfer
// with its amount and its day, says what became of it, and leads to Transactions.
func TestTransfersOfTwoDevicesAreNamed(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	day := time.Date(2026, time.December, 20, 0, 0, 0, 0, time.UTC)
	spanish := inSpanish(t)
	for what, want := range map[settings.Twice]struct{ says, spanish string }{
		settings.TwiceRun:   {"The one that was synced first stays, or the one that somebody has changed since. This one is gone:", "Se queda la que se sincronizó primero"},
		settings.TwiceSpare: {"All of these transfers are there, so more can have been moved than you wanted.", "puede haberse movido más de lo que querías"},
	} {
		t.Run(string(what), func(t *testing.T) {
			s, _ := open(t, "/settings?view=cloud", func(f *fake) {
				f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncDone, Last: today, PaidTwice: []settings.PaidTwice{
					{Name: "Checking", Due: day, What: what, Amount: money.New(25_00, "USD")},
					{Name: "Wages", Due: day.AddDate(0, 0, -5), What: what, Amount: money.New(1_234_56, "USD")},
				}})
			})
			s.WaitFor("what became of the transfers", has(s, want.says))
			text := s.Text()
			for _, move := range []string{"$25 from Checking (", "$1,234.56 from Wages ("} {
				if !strings.Contains(text, move) {
					t.Errorf("%q is not named: %s", move, text)
				}
			}
			if strings.Contains(text, "View duplicates") || len(s.QueryAll(`a[href="/transactions"]`)) == 0 {
				t.Errorf("the page does not lead to Transactions: %s", text)
			}
			got := i18n.T(spanish, "web.settings.sync.twice."+string(what), i18n.Str("bills", "25 US$ de Nómina (20 dic)"))
			if !strings.Contains(got, want.spanish) || !strings.Contains(got, "25 US$ de Nómina (20 dic)") {
				t.Errorf("in Spanish: %q", got)
			}
		})
	}
}

// One device matched a statement, and another one changed an entry of it. The page names the account with the day of the
// statement, says why it is open again, and leads to Accounts.
func TestAStatementThatIsOpenAgainIsNamed(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	s, _ := open(t, "/settings?view=cloud", func(f *fake) {
		f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncDone, Last: today, PaidTwice: []settings.PaidTwice{
			{Name: "Checking", Due: today.AddDate(0, 0, -1), What: settings.TwiceStatement},
		}})
	})
	s.WaitFor("why the statement is open", has(s, "another one changed or removed one of its entries"))
	if text := s.Text(); !strings.Contains(text, "The match is open again: Checking (") || len(s.QueryAll(`a[href="/accounts"]`)) == 0 {
		t.Errorf("the page does not name the statement or does not lead to Accounts: %s", text)
	}
	if got := i18n.T(inSpanish(t), "web.settings.sync.twice.statement", i18n.Str("bills", "Nómina (20 dic)")); !strings.Contains(got, "vuelve a estar abierta: Nómina (20 dic)") {
		t.Errorf("in Spanish: %q", got)
	}
}

// One device changed the currency of an account, and another one recorded something on it. The page names the account, says
// what became of it, and leads to Accounts once, also next to a statement that is open again.
func TestAnAccountThatWentBackIsNamed(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	s, _ := open(t, "/settings?view=cloud", func(f *fake) {
		f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncDone, Last: today, PaidTwice: []settings.PaidTwice{
			{Name: "Holidays", What: settings.TwiceAccount},
			{Name: "Checking", Due: today, What: settings.TwiceStatement},
		}})
	})
	s.WaitFor("what became of the account", has(s, "before they had synced: Holidays. What was recorded stays"))
	if links := s.QueryAll(`a[href="/accounts"]`); len(links) != 1 {
		t.Errorf("%d links lead to Accounts", len(links))
	}
	if got := i18n.T(inSpanish(t), "web.settings.sync.twice.account", i18n.Str("bills", "Viaje")); !strings.Contains(got, "antes de sincronizarse: Viaje. Lo anotado se queda") {
		t.Errorf("in Spanish: %q", got)
	}
}

// One device changed a category to income, and another one spent from it. The page names the category, says what became of
// it, and leads to Categories.
func TestACategoryThatWentBackIsNamed(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	s, _ := open(t, "/settings?view=cloud", func(f *fake) {
		f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncDone, Last: today, PaidTwice: []settings.PaidTwice{{Name: "Trips", What: settings.TwiceCategory}}})
	})
	s.WaitFor("what became of the category", has(s, "so that everything fits together again: Trips."))
	if links := s.QueryAll(`a[href="/categories"]`); len(links) != 1 {
		t.Errorf("%d links lead to Categories", len(links))
	}
	if got := i18n.T(inSpanish(t), "web.settings.sync.twice.category", i18n.Str("bills", "Viajes")); !strings.Contains(got, "para que todo vuelva a encajar: Viajes.") {
		t.Errorf("in Spanish: %q", got)
	}
}

// A transfer that goes when a person chooses is named with its amount and its day: it may have been made at the bank.
func TestADroppedTransferIsNamedWithItsAmount(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	s, _ := open(t, "/settings?view=cloud", func(f *fake) {
		f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncConflict})
		f.conflict = &settings.Conflict{ID: "c-transfer", CombineDrops: []settings.DroppedChange{
			{Kind: "transfer", Name: "Savings", Amount: money.New(300_00, "USD"), Day: time.Date(2026, time.December, 12, 0, 0, 0, 0, time.UTC)},
		}}
	})
	s.Find("button", "Choose").Click()
	s.WaitFor("the transfer", has(s, "Transfer: $300 to Savings ("))
	got := i18n.T(inSpanish(t), "web.settings.sync.drop.transfer", i18n.Str("amount", "300 US$"), i18n.Str("name", "Ahorros"), i18n.Str("day", "12 dic"))
	if got != "Transferencia: 300 US$ a Ahorros (12 dic)" {
		t.Errorf("in Spanish: %q", got)
	}
}

// A file that goes names its payments, and not only itself.
func TestADroppedFileNamesItsPayments(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	s, _ := open(t, "/settings?view=cloud", func(f *fake) {
		f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncConflict})
		f.conflict = &settings.Conflict{ID: "c-file", CombineDrops: []settings.DroppedChange{
			{Kind: "imported", Name: "bank.csv"},
			{Kind: "payment", Name: "Tea shop", Amount: money.New(-11_00, "USD"), Day: time.Date(2026, time.December, 12, 0, 0, 0, 0, time.UTC)},
		}}
	})
	s.Find("button", "Choose").Click()
	s.WaitFor("the payment", has(s, "From the file: Tea shop, −$11 ("))
	got := i18n.T(inSpanish(t), "web.settings.sync.drop.payment", i18n.Str("amount", "-11 US$"), i18n.Str("name", "Tea shop"), i18n.Str("day", "12 dic"))
	if got != "Del archivo: Tea shop, -11 US$ (12 dic)" {
		t.Errorf("in Spanish: %q", got)
	}
}

// A conversation is named by its title, and a tile by what it belongs to.
func TestAConversationThatGoesIsNamed(t *testing.T) {
	today := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	s, _ := open(t, "/settings?view=cloud", func(f *fake) {
		f.setStatus(&settings.SyncStatus{CanEdit: true, Today: today, State: settings.SyncConflict})
		f.conflict = &settings.Conflict{ID: "c-talk", CombineDrops: []settings.DroppedChange{{Kind: "conversation", Name: "Food in March"}, {Kind: "layout"}}}
	})
	s.Find("button", "Choose").Click()
	s.WaitFor("the conversation", has(s, "Conversation: Food in March"))
	s.WaitFor("the tile", has(s, "Page layout and display"))
	if got := i18n.T(inSpanish(t), "web.settings.sync.drop.conversation", i18n.Str("name", "Comida")); got != "Conversación: Comida" {
		t.Errorf("in Spanish: %q", got)
	}
}

func inSpanish(t *testing.T) context.Context {
	t.Helper()
	texts, err := language.Read("es")
	if err != nil {
		t.Fatal(err)
	}
	bundle := i18n.NewBundle("es")
	bundle.AddCatalog("es", texts.Catalog())
	return i18n.WithLocale(i18n.WithBundle(t.Context(), bundle), "es")
}

// Combine both drops changes that were about several payments. All of them are named, the first few by name.
func TestADroppedChangeToSeveralPaymentsNamesThem(t *testing.T) {
	s, _ := open(t, "/settings?view=cloud", func(f *fake) {
		f.setStatus(&settings.SyncStatus{CanEdit: true, Today: time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC), State: settings.SyncConflict})
		f.conflict = &settings.Conflict{ID: "c", CombineDrops: []settings.DroppedChange{
			{Kind: "updated", Name: "Market", Count: 2, Payments: []string{"Market", "Bakery"}},
			{Kind: "deleted", Name: "Market", Count: 5, Payments: []string{"Market", "Bakery", "Cinema", "Florist", "Museum"}},
			{Kind: "undone", Name: "Market", Count: 2, Payments: []string{"Market", "Bakery"}},
		}}
	})
	s.Find("button", "Choose").Click()
	for _, want := range []string{
		"Changed 2 payments: Market, Bakery",
		"Deleted 5 payments: Market, Bakery, Cinema, and 2 more",
		"Undid a change to 2 payments: Market, Bakery",
	} {
		s.WaitFor(want, has(s, want))
	}
}

// Both sides can look different because somebody put a backup back. The question says so first.
func TestTheQuestionSaysThatABackupWasPutBack(t *testing.T) {
	day := time.Date(2026, time.December, 21, 0, 0, 0, 0, time.UTC)
	made := day.AddDate(0, 0, -20)
	for want, r := range map[string]settings.Restored{
		"On Dec 21, 2026, a backup from Dec 1, 2026 was put back on this device.":    {At: day, Made: made, Here: true, Device: "Laptop"},
		"On Dec 21, 2026, a backup from Dec 1, 2026 was put back on Kitchen tablet.": {At: day, Made: made, Device: "Kitchen tablet"},
		"On Dec 21, 2026, a backup was put back on another device.":                  {At: day},
	} {
		for _, blocked := range []bool{false, true} {
			s, _ := open(t, "/settings?view=cloud", func(f *fake) {
				f.setStatus(&settings.SyncStatus{CanEdit: true, Today: day, State: settings.SyncConflict})
				f.conflict = &settings.Conflict{ID: "c", Restored: r, CombineBlocked: blocked}
			})
			s.Find("button", "Choose").Click()
			s.WaitFor(want, has(s, want))
		}
	}
	got := i18n.T(inSpanish(t), "web.settings.sync.restored.named.made", i18n.Str("at", "el 21 dic 2026"), i18n.Str("made", "el 1 dic 2026"), i18n.Str("device", "Tableta"))
	if got != "En Tableta se recuperó el 21 dic 2026 una copia de seguridad hecha el 1 dic 2026." {
		t.Errorf("in Spanish: %q", got)
	}
}
