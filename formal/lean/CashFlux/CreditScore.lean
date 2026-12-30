/-
SPDX-License-Identifier: MIT

The estimate of a credit score, from the cards and their entries: what is owed on a card, which of the last
three due dates were paid, how old the cards are, and the weighted mean of what is known.
`CashFlux.LoanPages` has the rules about one due date, and `CashFlux.HealthScoreModel` the curve for the used
part of the limits.

Go: internal/credithealth/checked.go (`checkedCard`, `EvaluateWithRates`, `weigh`), ontime.go (`payments`),
credithealth.go (`computeAge`); internal/engineenv/creditvars.go.
-/
import CashFlux.Credit
import CashFlux.LoanPages
import CashFlux.HealthScoreModel

namespace CashFlux.CreditScore

open CashFlux.LoanPages (Verdict dueSerial opensDay graceDays onVerdict)

/-- A card as the records have it. `above` says that it stores what is owed above zero. `pays` are the
payments, as days and amounts, and `first` is the day of the first entry. -/
structure Card where
  above : Bool
  balance : Int
  limit : Nat
  dueDay : Nat
  first : Nat
  pays : List (Nat × Nat)
  deriving Repr

/-! ### 1. What is used of the limits -/

/-- Below zero for a card that was paid too much. -/
def signed (c : Card) : Int := if c.above then c.balance else -c.balance

def owed (c : Card) : Nat := (signed c).toNat

/-- What has to be paid so that at most so many percent of the limit are used. -/
def payTo (percent : Nat) (c : Card) : Nat := owed c - c.limit * percent / 100

def limited (cards : List Card) : List Card := cards.filter fun c => c.limit != 0

def used (cards : List Card) : Int :=
  let l := ((limited cards).map (·.limit)).sum
  if l = 0 then -1 else (CashFlux.Credit.percent ((limited cards).map owed).sum l : Int)

/-- **A card that was paid too much owes nothing, whichever way it stores a debt**, and nobody is told to pay
for it. -/
theorem overpaid_owes_nothing (c : Card) (percent : Nat)
    (h : (c.above = true ∧ c.balance ≤ 0) ∨ (c.above = false ∧ 0 ≤ c.balance)) :
    owed c = 0 ∧ payTo percent c = 0 := by
  have : owed c = 0 := by
    unfold owed signed
    rcases h with ⟨h1, h2⟩ | ⟨h1, h2⟩ <;> simp only [h1, ite_true, Bool.false_eq_true, ite_false] <;> omega
  exact ⟨this, by unfold payTo; omega⟩

/-- The way a debt is stored changes nothing. -/
theorem stored_either_way (c : Card) :
    owed { c with above := !c.above, balance := -c.balance } = owed c := by
  unfold owed signed; cases c.above <;> simp

/-- **Paying what it says is enough, and one cent less is not.** -/
theorem payTo_is_enough (c : Card) (percent paid : Nat) (h : paid ≤ owed c) :
    (owed c - paid) * 100 ≤ c.limit * percent ↔ payTo percent c ≤ paid := by
  unfold payTo; omega

/-! ### 2. Which payments were in time -/

/-- What was paid in the days that count for a due date. -/
def paidIn (from_ to : Nat) (pays : List (Nat × Nat)) : Nat :=
  (pays.map fun p => if from_ ≤ p.1 ∧ p.1 ≤ to then p.2 else 0).sum

def paidSince (from_ : Nat) (pays : List (Nat × Nat)) : Nat :=
  (pays.map fun p => if from_ ≤ p.1 then p.2 else 0).sum

/-- What the entries say about the due date of a month. -/
def verdict (today : Nat) (c : Card) (month : Nat) : Verdict :=
  let due := dueSerial c.dueDay month
  let from_ := opensDay (dueSerial c.dueDay (month - 1)) none
  let known : List (Nat × Nat) := c.pays.filter fun p => decide (p.1 ≤ today)
  onVerdict false (paidIn from_ (due + graceDays) known) true c.first from_ due (due + graceDays) today true
    (signed c + paidSince from_ known) 0

/-- The three months before this one. A card without a due day is not judged. -/
def judgedOf (thisMonth today : Nat) (cards : List Card) : List Verdict :=
  (cards.filter fun c => c.dueDay != 0).flatMap fun c => ([1, 2, 3] : List Nat).map fun back => verdict today c (thisMonth - back)

def onTime (verdicts : List Verdict) : Int :=
  let paid := verdicts.countP (· == .paid)
  let missed := verdicts.countP (· == .missed)
  CashFlux.HealthScoreModel.paymentRecordScore paid (paid + missed)

/-- **What nobody can judge changes nothing**: a new card, one on which nothing was owed, or a payment that may
still be booked. -/
theorem unjudged_changes_nothing (v : Verdict) (rest : List Verdict) (h : v ≠ .paid ∧ v ≠ .missed) :
    onTime (v :: rest) = onTime rest := by
  unfold onTime
  have h1 : (v == Verdict.paid) = false := by simpa using h.1
  have h2 : (v == Verdict.missed) = false := by simpa using h.2
  simp [h1, h2]

/-- **A card on which nothing was owed misses nothing.** -/
theorem nothing_owed_misses_nothing (today : Nat) (c : Card) (month : Nat) (ho : signed c ≤ 0) (hp : c.pays = []) :
    verdict today c month = .unjudged := by
  unfold verdict onVerdict
  simp [hp, ho, paidIn, paidSince]

/-! ### 3. The estimate -/

/-- 55 parts for the used limits, 30 for payments and 15 for the age. What is not known (below zero) has no
part, and the others share the whole. -/
def weigh (util : Nat) (onTime age : Int) : Nat :=
  let parts := 55 + (if 0 ≤ onTime then 30 else 0) + (if 0 ≤ age then 15 else 0)
  (55 * util + 30 * onTime.toNat + 15 * age.toNat) / parts

/-- **It is between the worst and the best factor**, so three factors of 100 are 100 and never 99. -/
theorem weigh_between (util : Nat) (onTime age : Int) (lo hi : Nat)
    (hu : lo ≤ util ∧ util ≤ hi)
    (ho : 0 ≤ onTime → (lo : Int) ≤ onTime ∧ onTime ≤ hi) (ha : 0 ≤ age → (lo : Int) ≤ age ∧ age ≤ hi) :
    lo ≤ weigh util onTime age ∧ weigh util onTime age ≤ hi := by
  unfold weigh
  dsimp only
  by_cases h1 : 0 ≤ onTime <;> by_cases h2 : 0 ≤ age
  · have := ho h1; have := ha h2
    simp only [h1, h2, ite_true]
    omega
  · have := ho h1
    have : age.toNat = 0 := by omega
    simp only [h1, h2, ite_true, ite_false]
    omega
  · have := ha h2
    have : onTime.toNat = 0 := by omega
    simp only [h1, h2, ite_true, ite_false]
    omega
  · have : onTime.toNat = 0 := by omega
    have : age.toNat = 0 := by omega
    simp only [h1, h2, ite_false]
    omega

/-- One more payment in time never lowers it. -/
theorem weigh_grows (util : Nat) (a b age : Int) (h : 0 ≤ a) (hab : a ≤ b) : weigh util a age ≤ weigh util b age := by
  unfold weigh
  have hb : 0 ≤ b := by omega
  simp only [h, hb, ite_true]
  exact Nat.div_le_div_right (by omega)

end CashFlux.CreditScore
