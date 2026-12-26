/-
SPDX-License-Identifier: MIT

Extracting household debts in base currency and proving debt-payoff accounting, budget rollover,
and extra-payment monotonicity invariants.
Go: internal/debtplan.Owed and internal/payoff.BuildPlanChecked.
-/
import CashFlux.Conversion
import CashFlux.PayoffPlan

namespace CashFlux.DebtPlan
open CashFlux CashFlux.Amortize CashFlux.PayoffPlan

/-! ### Extracting debts into base currency (`debtplan.Owed`) -/

/-- Positive amount owed on a liability account before FX conversion: `signed.natAbs` when money
is owed, `0` when paid off or overpaid. `positiveOwed = true` models legacy positive-owed storage;
`positiveOwed = false` models ADR 0002 negative-owed storage. -/
def rawOwed (positiveOwed : Bool) (balance : Int) : Nat :=
  let signed := if positiveOwed then balance else -balance
  if 0 < signed then signed.natAbs else 0

/-- Positive FX conversion with a 1-minor-unit floor: converts `amount` by `num / den` (half away
from zero) and keeps at least `1` base minor unit whenever `0 < amount`. Zero stays zero. -/
def convertFloor (num den amount : Nat) : Nat :=
  if amount = 0 then 0 else max 1 (roundNat (amount * num) den)

/-- Extracted debt balance in the household's base currency, or `0` when the account is excluded,
paid off, or overpaid. Go: `debtplan.Owed`. -/
def debtInBase (counts positiveOwed : Bool) (balance : Int) (num den : Nat) : Nat :=
  if counts then convertFloor num den (rawOwed positiveOwed balance) else 0

/-- Extracted minimum payment in the household's base currency, or `0` when unknown (`minPay ≤ 0`).
Go: `debtplan.Owed`. -/
def minInBase (minPay : Int) (num den : Nat) : Nat :=
  if 0 < minPay then convertFloor num den minPay.natAbs else 0

/-- Flipping between positive-owed and negative-owed conventions with a negated balance yields the
exact same owed amount. -/
theorem rawOwed_sign_flip (positiveOwed : Bool) (balance : Int) :
    rawOwed (!positiveOwed) (-balance) = rawOwed positiveOwed balance := by
  cases positiveOwed
  · simp only [rawOwed, Bool.not_false, Bool.false_eq_true, ite_true, ite_false]
  · simp only [rawOwed, Bool.not_true, Bool.false_eq_true, ite_false, ite_true, Int.neg_neg]

/-- Paid-off and overpaid liabilities extract to zero. -/
theorem rawOwed_overpaid_zero (positiveOwed : Bool) (balance : Int)
    (h : (if positiveOwed then balance else -balance) ≤ 0) :
    rawOwed positiveOwed balance = 0 := by
  unfold rawOwed
  dsimp only
  rw [ite_eq_right (by omega)]

theorem convertFloor_zero (num den : Nat) : convertFloor num den 0 = 0 := rfl

/-- **No positive debt disappears under FX conversion.** Any strictly positive amount converts to
at least `1` base minor unit. -/
theorem convertFloor_pos (num den amount : Nat) (h : 0 < amount) :
    1 ≤ convertFloor num den amount := by
  unfold convertFloor
  rw [ite_eq_right (by omega)]
  omega

/-- At a 1:1 exchange rate, `convertFloor` returns the exact amount unchanged. -/
theorem convertFloor_unit (den amount : Nat) (hd : 0 < den) :
    convertFloor den den amount = amount := by
  unfold convertFloor
  by_cases h : amount = 0
  · rw [ite_eq_left h, h]
  · rw [ite_eq_right h]
    have hre := round_exact (amount : Int) den hd
    unfold round at hre
    rw [← Int.natCast_mul, ite_eq_right (by omega), Int.natAbs_natCast] at hre
    have hr : roundNat (amount * den) den = amount := by omega
    rw [hr]
    omega

/-- A larger owed amount never converts to a smaller base-currency amount. -/
theorem convertFloor_mono (num den : Nat) {a b : Nat} (h : a ≤ b) :
    convertFloor num den a ≤ convertFloor num den b := by
  unfold convertFloor
  by_cases ha : a = 0
  · rw [ite_eq_left ha]; omega
  · have hb : ¬ b = 0 := by omega
    rw [ite_eq_right ha, ite_eq_right hb]
    have hm : a * num ≤ b * num := Nat.mul_le_mul_right num h
    have hr : roundNat (a * num) den ≤ roundNat (b * num) den :=
      Nat.div_le_div_right (by omega)
    omega

/-- An account appears in `debtplan.Owed` (positive base balance) if and only if it counts in net
worth and carries a strictly positive owed balance in its own currency. -/
theorem debtInBase_pos_iff (counts positiveOwed : Bool) (balance : Int) (num den : Nat) :
    0 < debtInBase counts positiveOwed balance num den ↔
      counts = true ∧ 0 < rawOwed positiveOwed balance := by
  unfold debtInBase
  cases counts
  · constructor
    · intro h; simp only [Bool.false_eq_true, ite_false] at h; omega
    · intro h; exact absurd h.1 (by decide)
  · simp only [ite_true, true_and]
    by_cases h : rawOwed positiveOwed balance = 0
    · rw [h, convertFloor_zero]
    · have hpos : 0 < rawOwed positiveOwed balance := by omega
      have hge := convertFloor_pos num den (rawOwed positiveOwed balance) hpos
      constructor
      · intro _; exact hpos
      · intro _; omega

/-- A recorded minimum payment (`0 < minPay`) never turns into unknown (`0`) after FX conversion. -/
theorem minInBase_pos_iff (minPay : Int) (num den : Nat) :
    0 < minInBase minPay num den ↔ 0 < minPay := by
  unfold minInBase
  by_cases h : 0 < minPay
  · rw [ite_eq_left h]
    have hge := convertFloor_pos num den minPay.natAbs (by omega)
    constructor
    · intro _; exact h
    · intro _; omega
  · rw [ite_eq_right h]
    constructor
    · intro h0; omega
    · intro hm; exact absurd hm h

/-! ### Single-step accounting conservation -/

/-- Outcome of applying one month's interest and a target payment to a single debt.
The actual payment is capped at `balance + interest`, so the balance never goes below zero and
the final payment pays off the debt to the exact minor unit. -/
structure SingleStep where
  interest : Nat
  paid : Nat
  newBalance : Nat
  deriving DecidableEq, Repr

/-- One month on a single debt: accrue interest `p / q` on `balance`, then pay
`min target (balance + interest)`. -/
def stepDebt (p q target balance : Nat) : SingleStep :=
  let i := Amortize.interest p q balance
  let due := balance + i
  let pay := min target due
  ⟨i, pay, due - pay⟩

/-- **Single-step accounting conservation.** `newBalance + paid = balance + interest`, the payment
never exceeds `balance + interest` or `target`, and when `target ≥ balance + interest` the debt is
cleared cleanly (`newBalance = 0`, `paid = balance + interest`). -/
theorem stepDebt_conserves (p q target balance : Nat) :
    (stepDebt p q target balance).newBalance + (stepDebt p q target balance).paid =
      balance + (stepDebt p q target balance).interest ∧
    (stepDebt p q target balance).paid ≤ target ∧
    (stepDebt p q target balance).paid ≤ balance + (stepDebt p q target balance).interest ∧
    (balance + (stepDebt p q target balance).interest ≤ target →
      (stepDebt p q target balance).newBalance = 0 ∧
      (stepDebt p q target balance).paid = balance + (stepDebt p q target balance).interest) := by
  unfold stepDebt
  dsimp only
  refine ⟨by omega, by omega, by omega, ?_⟩
  intro h
  exact ⟨by omega, by omega⟩

/-! ### Multi-debt ladder, budget conservation, and snowball rollover -/

/-- Total minimum payments across a list of debts. -/
def sumMinimums (debts : List Debt) : Nat := (debts.map Debt.minimum).sum

/-- Monthly budget for a plan: every debt's minimum payment plus the household's extra payment.
When a debt is paid off its minimum stays in `budget` and rolls over to the remaining debts. -/
def monthlyBudget (extra : Nat) (debts : List Debt) : Nat := sumMinimums debts + extra

/-- One month in fixed priority order (e.g., Avalanche sorted by APR descending): accrue interest on
every debt, pay minimums out of `budget`, then pour all remaining budget (extra plus minimums freed
by already-cleared debts) down the ladder in order. Returns updated debts and unspent budget. -/
def monthLadder (q budget : Nat) (debts : List Debt) : List Debt × Nat :=
  let minimums := pour Debt.minimum budget (accrue q debts)
  pour Debt.balance minimums.2 minimums.1

/-- **Multi-debt single-step conservation.** What is owed after one month plus what was paid equals
what was owed before plus that month's interest, to the cent. -/
theorem monthLadder_ties_out (q budget : Nat) (debts : List Debt) :
    owed (monthLadder q budget debts).1 + (budget - (monthLadder q budget debts).2) =
      owed debts + interest q debts := by
  have h1 := accrue_owed q debts
  have h2 := pour_ties_out Debt.minimum (accrue q debts) budget
  have h3 := pour_ties_out Debt.balance
    (pour Debt.minimum budget (accrue q debts)).1
    (pour Debt.minimum budget (accrue q debts)).2
  have h4 := pour_leaves_at_most Debt.minimum (accrue q debts) budget
  have h5 := pour_leaves_at_most Debt.balance
    (pour Debt.minimum budget (accrue q debts)).1
    (pour Debt.minimum budget (accrue q debts)).2
  unfold monthLadder
  dsimp only
  omega

/-- **Budget conservation and snowball rollover.** Total payments in a month never exceed `budget`,
and every unspent cent from freed minimums or extra rolls over down the ladder so money is left
unspent only when all debts are cleared (`owed = 0`). -/
theorem monthLadder_budget_and_rollover (q budget : Nat) (debts : List Debt) :
    budget - (monthLadder q budget debts).2 ≤ budget ∧
    (monthLadder q budget debts).2 ≤ budget ∧
    (0 < (monthLadder q budget debts).2 → owed (monthLadder q budget debts).1 = 0) := by
  have h1 := pour_leaves_at_most Debt.minimum (accrue q debts) budget
  have h2 := pour_leaves_at_most Debt.balance
    (pour Debt.minimum budget (accrue q debts)).1
    (pour Debt.minimum budget (accrue q debts)).2
  have h3 := pour_all (pour Debt.minimum budget (accrue q debts)).1
    (pour Debt.minimum budget (accrue q debts)).2
  unfold monthLadder
  dsimp only
  refine ⟨by omega, by omega, h3⟩

/-- A paid-off debt accrues zero interest. -/
theorem interest_zero_balance (r q : Nat) (hq : 0 < q) : Amortize.interest r q 0 = 0 := by
  unfold Amortize.interest roundNat
  exact Nat.div_eq_of_lt (by omega)

/-- **Snowball rollover.** A cleared debt (`d.balance = 0`) consumes zero budget in `monthLadder`,
so its entire minimum payment stays in `budget` and rolls over to the remaining debts. -/
theorem monthLadder_rollover_cleared (q budget : Nat) (hq : 0 < q) (d : Debt) (hd : d.balance = 0)
    (rest : List Debt) :
    (monthLadder q budget (d :: rest)).2 = (monthLadder q budget rest).2 ∧
    owed (monthLadder q budget (d :: rest)).1 = owed (monthLadder q budget rest).1 := by
  have hi : Amortize.interest d.rate q 0 = 0 := interest_zero_balance d.rate q hq
  have hm0 : ∀ a : Nat, min a 0 = 0 := fun _ => by omega
  have hacc : accrue q (d :: rest) = { d with balance := 0 } :: accrue q rest := by
    simp only [accrue, List.map_cons, hd, hi, Nat.add_zero]
  have hp1 : pour Debt.minimum budget ({ d with balance := 0 } :: accrue q rest) =
      ({ d with balance := 0 } :: (pour Debt.minimum budget (accrue q rest)).1,
       (pour Debt.minimum budget (accrue q rest)).2) := by
    simp only [pour, hm0, Nat.sub_zero]
  have hp2 : ∀ m l, pour Debt.balance m ({ d with balance := 0 } :: l) =
      ({ d with balance := 0 } :: (pour Debt.balance m l).1, (pour Debt.balance m l).2) := by
    intro m l
    simp only [pour, hm0, Nat.sub_zero]
  unfold monthLadder
  rw [hacc, hp1]
  dsimp only
  rw [hp2]
  dsimp only
  simp only [owed, List.map_cons, List.sum_cons, Nat.zero_add]
  exact ⟨trivial, trivial⟩

/-- Runs the fixed-priority debt ladder until nothing is owed, for at most `fuel` months. -/
def runLadder (q budget : Nat) : Nat → List Debt → End
  | 0, debts => ⟨0, 0, 0, debts⟩
  | n + 1, debts =>
    if owed debts = 0 then ⟨0, 0, 0, debts⟩
    else
      let next := monthLadder q budget debts
      let rest := runLadder q budget n next.1
      ⟨rest.months + 1, rest.interest + interest q debts, rest.paid + (budget - next.2), rest.debts⟩

/-- **Multi-month accounting conservation.** Over any number of months, total paid plus ending
balance equals starting balance plus total interest charged: every cent paid goes strictly to
interest or principal reduction. -/
theorem runLadder_ties_out (q budget : Nat) (n : Nat) :
    ∀ debts,
      (runLadder q budget n debts).paid + owed (runLadder q budget n debts).debts =
        owed debts + (runLadder q budget n debts).interest := by
  induction n with
  | zero =>
    intro debts
    simp only [runLadder]
    omega
  | succ n ih =>
    intro debts
    unfold runLadder
    split
    · dsimp only
      omega
    · have h1 := monthLadder_ties_out q budget debts
      have h2 := ih (monthLadder q budget debts).1
      dsimp only
      omega

/-- Total payments over the entire run never exceed `months * budget`. -/
theorem runLadder_paid_le_budget (q budget : Nat) (n : Nat) :
    ∀ debts, (runLadder q budget n debts).paid ≤ (runLadder q budget n debts).months * budget := by
  induction n with
  | zero =>
    intro _
    simp only [runLadder, Nat.zero_mul, Nat.le_refl]
  | succ n ih =>
    intro debts
    unfold runLadder
    split
    · dsimp only
      rw [Nat.zero_mul]
      exact Nat.le_refl 0
    · have h1 := ih (monthLadder q budget debts).1
      dsimp only
      rw [Nat.succ_mul]
      omega

/-! ### Ordering and extra-payment monotonicity -/

/-- Under Avalanche, a strictly higher-APR debt always ranks before a lower-APR debt. -/
theorem before_avalanche_strict (a b : Debt) (h : b.rate < a.rate) :
    before true a b = true := by
  have hne : ¬ a.rate = b.rate := by omega
  unfold before
  dsimp only
  simp only [ite_true]
  rw [ite_eq_right hne]
  dsimp only [Option.or, Option.getD]
  simp only [decide_eq_true_eq]
  exact h

/-- Under Snowball, a strictly smaller-balance debt always ranks before a larger-balance debt. -/
theorem before_snowball_strict (a b : Debt) (h : a.balance < b.balance) :
    before false a b = true := by
  have hne : ¬ a.balance = b.balance := by omega
  unfold before
  dsimp only
  simp only [Bool.false_eq_true, ite_false]
  rw [ite_eq_right hne]
  dsimp only [Option.or, Option.getD]
  simp only [decide_eq_true_eq]
  exact h

/-- Componentwise debt ordering: two debt lists represent the same debts (same id, rate, and
minimum payment) in the same priority order, with every balance in the left list at most the
corresponding balance in the right list. -/
inductive DebtsLe : List Debt → List Debt → Prop where
  | nil : DebtsLe [] []
  | cons (a b : Debt) (as bs : List Debt)
      (hid : a.id = b.id) (hrate : a.rate = b.rate) (hmin : a.minimum = b.minimum)
      (hbal : a.balance ≤ b.balance) (hrest : DebtsLe as bs) :
      DebtsLe (a :: as) (b :: bs)

theorem DebtsLe.refl : ∀ debts, DebtsLe debts debts
  | [] => .nil
  | d :: rest => .cons d d rest rest rfl rfl rfl (Nat.le_refl _) (DebtsLe.refl rest)

theorem DebtsLe.owed_le {as bs : List Debt} (h : DebtsLe as bs) : owed as ≤ owed bs := by
  induction h with
  | nil => exact Nat.le_refl 0
  | cons _ _ _ _ _ _ _ hbal _ ih =>
    simp only [owed, List.map_cons, List.sum_cons] at ih ⊢
    omega

theorem DebtsLe.interest_le (q : Nat) {as bs : List Debt} (h : DebtsLe as bs) :
    interest q as ≤ interest q bs := by
  induction h with
  | nil => exact Nat.le_refl 0
  | cons _ b _ _ _ hrate _ hbal _ ih =>
    simp only [PayoffPlan.interest, List.map_cons, List.sum_cons] at ih ⊢
    rw [hrate]
    have hi := Amortize.interest_mono b.rate q hbal
    omega

theorem DebtsLe.accrue (q : Nat) {as bs : List Debt} (h : DebtsLe as bs) :
    DebtsLe (PayoffPlan.accrue q as) (PayoffPlan.accrue q bs) := by
  induction h with
  | nil => exact .nil
  | cons _ b _ _ hid hrate hmin hbal _ ih =>
    simp only [PayoffPlan.accrue, List.map_cons]
    refine .cons _ _ _ _ hid hrate hmin ?_ ih
    dsimp only
    rw [hrate]
    have hi := Amortize.interest_mono b.rate q hbal
    omega

theorem DebtsLe.pour_minimum {as bs : List Debt} (h : DebtsLe as bs) :
    ∀ {m1 m2 : Nat}, m2 ≤ m1 →
      DebtsLe (PayoffPlan.pour Debt.minimum m1 as).1 (PayoffPlan.pour Debt.minimum m2 bs).1 ∧
      (PayoffPlan.pour Debt.minimum m2 bs).2 ≤ (PayoffPlan.pour Debt.minimum m1 as).2 := by
  induction h with
  | nil =>
    intro _ _ hm
    exact ⟨.nil, hm⟩
  | cons a b _ _ hid hrate hmin hbal _ ih =>
    intro m1 m2 hm
    have hm' : m2 - min m2 (min b.minimum b.balance) ≤ m1 - min m1 (min a.minimum a.balance) := by
      omega
    have hbal' : a.balance - min m1 (min a.minimum a.balance) ≤
        b.balance - min m2 (min b.minimum b.balance) := by
      omega
    obtain ⟨hlist, hrem⟩ := ih hm'
    simp only [PayoffPlan.pour]
    exact ⟨.cons _ _ _ _ hid hrate hmin hbal' hlist, hrem⟩

theorem DebtsLe.pour_balance {as bs : List Debt} (h : DebtsLe as bs) :
    ∀ {m1 m2 : Nat}, m2 ≤ m1 →
      DebtsLe (PayoffPlan.pour Debt.balance m1 as).1 (PayoffPlan.pour Debt.balance m2 bs).1 ∧
      (PayoffPlan.pour Debt.balance m2 bs).2 ≤ (PayoffPlan.pour Debt.balance m1 as).2 := by
  induction h with
  | nil =>
    intro _ _ hm
    exact ⟨.nil, hm⟩
  | cons a b _ _ hid hrate hmin hbal _ ih =>
    intro m1 m2 hm
    have hm' : m2 - min m2 (min b.balance b.balance) ≤ m1 - min m1 (min a.balance a.balance) := by
      omega
    have hbal' : a.balance - min m1 (min a.balance a.balance) ≤
        b.balance - min m2 (min b.balance b.balance) := by
      omega
    obtain ⟨hlist, hrem⟩ := ih hm'
    simp only [PayoffPlan.pour]
    exact ⟨.cons _ _ _ _ hid hrate hmin hbal' hlist, hrem⟩

theorem DebtsLe.monthLadder (q : Nat) {as bs : List Debt} (h : DebtsLe as bs)
    {b1 b2 : Nat} (hb : b2 ≤ b1) :
    DebtsLe (CashFlux.DebtPlan.monthLadder q b1 as).1 (CashFlux.DebtPlan.monthLadder q b2 bs).1 := by
  have hacc := h.accrue q
  obtain ⟨hminList, hminRem⟩ := hacc.pour_minimum hb
  exact (hminList.pour_balance hminRem).1

/-- **Monotonicity of a debt payoff ladder.** With a larger monthly budget (e.g., a larger extra
payment) or smaller starting balances, the ladder never takes more months, never pays more total
interest, and never leaves a larger remaining balance. -/
theorem runLadder_mono (q : Nat) (n : Nat) :
    ∀ {as bs : List Debt} {b1 b2 : Nat}, DebtsLe as bs → b2 ≤ b1 →
      (runLadder q b1 n as).months ≤ (runLadder q b2 n bs).months ∧
      (runLadder q b1 n as).interest ≤ (runLadder q b2 n bs).interest ∧
      owed (runLadder q b1 n as).debts ≤ owed (runLadder q b2 n bs).debts := by
  induction n with
  | zero =>
    intro _ _ _ _ h _
    exact ⟨Nat.le_refl 0, Nat.le_refl 0, h.owed_le⟩
  | succ n ih =>
    intro as bs b1 b2 h hb
    have ho := h.owed_le
    unfold runLadder
    by_cases ha : owed as = 0
    · rw [ite_eq_left ha]
      by_cases hb0 : owed bs = 0
      · rw [ite_eq_left hb0]
        exact ⟨Nat.le_refl 0, Nat.le_refl 0, ho⟩
      · rw [ite_eq_right hb0]
        dsimp only
        exact ⟨by omega, by omega, by omega⟩
    · have hb0 : ¬ owed bs = 0 := by omega
      rw [ite_eq_right ha, ite_eq_right hb0]
      dsimp only
      have hnext := h.monthLadder q hb
      have hi := h.interest_le q
      obtain ⟨hm, hint, hend⟩ := ih hnext hb
      exact ⟨by omega, by omega, hend⟩

/-- **Larger extra payment never finishes later or costs more total interest.**
On any debt ladder, raising the monthly extra payment from `extra1` to `extra2 ≥ extra1` never
increases months to payoff, total interest paid, or remaining balance after `n` months. -/
theorem extra_monotonicity (q n extra1 extra2 : Nat) (debts : List Debt)
    (h : extra1 ≤ extra2) :
    (runLadder q (monthlyBudget extra2 debts) n debts).months ≤
      (runLadder q (monthlyBudget extra1 debts) n debts).months ∧
    (runLadder q (monthlyBudget extra2 debts) n debts).interest ≤
      (runLadder q (monthlyBudget extra1 debts) n debts).interest ∧
    owed (runLadder q (monthlyBudget extra2 debts) n debts).debts ≤
      owed (runLadder q (monthlyBudget extra1 debts) n debts).debts := by
  have hb : monthlyBudget extra1 debts ≤ monthlyBudget extra2 debts := by
    unfold monthlyBudget; omega
  exact runLadder_mono q n (DebtsLe.refl debts) hb

/-- If `extra1` clears every debt within `n` months, then any larger `extra2 ≥ extra1` also clears
every debt within `n` months, finishes no later, and costs no more total interest or total paid. -/
theorem extra_clears_and_saves (q n extra1 extra2 : Nat) (debts : List Debt)
    (h : extra1 ≤ extra2)
    (hclear : owed (runLadder q (monthlyBudget extra1 debts) n debts).debts = 0) :
    owed (runLadder q (monthlyBudget extra2 debts) n debts).debts = 0 ∧
    (runLadder q (monthlyBudget extra2 debts) n debts).months ≤
      (runLadder q (monthlyBudget extra1 debts) n debts).months ∧
    (runLadder q (monthlyBudget extra2 debts) n debts).interest ≤
      (runLadder q (monthlyBudget extra1 debts) n debts).interest ∧
    (runLadder q (monthlyBudget extra2 debts) n debts).paid ≤
      (runLadder q (monthlyBudget extra1 debts) n debts).paid := by
  obtain ⟨hm, hi, ho⟩ := extra_monotonicity q n extra1 extra2 debts h
  have hclear2 : owed (runLadder q (monthlyBudget extra2 debts) n debts).debts = 0 := by omega
  have ht1 := runLadder_ties_out q (monthlyBudget extra1 debts) n debts
  have ht2 := runLadder_ties_out q (monthlyBudget extra2 debts) n debts
  exact ⟨hclear2, hm, hi, by omega⟩

/-- Active debts extracted from two accounts, omitting any account with base balance `0`. -/
def activeDebts (bal0 rate0 min0 bal1 rate1 min1 : Nat) : List Debt :=
  (if bal0 = 0 then [] else [⟨0, bal0, rate0, min0⟩]) ++
  (if bal1 = 0 then [] else [⟨1, bal1, rate1, min1⟩])

end CashFlux.DebtPlan
