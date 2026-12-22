/-
SPDX-License-Identifier: MIT

What the money there is has to say about the bills and goals that want some of it.
Go: safespend.Judge.
-/
namespace CashFlux.SafeSpend

inductive Verdict where
  | free | spent | goalsShort | short
  deriving DecidableEq, Repr

def left (cash bills goals : Int) : Int := cash - bills - goals

def verdict (cash bills goals : Int) : Verdict :=
  if 0 < left cash bills goals then .free
  else if left cash bills goals = 0 then .spent
  else if 0 ≤ cash - bills then .goalsShort
  else .short

/-- What is missing: for the goals when the bills are covered, for the bills when they are not. -/
def lacking (cash bills goals : Int) : Int :=
  match verdict cash bills goals with
  | .free | .spent => 0
  | .goalsShort => bills + goals - cash
  | .short => bills - cash

/-- **Spending what is left leaves exactly the money for the bills and the goals.** -/
theorem left_keeps_the_rest (cash bills goals : Int) :
    cash - left cash bills goals = bills + goals := by unfold left; omega

/-- **The lines of the explanation add up to the cash.** Late bills are bills with a line of their
own. Go: safespend.Parts. -/
theorem lines_add_up (cash late bills goals : Int) :
    left cash (late + bills) goals + late + bills + goals = cash := by unfold left; omega

/-- **The app never says that there is money to spend while bills or goals are uncovered.** -/
theorem free_covers_everything (cash bills goals : Int) (h : verdict cash bills goals = .free) :
    bills + goals < cash := by
  unfold verdict left at h
  grind

/-- **"Short" means that the bills themselves are not covered, and only then.** Goals are not
negative, so bills that are not covered never hide behind another verdict. -/
theorem short_iff (cash bills goals : Int) (h : 0 ≤ goals) :
    verdict cash bills goals = .short ↔ cash < bills := by
  unfold verdict left
  grind

/-- **Nothing is missing exactly when bills and goals are covered.** -/
theorem lacking_zero_iff (cash bills goals : Int) (_ : 0 ≤ goals) :
    lacking cash bills goals = 0 ↔ bills + goals ≤ cash := by
  unfold lacking verdict left
  grind

/-- **What is missing covers what it is said to be missing for, to the cent.** -/
theorem lacking_is_enough (cash bills goals : Int) :
    (verdict cash bills goals = .short → cash + lacking cash bills goals = bills) ∧
    (verdict cash bills goals = .goalsShort → cash + lacking cash bills goals = bills + goals) := by
  constructor <;> intro v <;> simp only [lacking, v] <;> omega

end CashFlux.SafeSpend
