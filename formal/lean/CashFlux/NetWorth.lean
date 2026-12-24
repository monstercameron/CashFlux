/-
SPDX-License-Identifier: MIT

What accounts add to net worth and how a change over a time splits into steps.
Go: attribution.BuildBridge, balancesheet.SideOf, balancesheet.Series, ledger.NetWorthExplained.

`flip` turns a stored balance into what the account adds to net worth: money owed is negative,
whichever way the account stores it.
-/
import CashFlux.Accounts

namespace CashFlux.NetWorth

open CashFlux.Accounts (flip flip_add)

/-- An account around a time: its opening balance, what was booked before and what during. -/
structure Account where
  owed : Bool
  opening : Int
  before : List Int
  during : List Int

def Account.start (a : Account) : Int := flip a.owed (a.opening + a.before.sum)
def Account.finish (a : Account) : Int := flip a.owed (a.opening + a.before.sum + a.during.sum)

/-- What each booking did to net worth. -/
def Account.effects (a : Account) : List Int := a.during.map (flip a.owed)

/-- For a debt: what was paid off. -/
def gains (l : List Int) : Int := (l.filter fun e => decide (0 ≤ e)).sum
/-- For a debt: what was newly borrowed. -/
def losses (l : List Int) : Int := (l.filter fun e => decide (e < 0)).sum

theorem flip_zero (owed : Bool) : flip owed 0 = 0 := by cases owed <;> simp [Accounts.flip]

theorem flip_sum (owed : Bool) (l : List Int) : flip owed l.sum = (l.map (flip owed)).sum := by
  induction l with
  | nil => simp [flip_zero]
  | cons x rest ih => simp [flip_add, ih]

theorem gains_losses (l : List Int) : gains l + losses l = l.sum := by
  induction l with
  | nil => simp [gains, losses]
  | cons x rest ih =>
    unfold gains losses at *
    by_cases h : 0 ≤ x
    · have : ¬ x < 0 := by omega
      simp [h, this]; omega
    · have : x < 0 := by omega
      simp [h, this]; omega

/-- **The steps of one account lead exactly from its first to its last balance.** -/
theorem account_adds_up (a : Account) :
    a.start + gains a.effects + losses a.effects = a.finish := by
  have split := gains_losses a.effects
  have total : a.effects.sum = flip a.owed a.during.sum := by
    unfold Account.effects; rw [flip_sum]
  unfold Account.start Account.finish
  rw [flip_add a.owed (a.opening + a.before.sum) a.during.sum]
  omega

/-- **The steps of the whole household lead exactly from the first to the last net worth.** -/
theorem household_adds_up (l : List Account) :
    (l.map Account.start).sum + (l.map fun a => gains a.effects).sum
        + (l.map fun a => losses a.effects).sum = (l.map Account.finish).sum := by
  induction l with
  | nil => simp
  | cons a rest ih =>
    have := account_adds_up a
    simp only [List.map_cons, List.sum_cons]
    omega

/-- A payment never counts as borrowing and borrowing never as a payment. -/
theorem steps_have_a_direction (l : List Int) : 0 ≤ gains l ∧ losses l ≤ 0 := by
  induction l with
  | nil => simp [gains, losses]
  | cons x rest ih =>
    unfold gains losses at *
    by_cases h : 0 ≤ x
    · have : ¬ x < 0 := by omega
      simp [h, this]; omega
    · have : x < 0 := by omega
      simp [h, this]; omega

/-- **The order in which bookings are read makes no difference.** -/
theorem order_does_not_matter {l m : List Int} (h : l.Perm m) :
    gains l = gains m ∧ losses l = losses m := by
  induction h with
  | nil => simp
  | cons x _ ih =>
    unfold gains losses at *
    by_cases hx : 0 ≤ x <;> by_cases hy : x < 0 <;> simp [hx, hy] <;> omega
  | swap x y l =>
    unfold gains losses
    by_cases hx : 0 ≤ x <;> by_cases hy : 0 ≤ y <;> by_cases hx' : x < 0 <;> by_cases hy' : y < 0 <;>
      simp [hx, hy, hx', hy'] <;> omega
  | trans _ _ ih₁ ih₂ => exact ⟨ih₁.1.trans ih₂.1, ih₁.2.trans ih₂.2⟩

/-- An account on the balance sheet: whether it is a debt, and what it adds to net worth. -/
abbrev Entry := Bool × Int

/-- **The balance decides the side and not the kind of account**: an overpaid debt is owned and an
overdrawn account is owed. An empty account stays where its kind belongs. -/
def isOwned (e : Entry) : Bool := decide (0 < e.2) || (!e.1 && decide (e.2 = 0))

/-- Everything owned. -/
def owned (l : List Entry) : Int := ((l.filter isOwned).map Prod.snd).sum
/-- Everything owed, as a positive amount. -/
def owing (l : List Entry) : Int := -((l.filter fun e => !isOwned e).map Prod.snd).sum

/-- **What is owned less what is owed is net worth.** -/
theorem sides_make_net_worth (l : List Entry) : owned l - owing l = (l.map Prod.snd).sum := by
  induction l with
  | nil => simp [owned, owing]
  | cons e rest ih =>
    unfold owned owing at *
    cases h : isOwned e <;> simp only [List.filter_cons, h] <;> simp at * <;> omega

/-- No overdrawn account makes what is owned smaller. -/
theorem owned_nonneg (l : List Entry) : 0 ≤ owned l := by
  induction l with
  | nil => simp [owned]
  | cons e rest ih =>
    unfold owned at *
    cases h : isOwned e
    · simp only [List.filter_cons, h]; simpa using ih
    · have : 0 ≤ e.2 := by simp [isOwned] at h; omega
      simp only [List.filter_cons, h]; simp at *; omega

/-- No overpaid debt makes what is owed smaller. -/
theorem owing_nonneg (l : List Entry) : 0 ≤ owing l := by
  induction l with
  | nil => simp [owing]
  | cons e rest ih =>
    unfold owing at *
    cases h : isOwned e
    · have : e.2 ≤ 0 := by simp [isOwned] at h; omega
      simp only [List.filter_cons, h]; simp at *; omega
    · simp only [List.filter_cons, h]; simpa using ih

end CashFlux.NetWorth
