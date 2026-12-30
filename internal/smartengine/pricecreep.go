// SPDX-License-Identifier: MIT

package smartengine

import (
	"maps"
	"slices"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/payeebase"
	"github.com/monstercameron/CashFlux/internal/smart"
	"github.com/monstercameron/CashFlux/internal/textutil"
)

const (
	// priceCreepCycles is N — the number of consecutive cycles a recurring must
	// post above its expected amount before the creep is trusted (not one-off).
	priceCreepCycles = 2
	// priceCreepTolBps is the tolerance band above expected that still counts as
	// "on price" — 1% (100 basis points) absorbs rounding and tiny variation.
	priceCreepTolBps = 100
	// priceCreepMinExpected ignores trivial recurrings where a few cents of
	// creep isn't worth a flag.
	priceCreepMinExpected = 5_00
	// priceCreepLookback is how many cycles back the detector scans.
	priceCreepLookback = priceCreepCycles + 2
	// priceCreepMaxRatio caps a plausible creep at 3× the expected amount: a
	// "charge" that far above the set price is almost certainly a different
	// purchase mis-matched into the bill's window, not the bill's new price.
	priceCreepMaxRatio = 3
)

// priceCreepAdvice and priceCreepActionLabel are the engine's user-facing copy,
// kept as constants (this pure package cannot call uistate.T).
const (
	priceCreepAdvice      = "Accept the new price or make it a task to cancel or downgrade."
	priceCreepActionLabel = "Review the price"
)

// Creep is one detected price-creep finding: a recurring whose matched actual
// charges have run above its expected amount for priceCreepCycles cycles. All
// amounts are minor units of Currency, magnitudes (positive).
type Creep struct {
	Currency      string
	RecurringID   string
	Label         string
	ExpectedMinor int64
	NewMinor      int64 // most recent cycle's actual charge
	Cycles        int   // consecutive cycles above expected (>= priceCreepCycles)
	CategoryID    string
	TxnIDs        []string // supporting per-cycle transaction IDs, oldest first
}

// DetectCreep finds recurrings charging above their expected amount for
// priceCreepCycles consecutive cycles (within priceCreepTolBps tolerance). It is
// pure and deterministic; the accept-flow screen and the engine both read it so
// detection lives in one place. Findings are sorted by recurring id for a stable
// order.
func DetectCreep(in Input) []Creep {
	if len(in.Recurring) == 0 {
		return nil
	}
	return newCreepCharges(in).detect(in)
}

// creepCharge is one charge that a recurring may have made, with what every recurring asks about it.
type creepCharge struct {
	txn    *domain.Transaction
	amount int64
	linked string
	isLink bool
	// label is its txnLabel and key its payeebase.Key, once somebody asked for them.
	label, key string
}

func (c *creepCharge) labelled() string {
	if c.label == "" {
		c.label = txnLabel(*c.txn)
	}
	return c.label
}

func (c *creepCharge) keyed() string {
	if c.key == "" {
		c.key = payeebase.Key(*c.txn)
	}
	return c.key
}

// creepCharges are the charges of a household in the shape the search reads.
type creepCharges struct {
	all []creepCharge
	// posted are the positions in all of those that were charged by now, by category.
	posted map[string][]int
	// strict is set when a charge without a currency has no known value in the currency of a recurring.
	strict bool
}

// worth returns the size of a charge in the currency of in, and whether that is known.
func (c creepCharges) worth(in Input, charge *creepCharge) (int64, bool) {
	from := charge.txn.Amount.Currency
	if c.strict && from == "" && in.Base != "" {
		return 0, false
	}
	return in.inBase(charge.amount, from)
}

func newCreepCharges(in Input) creepCharges {
	c := creepCharges{posted: map[string][]int{}}
	// Only what shares a category with a recurring is asked for by category.
	wanted := make(map[string]bool, len(in.Recurring))
	for i := range in.Recurring {
		wanted[in.Recurring[i].CategoryID] = in.Recurring[i].CategoryID != ""
	}
	charged := func(t *domain.Transaction) bool { return !t.IsTransfer() && t.Amount.IsNegative() }
	count := 0
	for i := range in.Transactions {
		if charged(&in.Transactions[i]) {
			count++
		}
	}
	c.all = make([]creepCharge, 0, count)
	today := dateutil.CalendarDayUTC(in.Now)
	for i := range in.Transactions {
		t := &in.Transactions[i]
		if !charged(t) {
			continue
		}
		linked, isLink := linkedItem(*t)
		if wanted[t.CategoryID] && (in.Now.IsZero() || !dateutil.CalendarDayUTC(t.Date).After(today)) {
			c.posted[t.CategoryID] = append(c.posted[t.CategoryID], len(c.all))
		}
		c.all = append(c.all, creepCharge{txn: t, amount: abs64(t.Amount.Amount), linked: linked, isLink: isLink})
	}
	return c
}

// detect is DetectCreep over charges that are read already. It takes nothing else from the
// transactions of in.
func (c creepCharges) detect(in Input) []Creep {
	var out []Creep
	for _, r := range in.Recurring {
		if creep, found := c.creepOf(in, r); found {
			out = append(out, creep)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].RecurringID < out[j].RecurringID })
	return out
}

// creepOf counts the last cycles in a row in which a recurring charged more than expected. Only
// expenses creep.
func (c creepCharges) creepOf(in Input, r domain.Recurring) (Creep, bool) {
	expected, ok := in.inBase(abs64(r.Amount.Amount), r.Amount.Currency)
	if !ok || !r.Amount.IsNegative() || expected < priceCreepMinExpected {
		return Creep{}, false
	}
	bounds := recentCycleBoundaries(r, in.Now, priceCreepLookback)
	if len(bounds) < priceCreepCycles+1 {
		return Creep{}, false
	}
	threshold := max(expected+expected*priceCreepTolBps/10000, expected+1)
	creep := Creep{Currency: in.Base, RecurringID: r.ID, Label: r.Label, ExpectedMinor: expected, CategoryID: r.CategoryID}
	for _, picked := range c.perCycle(in, r, expected, c.onPrice(in, r, expected, threshold), bounds) {
		// Nothing charged, on-price, or implausibly high (a mis-match, not a creep).
		if picked.amount <= threshold || picked.amount > expected*priceCreepMaxRatio {
			break
		}
		if creep.Cycles == 0 {
			creep.NewMinor = picked.amount
		}
		creep.TxnIDs = append(creep.TxnIDs, picked.txnID)
		creep.Cycles++
	}
	if creep.Cycles < priceCreepCycles {
		return Creep{}, false
	}
	slices.Reverse(creep.TxnIDs)
	return creep, true
}

// onPrice returns who in the category of a recurring has charged its expected amount before. Such a payee may
// be the one that bills it under another name, like "Internet" for what the bank calls by the name of the
// provider.
func (c creepCharges) onPrice(in Input, r domain.Recurring, expected, threshold int64) map[string]bool {
	known := map[string]bool{}
	for _, at := range c.posted[r.CategoryID] {
		charge := &c.all[at]
		if charge.isLink && charge.linked != r.ID {
			continue
		}
		if base, ok := c.worth(in, charge); ok && base <= threshold && expected-base <= threshold-expected {
			known[charge.keyed()] = true
		}
	}
	delete(known, "")
	return known
}

// perCycle returns what a recurring charged in each cycle between two bounds, the last cycle first, and 0
// for one without a charge. A cycle has ONE charge, so candidates are never summed: a shared category (two
// tax installments, several streaming services) must not read as one bill "charging" their total. Charges
// that were linked to the recurring or name its label are trusted first. The fallback are those of its
// category from a payee in known, because somebody else in the same category says nothing about its price.
// Among candidates, the amount CLOSEST to the expected one wins: the bill's own charge, not a bigger
// neighbor in the same category.
type cycleCharge struct {
	amount int64
	txnID  string
}

func (c creepCharges) perCycle(in Input, r domain.Recurring, expected int64, known map[string]bool, bounds []time.Time) []cycleCharge {
	type match struct {
		amount, away int64
		txnID        string
		found, named bool
	}
	cycles := make([]match, len(bounds)-1)
	named := map[string]bool{} // whether a label has the name of the recurring in it
	names := func(charge *creepCharge) bool {
		label := charge.labelled()
		has, asked := named[label]
		if !asked {
			has = textutil.Names(label, r.Label)
			named[label] = has
		}
		return has
	}
	for i := range c.all {
		charge := &c.all[i]
		if charge.isLink && charge.linked != r.ID || !charge.txn.Date.Before(bounds[0]) {
			continue // it paid another bill, or belongs to the cycle that is not over
		}
		at := slices.IndexFunc(bounds[1:], func(start time.Time) bool { return !charge.txn.Date.Before(start) })
		if at < 0 {
			continue
		}
		byName := charge.isLink || names(charge)
		if !byName && (charge.txn.CategoryID != r.CategoryID || !known[charge.keyed()]) {
			continue
		}
		base, ok := c.worth(in, charge)
		if !ok {
			continue
		}
		best, away := &cycles[at], abs64(base-expected)
		if !best.found || byName && !best.named || byName == best.named && away < best.away {
			*best = match{amount: base, away: away, txnID: charge.txn.ID, found: true, named: byName}
		}
	}
	out := make([]cycleCharge, len(cycles))
	for i, cycle := range cycles {
		out[i] = cycleCharge{amount: cycle.amount, txnID: cycle.txnID}
	}
	return out
}

// CreepInOwnCurrency is DetectCreep with every recurring compared in its own currency, because a
// change of the exchange rate is not a change of the price. Findings are sorted by currency, then id.
func CreepInOwnCurrency(in Input) []Creep {
	byCurrency := map[string][]domain.Recurring{}
	for _, r := range in.Recurring {
		byCurrency[r.Amount.Currency] = append(byCurrency[r.Amount.Currency], r)
	}
	if len(byCurrency) == 0 {
		return nil
	}
	// A charge without an exchange rate into the currency of a recurring is passed over by detect.
	charges := newCreepCharges(in)
	charges.strict = true
	var out []Creep
	for _, code := range slices.Sorted(maps.Keys(byCurrency)) {
		own := in
		own.Base, own.Recurring = code, byCurrency[code]
		out = append(out, charges.detect(own)...)
	}
	return out
}

// SMART-BL16 — Price-creep watch. Surfaces DetectCreep findings as insights. The
// dismissal Key encodes the new price level, so if the price climbs further the
// Key changes and the insight re-appears (a dismissal only silences the level the
// user acknowledged).
func bl16PriceCreep(in Input) []smart.Insight {
	var out []smart.Insight
	for _, c := range DetectCreep(in) {
		delta := c.NewMinor - c.ExpectedMinor
		// Copy is assembled as locals: this package is pure (no syscall/js) and
		// cannot call uistate.T, so its insight strings are built here like every
		// other smartengine engine's.
		title := c.Label + " has crept up to " + in.hmoney(c.NewMinor)
		detail := c.Label + " is set at " + in.hmoney(c.ExpectedMinor) + " but the last " +
			plural(int64(c.Cycles), "cycle") + " charged about " + in.hmoney(c.NewMinor) +
			" — roughly " + in.hmoney(delta) + " more each time. " + priceCreepAdvice
		actionLabel := priceCreepActionLabel
		out = append(out, smart.Insight{
			Feature: "SMART-BL16",
			Page:    smart.PageBills,
			// Level-encoded key: a further increase (new NewMinor) re-flags.
			Key:      "SMART-BL16:" + c.RecurringID + ":" + itoa64(c.NewMinor),
			Title:    title,
			Detail:   detail,
			Severity: smart.SeverityWarn,
		}.WithAmount(in.baseMoney(delta)).
			WithAction(smart.Action{Kind: smart.ActionNavigate, Label: actionLabel,
				Route: "/recurring", RelatedType: "bill", RelatedID: c.RecurringID}))
	}
	return out
}

// postedTransactions returns the transactions dated on or before today. Entries dated for a later
// day have not been charged yet and say nothing about a bill's price (#743).
func postedTransactions(in Input) []domain.Transaction {
	if in.Now.IsZero() {
		return in.Transactions
	}
	today := dateutil.CalendarDayUTC(in.Now)
	out := make([]domain.Transaction, 0, len(in.Transactions))
	for _, t := range in.Transactions {
		if !dateutil.CalendarDayUTC(t.Date).After(today) {
			out = append(out, t)
		}
	}
	return out
}

// recentCycleBoundaries returns up to count+1 cycle boundaries for a recurring,
// descending (most recent on-or-before now first), so consecutive completed
// cycles can be bucketed as [bounds[k], bounds[k-1]). It anchors on NextDue (or
// now when unset) and steps back one cadence at a time.
func recentCycleBoundaries(r domain.Recurring, now time.Time, count int) []time.Time {
	if r.NextDue.IsZero() {
		r.NextDue = now
	}
	anchor := r.NextDue
	// Walk the anchor down to the most recent boundary on-or-before now.
	b := anchor
	for b.After(now) {
		b = r.DueBefore(b)
	}
	// If the anchor was already far in the past, walk it up to just-before now.
	for {
		nxt := r.DueAfter(b)
		if nxt.After(now) {
			break
		}
		b = nxt
	}
	out := []time.Time{b}
	for i := 0; i < count; i++ {
		b = r.DueBefore(b)
		out = append(out, b)
	}
	return out
}
