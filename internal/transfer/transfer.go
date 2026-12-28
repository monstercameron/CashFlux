// SPDX-License-Identifier: MIT

// Package transfer builds the transactions that move money from one account to another. It decides
// the amount and the sign of each side, so that every way to make a transfer books the same thing.
package transfer

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/monstercameron/CashFlux/internal/accountkind"
	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

var (
	// ErrNoRate means that the accounts are in different currencies, no exchange rate is saved
	// for them and nobody said how much arrived.
	ErrNoRate = errors.New("transfer: exchange rate unavailable; enter the amount received")
	// ErrAmount means that an amount is not one that can be moved.
	ErrAmount = errors.New("transfer: invalid amount")
)

// DefaultDescription is the text of a transfer nobody described.
const DefaultDescription = "Transfer"

// Details say what is moved. Amounts are positive and in minor units.
type Details struct {
	// ID identifies one act of moving money. The ids of the transactions follow from it, so
	// building the same transfer twice gives the same transactions.
	ID string
	// Amount leaves the account it comes from, in the currency of that account.
	Amount int64
	// Received arrives, in the currency of the other account. Zero converts Amount at the saved
	// rate. It has no meaning between accounts of one currency.
	Received int64
	// Fee is charged by the bank on the account the money comes from. It is spending, not part of
	// what is moved.
	Fee         int64
	Date        time.Time
	Description string
	Source      domain.TxnSource
}

// Rows are the transactions of a transfer.
type Rows struct {
	Out, In domain.Transaction
	// Fee is nil without one.
	Fee *domain.Transaction
}

// All returns the transactions in the order to store them.
func (r Rows) All() []domain.Transaction {
	all := []domain.Transaction{r.Out, r.In}
	if r.Fee != nil {
		all = append(all, *r.Fee)
	}
	return all
}

// Build returns the transactions that move money between two accounts.
func Build(from, to domain.Account, d Details, rates currency.Rates) (Rows, error) {
	if d.Fee < 0 {
		return Rows{}, ErrAmount
	}
	out, in, err := Amounts(from, to, d.Amount, d.Received, rates)
	if err != nil {
		return Rows{}, err
	}
	if d.Date.IsZero() {
		return Rows{}, errors.New("transfer: a date is needed")
	}
	year, month, day := d.Date.Date()
	d.Date = time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	if d.Description == "" {
		d.Description = DefaultDescription
	}
	if d.Source == "" {
		d.Source = domain.TxnSourceManual
	}
	row := domain.Transaction{Date: d.Date, Desc: d.Description, Reviewed: true, Source: d.Source}
	rows := Rows{Out: row, In: row}
	// Both sides carry one group id, so the other side is found whatever is edited later.
	group := groupID(from.ID, to.ID, d)
	rows.Out.ID, rows.Out.AccountID, rows.Out.TransferAccountID = RowID(d.ID, "out"), from.ID, to.ID
	rows.Out.Amount, rows.Out.Payee, rows.Out.TransferGroupID = out, to.Name, group
	rows.In.ID, rows.In.AccountID, rows.In.TransferAccountID = RowID(d.ID, "in"), to.ID, from.ID
	rows.In.Amount, rows.In.Payee, rows.In.TransferGroupID = in, from.Name, group
	if d.Fee > 0 {
		fee := row
		fee.ID, fee.AccountID, fee.Payee = RowID(d.ID, "fee"), from.ID, to.Name
		fee.Desc = d.Description + " — fee"
		fee.Amount = money.New(Leaving(from, d.Fee), from.Currency)
		rows.Fee = &fee
	}
	return rows, nil
}

// Amounts returns what is booked on each side. Between accounts of one currency both sides have
// the same size.
func Amounts(from, to domain.Account, amount, received int64, rates currency.Rates) (out, in money.Money, err error) {
	if amount <= 0 || received < 0 {
		return money.Money{}, money.Money{}, ErrAmount
	}
	src := money.New(amount, from.Currency)
	arriving := money.New(amount, to.Currency)
	dstCode := arriving.Currency
	if src.Currency != dstCode {
		arriving.Amount = received
		if received == 0 {
			if arriving, err = rates.Convert(src, dstCode); err != nil {
				if errors.Is(err, currency.ErrUnknownRate) || errors.Is(err, currency.ErrInvalidRate) {
					return money.Money{}, money.Money{}, fmt.Errorf("%w: %s to %s: %w", ErrNoRate, src.Currency, dstCode, err)
				}
				return money.Money{}, money.Money{}, fmt.Errorf("%w: %s to %s: %w", ErrAmount, src.Currency, dstCode, err)
			}
			if arriving.Amount <= 0 {
				return money.Money{}, money.Money{}, fmt.Errorf("%w: %s to %s converts to zero", ErrAmount, src.Currency, dstCode)
			}
		}
	}
	return money.New(Leaving(from, amount), src.Currency), money.New(Arriving(to, arriving.Amount), dstCode), nil
}

// Leaving is what to book on an account when amount goes out of it. On a debt that is a cash
// advance: more is owed. Arriving is the opposite: a payment, after which less is owed. Neither
// looks at the balance, so paying too much does not turn the sign around.
func Leaving(account domain.Account, amount int64) int64 { return -account.InflowSign() * amount }

// Arriving is what to book on an account when amount comes into it. See Leaving.
func Arriving(account domain.Account, amount int64) int64 { return account.InflowSign() * amount }

// CanSend reports whether an account is a natural one to move money out of: it is in use and holds
// cash.
func CanSend(account domain.Account) bool {
	return !account.Archived && accountkind.OfType(account.Type) == accountkind.Cash
}

// CanReceive reports whether money can arrive in an account: it is in use and is not a thing that
// only has a value, like a house or a car.
func CanReceive(account domain.Account) bool {
	return !account.Archived && account.Type != domain.TypeProperty && account.Type != domain.TypeVehicle
}

// MonthlySweep and MonthlyRoundUp, a "|" and a month as in "2026-04" are the Details.ID of the transfers that a household makes
// once a month, so that a month is moved once however many devices start. They are the same in every household, so whoever
// joins two of them has to tell theirs apart (package datasetmerge).
const (
	MonthlySweep   = "monthly-sweep"
	MonthlyRoundUp = "monthly-round-up"
)

// RowPrefix starts the id of every row that is made here.
const RowPrefix = "transfer-"

// RowID is the id of one of the transactions of a transfer: "out", "in" or "fee".
func RowID(id, side string) string {
	sum := sha256.Sum256([]byte(id))
	return RowPrefix + hex.EncodeToString(sum[:16]) + "-" + side
}

// groupID also depends on what is moved, so that an id used for two different transfers is noticed.
func groupID(fromID, toID string, d Details) string {
	payload := fmt.Sprintf("%s|%s|%s|%d|%d|%d|%s|%s|%s", d.ID, fromID, toID, d.Amount, d.Received, d.Fee,
		d.Date.UTC().Format(time.RFC3339Nano), d.Description, d.Source)
	sum := sha256.Sum256([]byte(payload))
	return "transfer-group-" + hex.EncodeToString(sum[:16])
}
