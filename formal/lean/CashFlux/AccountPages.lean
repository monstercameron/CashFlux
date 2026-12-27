/-
SPDX-License-Identifier: MIT

What the pages of an account do before and after the formulas of `CashFlux.Accounts`: which rows
count, up to which day, which corrections are left out or replaced, and what a transfer shows.

1. Comparing with a statement (`compare`, `measure`, `period`): balance corrections are left out,
   rows after the day are left out, and a row counts once: ticked, open, or later.
2. Booking the difference and finishing (`AdjustToStatement`, `FinishReconciliation`): the
   corrections up to the day are taken away.
3. Setting a balance (`planCorrection`, `correct`): every earlier correction is replaced.
4. A transfer (`planTransfer`, `transferSide`): both sides are shown on the day of the transfer, or
   today when that is later.

Go: internal/kernel/accounts/statement.go, reconciling.go, balance.go, transfer.go.
-/
import CashFlux.Accounts

namespace CashFlux.AccountPages

open CashFlux.Accounts

/-- One transaction of the account. `amount` is as stored, `check` marks a balance correction. -/
structure Row where
  day : Int
  amount : Int
  ticked : Bool
  check : Bool
  transfer : Bool
  deriving DecidableEq, Repr

/-- Adds up the rows for which `p` holds, as stored. -/
def total (p : Row → Bool) (rows : List Row) : Int :=
  (rows.map fun r => if p r then r.amount else 0).sum

/-- The balance a person reads when only the rows for which `p` holds count. -/
def balance (owed : Bool) (opening : Int) (p : Row → Bool) (rows : List Row) : Int :=
  flip owed (opening + total p rows)

theorem total_append (p : Row → Bool) (a b : List Row) :
    total p (a ++ b) = total p a + total p b := by
  simp [total, List.map_append, List.sum_append]

theorem total_cons (p : Row → Bool) (r : Row) (rows : List Row) :
    total p (r :: rows) = (if p r then r.amount else 0) + total p rows := by
  simp [total]

/-- Two groups of rows that have nothing in common add up to the rows of both. -/
theorem total_split (p q s : Row → Bool) (rows : List Row)
    (h : ∀ r : Row, (if s r then r.amount else 0)
      = (if p r then r.amount else 0) + (if q r then r.amount else 0)) :
    total s rows = total p rows + total q rows := by
  induction rows with
  | nil => simp [total]
  | cons r rest ih => simp only [total_cons, ih, h r]; omega

theorem total_none (p : Row → Bool) (rows : List Row) (h : ∀ r ∈ rows, p r = false) :
    total p rows = 0 := by
  induction rows with
  | nil => simp [total]
  | cons r rest ih =>
    rw [total_cons, ih (fun x hx => h x (List.mem_cons_of_mem _ hx)), h r (List.mem_cons_self ..)]
    simp

theorem flip_zero (owed : Bool) : Accounts.flip owed 0 = 0 := by cases owed <;> simp [Accounts.flip]

/-! ### 1. Comparing an account with a statement -/

def isTicked (day : Int) (r : Row) : Bool := !r.check && r.ticked && decide (r.day ≤ day)
def isOpen (day : Int) (r : Row) : Bool := !r.check && !r.ticked && decide (r.day ≤ day)
def isLater (day : Int) (r : Row) : Bool := !r.check && !r.ticked && decide (day < r.day)
def isPlain (day : Int) (r : Row) : Bool := !r.check && decide (r.day ≤ day)
def isCheck (day : Int) (r : Row) : Bool := r.check && decide (r.day ≤ day)
def isBooked (day : Int) (r : Row) : Bool := decide (r.day ≤ day)

/-- What the ticked rows add up to: `Reconciliation.Cleared`. -/
def cleared (owed : Bool) (opening day : Int) (rows : List Row) : Int :=
  balance owed opening (isTicked day) rows

/-- What the rows that are still to be found add up to: `Reconciliation.Outstanding`. -/
def outstanding (owed : Bool) (day : Int) (rows : List Row) : Int :=
  flip owed (total (isOpen day) rows)

def difference (owed : Bool) (opening day stated : Int) (rows : List Row) : Int :=
  stated - cleared owed opening day rows

def differenceIfAll (owed : Bool) (opening day stated : Int) (rows : List Row) : Int :=
  difference owed opening day stated rows - outstanding owed day rows

/-- **With every open row ticked, what remains is the statement less the whole balance of that day
without corrections.** No row is counted twice or lost. -/
theorem ifAll_is_the_plain_balance (owed : Bool) (opening day stated : Int) (rows : List Row) :
    differenceIfAll owed opening day stated rows
      = stated - balance owed opening (isPlain day) rows := by
  have h := total_split (isTicked day) (isOpen day) (isPlain day) rows (by
    intro r
    unfold isTicked isOpen isPlain
    cases r.check <;> cases r.ticked <;> simp)
  unfold differenceIfAll difference cleared outstanding balance
  rw [h]
  cases owed <;> simp [Accounts.flip] <;> omega

/-- **Ticking a row takes its amount off the difference and off what is open, and changes nothing
about what would remain with everything ticked.** -/
theorem tick_moves_its_amount (owed : Bool) (opening day stated : Int) (before after : List Row)
    (r : Row) (hr : isOpen day r = true) :
    let ticked := { r with ticked := true }
    difference owed opening day stated (before ++ ticked :: after)
        = difference owed opening day stated (before ++ r :: after) - flip owed r.amount
      ∧ outstanding owed day (before ++ ticked :: after)
        = outstanding owed day (before ++ r :: after) - flip owed r.amount
      ∧ differenceIfAll owed opening day stated (before ++ ticked :: after)
        = differenceIfAll owed opening day stated (before ++ r :: after) := by
  obtain ⟨d, a, t, c, x⟩ := r
  simp only [isOpen, Bool.and_eq_true, Bool.not_eq_true', decide_eq_true_eq] at hr
  obtain ⟨⟨hc, ht⟩, hd⟩ := hr
  subst hc ht
  unfold differenceIfAll difference cleared outstanding balance
  simp only [total_append, total_cons, isTicked, isOpen, hd]
  cases owed <;> simp [Accounts.flip] <;> omega

/-- The parts of a period from its first day to the day of the statement: `StatementPeriod`. -/
structure Period where
  opening : Int
  inflow : Int
  outflow : Int
  transfers : Int
  corrections : Int
  closing : Int
  deriving Repr, DecidableEq

def within (first day : Int) (r : Row) : Bool := decide (first ≤ r.day) && decide (r.day ≤ day)

def period (owed : Bool) (opening first day : Int) (rows : List Row) : Period :=
  let part (p : Row → Bool) := flip owed (total p rows)
  let start := balance owed opening (fun r => decide (r.day < first)) rows
  let money (r : Row) := within first day r && !r.check && !r.transfer
  let inflow := part fun r => money r && decide (0 < flip owed r.amount)
  let outflow := -part fun r => money r && !decide (0 < flip owed r.amount)
  let transfers := part fun r => within first day r && !r.check && r.transfer
  let corrections := part fun r => within first day r && r.check
  ⟨start, inflow, outflow, transfers, corrections,
    start + inflow - outflow + transfers + corrections⟩

/-- **The period closes at the balance of everything that is recorded through the day**, wherever the
last reconciliation ended. Every row is in exactly one part. -/
theorem period_closes_at_the_balance (owed : Bool) (opening first day : Int) (rows : List Row)
    (h : first ≤ day + 1) :
    (period owed opening first day rows).closing = balance owed opening (isBooked day) rows := by
  simp only [period]
  unfold balance
  suffices hs : total (isBooked day) rows
      = total (fun r => decide (r.day < first)) rows
        + total (fun r => within first day r && !r.check && !r.transfer && decide (0 < flip owed r.amount)) rows
        + total (fun r => within first day r && !r.check && !r.transfer && !decide (0 < flip owed r.amount)) rows
        + total (fun r => within first day r && !r.check && r.transfer) rows
        + total (fun r => within first day r && r.check) rows by
    rw [hs]; cases owed <;> simp [Accounts.flip] <;> omega
  induction rows with
  | nil => simp [total]
  | cons r rest ih =>
    simp only [total_cons, ih]
    have hr : (if isBooked day r then r.amount else 0)
        = (if decide (r.day < first) then r.amount else 0)
          + (if within first day r && !r.check && !r.transfer && decide (0 < flip owed r.amount) then r.amount else 0)
          + (if within first day r && !r.check && !r.transfer && !decide (0 < flip owed r.amount) then r.amount else 0)
          + (if within first day r && !r.check && r.transfer then r.amount else 0)
          + (if within first day r && r.check then r.amount else 0) := by
      unfold isBooked within
      by_cases h1 : r.day < first
      · have h2 : r.day ≤ day := by omega
        have h3 : ¬ first ≤ r.day := by omega
        simp [h1, h2, h3]
      · have h3 : first ≤ r.day := by omega
        by_cases h2 : r.day ≤ day
        · cases r.check <;> cases r.transfer <;>
            by_cases h4 : 0 < flip owed r.amount <;> simp [h1, h2, h3, h4]
        · simp [h1, h2, h3]
    omega

/-- What came in and what went out are never negative. -/
theorem period_parts_not_negative (owed : Bool) (opening first day : Int) (rows : List Row) :
    0 ≤ (period owed opening first day rows).inflow
      ∧ 0 ≤ (period owed opening first day rows).outflow := by
  simp only [period]
  induction rows with
  | nil => simp [total, flip_zero]
  | cons r rest ih =>
    obtain ⟨h1, h2⟩ := ih
    simp only [total_cons, flip_add]
    generalize hm : (within first day r && !r.check && !r.transfer) = m
    have hz := flip_zero owed
    constructor
    · by_cases h4 : 0 < Accounts.flip owed r.amount <;> cases m <;>
        simp only [h4, decide_true, decide_false, Bool.and_true, Bool.and_false,
          Bool.false_eq_true, ite_true, ite_false] <;> omega
    · by_cases h4 : 0 < Accounts.flip owed r.amount <;> cases m <;>
        simp only [h4, decide_true, decide_false, Bool.not_true, Bool.not_false, Bool.and_true,
          Bool.and_false, Bool.false_eq_true, ite_true, ite_false] <;> omega

/-! ### 2. Booking the difference, and finishing -/

/-- The entry `AdjustToStatement` books: on the day, ticked. -/
def adjustment (owed : Bool) (opening day stated : Int) (rows : List Row) : Row :=
  ⟨day, correction owed (flip owed (cleared owed opening day rows)) stated, true, false, false⟩

/-- **After booking the difference the statement matches.** -/
theorem adjustment_matches (owed : Bool) (opening day stated : Int) (rows : List Row) :
    difference owed opening day stated (rows ++ [adjustment owed opening day stated rows]) = 0 := by
  have hr : isTicked day (adjustment owed opening day stated rows) = true := by
    simp [isTicked, adjustment]
  have ht : total (isTicked day) (rows ++ [adjustment owed opening day stated rows])
      = total (isTicked day) rows + (adjustment owed opening day stated rows).amount := by
    rw [total_append, total_cons, hr]; simp [total]
  unfold difference cleared balance
  rw [ht]
  unfold adjustment correction cleared balance
  cases owed <;> simp [Accounts.flip] <;> omega

/-- What finishing leaves: the corrections up to the day are gone. -/
def finish (day : Int) (rows : List Row) : List Row := rows.filter fun r => !isCheck day r

theorem total_filter_not (p q : Row → Bool) (rows : List Row) :
    total p (rows.filter fun r => !q r) = total (fun r => p r && !q r) rows := by
  induction rows with
  | nil => simp [total]
  | cons r rest ih => cases hq : q r <;> simp [List.filter_cons, hq, total_cons, ih]

/-- **A match that was finished with nothing open leaves the account at the balance of the
statement**, on the day of the statement, whatever corrections stood in for it before. -/
theorem finished_shows_the_statement (owed : Bool) (opening day stated : Int) (rows : List Row)
    (hm : difference owed opening day stated rows = 0)
    (hn : ∀ r ∈ rows, isOpen day r = false) :
    balance owed opening (isBooked day) (finish day rows) = stated := by
  have h := ifAll_is_the_plain_balance owed opening day stated rows
  unfold differenceIfAll outstanding at h
  rw [hm, total_none _ _ hn] at h
  have hp : total (isBooked day) (finish day rows) = total (isPlain day) rows := by
    unfold finish
    rw [total_filter_not]
    congr 1
    funext r
    unfold isBooked isCheck isPlain
    cases r.check <;> cases decide (r.day ≤ day) <;> rfl
  unfold balance at h ⊢
  rw [hp]
  cases owed <;> simp [Accounts.flip] at h ⊢ <;> omega

/-! ### 3. Setting a balance -/

/-- What `correct` books: the difference to the balance without any correction. -/
def entry (owed : Bool) (opening day target : Int) (rows : List Row) : Int :=
  correction owed (opening + total (isPlain day) rows) target

/-- The rows after setting a balance: no earlier correction is left, and the new one is there when
there is something to correct. -/
def set (owed : Bool) (opening day target : Int) (rows : List Row) : List Row :=
  let plain := rows.filter fun r => !r.check
  let amount := entry owed opening day target rows
  if amount = 0 then plain else plain ++ [⟨day, amount, false, true, false⟩]

theorem total_set (owed : Bool) (opening day target on : Int) (rows : List Row) (h : day ≤ on) :
    total (isBooked on) (set owed opening day target rows)
      = total (isPlain on) rows + entry owed opening day target rows := by
  have hp : total (isBooked on) (rows.filter fun r => !r.check) = total (isPlain on) rows := by
    rw [total_filter_not]
    congr 1
    funext r
    unfold isBooked isPlain
    cases r.check <;> cases decide (r.day ≤ on) <;> rfl
  unfold set
  dsimp only
  split
  · rename_i h0; rw [hp, h0]; omega
  · rw [total_append, hp, total_cons]; simp [isBooked, h, total]

/-- **After setting a balance the account shows it on that day**, whatever corrections were there
before, earlier or later ones. -/
theorem set_shows_the_target (owed : Bool) (opening day target : Int) (rows : List Row) :
    balance owed opening (isBooked day) (set owed opening day target rows) = target := by
  unfold balance
  rw [total_set _ _ _ _ _ _ (Int.le_refl day)]
  unfold entry
  rw [show opening + (total (isPlain day) rows + correction owed (opening + total (isPlain day) rows) target)
      = (opening + total (isPlain day) rows) + correction owed (opening + total (isPlain day) rows) target by omega]
  exact correction_reaches _ _ _

/-- **On a later day it shows that balance and what was recorded since.** -/
theorem set_then_goes_on (owed : Bool) (opening day target on : Int) (rows : List Row)
    (h : day ≤ on) :
    balance owed opening (isBooked on) (set owed opening day target rows)
      = target + flip owed (total (isPlain on) rows - total (isPlain day) rows) := by
  have hd := set_shows_the_target owed opening day target rows
  unfold balance at hd ⊢
  rw [total_set _ _ _ _ _ _ (Int.le_refl day)] at hd
  rw [total_set _ _ _ _ _ _ h]
  cases owed <;> simp [Accounts.flip] at hd ⊢ <;> omega

/-- Setting the same balance again changes nothing. -/
theorem set_twice (owed : Bool) (opening day target : Int) (rows : List Row) :
    set owed opening day target (set owed opening day target rows) = set owed opening day target rows := by
  have hf : (set owed opening day target rows).filter (fun r => !r.check) = rows.filter fun r => !r.check := by
    unfold set
    dsimp only
    split <;> simp [List.filter_append, List.filter_filter]
  have ht : total (isPlain day) (set owed opening day target rows) = total (isPlain day) rows := by
    have hq (l : List Row) : total (isPlain day) l = total (isBooked day) (l.filter fun r => !r.check) := by
      rw [total_filter_not]
      congr 1
      funext r
      unfold isBooked isPlain
      cases r.check <;> cases decide (r.day ≤ day) <;> rfl
    rw [hq, hf, ← hq]
  have he : entry owed opening day target (set owed opening day target rows) = entry owed opening day target rows := by
    unfold entry; rw [ht]
  rw [set.eq_1 owed opening day target (set owed opening day target rows), hf, he]
  rfl

/-! ### 4. A transfer -/

/-- The day on which both sides are shown. -/
def shownOn (today day : Int) : Int := max today day

structure Side where
  before : Int
  change : Int
  after : Int
  deriving Repr, DecidableEq

def side (owed : Bool) (opening on : Int) (rows added : List Row) : Side :=
  let before := balance owed opening (isBooked on) rows
  let after := balance owed opening (isBooked on) (rows ++ added)
  ⟨before, after - before, after⟩

def moved (day amount : Int) : Row := ⟨day, amount, false, false, true⟩
def feeRow (day amount : Int) : Row := ⟨day, amount, false, false, false⟩

def from' (owed : Bool) (opening today day amount fee : Int) (rows : List Row) : Side :=
  side owed opening (shownOn today day) rows
    (moved day (leaving owed amount) :: if fee = 0 then [] else [feeRow day (leaving owed fee)])

def to' (owed : Bool) (opening today day received : Int) (rows : List Row) : Side :=
  side owed opening (shownOn today day) rows [moved day (arriving owed received)]

/-- **The side that gives shows less by the amount and the fee**, also for a transfer on a day to come
and for a debt, whichever way it is stored. -/
theorem from_shows_amount_and_fee (owed : Bool) (opening today day amount fee : Int) (rows : List Row) :
    (from' owed opening today day amount fee rows).change = -(amount + fee) := by
  have hd : day ≤ shownOn today day := by unfold shownOn; omega
  unfold from' side balance
  by_cases hf : fee = 0
  · simp only [hf, ite_true, total_append, total_cons, moved, isBooked, hd, decide_true]
    cases owed <;> simp [Accounts.flip, leaving, total] <;> omega
  · simp only [hf, ite_false, total_append, total_cons, moved, feeRow, isBooked, hd, decide_true]
    cases owed <;> simp [Accounts.flip, leaving, total] <;> omega

/-- **The side that receives shows more by what arrives.** -/
theorem to_shows_what_arrives (owed : Bool) (opening today day received : Int) (rows : List Row) :
    (to' owed opening today day received rows).change = received := by
  have hd : day ≤ shownOn today day := by unfold shownOn; omega
  unfold to' side balance
  simp only [total_append, total_cons, moved, isBooked, hd, decide_true]
  cases owed <;> simp [Accounts.flip, arriving, total] <;> omega

/-- Within one currency only the fee is gone. -/
theorem transfer_loses_only_the_fee (fromOwed toOwed : Bool) (fromOpening toOpening today day amount fee : Int)
    (fromRows toRows : List Row) :
    (from' fromOwed fromOpening today day amount fee fromRows).change
      + (to' toOwed toOpening today day amount toRows).change = -fee := by
  rw [from_shows_amount_and_fee, to_shows_what_arrives]; omega

end CashFlux.AccountPages
