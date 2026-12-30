// SPDX-License-Identifier: MIT

package accounts_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/debtsign"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/accounts"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/reconcile"
	"github.com/monstercameron/CashFlux/internal/sweep"
)

// These tests walk the specifications of formal/accounts/{DebtRound,Reconcile,Sweep}.tla at random
// and run the matching commands against internal/kernel/accounts and internal/{debtsign,reconcile,sweep}.
// TLC checks every order of a few steps; here the real Go code has to match the model state, uphold
// every invariant, and refuse every guard violation across many interleaved steps.

type debtReading struct {
	as string // "unread", "purchase", "payment"
	by string // "nobody", "app", "person"
}

var debtUnread = debtReading{as: "unread", by: "nobody"}

type debtDevice struct {
	f   *kerneltest.Fixture
	api accounts.API
}

// debtRoundModel mirrors formal/accounts/DebtRound.tla across two devices and a sync server.
type debtRoundModel struct {
	dev        [2]debtDevice
	hasPay     [2]bool
	hasOut     [2]bool
	pay        [2]debtReading
	dirty      [2]bool
	serverPay  bool
	serverOut  bool
	kept       debtReading
	serverCard domain.Account
	serverRow  domain.Transaction
	heard      [2]bool
	waitPay    [2]bool
	waitOut    [2]bool
	rash       bool
}

func newDebtRoundModel(t *testing.T, payDev, outDev int) *debtRoundModel {
	t.Helper()
	m := &debtRoundModel{
		pay:  [2]debtReading{debtUnread, debtUnread},
		kept: debtUnread,
	}
	payRow := expense("pay", 10, 200_00)
	outRow := expense("out", 10, 200_00, onAccount("bank"))
	for d := range 2 {
		var rows []domain.Transaction
		if d == payDev {
			m.hasPay[d] = true
			rows = append(rows, payRow)
		}
		if d == outDev {
			m.hasOut[d] = true
			rows = append(rows, outRow)
		}
		f, api := oldCard(t, rows...)
		m.dev[d] = debtDevice{f: f, api: api}
	}
	return m
}

func (m *debtRoundModel) alone(d int) bool { return m.hasPay[d] && !m.hasOut[d] }
func (m *debtRoundModel) both(d int) bool  { return m.hasPay[d] && m.hasOut[d] }
func (m *debtRoundModel) asks(d int) bool {
	return m.both(d) && (m.pay[d] == debtUnread || m.pay[d].by == "app")
}

func (m *debtRoundModel) open(d int) {
	m.heard[d] = false
	m.waitPay[d], m.waitOut[d] = m.serverPay, m.serverOut
}

func (m *debtRoundModel) round(t *testing.T, d int) {
	t.Helper()
	if !m.serverPay && m.hasPay[d] {
		m.serverCard = record(t, m.dev[d].f, kernel.Accounts, "card")
		m.serverRow = record(t, m.dev[d].f, kernel.Transactions, "pay")
	}
	m.serverPay = m.serverPay || m.hasPay[d]
	m.serverOut = m.serverOut || m.hasOut[d]
	if m.dirty[d] {
		m.kept = m.pay[d]
		m.serverCard = record(t, m.dev[d].f, kernel.Accounts, "card")
		m.serverRow = record(t, m.dev[d].f, kernel.Transactions, "pay")
	} else {
		m.pay[d] = m.kept
		if m.serverPay {
			kerneltest.Seed(t, m.dev[d].f, kernel.Accounts, m.serverCard)
			kerneltest.Seed(t, m.dev[d].f, kernel.Transactions, m.serverRow)
		}
	}
	if m.serverOut && !m.hasOut[d] {
		kerneltest.Seed(t, m.dev[d].f, kernel.Transactions, expense("out", 10, 200_00, onAccount("bank")))
	}
	m.hasPay[d], m.hasOut[d] = m.serverPay, m.serverOut
	m.dirty[d] = false
	m.heard[d] = true
}

func (m *debtRoundModel) recordsOf(t *testing.T, d int) debtsign.Records {
	t.Helper()
	f := m.dev[d].f
	allAccs := kerneltest.All(t, f, kernel.Accounts)
	allRows := kerneltest.All(t, f, kernel.Transactions)
	home := debtsign.Household{Accounts: allAccs, Rows: allRows}
	var cardRows []domain.Transaction
	for _, r := range allRows {
		if r.AccountID == "card" {
			cardRows = append(cardRows, r)
		}
	}
	return debtsign.Records{
		Account:  record(t, f, kernel.Accounts, "card"),
		Rows:     cardRows,
		Payments: home.Payments(),
		Unsynced: !m.heard[d],
	}
}

func (m *debtRoundModel) check(t *testing.T, step string) {
	t.Helper()
	// NotRash
	if m.rash {
		t.Fatalf("%s: NotRash violated", step)
	}
	for d := range 2 {
		// NeverAssumed
		if m.both(d) && !m.asks(d) && m.pay[d].by != "person" {
			t.Fatalf("%s: device %d violated NeverAssumed: %+v", step, d, m.pay[d])
		}
		// AskedOnce
		if m.asks(d) && m.pay[d].as == "payment" {
			t.Fatalf("%s: device %d violated AskedOnce: %+v", step, d, m.pay[d])
		}
		if !m.hasPay[d] {
			continue
		}
		got, err := m.dev[d].api.DebtRepairs(t.Context(), accounts.DebtQuery{Scope: accounts.AllDebts, Unsynced: !m.heard[d]})
		if err != nil {
			t.Fatalf("%s: device %d DebtRepairs: %v", step, d, err)
		}
		var cardRow accounts.DebtRepairRow
		for _, r := range got.Rows {
			if r.AccountID == "card" {
				cardRow = r
			}
		}
		recs := m.recordsOf(t, d)
		pure := debtsign.Convert(recs, debtsign.Undecided)
		switch {
		case m.asks(d):
			if cardRow.State != accounts.DebtAsks || len(cardRow.Open) != 1 || cardRow.Open[0].ID != "pay" ||
				cardRow.Shown == nil || *cardRow.Shown != usd(-800_00) || cardRow.Typed == nil || *cardRow.Typed != usd(-1200_00) {
				t.Fatalf("%s: device %d expected DebtAsks, got %+v", step, d, cardRow)
			}
			if pure.Outcome != debtsign.Ask || !slices.Equal(pure.Open, []string{"pay"}) {
				t.Fatalf("%s: device %d pure debtsign expected Ask(pay), got %+v", step, d, pure)
			}
		case m.alone(d) && m.pay[d] == debtUnread && !m.heard[d]:
			if cardRow.State != accounts.DebtWaits || cardRow.Question != accounts.ProblemDebtUnsynced ||
				cardRow.Shown != nil || cardRow.Typed == nil || *cardRow.Typed != usd(-1200_00) || len(cardRow.Alone) != 1 || cardRow.Alone[0].ID != "pay" {
				t.Fatalf("%s: device %d expected DebtWaits, got %+v", step, d, cardRow)
			}
			if pure.Outcome != debtsign.Ask || pure.Reason != debtsign.Unsynced || !slices.Equal(pure.Alone, []string{"pay"}) {
				t.Fatalf("%s: device %d pure debtsign expected Ask(Unsynced), got %+v", step, d, pure)
			}
			// Guard: without "out", even AsShown cannot read an alone expense as a payment.
			if shownOnly := debtsign.Convert(recs, debtsign.AsShown); shownOnly.Outcome != debtsign.Converted || shownOnly.Rows[0].DebtMark.Read != domain.DebtKept || shownOnly.Rows[0].Amount != usd(-200_00) {
				t.Fatalf("%s: device %d alone AsShown must still keep purchase, got %+v", step, d, shownOnly)
			}
		case m.alone(d) && m.pay[d] == debtUnread && m.heard[d]:
			if cardRow.State != accounts.DebtReady || cardRow.After != usd(-1200_00) {
				t.Fatalf("%s: device %d expected DebtReady, got %+v", step, d, cardRow)
			}
			if pure.Outcome != debtsign.Converted || pure.After != usd(-1200_00) {
				t.Fatalf("%s: device %d pure debtsign expected Converted, got %+v", step, d, pure)
			}
		default:
			if cardRow.State != accounts.DebtDone {
				t.Fatalf("%s: device %d expected DebtDone, got %+v", step, d, cardRow)
			}
			if pure.Outcome != debtsign.Unchanged {
				t.Fatalf("%s: device %d pure debtsign expected Unchanged, got %+v", step, d, pure)
			}
		}

		row := record(t, m.dev[d].f, kernel.Transactions, "pay")
		switch m.pay[d].as {
		case "unread":
			if row.DebtMark != nil || row.Amount != usd(-200_00) {
				t.Fatalf("%s: device %d unread pay = %+v", step, d, row)
			}
		case "purchase":
			wantChosen := m.pay[d].by == "person"
			if !row.DebtMark.Of("pay") || row.DebtMark.Read != domain.DebtKept || row.DebtMark.Chosen != wantChosen || row.Amount != usd(-200_00) {
				t.Fatalf("%s: device %d purchase pay = %+v (mark %+v), want chosen=%v", step, d, row, row.DebtMark, wantChosen)
			}
		case "payment":
			if !row.DebtMark.Of("pay") || row.DebtMark.Read != domain.DebtTurned || !row.DebtMark.Chosen || row.Amount != usd(200_00) {
				t.Fatalf("%s: device %d payment pay = %+v (mark %+v)", step, d, row, row.DebtMark)
			}
		}
	}
}

// TestDebtRoundFollowsTheSpecification walks Open, Round, ReadAlone, Answer("purchase"), and
// Answer("payment") from formal/accounts/DebtRound.tla across two devices, checking NotRash,
// NeverAssumed, AskedOnce, and every guard refusal against internal/kernel/accounts and internal/debtsign.
func TestDebtRoundFollowsTheSpecification(t *testing.T) {
	r := rand.New(rand.NewPCG(530, 12))
	seen := map[string]int{}
	for run := range 350 {
		payDev := r.IntN(2)
		var outDev int
		switch r.IntN(4) {
		case 0:
			outDev = -1 // "out" does not exist
		case 1:
			outDev = payDev // both start on the same device
		default:
			outDev = 1 - payDev // split across devices
		}
		m := newDebtRoundModel(t, payDev, outDev)
		m.check(t, fmt.Sprintf("run %d init", run))

		for step := range 25 {
			d := r.IntN(2)
			tag := fmt.Sprintf("run %d step %d d%d", run, step, d)
			switch r.IntN(6) {
			case 0: // Open(d)
				m.open(d)
				seen["open"]++
			case 1, 2: // Round(d)
				m.round(t, d)
				seen["round"]++
			case 3: // ReadAlone(d), including WaitUnheard and AskAgain guard refusals
				if !m.hasPay[d] {
					continue
				}
				before := m.dev[d].f.Store.Dump()
				switch {
				case m.alone(d) && m.pay[d] == debtUnread && !m.heard[d]:
					// WaitUnheard guard: must refuse undecided repair while unsynced.
					_, err := m.dev[d].api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Unsynced: true})
					if !slices.Equal(problemCodes(t, err), []string{"reading=" + accounts.ProblemDebtUnsynced}) {
						t.Fatalf("%s: WaitUnheard expected %s, got %v", tag, accounts.ProblemDebtUnsynced, err)
					}
					if !reflect.DeepEqual(before, m.dev[d].f.Store.Dump()) {
						t.Fatalf("%s: WaitUnheard refusal modified store", tag)
					}
					seen["refused wait-unheard"]++
				case m.asks(d):
					// AskAgain / NeverAssumed guard: must refuse undecided repair when both sides are present.
					_, err := m.dev[d].api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Unsynced: !m.heard[d]})
					if !slices.Equal(problemCodes(t, err), []string{"reading=" + accounts.ProblemDebtUnclear}) {
						t.Fatalf("%s: Asks expected %s, got %v", tag, accounts.ProblemDebtUnclear, err)
					}
					if !reflect.DeepEqual(before, m.dev[d].f.Store.Dump()) {
						t.Fatalf("%s: Asks refusal modified store", tag)
					}
					seen["refused unclear"]++
				case m.alone(d) && m.pay[d] == debtUnread && m.heard[d]:
					// CheckCopy guard before reading alone.
					if _, err := m.dev[d].api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "", Unsynced: false}); !slices.Equal(problemCodes(t, err), []string{"copy=" + accounts.ProblemNoCopy}) {
						t.Fatalf("%s: CheckCopy expected %s, got %v", tag, accounts.ProblemNoCopy, err)
					}
					if !reflect.DeepEqual(before, m.dev[d].f.Store.Dump()) {
						t.Fatalf("%s: CheckCopy refusal modified store", tag)
					}
					rec, err := m.dev[d].api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Unsynced: false})
					if err != nil || !rec.Changed() {
						t.Fatalf("%s: ReadAlone failed: changed=%v err=%v", tag, rec.Changed(), err)
					}
					m.pay[d] = debtReading{as: "purchase", by: "app"}
					m.dirty[d] = true
					// Ghost rash: waiting[d] must be a subset of has[d].
					if (m.waitPay[d] && !m.hasPay[d]) || (m.waitOut[d] && !m.hasOut[d]) {
						m.rash = true
					}
					seen["read alone"]++
				default:
					// Already decided or already read alone: repeating undecided repair is a no-op.
					rec, err := m.dev[d].api.RepairDebt(t.Context(), "card", accounts.DebtRepair{Copy: "c", Unsynced: !m.heard[d]})
					if err != nil || rec.Changed() {
						t.Fatalf("%s: repeat ReadAlone changed=%v err=%v", tag, rec.Changed(), err)
					}
					seen["noop repair"]++
				}
			case 4: // Answer(d, "purchase")
				if !m.asks(d) && !(m.alone(d) && m.pay[d] == debtUnread && !m.heard[d]) {
					continue
				}
				reopened := m.asks(d) && m.pay[d].by == "app"
				want := usd(-1200_00)
				rec, err := m.dev[d].api.RepairDebt(t.Context(), "card", accounts.DebtRepair{
					Copy: "c", Reading: accounts.DebtAsTyped, Expected: &want, Unsynced: !m.heard[d],
				})
				if err != nil || !rec.Changed() {
					t.Fatalf("%s: Answer(purchase) failed: changed=%v err=%v", tag, rec.Changed(), err)
				}
				m.pay[d] = debtReading{as: "purchase", by: "person"}
				m.dirty[d] = true
				if reopened {
					seen["reopened purchase"]++
				} else if m.alone(d) {
					seen["answered waiting purchase"]++
				} else {
					seen["answered purchase"]++
				}
			case 5: // Both(d) /\ Answer(d, "payment")
				if !m.asks(d) {
					continue
				}
				reopened := m.pay[d].by == "app"
				want := usd(-800_00)
				rec, err := m.dev[d].api.RepairDebt(t.Context(), "card", accounts.DebtRepair{
					Copy: "c", Reading: accounts.DebtAsShown, Expected: &want, Unsynced: !m.heard[d],
				})
				if err != nil || !rec.Changed() {
					t.Fatalf("%s: Answer(payment) failed: changed=%v err=%v", tag, rec.Changed(), err)
				}
				m.pay[d] = debtReading{as: "payment", by: "person"}
				m.dirty[d] = true
				if reopened {
					seen["reopened payment"]++
				} else {
					seen["answered payment"]++
				}
			}
			m.check(t, tag)
		}
	}
	for _, kind := range []string{
		"open", "round", "read alone", "refused wait-unheard", "refused unclear",
		"answered purchase", "answered waiting purchase", "answered payment",
		"reopened purchase", "reopened payment",
	} {
		if seen[kind] < 10 {
			t.Errorf("%q happened %d times, which says little: %v", kind, seen[kind], seen)
		}
	}
}

// TestReconcileFollowsTheSpecification walks Look, Tick, Untick, Adjust, and Close from
// formal/accounts/Reconcile.tla across two tabs and all three sign conventions (AsStated,
// PositiveOwed, NegativeOwed), verifying NothingLeft, BookedOnce, and every guard refusal
// (CheckKind, CheckSeen, CheckEntry, CheckMatch) against internal/kernel/accounts and internal/reconcile.
func TestReconcileFollowsTheSpecification(t *testing.T) {
	r := rand.New(rand.NewPCG(683, 12))
	seen := map[string]int{}
	conventions := []struct {
		name    string
		account func() domain.Account
		unit    int64 // stated effect of each row
	}{
		{"asset", func() domain.Account {
			a := asset("acc", "Checking", domain.TypeChecking)
			a.OpeningBalance = usd(0)
			return a
		}, 1_00},
		{"positive-owed", func() domain.Account {
			a := debt("acc", "Card", domain.TypeCreditCard, domain.LiabilityPositiveOwed)
			a.OpeningBalance = usd(0)
			return a
		}, -1_00},
		{"negative-owed", func() domain.Account {
			a := debt("acc", "Loan", domain.TypeLoan, domain.LiabilityNegativeOwed)
			a.OpeningBalance = usd(0)
			return a
		}, -1_00},
	}

	for run := range 240 {
		spec := conventions[run%len(conventions)]
		f := kerneltest.New(t, func(c *kernel.Config) { c.Reactions, c.Invariants = accounts.Reactions(), accounts.Invariants() })
		acc := spec.account()
		conv := reconcile.ConventionFor(acc)
		unit := spec.unit
		storedUnit := reconcile.Stored(unit, conv)
		kerneltest.Seed(t, f, kernel.Accounts, acc)
		kerneltest.Seed(t, f, kernel.Transactions,
			domain.Transaction{ID: "r1", AccountID: "acc", Date: day(3), Desc: "Row 1", Amount: usd(storedUnit)},
			domain.Transaction{ID: "r2", AccountID: "acc", Date: day(4), Desc: "Row 2", Amount: usd(storedUnit)},
			domain.Transaction{ID: "guess", AccountID: "acc", Date: day(2), Desc: "Guess", Amount: usd(storedUnit), BalanceCheckpointAt: day(2)},
		)
		api := accounts.New(f.Kernel)
		stmt := statement(2*unit, 5)

		ticked := map[string]bool{}
		present := true
		booked := [2]int64{}
		tabSeen := [2]int64{2 * unit, 2 * unit}
		tabID := [2]string{"t1", "t2"}
		entries := [2]int{}
		finished := false
		left := int64(0)

		diff := func() int64 {
			return 2*unit - int64(len(ticked))*unit - booked[0] - booked[1]
		}
		clearedStated := func() int64 {
			return int64(len(ticked))*unit + booked[0] + booked[1]
		}

		check := func(tag string) {
			t.Helper()
			// NothingLeft
			if left != 0 {
				t.Fatalf("%s: NothingLeft violated: left=%d", tag, left)
			}
			// BookedOnce
			for tab := range 2 {
				if entries[tab] > 1 {
					t.Fatalf("%s: BookedOnce violated on tab %d: entries=%d", tag, tab, entries[tab])
				}
			}
			// Guess must never be ticked.
			if present && record(t, f, kernel.Transactions, "guess").Cleared {
				t.Fatalf("%s: balance correction was ticked", tag)
			}
			if exists(t, f, kernel.Transactions, "guess") != present {
				t.Fatalf("%s: guess presence=%v, want %v", tag, !present, present)
			}
			// Adjustment entries match entries count.
			adjCount := 0
			for tab := range 2 {
				has := exists(t, f, kernel.Transactions, reconcile.AdjustmentID(tabID[tab]))
				if has != (entries[tab] == 1) {
					t.Fatalf("%s: tab %d adjustment exists=%v, entries=%d", tag, tab, has, entries[tab])
				}
				if has {
					adjCount++
				}
			}
			if adjCount != entries[0]+entries[1] {
				t.Fatalf("%s: adjustment count mismatch", tag)
			}
			if finished {
				nowAcc := record(t, f, kernel.Accounts, "acc")
				allTxns := kerneltest.All(t, f, kernel.Transactions)
				if len(nowAcc.Reconciliations) != 1 || !reconcile.Holds(nowAcc, allTxns, nowAcc.Reconciliations[0]) {
					t.Fatalf("%s: finished match does not hold: %+v", tag, nowAcc.Reconciliations)
				}
			}
		}

		for step := range 35 {
			tag := fmt.Sprintf("run %d (%s) step %d", run, spec.name, step)
			tab := r.IntN(2)
			switch r.IntN(7) {
			case 0: // Look(t)
				got := against(t, api, "acc", stmt)
				if got.Difference != usd(diff()) || got.Matches != (diff() == 0) || got.Cleared != usd(clearedStated()) {
					t.Fatalf("%s: Look(%d) got diff=%v matches=%v cleared=%v, want diff=%d cleared=%d",
						tag, tab, got.Difference, got.Matches, got.Cleared, diff(), clearedStated())
				}
				for _, openRow := range got.Open {
					if openRow.ID == "guess" {
						t.Fatalf("%s: balance correction leaked into Open", tag)
					}
				}
				// Verify pure reconcile.UnclearedThrough matches Open on plain rows.
				var plain []domain.Transaction
				for _, row := range kerneltest.All(t, f, kernel.Transactions) {
					if !row.IsBalanceCheckpoint() {
						plain = append(plain, row)
					}
				}
				inPeriod, afterPeriod := reconcile.UnclearedThrough("acc", plain, stmt.Day)
				if len(inPeriod) != len(got.Open) || len(afterPeriod) != got.Later {
					t.Fatalf("%s: UnclearedThrough (%d,%d) != Open/Later (%d,%d)", tag, len(inPeriod), len(afterPeriod), len(got.Open), got.Later)
				}
				tabSeen[tab] = got.Difference.Amount
				seen["look"]++

			case 1, 2: // Tick(r), including Guess to test CheckKind
				rowID := []string{"r1", "r2", "guess"}[r.IntN(3)]
				if rowID == "guess" {
					if !present {
						continue
					}
					before := f.Store.Dump()
					_, err := api.SetCleared(t.Context(), "acc", true, "guess")
					if !slices.Equal(problemCodes(t, err), []string{"transaction=" + accounts.ProblemNotOnStatement}) {
						t.Fatalf("%s: CheckKind expected %s, got %v", tag, accounts.ProblemNotOnStatement, err)
					}
					if !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("%s: CheckKind refusal modified store", tag)
					}
					seen["refused tick guess"]++
					break
				}
				if finished {
					continue
				}
				was := ticked[rowID]
				rec, err := api.SetCleared(t.Context(), "acc", true, rowID)
				if err != nil || rec.Changed() == was {
					t.Fatalf("%s: Tick(%s) was=%v changed=%v err=%v", tag, rowID, was, rec.Changed(), err)
				}
				ticked[rowID] = true
				seen["tick"]++

			case 3: // Untick(r)
				if finished {
					continue
				}
				rowID := []string{"r1", "r2"}[r.IntN(2)]
				was := ticked[rowID]
				rec, err := api.SetCleared(t.Context(), "acc", false, rowID)
				if err != nil || rec.Changed() != was {
					t.Fatalf("%s: Untick(%s) was=%v changed=%v err=%v", tag, rowID, was, rec.Changed(), err)
				}
				delete(ticked, rowID)
				seen["untick"]++

			case 4, 5: // Adjust(t) — exercises CheckSeen, CheckEntry, and Correction formula
				if finished {
					continue
				}
				before := f.Store.Dump()
				clearedBefore := clearedStated()
				rec, err := api.AdjustToStatement(t.Context(), "acc", accounts.Adjustment{
					EntryID:     tabID[tab],
					Statement:   stmt,
					Difference:  usd(tabSeen[tab]),
					Description: "Adjustment",
				})
				switch {
				case entries[tab] > 0 && diff() == 0:
					// Idempotent repeat when already matched.
					if err != nil || rec.Changed() || !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("%s: repeat adjust matched: changed=%v err=%v", tag, rec.Changed(), err)
					}
					seen["repeat adjust matched"]++
				case tabSeen[tab] != diff():
					// CheckSeen guard: stale difference must be refused with ErrConflict.
					if !errors.Is(err, kernel.ErrConflict) || !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("%s: CheckSeen expected ErrConflict, got %v", tag, err)
					}
					seen["refused stale adjust"]++
				case entries[tab] > 0:
					// CheckEntry guard: same tab already booked an adjustment with this EntryID.
					// If the new entry differs from the existing one, kernel.Create refuses with ErrExists;
					// if it is byte-identical, kernel.Create treats it as an idempotent no-op.
					// Either way nothing is booked twice and the store does not change.
					if tabSeen[tab] == booked[tab] {
						if err != nil || rec.Changed() || !reflect.DeepEqual(before, f.Store.Dump()) {
							t.Fatalf("%s: CheckEntry identical repeat: changed=%v err=%v", tag, rec.Changed(), err)
						}
					} else if !errors.Is(err, kernel.ErrExists) || !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("%s: CheckEntry expected ErrExists, got %v", tag, err)
					}
					seen["refused duplicate adjust"]++
				case tabSeen[tab] == 0:
					// Nothing left to adjust.
					if err != nil || rec.Changed() || !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("%s: zero adjust changed=%v err=%v", tag, rec.Changed(), err)
					}
					seen["zero adjust"]++
				default:
					if err != nil || !rec.Changed() {
						t.Fatalf("%s: Adjust(%d) failed: changed=%v err=%v", tag, tab, rec.Changed(), err)
					}
					wantStored, corrErr := reconcile.Correction(reconcile.Stored(clearedBefore, conv), stmt.Balance.Amount, conv)
					if corrErr != nil {
						t.Fatalf("%s: reconcile.Correction: %v", tag, corrErr)
					}
					entry := record(t, f, kernel.Transactions, reconcile.AdjustmentID(tabID[tab]))
					if entry.Amount != usd(wantStored) || !entry.Cleared {
						t.Fatalf("%s: booked entry = %+v, want stored=%d cleared=true", tag, entry, wantStored)
					}
					booked[tab] += tabSeen[tab]
					entries[tab]++
					left = diff()
					seen["adjusted"]++
				}

			case 6: // Close(t) — exercises CheckMatch and Guess removal
				before := f.Store.Dump()
				done, err := api.FinishReconciliation(t.Context(), "acc", accounts.Finish{Statement: stmt})
				switch {
				case finished:
					if err != nil || done.Changed() || !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("%s: repeat Close changed=%v err=%v", tag, done.Changed(), err)
					}
					seen["repeat close"]++
				case diff() != 0:
					// CheckMatch guard: must refuse when real Difference != 0 even if seen[t] == 0.
					if !slices.Equal(problemCodes(t, err), []string{"balance=" + accounts.ProblemDifference}) || !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("%s: CheckMatch expected %s, got %v", tag, accounts.ProblemDifference, err)
					}
					if tabSeen[tab] == 0 {
						seen["refused stale close"]++
					} else {
						seen["refused unmatched close"]++
					}
				default:
					if err != nil || done.Replaced != 1 {
						t.Fatalf("%s: Close(%d) failed: done=%+v err=%v", tag, tab, done, err)
					}
					finished = true
					present = false
					left = diff()
					seen["closed"]++
				}
			}
			check(tag)
		}
	}

	for _, kind := range []string{
		"look", "tick", "untick", "refused tick guess",
		"adjusted", "refused stale adjust", "refused duplicate adjust", "repeat adjust matched",
		"closed", "repeat close", "refused stale close", "refused unmatched close",
	} {
		if seen[kind] < 10 {
			t.Errorf("%q happened %d times, which says little: %v", kind, seen[kind], seen)
		}
	}
}

// TestSweepFollowsTheSpecification walks Look, Approve, Dismiss, Earn, Spend, and Tomorrow from
// formal/accounts/Sweep.tla across two tabs, checking OncePerWindow, KeepsTheFloor, MovesTheWholeRest,
// and CheckDue/CheckShown guard refusals against internal/kernel/accounts and internal/sweep.
func TestSweepFollowsTheSpecification(t *testing.T) {
	const (
		window = 7 // domain.SweepWeekly
		days   = 24
		keep   = int64(2_00)
	)
	r := rand.New(rand.NewPCG(690, 12))
	seen := map[string]int{}
	baseDay := day(1)

	for run := range 80 {
		reserved := int64(0)
		if run%2 == 1 {
			reserved = 1_50
		}
		start := keep + reserved + 1_00
		most := keep + reserved + 2_00

		f := kerneltest.New(t)
		f.Clock.Set(baseDay)
		checking := asset("checking", "Checking", domain.TypeChecking)
		checking.OpeningBalance = usd(start)
		savings := asset("savings", "Savings", domain.TypeSavings)
		savings.OpeningBalance = usd(0)
		kerneltest.Seed(t, f, kernel.Accounts, checking, savings)
		kerneltest.Seed(t, f, kernel.SweepRules, domain.SweepRule{
			ID: "rest", SourceAccountID: "checking", DestAccountID: "savings",
			KeepMinor: keep, Cadence: domain.SweepWeekly, Enabled: true,
		})
		if reserved > 0 {
			kerneltest.Seed(t, f, kernel.Goals, domain.Goal{
				ID: "trip", Name: "Trip", TargetAmount: usd(50_00), CurrentAmount: usd(1_00),
				Allocations: []domain.GoalAllocation{{AccountID: "checking", Amount: usd(1_00)}},
			})
			kerneltest.Seed(t, f, kernel.Accounts, asset("reserve", "Reserve", domain.TypeSavings))
			kerneltest.Seed(t, f, kernel.Earmarks, domain.Earmark{
				ID: "plan", FromID: "checking", DestinationID: "reserve",
				DestinationKind: domain.EarmarkKindAccount, Amount: usd(50), Currency: "USD",
			})
		}
		api := accounts.New(f.Kernel)

		balance, saved := start, int64(0)
		earned, spent := int64(0), int64(0)
		curDay := 0
		mark := -window
		swept := -window
		var tabSeen [2]*accounts.SweepSuggestion
		tabMark := [2]int{-window, -window}
		approvedMark := map[int]bool{}
		var closeFlag, lowFlag, lostFlag bool
		txnSeq := 0

		today := func() time.Time { return baseDay.AddDate(0, 0, curDay) }
		due := func() bool { return curDay-mark >= window }
		excess := func() int64 {
			got, err := sweep.Excess(balance, keep, reserved, 0)
			if err != nil {
				t.Fatalf("sweep.Excess(%d, %d, %d): %v", balance, keep, reserved, err)
			}
			return got
		}

		check := func(tag string) {
			t.Helper()
			// OncePerWindow, KeepsTheFloor, MovesTheWholeRest
			if closeFlag {
				t.Fatalf("%s: OncePerWindow violated", tag)
			}
			if lowFlag {
				t.Fatalf("%s: KeepsTheFloor violated", tag)
			}
			if lostFlag {
				t.Fatalf("%s: MovesTheWholeRest violated", tag)
			}
			chk, err := api.Balance(t.Context(), "checking")
			if err != nil || chk.Now != usd(balance) {
				t.Fatalf("%s: checking balance = %v (%v), want %d", tag, chk.Now, err, balance)
			}
			sav, err := api.Balance(t.Context(), "savings")
			if err != nil || sav.Now != usd(saved) {
				t.Fatalf("%s: savings balance = %v (%v), want %d", tag, sav.Now, err, saved)
			}
			if balance+saved != start+earned-spent {
				t.Fatalf("%s: money not conserved: %d+%d != %d+%d-%d", tag, balance, saved, start, earned, spent)
			}
			rule := record(t, f, kernel.SweepRules, "rest")
			if sweep.Due(rule, today()) != due() {
				t.Fatalf("%s: sweep.Due(%q, day %d) = %v, want %v (mark %d)", tag, rule.LastProposed, curDay, !due(), due(), mark)
			}
			gotRes, err := sweep.Reserved(checking, kerneltest.All(t, f, kernel.Goals), kerneltest.All(t, f, kernel.Earmarks), currency.Rates{Base: "USD"})
			if err != nil || gotRes != usd(min(reserved, 1_00)) { // the rest waits to be transferred
				t.Fatalf("%s: sweep.Reserved = %v (%v), want %d at most 100", tag, gotRes, err, reserved)
			}
		}

		check(fmt.Sprintf("run %d init", run))

		for step := range 55 {
			tag := fmt.Sprintf("run %d step %d day %d", run, step, curDay)
			tab := r.IntN(2)
			switch r.IntN(8) {
			case 0, 1: // Look(t)
				got := sweeps(t, api)
				wantExcess := excess()
				if due() && wantExcess > 0 {
					if len(got.Suggestions) != 1 || got.Suggestions[0].Amount != usd(wantExcess) ||
						got.Suggestions[0].Balance != usd(balance) || got.Suggestions[0].Reserved.Amount+got.Suggestions[0].Coming.Amount != reserved {
						t.Fatalf("%s: Look(%d) got %+v, want amount=%d balance=%d reserved=%d", tag, tab, got.Suggestions, wantExcess, balance, reserved)
					}
					s := got.Suggestions[0]
					tabSeen[tab] = &s
					tabMark[tab] = mark
				} else {
					if len(got.Suggestions) != 0 {
						t.Fatalf("%s: Look(%d) got unexpected suggestions %+v (due=%v excess=%d)", tag, tab, got.Suggestions, due(), wantExcess)
					}
					tabSeen[tab] = nil
				}
				seen["look"]++

			case 2, 3: // Approve(t) — exercises CheckDue and CheckShown
				if tabSeen[tab] == nil {
					continue
				}
				before := f.Store.Dump()
				current := due() && tabMark[tab] == mark
				wantExcess := excess()
				done, err := api.ApproveSweep(t.Context(), *tabSeen[tab], "Sweep")
				switch {
				case approvedMark[tabMark[tab]]:
					// CheckDue via idempotent occasion ID: already approved by this or the other tab.
					if err != nil || done.Changed() || !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("%s: repeat Approve(%d) changed=%v err=%v", tag, tab, done.Changed(), err)
					}
					seen["repeat approve"]++
				case !current:
					// CheckDue guard: dismissed or superseded occasion must be refused.
					if !errors.Is(err, kernel.ErrConflict) || !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("%s: CheckDue expected ErrConflict, got %v", tag, err)
					}
					seen["refused not due"]++
				case tabSeen[tab].Amount.Amount != wantExcess:
					// CheckShown guard: balance changed since Look(t) must be refused.
					if !errors.Is(err, kernel.ErrConflict) || !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("%s: CheckShown expected ErrConflict, got %v", tag, err)
					}
					seen["refused stale amount"]++
				default:
					if err != nil || !done.Changed() {
						t.Fatalf("%s: Approve(%d) failed: changed=%v err=%v", tag, tab, done.Changed(), err)
					}
					closeFlag = closeFlag || (curDay-swept < window)
					balance -= tabSeen[tab].Amount.Amount
					saved += tabSeen[tab].Amount.Amount
					lowFlag = lowFlag || (balance < keep+reserved)
					lostFlag = lostFlag || (balance > keep+reserved)
					approvedMark[mark] = true
					mark = curDay
					swept = curDay
					seen["approved"]++
				}

			case 4: // Dismiss(t)
				if tabSeen[tab] == nil {
					continue
				}
				before := f.Store.Dump()
				current := due() && tabMark[tab] == mark
				rec, err := api.DismissSweep(t.Context(), *tabSeen[tab])
				if current {
					if err != nil || !rec.Changed() {
						t.Fatalf("%s: Dismiss(%d) failed: changed=%v err=%v", tag, tab, rec.Changed(), err)
					}
					mark = curDay
					seen["dismissed"]++
				} else {
					if err != nil || rec.Changed() || !reflect.DeepEqual(before, f.Store.Dump()) {
						t.Fatalf("%s: stale Dismiss(%d) changed=%v err=%v", tag, tab, rec.Changed(), err)
					}
					seen["stale dismiss"]++
				}

			case 5: // Earn
				if balance >= most {
					continue
				}
				txnSeq++
				kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
					ID: fmt.Sprintf("earn-%d", txnSeq), AccountID: "checking", Date: today(), Desc: "Earn", Amount: usd(1_00),
				})
				balance += 1_00
				earned += 1_00
				seen["earned"]++

			case 6: // Spend
				if balance <= 0 {
					continue
				}
				txnSeq++
				kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
					ID: fmt.Sprintf("spend-%d", txnSeq), AccountID: "checking", Date: today(), Desc: "Spend", Amount: usd(-1_00),
				})
				balance -= 1_00
				spent += 1_00
				seen["spent"]++

			case 7: // Tomorrow
				if curDay >= days {
					continue
				}
				curDay++
				f.Clock.Set(today())
				seen["tomorrow"]++
			}
			check(tag)
		}
	}

	for _, kind := range []string{
		"look", "approved", "repeat approve", "dismissed", "stale dismiss",
		"refused not due", "refused stale amount", "earned", "spent", "tomorrow",
	} {
		if seen[kind] < 10 {
			t.Errorf("%q happened %d times, which says little: %v", kind, seen[kind], seen)
		}
	}
}

// TestMonthlySweepFollowsTheWindowSpecification verifies that RunMonthlySweep upholds Sweep.tla's
// OncePerWindow, KeepsTheFloor, and MovesTheWholeRest invariants using a calendar month as the window,
// even when another device's preferences mark has not synced yet.
func TestMonthlySweepFollowsTheWindowSpecification(t *testing.T) {
	const keep = int64(2_00)
	r := rand.New(rand.NewPCG(691, 12))
	seen := map[string]int{}
	base := time.Date(2026, time.January, 15, 0, 0, 0, 0, time.UTC)

	for run := range 40 {
		f := kerneltest.New(t)
		f.Clock.Set(base)
		checking := asset("checking", "Checking", domain.TypeChecking)
		checking.OpeningBalance = usd(3_00)
		savings := asset("savings", "Savings", domain.TypeSavings)
		savings.OpeningBalance = usd(0)
		kerneltest.Seed(t, f, kernel.Accounts, checking, savings)
		rawPrefs := `{"sweepEnabled":true,"sweepFromAccountId":"checking","sweepToAccountId":"savings","sweepBufferMinor":200}`
		f.Store.Write(t, "settingskv", "cashflux:prefs", rawPrefs)
		api := accounts.New(f.Kernel)

		balance, saved := int64(3_00), int64(0)
		earned, spent := int64(0), int64(0)
		monthOffset := 0
		sweptMonths := map[int]bool{}
		txnSeq := 0
		today := func() time.Time { return base.AddDate(0, monthOffset, 0) }

		for step := range 25 {
			tag := fmt.Sprintf("run %d step %d month %d", run, step, monthOffset)
			switch r.IntN(5) {
			case 0, 1: // RunMonthlySweep
				moved, err := api.RunMonthlySweep(t.Context(), "Monthly sweep")
				if err != nil {
					t.Fatalf("%s: RunMonthlySweep: %v", tag, err)
				}
				wantExcess, err := sweep.Excess(balance, keep, 0, 0)
				if err != nil {
					t.Fatal(err)
				}
				if sweptMonths[monthOffset] || wantExcess == 0 {
					if !moved.Amount.IsZero() {
						t.Fatalf("%s: swept %v when alreadySwept=%v excess=%d", tag, moved.Amount, sweptMonths[monthOffset], wantExcess)
					}
					if sweptMonths[monthOffset] {
						seen["blocked same month"]++
					} else {
						seen["nothing to move"]++
					}
				} else {
					if moved.Amount != usd(wantExcess) {
						t.Fatalf("%s: swept %v, want %d", tag, moved.Amount, wantExcess)
					}
					balance -= wantExcess
					saved += wantExcess
					sweptMonths[monthOffset] = true
					if balance != keep {
						t.Fatalf("%s: balance=%d after sweep, want floor %d", tag, balance, keep)
					}
					seen["swept"]++
				}
			case 2: // Simulate unsynced preferences mark from another device
				f.Store.Write(t, "settingskv", "cashflux:prefs", rawPrefs)
				seen["dropped prefs mark"]++
			case 3: // Earn or Spend
				txnSeq++
				delta := int64(1_00)
				if r.IntN(2) == 0 && balance > 0 {
					delta = -1_00
					spent += 1_00
				} else {
					earned += 1_00
				}
				kerneltest.Seed(t, f, kernel.Transactions, domain.Transaction{
					ID: fmt.Sprintf("m-%d", txnSeq), AccountID: "checking", Date: today(), Desc: "Move", Amount: usd(delta),
				})
				balance += delta
			case 4: // Next month
				monthOffset++
				f.Clock.Set(today())
				seen["next month"]++
			}
			chk, err := api.Balance(t.Context(), "checking")
			if err != nil || chk.Now != usd(balance) {
				t.Fatalf("%s: checking = %v (%v), want %d", tag, chk.Now, err, balance)
			}
			sav, err := api.Balance(t.Context(), "savings")
			if err != nil || sav.Now != usd(saved) {
				t.Fatalf("%s: savings = %v (%v), want %d", tag, sav.Now, err, saved)
			}
			if balance+saved != 3_00+earned-spent {
				t.Fatalf("%s: money not conserved", tag)
			}
		}
	}
	for _, kind := range []string{"swept", "blocked same month", "nothing to move", "dropped prefs mark", "next month"} {
		if seen[kind] < 10 {
			t.Errorf("%q happened %d times, which says little: %v", kind, seen[kind], seen)
		}
	}
}
