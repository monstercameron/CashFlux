// SPDX-License-Identifier: MIT

package domain

import (
	"time"

	"github.com/monstercameron/CashFlux/internal/quantity"
)

// HoldingDetails are the parts of a Holding that came with exact prices (#625, #626, #628, #630, #689).
// All of them may be missing: a holding that was saved before has none.
type HoldingDetails struct {
	// Currency is what the cost, the price and the purchases are in, which is the currency of the
	// account. Empty means that the holding was saved before anybody was asked.
	Currency string `json:"currency,omitempty"`
	// Entered is what the household counted in when the holding was entered. It is there only when nobody
	// has said the currency and the household counts in another one since: the amounts are in this one or
	// in that of the account.
	Entered string `json:"entered,omitempty"`
	// Price is the exact price of one share. When it is there CurrentPriceMinorPerShare is the same
	// price in whole minor units, for versions of the app that know only that.
	Price *quantity.Decimal `json:"price,omitempty"`
	// CostKnown says that a cost of zero is what somebody entered. Without it a CostBasisMinor of
	// zero means that nobody has said what the holding cost.
	CostKnown bool `json:"costKnown,omitempty"`
	// YearlyFee is what the fund takes each year, in percent. When it is there ExpenseRatioBps is
	// the same fee in whole hundredths of a percent.
	YearlyFee *quantity.Decimal `json:"yearlyFee,omitempty"`
	// Expires is the last day of an option (#689). It is zero for everything else, and when nobody has
	// said it.
	Expires time.Time `json:"expires,omitzero"`
}

// Expired says whether the last day of an option is over on a day. On the last day itself it is not.
func (h Holding) Expired(day time.Time) bool {
	if h.SecurityType != SecurityOption || h.Expires.IsZero() {
		return false
	}
	year, month, date := day.Date()
	return time.Date(year, month, date, 0, 0, 0, 0, time.UTC).After(h.Expires)
}

// LotDetails are the parts of a Lot that came with purchases whose cost nobody has said (#628).
type LotDetails struct {
	// CostUnknown says so. CostBasisMinor is zero then and means nothing.
	CostUnknown bool `json:"costUnknown,omitempty"`
}

// SaleDetails are the parts of a RealizedSale that explain it and allow it to be taken back (#624,
// #625). A sale that was saved before has none.
type SaleDetails struct {
	// Currency is what the amounts are in, as in HoldingDetails.
	Currency string `json:"currency,omitempty"`
	// Entered is what the household counted in when the sale was entered, as in HoldingDetails.
	Entered string `json:"entered,omitempty"`
	// SecurityType is that of the holding, for when the holding is gone. Sales from before it was kept
	// have none.
	SecurityType SecurityType `json:"securityType,omitempty"`
	// CostUnknown says that nobody has said what some of the shares cost. The cost and the gains of
	// the sale are zero then and mean nothing.
	CostUnknown bool `json:"costUnknown,omitempty"`
	// Used are the purchases the shares came from. Their shares, costs and proceeds add up to the
	// sale's.
	Used []SoldLot `json:"used,omitempty"`
	// UndatedGainMinor is the part of ShortTermGainMinor made with shares nobody has given a day of
	// purchase for.
	UndatedGainMinor int64 `json:"undatedGainMinor,omitempty"`
	// Closed is the holding as it was before this sale, when the sale used it up.
	Closed *Holding `json:"closed,omitempty"`
	// Split says that the shares that stayed were split after this sale. Those it sold were not, so they
	// can no longer be put back with them.
	Split bool `json:"split,omitempty"`
}

// SoldLot is the part of one purchase that a sale used.
type SoldLot struct {
	// LotID and Date are empty for shares without a day of purchase.
	LotID         string           `json:"lotId,omitempty"`
	Date          time.Time        `json:"date,omitzero"`
	Shares        quantity.Decimal `json:"shares"`
	BasisMinor    int64            `json:"basisMinor"`
	ProceedsMinor int64            `json:"proceedsMinor"`
	Note          string           `json:"note,omitempty"`
	// CostUnknown says that nobody has said what the shares cost.
	CostUnknown bool `json:"costUnknown,omitempty"`
	// LeftShares and LeftMinor are what the sale left of the purchase, and its cost. While the purchase
	// is still like that, nothing else has touched it and the sale can be taken back.
	LeftShares quantity.Decimal `json:"leftShares"`
	LeftMinor  int64            `json:"leftMinor"`
}
