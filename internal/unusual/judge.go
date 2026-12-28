// SPDX-License-Identifier: MIT

package unusual

import (
	"math"
	"strings"

	"github.com/monstercameron/CashFlux/internal/currency"
	"github.com/monstercameron/CashFlux/internal/money"
)

// threshold is a limit in the currency that charges are compared in. ok is false without an exchange rate for it,
// and minor is 0 then.
type threshold struct {
	minor int64
	ok    bool
}

// thresholds are the limits that say from what size on a charge can be unusual.
type thresholds struct{ firstTime, spread, spike, spikeDelta threshold }

func thresholdsIn(code string, rates currency.Rates) thresholds {
	in := func(minorUSD int64) threshold {
		minor, ok := currencyThreshold(minorUSD, code, rates)
		return threshold{minor, ok}
	}
	return thresholds{firstTime: in(firstTimeFloor), spread: in(spreadFloor), spike: in(spikeFloor), spikeDelta: in(spikeDeltaFloor)}
}

// judge finds what is unusual about the candidate. The job is unmeasured when the candidate may be large, and
// nobody can say so because the limits have no exchange rate into the currency that charges are compared in.
func (j *Job) judge() {
	limits := j.thresholds
	if strings.TrimSpace(j.in.Rates.Base) == "" {
		limits = thresholdsIn(j.candidate.txn.Amount.Currency, j.in.Rates)
	}
	j.judgeFirstTime(limits)
	if len(j.merchantHistory) >= merchantMinimum {
		j.judgeSpike(BaselineMerchant, j.merchantHistory, limits)
	} else if len(j.categoryHistory) >= categoryMinimum {
		j.judgeSpike(BaselineCategory, j.categoryHistory, limits)
	}
}

func (j *Job) judgeFirstTime(limits thresholds) {
	c := j.candidate
	if len(j.merchantHistory) > 0 || c.key == "" {
		return
	}
	floor := limits.firstTime
	if own := j.in.Settings.FirstTimeMerchantFloorMinor; own != firstTimeFloor {
		floor = threshold{own, true}
	}
	if !floor.ok {
		j.unmeasured = true
	} else if c.minor >= floor.minor {
		j.findings = append(j.findings, Finding{TxnID: c.txn.ID, Signal: FirstTimeMerchantLarge, Confidence: ConfidenceLow,
			Evidence: Evidence{AmountMinor: c.minor, CurrencyCode: baseCurrency(c.txn.Amount, j.in), Method: "first_merchant_charge", Window: "24 months"}})
	}
}

// judgeSpike compares the candidate with the median of a baseline, and with how far its charges usually are from it.
func (j *Job) judgeSpike(source BaselineSource, baseline []charge, limits thresholds) {
	c := j.candidate
	values := j.valsScratch[:0]
	for _, item := range baseline {
		values = append(values, item.minor)
	}
	typical := sortedMedian(values)
	distances := j.diffsScratch[:0]
	for _, v := range values {
		distances = append(distances, max(v-typical, typical-v))
	}
	spread := sortedMedian(distances)
	j.valsScratch, j.diffsScratch = values, distances

	delta, err := money.Sub(c.minor, typical)
	if err != nil {
		delta = math.MaxInt64
	}
	tolerance := mulRatio(typical, 20, 100)
	if spread > 0 {
		tolerance = mulRatio(spread, 3, 1)
	}
	if c.minor < mulRatio(typical, 3, 1) || delta <= max(tolerance, limits.spread.minor) {
		return
	}
	if !limits.spike.ok || !limits.spikeDelta.ok {
		j.unmeasured = true
		return
	}
	if c.minor < limits.spike.minor || delta < limits.spikeDelta.minor {
		return
	}
	confidence := ConfidenceMedium
	if len(baseline) >= 8 && c.minor >= mulRatio(typical, 5, 1) {
		confidence = ConfidenceHigh
	}
	j.findings = append(j.findings, Finding{TxnID: c.txn.ID, Signal: Spike, Confidence: confidence, Evidence: Evidence{
		AmountMinor: c.minor, CurrencyCode: baseCurrency(c.txn.Amount, j.in), TypicalMinor: typical, DeltaMinor: delta, MADMinor: spread,
		Method: "median_mad", BaselineSource: source, HistoryCount: len(baseline), Window: "24 months"}})
}
