/-
SPDX-License-Identifier: MIT

The sums of an import: what adding does to a balance, whether the lines of a file agree with the
balances of the statement, and that taking the import back gives the old balance
(internal/statement, running.go).
-/
namespace CashFlux.Documents

/-- A line of a file with the balance the bank wrote beside it. -/
structure Step where
  amount : Int
  balance : Int
  deriving DecidableEq, Repr

/-- By how much the lines miss the end of a statement: positive when they come to more. -/
def off (start stop : Int) (amounts : List Int) : Int := start + amounts.sum - stop

/-- The place of the first line whose balance is not the one before plus its amount; 0 when all are.
`place` is that of the first line in the list. -/
def firstBreak (before : Int) (place : Nat) : List Step → Nat
  | [] => 0
  | s :: rest => if before + s.amount = s.balance then firstBreak s.balance (place + 1) rest else place

/-- The balance after the last line. -/
def last (before : Int) : List Step → Int
  | [] => before
  | s :: rest => last s.balance rest

/-- What comes in, and what goes out, of the lines that are added. Neither is below zero. -/
def moneyIn (amounts : List Int) : Int := (amounts.map fun a => if a > 0 then a else 0).sum
def moneyOut (amounts : List Int) : Int := (amounts.map fun a => if a > 0 then 0 else -a).sum

/-- **The lines agree with a statement exactly when they lead from its start to its end.** -/
theorem off_zero (start stop : Int) (amounts : List Int) : off start stop amounts = 0 ↔ start + amounts.sum = stop := by
  unfold off
  omega

/-- **A line that is missing shows as exactly its amount**, wherever it stood. -/
theorem off_missing (start stop a : Int) (above below : List Int) (h : off start stop (above ++ a :: below) = 0) :
    off start stop (above ++ below) = -a := by
  simp only [off, List.sum_append, List.sum_cons] at *
  omega

theorem last_eq (before : Int) (place : Nat) (hp : 0 < place) (steps : List Step) (h : firstBreak before place steps = 0) :
    last before steps = before + (steps.map Step.amount).sum := by
  induction steps generalizing before place with
  | nil => simp [last]
  | cons s rest ih =>
    unfold firstBreak at h
    split at h
    · rename_i hs
      have := ih s.balance (place + 1) (Nat.succ_pos _) h
      simp only [last, List.map_cons, List.sum_cons]
      omega
    · omega

/-- **When the balances beside the lines add up, no line is missing**: the lines lead from the balance
before the first one to the balance after the last. -/
theorem running_adds_up (first : Step) (rest : List Step) (h : firstBreak first.balance 2 rest = 0) :
    off (first.balance - first.amount) (last first.balance rest) (first.amount :: rest.map Step.amount) = 0 := by
  have := last_eq first.balance 2 (by omega) rest h
  simp only [off, List.sum_cons]
  omega

theorem in_nonneg (amounts : List Int) : 0 ≤ moneyIn amounts := by
  induction amounts with
  | nil => simp [moneyIn]
  | cons a rest ih =>
    simp only [moneyIn, List.map_cons, List.sum_cons] at *
    split <;> omega

theorem out_nonneg (amounts : List Int) : 0 ≤ moneyOut amounts := by
  induction amounts with
  | nil => simp [moneyOut]
  | cons a rest ih =>
    simp only [moneyOut, List.map_cons, List.sum_cons] at *
    split <;> omega

/-- **The review adds up**: the balance after adding is the one before, plus what comes in, less what
goes out. -/
theorem after_eq (before : Int) (amounts : List Int) : before + amounts.sum = before + moneyIn amounts - moneyOut amounts := by
  induction amounts with
  | nil => simp [moneyIn, moneyOut]
  | cons a rest ih =>
    simp only [moneyIn, moneyOut, List.map_cons, List.sum_cons] at *
    split <;> omega

/-- **Taking an import back gives the old balance**, whatever was entered before or after it. -/
theorem take_back (opening : Int) (before added after : List Int) :
    opening + (before ++ added ++ after).sum - added.sum = opening + (before ++ after).sum := by
  simp only [List.sum_append]
  omega

end CashFlux.Documents
