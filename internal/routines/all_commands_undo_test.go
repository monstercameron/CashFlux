// SPDX-License-Identifier: MIT

package routines_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountedit"
	"github.com/monstercameron/CashFlux/internal/appstate"
	"github.com/monstercameron/CashFlux/internal/device"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/keep"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/allocation"
	"github.com/monstercameron/CashFlux/internal/kernel/apphost"
	"github.com/monstercameron/CashFlux/internal/kernel/artifacts"
	"github.com/monstercameron/CashFlux/internal/kernel/budgets"
	"github.com/monstercameron/CashFlux/internal/kernel/categories"
	"github.com/monstercameron/CashFlux/internal/kernel/events"
	"github.com/monstercameron/CashFlux/internal/kernel/goals"
	"github.com/monstercameron/CashFlux/internal/kernel/household"
	"github.com/monstercameron/CashFlux/internal/kernel/investments"
	"github.com/monstercameron/CashFlux/internal/kernel/notifications"
	"github.com/monstercameron/CashFlux/internal/kernel/pages"
	"github.com/monstercameron/CashFlux/internal/kernel/planning"
	"github.com/monstercameron/CashFlux/internal/kernel/recurring"
	"github.com/monstercameron/CashFlux/internal/kernel/rules"
	"github.com/monstercameron/CashFlux/internal/kernel/settings"
	"github.com/monstercameron/CashFlux/internal/kernel/studio"
	"github.com/monstercameron/CashFlux/internal/kernel/tasks"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/kernel/workflows"
	"github.com/monstercameron/CashFlux/internal/kernelread/aidesk"
	"github.com/monstercameron/CashFlux/internal/kerneltext"
	"github.com/monstercameron/CashFlux/internal/mainmoney"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/routines"
	"github.com/monstercameron/CashFlux/internal/store"
	"github.com/monstercameron/CashFlux/internal/workflow"
)

var (
	cmdTestNow   = time.Date(2026, 3, 18, 18, 0, 0, 0, time.UTC)
	cmdTestToday = time.Date(2026, 3, 18, 0, 0, 0, 0, time.UTC)
)

type cmdCase struct {
	prepare     func(t *testing.T, env *cmdEnv)
	run         func(t *testing.T, env *cmdEnv) (kernel.Receipt, error)
	expectFinal bool
	// keepAppKV matches appkv IDs that the command intentionally strips from its receipt so Undo
	// leaves those "do-not-auto-redo" watermarks in place (transactions:old-filed, workflow-bills,
	// workflow-handled:*). Every other row of every table must still match byte for byte.
	keepAppKV func(id string) bool
	// ignoreAISpend is true only for commands that reach an external AI service (Documents.ReadWithService),
	// where aidesk intentionally records real API token spend on settings.aiSpend in a separate commit.
	ignoreAISpend bool
}

type cmdAI struct {
	*service
	sendReply string
}

func (a *cmdAI) Send(_ context.Context, _ aidesk.Job) (aidesk.Reply, error) {
	if a.sendReply != "" {
		return aidesk.Reply{Text: a.sendReply, Reached: true, Tokens: 10}, nil
	}
	return aidesk.Reply{}, nil
}

type cmdEnv struct {
	computer *computer
	ai       *cmdAI
	app      *appstate.App
	dev      *household.Memory
	home     *device.Device
	keeper   *keep.Keeper
	host     *apphost.Host
	own      *routines.Routines
	files    *sharedFiles
	extra    map[string]any
}

type baselineTemplate struct {
	dataset store.Dataset
	files   []kernel.FileContents
}

func mustRate(t *testing.T, num, den int64) money.Rate {
	t.Helper()
	r, err := money.NewRate(num, den)
	ok(t, err)
	return r
}

// discoverHostCommands reflects over every non-legacy area API interface on apphost.Host and
// returns the sorted list of "<Area>.<Method>" names whose return type is or contains kernel.Receipt.
func discoverHostCommands() []string {
	receiptType := reflect.TypeOf(kernel.Receipt{})
	var hasReceipt func(t reflect.Type, seen map[reflect.Type]bool) bool
	hasReceipt = func(t reflect.Type, seen map[reflect.Type]bool) bool {
		if t == nil {
			return false
		}
		if t == receiptType {
			return true
		}
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			return hasReceipt(t.Elem(), seen)
		case reflect.Struct:
			if seen[t] {
				return false
			}
			seen[t] = true
			for i := range t.NumField() {
				if hasReceipt(t.Field(i).Type, seen) {
					return true
				}
			}
		}
		return false
	}

	hostType := reflect.TypeOf(apphost.Host{})
	var out []string
	for i := range hostType.NumField() {
		field := hostType.Field(i)
		if field.Name == "Kernel" || strings.HasPrefix(field.Name, "Old") {
			continue
		}
		if field.Type.Kind() != reflect.Interface {
			continue
		}
		for m := range field.Type.NumMethod() {
			method := field.Type.Method(m)
			mt := method.Type
			for r := range mt.NumOut() {
				if hasReceipt(mt.Out(r), map[reflect.Type]bool{}) {
					out = append(out, field.Name+"."+method.Name)
					break
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// keptOrAlerts matches what may differ once the routines had their turn after an Undo or a Redo. After one of an
// answer to alerts the alerts have to be exact too.
func (c cmdCase) keptOrAlerts(name string) func(id string) bool {
	if strings.HasPrefix(name, "Notifications.") {
		return c.keepAppKV
	}
	return func(id string) bool {
		switch id {
		case "cashflux:notify:feed", "cashflux:notify:delivered", "cashflux:notify:answers", "cashflux:notifhistory":
			return true
		}
		return c.keepAppKV != nil && c.keepAppKV(id)
	}
}

// dumpNonHistoryTables reads every stored table in SQLite except audit_log as raw (ID, Data) rows.
func dumpNonHistoryTables(t *testing.T, s *store.SQLiteStore) map[string][]store.RawRecord {
	t.Helper()
	out := make(map[string][]store.RawRecord)
	for _, table := range store.RecordTables() {
		if table == "audit_log" {
			continue
		}
		rows, _, err := s.ListRecords(t.Context(), table)
		if err != nil {
			t.Fatalf("ListRecords(%q): %v", table, err)
		}
		out[table] = rows
	}
	return out
}

// namesCurrencies fails the test when a command wrote an amount without its currency: another main currency
// would change what it is worth.
func namesCurrencies(t *testing.T, receipt kernel.Receipt) {
	t.Helper()
	for _, change := range receipt.Changes {
		bare := func(raw []byte) bool {
			switch change.Table {
			case kernel.Accounts.Table():
				return bareIn(raw, func(v domain.Account) bool { _, bare := mainmoney.Account(v, "USD"); return bare })
			case kernel.Holdings.Table():
				return bareIn(raw, func(v domain.Holding) bool { return v.Currency == "" })
			case kernel.RealizedSales.Table():
				return bareIn(raw, func(v domain.RealizedSale) bool { return v.Currency == "" })
			case kernel.Budgets.Table():
				return bareIn(raw, func(v domain.Budget) bool { _, bare := mainmoney.Old{First: "USD"}.Budget(v); return bare })
			case kernel.Recurring.Table():
				return bareIn(raw, func(v domain.Recurring) bool { _, bare := mainmoney.Old{First: "USD"}.Bill(v); return bare })
			case kernel.Earmarks.Table():
				return bareIn(raw, func(v domain.Earmark) bool { _, bare := mainmoney.Old{First: "USD"}.Earmark(v); return bare })
			}
			return false
		}
		if change.After != nil && bare(change.After) {
			t.Errorf("%s wrote %s %s without its currency", receipt.Command, change.Table, change.ID)
		}
	}
}

func bareIn[T any](raw []byte, bare func(T) bool) bool {
	var v T
	return json.Unmarshal(raw, &v) == nil && bare(v)
}

func stripAISpend(raw []byte) []byte {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return raw
	}
	delete(m, "aiSpend")
	out, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return out
}

func assertTablesEqual(t *testing.T, stage string, want, got map[string][]store.RawRecord, keepAppKV func(id string) bool, ignoreAISpend bool) {
	t.Helper()
	tables := slices.Sorted(maps.Keys(want))
	for _, table := range tables {
		wRows, gRows := want[table], got[table]
		if table == "appkv" && keepAppKV != nil {
			wRows = slices.DeleteFunc(slices.Clone(wRows), func(r store.RawRecord) bool { return keepAppKV(r.ID) })
			gRows = slices.DeleteFunc(slices.Clone(gRows), func(r store.RawRecord) bool { return keepAppKV(r.ID) })
		}
		if len(wRows) != len(gRows) {
			t.Errorf("%s: table %q row count = %d, want %d\nwant IDs: %v\ngot  IDs: %v",
				stage, table, len(gRows), len(wRows), rawIDs(wRows), rawIDs(gRows))
			continue
		}
		for i := range wRows {
			wData, gData := wRows[i].Data, gRows[i].Data
			if table == "settings" && ignoreAISpend {
				wData, gData = stripAISpend(wData), stripAISpend(gData)
			}
			if wRows[i].ID != gRows[i].ID || !bytes.Equal(wData, gData) {
				t.Errorf("%s: table %q row %d differs:\nwant (%s): %s\ngot  (%s): %s",
					stage, table, i, wRows[i].ID, string(wData), gRows[i].ID, string(gData))
			}
		}
	}
}

func rawIDs(rows []store.RawRecord) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.ID
	}
	return out
}

// buildBaselineTemplate constructs the rich household via real kernel commands so every seeded
// record satisfies all invariants, then seeds waiting errands, due autopost bills, waiting
// transfers, workflows, and round-ups.
func buildBaselineTemplate(t *testing.T) baselineTemplate {
	t.Helper()
	ctx := t.Context()
	today := cmdTestToday
	now := cmdTestNow

	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	defer func() { _ = app.Store().Close() }()
	app.SetClock(func() time.Time { return now })

	d := &disk{values: map[string]string{}}
	files := newSharedFiles(d)
	dev := new(household.Memory)
	h, err := apphost.New(app, apphost.Options{
		Device:   dev,
		Files:    files,
		Settings: device.New(app, device.Options{Files: files}),
	})
	ok(t, err)

	// Members.
	_, err = h.Household.AddPerson(ctx, household.PersonDraft{ID: "m1", Name: "Alice", Role: domain.RoleOwner})
	ok(t, err)
	_ = dev.Choose("m1")
	_, err = h.Household.AddPerson(ctx, household.PersonDraft{ID: "m2", Name: "Bob", Role: domain.RoleAdmin})
	ok(t, err)

	// Settings: EUR FX rate + custom field.
	_, err = h.Settings.SetRate(ctx, settings.RateEdit{RateDraft: settings.RateDraft{Code: "EUR", Worth: "1.10", Day: today}})
	ok(t, err)
	_, err = h.Settings.AddField(ctx, settings.FieldDraft{ID: "cf-1", For: "transaction", Name: "Project", Kind: settings.FieldText})
	ok(t, err)

	// Institution & accounts.
	_, err = h.Accounts.AddInstitution(ctx, accounts.InstitutionDraft{ID: "inst-1", Name: "First Bank"})
	ok(t, err)
	cardAPR, loanAPR := 20.0, 6.0 // float: APR percentages for accountedit.Details
	cardLim, cardMin, loanMin := usd(5000_00), usd(35_00), usd(300_00)
	for _, draft := range []accounts.Draft{
		{ID: "a-chk", Details: accountedit.Details{Name: "Checking", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, InstitutionID: "inst-1", Opening: usd(5000_00)}},
		{ID: "a-sav", Details: accountedit.Details{Name: "Savings", Type: domain.TypeSavings, Currency: "USD", OwnerID: domain.GroupOwnerID, Opening: usd(2000_00)}},
		{ID: "a-card", Details: accountedit.Details{Name: "Card", Type: domain.TypeCreditCard, Currency: "USD", OwnerID: domain.GroupOwnerID, Opening: usd(-400_00), APR: &cardAPR, CreditLimit: cardLim, MinPayment: cardMin}},
		{ID: "a-loan", Details: accountedit.Details{Name: "Car Loan", Type: domain.TypeLoan, Currency: "USD", OwnerID: domain.GroupOwnerID, Opening: usd(-10000_00), APR: &loanAPR, MinPayment: loanMin}},
		{ID: "a-inv", Details: accountedit.Details{Name: "Brokerage", Type: domain.TypeInvestment, Currency: "USD", OwnerID: domain.GroupOwnerID}},
		{ID: "a-empty", Details: accountedit.Details{Name: "Empty", Type: domain.TypeSavings, Currency: "USD", OwnerID: domain.GroupOwnerID}},
		{ID: "a-eur", Details: accountedit.Details{Name: "Euro Cash", Type: domain.TypeSavings, Currency: "EUR", OwnerID: domain.GroupOwnerID, Opening: money.New(500_00, "EUR")}},
		{ID: "a-arch", Details: accountedit.Details{Name: "Archived", Type: domain.TypeChecking, Currency: "USD", OwnerID: domain.GroupOwnerID, Opening: usd(100_00)}},
	} {
		_, err = h.Accounts.Add(ctx, draft)
		ok(t, err)
	}
	_, err = h.Accounts.SetArchived(ctx, "a-arch", true)
	ok(t, err)
	_, err = h.Accounts.AddGroup(ctx, accounts.GroupDraft{ID: "grp-1", Name: "Everyday", AccountIDs: []string{"a-chk"}})
	ok(t, err)
	// Attach an expiring document to a-chk (for Accounts.RemoveDocument & RemindOfRenewals) + unattached art-2.
	pdfBytes := []byte("%PDF-1.4\npolicy")
	ok(t, files.Put(ctx, kernel.FileContents{ID: "art-1", MIME: "application/pdf", Data: pdfBytes}))
	_, err = h.Accounts.AttachDocument(ctx, accounts.DocumentDraft{
		AccountID: "a-chk", FileID: "art-1", Name: "policy.pdf", MIME: "application/pdf",
		Data: pdfBytes, Kept: true, Label: "Policy", Renews: today.AddDate(0, 0, 15),
	}, accounts.RenewalTask{Title: func(d string) string { return "Renew " + d }, Notes: "Check"})
	ok(t, err)
	_, err = h.Artifacts.Add(ctx, artifacts.Draft{
		FileID: "art-2", Upload: artifacts.Upload{Name: "receipt.png", MIME: "image/png", Data: minimalValidPNG},
	})
	ok(t, err)

	// Categories.
	for _, c := range []categories.Draft{
		{ID: "cat-food", Name: "Food", Kind: categories.Spending},
		{ID: "cat-fun", Name: "Fun", Kind: categories.Spending},
		{ID: "cat-rent", Name: "Rent", Kind: categories.Spending},
		{ID: "cat-pay", Name: "Salary", Kind: categories.Income},
		{ID: "cat-unused", Name: "Unused", Kind: categories.Spending},
	} {
		_, err = h.Categories.Add(ctx, c)
		ok(t, err)
	}

	// Transactions.
	addTxn := func(id, acct, cat, payee string, amt money.Money, in bool, day time.Time) {
		a := amt
		_, err := h.Transactions.Add(ctx, transactions.Draft{
			ID: id, AccountID: acct, CategoryID: cat, Payee: payee, Amount: &a, ComesIn: in, Day: day,
		})
		ok(t, err)
	}
	addTxn("t-coffee", "a-chk", "cat-food", "Cafe", usd(3_25), false, today.AddDate(0, 0, -2))
	addTxn("t-groc", "a-chk", "cat-food", "Market", usd(85_00), false, today.AddDate(0, 0, -3))
	addTxn("t-card", "a-card", "cat-fun", "Cinema", usd(50_00), false, today.AddDate(0, 0, -2))
	addTxn("t-pay", "a-chk", "cat-pay", "Employer", usd(3000_00), true, today.AddDate(0, 0, -5))
	addTxn("t-dup-1", "a-chk", "cat-food", "DupShop", usd(12_50), false, today.AddDate(0, 0, -2))
	addTxn("t-dup-2", "a-chk", "cat-food", "DupShop", usd(12_50), false, today.AddDate(0, 0, -2))
	addTxn("t-sub-1", "a-chk", "cat-fun", "StreamFlix", usd(15_00), false, today.AddDate(0, -2, 0))
	addTxn("t-sub-2", "a-chk", "cat-fun", "StreamFlix", usd(15_00), false, today.AddDate(0, -1, 0))
	addTxn("t-sub-3", "a-chk", "cat-fun", "StreamFlix", usd(15_00), false, today.AddDate(0, 0, -1))
	for _, tx := range []domain.Transaction{
		{ID: "t-unfiled", AccountID: "a-chk", Date: today.AddDate(0, 0, -4), Amount: usd(-25_00), Payee: "Corner Shop", Desc: "Corner Shop", Source: domain.TxnSourceManual},
		{ID: "t-pair-out", AccountID: "a-chk", Date: today.AddDate(0, 0, -1), Amount: usd(-100_00), Payee: "Move", Desc: "To savings", Source: domain.TxnSourceManual},
		{ID: "t-pair-in", AccountID: "a-sav", Date: today.AddDate(0, 0, -1), Amount: usd(100_00), Payee: "Move", Desc: "From checking", Source: domain.TxnSourceManual},
		{ID: "t-refund", AccountID: "a-chk", Date: today.AddDate(0, 0, -1), Amount: usd(20_00), Payee: "Market", Desc: "Market Refund", Source: domain.TxnSourceManual},
		{ID: "t-old-unfiled", AccountID: "a-chk", Date: today.AddDate(0, 0, -60), Amount: usd(-15_00), Payee: "OldShop", Desc: "Old item", Source: domain.TxnSourceManual},
	} {
		ok(t, app.Store().PutTransaction(tx))
	}
	ok(t, app.AfterReversal())
	// Existing transfer pair (for EndTransfer).
	xfRes, err := h.Accounts.Transfer(ctx, accounts.Transfer{
		ID: "xf-seed", FromAccountID: "a-chk", ToAccountID: "a-sav", Amount: usd(50_00), Day: today.AddDate(0, 0, -6), Description: "Seed transfer",
	})
	ok(t, err)
	_ = xfRes

	// Budgets (+ standing cover).
	_, err = h.Budgets.Add(ctx, budgets.Draft{
		ID: "b-food", Name: "Food", OwnerID: domain.GroupOwnerID, CategoryIDs: []string{"cat-food"},
		Period: budgets.Monthly, Amount: usd(500_00), Day: today,
	})
	ok(t, err)
	_, err = h.Budgets.Add(ctx, budgets.Draft{
		ID: "b-fun", Name: "Fun", OwnerID: domain.GroupOwnerID, CategoryIDs: []string{"cat-fun"},
		Period: budgets.Monthly, Amount: usd(200_00), Day: today,
	})
	ok(t, err)

	// Goals.
	tTrip, tEmer := usd(1000_00), usd(5000_00)
	_, err = h.Goals.Add(ctx, goals.Draft{
		ID: "g-trip", Name: "Vacation", Measure: goals.Money, Currency: "USD",
		Target: &tTrip, AccountID: "a-sav", Day: today.AddDate(0, 6, 0), OwnerID: domain.GroupOwnerID,
	})
	ok(t, err)
	_, err = h.Goals.Add(ctx, goals.Draft{
		ID: "g-emer", Name: "Emergency", Measure: goals.Money, Currency: "USD",
		Target: &tEmer, AccountID: "a-sav", OwnerID: domain.GroupOwnerID,
	})
	ok(t, err)
	asideAmt := usd(200_00)
	_, err = h.Goals.SetAside(ctx, goals.SetAside{
		ID: "aside-seed", GoalID: "g-trip", AccountID: "a-sav", Amount: &asideAmt, Day: today.AddDate(0, 0, -1),
	})
	ok(t, err)

	// Events.
	_, err = h.Events.Add(ctx, events.Draft{
		ID: "ev-1", Name: "Spring Trip", FirstDay: today.AddDate(0, 0, -5), LastDay: today.AddDate(0, 0, 5),
	})
	ok(t, err)

	// Rules & PayeeAlias.
	_, err = h.Rules.Add(ctx, rules.Draft{ID: "rl-1", Text: "Cafe", Category: "cat-food"})
	ok(t, err)
	_, err = h.Rules.Add(ctx, rules.Draft{ID: "rl-2", Text: "Market", Category: "cat-food"})
	ok(t, err)
	_, err = h.Rules.SaveName(ctx, rules.NameDraft{ID: "pa-1", Raw: "CORNER SHOP #1", Shown: "Corner Shop"})
	ok(t, err)

	// Tasks.
	_, err = h.Tasks.Add(ctx, tasks.Draft{ID: "tk-1", Fields: tasks.Fields{Title: "Review bills", MemberID: "m1"}})
	ok(t, err)
	_, err = h.Tasks.Add(ctx, tasks.Draft{ID: "tk-2", Fields: tasks.Fields{Title: "Done item", MemberID: "m1"}})
	ok(t, err)
	_, err = h.Tasks.Complete(ctx, "tk-2")
	ok(t, err)
	_, err = h.Tasks.Add(ctx, tasks.Draft{ID: "tk-3", Fields: tasks.Fields{Title: "Call bank", MemberID: "m1"}})
	ok(t, err)
	_, err = h.Tasks.Add(ctx, tasks.Draft{ID: "tk-step", ParentID: "tk-1", Fields: tasks.Fields{Title: "Find the statement"}})
	ok(t, err)

	// Investments.
	paidInv := usd(2000_00)
	priceInv := investments.Price{Units: 250_000_000, Currency: "USD"}
	_, err = h.Investments.Add(ctx, investments.Draft{
		ID: "h-1", AccountID: "a-inv",
		Details: investments.Details{Ticker: "VTI", Name: "Vanguard Total Stock", Class: investments.Stocks},
		Shares:  10_000_000, Paid: &paidInv, Price: &priceInv, Priced: today.AddDate(0, 0, -1), Bought: today.AddDate(-1, 0, 0),
	})
	ok(t, err)

	// Shared expense (Household).
	seAmt := usd(60_00)
	_, err = h.Household.Split(ctx, household.CostDraft{
		ID: "se-1", Amount: &seAmt, Currency: "USD", PayerID: "m1",
		SharedBy: []string{"m1", "m2"}, How: household.Equally, Day: today.AddDate(0, 0, -1), What: "Dinner",
	})
	ok(t, err)

	// Allocation profile & waiting transfer (earmark).
	_, err = h.Allocation.AddMix(ctx, allocation.Mix{
		ID: "ap-1", Name: "Balanced",
		Weights: allocation.Weights{Interest: 20, Safe: 20, Access: 20, Debt: 20, Goal: 20},
	})
	ok(t, err)

	// Planning.
	plAmt, plMonthly := usd(1000_00), usd(100_00)
	_, err = h.Planning.AddPlan(ctx, planning.PlanDraft{
		ID: "pl-1", Name: "Base Plan", StartsWith: planning.StartAmount, Amount: &plAmt,
		Monthly: &plMonthly, From: today, To: today.AddDate(5, 0, 0),
	})
	ok(t, err)

	// Studio figure & tile + CustomPage.
	_, err = h.Studio.AddFigure(ctx, studio.FigureDraft{Name: "mol_1", Title: "Double Cash", Formula: "100 + 200", Shown: studio.Number})
	ok(t, err)
	_, err = h.Studio.AddTile(ctx, studio.Draft{
		ID: "custom:st1", Title: "Quick Tile", Kind: studio.Figure, Width: studio.Half,
		Lines: []studio.Line{{Formula: "1 + 1", Shown: studio.Number}},
	})
	ok(t, err)
	_, err = h.Pages.Add(ctx, pages.Draft{ID: "pg-1", Name: "My Board"})
	ok(t, err)

	// SweepRule.
	_, err = h.Accounts.AddSweepRule(ctx, accounts.SweepDraft{
		ID: "sw-1", FromAccountID: "a-chk", ToAccountID: "a-sav", Keep: usd(500_00),
	})
	ok(t, err)

	// Bills: manual bill + DUE BILL THAT BOOKS ITSELF (Autopost: true, NextDue: today).
	_, err = h.Recurring.Add(ctx, recurring.Draft{
		ID: "rec-manual", Name: "Gym", Amount: usd(-45_00), Cadence: domain.CadenceMonthly,
		NextDue: today.AddDate(0, 0, 2), AccountID: "a-chk", CategoryID: "cat-fun",
	})
	ok(t, err)
	_, err = h.Recurring.Add(ctx, recurring.Draft{
		ID: "rec-auto", Name: "Auto Rent", Amount: usd(-1200_00), Cadence: domain.CadenceMonthly,
		NextDue: today, AccountID: "a-chk", CategoryID: "cat-rent", PostsItself: true,
	})
	ok(t, err)

	// Workflows: scheduled due today, bill-due, transaction-triggered!
	_, err = h.Workflows.Add(ctx, workflows.Draft{
		ID: "wf-sched", Name: "Weekly Review", On: true,
		Start:   workflows.Start{Kind: workflows.StartScheduled, Every: workflows.Weekly, FirstDay: today},
		Actions: []workflows.Action{{Kind: workflows.ActionCreateTask, Title: "Weekly check"}},
	})
	ok(t, err)
	_, err = h.Workflows.Add(ctx, workflows.Draft{
		ID: "wf-bill", Name: "Bill Watch", On: true,
		Start:   workflows.Start{Kind: workflows.StartBillDue},
		Actions: []workflows.Action{{Kind: workflows.ActionCreateTask, Title: "Check bill"}},
	})
	ok(t, err)
	_, err = h.Workflows.Add(ctx, workflows.Draft{
		ID: "wf-txn", Name: "Match TriggerMe", On: true,
		Start:   workflows.Start{Kind: workflows.StartTxnAdded},
		Only:    &workflows.Clause{Name: "txn_payee", Is: workflows.Contains, Text: "TriggerMe"},
		Actions: []workflows.Action{{Kind: workflows.ActionCreateTask, Title: "Matched txn"}},
	})
	ok(t, err)

	// Directly seed the remaining active triggers on SQLite (bypassing courier/routines during template build):
	// 1) Waiting errand (WorkflowRun with EffectWaiting)
	// 2) Waiting transfer (Earmark)
	// 3) Standing recurring cover on b-food
	// 4) Round-up & monthly sweep preferences enabled
	s := app.Store()
	ok(t, s.PutWorkflowRun(workflow.Run{
		ID: "run-errand", WorkflowID: "wf-sched", At: now.Add(-time.Hour).Format(time.RFC3339),
		Matched: true, Event: workflow.TriggerScheduled,
		Effects: []workflow.Effect{{Kind: workflow.ActionPostRecurring, State: workflow.EffectWaiting}},
	}))
	ok(t, s.PutEarmark(domain.Earmark{
		ID: "em-1", FromID: "a-chk", DestinationID: "a-sav", DestinationKind: domain.EarmarkKindAccount,
		Amount: usd(150_00), Currency: "USD", CreatedAt: today.AddDate(0, 0, -1),
	}))
	bFood, okFood, err := s.GetBudget("b-food")
	ok(t, err)
	if !okFood {
		t.Fatal("b-food missing")
	}
	bFood.RecurringCover = &domain.RecurringCover{
		AmountMinor: 25_00, LastAppliedPeriod: "2026-02-01",
		Sources: []domain.CoverShare{{BudgetID: "b-fun", Weight: 1}},
	}
	ok(t, s.PutBudget(bFood))
	ok(t, s.SetSettingKV("cashflux:prefs", `{"roundUpEnabled":true,"roundUpFromAccountId":"a-chk","roundUpToAccountId":"a-sav","roundUpLastPeriod":"2026-02","sweepEnabled":true,"sweepFromAccountId":"a-chk","sweepToAccountId":"a-sav","sweepBufferMinor":50000,"sweepLastPeriod":"2026-02"}`))

	ds, err := s.Snapshot()
	ok(t, err)
	ds.AuditEntries = nil // start each command's test with clean history
	return baselineTemplate{
		dataset: ds,
		files: []kernel.FileContents{
			{ID: "art-1", MIME: "application/pdf", Data: pdfBytes},
			{ID: "art-2", MIME: "image/png", Data: minimalValidPNG},
		},
	}
}

func newCmdEnv(t *testing.T, tmpl baselineTemplate) *cmdEnv {
	t.Helper()
	c := newComputer()
	c.now = cmdTestNow
	sf := newSharedFiles(c.disk)
	c.files = sf
	aiSvc := &cmdAI{service: c.service}

	app, err := appstate.New(io.Discard, false)
	ok(t, err)
	t.Cleanup(func() { _ = app.Store().Close() })
	now := func() time.Time { return c.now }
	app.SetClock(now)

	dev := new(household.Memory)
	_ = dev.Choose("m1")

	place := keep.NewPlace(c.disk, nil)
	env := &cmdEnv{computer: c, ai: aiSvc, app: app, dev: dev, files: sf, extra: map[string]any{}}
	env.keeper = keep.New(place, keep.Options{
		After: c.after, Now: now,
		Again: func(context.Context) { env.own.Look() },
	})
	env.own = routines.New(routines.Options{
		TendFiles: func(ctx context.Context) (bool, error) { return env.home.TendFiles(ctx) },
		Saving:    env.keeper,
		Locked:    func() bool { return false },
		Translate: kerneltext.Say,
		Errands:   func(ctx context.Context) error { return apphost.Automations(env.app, env.host).DoErrands(ctx) },
		Alone:     func(_ context.Context, _ string, do func()) error { do(); return nil },
		Raised:    func(context.Context, notifications.Raised) {},
		After:     func(wait time.Duration, do func()) { c.after(wait, do) },
	})
	observers := []kernel.Observer{env.keeper, env.own}
	env.home = device.New(app, device.Options{Drawer: place, Files: sf, Observers: observers})
	env.host, err = apphost.New(app, apphost.Options{
		Device:    dev,
		Observers: observers,
		Settings:  env.home,
		Files:     sf,
		Save:      env.keeper.Save,
		AI:        aiSvc,
		Keep:      env.own.Keep,
	})
	ok(t, err)

	// Open and complete today's initial startup turn so routines is live and watching
	// (day == today, cleared == today, filesTidied == today).
	_, err = env.keeper.Open(t.Context(), env.home)
	ok(t, err)
	env.own.Start(env.host)
	c.pass(2 * time.Minute)

	// Load the rich household (waiting errands, due autopost bills, waiting transfers, workflows,
	// round-ups) directly into SQLite and files, reload appstate, and save so keeper is quiet.
	ok(t, app.Store().Load(tmpl.dataset))
	ok(t, app.AfterReversal())
	for _, f := range tmpl.files {
		ok(t, sf.Put(t.Context(), kernel.FileContents{ID: f.ID, MIME: f.MIME, Data: bytes.Clone(f.Data)}))
	}
	ok(t, env.keeper.Save(t.Context()))
	c.now = cmdTestNow
	return env
}

// TestEveryKernelCommandUndoRedoExact discovers EVERY command across ALL area API interfaces on
// apphost.Host, runs each on a household with waiting errands, due autopost bills, waiting
// transfers, workflows, and round-ups with all observers and routines attached, then runs Undo and
// Redo and compares every stored non-history table byte for byte both at once and after routines
// have had their turn. The routines then only look for alerts, which are no part of the books: what an Undo makes true
// again is said again (TestAnUndoBringsTheAlertBack).
func TestEveryKernelCommandUndoRedoExact(t *testing.T) {
	discovered := discoverHostCommands()
	cases := allCommandCases()

	for _, name := range discovered {
		if _, ok := cases[name]; !ok {
			t.Errorf("command %s on apphost.Host has no Undo/Redo test case", name)
		}
	}
	for name := range cases {
		if !slices.Contains(discovered, name) {
			t.Errorf("test case %s does not match any command on apphost.Host", name)
		}
	}
	if t.Failed() {
		t.FailNow()
	}

	tmpl := buildBaselineTemplate(t)
	for _, name := range discovered {
		tc := cases[name]
		t.Run(name, func(t *testing.T) {
			env := newCmdEnv(t, tmpl)
			if tc.prepare != nil {
				tc.prepare(t, env)
				// Flush any pending keeper save from prepare cleanly before `before`.
				ok(t, env.keeper.Save(t.Context()))
			}

			before := dumpNonHistoryTables(t, env.app.Store())
			receipt, err := tc.run(t, env)
			if err != nil {
				t.Fatalf("%s failed: %v", name, err)
			}
			afterCmd := dumpNonHistoryTables(t, env.app.Store())
			namesCurrencies(t, receipt)

			if tc.expectFinal {
				if receipt.Final == "" {
					t.Fatalf("%s: expected receipt.Final != \"\", got %+v", name, receipt)
				}
				// Let routines finish any follow-up from the forward Final command before testing
				// that a refused Undo changes nothing at once or after routines.
				env.computer.pass(2 * time.Minute)
				settled := dumpNonHistoryTables(t, env.app.Store())
				if _, err := env.host.Kernel.Undo(t.Context(), receipt); err == nil {
					t.Fatalf("%s: Undo succeeded on Final receipt %+v", name, receipt)
				}
				assertTablesEqual(t, "after refused Final Undo (at once)", settled, dumpNonHistoryTables(t, env.app.Store()), nil, false)
				env.computer.pass(2 * time.Minute)
				assertTablesEqual(t, "after refused Final Undo (after routines)", settled, dumpNonHistoryTables(t, env.app.Store()), nil, false)
				return
			}

			if !receipt.Changed() {
				t.Fatalf("%s produced no changes (receipt=%+v); supply inputs that mutate state", name, receipt)
			}

			undoReceipt, err := env.host.Kernel.Undo(t.Context(), receipt)
			if err != nil {
				t.Fatalf("%s Undo failed: %v (receipt=%+v)", name, err, receipt)
			}
			assertTablesEqual(t, "after Undo (at once)", before, dumpNonHistoryTables(t, env.app.Store()), tc.keepAppKV, tc.ignoreAISpend)

			env.computer.pass(2 * time.Minute)
			assertTablesEqual(t, "after Undo (after routines)", before, dumpNonHistoryTables(t, env.app.Store()), tc.keptOrAlerts(name), tc.ignoreAISpend)

			if _, err := env.host.Kernel.Undo(t.Context(), undoReceipt); err != nil {
				t.Fatalf("%s Redo failed: %v (undoReceipt=%+v)", name, err, undoReceipt)
			}
			assertTablesEqual(t, "after Redo (at once)", afterCmd, dumpNonHistoryTables(t, env.app.Store()), tc.keptOrAlerts(name), tc.ignoreAISpend)

			env.computer.pass(2 * time.Minute)
			assertTablesEqual(t, "after Redo (after routines)", afterCmd, dumpNonHistoryTables(t, env.app.Store()), tc.keptOrAlerts(name), tc.ignoreAISpend)
		})
	}
}

func allCommandCases() map[string]cmdCase {
	out := map[string]cmdCase{}
	for _, part := range []map[string]cmdCase{
		commandCasesPart1(),
		commandCasesPart2(),
		commandCasesPart3(),
		commandCasesPart4(),
	} {
		for k, v := range part {
			if _, dup := out[k]; dup {
				panic(fmt.Sprintf("duplicate command case %q", k))
			}
			out[k] = v
		}
	}
	return out
}

func stampOf[T any](t *testing.T, k *kernel.Kernel, c kernel.Collection[T], id string) kernel.Stamp {
	t.Helper()
	st, err := kernel.Query(t.Context(), k, func(r kernel.Reader) (kernel.Stamp, error) {
		return kernel.StampOf(r, c, id)
	})
	ok(t, err)
	return st
}
