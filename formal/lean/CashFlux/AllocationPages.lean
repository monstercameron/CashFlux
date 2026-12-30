/-
SPDX-License-Identifier: MIT

The one thing Allocate says before money is shared out: that the account has less, that bills and goals need
the money, that goals still ask for some this month, or that less would stay than the household keeps.
`CashFlux.GoalSharing` proves how the amount is divided.

One currency. `spare` is what Home leaves after bills and after what the goals still ask for this month, with
what the household keeps still in it.

Go: internal/kernel/allocation/concern.go (`concern`, `spoken`, `needs`, `keeps`), plan.go (`available`),
book.go (`readCash`).
-/
namespace CashFlux.AllocationPages

/-- A place with its part. `needs` is what a goal there still asks for this month, and `leaves` is false for
an account that is cash of the household too: money there still counts as kept. -/
structure Place where
  gets : Nat
  needs : Nat
  leaves : Bool
  deriving Repr, DecidableEq

inductive Concern where
  | none
  | short (missing : Int)
  | spoken (much : Int)
  | goals (need : Nat)
  | keep (stays : Int)
  deriving Repr, DecidableEq

/-- What the places get beyond what goals still ask for this month: Home took that off already. -/
def beyond (places : List Place) : Nat := (places.map fun p => p.gets - p.needs).sum

/-- What of that only moves to the household's own savings, and what others get of it. -/
def saved (places : List Place) : Nat := (places.map fun p => if p.leaves then 0 else p.gets - p.needs).sum
def spent (places : List Place) : Nat := (places.map fun p => if p.leaves then p.gets - p.needs else 0).sum

/-- What leaves the cash of the household. -/
def goes (places : List Place) : Nat := (places.map fun p => if p.leaves then p.gets else 0).sum

def given (places : List Place) : Nat := (places.map (·.gets)).sum
def needed (places : List Place) : Nat := (places.map (·.needs)).sum

def concern (amount free spare : Int) (goalsAsk keep : Nat) (places : List Place) : Concern :=
  if free < amount then .short (amount - free)
  else if max spare 0 < beyond places then .spoken (beyond places - max spare 0)
  else if goalsAsk ≠ 0 then .goals goalsAsk
  else if keep ≠ 0 ∧ goes places ≠ 0 ∧ spare - goes places < keep then .keep (max (spare - goes places) 0)
  else .none

theorem beyond_none (places : List Place) (h : ∀ p ∈ places, p.gets ≤ p.needs) : beyond places = 0 := by
  induction places with
  | nil => simp [beyond]
  | cons p rest ih =>
    have h1 := h p (List.mem_cons_self ..)
    have h2 := ih fun q hq => h q (List.mem_cons_of_mem _ hq)
    simp only [beyond, List.map_cons, List.sum_cons] at h2 ⊢
    omega

/-- **Giving goals what they ask for this month is never called money that bills need**, whatever is left:
Home took it off for them already. -/
theorem needs_are_not_spoken_for (amount free spare : Int) (goalsAsk keep : Nat) (places : List Place)
    (h : ∀ p ∈ places, p.gets ≤ p.needs) (much : Int) :
    concern amount free spare goalsAsk keep places ≠ .spoken much := by
  unfold concern
  rw [beyond_none places h]
  split
  · simp
  · rw [ite_eq_right (by omega)]
    split
    · simp
    · split <;> simp

theorem given_le (places : List Place) : given places ≤ needed places + beyond places := by
  induction places with
  | nil => simp [given]
  | cons p rest ih =>
    simp only [given, needed, beyond, List.map_cons, List.sum_cons] at ih ⊢
    omega

/-- **Without a warning about the account or the bills, no more is given than goals ask for and Home has
left**, so that what bills need stays where it is. -/
theorem no_warning_leaves_the_bills (amount free spare : Int) (goalsAsk keep : Nat) (places : List Place)
    (hs : 0 ≤ spare) (h : concern amount free spare goalsAsk keep places = .none) :
    amount ≤ free ∧ (given places : Int) ≤ needed places + spare := by
  have hg := given_le places
  unfold concern at h
  split at h
  · cases h
  · split at h
    · cases h
    · omega

/-- **Without any warning the goals have what they asked for, and what the household keeps stays**, unless
nothing leaves its cash at all. -/
theorem no_warning_keeps (amount free spare : Int) (goalsAsk keep : Nat) (places : List Place)
    (h : concern amount free spare goalsAsk keep places = .none) :
    goalsAsk = 0 ∧ (goes places = 0 ∨ keep = 0 ∨ (keep : Int) ≤ spare - goes places) := by
  unfold concern at h
  split at h
  · cases h
  · split at h
    · cases h
    · split at h
      · cases h
      · split at h
        · cases h
        · omega

/-- **What is said to be too much is exactly that**: with so much less beyond the needs of the goals, bills
are covered, and a unit more would not do. -/
theorem spoken_amount (amount free spare much : Int) (goalsAsk keep : Nat) (places : List Place)
    (h : concern amount free spare goalsAsk keep places = .spoken much) :
    0 < much ∧ beyond places - much = max spare 0 := by
  unfold concern at h
  split at h
  · cases h
  · split at h
    · cases h; omega
    · split at h
      · cases h
      · split at h <;> cases h

theorem beyond_split (places : List Place) : beyond places = spent places + saved places := by
  induction places with
  | nil => rfl
  | cons p rest ih =>
    simp only [beyond, spent, saved, List.map_cons, List.sum_cons] at ih ⊢
    split <;> omega

/-- The part of a warning that is no money for bills: `Concern.Savings`. -/
def savings (much : Int) (places : List Place) : Int := min (saved places) much

/-- **What is said to be needed for bills is what the other places take too much**, and nothing when only
money for the own savings is too much. -/
theorem needed_is_what_others_take (amount free spare much : Int) (goalsAsk keep : Nat) (places : List Place)
    (h : concern amount free spare goalsAsk keep places = .spoken much) :
    much - savings much places = max (spent places - max spare 0) 0 := by
  have h1 := (spoken_amount amount free spare much goalsAsk keep places h).2
  have h2 := beyond_split places
  unfold savings
  omega

/-- **A smaller split raises no new warning**: with the same needs and less in every place, whatever was right
stays right. So the largest amount without any warning can be searched for by halves. -/
theorem less_is_never_worse (amount amount' free spare : Int) (goalsAsk keep : Nat) (places places' : List Place)
    (ha : amount' ≤ amount) (hb : beyond places' ≤ beyond places) (hg : goes places' ≤ goes places)
    (h : concern amount free spare goalsAsk keep places = .none) :
    concern amount' free spare goalsAsk keep places' = .none := by
  have hk := no_warning_keeps amount free spare goalsAsk keep places h
  have hf : amount ≤ free ∧ (beyond places : Int) ≤ max spare 0 := by
    unfold concern at h
    split at h
    · cases h
    · split at h
      · cases h
      · omega
  unfold concern
  rw [ite_eq_right (by omega), ite_eq_right (by omega), ite_eq_right (by omega), ite_eq_right (by omega)]

/-- What the page offers to fill in is in the account, and is what Home says can be spent. -/
def available (free spendable : Int) : Int := min free (max spendable 0)

theorem available_within (free spendable : Int) (h : 0 ≤ spendable) :
    available free spendable ≤ free ∧ available free spendable ≤ spendable := by
  unfold available; omega

end CashFlux.AllocationPages
