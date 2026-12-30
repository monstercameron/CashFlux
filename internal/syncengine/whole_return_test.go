// SPDX-License-Identifier: MIT

package syncengine

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/auditlog"
	"github.com/monstercameron/CashFlux/internal/bills"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
)

// paperDevice is a household on which commands are done by hand, with the Activity entries and the
// changes that the app would record for them.
type paperDevice struct {
	t  *testing.T
	ds store.Dataset
}

var paperDay = time.Date(2026, 6, 15, 12, 0, 0, 0, time.UTC)

// do carries out one command and returns its changes. undoes is the command it takes back, or "".
func (p *paperDevice) do(id, command string, at time.Time, undoes string, change func(ds *store.Dataset)) []store.RecordChange {
	p.t.Helper()
	before := p.ds
	p.ds.Accounts, p.ds.Transactions, p.ds.Budgets = slices.Clone(before.Accounts), slices.Clone(before.Transactions), slices.Clone(before.Budgets)
	change(&p.ds)
	changes := changesBetween(p.t, before, p.ds)
	if was, is := before.KV[bills.PaidKey], p.ds.KV[bills.PaidKey]; was != is {
		c := store.RecordChange{Table: valueTable, ID: bills.PaidKey, After: p.raw(is)}
		if was != "" {
			c.Before = p.raw(was)
		}
		changes = append(changes, c)
	}
	entry := auditlog.Entry{ID: id, At: at, Action: "updated", Command: command}
	if undoes != "" {
		entry.Undoes = []string{undoes}
	}
	for _, c := range changes {
		r := auditlog.RecordChange{Table: c.Table, ID: c.ID, Before: string(c.Before), After: string(c.After)}
		if c.Table == valueTable && c.Before != nil { // the app writes no values for what is new
			r.Fields = []auditlog.FieldValues{{Before: c.Before, After: c.After}}
		}
		if c.Table == budgetTable && c.Before != nil && c.After != nil {
			r.Fields = p.fieldsOf(c)
		}
		entry.Changes = append(entry.Changes, r)
	}
	p.ds.AuditEntries = append(slices.Clone(before.AuditEntries), entry)
	return append(changes, store.RecordChange{Table: auditLogTable, ID: id, After: p.raw(entry)})
}

// fieldsOf are the parts of a record that a change made different.
func (p *paperDevice) fieldsOf(c store.RecordChange) (out []auditlog.FieldValues) {
	p.t.Helper()
	var was, is map[string]json.RawMessage
	if err := json.Unmarshal(c.Before, &was); err != nil {
		p.t.Fatal(err)
	}
	if err := json.Unmarshal(c.After, &is); err != nil {
		p.t.Fatal(err)
	}
	for _, k := range slices.Sorted(maps.Keys(joined(was, is))) {
		if string(was[k]) != string(is[k]) {
			out = append(out, auditlog.FieldValues{Key: k, Before: was[k], After: is[k]})
		}
	}
	return out
}

func (p *paperDevice) raw(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		p.t.Fatal(err)
	}
	return raw
}

// combine is Combine both on this device.
func (p *paperDevice) combine(other *paperDevice, waiting []store.RecordChange, now time.Time, colliding ...RecordKey) (store.Dataset, []string) {
	p.t.Helper()
	mine, err := store.Export(p.ds)
	if err != nil {
		p.t.Fatal(err)
	}
	theirs, err := store.Export(other.ds)
	if err != nil {
		p.t.Fatal(err)
	}
	raw, summary, _, err := mergeDatasetsWithChangesAt(mine, theirs, waiting, colliding, PreferLocal, now)
	if err != nil {
		p.t.Fatal(err)
	}
	ds, err := store.Import(raw)
	if err != nil {
		p.t.Fatal(err)
	}
	var dropped []string
	for _, e := range summary.Dropped {
		dropped = append(dropped, e.ID)
	}
	slices.Sort(dropped)
	return ds, dropped
}

func activityOf(ds store.Dataset) []string {
	var ids []string
	for _, e := range ds.AuditEntries {
		ids = append(ids, e.ID)
	}
	slices.Sort(ids)
	return ids
}

func paperPayment(id, account string, minor int64) domain.Transaction {
	return domain.Transaction{ID: id, AccountID: account, Date: paperDay, Amount: money.New(-minor, "USD"), Payee: "Rent"}
}

const (
	noMarks  = `{"recurring:old|2026-01-01":1}`
	oneMark  = `{"recurring:old|2026-01-01":1,"recurring:rent|2026-06-01":2}`
	rentMark = "recurring:rent"
)

func payRent(minor int64) func(ds *store.Dataset) {
	return func(ds *store.Dataset) {
		ds.Transactions = append(ds.Transactions, paperPayment("rent-june", "checking", minor))
		ds.KV = map[string]string{bills.PaidKey: oneMark}
	}
}

func takeRentBack(ds *store.Dataset) {
	ds.Transactions = nil
	ds.KV = map[string]string{bills.PaidKey: noMarks}
}

func paperPair(t *testing.T) (phone, laptop *paperDevice) {
	base := household()
	base.KV = map[string]string{bills.PaidKey: noMarks}
	return &paperDevice{t, base}, &paperDevice{t, base}
}

// Another choice dropped the phone's payment of the rent. The phone undid that payment, which waits, and
// the laptop paid the rent anew. When the phone's work wins, its payment comes back only to be undone:
// neither the payment nor its paid mark is there.
func TestAPaymentThatComesBackUndoneLeavesNoPaidMark(t *testing.T) {
	phone, laptop := paperPair(t)
	phone.do("dropped", "recurring.pay", paperDay, "", payRent(1200))
	waiting := phone.do("undo", "recurring.pay.undo", paperDay.Add(2*time.Hour), "dropped", takeRentBack)
	laptop.do("anew", "recurring.pay", paperDay.Add(time.Hour), "", payRent(1300))

	got, dropped := phone.combine(laptop, waiting, paperDay, RecordKey{Table: transactionTable, ID: "rent-june"})
	if len(got.Transactions) != 0 || strings.Contains(got.KV[bills.PaidKey], rentMark) {
		t.Errorf("payments %v with the marks %s, want neither", amountsOf(got), got.KV[bills.PaidKey])
	}
	if want := []string{"anew"}; !slices.Equal(dropped, want) {
		t.Errorf("named as lost: %v, want %v", dropped, want)
	}
}

// Another choice had dropped the payment of the rent that the phone made and undid. The phone sent its
// work again, so what waits begins and ends without the payment and its mark. Then a third device brought
// the payment back. The undo of the phone counts, and it takes the paid mark off as well.
func TestAnUndoThatWasSentAgainTakesTheMarkOffThatCameBack(t *testing.T) {
	phone, laptop := paperPair(t)
	waiting := phone.do("pay", "recurring.pay", paperDay, "", payRent(1200))
	waiting = append(waiting, phone.do("undo", "recurring.pay.undo", paperDay.Add(time.Hour), "pay", takeRentBack)...)
	waiting = slices.DeleteFunc(waiting, func(c store.RecordChange) bool { return c.Table == transactionTable })
	laptop.do("pay", "recurring.pay", paperDay, "", payRent(1200))

	got, dropped := phone.combine(laptop, waiting, paperDay)
	if len(got.Transactions) != 0 || strings.Contains(got.KV[bills.PaidKey], rentMark) || len(dropped) != 0 {
		t.Errorf("payments %v with the marks %s, and named as lost %v, want nothing of these", amountsOf(got), got.KV[bills.PaidKey], dropped)
	}
}

// The phone paid a bill, undid that and put it back. In the meantime another choice kept the same payment
// of the laptop in place of the phone's. The bill was paid once, and Activity says so once.
func TestAPaymentThatWasPutBackIsNotInActivityTwice(t *testing.T) {
	phone, laptop := paperPair(t)
	phone.do("by-phone", "recurring.pay", paperDay, "", payRent(1200))
	laptop.do("by-laptop", "recurring.pay", paperDay.Add(time.Hour), "", payRent(1200))
	waiting := phone.do("undo", "recurring.pay.undo", paperDay.Add(2*time.Hour), "by-phone", takeRentBack)
	waiting = append(waiting, phone.do("again", "recurring.pay.undo.undo", paperDay.Add(3*time.Hour), "undo", payRent(1200))...)

	got, dropped := phone.combine(laptop, waiting, paperDay)
	paid := 0
	for _, e := range got.AuditEntries {
		if e.Command == "recurring.pay" {
			paid++
		}
	}
	if len(got.Transactions) != 1 || paid != 1 || len(dropped) != 0 {
		t.Errorf("payments %v with Activity %v, and named as lost %v", amountsOf(got), activityOf(got), dropped)
	}
}

// The phone was away for more than a year. It still has budget money that was moved before that and that
// another choice took back, and neither device has the command any more. The laptop moved money of one of
// these budgets since. Both halves of the old move stay or go, and what the laptop moved is whole.
func TestAnOldBudgetMoveWithoutItsCommandDoesNotStayByHalf(t *testing.T) {
	phone, laptop := paperPair(t)
	boost := func(ds *store.Dataset, id, period string, minor int64) {
		i := slices.IndexFunc(ds.Budgets, func(b domain.Budget) bool { return b.ID == id })
		boosts := maps.Clone(ds.Budgets[i].PeriodBoosts)
		if boosts == nil {
			boosts = map[string]int64{}
		}
		boosts[period] += minor
		ds.Budgets[i].PeriodBoosts = boosts
	}
	for _, device := range []*paperDevice{phone, laptop} {
		device.ds.Budgets = nil
		for _, id := range []string{"food", "fun", "home", "pets", "play"} {
			device.ds.Budgets = append(device.ds.Budgets, domain.Budget{ID: id, Name: id, Limit: money.New(50000, "USD"), Period: domain.PeriodMonthly})
		}
	}
	boost(&phone.ds, "food", "2025-01-01", -104)
	boost(&phone.ds, "home", "2025-01-01", 104)
	phone.do("by-phone", "budgets.cover", paperDay, "", func(ds *store.Dataset) {
		boost(ds, "pets", "2026-06-01", -300)
		boost(ds, "play", "2026-06-01", 300)
	})
	laptop.do("by-laptop", "budgets.cover", paperDay.Add(time.Hour), "", func(ds *store.Dataset) {
		boost(ds, "food", "2026-06-01", -125)
		boost(ds, "fun", "2026-06-01", 125)
	})

	got, dropped := phone.combine(laptop, nil, paperDay.Add(2*time.Hour))
	perPeriod, moved := map[string]int64{}, map[string]int64{}
	for _, b := range got.Budgets {
		for period, minor := range b.PeriodBoosts {
			perPeriod[period] += minor
			moved[b.ID] += minor
		}
	}
	for period, sum := range perPeriod {
		if sum != 0 {
			t.Errorf("%s has %d that nobody gave it: %v", period, sum, moved)
		}
	}
	if moved["fun"] != 125 || moved["play"] != 300 || len(dropped) != 0 {
		t.Errorf("the new moves are not whole: %v, and named as lost %v", moved, dropped)
	}
}

// The other way round: the phone sent its payment again when the server had lost it. A third device brought
// the payment back, and the laptop undid it. The mark that waits on the phone goes with the payment.
func TestAnUndoOfTheOtherDeviceTakesTheMarkOffThatWaits(t *testing.T) {
	phone, laptop := paperPair(t)
	waiting := phone.do("pay", "recurring.pay", paperDay, "", payRent(1200))
	laptop.do("pay", "recurring.pay", paperDay, "", payRent(1200))
	laptop.do("undo", "recurring.pay.undo", paperDay.Add(time.Hour), "pay", takeRentBack)
	waiting = slices.DeleteFunc(waiting, func(c store.RecordChange) bool { return c.Table == transactionTable })
	waiting = append(waiting, phone.do("other", "transactions.add", paperDay.Add(2*time.Hour), "", func(ds *store.Dataset) {
		ds.Transactions = append(ds.Transactions, paperPayment("other", "checking", 300))
	})...)

	got, _ := phone.combine(laptop, waiting, paperDay)
	_, paid := amountsOf(got)["rent-june"]
	if paid != strings.Contains(got.KV[bills.PaidKey], rentMark) {
		t.Errorf("payments %v with the marks %s", amountsOf(got), got.KV[bills.PaidKey])
	}
}

// Both devices did the same move and undid it, the phone twice and the laptop once more without undoing.
// Another choice had dropped the first move of the phone, whose undo still waits. One undone move of the
// laptop is the match of one of the phone's and not of both, so Activity has no undo without its move.
func TestAWaitingUndoComesWithItsCommand(t *testing.T) {
	phone, laptop := paperPair(t)
	move := func(ds *store.Dataset) {
		ds.Transactions = append(ds.Transactions, paperPayment("move", "checking", 500))
	}
	back := func(ds *store.Dataset) { ds.Transactions = nil }
	phone.do("first", "accounts.transfer", paperDay, "", move)
	waiting := phone.do("undo-first", "accounts.transfer.undo", paperDay.Add(time.Minute), "first", back)
	waiting = append(waiting, phone.do("second", "accounts.transfer", paperDay.Add(2*time.Minute), "", move)...)
	waiting = append(waiting, phone.do("undo-second", "accounts.transfer.undo", paperDay.Add(3*time.Minute), "second", back)...)
	laptop.do("theirs", "accounts.transfer", paperDay.Add(time.Hour), "", move)
	laptop.do("undo-theirs", "accounts.transfer.undo", paperDay.Add(2*time.Hour), "theirs", back)
	laptop.do("again", "accounts.transfer", paperDay.Add(3*time.Hour), "", move)

	got, dropped := phone.combine(laptop, waiting, paperDay)
	for _, e := range got.AuditEntries {
		for _, id := range e.Undoes {
			if !slices.Contains(activityOf(got), id) {
				t.Errorf("Activity %v has %s, but not the %s that it undid", activityOf(got), e.ID, id)
			}
		}
	}
	if there := len(got.Transactions) > 0; there != slices.Contains(activityOf(got), "again") || there == slices.Contains(dropped, "again") {
		t.Errorf("payments %v with Activity %v, and named as lost %v", amountsOf(got), activityOf(got), dropped)
	}
}

// The phone was away for more than a year and has no list of its changes any more. The laptop paid the
// same bill and undid that. The payment goes, so its paid mark goes too.
func TestAnUndoneBillLosesItsMarkWithoutAListOfChanges(t *testing.T) {
	phone, laptop := paperPair(t)
	phone.do("by-phone", "recurring.pay", paperDay, "", payRent(1200))
	laptop.do("by-laptop", "recurring.pay", paperDay.Add(time.Hour), "", payRent(1200))
	laptop.do("undo", "recurring.pay.undo", paperDay.Add(2*time.Hour), "by-laptop", takeRentBack)

	got, _ := phone.combine(laptop, nil, paperDay.AddDate(2, 0, 0))
	if paid := len(got.Transactions) > 0; paid != strings.Contains(got.KV[bills.PaidKey], rentMark) {
		t.Errorf("payments %v with the marks %s", amountsOf(got), got.KV[bills.PaidKey])
	}
}

// An account that the laptop removed stays, because the phone still used it. An older payment on it,
// which another choice had dropped, comes back with the account. Its command comes back too.
func TestAPaymentThatComesBackWithItsAccountIsNotNamedAsLost(t *testing.T) {
	phone, laptop := paperPair(t)
	spare := func(ds *store.Dataset) { ds.Accounts = append(ds.Accounts, accountOf("spare")) }
	spare(&phone.ds)
	spare(&laptop.ds)
	add := func(id string) func(ds *store.Dataset) {
		return func(ds *store.Dataset) { ds.Transactions = append(ds.Transactions, paperPayment(id, "spare", 500)) }
	}
	phone.do("dropped", "transactions.add", paperDay, "", add("first"))
	waiting := phone.do("add", "transactions.add", paperDay.Add(time.Hour), "", add("second"))
	laptop.do("remove", "accounts.remove", paperDay, "", func(ds *store.Dataset) { ds.Accounts = ds.Accounts[:2] })

	got, dropped := phone.combine(laptop, waiting, paperDay)
	_, first := amountsOf(got)["first"]
	if !first || !slices.Contains(activityOf(got), "dropped") || slices.Contains(dropped, "dropped") {
		t.Errorf("payments %v, Activity %v, named as lost %v", amountsOf(got), activityOf(got), dropped)
	}
}

// The phone removed an account, undid that and put it back, while the laptop used the account. The
// account stays, and Activity has no undo of a removal that is not in it.
func TestAKeptAccountTakesTheUndoOfItsRemovalAlong(t *testing.T) {
	phone, laptop := paperPair(t)
	remove := func(ds *store.Dataset) { ds.Accounts = ds.Accounts[:1] }
	restore := func(ds *store.Dataset) { ds.Accounts = append(ds.Accounts, accountOf("savings")) }
	waiting := phone.do("remove", "accounts.remove", paperDay, "", remove)
	waiting = append(waiting, phone.do("undo", "accounts.remove.undo", paperDay.Add(time.Minute), "remove", restore)...)
	waiting = append(waiting, phone.do("again", "accounts.remove.undo.undo", paperDay.Add(2*time.Minute), "undo", remove)...)
	laptop.do("use", "transactions.add", paperDay, "", func(ds *store.Dataset) {
		ds.Transactions = append(ds.Transactions, paperPayment("used", "savings", 700))
	})

	got, _ := phone.combine(laptop, waiting, paperDay)
	if len(got.Accounts) != 2 {
		t.Fatalf("accounts: %v", got.Accounts)
	}
	if ids := activityOf(got); !slices.Equal(ids, []string{"use"}) {
		t.Errorf("Activity has %v, want only the payment", ids)
	}
}

// The phone was away for more than a year and has changes that wait. The laptop's command from the same
// time is still in Activity, and the phone cannot have cleared it, so it is work of the other device as
// always: when the phone's edit of one payment wins, it does not lose a part of itself unnamed.
func TestACommandFromBeforeALongAbsenceIsStillWhole(t *testing.T) {
	phone, laptop := paperPair(t)
	two := []domain.Transaction{paperPayment("one", "checking", 100), paperPayment("two", "checking", 200)}
	phone.ds.Transactions, laptop.ds.Transactions = two, two
	laptop.do("both", "transactions.change", paperDay, "", func(ds *store.Dataset) {
		ds.Transactions[0].Tags, ds.Transactions[1].Tags = []string{"trip"}, []string{"trip"}
	})
	waiting := phone.do("edit", "transactions.edit", paperDay.Add(time.Hour), "", func(ds *store.Dataset) { ds.Transactions[0].Note = "mine" })

	got, dropped := phone.combine(laptop, waiting, paperDay.AddDate(1, 2, 0), RecordKey{Table: transactionTable, ID: "one"})
	for _, x := range got.Transactions {
		if len(x.Tags) != 0 {
			t.Errorf("payment %s kept its part of a change that is not whole: %v", x.ID, x.Tags)
		}
	}
	if want := []string{"both"}; !slices.Equal(dropped, want) {
		t.Errorf("named as lost: %v, want %v", dropped, want)
	}
}

// Both devices paid the same bill, and theirs are the first paid marks ever. The marks were written at
// other moments, but the payment is there, so it is not named as lost.
func TestTheFirstPaidBillIsNotNamedAsLostWhenTheOtherDeviceHasIt(t *testing.T) {
	phone, laptop := &paperDevice{t, household()}, &paperDevice{t, household()}
	phone.do("by-phone", "recurring.pay", paperDay, "", payRent(1200))
	laptop.do("by-laptop", "recurring.pay", paperDay.Add(time.Hour), "", func(ds *store.Dataset) {
		payRent(1200)(ds)
		ds.KV = map[string]string{bills.PaidKey: noMarks}
	})
	if dropped, _ := DroppedAuditEntries(phone.ds, laptop.ds, paperDay); len(dropped) != 0 {
		t.Errorf("named as lost: %v", dropped)
	}
}

// The first bill ever was paid and the payment undone. Then both devices paid it again, the laptop with a
// clock that was set back, and the phone's payment gave way to the laptop's while the phone was away. The
// laptop's payment is the same work, so the phone's is not named as lost when it combines something else.
func TestABillThatWasPaidAgainUnderAClockSetBackIsNotNamedAsLost(t *testing.T) {
	pay := func(p *paperDevice, id string, at time.Time) {
		p.do(id, "recurring.pay", at, "", func(ds *store.Dataset) {
			ds.Transactions = append(ds.Transactions, paperPayment("rent-june", "checking", 1200))
			ds.KV = map[string]string{bills.PaidKey: `{"recurring:rent|2026-06-01":2}`}
		})
		changes := p.ds.AuditEntries[len(p.ds.AuditEntries)-1].Changes
		for i, c := range changes {
			if c.Table == valueTable { // of what is new the app keeps only the check
				changes[i].After = plainRecordCheck(json.RawMessage(c.After))
			}
		}
	}
	first := &paperDevice{t, household()}
	pay(first, "first", paperDay)
	first.do("first-undone", "recurring.pay.undo", paperDay.Add(time.Minute), "first", func(ds *store.Dataset) {
		ds.Transactions, ds.KV = nil, nil
	})
	phone, laptop := &paperDevice{t, first.ds}, &paperDevice{t, first.ds}
	pay(phone, "by-phone", paperDay.Add(time.Hour))
	pay(laptop, "by-laptop", paperDay.Add(-5*time.Hour))

	waiting := phone.do("savings", "accounts.edit", paperDay.Add(2*time.Hour), "", func(ds *store.Dataset) {
		ds.Accounts[0].Name = "Everyday"
	})
	ds, dropped := phone.combine(laptop, waiting, paperDay.Add(3*time.Hour))
	if len(dropped) != 0 {
		t.Errorf("named as lost: %v, want nothing", dropped)
	}
	if len(ds.Transactions) != 1 || !strings.Contains(ds.KV[bills.PaidKey], rentMark) {
		t.Errorf("the bill is not paid once: %v, marks %q", ds.Transactions, ds.KV[bills.PaidKey])
	}
}

// The laptop undid the payment of a bill from an account and then removed the account, which the phone
// still used. The account stays for what the phone did. The payment that the laptop undid stays away.
func TestAnAccountThatStaysDoesNotBringBackWhatWasUndone(t *testing.T) {
	phone, laptop := paperPair(t)
	spare := func(ds *store.Dataset) { ds.Accounts = append(ds.Accounts, accountOf("spare")) }
	pay := func(ds *store.Dataset) {
		ds.Transactions = append(ds.Transactions, paperPayment("rent-june", "spare", 1200))
		ds.KV = map[string]string{bills.PaidKey: oneMark}
	}
	for _, p := range []*paperDevice{phone, laptop} {
		spare(&p.ds)
		p.do("paid", "recurring.pay", paperDay, "", pay)
	}
	waiting := phone.do("add", "transactions.add", paperDay.Add(time.Hour), "", func(ds *store.Dataset) {
		ds.Transactions = append(ds.Transactions, paperPayment("second", "spare", 500))
	})
	laptop.do("undo", "recurring.pay.undo", paperDay.Add(time.Hour), "paid", takeRentBack)
	laptop.do("remove", "accounts.remove", paperDay.Add(2*time.Hour), "", func(ds *store.Dataset) { ds.Accounts = ds.Accounts[:2] })

	got, dropped := phone.combine(laptop, waiting, paperDay)
	if want := map[string]int64{"second": -500}; !maps.Equal(amountsOf(got), want) || strings.Contains(got.KV[bills.PaidKey], rentMark) {
		t.Errorf("payments %v with the marks %s, want %v", amountsOf(got), got.KV[bills.PaidKey], want)
	}
	if len(got.Accounts) != 3 {
		t.Errorf("accounts: %v, want the spare one too", got.Accounts)
	}
	if want := []string{"add", "paid", "undo"}; !slices.Equal(activityOf(got), want) || !slices.Equal(dropped, []string{"remove"}) {
		t.Errorf("Activity has %v and named as lost are %v", activityOf(got), dropped)
	}
}

// Both devices undid the same payment of the rent, and the laptop then paid the rent anew. The mark that
// the phone took off is the old one: the new payment keeps its own.
func TestABillThatBothUndidAndOnePaidAgainIsMarkedAsPaid(t *testing.T) {
	phone, laptop := paperPair(t)
	phone.do("paid", "recurring.pay", paperDay, "", payRent(1200))
	laptop.ds = phone.ds
	waiting := phone.do("undo-here", "recurring.pay.undo", paperDay.Add(time.Hour), "paid", takeRentBack)
	laptop.do("undo-there", "recurring.pay.undo", paperDay.Add(time.Hour), "paid", takeRentBack)
	laptop.do("anew", "recurring.pay", paperDay.Add(2*time.Hour), "", payRent(1300))

	got, dropped := phone.combine(laptop, waiting, paperDay, RecordKey{Table: transactionTable, ID: "rent-june"})
	if want := map[string]int64{"rent-june": -1300}; !maps.Equal(amountsOf(got), want) || !strings.Contains(got.KV[bills.PaidKey], rentMark) {
		t.Errorf("payments %v with the marks %s, want %v and its mark", amountsOf(got), got.KV[bills.PaidKey], want)
	}
	if len(dropped) != 0 {
		t.Errorf("named as lost: %v", dropped)
	}
}

// Another choice dropped a payment that the phone still has. The phone undid it and put it back, while the
// laptop did something else. The payment comes back with its command and its paid mark.
func TestADroppedPaymentThatWasUndoneAndPutBackComesBackWhole(t *testing.T) {
	phone, laptop := paperPair(t)
	phone.do("dropped", "recurring.pay", paperDay, "", payRent(1200))
	waiting := phone.do("undo", "recurring.pay.undo", paperDay.Add(time.Hour), "dropped", takeRentBack)
	waiting = append(waiting, phone.do("back", "recurring.pay.undo.undo", paperDay.Add(2*time.Hour), "undo", payRent(1200))...)
	laptop.do("other", "transactions.add", paperDay.Add(time.Hour), "", func(ds *store.Dataset) {
		ds.Transactions = append(ds.Transactions, paperPayment("lunch", "savings", 700))
	})

	got, dropped := phone.combine(laptop, waiting, paperDay)
	paid := amountsOf(got)["rent-june"] != 0
	if marked := strings.Contains(got.KV[bills.PaidKey], rentMark); !paid || !marked || !slices.Contains(activityOf(got), "dropped") || len(dropped) != 0 {
		t.Errorf("payments %v, marks %s, Activity %v, named as lost %v", amountsOf(got), got.KV[bills.PaidKey], activityOf(got), dropped)
	}
}

// The phone was away for long and has no list of its changes. It still has a tag from more than a year
// ago, which another choice took off on the laptop, and which the laptop gave again. The phone's own edit
// of one of these payments wins, so the laptop's command goes. The phone has the same tags, so nothing is
// lost.
func TestWorkThatThePhoneHasFromLongAgoIsNotNamedAsLost(t *testing.T) {
	phone, laptop := paperPair(t)
	two := []domain.Transaction{paperPayment("one", "checking", 100), paperPayment("two", "checking", 200)}
	phone.ds.Transactions, laptop.ds.Transactions = two, two
	tag := func(ds *store.Dataset) {
		ds.Transactions[0].Tags, ds.Transactions[1].Tags = []string{"trip"}, []string{"trip"}
	}
	phone.do("long-ago", "transactions.change", paperDay, "", tag)
	phone.do("edit", "transactions.edit", paperDay.AddDate(1, 1, 0), "", func(ds *store.Dataset) { ds.Transactions[0].Note = "mine" })
	laptop.do("again", "transactions.change", paperDay.AddDate(1, 0, 0), "", tag)

	got, dropped := phone.combine(laptop, nil, paperDay.AddDate(1, 2, 0))
	for _, x := range got.Transactions {
		if !slices.Equal(x.Tags, []string{"trip"}) {
			t.Errorf("payment %s has the tags %v", x.ID, x.Tags)
		}
	}
	if len(dropped) != 0 {
		t.Errorf("named as lost: %v", dropped)
	}
}

// The same the other way round: the laptop has the old command, and what it did since has lost its
// values, so that the phone's gives way.
func TestWorkThatTheLaptopHasFromLongAgoIsNotNamedAsLost(t *testing.T) {
	phone, laptop := paperPair(t)
	two := []domain.Transaction{paperPayment("one", "checking", 100), paperPayment("two", "checking", 200)}
	phone.ds.Transactions, laptop.ds.Transactions = two, two
	tag := func(ds *store.Dataset) {
		ds.Transactions[0].Tags, ds.Transactions[1].Tags = []string{"trip"}, []string{"trip"}
	}
	laptop.do("long-ago", "transactions.change", paperDay, "", tag)
	laptop.do("edit", "transactions.edit", paperDay.AddDate(1, 0, 0), "", func(ds *store.Dataset) { ds.Transactions[0].Note = "theirs" })
	laptop.ds.AuditEntries[1] = laptop.ds.AuditEntries[1].WithoutValues()
	phone.do("again", "transactions.change", paperDay.AddDate(1, 1, 0), "", tag)

	got, dropped := phone.combine(laptop, nil, paperDay.AddDate(1, 2, 0))
	for _, x := range got.Transactions {
		if !slices.Equal(x.Tags, []string{"trip"}) {
			t.Errorf("payment %s has the tags %v", x.ID, x.Tags)
		}
	}
	if len(dropped) != 0 {
		t.Errorf("named as lost: %v", dropped)
	}
}

// Both people deleted the same payment, the other one more than a year ago. The phone hears of that only
// now, while its own removal still waits. The payment is gone as both wanted, so nothing is lost.
func TestWhatBothRemovedIsNotNamedAsLostAfterAYear(t *testing.T) {
	phone, laptop := paperPair(t)
	one := []domain.Transaction{paperPayment("one", "checking", 100)}
	phone.ds.Transactions, laptop.ds.Transactions = one, one
	remove := func(ds *store.Dataset) { ds.Transactions = nil }
	laptop.do("long-ago", "transactions.remove", paperDay, "", remove)
	waiting := phone.do("now", "transactions.remove", paperDay.AddDate(1, 6, 0), "", remove)

	got, dropped := phone.combine(laptop, waiting, paperDay.AddDate(1, 6, 0))
	if len(got.Transactions) != 0 || len(dropped) != 0 {
		t.Errorf("payments %v, named as lost %v, want neither", amountsOf(got), dropped)
	}
}

// The laptop gave two payments a tag, undid that and gave it again. The phone gave the same tag later and
// wrote a note. The tags stay, so the first try of the laptop and its undo are no loss.
func TestWhatWasUndoneAndDoneAgainIsNotNamedAsLost(t *testing.T) {
	phone, laptop := paperPair(t)
	two := []domain.Transaction{paperPayment("one", "checking", 100), paperPayment("two", "checking", 200)}
	phone.ds.Transactions, laptop.ds.Transactions = two, slices.Clone(two)
	tags := func(names ...string) func(ds *store.Dataset) {
		return func(ds *store.Dataset) { ds.Transactions[0].Tags, ds.Transactions[1].Tags = names, names }
	}
	laptop.do("first", "transactions.change", paperDay, "", tags("trip"))
	laptop.do("undo", "transactions.change.undo", paperDay.Add(time.Hour), "first", tags())
	laptop.do("again", "transactions.change", paperDay.Add(2*time.Hour), "", tags("trip"))
	waiting := phone.do("same", "transactions.change", paperDay.Add(3*time.Hour), "", tags("trip"))
	waiting = append(waiting, phone.do("note", "transactions.edit", paperDay.Add(4*time.Hour), "", func(ds *store.Dataset) { ds.Transactions[0].Note = "mine" })...)

	got, dropped := phone.combine(laptop, waiting, paperDay)
	for _, x := range got.Transactions {
		if !slices.Equal(x.Tags, []string{"trip"}) {
			t.Errorf("payment %s has the tags %v", x.ID, x.Tags)
		}
	}
	if slices.Contains(activityOf(got), "undo") || len(dropped) != 0 {
		t.Errorf("Activity %v, named as lost %v, want no undo and nothing lost", activityOf(got), dropped)
	}
}

// Both devices paid the rent in the same way, and the server had the marks of the laptop when the phone
// began to wait. So what waits on the phone says nothing of the marks. Then the laptop undid its payment.
// The payment of the phone wins, and its paid mark is there with it.
func TestAWaitingPaymentHasItsMarkWhenTheSamePaymentElsewhereWasUndone(t *testing.T) {
	phone, laptop := paperPair(t)
	waiting := phone.do("mine", "recurring.pay", paperDay, "", payRent(1200))
	for i, c := range waiting {
		if c.ID == bills.PaidKey {
			waiting[i].Before = c.After
		}
	}
	laptop.do("theirs", "recurring.pay", paperDay.Add(time.Hour), "", payRent(1200))
	laptop.do("undo", "recurring.pay.undo", paperDay.Add(2*time.Hour), "theirs", takeRentBack)

	got, dropped := phone.combine(laptop, waiting, paperDay, RecordKey{Table: transactionTable, ID: "rent-june"})
	if len(got.Transactions) != 1 || !strings.Contains(got.KV[bills.PaidKey], rentMark) {
		t.Errorf("payments %v with the marks %s, named as lost %v", amountsOf(got), got.KV[bills.PaidKey], dropped)
	}
}

// The laptop paid the rent, and the values of that were cleared since, so the phone's own payment of it
// gives way. The waiting list of the phone already begins with the marks of the server. The rent stays
// marked as paid.
func TestAMarkOfTheServerStaysWhenThePaymentHereGivesWay(t *testing.T) {
	phone, laptop := paperPair(t)
	laptop.do("theirs", "recurring.pay", paperDay, "", payRent(1200))
	laptop.ds.AuditEntries[0] = laptop.ds.AuditEntries[0].WithoutValues()
	waiting := phone.do("mine", "recurring.pay", paperDay.Add(time.Hour), "", payRent(1300))
	waiting = append(waiting, phone.do("other", "tasks.dismiss", paperDay.Add(2*time.Hour), "", func(ds *store.Dataset) {
		ds.KV = maps.Clone(ds.KV)
		ds.KV[bills.PaidKey] = `{"recurring:gas|2026-06-01":3,"recurring:old|2026-01-01":1,"recurring:rent|2026-06-01":2}`
	})...)
	for i, c := range waiting {
		if c.ID == bills.PaidKey && i < 4 {
			waiting[i].Before = c.After
		}
	}

	got, dropped := phone.combine(laptop, waiting, paperDay)
	if amountsOf(got)["rent-june"] != -1200 || !strings.Contains(got.KV[bills.PaidKey], rentMark) || !slices.Equal(dropped, []string{"mine"}) {
		t.Errorf("payments %v with the marks %s, named as lost %v", amountsOf(got), got.KV[bills.PaidKey], dropped)
	}
}

// The app of the phone booked two bills at once, the first paid marks it ever had, one of them on the very
// day. Activity keeps no values of a first list. Since then the marks were joined with the ones of the
// laptop, which booked the same bills an hour later, so the server had them when the phone began to wait.
// The phone's booking stays, and both bills are marked as paid.
func TestTheFirstMarksOfSeveralBillsStayWithTheirPayments(t *testing.T) {
	phone, laptop := &paperDevice{t, household()}, &paperDevice{t, household()}
	const old = `{"recurring:old|2026-01-01":1}`
	today, before := time.Date(2026, time.June, 15, 0, 0, 0, 0, time.UTC), time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	marks := func(raw string, at time.Time) string {
		for id, due := range map[string]time.Time{"gas": before, "rent": today} {
			var err error
			if raw, err = bills.MarkPaid(raw, bills.RecurringBill(id), due, bills.PaidAt(at, due)); err != nil {
				t.Fatal(err)
			}
		}
		return raw
	}
	book := func(raw string, at time.Time, change func(ds *store.Dataset)) func(ds *store.Dataset) {
		return func(ds *store.Dataset) {
			ds.Transactions = append(ds.Transactions, paperPayment("gas-june", "checking", 300), paperPayment("rent-june", "checking", 1200))
			ds.KV = map[string]string{bills.PaidKey: marks(raw, at)}
			change(ds)
		}
	}
	at := paperDay.Add(3 * time.Hour)
	waiting := phone.do("mine", "recurring.postDue", at, "", book("", at, func(*store.Dataset) {}))
	entry := &phone.ds.AuditEntries[0]
	for i, c := range entry.Changes {
		if c.ID == bills.PaidKey { // as the app writes it: a hash, and no values
			raw, err := marshalKVString(phone.ds.KV[bills.PaidKey])
			if err != nil {
				t.Fatal(err)
			}
			entry.Changes[i].After = plainRecordCheck(raw)
		}
	}
	for id, due := range map[string]time.Time{"gas": before, "rent": today} {
		entry.Changes = append(entry.Changes, auditlog.RecordChange{Table: valueTable, ID: bills.BookedKey(id, due), After: "booked"})
	}
	waiting = slices.DeleteFunc(waiting, func(c store.RecordChange) bool { return c.ID != "mine" })
	waiting[0].After = phone.raw(*entry)
	laptop.ds.KV = map[string]string{bills.PaidKey: old}
	laptop.do("theirs", "recurring.postDue", at.Add(time.Hour), "", book(old, at.Add(time.Hour), func(ds *store.Dataset) { ds.Transactions[0].Note = "by the laptop" }))
	phone.ds.KV = laptop.ds.KV

	got, dropped := phone.combine(laptop, waiting, paperDay)
	if paid := got.KV[bills.PaidKey]; len(got.Transactions) != 2 || !strings.Contains(paid, rentMark) || !strings.Contains(paid, "recurring:gas") {
		t.Errorf("payments %v with the marks %s, named as lost %v", amountsOf(got), paid, dropped)
	}
}

// Both devices had the payment of the rent. The phone undid it, and Activity has cleared the values of that
// undo since. It still names the due date whose booking it took away, so the paid mark on the laptop goes
// together with the payment.
func TestAnUndoWithoutItsValuesTakesTheMarkOff(t *testing.T) {
	phone, laptop := paperPair(t)
	due := time.Date(2026, time.June, 1, 0, 0, 0, 0, time.UTC)
	for _, device := range []*paperDevice{phone, laptop} {
		device.do("pay", "recurring.pay", paperDay, "", payRent(1200))
	}
	phone.do("undo", "recurring.pay.undo", paperDay.Add(time.Hour), "pay", takeRentBack)
	undo := &phone.ds.AuditEntries[1]
	undo.Changes = append(undo.Changes, auditlog.RecordChange{Table: valueTable, ID: bills.BookedKey("rent", due), Before: "booked"})
	*undo = undo.WithoutValues()

	got, dropped := phone.combine(laptop, nil, paperDay.AddDate(0, 4, 0))
	if len(got.Transactions) != 0 || strings.Contains(got.KV[bills.PaidKey], rentMark) || len(dropped) != 0 {
		t.Errorf("payments %v with the marks %s, named as lost %v, want none of these", amountsOf(got), got.KV[bills.PaidKey], dropped)
	}
}
