/-
SPDX-License-Identifier: MIT

Recurring price-change proofs for the functions linked into the new app:
1. Cross-period budget raise (`pricecreep.Raise` in internal/pricecreep/accept.go):
   spreads the exact price difference over a year first and rounds once half away from zero.
2. Step price-change detection and exact percent change (`subscriptions.DetectPriceChanges`
   and `percentChange` in internal/subscriptions/price.go): requires a settled old price run
   of at least two consecutive charges before reporting a transition to the latest price.
-/
import CashFlux.Rounding

namespace CashFlux.PriceCreep

/-! ### 1. Cross-period budget raise (`pricecreep.Raise`) -/

/-- Exact per-occurrence price change: `current - previous`. -/
def delta (previous current : Int) : Int := current - previous

/-- Per-budget-period raise when a recurring item moves from `previous` to `current`
at `fromPeriods` occurrences per year against a budget with `toPeriods` periods per year,
rounded once half away from zero. Mirrors `pricecreep.Raise`. -/
def periodRaise (previous current : Int) (fromPeriods toPeriods : Nat) : Int :=
  CashFlux.round (delta previous current * (fromPeriods : Int)) toPeriods

/-- **Same-cadence raise preserves exact delta.** When recurring cadence and budget
period occur equally often per year, `periodRaise` equals `current - previous` with zero drift. -/
theorem periodRaise_same_period (previous current : Int) (periods : Nat) (hp : 0 < periods) :
    periodRaise previous current periods periods = current - previous :=
  CashFlux.round_exact (current - previous) periods hp

/-- **Yearly budget raise equals exact annual impact.** Converting to a yearly budget
(`toPeriods = 1`) recovers `(current - previous) * fromPeriods` with zero rounding drift. -/
theorem periodRaise_yearly (previous current : Int) (fromPeriods : Nat) :
    periodRaise previous current fromPeriods 1 = (current - previous) * (fromPeriods : Int) := by
  unfold periodRaise delta
  have h := CashFlux.round_exact ((current - previous) * (fromPeriods : Int)) 1 (by omega)
  have h1 : ((current - previous) * (fromPeriods : Int)) * ((1 : Nat) : Int) =
      (current - previous) * (fromPeriods : Int) := Int.mul_one _
  rw [h1] at h
  exact h

/-- **An unchanged price requires zero budget raise.** -/
theorem periodRaise_zero_delta (price : Int) (fromPeriods toPeriods : Nat) (ht : 0 < toPeriods) :
    periodRaise price price fromPeriods toPeriods = 0 := by
  unfold periodRaise delta
  have hp0 : price - price = 0 := by omega
  have hz := CashFlux.round_exact 0 toPeriods ht
  rw [Int.zero_mul] at hz
  rw [hp0, Int.zero_mul]
  exact hz

/-- **Monotonicity in current price.** A higher new price never lowers the budget raise. -/
theorem periodRaise_mono_current (previous : Int) {c1 c2 : Int} (h : c1 ≤ c2)
    (fromPeriods toPeriods : Nat) :
    periodRaise previous c1 fromPeriods toPeriods ≤ periodRaise previous c2 fromPeriods toPeriods := by
  unfold periodRaise delta
  exact CashFlux.round_mono toPeriods (Int.mul_le_mul_of_nonneg_right (by omega) (by omega))

/-- **Sign symmetry.** Reversing old and new price negates the raise identically. -/
theorem periodRaise_swap (previous current : Int) (fromPeriods toPeriods : Nat) :
    periodRaise current previous fromPeriods toPeriods =
      -periodRaise previous current fromPeriods toPeriods := by
  unfold periodRaise delta
  have h : (previous - current) * (fromPeriods : Int) = -((current - previous) * (fromPeriods : Int)) := by
    rw [← Int.neg_mul]; congr 1; omega
  rw [h]
  exact CashFlux.round_neg _ toPeriods

/-- **Rounding accuracy.** `toPeriods` budget raises stay within half a minor unit per period
of the exact annual price difference. -/
theorem periodRaise_accurate (previous current : Int) (fromPeriods toPeriods : Nat) (ht : 0 < toPeriods) :
    let d := (current - previous) * (fromPeriods : Int)
    2 * (periodRaise previous current fromPeriods toPeriods * (toPeriods : Int) - d) ≤ (toPeriods : Int) ∧
    -(toPeriods : Int) ≤ 2 * (periodRaise previous current fromPeriods toPeriods * (toPeriods : Int) - d) :=
  CashFlux.round_accurate ((current - previous) * (fromPeriods : Int)) toPeriods ht

/-! ### 2. Step price-change detection (`subscriptions.DetectPriceChanges`, `percentChange`) -/

/-- Result of step detection on a date-ordered list of positive charge amounts. -/
structure StepOut where
  oldAmt : Int
  newAmt : Int
  delta : Int
  pct : Int
  oldRun : Nat
  newRun : Nat
  deriving DecidableEq, Repr

/-- Exact rounded percentage change `round((cur - old) * 100 / old)` half away from zero,
or `0` when `old ≤ 0`. Mirrors `subscriptions.percentChange`. -/
def stepPercent (old cur : Int) : Int :=
  if old ≤ 0 then 0 else CashFlux.round ((cur - old) * 100) old.toNat

/-- Count how many leading elements of `xs` equal `v`. -/
def countLeading (v : Int) : List Int → Nat
  | [] => 0
  | x :: rest => if x = v then 1 + countLeading v rest else 0

/-- Mirrors the step-detection core of `subscriptions.DetectPriceChanges`:
takes chronological charges (at least `minCount`, floored at 3), scans backward from the
latest charge to measure `newRun` and the immediately preceding run `oldRun`, and reports a
change iff `oldRun ≥ 2` (settled prior price). -/
def detectStep (charges : List Int) (minCount : Nat) : Option StepOut :=
  let need := max minCount 3
  if charges.length < need then none
  else
    match charges.reverse with
    | [] => none
    | newAmt :: rest =>
      let newRun := 1 + countLeading newAmt rest
      let beforeNew := rest.drop (newRun - 1)
      match beforeNew with
      | [] => none
      | oldAmt :: older =>
        let oldRun := 1 + countLeading oldAmt older
        if oldRun < 2 then none
        else
          let d := newAmt - oldAmt
          some ⟨oldAmt, newAmt, d, stepPercent oldAmt newAmt, oldRun, newRun⟩

private theorem countLeading_replicate (v : Int) (n : Nat) :
    countLeading v (List.replicate n v) = n := by
  induction n with
  | zero => rfl
  | succ k ih => simp [List.replicate_succ, countLeading, ih]; omega

/-- **A constant price series never reports a price change.** -/
theorem detectStep_constant_none (v : Int) (n minCount : Nat) :
    detectStep (List.replicate n v) minCount = none := by
  unfold detectStep
  by_cases hlt : (List.replicate n v).length < max minCount 3
  · rw [ite_eq_left hlt]
  · rw [ite_eq_right hlt, List.reverse_replicate]
    cases n with
    | zero => rfl
    | succ k =>
      simp only [List.replicate_succ, countLeading_replicate]
      have hdrop : (List.replicate k v).drop (1 + k - 1) = [] := by
        rw [show 1 + k - 1 = k by omega]
        exact List.drop_eq_nil_of_le (by simp)
      rw [hdrop]

/-- **Every reported step conserves `oldAmt + delta = newAmt`, has distinct prices, and rests on
a settled prior price (`oldRun ≥ 2`, `newRun ≥ 1`).** -/
theorem detectStep_spec (charges : List Int) (minCount : Nat) (s : StepOut)
    (h : detectStep charges minCount = some s) :
    s.oldAmt + s.delta = s.newAmt ∧
    s.oldAmt ≠ s.newAmt ∧
    2 ≤ s.oldRun ∧ 1 ≤ s.newRun ∧
    s.pct = stepPercent s.oldAmt s.newAmt := by
  have hdrop_ne : ∀ (v : Int) (xs : List Int) (y : Int) (ys : List Int),
      xs.drop (countLeading v xs) = y :: ys → y ≠ v := by
    intro v xs
    induction xs with
    | nil => intro _ _ hd; simp at hd
    | cons x rest ih =>
      intro y ys hd
      unfold countLeading at hd
      by_cases hxv : x = v
      · simp only [hxv, ↓reduceIte] at hd
        have h1 : (v :: rest).drop (1 + countLeading v rest) = rest.drop (countLeading v rest) := by
          rw [show 1 + countLeading v rest = countLeading v rest + 1 by omega]; rfl
        rw [h1] at hd
        exact ih y ys hd
      · simp only [hxv, ↓reduceIte, List.drop_zero, List.cons.injEq] at hd
        obtain ⟨rfl, _⟩ := hd
        exact hxv
  unfold detectStep at h
  by_cases hlt : charges.length < max minCount 3
  · rw [ite_eq_left hlt] at h; cases h
  · rw [ite_eq_right hlt] at h
    cases hrev : charges.reverse with
    | nil => rw [hrev] at h; cases h
    | cons newAmt rest =>
      rw [hrev] at h
      dsimp only at h
      cases hbn : rest.drop (1 + countLeading newAmt rest - 1) with
      | nil => rw [hbn] at h; cases h
      | cons oldAmt older =>
        rw [hbn] at h
        dsimp only at h
        by_cases hrun : 1 + countLeading oldAmt older < 2
        · rw [ite_eq_left hrun] at h; cases h
        · rw [ite_eq_right hrun] at h
          simp only [Option.some.injEq] at h
          subst h
          dsimp only
          have hne : oldAmt ≠ newAmt := by
            have h1 : 1 + countLeading newAmt rest - 1 = countLeading newAmt rest := by omega
            rw [h1] at hbn
            exact hdrop_ne newAmt rest oldAmt older hbn
          exact ⟨by omega, hne, by omega, by omega, rfl⟩

/-- **Exact symmetry and accuracy of `stepPercent`.** For `old > 0`, `stepPercent` is within
half a percentage point of `(cur - old) * 100 / old`, and `stepPercent old (old + d) = -stepPercent old (old - d)`. -/
theorem stepPercent_accurate_and_symm (old cur d : Int) (ho : 0 < old) :
    2 * (stepPercent old cur * old - (cur - old) * 100) ≤ old ∧
    -old ≤ 2 * (stepPercent old cur * old - (cur - old) * 100) ∧
    stepPercent old (old + d) = -stepPercent old (old - d) := by
  unfold stepPercent
  simp only [show ¬(old ≤ 0) by omega, ↓reduceIte]
  have hcast : (old.toNat : Int) = old := by omega
  have hacc := CashFlux.round_accurate ((cur - old) * 100) old.toNat (by omega)
  rw [hcast] at hacc
  have hsymm : CashFlux.round ((old + d - old) * 100) old.toNat =
      -CashFlux.round ((old - d - old) * 100) old.toNat := by
    have h1 : (old - d - old) * 100 = -((old + d - old) * 100) := by omega
    rw [h1, CashFlux.round_neg]
    omega
  exact ⟨hacc.1, hacc.2, hsymm⟩

/-- **Monotonicity of `stepPercent` in the new price.** -/
theorem stepPercent_mono_cur (old : Int) {c1 c2 : Int} (h : c1 ≤ c2) :
    stepPercent old c1 ≤ stepPercent old c2 := by
  unfold stepPercent
  by_cases ho : old ≤ 0
  · rw [ite_eq_left ho, ite_eq_left ho]; omega
  · rw [ite_eq_right ho, ite_eq_right ho]
    exact CashFlux.round_mono old.toNat (by omega)

end CashFlux.PriceCreep
