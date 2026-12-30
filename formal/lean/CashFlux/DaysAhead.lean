/-
SPDX-License-Identifier: MIT

Three rules of the days ahead for debts and automatic transfers:
1. Order within a day (`SameDay`): on one day, an autopost bill runs first, then a transfer to the
   debt, and then a manual bill (`OnTheirDays` in internal/repay/ahead.go).
2. Loan interest ahead (`LoanAhead`): the first payment of a month books the interest elapsed since
   the previous payment month; a second payment in the same month books none (`OnTheirDays` +
   `previewAdded` in internal/repay).
3. End of a workflow (`WorkflowStop`): bill-triggered moves whose autopost debt bill vanishes are
   dropped one due date at a time until a fixed point (`Book.started` in
   internal/kernelread/dues/automatic.go).
-/
import CashFlux.Loans

namespace CashFlux.DaysAhead
open CashFlux.Amortize CashFlux.Loans

/-! ## 1. Order within a day -/

/-- Outcome of one day on a debt when an autopost bill, a transfer, and a manual bill share the day. -/
structure SameDayResult where
  autoPaid : Nat
  manPaid : Nat
  owed : Nat
  deriving Repr, DecidableEq

/-- On one day, `OnTheirDays` books autopost bills first, then arriving transfers, then manual bills.
Transfers lower remaining owed and also count toward same-month manual bills, but never toward
autopost bills. -/
def sameDay (owed autoAsk xfer manAsk : Nat) : SameDayResult :=
  let autoPaid := min autoAsk owed
  let owed1 := owed - autoPaid
  let owed2 := owed1 - xfer
  let manPaid := min (manAsk - xfer) owed2
  let owed3 := owed2 - manPaid
  ⟨autoPaid, manPaid, owed3⟩

/-- **An autopost bill never sees a same-day transfer.** -/
theorem sameDay_auto_ignores_transfer (owed autoAsk xfer1 xfer2 manAsk : Nat) :
    (sameDay owed autoAsk xfer1 manAsk).autoPaid = (sameDay owed autoAsk xfer2 manAsk).autoPaid := by
  rfl

/-- **No cent is lost and none counts twice within a day.** -/
theorem sameDay_conserves (owed autoAsk xfer manAsk : Nat) :
    let r := sameDay owed autoAsk xfer manAsk
    r.autoPaid + min xfer (owed - r.autoPaid) + r.manPaid + r.owed = owed := by
  simp only [sameDay]
  omega

/-- **A manual bill never asks for more than what the same-day transfer and remaining debt leave.** -/
theorem sameDay_man_le (owed autoAsk xfer manAsk : Nat) :
    let r := sameDay owed autoAsk xfer manAsk
    r.manPaid ≤ manAsk - xfer ∧ r.manPaid ≤ owed - r.autoPaid - xfer := by
  simp only [sameDay]
  omega

/-- **A larger same-day transfer never increases the manual bill or the ending debt.** -/
theorem sameDay_more_transfer_never_raises (owed autoAsk manAsk : Nat) {x1 x2 : Nat} (h : x1 ≤ x2) :
    (sameDay owed autoAsk x2 manAsk).manPaid ≤ (sameDay owed autoAsk x1 manAsk).manPaid ∧
    (sameDay owed autoAsk x2 manAsk).owed ≤ (sameDay owed autoAsk x1 manAsk).owed := by
  simp only [sameDay]
  omega

/-- Concrete witness that autopost before transfer matters: owed 100, autopost 60, transfer 50,
manual 70 leaves autopost at 60 (not 50) and manual at 0. -/
example : sameDay 100 60 50 70 = ⟨60, 0, 0⟩ := by decide

/-! ## 2. Loan interest in the days ahead -/

/-- One future month of a loan: an optional transfer earlier in the month (`xferBefore`) and a bill
(`billAsk`, autopost or manual). Months are strictly increasing (`month > prev`). -/
structure LoanMonth where
  month : Nat
  xferBefore : Nat
  billAsk : Nat
  autopost : Bool
  deriving Repr, DecidableEq

/-- State of a loan as future months are stepped through. `prev` is the last calendar month in
which a payment (or opening balance) anchored interest. -/
structure LoanState where
  owed : Nat
  prev : Nat
  deriving Repr, DecidableEq

/-- Output of stepping a loan through one month. -/
structure LoanStep where
  interestFirst : Nat
  interestSecond : Nat
  appliedXfer : Nat
  billPaid : Nat
  next : LoanState
  deriving Repr, DecidableEq

/-- Steps a loan through one month at monthly rate `rate / 120000` (APR in hundredths of a percent).
If `xferBefore > 0`, interest for `m.month - s.prev` months is booked on the transfer day and no
second interest is booked on the bill day. Otherwise interest is booked on the bill day when the
bill actually pays something (`billPaid > 0`), and the payoff cap includes that interest. -/
def loanStep (rate : Nat) (s : LoanState) (m : LoanMonth) : LoanStep :=
  let elapsed := m.month - s.prev
  if m.xferBefore > 0 then
    let i1 := since rate 120000 elapsed s.owed
    let due1 := s.owed + i1
    let appliedXfer := min m.xferBefore due1
    let owed1 := due1 - appliedXfer
    let ask := if m.autopost then m.billAsk else m.billAsk - m.xferBefore
    let billPaid := min ask owed1
    let owed2 := owed1 - billPaid
    ⟨i1, 0, appliedXfer, billPaid, ⟨owed2, m.month⟩⟩
  else
    let i := since rate 120000 elapsed s.owed
    let due := s.owed + i
    let billPaid := min m.billAsk due
    if billPaid > 0 then
      ⟨i, 0, 0, billPaid, ⟨due - billPaid, m.month⟩⟩
    else
      ⟨0, 0, 0, 0, s⟩

/-- **Interest is never booked twice in one calendar month.** -/
theorem loanStep_interest_once (rate : Nat) (s : LoanState) (m : LoanMonth) :
    (loanStep rate s m).interestSecond = 0 := by
  simp only [loanStep]
  split
  · rfl
  · split <;> rfl

/-- **Conservation for a single loan month:** starting debt plus booked interest equals ending debt
plus applied transfer and bill payment. -/
theorem loanStep_conserves (rate : Nat) (s : LoanState) (m : LoanMonth) :
    let r := loanStep rate s m
    s.owed + r.interestFirst + r.interestSecond = r.next.owed + r.appliedXfer + r.billPaid := by
  simp only [loanStep]
  split
  · simp only; omega
  · split <;> simp only <;> omega

/-- **A paid-off loan charges zero interest and asks for zero.** -/
theorem loanStep_zero_owed (rate prev : Nat) (m : LoanMonth) :
    let r := loanStep rate ⟨0, prev⟩ m
    r.interestFirst = 0 ∧ r.billPaid = 0 ∧ r.next.owed = 0 := by
  have hz : since rate 120000 (m.month - prev) 0 = 0 := by
    simp [since, roundNat]
  simp only [loanStep, hz]
  split
  · simp
  · simp

/-- **A loan bill never exceeds its scheduled amount, and a manual bill subtracts same-month transfers.** -/
theorem loanStep_bill_le (rate : Nat) (s : LoanState) (m : LoanMonth) :
    let r := loanStep rate s m
    r.billPaid ≤ m.billAsk ∧ (m.autopost = false → r.billPaid ≤ m.billAsk - m.xferBefore) := by
  simp only [loanStep]
  split
  · cases m.autopost <;> simp only [Bool.false_eq_true, ↓reduceIte]
    · exact ⟨by omega, fun _ => by omega⟩
    · exact ⟨by omega, fun h => absurd h (by decide)⟩
  · split <;> simp only <;> omega

/-- Runs a loan forward across a list of months, returning each month's step and the final state. -/
def loanRun (rate : Nat) : LoanState → List LoanMonth → List LoanStep × LoanState
  | s, [] => ([], s)
  | s, m :: rest =>
    let step := loanStep rate s m
    let (more, last) := loanRun rate step.next rest
    (step :: more, last)

/-- **Conservation across any number of future loan months:** opening debt plus all booked interest
equals final debt plus all applied transfers and bill payments. -/
theorem loanRun_conserves (rate : Nat) (s : LoanState) (months : List LoanMonth) :
    let (steps, last) := loanRun rate s months
    s.owed + (steps.map LoanStep.interestFirst).sum =
      last.owed + (steps.map LoanStep.appliedXfer).sum + (steps.map LoanStep.billPaid).sum := by
  induction months generalizing s with
  | nil => simp [loanRun]
  | cons m rest ih =>
    have h1 := loanStep_conserves rate s m
    have h2 := loanStep_interest_once rate s m
    have hrest := ih (loanStep rate s m).next
    simp only [loanRun, List.map_cons, List.sum_cons] at hrest ⊢
    omega

/-! ## 3. End of a workflow in the days ahead (`dues.Book.started`) -/

/-- An automatic transfer in the days ahead. `day = 0` is today; `day > 0` is after today.
`bill = some (billID, due)` marks a move triggered by an autopost debt bill. -/
structure Move where
  day : Nat
  bill : Option (Nat × Nat)
  amount : Nat
  deriving Repr, DecidableEq

/-- First move in `moves` that waits on a future bill no longer present in `aheadWith(moves)`. -/
def findGone (present : List Move → Nat × Nat → Bool) (all : List Move) :
    List Move → Option (Nat × Nat)
  | [] => none
  | m :: rest =>
    match m.bill with
    | some key =>
      if m.day > 0 ∧ present all key = false then some key
      else findGone present all rest
    | none => findGone present all rest

/-- If `findGone` returns `some key`, then some element of the searched list has `bill = some key`. -/
theorem findGone_mem {present : List Move → Nat × Nat → Bool} {all xs : List Move}
    {key : Nat × Nat} (h : findGone present all xs = some key) :
    ∃ m ∈ xs, m.bill = some key ∧ m.day > 0 ∧ present all key = false := by
  induction xs with
  | nil => simp [findGone] at h
  | cons m rest ih =>
    unfold findGone at h
    cases hb : m.bill with
    | none =>
      simp only [hb] at h
      obtain ⟨x, hx, hxb, hxd, hxp⟩ := ih h
      exact ⟨x, List.mem_cons_of_mem m hx, hxb, hxd, hxp⟩
    | some k =>
      simp only [hb] at h
      split at h
      · rename_i hcond
        injection h with hk
        subst hk
        exact ⟨m, List.mem_cons_self, hb, hcond.1, hcond.2⟩
      · obtain ⟨x, hx, hxb, hxd, hxp⟩ := ih h
        exact ⟨x, List.mem_cons_of_mem m hx, hxb, hxd, hxp⟩

/-- If `findGone` returns `none`, no future bill-triggered move in the list waits on an absent bill. -/
theorem findGone_none {present : List Move → Nat × Nat → Bool} {all xs : List Move}
    (h : findGone present all xs = none) :
    ∀ m ∈ xs, ∀ key, m.bill = some key → m.day > 0 → present all key = true := by
  induction xs with
  | nil => intro _ hm; cases hm
  | cons m rest ih =>
    unfold findGone at h
    intro x hx key hxb hxd
    cases hx with
    | head =>
      simp only [hxb] at h
      split at h
      · cases h
      · rename_i hneg
        cases hp : present all key
        · exact absurd ⟨hxd, hp⟩ hneg
        · rfl
    | tail _ hmem =>
      cases hb : m.bill with
      | none =>
        simp only [hb] at h
        exact ih h x hmem key hxb hxd
      | some k =>
        simp only [hb] at h
        split at h
        · cases h
        · exact ih h x hmem key hxb hxd

/-- Filtering out a predicate that fails on at least one member strictly shrinks the list. -/
theorem length_filter_lt_of_exists {α : Type} (p : α → Bool) {xs : List α}
    (h : ∃ x ∈ xs, p x = false) : (xs.filter p).length < xs.length := by
  induction xs with
  | nil => obtain ⟨_, hx, _⟩ := h; cases hx
  | cons a rest ih =>
    obtain ⟨x, hx, hpx⟩ := h
    cases hx with
    | head =>
      simp only [List.filter_cons, hpx, Bool.false_eq_true, ↓reduceIte, List.length_cons]
      have := List.length_filter_le p rest
      omega
    | tail _ hmem =>
      have hlt := ih ⟨x, hmem, hpx⟩
      simp only [List.filter_cons, List.length_cons]
      split
      · simp only [List.length_cons]; omega
      · omega

/-- Runs up to `fuel` iterations of `Book.started`, dropping one vanished bill's moves per step. -/
def startedGo (present : List Move → Nat × Nat → Bool) : Nat → List Move → List Move
  | 0, moves => moves
  | fuel + 1, moves =>
    match findGone present moves moves with
    | none => moves
    | some key => startedGo present fuel (moves.filter (fun m => decide (m.bill ≠ some key)))

/-- `Book.started` in Lean: drops moves triggered by a future autopost debt bill that no longer
appears, one due date at a time. Each step removes at least one element, so `moves.length` steps
always reach the fixed point. -/
def started (present : List Move → Nat × Nat → Bool) (moves : List Move) : List Move :=
  startedGo present moves.length moves

/-- **Termination in at most `moves.length` steps:** whenever `fuel ≥ moves.length`, `startedGo`
reaches a true fixed point where `findGone` returns `none`. -/
theorem startedGo_fixed_point (present : List Move → Nat × Nat → Bool) :
    ∀ fuel moves, moves.length ≤ fuel →
      findGone present (startedGo present fuel moves) (startedGo present fuel moves) = none := by
  intro fuel
  induction fuel with
  | zero =>
    intro moves hle
    cases moves with
    | nil => rfl
    | cons _ _ => simp at hle
  | succ fuel ih =>
    intro moves hle
    unfold startedGo
    cases h : findGone present moves moves with
    | none => exact h
    | some key =>
      obtain ⟨m, hm, hmb, _, _⟩ := findGone_mem h
      have hlt := length_filter_lt_of_exists (fun x => decide (x.bill ≠ some key))
        ⟨m, hm, by simp [hmb]⟩
      exact ih _ (by omega)

/-- **No surviving future bill-triggered move waits on a vanished bill** (fixed point of `started`). -/
theorem started_fixed_point (present : List Move → Nat × Nat → Bool) (moves : List Move) :
    ∀ m ∈ started present moves, ∀ key, m.bill = some key → m.day > 0 →
      present (started present moves) key = true :=
  findGone_none (startedGo_fixed_point present moves.length moves (Nat.le_refl _))

/-- **Scheduled and round-up moves (`bill = none`) are never dropped.** -/
theorem startedGo_keeps_nonbill (present : List Move → Nat × Nat → Bool) :
    ∀ fuel moves {m : Move}, m ∈ moves → m.bill = none → m ∈ startedGo present fuel moves := by
  intro fuel
  induction fuel with
  | zero => intro _ _ hm _; exact hm
  | succ fuel ih =>
    intro moves m hm hb
    unfold startedGo
    cases findGone present moves moves with
    | none => exact hm
    | some key =>
      have hm' : m ∈ moves.filter (fun x => decide (x.bill ≠ some key)) := by
        simp [List.mem_filter, hm, hb]
      exact ih _ hm' hb

theorem started_keeps_nonbill (present : List Move → Nat × Nat → Bool) (moves : List Move)
    {m : Move} (hm : m ∈ moves) (hb : m.bill = none) : m ∈ started present moves :=
  startedGo_keeps_nonbill present moves.length moves hm hb

/-- **Moves on today (`day = 0`) are never dropped when no future move shares their key.** -/
theorem startedGo_keeps_today (present : List Move → Nat × Nat → Bool) :
    ∀ fuel moves {m : Move}, m ∈ moves → m.day = 0 →
      (∀ x ∈ moves, x.bill = m.bill → x.day = 0) → m ∈ startedGo present fuel moves := by
  intro fuel
  induction fuel with
  | zero => intro _ _ hm _ _; exact hm
  | succ fuel ih =>
    intro moves m hm h0 huniq
    unfold startedGo
    cases h : findGone present moves moves with
    | none => exact hm
    | some key =>
      obtain ⟨g, hgm, hgb, hgd, _⟩ := findGone_mem h
      have hne : m.bill ≠ some key := by
        intro heq
        have := huniq g hgm (hgb.trans heq.symm)
        omega
      have hm' : m ∈ moves.filter (fun x => decide (x.bill ≠ some key)) := by
        simp [List.mem_filter, hm, hne]
      exact ih _ hm' h0 (fun x hx => huniq x (List.mem_filter.mp hx).1)

theorem started_keeps_today (present : List Move → Nat × Nat → Bool) (moves : List Move)
    {m : Move} (hm : m ∈ moves) (h0 : m.day = 0)
    (huniq : ∀ x ∈ moves, x.bill = m.bill → x.day = 0) : m ∈ started present moves :=
  startedGo_keeps_today present moves.length moves hm h0 huniq

/-- Once `findGone` is `none`, any number of additional steps leaves the list unchanged. -/
theorem startedGo_of_none (present : List Move → Nat × Nat → Bool) (moves : List Move)
    (h : findGone present moves moves = none) : ∀ fuel, startedGo present fuel moves = moves
  | 0 => rfl
  | fuel + 1 => by simp [startedGo, h]

/-- **`started` is idempotent:** running it again on its result changes nothing. -/
theorem started_idempotent (present : List Move → Nat × Nat → Bool) (moves : List Move) :
    started present (started present moves) = started present moves :=
  startedGo_of_none present (started present moves)
    (startedGo_fixed_point present moves.length moves (Nat.le_refl _)) _

/-- Concrete multi-month debt simulation for `started`: a debt owing `owed` has a monthly autopost
bill of `autoAsk` on day `m * 10 + 5` (for `m = 1 .. months`), a bill-triggered workflow sending
`wfAmt` on each bill day (after the autopost bill, by `SameDay`), and optional scheduled transfers
on day `m * 10 + 1` (before the bill). Returns the bill amounts paid in months `1 .. months`. -/
def debtBillAmounts (owed autoAsk : Nat) (months : Nat) (moves : List Move) : List Nat :=
  let rec go (m : Nat) (rem : Nat) : Nat → List Nat
    | 0 => []
    | k + 1 =>
      let sched := (moves.filter (fun mv => mv.day = m * 10 + 1)).foldl (fun a mv => a + mv.amount) 0
      let rem1 := rem - sched
      let paid := min autoAsk rem1
      let rem2 := rem1 - paid
      let wf := (moves.filter (fun mv => mv.day = m * 10 + 5)).foldl (fun a mv => a + mv.amount) 0
      let rem3 := rem2 - wf
      paid :: go (m + 1) rem3 k
  go 1 owed months

/-- Predicate telling whether month `due`'s autopost bill still asks for more than zero. -/
def debtBillPresent (owed autoAsk months : Nat) (moves : List Move) (key : Nat × Nat) : Bool :=
  let amounts := debtBillAmounts owed autoAsk months moves
  match amounts[key.2 - 1]? with
  | some amt => amt > 0
  | none => false

/-- Runs `started` on a debt with monthly autopost bill `autoAsk`, bill-triggered transfer `wfAmt`,
and monthly scheduled transfer `schedAmt` (on day `m * 10 + 1`) across `months` months. -/
def startedDebt (owed autoAsk wfAmt schedAmt months : Nat) : List Move × List Nat :=
  let schedMoves : List Move :=
    if schedAmt = 0 then []
    else (List.range months).map fun i => ⟨(i + 1) * 10 + 1, none, schedAmt⟩
  let wfMoves : List Move :=
    (List.range months).map fun i => ⟨(i + 1) * 10 + 5, some (1, i + 1), wfAmt⟩
  let initial := schedMoves ++ wfMoves
  let kept := started (debtBillPresent owed autoAsk months) initial
  (kept, debtBillAmounts owed autoAsk months kept)

/-- Concrete check: owed 180, autopost bill 50, bill-triggered transfer 50, no scheduled transfer
over 4 months. Months 1 and 2 pay 50+50 and 50+30, paying the debt off; months 3 and 4 vanish and
their workflow moves are dropped. -/
example :
    let (kept, bills) := startedDebt 180 50 50 0 4
    kept.length = 2 ∧ bills = [50, 50, 0, 0] := by decide

end CashFlux.DaysAhead
