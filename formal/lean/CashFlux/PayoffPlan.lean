/-
SPDX-License-Identifier: MIT

Paying off several debts with one monthly budget: every debt gets its interest, then its minimum
payment, and what is left of the budget goes to one debt after another in the order of the plan.
Go: payoff.BuildPlanChecked.
-/
import CashFlux.Amortize

namespace CashFlux.PayoffPlan

/-- A debt: its place in the list, what is owed, the monthly rate in parts of the common divisor and
the minimum payment. -/
structure Debt where
  id : Nat
  balance : Nat
  rate : Nat
  minimum : Nat
  deriving DecidableEq, Repr

def owed (debts : List Debt) : Nat := (debts.map Debt.balance).sum

/-- A month's interest of all debts. -/
def interest (q : Nat) (debts : List Debt) : Nat := (debts.map fun d => Amortize.interest d.rate q d.balance).sum

/-- Adds a month's interest to every debt. -/
def accrue (q : Nat) (debts : List Debt) : List Debt :=
  debts.map fun d => { d with balance := d.balance + Amortize.interest d.rate q d.balance }

/-- Pays the debts in turn, each what it wants, out of the money there is. It returns the debts and
the money that is left. -/
def pour (wants : Debt → Nat) : Nat → List Debt → List Debt × Nat
  | money, [] => ([], money)
  | money, d :: rest =>
    let pay := min money (min (wants d) d.balance)
    let out := pour wants (money - pay) rest
    ({ d with balance := d.balance - pay } :: out.1, out.2)

theorem accrue_owed (q : Nat) (debts : List Debt) : owed (accrue q debts) = owed debts + interest q debts := by
  induction debts with
  | nil => rfl
  | cons d rest ih => simp only [owed, accrue, interest, List.map_cons, List.sum_cons] at *; omega

/-- Money only moves: what the debts went down by is what the money went down by. -/
theorem pour_ties_out (wants : Debt → Nat) (debts : List Debt) :
    ∀ money, owed (pour wants money debts).1 + money = owed debts + (pour wants money debts).2 := by
  induction debts with
  | nil => intro m; simp [pour, owed]
  | cons d rest ih =>
    intro m
    have := ih (m - min m (min (wants d) d.balance))
    simp only [pour, owed, List.map_cons, List.sum_cons] at *
    omega

theorem pour_leaves_at_most (wants : Debt → Nat) (debts : List Debt) :
    ∀ money, (pour wants money debts).2 ≤ money := by
  induction debts with
  | nil => intro m; exact Nat.le_refl _
  | cons d rest ih =>
    intro m
    have := ih (m - min m (min (wants d) d.balance))
    simp only [pour]
    omega

/-- When every debt wants everything it owes, money is left only when nothing is owed any more. -/
theorem pour_all (debts : List Debt) :
    ∀ money, 0 < (pour Debt.balance money debts).2 → owed (pour Debt.balance money debts).1 = 0 := by
  induction debts with
  | nil => intro m _; simp [pour, owed]
  | cons d rest ih =>
    intro m h
    have hle := pour_leaves_at_most Debt.balance rest (m - min m (min d.balance d.balance))
    simp only [pour] at h
    have := ih _ h
    simp only [pour, owed, List.map_cons, List.sum_cons] at *
    omega

/-- Which of two debts the plan pays first. Avalanche takes the higher rate, snowball the smaller
balance; the other one decides between equals, and then the place in the list. -/
def before (avalanche : Bool) (a b : Debt) : Bool :=
  let rate := if a.rate = b.rate then none else some (decide (b.rate < a.rate))
  let size := if a.balance = b.balance then none else some (decide (a.balance < b.balance))
  let place := decide (a.id ≤ b.id)
  if avalanche then (rate.or size).getD place else (size.or rate).getD place

/-- One month: interest, minimum payments, and the rest of the budget in the order of the plan. -/
def month (avalanche : Bool) (q budget : Nat) (debts : List Debt) : List Debt × Nat :=
  let minimums := pour Debt.minimum budget (accrue q debts)
  pour Debt.balance minimums.2 (minimums.1.mergeSort (before avalanche))

theorem owed_perm {a b : List Debt} (h : a.Perm b) : owed a = owed b := by
  induction h with
  | nil => rfl
  | cons x _ ih => simp only [owed, List.map_cons, List.sum_cons] at *; omega
  | swap x y _ => simp only [owed, List.map_cons, List.sum_cons]; omega
  | trans _ _ h1 h2 => omega

/-- **The parts make the whole.** What is owed after a month is what was owed, plus the interest,
minus what was paid; to the cent. -/
theorem month_ties_out (avalanche : Bool) (q budget : Nat) (debts : List Debt) :
    owed (month avalanche q budget debts).1 + budget =
      owed debts + interest q debts + (month avalanche q budget debts).2 := by
  have h1 := accrue_owed q debts
  have h2 := pour_ties_out Debt.minimum (accrue q debts) budget
  have h3 := pour_ties_out Debt.balance
    ((pour Debt.minimum budget (accrue q debts)).1.mergeSort (before avalanche))
    (pour Debt.minimum budget (accrue q debts)).2
  have h4 := owed_perm (List.mergeSort_perm (pour Debt.minimum budget (accrue q debts)).1 (before avalanche))
  simp only [month]
  omega

/-- **The budget is never exceeded, and it is used in full** until nothing is owed. -/
theorem month_uses_budget (avalanche : Bool) (q budget : Nat) (debts : List Debt) :
    (month avalanche q budget debts).2 ≤ budget ∧
      (0 < (month avalanche q budget debts).2 → owed (month avalanche q budget debts).1 = 0) := by
  refine ⟨Nat.le_trans (pour_leaves_at_most _ _ _) (pour_leaves_at_most _ _ _), ?_⟩
  exact pour_all _ _

/-- **The order of the plan does not change what is owed after one month**, only on which debts. -/
theorem month_total (a b : Bool) (q budget : Nat) (debts : List Debt) :
    owed (month a q budget debts).1 = owed (month b q budget debts).1 := by
  have ha := month_ties_out a q budget debts
  have hb := month_ties_out b q budget debts
  have ua := month_uses_budget a q budget debts
  have ub := month_uses_budget b q budget debts
  omega

/-- How a plan went: the months it took, the interest, what was paid, and what is still owed. -/
structure End where
  months : Nat
  interest : Nat
  paid : Nat
  debts : List Debt

/-- Runs the plan until nothing is owed, for at most `fuel` months. -/
def run (avalanche : Bool) (q budget : Nat) : Nat → List Debt → End
  | 0, debts => ⟨0, 0, 0, debts⟩
  | n + 1, debts =>
    if owed debts = 0 then ⟨0, 0, 0, debts⟩
    else
      let next := month avalanche q budget debts
      let rest := run avalanche q budget n next.1
      ⟨rest.months + 1, rest.interest + interest q debts, rest.paid + (budget - next.2), rest.debts⟩

/-- **Everything paid is what was owed plus the interest**, less what is still owed. -/
theorem run_ties_out (avalanche : Bool) (q budget : Nat) (n : Nat) :
    ∀ debts, (run avalanche q budget n debts).paid + owed (run avalanche q budget n debts).debts =
      owed debts + (run avalanche q budget n debts).interest := by
  induction n with
  | zero => intro d; simp [run]
  | succ n ih =>
    intro d
    unfold run
    split
    · simp
    · have h1 := month_ties_out avalanche q budget d
      have h2 := (month_uses_budget avalanche q budget d).1
      have := ih (month avalanche q budget d).1
      simp only
      omega

/-! ### Rates that change on the way

A debt can get a new rate with a month. A payment that is worked out again from a term is not part of this
model; `Amortize.payLater` has it, and Go checks that a plan with one debt is that schedule. -/

/-- The debts with the rates of a month. -/
def retune (changes : Nat → Nat → Option Nat) (m : Nat) (debts : List Debt) : List Debt :=
  debts.map fun d => { d with rate := (changes m d.id).getD d.rate }

theorem retune_owed (changes : Nat → Nat → Option Nat) (m : Nat) (debts : List Debt) :
    owed (retune changes m debts) = owed debts := by
  unfold owed retune
  rw [List.map_map]
  rfl

/-- `run`, from month `m` on, with the rates of each month. -/
def runLater (changes : Nat → Nat → Option Nat) (avalanche : Bool) (q budget : Nat) : Nat → Nat → List Debt → End
  | 0, _, debts => ⟨0, 0, 0, debts⟩
  | n + 1, m, debts =>
    if owed debts = 0 then ⟨0, 0, 0, debts⟩
    else
      let now := retune changes m debts
      let next := month avalanche q budget now
      let rest := runLater changes avalanche q budget n (m + 1) next.1
      ⟨rest.months + 1, rest.interest + interest q now, rest.paid + (budget - next.2), rest.debts⟩

/-- **Everything paid is what was owed plus the interest**, whatever the rates do. -/
theorem runLater_ties_out (changes : Nat → Nat → Option Nat) (avalanche : Bool) (q budget : Nat) (n : Nat) :
    ∀ m debts, (runLater changes avalanche q budget n m debts).paid +
        owed (runLater changes avalanche q budget n m debts).debts =
      owed debts + (runLater changes avalanche q budget n m debts).interest := by
  induction n with
  | zero => intro m d; simp [runLater]
  | succ n ih =>
    intro m d
    unfold runLater
    split
    · simp
    · have h0 := retune_owed changes m d
      have h1 := month_ties_out avalanche q budget (retune changes m d)
      have h2 := (month_uses_budget avalanche q budget (retune changes m d)).1
      have := ih (m + 1) (month avalanche q budget (retune changes m d)).1
      simp only
      omega

/-- **Without a new rate it is the plan from above.** -/
theorem runLater_constant (avalanche : Bool) (q budget : Nat) (n : Nat) :
    ∀ m debts, runLater (fun _ _ => none) avalanche q budget n m debts = run avalanche q budget n debts := by
  have same : ∀ m debts, retune (fun _ _ => none) m debts = debts := by
    intro m debts; simp [retune]
  induction n with
  | zero => intro m d; rfl
  | succ n ih =>
    intro m d
    unfold runLater run
    simp only [same, ih]

end CashFlux.PayoffPlan
