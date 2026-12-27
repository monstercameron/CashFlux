/-
SPDX-License-Identifier: MIT

What is gone of a budget in a period: what its categories count, bills that were paid by transfer, and what a
period that is over put aside for later bills. Every page judges a budget by this one figure.
Go: internal/budgeting/stands.go (`Status.Stands`, `AlsoGone`).
-/
import CashFlux.Smoothing
import CashFlux.Budgets

namespace CashFlux.Gone

/-- The figures of a period: its limit, what its categories count, and what else is gone. -/
structure Period where
  limit : Int
  spent : Int
  paid : Nat
  aside : Nat
  deriving DecidableEq, Repr

/-- Everything that is gone is spent, and nothing else is gone (`Status.Stands`). -/
def stands (p : Period) : Period := ⟨p.limit, p.spent + p.paid + p.aside, 0, 0⟩

def left (p : Period) : Int := p.limit - p.spent - p.paid - p.aside

def over (p : Period) : Bool := decide (left p < 0)

/-- **Asking twice changes nothing.** -/
theorem stands_twice (p : Period) : stands (stands p) = stands p := by simp [stands]

/-- **It has the same left**, so it is over on one page exactly when it is on the other. -/
theorem stands_left (p : Period) : left (stands p) = left p := by simp only [left, stands]; omega

theorem stands_over (p : Period) : over (stands p) = over p := by simp only [over, stands_left]

/-- **Over is being gone beyond the limit.** -/
theorem over_iff (p : Period) : over p = true ↔ p.limit < (stands p).spent := by
  rw [over, decide_eq_true_iff]; simp only [left, stands]; omega

/-- **The next period carries in what this one says is left**: its limit less all that is gone. -/
theorem carries_left (p : Period) (carriedIn : Int) :
    Budgets.left p.limit (stands p).spent carriedIn = left p + carriedIn := by
  simp only [Budgets.left, left, stands]; omega

/-! ### A yearly bill that is spread over its months -/

/-- What month `k` of a year puts aside for a bill of `bill`. -/
def part (bill : Int) (k : Nat) : Int := Smoothing.spanSetAside bill 0 k 12 0 (k + 1) 12

/-- What the categories of month `k` count: `other`, and the bill itself in the month in which it is due. -/
def counted (bill : Int) (due : Nat) (other : Nat → Int) (k : Nat) : Int := other k + if k = due then bill else 0

/-- What is gone of month `k` when the months before `over` are over: what they count and put aside, without the
bill, which is paid from what was put aside (`AlsoGone`). -/
def gone (bill : Int) (due over : Nat) (other : Nat → Int) (k : Nat) : Int :=
  counted bill due other k + (if k < over then part bill k else 0) - (if k = due then bill else 0)

def sumTo (f : Nat → Int) : Nat → Int
  | 0 => 0
  | n + 1 => sumTo f n + f n

/-- **The month in which the bill is paid is not special**: its part of the bill is gone, as in any other. -/
theorem due_month_as_any (bill : Int) (due over : Nat) (other : Nat → Int) (k : Nat) :
    gone bill due over other k = other k + if k < over then part bill k else 0 := by
  unfold gone counted; omega

theorem parts_add_up (bill : Int) (n : Nat) : sumTo (part bill) n = Smoothing.spanSetAside bill 0 0 12 0 n 12 := by
  induction n with
  | zero => simp [sumTo, Smoothing.spanSetAside]
  | succ n ih =>
    rw [sumTo, ih, part]
    exact Smoothing.spanSetAside_telescopes bill 0 0 12 0 n 12 0 (n + 1) 12

theorem gone_adds_up (bill : Int) (due : Nat) (other : Nat → Int) (n over : Nat) (h : n ≤ over) :
    sumTo (gone bill due over other) n = sumTo other n + sumTo (part bill) n := by
  induction n with
  | zero => rfl
  | succ n ih =>
    have earlier : n < over := h
    simp only [sumTo, ih (Nat.le_of_lt earlier), due_month_as_any, earlier, ite_true]
    omega

/-- **A year that is over has the bill gone once**, to the cent, besides everything else that was spent. -/
theorem year_has_the_bill_once (bill : Int) (due : Nat) (other : Nat → Int) :
    sumTo (gone bill due 12 other) 12 = sumTo other 12 + bill := by
  rw [gone_adds_up bill due other 12 12 (Nat.le_refl _), parts_add_up]
  have none : round (bill * 0) 12 = 0 := by simp [round, roundNat]
  have whole := round_exact bill 12 (by decide)
  simp only [Smoothing.spanSetAside, Smoothing.savedAt]
  norm_cast at *
  omega

end CashFlux.Gone
