/-
SPDX-License-Identifier: MIT

What the Recurring page adds up, and which due date a payment belongs to.

1. The totals: what is paused or cancelled counts nowhere, an amount without an exchange rate is named and
   not guessed, the kinds add up to what goes out, and a month is a twelfth of the year, rounded once.
2. The share of an item, which nobody shows while the whole is not known.
3. The due date a payment is given to: the closest one within four days, the earlier one of two, or the day
   of the payment itself.

Go: internal/kernel/recurring/page.go (`addUp`), read.go (`sums`), rows.go (`groups`), watch.go
(`nearestDue`), match.go (`madeFrom`); internal/kernelread/dues/regular.go (`Regular`).
-/
import CashFlux.Recurring
import CashFlux.Coming

namespace CashFlux.RecurringPages

open CashFlux.Coming (CalDate Schedule dueDates addDaysNat subDaysNat maxDueDates)

/-! ### 1. The totals -/

inductive Kind where
  | income | debt | subscription | commitment
  deriving DecidableEq, Repr

structure Item where
  kind : Kind
  /-- What it comes to in a year, without its sign. -/
  year : Nat
  rated : Bool
  inUse : Bool
  deriving DecidableEq, Repr

def counts (p : Item → Bool) (i : Item) : Bool := i.inUse && i.rated && p i

def yearOf (p : Item → Bool) (items : List Item) : Nat :=
  (items.map fun i => if counts p i then i.year else 0).sum

/-- Whether a total leaves something out for want of an exchange rate. -/
def missing (p : Item → Bool) (items : List Item) : Bool := items.any fun i => i.inUse && !i.rated && p i

def month (year : Nat) : Int := CashFlux.Recurring.monthly year

def isKind (k : Kind) (i : Item) : Bool := i.kind == k
def goesOut (i : Item) : Bool := !(i.kind == .income)

theorem yearOf_cons (p : Item → Bool) (i : Item) (items : List Item) :
    yearOf p (i :: items) = (if counts p i then i.year else 0) + yearOf p items := by simp [yearOf]

/-- **The kinds add up to all that goes out**: no item is counted twice or lost. -/
theorem kinds_add_up (items : List Item) :
    yearOf (isKind .debt) items + yearOf (isKind .subscription) items + yearOf (isKind .commitment) items
      = yearOf goesOut items := by
  induction items with
  | nil => simp [yearOf]
  | cons i rest ih =>
    simp only [yearOf_cons, ← ih]
    obtain ⟨k, y, r, u⟩ := i
    cases k <;> cases r <;> cases u <;> simp [counts, isKind, goesOut] <;> omega

/-- **The total leaves something out exactly when one of its kinds does.** -/
theorem kinds_miss_the_same (items : List Item) :
    (missing (isKind .debt) items || missing (isKind .subscription) items || missing (isKind .commitment) items)
      = missing goesOut items := by
  induction items with
  | nil => simp [missing]
  | cons i rest ih =>
    simp only [missing, List.any_cons] at ih ⊢
    rw [← ih]
    generalize rest.any (fun i => i.inUse && !i.rated && isKind .debt i) = a
    generalize rest.any (fun i => i.inUse && !i.rated && isKind .subscription i) = b
    generalize rest.any (fun i => i.inUse && !i.rated && isKind .commitment i) = c
    obtain ⟨k, y, r, u⟩ := i
    cases k <;> cases r <;> cases u <;> cases a <;> cases b <;> cases c <;> rfl

/-- **What is paused or was cancelled changes no total.** -/
theorem idle_counts_nowhere (p : Item → Bool) (i : Item) (items : List Item) (h : i.inUse = false) :
    yearOf p (i :: items) = yearOf p items ∧ missing p (i :: items) = missing p items := by
  simp [yearOf_cons, counts, missing, h]

/-- The order of the items changes no total. -/
theorem yearOf_perm (p : Item → Bool) {a b : List Item} (h : a.Perm b) : yearOf p a = yearOf p b := by
  unfold yearOf; exact (h.map _).sum_nat

/-- **A month is a twelfth of the year to within half a unit**, however many items there are. -/
theorem month_rounds_once (year : Nat) : 12 * month year - year ≤ 6 ∧ -6 ≤ 12 * month year - year :=
  CashFlux.Recurring.monthly_accurate year

/-! ### 2. The share of an item -/

/-- To the nearest percent of the items `side`; an exact half goes up. 0 for an item that does not count, and
while the whole is not known. -/
def share (side : Item → Bool) (items : List Item) (i : Item) : Nat :=
  if !counts side i || missing side items || yearOf side items = 0 then 0
  else roundNat (i.year * 100) (yearOf side items)

/-- An income is a share of what comes in, everything else of what goes out. -/
def percent (items : List Item) (i : Item) : Nat :=
  if i.kind = .income then share (isKind .income) items i else share goesOut items i

theorem year_le_yearOf (p : Item → Bool) (items : List Item) (i : Item) (hi : i ∈ items)
    (hc : counts p i = true) : i.year ≤ yearOf p items := by
  induction items with
  | nil => cases hi
  | cons j rest ih =>
    rw [yearOf_cons]
    cases hi with
    | head => simp [hc]
    | tail _ h => have := ih h; omega

theorem share_le_100 (side : Item → Bool) (items : List Item) (i : Item) (hi : i ∈ items) :
    share side items i ≤ 100 := by
  unfold share
  split
  · omega
  · rename_i h
    simp only [Bool.or_eq_true, Bool.not_eq_true', decide_eq_true_eq, not_or, Bool.not_eq_false] at h
    obtain ⟨⟨hc, _⟩, hw⟩ := h
    have hle := year_le_yearOf side items i hi hc
    generalize yearOf side items = w at hle hw
    unfold roundNat
    apply Nat.le_of_lt_succ
    rw [Nat.div_lt_iff_lt_mul (by omega)]
    have : i.year * 100 ≤ w * 100 := Nat.mul_le_mul_right _ hle
    omega

/-- **No item takes more than 100%.** -/
theorem percent_le_100 (items : List Item) (i : Item) (hi : i ∈ items) : percent items i ≤ 100 := by
  unfold percent; split <;> exact share_le_100 _ _ _ hi

/-- **While an exchange rate is missing on its side, no item shows a share.** -/
theorem percent_unknown (items : List Item) (i : Item) (hk : i.kind ≠ .income)
    (h : missing goesOut items = true) : percent items i = 0 := by
  unfold percent share; simp [hk, h]

/-! ### 3. The due date a payment belongs to -/

/-- The first of the days that is closest to 0, or 0 when there is none. -/
def closest : List Int → Int
  | [] => 0
  | d :: rest => rest.foldl (fun best x => if x.natAbs < best.natAbs then x else best) d

private theorem foldl_closest (rest : List Int) : ∀ best : Int,
    let r := rest.foldl (fun best x => if x.natAbs < best.natAbs then x else best) best
    (r = best ∨ r ∈ rest) ∧ r.natAbs ≤ best.natAbs ∧ ∀ x ∈ rest, r.natAbs ≤ x.natAbs := by
  induction rest with
  | nil => intro best; simp
  | cons y ys ih =>
    intro best
    have h := ih (if y.natAbs < best.natAbs then y else best)
    simp only [List.foldl_cons] at h ⊢
    obtain ⟨h1, h2, h3⟩ := h
    refine ⟨?_, ?_, ?_⟩
    · rcases h1 with h1 | h1
      · rw [h1]; split
        · exact Or.inr (List.mem_cons_self ..)
        · exact Or.inl rfl
      · exact Or.inr (List.mem_cons_of_mem _ h1)
    · refine Nat.le_trans h2 ?_; split <;> omega
    · intro x hx
      cases hx with
      | head => refine Nat.le_trans h2 ?_; split <;> omega
      | tail _ hx => exact h3 x hx

/-- **The payment goes to a due date of the item, and no other one is closer.** -/
theorem closest_spec (days : List Int) (h : days ≠ []) :
    closest days ∈ days ∧ ∀ x ∈ days, (closest days).natAbs ≤ x.natAbs := by
  cases days with
  | nil => exact absurd rfl h
  | cons d rest =>
    obtain ⟨h1, h2, h3⟩ := foldl_closest rest d
    show rest.foldl (fun best x => if x.natAbs < best.natAbs then x else best) d ∈ _ ∧ ∀ x ∈ _,
      (rest.foldl (fun best x => if x.natAbs < best.natAbs then x else best) d).natAbs ≤ _
    refine ⟨?_, ?_⟩
    · rcases h1 with h1 | h1
      · rw [h1]; exact List.mem_cons_self ..
      · exact List.mem_cons_of_mem _ h1
    · intro x hx
      cases hx with
      | head => exact h2
      | tail _ hx => exact h3 x hx

/-- How far a payment and its due date can be apart. -/
def reach : Nat := 4

def shift (d : CalDate) (by_ : Int) : CalDate :=
  if by_ < 0 then subDaysNat d by_.natAbs else addDaysNat d by_.natAbs

/-- The due dates of an item around a day, as days from it, the earliest first. -/
def around (r : Schedule) (day : CalDate) : List Int :=
  let dues := dueDates r maxDueDates (subDaysNat day reach) (addDaysNat day reach)
  ([-4, -3, -2, -1, 0, 1, 2, 3, 4] : List Int).filter fun k => dues.contains (shift day k)

/-- The due date a payment on a day is given to: `nearestDue`. -/
def nearestDue (r : Schedule) (day : CalDate) : CalDate := shift day (closest (around r day))

theorem around_within (r : Schedule) (day : CalDate) : ∀ k ∈ around r day, k.natAbs ≤ reach := by
  intro k hk
  have h := (List.mem_filter.mp hk).1
  simp only [List.mem_cons, List.not_mem_nil, or_false] at h
  unfold reach
  omega

/-- **A payment is never given to a day more than four days away.** -/
theorem nearest_within_reach (r : Schedule) (day : CalDate) : (closest (around r day)).natAbs ≤ reach := by
  by_cases h : around r day = []
  · rw [h]; simp [closest]
  · exact around_within r day _ (closest_spec _ h).1

/-- **A payment on a due date is for that date**, however close the next one is. -/
theorem paid_on_the_day (r : Schedule) (day : CalDate)
    (h : (dueDates r maxDueDates (subDaysNat day reach) (addDaysNat day reach)).contains day = true) :
    nearestDue r day = day := by
  have h0 : (0 : Int) ∈ around r day := by
    unfold around
    dsimp only
    rw [List.mem_filter]
    exact ⟨by simp, by simpa [shift, addDaysNat] using h⟩
  have hle := (closest_spec _ (List.ne_nil_of_mem h0)).2 0 h0
  have hz : closest (around r day) = 0 := by simp at hle; omega
  unfold nearestDue
  rw [hz]
  simp [shift, addDaysNat]

end CashFlux.RecurringPages
