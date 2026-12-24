// SPDX-License-Identifier: MIT

package planning

import (
	"context"
	"slices"
	"time"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernelread/saving"
	"github.com/monstercameron/CashFlux/internal/money"
)

type service struct{ k *kernel.Kernel }

var _ API = service{}

// New returns the planning area on k.
func New(k *kernel.Kernel) API { return service{k} }

func (s service) do(ctx context.Context, name string, plan func(*kernel.Tx) error) (kernel.Receipt, error) {
	return s.k.Do(ctx, kernel.Command{Name: "planning." + name, Needs: kernel.EditRecords, Plan: plan})
}

// ask reads the household's figures and answers a question from them.
func ask[T any](ctx context.Context, s service, answer func(saving.Book, kernel.Reader) (T, error)) (T, error) {
	return kernel.Query(ctx, s.k, func(r kernel.Reader) (T, error) {
		book, err := saving.Read(r, s.k.Now())
		if err != nil {
			var none T
			return none, err
		}
		return answer(book, r)
	})
}

// tried reads an amount to try, in the household's currency. It is nil when there is none.
func tried(text string, rates currency.Rates) *money.Money {
	code := rates.Base
	minor, err := money.ParseMinor(text, rates.TwoDecimals.Decimals(code))
	if err != nil || minor <= 0 {
		return nil
	}
	amount := money.New(minor, code)
	return &amount
}

// together returns all currencies of some lists, sorted and without repeats.
func together(lists ...[]string) []string {
	return slices.Compact(slices.Sorted(slices.Values(slices.Concat(lists...))))
}

// monthsBetween counts the months from one to another, and is negative when that one is earlier.
func monthsBetween(from, to time.Time) int {
	return (to.Year()-from.Year())*12 + int(to.Month()) - int(from.Month())
}

// monthEnd returns the last day of the month that lies some months after another.
func monthEnd(month time.Time, after int) time.Time {
	return dateutil.AddMonths(dateutil.MonthStart(month), after+1).AddDate(0, 0, -1)
}
