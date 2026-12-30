/-
SPDX-License-Identifier: MIT

Saying every exchange rate in another main currency. Go: currency.Rebase.
-/
namespace CashFlux.MainCurrency

/-- What one unit of a currency is worth in the main one: the fraction `num / den`. -/
structure Worth where
  num : Nat
  den : Nat
  deriving DecidableEq, Repr

/-- Two fractions of the same value. -/
def Same (a b : Worth) : Prop := a.num * b.den = b.num * a.den

/-- What the main currency itself is worth. -/
def one : Worth := ⟨1, 1⟩

/-- A rate when the main currency becomes one of which a unit was worth `w`. The old main currency
gets `rebase one w`. -/
def rebase (r w : Worth) : Worth := ⟨r.num * w.den, r.den * w.num⟩

/-- A rate that said something still does. -/
theorem rebase_positive (r w : Worth) (hr : 0 < r.num ∧ 0 < r.den) (hw : 0 < w.num ∧ 0 < w.den) :
    0 < (rebase r w).num ∧ 0 < (rebase r w).den :=
  ⟨Nat.mul_pos hr.1 hw.2, Nat.mul_pos hr.2 hw.1⟩

/-- **There and back.** Whoever changes the main currency back, with the rate that the old one got,
has every rate as it was. -/
theorem back (r w : Worth) : Same (rebase (rebase r w) (rebase one w)) r := by
  simp only [Same, rebase, one, Nat.one_mul]
  ac_rfl

/-- The currency that was the main one in between has its old rate again. -/
theorem back_between (w : Worth) : Same (rebase one (rebase one w)) w := by
  simp [Same, rebase, one]

/-- **Nothing is worth more or less.** What one foreign currency is worth in another does not depend
on the main currency. -/
theorem between_others (a b w : Worth) : Same (rebase (rebase a w) (rebase b w)) (rebase a b) := by
  simp only [Same, rebase]
  ac_rfl

/-- The new main currency would be worth one of itself, so it needs no rate. -/
theorem itself (w : Worth) : Same (rebase w w) one := by
  simp only [Same, rebase, one, Nat.one_mul, Nat.mul_one]
  ac_rfl

/-- The fraction in lowest terms, which is how Go compares and writes it. -/
def lowest (r : Worth) : Worth := ⟨r.num / Nat.gcd r.num r.den, r.den / Nat.gcd r.num r.den⟩

/-- **Reducing to lowest terms keeps the value.** -/
theorem lowest_same (r : Worth) : Same (lowest r) r := by
  unfold Same lowest
  have h1 : r.num / Nat.gcd r.num r.den * Nat.gcd r.num r.den = r.num :=
    Nat.div_mul_cancel (Nat.gcd_dvd_left r.num r.den)
  have h2 : r.den / Nat.gcd r.num r.den * Nat.gcd r.num r.den = r.den :=
    Nat.div_mul_cancel (Nat.gcd_dvd_right r.num r.den)
  calc (r.num / Nat.gcd r.num r.den) * r.den
      = (r.num / Nat.gcd r.num r.den) * (r.den / Nat.gcd r.num r.den * Nat.gcd r.num r.den) := by
          rw [h2]
    _ = (r.num / Nat.gcd r.num r.den * Nat.gcd r.num r.den) * (r.den / Nat.gcd r.num r.den) := by
          ac_rfl
    _ = r.num * (r.den / Nat.gcd r.num r.den) := by rw [h1]

/-- **Reducing to lowest terms leaves no common divisor greater than 1.**
Go guarantees `0 < r.den` in `money.NewRate` / `money.ParseRate`. -/
theorem lowest_coprime (r : Worth) (h : 0 < r.num ∨ 0 < r.den) :
    Nat.gcd (lowest r).num (lowest r).den = 1 := by
  have hg : 0 < Nat.gcd r.num r.den := by
    rcases h with h | h
    · exact Nat.gcd_pos_of_pos_left r.den h
    · exact Nat.gcd_pos_of_pos_right r.num h
  unfold lowest
  have hmul := Nat.gcd_mul_right (r.num / Nat.gcd r.num r.den) (Nat.gcd r.num r.den) (r.den / Nat.gcd r.num r.den)
  rw [Nat.div_mul_cancel (Nat.gcd_dvd_left r.num r.den),
      Nat.div_mul_cancel (Nat.gcd_dvd_right r.num r.den)] at hmul
  have h1 : Nat.gcd (r.num / Nat.gcd r.num r.den) (r.den / Nat.gcd r.num r.den) * Nat.gcd r.num r.den =
      1 * Nat.gcd r.num r.den := by
    rw [Nat.one_mul]
    exact hmul.symm
  exact Nat.eq_of_mul_eq_mul_right hg h1

/-- **A positive rate stays positive in lowest terms.** -/
theorem lowest_positive (r : Worth) (hr : 0 < r.num ∧ 0 < r.den) :
    0 < (lowest r).num ∧ 0 < (lowest r).den := by
  have h1 : (lowest r).num * Nat.gcd r.num r.den = r.num :=
    Nat.div_mul_cancel (Nat.gcd_dvd_left r.num r.den)
  have h2 : (lowest r).den * Nat.gcd r.num r.den = r.den :=
    Nat.div_mul_cancel (Nat.gcd_dvd_right r.num r.den)
  constructor
  · exact Nat.pos_of_mul_pos_right (h1 ▸ hr.1)
  · exact Nat.pos_of_mul_pos_right (h2 ▸ hr.2)

/-- **Idempotence.** A fraction already in lowest terms is unchanged by `lowest`. -/
theorem lowest_idempotent (r : Worth) : lowest (lowest r) = lowest r := by
  by_cases h : r.num = 0 ∧ r.den = 0
  · rcases h with ⟨h1, h2⟩
    cases r
    simp_all [lowest]
  · have hpos : 0 < r.num ∨ 0 < r.den := by omega
    have hcop := lowest_coprime r hpos
    unfold lowest at hcop ⊢
    simp [hcop]

/-- **Canonical form.** Two fractions with positive denominators that represent the same value have
the exact same `lowest` numerator and denominator. -/
theorem lowest_eq_of_same (a b : Worth) (ha : 0 < a.den) (hb : 0 < b.den) (h : Same a b) :
    lowest a = lowest b := by
  have hca : Nat.gcd (lowest a).num (lowest a).den = 1 := lowest_coprime a (Or.inr ha)
  have hcb : Nat.gcd (lowest b).num (lowest b).den = 1 := lowest_coprime b (Or.inr hb)
  have hda : 0 < (lowest a).den := by
    have h2 : (lowest a).den * Nat.gcd a.num a.den = a.den :=
      Nat.div_mul_cancel (Nat.gcd_dvd_right a.num a.den)
    exact Nat.pos_of_mul_pos_right (h2 ▸ ha)
  have hdb : 0 < (lowest b).den := by
    have h2 : (lowest b).den * Nat.gcd b.num b.den = b.den :=
      Nat.div_mul_cancel (Nat.gcd_dvd_right b.num b.den)
    exact Nat.pos_of_mul_pos_right (h2 ▸ hb)
  have hsa : Same (lowest a) a := lowest_same a
  have hsb : Same (lowest b) b := lowest_same b
  have hsame : (lowest a).num * (lowest b).den = (lowest b).num * (lowest a).den := by
    have hmul : (lowest a).num * (lowest b).den * (a.den * b.den) =
        (lowest b).num * (lowest a).den * (a.den * b.den) := by
      unfold Same at hsa hsb h
      calc (lowest a).num * (lowest b).den * (a.den * b.den)
          = ((lowest a).num * a.den) * ((lowest b).den * b.den) := by ac_rfl
        _ = (a.num * (lowest a).den) * ((lowest b).den * b.den) := by rw [hsa]
        _ = (a.num * b.den) * ((lowest a).den * (lowest b).den) := by ac_rfl
        _ = (b.num * a.den) * ((lowest a).den * (lowest b).den) := by rw [h]
        _ = (b.num * (lowest b).den) * ((lowest a).den * a.den) := by ac_rfl
        _ = ((lowest b).num * b.den) * ((lowest a).den * a.den) := by rw [← hsb]
        _ = (lowest b).num * (lowest a).den * (a.den * b.den) := by ac_rfl
    exact Nat.eq_of_mul_eq_mul_right (Nat.mul_pos ha hb) hmul
  have hdvd1 : (lowest a).den ∣ (lowest b).den := by
    have hd : (lowest a).den ∣ (lowest a).num * (lowest b).den := ⟨(lowest b).num, by rw [hsame, Nat.mul_comm]⟩
    exact (Nat.Coprime.dvd_of_dvd_mul_left (Nat.coprime_comm.mp hca) hd)
  have hdvd2 : (lowest b).den ∣ (lowest a).den := by
    have hd : (lowest b).den ∣ (lowest b).num * (lowest a).den := ⟨(lowest a).num, by rw [← hsame, Nat.mul_comm]⟩
    exact (Nat.Coprime.dvd_of_dvd_mul_left (Nat.coprime_comm.mp hcb) hd)
  have hden : (lowest a).den = (lowest b).den := Nat.dvd_antisymm hdvd1 hdvd2
  have hnum : (lowest a).num = (lowest b).num := by
    rw [hden] at hsame
    exact Nat.eq_of_mul_eq_mul_right hdb hsame
  cases h1 : lowest a
  cases h2 : lowest b
  simp_all

/-- **Round-trip rebase recovers the exact reduced fraction**, not only an equivalent one. -/
theorem lowest_rebase_back (r w : Worth) (hr : 0 < r.num ∧ 0 < r.den) (hw : 0 < w.num ∧ 0 < w.den) :
    lowest (rebase (rebase r w) (rebase one w)) = lowest r := by
  have h1 := rebase_positive r w hr hw
  have h2 := rebase_positive one w ⟨by decide, by decide⟩ hw
  have h3 := rebase_positive (rebase r w) (rebase one w) h1 h2
  exact lowest_eq_of_same _ r h3.2 hr.2 (back r w)

end CashFlux.MainCurrency
