/-
SPDX-License-Identifier: MIT

What a budget carries from one period to the next when payments are dated ahead.
Go: internal/budgeting/counted_until.go (`CountedUntil`), internal/budgeting/rollover_view.go
(`EvaluateRolloverView`), internal/budgeting/view.go (`EvaluateViewBudget`).

`CashFlux.Budgets.roll` takes what each period spent as given. Here it comes from payments with a day. Days are
numbered from the first one of the first period, and every period has `len` days. A payment is `(day, amount)`; an
amount below zero is money back. What is dated after today is listed and counts nowhere.
-/
import CashFlux.Budgets

namespace CashFlux.CarryOver

abbrev Payment := Nat × Int

/-- The day before which payments count in the days from `start` to before `stop`. -/
def countedUntil (start stop today : Nat) : Nat := max start (min stop (today + 1))

def total (pays : List Payment) : Int := (pays.map Prod.snd).sum

def within (start stop : Nat) (p : Payment) : Bool := decide (start ≤ p.1) && decide (p.1 < stop)

/-- What a period from `start` to before `stop` spent, as its own page says. -/
def spent (start stop today : Nat) (pays : List Payment) : Int :=
  total (pays.filter (within start (countedUntil start stop today)))

/-- The same, as the chain of periods counts it: payments after today are left out before they are shared out. -/
def spentInChain (start stop today : Nat) (pays : List Payment) : Int :=
  total ((pays.filter fun p => decide (p.1 ≤ today)).filter (within start stop))

/-- What is left at the end of each of the first `n` periods, one after the other. -/
def leftAfter (base : Int) (len today : Nat) (pays : List Payment) : Nat → Int
  | 0 => 0
  | n + 1 => Budgets.left base (spent (n * len) ((n + 1) * len) today pays) (leftAfter base len today pays n)

theorem before_until (day start stop today : Nat) :
    day < countedUntil start stop today ↔ day < start ∨ (day < stop ∧ day ≤ today) := by
  simp only [countedUntil, Nat.max_def, Nat.min_def]
  split <;> split <;> omega

/-- **A period and the chain that leads to it count the same.** -/
theorem chain_agrees (start stop today : Nat) (pays : List Payment) :
    spentInChain start stop today pays = spent start stop today pays := by
  unfold spentInChain spent
  rw [List.filter_filter]
  congr 1
  apply List.filter_congr
  intro p _
  rw [Bool.eq_iff_iff]
  simp only [within, Bool.and_eq_true, decide_eq_true_eq, before_until]
  omega

/-- **A payment that is dated ahead changes no period**, whichever it is entered in. -/
theorem ahead_counts_nowhere (start stop today : Nat) (p : Payment) (pays : List Payment) (ahead : today < p.1) :
    spent start stop today (p :: pays) = spent start stop today pays := by
  have : within start (countedUntil start stop today) p = false := by
    have until_today : countedUntil start stop today ≤ start ∨ countedUntil start stop today ≤ today + 1 := by
      unfold countedUntil; omega
    simp only [within, Bool.and_eq_false_iff, decide_eq_false_iff_not]
    omega
  simp [spent, this]

/-- **Nor does it change what any period carries into the next.** -/
theorem ahead_carries_nothing (base : Int) (len today : Nat) (p : Payment) (pays : List Payment) (ahead : today < p.1) (n : Nat) :
    leftAfter base len today (p :: pays) n = leftAfter base len today pays n := by
  induction n with
  | zero => rfl
  | succ n ih => simp only [leftAfter, ih, ahead_counts_nowhere _ _ _ _ _ ahead]

theorem nothing_within (day : Nat) (pays : List Payment) : total (pays.filter (within day day)) = 0 := by
  have : pays.filter (within day day) = [] := by
    rw [List.filter_eq_nil_iff]
    intro p _
    simp only [within, Bool.and_eq_true, decide_eq_true_eq]
    intro h
    omega
  rw [this]; rfl

/-- **A period that has not begun spent nothing**, whatever is entered in it. -/
theorem not_begun (start stop today : Nat) (pays : List Payment) (h : today < start) : spent start stop today pays = 0 := by
  have until_start : countedUntil start stop today = start := by unfold countedUntil; omega
  rw [spent, until_start, nothing_within]

/-- **A period that is over counts whole.** -/
theorem over_counts_whole (start stop today : Nat) (pays : List Payment) (h : stop ≤ today + 1) (order : start ≤ stop) :
    spent start stop today pays = total (pays.filter (within start stop)) := by
  have : countedUntil start stop today = stop := by unfold countedUntil; omega
  rw [spent, this]

theorem total_split (a b c : Nat) (hab : a ≤ b) (hbc : b ≤ c) (pays : List Payment) :
    total (pays.filter (within a c)) = total (pays.filter (within a b)) + total (pays.filter (within b c)) := by
  induction pays with
  | nil => rfl
  | cons p rest ih =>
    simp only [List.filter_cons, within, Bool.and_eq_true, decide_eq_true_eq] at ih ⊢
    split <;> split <;> split <;> simp only [total, List.map_cons, List.sum_cons] at ih ⊢ <;> omega

/-- **What is left after some periods is their plans less all that was paid in them until today**: nothing is
lost between two periods and nothing counts twice. -/
theorem left_is_plans_less_paid (base : Int) (len today : Nat) (pays : List Payment) (n : Nat) :
    leftAfter base len today pays n = base * n - spent 0 (n * len) today pays := by
  induction n with
  | zero =>
    have until_start : countedUntil 0 (0 * len) today = 0 := by unfold countedUntil; omega
    rw [spent, until_start, nothing_within]; simp [leftAfter]
  | succ n ih =>
    have step : n * len ≤ (n + 1) * len := Nat.mul_le_mul_right len (Nat.le_succ n)
    have parts : spent 0 ((n + 1) * len) today pays
        = spent 0 (n * len) today pays + spent (n * len) ((n + 1) * len) today pays := by
      rw [← chain_agrees 0, ← chain_agrees 0, ← chain_agrees (n * len)]
      exact total_split 0 (n * len) ((n + 1) * len) (Nat.zero_le _) step _
    rw [leftAfter, ih, parts, Budgets.left]
    push_cast
    rw [Int.mul_add, Int.mul_one]
    omega

/-- **The chain is the one of `CashFlux.Budgets`** without a limit on what is carried. -/
theorem is_roll (base : Int) (len today : Nat) (pays : List Payment) (n : Nat) :
    leftAfter base len today pays n
      = Budgets.roll 0 0 ((List.range n).map fun k => (base, spent (k * len) ((k + 1) * len) today pays)) := by
  induction n with
  | zero => rfl
  | succ n ih =>
    rw [List.range_succ, List.map_append, Budgets.roll_append, ← ih]
    simp [leftAfter, Budgets.roll, Budgets.carriedIn]

end CashFlux.CarryOver
