/-
SPDX-License-Identifier: MIT

Cumulative cycle-based set-aside spans for irregular bills (quarterly, twice-a-year, yearly):
period additivity (telescoping), exact whole-cycle conservation, sign symmetry, non-negativity,
and overflow-safe cycle-boundary reduction.
Go: internal/smoothing (SetAside, combineCycles, saved).
-/
import CashFlux.Rounding

namespace CashFlux.Smoothing

/-! ### Cumulative cycle-based set-aside spans (`smoothing.SetAside`) -/

/-- Cumulative amount set aside at `(cycle, step)` out of `steps` equal steps within a cycle,
using half-away-from-zero rounding (`CashFlux.round`). Mirrors `saved` in `internal/smoothing`. -/
def savedAt (amount cycle step : Int) (steps : Nat) : Int :=
  amount * cycle + round (amount * step) steps

/-- Amount set aside across a half-open span from `(fromCycle, fromStep, fromSteps)` to
`(toCycle, toStep, toSteps)`. Mirrors `smoothing.SetAside`. -/
def spanSetAside (amount : Int) (fromCycle fromStep : Int) (fromSteps : Nat)
    (toCycle toStep : Int) (toSteps : Nat) : Int :=
  savedAt amount toCycle toStep toSteps - savedAt amount fromCycle fromStep fromSteps

/-- Overflow-safe cycle-boundary combination used in `smoothing.SetAside`: when `cycles > 0`
and `after - before` opposes the sign of `amount`, borrowing one whole cycle into
`(amount - before) + after` prevents `cycles * amount` from overflowing `int64` when the
combined result fits. -/
def combineCycles (amount cycles before after : Int) : Int :=
  if 0 < cycles ∧ ((0 < amount ∧ after < before) ∨ (amount < 0 ∧ before < after)) then
    (cycles - 1) * amount + ((amount - before) + after)
  else
    cycles * amount + (after - before)

/-- **Exact algebraic equivalence of `combineCycles`.** The overflow-safe cycle-boundary
reduction always equals `cycles * amount + (after - before)`. -/
theorem combineCycles_eq (amount cycles before after : Int) :
    combineCycles amount cycles before after = cycles * amount + (after - before) := by
  unfold combineCycles
  split
  · rw [Int.sub_mul, Int.one_mul]; omega
  · rfl

/-- `combineCycles` on `saved` endpoints computes `spanSetAside` exactly. -/
theorem combineCycles_eq_spanSetAside (amount : Int)
    (fromCycle fromStep : Int) (fromSteps : Nat)
    (toCycle toStep : Int) (toSteps : Nat) :
    combineCycles amount (toCycle - fromCycle)
        (round (amount * fromStep) fromSteps)
        (round (amount * toStep) toSteps) =
      spanSetAside amount fromCycle fromStep fromSteps toCycle toStep toSteps := by
  rw [combineCycles_eq]
  unfold spanSetAside savedAt
  rw [Int.sub_mul, Int.mul_comm toCycle amount, Int.mul_comm fromCycle amount]
  omega

/-- **Exact period additivity (telescoping).** Splitting a span at any intermediate point loses
and creates zero minor units. -/
theorem spanSetAside_telescopes (amount : Int)
    (c1 s1 : Int) (d1 : Nat) (c2 s2 : Int) (d2 : Nat) (c3 s3 : Int) (d3 : Nat) :
    spanSetAside amount c1 s1 d1 c2 s2 d2 + spanSetAside amount c2 s2 d2 c3 s3 d3 =
      spanSetAside amount c1 s1 d1 c3 s3 d3 := by
  unfold spanSetAside
  omega

/-- **Exact multi-cycle conservation.** Spanning `k` whole cycles from any starting day sets
aside `amount * k` to the exact minor unit (holds for quarterly 3-month, twice-a-year 6-month,
and yearly 12-month cadences alike). -/
theorem spanSetAside_whole_cycles (amount c s : Int) (d : Nat) (k : Int) :
    spanSetAside amount c s d (c + k) s d = amount * k := by
  unfold spanSetAside savedAt
  have hdist : amount * (c + k) = amount * c + amount * k := by
    rw [Int.mul_comm, Int.add_mul, Int.mul_comm c amount, Int.mul_comm k amount]
  omega

/-- **Sign symmetry.** Negating the bill negates the span set-aside identically. -/
theorem spanSetAside_neg (amount : Int)
    (c1 s1 : Int) (d1 : Nat) (c2 s2 : Int) (d2 : Nat) :
    spanSetAside (-amount) c1 s1 d1 c2 s2 d2 = -spanSetAside amount c1 s1 d1 c2 s2 d2 := by
  unfold spanSetAside savedAt
  rw [Int.neg_mul, Int.neg_mul, Int.neg_mul, Int.neg_mul, round_neg, round_neg]
  omega

/-- Any position `0 ≤ step ≤ steps` within a cycle rounds to between `0` and `amount`
(for `0 ≤ amount`). -/
theorem round_step_bounds (amount step : Int) (steps : Nat)
    (ha : 0 ≤ amount) (hd : 0 < steps) (hs0 : 0 ≤ step) (hs1 : step ≤ (steps : Int)) :
    0 ≤ round (amount * step) steps ∧ round (amount * step) steps ≤ amount := by
  have hlo : round (0 * (steps : Int)) steps ≤ round (amount * step) steps :=
    round_mono steps (by rw [Int.zero_mul]; exact Int.mul_nonneg ha hs0)
  rw [round_exact 0 steps hd] at hlo
  have hhi : round (amount * step) steps ≤ round (amount * (steps : Int)) steps :=
    round_mono steps (Int.mul_le_mul_of_nonneg_left hs1 ha)
  rw [round_exact amount steps hd] at hhi
  exact ⟨hlo, hhi⟩

/-- **Non-negativity of `spanSetAside` across cycles.** For a non-negative bill, advancing at
least one cycle never yields a negative set-aside. -/
theorem spanSetAside_nonneg_cross_cycle (amount c1 s1 c2 s2 : Int) (d1 d2 : Nat)
    (ha : 0 ≤ amount) (hd1 : 0 < d1) (hd2 : 0 < d2)
    (h10 : 0 ≤ s1) (h11 : s1 ≤ (d1 : Int))
    (h20 : 0 ≤ s2) (h21 : s2 ≤ (d2 : Int))
    (hc : c1 < c2) :
    0 ≤ spanSetAside amount c1 s1 d1 c2 s2 d2 := by
  obtain ⟨_, hb1⟩ := round_step_bounds amount s1 d1 ha hd1 h10 h11
  obtain ⟨hb2, _⟩ := round_step_bounds amount s2 d2 ha hd2 h20 h21
  unfold spanSetAside savedAt
  have hgap : amount * (c1 + 1) ≤ amount * c2 :=
    Int.mul_le_mul_of_nonneg_left (by omega : c1 + 1 ≤ c2) ha
  have hstep : amount * (c1 + 1) = amount * c1 + amount := by
    rw [Int.mul_comm, Int.add_mul, Int.one_mul, Int.mul_comm]
  omega

/-- **Non-negativity of `spanSetAside` within a cycle.** For a non-negative bill and same step
grid (`d1 = d2`), advancing from `s1 ≤ s2` never yields a negative set-aside. -/
theorem spanSetAside_nonneg_same_cycle (amount c s1 s2 : Int) (d : Nat)
    (ha : 0 ≤ amount) (hs : s1 ≤ s2) :
    0 ≤ spanSetAside amount c s1 d c s2 d := by
  unfold spanSetAside savedAt
  have hmono : round (amount * s1) d ≤ round (amount * s2) d :=
    round_mono d (Int.mul_le_mul_of_nonneg_left hs ha)
  omega

end CashFlux.Smoothing
