// SPDX-License-Identifier: MIT

package recurring

import (
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
)

// post books what is due, and checks the count the page promised.
func post(t *testing.T, f *kerneltest.Fixture, api API, want int) Posted {
	t.Helper()
	if page := pageOf(t, api, View{}); page.ToPost != want {
		t.Errorf("the page says that %d would be booked, want %d", page.ToPost, want)
	}
	before := len(booked(t, f))
	posted, err := api.PostDue(t.Context())
	if err != nil || posted.Count != want || len(posted.Notices) != 0 {
		t.Fatalf("booked %d with %+v, %v, want %d", posted.Count, posted.Notices, err, want)
	}
	if want == 0 && (posted.Changed() || len(booked(t, f)) != before) {
		t.Errorf("something changed: %+v", posted.Changes)
	}
	return posted
}

func late(t *testing.T, api API) []time.Time {
	t.Helper()
	var out []time.Time
	for _, due := range pageOf(t, api, View{}).Overdue {
		if !due.TakenBack {
			t.Errorf("%s does not say that its booking was taken back", due.Day)
		}
		out = append(out, due.Day)
	}
	return out
}

// #779: the next start of the app booked again what somebody had just undone.
func TestWhatWasTakenBackIsNotBookedAgain(t *testing.T) {
	gym, car := bill("gym", day(3, 15)), bill("car", day(3, 15))
	gym.Autopost, car.Autopost = true, true
	car.Label, car.Amount = "Car", usd(-48000) // a transfer to a debt
	for _, item := range []domain.Recurring{gym, car} {
		t.Run(item.ID, func(t *testing.T) {
			f, api := setup(t, item)
			if _, err := f.Undo(t.Context(), post(t, f, api, 1).Receipt); err != nil {
				t.Fatal(err)
			}
			for range 2 { // two starts of the app
				post(t, f, api, 0)
			}
			if got := late(t, api); !slices.Equal(got, []time.Time{day(3, 15)}) {
				t.Errorf("late: %v", got)
			}

			// The next due date comes as usual, and the one that was taken back is still there.
			f.Clock.Set(day(4, 16))
			post(t, f, api, 1)
			post(t, f, api, 0)
			if got := late(t, api); !slices.Equal(got, []time.Time{day(3, 15)}) {
				t.Errorf("late a month after: %v", got)
			}

			// By hand it works, and after that nothing is behind.
			if paid, err := api.Pay(t.Context(), Payment{ID: item.ID, Due: day(3, 15)}); err != nil || paid.Already || !paid.Changed() {
				t.Fatalf("paying it by hand: %+v, %v", paid, err)
			}
			if got := late(t, api); len(got) != 0 {
				t.Errorf("late after paying: %v", got)
			}
			post(t, f, api, 0)
			f.Clock.Set(day(5, 15))
			post(t, f, api, 1)
		})
	}
}

// Several due dates that were booked at once are taken back at once, and each is dealt with by itself.
func TestTakingBackSeveralDueDates(t *testing.T) {
	weekly := bill("gym", day(3, 4))
	weekly.Cadence, weekly.Autopost = domain.CadenceWeekly, true
	f, api := setup(t, weekly)
	if _, err := f.Undo(t.Context(), post(t, f, api, 3).Receipt); err != nil {
		t.Fatal(err)
	}
	if _, err := api.Skip(t.Context(), "gym", day(3, 11)); err != nil {
		t.Fatal(err)
	}
	post(t, f, api, 0)
	if got := late(t, api); !slices.Equal(got, []time.Time{day(3, 4)}) {
		t.Errorf("late: %v", got)
	}
	if _, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 4)}); err != nil {
		t.Fatal(err)
	}
	post(t, f, api, 0)
	f.Clock.Set(day(3, 25))
	post(t, f, api, 1)
	if got := late(t, api); !slices.Equal(got, []time.Time{day(3, 18)}) {
		t.Errorf("late a week after: %v", got)
	}
}

// A payment by hand that somebody undoes is not made by the app instead.
func TestAnUndonePaymentIsNotBookedByTheApp(t *testing.T) {
	gym := bill("gym", day(3, 15))
	gym.Autopost = true
	f, api := setup(t, gym)
	paid, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 15)})
	if err != nil {
		t.Fatal(err)
	}
	undone, err := f.Undo(t.Context(), paid.Receipt)
	if err != nil {
		t.Fatal(err)
	}
	post(t, f, api, 0)
	if _, err := f.Undo(t.Context(), undone); err != nil { // putting it back
		t.Fatal(err)
	}
	post(t, f, api, 0)
	if got := late(t, api); len(got) != 0 || len(booked(t, f)) != 1 {
		t.Errorf("late: %v", got)
	}
}

// A loan payment whose booking was taken back is paid when the person moves the money in another way. The app
// still leaves that due date alone, and books the next one.
func TestALoanPaymentMadeInAnotherWay(t *testing.T) {
	for name, c := range map[string]struct {
		auto  bool
		paid  time.Time
		cents int64
		late  int64 // what is still open of March
	}{
		"early":                     {true, day(3, 9), 48000, 0},
		"three days after":          {true, day(3, 18), 48000, 0},
		"ten days after":            {true, day(3, 25), 48000, 0},
		"more than was asked for":   {true, day(3, 18), 60000, 0},
		"a part":                    {true, day(3, 18), 18000, 30000},
		"not at all":                {true, time.Time{}, 0, 48000},
		"by hand, three days after": {false, day(3, 18), 48000, 0},
		"by hand, ten days after":   {false, day(3, 25), 48000, 0},
	} {
		t.Run(name, func(t *testing.T) {
			item := bill("car", day(3, 15))
			item.Label, item.Amount, item.Autopost = "Car", usd(-48000), c.auto
			f, api := setup(t, item)
			mustDo(t, f, func(tx *kernel.Tx) error {
				loan, err := kernel.Require(tx, kernel.Accounts, "car")
				if err != nil {
					return err
				}
				loan.DueDayOfMonth = 15
				return kernel.Put(tx, kernel.Accounts, loan)
			})
			if c.auto {
				if _, err := f.Undo(t.Context(), post(t, f, api, 1).Receipt); err != nil {
					t.Fatal(err)
				}
			}
			f.Clock.Set(day(3, 26))
			if c.cents > 0 {
				in, out := spend("in", "", c.paid, usd(c.cents)), spend("out", "", c.paid, usd(-c.cents))
				in.AccountID, in.TransferAccountID, in.TransferGroupID = "car", "chk", "moved"
				out.AccountID, out.TransferAccountID, out.TransferGroupID = "chk", "car", "moved"
				kerneltest.Seed(t, f, kernel.Transactions, in, out)
			}
			post(t, f, api, 0)
			open := int64(0)
			for _, due := range pageOf(t, api, View{}).Overdue {
				open -= due.Amount.Amount
			}
			if open != c.late {
				t.Errorf("%d are late, want %d", open, c.late)
			}
			if c.auto {
				f.Clock.Set(day(4, 16))
				post(t, f, api, 1)
				post(t, f, api, 0)
			}
		})
	}
}

// A due date that was paid or marked ahead is open again when somebody undoes that, also when the bank paid
// the one before it in the meantime and the app has started since.
func TestWhatWasUndoneIsNotForgotten(t *testing.T) {
	bank := func(t *testing.T, f *kerneltest.Fixture, id string, on time.Time) {
		t.Helper()
		row := spend(id, "Gym", on, usd(-3010))
		row.Source = domain.TxnSourceImported
		mustDo(t, f, func(tx *kernel.Tx) error { return kernel.Create(tx, kernel.Transactions, row) })
	}
	for name, ahead := range map[string]func(API) (kernel.Receipt, error){
		"paid": func(api API) (kernel.Receipt, error) {
			paid, err := api.Pay(t.Context(), Payment{ID: "gym", Due: day(3, 11)})
			return paid.Receipt, err
		},
		"marked": func(api API) (kernel.Receipt, error) { return api.MarkPaid(t.Context(), "recurring:gym", day(3, 11)) },
	} {
		weekly := bill("gym", day(3, 4))
		weekly.Cadence, weekly.Autopost = domain.CadenceWeekly, true
		f, api := setup(t, weekly)
		f.Clock.Set(day(3, 4))
		done, err := ahead(api)
		if err != nil {
			t.Fatal(err)
		}
		bank(t, f, "bank", day(3, 4))
		f.Clock.Set(day(3, 12))
		if posted, err := api.PostDue(t.Context()); err != nil || posted.Count != 0 {
			t.Fatalf("%s: booked %d, %v", name, posted.Count, err)
		}
		if _, err := f.Undo(t.Context(), done); err != nil {
			t.Fatal(err)
		}
		if due := pageOf(t, api, View{}).Overdue; len(due) != 1 || !due[0].Day.Equal(day(3, 11)) {
			t.Errorf("%s: late after undoing: %+v", name, due)
		}
	}

	// It was marked and the bank paid it. The match is taken apart first, and the mark after that.
	weekly := bill("gym", day(3, 4))
	weekly.Cadence, weekly.Autopost = domain.CadenceWeekly, true
	f, api := setup(t, weekly)
	f.Clock.Set(day(3, 5))
	bank(t, f, "bank", day(3, 4))
	if posted, err := api.PostDue(t.Context()); err != nil || posted.Count != 0 {
		t.Fatalf("booked %d, %v", posted.Count, err)
	}
	marked, err := api.MarkPaid(t.Context(), "recurring:gym", day(3, 4))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := api.Unmatch(t.Context(), Match{TransactionID: "bank"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Undo(t.Context(), marked); err != nil {
		t.Fatal(err)
	}
	if due := pageOf(t, api, View{}).Overdue; len(due) != 1 || !due[0].Day.Equal(day(3, 4)) {
		t.Errorf("late after undoing the mark: %+v", due)
	}
}
