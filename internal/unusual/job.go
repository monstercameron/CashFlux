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

// phase is what a Job is doing.
type phase int

const (
	readingGoals phase = iota
	readingTransactions
	sortingCharges
	indexingCharges
	askingExpectations
	judgingCharges
	pairingCharges
	sortingFindings
	finished
)

// Job incrementally evaluates an immutable ledger without truncating history.
// Call Step between browser tasks and publish Findings only when it returns true.
// The input and nested slices/maps must remain immutable until completion.
type Job struct {
	in         Input
	thresholds thresholds // of the base currency, when there is one
	phase      phase
	position   int // in what the phase goes through

	// Only findings from recentSince on are wanted, unless it is zero.
	recentSince      time.Time
	historyCutoff    time.Time
	recentStart      int
	recentMerchants  map[string]bool
	recentCategories map[string]bool

	goals                 map[string]domain.Goal
	charges               []charge
	sortCharges           *mergeJob[charge]
	byID                  map[string]charge
	merchants, categories map[string][]charge
	seasons               map[seasonKey]seasonMin
	duplicates            map[string]bool
	firstDuplicate        map[dupKey]string
	refunds               map[string]map[int64]int64
	merchantCache         map[string]normMerchant
	expectations          *expectationIndex
	expected              map[string]bool
	doubles               map[doubleKey][]charge

	// The charge that is judged, less what came back of it, and what it is compared with.
	candidate                        charge
	gathering                        BaselineSource // "" when no history is being gathered
	history                          []charge
	historyPosition                  int
	merchantHistory, categoryHistory []charge
	price                            *priceJob
	valsScratch, diffsScratch        []int64

	doubleSeries   []charge
	doublePosition int
	related        []string

	findings     []Finding
	sortFindings *mergeJob[Finding]
	unmeasured   bool
}

type doubleKey struct {
	merchant, currency string
	minor              int64
}

// NewJob creates an empty detector job. No ledger scan or sort runs here.
func NewJob(in Input) *Job { return newJob(in, len(in.Transactions)) }

// NewRecentJob creates a detector job restricted to Spike and FirstTimeMerchantLarge
// on or after since (UTC calendar day), without pre-sizing per-row result maps to the full ledger.
func NewRecentJob(in Input, since time.Time) *Job {
	j := newJob(in, 0)
	j.SetRecentOnly(since)
	return j
}

// newJob makes room for the answers about so many charges.
func newJob(in Input, charges int) *Job {
	if in.Settings.FirstTimeMerchantFloorMinor <= 0 {
		in.Settings.FirstTimeMerchantFloorMinor = firstTimeFloor
	}
	return &Job{in: in, thresholds: thresholdsIn(in.Rates.Base, in.Rates),
		goals: make(map[string]domain.Goal, len(in.Goals)), byID: make(map[string]charge, charges),
		merchants: map[string][]charge{}, categories: map[string][]charge{}, seasons: map[seasonKey]seasonMin{},
		duplicates: map[string]bool{}, firstDuplicate: make(map[dupKey]string, charges),
		refunds: map[string]map[int64]int64{}, merchantCache: map[string]normMerchant{},
		expected: make(map[string]bool, charges), doubles: map[doubleKey][]charge{}}
}

// SetRecentOnly restricts findings to Spike and FirstTimeMerchantLarge on or after since
// (UTC calendar day). Full transaction history is still indexed for baselines, duplicates,
// refunds, and seasonal expectations of those recent charges.
func (j *Job) SetRecentOnly(since time.Time) {
	j.recentSince = dateutil.CalendarDayUTC(since)
	j.historyCutoff = j.recentSince.AddDate(0, -baselineMonths, -2)
	j.recentMerchants, j.recentCategories = map[string]bool{}, map[string]bool{}
}

// wholeLedger is whether findings from every day are wanted.
func (j *Job) wholeLedger() bool { return j.recentSince.IsZero() }

func (j *Job) isRecent(date time.Time) bool {
	return j.wholeLedger() || !dateutil.CalendarDayUTC(date).Before(j.recentSince)
}

func (j *Job) addSeason(merchant string, date time.Time) {
	k := seasonKey{merchant: merchant, month: date.Month()}
	s := j.seasons[k]
	s.add(date.Year())
	j.seasons[k] = s
}

func (j *Job) merchant(t *domain.Transaction) normMerchant {
	return normalizeMerchant(rawMerchant(t), j.merchantCache)
}

// Step performs at most work index, history, pair or merge operations. A budget
// of 32 is suitable for interactive callers; elapsed time depends on host speed.
// Zero/negative budgets do no work. Completed jobs are stable and idempotent.
func (j *Job) Step(work int) bool {
	for ; work > 0 && j.phase < finished; work-- {
		switch j.phase {
		case readingGoals:
			j.readGoal()
		case readingTransactions:
			j.readTransaction()
		case sortingCharges:
			j.sortCharge()
		case indexingCharges:
			j.indexCharge()
		case askingExpectations:
			j.askExpectation()
		case judgingCharges:
			j.judgeCharge()
		case pairingCharges:
			j.pairCharge()
		case sortingFindings:
			if j.sortFindings.step() {
				j.findings, j.sortFindings = j.sortFindings.values, nil
				j.begin(finished, 0)
			}
		}
	}
	return j.phase == finished
}

func (j *Job) begin(next phase, position int) { j.phase, j.position = next, position }

func (j *Job) readGoal() {
	if j.position == len(j.in.Goals) {
		// Few charges of a long ledger are recent.
		room := len(j.in.Transactions)
		if !j.wholeLedger() {
			room = min(room, 512)
		}
		j.charges = make([]charge, 0, room)
		j.begin(readingTransactions, 0)
		return
	}
	goal := j.in.Goals[j.position]
	j.goals[goal.ID] = goal
	j.position++
}

func (j *Job) readTransaction() {
	if j.position == len(j.in.Transactions) {
		j.sortCharges = newMergeJob(j.charges, chargeLess)
		j.begin(sortingCharges, 0)
		return
	}
	txn := &j.in.Transactions[j.position]
	j.position++
	if txn.ID == "" || txn.Date.IsZero() {
		return
	}
	switch {
	case txn.OnlyCorrects():
	case txn.Amount.IsPositive() && !txn.IsTransfer() && j.isRecent(txn.Date):
		j.readRefund(txn)
	case txn.IsExpense() && (j.in.Now.IsZero() || !txn.Date.After(j.in.Now)) && !txn.ExcludeFromReports && len(txn.Splits) == 0:
		j.readCharge(txn)
	}
}

func (j *Job) readRefund(txn *domain.Transaction) {
	minor, ok := baseMinor(txn.Amount, j.in)
	key := j.merchant(txn).base
	if !ok || key == "" {
		return
	}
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

func (j *Job) readCharge(txn *domain.Transaction) {
	minor, ok := baseMinor(txn.Amount, j.in)
	if !ok || minor <= 0 {
		return
	}
	merchant := j.merchant(txn)
	if !j.wholeLedger() && txn.Date.Before(j.historyCutoff) {
		if merchant.base != "" {
			j.addSeason(merchant.base, txn.Date)
		}
		return
	}
	c := charge{
		txn:    txn,
		minor:  minor,
		key:    merchant.base,
		date:   txn.Date,
		unix:   txn.Date.Unix(),
		nsec:   int32(txn.Date.Nanosecond()), // #nosec G115 -- nanoseconds are below 1e9.
		recent: j.isRecent(txn.Date),
	}
	j.charges = append(j.charges, c)
	if c.recent && !j.wholeLedger() {
		j.recentMerchants[c.key], j.recentCategories[txn.CategoryID] = true, true
	}
	same := dupKey{
		account:  txn.AccountID,
		day:      civilDay(txn.Date),
		amount:   txn.Amount.Amount,
		currency: upperCurrency(txn.Amount.Currency),
		payee:    merchant.dedupe,
	}
	if first := j.firstDuplicate[same]; first != "" {
		j.duplicates[first], j.duplicates[txn.ID] = true, true
	} else {
		j.firstDuplicate[same] = txn.ID
	}
}

func (j *Job) sortCharge() {
	if !j.sortCharges.step() {
		return
	}
	j.charges, j.sortCharges = j.sortCharges.values, nil
	if !j.wholeLedger() {
		cutoff := j.recentSince.Add(-24 * time.Hour)
		j.recentStart = sort.Search(len(j.charges), func(i int) bool { return !j.charges[i].date.Before(cutoff) })
	}
	j.begin(indexingCharges, 0)
}

func (j *Job) indexCharge() {
	if j.position == len(j.charges) {
		j.begin(askingExpectations, j.recentStart)
		return
	}
	j.charges[j.position].duplicate = j.duplicates[j.charges[j.position].txn.ID]
	c := j.charges[j.position]
	j.position++
	if c.recent {
		j.byID[c.txn.ID] = c
	}
	if c.key != "" && (j.wholeLedger() || j.recentMerchants[c.key]) {
		j.merchants[c.key] = append(j.merchants[c.key], c)
		j.addSeason(c.key, c.date)
	}
	if category := c.txn.CategoryID; category != "" && (j.wholeLedger() || j.recentCategories[category]) {
		j.categories[category] = append(j.categories[category], c)
	}
	if j.wholeLedger() {
		same := j.doubleKey(c)
		j.doubles[same] = append(j.doubles[same], c)
	}
}

func (j *Job) askExpectation() {
	if j.position == len(j.charges) {
		j.begin(judgingCharges, j.recentStart)
		return
	}
	if j.expectations == nil {
		j.expectations = newExpectationIndex(j.in, j.goals, j.seasons)
	}
	c := j.charges[j.position]
	j.position++
	if c.recent {
		j.expected[c.txn.ID] = j.expectations.expected(c)
	}
}

// judgeCharge does the next piece of work on the candidate, or chooses the next candidate.
func (j *Job) judgeCharge() {
	switch {
	case j.price != nil:
		if j.price.step() {
			if j.price.found {
				j.findings = append(j.findings, j.price.finding)
			}
			j.price = nil
		}
		return
	case j.gathering != "":
		j.stepHistory()
		return
	case j.position == len(j.charges) && j.wholeLedger():
		j.begin(pairingCharges, 0)
		return
	case j.position == len(j.charges):
		j.beginSortingFindings()
		return
	}
	c := j.charges[j.position]
	j.position++
	if !c.recent || !withinWindow(c.date, j.in.Now, baselineMonths) || c.duplicate || j.expected[c.txn.ID] {
		return
	}
	c.minor -= refundWithin(c, j.refunds[c.key])
	if c.minor <= 0 {
		return
	}
	j.candidate = c
	// The buffers of the candidate before are used again: its priceJob, which holds on to the
	// merchant's, has come to its end.
	j.merchantHistory, j.categoryHistory = j.merchantHistory[:0], j.categoryHistory[:0]
	j.gather(BaselineMerchant, j.merchants[c.key])
}

// pairCharge looks for the charges that a charge may be a second of, one by one.
func (j *Job) pairCharge() {
	if j.doubleSeries != nil {
		j.stepDouble()
		return
	}
	if j.position == len(j.charges) {
		j.beginSortingFindings()
		return
	}
	c := j.charges[j.position]
	j.position++
	if c.key == "" || j.expected[c.txn.ID] || !withinWindow(c.date, j.in.Now, baselineMonths) {
		return
	}
	series := j.doubles[j.doubleKey(c)]
	cutoff := c.date.Add(-72 * time.Hour)
	start := sort.Search(len(series), func(i int) bool { return !series[i].date.Before(cutoff) })
	j.candidate, j.doubleSeries, j.doublePosition, j.related = c, series, start, nil
}

func (j *Job) beginSortingFindings() {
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
	j.begin(sortingFindings, 0)
}

// Findings returns completed findings in deterministic date/ID/signal order.
// It returns nil while the job is incomplete. Treat the result as immutable.
func (j *Job) Findings() []Finding {
	if j.phase != finished {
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

// gather begins to collect what the candidate is compared with, from the charges of its merchant or category.
func (j *Job) gather(from BaselineSource, series []charge) {
	cutoff := j.candidate.date.AddDate(0, -baselineMonths, 0)
	start := sort.Search(len(series), func(i int) bool { return !series[i].date.Before(cutoff) })
	end := sort.Search(len(series), func(i int) bool { return !series[i].date.Before(j.candidate.date) })
	j.gathering, j.history, j.historyPosition = from, series[start:end], 0
}

func (j *Job) stepHistory() {
	if j.historyPosition < len(j.history) {
		other := j.history[j.historyPosition]
		j.historyPosition++
		switch {
		case other.txn.ID == j.candidate.txn.ID || other.duplicate || !sameComparisonCurrency(other.txn.Amount.Currency, j.candidate.txn.Amount.Currency, j.in):
		case j.gathering == BaselineMerchant:
			j.merchantHistory = append(j.merchantHistory, other)
		default:
			j.categoryHistory = append(j.categoryHistory, other)
		}
		return
	}
	if j.gathering == BaselineMerchant && len(j.merchantHistory) < merchantMinimum {
		j.gather(BaselineCategory, j.categories[j.candidate.txn.CategoryID])
		return
	}
	j.judge()
	if j.wholeLedger() && len(j.merchantHistory) >= 3 {
		j.price = newPriceJob(j.candidate, j.merchantHistory, j.merchants[j.candidate.key], j.in)
	}
	j.gathering, j.history = "", nil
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
