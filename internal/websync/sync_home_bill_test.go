// SPDX-License-Identifier: MIT

//go:build !js || !wasm

package websync_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/documents"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// homePaidBill is a bill that is due on 12 September and that one device books while the other one has a payment for it.
type homePaidBill struct {
	name    string
	change  func(ds *store.Dataset) // the household of homeHouse, before anybody has it
	booked  homeDo
	entered homeDo
	what    settings.Twice
	dupes   string // why Duplicates lists the two
	silent  bool   // nothing changes, so the other device only has Duplicates
}

func homeImport(id, account, rows string) homeDo {
	return func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
		if _, err := h.Documents.Read(ctx, id, documents.File{Name: id + ".csv", AccountID: account, Data: []byte("Date,Description,Amount\n" + rows)}); err != nil {
			return kernel.Receipt{}, err
		}
		review, err := h.Documents.Review(ctx, id)
		if err != nil {
			return kernel.Receipt{}, err
		}
		return h.Documents.Add(ctx, id, review.Stamp)
	}
}

var homeDue = time.Date(2026, 9, 12, 0, 0, 0, 0, time.UTC)

func homePaidBills() []homePaidBill {
	press := func(bill string) homeDo { return homePay(bill, homeDue, money.Money{}, time.Time{}) }
	loanBill := func(ds *store.Dataset) {
		for i := range ds.Recurring {
			if ds.Recurring[i].ID == "rl" {
				ds.Recurring[i].NextDue, ds.Recurring[i].Autopost = homeDue, true
			}
		}
	}
	nearlyPaid := func(ds *store.Dataset) {
		loanBill(ds)
		for i := range ds.Accounts {
			if ds.Accounts[i].ID == "loan" {
				ds.Accounts[i].OpeningBalance = money.New(-450_00, "USD")
			}
		}
	}
	notItself := func(ds *store.Dataset) { ds.Recurring[0].Autopost = false }
	loanNotItself := func(ds *store.Dataset) {
		loanBill(ds)
		for i := range ds.Recurring {
			ds.Recurring[i].Autopost = false
		}
	}
	ofGoal := func(ds *store.Dataset) { ds.Recurring[0].CategoryID = "c1" }
	inEuro := func(ds *store.Dataset) {
		ds.Recurring[0].AccountID, ds.Recurring[0].Amount, ds.Recurring[0].CategoryID = "eur", money.New(-77_31, "EUR"), "c2"
	}
	return []homePaidBill{
		{name: "typed", booked: homeRoutine, entered: homeBuy("t1", "bill", "USD", "c7", 77_31, homeDue), what: settings.TwiceGone},
		{name: "typed the day before", booked: homeRoutine, entered: homeBuy("t1", "bill", "USD", "c7", 77_31, homeDue.AddDate(0, 0, -1)), what: settings.TwiceGone},
		{name: "typed for a goal", change: ofGoal, booked: homeRoutine, entered: homeBuy("t1", "bill", "USD", "c1", 77_31, homeDue), what: settings.TwiceGone},
		{name: "typed in euros for a goal", change: inEuro, booked: homeRoutine, entered: homeBuy("t1", "eur", "EUR", "c2", 77_31, homeDue), what: settings.TwiceGone},
		{name: "from a file", booked: homeRoutine, entered: homeImport("bank", "bill", "2026-09-12,BILL 0,-77.31\n2026-09-10,BAKERY,-6.40\n"), what: settings.TwiceGone},
		{name: "loan moved", change: loanBill, booked: homeRoutine, entered: homeMove("t1", "chk", "USD", "loan", 400_00, nil, homeDue), what: settings.TwiceGone},
		{name: "loan with little left", change: nearlyPaid, booked: homeRoutine, entered: homeMove("t1", "chk", "USD", "loan", 150_00, nil, homeDue), what: settings.TwiceLess},
		{name: "pressed and typed", booked: press("r0"), entered: homeBuy("t1", "bill", "USD", "c7", 77_31, homeDue), what: settings.TwiceBoth, dupes: "billTyped"},
		{name: "pressed and typed, not by itself", change: notItself, booked: press("r0"), entered: homeBuy("t1", "bill", "USD", "c7", 77_31, homeDue), what: settings.TwiceBoth, dupes: "billTyped"},
		{name: "pressed and loan moved, not by itself", change: loanNotItself, booked: press("rl"), entered: homeMove("t1", "chk", "USD", "loan", 380_12, nil, homeDue.AddDate(0, 0, -1)), what: settings.TwiceBoth},
		{name: "pressed and from a file", booked: press("r0"), entered: homeImport("bank", "bill", "2026-09-12,BILL 0,-77.31\n2026-09-10,BAKERY,-6.40\n"), what: settings.TwiceBoth, dupes: "billAndFile"},
		{name: "pressed and loan moved", change: loanBill, booked: press("rl"), entered: homeMove("t1", "chk", "USD", "loan", 400_00, nil, homeDue), what: settings.TwiceBoth, dupes: "transfers", silent: true},
	}
}

func homeBillStory(t *testing.T, name string, devices int, c homePaidBill, tell func(r *homeRun)) {
	t.Run(name, func(t *testing.T) {
		t.Parallel()
		r2WithTimeout(t, 90*time.Second, func(ctx context.Context) {
			first := homeDue.AddDate(0, 0, -1)
			ds := homeHouse(t, first)
			if c.change != nil {
				c.change(&ds)
			}
			r := homeNew(t, ctx, "bill-"+strings.ReplaceAll(strings.ToLower(strings.Trim(strings.NewReplacer("[", "", "]", "", ",", "").Replace(name), " ")), " ", "-"), first, ds, make([]time.Duration, devices)...)
			r.each, r.day = true, 1
			tell(r)
		})
	})
}

func (r *homeRun) paidTwice(dev int) string {
	st, err := r.devs[dev].syncer.SyncStatus(r.ctx)
	r.devs[dev].must("status", err)
	var out []string
	for _, x := range st.PaidTwice {
		told := fmt.Sprintf("%s %s %s", x.Name, x.Due.Format(time.DateOnly), x.What)
		if x.Amount.Amount != 0 {
			told += fmt.Sprintf(" %d", x.Amount.Amount)
		}
		out = append(out, told)
	}
	return strings.Join(out, ", ")
}

// billIsRight holds a bill that both paid against what the rule says.
func (r *homeRun) billIsRight(c homePaidBill, booked, entered homeStep) {
	r.t.Helper()
	bill, id := "Bill 0", "r0"
	if strings.Contains(c.name, "loan") {
		bill, id = "Loan bill", "rl"
	}
	order := []homeStep{entered, booked}
	if c.what == settings.TwiceBoth {
		order = []homeStep{booked, entered}
	}
	for i := range r.devs {
		ds := r.devs[i].data()
		want, refused := r.alone(order)
		got := r.held(homeBooks(ds), r.devs[i].host)
		if c.what == settings.TwiceBoth {
			maps.DeleteFunc(want, func(k, _ string) bool { return strings.HasPrefix(k, "txnLinks/billmatch-") })
		}
		if c.dupes == "billAndFile" { // on one device the import knows the payment again
			if paid := homePaid(ds, "bill", homeDue); len(paid) != 2 || !strings.HasPrefix(paid[0], "09-12 -7731") || !strings.HasPrefix(paid[1], "09-12 -7731") {
				r.t.Errorf("device %c has %v, want both payments", 'a'+i, paid)
			}
		} else if diff := homeDiff(got, want); len(diff)+len(refused) > 0 {
			r.t.Errorf("device %c is not like one device: %v\n    %s", 'a'+i, refused, strings.Join(diff, "\n    "))
		}
		link := func(l domain.TxnLink) bool { return l.ID == domain.BillLinkPrefix+domain.OccurrenceKey(id, homeDue) }
		if !strings.Contains(ds.KV[bills.PaidKey], domain.OccurrenceKey(bills.RecurringBill(id), homeDue)) && !slices.ContainsFunc(ds.TxnLinks, link) {
			r.t.Errorf("device %c: the due date is not paid", 'a'+i)
		}
		told := bill + " 2026-09-12 " + string(c.what)
		if said := r.paidTwice(i); said != told && !(c.silent && said == "") {
			r.t.Errorf("device %c says %q, want %q", 'a'+i, said, told)
		}
		dupes := strings.Join(r.dupes(i), ", ")
		if c.dupes == "" && dupes != "" || !strings.Contains(dupes, c.dupes) {
			r.t.Errorf("device %c: Duplicates lists %q, want %q", 'a'+i, dupes, c.dupes)
		}
	}
	if c.silent && !slices.ContainsFunc([]int{0, 1}, func(i int) bool { return r.paidTwice(i) != "" }) {
		r.t.Error("nobody is told")
	}
}

// One device books a bill while somebody enters that payment on the other one. What the app booked by itself gives
// way, or is only what is left to pay, like on one device that had the payment first. Two payments of people both stay.
// Either way it is told, whoever syncs first, and it stays like that when everybody opens the app again.
func TestABillThatOneBookedAndTheOtherTyped(t *testing.T) {
	for _, c := range homePaidBills() {
		for _, order := range homeOrders {
			homeBillStory(t, fmt.Sprintf("%s %v", c.name, order), max(2, len(order)), c, func(r *homeRun) {
				a := r.must(0, "books it", c.booked)
				b := r.must(1, "enters it", c.entered)
				r.meet(order...)
				r.billIsRight(c, r.steps[a], r.steps[b])
				for i := range r.devs {
					r.open(i)
					r.meet()
				}
				if c.what != settings.TwiceBoth {
					if diff := r.asOneAfter(b, a); len(diff) > 0 {
						r.t.Errorf("after everybody opened the app again\n    %s", strings.Join(diff, "\n    "))
					}
				}
			})
		}
	}
}

// asOneAfter compares with one device that did these steps, and then what the app does by itself.
func (r *homeRun) asOneAfter(steps ...int) []string {
	var all []homeStep
	for _, at := range steps {
		all = append(all, r.steps[at])
	}
	all = append(all, homeStep{at: -1, undoes: -1, what: "opens the app", do: homeRoutine, when: r.first.AddDate(0, 0, r.day).Add(r.hour)})
	want, _ := r.alone(all)
	return homeDiff(r.held(homeBooks(r.devs[0].data()), r.devs[0].host), want)
}

// The same when the two devices also changed one budget, so that somebody has to choose.
func TestABillThatOneBookedAndTheOtherTypedWithAChoice(t *testing.T) {
	limit := func(cents int64) homeDo {
		return homeBudget("bc3", homeToday, func(d *budgets.Draft) { d.Amount = money.New(cents, "USD") })
	}
	for _, c := range homePaidBills() {
		for _, how := range []settings.Resolution{settings.ResolveCombine, settings.ResolveHere, settings.ResolveServer} {
			for _, order := range [][]int{{0, 1}, {1, 0}, {1, 2, 0}} {
				homeBillStory(t, fmt.Sprintf("%s %s %v", c.name, how, order), max(2, len(order)), c, func(r *homeRun) {
					r.choose = func() settings.Resolution { return how }
					r.must(0, "budget of 510", limit(510_00))
					r.must(1, "budget of 520", limit(520_00))
					r.must(0, "books it", c.booked)
					r.must(1, "enters it", c.entered)
					if !r.meet(order...) {
						r.t.Fatal("nobody was asked")
					}
					r.t.Logf("told %v; %v; %s", r.drops, homePaid(r.devs[0].data(), "bill", r.first), r.paidTwice(0))
					if r.again = true; c.dupes != "billAndFile" || how != settings.ResolveCombine { // see billIsRight
						r.likeOne(true)
					}
				})
			}
		}
	}
}

// Both pay a bill, with Pay or because its day came, and one of them deletes that payment again or takes it back. The
// other one never did, so its payment stays, once, whoever syncs first.
func TestAPaymentThatOneDeletedAndTheOtherMade(t *testing.T) {
	for _, bill := range []string{"r0", "rl"} {
		for _, how := range []string{"deletes it", "undoes it", "undoes it on Activity"} {
			for _, books := range []bool{false, true} {
				if books && bill == "rl" {
					continue // it does not book itself
				}
				for _, order := range homeOrders {
					homeBillStory(t, fmt.Sprintf("%s %s %v %v", bill, how, books, order), max(2, len(order)), homePaidBill{}, func(r *homeRun) {
						due, account, amount := homeDue, "bill", int64(77_31)
						if bill == "rl" {
							due, account, amount = homeDue.AddDate(0, 0, 1), "chk", 400_00
						}
						before := homeBalance(r.devs[0].data(), account)
						paid := r.must(0, "pays it", homePay(bill, due, money.Money{}, time.Time{}))
						if books {
							r.must(1, "books it", homeRoutine)
						} else {
							r.must(1, "pays it", homePay(bill, due, money.Money{}, time.Time{}))
						}
						switch how {
						case "undoes it":
							if !r.undo(0, paid) {
								r.t.Fatal("the undo was refused")
							}
						case "undoes it on Activity":
							r.undoOnActivity(0, paid)
						default:
							var id string
							for _, x := range r.devs[0].data().Transactions {
								if x.AccountID == account && x.Amount.Amount == -amount && x.Source == domain.TxnSourceRecurring {
									id = x.ID
								}
							}
							r.must(0, "deletes it", homeRemove(id))
						}
						r.meet(order...)
						for i := range r.devs {
							ds := r.devs[i].data()
							got, times := homeBalance(ds, account)-before, 0
							for _, x := range ds.Transactions {
								switch {
								case x.AccountID != account || x.Date.Before(r.first):
								case x.Amount.Amount == -amount:
									times++
								case books && strings.HasPrefix(x.ID, transfer.RowPrefix):
									got -= x.Amount.Amount // the app moved spare money when it was opened
								}
							}
							if got != -amount || times != 1 {
								r.t.Errorf("device %c: it is paid %d times, and the account changed by %d, want %d: %v", 'a'+i, times, got, -amount, homePaid(ds, account, r.first))
							}
						}
					})
				}
			}
		}
	}
}

// Three devices pay one bill, each in one of the three ways of formal/workflows/SyncGivesWay.tla, and sync one after
// another. What the app booked is never next to a payment that somebody entered, what people did is there on every
// device, and everybody is told.
func TestABillThatThreeDevicesPaid(t *testing.T) {
	ways := []string{"app", "pay", "typed"}
	for n := range 27 {
		mix := []string{ways[n%3], ways[n/3%3], ways[n/9]}
		homeBillStory(t, strings.Join(mix, " "), 3, homePaidBill{}, func(r *homeRun) {
			pressed, typed := false, 0
			for i, way := range mix {
				do := homeRoutine
				switch way {
				case "pay":
					do, pressed = homePay("r0", homeDue, money.Money{}, time.Time{}), true
				case "typed":
					do, typed = homeBuy(fmt.Sprintf("t%d", i), "bill", "USD", "c7", 77_31, homeDue), typed+1
				}
				r.must(i, way, do)
			}
			r.meet()
			want := typed
			if pressed || typed == 0 {
				want++
			}
			for i := range r.devs {
				ds := r.devs[i].data()
				bookings := 0
				for _, x := range ds.Transactions {
					if x.Source == domain.TxnSourceRecurring && x.AccountID == "bill" && x.Amount.Amount == -77_31 {
						bookings++
					}
				}
				paid := slices.DeleteFunc(homePaid(ds, "bill", r.first), func(x string) bool { return !strings.Contains(x, " -7731 ") })
				if len(paid) != want || (bookings > 0) != (pressed || typed == 0) {
					r.t.Errorf("device %c has %v, want %d", 'a'+i, paid, want)
				}
				if mark := domain.OccurrenceKey(bills.RecurringBill("r0"), homeDue); bookings > 0 && !strings.Contains(ds.KV[bills.PaidKey], mark) {
					r.t.Errorf("device %c has a payment for a bill that is not paid", 'a'+i)
				}
				told := r.paidTwice(i) != ""
				if typed < 3 && typed > 0 && !told && (mix[i] == "app" || pressed) {
					r.t.Errorf("device %c is not told", 'a'+i)
				} else if (typed == 0 || typed == 3) && told {
					r.t.Errorf("device %c says %s", 'a'+i, r.paidTwice(i))
				}
			}
		})
	}
}

// A payment and its Undo stay or go together. One device pays a bill and takes that back, and another one, which has
// both, pays it again. The third paid it too, and its choice took the first payment and its Undo away. The history of no
// device may then have the Undo alone: Activity would say that a payment is undone that nobody can find.
func TestAnUndoneBillAndItsUndoStayTogether(t *testing.T) {
	for _, first := range []int{1, 2} {
		for _, how := range []string{"undoes it", "undoes it on Activity"} {
			homeBillStory(t, fmt.Sprintf("%c pays first %s", 'a'+first, how), 3, homePaidBill{}, func(r *homeRun) {
				before := homeBalance(r.devs[0].data(), "bill")
				r.must(0, "buys", homeBuy("both", "chk", "USD", "c7", 12_00, r.first))
				r.meet()
				pay := homePay("r0", homeDue, money.Money{}, time.Time{})
				note := func(i int) { // so that sync has to ask
					r.must(i, "writes a note", homeEdit("both", func(d *transactions.Draft) { d.Payee = fmt.Sprintf("Note %d", i) }))
				}
				note(0)
				paid := r.must(0, "pays it", pay)
				if how == "undoes it" {
					if !r.undo(0, paid) {
						r.t.Fatal("the undo was refused")
					}
				} else {
					r.undoOnActivity(0, paid)
				}
				for _, i := range []int{0, 2} {
					if st := r.devs[i].sync(r.ctx); st != settings.SyncDone {
						r.t.Fatalf("device %c: sync says %s", 'a'+i, st)
					}
				}
				note(1)
				note(2)
				r.must(first, "pays it", pay)
				r.must(3-first, "pays it", pay)
				right := func(i int) {
					r.undosHaveTheirCommand(i)
					if ds := r.devs[i].data(); homeBalance(ds, "bill")-before != -77_31 {
						r.t.Errorf("device %c: the account changed by %d, want -7731: %v", 'a'+i, homeBalance(ds, "bill")-before, homePaid(ds, "bill", r.first))
					}
				}
				for _, i := range []int{1, 2} {
					d := r.devs[i]
					if st := d.sync(r.ctx); st != settings.SyncConflict {
						r.t.Fatalf("device %c: sync says %s, want a question", 'a'+i, st)
					}
					d.must("combine", d.combine(r.ctx))
					right(i)
				}
				r.meet()
				for i := range r.devs {
					right(i)
				}
			})
		}
	}
}

// A device had booked a bill by itself, and the choice of another one took that away. A third one booked it again together
// with the next month. When the first one combines and its side stays, the payment is there and so is the command that
// made it: otherwise nobody could see in Activity where the payment comes from, or undo it.
func TestAPaymentThatStaysHasItsCommand(t *testing.T) {
	for _, undoes := range []bool{false, true} {
		homeBillStory(t, fmt.Sprintf("the next month is undone %v", undoes), 3, homePaidBill{}, func(r *homeRun) {
			books := func(ctx context.Context, h *apphost.Host) (kernel.Receipt, error) {
				posted, err := h.Recurring.PostDue(ctx)
				return posted.Receipt, err
			}
			r.must(0, "buys", homeBuy("both", "chk", "USD", "c7", 12_00, r.first))
			r.meet()
			settle := func(dev int, how settings.Resolution) {
				d := r.devs[dev]
				if st := d.sync(r.ctx); st != settings.SyncConflict {
					return
				}
				c, err := d.syncer.Conflict(r.ctx)
				d.must("conflict", err)
				d.must("choose", d.syncer.Resolve(r.ctx, c.ID, how))
			}
			r.must(0, "books it", books)
			r.differs(0, 2)
			settle(0, settings.ResolveCombine)
			settle(2, settings.ResolveHere)
			r.day += 31
			settle(1, settings.ResolveCombine)
			r.must(1, "books two months", books)
			r.differs(1)
			settle(1, settings.ResolveCombine)
			next := r.must(0, "books the next month", books)
			if undoes && !r.undo(0, next) {
				r.t.Fatal("the undo was refused")
			}
			r.differs(0)
			settle(0, settings.ResolveCombine)
			r.paymentsHaveTheirCommand(0)
			r.undosHaveTheirCommand(0)
			r.meet()
			for i := range r.devs {
				r.paymentsHaveTheirCommand(i)
				r.undosHaveTheirCommand(i)
			}
		})
	}
}

// paymentsHaveTheirCommand checks that the history of a device says who made each payment of a due date.
func (r *homeRun) paymentsHaveTheirCommand(dev int) {
	r.t.Helper()
	ds := r.devs[dev].data()
	for _, x := range ds.Transactions {
		if x.Source != domain.TxnSourceRecurring || x.Date.Before(r.first) {
			continue
		}
		if !slices.ContainsFunc(ds.AuditEntries, func(e auditlog.Entry) bool {
			return slices.ContainsFunc(e.Changes, func(c auditlog.RecordChange) bool { return c.ID == x.ID && c.Added() })
		}) {
			r.t.Errorf("device %c: no command made the payment %s of %s", 'a'+dev, x.Payee, x.Date.Format(time.DateOnly))
		}
	}
}

// undosHaveTheirCommand checks that the history of a device has the command of each Undo in it.
func (r *homeRun) undosHaveTheirCommand(dev int) {
	r.t.Helper()
	entries := r.devs[dev].data().AuditEntries
	for _, undo := range entries {
		for _, id := range undo.Undoes {
			if !slices.ContainsFunc(entries, func(e auditlog.Entry) bool { return e.ID == id }) {
				r.t.Errorf("device %c: the history has %s, and not the command that it undoes", 'a'+dev, undo.Command)
			}
		}
	}
}
