/-
SPDX-License-Identifier: MIT

All six rounding modes for exact rational division `n / d` with signed numerator and signed
non-zero divisor, plus mathematical ceiling division.
Go: MulDiv, mulDivFast, roundQuotient, and CeilDiv in internal/money/arithmetic.go.
-/
import CashFlux.Rounding

namespace CashFlux.RoundingModes

/-- The six rounding modes supported by `money.MulDiv` and `money.Rate.Of`. -/
inductive Mode
  | towardZero
  | awayFromZero
  | floor
  | ceiling
  | halfAwayFromZero
  | halfEven
  deriving DecidableEq, Repr

/-- Magnitude increment decision for non-negative `a / b` (`b > 0`) with sign `neg` (true iff the
exact quotient is strictly negative). Mirrors `mulDivFast` and `roundQuotient` in Go. -/
def shouldInc (mode : Mode) (neg : Bool) (q r b : Nat) : Bool :=
  if r = 0 then false
  else match mode with
    | .towardZero => false
    | .awayFromZero => true
    | .floor => neg
    | .ceiling => !neg
    | .halfAwayFromZero => decide (2 * r ≥ b)
    | .halfEven => decide (2 * r > b ∨ (2 * r = b ∧ q % 2 = 1))

/-- Round `n / d` under `mode` for arbitrary signed `n` and non-zero signed `d`. -/
def roundDiv (mode : Mode) (n d : Int) : Int :=
  if n = 0 then 0
  else
    let neg := xor (decide (n < 0)) (decide (d < 0))
    let a := n.natAbs
    let b := d.natAbs
    let q := a / b
    let r := a % b
    let mag := if shouldInc mode neg q r b then q + 1 else q
    if neg then -(mag : Int) else (mag : Int)

/-- Round `a * num / den` once under `mode`. Mirrors `money.MulDiv`. -/
def mulDiv (mode : Mode) (a num den : Int) : Int :=
  roundDiv mode (a * num) den

/-- Ceiling division of `a / den` for signed non-zero `den`. Mirrors `money.CeilDiv`. -/
def ceilDiv (a den : Int) : Int := roundDiv .ceiling a den

/-! ### Helper lemmas for sign normalization -/

private theorem neg_flag_neg_both {n d : Int} (hn : n ≠ 0) (hd : d ≠ 0) :
    xor (decide (-n < 0)) (decide (-d < 0)) = xor (decide (n < 0)) (decide (d < 0)) := by
  by_cases hn' : n < 0 <;> by_cases hd' : d < 0 <;> simp [hn', hd'] <;> omega

private theorem neg_flag_neg_left {n d : Int} (hn : n ≠ 0) :
    xor (decide (-n < 0)) (decide (d < 0)) = !xor (decide (n < 0)) (decide (d < 0)) := by
  by_cases hn' : n < 0 <;> by_cases hd' : d < 0 <;> simp [hn', hd'] <;> omega

/-! ### Zero and exact divisibility -/

/-- Zero always rounds to zero under every mode. -/
theorem roundDiv_zero (mode : Mode) (d : Int) : roundDiv mode 0 d = 0 := by
  simp [roundDiv]

/-- **No drift on exact quotients.** When `n = q * d` with `d ≠ 0`, every rounding mode returns `q`. -/
theorem roundDiv_exact (mode : Mode) (q d : Int) (hd : d ≠ 0) :
    roundDiv mode (q * d) d = q := by
  by_cases hq : q = 0
  · subst hq; simp [roundDiv]
  · have hqd : q * d ≠ 0 := Int.mul_ne_zero hq hd
    have hb : 0 < d.natAbs := Int.natAbs_pos.mpr hd
    have hnat : (q * d).natAbs = q.natAbs * d.natAbs := Int.natAbs_mul q d
    have hdiv : (q * d).natAbs / d.natAbs = q.natAbs := by
      rw [hnat, Nat.mul_div_cancel _ hb]
    have hmod : (q * d).natAbs % d.natAbs = 0 := by
      rw [hnat, Nat.mul_mod_left]
    have hsign : xor (decide (q * d < 0)) (decide (d < 0)) = decide (q < 0) := by
      rcases Int.lt_trichotomy q 0 with hqn | rfl | hqp
      · rcases Int.lt_trichotomy d 0 with hdn | rfl | hdp
        · have : 0 < q * d := Int.mul_pos_of_neg_of_neg hqn hdn
          simp [hqn, hdn, show ¬(q * d < 0) by omega]
        · exact absurd rfl hd
        · have : q * d < 0 := Int.mul_neg_of_neg_of_pos hqn hdp
          simp [hqn, show ¬(d < 0) by omega, this]
      · exact absurd rfl hq
      · rcases Int.lt_trichotomy d 0 with hdn | rfl | hdp
        · have : q * d < 0 := Int.mul_neg_of_pos_of_neg hqp hdn
          simp [show ¬(q < 0) by omega, hdn, this]
        · exact absurd rfl hd
        · have : 0 < q * d := Int.mul_pos hqp hdp
          simp [show ¬(q < 0) by omega, show ¬(d < 0) by omega, show ¬(q * d < 0) by omega]
    unfold roundDiv
    rw [ite_eq_right hqd]
    simp only [hdiv, hmod, shouldInc, ↓reduceIte, hsign]
    by_cases hneg : q < 0
    · simp [hneg]; omega
    · simp [hneg]; omega

/-! ### Sign invariance and symmetries -/

/-- **Denominator-sign invariance.** Negating both numerator and denominator leaves every mode
unchanged: `(-n) / (-d) = n / d`. -/
theorem roundDiv_neg_both (mode : Mode) (n d : Int) (hd : d ≠ 0) :
    roundDiv mode (-n) (-d) = roundDiv mode n d := by
  by_cases hn : n = 0
  · subst hn; simp [roundDiv]
  · have hnn : -n ≠ 0 := by omega
    unfold roundDiv
    rw [ite_eq_right hnn, ite_eq_right hn]
    simp only [Int.natAbs_neg, neg_flag_neg_both hn hd]

/-- **Odd symmetry for sign-symmetric modes.** Negating the numerator negates the rounded quotient
for `towardZero`, `awayFromZero`, `halfAwayFromZero`, and `halfEven`. -/
theorem roundDiv_neg_symm (mode : Mode)
    (hsym : mode = .towardZero ∨ mode = .awayFromZero ∨ mode = .halfAwayFromZero ∨ mode = .halfEven)
    (n d : Int) :
    roundDiv mode (-n) d = -roundDiv mode n d := by
  by_cases hn : n = 0
  · subst hn; simp [roundDiv]
  · have hnn : -n ≠ 0 := by omega
    have hinc : ∀ neg q r b, shouldInc mode (!neg) q r b = shouldInc mode neg q r b := by
      intro neg q r b
      rcases hsym with rfl | rfl | rfl | rfl <;> simp [shouldInc]
    unfold roundDiv
    rw [ite_eq_right hnn, ite_eq_right hn]
    simp only [Int.natAbs_neg, neg_flag_neg_left hn, hinc]
    cases xor (decide (n < 0)) (decide (d < 0)) <;> simp

/-- **Floor/ceiling duality.** Flooring `-n / d` is the negation of ceiling `n / d`. -/
theorem floor_neg_eq_neg_ceiling (n d : Int) :
    roundDiv .floor (-n) d = -roundDiv .ceiling n d := by
  by_cases hn : n = 0
  · subst hn; simp [roundDiv]
  · have hnn : -n ≠ 0 := by omega
    unfold roundDiv
    rw [ite_eq_right hnn, ite_eq_right hn]
    simp only [Int.natAbs_neg, neg_flag_neg_left hn]
    cases xor (decide (n < 0)) (decide (d < 0)) <;> simp [shouldInc]

/-- **Ceiling/floor duality.** Ceiling `-n / d` is the negation of flooring `n / d`. -/
theorem ceiling_neg_eq_neg_floor (n d : Int) :
    roundDiv .ceiling (-n) d = -roundDiv .floor n d := by
  have h := floor_neg_eq_neg_ceiling (-n) d
  rw [Int.neg_neg] at h
  omega

/-- **Compatibility with `CashFlux.round`.** For every positive divisor, `roundDiv .halfAwayFromZero`
equals `CashFlux.round` from `Rounding.lean`. -/
theorem halfAwayFromZero_eq_round (n : Int) (d : Nat) (hd : 0 < d) :
    roundDiv .halfAwayFromZero n d = round n d := by
  by_cases hn : n = 0
  · subst hn
    have h0 : roundNat 0 d = 0 := Nat.div_eq_of_lt (by omega)
    simp [roundDiv, round, h0]
  · have hdm : ¬((d : Int) < 0) := by omega
    have hda : (d : Int).natAbs = d := Int.natAbs_natCast d
    have hdiv := Nat.div_add_mod n.natAbs d
    have hlt := Nat.mod_lt n.natAbs hd
    have h2 : 2 * n.natAbs = 2 * d * (n.natAbs / d) + 2 * (n.natAbs % d) := by
      have := congrArg (2 * ·) hdiv
      rw [Nat.mul_add, ← Nat.mul_assoc] at this
      exact this.symm
    have hstep : (if shouldInc .halfAwayFromZero (decide (n < 0)) (n.natAbs / d) (n.natAbs % d) d
        then n.natAbs / d + 1 else n.natAbs / d) = roundNat n.natAbs d := by
      unfold shouldInc roundNat
      by_cases hr : n.natAbs % d = 0
      · simp only [hr, ↓reduceIte, Bool.false_eq_true]
        have h1 : 2 * n.natAbs + d = (2 * d) * (n.natAbs / d) + d := by omega
        rw [h1, Nat.mul_add_div (by omega : 0 < 2 * d), Nat.div_eq_of_lt (by omega : d < 2 * d), Nat.add_zero]
      · simp only [hr, ↓reduceIte, decide_eq_true_eq]
        by_cases hhalf : 2 * (n.natAbs % d) ≥ d
        · rw [ite_eq_left hhalf]
          have h1 : 2 * n.natAbs + d = (2 * d) * (n.natAbs / d + 1) + (2 * (n.natAbs % d) - d) := by
            rw [Nat.mul_add, Nat.mul_one]; omega
          rw [h1, Nat.mul_add_div (by omega : 0 < 2 * d),
              Nat.div_eq_of_lt (by omega : 2 * (n.natAbs % d) - d < 2 * d), Nat.add_zero]
        · rw [ite_eq_right hhalf]
          have h1 : 2 * n.natAbs + d = (2 * d) * (n.natAbs / d) + (2 * (n.natAbs % d) + d) := by omega
          rw [h1, Nat.mul_add_div (by omega : 0 < 2 * d),
              Nat.div_eq_of_lt (by omega : 2 * (n.natAbs % d) + d < 2 * d), Nat.add_zero]
    unfold roundDiv round
    rw [ite_eq_right hn]
    simp only [hdm, hda, decide_false, Bool.xor_false, hstep]
    by_cases hneg : n < 0 <;> simp [hneg]

/-! ### Pinning bounds for each rounding mode (d > 0) -/

/-- **Floor characterization.** For `d > 0`, `floor(n/d)` is the unique integer `q` satisfying
`q * d ≤ n < (q + 1) * d`. -/
theorem floor_bounds (n : Int) (d : Nat) (hd : 0 < d) :
    roundDiv .floor n d * d ≤ n ∧ n < (roundDiv .floor n d + 1) * d := by
  by_cases hn : n = 0
  · subst hn; simp [roundDiv]; omega
  · have hdiv := Nat.div_add_mod n.natAbs d
    have hlt := Nat.mod_lt n.natAbs hd
    have hdm : ¬((d : Int) < 0) := by omega
    have hda : (d : Int).natAbs = d := Int.natAbs_natCast d
    have hnat : ((n.natAbs / d : Nat) : Int) * (d : Int) + ((n.natAbs % d : Nat) : Int) = (n.natAbs : Int) := by
      have : ((d * (n.natAbs / d) + n.natAbs % d : Nat) : Int) = (n.natAbs : Int) :=
        congrArg Int.ofNat hdiv
      rw [Int.natCast_add, Int.natCast_mul, Int.mul_comm] at this
      exact this
    have hq1 : (((n.natAbs / d + 1 : Nat) : Int)) * (d : Int) = ((n.natAbs / d : Nat) : Int) * d + d := by
      simp [Int.natCast_add, Int.add_mul]
    unfold roundDiv
    simp only [hn, ↓reduceIte, hdm, hda, decide_false, Bool.xor_false]
    by_cases hneg : n < 0
    · simp only [hneg, decide_true, shouldInc, ↓reduceIte]
      by_cases hr : n.natAbs % d = 0
      · simp only [hr, ↓reduceIte, Bool.false_eq_true]
        rw [Int.neg_mul, Int.add_mul, Int.one_mul, Int.neg_mul]
        omega
      · simp only [hr, ↓reduceIte]
        rw [Int.neg_mul, Int.add_mul, Int.one_mul, Int.neg_mul, hq1]
        omega
    · simp only [hneg, decide_false, shouldInc, ↓reduceIte, Bool.false_eq_true, ite_self]
      rw [Int.add_mul, Int.one_mul]
      omega

/-- **Ceiling characterization.** For `d > 0`, `ceiling(n/d)` is the unique integer `q` satisfying
`(q - 1) * d < n ≤ q * d`. -/
theorem ceiling_bounds (n : Int) (d : Nat) (hd : 0 < d) :
    (roundDiv .ceiling n d - 1) * d < n ∧ n ≤ roundDiv .ceiling n d * d := by
  have h := floor_bounds (-n) d hd
  rw [floor_neg_eq_neg_ceiling n d] at h
  have h1 : (-roundDiv .ceiling n d) * (d : Int) = -(roundDiv .ceiling n d * d) := Int.neg_mul ..
  have h2 : (-roundDiv .ceiling n d + 1) * (d : Int) = -((roundDiv .ceiling n d - 1) * d) := by
    rw [Int.add_mul, Int.one_mul, Int.neg_mul, Int.sub_mul, Int.one_mul]; omega
  rw [h1, h2] at h
  omega

/-- **Toward-zero characterization.** Truncation sits between `0` and the exact quotient, strictly
within 1 unit of `n / d`. -/
theorem towardZero_bounds (n : Int) (d : Nat) (hd : 0 < d) :
    (0 ≤ n → roundDiv .towardZero n d * d ≤ n ∧ n < (roundDiv .towardZero n d + 1) * d) ∧
    (n ≤ 0 → (roundDiv .towardZero n d - 1) * d < n ∧ n ≤ roundDiv .towardZero n d * d) := by
  constructor
  · intro hn
    have heq : roundDiv .towardZero n d = roundDiv .floor n d := by
      by_cases hz : n = 0
      · subst hz; simp [roundDiv]
      · unfold roundDiv
        rw [ite_eq_right hz, ite_eq_right hz]
        simp [show ¬(n < 0) by omega, show ¬((d : Int) < 0) by omega, shouldInc]
    rw [heq]; exact floor_bounds n d hd
  · intro hn
    have heq : roundDiv .towardZero n d = roundDiv .ceiling n d := by
      by_cases hz : n = 0
      · subst hz; simp [roundDiv]
      · unfold roundDiv
        rw [ite_eq_right hz, ite_eq_right hz]
        simp [show n < 0 by omega, show ¬((d : Int) < 0) by omega, shouldInc]
    rw [heq]; exact ceiling_bounds n d hd

/-- **Away-from-zero characterization.** Rounds positive quotients to ceiling and negative
quotients to floor. -/
theorem awayFromZero_bounds (n : Int) (d : Nat) (hd : 0 < d) :
    (0 ≤ n → (roundDiv .awayFromZero n d - 1) * d < n ∧ n ≤ roundDiv .awayFromZero n d * d) ∧
    (n ≤ 0 → roundDiv .awayFromZero n d * d ≤ n ∧ n < (roundDiv .awayFromZero n d + 1) * d) := by
  constructor
  · intro hn
    have heq : roundDiv .awayFromZero n d = roundDiv .ceiling n d := by
      by_cases hz : n = 0
      · subst hz; simp [roundDiv]
      · unfold roundDiv
        rw [ite_eq_right hz, ite_eq_right hz]
        simp [show ¬(n < 0) by omega, show ¬((d : Int) < 0) by omega, shouldInc]
    rw [heq]; exact ceiling_bounds n d hd
  · intro hn
    have heq : roundDiv .awayFromZero n d = roundDiv .floor n d := by
      by_cases hz : n = 0
      · subst hz; simp [roundDiv]
      · unfold roundDiv
        rw [ite_eq_right hz, ite_eq_right hz]
        simp [show n < 0 by omega, show ¬((d : Int) < 0) by omega, shouldInc]
    rw [heq]; exact floor_bounds n d hd

/-- **Half-even accuracy and tie-breaking.** The result is always within half a unit of `n / d`,
and on an exact half (`2 * (n % d) = d`) the rounded integer is always even. -/
theorem halfEven_accurate_and_even_tie (n : Int) (d : Nat) (hd : 0 < d) :
    (2 * (roundDiv .halfEven n d * d - n) ≤ d ∧ -(d : Int) ≤ 2 * (roundDiv .halfEven n d * d - n)) ∧
    (2 * (n.natAbs % d) = d → roundDiv .halfEven n d % 2 = 0) := by
  by_cases hn : n = 0
  · subst hn; simp [roundDiv]
  · have hdiv := Nat.div_add_mod n.natAbs d
    have hlt := Nat.mod_lt n.natAbs hd
    have hdm : ¬((d : Int) < 0) := by omega
    have hda : (d : Int).natAbs = d := Int.natAbs_natCast d
    have hnat : ((n.natAbs / d : Nat) : Int) * d + ((n.natAbs % d : Nat) : Int) = (n.natAbs : Int) := by
      have : ((d * (n.natAbs / d) + n.natAbs % d : Nat) : Int) = (n.natAbs : Int) :=
        congrArg Int.ofNat hdiv
      rw [Int.natCast_add, Int.natCast_mul, Int.mul_comm] at this
      exact this
    have hq1 : (((n.natAbs / d + 1 : Nat) : Int)) * (d : Int) = ((n.natAbs / d : Nat) : Int) * d + d := by
      simp [Int.natCast_add, Int.add_mul]
    unfold roundDiv
    simp only [hn, ↓reduceIte, hdm, hda, decide_false, Bool.xor_false, shouldInc]
    by_cases hr : n.natAbs % d = 0
    · simp only [hr, ↓reduceIte, Bool.false_eq_true]
      by_cases hneg : n < 0
      · simp only [hneg, decide_true, ↓reduceIte]
        rw [Int.neg_mul]; omega
      · simp only [hneg, decide_false, Bool.false_eq_true, ↓reduceIte]
        omega
    · simp only [hr, ↓reduceIte]
      by_cases hneg : n < 0
      · simp only [hneg, decide_true, ↓reduceIte]
        by_cases hinc : 2 * (n.natAbs % d) > d ∨ (2 * (n.natAbs % d) = d ∧ n.natAbs / d % 2 = 1)
        · simp only [hinc, decide_true, ↓reduceIte]
          constructor
          · rw [Int.neg_mul, hq1]; omega
          · intro hhalf; omega
        · simp only [hinc, decide_false, Bool.false_eq_true, ↓reduceIte]
          constructor
          · rw [Int.neg_mul]; omega
          · intro hhalf; omega
      · simp only [hneg, decide_false, Bool.false_eq_true, ↓reduceIte]
        by_cases hinc : 2 * (n.natAbs % d) > d ∨ (2 * (n.natAbs % d) = d ∧ n.natAbs / d % 2 = 1)
        · simp only [hinc, decide_true, ↓reduceIte]
          constructor
          · rw [hq1]; omega
          · intro hhalf; omega
        · simp only [hinc, decide_false, Bool.false_eq_true, ↓reduceIte]
          constructor
          · omega
          · intro hhalf; omega

/-! ### Cross-mode ordering and monotonicity -/

/-- **Every mode lies between `floor` and `ceiling`.** -/
theorem floor_le_any_le_ceiling (mode : Mode) (n : Int) (d : Nat) (hd : 0 < d) :
    roundDiv .floor n d ≤ roundDiv mode n d ∧ roundDiv mode n d ≤ roundDiv .ceiling n d := by
  by_cases hn : n = 0
  · subst hn; simp [roundDiv]
  · have hdm : ¬((d : Int) < 0) := by omega
    have hda : (d : Int).natAbs = d := Int.natAbs_natCast d
    unfold roundDiv
    simp only [hn, ↓reduceIte, hdm, hda, decide_false, Bool.xor_false]
    by_cases hr : n.natAbs % d = 0
    · simp [shouldInc, hr]
    · by_cases hneg : n < 0
      · simp only [hneg, decide_true, ↓reduceIte]
        have hf : shouldInc .floor true (n.natAbs / d) (n.natAbs % d) d = true := by simp [shouldInc, hr]
        have hc : shouldInc .ceiling true (n.natAbs / d) (n.natAbs % d) d = false := by simp [shouldInc, hr]
        rw [hf, hc]
        cases shouldInc mode true (n.natAbs / d) (n.natAbs % d) d <;> simp <;> omega
      · simp only [hneg, decide_false, Bool.false_eq_true, ↓reduceIte]
        have hf : shouldInc .floor false (n.natAbs / d) (n.natAbs % d) d = false := by simp [shouldInc, hr]
        have hc : shouldInc .ceiling false (n.natAbs / d) (n.natAbs % d) d = true := by simp [shouldInc, hr]
        rw [hf, hc]
        cases shouldInc mode false (n.natAbs / d) (n.natAbs % d) d <;> simp <;> omega

/-- Sign preservation for `roundDiv` when `d > 0`. -/
private theorem roundDiv_nonpos_of_neg (mode : Mode) {m : Int} (d : Nat) (hm : m < 0) :
    roundDiv mode m d ≤ 0 := by
  have hne : m ≠ 0 := by omega
  have hdm : ¬((d : Int) < 0) := by omega
  unfold roundDiv
  rw [ite_eq_right hne]
  simp only [hm, hdm, decide_true, decide_false, Bool.xor_false, ↓reduceIte]
  omega

private theorem roundDiv_nonneg_of_pos (mode : Mode) {n : Int} (d : Nat) (hn : 0 < n) :
    0 ≤ roundDiv mode n d := by
  have hne : n ≠ 0 := by omega
  have hdm : ¬((d : Int) < 0) := by omega
  have hnp : ¬(n < 0) := by omega
  unfold roundDiv
  rw [ite_eq_right hne]
  simp only [hnp, hdm, decide_false, Bool.xor_false, Bool.false_eq_true, ↓reduceIte]
  omega

/-- **Monotonicity in the numerator.** For any fixed positive divisor and any of the six modes, a
larger numerator never rounds to a smaller integer. -/
theorem roundDiv_mono (mode : Mode) {m n : Int} (d : Nat) (hd : 0 < d) (h : m ≤ n) :
    roundDiv mode m d ≤ roundDiv mode n d := by
  have hfl : ∀ x y : Int, x ≤ y → roundDiv .floor x d ≤ roundDiv .floor y d := by
    intro x y hxy
    obtain ⟨hx1, _⟩ := floor_bounds x d hd
    obtain ⟨_, hy2⟩ := floor_bounds y d hd
    have hmul : roundDiv .floor x d * d < (roundDiv .floor y d + 1) * d := by omega
    have hlt := Int.lt_of_mul_lt_mul_right hmul (by omega : (0 : Int) ≤ d)
    omega
  have hcl : ∀ x y : Int, x ≤ y → roundDiv .ceiling x d ≤ roundDiv .ceiling y d := by
    intro x y hxy
    have := hfl (-y) (-x) (by omega)
    rw [floor_neg_eq_neg_ceiling y d, floor_neg_eq_neg_ceiling x d] at this
    omega
  cases mode with
  | floor => exact hfl m n h
  | ceiling => exact hcl m n h
  | halfAwayFromZero =>
    rw [halfAwayFromZero_eq_round m d hd, halfAwayFromZero_eq_round n d hd]
    exact round_mono d h
  | towardZero =>
    obtain ⟨hm1, hm2⟩ := towardZero_bounds m d hd
    obtain ⟨hn1, hn2⟩ := towardZero_bounds n d hd
    by_cases hms : 0 ≤ m
    · obtain ⟨a, _⟩ := hm1 hms
      obtain ⟨_, b⟩ := hn1 (by omega)
      have hmul : roundDiv .towardZero m d * d < (roundDiv .towardZero n d + 1) * d := by omega
      have hlt := Int.lt_of_mul_lt_mul_right hmul (by omega : (0 : Int) ≤ d)
      omega
    · by_cases hns : n ≤ 0
      · obtain ⟨a, _⟩ := hm2 (by omega)
        obtain ⟨_, b⟩ := hn2 hns
        have hmul : (roundDiv .towardZero m d - 1) * d < roundDiv .towardZero n d * d := by omega
        have hlt := Int.lt_of_mul_lt_mul_right hmul (by omega : (0 : Int) ≤ d)
        omega
      · have h1 := roundDiv_nonpos_of_neg .towardZero d (by omega : m < 0)
        have h2 := roundDiv_nonneg_of_pos .towardZero d (by omega : 0 < n)
        omega
  | awayFromZero =>
    obtain ⟨hm1, hm2⟩ := awayFromZero_bounds m d hd
    obtain ⟨hn1, hn2⟩ := awayFromZero_bounds n d hd
    by_cases hms : 0 ≤ m
    · obtain ⟨a, _⟩ := hm1 hms
      obtain ⟨_, b⟩ := hn1 (by omega)
      have hmul : (roundDiv .awayFromZero m d - 1) * d < roundDiv .awayFromZero n d * d := by omega
      have hlt := Int.lt_of_mul_lt_mul_right hmul (by omega : (0 : Int) ≤ d)
      omega
    · by_cases hns : n ≤ 0
      · obtain ⟨a, _⟩ := hm2 (by omega)
        obtain ⟨_, b⟩ := hn2 hns
        have hmul : roundDiv .awayFromZero m d * d < (roundDiv .awayFromZero n d + 1) * d := by omega
        have hlt := Int.lt_of_mul_lt_mul_right hmul (by omega : (0 : Int) ≤ d)
        omega
      · have h1 := roundDiv_nonpos_of_neg .awayFromZero d (by omega : m < 0)
        have h2 := roundDiv_nonneg_of_pos .awayFromZero d (by omega : 0 < n)
        omega
  | halfEven =>
    obtain ⟨⟨hm1, hm2⟩, _⟩ := halfEven_accurate_and_even_tie m d hd
    obtain ⟨⟨hn1, hn2⟩, _⟩ := halfEven_accurate_and_even_tie n d hd
    by_cases hlt : roundDiv .halfEven n d < roundDiv .halfEven m d
    · exfalso
      have hstrict : (roundDiv .halfEven m d - roundDiv .halfEven n d) * (d : Int) ≤ 1 * (d : Int) := by
        rw [Int.sub_mul, Int.one_mul]; omega
      have hle := Int.le_of_mul_le_mul_right hstrict (by omega : (0 : Int) < d)
      have hdiff : roundDiv .halfEven m d = roundDiv .halfEven n d + 1 := by omega
      have hmul : roundDiv .halfEven m d * (d : Int) = roundDiv .halfEven n d * d + d := by
        rw [hdiff, Int.add_mul, Int.one_mul]
      have heq : m = n := by omega
      subst heq
      omega
    · omega

/-- **Negative-divisor reduction.** Any division by a negative divisor reduces to a positive
divisor with negated numerator. -/
theorem roundDiv_neg_den (mode : Mode) (n d : Int) (hd : d ≠ 0) :
    roundDiv mode n (-d) = roundDiv mode (-n) d := by
  have h := roundDiv_neg_both mode (-n) d hd
  rw [Int.neg_neg] at h
  exact h

/-- **`CeilDiv` pins ceiling division.** For `d > 0`, `(ceilDiv a d - 1) * d < a ≤ ceilDiv a d * d`,
and for `d < 0`, `ceilDiv a d = ceilDiv (-a) (-d)`. -/
theorem ceilDiv_bounds (a : Int) (d : Nat) (hd : 0 < d) :
    (ceilDiv a d - 1) * d < a ∧ a ≤ ceilDiv a d * d :=
  ceiling_bounds a d hd

theorem ceilDiv_neg_both (a d : Int) (hd : d ≠ 0) :
    ceilDiv (-a) (-d) = ceilDiv a d :=
  roundDiv_neg_both .ceiling a d hd

end CashFlux.RoundingModes
