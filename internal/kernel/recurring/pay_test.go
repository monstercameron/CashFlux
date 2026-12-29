// SPDX-License-Identifier: MIT

package recurring

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/billmatch"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/money"
)

// The clock says Wednesday, March 18, 2026.
func day(month time.Month, d int) time.Time { return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC) }

func usd(minor int64) money.Money { return money.New(minor, "USD") }

func setup(t *testing.T, items ...domain.Recurring) (*kerneltest.Fixture, API) {
	t.Helper()
	f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = Reactions(), Invariants() })
	mustDo(t, f, func(tx *kernel.Tx) error {
		household, err := kernel.Settings(tx)
		if err != nil {
			return err
		}
		household.BaseCurrency, household.FXRates = "USD", currency.Quotes(map[string]float64{"EUR": 1.25})
		return kernel.PutSettings(tx, household)
	})
	account := func(id, name, code string, class domain.AccountClass) domain.Account {
		return domain.Account{ID: id, Name: name, Currency: code, Class: class, Type: domain.TypeChecking,
			OwnerID: domain.GroupOwnerID, Scope: domain.ScopeShared, OpeningBalance: money.Zero(code)}
	}
	loan := account("car", "Car Loan", "USD", domain.ClassLiability)
	loan.Type, loan.MinPayment, loan.OpeningBalance = domain.TypeLoan, usd(48000), usd(-2000000)
	kerneltest.Seed(t, f, kernel.Accounts, account("chk", "Checking", "USD", domain.ClassAsset),
		account("eur", "Euro", "EUR", domain.ClassAsset), loan)
	kerneltest.Seed(t, f, kernel.Categories, domain.Category{ID: "fun", Name: "Fun", Kind: domain.KindExpense},
		domain.Category{ID: "tv", Name: "Streaming", Kind: domain.KindExpense, ParentID: "fun"})
	kerneltest.Seed(t, f, kernel.Recurring, items...)
	return f, New(f.Kernel)
}

// mustDo changes records the way another area would.
func mustDo(t *testing.T, f *kerneltest.Fixture, plan func(*kernel.Tx) error) {
	t.Helper()
	if _, err := f.Do(t.Context(), kernel.Command{Name: "test.do", Needs: kernel.EditRecords, Plan: plan}); err != nil {
		t.Fatal(err)
	}
}

func bill(id string, due time.Time) domain.Recurring {
	return domain.Recurring{ID: id, Label: "Gym", Amount: usd(-3000), Cadence: domain.CadenceMonthly, NextDue: due, AccountID: "chk"}
}

func item(t *testing.T, f *kerneltest.Fixture, id string) domain.Recurring {
	t.Helper()
	for _, r := range kerneltest.All(t, f, kernel.Recurring) {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("there is no item %q", id)
	return domain.Recurring{}
}

// booked lists what is on the accounts, oldest id last.
func booked(t *testing.T, f *kerneltest.Fixture) []domain.Transaction {
	t.Helper()
	return kerneltest.All(t, f, kernel.Transactions)
}

// refused checks that an error names one problem.
func refused(t *testing.T, err error, code string) {
	t.Helper()
	var invalid *kernel.InvalidError
	if !errors.As(err, &invalid) || invalid.Problems[0].Code != code {
		t.Errorf("error = %v, want %s", err, code)
	}
}

func TestPayBooksADueDateOnce(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	paid, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15)})
	if err != nil || paid.Already || !paid.Changed() {
		t.Fatalf("paid = %+v, %v", paid, err)
	}
	rows := booked(t, f)
	if len(rows) != 1 || rows[0].Amount != usd(-3000) || !rows[0].Date.Equal(day(3, 18)) || rows[0].AccountID != "chk" ||
		rows[0].Source != domain.TxnSourceRecurring || rows[0].Note != "" {
		t.Fatalf("booked %+v", rows)
	}
	if next := item(t, f, "gym").NextDue; !next.Equal(day(4, 15)) {
		t.Errorf("next due %s", next)
	}
	again, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15)})
	if err != nil || !again.Already || again.Changed() || len(booked(t, f)) != 1 {
		t.Errorf("a second click: %+v, %v", again, err)
	}
	if _, err := f.Undo(t.Context(), paid.Receipt); err != nil {
		t.Fatal(err)
	}
	if next := item(t, f, "gym").NextDue; !next.Equal(day(3, 15)) || len(booked(t, f)) != 0 {
		t.Errorf("after undo: due %s, %d rows", next, len(booked(t, f)))
	}
	if paid, err = api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15)}); err != nil || paid.Already {
		t.Errorf("paying after undo: %+v, %v", paid, err)
	}
}

func TestPayUseAmountUpdatesExpectedAndUndoesAtomically(t *testing.T) {
	gym := bill("gym", day(3, 15))
	gym.Amount = usd(-50_00)
	f, api := setup(t, gym)

	// Invalid UseAmount requests are refused without changing anything.
	_, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15), UseAmount: true})
	refused(t, err, ProblemAmount)
	_, err = api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15), Amount: money.New(62_00, "EUR"), AccountID: "eur", UseAmount: true})
	refused(t, err, ProblemItemCurrency)

	// Paying $62 with UseAmount updates the item to -$62 and advances NextDue in one command.
	paid, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15), Amount: usd(62_00), UseAmount: true})
	if err != nil || paid.Already {
		t.Fatalf("Pay(UseAmount): %+v, %v", paid, err)
	}
	if got := item(t, f, "gym"); got.Amount != usd(-62_00) || !got.NextDue.Equal(day(4, 15)) {
		t.Fatalf("after Pay(UseAmount): %+v", got)
	}
	if rows := booked(t, f); len(rows) != 1 || rows[0].Amount != usd(-62_00) {
		t.Fatalf("booked = %+v", rows)
	}

	// Undo restores both the booked transaction and the original -$50 amount.
	if _, err := f.Undo(t.Context(), paid.Receipt); err != nil {
		t.Fatal(err)
	}
	if got := item(t, f, "gym"); got.Amount != usd(-50_00) || !got.NextDue.Equal(day(3, 15)) || len(booked(t, f)) != 0 {
		t.Fatalf("after Undo: %+v, %d rows", got, len(booked(t, f)))
	}
}

func TestPayNotesOnlyAnotherDay(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 18)))
	if _, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 18), Note: "March 18"}); err != nil {
		t.Fatal(err)
	}
	if rows := booked(t, f); len(rows) != 1 || rows[0].Note != "" {
		t.Errorf("booked %+v", rows)
	}
}

// Paying a later month used to book it under a random id each time, and booked the earlier month
// instead when the page asked for it.
func TestPayALaterDueDateFirst(t *testing.T) {
	f, api := setup(t, bill("gym", day(2, 15)))
	for range 2 {
		if _, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(4, 15), Note: "April"}); err != nil {
			t.Fatal(err)
		}
	}
	rows := booked(t, f)
	if len(rows) != 1 || rows[0].Note != "April" {
		t.Fatalf("booked %+v", rows)
	}
	if next := item(t, f, "gym").NextDue; !next.Equal(day(2, 15)) {
		t.Fatalf("February is still open, but %s is next", next)
	}
	for _, due := range []time.Time{day(2, 15), day(3, 15)} {
		if _, err := api.Pay(t.Context(), Payment{ID: "gym", Due: due}); err != nil {
			t.Fatal(err)
		}
	}
	if next := item(t, f, "gym").NextDue; !next.Equal(day(5, 15)) || len(booked(t, f)) != 3 {
		t.Errorf("April was paid already, next is %s after %d rows", next, len(booked(t, f)))
	}
}

func TestPayRefuses(t *testing.T) {
	paused, noAccount, noDate := bill("paused", day(3, 15)), bill("noAccount", day(3, 15)), bill("noDate", time.Time{})
	paused.Paused, noAccount.AccountID = true, ""
	gone, euro, nothing, tooMuch := bill("gone", day(3, 15)), bill("euro", day(3, 15)), bill("nothing", day(3, 15)), bill("tooMuch", day(3, 15))
	gone.AccountID, euro.AccountID, nothing.Amount, tooMuch.Amount = "closed", "eur", usd(0), usd(-1<<63)
	unnamed := bill("unnamed", day(3, 15))
	unnamed.Label = ""
	f, api := setup(t, bill("gym", day(3, 15)), paused, noAccount, noDate, gone, euro, nothing, tooMuch, unnamed)
	before := f.Store.Dump()
	for _, tt := range []struct {
		id   string
		due  time.Time
		code string
	}{
		{"paused", day(3, 15), ProblemPaused},
		{"noAccount", day(3, 15), ProblemNeedsAccount},
		{"noDate", day(3, 15), ProblemNoDate},
		{"gone", day(3, 15), ProblemAccount},
		{"euro", day(3, 15), ProblemCurrency},
		{"nothing", day(3, 15), ProblemAmount},
		{"tooMuch", day(3, 15), ProblemAmount},
		{"unnamed", day(3, 15), ProblemName},
		{"gym", day(3, 16), ProblemNotDue},
		{"gym", day(2, 15), ProblemNotDue},
	} {
		_, err := api.Pay(t.Context(), Payment{ID: tt.id, Due: tt.due})
		refused(t, err, tt.code)
	}
	if _, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15), Amount: usd(0)}); true {
		refused(t, err, ProblemAmount)
	}
	if _, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15), Amount: usd(-100)}); true {
		refused(t, err, ProblemAmount)
	}
	if _, err := api.Pay(t.Context(), Payment{ID: "nobody", Due: day(3, 15)}); !errors.Is(err, kernel.ErrNotFound) {
		t.Errorf("unknown item: %v", err)
	}
	f.Identity.Become(domain.RoleViewer)
	if _, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15)}); !errors.Is(err, kernel.ErrForbidden) {
		t.Errorf("a viewer paid: %v", err)
	}
	if fmt.Sprint(before) != fmt.Sprint(f.Store.Dump()) {
		t.Error("a refused payment changed something")
	}
}

// What is owed is stored below zero on some loans and above zero on others. Paying lowers it on both.
func TestPayingADebtIsATransfer(t *testing.T) {
	for _, owed := range []int64{-2000000, 2000000} {
		loan := bill("car", day(3, 17))
		loan.Label, loan.Amount = "Car payment", usd(-48000)
		f, api := setup(t, loan)
		debts := kerneltest.All(t, f, kernel.Accounts)
		debt := debts[slices.IndexFunc(debts, func(a domain.Account) bool { return a.ID == "car" })]
		debt.OpeningBalance = usd(owed)
		kerneltest.Seed(t, f, kernel.Accounts, debt)
		if _, err := api.Pay(t.Context(), Payment{ID: "car", Due: day(3, 17)}); err != nil {
			t.Fatal(err)
		}
		sides := map[string]domain.Transaction{}
		for _, row := range booked(t, f) {
			sides[row.AccountID] = row
		}
		out, in := sides["chk"], sides["car"]
		if len(sides) != 2 || out.Amount != usd(-48000) || in.Amount != usd(48000*debt.InflowSign()) || out.TransferAccountID != "car" ||
			in.TransferAccountID != "chk" || out.TransferGroupID == "" || out.TransferGroupID != in.TransferGroupID {
			t.Errorf("booked %+v and %+v", out, in)
		}
	}
}

func TestPostDueCatchesUp(t *testing.T) {
	weekly, manual, late, paused := bill("weekly", day(3, 4)), bill("manual", day(3, 1)), bill("late", day(3, 19)), bill("paused", day(3, 1))
	weekly.Cadence, weekly.Autopost, late.Autopost, paused.Autopost, paused.Paused = domain.CadenceWeekly, true, true, true, true
	broken := bill("a-broken", day(3, 1))
	broken.Autopost, broken.AccountID = true, "closed"
	// Somebody already paid the middle one, and the bank already sent the first.
	f, api := setup(t, broken, weekly, manual, late, paused)
	kerneltest.Seed(t, f, kernel.TxnLinks, matched("weekly", day(3, 4), "bank", kerneltest.Now))
	if _, err := api.MarkPaid(t.Context(), bills.RecurringBill("weekly"), day(3, 11)); err != nil {
		t.Fatal(err)
	}
	posted, err := api.PostDue(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	rows := booked(t, f)
	if posted.Count != 1 || len(rows) != 1 || !rows[0].Date.Equal(day(3, 18)) {
		t.Errorf("posted %d: %+v", posted.Count, rows)
	}
	if len(posted.Notices) != 1 || posted.Notices[0].Code != NoticeNotPosted || posted.Notices[0].Args[0] != "Gym" {
		t.Errorf("notices = %+v", posted.Notices)
	}
	for id, want := range map[string]time.Time{"weekly": day(3, 25), "manual": day(3, 1), "late": day(3, 19), "paused": day(3, 1), "a-broken": day(3, 1)} {
		if next := item(t, f, id).NextDue; !next.Equal(want) {
			t.Errorf("%s is next due on %s", id, next)
		}
	}
	if posted, err = api.PostDue(t.Context()); err != nil || posted.Count != 0 || posted.Changed() {
		t.Errorf("the second time: %+v, %v", posted, err)
	}
}

// A deleted transaction does not come back, and a row that a copy of the data already has is not
// booked a second time.
func TestPostDueNeverRepeats(t *testing.T) {
	rent := bill("rent", day(3, 1))
	rent.Autopost = true
	f, api := setup(t, rent)
	if _, err := api.PostDue(t.Context()); err != nil {
		t.Fatal(err)
	}
	row := booked(t, f)[0]
	mustDo(t, f, func(tx *kernel.Tx) error {
		if _, err := kernel.Delete(tx, kernel.Transactions, row.ID); err != nil {
			return err
		}
		// Versions before this one did not mark what they booked.
		if err := kernel.ClearValue(tx, kernel.Values, bills.PaidKey); err != nil {
			return err
		}
		return kernel.Put(tx, kernel.Recurring, rent) // An older copy of the item arrives.
	})
	if posted, err := api.PostDue(t.Context()); err != nil || posted.Count != 0 || len(booked(t, f)) != 0 {
		t.Errorf("posted again: %+v, %v", posted, err)
	}
	// Deleting a booked payment reopens its due date so it can be paid or skipped manually,
	// while WasSet still prevents PostDue from re-booking it automatically (F3).
	if next := item(t, f, "rent").NextDue; !next.Equal(day(3, 1)) {
		t.Errorf("next due %s, want %s", next, day(3, 1))
	}

	f, api = setup(t, rent)
	kerneltest.Seed(t, f, kernel.Transactions, row)
	if _, err := api.PostDue(t.Context()); err != nil || len(booked(t, f)) != 1 {
		t.Errorf("a row that was there: %v, %d rows", err, len(booked(t, f)))
	}
}

func TestDamagedListsStopPayments(t *testing.T) {
	f, api := setup(t, bill("gym", day(3, 15)))
	f.Unreadable("a damaged list is not replaced")
	f.Store.Write(t, "appkv", bills.PaidKey, "{")
	if _, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15)}); err == nil {
		t.Error("paid without knowing what is paid")
	}
	if _, err := api.PostDue(t.Context()); err == nil {
		t.Error("posted without knowing what is paid")
	}
	if _, err := api.MarkPaid(t.Context(), "card", day(3, 15)); err == nil {
		t.Error("a damaged list was replaced")
	}
}

// TestOccurrencesFollowTheModel walks through formal/recurring/Occurrence.tla with the real
// commands: whatever the app, a person and the bank do, no due date is paid for twice, none that
// is open is passed over, a match that somebody took apart stays apart, and the app does not book again
// what somebody took back.
func TestOccurrencesFollowTheModel(t *testing.T) {
	seen, steps := map[string]int{}, []string{"day", "post", "pay", "mark", "bank", "unmatch", "delete", "undo"}
	for run := range uint64(60) {
		pick := rand.New(rand.NewPCG(run, 0)).IntN
		start := bill("gym", day(3, 1))
		start.Cadence, start.Autopost = domain.CadenceWeekly, run%2 == 0
		f, api := setup(t, start)
		f.Clock.Set(day(3, 1))
		refusals, takenBack := map[string]bool{}, map[time.Time]bool{}
		var receipts []kernel.Receipt
		for step := range 25 {
			due := day(3, 1).AddDate(0, 0, 7*pick(5))
			name := steps[pick(len(steps))]
			var err error
			switch name {
			case "day":
				f.Clock.Set(f.Kernel.Now().AddDate(0, 0, 3))
			case "post":
				var posted Posted
				posted, err = api.PostDue(t.Context())
				receipts = append(receipts, posted.Receipt)
			case "pay":
				var paid Paid
				if paid, err = api.Pay(t.Context(), Payment{ID: "gym", Due: due}); paid.Changed() {
					delete(takenBack, due)
				}
				receipts = append(receipts, paid.Receipt)
			case "mark":
				if pick(4) == 0 {
					var marked kernel.Receipt
					marked, err = api.MarkPaid(t.Context(), bills.RecurringBill("gym"), due)
					receipts = append(receipts, marked)
				}
			case "undo":
				if len(receipts) == 0 {
					continue
				}
				before := bookedDays(t, f)
				last := receipts[len(receipts)-1]
				receipts = receipts[:len(receipts)-1]
				var undone kernel.Receipt
				if undone, err = f.Undo(t.Context(), last); errors.Is(err, kernel.ErrConflict) || err == nil && !undone.Changed() {
					continue
				}
				after := bookedDays(t, f)
				for day := range before {
					if !after[day] {
						takenBack[day] = true
					}
				}
			case "bank":
				id := fmt.Sprintf("bank-%d", step)
				mustDo(t, f, func(tx *kernel.Tx) error {
					return kernel.Create(tx, kernel.Transactions, domain.Transaction{ID: id, AccountID: "chk", Date: due.AddDate(0, 0, 1),
						Payee: "GYM", Desc: "card", Amount: usd(-3010), Source: domain.TxnSourceImported})
				})
			case "unmatch", "delete":
				links := kerneltest.All(t, f, kernel.TxnLinks)
				if len(links) == 0 {
					continue
				}
				link := links[pick(len(links))]
				if name == "unmatch" {
					refusals[billmatch.Key("gym", link.OccurrenceDate)+link.Primary()] = true
					_, err = api.Unmatch(t.Context(), Match{TransactionID: link.Primary()})
					break
				}
				mustDo(t, f, func(tx *kernel.Tx) error {
					_, err := kernel.Delete(tx, kernel.Transactions, link.Primary())
					return err
				})
			}
			if err != nil && !errors.Is(err, kernel.ErrInvalid) {
				t.Fatalf("run %d, step %d, %s: %v", run, step, name, err)
			}
			if err == nil {
				seen[name]++
			}
			checkOccurrences(t, f, refusals)
			for day := range bookedDays(t, f) {
				if takenBack[day] {
					t.Errorf("%s was booked again", day)
				}
			}
			if t.Failed() {
				t.Fatalf("run %d, step %d: %s %s", run, step, name, due)
			}
		}
	}
	for _, name := range steps {
		if seen[name] < 20 {
			t.Errorf("%s only happened %d times", name, seen[name])
		}
	}
}

// bookedDays are the due dates that the app has booked.
func bookedDays(t *testing.T, f *kerneltest.Fixture) map[time.Time]bool {
	t.Helper()
	out, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (map[time.Time]bool, error) {
		known, err := readDates(r)
		if err != nil {
			return nil, err
		}
		out := map[time.Time]bool{}
		for due := day(3, 1); due.Before(day(6, 1)); due = due.AddDate(0, 0, 7) {
			isBooked, err := known.Booked("gym", due)
			if err != nil {
				return nil, err
			}
			if isBooked {
				out[due] = true
			}
		}
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func checkOccurrences(t *testing.T, f *kerneltest.Fixture, refusals map[string]bool) {
	t.Helper()
	_, err := kernel.Query(t.Context(), f.Kernel, func(r kernel.Reader) (struct{}, error) {
		known, err := readDates(r)
		if err != nil {
			return struct{}{}, err
		}
		rows, err := kernel.ByID(r, kernel.Transactions)
		if err != nil {
			return struct{}{}, err
		}
		paidBy, usedFor := map[string]string{}, map[string]string{}
		for occurrence, id := range known.Matched {
			if _, ok := rows[id]; !ok {
				t.Errorf("%s is matched to %s, which is gone", occurrence, id)
			}
			if other, ok := usedFor[id]; ok {
				t.Errorf("%s pays both %s and %s", id, occurrence, other)
			}
			if refusals[occurrence+id] {
				t.Errorf("%s was matched to %s again", occurrence, id)
			}
			paidBy[occurrence], usedFor[id] = id, occurrence
		}
		current := kerneltest.All(t, f, kernel.Recurring)[0]
		for due := day(3, 1); due.Before(day(6, 1)); due = due.AddDate(0, 0, 7) {
			key := billmatch.Key("gym", due)
			isBooked, err := known.Booked("gym", due)
			if err != nil {
				return struct{}{}, err
			}
			if isBooked && paidBy[key] != "" {
				t.Errorf("%s is booked and matched", key)
			}
			if done, err := known.dealtWith("gym", due); err != nil || !done && due.Before(current.NextDue) {
				t.Errorf("%s is open but %s is next (%v)", key, current.NextDue, err)
			}
		}
		count := 0
		for id := range rows {
			if strings.HasPrefix(id, "transfer-") {
				count++
			}
		}
		if marks := len(known.Marked); count > marks {
			t.Errorf("%d payments for %d due dates", count, marks)
		}
		return struct{}{}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A command that has just paid a bill and then books what is due does not book that bill a second time.
func TestBookDuePassesOverWhatTheSameCommandPaid(t *testing.T) {
	gym, rent := bill("gym", day(3, 15)), bill("rent", day(3, 16))
	rent.Label, rent.Amount = "Rent", usd(-90000)
	gym.Autopost, rent.Autopost = true, true
	f, _ := setup(t, gym, rent)
	mustDo(t, f, func(tx *kernel.Tx) error {
		if err := kernel.Put(tx, kernel.Transactions, domain.Transaction{ID: "own", AccountID: "chk", Date: day(3, 15), Desc: "Gym", Payee: "Gym", Amount: usd(-3000)}); err != nil {
			return err
		}
		booked, err := BookDue(tx)
		if err == nil && booked != 1 {
			t.Errorf("booked %d due dates, want only the rent", booked)
		}
		return err
	})
	if got := kerneltest.All(t, f, kernel.Transactions); len(got) != 2 {
		t.Errorf("got %d payments, want the one of the gym and the rent: %+v", len(got), got)
	}
}

// The form asks here whether two days can be those of an item that comes twice a month.
func TestTheFormAsksForTwoDaysOfTheMonth(t *testing.T) {
	if got, ok := MonthDaysOf(20, 5); !ok || !got.Have(day(3, 5)) || !got.Have(day(3, 20)) {
		t.Errorf("the 20th and the 5th are %v, %v", got, ok)
	}
	if got, ok := MonthDaysOf(7, 7); ok {
		t.Errorf("one day twice counts as two: %v", got)
	}
	if got := MonthDaysAround(10); !got.Have(day(3, 10)) {
		t.Errorf("around the 10th: %v", got)
	}
}
