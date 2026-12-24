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

end CashFlux.Debt
