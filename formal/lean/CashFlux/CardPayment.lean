/-
SPDX-License-Identifier: MIT

Credit-card payment-envelope funding and monthly statement period partitioning.
Go: StatementPeriod, drawFromPools, Compute, FullyFunded, and UnfundedMinor in
internal/cardpayment/cardpayment.go.
-/
namespace CashFlux.CardPayment

/-! ### Calendar statement period partitioning (ADR 0002 Rule 8) -/

/-- Gregorian leap year predicate. -/
def isLeap (y : Nat) : Bool :=
  (y % 4 == 0 && y % 100 != 0) || y % 400 == 0

/-- Number of days in Gregorian month `m` (1..12) of year `y`. -/
def daysInMonth (y m : Nat) : Nat :=
  match m with
  | 1 => 31
  | 2 => if isLeap y then 29 else 28
  | 3 => 31
  | 4 => 30
  | 5 => 31
  | 6 => 30
  | 7 => 31
  | 8 => 31
  | 9 => 30
  | 10 => 31
  | 11 => 30
  | 12 => 31
  | _ => 30

/-- A calendar date `(year, month, day)` with `1 ≤ month ≤ 12` and `1 ≤ day ≤ daysInMonth year month`. -/
structure CalDate where
  year : Nat
  month : Nat
  day : Nat
  deriving DecidableEq, Repr

/-- Validity predicate for a calendar date. -/
def CalDate.valid (d : CalDate) : Prop :=
  1 ≤ d.year ∧ 1 ≤ d.month ∧ d.month ≤ 12 ∧ 1 ≤ d.day ∧ d.day ≤ daysInMonth d.year d.month

/-- Strict lexicographic order `a < b` on calendar dates. -/
def CalDate.lt (a b : CalDate) : Prop :=
  a.year < b.year ∨
    (a.year = b.year ∧ (a.month < b.month ∨ (a.month = b.month ∧ a.day < b.day)))

/-- Weak lexicographic order `a ≤ b` on calendar dates. -/
def CalDate.le (a b : CalDate) : Prop :=
  a.lt b ∨ a = b

def CalDate.ltBool (a b : CalDate) : Bool :=
  if a.year < b.year then true
  else if b.year < a.year then false
  else if a.month < b.month then true
  else if b.month < a.month then false
  else decide (a.day < b.day)

theorem daysInMonth_bounds (y m : Nat) : 28 ≤ daysInMonth y m ∧ daysInMonth y m ≤ 31 := by
  unfold daysInMonth
  split
  all_goals try omega
  cases isLeap y <;> simp

/-- Clamp `day` (≥ 1) into month `(y, m)` (1..12). -/
def clampedDay (y m day : Nat) : CalDate :=
  let eff := if day = 0 then 1 else day
  ⟨y, m, min eff (daysInMonth y m)⟩

/-- Previous calendar month of `(y, m)` (for `y ≥ 2`, `1 ≤ m ≤ 12`). -/
def prevMonth (y m : Nat) : Nat × Nat :=
  if m ≤ 1 then (y - 1, 12) else (y, m - 1)

/-- Next calendar month of `(y, m)` (for `1 ≤ m ≤ 12`). -/
def nextMonth (y m : Nat) : Nat × Nat :=
  if m ≥ 12 then (y + 1, 1) else (y, m + 1)

/-- Half-open statement period `[start, finish)` containing `now` for statement day `dueDay`.
`dueDay = 0` uses the plain calendar month `[1st, next 1st)`. Mirrors `cardpayment.StatementPeriod`. -/
def statementPeriod (dueDay : Nat) (now : CalDate) : CalDate × CalDate :=
  if dueDay = 0 then
    let (ny, nm) := nextMonth now.year now.month
    (⟨now.year, now.month, 1⟩, ⟨ny, nm, 1⟩)
  else
    let anchor := clampedDay now.year now.month dueDay
    if now.day < anchor.day then
      let (py, pm) := prevMonth now.year now.month
      (clampedDay py pm dueDay, anchor)
    else
      let (ny, nm) := nextMonth now.year now.month
      (anchor, clampedDay ny nm dueDay)

theorem clampedDay_valid (y m day : Nat) (hy : 1 ≤ y) (hm1 : 1 ≤ m) (hm2 : m ≤ 12) :
    (clampedDay y m day).valid := by
  have hb := daysInMonth_bounds y m
  unfold clampedDay CalDate.valid
  simp only
  split <;> omega

theorem prevMonth_lt (y m : Nat) (hy : 2 ≤ y) (hm1 : 1 ≤ m) (hm2 : m ≤ 12) :
    (1 ≤ (prevMonth y m).1 ∧ 1 ≤ (prevMonth y m).2 ∧ (prevMonth y m).2 ≤ 12) ∧
    ((prevMonth y m).1 < y ∨ ((prevMonth y m).1 = y ∧ (prevMonth y m).2 < m)) := by
  unfold prevMonth
  by_cases h : m ≤ 1 <;> simp [h] <;> omega

theorem nextMonth_gt (y m : Nat) (hy : 1 ≤ y) (hm1 : 1 ≤ m) (hm2 : m ≤ 12) :
    (1 ≤ (nextMonth y m).1 ∧ 1 ≤ (nextMonth y m).2 ∧ (nextMonth y m).2 ≤ 12) ∧
    (y < (nextMonth y m).1 ∨ (y = (nextMonth y m).1 ∧ m < (nextMonth y m).2)) := by
  unfold nextMonth
  by_cases h : m ≥ 12 <;> simp [h] <;> omega

/-- **Statement period containment (ADR 0002 Rule 8).** Every valid calendar day `now` lies inside
its own statement period: `start ≤ now < finish`, and both endpoints are valid dates. -/
theorem statementPeriod_contains (dueDay : Nat) (now : CalDate)
    (hy : 2 ≤ now.year) (hv : now.valid) :
    (statementPeriod dueDay now).1.valid ∧ (statementPeriod dueDay now).2.valid ∧
    (statementPeriod dueDay now).1.le now ∧ now.lt (statementPeriod dueDay now).2 := by
  obtain ⟨_, hm1, hm2, hd1, hd2⟩ := hv
  unfold statementPeriod
  by_cases hdue : dueDay = 0
  · simp only [hdue, ↓reduceIte]
    obtain ⟨⟨hny, hnm1, hnm2⟩, hgt⟩ := nextMonth_gt now.year now.month (by omega) hm1 hm2
    have hdb := daysInMonth_bounds now.year now.month
    have hdb' := daysInMonth_bounds (nextMonth now.year now.month).1 (nextMonth now.year now.month).2
    refine ⟨?_, ?_, ?_, ?_⟩
    · unfold CalDate.valid; simp only; omega
    · unfold CalDate.valid; simp only; omega
    · by_cases heq : now.day = 1
      · right; cases now; simp_all
      · left; simp [CalDate.lt]; omega
    · unfold CalDate.lt; simp only
      rcases hgt with hlt | ⟨heqy, hltm⟩
      · exact Or.inl hlt
      · exact Or.inr ⟨heqy, Or.inl hltm⟩
  · simp only [hdue, ↓reduceIte]
    have hanc := clampedDay_valid now.year now.month dueDay (by omega) hm1 hm2
    by_cases hltDay : now.day < (clampedDay now.year now.month dueDay).day
    · simp only [hltDay, ↓reduceIte]
      obtain ⟨⟨hpy, hpm1, hpm2⟩, hlt⟩ := prevMonth_lt now.year now.month hy hm1 hm2
      have hpv := clampedDay_valid (prevMonth now.year now.month).1 (prevMonth now.year now.month).2 dueDay hpy hpm1 hpm2
      refine ⟨hpv, hanc, ?_, ?_⟩
      · left; unfold CalDate.lt clampedDay; simp only
        rcases hlt with hylt | ⟨hyeq, hmlt⟩
        · exact Or.inl hylt
        · exact Or.inr ⟨hyeq, Or.inl hmlt⟩
      · simp [CalDate.lt, clampedDay] at hltDay ⊢; omega
    · simp only [hltDay, ↓reduceIte]
      obtain ⟨⟨hny, hnm1, hnm2⟩, hgt⟩ := nextMonth_gt now.year now.month (by omega) hm1 hm2
      have hnv := clampedDay_valid (nextMonth now.year now.month).1 (nextMonth now.year now.month).2 dueDay hny hnm1 hnm2
      refine ⟨hanc, hnv, ?_, ?_⟩
      · by_cases heq : now.day = (clampedDay now.year now.month dueDay).day
        · right; cases now; unfold clampedDay at heq ⊢; simp_all
        · left; simp [CalDate.lt, clampedDay] at hltDay heq ⊢; omega
      · unfold CalDate.lt clampedDay; simp only
        rcases hgt with hylt | ⟨hyeq, hmlt⟩
        · exact Or.inl hylt
        · exact Or.inr ⟨hyeq, Or.inl hmlt⟩

/-- **Period tiling (no gap and no overlap).** Starting at the end of any statement period opens
the very next statement period right at that exact boundary. -/
theorem statementPeriod_tiles (dueDay : Nat) (now : CalDate) :
    (statementPeriod dueDay (statementPeriod dueDay now).2).1 = (statementPeriod dueDay now).2 := by
  by_cases hd : dueDay = 0
  · subst hd; simp [statementPeriod]
  · unfold statementPeriod
    simp only [hd, ↓reduceIte]
    by_cases hlt : now.day < (clampedDay now.year now.month dueDay).day
    · simp only [hlt, ↓reduceIte]; simp [clampedDay]
    · simp only [hlt, ↓reduceIte]; simp [clampedDay]

/-! ### Envelope-pool funding and multi-card conservation -/

/-- One spending budget's remaining available envelope pool: `(coversCategory, availableMinor)`.
Here `catId` is modeled as a `Nat` (`0` = uncategorized) and `covers` is the list of covered
category IDs. -/
structure Pool where
  covers : List Nat
  avail : Nat
  deriving DecidableEq, Repr

/-- Total available money across all envelope pools. -/
def poolsTotal (pools : List Pool) : Nat :=
  (pools.map Pool.avail).sum

/-- Draw up to `want` minor units for `catId` sequentially across `pools`.
Returns `(funded, updatedPools)`. Mirrors `drawFromPools` in `internal/cardpayment/cardpayment.go`. -/
def drawFromPools : List Pool → Nat → Nat → Nat × List Pool
  | [], _, _ => (0, [])
  | p :: rest, catId, want =>
    if catId = 0 ∨ want = 0 then (0, p :: rest)
    else if p.covers.contains catId && p.avail > 0 then
      let take := min want p.avail
      let p' : Pool := ⟨p.covers, p.avail - take⟩
      let sub := drawFromPools rest catId (want - take)
      (take + sub.1, p' :: sub.2)
    else
      let sub := drawFromPools rest catId want
      (sub.1, p :: sub.2)

/-- One card's purchase: `(categoryId, amountMinor)`. -/
structure Purchase where
  catId : Nat
  amount : Nat
  deriving DecidableEq, Repr

/-- Result of funding one card over its statement period. -/
structure CardResult where
  statement : Nat
  funded : Nat
  deriving DecidableEq, Repr

/-- Unfunded shortfall for a card (`CardFunding.UnfundedMinor`). -/
def CardResult.unfunded (r : CardResult) : Nat := r.statement - r.funded

/-- Whether the card is fully funded (`CardFunding.FullyFunded`). -/
def CardResult.fullyFunded (r : CardResult) : Bool := decide (r.funded ≥ r.statement)

/-- Fold a card's purchases against the shared envelope pools. -/
def fundCard (pools : List Pool) : List Purchase → CardResult × List Pool
  | [] => (⟨0, 0⟩, pools)
  | u :: rest =>
    let (got, pools1) := drawFromPools pools u.catId u.amount
    let (tail, pools2) := fundCard pools1 rest
    (⟨u.amount + tail.statement, got + tail.funded⟩, pools2)

/-- Fold multiple cards sequentially against the same shared envelope pools (#137). -/
def fundCards (pools : List Pool) : List (List Purchase) → List CardResult × List Pool
  | [] => ([], pools)
  | card :: rest =>
    let (res, pools1) := fundCard pools card
    let (more, pools2) := fundCards pools1 rest
    (res :: more, pools2)

/-! ### Conservation, bounds, and monotonicity theorems -/

/-- **Pool conservation on a single draw.** Every cent drawn from the envelope pools comes out of
the pools' total: `funded + poolsTotal(after) = poolsTotal(before)`, and `funded ≤ want`. -/
theorem drawFromPools_conserves (pools : List Pool) (catId want : Nat) :
    (drawFromPools pools catId want).1 + poolsTotal (drawFromPools pools catId want).2 = poolsTotal pools ∧
    (drawFromPools pools catId want).1 ≤ want := by
  induction pools generalizing want with
  | nil =>
    simp [drawFromPools, poolsTotal]
  | cons p rest ih =>
    unfold drawFromPools
    by_cases hz : catId = 0 ∨ want = 0
    · simp [hz, poolsTotal]
    · simp only [hz, ↓reduceIte]
      by_cases hc : (p.covers.contains catId && decide (p.avail > 0)) = true
      · simp only [hc, ↓reduceIte]
        have h := ih (want - min want p.avail)
        simp only [poolsTotal, List.map_cons, List.sum_cons] at h ⊢
        omega
      · simp only [hc, Bool.false_eq_true, ↓reduceIte]
        have h := ih want
        simp only [poolsTotal, List.map_cons, List.sum_cons] at h ⊢
        omega

/-- **Uncategorized purchases draw nothing** and leave every envelope pool untouched. -/
theorem drawFromPools_uncategorized (pools : List Pool) (want : Nat) :
    drawFromPools pools 0 want = (0, pools) := by
  cases pools <;> simp [drawFromPools]

/-- **Single-card conservation and shortfall identity.**
For every card:
1. `funded + poolsTotal(after) = poolsTotal(before)`
2. `funded ≤ statement`
3. `funded + unfunded = statement`
4. `unfunded = 0 ↔ fullyFunded = true` -/
theorem fundCard_conserves (pools : List Pool) (purchases : List Purchase) :
    (fundCard pools purchases).1.funded + poolsTotal (fundCard pools purchases).2 = poolsTotal pools ∧
    (fundCard pools purchases).1.funded ≤ (fundCard pools purchases).1.statement ∧
    (fundCard pools purchases).1.funded + (fundCard pools purchases).1.unfunded = (fundCard pools purchases).1.statement ∧
    ((fundCard pools purchases).1.unfunded = 0 ↔ (fundCard pools purchases).1.fullyFunded = true) := by
  induction purchases generalizing pools with
  | nil =>
    simp [fundCard, CardResult.unfunded, CardResult.fullyFunded]
  | cons u rest ih =>
    unfold fundCard
    have h1 := drawFromPools_conserves pools u.catId u.amount
    have h2 := ih (drawFromPools pools u.catId u.amount).2
    simp only [CardResult.unfunded, CardResult.fullyFunded, decide_eq_true_eq] at h2 ⊢
    omega

/-- **Multi-card global envelope conservation (#137).** Across any number of credit cards sharing
the same budget envelopes:
1. Total funded across all cards + remaining envelope pools = initial envelope pools.
2. Total funded across all cards never exceeds total initial envelope budgets.
3. Total funded + total unfunded = total statement spending across all cards. -/
theorem fundCards_global_conserves (pools : List Pool) (cards : List (List Purchase)) :
    ((fundCards pools cards).1.map CardResult.funded).sum + poolsTotal (fundCards pools cards).2 = poolsTotal pools ∧
    ((fundCards pools cards).1.map CardResult.funded).sum ≤ poolsTotal pools ∧
    ((fundCards pools cards).1.map CardResult.funded).sum +
      ((fundCards pools cards).1.map CardResult.unfunded).sum =
      ((fundCards pools cards).1.map CardResult.statement).sum := by
  induction cards generalizing pools with
  | nil => simp [fundCards]
  | cons c rest ih =>
    unfold fundCards
    have h1 := fundCard_conserves pools c
    have h2 := ih (fundCard pools c).2
    simp only [List.map_cons, List.sum_cons] at h2 ⊢
    omega

/-- **Zero budgets yield zero funding.** With all pool balances at 0, every purchase is unfunded. -/
theorem fundCard_zero_pools (pools : List Pool) (purchases : List Purchase)
    (hz : poolsTotal pools = 0) :
    (fundCard pools purchases).1.funded = 0 ∧
    (fundCard pools purchases).1.unfunded = (fundCard pools purchases).1.statement := by
  have h := fundCard_conserves pools purchases
  omega

/-- **Monotonicity in purchase amount.** A larger purchase on the same category never receives
less funding from the same pools. -/
theorem drawFromPools_mono_want (pools : List Pool) (catId : Nat) {w1 w2 : Nat} (h : w1 ≤ w2) :
    (drawFromPools pools catId w1).1 ≤ (drawFromPools pools catId w2).1 := by
  induction pools generalizing w1 w2 with
  | nil =>
    simp [drawFromPools]
  | cons p rest ih =>
    unfold drawFromPools
    by_cases hz1 : catId = 0 ∨ w1 = 0
    · simp [hz1]
    · have hz2 : ¬(catId = 0 ∨ w2 = 0) := by omega
      simp only [hz1, hz2, ↓reduceIte]
      by_cases hc : (p.covers.contains catId && decide (p.avail > 0)) = true
      · simp only [hc, ↓reduceIte]
        have hsub : w1 - min w1 p.avail ≤ w2 - min w2 p.avail := by omega
        have hrec := ih hsub
        omega
      · simp only [hc, Bool.false_eq_true, ↓reduceIte]
        exact ih h

end CashFlux.CardPayment
