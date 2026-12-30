// SPDX-License-Identifier: MIT

package recurdiscover

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// referenceDiscover and what it calls are copies of the search as it was before it was made faster.
func referenceDiscover(txns []Txn, existing []Commitment, pins Pins, opts Options) Result {
	now := opts.Now
	if now.IsZero() {
		now = latestDate(txns)
	} else {
		// Payments entered for a later day have not been charged yet (#743).
		today := dayOf(now)
		hasFuture := false
		for i := range txns {
			if dayOf(txns[i].Date).After(today) {
				hasFuture = true
				break
			}
		}
		if hasFuture {
			posted := make([]Txn, 0, len(txns))
			for _, t := range txns {
				if !dayOf(t.Date).After(today) {
					posted = append(posted, t)
				}
			}
			txns = posted
		}
	}

	clusters := referenceCluster(txns, pins)

	var res Result
	for _, c := range clusters {
		// Evidence is computed up front because dedupe needs it: a commitment can
		// be recognised by its amount+cadence fingerprint, not just by name.
		ev, hasEv := referenceEvidence(c.Txns, now, opts)
		// Dedupe first: a cluster matching an existing commitment's matcher is a
		// set of cycles for that commitment, never a new candidate.
		if id, ok := referenceMatch(c, ev, hasEv, existing); ok {
			if !hasEv {
				// No coherent rhythm/cost, but the identity match still means these
				// transactions belong to the commitment; report them as cycles with a
				// minimal evidence shell.
				ev = minimalEvidence(c.Txns)
			}
			res.CycleMatches = append(res.CycleMatches, CommitmentCycle{
				CommitmentID: id,
				Evidence:     ev,
				TxnIDs:       txnIDs(c.Txns),
			})
			continue
		}

		if pins.Suppressed != nil && pins.Suppressed[c.Canonical] {
			continue // user marked this signature "not recurring"
		}

		res.Candidates = append(res.Candidates, referenceCandidates(c, now, opts)...)
	}

	sortCandidates(res.Candidates)
	sortCycles(res.CycleMatches)
	return res
}

func referenceCandidates(c SignatureCluster, now time.Time, opts Options) []Candidate {
	txns := c.Txns
	sorted := true
	for i := 1; i < len(txns); i++ {
		if !txns[i-1].Date.Equal(txns[i].Date) {
			if txns[i].Date.Before(txns[i-1].Date) {
				sorted = false
				break
			}
		} else if txns[i].ID < txns[i-1].ID {
			sorted = false
			break
		}
	}
	if !sorted {
		txns = append([]Txn(nil), c.Txns...)
		sort.SliceStable(txns, func(i, j int) bool {
			if !txns[i].Date.Equal(txns[j].Date) {
				return txns[i].Date.Before(txns[j].Date)
			}
			return txns[i].ID < txns[j].ID
		})
	}

	// Determine the split floor from the fastest plausible cadence (monthly).
	splitFloor := CadenceMonthly.evidenceFloor()
	if opts.MinOccurrences > 0 {
		splitFloor = opts.MinOccurrences
	}

	var groups [][]Txn
	if parts := splitAmounts(txns, splitFloor); parts != nil {
		for _, idx := range parts {
			g := make([]Txn, len(idx))
			for i, k := range idx {
				g[i] = txns[k]
			}
			groups = append(groups, g)
		}
	} else {
		groups = [][]Txn{txns}
	}

	var out []Candidate
	for _, g := range groups {
		if cand, ok := referenceCandidate(c, g, now, opts); ok {
			out = append(out, cand)
		}
	}
	return out
}

func referenceCandidate(c SignatureCluster, g []Txn, now time.Time, opts Options) (Candidate, bool) {
	ev, ok := referenceEvidence(g, now, opts)
	if !ok {
		return Candidate{}, false
	}
	rh := detectRhythm(datesOf(g))
	cost := analyzeCost(amountsOf(g), datesOf(g))
	floor := effectiveFloor(rh.cadence, opts)
	conf, tier := scoreConfidence(rh, cost, len(g), floor, ev.LastSeen, now)

	return Candidate{
		Signature:  c.Canonical,
		Payee:      representativePayee(g),
		Direction:  c.Direction,
		AccountID:  c.AccountID,
		IsIncome:   c.Direction == In,
		Confidence: conf,
		Tier:       tier,
		Evidence:   ev,
	}, true
}

func referenceEvidence(g []Txn, now time.Time, opts Options) (Evidence, bool) {
	if len(g) < 2 {
		return Evidence{}, false
	}
	dates := datesOf(g)
	rh := detectRhythm(dates)
	if rh.cadence == CadenceUnknown || rh.fit < minRhythmFit {
		return Evidence{}, false
	}
	if len(g) < effectiveFloor(rh.cadence, opts) {
		return Evidence{}, false
	}
	cost := analyzeCost(amountsOf(g), dates)
	if !cost.coherent {
		return Evidence{}, false
	}

	first, last := dates[0], dates[0]
	for _, d := range dates {
		if d.Before(first) {
			first = d
		}
		if d.After(last) {
			last = d
		}
	}
	cur := ""
	if len(g) > 0 {
		cur = g[0].Currency
	}
	return Evidence{
		Count:        len(g),
		Cadence:      rh.cadence,
		MonthDays:    rh.monthDays,
		AnchorDay:    rh.anchorDay,
		WindowSpread: rh.spread,
		PostsBy:      rh.postsBy,
		Amount:       cost.model,
		FirstSeen:    dayOf(first),
		LastSeen:     dayOf(last),
		TxnIDs:       txnIDs(g),
		Currency:     cur,
	}, true
}

func referenceMatch(c SignatureCluster, ev Evidence, hasEv bool, existing []Commitment) (string, bool) {
	cCore := referenceCore(c.Canonical)
	for _, e := range existing {
		if e.Direction != c.Direction {
			continue
		}
		if e.AccountID != "" && c.AccountID != "" && e.AccountID != c.AccountID {
			continue
		}
		// (1) signatures this commitment has actually been paying.
		matched := false
		for _, s := range e.Signatures {
			if referenceCoreMatches(referenceCore(s), cCore) {
				matched = true
				break
			}
		}
		// (2) the display name.
		if !matched && referenceCoreMatches(referenceCore(Signature(e.Payee)), cCore) {
			matched = true
		}
		// (3) the amount+cadence fingerprint, only on a shared account.
		if !matched && hasEv && e.AccountID != "" && e.AccountID == c.AccountID && e.matchesFingerprint(ev) {
			matched = true
		}
		if matched {
			return e.ID, true
		}
	}
	return "", false
}

func referenceCore(sig string) string {
	toks := strings.Fields(sig)
	kept := make([]string, 0, len(toks))
	for _, t := range toks {
		if t == "#" {
			continue
		}
		kept = append(kept, t)
	}
	return strings.Join(kept, " ")
}

func referenceCoreMatches(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	if len(a) < minFuzzySignatureLen || len(b) < minFuzzySignatureLen {
		return false
	}
	return tokenSetSimilarity(a, b) >= fuzzyJoinThreshold
}

// madeUp returns a household of ten years: bills in every rhythm with drifting days, prices that rise,
// two subscriptions at one shop, names with reference numbers and small spelling changes, paychecks,
// everyday spending, payments of the same day and some for a later day.
func madeUp(random *rand.Rand, count int, now time.Time) ([]Txn, []Commitment, Pins) {
	shops := []string{"SPOTIFY", "NETFLIX SUBSCRIPTION", "UBER", "UBER EATS", "CITY WATER UTILITY", "GYM DOWNTOWN", "FITNESS CLUB",
		"CLOUD HOSTING PLAN", "CAF\u00c9 ABONNEMENT MENSUEL", "GROCERY MARKET", "SALARY ACME CORP", "MERIDIAN DATA", "", "  ", "INSURANCE CO", "BKRSTN"}
	gaps := []int{7, 14, 15, 28, 30, 30, 30, 91, 182, 365}
	accounts := []string{"chk", "card", "sav", ""}
	var out []Txn
	for len(out) < count {
		shop, gap, account := shops[random.IntN(len(shops))], gaps[random.IntN(len(gaps))], accounts[random.IntN(len(accounts))]
		if random.IntN(2) == 0 {
			shop = strings.TrimSpace(fmt.Sprintf("%s %d", shop, 1+random.IntN(8)))
		}
		amount, direction := int64(500+random.IntN(90000)), Direction(random.IntN(5)/4)
		habit, second, rises := random.IntN(4) == 0, random.IntN(6) == 0, random.IntN(5) == 0
		day := now.AddDate(0, 0, -random.IntN(3650))
		for n := 0; n < 3+random.IntN(40) && !day.After(now.AddDate(0, 1, 0)); n++ {
			payee, paid := shop, amount
			switch random.IntN(8) {
			case 0:
				payee += fmt.Sprintf(" X%dK%d", random.IntN(9), random.IntN(999))
			case 1:
				payee = strings.Replace(payee, "TIO", "TOI", 1)
			}
			if habit {
				paid = int64(100 + random.IntN(20000))
			} else if rises && n > 8 {
				paid += amount / 5
			}
			out = append(out, Txn{ID: fmt.Sprintf("t%05d", random.IntN(100000)), Date: day, Payee: payee, AmountMinor: paid, AccountID: account, Direction: direction, Currency: "USD"})
			if second {
				out = append(out, Txn{ID: fmt.Sprintf("s%05d", len(out)), Date: day.AddDate(0, 0, 3), Payee: payee, AmountMinor: amount * 4, AccountID: account, Direction: direction, Currency: "USD"})
			}
			day = day.AddDate(0, 0, gap+random.IntN(3)-1)
		}
	}
	random.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	existing := []Commitment{
		{ID: "mortgage", Payee: "Mortgage payment", AccountID: "chk", Direction: Out, Signatures: []string{"MERIDIAN DATA", "MERIDIAN DATA #"}},
		{ID: "music", Payee: "Spotify", Direction: Out, AmountMinor: 1099, Cadence: CadenceMonthly},
		{ID: "video", Payee: "Netflix Subscripton 2", AccountID: "card", Direction: Out},
		{ID: "pay", Payee: "", AccountID: "chk", Direction: In, AmountMinor: 45000, Cadence: CadenceBiweekly},
		{ID: "alike", Payee: "?", AccountID: "card", Direction: Out, AmountMinor: 40000, Cadence: CadenceMonthly},
	}
	pins := Pins{Suppressed: map[string]bool{"INSURANCE CO": true}, NeverMerge: [][2]string{{"NETFLIX SUBSCRIPTION", "NETFLIX SUBSCRIPTOIN"}, {"UBER", "UBER"}},
		ForceMerge: [][2]string{{"FITNESS CLUB", "GYM DOWNTOWN"}, {"UBER EATS", ""}}}
	return out, existing, pins
}

// TestDiscoverParityWithReference proves that the search finds the same in the same order as before.
func TestDiscoverParityWithReference(t *testing.T) {
	now := time.Date(2026, 9, 1, 21, 30, 0, 0, time.FixedZone("west", -5*3600))
	candidates, cycles := 0, 0
	for seed := range uint64(25) {
		random := rand.New(rand.NewPCG(seed, 319))
		txns, existing, pins := madeUp(random, 600, now)
		if seed%3 == 0 {
			pins = Pins{}
		}
		for _, opts := range []Options{{Now: now}, {}, {Now: now, MinOccurrences: 2 + int(seed%4)}} {
			before := slices.Clone(txns)
			got, want := Discover(txns, existing, pins, opts), referenceDiscover(txns, existing, pins, opts)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("seed %d, %+v: found\n%+v, want\n%+v", seed, opts, got, want)
			}
			if !reflect.DeepEqual(txns, before) {
				t.Fatalf("seed %d: the search changed its input", seed)
			}
			candidates, cycles = candidates+len(got.Candidates), cycles+len(got.CycleMatches)
		}
	}
	if candidates < 100 || cycles < 100 {
		t.Fatalf("the households had only %d candidates and %d matches to compare", candidates, cycles)
	}
}

func BenchmarkDiscover3000(b *testing.B) {
	now := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	txns, existing, _ := madeUp(rand.New(rand.NewPCG(3, 319)), 3000, now)
	for name, discover := range map[string]func([]Txn, []Commitment, Pins, Options) Result{"now": Discover, "before": referenceDiscover} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				discover(txns, existing, Pins{}, Options{Now: now})
			}
		})
	}
}
