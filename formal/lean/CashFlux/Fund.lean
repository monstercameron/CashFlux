/-
SPDX-License-Identifier: MIT

What a budget puts aside for a bill that comes four times a year, twice or once: a fund that is worked out month by
month from what the bill was in each of them. Over the life of the bill the budgets count exactly what was paid for
it, and nothing that happens later changes a month that is over.
Go: internal/smoothing/fund.go. The order of events is in formal/budgets/BillFund.tla.
-/
import CashFlux.Budgets

namespace CashFlux.Fund

/-! ### One month -/

/-- What one of `left` months takes of an amount that is missing: an equal share, rounded up. -/
def share (missing left : Nat) : Nat := (missing + (left - 1)) / left

/-- What the history of a bill says about one month. -/
structure Month where
  /-- What the due days of this month ask that count. -/
  due : Nat
  /-- What was put aside for due days that were skipped or moved away, and is in the fund again. -/
  back : Nat
  /-- What the next due day asks when none is in this month, and the months until then, this one included. -/
  next : Nat
  left : Nat
  /-- What a steady bill has in its fund before and after this month: twelfths, as of old. -/
  steady : Option (Nat × Nat)
  /-- Whether the bill has stopped by the end of the month. -/
  stops : Bool
  /-- What was paid by then for due days that will not come any more. -/
  ahead : Nat

/-- What a month counts: put aside, free again, and spent because it was paid in advance. -/
structure Figures where
  aside : Nat
  free : Nat
  lost : Nat
  deriving DecidableEq, Repr

/-- The part of a month before the one of the due day, with `h` in the fund. -/
def quiet (h : Nat) (m : Month) : Nat :=
  match m.steady with
  | some (now, after) => if h = now then after - h else share (m.next - h) m.left
  | none => share (m.next - h) m.left

/-- A month: what is in the fund after it, and what it counts. -/
def step (fund : Nat) (m : Month) : Nat × Figures :=
  let h := fund + m.back
  if m.stops then (0, ⟨m.due - h, h - m.due - m.ahead, m.ahead - (h - m.due)⟩)
  else if 0 < m.due then (h - m.due, ⟨m.due - h, 0, 0⟩)
  else (h + quiet h m, ⟨quiet h m, 0, 0⟩)

/-- What was paid in advance and is lost when the bill stops. It is nothing while it runs. -/
def lostAhead (m : Month) : Nat := if m.stops then m.ahead else 0

/-- **Nothing appears and nothing disappears in a month.** -/
theorem step_balances (fund : Nat) (m : Month) :
    fund + m.back + (step fund m).2.aside + (step fund m).2.lost
      = m.due + lostAhead m + (step fund m).2.free + (step fund m).1 := by
  unfold step lostAhead
  by_cases s : m.stops = true
  · simp only [s, ite_true]; omega
  · by_cases d : 0 < m.due
    · simp only [s, d, ite_true]; simp; omega
    · simp only [s, d, ite_false]; simp; omega

/-! ### The months of a life -/

def run (fund : Nat) : List Month → List Figures
  | [] => []
  | m :: rest => (step fund m).2 :: run (step fund m).1 rest

def after (fund : Nat) : List Month → Nat
  | [] => fund
  | m :: rest => after (step fund m).1 rest

def total (f : α → Nat) (l : List α) : Nat := (l.map f).sum

theorem run_length (fund : Nat) (l : List Month) : (run fund l).length = l.length := by
  induction l generalizing fund with
  | nil => rfl
  | cons m l ih => simp [run, ih]

/-- **What happens later changes no month before it.** The figures of the months `past` are the same whatever
follows them, and the same as when nothing does. -/
theorem later_changes_nothing (fund : Nat) (past later : List Month) :
    (run fund (past ++ later)).take past.length = run fund past := by
  induction past generalizing fund with
  | nil => simp [run]
  | cons m past ih => simp [run, ih]

/-- The months that follow go on with what is in the fund, and with nothing else of what was before. -/
theorem goes_on (fund : Nat) (past later : List Month) :
    run fund (past ++ later) = run fund past ++ run (after fund past) later := by
  induction past generalizing fund with
  | nil => rfl
  | cons m past ih => simp [run, after, ih]

/-- **The fund balances over any history.** -/
theorem balances (fund : Nat) (l : List Month) :
    fund + total Month.back l + total Figures.aside (run fund l) + total Figures.lost (run fund l)
      = total Month.due l + total lostAhead l + total Figures.free (run fund l) + after fund l := by
  induction l generalizing fund with
  | nil => simp [total, run, after]
  | cons m l ih =>
    have one := step_balances fund m
    have rest := ih (step fund m).1
    simp only [total, run, after, List.map_cons, List.sum_cons] at one rest ⊢
    omega

/-! ### Payments -/

/-- A payment that belongs to a due day which counts: what the bill asked, and what was paid. -/
structure Payment where
  asked : Nat
  paid : Nat

/-- What a payment counts in the month in which it was paid: more than was asked is spent, less is free again. -/
def counts (p : Payment) : Int := (p.paid : Int) - p.asked

theorem spent_or_free (p : Payment) : counts p = ((p.paid - p.asked : Nat) : Int) - ((p.asked - p.paid : Nat) : Int) := by
  unfold counts; omega

def sumOf (f : α → Int) (l : List α) : Int := (l.map f).sum

/-- All that the budgets count for a bill in some months, with the payments for it. -/
def counted (fund : Nat) (l : List Month) (payments : List Payment) : Int :=
  total Figures.aside (run fund l) + total Figures.lost (run fund l) - total Figures.free (run fund l) + sumOf counts payments

theorem sum_counts (payments : List Payment) :
    sumOf counts payments = (total Payment.paid payments : Int) - total Payment.asked payments := by
  induction payments with
  | nil => rfl
  | cons p l ih => simp only [sumOf, total, List.map_cons, List.sum_cons, counts] at ih ⊢; omega

/-- **While a bill runs**, what is counted is what was paid and what is still in the fund, when every due day that
counts was paid (`settled`). -/
theorem counted_so_far (l : List Month) (payments : List Payment)
    (settled : total Payment.asked payments + total Month.back l = total Month.due l + total lostAhead l) :
    counted 0 l payments = total Payment.paid payments + after 0 l := by
  have b := balances 0 l
  rw [counted, sum_counts]
  omega

theorem after_append (fund : Nat) (l : List Month) (m : Month) : after fund (l ++ [m]) = (step (after fund l) m).1 := by
  induction l generalizing fund with
  | nil => rfl
  | cons _ l ih => simp [after, ih]

/-- When a bill has stopped, nothing is left in its fund. -/
theorem nothing_stays (l : List Month) (last : Month) (stops : last.stops = true) : after 0 (l ++ [last]) = 0 := by
  rw [after_append]; simp [step, stops]

/-- **The law: from the first day of a bill to its last, what the budgets count for it is what was paid for it.** Its
price, rhythm and due day can have changed in any month, and any payment can have been more or less, early or late. -/
theorem the_law (l : List Month) (last : Month) (payments : List Payment) (stops : last.stops = true)
    (settled : total Payment.asked payments + total Month.back (l ++ [last])
      = total Month.due (l ++ [last]) + total lostAhead (l ++ [last])) :
    counted 0 (l ++ [last]) payments = total Payment.paid payments := by
  rw [counted_so_far _ _ settled, nothing_stays l last stops]; omega

/-- **An entry changes its own month only**: no part depends on it, and what it counts is its own. -/
theorem an_entry_counts_once (fund : Nat) (l : List Month) (p : Payment) (payments : List Payment) :
    counted fund l (p :: payments) = counted fund l payments + counts p := by
  simp only [counted, sumOf, List.map_cons, List.sum_cons]; omega

/-! ### Equal parts -/

/-- **A share covers its months and is less than a unit too much for any of them.** -/
theorem share_even (missing left : Nat) (h : 0 < left) :
    missing ≤ left * share missing left ∧ left * share missing left < missing + left := by
  have e := Nat.div_add_mod (missing + (left - 1)) left
  have r := Nat.mod_lt (missing + (left - 1)) h
  unfold share
  omega

theorem share_le (missing left : Nat) (h : 0 < left) : share missing left ≤ missing := by
  obtain ⟨_, b⟩ := share_even missing left h
  rcases Nat.lt_or_ge missing (share missing left) with more | fine
  · exfalso
    have : left * (missing + 1) ≤ left * share missing left := Nat.mul_le_mul_left left more
    have : 1 * missing ≤ left * missing := Nat.mul_le_mul_right missing h
    rw [Nat.mul_add, Nat.mul_one] at *
    omega
  · exact fine

/-- The last month takes all that is missing. -/
theorem share_last (missing : Nat) : share missing 1 = missing := by simp [share]

/-- **The next share is the same, or one unit less.** -/
theorem share_next (missing left : Nat) (h : 0 < left) :
    let next := share (missing - share missing (left + 1)) left
    next ≤ share missing (left + 1) ∧ share missing (left + 1) ≤ next + 1 := by
  intro next
  obtain ⟨a, b⟩ := share_even missing (left + 1) (by omega)
  have le := share_le missing (left + 1) (by omega)
  obtain ⟨c, d⟩ := share_even (missing - share missing (left + 1)) left h
  change missing - share missing (left + 1) ≤ left * next at c
  change left * next < missing - share missing (left + 1) + left at d
  generalize share missing (left + 1) = s at *
  rw [Nat.add_mul, Nat.one_mul] at a b
  constructor
  · rcases Nat.lt_or_ge s next with more | fine
    · exfalso
      have : left * (s + 1) ≤ left * next := Nat.mul_le_mul_left left more
      rw [Nat.mul_add, Nat.mul_one] at this
      omega
    · exact fine
  · rcases Nat.lt_or_ge (next + 1) s with more | fine
    · exfalso
      have : left * (next + 2) ≤ left * s := Nat.mul_le_mul_left left more
      rw [Nat.mul_add] at this
      omega
    · exact fine

/-- A month on the way to a due day that asks `ask`. What a steady bill has never goes beyond it. -/
structure Quiet (ask : Nat) (m : Month) : Prop where
  due : m.due = 0
  back : m.back = 0
  next : m.next = ask
  left : 0 < m.left
  stops : m.stops = false
  steady : ∀ now later, m.steady = some (now, later) → now ≤ later ∧ later ≤ ask

theorem quiet_le (ask h : Nat) (m : Month) (q : Quiet ask m) (fits : h ≤ ask) : h + quiet h m ≤ ask := by
  have s := share_le (m.next - h) m.left q.left
  rw [q.next] at s
  unfold quiet
  split
  · rename_i now later e
    obtain ⟨_, _⟩ := q.steady now later e
    split
    · omega
    · rw [q.next]; omega
  · rw [q.next]; omega

theorem quiet_months (ask fund : Nat) (l : List Month) (q : ∀ m ∈ l, Quiet ask m) (fits : fund ≤ ask) :
    after fund l ≤ ask ∧ total Figures.aside (run fund l) + fund = after fund l := by
  induction l generalizing fund with
  | nil => exact ⟨fits, by simp [total, run, after]⟩
  | cons m l ih =>
    have one := q m (by simp)
    have here : step fund m = (fund + quiet fund m, ⟨quiet fund m, 0, 0⟩) := by
      simp [step, one.due, one.back, one.stops]
    have rest := ih (fund + quiet fund m) (fun x hx => q x (by simp [hx])) (quiet_le ask fund m one fits)
    simp only [total, run, after, here, List.map_cons, List.sum_cons] at rest ⊢
    omega

/-- **The parts add up to the bill, to the cent**: whatever is in the fund, however many months are left and whatever
the parts were, the month of the due day completes them. -/
theorem parts_add_up (ask fund : Nat) (l : List Month) (due : Month) (q : ∀ m ∈ l, Quiet ask m) (fits : fund ≤ ask)
    (isDue : due.due = ask) (asks : 0 < ask) (back : due.back = 0) (runs : due.stops = false) :
    fund + total Figures.aside (run fund (l ++ [due])) = ask ∧ after fund (l ++ [due]) = 0 := by
  obtain ⟨le, sum⟩ := quiet_months ask fund l q fits
  rw [goes_on, after_append]
  have last : step (after fund l) due = (0, ⟨ask - after fund l, 0, 0⟩) := by
    simp only [step, runs, back, isDue, Nat.add_zero, asks, ite_true]
    simp; omega
  simp only [total] at sum
  simp only [total, List.map_append, List.sum_append, run, last, List.map_cons, List.sum_cons, List.map_nil, List.sum_nil]
  exact ⟨by omega, trivial⟩

/-! ### A steady bill keeps its twelfths -/

/-- What a bill has put aside by the beginning of a month when it always was as it is: `smoothing.SetAside`. -/
def put (ask every month : Nat) : Nat := Budgets.saved ask (month / every) (month % every) every

theorem put_cycle (ask every month : Nat) (h : 0 < every) : put ask every (month + every) = put ask every month + ask := by
  unfold put
  rw [Nat.add_div_right _ h, Nat.add_mod_right]
  exact Budgets.saved_cycle ask (month / every) (month % every) every

theorem put_step (ask every month : Nat) (h : 0 < every) : put ask every month ≤ put ask every (month + 1) := by
  have r := Nat.mod_lt month h
  have d := Nat.div_add_mod month every
  rcases Nat.lt_or_ge (month % every + 1) every with inside | ends
  · have e : month + 1 = month % every + 1 + every * (month / every) := by omega
    have q : (month + 1) / every = month / every := by
      rw [e, Nat.add_mul_div_left _ _ h, Nat.div_eq_of_lt inside]; omega
    have m : (month + 1) % every = month % every + 1 := by
      rw [e, Nat.add_mul_mod_self_left, Nat.mod_eq_of_lt inside]
    unfold put; rw [q, m]
    exact Budgets.saved_mono ask _ _ _ _ (by omega)
  · have e : month + 1 = 0 + every * (month / every + 1) := by rw [Nat.mul_add, Nat.mul_one]; omega
    have q : (month + 1) / every = month / every + 1 := by
      rw [e, Nat.add_mul_div_left _ _ h, Nat.zero_div]; omega
    have m : (month + 1) % every = 0 := by rw [e, Nat.add_mul_mod_self_left, Nat.zero_mod]
    unfold put; rw [q, m, ← Budgets.saved_end ask (month / every) every h]
    exact Budgets.saved_mono ask _ _ _ _ (by omega)

theorem put_mono (ask every month more : Nat) (h : 0 < every) : put ask every month ≤ put ask every (month + more) := by
  induction more with
  | zero => exact Nat.le_refl _
  | succ n ih => exact Nat.le_trans ih (put_step ask every (month + n) h)

/-- Month `k` of a cycle that begins with the month `start`. -/
def steadyMonth (ask every start k : Nat) : Month where
  due := 0
  back := 0
  next := ask
  left := every - k
  steady := some (put ask every (start + k) - put ask every start, put ask every (start + k + 1) - put ask every start)
  stops := false
  ahead := 0

theorem steady_quiet (ask every start k : Nat) (h : k < every) : Quiet ask (steadyMonth ask every start k) where
  due := rfl
  back := rfl
  next := rfl
  left := by simp only [steadyMonth]; omega
  stops := rfl
  steady := by
    intro now later e
    simp only [steadyMonth, Option.some.injEq, Prod.mk.injEq] at e
    have up := put_step ask every (start + k) (by omega)
    have most := put_mono ask every (start + k + 1) (every - (k + 1)) (by omega)
    rw [show start + k + 1 + (every - (k + 1)) = start + every by omega, put_cycle ask every start (by omega)] at most
    omega

/-- **A bill that is steady keeps the figures that people have seen**: its months put aside exactly what
`smoothing.SetAside` puts aside for them. -/
theorem steady_as_before (ask every start n : Nat) (h : n < every) :
    after 0 ((List.range n).map (steadyMonth ask every start)) = put ask every (start + n) - put ask every start := by
  induction n with
  | zero => simp [after]
  | succ n ih =>
    rw [List.range_succ, List.map_append, List.map_cons, List.map_nil, after_append, ih (by omega)]
    have lo := put_mono ask every start n (by omega)
    have up := put_step ask every (start + n) (by omega)
    have here : start + n + 1 = start + (n + 1) := by omega
    rw [here] at up
    simp only [step, steadyMonth, quiet, here, Nat.add_zero, Nat.lt_irrefl, Bool.false_eq_true, ite_false, ite_true]
    omega

/-! ### The days of a month -/

/-- What the first `k` of `days` days have of an amount. -/
def upTo (amount : Int) (days k : Nat) : Int := round (amount * k) days

/-- The days from `a` to before `b`. -/
def days (amount : Int) (n a b : Nat) : Int := upTo amount n b - upTo amount n a

/-- **Weeks that follow each other lose no day and count none twice.** -/
theorem days_follow (amount : Int) (n a b c : Nat) : days amount n a b + days amount n b c = days amount n a c := by
  unfold days; omega

/-- **All days have all of it.** -/
theorem days_whole (amount : Int) (n : Nat) (h : 0 < n) : days amount n 0 n = amount := by
  have none : round (amount * (0 : Nat)) n = 0 := by simpa using round_exact 0 n h
  unfold days upTo
  rw [none, round_exact amount n h]; omega

/-- A change in the middle of a month: the days that are over counted `before`, and the rest of the month counts what
is missing of what the month comes to now. -/
def changed (now before : Int) (left a b : Nat) : Int := days (now - before) left a b

/-- **A month counts what its last day says**, whenever in it the bill was changed, and the days that were over
then keep what they had. -/
theorem month_as_its_last_day (now before : Int) (left : Nat) (h : 0 < left) : before + changed now before left 0 left = now := by
  unfold changed; rw [days_whole _ _ h]; omega

/-! ### Large amounts -/

/-- What an amount can hold in Go. -/
def fits (n : Nat) : Prop := n < 2 ^ 63

/-- **Nothing wraps around.** When what the fund holds at the beginning of a month fits, and what the due days ask,
then all figures of the month do. So that one sum, and those of several due days, are all that has to be refused. -/
theorem nothing_wraps (fund : Nat) (m : Month) (h : fits (fund + m.back)) (d : fits m.due) (a : fits m.ahead) (n : fits m.next)
    (left : 0 < m.left) (steady : ∀ now later, m.steady = some (now, later) → later ≤ m.next) :
    fits (step fund m).1 ∧ fits (step fund m).2.aside ∧ fits (step fund m).2.free ∧ fits (step fund m).2.lost := by
  have q : fits (fund + m.back + quiet (fund + m.back) m) ∧ fits (quiet (fund + m.back) m) := by
    have s := share_le (m.next - (fund + m.back)) m.left left
    unfold fits at *
    unfold quiet
    split
    · rename_i now later e
      have := steady now later e
      split <;> omega
    · omega
  unfold fits at *
  unfold step
  by_cases s : m.stops = true
  · simp only [s, ite_true]; omega
  · by_cases due : 0 < m.due
    · simp only [s, due, ite_true]; simp; omega
    · simp only [s, due, ite_false]; simp; omega

end CashFlux.Fund
