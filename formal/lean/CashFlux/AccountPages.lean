/-
SPDX-License-Identifier: MIT

What the pages of an account do before and after the formulas of `CashFlux.Accounts`: which rows
count, up to which day, which corrections are left out or replaced, and what a transfer shows.

1. Comparing with a statement (`compare`, `measure`, `period`): balance corrections are left out,
   rows after the day are left out, and a row counts once: ticked, open, or later.
2. Booking the difference and finishing (`AdjustToStatement`, `FinishReconciliation`): the
   corrections up to the day are taken away.
3. Setting a balance (`planCorrection`, `correct`, `provisional.Hold`): each day of which somebody said the
   balance has it, whatever is set for other days and whatever entries come later.
4. A transfer (`planTransfer`, `transferSide`): both sides are shown on the day of the transfer, or
   today when that is later.

Go: internal/kernel/accounts/statement.go, reconciling.go, balance.go, said.go,
transfer.go, internal/provisional/said.go.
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
  | cons r rest ih => cases hq : q r <;> simp [hq, total_cons, ih]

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

/-- Whether the statement agrees with the balance of its day from provisional corrections, so
those corrections stay as cleared statement adjustments instead of being deleted. -/
def keepsCorrection (owed : Bool) (opening day stated : Int) (rows : List Row) : Bool :=
  decide (total (isCheck day) rows ≠ 0) && decide (balance owed opening (isBooked day) rows = stated)

/-- What the ticked rows add up to when the statement keeps the provisional corrections. -/
def clearedKept (owed : Bool) (opening day : Int) (rows : List Row) : Int :=
  balance owed opening (fun r => isTicked day r || isCheck day r) rows

/-- `Reconciliation.Cleared`: includes provisional corrections up to `day` when `keepsCorrection`. -/
def clearedFor (owed : Bool) (opening day stated : Int) (rows : List Row) : Int :=
  if keepsCorrection owed opening day stated rows then
    clearedKept owed opening day rows
  else
    cleared owed opening day rows

def differenceFor (owed : Bool) (opening day stated : Int) (rows : List Row) : Int :=
  stated - clearedFor owed opening day stated rows

def differenceIfAllFor (owed : Bool) (opening day stated : Int) (rows : List Row) : Int :=
  differenceFor owed opening day stated rows - outstanding owed day rows

/-- What finishing leaves: when `keepsCorrection` holds, provisional corrections up to `day` stay
as cleared non-checkpoint adjustments; otherwise they are removed. -/
def finishFor (owed : Bool) (opening day stated : Int) (rows : List Row) : List Row :=
  if keepsCorrection owed opening day stated rows then
    rows.map fun r => if isCheck day r then { r with ticked := true, check := false } else r
  else
    finish day rows

theorem total_map_keep (day : Int) (rows : List Row) (p : Row → Bool) :
    total p (rows.map fun r => if isCheck day r then { r with ticked := true, check := false } else r)
      = total (fun r => p (if isCheck day r then { r with ticked := true, check := false } else r)) rows := by
  induction rows with
  | nil => simp [total]
  | cons r rest ih =>
    simp only [List.map_cons, total_cons, ih]
    by_cases hc : isCheck day r = true <;> simp [hc]

/-- **When the statement agrees with the balance from corrections, ticking every open row up to
`day` makes the statement match to the exact cent.** -/
theorem kept_ifAll_matches (owed : Bool) (opening day stated : Int) (rows : List Row)
    (hk : keepsCorrection owed opening day stated rows = true) :
    differenceIfAllFor owed opening day stated rows = 0 := by
  have hb : balance owed opening (isBooked day) rows = stated := by
    simp only [keepsCorrection, Bool.and_eq_true, decide_eq_true_eq] at hk
    exact hk.2
  have hsplit := total_split (fun r => isTicked day r || isCheck day r) (isOpen day) (isBooked day) rows (by
    intro r
    unfold isTicked isCheck isOpen isBooked
    cases r.check <;> cases r.ticked <;> cases decide (r.day ≤ day) <;> simp)
  unfold differenceIfAllFor differenceFor clearedFor clearedKept outstanding
  simp only [hk, ↓reduceIte]
  unfold balance at hb ⊢
  rw [← hb, hsplit]
  cases owed <;> simp [Accounts.flip] <;> omega

/-- **When a statement keeps provisional corrections, finishing leaves the balance of every day
(including today) completely unchanged.** -/
theorem kept_finish_preserves_every_day (owed : Bool) (opening day stated on : Int) (rows : List Row)
    (hk : keepsCorrection owed opening day stated rows = true) :
    balance owed opening (isBooked on) (finishFor owed opening day stated rows)
      = balance owed opening (isBooked on) rows := by
  unfold finishFor balance
  simp only [hk, ↓reduceIte, total_map_keep]
  congr 2
  congr 1
  funext r
  by_cases hc : isCheck day r = true <;> simp [hc, isBooked]

/-- **When a statement keeps provisional corrections and matches, the finished reconciliation holds**
(the kept corrections are cleared non-checkpoint rows whose sum with the ticked rows equals the statement). -/
theorem kept_finish_holds (owed : Bool) (opening day stated : Int) (rows : List Row)
    (hk : keepsCorrection owed opening day stated rows = true)
    (hm : differenceFor owed opening day stated rows = 0) :
    cleared owed opening day (finishFor owed opening day stated rows) = stated := by
  unfold differenceFor clearedFor clearedKept at hm
  simp only [hk, ↓reduceIte] at hm
  unfold cleared finishFor
  simp only [hk, ↓reduceIte]
  unfold balance at hm ⊢
  rw [total_map_keep]
  have hpred : (fun r => isTicked day (if isCheck day r then { r with ticked := true, check := false } else r))
      = (fun r => isTicked day r || isCheck day r) := by
    funext ⟨d, a, t, c, x⟩
    unfold isTicked isCheck
    cases c <;> cases t <;> cases hd : decide (d ≤ day) <;> simp [hd]
  rw [hpred]
  omega

/-! ### 3. Setting a balance -/

/-- Somebody said that the balance was `stated` at the end of `day`. -/
structure Said where
  day : Int
  stated : Int
  deriving DecidableEq, Repr

/-- The correction of a day is what is missing to the balance that was said for it. `booked` is what the corrections
of earlier days come to. -/
def missing (owed : Bool) (opening : Int) (rows : List Row) (booked : Int) (s : Said) : Int :=
  correction owed (opening + total (isPlain s.day) rows) s.stated - booked

/-- The corrections of an account (`provisional.Hold`): one for each day of which somebody said the balance, oldest
first, and none where nothing is missing. -/
def hold (owed : Bool) (opening : Int) (rows : List Row) : Int → List Said → List Row
  | _, [] => []
  | booked, s :: rest =>
    let amount := missing owed opening rows booked s
    let later := hold owed opening rows (booked + amount) rest
    if amount = 0 then later else ⟨s.day, amount, false, true, false⟩ :: later

/-- What is said for a day takes the place of what was said for it before (`provisional.With`). -/
def say (now : Said) : List Said → List Said
  | [] => [now]
  | s :: rest =>
    if s.day < now.day then s :: say now rest
    else if s.day = now.day then now :: rest
    else now :: s :: rest

/-- The rows of an account of which these balances were said. -/
def books (owed : Bool) (opening : Int) (rows : List Row) (said : List Said) : List Row :=
  (rows.filter fun r => !r.check) ++ hold owed opening rows 0 said

/-- Oldest first, and each day once. -/
def Sorted (said : List Said) : Prop := said.Pairwise fun a b => a.day < b.day

theorem hold_later (owed : Bool) (opening on : Int) (rows : List Row) (said : List Said) (booked : Int)
    (h : ∀ s ∈ said, on < s.day) : total (isBooked on) (hold owed opening rows booked said) = 0 := by
  induction said generalizing booked with
  | nil => simp [hold, total]
  | cons s rest ih =>
    have hs := h s (List.mem_cons_self ..)
    have hr := ih (booked + missing owed opening rows booked s) fun x hx => h x (List.mem_cons_of_mem _ hx)
    simp only [hold]
    split
    · exact hr
    · rw [total_cons, hr]; simp [isBooked]; omega

/-- The corrections up to a day come to what is missing on the last day before it that somebody named. -/
theorem hold_through (owed : Bool) (opening on : Int) (rows : List Row) (said : List Said) (booked : Int) (s : Said)
    (ho : Sorted said) (hs : s ∈ said) (hd : s.day ≤ on) (hl : ∀ x ∈ said, x.day ≤ on → x.day ≤ s.day) :
    total (isBooked on) (hold owed opening rows booked said) = missing owed opening rows booked s := by
  induction said generalizing booked with
  | nil => cases hs
  | cons first rest ih =>
    obtain ⟨hf, hr⟩ := List.pairwise_cons.mp ho
    have hsum : total (isBooked on) (hold owed opening rows booked (first :: rest))
        = (if first.day ≤ on then missing owed opening rows booked first else 0)
          + total (isBooked on) (hold owed opening rows (booked + missing owed opening rows booked first) rest) := by
      simp only [hold]
      split
      · rename_i h0; rw [h0]; simp
      · rw [total_cons]; simp [isBooked]
    rw [hsum]
    rcases List.mem_cons.mp hs with rfl | hin
    · rw [ite_eq_left hd, hold_later _ _ _ _ _ _ fun x hx => ?_]
      · omega
      · have h1 := hf x hx
        by_cases h2 : x.day ≤ on
        · have := hl x (List.mem_cons_of_mem _ hx) h2; omega
        · omega
    · have h1 := hf s hin
      rw [ite_eq_left (by omega), ih _ hr hin fun x hx => hl x (List.mem_cons_of_mem _ hx)]
      unfold missing; omega

theorem total_books (owed : Bool) (opening on : Int) (rows : List Row) (said : List Said) :
    total (isBooked on) (books owed opening rows said)
      = total (isPlain on) rows + total (isBooked on) (hold owed opening rows 0 said) := by
  unfold books
  rw [total_append, total_filter_not]
  congr 2
  funext r
  unfold isBooked isPlain
  cases r.check <;> cases decide (r.day ≤ on) <;> rfl

/-- **After a day of which the balance was said, the account shows that balance and what was recorded since**, up to
the next day that somebody named. -/
theorem goes_on (owed : Bool) (opening on : Int) (rows : List Row) (said : List Said) (s : Said)
    (ho : Sorted said) (hs : s ∈ said) (hd : s.day ≤ on) (hl : ∀ x ∈ said, x.day ≤ on → x.day ≤ s.day) :
    balance owed opening (isBooked on) (books owed opening rows said)
      = s.stated + flip owed (total (isPlain on) rows - total (isPlain s.day) rows) := by
  unfold balance
  rw [total_books, hold_through owed opening on rows said 0 s ho hs hd hl]
  unfold missing correction
  cases owed <;> simp [Accounts.flip] <;> omega

/-- **Each day of which somebody said the balance has exactly that balance.** It holds for whatever rows, so also when
entries arrive later that a correction stood in for. -/
theorem said_holds (owed : Bool) (opening : Int) (rows : List Row) (said : List Said) (s : Said)
    (ho : Sorted said) (hs : s ∈ said) :
    balance owed opening (isBooked s.day) (books owed opening rows said) = s.stated := by
  rw [goes_on owed opening s.day rows said s ho hs (Int.le_refl _) fun _ _ h => h]
  simp [flip_zero]

theorem mem_say (now s : Said) (said : List Said) (h : s ∈ say now said) : s = now ∨ s ∈ said := by
  induction said with
  | nil => simp [say] at h; exact Or.inl h
  | cons first rest ih =>
    simp only [say] at h
    split at h
    · rcases List.mem_cons.mp h with rfl | h
      · simp
      · rcases ih h with h | h <;> simp [h]
    · split at h
      · rcases List.mem_cons.mp h with rfl | h <;> simp_all
      · rcases List.mem_cons.mp h with rfl | h
        · simp
        · exact Or.inr h

theorem say_sorted (now : Said) (said : List Said) (ho : Sorted said) : Sorted (say now said) := by
  induction said with
  | nil => simp [say, Sorted]
  | cons first rest ih =>
    obtain ⟨hf, hr⟩ := List.pairwise_cons.mp ho
    simp only [say]
    split
    · refine List.pairwise_cons.mpr ⟨fun x hx => ?_, ih hr⟩
      rcases mem_say now x rest hx with rfl | hx
      · assumption
      · exact hf x hx
    · split
      · refine List.pairwise_cons.mpr ⟨fun x hx => ?_, hr⟩
        have := hf x hx; omega
      · refine List.pairwise_cons.mpr ⟨fun x hx => ?_, ho⟩
        rcases List.mem_cons.mp hx with rfl | hx
        · omega
        · have := hf x hx; omega

theorem now_said (now : Said) (said : List Said) : now ∈ say now said := by
  induction said with
  | nil => simp [say]
  | cons first rest ih =>
    simp only [say]
    split
    · simp [ih]
    · split <;> simp

theorem others_said (now s : Said) (said : List Said) (hs : s ∈ said) (hd : s.day ≠ now.day) : s ∈ say now said := by
  induction said with
  | nil => cases hs
  | cons first rest ih =>
    simp only [say]
    rcases List.mem_cons.mp hs with rfl | hin
    · split <;> simp
    · split
      · exact List.mem_cons_of_mem _ (ih hin)
      · split <;> simp [hin]

/-- **After setting a balance the account shows it on that day.** -/
theorem set_shows_the_target (owed : Bool) (opening : Int) (rows : List Row) (said : List Said) (now : Said)
    (ho : Sorted said) :
    balance owed opening (isBooked now.day) (books owed opening rows (say now said)) = now.stated :=
  said_holds owed opening rows _ now (say_sorted now said ho) (now_said now said)

/-- **Every other day of which somebody said the balance keeps it**, earlier and later ones. -/
theorem set_keeps_the_others (owed : Bool) (opening : Int) (rows : List Row) (said : List Said) (now s : Said)
    (ho : Sorted said) (hs : s ∈ said) (hd : s.day ≠ now.day) :
    balance owed opening (isBooked s.day) (books owed opening rows (say now said)) = s.stated :=
  said_holds owed opening rows _ s (say_sorted now said ho) (others_said now s said hs hd)

/-- **From the next day on that somebody named nothing changes**: `s` is the last one up to `on`, and later than the
day that is set. -/
theorem set_ends_at_the_next (owed : Bool) (opening on : Int) (rows : List Row) (said : List Said) (now s : Said)
    (ho : Sorted said) (hs : s ∈ said) (hn : now.day < s.day) (hd : s.day ≤ on)
    (hl : ∀ x ∈ said, x.day ≤ on → x.day ≤ s.day) :
    balance owed opening (isBooked on) (books owed opening rows (say now said))
      = balance owed opening (isBooked on) (books owed opening rows said) := by
  rw [goes_on owed opening on rows said s ho hs hd hl,
    goes_on owed opening on rows (say now said) s (say_sorted now said ho) (others_said now s said hs (by omega)) hd]
  intro x hx hon
  rcases mem_say now x said hx with rfl | hx
  · omega
  · exact hl x hx hon

/-- **Setting a day again takes the place of what was said for it**, so the first time leaves nothing behind. -/
theorem set_again (now again : Said) (said : List Said) (hd : now.day = again.day) :
    say again (say now said) = say again said := by
  induction said with
  | nil => simp [say, hd]
  | cons first rest ih =>
    by_cases h1 : first.day < now.day
    · simp [say, h1, ← hd, ih]
    · by_cases h2 : first.day = now.day
      · simp [say, ← hd, h2]
      · simp [say, ← hd, h1, h2]

/-- What an earlier version of the app kept: only the corrections. The day of each had the balance that the rows gave. -/
def heard (owed : Bool) (opening : Int) (rows : List Row) : List Said :=
  (rows.filter fun r => r.check).foldl
    (fun said r => say ⟨r.day, balance owed opening (isBooked r.day) rows⟩ said) []

/-! ### 4. A transfer -/

/-- The day on which both sides are shown. -/
def shownOn (today day : Int) : Int := max today day

structure Side where
  before : Int
  change : Int
  after : Int
  deriving Repr, DecidableEq

/-- What is recorded for the very day of which somebody said the balance comes on top of that: it happened after they
had looked. -/
def onTop (owed : Bool) (added : List Row) (s : Said) : Said :=
  ⟨s.day, s.stated + flip owed (total (fun r => decide (r.day = s.day)) added)⟩

/-- An account before and after rows are added (`transferSide`). `said` is what somebody said about its balance, and the
corrections follow the rows (`provisional.Follow`). -/
def side (owed : Bool) (opening on : Int) (said : List Said) (rows added : List Row) : Side :=
  let before := balance owed opening (isBooked on) (books owed opening rows said)
  let after := balance owed opening (isBooked on) (books owed opening (rows ++ added) (said.map (onTop owed added)))
  ⟨before, after - before, after⟩

def moved (day amount : Int) : Row := ⟨day, amount, false, false, true⟩
def feeRow (day amount : Int) : Row := ⟨day, amount, false, false, false⟩

def from' (owed : Bool) (opening today day amount fee : Int) (said : List Said) (rows : List Row) : Side :=
  side owed opening (shownOn today day) said rows
    (moved day (leaving owed amount) :: if fee = 0 then [] else [feeRow day (leaving owed fee)])

def to' (owed : Bool) (opening today day received : Int) (said : List Said) (rows : List Row) : Side :=
  side owed opening (shownOn today day) said rows [moved day (arriving owed received)]

/-- The rows are for one day, and none of them is a correction. -/
def Recorded (day : Int) (added : List Row) : Prop := ∀ r ∈ added, r.day = day ∧ r.check = false

theorem recorded_through (day on : Int) (added : List Row) (h : Recorded day added) :
    total (isPlain on) added = if day ≤ on then total (fun _ => true) added else 0 := by
  induction added with
  | nil => simp [total]
  | cons r rest ih =>
    obtain ⟨hd, hc⟩ := h r (List.mem_cons_self ..)
    rw [total_cons, ih fun x hx => h x (List.mem_cons_of_mem _ hx), total_cons]
    simp only [isPlain, hd, hc]
    by_cases hon : day ≤ on <;> simp [hon]

theorem recorded_on (day on : Int) (added : List Row) (h : Recorded day added) :
    total (fun r => decide (r.day = on)) added = if day = on then total (fun _ => true) added else 0 := by
  induction added with
  | nil => simp [total]
  | cons r rest ih =>
    obtain ⟨hd, _⟩ := h r (List.mem_cons_self ..)
    rw [total_cons, ih fun x hx => h x (List.mem_cons_of_mem _ hx), total_cons]
    simp only [hd]
    by_cases hon : day = on <;> simp [hon]

theorem onTop_sorted (owed : Bool) (added : List Row) (said : List Said) (ho : Sorted said) :
    Sorted (said.map (onTop owed added)) := by
  unfold Sorted at *
  rw [List.pairwise_map]
  exact ho

/-- **What is recorded for a day before one of which somebody said the balance does not move the account from there on.**
`s` is the last such day up to the one on which the account is shown. What is recorded for that day or later moves it. -/
theorem side_after_a_said_day (owed : Bool) (opening on day : Int) (said : List Said) (rows added : List Row) (s : Said)
    (ho : Sorted said) (hs : s ∈ said) (hd : s.day ≤ on) (hl : ∀ x ∈ said, x.day ≤ on → x.day ≤ s.day)
    (ha : Recorded day added) (hday : day ≤ on) :
    (side owed opening on said rows added).change
      = if day < s.day then 0 else flip owed (total (fun _ => true) added) := by
  have hafter := goes_on owed opening on (rows ++ added) (said.map (onTop owed added)) (onTop owed added s)
    (onTop_sorted owed added said ho) (List.mem_map_of_mem hs) hd (by
      intro x hx hon
      obtain ⟨y, hy, rfl⟩ := List.mem_map.mp hx
      exact hl y hy hon)
  have hbefore := goes_on owed opening on rows said s ho hs hd hl
  simp only [side, hafter, hbefore, onTop, total_append]
  rw [recorded_through day on added ha, recorded_through day s.day added ha, recorded_on day s.day added ha]
  by_cases h1 : day < s.day
  · have h2 : day ≤ s.day := by omega
    have h3 : day ≠ s.day := by omega
    cases owed <;> simp [Accounts.flip, h1, h2, h3, hday] <;> omega
  · by_cases h2 : day = s.day
    · subst h2
      cases owed <;> simp [Accounts.flip, hday] <;> omega
    · have h3 : ¬ day ≤ s.day := by omega
      cases owed <;> simp [Accounts.flip, h1, h2, h3, hday] <;> omega

/-- While nobody said a balance up to the day on which the account is shown, what is recorded moves it. -/
theorem side_without_a_said_day (owed : Bool) (opening on day : Int) (said : List Said) (rows added : List Row)
    (hn : ∀ s ∈ said, on < s.day) (ha : Recorded day added) (hday : day ≤ on) :
    (side owed opening on said rows added).change = flip owed (total (fun _ => true) added) := by
  have hm : ∀ s ∈ said.map (onTop owed added), on < s.day := by
    intro x hx
    obtain ⟨y, hy, rfl⟩ := List.mem_map.mp hx
    exact hn y hy
  simp only [side, balance, total_books, hold_later _ _ _ _ _ _ hn, hold_later _ _ _ _ _ _ hm, total_append]
  rw [recorded_through day on added ha]
  cases owed <;> simp [Accounts.flip, hday] <;> omega

theorem leaving_recorded (owed : Bool) (day amount fee : Int) :
    Recorded day (moved day (leaving owed amount) :: if fee = 0 then [] else [feeRow day (leaving owed fee)]) := by
  intro r hr
  by_cases hf : fee = 0 <;> simp [hf, moved, feeRow] at hr ⊢ <;> rcases hr with h | h <;> simp_all

theorem leaving_total (owed : Bool) (day amount fee : Int) :
    flip owed (total (fun _ => true) (moved day (leaving owed amount) :: if fee = 0 then [] else [feeRow day (leaving owed fee)]))
      = -(amount + fee) := by
  by_cases hf : fee = 0
  · cases owed <;> simp [hf, total, moved, Accounts.flip, leaving]
  · cases owed <;> simp [hf, total, moved, feeRow, Accounts.flip, leaving] <;> omega

/-- **The side that gives shows less by the amount and the fee**, also for a transfer on a day to come
and for a debt, whichever way it is stored, while nobody said the balance of a later day. -/
theorem from_shows_amount_and_fee (owed : Bool) (opening today day amount fee : Int) (said : List Said) (rows : List Row)
    (hn : ∀ s ∈ said, shownOn today day < s.day) :
    (from' owed opening today day amount fee said rows).change = -(amount + fee) := by
  have hd : day ≤ shownOn today day := by unfold shownOn; omega
  unfold from'
  rw [side_without_a_said_day owed opening _ day said rows _ hn (leaving_recorded owed day amount fee) hd, leaving_total]

/-- **And it stays as it is when the balance of a later day was said**: the money had left by then. -/
theorem from_stays_after_a_said_day (owed : Bool) (opening today day amount fee : Int) (said : List Said) (rows : List Row)
    (s : Said) (ho : Sorted said) (hs : s ∈ said) (hd : s.day ≤ shownOn today day)
    (hl : ∀ x ∈ said, x.day ≤ shownOn today day → x.day ≤ s.day) (hday : day < s.day) :
    (from' owed opening today day amount fee said rows).change = 0 := by
  unfold from'
  rw [side_after_a_said_day owed opening _ day said rows _ s ho hs hd hl (leaving_recorded owed day amount fee) (by omega)]
  simp [hday]

/-- **The side that receives shows more by what arrives.** -/
theorem to_shows_what_arrives (owed : Bool) (opening today day received : Int) (said : List Said) (rows : List Row)
    (hn : ∀ s ∈ said, shownOn today day < s.day) :
    (to' owed opening today day received said rows).change = received := by
  have hd : day ≤ shownOn today day := by unfold shownOn; omega
  unfold to'
  rw [side_without_a_said_day owed opening _ day said rows _ hn (by intro r hr; simp_all [moved]) hd]
  cases owed <;> simp [Accounts.flip, arriving, total, moved]

/-- Within one currency only the fee is gone. -/
theorem transfer_loses_only_the_fee (fromOwed toOwed : Bool) (fromOpening toOpening today day amount fee : Int)
    (fromRows toRows : List Row) :
    (from' fromOwed fromOpening today day amount fee [] fromRows).change
      + (to' toOwed toOpening today day amount [] toRows).change = -fee := by
  rw [from_shows_amount_and_fee _ _ _ _ _ _ _ _ (by simp), to_shows_what_arrives _ _ _ _ _ _ _ (by simp)]; omega

end CashFlux.AccountPages
