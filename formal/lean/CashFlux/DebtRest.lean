/-
SPDX-License-Identifier: MIT

What the goals for one debt still have to find, this month and later, when bills, transfers that somebody
decided on, and the goals before them pay it too. `CashFlux.DebtGoal` has the rule of one goal in one month.

Go: internal/safespend/debts.go (`Saving`, `paidAnyway`, `also`), internal/goalplan/goalplan.go (`Next`) and
internal/goalplan/ahead.go (`Ahead`), which Budgets and Planning (`goalsAsk`) read for the months ahead.
-/
import CashFlux.DebtGoal

namespace CashFlux.DebtRest

open CashFlux.DebtGoal (asks)

/-- What goes to the debt until the end of the month without its goals: the bills, or the transfers when they
come to more, because those pay the bills too. -/
def anyway (bills decided : Int) : Int := max bills decided

/-- **A payment is counted once**: never less than either, and never more than both. -/
theorem anyway_counts_once (bills decided : Int) (hb : 0 ≤ bills) (hd : 0 ≤ decided) :
    bills ≤ anyway bills decided ∧ decided ≤ anyway bills decided ∧ anyway bills decided ≤ bills + decided := by
  unfold anyway; omega

/-- What the goals for a debt find in a month in which `left` is owed, in their order: each its part, and no more
than is owed, less what the bills and the goals before it bring (`so`). -/
def month (left : Int) : Int → List Int → List Int
  | _, [] => []
  | so, part :: more => asks (min part left) so :: month left (so + asks (min part left) so) more

/-- What each goal finds in some months together. The bills come first in every month, also in the last one. -/
def later : Nat → Int → Int → List Int → List Int
  | 0, _, _, parts => parts.map fun _ => 0
  | n + 1, left, bills, parts =>
    let first := min bills left
    let own := month left first parts
    List.zipWith (· + ·) own (later n (left - first - own.sum) bills parts)

/-- What one goal is told: what it needs this month, what it asks for in the months after it, and what it has
to find in all of those. -/
structure Told where
  needs : Int
  next : Int
  rest : Int
  deriving Repr, DecidableEq

/-- The goals for a debt in their order, each with its part of a month, of which none is more than is owed. `due` is
what comes without them this month and `bills` in a month after it. A goal knows of the ones before it, and not of
those after it. -/
def tell (months : Nat) (owed due bills : Int) (parts : List Int) : List Told :=
  let needs := month owed due parts
  let rest := (List.range parts.length).map fun i =>
    (later months (max (owed - due - (needs.take (i + 1)).sum) 0) bills (parts.take (i + 1))).getLastD 0
  (needs.zip ((month owed bills parts).zip rest)).map fun x => ⟨x.1, x.2.1, x.2.2⟩

theorem month_length (left so : Int) (parts : List Int) : (month left so parts).length = parts.length := by
  induction parts generalizing so with
  | nil => rfl
  | cons part more ih => simp [month, ih]

theorem later_length (n : Nat) (left bills : Int) (parts : List Int) : (later n left bills parts).length = parts.length := by
  induction n generalizing left with
  | zero => simp [later]
  | succ n ih => simp [later, ih, month_length]

/-- **Nobody has to find money for a part of the debt that somebody else pays in a month**, and nobody finds less
than nothing. -/
theorem month_within (left so : Int) (parts : List Int) (hs : 0 ≤ so) (h : so ≤ left) :
    0 ≤ (month left so parts).sum ∧ so + (month left so parts).sum ≤ left := by
  induction parts generalizing so with
  | nil => simp [month, h]
  | cons part more ih =>
    have := ih (so + asks (min part left) so) (by unfold asks; omega) (by unfold asks; omega)
    have own : 0 ≤ asks (min part left) so := by unfold asks; omega
    simp only [month, List.sum_cons]
    omega

/-- **What the bills pay off is theirs**: when they pay all that is left, no goal finds anything. -/
theorem bills_first (left bills : Int) (parts : List Int) (hl : 0 ≤ left) (h : left ≤ bills) :
    (month left (min bills left) parts).sum = 0 := by
  have := month_within left (min bills left) parts (by omega) (by omega)
  omega

/-- **In the last month a goal finds what the bills leave of the debt**, and not all of its part. -/
theorem last_month (left bills part : Int) (hb : 0 ≤ bills) (hl : 0 ≤ left) (h : left ≤ part) :
    month left (min bills left) [part] = [max (left - bills) 0] := by
  simp only [month, List.cons.injEq, and_true]
  unfold asks
  omega

private theorem sum_zipWith (a b : List Int) (h : a.length = b.length) :
    (List.zipWith (· + ·) a b).sum = a.sum + b.sum := by
  induction a generalizing b with
  | nil => cases b with
    | nil => rfl
    | cons _ _ => simp at h
  | cons x a ih => cases b with
    | nil => simp at h
    | cons y b =>
      have := ih b (by simpa using h)
      simp only [List.zipWith_cons_cons, List.sum_cons, this]
      omega

/-- **All goals together never find more than is owed**, however many months pass, and never less than nothing. -/
theorem later_within (n : Nat) (left bills : Int) (parts : List Int) (hb : 0 ≤ bills) (hl : 0 ≤ left) :
    0 ≤ (later n left bills parts).sum ∧ (later n left bills parts).sum ≤ left := by
  induction n generalizing left with
  | zero =>
    have zeros : ∀ l : List Int, (l.map fun _ => (0 : Int)).sum = 0 := by
      intro l; induction l with
      | nil => rfl
      | cons _ _ ih => simp [ih]
    simp only [later, zeros]
    omega
  | succ n ih =>
    have own := month_within left (min bills left) parts (by omega) (by omega)
    have rest := ih (left - min bills left - (month left (min bills left) parts).sum) (by omega)
    simp only [later]
    rw [sum_zipWith _ _ (by rw [month_length, later_length])]
    omega

/-- **Once this month pays the debt off, nothing is left to find.** -/
theorem paid_off_leaves_nothing (n : Nat) (bills : Int) (parts : List Int) (hb : 0 ≤ bills) :
    (later n 0 bills parts).sum = 0 := by
  have := later_within n 0 bills parts hb (by omega)
  omega

end CashFlux.DebtRest
