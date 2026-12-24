/-
SPDX-License-Identifier: MIT

Who owes whom after sharing costs, and the payments that bring everyone to even.
Go: settle.Balances, settle.Even.

People are numbers. A side is the people who owe, or those who are owed, with how much.
-/
namespace CashFlux.Settle

/-! ### Balances add up to zero -/

/-- What the parts `(who paid, who bears it, how much)` leave one person with. -/
def net (p : Nat) : List (Nat × Nat × Int) → Int
  | [] => 0
  | (a, b, n) :: rest => (if p = a then n else 0) - (if p = b then n else 0) + net p rest

def sumOver (f : Nat → Int) : List Nat → Int
  | [] => 0
  | p :: ps => f p + sumOver f ps

/-- `n` counted once for each time `a` is in the list. -/
def atOne (a : Nat) (n : Int) : List Nat → Int
  | [] => 0
  | p :: ps => (if p = a then n else 0) + atOne a n ps

theorem atOne_absent (a : Nat) (n : Int) (ps : List Nat) (h : a ∉ ps) : atOne a n ps = 0 := by
  induction ps with
  | nil => rfl
  | cons p ps ih =>
    have hp : ¬ p = a := by
      intro e
      apply h
      rw [e]
      exact List.mem_cons_self
    have rest := ih fun m => h (List.mem_cons_of_mem _ m)
    simp only [atOne, ite_eq_right hp]
    omega

theorem atOne_present (a : Nat) (n : Int) (ps : List Nat) (once : ps.Nodup) (h : a ∈ ps) :
    atOne a n ps = n := by
  induction ps with
  | nil => cases h
  | cons p ps ih =>
    obtain ⟨absent, once'⟩ := List.nodup_cons.mp once
    by_cases e : p = a
    · have rest := atOne_absent a n ps (by rw [← e]; exact absent)
      simp only [atOne, ite_eq_left e]
      omega
    · have there : a ∈ ps := by
        rcases List.mem_cons.mp h with same | there
        · exact absurd same.symm e
        · exact there
      have rest := ih once' there
      simp only [atOne, ite_eq_right e]
      omega

theorem sumOver_net_nil (ps : List Nat) : sumOver (fun p => net p []) ps = 0 := by
  induction ps with
  | nil => rfl
  | cons p ps ih =>
    show net p [] + sumOver (fun p => net p []) ps = 0
    rw [ih]
    rfl

theorem sumOver_net_cons (a b : Nat) (n : Int) (rest : List (Nat × Nat × Int)) (ps : List Nat) :
    sumOver (fun p => net p ((a, b, n) :: rest)) ps
      = atOne a n ps - atOne b n ps + sumOver (fun p => net p rest) ps := by
  induction ps with
  | nil => rfl
  | cons p ps ih =>
    show net p ((a, b, n) :: rest) + sumOver (fun p => net p ((a, b, n) :: rest)) ps = _
    rw [ih]
    simp only [net, atOne, sumOver]
    omega

/-- **Nobody's money appears or disappears.** What everyone is owed and owes adds up to zero. -/
theorem net_zero (ps : List Nat) (once : ps.Nodup) (l : List (Nat × Nat × Int))
    (named : ∀ x ∈ l, x.1 ∈ ps ∧ x.2.1 ∈ ps) : sumOver (fun p => net p l) ps = 0 := by
  induction l with
  | nil => exact sumOver_net_nil ps
  | cons x rest ih =>
    obtain ⟨a, b, n⟩ := x
    have first := named (a, b, n) List.mem_cons_self
    have payer := atOne_present a n ps once first.1
    have bearer := atOne_present b n ps once first.2
    have others := ih fun y hy => named y (List.mem_cons_of_mem _ hy)
    rw [sumOver_net_cons, payer, bearer, others]
    omega

/-! ### The payments -/

abbrev Side := List (Nat × Nat)

/-- Payments `(from, to, amount)`. The first who owes pays the first who is owed until one of the two
is even. `steps` only has to be large enough; the Go code goes on until a side is empty. -/
def even : Nat → Side → Side → List (Nat × Nat × Nat)
  | 0, _, _ => []
  | _ + 1, [], _ => []
  | _ + 1, _ :: _, [] => []
  | steps + 1, (p, x) :: xs, (q, y) :: ys =>
    if x < y then (p, q, x) :: even steps xs ((q, y - x) :: ys)
    else if y < x then (p, q, y) :: even steps ((p, x - y) :: xs) ys
    else (p, q, x) :: even steps xs ys

def total : Side → Nat
  | [] => 0
  | (_, x) :: rest => x + total rest

/-- What a side holds for one person. -/
def held (c : Nat) : Side → Nat
  | [] => 0
  | (p, x) :: rest => (if p = c then x else 0) + held c rest

def sent (c : Nat) : List (Nat × Nat × Nat) → Nat
  | [] => 0
  | (p, _, x) :: rest => (if p = c then x else 0) + sent c rest

def got (c : Nat) : List (Nat × Nat × Nat) → Nat
  | [] => 0
  | (_, q, x) :: rest => (if q = c then x else 0) + got c rest

theorem held_le (c : Nat) (l : Side) : held c l ≤ total l := by
  induction l with
  | nil => simp [held, total]
  | cons e rest ih =>
    obtain ⟨p, x⟩ := e
    by_cases h : p = c
    · simp only [held, total, ite_eq_left h]; omega
    · simp only [held, total, ite_eq_right h]; omega

/-- **There are fewer payments than people who owe or are owed something.** -/
theorem even_fewer (steps : Nat) :
    ∀ xs ys : Side, (even steps xs ys).length ≤ xs.length + ys.length - 1 := by
  induction steps with
  | zero => intro xs ys; simp [even]
  | succ steps ih =>
    intro xs ys
    cases xs with
    | nil => simp [even]
    | cons e xs =>
      cases ys with
      | nil => simp [even]
      | cons f ys =>
        obtain ⟨p, x⟩ := e
        obtain ⟨q, y⟩ := f
        simp only [even]
        split
        · have rest := ih xs ((q, y - x) :: ys)
          simp only [List.length_cons] at rest ⊢
          omega
        · split
          · have rest := ih ((p, x - y) :: xs) ys
            simp only [List.length_cons] at rest ⊢
            omega
          · have rest := ih xs ys
            simp only [List.length_cons]
            omega

/-- **Everyone who owes pays exactly what they owe.** -/
theorem even_sent (c steps : Nat) :
    ∀ xs ys : Side, xs.length + ys.length ≤ steps → total xs = total ys →
      sent c (even steps xs ys) = held c xs := by
  induction steps with
  | zero =>
    intro xs ys enough _
    cases xs with
    | nil => simp [even, sent, held]
    | cons e xs => simp only [List.length_cons] at enough; omega
  | succ steps ih =>
    intro xs ys enough same
    cases xs with
    | nil => simp [even, sent, held]
    | cons e xs =>
      cases ys with
      | nil =>
        have small := held_le c (e :: xs)
        have none : total ([] : Side) = 0 := rfl
        have nothing : sent c (even (steps + 1) (e :: xs) []) = 0 := by simp [even, sent]
        omega
      | cons f ys =>
        obtain ⟨p, x⟩ := e
        obtain ⟨q, y⟩ := f
        simp only [total] at same
        simp only [List.length_cons] at enough
        simp only [even]
        split
        · have rest := ih xs ((q, y - x) :: ys) (by simp only [List.length_cons]; omega)
            (by simp only [total]; omega)
          simp only [sent, held]
          omega
        · split
          · have rest := ih ((p, x - y) :: xs) ys (by simp only [List.length_cons]; omega)
              (by simp only [total]; omega)
            by_cases h : p = c
            · simp only [sent, held, ite_eq_left h] at rest ⊢; omega
            · simp only [sent, held, ite_eq_right h] at rest ⊢; omega
          · have rest := ih xs ys (by omega) (by omega)
            simp only [sent, held]
            omega

/-- **Everyone who is owed something gets exactly that.** -/
theorem even_got (c steps : Nat) :
    ∀ xs ys : Side, xs.length + ys.length ≤ steps → total xs = total ys →
      got c (even steps xs ys) = held c ys := by
  induction steps with
  | zero =>
    intro xs ys enough _
    cases ys with
    | nil => simp [even, got, held]
    | cons f ys => simp only [List.length_cons] at enough; omega
  | succ steps ih =>
    intro xs ys enough same
    cases xs with
    | nil =>
      have small := held_le c ys
      have none : total ([] : Side) = 0 := rfl
      have nothing : got c (even (steps + 1) [] ys) = 0 := by simp [even, got]
      omega
    | cons e xs =>
      cases ys with
      | nil => simp [even, got, held]
      | cons f ys =>
        obtain ⟨p, x⟩ := e
        obtain ⟨q, y⟩ := f
        simp only [total] at same
        simp only [List.length_cons] at enough
        simp only [even]
        split
        · have rest := ih xs ((q, y - x) :: ys) (by simp only [List.length_cons]; omega)
            (by simp only [total]; omega)
          by_cases h : q = c
          · simp only [got, held, ite_eq_left h] at rest ⊢; omega
          · simp only [got, held, ite_eq_right h] at rest ⊢; omega
        · split
          · have rest := ih ((p, x - y) :: xs) ys (by simp only [List.length_cons]; omega)
              (by simp only [total]; omega)
            simp only [got, held]
            omega
          · have rest := ih xs ys (by omega) (by omega)
            have equal : x = y := by omega
            simp only [got, held, equal]
            omega

/-- **Every payment is of more than nothing.** -/
theorem even_positive (steps : Nat) :
    ∀ xs ys : Side, (∀ e ∈ xs, 0 < e.2) → (∀ e ∈ ys, 0 < e.2) →
      ∀ o ∈ even steps xs ys, 0 < o.2.2 := by
  induction steps with
  | zero => intro xs ys _ _ o ho; simp [even] at ho
  | succ steps ih =>
    intro xs ys hx hy o ho
    cases xs with
    | nil => simp [even] at ho
    | cons e xs =>
      cases ys with
      | nil => simp [even] at ho
      | cons f ys =>
        obtain ⟨p, x⟩ := e
        obtain ⟨q, y⟩ := f
        have hx0 : 0 < x := hx (p, x) List.mem_cons_self
        have hy0 : 0 < y := hy (q, y) List.mem_cons_self
        have hxs : ∀ e ∈ xs, 0 < e.2 := fun e he => hx e (List.mem_cons_of_mem _ he)
        have hys : ∀ e ∈ ys, 0 < e.2 := fun e he => hy e (List.mem_cons_of_mem _ he)
        simp only [even] at ho
        split at ho
        · rcases List.mem_cons.mp ho with rfl | ho
          · exact hx0
          · refine ih xs ((q, y - x) :: ys) hxs ?_ o ho
            intro e he
            rcases List.mem_cons.mp he with rfl | he
            · show 0 < y - x
              omega
            · exact hys e he
        · split at ho
          · rcases List.mem_cons.mp ho with rfl | ho
            · exact hy0
            · refine ih ((p, x - y) :: xs) ys ?_ hys o ho
              intro e he
              rcases List.mem_cons.mp he with rfl | he
              · show 0 < x - y
                omega
              · exact hxs e he
          · rcases List.mem_cons.mp ho with rfl | ho
            · exact hx0
            · exact ih xs ys hxs hys o ho

/-! ### The order in which Go does it -/

/-- Puts an element before the first one that does not come before it. -/
def place {α : Type} (before : α → α → Bool) (x : α) : List α → List α
  | [] => [x]
  | y :: rest => if before y x then y :: place before x rest else x :: y :: rest

def sorted {α : Type} (before : α → α → Bool) (l : List α) : List α := l.foldr (place before) []

/-- The largest first, and the smaller number on a tie. -/
def side (l : Side) : Side :=
  sorted (fun a b => decide (b.2 < a.2) || (a.2 == b.2 && decide (a.1 < b.1))) l

/-- The payments for the balances of the people 0, 1, 2 and so on, the largest first. -/
def payments (nets : List Int) : List (Nat × Nat × Nat) :=
  let people := (List.range nets.length).zip nets
  let owe := side ((people.filter fun p => decide (p.2 < 0)).map fun p => (p.1, p.2.natAbs))
  let owed := side ((people.filter fun p => decide (0 < p.2)).map fun p => (p.1, p.2.natAbs))
  sorted (fun a b => decide (b.2.2 < a.2.2)
    || (a.2.2 == b.2.2 && (decide (a.1 < b.1) || (a.1 == b.1 && decide (a.2.1 < b.2.1)))))
    (even (owe.length + owed.length) owe owed)

end CashFlux.Settle
