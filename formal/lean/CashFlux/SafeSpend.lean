/-
SPDX-License-Identifier: MIT

What the money there is has to say about the bills and goals that want some of it.
Go: safespend.Parts.Judge, safespend.aside and waiting.TakenOff.
-/
namespace CashFlux.SafeSpend

/-- What takes money off the cash. `bills` are the late and the open ones, `aside` is set aside for
goals already, and `goals` is what goals still ask for and what was shared out. -/
structure Wants where
  bills : Int
  aside : Int
  goals : Int

inductive Verdict where
  | free | spent | goalsShort | asideShort | short
  deriving DecidableEq, Repr

def left (cash : Int) (w : Wants) : Int := cash - w.bills - w.aside - w.goals

def verdict (cash : Int) (w : Wants) : Verdict :=
  if 0 < left cash w then .free
  else if left cash w = 0 then .spent
  else if cash - w.bills < 0 then .short
  else if cash - w.bills - w.aside < 0 then .asideShort
  else .goalsShort

/-- What is missing: for the bills, of what is set aside, or for the goals. -/
def lacking (cash : Int) (w : Wants) : Int :=
  match verdict cash w with
  | .free | .spent => 0
  | .goalsShort => w.bills + w.aside + w.goals - cash
  | .asideShort => w.bills + w.aside - cash
  | .short => w.bills - cash

/-- **Spending what is left leaves exactly the money for the bills and the goals.** -/
theorem left_keeps_the_rest (cash : Int) (w : Wants) :
    cash - left cash w = w.bills + w.aside + w.goals := by unfold left; omega

/-- **The lines of the explanation add up to the cash.** Late bills are bills with a line of their
own, and money that was shared out and is not transferred yet has one beside the goals. -/
theorem lines_add_up (cash late bills aside goals planned : Int) :
    left cash ⟨late + bills, aside, goals + planned⟩ + late + bills + aside + goals + planned = cash := by
  simp only [left]; omega

/-- What an account keeps for goals: what is set aside there, and not more than it holds. -/
def kept (balance reserved : Int) : Int := min (max balance 0) (max reserved 0)

/-- **A goal never takes off money that is not there.** -/
theorem kept_is_there (balance reserved : Int) (_ : 0 ≤ balance) :
    0 ≤ kept balance reserved ∧ kept balance reserved ≤ balance := by unfold kept; omega

/-- **Setting money aside does not change what can be spent.** The account has it, and the goal asks
for so much less. -/
theorem set_aside_keeps_left (cash bills others balance reserved asked amount : Int)
    (_ : 0 ≤ reserved) (_ : 0 ≤ amount) (_ : reserved + amount ≤ balance) :
    left cash ⟨bills, others + kept balance (reserved + amount), asked - amount⟩
      = left cash ⟨bills, others + kept balance reserved, asked⟩ := by
  simp only [left, kept]; omega

/-- **Buying what a goal was for does not change it either.** The price leaves the account and what is
set aside there. -/
theorem purchase_keeps_left (cash bills others balance reserved asked price : Int)
    (_ : 0 ≤ price) (_ : price ≤ reserved) (_ : reserved ≤ balance) :
    left (cash - price) ⟨bills, others + kept (balance - price) (reserved - price), asked⟩
      = left cash ⟨bills, others + kept balance reserved, asked⟩ := by
  simp only [left, kept]; omega

/-- What was shared out for a place, without what a bill takes for it already. -/
def planned (shared due : Int) : Int := max (shared - max due 0) 0

/-- **Nothing is taken off twice, and nothing is forgotten:** the bills of a place and the planned part
together are the larger of the two amounts. -/
theorem planned_with_due (shared due : Int) (_ : 0 ≤ due) (_ : 0 ≤ shared) :
    planned shared due + due = max shared due := by unfold planned; omega

/-- **Making a transfer that was decided does not change what can be spent.** The cash goes, and with
it the bills it pays and the planned part. -/
theorem transfer_keeps_left (cash bills aside goals shared due : Int) (_ : 0 ≤ due) (_ : due ≤ shared) :
    left (cash - shared) ⟨bills, aside, goals⟩
      = left cash ⟨bills + due, aside, goals + planned shared due⟩ := by
  simp only [left, planned]; omega

/-- **The app never says that there is money to spend while bills or goals are uncovered.** -/
theorem free_covers_everything (cash : Int) (w : Wants) (h : verdict cash w = .free) :
    w.bills + w.aside + w.goals < cash := by
  unfold verdict left at h
  grind

/-- **"Short" means that the bills come to more than there is, and only then.** Nothing the goals want
is negative, so bills that are not covered never hide behind another verdict. -/
theorem short_iff (cash : Int) (w : Wants) (_ : 0 ≤ w.aside) (_ : 0 ≤ w.goals) :
    verdict cash w = .short ↔ cash < w.bills := by
  unfold verdict left
  grind

/-- **The app says that bills need money that is set aside exactly when they do.** -/
theorem aside_short_iff (cash : Int) (w : Wants) (_ : 0 ≤ w.aside) (_ : 0 ≤ w.goals) :
    verdict cash w = .asideShort ↔ w.bills ≤ cash ∧ cash < w.bills + w.aside := by
  unfold verdict left
  grind

/-- **Bills never need more of what is set aside than there is of it.** -/
theorem aside_short_within (cash : Int) (w : Wants) (h : verdict cash w = .asideShort) :
    0 < lacking cash w ∧ lacking cash w ≤ w.aside := by
  simp only [lacking, h]
  unfold verdict left at h
  grind

/-- **Nothing is missing exactly when bills and goals are covered.** -/
theorem lacking_zero_iff (cash : Int) (w : Wants) (_ : 0 ≤ w.aside) (_ : 0 ≤ w.goals) :
    lacking cash w = 0 ↔ w.bills + w.aside + w.goals ≤ cash := by
  unfold lacking verdict left
  grind

/-- **What is missing covers what it is said to be missing for, to the cent.** -/
theorem lacking_is_enough (cash : Int) (w : Wants) :
    (verdict cash w = .short → cash + lacking cash w = w.bills) ∧
    (verdict cash w = .asideShort → cash + lacking cash w = w.bills + w.aside) ∧
    (verdict cash w = .goalsShort → cash + lacking cash w = w.bills + w.aside + w.goals) := by
  refine ⟨?_, ?_, ?_⟩ <;> intro v <;> simp only [lacking, v] <;> omega

end CashFlux.SafeSpend
