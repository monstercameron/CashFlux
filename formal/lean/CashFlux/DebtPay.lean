/-
SPDX-License-Identifier: MIT

Loan and credit-card payment allocation (statement split, card principal reduction, and
banker's-rounded monthly amortization estimate) and period analytics aggregation.
Go: Allocate, roundEven, and Aggregate in internal/debtpay.
-/
import CashFlux.RoundingModes

namespace CashFlux.DebtPay

/-- Basis-points denominator for monthly interest: 10000 bps × 12 months. -/
def monthlyBpsDen : Nat := 120000

/-- Banker's rounding (round to nearest, ties to even) for non-negative `n / d` (`d > 0`).
Mirrors `roundEven` in `internal/debtpay/allocate.go`. -/
def roundEvenNat (n d : Nat) : Nat :=
  let q := n / d
  let r := n % d
  if 2 * r > d ∨ (2 * r = d ∧ q % 2 = 1) then q + 1 else q

/-- One payment's allocated breakdown in non-negative integer minor units. -/
structure Alloc where
  payment : Nat
  principal : Nat
  interest : Nat
  fees : Nat
  escrow : Nat
  overpayment : Nat
  deriving DecidableEq, Repr

/-- Estimated monthly interest on `balance` at `aprBps` basis points per year, banker's rounded. -/
def estimatedInterest (balance aprBps : Nat) : Nat :=
  roundEvenNat (balance * aprBps) monthlyBpsDen

/-- Amortized loan payment allocation: interest is capped at `payment`, remainder reduces
principal, and any principal beyond `balance` is reported as `overpayment`. -/
def allocateAmortized (payment balance aprBps : Nat) : Alloc :=
  let rawInt := estimatedInterest balance aprBps
  let interest := min rawInt payment
  let principal := payment - interest
  ⟨payment, principal, interest, 0, 0, principal - balance⟩

/-- Credit card payment allocation: entire payment reduces principal. -/
def allocateCard (payment balance : Nat) : Alloc :=
  ⟨payment, payment, 0, 0, 0, payment - balance⟩

/-- Statement-supplied payment allocation when components sum to `payment`. -/
def allocateStatement (payment balance principal interest fees escrow : Nat) : Alloc :=
  ⟨payment, principal, interest, fees, escrow, principal - balance⟩

/-- Aggregated totals across a period's allocations. -/
structure Totals where
  cashPaid : Nat
  principal : Nat
  interest : Nat
  fees : Nat
  escrow : Nat
  deriving DecidableEq, Repr

/-- Fold a list of allocations into period totals. Mirrors `debtpay.Aggregate`. -/
def aggregate : List Alloc → Totals
  | [] => ⟨0, 0, 0, 0, 0⟩
  | a :: rest =>
    let t := aggregate rest
    ⟨a.payment + t.cashPaid, a.principal + t.principal, a.interest + t.interest,
     a.fees + t.fees, a.escrow + t.escrow⟩

/-! ### Banker's rounding properties -/

/-- Zero rounds to zero. -/
theorem roundEvenNat_zero (d : Nat) (hd : 0 < d) : roundEvenNat 0 d = 0 := by
  unfold roundEvenNat
  simp only [Nat.zero_div, Nat.zero_mod, Nat.mul_zero]
  have h1 : ¬(0 > d ∨ (0 = d ∧ 0 % 2 = 1)) := by omega
  rw [ite_eq_right h1]

/-- Exact quotients are unchanged. -/
theorem roundEvenNat_exact (q d : Nat) (hd : 0 < d) : roundEvenNat (q * d) d = q := by
  unfold roundEvenNat
  rw [Nat.mul_div_cancel q hd, Nat.mul_mod_left]
  have h1 : ¬(2 * 0 > d ∨ (2 * 0 = d ∧ q % 2 = 1)) := by omega
  rw [ite_eq_right h1]

/-- **Agreement with `RoundingModes.roundDiv .halfEven`.** -/
theorem roundEvenNat_eq_roundDiv (n d : Nat) (hd : 0 < d) :
    (roundEvenNat n d : Int) = RoundingModes.roundDiv .halfEven n d := by
  by_cases hn : n = 0
  · subst hn; rw [roundEvenNat_zero d hd]; simp [RoundingModes.roundDiv]
  · have hni : (n : Int) ≠ 0 := by omega
    have hnn : ¬((n : Int) < 0) := by omega
    have hdn : ¬((d : Int) < 0) := by omega
    unfold roundEvenNat RoundingModes.roundDiv
    rw [ite_eq_right hni]
    simp only [hnn, hdn, decide_false, Bool.xor_false, Bool.false_eq_true, ↓reduceIte,
      Int.natAbs_natCast, RoundingModes.shouldInc]
    by_cases hr : n % d = 0
    · simp only [hr, ↓reduceIte, Bool.false_eq_true]
      have h1 : ¬(2 * 0 > d ∨ (2 * 0 = d ∧ n / d % 2 = 1)) := by omega
      rw [ite_eq_right h1]
    · simp only [hr, ↓reduceIte]
      by_cases hc : 2 * (n % d) > d ∨ (2 * (n % d) = d ∧ n / d % 2 = 1)
      · simp [hc]
      · simp [hc]

/-- **Accuracy and tie-breaking.** `roundEvenNat n d` is within half a minor unit of `n / d`, and
any exact half lands on an even integer. -/
theorem roundEvenNat_accurate (n d : Nat) (hd : 0 < d) :
    (2 * ((roundEvenNat n d : Int) * d - n) ≤ d ∧
      -(d : Int) ≤ 2 * ((roundEvenNat n d : Int) * d - n)) ∧
    (2 * (n % d) = d → roundEvenNat n d % 2 = 0) := by
  rw [roundEvenNat_eq_roundDiv n d hd]
  obtain ⟨hacc, htie⟩ := RoundingModes.halfEven_accurate_and_even_tie n d hd
  refine ⟨hacc, fun hhalf => ?_⟩
  have h1 := htie (by simpa [Int.natAbs_natCast] using hhalf)
  rw [← roundEvenNat_eq_roundDiv n d hd] at h1
  omega

/-- **Monotonicity.** A larger numerator never rounds down relative to a smaller one. -/
theorem roundEvenNat_mono {a b d : Nat} (hd : 0 < d) (h : a ≤ b) :
    roundEvenNat a d ≤ roundEvenNat b d := by
  have hm := RoundingModes.roundDiv_mono .halfEven d hd (Int.ofNat_le.mpr h)
  rw [← roundEvenNat_eq_roundDiv a d hd, ← roundEvenNat_eq_roundDiv b d hd] at hm
  exact Int.ofNat_le.mp hm

/-! ### Conservation, bounds, and monotonicity of payment allocation -/

/-- **Conservation for amortized loans.** Principal + interest + fees + escrow = payment, to the cent. -/
theorem amortized_conserves (payment balance aprBps : Nat) :
    let a := allocateAmortized payment balance aprBps
    a.principal + a.interest + a.fees + a.escrow = payment := by
  simp only [allocateAmortized]; omega

/-- **Bounds for amortized loans.** Interest, principal, and overpayment never exceed their ceilings. -/
theorem amortized_bounds (payment balance aprBps : Nat) :
    let a := allocateAmortized payment balance aprBps
    a.interest ≤ payment ∧ a.principal ≤ payment ∧ a.overpayment ≤ a.principal := by
  simp only [allocateAmortized]; omega

/-- **Overpayment characterization.** Overpayment is positive iff principal exceeds the balance,
and `principal = min(principal, balance) + overpayment`. -/
theorem amortized_overpayment_iff (payment balance aprBps : Nat) :
    let a := allocateAmortized payment balance aprBps
    (0 < a.overpayment ↔ balance < a.principal) ∧
    min a.principal balance + a.overpayment = a.principal := by
  simp only [allocateAmortized]; omega

/-- **Zero APR.** A 0% loan incurs zero interest and puts the entire payment toward principal. -/
theorem amortized_zero_apr (payment balance : Nat) :
    let a := allocateAmortized payment balance 0
    a.interest = 0 ∧ a.principal = payment := by
  simp only [allocateAmortized, estimatedInterest, Nat.mul_zero,
    roundEvenNat_zero monthlyBpsDen (by decide : 0 < monthlyBpsDen)]
  omega

/-- **Zero balance.** A paid-off loan incurs zero interest and treats the whole payment as overpayment. -/
theorem amortized_zero_balance (payment aprBps : Nat) :
    let a := allocateAmortized payment 0 aprBps
    a.interest = 0 ∧ a.principal = payment ∧ a.overpayment = payment := by
  simp only [allocateAmortized, estimatedInterest, Nat.zero_mul,
    roundEvenNat_zero monthlyBpsDen (by decide : 0 < monthlyBpsDen)]
  omega

/-- **Monotonicity in payment.** Paying more never decreases principal, interest covered, or overpayment. -/
theorem amortized_mono_payment {p1 p2 : Nat} (balance aprBps : Nat) (h : p1 ≤ p2) :
    let a1 := allocateAmortized p1 balance aprBps
    let a2 := allocateAmortized p2 balance aprBps
    a1.interest ≤ a2.interest ∧ a1.principal ≤ a2.principal ∧ a1.overpayment ≤ a2.overpayment := by
  simp only [allocateAmortized]; omega

/-- **Monotonicity in balance.** A larger balance never lowers interest and never raises principal. -/
theorem amortized_mono_balance (payment : Nat) {b1 b2 : Nat} (aprBps : Nat) (h : b1 ≤ b2) :
    let a1 := allocateAmortized payment b1 aprBps
    let a2 := allocateAmortized payment b2 aprBps
    a1.interest ≤ a2.interest ∧ a2.principal ≤ a1.principal := by
  have hint : estimatedInterest b1 aprBps ≤ estimatedInterest b2 aprBps :=
    roundEvenNat_mono (by decide : 0 < monthlyBpsDen) (Nat.mul_le_mul_right aprBps h)
  simp only [allocateAmortized]; omega

/-- **Monotonicity in APR.** A higher APR never lowers interest and never raises principal. -/
theorem amortized_mono_apr (payment balance : Nat) {r1 r2 : Nat} (h : r1 ≤ r2) :
    let a1 := allocateAmortized payment balance r1
    let a2 := allocateAmortized payment balance r2
    a1.interest ≤ a2.interest ∧ a2.principal ≤ a1.principal := by
  have hint : estimatedInterest balance r1 ≤ estimatedInterest balance r2 :=
    roundEvenNat_mono (by decide : 0 < monthlyBpsDen) (Nat.mul_le_mul_left balance h)
  simp only [allocateAmortized]; omega

/-- **Conservation for credit cards.** -/
theorem card_conserves (payment balance : Nat) :
    let a := allocateCard payment balance
    a.principal + a.interest + a.fees + a.escrow = payment ∧
    (0 < a.overpayment ↔ balance < payment) := by
  simp only [allocateCard]; omega

/-- **Conservation for statement splits.** -/
theorem statement_conserves (payment balance p i f e : Nat) (h : p + i + f + e = payment) :
    let a := allocateStatement payment balance p i f e
    a.principal + a.interest + a.fees + a.escrow = payment ∧
    (0 < a.overpayment ↔ balance < p) := by
  simp only [allocateStatement]; omega

/-! ### Period aggregation conservation -/

/-- **Period analytics conservation.** When every payment's breakdown preserves its cash amount,
the period totals satisfy `cashPaid = principal + interest + fees + escrow` and
`principal + interest + fees ≤ cashPaid`. -/
theorem aggregate_conserves (allocs : List Alloc)
    (h : ∀ a ∈ allocs, a.principal + a.interest + a.fees + a.escrow = a.payment) :
    let t := aggregate allocs
    t.principal + t.interest + t.fees + t.escrow = t.cashPaid ∧
    t.principal + t.interest + t.fees ≤ t.cashPaid := by
  induction allocs with
  | nil => simp [aggregate]
  | cons a rest ih =>
    have ha := h a (by simp)
    obtain ⟨hrest, _⟩ := ih (fun x hx => h x (by simp [hx]))
    simp only [aggregate] at *
    omega

end CashFlux.DebtPay
