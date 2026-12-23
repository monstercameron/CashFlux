// SPDX-License-Identifier: MIT

package apphost

import (
	"encoding/json"
	"io"
	"reflect"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/syncstate"
)

type recordKey struct{ table, id string }

// syncServer has the last version of every record that was sent.
type syncServer map[recordKey]string

// syncedDevice has a household of its own and converts debts the way the app does when it opens.
type syncedDevice struct {
	app   *appstate.App
	host  *Host
	sent  syncServer // what the server and this device agreed on last
	round syncstate.FirstRound
	now   time.Time
}

func newDevice(t *testing.T, household []byte) *syncedDevice {
	t.Helper()
	app, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.ImportJSON(household); err != nil {
		t.Fatal(err)
	}
	host, err := New(app, Options{})
	if err != nil {
		t.Fatal(err)
	}
	d := &syncedDevice{app: app, host: host, now: today()}
	d.sent = d.records(t)
	d.round = syncstate.FirstRound{Patience: 30 * time.Second, Now: func() time.Time { return d.now }}
	return d
}

func (d *syncedDevice) records(t *testing.T) syncServer {
	t.Helper()
	out := syncServer{}
	add := func(table, id string, record any) {
		raw, err := json.Marshal(record)
		if err != nil {
			t.Fatal(err)
		}
		out[recordKey{table, id}] = string(raw)
	}
	for _, a := range d.app.Accounts() {
		add("accounts", a.ID, a)
	}
	for _, r := range d.app.Transactions() {
		add("transactions", r.ID, r)
	}
	return out
}

// open is what happens after the app was opened: it waits for the first round, and after 31 seconds
// without an answer it goes on.
func (d *syncedDevice) open(t *testing.T) {
	t.Helper()
	if d.round.Wait(string(syncstate.PhaseSyncing)) != 30*time.Second {
		t.Fatal("does not wait")
	}
	d.now = d.now.Add(31 * time.Second)
	if d.round.Wait(string(syncstate.PhaseSyncing)) != 0 || d.round.Heard() {
		t.Fatal("still waiting, or heard something")
	}
	d.repair(t, accounts.DebtUndecided)
}

// sync sends what changed here, fetches the rest and converts what can be by now.
func (d *syncedDevice) sync(t *testing.T, server syncServer) {
	t.Helper()
	for key, raw := range d.records(t) {
		if d.sent[key] != raw {
			server[key] = raw
		}
	}
	var changes []store.RecordChange
	mine := d.records(t)
	for key, raw := range server {
		if mine[key] != raw {
			changes = append(changes, store.RecordChange{Table: key.table, ID: key.id, After: json.RawMessage(raw)})
		}
	}
	if err := d.app.Store().ReplayChanges(changes); err != nil {
		t.Fatal(err)
	}
	d.sent = d.records(t)
	d.round.Note(syncstate.PhaseSynced)
	d.repair(t, accounts.DebtUndecided)
}

// repair converts every debt that is ready, and with an answer also those that ask. It returns how
// many have a question.
func (d *syncedDevice) repair(t *testing.T, answer accounts.DebtReading) (questions int) {
	t.Helper()
	unsynced := !d.round.Heard()
	found, err := d.host.Accounts.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.OpenDebts, Unsynced: unsynced})
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range found.Rows {
		repair := accounts.DebtRepair{Copy: "copy", Unsynced: unsynced}
		if row.State == accounts.DebtAsks {
			if questions++; answer == accounts.DebtUndecided {
				continue
			}
			repair.Reading = answer
		}
		if row.State == accounts.DebtWaits {
			continue
		}
		if _, err := d.host.Accounts.RepairDebt(t.Context(), row.AccountID, repair); err != nil {
			t.Fatal(err)
		}
	}
	return questions
}

// A payment of 200.00 was typed as an expense on the card on one device, and the money that left the
// bank on the other. The server does not answer for 31 seconds. Whichever device is heard first, both
// end with the same balances and the same months, and nothing took the payment for a purchase without
// asking, which would leave a debt of 1,200.00 instead of 800.00.
func TestTheOtherSideComesInAfterTheWait(t *testing.T) {
	start, err := appstate.New(io.Discard, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []domain.Account{
		{ID: "bank", Name: "Bank", Currency: "USD", Class: domain.ClassAsset, Type: domain.TypeChecking, OpeningBalance: money.New(5000_00, "USD")},
		{ID: "card", Name: "Card", Currency: "USD", Class: domain.ClassLiability, Type: domain.TypeCreditCard, LiabilitySign: domain.LiabilityPositiveOwed, OpeningBalance: money.New(1000_00, "USD")},
	} {
		a.OwnerID, a.Scope = domain.GroupOwnerID, domain.ScopeShared
		if err := start.PutAccount(a); err != nil {
			t.Fatal(err)
		}
	}
	household := exported(t, start)
	expense := func(id, account, what string, minor int64) domain.Transaction {
		return domain.Transaction{ID: id, AccountID: account, Date: today(), Desc: what, Amount: money.New(-minor, "USD"), Source: domain.TxnSourceManual}
	}
	for name, tt := range map[string]struct {
		out    []domain.Transaction // on the other device
		answer accounts.DebtReading // once there is a question
		owed   int64
	}{
		"a payment":                     {out: []domain.Transaction{expense("out", "bank", "Card", 200_00)}, answer: accounts.DebtAsShown, owed: 800_00},
		"a purchase after all":          {out: []domain.Transaction{expense("out", "bank", "Rent", 200_00)}, answer: accounts.DebtAsTyped, owed: 1200_00},
		"nothing else of that size":     {out: []domain.Transaction{expense("out", "bank", "Rent", 700_00)}, owed: 1200_00},
		"purchases on both the devices": {out: []domain.Transaction{expense("out", "card", "Shop", 30_00)}, owed: 1230_00},
	} {
		var results []figures
		for _, order := range [][2]int{{0, 1}, {1, 0}} {
			for _, sent := range []bool{false, true} { // whether the server has the other side from the start
				devices := [2]*syncedDevice{newDevice(t, household), newDevice(t, household)}
				server := devices[0].records(t)
				if err := devices[0].app.PutTransaction(expense("pay", "card", "Big Bank", 200_00)); err != nil {
					t.Fatal(err)
				}
				for _, row := range tt.out {
					if err := devices[1].app.PutTransaction(row); err != nil {
						t.Fatal(err)
					}
				}
				if sent {
					server[recordKey{"transactions", "out"}] = devices[1].records(t)[recordKey{"transactions", "out"}]
				}
				devices[order[0]].open(t)
				devices[order[1]].open(t)
				if card := devices[0].app.Accounts()[1]; card.DebtRepair != nil {
					t.Errorf("%s: the expense was taken for a purchase without an answer", name)
				}
				for range 2 {
					devices[order[0]].sync(t, server)
					devices[order[1]].sync(t, server)
				}
				asks := devices[order[0]].repair(t, tt.answer)
				if want := map[bool]int{true: 1}[tt.answer != ""]; asks != want {
					t.Errorf("%s, %v: %d questions, want %d", name, order, asks, want)
				}
				for range 2 {
					devices[order[0]].sync(t, server)
					devices[order[1]].sync(t, server)
				}
				for i, d := range devices {
					if left := d.repair(t, accounts.DebtUndecided); left != 0 {
						t.Errorf("%s, %v: device %d still asks", name, order, i)
					}
					tiesOut(t, d.host)
					results = append(results, look(t, d.app))
				}
			}
		}
		for i, got := range results {
			if !reflect.DeepEqual(got, results[0]) || got.balances["card"] != money.New(-tt.owed, "USD") {
				t.Errorf("%s: result %d is\n%+v\nwant %d owed, and the same as\n%+v", name, i, got, tt.owed, results[0])
			}
		}
	}
}
