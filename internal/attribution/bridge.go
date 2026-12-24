// SPDX-License-Identifier: MIT

package attribution

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// This file extends the E1 attribution engine with the BRIDGE: the same window
// decomposition the dashboard's what-changed card uses, but split along the
// lines a balance sheet is actually read — money kept, market movement, debt
// paid down, new debt, revaluation — instead of the coarse flow/adjustment
// split. It shares Input, the half-open [Since, Until) window convention, the
// liability-magnitude convention, and the same absolute honesty rule: whatever
// the named legs fail to explain is reported as an explicit residual leg, never
// silently absorbed.

// LegKind names one leg of the net-worth bridge.
type LegKind string

const (
	// LegMoneyKept is ordinary cash flow through asset accounts: what came in
	// minus what went out, excluding balance-adjustment rows. This is the leg
	// the household actually controls week to week.
	LegMoneyKept LegKind = "moneyKept"
	// LegMarketMovement is the net effect of balance adjustments on investment,
	// retirement and crypto accounts — the market moving your holdings, not you
	// saving.
	LegMarketMovement LegKind = "marketMovement"
	// LegDebtPaidDown is the part of the window's liability activity that made
	// net worth go UP: payments, refunds, and corrections in the household's favour.
	LegDebtPaidDown LegKind = "debtPaidDown"
	// LegNewDebt is the part of the window's liability activity that made net
	// worth go DOWN (new borrowing, interest, fresh card charges).
	LegNewDebt LegKind = "newDebt"
	// LegRevaluation is the net effect of balance adjustments on every other
	// asset account: a property re-appraisal, a vehicle depreciating, a cash
	// reconcile.
	LegRevaluation LegKind = "revaluation"
	// LegResidual is the exact remainder between the true net-worth movement and
	// the five named legs: the cents lost and won by converting each account's
	// balances and movements to the base currency one by one. It is always
	// reported, never folded into another leg.
	LegResidual LegKind = "residual"
)

// BridgeLegOrder is the canonical left-to-right order of the bridge's legs. A
// view should render them in this order so the waterfall always reads the same
// way: what you did, what happened to you, then the honest remainder.
var BridgeLegOrder = []LegKind{
	LegMoneyKept, LegMarketMovement, LegDebtPaidDown, LegNewDebt, LegRevaluation, LegResidual,
}

// Contributor is one account's share of a leg, in base-currency minor units.
// It is the next level of "why": a leg names WHAT moved net worth, and its
// contributors name WHICH accounts produced it.
type Contributor struct {
	AccountID   string
	AccountName string
	AmountMinor int64
}

// Leg is one signed step of the bridge, in base-currency minor units. A
// positive amount pushed net worth up over the window.
type Leg struct {
	Kind        LegKind
	AmountMinor int64
	// Contributors are the accounts behind this leg, largest magnitude first.
	// They are recorded on the way through the same single pass that computes
	// the leg, never recomputed, so a contributor list always sums to its leg.
	// LegResidual has none by definition: the residual is precisely what could
	// not be attributed to an account.
	Contributors []Contributor
}

// Bridge decomposes the movement of net worth across one window into signed
// legs that sum EXACTLY from StartMinor to EndMinor:
//
//	StartMinor + Σ Legs[i].AmountMinor == EndMinor
//
// That identity is the whole contract — it is asserted by the unit tests and is
// what lets a waterfall be drawn without an unexplained gap.
type Bridge struct {
	Since, Until time.Time
	Base         string
	// StartMinor / EndMinor are net worth as of each cutoff, using the canonical
	// "strictly before the cutoff" balance convention (ledger.NetWorthSeries).
	StartMinor, EndMinor int64
	// Legs holds every leg in BridgeLegOrder, INCLUDING zero-valued ones, so a
	// caller can rely on the shape and decide for itself what to draw.
	Legs []Leg
	// Accounts holds what each account that is in use did over the window, in the order given.
	Accounts []AccountMove
}

// AccountMove is what one account did to net worth over the window, in base-currency minor units.
// Money owed is negative. Start + Flow + Adjusted == End, always.
type AccountMove struct {
	AccountID string
	// Counted is false for an account the household leaves out of net worth. It is part of no leg.
	Counted    bool
	Start, End int64
	// Flow is money that moved through the account. Adjusted is what changed because somebody said
	// what the balance is.
	Flow, Adjusted int64
	// Stated reports that the balance is somebody's word: nothing was booked before the end of the
	// window, or a balance was stated on the newest day with bookings.
	Stated bool
}

// Move is the change over the window.
func (m AccountMove) Move() int64 { return m.End - m.Start }

// DeltaMinor is the window's total net-worth movement (EndMinor - StartMinor).
func (b Bridge) DeltaMinor() int64 { return b.EndMinor - b.StartMinor }

// Contributors returns the accounts behind one leg, largest magnitude first.
func (b Bridge) Contributors(k LegKind) []Contributor {
	for _, l := range b.Legs {
		if l.Kind == k {
			return l.Contributors
		}
	}
	return nil
}

// Leg returns the signed amount of one leg (0 when absent).
func (b Bridge) Leg(k LegKind) int64 {
	for _, l := range b.Legs {
		if l.Kind == k {
			return l.AmountMinor
		}
	}
	return 0
}

// LegsSumMinor is the sum of every leg, residual included. It equals
// DeltaMinor by construction.
func (b Bridge) LegsSumMinor() int64 {
	var total int64
	for _, l := range b.Legs {
		total += l.AmountMinor
	}
	return total
}

// isMarketAsset reports whether an asset account's balance adjustments should
// read as MARKET movement rather than a revaluation or a reconcile.
func isMarketAsset(t domain.AccountType) bool {
	switch t {
	case domain.TypeInvestment, domain.TypeRetirement, domain.TypeCrypto:
		return true
	}
	return false
}

// BuildBridge decomposes the net-worth movement over in.Since..in.Until into
// the five named legs plus an exact residual.
//
// Balances and movements are added up in each account's own currency and
// converted once each, so exchange-rate rounding stays per account and lands in
// the residual where it can be seen.
//
// Activity on a debt is split by its effect on net worth, because that is the
// split a reader means: a payment that reduces what you owe is "debt paid down"
// whether it was posted as a payment or as a balance update, and a new charge is
// new debt either way. The effect follows from how the account stores what is
// owed, never from its balance or the order of the transactions.
func BuildBridge(in Input) (Bridge, error) {
	b := Bridge{Since: in.Since, Until: in.Until, Base: in.Rates.Base}
	type acctState struct {
		account   domain.Account
		out       accountLegs
		start     int64
		end       int64
		adjusted  int64
		newest    time.Time
		err       error
	}
	states := make([]acctState, 0, len(in.Accounts))
	byID := make(map[string]int, len(in.Accounts))
	for _, account := range in.Accounts {
		if account.Archived {
			continue
		}
		idx := len(states)
		st := acctState{
			account: account,
			out:     accountLegs{legs: map[LegKind]int64{}},
			start:   account.OpeningBalance.Amount,
			end:     account.OpeningBalance.Amount,
		}
		st.out.AccountID, st.out.Counted, st.out.Stated = account.ID, account.CountsInNetWorth(), true
		if code := account.OpeningBalance.Currency; code != "" && code != account.Currency {
			st.err = fmt.Errorf("%w: opening balance in %s", money.ErrCurrencyMismatch, code)
		}
		byID[account.ID] = idx
		states = append(states, st)
	}
	// Single pass over transactions avoids allocating per-account index slices.
	for i := range in.Txns {
		txn := &in.Txns[i]
		idx, ok := byID[txn.AccountID]
		if !ok {
			continue
		}
		st := &states[idx]
		if st.err != nil {
			continue
		}
		if txn.Amount.Currency != st.account.Currency {
			st.err = fmt.Errorf("%w: transaction %s in %s", money.ErrCurrencyMismatch, txn.ID, txn.Amount.Currency)
			continue
		}
		if !txn.Date.Before(in.Until) {
			continue
		}
		stated := in.IsAdjustment != nil && in.IsAdjustment(*txn)
		if txn.Date.After(st.newest) {
			st.newest, st.out.Stated = txn.Date, stated
		} else if txn.Date.Equal(st.newest) {
			st.out.Stated = st.out.Stated || stated
		}
		if st.end, st.err = money.Add(st.end, txn.Amount.Amount); st.err != nil {
			continue
		}
		if txn.Date.Before(in.Since) {
			st.start, st.err = money.Add(st.start, txn.Amount.Amount)
			continue
		}
		effect, err := money.Mul(txn.Amount.Amount, st.account.InflowSign())
		if err != nil {
			st.err = err
			continue
		}
		if stated {
			if st.adjusted, st.err = money.Add(st.adjusted, effect); st.err != nil {
				continue
			}
		}
		kind := legOf(st.account, effect, stated)
		st.out.legs[kind], st.err = money.Add(st.out.legs[kind], effect)
	}
	legs := map[LegKind]*Leg{}
	for _, kind := range BridgeLegOrder {
		legs[kind] = &Leg{Kind: kind}
	}
	for i := range states {
		st := &states[i]
		if st.err != nil {
			return Bridge{}, fmt.Errorf("attribution: bridge: account %s: %w", st.account.ID, st.err)
		}
		if err := st.out.convert(in, st.account, st.start, st.end, st.adjusted); err != nil {
			return Bridge{}, fmt.Errorf("attribution: bridge: account %s: %w", st.account.ID, err)
		}
		moved := st.out
		b.Accounts = append(b.Accounts, moved.AccountMove)
		if !moved.Counted {
			continue
		}
		var err error
		if b.StartMinor, err = money.Add(b.StartMinor, moved.Start); err != nil {
			return Bridge{}, err
		}
		if b.EndMinor, err = money.Add(b.EndMinor, moved.End); err != nil {
			return Bridge{}, err
		}
		for kind, amount := range moved.legs {
			if amount == 0 {
				continue
			}
			leg := legs[kind]
			if leg.AmountMinor, err = money.Add(leg.AmountMinor, amount); err != nil {
				return Bridge{}, err
			}
			leg.Contributors = append(leg.Contributors, Contributor{AccountID: st.account.ID, AccountName: st.account.Name, AmountMinor: amount})
		}
	}
	if err := b.finish(legs); err != nil {
		return Bridge{}, err
	}
	return b, nil
}

// finish works out the residual, which is defined and not measured: exactly what the named legs
// left unexplained.
func (b *Bridge) finish(legs map[LegKind]*Leg) error {
	rest, err := money.Sub(b.EndMinor, b.StartMinor)
	if err != nil {
		return err
	}
	for _, kind := range BridgeLegOrder {
		if kind == LegResidual {
			continue
		}
		if rest, err = money.Sub(rest, legs[kind].AmountMinor); err != nil {
			return err
		}
	}
	legs[LegResidual].AmountMinor = rest
	for _, kind := range BridgeLegOrder {
		leg := *legs[kind]
		slices.SortFunc(leg.Contributors, func(x, y Contributor) int {
			return cmp.Or(cmp.Compare(abs64(y.AmountMinor), abs64(x.AmountMinor)), cmp.Compare(x.AccountID, y.AccountID))
		})
		b.Legs = append(b.Legs, leg)
	}
	return nil
}

// accountLegs is an account's move with the part of each leg it is responsible for.
type accountLegs struct {
	AccountMove
	legs map[LegKind]int64
}

// legOf names the leg a movement belongs to.
func legOf(account domain.Account, effect int64, stated bool) LegKind {
	switch {
	case account.IsLiability() && effect >= 0:
		return LegDebtPaidDown
	case account.IsLiability():
		return LegNewDebt
	case !stated:
		return LegMoneyKept
	case isMarketAsset(account.Type):
		return LegMarketMovement
	}
	return LegRevaluation
}

func (m *accountLegs) convert(in Input, account domain.Account, start, end, adjusted int64) error {
	inBase := func(amount int64) (int64, error) {
		converted, err := in.Rates.Convert(money.New(amount, account.Currency), in.Rates.Base)
		return converted.Amount, err
	}
	var err error
	if m.Start, err = inBase(start); err == nil {
		m.Start, err = money.Mul(m.Start, account.InflowSign())
	}
	if err != nil {
		return err
	}
	if m.End, err = inBase(end); err == nil {
		m.End, err = money.Mul(m.End, account.InflowSign())
	}
	if err != nil {
		return err
	}
	if m.Adjusted, err = inBase(adjusted); err != nil {
		return err
	}
	if m.Flow, err = money.Sub(m.End, m.Start); err == nil {
		m.Flow, err = money.Sub(m.Flow, m.Adjusted)
	}
	if err != nil {
		return err
	}
	for kind, amount := range m.legs {
		if m.legs[kind], err = inBase(amount); err != nil {
			return err
		}
	}
	return nil
}
