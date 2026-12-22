/-
SPDX-License-Identifier: MIT

What a loan costs when more is paid on it, and the interest that is booked with a payment.
Go: internal/repay.
-/
import CashFlux.Amortize

namespace CashFlux.Loans
open CashFlux.Amortize

/-- What a payment leaves of a balance: nothing when it covers everything or settles the loan. -/
def rest (p q want b : Nat) (last : Bool) : Nat := b - part want (interest p q b) b last

theorem rest_le (p q : Nat) {want want' b b' : Nat} (last : Bool) (hw : want ≤ want') (hb : b' ≤ b)
    (h : interest p q b < want) : rest p q want' b' last ≤ rest p q want b last := by
  have hi := interest_mono p q hb
  unfold rest part
  cases last
  · simp only [Bool.false_or, decide_eq_true_eq]
    split <;> split <;> omega
  · simp

theorem interest_zero (p q : Nat) : ∀ n want settle, ((pay p q want settle n 0).map Row.interest).sum = 0
  | 0, _, _ => by simp [pay]
  | _ + 1, _, _ => by simp [pay]

/-- **Paying more never costs more interest, and never takes longer.** The same holds for owing less. -/
theorem more_never_costs_more (p q : Nat) (settle : Bool) (n : Nat) :
    ∀ want want' b b', want ≤ want' → b' ≤ b → interest p q b < want →
      ((pay p q want' settle n b').map Row.interest).sum ≤ ((pay p q want settle n b).map Row.interest).sum ∧
      (pay p q want' settle n b').length ≤ (pay p q want settle n b).length := by
  induction n with
  | zero => intro _ _ _ _ _ _ _; simp [pay]
  | succ n ih =>
    intro want want' b b' hw hb h
    by_cases h0' : b' = 0
    · subst h0'; simp [pay]
    · have h0 : b ≠ 0 := by omega
      have hr := rest_le p q (settle && n == 0) hw hb h
      have hi := interest_mono p q hb
      have hs : interest p q (rest p q want b (settle && n == 0)) < want :=
        Nat.lt_of_le_of_lt (interest_mono p q (Nat.sub_le _ _)) h
      have := ih want want' _ _ hw hr hs
      unfold rest at this
      unfold pay
      simp only [h0, h0', ite_false, List.map_cons, List.sum_cons, List.length_cons]
      omega

/-- Interest that is booked with a payment: that of the whole months since the payment before. -/
def since (p q months balance : Nat) : Nat := roundNat (balance * p * months) q

/-- One month is what a schedule charges, so the balance on record follows the schedule. -/
theorem since_one (p q balance : Nat) : since p q 1 balance = interest p q balance := by
  simp [since, interest]

/-- **Booking the interest takes nothing off the payment.** What is owed afterwards is what was owed
and the interest, less the whole payment; so the loan went down by the payment less the interest. -/
theorem booked (owed interest payment : Int) :
    (-owed - interest + payment) = -(owed + interest - payment) ∧
      owed - (owed + interest - payment) = payment - interest := by omega

/-- **The balance on record is the balance of the schedule**: a payment and its interest leave what
the schedule leaves. -/
theorem follows_schedule (p q want b : Nat) (h : interest p q b < want) (hb : want < b + interest p q b) :
    b + since p q 1 b - want = rest p q want b false := by
  rw [since_one]
  unfold rest part
  simp only [Bool.false_or, decide_eq_true_eq]
  split <;> omega

/-- Half a payment, rounded up, so that two halves are never less than the payment. -/
def half (payment : Nat) : Nat := (payment + 1) / 2

/-- What 26 halves a year are more than twelve payments. -/
def moreAYear (payment : Nat) : Nat := 26 * half payment - 12 * payment

/-- **Half every two weeks is one payment more each year**, and at most 13 minor units on top because
half a unit cannot be paid. -/
theorem two_weeks (payment : Nat) : payment ≤ moreAYear payment ∧ moreAYear payment ≤ payment + 13 := by
  unfold moreAYear half; omega

/-- That amount for each month, to the nearest minor unit. -/
def weeksExtra (payment : Nat) : Nat := roundNat (moreAYear payment) 12

end CashFlux.Loans
