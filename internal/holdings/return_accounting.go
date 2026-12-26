// SPDX-License-Identifier: MIT

package holdings

import "github.com/monstercameron/CashFlux/internal/money"

// EntryKind is how a transaction in an investment account is classified for return accounting.
type EntryKind int

const (
	// EntryDeposit is cash paid into the account.
	EntryDeposit EntryKind = iota
	// EntryWithdrawal is cash taken out of the account.
	EntryWithdrawal
	// EntryReturnGain is a market gain, investment return income, or holding income.
	EntryReturnGain
	// EntryReturnLoss is a market loss or negative investment return.
	EntryReturnLoss
	// EntryFee is an account or brokerage fee or charge.
	EntryFee
)

// AccountEntry is an investment-account transaction with the flags that decide its accounting bucket.
// formal/lean/CashFlux/Investments.lean proves ClassifyEntry and SummarizeReturns.
type AccountEntry struct {
	Amount           int64
	Stated           bool
	InternalTransfer bool
	ExternalTransfer bool
	HasHolding       bool
	InvestmentReturn bool
	Uncategorized    bool
	IsCharge         bool
}

// ClassifyEntry classifies a transaction in an investment account.
// Entries in a Category.InvestmentReturn category (as well as stated balance adjustments, internal
// transfers, and holding income) always classify as EntryReturnGain or EntryReturnLoss, never as
// EntryDeposit, EntryWithdrawal, or EntryFee.
func ClassifyEntry(e AccountEntry) EntryKind {
	switch {
	case e.Stated || e.InternalTransfer:
		if e.Amount < 0 {
			return EntryReturnLoss
		}
		return EntryReturnGain
	case e.ExternalTransfer:
		if e.Amount < 0 {
			return EntryWithdrawal
		}
		return EntryDeposit
	case e.HasHolding:
		if e.Amount < 0 {
			return EntryReturnLoss
		}
		return EntryReturnGain
	case e.InvestmentReturn:
		if e.Amount < 0 {
			return EntryReturnLoss
		}
		return EntryReturnGain
	case e.Amount < 0:
		if e.Uncategorized || e.IsCharge {
			return EntryFee
		}
		return EntryWithdrawal
	default:
		return EntryDeposit
	}
}

// ReturnSummary is the exact period accounting breakdown of an investment account.
// Every bucket is non-negative and Ending == Starting + PaidIn - TakenOut + Gains - Losses - Fees.
type ReturnSummary struct {
	Ending   int64
	PaidIn   int64
	TakenOut int64
	Gains    int64
	Losses   int64
	Fees     int64
}

// SummarizeReturns computes the ending balance and non-negative return-accounting buckets for a
// starting balance and sequence of investment-account entries.
func SummarizeReturns(starting int64, entries []AccountEntry) (ReturnSummary, error) {
	out := ReturnSummary{Ending: starting}
	for _, e := range entries {
		var err error
		if out.Ending, err = money.Add(out.Ending, e.Amount); err != nil {
			return ReturnSummary{}, err
		}
		var target *int64
		switch ClassifyEntry(e) {
		case EntryDeposit:
			target = &out.PaidIn
		case EntryWithdrawal:
			target = &out.TakenOut
		case EntryReturnGain:
			target = &out.Gains
		case EntryReturnLoss:
			target = &out.Losses
		case EntryFee:
			target = &out.Fees
		}
		mag, err := money.Abs(e.Amount)
		if err != nil {
			return ReturnSummary{}, err
		}
		if *target, err = money.Add(*target, mag); err != nil {
			return ReturnSummary{}, err
		}
	}
	return out, nil
}
