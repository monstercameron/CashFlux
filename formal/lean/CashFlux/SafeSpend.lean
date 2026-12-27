/-
SPDX-License-Identifier: MIT

What the money there is has to say about the bills and goals that want some of it, and about the amount
the household wants to have at all times.
Go: safespend.Parts.Judge, safespend.aside and waiting.TakenOff.
-/
namespace CashFlux.SafeSpend

/-- What takes money off the cash. `overdrawn` is what overdrawn cash accounts owe, `bills` are the
late and the open ones, `aside` is set aside for goals already, `goals` is what goals still ask for
and what was shared out, and `keep` is what the household wants to have at all times. -/
structure Wants where
  overdrawn : Int
  bills : Int
  aside : Int
  goals : Int
  keep : Int

inductive Verdict where
  | free | spent | keepShort | goalsShort | asideShort | short
  deriving DecidableEq, Repr

/-- What there is after overdrawn accounts, bills and goals. -/
def rest (cash : Int) (w : Wants) : Int := cash - w.overdrawn - w.bills - w.aside - w.goals

/-- What stays because the household wants it to: what it asked for, and not more than there is after
overdrawn accounts, bills and goals. -/
def taken (cash : Int) (w : Wants) : Int := min (max (rest cash w) 0) w.keep

def left (cash : Int) (w : Wants) : Int := rest cash w - taken cash w

def verdict (cash : Int) (w : Wants) : Verdict :=
  if 0 < left cash w then .free
  else if left cash w = 0 then if taken cash w < w.keep then .keepShort else .spent
  else if cash - w.overdrawn - w.bills < 0 then .short
  else if cash - w.overdrawn - w.bills - w.aside < 0 then .asideShort
  else .goalsShort

/-- What is missing: for overdrawn accounts and bills, of what is set aside, for the goals, or of what
is to stay. -/
def lacking (cash : Int) (w : Wants) : Int :=
  match verdict cash w with
  | .free | .spent => 0
  | .keepShort => w.keep - taken cash w
  | .goalsShort => w.overdrawn + w.bills + w.aside + w.goals - cash
  | .asideShort => w.overdrawn + w.bills + w.aside - cash
  | .short => w.overdrawn + w.bills - cash

/-- **Spending what is left leaves exactly the money for overdrawn accounts, bills, goals and what is
to stay.** -/
theorem left_keeps_the_rest (cash : Int) (w : Wants) :
    cash - left cash w = w.overdrawn + w.bills + w.aside + w.goals + taken cash w := by
  unfold left rest; omega

/-- **The lines of the explanation add up to the cash.** Overdrawn accounts come off first, late bills
are bills with a line of their own, and money that was shared out and is not transferred yet has one
beside the goals. -/
theorem lines_add_up (cash overdrawn late bills aside goals planned keep : Int) :
    left cash ⟨overdrawn, late + bills, aside, goals + planned, keep⟩ + overdrawn + late + bills
      + aside + goals + planned
      + taken cash ⟨overdrawn, late + bills, aside, goals + planned, keep⟩ = cash := by
  simp only [left, rest]; omega

/-- **The chart beside the headline agrees with what can be spent:** the chart starts at cash less
overdrawn accounts and takes off late and open bills; subtracting what is spoken for beyond bills
leaves exactly `left`. -/
theorem chart_agrees_with_left (cash overdrawn late bills aside goals planned keep : Int) :
    let w : Wants := ⟨overdrawn, late + bills, aside, goals + planned, keep⟩
    let chartEnd := (cash - overdrawn) - (late + bills)
    let spokenFor := aside + goals + planned + taken cash w
    chartEnd - spokenFor = left cash w := by
  simp only [left, rest]; omega

/-- **What is to stay never makes the answer negative**, and what is negative without it is so because of
overdrawn accounts, bills and goals alone. -/
theorem keep_never_short (cash : Int) (w : Wants) (_ : 0 ≤ w.keep) :
    (0 ≤ rest cash w → 0 ≤ left cash w) ∧ (rest cash w < 0 → left cash w = rest cash w ∧ taken cash w = 0) := by
  unfold left taken; omega

/-- **It takes only money that nothing else took**, and never more than was asked for. -/
theorem taken_within (cash : Int) (w : Wants) (_ : 0 ≤ w.keep) :
    0 ≤ taken cash w ∧ taken cash w ≤ w.keep ∧ taken cash w ≤ max (rest cash w) 0 := by unfold taken; omega

/-- What an account keeps for goals: what is set aside there, and not more than it holds. -/
def kept (balance reserved : Int) : Int := min (max balance 0) (max reserved 0)

/-- **A goal never takes off money that is not there.** -/
theorem kept_is_there (balance reserved : Int) (_ : 0 ≤ balance) :
    0 ≤ kept balance reserved ∧ kept balance reserved ≤ balance := by unfold kept; omega

/-- **Setting money aside does not change what can be spent.** The account has it, and the goal asks
for so much less. -/
theorem set_aside_keeps_left (cash overdrawn bills others balance reserved asked keep amount : Int)
    (_ : 0 ≤ reserved) (_ : 0 ≤ amount) (_ : reserved + amount ≤ balance) :
    left cash ⟨overdrawn, bills, others + kept balance (reserved + amount), asked - amount, keep⟩
      = left cash ⟨overdrawn, bills, others + kept balance reserved, asked, keep⟩ := by
  simp only [left, taken, rest, kept]; omega

/-- **Buying what a goal was for does not change it either.** The price leaves the account and what is
set aside there. -/
theorem purchase_keeps_left (cash overdrawn bills others balance reserved asked keep price : Int)
    (_ : 0 ≤ price) (_ : price ≤ reserved) (_ : reserved ≤ balance) :
    left (cash - price) ⟨overdrawn, bills, others + kept (balance - price) (reserved - price), asked, keep⟩
      = left cash ⟨overdrawn, bills, others + kept balance reserved, asked, keep⟩ := by
  simp only [left, taken, rest, kept]; omega

/-- **What is set aside for a goal and what is to stay are two amounts, and no cent counts for both**, also
when the goal's account is among the cash: together with what is left they are exactly the cash that
overdrawn accounts, bills and the other goals leave. With enough of it, both are there in full. -/
theorem each_cent_once (elsewhere overdrawn bills balance reserved asked keep : Int)
    (_ : 0 ≤ reserved) (_ : reserved ≤ balance) (_ : 0 ≤ keep) :
    let cash := elsewhere + balance
    let w : Wants := ⟨overdrawn, bills, kept balance reserved, asked, keep⟩
    left cash w + taken cash w + reserved = cash - overdrawn - bills - asked ∧
    (reserved + keep ≤ cash - overdrawn - bills - asked →
      taken cash w = keep ∧ left cash w = cash - overdrawn - bills - asked - reserved - keep) := by
  simp only [left, taken, rest, kept]; omega

/-- What was shared out for a place, without what a bill takes for it already. -/
def planned (shared due : Int) : Int := max (shared - max due 0) 0

/-- **Nothing is taken off twice, and nothing is forgotten:** the bills of a place and the planned part
together are the larger of the two amounts. -/
theorem planned_with_due (shared due : Int) (_ : 0 ≤ due) (_ : 0 ≤ shared) :
    planned shared due + due = max shared due := by unfold planned; omega

/-- **Making a transfer that was decided does not change what can be spent.** The cash goes, and with
it the bills it pays and the planned part. -/
theorem transfer_keeps_left (cash overdrawn bills aside goals keep shared due : Int) (_ : 0 ≤ due) (_ : due ≤ shared) :
    left (cash - shared) ⟨overdrawn, bills, aside, goals, keep⟩
      = left cash ⟨overdrawn, bills + due, aside, goals + planned shared due, keep⟩ := by
  simp only [left, taken, rest, planned]; omega

/-- **The app never says that there is money to spend while overdrawn accounts, bills or goals are
uncovered, or less is there than is to stay.** -/
theorem free_covers_everything (cash : Int) (w : Wants) (h : verdict cash w = .free) :
    w.overdrawn + w.bills + w.aside + w.goals + w.keep < cash := by
  unfold verdict left taken rest at h
  grind

/-- **"Short" means that overdrawn accounts and bills come to more than there is, and only then.**
Nothing the goals want is negative, so uncovered overdrawn accounts or bills never hide behind
another verdict. -/
theorem short_iff (cash : Int) (w : Wants) (_ : 0 ≤ w.aside) (_ : 0 ≤ w.goals) (_ : 0 ≤ w.keep) :
    verdict cash w = .short ↔ cash < w.overdrawn + w.bills := by
  unfold verdict left taken rest
  grind

/-- **The app says that bills need money that is set aside exactly when they do.** -/
theorem aside_short_iff (cash : Int) (w : Wants) (_ : 0 ≤ w.aside) (_ : 0 ≤ w.goals) (_ : 0 ≤ w.keep) :
    verdict cash w = .asideShort ↔ w.overdrawn + w.bills ≤ cash ∧ cash < w.overdrawn + w.bills + w.aside := by
  unfold verdict left taken rest
  grind

/-- **The app says that less stays than was asked for exactly when only that is missing.** -/
theorem keep_short_iff (cash : Int) (w : Wants) (_ : 0 ≤ w.aside) (_ : 0 ≤ w.goals) (_ : 0 ≤ w.keep) :
    verdict cash w = .keepShort ↔
      w.overdrawn + w.bills + w.aside + w.goals ≤ cash ∧ cash < w.overdrawn + w.bills + w.aside + w.goals + w.keep := by
  unfold verdict left taken rest
  grind

/-- **Overdrawn accounts and bills never need more of what is set aside than there is of it.** -/
theorem aside_short_within (cash : Int) (w : Wants) (h : verdict cash w = .asideShort) :
    0 < lacking cash w ∧ lacking cash w ≤ w.aside := by
  simp only [lacking, h]
  unfold verdict left taken rest at h
  grind

/-- **Nothing is missing exactly when overdrawn accounts, bills, goals and what is to stay are
covered.** -/
theorem lacking_zero_iff (cash : Int) (w : Wants) (_ : 0 ≤ w.aside) (_ : 0 ≤ w.goals) (_ : 0 ≤ w.keep) :
    lacking cash w = 0 ↔ w.overdrawn + w.bills + w.aside + w.goals + w.keep ≤ cash := by
  unfold lacking verdict left taken rest
  grind

/-- **What is missing covers what it is said to be missing for, to the cent.** -/
theorem lacking_is_enough (cash : Int) (w : Wants) :
    (verdict cash w = .short → cash + lacking cash w = w.overdrawn + w.bills) ∧
    (verdict cash w = .asideShort → cash + lacking cash w = w.overdrawn + w.bills + w.aside) ∧
    (verdict cash w = .goalsShort → cash + lacking cash w = w.overdrawn + w.bills + w.aside + w.goals) ∧
    (verdict cash w = .keepShort → cash + lacking cash w = w.overdrawn + w.bills + w.aside + w.goals + w.keep) := by
  refine ⟨?_, ?_, ?_, ?_⟩ <;> intro v <;> simp only [lacking, v] <;> try omega
  unfold verdict left taken rest at v
  unfold taken rest
  grind

end CashFlux.SafeSpend
