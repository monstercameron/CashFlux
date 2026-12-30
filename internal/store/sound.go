// SPDX-License-Identifier: MIT

package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/jsondepth"
	"github.com/monstercameron/CashFlux/internal/money"
)

// ErrContradiction means that a dataset can be read but contradicts itself, as after somebody changed the
// file by hand. Most pages could not be opened with it.
var ErrContradiction = errors.New("store: the dataset contradicts itself")

// largestPercent is far beyond every rate and share that an account ever took. No interest can be worked out with more.
const (
	largestPercent = 1_000_000
	largestDebtAPR = 1_000
	maxDebtExtra   = 1e15
)

// Sound refuses a dataset from a file with an error that is an ErrContradiction: an account without a
// currency, with an opening balance in another one, or with a rate or a share that nothing can be worked out with, a budget for a time that there is not, an amount that
// cannot be added up, a saved value that nothing can read, and a record that has no id or the id of another one of its kind. What is only unusual
// passes, and the app points it out.
func (ds Dataset) Sound() error {
	for _, account := range ds.Accounts {
		if account.Currency == "" || account.OpeningBalance.Currency != account.Currency {
			return fmt.Errorf("%w: account %q in %q opens in %q", ErrContradiction, account.ID, account.Currency, account.OpeningBalance.Currency)
		}
		if !soundPercents(account) {
			return fmt.Errorf("%w: account %q has a rate or a share that nothing can be worked out with", ErrContradiction, account.ID)
		}
		if err := soundAccountAmounts(account); err != nil {
			return fmt.Errorf("%w: account %q: %w", ErrContradiction, account.ID, err)
		}
		for _, said := range account.SaidBalances {
			if len([]rune(said.Text)) > domain.LongestText {
				return fmt.Errorf("%w: account %q has a balance with a text that no entry can have", ErrContradiction, account.ID)
			}
		}
	}
	for _, budget := range ds.Budgets {
		if budget.Period != "" && !budget.Period.Valid() {
			return fmt.Errorf("%w: budget %q lasts %q", ErrContradiction, budget.ID, budget.Period)
		}
		for day := range budget.LimitHistory {
			if _, err := time.Parse(time.DateOnly, day); err != nil {
				return fmt.Errorf("%w: budget %q has an amount from %q on", ErrContradiction, budget.ID, day)
			}
		}
		for day := range budget.ReleasedCarry {
			if _, err := time.Parse(time.DateOnly, day); err != nil {
				return fmt.Errorf("%w: budget %q has released carry from %q on", ErrContradiction, budget.ID, day)
			}
		}
	}
	for _, values := range []map[string]string{ds.KV, ds.SettingsKV} {
		for name, value := range values {
			if jsondepth.Exceeds(value) {
				return fmt.Errorf("%w: %q is nested too deep", ErrContradiction, name)
			}
		}
	}
	if raw := ds.KV["cashflux:debt:config"]; raw != "" {
		var cfg struct {
			Extra int64 `json:"defaultExtraMinor"`
		}
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			var typeErr *json.UnmarshalTypeError
			if errors.As(err, &typeErr) && typeErr.Field == "defaultExtraMinor" {
				return fmt.Errorf("%w: cashflux:debt:config has invalid defaultExtraMinor %q", ErrContradiction, typeErr.Value)
			}
		} else if cfg.Extra < 0 || cfg.Extra > maxDebtExtra {
			return fmt.Errorf("%w: cashflux:debt:config has defaultExtraMinor %d", ErrContradiction, cfg.Extra)
		}
	}
	for field, records := range reflect.ValueOf(ds).Fields() {
		if err := soundRecords(records); err != nil {
			return fmt.Errorf("%w: %s: %w", ErrContradiction, field.Name, err)
		}
	}
	return nil
}

// soundPercents checks the rates of an account and the shares of its owners.
func soundPercents(account domain.Account) bool {
	percents := []float64{account.APY, account.ExpectedReturnAPR}
	for _, share := range account.OwnershipShares {
		percents = append(percents, float64(share))
	}
	if slices.ContainsFunc(percents, func(p float64) bool { return math.IsNaN(p) || math.IsInf(p, 0) || math.Abs(p) > largestPercent }) {
		return false
	}
	var aprs []float64
	if account.InterestRateAPR != nil {
		aprs = append(aprs, *account.InterestRateAPR)
	}
	for _, change := range account.RateHistory {
		aprs = append(aprs, change.APR)
	}
	return !slices.ContainsFunc(aprs, func(p float64) bool { return math.IsNaN(p) || math.IsInf(p, 0) || p < 0 || p > largestDebtAPR })
}

func soundAccountAmounts(account domain.Account) error {
	if account.CreditLimit.Amount != 0 && account.CreditLimit.Currency == "" {
		return errors.New("credit limit has no currency")
	}
	if account.MinPayment.Amount != 0 && account.MinPayment.Currency != account.Currency {
		return fmt.Errorf("minimum payment is in %q, not %q", account.MinPayment.Currency, account.Currency)
	}
	if inc := account.PaymentIncludes; inc != nil {
		if inc.Amount < 0 {
			return fmt.Errorf("payment includes is negative (%d)", inc.Amount)
		}
		if inc.Amount != 0 && inc.Currency != account.Currency {
			return fmt.Errorf("payment includes is in %q, not %q", inc.Currency, account.Currency)
		}
	}
	return nil
}

// soundRecords checks the ids of the records of one kind, and every amount.
func soundRecords(records reflect.Value) error {
	if records.Kind() == reflect.Slice && records.Type().Elem().Kind() == reflect.Struct {
		if _, named := records.Type().Elem().FieldByName("ID"); named {
			seen := make(map[string]bool, records.Len())
			for i := range records.Len() {
				id := records.Index(i).FieldByName("ID").String()
				if id == "" || seen[id] {
					return fmt.Errorf("the id %q is missing or there twice", id)
				}
				seen[id] = true
			}
		}
	}
	return soundAmounts("", records)
}

// amounts are parts of the names of the fields that hold minor units without a currency.
var amounts = []string{"Minor", "Amount", "Balance", "LimitHistory", "PeriodBoosts", "PeriodTopups", "PeriodCovers", "ReleasedCarry", "Entered"}

// soundAmounts checks the amounts in a value and in everything it holds.
func soundAmounts(name string, value reflect.Value) error {
	switch value.Kind() {
	case reflect.Int64:
		named := slices.ContainsFunc(amounts, func(part string) bool { return strings.Contains(name, part) })
		if minor := value.Int(); named && !money.Keepable(minor) {
			return fmt.Errorf("%s is %d", name, minor)
		}
	case reflect.Pointer:
		if !value.IsNil() {
			return soundAmounts(name, value.Elem())
		}
	case reflect.Slice, reflect.Array:
		if value.Type().Elem().Kind() == reflect.Uint8 {
			return nil
		}
		for i := range value.Len() {
			if err := soundAmounts(name, value.Index(i)); err != nil {
				return err
			}
		}
	case reflect.Map:
		for _, key := range value.MapKeys() {
			if err := soundAmounts(name, value.MapIndex(key)); err != nil {
				return err
			}
		}
	case reflect.Struct:
		for field, held := range value.Fields() {
			if err := soundAmounts(field.Name, held); err != nil {
				return err
			}
		}
	}
	return nil
}
