// SPDX-License-Identifier: MIT

package unusual

import (
	"math"
	"sort"
	"time"

	"github.com/monstercameron/CashFlux/internal/dateutil"
	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

// Job incrementally evaluates an immutable ledger without truncating history.
// Call Step between browser tasks and publish Findings only when it returns true.
// The input and nested slices/maps must remain immutable until completion.
type Job struct {
	price                            *priceJob
	in                               Input
	phase, position                  int
	charges                          []charge
	byID                             map[string]charge
	goals                            map[string]domain.Goal
	merchants, categories            map[string][]charge
	seasons                          map[seasonKey]seasonMin
	duplicates                       map[string]bool
	refunds                          map[string]map[int64]int64
	firstDuplicate                   map[dupKey]string
	merchantCache                    map[string]normMerchant
	expected                         map[string]bool
	expectations                     *expectationIndex
	doubles                          map[doubleKey][]charge
	sortCharges                      *mergeJob[charge]
	sortFindings                     *mergeJob[Finding]
	findings                         []Finding
	unmeasured                       bool
	candidate                        charge
	candidateRefund                  int64
	merchantHistory, categoryHistory []charge
	history                          []charge
	historyPosition, historyKind     int
	doubleSeries                     []charge
	doublePosition                   int
	related                          []string
	recentSince                      time.Time
	historyCutoff                    time.Time
	recentStart                      int
	recentMerchants                  map[string]bool
	recentCategories                 map[string]bool
	thresholds                       cachedThresholds
	valsScratch, diffsScratch        []int64
}

// SetRecentOnly restricts findings to Spike and FirstTimeMerchantLarge on or after since
// (UTC calendar day). Full transaction history is still indexed for baselines, duplicates,
// refunds, and seasonal expectations of those recent charges.
func (j *Job) SetRecentOnly(since time.Time) {
	j.recentSince = dateutil.CalendarDayUTC(since)
	j.historyCutoff = j.recentSince.AddDate(0, -baselineMonths, -2)
	if j.recentMerchants == nil {
		j.recentMerchants = map[string]bool{}
	}
	if j.recentCategories == nil {
		j.recentCategories = map[string]bool{}
	}
}

type doubleKey struct {
	merchant, currency string
	minor              int64
}

// NewJob creates an empty detector job. No ledger scan or sort runs here.
func NewJob(in Input) *Job {
	if in.Settings.FirstTimeMerchantFloorMinor <= 0 {
		in.Settings.FirstTimeMerchantFloorMinor = 25000
	}
	n := len(in.Transactions)
	return &Job{in: in, byID: make(map[string]charge, n), goals: make(map[string]domain.Goal, len(in.Goals)),
		merchants: map[string][]charge{}, categories: map[string][]charge{}, seasons: map[seasonKey]seasonMin{},
		duplicates: map[string]bool{}, refunds: map[string]map[int64]int64{}, firstDuplicate: make(map[dupKey]string, n),
		merchantCache: map[string]normMerchant{}, expected: make(map[string]bool, n), doubles: map[doubleKey][]charge{},
		thresholds: makeBaseThresholds(in)}
}

// NewRecentJob creates a detector job restricted to Spike and FirstTimeMerchantLarge
// on or after since (UTC calendar day), without pre-sizing per-row result maps to the full ledger.
func NewRecentJob(in Input, since time.Time) *Job {
	if in.Settings.FirstTimeMerchantFloorMinor <= 0 {
		in.Settings.FirstTimeMerchantFloorMinor = 25000
	}
	day := dateutil.CalendarDayUTC(since)
	return &Job{in: in, byID: map[string]charge{}, goals: make(map[string]domain.Goal, len(in.Goals)),
		merchants: map[string][]charge{}, categories: map[string][]charge{}, seasons: map[seasonKey]seasonMin{},
		duplicates: map[string]bool{}, refunds: map[string]map[int64]int64{}, firstDuplicate: map[dupKey]string{},
		merchantCache: map[string]normMerchant{}, expected: map[string]bool{}, doubles: map[doubleKey][]charge{},
		recentSince: day, historyCutoff: day.AddDate(0, -baselineMonths, -2),
		recentMerchants: map[string]bool{}, recentCategories: map[string]bool{},
		thresholds: makeBaseThresholds(in)}
}

func (j *Job) addSeason(merchant string, month time.Month, year int) {
	k := seasonKey{merchant: merchant, month: month}
	s := j.seasons[k]
	s.add(year)
	j.seasons[k] = s
}

func (j *Job) merchant(t *domain.Transaction) normMerchant {
	return normalizeMerchant(rawMerchant(t), j.merchantCache)
}

// Step performs at most work index, history, pair or merge operations. A budget
// of 32 is suitable for interactive callers; elapsed time depends on host speed.
// Zero/negative budgets do no work. Completed jobs are stable and idempotent.
func (j *Job) Step(work int) bool {
	for ; work > 0 && j.phase < 8; work-- {
		switch j.phase {
		case 0:
			if j.position < len(j.in.Goals) {
				goal := j.in.Goals[j.position]
				j.goals[goal.ID] = goal
				j.position++
				continue
			}
			j.phase, j.position = 1, 0
		case 1:
			if j.position == len(j.in.Transactions) {
				j.sortCharges = newMergeJob(j.charges, chargeLess)
				j.phase, j.position = 2, 0
				continue
			}
			if j.position == 0 && j.charges == nil {
				capHint := len(j.in.Transactions)
				if !j.recentSince.IsZero() && capHint > 512 {
					capHint = 512
				}
				j.charges = make([]charge, 0, capHint)
			}
			txn := &j.in.Transactions[j.position]
			j.position++
			if txn.Amount.IsPositive() && txn.ID != "" && !txn.Date.IsZero() && !txn.IsTransfer() {
				if j.recentSince.IsZero() || !dateutil.CalendarDayUTC(txn.Date).Before(j.recentSince) {
					minor, ok := baseMinor(txn.Amount, j.in)
					key := j.merchant(txn).base
					if ok && key != "" {
						if j.refunds[key] == nil {
							j.refunds[key] = map[int64]int64{}
						}
						day := civilDay(txn.Date)
						amount, err := money.Add(j.refunds[key][day], minor)
						if err != nil {
							amount = math.MaxInt64
						}
						j.refunds[key][day] = amount
					}
				}
			}
			if !txn.IsExpense() || txn.ID == "" || txn.Date.IsZero() || (!j.in.Now.IsZero() && txn.Date.After(j.in.Now)) || txn.ExcludeFromReports || len(txn.Splits) > 0 {
				continue
			}
			minor, ok := baseMinor(txn.Amount, j.in)
			if !ok || minor <= 0 {
				continue
			}
			m := j.merchant(txn)
			if !j.recentSince.IsZero() && txn.Date.Before(j.historyCutoff) {
				if m.base != "" {
					j.addSeason(m.base, txn.Date.Month(), txn.Date.Year())
				}
				continue
			}
			isRecent := j.recentSince.IsZero() || !dateutil.CalendarDayUTC(txn.Date).Before(j.recentSince)
			c := charge{
				txn:    txn,
				minor:  minor,
				key:    m.base,
				date:   txn.Date,
				unix:   txn.Date.Unix(),
				nsec:   int32(txn.Date.Nanosecond()), // #nosec G115 -- nanoseconds are below 1e9.
				recent: isRecent,
			}
			j.charges = append(j.charges, c)
			if !j.recentSince.IsZero() && isRecent {
				if c.key != "" {
					j.recentMerchants[c.key] = true
				}
				if txn.CategoryID != "" {
					j.recentCategories[txn.CategoryID] = true
				}
			}
			dk := dupKey{
				account:  txn.AccountID,
				day:      civilDay(txn.Date),
				amount:   txn.Amount.Amount,
				currency: upperCurrency(txn.Amount.Currency),
				payee:    m.dedupe,
			}
			if first := j.firstDuplicate[dk]; first != "" {
				j.duplicates[first], j.duplicates[txn.ID] = true, true
			} else {
				j.firstDuplicate[dk] = txn.ID
			}
		case 2:
			if !j.sortCharges.step() {
				continue
			}
			j.charges = j.sortCharges.values
			j.sortCharges = nil
			if !j.recentSince.IsZero() {
				cutoff := j.recentSince.Add(-24 * time.Hour)
				j.recentStart = sort.Search(len(j.charges), func(i int) bool { return !j.charges[i].date.Before(cutoff) })
			}
			j.phase = 3
		case 3:
			if j.position == len(j.charges) {
				j.phase, j.position = 4, j.recentStart
				continue
			}
			c := j.charges[j.position]
			c.duplicate = j.duplicates[c.txn.ID]
			j.charges[j.position] = c
			j.position++
			if c.recent {
				j.byID[c.txn.ID] = c
			}
			if c.key != "" && (j.recentSince.IsZero() || j.recentMerchants[c.key]) {
				j.merchants[c.key] = append(j.merchants[c.key], c)
				j.addSeason(c.key, c.date.Month(), c.date.Year())
			}
			if c.txn.CategoryID != "" && (j.recentSince.IsZero() || j.recentCategories[c.txn.CategoryID]) {
				j.categories[c.txn.CategoryID] = append(j.categories[c.txn.CategoryID], c)
			}
			if j.recentSince.IsZero() {
				dk := j.doubleKey(c)
				j.doubles[dk] = append(j.doubles[dk], c)
			}
		case 4:
			if j.position == len(j.charges) {
				j.phase, j.position = 5, j.recentStart
				continue
			}
			if j.expectations == nil {
				j.expectations = newExpectationIndex(j.in, j.goals, j.seasons)
			}
			c := j.charges[j.position]
			j.position++
			if !c.recent {
				continue
			}
			j.expected[c.txn.ID] = j.expectations.expected(c)
		case 5:
			if j.price != nil {
				if j.price.step() {
					if j.price.found {
						j.findings = append(j.findings, j.price.finding)
					}
					j.price = nil
				}
				continue
			}
			if j.historyKind != 0 {
				j.stepHistory()
				continue
			}
			if j.position == len(j.charges) {
				if !j.recentSince.IsZero() {
					j.sortFindings = newMergeJob(j.findings, func(a, b Finding) bool {
						ac, bc := j.byID[a.TxnID], j.byID[b.TxnID]
						if !ac.date.Equal(bc.date) {
							return ac.date.Before(bc.date)
						}
						if a.TxnID != b.TxnID {
							return a.TxnID < b.TxnID
						}
						return a.Signal < b.Signal
					})
					j.phase = 7
					continue
				}
				j.phase, j.position = 6, 0
				continue
			}
			c := j.charges[j.position]
			j.position++
			if !c.recent {
				continue
			}
			if !withinWindow(c.date, j.in.Now, 24) || c.duplicate || j.expected[c.txn.ID] {
				continue
			}
			refund := refundWithin(c, j.refunds[c.key])
			if refund >= c.minor {
				continue
			}
			j.candidate = c
			j.candidateRefund = refund
			// Reuse the history buffers across candidates. priceJob may hold the
			// merchant slice, but Job.Step drains priceJob completely before it
			// reaches this candidate-selection branch again.
			j.merchantHistory = j.merchantHistory[:0]
			j.categoryHistory = j.categoryHistory[:0]
			j.historyKind = 1
			j.setHistory(j.merchants[c.key])
		case 6:
			if j.doubleSeries != nil {
				j.stepDouble()
				continue
			}
			if j.position == len(j.charges) {
				j.sortFindings = newMergeJob(j.findings, func(a, b Finding) bool {
					ac, bc := j.byID[a.TxnID], j.byID[b.TxnID]
					if !ac.date.Equal(bc.date) {
						return ac.date.Before(bc.date)
					}
					if a.TxnID != b.TxnID {
						return a.TxnID < b.TxnID
					}
					return a.Signal < b.Signal
				})
				j.phase = 7
				continue
			}
			c := j.charges[j.position]
			j.position++
			if c.key == "" || j.expected[c.txn.ID] || !withinWindow(c.date, j.in.Now, baselineMonths) {
				continue
			}
			series := j.doubles[j.doubleKey(c)]
			cutoff := c.date.Add(-72 * time.Hour)
			start := sort.Search(len(series), func(i int) bool { return !series[i].date.Before(cutoff) })
			j.candidate, j.doubleSeries, j.doublePosition, j.related = c, series, start, nil
		case 7:
			if !j.sortFindings.step() {
				continue
			}
			j.findings, j.sortFindings, j.phase = j.sortFindings.values, nil, 8
		}
	}
	return j.phase == 8
}

// Findings returns completed findings in deterministic date/ID/signal order.
// It returns nil while the job is incomplete. Treat the result as immutable.
func (j *Job) Findings() []Finding {
	if j.phase != 8 {
		return nil
	}
	return j.findings
}

// Unmeasured reports whether a charge may be large and was left out, because there is no exchange rate from
// LimitCurrency.
func (j *Job) Unmeasured() bool { return j.unmeasured }

func chargeLess(a, b charge) bool {
	if a.unix != b.unix {
		return a.unix < b.unix
	}
	if a.nsec != b.nsec {
		return a.nsec < b.nsec
	}
	return a.txn.ID < b.txn.ID
}

func (j *Job) doubleKey(c charge) doubleKey {
	currency := ""
	if j.in.Rates.Base == "" {
		currency = upperCurrency(c.txn.Amount.Currency)
	}
	return doubleKey{merchant: c.key, currency: currency, minor: c.minor}
}

func (j *Job) setHistory(series []charge) {
	cutoff := j.candidate.date.AddDate(0, -baselineMonths, 0)
	start := sort.Search(len(series), func(i int) bool { return !series[i].date.Before(cutoff) })
	end := sort.Search(len(series), func(i int) bool { return !series[i].date.Before(j.candidate.date) })
	j.history, j.historyPosition = series[start:end], 0
}

func (j *Job) stepHistory() {
	if j.historyPosition < len(j.history) {
		other := j.history[j.historyPosition]
		j.historyPosition++
		if other.txn.ID == j.candidate.txn.ID || other.duplicate || !sameComparisonCurrency(other.txn.Amount.Currency, j.candidate.txn.Amount.Currency, j.in) {
			return
		}
		if j.historyKind == 1 {
			j.merchantHistory = append(j.merchantHistory, other)
		} else {
			j.categoryHistory = append(j.categoryHistory, other)
		}
		return
	}
	if j.historyKind == 1 && len(j.merchantHistory) < merchantMinimum {
		j.historyKind = 2
		j.setHistory(j.categories[j.candidate.txn.CategoryID])
		return
	}
	candidate := j.candidate
	if j.candidateRefund > 0 {
		candidate.minor -= j.candidateRefund
	}
	found, unmeasured := evaluateCandidateWith(candidate, j.merchantHistory, j.categoryHistory, j.in, j.thresholds, &j.valsScratch, &j.diffsScratch)
	j.findings, j.unmeasured = append(j.findings, found...), j.unmeasured || unmeasured
	if j.recentSince.IsZero() && len(j.merchantHistory) >= 3 {
		j.price = newPriceJob(candidate, j.merchantHistory, j.merchants[j.candidate.key], j.in)
	}
	// Keep the history buffers for the next candidate. If a priceJob was
	// created above, it retains merchantHistory until it is fully drained; the
	// next candidate-selection branch resets the lengths only after that.
	j.history, j.historyKind = nil, 0
}

func (j *Job) stepDouble() {
	a := j.candidate
	if j.doublePosition < len(j.doubleSeries) {
		b := j.doubleSeries[j.doublePosition]
		j.doublePosition++
		if b.date.Sub(a.date) > 72*time.Hour {
			j.doublePosition = len(j.doubleSeries)
		} else {
			if !j.expected[b.txn.ID] && b.txn.ID != a.txn.ID {
				j.related = append(j.related, b.txn.ID)
			}
			return
		}
	}
	if len(j.related) > 0 {
		sort.Strings(j.related)
		j.findings = append(j.findings, doubleFinding(a, j.related, j.in))
	}
	j.doubleSeries, j.related = nil, nil
}

// refundWithin totals the same-merchant credits on the charge's calendar day
// and the 30 days after it, capped at the charge. refunds is keyed by civilDay.
func refundWithin(candidate charge, refunds map[int64]int64) int64 {
	if len(refunds) == 0 {
		return 0
	}
	first := civilDay(candidate.date)
	var total int64
	if len(refunds) <= 8 {
		last := first + 30
		for day, amt := range refunds {
			if day < first || day > last {
				continue
			}
			next, err := money.Add(total, amt)
			if err != nil {
				return candidate.minor
			}
			total = next
		}
	} else {
		for offset := range int64(31) {
			next, err := money.Add(total, refunds[first+offset])
			if err != nil {
				return candidate.minor
			}
			total = next
		}
	}
	if total > candidate.minor {
		return candidate.minor
	}
	return total
}

// civilDay numbers the calendar day t falls on in its own location, so
// consecutive days differ by one. Refunds and charges are matched by these
// local dates, exactly as their YYYY-MM-DD renderings would be.
func civilDay(t time.Time) int64 {
	if t.Location() == time.UTC && t.Nanosecond() == 0 {
		sec := t.Unix()
		if sec%86400 == 0 {
			return sec / 86400
		}
	}
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400
}

func doubleFinding(c charge, related []string, in Input) Finding {
	return Finding{TxnID: c.txn.ID, Signal: PossibleDoubleCharge, Confidence: ConfidenceHigh, Evidence: Evidence{AmountMinor: c.minor, CurrencyCode: baseCurrency(c.txn.Amount, in), Method: "same_merchant_amount_within_3_days", HistoryCount: 1, Window: "1–3 days", RelatedTxnIDs: related}}
}

// mergeJob does a stable bottom-up merge sort one comparison/copy at a time.
type mergeJob[T any] struct {
	values, scratch                  []T
	less                             func(T, T) bool
	width, left, i, k, end, mid, out int
	merging                          bool
}

func newMergeJob[T any](values []T, less func(T, T) bool) *mergeJob[T] {
	return &mergeJob[T]{values: values, scratch: make([]T, len(values)), less: less, width: 1}
}

func (m *mergeJob[T]) step() bool {
	if m.width >= len(m.values) {
		return true
	}
	if !m.merging {
		if m.left >= len(m.values) {
			m.values, m.scratch = m.scratch, m.values
			m.width *= 2
			m.left = 0
			return m.width >= len(m.values)
		}
		m.i, m.mid, m.end, m.out = m.left, min(m.left+m.width, len(m.values)), min(m.left+2*m.width, len(m.values)), m.left
		m.k = m.mid
		m.merging = true
	}
	if m.out == m.end {
		m.left = m.end
		m.merging = false
		return false
	}
	if m.i < m.mid && (m.k == m.end || !m.less(m.values[m.k], m.values[m.i])) {
		m.scratch[m.out] = m.values[m.i]
		m.i++
	} else {
		m.scratch[m.out] = m.values[m.k]
		m.k++
	}
	m.out++
	return false
}
