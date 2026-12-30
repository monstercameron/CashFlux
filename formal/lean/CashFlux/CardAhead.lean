/-
SPDX-License-Identifier: MIT

A transfer to a debt that is to come pays bills for that debt when its day comes: those of the month in whose days it
arrives, in the order of their days. What it has more is something extra on the debt and pays no later bill in advance.
See `Household.OnTheirDays` in internal/repay, which lets the days pass, and `Payments.allocate` there for the days of a
month.
-/
namespace CashFlux.CardAhead

/-- A bill in the order of the days. `takes` is false when it is for something else, or books itself in full whatever was
paid. `due` is what it asks for, in the smallest unit. -/
structure Bill where
  takes : Bool
  month : Nat
  due : Nat
deriving Repr, DecidableEq

def total (bills : List Bill) : Nat := (bills.map Bill.due).sum

/-- What the bills still ask for after a transfer of `left` in the days of `month`, and what of it paid none. -/
def pay (month : Nat) : Nat → List Bill → List Bill × Nat
  | left, [] => ([], left)
  | left, b :: rest =>
    if b.takes = true ∧ b.month = month then
      let (paid, over) := pay month (left - b.due) rest
      ({ b with due := b.due - left } :: paid, over)
    else
      let (paid, over) := pay month left rest
      (b :: paid, over)

/-- **No cent is lost and none counts twice.** What the bills ask for less is exactly what the transfer paid. -/
theorem pay_conserves (month left : Nat) (bills : List Bill) :
    total (pay month left bills).1 + left = total bills + (pay month left bills).2 := by
  induction bills generalizing left with
  | nil => simp [pay, total]
  | cons b rest ih =>
    unfold pay
    split
    · have := ih (left - b.due)
      simp only [total, List.map_cons, List.sum_cons] at this ⊢
      omega
    · have := ih left
      simp only [total, List.map_cons, List.sum_cons] at this ⊢
      omega

/-- A transfer never pays more than it has. -/
theorem pay_over_le (month left : Nat) (bills : List Bill) : (pay month left bills).2 ≤ left := by
  induction bills generalizing left with
  | nil => simp [pay]
  | cons b rest ih =>
    unfold pay
    split
    · exact Nat.le_trans (ih _) (Nat.sub_le _ _)
    · exact ih _

/-- Two lists of the same bills, with `R` between each and what it was. -/
inductive Each (R : Bill → Bill → Prop) : List Bill → List Bill → Prop
  | nil : Each R [] []
  | cons {a b as bs} : R a b → Each R as bs → Each R (a :: as) (b :: bs)

/-- What one bill may turn into: nothing but `due` changes, it only gets less, and only if the bill takes it. -/
def Less (after before : Bill) : Prop :=
  after.takes = before.takes ∧ after.month = before.month ∧ after.due ≤ before.due ∧
    (before.takes = false → after.due = before.due)

/-- **No bill grows, and one that books itself stays as it is.** -/
theorem pay_less (month left : Nat) (bills : List Bill) : Each Less (pay month left bills).1 bills := by
  induction bills generalizing left with
  | nil => exact .nil
  | cons b rest ih =>
    unfold pay
    split
    · rename_i h
      exact .cons ⟨rfl, rfl, Nat.sub_le _ _, fun no => by simp [h.1] at no⟩ (ih _)
    · exact .cons ⟨rfl, rfl, Nat.le_refl _, fun _ => rfl⟩ (ih _)

/-- **Another month pays nothing in advance**: the bills of the others stay as they are. So a transfer in the month before
the first bill leaves that bill whole. -/
theorem pay_other_months (month left : Nat) (bills : List Bill) :
    Each (fun after before => before.month ≠ month → after = before) (pay month left bills).1 bills := by
  induction bills generalizing left with
  | nil => exact .nil
  | cons b rest ih =>
    unfold pay
    split
    · rename_i h
      exact .cons (fun no => absurd h.2 no) (ih _)
    · exact .cons (fun _ => rfl) (ih _)

/-- Transfers one after another, each with its month, on what the ones before it left. -/
def payAll (transfers : List (Nat × Nat)) (bills : List Bill) : List Bill :=
  transfers.foldl (fun bills t => (pay t.1 t.2 bills).1) bills

/-- **However many transfers there are, together they never pay more than they have.** -/
theorem payAll_le (transfers : List (Nat × Nat)) (bills : List Bill) :
    total bills ≤ total (payAll transfers bills) + (transfers.map Prod.snd).sum := by
  induction transfers generalizing bills with
  | nil => simp [payAll]
  | cons t rest ih =>
    have one := pay_conserves t.1 t.2 bills
    have more := ih (pay t.1 t.2 bills).1
    simp only [payAll, List.foldl_cons, List.map_cons, List.sum_cons] at more ⊢
    omega

/-- A transfer of 100 and a bill of 300, as in the household that is worked out by hand: 200 are left to pay. -/
example : payAll [(4, 100)] [⟨true, 4, 300⟩, ⟨true, 5, 300⟩] = [⟨true, 4, 200⟩, ⟨true, 5, 300⟩] := by decide

/-- A bill of every week: what the first does not need goes to the second, and never to the next month. -/
example : pay 4 250 [⟨true, 4, 100⟩, ⟨false, 4, 70⟩, ⟨true, 4, 100⟩, ⟨true, 5, 100⟩] =
    ([⟨true, 4, 0⟩, ⟨false, 4, 70⟩, ⟨true, 4, 0⟩, ⟨true, 5, 100⟩], 50) := by decide

/-- A transfer in the month before the first bill of a card counts for its own month, so the bill is due in full. -/
example : pay 3 100 [⟨true, 4, 100⟩] = ([⟨true, 4, 100⟩], 100) := by decide

end CashFlux.CardAhead
