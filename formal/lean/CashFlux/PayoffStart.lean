/-
SPDX-License-Identifier: MIT

A plan for several debts whose first payments fall in different calendar months. The payment of one may be open while those of
the others are made. The plan goes by calendar months: a debt waits until the month of its first payment, its minimum is not
part of the money before that, and the extra of a month that went with a payment that is made is not there again. What no debt
could take is there in the month after.
Go: payoff.BuildPlanChecked with payoff.Debt.Starts, payoff.Target, kernel/debt.align.
-/
import CashFlux.PayoffPlan

namespace CashFlux.PayoffStart

open CashFlux.PayoffPlan

/-- A debt has begun when the months before its first payment are over. Months count from 1. -/
def begun (starts : Nat → Nat) (m : Nat) (d : Debt) : Bool := decide (starts d.id < m)

def minimums (debts : List Debt) : Nat := (debts.map Debt.minimum).sum

/-- The money of a month: what is left of the month before, the extra once it is not spent any more, and the minimums of the
debts that have begun. -/
def money (starts : Nat → Nat) (spent extra rest m : Nat) (debts : List Debt) : Nat :=
  rest + (if spent < m then extra else 0) + minimums (debts.filter (begun starts m))

/-- One month of the debts that have begun. The others wait. -/
def monthFrom (starts : Nat → Nat) (avalanche : Bool) (q spent extra rest m : Nat) (debts : List Debt) : List Debt × Nat :=
  let out := month avalanche q (money starts spent extra rest m debts) (debts.filter (begun starts m))
  (out.1 ++ debts.filter (fun d => !begun starts m d), out.2)

theorem owed_append (a b : List Debt) : owed (a ++ b) = owed a + owed b := by
  simp [owed, List.map_append, List.sum_append]

theorem owed_split (p : Debt → Bool) (debts : List Debt) :
    owed (debts.filter p) + owed (debts.filter fun d => !p d) = owed debts := by
  induction debts with
  | nil => rfl
  | cons d rest ih =>
    simp only [owed] at *
    cases h : p d <;> simp [h] <;> omega

/-- **No money is lost and none is made up**, also while debts wait: what is owed after a month and the money of the month are
what was owed, the interest of the debts that have begun, and what is left for the next month. -/
theorem monthFrom_ties_out (starts : Nat → Nat) (avalanche : Bool) (q spent extra rest m : Nat) (debts : List Debt) :
    owed (monthFrom starts avalanche q spent extra rest m debts).1 + money starts spent extra rest m debts =
      owed debts + interest q (debts.filter (begun starts m)) + (monthFrom starts avalanche q spent extra rest m debts).2 := by
  have h1 := month_ties_out avalanche q (money starts spent extra rest m debts) (debts.filter (begun starts m))
  have h2 := owed_split (begun starts m) debts
  simp only [monthFrom, owed_append]
  omega

/-- **Money is left for the next month only when nothing is owed on the debts that have begun.** -/
theorem monthFrom_uses_money (starts : Nat → Nat) (avalanche : Bool) (q spent extra rest m : Nat) (debts : List Debt) :
    (monthFrom starts avalanche q spent extra rest m debts).2 ≤ money starts spent extra rest m debts ∧
      (0 < (monthFrom starts avalanche q spent extra rest m debts).2 →
        owed (monthFrom starts avalanche q spent extra rest m debts).1 = owed (debts.filter fun d => !begun starts m d)) := by
  have h := month_uses_budget avalanche q (money starts spent extra rest m debts) (debts.filter (begun starts m))
  refine ⟨h.1, fun hp => ?_⟩
  have := h.2 hp
  simp only [monthFrom, owed_append]
  omega

/-- Runs the plan from month `m` on until nothing is owed, for at most `fuel` months. -/
def runFrom (starts : Nat → Nat) (avalanche : Bool) (q spent extra : Nat) : Nat → Nat → Nat → List Debt → End
  | 0, _, _, debts => ⟨0, 0, 0, debts⟩
  | n + 1, m, rest, debts =>
    if owed debts = 0 then ⟨0, 0, 0, debts⟩
    else
      let next := monthFrom starts avalanche q spent extra rest m debts
      let after := runFrom starts avalanche q spent extra n (m + 1) next.2 next.1
      ⟨after.months + 1, after.interest + interest q (debts.filter (begun starts m)),
        after.paid + (money starts spent extra rest m debts - next.2), after.debts⟩

/-- One month of the run, while something is owed. -/
theorem runFrom_step (starts : Nat → Nat) (avalanche : Bool) (q spent extra n m rest : Nat) (debts : List Debt) (h : owed debts ≠ 0) :
    runFrom starts avalanche q spent extra (n + 1) m rest debts =
      let next := monthFrom starts avalanche q spent extra rest m debts
      let after := runFrom starts avalanche q spent extra n (m + 1) next.2 next.1
      ⟨after.months + 1, after.interest + interest q (debts.filter (begun starts m)),
        after.paid + (money starts spent extra rest m debts - next.2), after.debts⟩ := by
  simp only [runFrom, h, ite_false]

/-- **Everything paid is what was owed plus the interest**, less what is still owed, whenever the debts begin. -/
theorem runFrom_ties_out (starts : Nat → Nat) (avalanche : Bool) (q spent extra n : Nat) :
    ∀ m rest debts, (runFrom starts avalanche q spent extra n m rest debts).paid +
        owed (runFrom starts avalanche q spent extra n m rest debts).debts =
      owed debts + (runFrom starts avalanche q spent extra n m rest debts).interest := by
  induction n with
  | zero => intro m r d; simp [runFrom]
  | succ n ih =>
    intro m r d
    unfold runFrom
    split
    · simp
    · have h1 := monthFrom_ties_out starts avalanche q spent extra r m d
      have h2 := (monthFrom_uses_money starts avalanche q spent extra r m d).1
      have := ih (m + 1) (monthFrom starts avalanche q spent extra r m d).2 (monthFrom starts avalanche q spent extra r m d).1
      simp only
      omega

/-- Only which debts have begun in each month counts, and whether the extra is spent, not how the months are numbered. -/
theorem runFrom_congr {s s' : Nat → Nat} {spent spent' : Nat} (avalanche : Bool) (q extra n : Nat) :
    ∀ m m', (∀ k i, s i < m + k ↔ s' i < m' + k) → (∀ k, spent < m + k ↔ spent' < m' + k) →
      ∀ rest debts, runFrom s avalanche q spent extra n m rest debts = runFrom s' avalanche q spent' extra n m' rest debts := by
  induction n with
  | zero => intros; rfl
  | succ n ih =>
    intro m m' hs he rest debts
    have hb : begun s m = begun s' m' := by
      funext d; simpa [begun] using hs 0 d.id
    have hx : (spent < m) = (spent' < m') := by simpa using he 0
    have hm : money s spent extra rest m debts = money s' spent' extra rest m' debts := by
      simp only [money, hb, hx]
    have hf : monthFrom s avalanche q spent extra rest m debts = monthFrom s' avalanche q spent' extra rest m' debts := by
      simp only [monthFrom, hm, hb]
    have hi := ih (m + 1) (m' + 1) (fun k i => by have := hs (k + 1) i; omega) (fun k => by have := he (k + 1); omega)
    simp only [runFrom, hf, hm, hb, hi]

/-- **When all debts have begun it is the plan of `PayoffPlan.month`**, with the extra and all minimums as its budget. -/
theorem monthFrom_all (starts : Nat → Nat) (avalanche : Bool) (q spent extra m : Nat) (debts : List Debt)
    (h : ∀ d ∈ debts, starts d.id < m) (he : spent < m) :
    monthFrom starts avalanche q spent extra 0 m debts = month avalanche q (extra + minimums debts) debts := by
  have h1 : debts.filter (begun starts m) = debts := List.filter_eq_self.mpr (by simpa [begun] using h)
  have h2 : debts.filter (fun d => !begun starts m d) = [] := List.filter_eq_nil_iff.mpr (by simpa [begun] using h)
  simp [monthFrom, money, h1, h2, he]

/-- A debt after its interest and its minimum payment. -/
def afterMinimum (q : Nat) (d : Debt) : Debt :=
  { d with balance := d.balance + Amortize.interest d.rate q d.balance - d.minimum }

/-- The first month of a plan in which only one payment is still open and the extra is spent is that payment. -/
theorem first_month_is_the_open_payment (avalanche : Bool) (q extra : Nat) (a : Debt) (others : List Debt) (starts : Nat → Nat)
    (ha : starts a.id = 0) (ho : ∀ d ∈ others, starts d.id = 1)
    (hm : a.minimum ≤ a.balance + Amortize.interest a.rate q a.balance) :
    monthFrom starts avalanche q 1 extra 0 1 (a :: others) = (afterMinimum q a :: others, 0) := by
  have hno : others.filter (begun starts 1) = [] :=
    List.filter_eq_nil_iff.mpr (by intro d hd; simp [begun, ho d hd])
  have hall : others.filter (fun d => !begun starts 1 d) = others :=
    List.filter_eq_self.mpr (by intro d hd; simp [begun, ho d hd])
  have hab : begun starts 1 a = true := by simp [begun, ha]
  simp only [monthFrom, money, List.filter_cons, hab, hno, hall, minimums, List.map_cons, List.map_nil, List.sum_cons,
    List.sum_nil, Bool.not_true, Bool.false_eq_true, ite_false, ite_true, month, accrue, pour, Nat.lt_irrefl]
  simp [pour, afterMinimum, Nat.min_eq_left hm]

/-- **Paying what is open moves no end.** While the payment of one debt is open and those of the others are made, the plan is
that payment, and then the plan as it is once it is paid, month for month: the same interest, the same end of every debt. -/
theorem paying_what_is_open_moves_nothing (avalanche : Bool) (q extra n : Nat) (a : Debt) (others : List Debt) (starts : Nat → Nat)
    (ha : starts a.id = 0) (ho : ∀ i, starts i ≤ 1) (hw : ∀ d ∈ others, starts d.id = 1)
    (hm : a.minimum ≤ a.balance + Amortize.interest a.rate q a.balance) (hb : owed (a :: others) ≠ 0) :
    let before := runFrom starts avalanche q 1 extra (n + 1) 1 0 (a :: others)
    let after := runFrom (fun _ => 0) avalanche q 0 extra n 1 0 (afterMinimum q a :: others)
    before.months = after.months + 1 ∧ before.interest = after.interest + Amortize.interest a.rate q a.balance ∧
      before.paid = after.paid + a.minimum ∧ before.debts = after.debts := by
  have h1 := first_month_is_the_open_payment avalanche q extra a others starts ha hw hm
  have hno : others.filter (begun starts 1) = [] :=
    List.filter_eq_nil_iff.mpr (by intro d hd; simp [begun, hw d hd])
  have hab : begun starts 1 a = true := by simp [begun, ha]
  have hrun : ∀ rest debts, runFrom starts avalanche q 1 extra n (1 + 1) rest debts =
      runFrom (fun _ => 0) avalanche q 0 extra n 1 rest debts :=
    runFrom_congr avalanche q extra n 2 1 (fun k i => by have := ho i; omega) (fun k => by omega)
  dsimp only
  rw [runFrom_step _ _ _ _ _ _ _ _ _ hb, h1]
  simp only [hrun]
  refine ⟨trivial, ?_, ?_, trivial⟩
  · simp [interest, hab, hno]
  · simp [money, minimums, hab, hno]

/-- The debt that gets the extra: the first one of the order by what is left after the payment of the first month, which those
that wait have made already. -/
def target (starts : Nat → Nat) (avalanche : Bool) (q : Nat) (debts : List Debt) : Option Debt :=
  (((debts.map fun d => if begun starts 1 d then afterMinimum q d else d).filter fun d => decide (0 < d.balance)).mergeSort
    (before avalanche)).head?

end CashFlux.PayoffStart
