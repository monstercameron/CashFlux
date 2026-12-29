// SPDX-License-Identifier: MIT

package transactions_test

import (
	"errors"
	"fmt"
	"math/big"
	"math/rand/v2"
	"reflect"
	"slices"
	"testing"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/transactions"
	"github.com/monstercameron/CashFlux/internal/money"
	"github.com/monstercameron/CashFlux/internal/settings"
	"github.com/monstercameron/CashFlux/internal/transfer"
)

// side is what formal/transactions/Transfer.tla knows of a transaction. The specification leaves out the
// account and the direction, which two sides of a transfer must not share.
type side struct {
	account string
	comesIn bool
	size    int64
	other   string // the side it is joined with, or empty
	gone    bool
	version int
}

// shown is a transaction on a page as it was at one moment. The form of a transfer is that of the side the
// money left, whichever side it is opened from.
type shown struct {
	ref     transactions.Ref
	form    transactions.Form
	record  domain.Transaction
	version int
}

// transferRun is the transactions of the specification next to the real ones.
type transferRun struct {
	f    *kerneltest.Fixture
	api  transactions.API
	ids  []string
	want map[string]side
}

func newTransferRun(t *testing.T) *transferRun {
	t.Helper()
	run := &transferRun{ids: []string{"a", "b", "c", "d"}, want: map[string]side{
		"a": {account: "checking", size: 100}, "b": {account: "savings", comesIn: true, size: 100},
		"c": {account: "card", comesIn: true, size: 200}, "d": {account: "savings", size: 200}}}
	run.f, run.api = household(t)
	for _, id := range run.ids {
		row := spent(id, "Bank "+id, "", day(16), run.want[id].size)
		if row.AccountID = run.want[id].account; run.want[id].comesIn {
			row.Amount = row.Amount.Neg()
		}
		kerneltest.Seed(t, run.f, kernel.Transactions, row)
	}
	return run
}

// look is Look: the page shows everything as it is now.
func (run *transferRun) look(t *testing.T) map[string]shown {
	t.Helper()
	page := map[string]shown{}
	for _, id := range run.ids {
		if !run.want[id].gone {
			page[id] = shown{refs(t, run.api, id)[0], form(t, run.api, id), record(t, run.f, kernel.Transactions, id), run.want[id].version}
		}
	}
	return page
}

// stale is CheckSeen: the error for a transaction that is not as the page shows it, or nil. One that was
// changed and changed back passes for the same, which the specification does not know.
func (run *transferRun) stale(t *testing.T, page map[string]shown, id string) error {
	t.Helper()
	if run.want[id].gone {
		return kernel.ErrNotFound
	}
	changed := refs(t, run.api, id)[0] != page[id].ref
	switch {
	case changed && page[id].version == run.want[id].version:
		t.Fatalf("%s has another stamp, and nobody changed it", id)
	case !changed && !reflect.DeepEqual(page[id].record, record(t, run.f, kernel.Transactions, id)):
		t.Fatalf("%s is not as the page shows it and has the same stamp", id)
	case changed:
		return kernel.ErrConflict
	}
	return nil
}

// join says why Join does not take place, or nothing.
func (run *transferRun) join(t *testing.T, page map[string]shown, from, to string) (code string, err error) {
	t.Helper()
	x, y := run.want[from], run.want[to]
	if err := run.stale(t, page, from); err != nil {
		return "", err
	}
	if x.other != "" {
		return transactions.ProblemPairTaken, nil
	}
	if err := run.stale(t, page, to); err != nil {
		return "", err
	}
	switch {
	case x.account == y.account:
		return transactions.ProblemPairSame, nil
	case y.other != "":
		return transactions.ProblemPairTaken, nil
	case x.comesIn == y.comesIn:
		return transactions.ProblemPairWay, nil
	case x.size != y.size:
		return transactions.ProblemPairAmount, nil
	}
	return "", nil
}

// both changes a transaction and the other side of its transfer.
func (run *transferRun) both(id string, change func(*side)) {
	for _, each := range []string{id, run.want[id].other} {
		if each != "" {
			next := run.want[each]
			change(&next)
			next.version++
			run.want[each] = next
		}
	}
}

// check holds the real transactions against those of the specification, and Balanced for them.
func (run *transferRun) check(t *testing.T) {
	t.Helper()
	groups := map[string][]domain.Transaction{}
	for _, id := range run.ids {
		want := run.want[id]
		if there := exists(t, run.f, kernel.Transactions, id); there == want.gone {
			t.Fatalf("%s is there: %v, want %+v", id, there, want)
		}
		if want.gone {
			continue
		}
		got := record(t, run.f, kernel.Transactions, id)
		amount := usd(want.size)
		if !want.comesIn {
			amount = amount.Neg()
		}
		if got.Amount != amount || got.AccountID != want.account || got.TransferAccountID != run.want[want.other].account || (got.TransferGroupID == "") != (want.other == "") {
			t.Fatalf("%s is %+v, want %+v", id, got, want)
		}
		if got.TransferGroupID != "" {
			groups[got.TransferGroupID] = append(groups[got.TransferGroupID], got)
		}
	}
	for group, sides := range groups {
		if len(sides) != 2 || run.want[sides[0].ID].other != sides[1].ID || sides[0].Amount.Amount+sides[1].Amount.Amount != 0 ||
			sides[0].TransferAccountID != sides[1].AccountID || sides[1].TransferAccountID != sides[0].AccountID {
			t.Fatalf("the transfer %s is not balanced: %+v", group, sides)
		}
	}
}

// The actions of formal/transactions/Transfer.tla on two pages: Look, Join, End, Edit and Remove, from
// either side and also with what a page showed before something changed. TLC checks every order of a few
// steps; here the real commands have to do the same in each of many steps (#304).
func TestTransfersFollowTheSpecification(t *testing.T) {
	r := rand.New(rand.NewPCG(304, 5))
	happened := map[string]int{}
	for range 100 {
		run := newTransferRun(t)
		pages := []map[string]shown{run.look(t), run.look(t)}
		for range 40 {
			page := pages[r.IntN(len(pages))]
			if sometimes(r, 4) {
				clear(page)
				for id, now := range run.look(t) {
					page[id] = now
				}
				continue
			}
			id, other := oneOf(r, run.ids...), oneOf(r, run.ids...)
			on, ok := page[id]
			with, both := page[other]
			if !ok {
				continue // the page shows that it is gone
			}
			action := r.IntN(12)
			if action >= 8 && action < 11 {
				id = on.form.ID // what the form changes
			}
			before, was, ref := run.f.Store.Dump(), run.want[id], page[id].ref
			why, code := run.stale(t, page, id), ""
			var name string
			var change func()
			var err error
			switch {
			case action < 6:
				if !both || id == other {
					continue
				}
				name = "join"
				code, why = run.join(t, page, id, other)
				_, err = run.api.MakeTransfer(t.Context(), transactions.Pairing{Transaction: ref, Other: &with.ref})
				change = func() {
					run.both(id, func(s *side) { s.other = other })
					run.both(other, func(s *side) { s.other = id })
				}
			case action < 8:
				if why == nil && was.other == "" {
					continue
				}
				name = "end"
				_, err = run.api.EndTransfer(t.Context(), ref)
				change = func() { run.both(id, func(s *side) { s.other = "" }) }
			case action < 11:
				next := oneOf(r, int64(100), 200)
				if why == nil && next == was.size {
					continue
				}
				name = "edit"
				edit := on.form.Edit
				same(t, "the form is for", transactions.Ref{ID: edit.ID, Stamp: edit.Stamp}, ref)
				edit.Amount = size(next)
				// The specification knows no categories. A payment needs one that fits its direction, and an edit
				// without it is refused like any other step that is not allowed.
				if !on.record.IsTransfer() {
					switch {
					case sometimes(r, 4):
						if edit.CategoryID = ""; why == nil {
							code = transactions.ProblemCategory
						}
					case was.comesIn:
						edit.CategoryID = "pay"
					default:
						edit.CategoryID = "fun"
					}
				}
				_, err = run.api.Edit(t.Context(), edit)
				change = func() { run.both(id, func(s *side) { s.size = next }) }
			default:
				name = "remove"
				_, err = run.api.Remove(t.Context(), []transactions.Ref{ref})
				change = func() { run.both(id, func(s *side) { s.gone = true }) }
			}
			switch {
			case why != nil:
				if !errors.Is(err, why) {
					t.Fatalf("%s of %s and %s: %v, want %v", name, id, other, err, why)
				}
				name = "unseen " + name
			case code != "":
				if got := codes(t, err); !slices.Equal(got, []string{code}) {
					t.Fatalf("%s of %s and %s: %v, want %s", name, id, other, got, code)
				}
				name = code
			case err != nil:
				t.Fatalf("%s of %s and %s: %v", name, id, other, err)
			default:
				if was.other != "" {
					name += " of a transfer"
				}
				change()
			}
			if (why != nil || code != "") && !reflect.DeepEqual(run.f.Store.Dump(), before) {
				t.Fatalf("%s was refused and changed something", name)
			}
			happened[name]++
			run.check(t)
		}
	}
	for _, name := range []string{"join", "end of a transfer", "edit", "edit of a transfer", "remove", "remove of a transfer",
		"unseen join", "unseen end", "unseen edit", "unseen remove", transactions.ProblemPairTaken, transactions.ProblemPairAmount, transactions.ProblemCategory} {
		if happened[name] < 10 {
			t.Errorf("%q happened %d times, which says little: %v", name, happened[name], happened)
		}
	}
}

// fxRateSpec mirrors the saved USD->EUR rational rate num/den in formal/transactions/TransferFX.tla.
type fxRateSpec struct {
	name string
	num  int64
	den  int64
}

func (r fxRateSpec) has() bool { return r.num > 0 && r.den > 0 }

func (r fxRateSpec) convert(amt int64) int64 {
	if r.den <= 0 {
		return 0
	}
	return (2*amt*r.num + r.den) / (2 * r.den)
}

func (r fxRateSpec) ratesTable(t *testing.T) currency.Rates {
	t.Helper()
	table := currency.Rates{Base: "USD", Rates: map[string]money.Rate{}}
	if r.has() {
		// Rates["EUR"] is USD per 1 EUR = den / num, so USD -> EUR multiplies by num / den.
		eurPerUSD, err := money.NewRate(r.den, r.num)
		if err != nil {
			t.Fatal(err)
		}
		table.Rates["EUR"] = eurPerUSD
	}
	return table
}

// fxSlot mirrors one slot ("out", "in", "fee") of formal/transactions/TransferFX.tla.
type fxSlot struct {
	id      string
	kind    string // "", "transfer", "payment", "fee"
	acct    string
	curr    string
	dir     int // -1 leaving, +1 arriving
	size    int64
	other   string // partner slot key ("in" or "out"), or ""
	version int
}

type fxReq struct {
	active   bool
	from, to string
	amt, fee int64
	rate     fxRateSpec
	explicit bool
}

type transferFXRun struct {
	f             *kerneltest.Fixture
	api           transactions.API
	accts         map[string]domain.Account
	fxRate        fxRateSpec
	slots         map[string]fxSlot
	req           fxReq
	createReceipt kernel.Receipt
	hasReceipt    bool
	createdVer    int
	nextSeq       int
}

var (
	fxNoRate    = fxRateSpec{name: "none"}
	fxSmallRate = fxRateSpec{name: "small", num: 1, den: 3}
	fxBigRate   = fxRateSpec{name: "big", num: 3, den: 2}
	fxAllRates  = []fxRateSpec{fxNoRate, fxSmallRate, fxBigRate}
)

func newTransferFXRun(t *testing.T, initialRate fxRateSpec) *transferFXRun {
	t.Helper()
	f, api := household(t)
	run := &transferFXRun{
		f:     f,
		api:   api,
		accts: map[string]domain.Account{},
		slots: map[string]fxSlot{},
	}
	for _, id := range []string{"checking", "savings", "euro", "swiss"} {
		run.accts[id] = record(t, f, kernel.Accounts, id)
	}
	run.setRate(t, initialRate)
	return run
}

func (run *transferFXRun) setRate(t *testing.T, rate fxRateSpec) {
	t.Helper()
	table := rate.ratesTable(t)
	_, err := run.f.Kernel.Do(t.Context(), kernel.Command{Name: "test.fxrate", Needs: kernel.EditRecords, Plan: func(tx *kernel.Tx) error {
		return kernel.PutSettings(tx, settings.Settings{BaseCurrency: "USD", FXRates: table.Rates})
	}})
	if err != nil {
		t.Fatal(err)
	}
	run.fxRate = rate
}

func (run *transferFXRun) look(t *testing.T) map[string]shown {
	t.Helper()
	snap := map[string]shown{}
	for key, slot := range run.slots {
		if slot.version == 0 {
			continue
		}
		snap[key] = shown{
			ref:     refs(t, run.api, slot.id)[0],
			form:    form(t, run.api, slot.id),
			record:  record(t, run.f, kernel.Transactions, slot.id),
			version: slot.version,
		}
	}
	return snap
}

func (run *transferFXRun) stale(t *testing.T, snap map[string]shown, key string) error {
	t.Helper()
	on, ok := snap[key]
	if !ok {
		return kernel.ErrNotFound
	}
	slot := run.slots[key]
	if slot.version == 0 || slot.id != on.record.ID {
		return kernel.ErrNotFound
	}
	nowRef := refs(t, run.api, slot.id)[0]
	if nowRef != on.ref {
		return kernel.ErrConflict
	}
	if !reflect.DeepEqual(on.record, record(t, run.f, kernel.Transactions, slot.id)) {
		t.Fatalf("slot %s (%s) changed without stamp change", key, slot.id)
	}
	return nil
}

func (run *transferFXRun) clearFeesIfIdle() bool {
	return run.slots["out"].version == 0 && run.slots["in"].version == 0
}

// checkFX asserts all formal/transactions/TransferFX.tla invariants (PairedLegs, FeeNotHidden,
// RateRequired, Conservation) against the real kernel store.
func (run *transferFXRun) checkFX(t *testing.T) {
	t.Helper()
	for key, slot := range run.slots {
		if slot.version == 0 {
			if slot.id != "" && exists(t, run.f, kernel.Transactions, slot.id) {
				t.Fatalf("slot %s (%s) should be gone", key, slot.id)
			}
			continue
		}
		got := record(t, run.f, kernel.Transactions, slot.id)
		wantAmt := money.New(int64(slot.dir)*slot.size, slot.curr)
		if got.Amount != wantAmt || got.AccountID != slot.acct {
			t.Fatalf("slot %s (%s): got %+v, want amount=%v acct=%s", key, slot.id, got, wantAmt, slot.acct)
		}
		if slot.kind == "fee" {
			if got.IsTransfer() || got.TransferGroupID != "" || !got.Amount.IsNegative() {
				t.Fatalf("FeeNotHidden violated on %s: %+v", slot.id, got)
			}
			continue
		}
		if slot.other != "" {
			partner := run.slots[slot.other]
			if partner.version == 0 || partner.other != key || partner.kind != "transfer" {
				t.Fatalf("PairedLegs violated in model for %s -> %s", key, slot.other)
			}
			otherRec := record(t, run.f, kernel.Transactions, partner.id)
			if got.TransferGroupID == "" || got.TransferGroupID != otherRec.TransferGroupID ||
				got.TransferAccountID != otherRec.AccountID || otherRec.TransferAccountID != got.AccountID ||
				got.AccountID == otherRec.AccountID || got.Amount.IsZero() || otherRec.Amount.IsZero() ||
				got.Amount.IsNegative() == otherRec.Amount.IsNegative() {
				t.Fatalf("PairedLegs violated in store: %+v vs %+v", got, otherRec)
			}
			if got.Amount.Currency == otherRec.Amount.Currency && got.Amount.Amount+otherRec.Amount.Amount != 0 {
				t.Fatalf("Conservation violated on same-currency pair: %v vs %v", got.Amount, otherRec.Amount)
			}
		} else if got.IsTransfer() || got.TransferGroupID != "" {
			t.Fatalf("slot %s should be unpaired payment, got %+v", slot.id, got)
		}
	}
	if !run.req.active {
		return
	}
	outSlot, inSlot, feeSlot := run.slots["out"], run.slots["in"], run.slots["fee"]
	if outSlot.version == 0 || inSlot.version == 0 {
		t.Fatalf("active transfer missing leg: out=%+v in=%+v", outSlot, inSlot)
	}
	// FeeNotHidden
	if run.req.fee > 0 {
		if feeSlot.version == 0 || feeSlot.kind != "fee" || feeSlot.acct != run.req.from || feeSlot.size != run.req.fee || outSlot.size != run.req.amt {
			t.Fatalf("FeeNotHidden violated: req=%+v out=%+v fee=%+v", run.req, outSlot, feeSlot)
		}
	} else if feeSlot.version != 0 {
		t.Fatalf("unexpected fee row when req.fee == 0: %+v", feeSlot)
	}
	// Conservation: source outflow + fee == req.amt + req.fee
	feeAmt := int64(0)
	if feeSlot.version > 0 {
		feeAmt = feeSlot.size
	}
	if outSlot.size+feeAmt != run.req.amt+run.req.fee {
		t.Fatalf("source outflow mismatch: %d + %d != %d + %d", outSlot.size, feeAmt, run.req.amt, run.req.fee)
	}
	fromCurr, toCurr := run.accts[run.req.from].Currency, run.accts[run.req.to].Currency
	if fromCurr == toCurr {
		if inSlot.size != outSlot.size {
			t.Fatalf("same-currency conservation violated: out=%d in=%d", outSlot.size, inSlot.size)
		}
		return
	}
	// RateRequired + cross-currency Conservation
	if !run.req.explicit {
		if !run.req.rate.has() || run.req.rate.convert(run.req.amt) <= 0 {
			t.Fatalf("RateRequired violated: req=%+v", run.req)
		}
		if inSlot.size != run.req.rate.convert(outSlot.size) {
			t.Fatalf("rate-converted amount mismatch: got %d, want %d", inSlot.size, run.req.rate.convert(outSlot.size))
		}
		drift := new(big.Int).Sub(
			new(big.Int).Mul(big.NewInt(inSlot.size), big.NewInt(run.req.rate.den)),
			new(big.Int).Mul(big.NewInt(outSlot.size), big.NewInt(run.req.rate.num)),
		)
		absTwice := new(big.Int).Abs(new(big.Int).Mul(big.NewInt(2), drift))
		if absTwice.Cmp(big.NewInt(run.req.rate.den)) > 0 {
			t.Fatalf("FX drift %s exceeds half unit for den %d", drift, run.req.rate.den)
		}
	}
}

// TestCrossCurrencyTransfersFollowTheSpecification walks the transitions of
// formal/transactions/TransferFX.tla (Look, SetRate, CreateTransfer with FX rates/fees/explicit
// received, MakeTransfer cross-currency create/pair, EditTransfer, EndTransfer, RemoveTransfer,
// UndoCreate) on two concurrent pages against the real transfer builder and kernel transactions API.
func TestCrossCurrencyTransfersFollowTheSpecification(t *testing.T) {
	r := rand.New(rand.NewPCG(304, 6))
	happened := map[string]int{}
	for range 120 {
		run := newTransferFXRun(t, oneOf(r, fxAllRates...))
		pages := []map[string]shown{run.look(t), run.look(t)}
		for range 30 {
			page := pages[r.IntN(len(pages))]
			switch r.IntN(16) {
			case 0, 1: // Look(p)
				clear(page)
				for k, v := range run.look(t) {
					page[k] = v
				}
				happened["look"]++
			case 2: // SetRate(r) — changing rates must never disturb already-booked transfers
				run.setRate(t, oneOf(r, fxAllRates...))
				happened["set rate"]++
			case 3, 4, 5, 6: // CreateTransfer via transfer.Build (same-currency, FX rate, FX explicit, optional fee)
				if !run.clearFeesIfIdle() {
					continue
				}
				// Clear any leftover standalone fee from a previous removed transfer so the slot is clean.
				if fee := run.slots["fee"]; fee.version > 0 {
					done(t)(run.api.Remove(t.Context(), refs(t, run.api, fee.id)))
					run.slots["fee"] = fxSlot{id: fee.id}
				}
				toID := oneOf(r, "savings", "euro", "euro", "swiss")
				amt := oneOf(r, int64(1), 1, 2, 100)
				fee := oneOf(r, int64(0), 1, 25)
				explicitRecv := oneOf(r, int64(0), 0, 0, 1, 2)
				run.nextSeq++
				opID := fmt.Sprintf("fx-op-%d", run.nextSeq)
				before := run.f.Store.Dump()
				fromAcc, toAcc := run.accts["checking"], run.accts[toID]
				rows, err := transfer.Build(fromAcc, toAcc, transfer.Details{
					ID: opID, Amount: amt, Received: explicitRecv, Fee: fee, Date: day(16),
				}, run.fxRate.ratesTable(t))
				sameCurr := fromAcc.Currency == toAcc.Currency
				hasRate := toID == "euro" && run.fxRate.has()
				switch {
				case !sameCurr && explicitRecv == 0 && !hasRate:
					if !errors.Is(err, transfer.ErrNoRate) {
						t.Fatalf("missing rate (%s): got %v, want ErrNoRate", toID, err)
					}
					if !reflect.DeepEqual(run.f.Store.Dump(), before) {
						t.Fatal("refused missing-rate transfer changed store")
					}
					happened["refused missing rate"]++
				case !sameCurr && explicitRecv == 0 && run.fxRate.convert(amt) == 0:
					if !errors.Is(err, transfer.ErrAmount) {
						t.Fatalf("zero-converted (%d at %+v): got %v, want ErrAmount", amt, run.fxRate, err)
					}
					if !reflect.DeepEqual(run.f.Store.Dump(), before) {
						t.Fatal("refused zero-converted transfer changed store")
					}
					happened["refused zero converted"]++
				case err != nil:
					t.Fatalf("unexpected Build error: %v", err)
				default:
					receipt, doErr := run.f.Kernel.Do(t.Context(), kernel.Command{
						Name:  "test.transfer.create",
						Needs: kernel.EditRecords,
						Plan: func(tx *kernel.Tx) error {
							for _, row := range rows.All() {
								if err := kernel.Create(tx, kernel.Transactions, row); err != nil {
									return err
								}
							}
							return nil
						},
					})
					if doErr != nil {
						t.Fatalf("create transfer rows: %v", doErr)
					}
					run.createReceipt = receipt
					run.hasReceipt = true
					run.createdVer = 1
					inSize := amt
					if !sameCurr {
						if explicitRecv > 0 {
							inSize = explicitRecv
						} else {
							inSize = run.fxRate.convert(amt)
						}
					}
					run.slots["out"] = fxSlot{id: rows.Out.ID, kind: "transfer", acct: "checking", curr: "USD", dir: -1, size: amt, other: "in", version: 1}
					run.slots["in"] = fxSlot{id: rows.In.ID, kind: "transfer", acct: toID, curr: toAcc.Currency, dir: 1, size: inSize, other: "out", version: 1}
					if rows.Fee != nil {
						run.slots["fee"] = fxSlot{id: rows.Fee.ID, kind: "fee", acct: "checking", curr: "USD", dir: -1, size: fee, version: 1}
						happened["create with fee"]++
					} else {
						run.slots["fee"] = fxSlot{}
					}
					run.req = fxReq{active: true, from: "checking", to: toID, amt: amt, fee: fee, rate: run.fxRate, explicit: explicitRecv > 0}
					switch {
					case sameCurr:
						happened["create same"]++
					case explicitRecv > 0:
						happened["create fx explicit"]++
					default:
						happened["create fx rate"]++
					}
				}
			case 7: // CreateTransfer via api.MakeTransfer (cross-currency missing vs valid Received)
				if !run.clearFeesIfIdle() {
					continue
				}
				if fee := run.slots["fee"]; fee.version > 0 {
					done(t)(run.api.Remove(t.Context(), refs(t, run.api, fee.id)))
					run.slots["fee"] = fxSlot{id: fee.id}
				}
				run.nextSeq++
				srcID := fmt.Sprintf("fx-src-%d", run.nextSeq)
				dstID := fmt.Sprintf("fx-dst-%d", run.nextSeq)
				amt := oneOf(r, int64(50), 100)
				kerneltest.Seed(t, run.f, kernel.Transactions, spent(srcID, "Wire", "", day(16), amt))
				srcRef := refs(t, run.api, srcID)[0]
				before := run.f.Store.Dump()
				if sometimes(r, 2) {
					// Omitting Received when creating a cross-currency other side must be refused.
					_, err := run.api.MakeTransfer(t.Context(), transactions.Pairing{Transaction: srcRef, NewID: dstID, AccountID: "euro"})
					if got := codes(t, err); !slices.Equal(got, []string{transactions.ProblemReceived}) {
						t.Fatalf("MakeTransfer missing received: got %v", err)
					}
					if !reflect.DeepEqual(run.f.Store.Dump(), before) {
						t.Fatal("refused MakeTransfer changed store")
					}
					done(t)(run.api.Remove(t.Context(), []transactions.Ref{srcRef}))
					happened["make missing received"]++
				} else {
					recv := money.New(oneOf(r, int64(45), 90), "EUR")
					done(t)(run.api.MakeTransfer(t.Context(), transactions.Pairing{Transaction: srcRef, NewID: dstID, AccountID: "euro", Received: &recv}))
					run.slots["out"] = fxSlot{id: srcID, kind: "transfer", acct: "checking", curr: "USD", dir: -1, size: amt, other: "in", version: 1}
					run.slots["in"] = fxSlot{id: dstID, kind: "transfer", acct: "euro", curr: "EUR", dir: 1, size: recv.Amount, other: "out", version: 1}
					run.slots["fee"] = fxSlot{}
					run.req = fxReq{active: true, from: "checking", to: "euro", amt: amt, rate: run.fxRate, explicit: true}
					run.hasReceipt = false
					happened["make fx"]++
				}
			case 8, 9, 10: // EditTransfer(p, s, newAmt, newRecv)
				key := oneOf(r, "out", "in")
				on, ok := page[key]
				if !ok || !on.record.IsTransfer() {
					continue
				}
				// Form always opens on the outgoing side ("out"), matching Transfer.tla / save.go.
				formSlotKey := "out"
				if on.form.ID != run.slots["out"].id && on.record.ID == run.slots["in"].id {
					formSlotKey = "in"
				}
				why := run.stale(t, page, formSlotKey)
				if why == nil && on.form.FormStamp != "" {
					if now, err := run.api.Form(t.Context(), on.form.ID, transactions.Seed{}); err == nil && now.FormStamp != on.form.FormStamp {
						why = kernel.ErrConflict
					}
				}
				sameCurr := !on.form.TwoCurrency
				newAmt := oneOf(r, int64(1), 2, 100)
				newRecv := oneOf(r, int64(0), 1, 2)
				edit := on.form.Edit
				edit.Amount = size(newAmt)
				code := ""
				if !sameCurr {
					if newRecv == 0 {
						edit.Received = nil
						if why == nil {
							code = transactions.ProblemReceived
						}
					} else {
						m := money.New(newRecv, run.accts[run.slots["in"].acct].Currency)
						edit.Received = &m
					}
				}
				before := run.f.Store.Dump()
				editRec, err := run.api.Edit(t.Context(), edit)
				switch {
				case why != nil:
					if !errors.Is(err, why) {
						t.Fatalf("stale edit (%s): got %v, want %v", key, err, why)
					}
					if !reflect.DeepEqual(run.f.Store.Dump(), before) {
						t.Fatal("refused stale edit changed store")
					}
					happened["unseen edit"]++
				case code != "":
					if got := codes(t, err); !slices.Equal(got, []string{code}) {
						t.Fatalf("cross-currency edit without received: got %v, want %s", err, code)
					}
					if !reflect.DeepEqual(run.f.Store.Dump(), before) {
						t.Fatal("refused cross-currency edit changed store")
					}
					happened["edit missing received"]++
				case err != nil:
					t.Fatalf("edit transfer: %v", err)
				default:
					outS := run.slots["out"]
					inS := run.slots["in"]
					changed := newAmt != outS.size || (sameCurr && newAmt != inS.size) || (!sameCurr && newRecv != inS.size)
					if editRec.Changed() != changed {
						t.Fatalf("edit Changed()=%v, want %v (out %d->%d, in %d->%d, same=%v)", editRec.Changed(), changed, outS.size, newAmt, inS.size, newRecv, sameCurr)
					}
					if !changed {
						continue
					}
					outS.size = newAmt
					outS.version++
					if sameCurr {
						inS.size = newAmt
					} else {
						inS.size = newRecv
						run.req.explicit = true
					}
					inS.version++
					run.slots["out"], run.slots["in"] = outS, inS
					run.req.amt = newAmt
					if sameCurr {
						happened["edit same"]++
					} else {
						happened["edit fx"]++
					}
				}
			case 11: // EndTransfer(p, s)
				key := oneOf(r, "out", "in")
				on, ok := page[key]
				if !ok || !on.record.IsTransfer() {
					continue
				}
				why := run.stale(t, page, key)
				before := run.f.Store.Dump()
				_, err := run.api.EndTransfer(t.Context(), on.ref)
				if why != nil {
					if !errors.Is(err, why) {
						t.Fatalf("stale end (%s): got %v, want %v", key, err, why)
					}
					if !reflect.DeepEqual(run.f.Store.Dump(), before) {
						t.Fatal("refused stale end changed store")
					}
					happened["unseen end"]++
				} else if err != nil {
					t.Fatalf("end transfer: %v", err)
				} else {
					for _, k := range []string{"out", "in"} {
						s := run.slots[k]
						if s.version > 0 {
							s.kind, s.other = "payment", ""
							s.version++
							run.slots[k] = s
						}
					}
					run.req = fxReq{}
					happened["end"]++
				}
			case 12, 13: // UndoCreate (atomic undo of out, in, fee; refused with ErrConflict if stale)
				if !run.hasReceipt {
					continue
				}
				stale := run.slots["out"].version != run.createdVer ||
					run.slots["in"].version != run.createdVer ||
					(run.slots["fee"].version > 0 && run.slots["fee"].version != run.createdVer)
				before := run.f.Store.Dump()
				_, err := run.f.Kernel.Undo(t.Context(), run.createReceipt)
				if stale {
					if !errors.Is(err, kernel.ErrConflict) {
						t.Fatalf("stale UndoCreate: got %v, want ErrConflict", err)
					}
					if !reflect.DeepEqual(run.f.Store.Dump(), before) {
						t.Fatal("refused stale UndoCreate changed store")
					}
					happened["refused stale undo"]++
				} else if err != nil {
					t.Fatalf("fresh UndoCreate failed: %v", err)
				} else {
					for _, k := range []string{"out", "in", "fee"} {
						run.slots[k] = fxSlot{id: run.slots[k].id}
					}
					run.req = fxReq{}
					run.hasReceipt = false
					happened["undo create"]++
				}
			default: // RemoveTransfer(p, s)
				key := oneOf(r, "out", "in")
				on, ok := page[key]
				if !ok {
					continue
				}
				why := run.stale(t, page, key)
				before := run.f.Store.Dump()
				_, err := run.api.Remove(t.Context(), []transactions.Ref{on.ref})
				if why != nil {
					if !errors.Is(err, why) {
						t.Fatalf("stale remove (%s): got %v, want %v", key, err, why)
					}
					if !reflect.DeepEqual(run.f.Store.Dump(), before) {
						t.Fatal("refused stale remove changed store")
					}
					happened["unseen remove"]++
				} else if err != nil {
					t.Fatalf("remove transfer: %v", err)
				} else {
					s := run.slots[key]
					partnerKey := s.other
					run.slots[key] = fxSlot{id: s.id}
					if partnerKey != "" {
						p := run.slots[partnerKey]
						run.slots[partnerKey] = fxSlot{id: p.id}
					}
					run.req = fxReq{}
					happened["remove"]++
				}
			}
			run.checkFX(t)
		}
	}
	for _, name := range []string{
		"look", "set rate", "create same", "create fx rate", "create fx explicit", "create with fee",
		"refused missing rate", "refused zero converted", "make fx", "make missing received",
		"edit same", "edit fx", "edit missing received", "end", "remove",
		"undo create", "refused stale undo",
		"unseen edit", "unseen end", "unseen remove",
	} {
		if happened[name] < 10 {
			t.Errorf("%q happened %d times, which says little: %v", name, happened[name], happened)
		}
	}
}
