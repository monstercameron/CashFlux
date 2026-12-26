/-
SPDX-License-Identifier: MIT

The arithmetic of recurring items: what one comes to by month and by year, how the cash moves from
day to day while they are paid, and when that is tight.
Go: recurringview.Yearly, Monthly and Balances, and tightness in internal/kernel/recurring.
-/
import CashFlux.Rounding

namespace CashFlux.Recurring

/-! ### By year and by month -/

/-- An amount that comes `times` a year. Nothing is rounded. -/
def yearly (amount : Int) (times : Nat) : Int := amount * times

/-- A twelfth of a year, to the nearest unit and an exact half away from zero. -/
def monthly (year : Int) : Int := round year 12

/-- **Twelve months are a year**, but for half a unit for each month. -/
theorem monthly_accurate (year : Int) : 12 * monthly year - year ≤ 6 ∧ -6 ≤ 12 * monthly year - year := by
  have h := round_accurate year 12 (by omega)
  unfold monthly
  omega

/-- What comes monthly is shown as it is. -/
theorem monthly_of_monthly (amount : Int) : monthly (yearly amount 12) = amount :=
  round_exact amount 12 (by omega)

/-- What comes twice a month is shown as twice the amount. -/
theorem monthly_of_semimonthly (amount : Int) : monthly (yearly amount 24) = 2 * amount := by
  have h := round_exact (2 * amount) 12 (by omega)
  unfold monthly yearly
  rw [show amount * ((24 : Nat) : Int) = 2 * amount * ((12 : Nat) : Int) by omega]
  exact h

/-- A bill rounds like an income of the same size. -/
theorem monthly_neg (year : Int) : monthly (-year) = -monthly year := round_neg year 12

/-! ### From day to day -/

/-- The balance at the end of each day. Each day is the list of what moves on it. -/
def play : Int → List (List Int) → List Int
  | _, [] => []
  | b, day :: rest => (b + day.sum) :: play (b + day.sum) rest

/-- There is one balance for each day. -/
theorem play_length (days : List (List Int)) : ∀ b, (play b days).length = days.length := by
  induction days with
  | nil => intro b; rfl
  | cons d rest ih => intro b; simp [play, ih]

/-- **Nothing is lost.** The last balance is the first one and everything that moved. -/
theorem play_end (days : List (List Int)) :
    ∀ b, (play b days).getLastD b = b + (days.map List.sum).sum := by
  induction days with
  | nil => intro b; simp [play]
  | cons d rest ih =>
    intro b
    simp only [play, List.getLastD_cons, List.map_cons, List.sum_cons, ih]
    omega

/-- The lowest balance, starting with the first. -/
def low : Int → List Int → Int
  | m, [] => m
  | m, b :: rest => low (if b < m then b else m) rest

theorem low_le_start (l : List Int) : ∀ m, low m l ≤ m := by
  induction l with
  | nil => intro m; exact Int.le_refl m
  | cons b rest ih =>
    intro m
    have := ih (if b < m then b else m)
    simp only [low]
    split at this <;> split <;> omega

/-- **No day is below the lowest.** -/
theorem low_le (l : List Int) : ∀ m, ∀ b ∈ l, low m l ≤ b := by
  induction l with
  | nil => intro m b h; cases h
  | cons x rest ih =>
    intro m b h
    simp only [low]
    rcases List.mem_cons.mp h with rfl | h
    · have := low_le_start rest (if b < m then b else m)
      split at this <;> split <;> omega
    · exact ih _ b h

/-- The lowest is the balance of one of the days. -/
theorem low_mem (l : List Int) : ∀ m, low m l = m ∨ low m l ∈ l := by
  induction l with
  | nil => intro m; exact Or.inl rfl
  | cons x rest ih =>
    intro m
    simp only [low]
    split
    · rcases ih x with h | h
      · rw [h]; exact Or.inr List.mem_cons_self
      · exact Or.inr (List.mem_cons_of_mem _ h)
    · rcases ih m with h | h
      · exact Or.inl h
      · exact Or.inr (List.mem_cons_of_mem _ h)

/-! ### When it is tight -/

/-- The smallest drop that is a quarter of `start`, without leaving the numbers a computer has. -/
def quarter (start : Nat) : Nat := start / 4 + min (start % 4) 1

/-- **It is the exact quarter.** A drop reaches it when four times the drop is all there was. -/
theorem quarter_exact (start drop : Nat) : quarter start ≤ drop ↔ start ≤ 4 * drop := by
  unfold quarter; omega

/-! ### Cash line and overdrafts -/

/-- Positive (spendable) cash summed across cash accounts: accounts with balance ≥ 0. -/
def positiveCash (accounts : List Int) : Int :=
  (accounts.filter fun b => decide (0 ≤ b)).sum

/-- Overdrawn cash magnitude summed across cash accounts: `-b` for accounts with `b < 0`, as a
non-negative amount. Matches `overdrawnCash` in `dashboard/cashline.go` and `dues.Book.start`. -/
def overdrawnCash (accounts : List Int) : Int :=
  -((accounts.filter fun b => decide (b < 0)).sum)

/-- Starting cash of the cash line: spendable cash minus overdrawn cash magnitude. -/
def cashStart (accounts : List Int) : Int :=
  positiveCash accounts - overdrawnCash accounts

/-- Spendable cash is never negative. -/
theorem positiveCash_nonneg (accounts : List Int) : 0 ≤ positiveCash accounts := by
  induction accounts with
  | nil => simp [positiveCash]
  | cons b rest ih =>
    unfold positiveCash at *
    by_cases h : 0 ≤ b
    · simp [h]; omega
    · simp [h]; omega

/-- Overdrawn cash magnitude is never negative. -/
theorem overdrawnCash_nonneg (accounts : List Int) : 0 ≤ overdrawnCash accounts := by
  induction accounts with
  | nil => simp [overdrawnCash]
  | cons b rest ih =>
    unfold overdrawnCash at *
    by_cases h : b < 0
    · simp [h]; omega
    · simp [h]; omega

/-- **Overdrawn cash accounts are never dropped or floored to 0 before summing.**
Splitting cash accounts into non-negative (`positiveCash`) and negative (`overdrawnCash`) and
subtracting yields the exact algebraic sum of all cash account balances. -/
theorem cashStart_eq_sum (accounts : List Int) : cashStart accounts = accounts.sum := by
  unfold cashStart positiveCash overdrawnCash
  induction accounts with
  | nil => simp
  | cons b rest ih =>
    by_cases h : 0 ≤ b
    · have hlt : ¬ b < 0 := by omega
      simp [h, hlt]
      omega
    · have hlt : b < 0 := by omega
      simp [h, hlt]
      omega

/-- Flooring negative cash accounts to zero before summing. -/
def flooredCash (accounts : List Int) : Int :=
  (accounts.map fun b => max b 0).sum

/-- Dropping or flooring negative accounts equals `positiveCash`. -/
theorem flooredCash_eq_positiveCash (accounts : List Int) :
    flooredCash accounts = positiveCash accounts := by
  induction accounts with
  | nil => simp [flooredCash, positiveCash]
  | cons b rest ih =>
    unfold flooredCash positiveCash at *
    by_cases h : 0 ≤ b
    · simp [h]; omega
    · simp [h]; omega

/-- True starting cash never exceeds the floored/positive-only cash sum. -/
theorem cashStart_le_floored (accounts : List Int) :
    cashStart accounts ≤ flooredCash accounts := by
  rw [flooredCash_eq_positiveCash]
  have ho := overdrawnCash_nonneg accounts
  unfold cashStart
  omega

/-- Whenever any cash account is overdrawn (`b < 0`), `cashStart` is strictly less than the
positive-only/floored sum by at least `-b`. -/
theorem cashStart_lt_floored_of_overdrawn (accounts : List Int) (b : Int)
    (hmem : b ∈ accounts) (hneg : b < 0) :
    cashStart accounts ≤ flooredCash accounts + b := by
  rw [flooredCash_eq_positiveCash]
  unfold cashStart
  have hge : -b ≤ overdrawnCash accounts := by
    induction accounts with
    | nil => cases hmem
    | cons x rest ih =>
      rcases List.mem_cons.mp hmem with rfl | hrest
      · have hrest_nn := overdrawnCash_nonneg rest
        unfold overdrawnCash at *
        simp [hneg]
        omega
      · have h1 := ih hrest
        unfold overdrawnCash at *
        by_cases hx : x < 0
        · simp [hx]; omega
        · simp [hx]; omega
  omega

/-- One day's cash movements: total incoming cash and total outgoing bills. -/
structure DayFlow where
  income : Int
  bills : Int

/-- Daily end-of-day cash balances starting from `start`, applying `income - bills` on each day. -/
def cashLine : Int → List DayFlow → List Int
  | _, [] => []
  | b, d :: rest => (b + d.income - d.bills) :: cashLine (b + d.income - d.bills) rest

/-- There is one balance for each day on the cash line. -/
theorem cashLine_length (days : List DayFlow) : ∀ b, (cashLine b days).length = days.length := by
  induction days with
  | nil => intro _; rfl
  | cons d rest ih => intro b; simp [cashLine, ih]

/-- **Daily cash balance step conservation.** On day `0`, `bal[0] = start + income[0] - bills[0]`;
on every later day `d + 1`, `bal[d + 1] = bal[d] + income[d + 1] - bills[d + 1]`. -/
theorem cashLine_step (days : List DayFlow) :
    ∀ (b : Int) (i : Nat) (hi : i < days.length),
      (cashLine b days)[i]'(by rw [cashLine_length]; exact hi) =
        (match i with
          | 0 => b
          | k + 1 => (cashLine b days)[k]'(by rw [cashLine_length]; omega))
        + days[i].income - days[i].bills := by
  induction days with
  | nil => intro _ _ hi; simp at hi
  | cons d rest ih =>
    intro b i hi
    cases i with
    | zero => simp [cashLine]
    | succ k =>
      have hk : k < rest.length := by simp at hi; omega
      cases k with
      | zero =>
        simp only [cashLine, List.getElem_cons_succ, List.getElem_cons_zero]
        exact ih (b + d.income - d.bills) 0 hk
      | succ m =>
        simp only [cashLine, List.getElem_cons_succ]
        exact ih (b + d.income - d.bills) (m + 1) hk

/-- **Total cash line conservation.** The ending balance equals the starting balance plus all
income minus all bills. -/
theorem cashLine_end (days : List DayFlow) :
    ∀ b, (cashLine b days).getLastD b =
      b + (days.map DayFlow.income).sum - (days.map DayFlow.bills).sum := by
  induction days with
  | nil => intro b; simp [cashLine]
  | cons d rest ih =>
    intro b
    simp only [cashLine, List.getLastD_cons, List.map_cons, List.sum_cons, ih]
    omega

/-- `cashLine` agrees identically with `play` when each day's moves are `[income, -bills]`. -/
theorem cashLine_eq_play (days : List DayFlow) :
    ∀ b, cashLine b days = play b (days.map fun d => [d.income, -d.bills]) := by
  induction days with
  | nil => intro _; rfl
  | cons d rest ih =>
    intro b
    have h : b + (d.income + (-d.bills + 0)) = b + d.income - d.bills := by omega
    simp only [cashLine, play, List.map_cons, List.sum_cons, List.sum_nil, h, ih]

/-- **Historical + future cash line continuity.** Playing `past` days and then `future` days
from `start` equals the concatenation of the historical line and the future line starting from
the exact ending balance of `past` (no artificial jump when an account crosses zero). -/
theorem cashLine_append (past future : List DayFlow) :
    ∀ b, cashLine b (past ++ future) =
      cashLine b past ++ cashLine ((cashLine b past).getLastD b) future := by
  induction past with
  | nil => intro b; simp [cashLine]
  | cons d rest ih =>
    intro b
    simp only [List.cons_append, cashLine, List.getLastD_cons, ih]

/-- Lowest balance reached on the cash line (or `start` when the horizon is empty).
Matches `low (balances.headD start) balances` and `CashLine.Low` in `dashboard/cashline.go`. -/
def cashLow (start : Int) (days : List DayFlow) : Int :=
  let balances := cashLine start days
  low (balances.headD start) balances

/-- Exact overdraft depth of a balance: how far below zero it falls, or `0` when non-negative. -/
def overdraftDepth (balance : Int) : Int := max (-balance) 0

/-- Every day's balance on the cash line is at least `cashLow`. -/
theorem cashLow_le_day (start : Int) (days : List DayFlow) (b : Int)
    (hb : b ∈ cashLine start days) :
    cashLow start days ≤ b := by
  unfold cashLow
  exact low_le (cashLine start days) ((cashLine start days).headD start) b hb

/-- When there is at least one day, `cashLow` is attained by some day on the cash line. -/
theorem cashLow_mem (start : Int) (d : DayFlow) (rest : List DayFlow) :
    cashLow start (d :: rest) ∈ cashLine start (d :: rest) := by
  unfold cashLow
  rcases low_mem (cashLine start (d :: rest)) ((cashLine start (d :: rest)).headD start) with h | h
  · rw [h]
    simp only [cashLine, List.headD]
    exact List.mem_cons_self
  · exact h

/-- On a bills-only (or net-outflow) cash line where `d.income ≤ d.bills` on every day,
every balance is at most the starting balance. -/
theorem cashLine_le_start (days : List DayFlow)
    (hout : ∀ d ∈ days, d.income ≤ d.bills) :
    ∀ b x, x ∈ cashLine b days → x ≤ b := by
  induction days with
  | nil => intro _ _ hx; cases hx
  | cons d rest ih =>
    intro b x hx
    have hd : d.income ≤ d.bills := hout d List.mem_cons_self
    have hrest : ∀ e ∈ rest, e.income ≤ e.bills := fun e he => hout e (List.mem_cons_of_mem _ he)
    simp only [cashLine, List.mem_cons] at hx
    rcases hx with rfl | hx'
    · omega
    · have := ih hrest (b + d.income - d.bills) x hx'
      omega

/-- **Minimum point ≤ starting balance** when every day has `d.income ≤ d.bills`
(including Home's bills-only cash line where `income = 0` and `bills ≥ 0`). -/
theorem cashLow_le_start (start : Int) (days : List DayFlow)
    (hout : ∀ d ∈ days, d.income ≤ d.bills) :
    cashLow start days ≤ start := by
  unfold cashLow
  cases days with
  | nil => simp [cashLine, low]
  | cons d rest =>
    have hd : d.income ≤ d.bills := hout d List.mem_cons_self
    have hle := low_le_start (cashLine (start + d.income - d.bills) rest) (start + d.income - d.bills)
    simp only [cashLine, List.headD, low]
    split <;> omega

/-- Overdraft depth is never negative, is zero iff the balance is non-negative, and equals
`-balance` iff the balance is negative. -/
theorem overdraftDepth_spec (balance : Int) :
    0 ≤ overdraftDepth balance ∧
    (overdraftDepth balance = 0 ↔ 0 ≤ balance) ∧
    (0 < overdraftDepth balance ↔ balance < 0) ∧
    (balance < 0 → overdraftDepth balance = -balance) := by
  unfold overdraftDepth
  refine ⟨by omega, ⟨by omega, by omega⟩, ⟨by omega, by omega⟩, by omega⟩

/-- **Exact cash line overdraft depth.** Every day's overdraft depth is at most
`overdraftDepth (cashLow start days)`, and when `days` is non-empty some day attains it. -/
theorem cashLine_overdraftDepth (start : Int) (days : List DayFlow) :
    (∀ b ∈ cashLine start days, overdraftDepth b ≤ overdraftDepth (cashLow start days)) ∧
    (∀ d rest, days = d :: rest →
      ∃ b ∈ cashLine start days, overdraftDepth b = overdraftDepth (cashLow start days)) := by
  constructor
  · intro b hb
    have hle := cashLow_le_day start days b hb
    unfold overdraftDepth
    omega
  · intro d rest hEq
    subst hEq
    exact ⟨cashLow start (d :: rest), cashLow_mem start d rest, rfl⟩

/-- On a non-increasing cash line, starting overdraft depth never decreases. -/
theorem cashLine_overdrawn_depth (start : Int) (days : List DayFlow)
    (hout : ∀ d ∈ days, d.income ≤ d.bills) :
    overdraftDepth start ≤ overdraftDepth (cashLow start days) := by
  have hle := cashLow_le_start start days hout
  unfold overdraftDepth
  omega

private theorem getLastD_mem_cons (rest : List Int) :
    ∀ a d, (a :: rest).getLastD d ∈ a :: rest := by
  induction rest with
  | nil => intro a _; simp
  | cons x xs ih =>
    intro a _
    rw [List.getLastD_cons]
    exact List.mem_cons_of_mem a (ih x a)

private theorem dayFlow_sum_le (days : List DayFlow) (hout : ∀ d ∈ days, d.income ≤ d.bills) :
    (days.map DayFlow.income).sum ≤ (days.map DayFlow.bills).sum := by
  induction days with
  | nil => simp
  | cons d rest ih =>
    have hd := hout d List.mem_cons_self
    have hr := ih (fun e he => hout e (List.mem_cons_of_mem _ he))
    simp only [List.map_cons, List.sum_cons]
    omega

private theorem cashLine_ge_end_of_nonincreasing (days : List DayFlow)
    (hout : ∀ d ∈ days, d.income ≤ d.bills) :
    ∀ b x, x ∈ cashLine b days →
      b + (days.map DayFlow.income).sum - (days.map DayFlow.bills).sum ≤ x := by
  induction days with
  | nil => intro _ _ hx; cases hx
  | cons d rest ih =>
    intro b x hx
    have hrest_out : ∀ e ∈ rest, e.income ≤ e.bills := fun e he => hout e (List.mem_cons_of_mem _ he)
    have hrest_le := dayFlow_sum_le rest hrest_out
    simp only [cashLine, List.mem_cons] at hx
    rcases hx with rfl | hx'
    · simp only [List.map_cons, List.sum_cons]; omega
    · have hnext := ih hrest_out (b + d.income - d.bills) x hx'
      simp only [List.map_cons, List.sum_cons]
      omega

/-- On a bills-only (or non-increasing) cash line, the minimum point equals the ending balance. -/
theorem cashLow_eq_end_of_nonincreasing (days : List DayFlow)
    (hout : ∀ d ∈ days, d.income ≤ d.bills) :
    ∀ b, cashLow b days = b + (days.map DayFlow.income).sum - (days.map DayFlow.bills).sum := by
  intro b
  have hle_end : cashLow b days ≤ (cashLine b days).getLastD b := by
    cases days with
    | nil => simp [cashLow, cashLine, low]
    | cons d rest =>
      have hmem : (cashLine b (d :: rest)).getLastD b ∈ cashLine b (d :: rest) := by
        simp only [cashLine]
        exact getLastD_mem_cons (cashLine (b + d.income - d.bills) rest) (b + d.income - d.bills) b
      exact cashLow_le_day b (d :: rest) _ hmem
  have hge_end : (cashLine b days).getLastD b ≤ cashLow b days := by
    cases days with
    | nil => simp [cashLow, cashLine, low]
    | cons d rest =>
      have hmem := cashLow_mem b d rest
      have h1 := cashLine_ge_end_of_nonincreasing (d :: rest) hout b (cashLow b (d :: rest)) hmem
      rw [cashLine_end (d :: rest) b]
      exact h1
  rw [cashLine_end days b] at hle_end hge_end
  omega

/-- **Exact overdraft depth of a bills-only (non-increasing) cash line.** -/
theorem cashLine_overdraftDepth_of_nonincreasing (start : Int) (days : List DayFlow)
    (hout : ∀ d ∈ days, d.income ≤ d.bills) :
    overdraftDepth (cashLow start days) =
      max ((days.map DayFlow.bills).sum - (days.map DayFlow.income).sum - start) 0 := by
  rw [cashLow_eq_end_of_nonincreasing days hout start]
  unfold overdraftDepth
  omega

private theorem dayFlow_income_zero (days : List DayFlow) (hnoInc : ∀ d ∈ days, d.income = 0) :
    (days.map DayFlow.income).sum = 0 := by
  induction days with
  | nil => simp
  | cons d rest ih =>
    have hi := hnoInc d List.mem_cons_self
    have hr := ih (fun e he => hnoInc e (List.mem_cons_of_mem _ he))
    simp only [List.map_cons, List.sum_cons, hi, hr]
    omega

/-- **End-to-end Home cash line theorem.** Starting from all counting cash accounts (including
overdrawn ones) and playing bills-only days (`income = 0`, `bills ≥ 0`), the ending balance is
`accounts.sum - totalBills`, the minimum point is `≤ accounts.sum`, and the exact overdraft depth
is `max (totalBills - accounts.sum) 0`. -/
theorem home_cashLine_overdraft (accounts : List Int) (days : List DayFlow)
    (hnoInc : ∀ d ∈ days, d.income = 0) (hbills : ∀ d ∈ days, 0 ≤ d.bills) :
    let start := cashStart accounts
    (cashLine start days).getLastD start = accounts.sum - (days.map DayFlow.bills).sum ∧
    cashLow start days ≤ accounts.sum ∧
    overdraftDepth (cashLow start days) = max ((days.map DayFlow.bills).sum - accounts.sum) 0 := by
  dsimp only
  have hout : ∀ d ∈ days, d.income ≤ d.bills := fun d hd => by
    have hi := hnoInc d hd
    have hb := hbills d hd
    omega
  have hinc0 := dayFlow_income_zero days hnoInc
  have hstart := cashStart_eq_sum accounts
  have hend := cashLine_end days (cashStart accounts)
  have hlow := cashLow_le_start (cashStart accounts) days hout
  have hdepth := cashLine_overdraftDepth_of_nonincreasing (cashStart accounts) days hout
  refine ⟨?_, ?_, ?_⟩
  · rw [hend, hstart, hinc0]; omega
  · omega
  · rw [hdepth, hstart, hinc0]; omega

end CashFlux.Recurring
