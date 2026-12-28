// SPDX-License-Identifier: MIT

package unusual

import (
	"math"
	"strings"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/money"
)

type dupKey struct {
	account  string
	day      int64
	amount   int64
	currency string
	payee    string
}

type normMerchant struct {
	base   string
	dedupe string
}

type seasonKey struct {
	merchant string
	month    time.Month
}

// seasonMin stores the two smallest distinct years seen for a (merchant, month) pair.
// A set of years contains at least two distinct years strictly before y iff its
// second-smallest distinct year is strictly before y.
type seasonMin struct {
	n      uint8
	y0, y1 int
}

func (s *seasonMin) add(y int) {
	switch s.n {
	case 0:
		s.n, s.y0 = 1, y
	case 1:
		if y == s.y0 {
			return
		}
		s.n = 2
		if y < s.y0 {
			s.y0, s.y1 = y, s.y0
		} else {
			s.y1 = y
		}
	default:
		if y == s.y0 || y == s.y1 || y > s.y1 {
			return
		}
		if y < s.y0 {
			s.y1, s.y0 = s.y0, y
		} else {
			s.y1 = y
		}
	}
}

func (s seasonMin) hasTwoBefore(y int) bool {
	return s.n == 2 && s.y1 < y
}

func rawMerchant(t *domain.Transaction) string {
	p := t.Payee
	if p != "" {
		if p[0] > ' ' && p[0] < 0x80 { // a letter: other blanks than a space start with a byte above 0x7f
			return p
		}
		if strings.TrimSpace(p) != "" {
			return p
		}
	}
	return t.Desc
}

func normalizeMerchant(raw string, cache map[string]normMerchant) normMerchant {
	if m, ok := cache[raw]; ok {
		return m
	}
	trimmed := strings.TrimSpace(raw)
	base := strings.ToLower(trimmed)
	dedupe := base
	if !isSingleSpaceASCII(trimmed) {
		dedupe = strings.ToLower(strings.Join(strings.Fields(raw), " "))
	}
	m := normMerchant{base: base, dedupe: dedupe}
	cache[raw] = m
	return m
}

func isSingleSpaceASCII(s string) bool {
	prevSpace := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x80 {
			return false
		}
		if c == ' ' {
			if prevSpace {
				return false
			}
			prevSpace = true
		} else if c <= ' ' {
			return false
		} else {
			prevSpace = false
		}
	}
	return true
}

func upperCurrency(s string) string {
	if len(s) == 3 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z' && s[2] >= 'A' && s[2] <= 'Z' {
		return s
	}
	return strings.ToUpper(s)
}

type cachedThresholds struct {
	valid        bool
	firstTime    int64
	firstTimeOK  bool
	madFloor     int64
	madFloorOK   bool
	spikeFloor   int64
	spikeFloorOK bool
	deltaFloor   int64
	deltaFloorOK bool
	baseCode     string
}

func makeBaseThresholds(in Input) cachedThresholds {
	code := strings.TrimSpace(in.Rates.Base)
	if code == "" {
		return cachedThresholds{}
	}
	ft, ftOK := currencyThreshold(25000, code, in.Rates)
	mf, mfOK := currencyThreshold(500, code, in.Rates)
	sf, sfOK := currencyThreshold(spikeFloor, code, in.Rates)
	df, dfOK := currencyThreshold(spikeDeltaFloor, code, in.Rates)
	return cachedThresholds{
		valid:        true,
		firstTime:    ft,
		firstTimeOK:  ftOK,
		madFloor:     mf,
		madFloorOK:   mfOK,
		spikeFloor:   sf,
		spikeFloorOK: sfOK,
		deltaFloor:   df,
		deltaFloorOK: dfOK,
		baseCode:     strings.ToUpper(code),
	}
}

func evaluateCandidate(candidate charge, merchantHistory, categoryHistory []charge, in Input) []Finding {
	var vals, diffs []int64
	findings, _ := evaluateCandidateWith(candidate, merchantHistory, categoryHistory, in, cachedThresholds{}, &vals, &diffs)
	return findings
}

// evaluateCandidateWith returns what is unusual about a charge. unmeasured is true when it may be large, and
// nobody can say so because the limits have no exchange rate into the currency that charges are compared in.
func evaluateCandidateWith(candidate charge, merchantHistory, categoryHistory []charge, in Input, ct cachedThresholds, valsBuf, diffsBuf *[]int64) (findings []Finding, unmeasured bool) {

	baseline, source := merchantHistory, BaselineMerchant
	if len(baseline) < merchantMinimum {
		baseline, source = categoryHistory, BaselineCategory
	}
	floor := in.Settings.FirstTimeMerchantFloorMinor
	floorAvailable := true
	if floor == 25000 {
		if ct.valid {
			floor, floorAvailable = ct.firstTime, ct.firstTimeOK
		} else {
			floor, floorAvailable = currencyThreshold(25000, comparisonCurrency(candidate.txn.Amount, in), in.Rates)
		}
	}
	code := ct.baseCode
	if code == "" {
		code = baseCurrency(candidate.txn.Amount, in)
	}
	firstTime := len(merchantHistory) == 0 && candidate.key != ""
	unmeasured = firstTime && !floorAvailable
	if firstTime && floorAvailable && candidate.minor >= floor {
		findings = append(findings, Finding{TxnID: candidate.txn.ID, Signal: FirstTimeMerchantLarge, Confidence: ConfidenceLow,
			Evidence: Evidence{AmountMinor: candidate.minor, CurrencyCode: code, Method: "first_merchant_charge", Window: "24 months"}})
	}
	if len(baseline) >= minHistory(source) {
		vals := (*valsBuf)[:0]
		if cap(vals) < len(baseline) {
			vals = make([]int64, len(baseline))
		} else {
			vals = vals[:len(baseline)]
		}
		for i, item := range baseline {
			vals[i] = item.minor
		}
		*valsBuf = vals
		median := sortedMedian(vals)
		diffs := (*diffsBuf)[:0]
		if cap(diffs) < len(vals) {
			diffs = make([]int64, len(vals))
		} else {
			diffs = diffs[:len(vals)]
		}
		for i, v := range vals {
			if v >= median {
				diffs[i] = v - median
			} else {
				diffs[i] = median - v
			}
		}
		*diffsBuf = diffs
		madVal := sortedMedian(diffs)
		delta, err := money.Sub(candidate.minor, median)
		if err != nil {
			delta = math.MaxInt64
		}
		var madFloor, amountFloor, deltaFloor int64
		var madFloorOK, amountFloorOK, deltaFloorOK bool
		if ct.valid {
			madFloor, madFloorOK = ct.madFloor, ct.madFloorOK
			amountFloor, amountFloorOK = ct.spikeFloor, ct.spikeFloorOK
			deltaFloor, deltaFloorOK = ct.deltaFloor, ct.deltaFloorOK
		} else {
			comparisonCode := comparisonCurrency(candidate.txn.Amount, in)
			madFloor, madFloorOK = currencyThreshold(500, comparisonCode, in.Rates)
			amountFloor, amountFloorOK = currencyThreshold(spikeFloor, comparisonCode, in.Rates)
			deltaFloor, deltaFloorOK = currencyThreshold(spikeDeltaFloor, comparisonCode, in.Rates)
		}
		tolerance := mulRatio(median, 20, 100)
		if madFloorOK {
			tolerance = maxInt64(tolerance, madFloor)
		}
		if madVal > 0 {
			tolerance = mulRatio(madVal, 3, 1)
			if madFloorOK {
				tolerance = maxInt64(tolerance, madFloor)
			}
		}
		floorsOK := amountFloorOK && deltaFloorOK
		above := candidate.minor >= mulRatio(median, 3, 1) && delta > tolerance
		unmeasured = unmeasured || above && !floorsOK
		if above && floorsOK && candidate.minor >= amountFloor && delta >= deltaFloor {
			confidence := ConfidenceMedium
			if len(baseline) >= 8 && candidate.minor >= mulRatio(median, 5, 1) {
				confidence = ConfidenceHigh
			}
			findings = append(findings, Finding{TxnID: candidate.txn.ID, Signal: Spike, Confidence: confidence, Evidence: Evidence{
				AmountMinor: candidate.minor, CurrencyCode: code, TypicalMinor: median, DeltaMinor: delta, MADMinor: madVal, Method: "median_mad", BaselineSource: source,
				HistoryCount: len(baseline), Window: "24 months"}})
		}
	}
	return findings, unmeasured
}
