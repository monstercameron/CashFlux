/-
SPDX-License-Identifier: MIT

A transfer to a debt that is planned pays bills for that debt: the next one from its day on, and with what it has more
the others of the same month. See `payNext` in internal/kernelread/dues.
-/
namespace CashFlux.CardAhead

/-- A bill in the order of the days. `takes` is false when it is for something else, is earlier than the transfer, or
books itself in full whatever was paid. `due` is what it asks for, in the smallest unit. -/
structure Bill where
  takes : Bool
  month : Nat
  due : Nat
deriving Repr, DecidableEq

def total (bills : List Bill) : Nat := (bills.map Bill.due).sum

/-- What the bills still ask for after a transfer of `left`, and what of it paid none. `month` is the month that it pays,
once there is one. -/
def pay : Option Nat → Nat → List Bill → List Bill × Nat
  | _, left, [] => ([], left)
  | month, left, b :: rest =>
    if b.takes = true ∧ (month = none ∨ month = some b.month) then
      let (paid, over) := pay (some b.month) (left - b.due) rest
      ({ b with due := b.due - left } :: paid, over)
    else if b.takes then (b :: rest, left)
    else
      let (paid, over) := pay month left rest
      (b :: paid, over)

/-- **No cent is lost and none counts twice.** What the bills ask for less is exactly what the transfer paid. -/
theorem pay_conserves (month : Option Nat) (left : Nat) (bills : List Bill) :
    total (pay month left bills).1 + left = total bills + (pay month left bills).2 := by
  induction bills generalizing month left with
  | nil => simp [pay, total]
  | cons b rest ih =>
    unfold pay
    split
    · have := ih (some b.month) (left - b.due)
      simp only [total, List.map_cons, List.sum_cons] at this ⊢
      omega
    · split
      · rfl
      · have := ih month left
        simp only [total, List.map_cons, List.sum_cons] at this ⊢
        omega

/-- A transfer never pays more than it has. -/
theorem pay_over_le (month : Option Nat) (left : Nat) (bills : List Bill) : (pay month left bills).2 ≤ left := by
  induction bills generalizing month left with
  | nil => simp [pay]
  | cons b rest ih =>
    unfold pay
    split
    · exact Nat.le_trans (ih _ _) (Nat.sub_le _ _)
    · split
      · exact Nat.le_refl _
      · exact ih _ _

/-- Two lists of the same bills, with `R` between each and what it was. -/
inductive Each (R : Bill → Bill → Prop) : List Bill → List Bill → Prop
  | nil : Each R [] []
  | cons {a b as bs} : R a b → Each R as bs → Each R (a :: as) (b :: bs)

theorem each_self {R : Bill → Bill → Prop} (same : ∀ b, R b b) : (bills : List Bill) → Each R bills bills
  | [] => .nil
  | b :: rest => .cons (same b) (each_self same rest)

/-- What one bill may turn into: nothing but `due` changes, it only gets less, and only if the bill takes it. -/
def Less (after before : Bill) : Prop :=
  after.takes = before.takes ∧ after.month = before.month ∧ after.due ≤ before.due ∧
    (before.takes = false → after.due = before.due)

/-- **No bill grows, and one that books itself stays as it is.** -/
theorem pay_less (month : Option Nat) (left : Nat) (bills : List Bill) :
    Each Less (pay month left bills).1 bills := by
  induction bills generalizing month left with
  | nil => exact .nil
  | cons b rest ih =>
    unfold pay
    split
    · rename_i h
      exact .cons ⟨rfl, rfl, Nat.sub_le _ _, fun no => by simp [h.1] at no⟩ (ih _ _)
    · split
      · exact each_self (fun _ => ⟨rfl, rfl, Nat.le_refl _, fun _ => rfl⟩) _
      · exact .cons ⟨rfl, rfl, Nat.le_refl _, fun _ => rfl⟩ (ih _ _)

/-- **A later month pays nothing in advance**: with a month to pay, the bills of the others stay as they are. -/
theorem pay_other_months (k left : Nat) (bills : List Bill) :
    Each (fun after before => before.month ≠ k → after = before) (pay (some k) left bills).1 bills := by
  induction bills generalizing left with
  | nil => exact .nil
  | cons b rest ih =>
    unfold pay
    split
    · rename_i h
      have same : k = b.month := by simpa using h.2
      subst same
      exact .cons (fun no => absurd rfl no) (ih _)
    · split
      · exact each_self (fun _ _ => rfl) _
      · exact .cons (fun _ => rfl) (ih _)

/-- Transfers one after another, each on what the ones before it left. -/
def payAll (transfers : List Nat) (bills : List Bill) : List Bill :=
  transfers.foldl (fun bills left => (pay none left bills).1) bills

/-- **However many transfers there are, together they never pay more than they have.** -/
theorem payAll_le (transfers : List Nat) (bills : List Bill) :
    total bills ≤ total (payAll transfers bills) + transfers.sum := by
  induction transfers generalizing bills with
  | nil => simp [payAll]
  | cons left rest ih =>
    have one := pay_conserves none left bills
    have more := ih (pay none left bills).1
    simp only [payAll, List.foldl_cons, List.sum_cons] at more ⊢
    omega

/-- A transfer of 100 and a bill of 300, as in the household that is worked out by hand: 200 are left to pay. -/
example : payAll [100] [⟨true, 4, 300⟩, ⟨true, 5, 300⟩] = [⟨true, 4, 200⟩, ⟨true, 5, 300⟩] := by decide

/-- A bill of every week: what the first does not need goes to the second, and never to the next month. -/
example : pay none 250 [⟨true, 4, 100⟩, ⟨false, 4, 70⟩, ⟨true, 4, 100⟩, ⟨true, 5, 100⟩] =
    ([⟨true, 4, 0⟩, ⟨false, 4, 70⟩, ⟨true, 4, 0⟩, ⟨true, 5, 100⟩], 50) := by decide

end CashFlux.CardAhead
