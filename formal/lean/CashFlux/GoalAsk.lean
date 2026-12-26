/-
SPDX-License-Identifier: MIT

What a goal with a day asks for each month. The month a goal is reached in counts the growth it
names, so the amount asked for has to count it as well (#712).
Go: Least and grown in internal/goalplan/path.go.
-/
import CashFlux.SavingGrowth

namespace CashFlux.GoalAsk

/-- A balance with the interest of a month. A balance below zero earns nothing. `num / den` is what
one unit becomes. -/
def grown (num : Int) (den : Nat) (balance : Int) : Int :=
  if balance < 0 then balance else convert num den balance

/-- The balance after a first amount and `more` later ones, with the interest between them. -/
def after (num : Int) (den : Nat) (each start : Int) : Nat → Int
  | 0 => start + each
  | more + 1 => grown num den (after num den each start more) + each

theorem grown_mono (num : Int) (den : Nat) (hd : 0 < den) (hn : 0 ≤ num) {a b : Int} (h : a ≤ b) :
    grown num den a ≤ grown num den b := by
  unfold grown
  split <;> split
  · exact h
  · have : round (0 * den) den ≤ convert num den b := round_mono den (by
      rw [Int.zero_mul]; exact Int.mul_nonneg (by omega) hn)
    rw [round_exact 0 den hd] at this
    omega
  · omega
  · exact round_mono den (Int.mul_le_mul_of_nonneg_right h hn)

theorem grown_grows (num : Int) (den : Nat) (hd : 0 < den) (h : (den : Int) ≤ num) (balance : Int) :
    balance ≤ grown num den balance := by
  unfold grown
  split
  · omega
  · exact SavingGrowth.convert_grows num den hd h balance (by omega)

/-- **More each month is never less in the end.** So one amount divides those that are enough from
those that are not. -/
theorem more_is_more (num : Int) (den : Nat) (hd : 0 < den) (hn : 0 ≤ num) (start : Int) {less much : Int}
    (h : less ≤ much) (more : Nat) : after num den less start more ≤ after num den much start more := by
  induction more with
  | zero => simp only [after]; omega
  | succ n ih =>
    have := grown_mono num den hd hn ih
    simp only [after]; omega

/-- **Growth never leaves less** than the amounts alone. -/
theorem growth_helps (num : Int) (den : Nat) (hd : 0 < den) (h : (den : Int) ≤ num) (each start : Int)
    (more : Nat) : start + each * (more + 1) ≤ after num den each start more := by
  induction more with
  | zero => simp [after]
  | succ n ih =>
    have := grown_grows num den hd h (after num den each start n)
    have step : each * ((n + 1 : Nat) + 1 : Int) = each * (n + 1) + each := by grind
    rw [step]; simp only [after]; omega

/-- Without growth it is the amounts, and nothing else. -/
theorem without_growth (den : Nat) (hd : 0 < den) (each start : Int) (more : Nat) :
    after den den each start more = start + each * (more + 1) := by
  induction more with
  | zero => simp [after]
  | succ n ih =>
    have same : ∀ b, grown den den b = b := by
      intro b; unfold grown; split
      · rfl
      · exact convert_one b den hd
    have step : each * ((n + 1 : Nat) + 1 : Int) = each * (n + 1) + each := by grind
    rw [step]; simp only [after]; rw [same, ih]; omega

/-- Closes in on the least amount that is enough: `low` is too little and `high` is enough. Whatever
`pick` proposes, the next try lies between them. -/
def close (enough : Int → Bool) (pick : Int → Int → Int) : Nat → Int → Int → Int
  | 0, _, high => high
  | fuel + 1, low, high =>
    if high - low ≤ 1 then high
    else
      let try' := min (max (pick low high) (low + 1)) (high - 1)
      if enough try' then close enough pick fuel low try' else close enough pick fuel try' high

/-- **What is found is enough, and nothing smaller is.** It does not matter which amounts are tried. -/
theorem close_least (enough : Int → Bool) (pick : Int → Int → Int)
    (mono : ∀ a b, a ≤ b → enough a = true → enough b = true) (fuel : Nat) :
    ∀ low high, enough low = false → enough high = true → low < high → high - low ≤ fuel + 1 →
      enough (close enough pick fuel low high) = true ∧
        ∀ m, m < close enough pick fuel low high → enough m = false := by
  have below : ∀ low m, enough low = false → m ≤ low → enough m = false := by
    intro low m hl hm
    cases hc : enough m with
    | false => rfl
    | true => rw [mono m low hm hc] at hl; exact absurd hl (by decide)
  induction fuel with
  | zero =>
    intro low high hl hh lt near
    simp only [close]
    exact ⟨hh, fun m hm => below low m hl (by omega)⟩
  | succ n ih =>
    intro low high hl hh lt near
    unfold close
    split
    · exact ⟨hh, fun m hm => below low m hl (by omega)⟩
    · simp only
      split
      · rename_i yes; exact ih _ _ hl yes (by omega) (by omega)
      · rename_i no; exact ih _ _ (by simpa using no) hh (by omega) (by omega)

/-- What is missing divided by the amounts that are left, rounded up. -/
def flat (missing payments : Nat) : Nat := (missing + payments - 1) / payments

/-- The amount asked for: nothing when the interest alone is enough, and otherwise the least one. -/
def ask (num : Int) (den : Nat) (pick : Int → Int → Int) (start target : Int) (more : Nat) : Int :=
  let enough := fun each => decide (target ≤ after num den each start more)
  if enough 0 then 0
  else close enough pick (flat (target - start).toNat (more + 1)) 0 (flat (target - start).toNat (more + 1))

theorem flat_enough (missing more : Nat) : missing ≤ flat missing (more + 1) * (more + 1) := by
  unfold flat
  have := Nat.div_add_mod (missing + (more + 1) - 1) (more + 1)
  have := Nat.mod_lt (missing + (more + 1) - 1) (show 0 < more + 1 by omega)
  rw [Nat.mul_comm]
  omega

/-- Dividing what is missing is enough with any growth. -/
theorem flat_reaches (num : Int) (den : Nat) (hd : 0 < den) (h : (den : Int) ≤ num) (start target : Int)
    (more : Nat) : target ≤ after num den (flat (target - start).toNat (more + 1)) start more := by
  have a := growth_helps num den hd h (flat (target - start).toNat (more + 1)) start more
  have b := flat_enough (target - start).toNat more
  have c : ((flat (target - start).toNat (more + 1) * (more + 1) : Nat) : Int) =
      (flat (target - start).toNat (more + 1) : Int) * (more + 1) := by norm_cast
  omega

/-- **The amount asked for reaches the target in time, and any smaller one does not.** The payments are
one now and `more` later ones. -/
theorem ask_least (num : Int) (den : Nat) (hd : 0 < den) (h : (den : Int) ≤ num) (pick : Int → Int → Int)
    (start target : Int) (more : Nat) :
    target ≤ after num den (ask num den pick start target more) start more ∧
      ∀ each, 0 ≤ each → each < ask num den pick start target more → after num den each start more < target := by
  unfold ask
  simp only
  split
  · rename_i zero
    exact ⟨by simpa using zero, fun each h1 h2 => by omega⟩
  · rename_i short
    have high := flat_reaches num den hd h start target more
    have pos : 0 < (flat (target - start).toNat (more + 1) : Int) := by
      rcases Nat.eq_zero_or_pos (flat (target - start).toNat (more + 1)) with z | z
      · rw [z] at high; exact absurd (by simpa using high) short
      · omega
    obtain ⟨a, b⟩ := close_least (fun each => decide (target ≤ after num den each start more)) pick
      (fun x y hxy hx => by
        have := more_is_more num den hd (by omega) start hxy more
        simp only [decide_eq_true_eq] at hx ⊢; omega)
      (flat (target - start).toNat (more + 1)) 0 (flat (target - start).toNat (more + 1))
      (by simpa using short) (by simpa using high) pos (by omega)
    refine ⟨by simpa using a, fun each _ h2 => ?_⟩
    have := b each h2
    simp only [decide_eq_false_iff_not] at this
    omega

/-- **Growth never asks for more** than what is missing divided by the payments, which is what is asked
for without it. -/
theorem ask_within (num : Int) (den : Nat) (hd : 0 < den) (h : (den : Int) ≤ num) (pick : Int → Int → Int)
    (start target : Int) (more : Nat) :
    ask num den pick start target more ≤ flat (target - start).toNat (more + 1) := by
  rcases Decidable.em ((flat (target - start).toNat (more + 1) : Int) < ask num den pick start target more) with lt | ge
  · have := (ask_least num den hd h pick start target more).2 _ (by omega) lt
    have := flat_reaches num den hd h start target more
    omega
  · omega

/-- **Without growth exactly that division is asked for.** -/
theorem ask_flat (den : Nat) (hd : 0 < den) (pick : Int → Int → Int) (start target : Int) (more : Nat) :
    ask den den pick start target more = flat (target - start).toNat (more + 1) := by
  have le := ask_within den den hd (Int.le_refl _) pick start target more
  have reach := (ask_least den den hd (Int.le_refl _) pick start target more).1
  rw [without_growth den hd] at reach
  have nonneg : 0 ≤ ask den den pick start target more := by
    rcases Decidable.em (ask den den pick start target more < 0) with neg | ok
    · exfalso
      revert neg; unfold ask; simp only
      split
      · omega
      · rename_i short
        intro neg
        have high := flat_reaches den den hd (Int.le_refl _) start target more
        have pos : 0 < (flat (target - start).toNat (more + 1) : Int) := by
          rcases Nat.eq_zero_or_pos (flat (target - start).toNat (more + 1)) with z | z
          · rw [z] at high; exact absurd (by simpa using high) short
          · omega
        have a := (close_least (fun each => decide (target ≤ after den den each start more)) pick
          (fun x y hxy hx => by
            have := more_is_more (den : Int) den hd (by omega) start hxy more
            simp only [decide_eq_true_eq] at hx ⊢; omega)
          (flat (target - start).toNat (more + 1)) 0 (flat (target - start).toNat (more + 1))
          (by simpa using short) (by simpa using high) pos (by omega)).1
        simp only [decide_eq_true_eq] at a
        have := more_is_more (den : Int) den hd (by omega) start (Int.le_of_lt neg) more
        have : ¬ target ≤ after den den 0 start more := by simpa using short
        omega
    · omega
  have small : flat (target - start).toNat (more + 1) ≤ (ask den den pick start target more).toNat := by
    unfold flat
    rw [Nat.div_le_iff_le_mul_add_pred (by omega)]
    have cast : (((more + 1) * (ask den den pick start target more).toNat : Nat) : Int) =
        ask den den pick start target more * (more + 1) := by
      rw [Int.mul_comm]; push_cast; rw [Int.toNat_of_nonneg nonneg]
    omega
  omega

/-- For any non-negative yearly growth, the twelfth-root monthly factor is at least `unit`. -/
theorem monthly_ge_unit (unit num den : Nat) (hd : 0 < den) (h : den ≤ num) :
    unit ≤ SavingGrowth.monthly unit num den := by
  obtain ⟨_, hi⟩ := SavingGrowth.twelve_months unit num den hd
  have hle : unit ^ 12 * den ≤ num * unit ^ 12 := by
    rw [Nat.mul_comm (unit ^ 12) den]
    exact Nat.mul_le_mul_right (unit ^ 12) h
  have hlt : unit ^ 12 * den < (SavingGrowth.monthly unit num den + 1) ^ 12 * den :=
    Nat.lt_of_le_of_lt hle hi
  have hlt' : unit ^ 12 < (SavingGrowth.monthly unit num den + 1) ^ 12 :=
    Nat.lt_of_mul_lt_mul_right hlt
  have := (Nat.pow_lt_pow_iff_left (by decide)).mp hlt'
  omega

/-- The monthly growth factor for a yearly rate in hundredths of a percent (`growth / 10000`),
cut after 30 decimals using the twelfth root so that twelve months bring the yearly rate
(ADR 0002, rule 13). -/
def yearlyFactor (growth : Nat) : Nat :=
  SavingGrowth.monthly (10 ^ 30) (10000 + growth) 10000

theorem yearlyFactor_ge (growth : Nat) : ((10 ^ 30 : Nat) : Int) ≤ (yearlyFactor growth : Int) :=
  Int.ofNat_le.mpr (monthly_ge_unit (10 ^ 30) (10000 + growth) 10000 (by decide) (by omega))

/-- What a goal with a yearly return in hundredths of a percent asks for each month, using the
twelfth-root monthly growth factor. -/
def askYearly (pick : Int → Int → Int) (start target : Int) (more growth : Nat) : Int :=
  ask (yearlyFactor growth) (10 ^ 30) pick start target more

/-- **With the twelfth-root monthly growth factor, `askYearly` reaches the target in time, and any
smaller monthly amount does not.** -/
theorem askYearly_least (pick : Int → Int → Int) (start target : Int) (more growth : Nat) :
    target ≤ after (yearlyFactor growth) (10 ^ 30) (askYearly pick start target more growth) start more ∧
      ∀ each, 0 ≤ each → each < askYearly pick start target more growth →
        after (yearlyFactor growth) (10 ^ 30) each start more < target :=
  ask_least (yearlyFactor growth) (10 ^ 30) (Nat.pow_pos (by decide)) (yearlyFactor_ge growth) pick start target more

/-- **Twelfth-root growth never asks for more than flat division.** -/
theorem askYearly_within (pick : Int → Int → Int) (start target : Int) (more growth : Nat) :
    askYearly pick start target more growth ≤ flat (target - start).toNat (more + 1) :=
  ask_within (yearlyFactor growth) (10 ^ 30) (Nat.pow_pos (by decide)) (yearlyFactor_ge growth) pick start target more

/-- **At 0% yearly growth, `askYearly` is flat division.** -/
theorem askYearly_zero (pick : Int → Int → Int) (start target : Int) (more : Nat) :
    askYearly pick start target more 0 = flat (target - start).toNat (more + 1) := by
  unfold askYearly yearlyFactor
  rw [Nat.add_zero, SavingGrowth.monthly_zero (10 ^ 30) 10000 (by decide)]
  exact ask_flat (10 ^ 30) (Nat.pow_pos (by decide)) pick start target more

end CashFlux.GoalAsk
