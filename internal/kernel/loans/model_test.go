// SPDX-License-Identifier: MIT

package loans_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/monstercameron/CashFlux/internal/domain"
	"github.com/monstercameron/CashFlux/internal/kernel"
	"github.com/monstercameron/CashFlux/internal/kernel/kerneltest"
	"github.com/monstercameron/CashFlux/internal/kernel/loans"
	"github.com/monstercameron/CashFlux/internal/money"
)

// loanModel mirrors formal/loans/LoanInterest.tla alongside the real loans reaction.
type loanModel struct {
	f         *kerneltest.Fixture
	api       loans.API
	opening   int64
	rateOf    map[int]float64 // month -> APR percent
	start     float64         // the rate before the first month
	at        map[string]int
	paidAmt   map[string]int64
	booked    map[int]bool
	corrected map[int]int64 // month -> person-chosen interest magnitude (>0)
	charged   map[int]int64 // month -> lender charge magnitude (>0)
	counted   map[string]bool
	payments  []string
	months    []int
	chargeSeq int
}

func newLoanModel(t *testing.T) *loanModel {
	t.Helper()
	loan := carLoan()
	f := household(t, loan)
	f.Clock.Set(time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC))
	// Seed s1 before reactions (as Saved in LoanInterest.tla).
	kerneltest.Seed(t, f, kernel.Transactions, pays("s1", "car", on(time.Month(4), 5), 620_00)...)
	return &loanModel{
		f:         f,
		api:       loans.New(f.Kernel),
		opening:   16200_00,
		rateOf:    map[int]float64{4: 7.4, 5: 7.4, 6: 7.4},
		start:     7.4,
		at:        map[string]int{"s1": 4, "n1": 0, "n2": 0, "n3": 0},
		paidAmt:   map[string]int64{"s1": 620_00, "n1": 620_00, "n2": 620_00, "n3": 620_00},
		booked:    map[int]bool{},
		corrected: map[int]int64{},
		charged:   map[int]int64{},
		counted:   map[string]bool{},
		payments:  []string{"s1", "n1", "n2", "n3"},
		months:    []int{4, 5, 6},
	}
}

func (m *loanModel) others(p string, month int) bool {
	for _, q := range m.payments {
		if q != p && m.at[q] == month {
			return true
		}
	}
	return false
}

func (m *loanModel) inMonth(month int) (count int, total int64) {
	for _, p := range m.payments {
		if m.at[p] == month {
			count++
			total += m.paidAmt[p]
		}
	}
	return count, total
}

// gap are the months that a payment in a month is charged for: its own, and those before it without one that the lender
// did not charge.
func (m *loanModel) gap(month int) []int {
	last := 0
	for _, k := range m.months {
		if k < month {
			if c, _ := m.inMonth(k); c > 0 && k > last {
				last = k
			}
		}
	}
	if last == 0 {
		return []int{month}
	}
	var out []int
	for k := last + 1; k <= month; k++ {
		if k == month || m.charged[k] == 0 {
			out = append(out, k)
		}
	}
	return out
}

// tenths are the yearly rates of those months together, in tenths of a percent.
func (m *loanModel) tenths(month int) int64 {
	out := int64(0)
	for _, k := range m.gap(month) {
		out += int64(m.rateOf[k]*10 + 0.5)
	}
	return out
}

// cost is what a payment in a month is charged on what is owed, worked out without the code under test.
func (m *loanModel) cost(owed int64, month int) int64 {
	return (2*owed*m.tenths(month) + 12_000) / 24_000
}

// trueAmounts computes TrueAmounts from LoanInterest.tla, preserving person-corrected months and feeding their amounts into later months.
func (m *loanModel) trueAmounts(t *testing.T) map[int]int64 {
	t.Helper()
	out := map[int]int64{}
	owed := m.opening
	for _, month := range m.months {
		var cost int64
		if charge, ok := m.charged[month]; ok {
			cost += charge
		}
		if m.booked[month] {
			if corr, ok := m.corrected[month]; ok {
				out[month] = corr
				cost += corr
			} else if _, hasCharge := m.charged[month]; !hasCharge {
				amt := m.cost(owed, month)
				out[month] = amt
				cost += amt
			}
		}
		_, paid := m.inMonth(month)
		owed = owed - paid + cost
	}
	return out
}

// free books what Free in the specification does after a change: the payments from a month on that were charged nothing
// before it, and are charged something now. It returns those that were charged nothing, and book does the rest.
func (m *loanModel) free(from int) (book func()) {
	var had []int
	for _, month := range m.months {
		if count, _ := m.inMonth(month); count > 0 && month >= from && !m.booked[month] && m.tenths(month) == 0 && m.charged[month] == 0 {
			had = append(had, month)
		}
	}
	return func() {
		for _, month := range had {
			if count, _ := m.inMonth(month); count > 0 && m.tenths(month) > 0 {
				m.booked[month] = true
			}
		}
	}
}

func (m *loanModel) shareID(month int) string {
	return fmt.Sprintf("loan-interest-car-2026-%02d", month)
}

func (m *loanModel) check(t *testing.T, step string) {
	t.Helper()
	wantAmt := m.trueAmounts(t)
	got := extras(t, m.f, "car")

	// Check every invariant of LoanInterest.tla against the real ledger.
	for _, month := range m.months {
		id := m.shareID(month)
		val, hasEntry := got[id]
		count, _ := m.inMonth(month)
		_, isCharged := m.charged[month]
		corrAmt, isCorrected := m.corrected[month]

		// OnlyWithAPayment
		if hasEntry && !isCorrected && count == 0 {
			t.Fatalf("%s: month %d has interest %d with no payment", step, month, val)
		}
		// NeverBesideTheCharge
		if hasEntry && !isCorrected && isCharged {
			t.Fatalf("%s: month %d has both interest %d and lender charge", step, month, val)
		}
		// SavedStayAsTheyAre / NothingLost / OncePerMonth
		if hasEntry != m.booked[month] {
			t.Fatalf("%s: month %d booked=%v (val=%d), model wants %v (got=%v)", step, month, hasEntry, val, m.booked[month], got)
		}
		// CorrectedStays
		if m.booked[month] && isCorrected && val != -corrAmt {
			t.Fatalf("%s: month %d corrected interest=%d, want %d", step, month, val, -corrAmt)
		}
		// AmountsMatchBalance
		if m.booked[month] && val != -wantAmt[month] {
			t.Fatalf("%s: month %d interest=%d, want %d (at=%v, charged=%v, corrected=%v, rateOf=%v)", step, month, val, -wantAmt[month], m.at, m.charged, m.corrected, m.rateOf)
		}
	}
}

// TestLoanInterestFollowsTheSpecification walks random sequences of Pay, Remove, Move, Charge,
// Import, EditAmount and SetRate from formal/loans/LoanInterest.tla against the real kernel and
// verifies every invariant (including exact recalculated amounts) after every single step.
func TestLoanInterestFollowsTheSpecification(t *testing.T) {
	r := rand.New(rand.NewPCG(561, 2026))
	seen := map[string]int{}
	rates := []float64{7.4, 6.0, 9.5, 0}
	payAmounts := []int64{400_00, 620_00, 1200_00}

	for home := range 800 {
		quiet := home%2 == 0 // the lender charges nothing, so the rate can go on changing
		m := newLoanModel(t)
		m.check(t, "init")
		for range 40 {
			switch r.IntN(12) {
			case 0: // Pay(p, month)
				p := m.payments[r.IntN(len(m.payments))]
				if m.at[p] != 0 {
					continue
				}
				month := m.months[r.IntN(len(m.months))]
				amt := payAmounts[r.IntN(len(payAmounts))]
				m.paidAmt[p] = amt
				book := m.free(month + 1)
				change(t, m.f, pays(p, "car", on(time.Month(month), 5), amt))
				if !m.booked[month] && !m.others(p, month) && m.charged[month] == 0 && m.tenths(month) > 0 {
					m.booked[month] = true
				}
				m.at[p] = month
				m.counted[p] = true
				book()
				seen["pay"]++
				m.check(t, fmt.Sprintf("pay(%s, m%d, %d)", p, month, amt))

			case 1: // Remove(p)
				p := m.payments[r.IntN(len(m.payments))]
				if m.at[p] == 0 {
					continue
				}
				from := m.at[p]
				book := m.free(from + 1)
				change(t, m.f, nil, p, p+"-out")
				if _, isCorr := m.corrected[from]; !isCorr && !m.others(p, from) {
					delete(m.booked, from)
				}
				m.at[p] = 0
				before := len(m.booked)
				if book(); len(m.booked) > before {
					seen["removeFree"]++
				}
				seen["remove"]++
				m.check(t, fmt.Sprintf("remove(%s from m%d)", p, from))

			case 2: // Move(p, month)
				p := m.payments[r.IntN(len(m.payments))]
				from := m.at[p]
				if from == 0 {
					continue
				}
				to := m.months[r.IntN(len(m.months))]
				if to == from {
					continue
				}
				free := !m.booked[from] && m.tenths(from) == 0
				had := m.booked[from] || free
				book := m.free(min(from, to))
				change(t, m.f, pays(p, "car", on(time.Month(to), 5), m.paidAmt[p]))
				if _, isCorr := m.corrected[from]; !isCorr && !m.others(p, from) {
					delete(m.booked, from)
				}
				m.at[p] = to
				if had && !m.booked[to] && !m.others(p, to) && m.charged[to] == 0 && m.tenths(to) > 0 {
					m.booked[to] = true
					if free {
						seen["moveFree"]++
					}
				}
				if had {
					m.counted[p] = true
				}
				book()
				seen["move"]++
				m.check(t, fmt.Sprintf("move(%s m%d->m%d)", p, from, to))

			case 3: // Charge(month)
				month := m.months[r.IntN(len(m.months))]
				if quiet || m.charged[month] != 0 {
					continue
				}
				if _, isCorr := m.corrected[month]; isCorr {
					continue
				}
				// Pick a realistic lender charge within half-to-double of the month's estimate across all rates.
				est := m.trueAmounts(t)[month]
				if est == 0 {
					// Estimate what the month would cost if booked so Charged matches if a payment arrives.
					owed := m.opening
					for _, k := range m.months {
						if k >= month {
							break
						}
						var cost int64
						if ch, ok := m.charged[k]; ok {
							cost = ch
						} else if m.booked[k] {
							cost = m.trueAmounts(t)[k]
						}
						_, paid := m.inMonth(k)
						owed = owed - paid + cost
					}
					est = m.cost(owed, month)
				}
				// Choose a charge distinct from est that stays inside repay.Book.Charged's [est/2, 2*est]
				// window whether an earlier month's payment is later added or removed (gap 1 <-> 2).
				var chargeAmt int64
				if len(m.gap(month)) == 1 {
					chargeAmt = est + est/4
				} else {
					chargeAmt = est - est/4
				}
				if chargeAmt <= 0 || chargeAmt == est {
					continue
				}
				m.chargeSeq++
				cid := fmt.Sprintf("bank-%d", m.chargeSeq)
				change(t, m.f, []domain.Transaction{{
					ID: cid, AccountID: "car", Date: on(time.Month(month), 28),
					Desc: "Interest charged", Amount: usd(-chargeAmt),
				}})
				m.charged[month] = chargeAmt
				delete(m.booked, month)
				seen["charge"]++
				m.check(t, fmt.Sprintf("charge(m%d, %d)", month, chargeAmt))

			case 4: // Import(ps, month, withCharge)
				var free []string
				for _, p := range m.payments {
					if m.at[p] == 0 {
						free = append(free, p)
					}
				}
				if len(free) == 0 {
					continue
				}
				n := 1 + r.IntN(len(free))
				chosen := free[:n]
				month := m.months[r.IntN(len(m.months))]
				withCharge := !quiet && r.IntN(3) == 0 && m.charged[month] == 0 && m.rateOf[month] > 0
				hadOthers, _ := m.inMonth(month)
				var rows []domain.Transaction
				for _, p := range chosen {
					amt := payAmounts[r.IntN(len(payAmounts))]
					m.paidAmt[p] = amt
					rows = append(rows, pays(p, "car", on(time.Month(month), 5), amt)...)
				}
				var chargeAmt int64
				if withCharge {
					owed := m.opening
					cur := m.trueAmounts(t)
					for _, k := range m.months {
						if k >= month {
							break
						}
						cost := cur[k]
						if ch, ok := m.charged[k]; ok {
							cost = ch
						}
						_, paid := m.inMonth(k)
						owed = owed - paid + cost
					}
					est := m.cost(owed, month)
					if len(m.gap(month)) == 1 {
						chargeAmt = est + est/4
					} else {
						chargeAmt = est - est/4
					}
					m.chargeSeq++
					rows = append(rows, domain.Transaction{
						ID: fmt.Sprintf("bank-%d", m.chargeSeq), AccountID: "car",
						Date: on(time.Month(month), 28), Desc: "Interest charged", Amount: usd(-chargeAmt),
					})
				}
				book := m.free(month + 1)
				change(t, m.f, rows)
				for _, p := range chosen {
					m.at[p] = month
					m.counted[p] = true
				}
				if withCharge {
					m.charged[month] = chargeAmt
					if _, isCorr := m.corrected[month]; !isCorr {
						delete(m.booked, month)
					}
				} else if !m.booked[month] && hadOthers == 0 && m.charged[month] == 0 && m.tenths(month) > 0 {
					m.booked[month] = true
				}
				book()
				seen["import"]++
				m.check(t, fmt.Sprintf("import(%v, m%d, charge=%v)", chosen, month, withCharge))

			case 5: // EditAmount(p, newAmt)
				p := m.payments[r.IntN(len(m.payments))]
				if m.at[p] == 0 {
					continue
				}
				amt := payAmounts[r.IntN(len(payAmounts))]
				if amt == m.paidAmt[p] {
					continue
				}
				m.paidAmt[p] = amt
				change(t, m.f, pays(p, "car", on(time.Month(m.at[p]), 5), amt))
				seen["edit"]++
				m.check(t, fmt.Sprintf("edit(%s, m%d, %d)", p, m.at[p], amt))

			case 6: // FixRate(r) — "the old rate was wrong"
				if len(m.charged) > 0 {
					continue
				}
				next := rates[r.IntN(len(rates))]
				if next == m.rateOf[6] {
					continue
				}
				form, err := m.api.Form(t.Context(), "car")
				if err != nil {
					t.Fatal(err)
				}
				parsed, err := money.Percent(next)
				if err != nil {
					t.Fatal(err)
				}
				form.Edit.Rate = &parsed
				if form.HasBookedInterest {
					form.Edit.RateKind = loans.RateWasWrong
				}
				if _, err := m.api.SetTerms(t.Context(), form.Edit); err != nil {
					t.Fatal(err)
				}
				book := func() {}
				if len(m.booked) > 0 || next == m.start {
					book = m.free(0)
				}
				m.start = next
				for _, month := range m.months {
					m.rateOf[month] = next
				}
				book()
				seen["fixRate"]++
				m.check(t, fmt.Sprintf("fixRate(%.1f)", next))

			case 11: // ChangeRate(r, from) — "the rate changed on a day"
				if len(m.charged) > 0 {
					continue
				}
				next := rates[r.IntN(len(rates))]
				if next == m.rateOf[6] {
					continue
				}
				fromMonth := m.months[r.IntN(len(m.months))]
				before := extras(t, m.f, "car")
				book := m.free(fromMonth)
				form, err := m.api.Form(t.Context(), "car")
				if err != nil {
					t.Fatal(err)
				}
				parsed, err := money.Percent(next)
				if err != nil {
					t.Fatal(err)
				}
				form.Edit.Rate = &parsed
				form.Edit.RateKind = loans.RateChanged
				form.Edit.RateFrom = on(time.Month(fromMonth), 1)
				if _, err := m.api.SetTerms(t.Context(), form.Edit); err != nil {
					t.Fatal(err)
				}
				// HistoryStays: months before fromMonth must keep their exact booked interest.
				after := extras(t, m.f, "car")
				for _, month := range m.months {
					if month < fromMonth {
						id := m.shareID(month)
						if after[id] != before[id] {
							t.Fatalf("changeRate(%.1f, m%d) rewrote earlier month %d: %d -> %d", next, fromMonth, month, before[id], after[id])
						}
					} else {
						m.rateOf[month] = next
					}
				}
				book()
				seen["changeRate"]++
				m.check(t, fmt.Sprintf("changeRate(%.1f, from m%d)", next, fromMonth))

			case 7: // Correct(month)
				month := m.months[r.IntN(len(m.months))]
				if !m.booked[month] {
					continue
				}
				if _, isCorr := m.corrected[month]; isCorr {
					continue
				}
				id := m.shareID(month)
				var row domain.Transaction
				for _, tx := range kerneltest.All(t, m.f, kernel.Transactions) {
					if tx.ID == id {
						row = tx
						break
					}
				}
				corrAmt := int64(98_00)
				if row.Amount == usd(-corrAmt) {
					corrAmt = 101_35
				}
				row.Amount = usd(-corrAmt)
				change(t, m.f, []domain.Transaction{row})
				m.corrected[month] = corrAmt
				seen["correct"]++
				m.check(t, fmt.Sprintf("correct(m%d, %d)", month, corrAmt))

			case 8: // UseEstimate(month)
				month := m.months[r.IntN(len(m.months))]
				if _, isCorr := m.corrected[month]; !isCorr {
					continue
				}
				if _, err := m.api.UseEstimate(t.Context(), "car", on(time.Month(month), 5)); err != nil {
					t.Fatal(err)
				}
				delete(m.corrected, month)
				if count, _ := m.inMonth(month); count == 0 || m.charged[month] != 0 {
					delete(m.booked, month)
				}
				seen["useEstimate"]++
				m.check(t, fmt.Sprintf("useEstimate(m%d)", month))

			case 9: // DeleteCorrected(month)
				month := m.months[r.IntN(len(m.months))]
				if _, isCorr := m.corrected[month]; !isCorr {
					continue
				}
				change(t, m.f, nil, m.shareID(month))
				delete(m.corrected, month)
				delete(m.booked, month)
				seen["deleteCorrected"]++
				m.check(t, fmt.Sprintf("deleteCorrected(m%d)", month))

			case 10: // No-op payment edit (reviewed / desc)
				p := m.payments[r.IntN(len(m.payments))]
				if m.at[p] == 0 {
					continue
				}
				var row domain.Transaction
				for _, tx := range kerneltest.All(t, m.f, kernel.Transactions) {
					if tx.ID == p {
						row = tx
						break
					}
				}
				row.Reviewed = !row.Reviewed
				row.Desc = "Checked payment"
				change(t, m.f, []domain.Transaction{row})
				seen["noopEdit"]++
				m.check(t, fmt.Sprintf("noopEdit(%s)", p))
			}
		}
	}
	if seen["removeFree"] == 0 {
		t.Error("no payment at a rate of zero had to pay for months before it after another one was removed")
	}
	if seen["moveFree"] == 0 {
		t.Error("no payment moved from a month at a rate of zero to one with another")
	}
	for _, action := range []string{"pay", "remove", "move", "charge", "import", "edit", "fixRate", "changeRate", "correct", "useEstimate", "deleteCorrected", "noopEdit"} {
		if seen[action] < 10 {
			t.Errorf("%q happened %d times, which says little: %v", action, seen[action], seen)
		}
	}
}
