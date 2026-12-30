// SPDX-License-Identifier: MIT

package reports

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/esttax"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Where, in SettingValues, it is stored what a household entered for its taxes. It is about the
// household and not about its records, so it stays when those are deleted.
const (
	keyDrafts = "cashflux:taxes"
	// keyOldPlan is that of earlier versions, which had one for all years.
	keyOldPlan = "cashflux:tax-plan"
)

// wholeRate is 100% in the unit of TaxDraft.Rate.
const wholeRate = 10_000

// keptDraft is a TaxDraft as it is stored. Drafts are stored by year.
type keptDraft struct {
	IncomeCategoryIDs []string       `json:"incomeCategoryIds,omitempty"`
	Rate              *int           `json:"rate,omitempty"`
	LastTax           *keptAmount    `json:"lastTax,omitempty"`
	LastIncome        *keptAmount    `json:"lastIncome,omitempty"`
	Separate          bool           `json:"separate,omitempty"`
	Sent              [4]*keptAmount `json:"sent"`
}

type keptAmount struct {
	Minor    int64  `json:"minor"`
	Currency string `json:"currency"`
}

func keepAmount(m *money.Money) *keptAmount {
	if m == nil {
		return nil
	}
	return &keptAmount{Minor: m.Amount, Currency: m.Currency}
}

func (a *keptAmount) money() *money.Money {
	if a == nil {
		return nil
	}
	out := money.New(a.Minor, a.Currency)
	return &out
}

func keepDraft(d TaxDraft) keptDraft {
	out := keptDraft{
		IncomeCategoryIDs: d.IncomeCategoryIDs, Rate: d.Rate, Separate: d.Separate,
		LastTax: keepAmount(d.LastTax), LastIncome: keepAmount(d.LastIncome),
	}
	for i, sent := range d.Sent {
		out.Sent[i] = keepAmount(sent)
	}
	return out
}

func (k keptDraft) draft(year int) TaxDraft {
	out := TaxDraft{
		Year: year, IncomeCategoryIDs: k.IncomeCategoryIDs, Rate: k.Rate, Separate: k.Separate,
		LastTax: k.LastTax.money(), LastIncome: k.LastIncome.money(),
	}
	for i, sent := range k.Sent {
		out.Sent[i] = sent.money()
	}
	return out
}

func (k keptDraft) stamp() (kernel.Stamp, error) {
	raw, err := json.Marshal(k)
	if err != nil {
		return "", fmt.Errorf("reports: stamp of the taxes: %w", err)
	}
	sum := sha256.Sum256(raw)
	return kernel.Stamp(hex.EncodeToString(sum[:])), nil
}

// draft returns what the household entered for a year. The current year begins with what it entered
// in an earlier version, as far as that can be true for it.
func (f *facts) draft(year int) (TaxDraft, kernel.Stamp, error) {
	all, err := stored[map[string]keptDraft](f.r, kernel.SettingValues, keyDrafts)
	if err != nil {
		return TaxDraft{}, "", err
	}
	own, ok := all[strconv.Itoa(year)]
	if !ok && year == esttax.YearOf(f.today) {
		if own, err = f.oldPlan(); err != nil {
			return TaxDraft{}, "", err
		}
	}
	stamp, err := own.stamp()
	return own.draft(year), stamp, err
}

func (f *facts) oldPlan() (keptDraft, error) {
	old, err := stored[struct {
		Percent    float64 `json:"effectiveRatePct"` // float: a percentage, as earlier versions stored it
		LastTax    int64   `json:"priorYearTaxMinor"`
		LastIncome int64   `json:"priorYearIncomeMinor"`
		Sent       int64   `json:"paidToDateMinor"`
	}](f.r, kernel.SettingValues, keyOldPlan)
	if err != nil {
		return keptDraft{}, err
	}
	amount := func(minor int64) *keptAmount {
		if minor <= 0 {
			return nil
		}
		return &keptAmount{Minor: minor, Currency: f.rates.Base}
	}
	out := keptDraft{LastTax: amount(old.LastTax), LastIncome: amount(old.LastIncome), Sent: [4]*keptAmount{amount(old.Sent)}}
	percent, err := money.Percent(old.Percent)
	if err != nil {
		return out, nil // earlier versions took it for no rate as well
	}
	rate, err := percent.Of(wholeRate, money.RoundHalfAwayFromZero)
	if whole := int(rate); err == nil && rate > 0 && rate < wholeRate {
		out.Rate = &whole
	}
	return out, nil
}

// editTax replaces what the household entered for a year.
func (f *facts) editTax(tx *kernel.Tx, edit TaxEdit) error {
	if !f.rules(edit.Year) {
		return fmt.Errorf("%w: no tax rules for %d", kernel.ErrInvalid, edit.Year)
	}
	_, stamp, err := f.draft(edit.Year)
	if err != nil {
		return err
	}
	if stamp != edit.Stamp {
		return fmt.Errorf("%w (taxes of %d)", kernel.ErrConflict, edit.Year)
	}
	if err := f.checkDraft(edit.TaxDraft); err != nil {
		return err
	}
	all, err := stored[map[string]keptDraft](tx, kernel.SettingValues, keyDrafts)
	if err != nil {
		return err
	}
	if all == nil {
		all = map[string]keptDraft{}
	}
	all[strconv.Itoa(edit.Year)] = keepDraft(edit.TaxDraft)
	return store(tx, kernel.SettingValues, keyDrafts, all)
}

func (f *facts) checkDraft(d TaxDraft) error {
	var problems kernel.Problems
	if d.Rate != nil && (*d.Rate <= 0 || *d.Rate >= wholeRate) {
		problems.Add("rate", ProblemRate)
	}
	check := func(field string, amount *money.Money) {
		if amount == nil {
			return
		}
		switch {
		case amount.IsNegative() || amount.Currency != f.rates.Base:
			problems.Add(field, ProblemAmount)
		case amount.ExceedsMax():
			problems.Add(field, ProblemTooLarge)
		}
	}
	check("lastTax", d.LastTax)
	check("lastIncome", d.LastIncome)
	for i, sent := range d.Sent {
		check("sent."+strconv.Itoa(i), sent)
	}
	for _, id := range d.IncomeCategoryIDs {
		if category, known := f.category[id]; !known || category.Kind != domain.KindIncome {
			problems.Add("incomeCategoryIds", ProblemCategory)
			break
		}
	}
	return problems.Err()
}
