// SPDX-License-Identifier: MIT

package unusual

import (
	"sort"
	"time"
)

// pricePhase is what a priceJob is doing.
type pricePhase int

const (
	choosingBlock pricePhase = iota
	readingGaps
	sortingGaps
	checkingGaps
	followingNewPrice
	lookingAhead
	explaining
)

// priceJob bounds the previously quadratic search for a cadence-matched prior
// block. Building, sorting and checking each block's gaps are separate steps.
type priceJob struct {
	candidate         charge
	history, series   []charge
	in                Input
	phase             pricePhase
	block, position   int
	baseline, rise    int64 // what the block costs, and from what difference on that has risen
	gaps              []int64
	sorter            *mergeJob[int64]
	center, tolerance int64
	confirmed         bool
	newAmount         int64
	related           []string
	previous          time.Time
	confirmation      string
	finding           Finding
	found             bool
}

func newPriceJob(candidate charge, history, series []charge, in Input) *priceJob {
	return &priceJob{candidate: candidate, history: history, series: series, in: in, block: len(history) - 3}
}

func (p *priceJob) nextBlock() { p.block--; p.phase = choosingBlock; p.gaps = nil; p.sorter = nil }

// step does one piece of work. It is true when there is nothing left to do.
func (p *priceJob) step() bool {
	switch p.phase {
	case choosingBlock:
		if p.block < 0 {
			return true
		}
		p.chooseBlock()
	case readingGaps:
		p.readGap()
	case sortingGaps:
		p.sortGap()
	case checkingGaps:
		p.checkGap()
	case followingNewPrice:
		p.followNewPrice()
	case lookingAhead:
		p.lookAhead()
	case explaining:
		p.explain()
		return true
	}
	return false
}

// chooseBlock takes three charges in a row that cost about the same, and less than the candidate.
func (p *priceJob) chooseBlock() {
	block := p.history[p.block : p.block+3]
	values := [3]int64{block[0].minor, block[1].minor, block[2].minor}
	// stableAmounts is order-insensitive, so the median may sort in place.
	typical := sortedMedian(values[:])
	rise := increaseThresholdFor(typical, p.candidate.txn.Amount, p.in)
	if !stableAmounts(values[:], typical, p.candidate.txn.Amount, p.in) || p.candidate.minor-typical < rise {
		p.block--
		return
	}
	p.baseline, p.rise = typical, rise
	p.position, p.phase = p.block+1, readingGaps
}

// readGap counts the days between two charges from the block to the candidate.
func (p *priceJob) readGap() {
	next := p.candidate.date
	if p.position < len(p.history) {
		next = p.history[p.position].date
	}
	gap := int64(next.Sub(p.history[p.position-1].date) / (24 * time.Hour))
	if gap < 1 || gap > 400 {
		p.nextBlock()
		return
	}
	p.gaps = append(p.gaps, gap)
	p.position++
	if p.position > len(p.history) {
		p.sorter = newMergeJob(p.gaps, func(a, b int64) bool { return a < b })
		p.phase = sortingGaps
	}
}

func (p *priceJob) sortGap() {
	if !p.sorter.step() {
		return
	}
	p.gaps = p.sorter.values
	mid := len(p.gaps) / 2
	p.center = p.gaps[mid]
	if len(p.gaps)%2 == 0 {
		low := p.gaps[mid-1]
		p.center = low + (p.center-low)/2
	}
	p.tolerance = max(3, mulRatio(p.center, 15, 100))
	p.position, p.phase = 0, checkingGaps
}

func (p *priceJob) checkGap() {
	if p.position < len(p.gaps) {
		gap := p.gaps[p.position]
		p.position++
		if !amountNear(gap, p.center, p.tolerance) {
			p.nextBlock()
		}
		return
	}
	p.position, p.phase = p.block+3, followingNewPrice
	if p.position < len(p.history) {
		p.newAmount = p.history[p.position].minor
		p.confirmed = amountNear(p.candidate.minor, p.newAmount, p.rise)
	}
}

// followNewPrice looks whether every charge after the block, and the candidate, costs the same new price.
func (p *priceJob) followNewPrice() {
	if p.position < len(p.history) {
		item := p.history[p.position]
		p.position++
		if item.minor-p.baseline < p.rise || !amountNear(item.minor, p.newAmount, p.rise) {
			p.confirmed = false
			p.position = len(p.history)
			return
		}
		p.related = append(p.related, item.txn.ID)
		return
	}
	if p.confirmed {
		p.phase = explaining
		return
	}
	p.related = append(p.related, p.history[len(p.history)-1].txn.ID)
	before := sort.Search(len(p.series), func(i int) bool { return !p.series[i].date.Before(p.candidate.date) })
	if before > 0 && p.series[before-1].date.After(time.Time{}) {
		p.previous = p.series[before-1].date
	}
	p.position = sort.Search(len(p.series), func(i int) bool { return p.series[i].date.After(p.candidate.date) })
	p.phase = lookingAhead
}

// lookAhead asks the next charge in the same currency whether the new price stayed.
func (p *priceJob) lookAhead() {
	if p.previous.IsZero() || p.position == len(p.series) {
		p.phase = explaining
		return
	}
	next := p.series[p.position]
	p.position++
	if !sameComparisonCurrency(p.candidate.txn.Amount.Currency, next.txn.Amount.Currency, p.in) {
		return
	}
	if cadenceGapMatched(p.previous, p.candidate.date, next.date) && amountNear(next.minor, p.candidate.minor, increaseThresholdFor(p.candidate.minor, p.candidate.txn.Amount, p.in)) {
		p.confirmation = "confirmed by the next charge"
	}
	p.phase = explaining
}

func (p *priceJob) explain() {
	confidence := ConfidenceMedium
	if p.confirmed {
		confidence = ConfidenceHigh
	}
	p.found = true
	p.finding = Finding{TxnID: p.candidate.txn.ID, Signal: PriceIncrease, Confidence: confidence, Evidence: Evidence{
		AmountMinor: p.candidate.minor, TypicalMinor: p.baseline, DeltaMinor: p.candidate.minor - p.baseline, Method: "established_recurring_series",
		CurrencyCode: baseCurrency(p.candidate.txn.Amount, p.in), BaselineSource: BaselineMerchant, HistoryCount: len(p.history),
		Window: "prior cadence-matched charges", RelatedTxnIDs: p.related, Confirmation: p.confirmation}}
}
