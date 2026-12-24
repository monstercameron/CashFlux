/-
SPDX-License-Identifier: MIT

What less income, an unexpected bill and higher card rates do to a household.
Go: resilience.CutIncome, resilience.PayBill and resilience.RaiseRates.
-/
import CashFlux.Conversion

namespace CashFlux.Resilience

/-- What is left over in a month with `percent` less income; what is missing is negative. -/
def spare (income cost : Int) (percent : Nat) : Int := income - convert percent 100 income - cost

/-- For how many tenths of a month cash covers what is missing in one. -/
def tenths (cash : Nat) (missing : Nat) : Nat := cash * 10 / missing

/-- **Cash never lasts shorter than is said, and less than a tenth of a month longer.** -/
theorem lasts (cash missing : Nat) (h : 0 < missing) :
    tenths cash missing * missing ≤ cash * 10 ∧ cash * 10 < (tenths cash missing + 1) * missing := by
  unfold tenths
  exact ⟨Nat.div_mul_le_self _ _, by rw [Nat.add_mul, Nat.one_mul]; exact Nat.lt_div_mul_add h⟩

/-- **A larger cut never leaves more.** -/
theorem larger_cut (income cost : Int) (h : 0 ≤ income) {a b : Nat} (less : a ≤ b) :
    spare income cost b ≤ spare income cost a := by
  have := round_mono 100 (Int.mul_le_mul_of_nonneg_left (Int.ofNat_le.mpr less) h)
  unfold spare convert
  omega

/-- **Without income nothing but the costs is left.** -/
theorem no_income (income cost : Int) : spare income cost 100 = -cost := by
  have := convert_one income 100 (by omega)
  unfold spare
  omega

/-- What a bill leaves of the cash, and what becomes debt. -/
def pay (cash bill : Nat) : Nat × Nat := (cash - bill, bill - cash)

/-- **A bill is paid to the cent**: from the cash as far as it goes, and the rest is debt. -/
theorem paid (cash bill : Nat) : cash + (pay cash bill).2 = bill + (pay cash bill).1 := by
  simp only [pay]; omega

/-- **There is no debt while cash is left.** -/
theorem one_of_both (cash bill : Nat) : (pay cash bill).1 = 0 ∨ (pay cash bill).2 = 0 := by
  simp only [pay]; omega

/-- What each rate counts for: what is owed at it, or all alike when nothing is owed. -/
def weigh (cards : List (Nat × Nat)) : List (Nat × Nat) :=
  if (cards.map Prod.fst).sum = 0 then cards.map fun c => (1, c.2) else cards

/-- **There is an average as soon as there is a rate.** -/
theorem weigh_pos (cards : List (Nat × Nat)) (h : cards ≠ []) : 0 < ((weigh cards).map Prod.fst).sum := by
  unfold weigh
  split
  · cases cards with
    | nil => exact absurd rfl h
    | cons c rest => simp only [List.map_cons, List.sum_cons]; omega
  · omega

/-- A month's interest on `debt` at the average of the rates `r / q`, weighed by what is owed at each. -/
def interest (q : Nat) (cards : List (Nat × Nat)) (debt : Nat) : Int :=
  convert (((weigh cards).map fun c => c.1 * c.2).sum : Nat) (((weigh cards).map Prod.fst).sum * q * 12) debt

/-- **The average rate lies between the lowest and the highest.** -/
theorem average_within (cards : List (Nat × Nat)) (low high : Nat) (h : ∀ c ∈ cards, low ≤ c.2 ∧ c.2 ≤ high) :
    low * (cards.map Prod.fst).sum ≤ (cards.map fun c => c.1 * c.2).sum ∧
      (cards.map fun c => c.1 * c.2).sum ≤ high * (cards.map Prod.fst).sum := by
  induction cards with
  | nil => simp
  | cons c rest ih =>
    obtain ⟨lo, hi⟩ := h c (by simp)
    obtain ⟨a, b⟩ := ih fun d hd => h d (by simp [hd])
    have lo' := Nat.mul_le_mul_left c.1 lo
    have hi' := Nat.mul_le_mul_left c.1 hi
    simp only [List.map_cons, List.sum_cons, Nat.mul_add]
    rw [Nat.mul_comm low c.1, Nat.mul_comm high c.1]
    omega

/-- The same holds with the weights that are used. -/
theorem weighed_within (cards : List (Nat × Nat)) (low high : Nat) (h : ∀ c ∈ cards, low ≤ c.2 ∧ c.2 ≤ high) :
    low * ((weigh cards).map Prod.fst).sum ≤ ((weigh cards).map fun c => c.1 * c.2).sum ∧
      ((weigh cards).map fun c => c.1 * c.2).sum ≤ high * ((weigh cards).map Prod.fst).sum := by
  apply average_within
  intro c hc
  unfold weigh at hc
  split at hc
  · obtain ⟨d, hd, rfl⟩ := List.mem_map.mp hc
    exact h d hd
  · exact h c hc

/-- The extra interest in a month and in a year when rates go up by `points` percent. -/
def dearer (owed points : Nat) : Int × Int := (convert points 1200 owed, convert points 100 owed)

/-- **A year is not twelve rounded months**, but never more than six units away from them. -/
theorem year_near_months (owed points : Nat) :
    12 * (dearer owed points).1 - (dearer owed points).2 ≤ 6 ∧ -6 ≤ 12 * (dearer owed points).1 - (dearer owed points).2 := by
  obtain ⟨a, b⟩ := round_accurate ((owed : Int) * points) 1200 (by omega)
  obtain ⟨c, d⟩ := round_accurate ((owed : Int) * points) 100 (by omega)
  simp only [dearer, convert]
  omega

end CashFlux.Resilience
