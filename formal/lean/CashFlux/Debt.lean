/-
SPDX-License-Identifier: MIT

The household's plan for its debts: a first month in which something was paid already, and what one new
loan in place of some debts changes. Go: payoff.BuildPlanChecked and internal/kernel/debt.
-/
import CashFlux.PayoffPlan

namespace CashFlux.Debt
open CashFlux.PayoffPlan

/-- The debts with other minimum payments. -/
def with_ (minimum : Debt → Nat) (debts : List Debt) : List Debt :=
  debts.map fun d => { d with minimum := minimum d }

theorem owed_with (minimum : Debt → Nat) (debts : List Debt) : owed (with_ minimum debts) = owed debts := by
  simp [owed, with_, List.map_map, Function.comp_def]

theorem interest_with (minimum : Debt → Nat) (q : Nat) (debts : List Debt) :
    interest q (with_ minimum debts) = interest q debts := by
  simp [interest, with_, List.map_map, Function.comp_def]

/-- The money of the first month: the budget less what was paid ahead, but never less than the
minimums that are still open. -/
def firstMoney (budget : Nat) (ahead : Nat → Nat) (debts : List Debt) : Nat :=
  max (budget - (debts.map fun d => ahead d.id).sum) (debts.map fun d => d.minimum - ahead d.id).sum

/-- The plan when something was paid ahead. -/
def runAhead (avalanche : Bool) (q budget : Nat) (ahead minimum : Nat → Nat) (n : Nat) (debts : List Debt) : End :=
  if owed debts = 0 then ⟨0, 0, 0, debts⟩
  else
    let money := firstMoney budget ahead debts
    let first := month avalanche q money (with_ (fun d => d.minimum - ahead d.id) debts)
    let rest := run avalanche q budget n (with_ (fun d => minimum d.id) first.1)
    ⟨rest.months + 1, rest.interest + interest q debts, rest.paid + (money - first.2), rest.debts⟩

/-- **Everything paid is what was owed plus the interest**, also after a first month like that. -/
theorem runAhead_ties_out (avalanche : Bool) (q budget : Nat) (ahead minimum : Nat → Nat) (n : Nat) (debts : List Debt) :
    (runAhead avalanche q budget ahead minimum n debts).paid + owed (runAhead avalanche q budget ahead minimum n debts).debts =
      owed debts + (runAhead avalanche q budget ahead minimum n debts).interest := by
  unfold runAhead
  split
  · simp
  · have h1 := month_ties_out avalanche q (firstMoney budget ahead debts) (with_ (fun d => d.minimum - ahead d.id) debts)
    have h2 := (month_uses_budget avalanche q (firstMoney budget ahead debts) (with_ (fun d => d.minimum - ahead d.id) debts)).1
    have h3 := run_ties_out avalanche q budget n
      (with_ (fun d => minimum d.id) (month avalanche q (firstMoney budget ahead debts) (with_ (fun d => d.minimum - ahead d.id) debts)).1)
    rw [owed_with, interest_with] at h1
    rw [owed_with] at h3
    simp only
    omega

/-- **What a new loan costs more is what is paid more.** Both plans end; the new one starts with the fee
on top. So comparing the interest with the fee compares all the money that leaves the household. -/
theorem combined_difference (owed fee interest interest' paid paid' : Int)
    (h : paid = owed + interest) (h' : paid' = owed + fee + interest') :
    paid' - paid = (interest' + fee) - interest := by omega

/-! ### Fixed-term debts and consolidation schedules (`payoff.BuildPlanChecked`, `debt.Combine`) -/

/-- What a debt is due in month `m` (1-based) before any extra budget: all that is owed in the final
month of its term (`term d.id = m`), otherwise its minimum capped at its balance. Matches
`owing.due` in `internal/payoff/strategy.go`. -/
def dueFor (term : Nat → Nat) (m : Nat) (d : Debt) : Nat :=
  if term d.id = m then d.balance else min d.minimum d.balance

/-- One month with optional fixed-term settlement (`payMonth` in `internal/payoff/strategy.go`):
accrue interest on every debt, raise the budget to cover all `dueFor` amounts if a term ends this
month, pay each debt its `dueFor`, then pour any remaining budget in strategy order.
Returns `(nextDebts, paidThisMonth)`. -/
def monthTerm (avalanche : Bool) (q budget m : Nat) (term : Nat → Nat) (debts : List Debt) :
    List Debt × Nat :=
  let grown := accrue q debts
  let least := (grown.map (dueFor term m)).sum
  let eff := max budget least
  let mins := pour (dueFor term m) eff grown
  let final := pour Debt.balance mins.2 (mins.1.mergeSort (before avalanche))
  (final.1, eff - final.2)

/-- **One month with term settlement ties out.** What is owed after the month plus what was paid
equals what was owed before plus the month's interest, to the cent. -/
theorem monthTerm_ties_out (avalanche : Bool) (q budget m : Nat) (term : Nat → Nat) (debts : List Debt) :
    owed (monthTerm avalanche q budget m term debts).1 + (monthTerm avalanche q budget m term debts).2 =
      owed debts + interest q debts := by
  have h1 := accrue_owed q debts
  have h2 := pour_ties_out (dueFor term m) (accrue q debts) (max budget ((accrue q debts).map (dueFor term m)).sum)
  have h3 := pour_ties_out Debt.balance
    ((pour (dueFor term m) (max budget ((accrue q debts).map (dueFor term m)).sum) (accrue q debts)).1.mergeSort (before avalanche))
    (pour (dueFor term m) (max budget ((accrue q debts).map (dueFor term m)).sum) (accrue q debts)).2
  have h4 := owed_perm (List.mergeSort_perm
    (pour (dueFor term m) (max budget ((accrue q debts).map (dueFor term m)).sum) (accrue q debts)).1
    (before avalanche))
  have hle1 := pour_leaves_at_most (dueFor term m) (accrue q debts)
    (max budget ((accrue q debts).map (dueFor term m)).sum)
  have hle2 := pour_leaves_at_most Debt.balance
    ((pour (dueFor term m) (max budget ((accrue q debts).map (dueFor term m)).sum) (accrue q debts)).1.mergeSort (before avalanche))
    (pour (dueFor term m) (max budget ((accrue q debts).map (dueFor term m)).sum) (accrue q debts)).2
  simp only [monthTerm]
  omega

/-- Runs months `m, m+1, ...` for at most `fuel` months with fixed-term settlement, matching
`payoff.BuildPlanChecked` from month 2 onward. -/
def runFrom (avalanche : Bool) (q budget : Nat) (term : Nat → Nat) : Nat → Nat → List Debt → End
  | 0, _, debts => ⟨0, 0, 0, debts⟩
  | fuel + 1, m, debts =>
    if owed debts = 0 then ⟨0, 0, 0, debts⟩
    else
      let step := monthTerm avalanche q budget m term debts
      let rest := runFrom avalanche q budget term fuel (m + 1) step.1
      ⟨rest.months + 1, rest.interest + interest q debts, rest.paid + step.2, rest.debts⟩

/-- **A fixed-term payoff schedule ties out.** -/
theorem runFrom_ties_out (avalanche : Bool) (q budget : Nat) (term : Nat → Nat) (fuel : Nat) :
    ∀ m debts, (runFrom avalanche q budget term fuel m debts).paid +
        owed (runFrom avalanche q budget term fuel m debts).debts =
      owed debts + (runFrom avalanche q budget term fuel m debts).interest := by
  induction fuel with
  | zero => intro m debts; simp [runFrom]
  | succ fuel ih =>
    intro m debts
    unfold runFrom
    split
    · simp
    · have h1 := monthTerm_ties_out avalanche q budget m term debts
      have h2 := ih (m + 1) (monthTerm avalanche q budget m term debts).1
      simp only
      omega

/-- First-month budget when some debts were paid ahead, including `goneAhead` carried over from
replaced debts (`newRun` in `internal/payoff/strategy.go` with `gone.Ahead` from `debt.combine`). -/
def firstMoneyWith (budget goneAhead : Nat) (ahead : Nat → Nat) (debts : List Debt) : Nat :=
  max (budget - goneAhead - (debts.map fun d => ahead d.id).sum)
    (debts.map fun d => d.minimum - ahead d.id).sum

/-- Full schedule matching `payoff.BuildPlanChecked` with both `Ahead` payments (including `goneAhead`
on a zero-balance carried-over debt) and fixed-term `Term` settlement. -/
def runPlan (avalanche : Bool) (q budget goneAhead : Nat)
    (ahead minimum term : Nat → Nat) (fuel : Nat) (debts : List Debt) : End :=
  if owed debts = 0 then ⟨0, 0, 0, debts⟩
  else
    let money := firstMoneyWith budget goneAhead ahead debts
    let first := monthTerm avalanche q money 1 term (with_ (fun d => d.minimum - ahead d.id) debts)
    let rest := runFrom avalanche q budget term fuel 2 (with_ (fun d => minimum d.id) first.1)
    ⟨rest.months + 1, rest.interest + interest q debts, rest.paid + first.2, rest.debts⟩

/-- **Everything paid in a full schedule (with ahead payments and fixed terms) equals what was owed
plus total interest**, minus what is still owed. -/
theorem runPlan_ties_out (avalanche : Bool) (q budget goneAhead : Nat)
    (ahead minimum term : Nat → Nat) (fuel : Nat) (debts : List Debt) :
    (runPlan avalanche q budget goneAhead ahead minimum term fuel debts).paid +
        owed (runPlan avalanche q budget goneAhead ahead minimum term fuel debts).debts =
      owed debts + (runPlan avalanche q budget goneAhead ahead minimum term fuel debts).interest := by
  unfold runPlan
  split
  · simp
  · have h1 := monthTerm_ties_out avalanche q (firstMoneyWith budget goneAhead ahead debts) 1 term
      (with_ (fun d => d.minimum - ahead d.id) debts)
    have h2 := runFrom_ties_out avalanche q budget term fuel 2
      (with_ (fun d => minimum d.id)
        (monthTerm avalanche q (firstMoneyWith budget goneAhead ahead debts) 1 term
          (with_ (fun d => d.minimum - ahead d.id) debts)).1)
    rw [owed_with, interest_with] at h1
    rw [owed_with] at h2
    simp only
    omega

theorem owed_append (a b : List Debt) : owed (a ++ b) = owed a + owed b := by
  simp [owed, List.map_append, List.sum_append]

/-- **Consolidation schedule difference.** When `replaced` debts in `kept ++ replaced` are replaced by
a single loan whose balance is `owed replaced + fee` (carrying over any `ahead` payments and fixing
a loan term), and both Go payoff schedules clear every debt (`owed ... = 0`), the difference in total
money paid across the two schedules equals `(next.interest + fee) - saved.interest` to the cent. -/
theorem combined_schedule_difference
    (avalanche : Bool) (q budget budget' goneAhead fee : Nat)
    (ahead ahead' minimum minimum' term term' : Nat → Nat)
    (fuel : Nat) (kept replaced : List Debt) (loan : Debt)
    (hloan : loan.balance = owed replaced + fee)
    (hsaved : owed (runPlan avalanche q budget 0 ahead minimum term fuel (kept ++ replaced)).debts = 0)
    (hnext : owed (runPlan avalanche q budget' goneAhead ahead' minimum' term' fuel (kept ++ [loan])).debts = 0) :
    let saved := runPlan avalanche q budget 0 ahead minimum term fuel (kept ++ replaced)
    let next := runPlan avalanche q budget' goneAhead ahead' minimum' term' fuel (kept ++ [loan])
    (next.paid : Int) - saved.paid = (next.interest + fee : Int) - saved.interest := by
  have h1 := runPlan_ties_out avalanche q budget 0 ahead minimum term fuel (kept ++ replaced)
  have h2 := runPlan_ties_out avalanche q budget' goneAhead ahead' minimum' term' fuel (kept ++ [loan])
  have ho1 : owed (kept ++ replaced) = owed kept + owed replaced := owed_append kept replaced
  have ho2 : owed (kept ++ [loan]) = owed kept + owed replaced + fee := by
    rw [owed_append]
    simp [owed, hloan]
    omega
  rw [hsaved, ho1] at h1
  rw [hnext, ho2] at h2
  dsimp only
  omega

/-- Same conservation result directly for `runAhead` (without fixed terms). -/
theorem combined_runAhead_difference
    (avalanche : Bool) (q budget budget' fee : Nat)
    (ahead ahead' minimum minimum' : Nat → Nat)
    (fuel : Nat) (kept replaced : List Debt) (loan : Debt)
    (hloan : loan.balance = owed replaced + fee)
    (hsaved : owed (runAhead avalanche q budget ahead minimum fuel (kept ++ replaced)).debts = 0)
    (hnext : owed (runAhead avalanche q budget' ahead' minimum' fuel (kept ++ [loan])).debts = 0) :
    let saved := runAhead avalanche q budget ahead minimum fuel (kept ++ replaced)
    let next := runAhead avalanche q budget' ahead' minimum' fuel (kept ++ [loan])
    (next.paid : Int) - saved.paid = (next.interest + fee : Int) - saved.interest := by
  have h1 := runAhead_ties_out avalanche q budget ahead minimum fuel (kept ++ replaced)
  have h2 := runAhead_ties_out avalanche q budget' ahead' minimum' fuel (kept ++ [loan])
  have ho1 : owed (kept ++ replaced) = owed kept + owed replaced := owed_append kept replaced
  have ho2 : owed (kept ++ [loan]) = owed kept + owed replaced + fee := by
    rw [owed_append]
    simp [owed, hloan]
    omega
  rw [hsaved, ho1] at h1
  rw [hnext, ho2] at h2
  dsimp only
  omega

/-! ### Taxes and insurance in the first payment (`repay.Household.Opening`, `Debts.plan`) -/

/-- What was paid ahead toward a debt's first payment: `payment` is the principal-and-interest part of the
minimum, `rest` what is left to pay by that day with taxes and insurance, and `taxes` what will be booked for
those with it. It is below zero when the debt gets more than `payment`. -/
def paidAhead (payment rest taxes : Nat) : Int := min (payment : Int) ((payment : Int) - ((rest : Int) - taxes))

/-- What the first payment adds to the debt, because it does not cover the taxes and insurance that are booked. -/
def addedTaxes (rest taxes : Nat) : Nat := taxes - rest

/-- **The first payment adds up**: what the debt gets of it and the taxes are what is left to pay, and what that
does not cover is owed on top. -/
theorem first_payment_adds_up (payment rest taxes : Nat) :
    ((payment : Int) - paidAhead payment rest taxes) + taxes = rest + (addedTaxes rest taxes : Int) := by
  unfold paidAhead addedTaxes; omega

/-- **A whole payment is nothing ahead.** -/
theorem paidAhead_whole (payment includes : Nat) : paidAhead payment (payment + includes) includes = 0 := by
  unfold paidAhead; omega

/-- **Only taxes that were booked are taken off.** A part of the payment for which none were booked went to the
debt with all of it, up to the payment. -/
theorem paidAhead_part (payment includes found : Nat) (h : found ≤ payment + includes) :
    paidAhead payment (payment + includes - found) includes = (min payment found : Nat) := by
  unfold paidAhead; omega

/-- Once they are booked, the part went to the debt without them. -/
theorem paidAhead_booked (payment includes found : Nat) (hi : includes ≤ found) (h : found ≤ payment + includes) :
    paidAhead payment (payment + includes - found) 0 = (found - includes : Nat) := by
  unfold paidAhead; omega

/-- **What was paid ahead never exceeds the minimum**, so it never dips into money meant for other debts. -/
theorem paidAhead_le_payment (payment rest taxes : Nat) : paidAhead payment rest taxes ≤ payment := by
  unfold paidAhead; omega

/-- What is left of a due date and the taxes that come with it, when `found` came in for it and none were booked:
the next one is whole when it is `done`, and so is one that the app books by itself although it is paid. -/
def restOf (payment includes found : Nat) (done : Bool) : Nat × Nat :=
  if done then (payment + includes, includes)
  else if found ≥ payment + includes then (payment + includes, 0)
  else (payment + includes - found, includes)

private theorem sum_ahead_plus_remaining (ahead : Nat → Nat) (debts : List Debt)
    (h : ∀ d ∈ debts, ahead d.id ≤ d.minimum) :
    (debts.map fun d => ahead d.id).sum + (debts.map fun d => d.minimum - ahead d.id).sum =
      (debts.map Debt.minimum).sum := by
  induction debts with
  | nil => simp
  | cons d ds ih =>
    have hd : ahead d.id ≤ d.minimum := h d (List.mem_cons_self ..)
    have hds := ih (fun x hx => h x (List.mem_cons_of_mem d hx))
    simp only [List.map_cons, List.sum_cons]
    omega

/-- **When no debt is paid past its minimum, `firstMoney` keeps the entire `extra` budget for
other debts.** Paying one more cent toward a debt's minimum (up to the full payment) lowers the
first-month budget and that debt's remaining minimum by the exact same amount. -/
theorem firstMoney_keeps_extra (extra : Nat) (ahead : Nat → Nat) (debts : List Debt)
    (h : ∀ d ∈ debts, ahead d.id ≤ d.minimum) :
    firstMoney (extra + (debts.map Debt.minimum).sum) ahead debts =
      extra + (debts.map fun d => d.minimum - ahead d.id).sum := by
  unfold firstMoney
  have hsum := sum_ahead_plus_remaining ahead debts h
  omega

end CashFlux.Debt
