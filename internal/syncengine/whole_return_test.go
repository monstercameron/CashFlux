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
