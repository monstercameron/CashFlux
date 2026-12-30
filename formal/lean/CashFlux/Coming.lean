/-
SPDX-License-Identifier: MIT

What is coming: daily safe-to-spend, cash-line forecast lows, free-for-goals,
money on its way (waiting transfers), subscription totals rounded once,
recurring due dates across months and short months, and emergency-fund derivation.

Go:
  - internal/kernelread/saving (Daily, Daily.most, Trouble, FreeForGoals, Everyday)
  - internal/kernelread/dues (Forecast, AccountForecast, SubscriptionTotal)
  - internal/waiting (Leaving, TakenOff, Made, covered, without)
  - internal/domain (Recurring.DueDates, Advance, DueAfter, DueBefore, Cadence.Next/Prev)
  - internal/emergencyfund (Derive, withoutBookings, EssentialMonthlyMinorChecked, Size)
-/
import CashFlux.Rounding
import CashFlux.SafeSpend

namespace CashFlux.Coming

/-! ### 1. Forecast, lowest day, daily safe-to-spend, FreeForGoals, and Everyday -/

/-- Starting cash of a forecast split into spendable positive cash and overdrawn cash magnitude.
Overdrawn accounts are their own line and are never dropped or silently floored. -/
def forecastStart (accounts : List Int) : Int × Int :=
  let pos := (accounts.filter fun b => decide (0 ≤ b)).sum
  let over := -((accounts.filter fun b => decide (b < 0)).sum)
  (pos, over)

/-- **Overdrawn accounts are accounted for explicitly, never silently dropped.** -/
theorem forecastStart_ties_out (accounts : List Int) :
    let (pos, over) := forecastStart accounts
    0 ≤ pos ∧ 0 ≤ over ∧ pos - over = accounts.sum := by
  induction accounts with
  | nil => simp [forecastStart]
  | cons b rest ih =>
    unfold forecastStart at ih ⊢
    dsimp only at ih ⊢
    by_cases h : 0 ≤ b
    · have hlt : ¬(b < 0) := by omega
      simp [h, hlt]
      omega
    · have hlt : b < 0 := by omega
      simp [h, hlt]
      omega

/-- Daily end-of-day balances starting from `start`, applying each day's net movements.
Mirrors `dues.Forecast.play` and `recurringview.Balances`. -/
def playDays : Int → List (List Int) → List Int
  | _, [] => []
  | b, day :: rest =>
    let b' := b + day.sum
    b' :: playDays b' rest

theorem playDays_length (days : List (List Int)) :
    ∀ b, (playDays b days).length = days.length := by
  induction days with
  | nil => intro _; rfl
  | cons _ rest ih => intro b; simp [playDays, ih]

/-- **Forecast end balance conservation.** Ending balance equals start plus all movements. -/
theorem playDays_end_conservation (days : List (List Int)) :
    ∀ b, (playDays b days).getLastD b = b + (days.map List.sum).sum := by
  induction days with
  | nil => intro b; simp [playDays]
  | cons d rest ih =>
    intro b
    simp only [playDays, List.getLastD_cons, List.map_cons, List.sum_cons, ih]
    omega

/-- Helper scan finding the first index attaining the minimum of a non-empty list. -/
def scanLowest : Nat → Nat → Int → List Int → Nat × Int
  | _, bestIdx, bestVal, [] => (bestIdx, bestVal)
  | idx, bestIdx, bestVal, x :: rest =>
    if x < bestVal then scanLowest (idx + 1) idx x rest
    else scanLowest (idx + 1) bestIdx bestVal rest

/-- First day index and balance attaining the lowest balance in `days` (`none` when empty).
Mirrors `recurringview.Balances` low-index tracking and `dues.Forecast.Low`. -/
def lowestDay : List Int → Option (Nat × Int)
  | [] => none
  | x :: rest => some (scanLowest 1 0 x rest)

private theorem scanLowest_spec (xs : List Int) :
    ∀ (idx bestIdx : Nat) (bestVal : Int),
      bestIdx < idx →
      let (resIdx, resVal) := scanLowest idx bestIdx bestVal xs
      resVal ≤ bestVal ∧
      (∀ k (hk : k < xs.length), resVal ≤ xs[k]) ∧
      ((resIdx = bestIdx ∧ resVal = bestVal) ∨
        (idx ≤ resIdx ∧ resIdx < idx + xs.length ∧
          ∃ (h : resIdx - idx < xs.length), xs[resIdx - idx] = resVal ∧
          resVal < bestVal ∧
          ∀ j (hj : j < resIdx - idx), resVal < xs[j])) := by
  induction xs with
  | nil =>
    intro idx bestIdx bestVal _
    simp [scanLowest]
  | cons x rest ih =>
    intro idx bestIdx bestVal hlt
    unfold scanLowest
    by_cases hx : x < bestVal
    · rw [ite_eq_left hx]
      have hrec := ih (idx + 1) idx x (by omega)
      dsimp only at hrec ⊢
      obtain ⟨hle_x, hall_rest, hcase⟩ := hrec
      refine ⟨by omega, ?_, ?_⟩
      · intro k hk
        cases k with
        | zero => simpa using hle_x
        | succ m => exact hall_rest m (by simp at hk; omega)
      · rcases hcase with ⟨hidx, hval⟩ | ⟨hge, hhi, hsub, heq, hlt_x, hstrict⟩
        · right
          refine ⟨by omega, by simp; omega, by simp; omega, ?_, by omega, ?_⟩
          · simp [hidx, hval]
          · intro j hj; omega
        · right
          refine ⟨by omega, by simp; omega, by simp; omega, ?_, by omega, ?_⟩
          · have : (scanLowest (idx + 1) idx x rest).1 - idx =
                ((scanLowest (idx + 1) idx x rest).1 - (idx + 1)) + 1 := by omega
            simp only [this, List.getElem_cons_succ]
            exact heq
          · intro j hj
            cases j with
            | zero => simpa using hlt_x
            | succ m =>
              simp only [List.getElem_cons_succ]
              exact hstrict m (by omega)
    · rw [ite_eq_right hx]
      have hrec := ih (idx + 1) bestIdx bestVal (by omega)
      dsimp only at hrec ⊢
      obtain ⟨hle_b, hall_rest, hcase⟩ := hrec
      refine ⟨hle_b, ?_, ?_⟩
      · intro k hk
        cases k with
        | zero => simp; omega
        | succ m => exact hall_rest m (by simp at hk; omega)
      · rcases hcase with ⟨hidx, hval⟩ | ⟨hge, hhi, hsub, heq, hlt_b, hstrict⟩
        · exact Or.inl ⟨hidx, hval⟩
        · right
          refine ⟨by omega, by simp; omega, by simp; omega, ?_, hlt_b, ?_⟩
          · have : (scanLowest (idx + 1) bestIdx bestVal rest).1 - idx =
                ((scanLowest (idx + 1) bestIdx bestVal rest).1 - (idx + 1)) + 1 := by omega
            simp only [this, List.getElem_cons_succ]
            exact heq
          · intro j hj
            cases j with
            | zero => simp; omega
            | succ m =>
              simp only [List.getElem_cons_succ]
              exact hstrict m (by omega)

/-- **The lowest day named is the lowest (and the first day reaching it).** -/
theorem lowestDay_is_lowest (days : List Int) (idx : Nat) (val : Int)
    (h : lowestDay days = some (idx, val)) :
    idx < days.length ∧
    (∃ (hidx : idx < days.length), days[idx] = val) ∧
    (∀ j (hj : j < days.length), val ≤ days[j]) ∧
    (∀ j (hj : j < days.length), j < idx → val < days[j]) := by
  cases days with
  | nil => simp [lowestDay] at h
  | cons x rest =>
    simp only [lowestDay, Option.some.injEq] at h
    have hspec := scanLowest_spec rest 1 0 x (by omega)
    rw [h] at hspec
    dsimp only at hspec
    obtain ⟨hle_x, hall_rest, hcase⟩ := hspec
    have hall : ∀ j (hj : j < (x :: rest).length), val ≤ (x :: rest)[j] := by
      intro j hj
      cases j with
      | zero => simpa using hle_x
      | succ m => exact hall_rest m (by simp at hj; omega)
    rcases hcase with ⟨rfl, rfl⟩ | ⟨hge, hhi, hsub, heq, hlt_x, hstrict⟩
    · refine ⟨by simp, ⟨by simp, rfl⟩, hall, ?_⟩
      intro j _ hlt; omega
    · have hidx : idx < (x :: rest).length := by simp; omega
      refine ⟨hidx, ⟨hidx, ?_⟩, hall, ?_⟩
      · cases idx with
        | zero => omega
        | succ m =>
          simp only [List.getElem_cons_succ]
          simpa using heq
      · intro j hj hlt
        cases j with
        | zero => simpa using hlt_x
        | succ m =>
          simp only [List.getElem_cons_succ]
          exact hstrict m (by omega)

/-- First index satisfying predicate `p`, or `none`. -/
def firstIndex (p : Int → Bool) : Nat → List Int → Option Nat
  | _, [] => none
  | idx, x :: rest => if p x then some idx else firstIndex p (idx + 1) rest

private theorem firstIndex_spec (p : Int → Bool) (xs : List Int) :
    ∀ idx,
      (∀ i, firstIndex p idx xs = some i →
        idx ≤ i ∧ ∃ (h : i - idx < xs.length), p xs[i - idx] = true ∧
          ∀ j (hj : j < i - idx), p xs[j] = false) ∧
      (firstIndex p idx xs = none ↔ ∀ j (hj : j < xs.length), p xs[j] = false) := by
  induction xs with
  | nil =>
    intro idx
    constructor
    · intro i h; simp [firstIndex] at h
    · simp [firstIndex]
  | cons x rest ih =>
    intro idx
    obtain ⟨ihSome, ihNone⟩ := ih (idx + 1)
    constructor
    · intro i h
      unfold firstIndex at h
      cases hpx : p x
      · rw [hpx] at h
        obtain ⟨hge, hsub, htrue, hprev⟩ := ihSome i h
        refine ⟨by omega, by simp; omega, ?_, ?_⟩
        · have : i - idx = (i - (idx + 1)) + 1 := by omega
          simp only [this, List.getElem_cons_succ]
          exact htrue
        · intro j hj
          cases j with
          | zero => simpa using hpx
          | succ m =>
            simp only [List.getElem_cons_succ]
            exact hprev m (by omega)
      · rw [hpx] at h; simp only [↓reduceIte, Option.some.injEq] at h
        subst h
        refine ⟨Nat.le_refl _, by simp, by simpa using hpx, ?_⟩
        intro j hj; omega
    · unfold firstIndex
      cases hpx : p x
      · simp only [Bool.false_eq_true, ↓reduceIte]
        rw [ihNone]
        constructor
        · intro hall j hj
          cases j with
          | zero => simpa using hpx
          | succ m => exact hall m (by simp at hj; omega)
        · intro hall m hm
          exact hall (m + 1) (by simp; omega)
      · simp only [↓reduceIte, reduceCtorEq, false_iff]
        intro hall
        have h0 := hall 0 (by simp)
        simp [hpx] at h0

/-- Mirrors `saving.Book.Trouble`: first day below zero, else first day below `keep`, else `none`. -/
def troubleDay (days : List Int) (keep : Int) : Option Nat :=
  match firstIndex (fun a => decide (a < 0)) 0 days with
  | some i => some i
  | none => firstIndex (fun a => decide (a < keep)) 0 days

/-- **Exact specification of `troubleDay`.** -/
theorem troubleDay_spec (days : List Int) (keep : Int) :
    (troubleDay days keep = none ↔
      ∀ j (hj : j < days.length), 0 ≤ days[j] ∧ keep ≤ days[j]) ∧
    (∀ i, troubleDay days keep = some i →
      ∃ (hi : i < days.length),
        (days[i] < 0 ∧ ∀ j (hj : j < i), 0 ≤ days[j]) ∨
        ((∀ j (hj : j < days.length), 0 ≤ days[j]) ∧
          days[i] < keep ∧ ∀ j (hj : j < i), keep ≤ days[j])) := by
  obtain ⟨hNegSome, hNegNone⟩ := firstIndex_spec (fun a => decide (a < 0)) days 0
  obtain ⟨hKeepSome, hKeepNone⟩ := firstIndex_spec (fun a => decide (a < keep)) days 0
  constructor
  · unfold troubleDay
    cases hneg : firstIndex (fun a => decide (a < 0)) 0 days with
    | some idx =>
      simp only [reduceCtorEq, false_iff]
      obtain ⟨_, hsub, htrue, _⟩ := hNegSome idx hneg
      simp only [Nat.sub_zero, decide_eq_true_eq] at hsub htrue
      intro hall
      have := (hall idx hsub).1
      omega
    | none =>
      have hge0 : ∀ j (hj : j < days.length), 0 ≤ days[j] := by
        intro j hj
        have hf := hNegNone.mp hneg j hj
        simp only [decide_eq_false_iff_not] at hf
        omega
      rw [hKeepNone]
      constructor
      · intro hall j hj
        have hf := hall j hj
        simp only [decide_eq_false_iff_not] at hf
        exact ⟨hge0 j hj, by omega⟩
      · intro hall j hj
        have hk := (hall j hj).2
        simp only [decide_eq_false_iff_not]
        omega
  · intro i hi
    unfold troubleDay at hi
    cases hneg : firstIndex (fun a => decide (a < 0)) 0 days with
    | some idx =>
      rw [hneg] at hi
      simp only [Option.some.injEq] at hi
      subst hi
      obtain ⟨_, hsub, htrue, hprev⟩ := hNegSome idx hneg
      simp only [Nat.sub_zero, decide_eq_true_eq] at hsub htrue
      refine ⟨hsub, Or.inl ⟨htrue, ?_⟩⟩
      intro j hj
      have hf := hprev j (by omega)
      simp only [decide_eq_false_iff_not] at hf
      omega
    | none =>
      rw [hneg] at hi
      have hge0 : ∀ j (hj : j < days.length), 0 ≤ days[j] := by
        intro j hj
        have hf := hNegNone.mp hneg j hj
        simp only [decide_eq_false_iff_not] at hf
        omega
      obtain ⟨_, hsub, htrue, hprev⟩ := hKeepSome i hi
      simp only [Nat.sub_zero, decide_eq_true_eq] at hsub htrue
      refine ⟨hsub, Or.inr ⟨hge0, htrue, ?_⟩⟩
      intro j hj
      have hf := hprev j (by omega)
      simp only [decide_eq_false_iff_not] at hf
      omega

/-- Number of daily spending days elapsed by day index `i` (0-based), capped at `paydayDays`. -/
def spentDays (paydayDays i : Nat) : Int := (min (i + 1) paydayDays : Nat)

theorem spentDays_pos (paydayDays i : Nat) (hp : 0 < paydayDays) : 0 < spentDays paydayDays i := by
  unfold spentDays; omega

/-- State returned by `saving.Book.Daily`. -/
inductive DailyState where
  | free | short | goals | none
  deriving DecidableEq, Repr

/-- Output of `saving.Book.Daily` and `Daily.most`. -/
structure DailyOut where
  state : DailyState
  amount : Int
  limitDay : Nat
  short : Int
  deriving DecidableEq, Repr

/-- Minimum per-day allowance over `days[idx..]`, mirroring `planning.Daily`. -/
def minDailyFrom (stays : Int) (paydayDays : Nat) : Nat → List Int → Int
  | _, [] => 0
  | idx, [b] =>
    let f := b - stays
    if f ≤ 0 then 0 else f / spentDays paydayDays idx
  | idx, b :: b2 :: rest =>
    let f := b - stays
    if f ≤ 0 then 0
    else min (f / spentDays paydayDays idx) (minDailyFrom stays paydayDays (idx + 1) (b2 :: rest))

/-- First index `i` where `(days[i] - stays) / spentDays paydayDays i ≤ amt`. -/
def findLimitDay (stays amt : Int) (paydayDays : Nat) : Nat → List Int → Nat
  | _, [] => 0
  | idx, b :: rest =>
    if (b - stays) / spentDays paydayDays idx ≤ amt then idx
    else findLimitDay stays amt paydayDays (idx + 1) rest

/-- Full `saving.Book.Daily` + `Daily.most` calculation. -/
def evalDaily (days : List Int) (keep goals : Int) (paydayDays : Nat) : DailyOut :=
  match troubleDay days keep with
  | some atIdx =>
    let bal := days.getD atIdx 0
    ⟨.short, 0, atIdx, keep - bal⟩
  | none =>
    let stays := goals + keep
    let amt := minDailyFrom stays paydayDays 0 days
    let lim := findLimitDay stays amt paydayDays 0 days
    let st :=
      if 0 < amt then DailyState.free
      else if 0 < goals then DailyState.goals
      else DailyState.none
    ⟨st, amt, lim, 0⟩

private theorem minDailyFrom_nonneg (stays : Int) (paydayDays : Nat) (hp : 0 < paydayDays) :
    ∀ idx xs, 0 ≤ minDailyFrom stays paydayDays idx xs := by
  intro idx xs
  induction xs generalizing idx with
  | nil => simp [minDailyFrom]
  | cons b rest ih =>
    cases rest with
    | nil =>
      unfold minDailyFrom
      by_cases h : b - stays ≤ 0
      · rw [ite_eq_left h]; omega
      · rw [ite_eq_right h]
        exact Int.ediv_nonneg (by omega) (Int.le_of_lt (spentDays_pos paydayDays idx hp))
    | cons b2 more =>
      unfold minDailyFrom
      by_cases h : b - stays ≤ 0
      · rw [ite_eq_left h]; omega
      · rw [ite_eq_right h]
        have h1 : 0 ≤ (b - stays) / spentDays paydayDays idx :=
          Int.ediv_nonneg (by omega) (Int.le_of_lt (spentDays_pos paydayDays idx hp))
        have h2 := ih (idx + 1)
        omega

private theorem minDailyFrom_le_each (stays : Int) (paydayDays : Nat) (_hp : 0 < paydayDays) :
    ∀ idx (xs : List Int) (k : Nat) (hk : k < xs.length),
      0 < minDailyFrom stays paydayDays idx xs →
      minDailyFrom stays paydayDays idx xs ≤ (xs[k] - stays) / spentDays paydayDays (idx + k) ∧
      0 < xs[k] - stays := by
  intro idx xs
  induction xs generalizing idx with
  | nil => intro k hk; simp at hk
  | cons b rest ih =>
    cases rest with
    | nil =>
      intro k hk hpos
      have hk0 : k = 0 := by simp at hk; omega
      subst hk0
      unfold minDailyFrom at hpos ⊢
      by_cases h : b - stays ≤ 0
      · rw [ite_eq_left h] at hpos; omega
      · rw [ite_eq_right h] at hpos ⊢
        simp only [List.getElem_cons_zero, Nat.add_zero]
        exact ⟨Int.le_refl _, by omega⟩
    | cons b2 more =>
      intro k hk hpos
      unfold minDailyFrom at hpos ⊢
      by_cases h : b - stays ≤ 0
      · rw [ite_eq_left h] at hpos; omega
      · rw [ite_eq_right h] at hpos ⊢
        cases k with
        | zero =>
          simp only [List.getElem_cons_zero, Nat.add_zero]
          exact ⟨by omega, by omega⟩
        | succ m =>
          have hm : m < (b2 :: more).length := by simp at hk; omega
          have hpos2 : 0 < minDailyFrom stays paydayDays (idx + 1) (b2 :: more) := by omega
          obtain ⟨hle, hgt⟩ := ih (idx + 1) m hm hpos2
          have hidx : idx + (m + 1) = idx + 1 + m := by omega
          simp only [List.getElem_cons_succ, hidx]
          exact ⟨by omega, hgt⟩

private theorem minDailyFrom_attained (stays : Int) (paydayDays : Nat) (hp : 0 < paydayDays) :
    ∀ idx (xs : List Int), xs ≠ [] →
      ∃ k, ∃ (hk : k < xs.length),
        (xs[k] - stays) / spentDays paydayDays (idx + k) ≤ minDailyFrom stays paydayDays idx xs := by
  intro idx xs
  induction xs generalizing idx with
  | nil => intro hne; exact absurd rfl hne
  | cons b rest ih =>
    intro _
    cases rest with
    | nil =>
      refine ⟨0, by simp, ?_⟩
      unfold minDailyFrom
      by_cases h : b - stays ≤ 0
      · rw [ite_eq_left h]
        simp only [List.getElem_cons_zero, Nat.add_zero]
        have hpos := spentDays_pos paydayDays idx hp
        by_cases h0 : b - stays = 0
        · rw [h0]; simp
        · have := Int.ediv_neg_of_neg_of_pos (by omega : b - stays < 0) hpos
          omega
      · rw [ite_eq_right h]
        simp only [List.getElem_cons_zero, Nat.add_zero]
        exact Int.le_refl _
    | cons b2 more =>
      unfold minDailyFrom
      by_cases h : b - stays ≤ 0
      · rw [ite_eq_left h]
        refine ⟨0, by simp, ?_⟩
        simp only [List.getElem_cons_zero, Nat.add_zero]
        have hpos := spentDays_pos paydayDays idx hp
        by_cases h0 : b - stays = 0
        · rw [h0]; simp
        · have := Int.ediv_neg_of_neg_of_pos (by omega : b - stays < 0) hpos
          omega
      · rw [ite_eq_right h]
        by_cases hmin : (b - stays) / spentDays paydayDays idx ≤
            minDailyFrom stays paydayDays (idx + 1) (b2 :: more)
        · refine ⟨0, by simp, ?_⟩
          simp only [List.getElem_cons_zero, Nat.add_zero]
          omega
        · obtain ⟨m, hm, hle⟩ := ih (idx + 1) (by simp)
          refine ⟨m + 1, by simp at hm ⊢; omega, ?_⟩
          have hidx : idx + (m + 1) = idx + 1 + m := by omega
          simp only [List.getElem_cons_succ, hidx]
          omega

private theorem findLimitDay_spec (stays amt : Int) (paydayDays : Nat) :
    ∀ idx (xs : List Int),
      (∃ k, ∃ (hk : k < xs.length), (xs[k] - stays) / spentDays paydayDays (idx + k) ≤ amt) →
      let lim := findLimitDay stays amt paydayDays idx xs
      idx ≤ lim ∧
      ∃ (hlim : lim - idx < xs.length),
        (xs[lim - idx] - stays) / spentDays paydayDays lim ≤ amt ∧
        ∀ j (hj : j < lim - idx), amt < (xs[j] - stays) / spentDays paydayDays (idx + j) := by
  intro idx xs
  induction xs generalizing idx with
  | nil =>
    intro ⟨k, hk, _⟩; simp at hk
  | cons b rest ih =>
    intro hex
    dsimp only
    by_cases h0 : (b - stays) / spentDays paydayDays idx ≤ amt
    · simp only [findLimitDay, h0, ↓reduceIte]
      refine ⟨Nat.le_refl _, by simp, by simpa using h0, ?_⟩
      intro j hj; omega
    · simp only [findLimitDay, h0, ↓reduceIte]
      have hex' : ∃ m, ∃ (hm : m < rest.length),
          (rest[m] - stays) / spentDays paydayDays (idx + 1 + m) ≤ amt := by
        obtain ⟨k, hk, hle⟩ := hex
        cases k with
        | zero => simp at hle; exact absurd hle h0
        | succ m =>
          have hm : m < rest.length := by simp at hk; omega
          have hidx : idx + (m + 1) = idx + 1 + m := by omega
          simp only [List.getElem_cons_succ, hidx] at hle
          exact ⟨m, hm, hle⟩
      obtain ⟨hge, hsub, hle, hprev⟩ := ih (idx + 1) hex'
      refine ⟨by omega, by simp; omega, ?_, ?_⟩
      · have heq : findLimitDay stays amt paydayDays (idx + 1) rest - idx =
            (findLimitDay stays amt paydayDays (idx + 1) rest - (idx + 1)) + 1 := by omega
        simp only [heq, List.getElem_cons_succ]
        exact hle
      · intro j hj
        cases j with
        | zero => simp; omega
        | succ m =>
          have hidx : idx + (m + 1) = idx + 1 + m := by omega
          simp only [List.getElem_cons_succ, hidx]
          exact hprev m (by omega)

/-- **Spending the daily amount every day keeps every day at or above `keep + goals`.**
Applies to every day of the forecast, including payday and days after payday. -/
theorem daily_keeps_every_day (days : List Int) (keep goals : Int) (paydayDays : Nat)
    (hp : 0 < paydayDays)
    (hfree : (evalDaily days keep goals paydayDays).state = .free) :
    let d := evalDaily days keep goals paydayDays
    0 < d.amount ∧
    ∀ i (hi : i < days.length), keep + goals ≤ days[i] - d.amount * spentDays paydayDays i := by
  unfold evalDaily at hfree ⊢
  cases htr : troubleDay days keep with
  | some _ => rw [htr] at hfree; simp at hfree
  | none =>
    rw [htr] at hfree
    dsimp only at hfree ⊢
    have hpos : 0 < minDailyFrom (goals + keep) paydayDays 0 days := by
      by_cases hlt : 0 < minDailyFrom (goals + keep) paydayDays 0 days
      · exact hlt
      · simp only [hlt, ↓reduceIte] at hfree
        split at hfree <;> simp at hfree
    refine ⟨hpos, ?_⟩
    intro i hi
    obtain ⟨hle, _⟩ := minDailyFrom_le_each (goals + keep) paydayDays hp 0 days i hi hpos
    simp only [Nat.zero_add] at hle
    have hsp := spentDays_pos paydayDays i hp
    have hmul := Int.mul_le_mul_of_nonneg_right hle (Int.le_of_lt hsp)
    have hdiv := Int.ediv_mul_le (days[i] - (goals + keep)) (Int.ne_of_gt hsp)
    omega

/-- **One cent more a day breaks the named limiting day, and no earlier day stops it.** -/
theorem daily_tight_at_limit_day (days : List Int) (keep goals : Int) (paydayDays : Nat)
    (hp : 0 < paydayDays) (hne : days ≠ [])
    (hnoTrouble : troubleDay days keep = none) :
    let d := evalDaily days keep goals paydayDays
    0 ≤ d.amount ∧
    ∃ (hlim : d.limitDay < days.length),
      days[d.limitDay] - (d.amount + 1) * spentDays paydayDays d.limitDay < keep + goals ∧
      ∀ j (hj : j < d.limitDay),
        keep + goals ≤ days[j] - (d.amount + 1) * spentDays paydayDays j := by
  simp only [evalDaily, hnoTrouble]
  have hnn := minDailyFrom_nonneg (goals + keep) paydayDays hp 0 days
  have hex := minDailyFrom_attained (goals + keep) paydayDays hp 0 days hne
  obtain ⟨_, hlim, hle, hprev⟩ :=
    findLimitDay_spec (goals + keep) (minDailyFrom (goals + keep) paydayDays 0 days) paydayDays 0 days hex
  simp only [Nat.sub_zero, Nat.zero_add] at hlim hle hprev
  refine ⟨hnn, hlim, ?_, ?_⟩
  · have hsp := spentDays_pos paydayDays (findLimitDay (goals + keep) (minDailyFrom (goals + keep) paydayDays 0 days) paydayDays 0 days) hp
    have hmul := Int.mul_le_mul_of_nonneg_right (by omega : (days[findLimitDay (goals + keep) (minDailyFrom (goals + keep) paydayDays 0 days) paydayDays 0 days] - (goals + keep)) / spentDays paydayDays (findLimitDay (goals + keep) (minDailyFrom (goals + keep) paydayDays 0 days) paydayDays 0 days) + 1 ≤ minDailyFrom (goals + keep) paydayDays 0 days + 1) (Int.le_of_lt hsp)
    have hlt := Int.lt_ediv_add_one_mul_self (days[findLimitDay (goals + keep) (minDailyFrom (goals + keep) paydayDays 0 days) paydayDays 0 days] - (goals + keep)) hsp
    omega
  · intro j hj
    have hgt := hprev j hj
    have hsp := spentDays_pos paydayDays j hp
    have hmul := Int.mul_le_mul_of_nonneg_right (by omega : minDailyFrom (goals + keep) paydayDays 0 days + 1 ≤ (days[j] - (goals + keep)) / spentDays paydayDays j) (Int.le_of_lt hsp)
    have hdiv := Int.ediv_mul_le (days[j] - (goals + keep)) (Int.ne_of_gt hsp)
    omega

/-- **When a day is already in trouble, `Daily` names that exact day and what is missing to `keep`.** -/
theorem daily_short_spec (days : List Int) (keep goals : Int) (paydayDays : Nat) (atIdx : Nat)
    (hkeep : 0 ≤ keep) (htr : troubleDay days keep = some atIdx) :
    let d := evalDaily days keep goals paydayDays
    d.state = .short ∧ d.amount = 0 ∧ d.limitDay = atIdx ∧
    ∃ (hi : atIdx < days.length), 0 < d.short ∧ days[atIdx] + d.short = keep := by
  obtain ⟨hi, hcase⟩ := (troubleDay_spec days keep).2 atIdx htr
  unfold evalDaily
  rw [htr]
  dsimp only
  have hget : days.getD atIdx 0 = days[atIdx] := by
    simp [List.getD, hi]
  refine ⟨rfl, rfl, rfl, hi, ?_, ?_⟩
  · rw [hget]; rcases hcase with ⟨hlt0, _⟩ | ⟨_, hltk, _⟩ <;> omega
  · rw [hget]; omega

/-- `saving.Book.FreeForGoals`: `(free, spendable)` derived from `SafeSpend.left` and `goals`. -/
def freeForGoals (cash overdrawn bills aside goals planned keep : Int) : Int × Int :=
  let w : SafeSpend.Wants := ⟨overdrawn, bills, aside, goals + planned, keep⟩
  let l := SafeSpend.left cash w
  (max (l + goals) 0, max l 0)

/-- **Exact characterization of `FreeForGoals`.**
- Both figures are non-negative and `spendable ≤ free`.
- When `goals > 0`, `free` covers `goals` iff the household is not short on overdrawn accounts,
  bills, aside, or goals.
- When `GoalsShort`, `goals - free` equals `SafeSpend.lacking` to the cent (when `planned = 0`). -/
theorem freeForGoals_spec (cash overdrawn bills aside goals planned keep : Int)
    (hg : 0 ≤ goals) (hk : 0 ≤ keep) :
    let w : SafeSpend.Wants := ⟨overdrawn, bills, aside, goals + planned, keep⟩
    let (free, spendable) := freeForGoals cash overdrawn bills aside goals planned keep
    0 ≤ spendable ∧ spendable ≤ free ∧
    (0 < goals → (goals ≤ free ↔ 0 ≤ SafeSpend.rest cash w)) ∧
    (SafeSpend.verdict cash w = .goalsShort → planned = 0 →
      goals - free = SafeSpend.lacking cash w) := by
  simp only [freeForGoals, SafeSpend.left, SafeSpend.taken, SafeSpend.rest, SafeSpend.verdict,
    SafeSpend.lacking]
  refine ⟨by omega, by omega, ?_, ?_⟩
  · intro hgpos
    constructor <;> omega
  · intro hv hp0; subst hp0; grind

/-- `saving.Book.Everyday` filter: keeps only non-bill expense amounts. -/
def everydaySum (txns : List (Int × Bool)) : Int :=
  ((txns.filter fun p => !p.2).map Prod.fst).sum

/-- **Leaving bill payments out never raises everyday spending above total spending.** -/
theorem everydaySum_le_total (txns : List (Int × Bool)) (hnn : ∀ p ∈ txns, 0 ≤ p.1) :
    0 ≤ everydaySum txns ∧ everydaySum txns ≤ (txns.map Prod.fst).sum := by
  induction txns with
  | nil => simp [everydaySum]
  | cons p rest ih =>
    have hp := hnn p (by simp)
    have hr := ih (fun q hq => hnn q (by simp [hq]))
    unfold everydaySum at hr ⊢
    cases hb : p.2 <;> simp [hb] <;> omega

/-! ### 2. Money on its way (`waiting.Leaving`, `TakenOff`, `Made`, `covered`, `without`) -/

/-- Mirrors `waiting.without`: subtracts a positive `due` in the same currency, flooring at 0. -/
def withoutDue (amount due : Int) : Int :=
  if 0 < due then max (amount - due) 0 else amount

/-- Mirrors `waiting.Leaving` / `TakenOff` for one route: sum earmarks, then subtract `due`. -/
def routeNet (amounts : List Int) (due : Int) : Int :=
  withoutDue amounts.sum due

/-- **Money on its way counts once (never twice, never forgotten).**
The remaining transfer plus the due bill equals the larger of the two. -/
theorem withoutDue_counts_once (amount due : Int) (ha : 0 ≤ amount) (hd : 0 ≤ due) :
    withoutDue amount due + due = max amount due := by
  unfold withoutDue
  by_cases h : 0 < due
  · rw [ite_eq_left h]; omega
  · rw [ite_eq_right h]; omega

theorem withoutDue_bounds (amount due : Int) (ha : 0 ≤ amount) :
    0 ≤ withoutDue amount due ∧ withoutDue amount due ≤ amount := by
  unfold withoutDue
  by_cases h : 0 < due
  · rw [ite_eq_left h]; omega
  · rw [ite_eq_right h]; omega

/-- Mirrors `waiting.covered`: scans oldest-first open earmarks for one transfer of `comes`.
An exact match (`should = comes`) claims that single earmark; otherwise greedily covers oldest
earmarks whose amounts fit inside remaining `left`. -/
def coveredLoop (comes : Int) : Int → List (Nat × Int) → List Nat → List Nat
  | _, [], acc => acc.reverse
  | left, (id, should) :: rest, acc =>
    if should ≤ 0 then coveredLoop comes left rest acc
    else if should = comes then [id]
    else if should ≤ left then coveredLoop comes (left - should) rest (id :: acc)
    else coveredLoop comes left rest acc

def coveredEntries (openEntries : List (Nat × Int)) (comes : Int) : List Nat :=
  coveredLoop comes comes openEntries []

/-- Clean helper proving `coveredLoop` selects a sublist of entries whose amounts sum to `≤ comes`. -/
private theorem coveredLoop_sublist_sum (comes : Int) :
    ∀ (left : Int) (rest : List (Nat × Int)) (acc : List Nat),
      0 ≤ left →
      (∃ p ∈ rest, coveredLoop comes left rest acc = [p.1] ∧ p.2 = comes) ∨
      (∃ picked : List (Nat × Int),
        picked.Sublist rest ∧
        coveredLoop comes left rest acc = acc.reverse ++ picked.map Prod.fst ∧
        (picked.map Prod.snd).sum ≤ left) := by
  intro left rest
  induction rest generalizing left with
  | nil =>
    intro acc hleft
    exact Or.inr ⟨[], List.Sublist.slnil, by simp [coveredLoop], by simp; omega⟩
  | cons p rest ih =>
    obtain ⟨id, should⟩ := p
    intro acc hleft
    unfold coveredLoop
    by_cases hle0 : should ≤ 0
    · rw [ite_eq_left hle0]
      rcases ih left acc hleft with ⟨q, hq, hout, hqeq⟩ | ⟨picked, hsub, hout, hple⟩
      · exact Or.inl ⟨q, List.mem_cons_of_mem _ hq, hout, hqeq⟩
      · exact Or.inr ⟨picked, List.Sublist.cons _ hsub, hout, hple⟩
    · rw [ite_eq_right hle0]
      by_cases heq : should = comes
      · rw [ite_eq_left heq]
        exact Or.inl ⟨(id, should), List.mem_cons_self, rfl, heq⟩
      · rw [ite_eq_right heq]
        by_cases hfit : should ≤ left
        · rw [ite_eq_left hfit]
          rcases ih (left - should) (id :: acc) (by omega) with ⟨q, hq, hout, hqeq⟩ | ⟨picked, hsub, hout, hple⟩
          · exact Or.inl ⟨q, List.mem_cons_of_mem _ hq, hout, hqeq⟩
          · refine Or.inr ⟨(id, should) :: picked, List.Sublist.cons_cons _ hsub, ?_, ?_⟩
            · rw [hout]; simp [List.reverse_cons, List.append_assoc]
            · simp only [List.map_cons, List.sum_cons]; omega
        · rw [ite_eq_right hfit]
          rcases ih left acc hleft with ⟨q, hq, hout, hqeq⟩ | ⟨picked, hsub, hout, hple⟩
          · exact Or.inl ⟨q, List.mem_cons_of_mem _ hq, hout, hqeq⟩
          · exact Or.inr ⟨picked, List.Sublist.cons _ hsub, hout, hple⟩

/-- **A single transfer never counts its money more than once.**
Every set of earmarks marked true by `coveredEntries` is a sublist of `openEntries` whose
amounts add up to at most `comes` (and equals `comes` on an exact match). -/
theorem coveredEntries_counts_once (openEntries : List (Nat × Int)) (comes : Int) (hc : 0 ≤ comes) :
    ∃ picked : List (Nat × Int),
      picked.Sublist openEntries ∧
      coveredEntries openEntries comes = picked.map Prod.fst ∧
      (picked.map Prod.snd).sum ≤ comes := by
  unfold coveredEntries
  rcases coveredLoop_sublist_sum comes comes openEntries [] hc with
    ⟨p, hp, hout, hpeq⟩ | ⟨picked, hsub, hout, hple⟩
  · refine ⟨[p], List.singleton_sublist.mpr hp, ?_, ?_⟩
    · simp [hout]
    · simp [hpeq]
  · exact ⟨picked, hsub, by simpa using hout, hple⟩

/-! #### A transfer into another currency (`waiting.Move.makes`)

What was decided is an amount that leaves an account, and what the bank makes of it in the other currency is
only an expectation. `takes` is what an entry asks of what left, `decided` says that it was decided for the account the
money left, and `arrives` is what was expected at the place (0 without an exchange rate). -/

structure Asked where
  id : Nat
  takes : Int
  decided : Bool
  arrives : Int

/-- The oldest entries for which what left is enough, one after the other. -/
def lastsFor : Int → List Asked → List Asked
  | _, [] => []
  | left, a :: rest =>
    if a.takes ≤ left then a :: lastsFor (left - a.takes) rest else lastsFor left rest

/-- Mirrors `waiting.Move.makes`: just as much left, just as much arrived, what left lasts for the oldest,
or as much as was expected arrived for one. -/
def movedEntries (all : List Asked) (whole comes : Int) : List Asked :=
  match all.find? (fun a => a.decided && a.takes == whole) with
  | some a => [a]
  | none =>
    match all.find? (fun a => a.arrives == comes) with
    | some a => [a]
    | none =>
      match lastsFor whole all with
      | [] => (all.find? (fun a => decide (0 < a.arrives) && decide (a.arrives ≤ comes))).toList
      | made => made

theorem lastsFor_sum (all : List Asked) :
    ∀ left : Int, 0 ≤ left → ((lastsFor left all).map Asked.takes).sum ≤ left := by
  induction all with
  | nil => intro left h; simpa [lastsFor] using h
  | cons a rest ih =>
    intro left h
    unfold lastsFor
    by_cases hfit : a.takes ≤ left
    · rw [ite_eq_left hfit]
      have := ih (left - a.takes) (by omega)
      simp only [List.map_cons, List.sum_cons]
      omega
    · rw [ite_eq_right hfit]
      exact ih left h

/-- **One transfer settles one decision, or no more than what left the account.** -/
theorem movedEntries_counts_once (all : List Asked) (whole comes : Int) (h : 0 ≤ whole) :
    (movedEntries all whole comes).length ≤ 1 ∨
      ((movedEntries all whole comes).map Asked.takes).sum ≤ whole := by
  unfold movedEntries
  split
  · exact Or.inl (by simp)
  · split
    · exact Or.inl (by simp)
    · split
      · left
        cases all.find? (fun a => decide (0 < a.arrives) && decide (a.arrives ≤ comes)) <;> simp
      · exact Or.inr (lastsFor_sum all whole h)

/-- **When just the amount that was decided left the account, that decision is done and no other one,** whatever
arrived in the other currency. -/
theorem movedEntries_decided (all : List Asked) (whole comes : Int) (a : Asked)
    (ha : a ∈ all) (hd : a.decided = true) (ht : a.takes = whole) :
    ∃ b ∈ all, movedEntries all whole comes = [b] ∧ b.decided = true ∧ b.takes = whole := by
  unfold movedEntries
  cases hf : all.find? (fun a => a.decided && a.takes == whole) with
  | none =>
    have := List.find?_eq_none.mp hf a ha
    simp [hd, ht] at this
  | some b =>
    have hb := List.find?_some hf
    simp only [Bool.and_eq_true, beq_iff_eq] at hb
    exact ⟨b, List.mem_of_find?_eq_some hf, rfl, hb.1, hb.2⟩

/-! ### 3. Subscription totals rounded once (`dues.Book.SubscriptionTotal`) -/

/-- Yearly cost of a subscription item (`amount` minor units, `times` occurrences per year). -/
def subYearly (amount : Int) (times : Nat) : Int := (amount.natAbs : Int) * (times : Int)

/-- Monthly and yearly subscription totals (`dues.Book.SubscriptionTotal`): sum the exact yearly
amounts first, then divide by 12 once, rounding half away from zero. -/
def subTotals (yearlyAmounts : List Int) : Int × Int :=
  let year := yearlyAmounts.sum
  (round year 12, year)

/-- **Subscription total is rounded once at the end.**
12 times the monthly total is within half a cent per month (`±6`) of the exact yearly sum,
regardless of how many subscriptions are combined. -/
theorem subTotals_rounded_once (yearlyAmounts : List Int) :
    let (month, year) := subTotals yearlyAmounts
    12 * month - year ≤ 6 ∧ -6 ≤ 12 * month - year := by
  unfold subTotals
  dsimp only
  have h := round_accurate yearlyAmounts.sum 12 (by omega)
  omega

/-- **Exact multiples of 12 have zero rounding error** (e.g. three $10/yr items = $30/yr -> $2.50/mo). -/
theorem subTotals_exact_mult (yearlyAmounts : List Int) (k : Int)
    (h : yearlyAmounts.sum = 12 * k) :
    (subTotals yearlyAmounts).1 = k := by
  unfold subTotals
  dsimp only
  rw [h, Int.mul_comm 12 k]
  exact round_exact k 12 (by omega)

/-- **Order independence of subscription totals.** -/
theorem subTotals_perm {a b : List Int} (h : a.Perm b) :
    subTotals a = subTotals b := by
  have hsum : a.sum = b.sum := by
    induction h with
    | nil => rfl
    | cons _ _ ih => simp only [List.sum_cons]; omega
    | swap _ _ _ => simp only [List.sum_cons]; omega
    | trans _ _ ih1 ih2 => omega
  unfold subTotals
  rw [hsum]

/-- **Adding a non-negative subscription never lowers yearly or monthly totals.** -/
theorem subTotals_mono (ys : List Int) (y : Int) (hy : 0 ≤ y) :
    (subTotals ys).2 ≤ (subTotals (y :: ys)).2 ∧
    (subTotals ys).1 ≤ (subTotals (y :: ys)).1 := by
  unfold subTotals
  simp only [List.sum_cons]
  exact ⟨by omega, round_mono 12 (by omega)⟩

/-! ### 4. Recurring due dates (`domain.Recurring.DueDates`, `Advance`, `Cadence.Next/Prev`) -/

/-- Gregorian calendar date. -/
structure CalDate where
  year : Int
  month : Nat -- 1..12
  day : Nat   -- 1..31
  deriving DecidableEq, Repr

def isLeap (y : Int) : Bool :=
  (y % 4 == 0 && y % 100 != 0) || y % 400 == 0

def daysInMonth (y : Int) (m : Nat) : Nat :=
  match m with
  | 4 | 6 | 9 | 11 => 30
  | 2 => if isLeap y then 29 else 28
  | _ => 31

def CalDate.valid (d : CalDate) : Prop :=
  1 ≤ d.month ∧ d.month ≤ 12 ∧ 1 ≤ d.day ∧ d.day ≤ daysInMonth d.year d.month

def calLt (a b : CalDate) : Bool :=
  a.year < b.year || (a.year == b.year && (a.month < b.month || (a.month == b.month && a.day < b.day)))

def calLe (a b : CalDate) : Bool :=
  a == b || calLt a b

theorem daysInMonth_pos (y : Int) (m : Nat) : 28 ≤ daysInMonth y m ∧ daysInMonth y m ≤ 31 := by
  unfold daysInMonth
  split <;> try omega
  cases isLeap y <;> simp

/-- Next calendar day after `d`. -/
def nextDay (d : CalDate) : CalDate :=
  if d.day < daysInMonth d.year d.month then ⟨d.year, d.month, d.day + 1⟩
  else if d.month < 12 then ⟨d.year, d.month + 1, 1⟩
  else ⟨d.year + 1, 1, 1⟩

/-- Previous calendar day before `d`. -/
def prevDay (d : CalDate) : CalDate :=
  if d.day > 1 then ⟨d.year, d.month, d.day - 1⟩
  else if d.month > 1 then ⟨d.year, d.month - 1, daysInMonth d.year (d.month - 1)⟩
  else ⟨d.year - 1, 12, 31⟩

def addDaysNat : CalDate → Nat → CalDate
  | d, 0 => d
  | d, n + 1 => addDaysNat (nextDay d) n

def subDaysNat : CalDate → Nat → CalDate
  | d, 0 => d
  | d, n + 1 => subDaysNat (prevDay d) n

theorem nextDay_valid (d : CalDate) (hv : d.valid) : (nextDay d).valid := by
  obtain ⟨hm1, hm12, hd1, hdm⟩ := hv
  unfold nextDay CalDate.valid
  by_cases h1 : d.day < daysInMonth d.year d.month
  · rw [ite_eq_left h1]; dsimp only; omega
  · rw [ite_eq_right h1]
    by_cases h2 : d.month < 12
    · rw [ite_eq_left h2]; dsimp only
      have := daysInMonth_pos d.year (d.month + 1)
      omega
    · rw [ite_eq_right h2]; dsimp only
      have := daysInMonth_pos (d.year + 1) 1
      omega

theorem prevDay_valid (d : CalDate) (hv : d.valid) : (prevDay d).valid := by
  obtain ⟨hm1, hm12, hd1, hdm⟩ := hv
  unfold prevDay CalDate.valid
  by_cases h1 : d.day > 1
  · rw [ite_eq_left h1]; dsimp only; omega
  · rw [ite_eq_right h1]
    by_cases h2 : d.month > 1
    · rw [ite_eq_left h2]; dsimp only
      have := daysInMonth_pos d.year (d.month - 1)
      omega
    · rw [ite_eq_right h2]; dsimp only
      have : daysInMonth (d.year - 1) 12 = 31 := rfl
      omega

theorem prevDay_nextDay (d : CalDate) (hv : d.valid) : prevDay (nextDay d) = d := by
  obtain ⟨hm1, hm12, hd1, hdm⟩ := hv
  cases d with
  | mk y m day =>
    dsimp only at hm1 hm12 hd1 hdm
    unfold nextDay
    by_cases h1 : day < daysInMonth y m
    · rw [ite_eq_left h1]; unfold prevDay; simp [show day + 1 > 1 by omega]
    · rw [ite_eq_right h1]
      have hday : day = daysInMonth y m := by omega
      by_cases h2 : m < 12
      · rw [ite_eq_left h2]; unfold prevDay
        simp [show ¬(1 > 1) by omega, show m + 1 > 1 by omega, hday]
      · rw [ite_eq_right h2]
        have hm : m = 12 := by omega
        subst hm
        have h31 : daysInMonth y 12 = 31 := rfl
        unfold prevDay
        simp [show ¬(1 > 1) by omega, hday, h31]

theorem nextDay_prevDay (d : CalDate) (hv : d.valid) : nextDay (prevDay d) = d := by
  obtain ⟨hm1, hm12, hd1, hdm⟩ := hv
  cases d with
  | mk y m day =>
    dsimp only at hm1 hm12 hd1 hdm
    unfold prevDay
    by_cases h1 : day > 1
    · rw [ite_eq_left h1]; unfold nextDay
      simp only [show day - 1 < daysInMonth y m by omega, ↓reduceIte]
      congr 1; omega
    · rw [ite_eq_right h1]
      have hday : day = 1 := by omega
      subst hday
      by_cases h2 : m > 1
      · rw [ite_eq_left h2]; unfold nextDay
        simp only [Nat.lt_irrefl, ↓reduceIte, show m - 1 < 12 by omega]
        congr 1; omega
      · rw [ite_eq_right h2]
        have hm : m = 1 := by omega
        subst hm
        have h31 : daysInMonth (y - 1) 12 = 31 := rfl
        unfold nextDay
        simp [h31]

/-- **Fixed-day cadences round-trip exactly.** -/
theorem subDaysNat_addDaysNat (d : CalDate) (hv : d.valid) (n : Nat) :
    subDaysNat (addDaysNat d n) n = d := by
  induction n generalizing d with
  | zero => rfl
  | succ k ih =>
    have h1 : subDaysNat (addDaysNat (nextDay d) k) k = nextDay d := ih (nextDay d) (nextDay_valid d hv)
    have hsub : ∀ x m, subDaysNat x (m + 1) = prevDay (subDaysNat x m) := by
      intro x m
      induction m generalizing x with
      | zero => rfl
      | succ j ihj => exact ihj (prevDay x)
    simp only [addDaysNat, hsub, h1, prevDay_nextDay d hv]

theorem calLt_nextDay_iff (a b : CalDate) (ha : a.valid) (hb : b.valid) :
    calLe (nextDay b) a = true ↔ calLt b a = true := by
  obtain ⟨am1, am12, ad1, adm⟩ := ha
  obtain ⟨bm1, bm12, bd1, bdm⟩ := hb
  cases a with | mk ay am ad =>
  cases b with | mk by_ bm bd =>
  dsimp only at am1 am12 ad1 adm bm1 bm12 bd1 bdm
  unfold nextDay
  by_cases h1 : bd < daysInMonth by_ bm
  · rw [ite_eq_left h1]
    simp only [calLe, calLt, beq_iff_eq, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq]
    constructor
    · intro h
      rcases h with heq | hlt
      · cases heq; right; exact ⟨rfl, Or.inr ⟨rfl, by omega⟩⟩
      · rcases hlt with hy | ⟨rfl, hm | ⟨rfl, hd⟩⟩
        · exact Or.inl hy
        · exact Or.inr ⟨rfl, Or.inl hm⟩
        · exact Or.inr ⟨rfl, Or.inr ⟨rfl, by omega⟩⟩
    · intro h
      rcases h with hy | ⟨rfl, hm | ⟨rfl, hd⟩⟩
      · exact Or.inr (Or.inl hy)
      · exact Or.inr (Or.inr ⟨rfl, Or.inl hm⟩)
      · by_cases heq : ad = bd + 1
        · subst heq; exact Or.inl rfl
        · exact Or.inr (Or.inr ⟨rfl, Or.inr ⟨rfl, by omega⟩⟩)
  · rw [ite_eq_right h1]
    by_cases h2 : bm < 12
    · rw [ite_eq_left h2]
      simp only [calLe, calLt, beq_iff_eq, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq]
      constructor
      · intro h
        rcases h with heq | hlt
        · cases heq; right; exact ⟨rfl, Or.inl (by omega)⟩
        · rcases hlt with hy | ⟨rfl, hm | ⟨rfl, hd⟩⟩
          · exact Or.inl hy
          · exact Or.inr ⟨rfl, Or.inl (by omega)⟩
          · exact Or.inr ⟨rfl, Or.inl (by omega)⟩
      · intro h
        rcases h with hy | ⟨rfl, hm | ⟨rfl, hd⟩⟩
        · exact Or.inr (Or.inl hy)
        · by_cases hmeq : am = bm + 1
          · subst hmeq
            by_cases hd1 : ad = 1
            · subst hd1; exact Or.inl rfl
            · exact Or.inr (Or.inr ⟨rfl, Or.inr ⟨rfl, by omega⟩⟩)
          · exact Or.inr (Or.inr ⟨rfl, Or.inl (by omega)⟩)
        · omega
    · rw [ite_eq_right h2]
      have hbm : bm = 12 := by omega
      subst hbm
      simp only [calLe, calLt, beq_iff_eq, Bool.or_eq_true, Bool.and_eq_true, decide_eq_true_eq]
      constructor
      · intro h
        rcases h with heq | hlt
        · cases heq; exact Or.inl (by omega)
        · rcases hlt with hy | ⟨rfl, _⟩
          · exact Or.inl (by omega)
          · exact Or.inl (by omega)
      · intro h
        rcases h with hy | ⟨rfl, hm | ⟨rfl, hd⟩⟩
        · by_cases hyeq : ay = by_ + 1
          · subst hyeq
            by_cases hm1 : am = 1
            · subst hm1
              by_cases hd1 : ad = 1
              · subst hd1; exact Or.inl rfl
              · exact Or.inr (Or.inr ⟨rfl, Or.inr ⟨rfl, by omega⟩⟩)
            · exact Or.inr (Or.inr ⟨rfl, Or.inl (by omega)⟩)
          · exact Or.inr (Or.inl (by omega))
        · omega
        · omega

/-- Calendar-month arithmetic matching `monthDate` in `internal/domain/recurring_advance.go`. -/
def monthDate (start : CalDate) (deltaMonths : Int) (anchorDay : Nat) : CalDate :=
  let total : Int := start.year * 12 + ((start.month - 1 : Nat) : Int) + deltaMonths
  let y := total / 12 -- Euclidean floor division in Lean (`Int.ediv`)!
  let m := (total % 12).toNat + 1
  let d := min anchorDay (daysInMonth y m)
  ⟨y, m, d⟩

/-- All 9 cadences of `domain.RecurringCadence`. -/
inductive Cadence where
  | daily | weekly | biweekly | fourWeeks | semimonthly
  | monthly | quarterly | twiceAYear | yearly
  deriving DecidableEq, Repr

def Cadence.months : Cadence → Nat
  | .monthly => 1
  | .quarterly => 3
  | .twiceAYear => 6
  | .yearly => 12
  | _ => 0

def Cadence.days : Cadence → Nat
  | .daily => 1
  | .weekly => 7
  | .biweekly => 14
  | .fourWeeks => 28
  | _ => 0

/-- Mirrors `domain.RecurringCadence.Next`. -/
def cadenceNext (c : Cadence) (start : CalDate) : CalDate :=
  if c.days > 0 then addDaysNat start c.days
  else if c.months > 0 then monthDate start (c.months : Int) start.day
  else if start.day < 15 then ⟨start.year, start.month, 15⟩
  else monthDate start 1 1

/-- Mirrors `domain.RecurringCadence.Prev`. -/
def cadencePrev (c : Cadence) (start : CalDate) : CalDate :=
  if c.days > 0 then subDaysNat start c.days
  else if c.months > 0 then monthDate start (-(c.months : Int)) start.day
  else if start.day ≥ 15 then ⟨start.year, start.month, 1⟩
  else monthDate start (-1) 15

/-- Mirrors `domain.Recurring` schedule fields. `days` are its `MonthDays`: `(0, 0)` is the empty
value, which stands for the 1st and the 15th. -/
structure Schedule where
  cadence : Cadence
  nextDue : CalDate
  dueDay : Nat
  days : Nat × Nat := (0, 0)
  deriving DecidableEq, Repr

/-- The two days that an item can come on twice a month (`domain.MonthDaysOf`). The first is at most
the 27th, so that both never fall on the 28th of a February. -/
def twoDays (p : Nat × Nat) : Prop := 1 ≤ p.1 ∧ p.1 < p.2 ∧ p.1 ≤ 27 ∧ p.2 ≤ 31

instance (p : Nat × Nat) : Decidable (twoDays p) := by unfold twoDays; infer_instance

/-- Mirrors `domain.MonthDaysAround`: the two days of an item of which only one is known. -/
def daysAround (day : Nat) : Nat × Nat :=
  if day = 1 then (1, 15)
  else if 30 ≤ day then (15, day)
  else if 15 < day then (day - 15, day)
  else if day = 15 then (1, 15)
  else (day, day + 15)

/-- They always are two days that an item can have, half a month apart, and one is the known one. -/
theorem daysAround_two (day : Nat) (h1 : 1 ≤ day) (h2 : day ≤ 31) :
    twoDays (daysAround day) ∧ ((daysAround day).1 = day ∨ (daysAround day).2 = day) ∧
    14 ≤ (daysAround day).2 - (daysAround day).1 ∧ (daysAround day).2 - (daysAround day).1 ≤ 16 := by
  unfold daysAround twoDays
  split
  · dsimp only; omega
  · split
    · dsimp only; omega
    · split
      · dsimp only; omega
      · split <;> dsimp only <;> omega

/-- Mirrors `domain.MonthDays.after`: the first of the two days after a date. -/
def twiceAfter (p : Nat × Nat) (d : CalDate) : CalDate :=
  if calLt d (monthDate d 0 p.1) then monthDate d 0 p.1
  else if calLt d (monthDate d 0 p.2) then monthDate d 0 p.2
  else monthDate d 1 p.1

/-- Mirrors `domain.MonthDays.before`: the last of the two days before a date. -/
def twiceBefore (p : Nat × Nat) (d : CalDate) : CalDate :=
  if calLt (monthDate d 0 p.2) d then monthDate d 0 p.2
  else if calLt (monthDate d 0 p.1) d then monthDate d 0 p.1
  else monthDate d (-1) p.2

/-- Whether an item comes twice a month on days of its own (`domain.Recurring.ownDays`). -/
def Schedule.own (r : Schedule) : Prop := r.cadence = .semimonthly ∧ twoDays r.days

instance (r : Schedule) : Decidable r.own := by unfold Schedule.own; infer_instance

/-- Mirrors `domain.Recurring.dayOfMonth`. -/
def Schedule.dayOfMonth (r : Schedule) : Nat :=
  let d := r.nextDue.day
  if r.dueDay > d && d == daysInMonth r.nextDue.year r.nextDue.month then min r.dueDay 31
  else d

def Schedule.step (r : Schedule) (to : CalDate) : CalDate :=
  if r.cadence.months = 0 then to
  else monthDate ⟨to.year, to.month, 1⟩ 0 r.dayOfMonth

/-- Mirrors `domain.Recurring.DueAfter`. -/
def Schedule.dueAfter (r : Schedule) (due : CalDate) : CalDate :=
  if r.own then twiceAfter r.days due else r.step (cadenceNext r.cadence due)

/-- Mirrors `domain.Recurring.DueBefore`. -/
def Schedule.dueBefore (r : Schedule) (due : CalDate) : CalDate :=
  if r.own then twiceBefore r.days due else r.step (cadencePrev r.cadence due)

/-- Mirrors `domain.Recurring.dayToKeep`. -/
def Schedule.dayToKeep (r : Schedule) : Nat :=
  let d := r.dayOfMonth
  if r.cadence.months > 0 && d > 28 then d else 0

/-- Mirrors `domain.Recurring.Advance`. -/
def Schedule.advance (r : Schedule) : Schedule :=
  { r with dueDay := r.dayToKeep, nextDue := r.dueAfter r.nextDue }

/-- **The 31st comes back after February**, in both leap and non-leap years! -/
theorem month_31_returns_after_feb (y : Int) :
    let r0 : Schedule := ⟨.monthly, ⟨y, 1, 31⟩, 0, (0, 0)⟩
    let r1 := r0.advance
    let r2 := r1.advance
    r1.dueDay = 31 ∧
    r1.nextDue = ⟨y, 2, if isLeap y then 29 else 28⟩ ∧
    r2.nextDue = ⟨y, 3, 31⟩ := by
  have hy1 : (y * 12 + 1) / 12 = y := by omega
  have hy2 : (y * 12 + 1 + 1) / 12 = y := by omega
  have hr2 : (y * 12 + 1 + 1) % 12 = 2 := by omega
  have hy2b : (y * 12 + 2) / 12 = y := by omega
  dsimp only
  cases hl : isLeap y with
  | true =>
    have hstep1 : ({ cadence := Cadence.monthly, nextDue := ⟨y, 1, 31⟩, dueDay := 0 } : Schedule).advance =
        ⟨.monthly, ⟨y, 2, 29⟩, 31, (0, 0)⟩ := by
      simp only [Schedule.advance, Schedule.dayToKeep, Schedule.dayOfMonth, Schedule.dueAfter,
        Schedule.own, Schedule.step, cadenceNext, Cadence.days, Cadence.months, monthDate, daysInMonth]
      simp [hy1, hl]
    have hstep2 : ({ cadence := Cadence.monthly, nextDue := ⟨y, 2, 29⟩, dueDay := 31 } : Schedule).advance =
        ⟨.monthly, ⟨y, 3, 31⟩, 31, (0, 0)⟩ := by
      simp only [Schedule.advance, Schedule.dayToKeep, Schedule.dayOfMonth, Schedule.dueAfter,
        Schedule.own, Schedule.step, cadenceNext, Cadence.days, Cadence.months, monthDate, daysInMonth]
      simp [hl, hy2, hr2, hy2b]
    rw [hstep1, hstep2]
    exact ⟨rfl, rfl, rfl⟩
  | false =>
    have hstep1 : ({ cadence := Cadence.monthly, nextDue := ⟨y, 1, 31⟩, dueDay := 0 } : Schedule).advance =
        ⟨.monthly, ⟨y, 2, 28⟩, 31, (0, 0)⟩ := by
      simp only [Schedule.advance, Schedule.dayToKeep, Schedule.dayOfMonth, Schedule.dueAfter,
        Schedule.own, Schedule.step, cadenceNext, Cadence.days, Cadence.months, monthDate, daysInMonth]
      simp [hy1, hl]
    have hstep2 : ({ cadence := Cadence.monthly, nextDue := ⟨y, 2, 28⟩, dueDay := 31 } : Schedule).advance =
        ⟨.monthly, ⟨y, 3, 31⟩, 31, (0, 0)⟩ := by
      simp only [Schedule.advance, Schedule.dayToKeep, Schedule.dayOfMonth, Schedule.dueAfter,
        Schedule.own, Schedule.step, cadenceNext, Cadence.days, Cadence.months, monthDate, daysInMonth]
      simp [hl, hy2, hr2, hy2b]
    rw [hstep1, hstep2]
    exact ⟨rfl, rfl, rfl⟩

/-- **Canonical twice-a-month dates (1st and 15th) invert cleanly in both directions.** -/
theorem semimonthly_grid_inv (y : Int) (m : Nat) (hm1 : 1 ≤ m) (hm12 : m ≤ 12) :
    cadencePrev .semimonthly (cadenceNext .semimonthly ⟨y, m, 1⟩) = ⟨y, m, 1⟩ ∧
    cadenceNext .semimonthly (cadencePrev .semimonthly ⟨y, m, 1⟩) = ⟨y, m, 1⟩ ∧
    cadencePrev .semimonthly (cadenceNext .semimonthly ⟨y, m, 15⟩) = ⟨y, m, 15⟩ ∧
    cadenceNext .semimonthly (cadencePrev .semimonthly ⟨y, m, 15⟩) = ⟨y, m, 15⟩ := by
  have hd_pos : ∀ (yr : Int) (mo : Nat), 15 ≤ daysInMonth yr mo := fun yr mo =>
    Nat.le_trans (by decide : 15 ≤ 28) (daysInMonth_pos yr mo).1
  refine ⟨?_, ?_, ?_, ?_⟩
  · simp [cadenceNext, cadencePrev, Cadence.days, Cadence.months]
  · unfold cadencePrev cadenceNext
    simp only [Cadence.days, Cadence.months, show ¬(0 > 0) by omega, ↓reduceIte,
      show ¬(1 ≥ 15) by omega, monthDate]
    have hmin : min 15 (daysInMonth ((y * 12 + ((m - 1 : Nat) : Int) + -1) / 12)
        (((y * 12 + ((m - 1 : Nat) : Int) + -1) % 12).toNat + 1)) = 15 :=
      Nat.min_eq_left (hd_pos _ _)
    rw [hmin]
    simp only [show ¬(15 < 15) by omega, ↓reduceIte]
    have hback : ((y * 12 + ((m - 1 : Nat) : Int) + -1) / 12) * 12 +
        (((y * 12 + ((m - 1 : Nat) : Int) + -1) % 12).toNat + 1 - 1 : Nat) + 1 =
        y * 12 + (m - 1 : Nat) := by omega
    rw [hback]
    have hy : (y * 12 + ((m - 1 : Nat) : Int)) / 12 = y := by omega
    have hm : ((y * 12 + ((m - 1 : Nat) : Int)) % 12).toNat + 1 = m := by omega
    have hmin1 : min 1 (daysInMonth y m) = 1 := Nat.min_eq_left (by have := (daysInMonth_pos y m).1; omega)
    rw [hy, hm, hmin1]
  · unfold cadenceNext cadencePrev
    simp only [Cadence.days, Cadence.months, show ¬(0 > 0) by omega, ↓reduceIte,
      show ¬(15 < 15) by omega, monthDate]
    have hmin1 : min 1 (daysInMonth ((y * 12 + ((m - 1 : Nat) : Int) + 1) / 12)
        (((y * 12 + ((m - 1 : Nat) : Int) + 1) % 12).toNat + 1)) = 1 :=
      Nat.min_eq_left (Nat.le_trans (by decide : 1 ≤ 15) (hd_pos _ _))
    rw [hmin1]
    simp only [show ¬(1 ≥ 15) by omega, ↓reduceIte]
    have hback : ((y * 12 + ((m - 1 : Nat) : Int) + 1) / 12) * 12 +
        (((y * 12 + ((m - 1 : Nat) : Int) + 1) % 12).toNat + 1 - 1 : Nat) + -1 =
        y * 12 + (m - 1 : Nat) := by omega
    rw [hback]
    have hy : (y * 12 + ((m - 1 : Nat) : Int)) / 12 = y := by omega
    have hm : ((y * 12 + ((m - 1 : Nat) : Int)) % 12).toNat + 1 = m := by omega
    have hmin15 : min 15 (daysInMonth y m) = 15 := Nat.min_eq_left (hd_pos y m)
    rw [hy, hm, hmin15]
  · simp [cadenceNext, cadencePrev, Cadence.days, Cadence.months]

/-- Walk backward from `cur` for `fuel` steps (stopping early once `< from`), collecting
dates in `[from, until]`. Mirrors the backward loop of `domain.Recurring.DueDates`. -/
def walkBack (r : Schedule) (fromDate untilDate : CalDate) : Nat → CalDate → List CalDate → List CalDate
  | 0, _, acc => acc
  | n + 1, cur, acc =>
    if calLt cur fromDate then acc
    else
      let acc' := if calLe cur untilDate then cur :: acc else acc
      walkBack r fromDate untilDate n (r.dueBefore cur) acc'

/-- Walk forward from `cur` for `fuel` steps (stopping early once `> until`), collecting
dates in `[from, until]`. Mirrors the forward loop of `domain.Recurring.DueDates`. -/
def walkFwd (r : Schedule) (fromDate untilDate : CalDate) : Nat → CalDate → List CalDate
  | 0, _ => []
  | n + 1, cur =>
    if calLt untilDate cur then []
    else
      let rest := walkFwd r fromDate untilDate n (r.dueAfter cur)
      if calLe fromDate cur then cur :: rest else rest

/-- Maximum steps walked in each direction by `domain.Recurring.DueDates` (`maxDueDates = 2000`). -/
def maxDueDates : Nat := 2000

/-- A schedule is valid when its `nextDue` is a valid Gregorian calendar date.
(`dueDay` may be any `Nat`: `dayOfMonth` clamps it into `[1, 31]`, matching Go.) -/
def Schedule.valid (r : Schedule) : Prop :=
  r.nextDue.valid

/-- Mirrors `domain.Recurring.DueDates(from, until)` with step bound `fuel`. -/
def dueDates (r : Schedule) (fuel : Nat) (fromDate untilDate : CalDate) : List CalDate :=
  walkBack r fromDate untilDate fuel (r.dueBefore r.nextDue) [] ++
  walkFwd r fromDate untilDate fuel r.nextDue

/-- Unfiltered backward chain of length `fuel`, oldest first. -/
def backChain (r : Schedule) : Nat → CalDate → List CalDate → List CalDate
  | 0, _, acc => acc
  | n + 1, cur, acc => backChain r n (r.dueBefore cur) (cur :: acc)

/-- Unfiltered forward chain of length `fuel`, oldest first. -/
def fwdChain (r : Schedule) : Nat → CalDate → List CalDate
  | 0, _ => []
  | n + 1, cur => cur :: fwdChain r n (r.dueAfter cur)

def inRange (lo hi d : CalDate) : Bool := calLe lo d && calLe d hi

/-- Strictly increasing predicate on a list of dates. -/
def strictlySorted : List CalDate → Prop
  | [] => True
  | [_] => True
  | a :: b :: rest => calLt a b = true ∧ strictlySorted (b :: rest)

private theorem calLt_trans {a b c : CalDate} (h1 : calLt a b = true) (h2 : calLt b c = true) :
    calLt a c = true := by
  cases a; cases b; cases c
  simp only [calLt, Bool.or_eq_true, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq] at h1 h2 ⊢
  omega

private theorem calLe_trans {a b c : CalDate} (h1 : calLe a b = true) (h2 : calLe b c = true) :
    calLe a c = true := by
  simp only [calLe, Bool.or_eq_true, beq_iff_eq] at h1 h2 ⊢
  rcases h1 with rfl | h1' <;> rcases h2 with rfl | h2'
  · exact Or.inl rfl
  · exact Or.inr h2'
  · exact Or.inr h1'
  · exact Or.inr (calLt_trans h1' h2')

private theorem calLt_asymm {a b : CalDate} (h1 : calLt a b = true) (h2 : calLt b a = true) : False := by
  have h := calLt_trans h1 h2
  simp [calLt] at h

private theorem calLe_total (a b : CalDate) : calLe a b = true ∨ calLt b a = true := by
  simp only [calLe, calLt, Bool.or_eq_true, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq]
  cases a with | mk ay am ad =>
  cases b with | mk by_ bm bd =>
  by_cases hy : ay < by_
  · exact Or.inl (Or.inr (Or.inl hy))
  · by_cases hy2 : by_ < ay
    · exact Or.inr (Or.inl hy2)
    · have hye : ay = by_ := by omega
      subst hye
      by_cases hm : am < bm
      · exact Or.inl (Or.inr (Or.inr ⟨rfl, Or.inl hm⟩))
      · by_cases hm2 : bm < am
        · exact Or.inr (Or.inr ⟨rfl, Or.inl hm2⟩)
        · have hme : am = bm := by omega
          subst hme
          by_cases hd : ad < bd
          · exact Or.inl (Or.inr (Or.inr ⟨rfl, Or.inr ⟨rfl, hd⟩⟩))
          · by_cases hd2 : bd < ad
            · exact Or.inr (Or.inr ⟨rfl, Or.inr ⟨rfl, hd2⟩⟩)
            · have hde : ad = bd := by omega
              subst hde
              exact Or.inl (Or.inl rfl)

private theorem calLe_iff_not_lt (a b : CalDate) : calLe a b = true ↔ calLt b a = false := by
  constructor
  · intro h
    cases hlt : calLt b a
    · rfl
    · simp only [calLe, Bool.or_eq_true, beq_iff_eq] at h
      rcases h with rfl | h'
      · simp [calLt] at hlt
      · exact absurd hlt (fun h2 => calLt_asymm h' h2)
  · intro h
    rcases calLe_total a b with h1 | h2
    · exact h1
    · rw [h] at h2; cases h2

private theorem sorted_filter_split (xs : List CalDate) (fromDate mid untilDate : CalDate)
    (hvalid : ∀ d ∈ xs, d.valid) (hmidV : mid.valid)
    (h1 : calLe fromDate mid = true) (h2 : calLe (nextDay mid) untilDate = true)
    (hsorted : strictlySorted xs) :
    xs.filter (inRange fromDate mid) ++ xs.filter (inRange (nextDay mid) untilDate) =
      xs.filter (inRange fromDate untilDate) := by
  induction xs with
  | nil => simp
  | cons x rest ih =>
    have hxV : x.valid := hvalid x (by simp)
    have hrestV : ∀ d ∈ rest, d.valid := fun d hd => hvalid d (by simp [hd])
    have hrestS : strictlySorted rest := by
      cases rest with
      | nil => trivial
      | cons _ _ => exact hsorted.2
    have hrec := ih hrestV hrestS
    have hmid_le_until : calLe mid untilDate = true := by
      have hlt_nm : calLt mid (nextDay mid) = true := by
        rw [← calLt_nextDay_iff (nextDay mid) mid (nextDay_valid mid hmidV) hmidV]
        simp [calLe]
      have hle_nm : calLe mid (nextDay mid) = true := by simp [calLe, hlt_nm]
      exact calLe_trans hle_nm h2
    -- Case split on whether `x ≤ mid` or `mid < x` (i.e. `nextDay mid ≤ x`).
    rcases calLe_total x mid with hxle | hxgt
    · -- `x ≤ mid`: so `x` cannot be in `[nextDay mid, until]`.
      have hnot2 : inRange (nextDay mid) untilDate x = false := by
        unfold inRange
        have hlt : calLt mid x = false := (calLe_iff_not_lt x mid).mp hxle
        have hle_f : calLe (nextDay mid) x = false := by
          cases hc : calLe (nextDay mid) x
          · rfl
          · have := (calLt_nextDay_iff x mid hxV hmidV).mp hc
            rw [hlt] at this; cases this
        simp [hle_f]
      have hsame : inRange fromDate mid x = inRange fromDate untilDate x := by
        unfold inRange
        have hx_until : calLe x untilDate = true := calLe_trans hxle hmid_le_until
        simp [hxle, hx_until]
      simp only [List.filter_cons, hnot2, Bool.false_eq_true, ↓reduceIte, hsame]
      cases hkeep : inRange fromDate untilDate x
      · simp [hrec]
      · simp [List.cons_append, hrec]
    · -- `mid < x`, so `nextDay mid ≤ x` and EVERY element `y ∈ rest` also has `mid < y`!
      have hx_nm : calLe (nextDay mid) x = true := (calLt_nextDay_iff x mid hxV hmidV).mpr hxgt
      have hnot1 : inRange fromDate mid x = false := by
        unfold inRange
        have hle_f : calLe x mid = false := by
          cases hc : calLe x mid
          · rfl
          · have := (calLe_iff_not_lt x mid).mp hc; rw [hxgt] at this; cases this
        simp [hle_f]
      have hrest_empty : rest.filter (inRange fromDate mid) = [] := by
        have hgt_all : ∀ y ∈ rest, calLt mid y = true := by
          have helper : ∀ (hd : CalDate) (tl : List CalDate),
              calLt mid hd = true → strictlySorted (hd :: tl) →
              ∀ z ∈ tl, calLt mid z = true := by
            intro hd tl
            induction tl generalizing hd with
            | nil => intro _ _ z hz; cases hz
            | cons y ys ihy =>
              intro hmhd hs z hz
              have hmy : calLt mid y = true := calLt_trans hmhd hs.1
              rcases List.mem_cons.mp hz with rfl | hz'
              · exact hmy
              · exact ihy y hmy hs.2 z hz'
          exact helper x rest hxgt hsorted
        have filter_nil : ∀ (tl : List CalDate),
            (∀ z ∈ tl, calLt mid z = true) → tl.filter (inRange fromDate mid) = [] := by
          intro tl
          induction tl with
          | nil => intro _; rfl
          | cons y ys ihy =>
            intro hall
            have hmy := hall y (by simp)
            have hnf : inRange fromDate mid y = false := by
              unfold inRange
              have hle_f : calLe y mid = false := by
                cases hc : calLe y mid
                · rfl
                · have := (calLe_iff_not_lt y mid).mp hc; rw [hmy] at this; cases this
              simp [hle_f]
            simp only [List.filter_cons, hnf, Bool.false_eq_true, ↓reduceIte]
            exact ihy (fun z hz => hall z (by simp [hz]))
        exact filter_nil rest hgt_all
      have hx_from : calLe fromDate x = true := by
        have hle_mx : calLe mid x = true := by simp [calLe, hxgt]
        exact calLe_trans h1 hle_mx
      have hsame : inRange (nextDay mid) untilDate x = inRange fromDate untilDate x := by
        unfold inRange
        simp [hx_nm, hx_from]
      simp only [List.filter_cons, hnot1, Bool.false_eq_true, ↓reduceIte, hrest_empty,
        List.nil_append, hsame]
      cases hkeep : inRange fromDate untilDate x
      · simp [hrest_empty] at hrec; exact hrec
      · simp [hrest_empty] at hrec; simp [hrec]

private theorem calLt_nextDay (d : CalDate) (hv : d.valid) : calLt d (nextDay d) = true := by
  rw [← calLt_nextDay_iff (nextDay d) d (nextDay_valid d hv) hv]
  simp [calLe]

private theorem calLt_prevDay (d : CalDate) (hv : d.valid) : calLt (prevDay d) d = true := by
  have h := calLt_nextDay (prevDay d) (prevDay_valid d hv)
  rwa [nextDay_prevDay d hv] at h

private theorem addDaysNat_valid (d : CalDate) (hv : d.valid) (n : Nat) : (addDaysNat d n).valid := by
  induction n generalizing d with
  | zero => exact hv
  | succ k ih => exact ih (nextDay d) (nextDay_valid d hv)

private theorem addDaysNat_gt (d : CalDate) (hv : d.valid) (n : Nat) (hn : 0 < n) :
    calLt d (addDaysNat d n) = true := by
  induction n generalizing d with
  | zero => omega
  | succ k ih =>
    cases k with
    | zero => exact calLt_nextDay d hv
    | succ m =>
      exact calLt_trans (calLt_nextDay d hv) (ih (nextDay d) (nextDay_valid d hv) (by omega))

private theorem subDaysNat_valid (d : CalDate) (hv : d.valid) (n : Nat) : (subDaysNat d n).valid := by
  induction n generalizing d with
  | zero => exact hv
  | succ k ih => exact ih (prevDay d) (prevDay_valid d hv)

private theorem subDaysNat_lt (d : CalDate) (hv : d.valid) (n : Nat) (hn : 0 < n) :
    calLt (subDaysNat d n) d = true := by
  induction n generalizing d with
  | zero => omega
  | succ k ih =>
    cases k with
    | zero => exact calLt_prevDay d hv
    | succ m =>
      exact calLt_trans (ih (prevDay d) (prevDay_valid d hv) (by omega)) (calLt_prevDay d hv)

private theorem dayOfMonth_bounds (r : Schedule) (hr : r.valid) :
    1 ≤ r.dayOfMonth ∧ r.dayOfMonth ≤ 31 := by
  obtain ⟨_, _, hd1, hdm⟩ := hr
  have hdim := (daysInMonth_pos r.nextDue.year r.nextDue.month).2
  unfold Schedule.dayOfMonth
  by_cases h : (r.dueDay > r.nextDue.day && r.nextDue.day == daysInMonth r.nextDue.year r.nextDue.month) = true
  · rw [ite_eq_left h]
    simp only [Bool.and_eq_true, decide_eq_true_eq, beq_iff_eq] at h
    omega
  · rw [ite_eq_right h]
    omega

private theorem monthDate_valid (start : CalDate) (delta : Int) (anchor : Nat) (ha : 1 ≤ anchor) :
    (monthDate start delta anchor).valid := by
  unfold monthDate CalDate.valid
  dsimp only
  have hdim := daysInMonth_pos
    ((start.year * 12 + ((start.month - 1 : Nat) : Int) + delta) / 12)
    (((start.year * 12 + ((start.month - 1 : Nat) : Int) + delta) % 12).toNat + 1)
  refine ⟨by omega, by omega, by omega, by omega⟩

private theorem monthDate_monthIndex (start : CalDate) (delta : Int) (anchor : Nat) :
    (monthDate start delta anchor).year * 12 + (((monthDate start delta anchor).month - 1 : Nat) : Int) =
      start.year * 12 + ((start.month - 1 : Nat) : Int) + delta := by
  unfold monthDate
  dsimp only
  omega

private theorem calLt_of_monthIndex_lt (a b : CalDate)
    (ha : 1 ≤ a.month ∧ a.month ≤ 12) (hb : 1 ≤ b.month ∧ b.month ≤ 12)
    (hlt : a.year * 12 + ((a.month - 1 : Nat) : Int) < b.year * 12 + ((b.month - 1 : Nat) : Int)) :
    calLt a b = true := by
  unfold calLt
  simp only [Bool.or_eq_true, Bool.and_eq_true, beq_iff_eq, decide_eq_true_eq]
  by_cases hy : a.year < b.year
  · exact Or.inl hy
  · right
    exact ⟨by omega, Or.inl (by omega)⟩

private theorem monthDate_gt (start : CalDate) (delta : Int) (anchor : Nat)
    (hs : start.valid) (hd : 0 < delta) (ha : 1 ≤ anchor) :
    calLt start (monthDate start delta anchor) = true := by
  have hv := monthDate_valid start delta anchor ha
  have hidx := monthDate_monthIndex start delta anchor
  exact calLt_of_monthIndex_lt start (monthDate start delta anchor)
    ⟨hs.1, hs.2.1⟩ ⟨hv.1, hv.2.1⟩ (by omega)

private theorem monthDate_lt (start : CalDate) (delta : Int) (anchor : Nat)
    (hs : start.valid) (hd : delta < 0) (ha : 1 ≤ anchor) :
    calLt (monthDate start delta anchor) start = true := by
  have hv := monthDate_valid start delta anchor ha
  have hidx := monthDate_monthIndex start delta anchor
  exact calLt_of_monthIndex_lt (monthDate start delta anchor) start
    ⟨hv.1, hv.2.1⟩ ⟨hs.1, hs.2.1⟩ (by omega)

private theorem cadence_days_months_disjoint (c : Cadence) :
    (c.days > 0 → c.months = 0) ∧ (c.months > 0 → c.days = 0) := by
  cases c <;> simp [Cadence.days, Cadence.months]

private theorem twiceAfter_valid (p : Nat × Nat) (d : CalDate) (hp : twoDays p) : (twiceAfter p d).valid := by
  obtain ⟨h1, h2, _, _⟩ := hp
  unfold twiceAfter
  split
  · exact monthDate_valid _ _ _ h1
  · split
    · exact monthDate_valid _ _ _ (by omega)
    · exact monthDate_valid _ _ _ h1

private theorem twiceBefore_valid (p : Nat × Nat) (d : CalDate) (hp : twoDays p) : (twiceBefore p d).valid := by
  obtain ⟨h1, h2, _, _⟩ := hp
  unfold twiceBefore
  split
  · exact monthDate_valid _ _ _ (by omega)
  · split
    · exact monthDate_valid _ _ _ h1
    · exact monthDate_valid _ _ _ (by omega)

private theorem twiceAfter_gt (p : Nat × Nat) (d : CalDate) (hd : d.valid) (hp : twoDays p) :
    calLt d (twiceAfter p d) = true := by
  unfold twiceAfter
  split
  · assumption
  · split
    · assumption
    · exact monthDate_gt d 1 p.1 hd (by omega) hp.1

private theorem twiceBefore_lt (p : Nat × Nat) (d : CalDate) (hd : d.valid) (hp : twoDays p) :
    calLt (twiceBefore p d) d = true := by
  have h2 : 1 ≤ p.2 := by have := hp.1; have := hp.2.1; omega
  unfold twiceBefore
  split
  · assumption
  · split
    · assumption
    · exact monthDate_lt d (-1) p.2 hd (by omega) h2

/-- A day of the same month as `d`. -/
private theorem monthDate_zero (d : CalDate) (hd : d.valid) (a : Nat) :
    monthDate d 0 a = ⟨d.year, d.month, min a (daysInMonth d.year d.month)⟩ := by
  obtain ⟨hm1, hm2, _, _⟩ := hd
  unfold monthDate
  have hy : (d.year * 12 + ((d.month - 1 : Nat) : Int) + 0) / 12 = d.year := by omega
  have hm : ((d.year * 12 + ((d.month - 1 : Nat) : Int) + 0) % 12).toNat + 1 = d.month := by omega
  dsimp only
  rw [hy, hm]

/-- One month on and back again is the same month. -/
private theorem monthDate_back (d : CalDate) (hd : d.valid) (k : Int) (a b : Nat) :
    monthDate (monthDate d k a) (-k) b = ⟨d.year, d.month, min b (daysInMonth d.year d.month)⟩ := by
  obtain ⟨hm1, hm2, _, _⟩ := hd
  have hidx := monthDate_monthIndex d k a
  unfold monthDate at hidx ⊢
  dsimp only at hidx ⊢
  rw [hidx]
  have hy : (d.year * 12 + ((d.month - 1 : Nat) : Int) + k + -k) / 12 = d.year := by omega
  have hm : ((d.year * 12 + ((d.month - 1 : Nat) : Int) + k + -k) % 12).toNat + 1 = d.month := by omega
  rw [hy, hm]

/-- The two days of a month are two dates, whatever the month. -/
private theorem twoDays_apart (p : Nat × Nat) (hp : twoDays p) (y : Int) (m : Nat) :
    min p.1 (daysInMonth y m) = p.1 ∧ p.1 < min p.2 (daysInMonth y m) := by
  obtain ⟨_, h2, h3, _⟩ := hp
  have := daysInMonth_pos y m
  omega

private theorem monthDate_again (d : CalDate) (k : Int) (a : Nat) (ha : 1 ≤ a) :
    monthDate (monthDate d k a) 0 a = monthDate d k a := by
  rw [monthDate_zero _ (monthDate_valid d k a ha)]
  simp [monthDate]

private theorem calLt_same (y : Int) (m a b : Nat) : calLt ⟨y, m, a⟩ ⟨y, m, b⟩ = decide (a < b) := by
  simp [calLt]

/-- The steps from the first and from the second of the two days. -/
private theorem twice_steps (p : Nat × Nat) (hp : twoDays p) (d : CalDate) (hd : d.valid) :
    (monthDate d 0 p.1 = d → twiceAfter p d = monthDate d 0 p.2 ∧ twiceBefore p d = monthDate d (-1) p.2) ∧
    (monthDate d 0 p.2 = d → twiceAfter p d = monthDate d 1 p.1 ∧ twiceBefore p d = monthDate d 0 p.1) := by
  have ap := twoDays_apart p hp d.year d.month
  have h1 := monthDate_zero d hd p.1
  have h2 := monthDate_zero d hd p.2
  have lt12 : calLt (monthDate d 0 p.1) (monthDate d 0 p.2) = true := by
    rw [h1, h2, calLt_same]; simp only [decide_eq_true_eq]; omega
  have irr : calLt d d = false := by simp [calLt]
  have flip : ∀ a b, calLt a b = true → calLt b a = false := by
    intro a b h
    cases hb : calLt b a with
    | false => rfl
    | true => exact (calLt_asymm h hb).elim
  constructor
  · intro e
    rw [e] at lt12
    simp [twiceAfter, twiceBefore, e, irr, lt12, flip _ _ lt12]
  · intro e
    rw [e] at lt12
    simp [twiceAfter, twiceBefore, e, irr, lt12, flip _ _ lt12]

/-- **Two days of one's own invert cleanly in both directions**, for the 15th and the last day of the
month as well as for any other two: whoever steps on and back stands where they stood. -/
theorem twice_grid_inv (p : Nat × Nat) (hp : twoDays p) (d : CalDate) (hd : d.valid)
    (hgrid : monthDate d 0 p.1 = d ∨ monthDate d 0 p.2 = d) :
    twiceBefore p (twiceAfter p d) = d ∧ twiceAfter p (twiceBefore p d) = d := by
  have hp2 : 1 ≤ p.2 := by have := hp.1; have := hp.2.1; omega
  have here := twice_steps p hp d hd
  have back := fun (k : Int) (a b : Nat) => (monthDate_back d hd k a b).trans (monthDate_zero d hd b).symm
  have first := fun (k : Int) => (twice_steps p hp _ (monthDate_valid d k p.1 hp.1)).1 (monthDate_again d k p.1 hp.1)
  have second := fun (k : Int) => (twice_steps p hp _ (monthDate_valid d k p.2 hp2)).2 (monthDate_again d k p.2 hp2)
  rcases hgrid with hg | hg
  · rw [(here.1 hg).1, (here.1 hg).2, (second 0).2, (second (-1)).1]
    exact ⟨(back 0 p.2 p.1).trans hg, (back (-1) p.2 p.1).trans hg⟩
  · rw [(here.2 hg).1, (here.2 hg).2, (first 1).2, (first 0).1]
    exact ⟨(back 1 p.1 p.2).trans hg, (back 0 p.1 p.2).trans hg⟩

/-- Every step lands on one of the two days, also from a day that is neither. -/
theorem twice_on_grid (p : Nat × Nat) (hp : twoDays p) (d : CalDate) :
    (monthDate (twiceAfter p d) 0 p.1 = twiceAfter p d ∨ monthDate (twiceAfter p d) 0 p.2 = twiceAfter p d) ∧
    (monthDate (twiceBefore p d) 0 p.1 = twiceBefore p d ∨ monthDate (twiceBefore p d) 0 p.2 = twiceBefore p d) := by
  have hp2 : 1 ≤ p.2 := by have := hp.1; have := hp.2.1; omega
  have a1 := fun k => monthDate_again d k p.1 hp.1
  have a2 := fun k => monthDate_again d k p.2 hp2
  constructor
  · unfold twiceAfter
    split
    · exact Or.inl (a1 0)
    · split
      · exact Or.inr (a2 0)
      · exact Or.inl (a1 1)
  · unfold twiceBefore
    split
    · exact Or.inr (a2 0)
    · split
      · exact Or.inl (a1 0)
      · exact Or.inr (a2 (-1))

/-- **Going forward keeps dates valid**, for every cadence and every valid schedule and date. -/
theorem dueAfter_valid (r : Schedule) (d : CalDate) (hr : r.valid) (hd : d.valid) :
    (r.dueAfter d).valid := by
  unfold Schedule.dueAfter
  by_cases hown : r.own
  · rw [ite_eq_left hown]; exact twiceAfter_valid r.days d hown.2
  rw [ite_eq_right hown]
  unfold Schedule.step cadenceNext
  by_cases hdays : r.cadence.days > 0
  · have hm0 : r.cadence.months = 0 := (cadence_days_months_disjoint r.cadence).1 hdays
    simp only [hdays, hm0, ↓reduceIte]
    exact addDaysNat_valid d hd r.cadence.days
  · by_cases hmonths : r.cadence.months > 0
    · have hne : r.cadence.months ≠ 0 := by omega
      simp only [hdays, hmonths, hne, ↓reduceIte]
      exact monthDate_valid _ 0 r.dayOfMonth (dayOfMonth_bounds r hr).1
    · have hm0 : r.cadence.months = 0 := by omega
      simp only [hdays, hm0, Nat.not_lt_zero, ↓reduceIte]
      by_cases h15 : d.day < 15
      · simp only [h15, ↓reduceIte]
        have hdim := (daysInMonth_pos d.year d.month).1
        exact ⟨hd.1, hd.2.1, by dsimp only; decide, by dsimp only; omega⟩
      · simp only [h15, ↓reduceIte]
        exact monthDate_valid d 1 1 (by omega)

/-- **Going forward is strictly later**, for every cadence and every valid schedule and date. -/
theorem dueAfter_gt (r : Schedule) (d : CalDate) (hr : r.valid) (hd : d.valid) :
    calLt d (r.dueAfter d) = true := by
  unfold Schedule.dueAfter
  by_cases hown : r.own
  · rw [ite_eq_left hown]; exact twiceAfter_gt r.days d hd hown.2
  rw [ite_eq_right hown]
  unfold Schedule.step cadenceNext
  by_cases hdays : r.cadence.days > 0
  · have hm0 : r.cadence.months = 0 := (cadence_days_months_disjoint r.cadence).1 hdays
    simp only [hdays, hm0, ↓reduceIte]
    exact addDaysNat_gt d hd r.cadence.days hdays
  · by_cases hmonths : r.cadence.months > 0
    · have hne : r.cadence.months ≠ 0 := by omega
      simp only [hdays, hmonths, hne, ↓reduceIte]
      let to := monthDate d (r.cadence.months : Int) d.day
      let res := monthDate ⟨to.year, to.month, 1⟩ 0 r.dayOfMonth
      have hv : res.valid := monthDate_valid ⟨to.year, to.month, 1⟩ 0 r.dayOfMonth (dayOfMonth_bounds r hr).1
      have hidx1 := monthDate_monthIndex d (r.cadence.months : Int) d.day
      have hidx2 := monthDate_monthIndex ⟨to.year, to.month, 1⟩ 0 r.dayOfMonth
      exact calLt_of_monthIndex_lt d res ⟨hd.1, hd.2.1⟩ ⟨hv.1, hv.2.1⟩ (by dsimp only [res, to] at hidx1 hidx2 ⊢; omega)
    · have hm0 : r.cadence.months = 0 := by omega
      simp only [hdays, hm0, Nat.not_lt_zero, ↓reduceIte]
      by_cases h15 : d.day < 15
      · simp only [h15, ↓reduceIte, calLt]
        simp
      · simp only [h15, ↓reduceIte]
        exact monthDate_gt d 1 1 hd (by omega) (by omega)

/-- **Going back keeps dates valid**, for every cadence and every valid schedule and date. -/
theorem dueBefore_valid (r : Schedule) (d : CalDate) (hr : r.valid) (hd : d.valid) :
    (r.dueBefore d).valid := by
  unfold Schedule.dueBefore
  by_cases hown : r.own
  · rw [ite_eq_left hown]; exact twiceBefore_valid r.days d hown.2
  rw [ite_eq_right hown]
  unfold Schedule.step cadencePrev
  by_cases hdays : r.cadence.days > 0
  · have hm0 : r.cadence.months = 0 := (cadence_days_months_disjoint r.cadence).1 hdays
    simp only [hdays, hm0, ↓reduceIte]
    exact subDaysNat_valid d hd r.cadence.days
  · by_cases hmonths : r.cadence.months > 0
    · have hne : r.cadence.months ≠ 0 := by omega
      simp only [hdays, hmonths, hne, ↓reduceIte]
      exact monthDate_valid _ 0 r.dayOfMonth (dayOfMonth_bounds r hr).1
    · have hm0 : r.cadence.months = 0 := by omega
      simp only [hdays, hm0, Nat.not_lt_zero, ↓reduceIte]
      by_cases h15 : d.day ≥ 15
      · simp only [h15, ↓reduceIte]
        have hdim := (daysInMonth_pos d.year d.month).1
        exact ⟨hd.1, hd.2.1, by dsimp only; decide, by dsimp only; omega⟩
      · simp only [h15, ↓reduceIte]
        exact monthDate_valid d (-1) 15 (by omega)

/-- **Going back is strictly earlier**, for every cadence and every valid schedule and date. -/
theorem dueBefore_lt (r : Schedule) (d : CalDate) (hr : r.valid) (hd : d.valid) :
    calLt (r.dueBefore d) d = true := by
  unfold Schedule.dueBefore
  by_cases hown : r.own
  · rw [ite_eq_left hown]; exact twiceBefore_lt r.days d hd hown.2
  rw [ite_eq_right hown]
  unfold Schedule.step cadencePrev
  by_cases hdays : r.cadence.days > 0
  · have hm0 : r.cadence.months = 0 := (cadence_days_months_disjoint r.cadence).1 hdays
    simp only [hdays, hm0, ↓reduceIte]
    exact subDaysNat_lt d hd r.cadence.days hdays
  · by_cases hmonths : r.cadence.months > 0
    · have hne : r.cadence.months ≠ 0 := by omega
      simp only [hdays, hmonths, hne, ↓reduceIte]
      let to := monthDate d (-(r.cadence.months : Int)) d.day
      let res := monthDate ⟨to.year, to.month, 1⟩ 0 r.dayOfMonth
      have hv : res.valid := monthDate_valid ⟨to.year, to.month, 1⟩ 0 r.dayOfMonth (dayOfMonth_bounds r hr).1
      have hidx1 := monthDate_monthIndex d (-(r.cadence.months : Int)) d.day
      have hidx2 := monthDate_monthIndex ⟨to.year, to.month, 1⟩ 0 r.dayOfMonth
      exact calLt_of_monthIndex_lt res d ⟨hv.1, hv.2.1⟩ ⟨hd.1, hd.2.1⟩ (by dsimp only [res, to] at hidx1 hidx2 ⊢; omega)
    · have hm0 : r.cadence.months = 0 := by omega
      simp only [hdays, hm0, Nat.not_lt_zero, ↓reduceIte]
      by_cases h15 : d.day ≥ 15
      · simp only [h15, ↓reduceIte, calLt]
        simp [show 1 < d.day by omega]
      · simp only [h15, ↓reduceIte]
        exact monthDate_lt d (-1) 15 hd (by omega) (by omega)

private theorem backChain_append (r : Schedule) (n : Nat) :
    ∀ cur acc ys, backChain r n cur (acc ++ ys) = backChain r n cur acc ++ ys := by
  induction n with
  | zero => intro _ _ _; rfl
  | succ k ih =>
    intro cur acc ys
    exact ih (r.dueBefore cur) (cur :: acc) ys

private theorem backChain_valid (r : Schedule) (hr : r.valid) :
    ∀ n cur acc, cur.valid → (∀ d ∈ acc, d.valid) →
      ∀ d ∈ backChain r n cur acc, d.valid := by
  intro n
  induction n with
  | zero => intro _ _ _ hacc d hd; exact hacc d hd
  | succ k ih =>
    intro cur acc hcur hacc d hd
    apply ih (r.dueBefore cur) (cur :: acc) (dueBefore_valid r cur hr hcur) _ d hd
    intro x hx
    rcases List.mem_cons.mp hx with rfl | hx'
    · exact hcur
    · exact hacc x hx'

private theorem fwdChain_valid (r : Schedule) (hr : r.valid) :
    ∀ n cur, cur.valid → ∀ d ∈ fwdChain r n cur, d.valid := by
  intro n
  induction n with
  | zero => intro _ _ d hd; cases hd
  | succ k ih =>
    intro cur hcur d hd
    rcases List.mem_cons.mp hd with rfl | hd'
    · exact hcur
    · exact ih (r.dueAfter cur) (dueAfter_valid r cur hr hcur) d hd'

/-- **Every date in the full backward-and-forward chain of a valid schedule is valid.** -/
theorem dueChain_valid (r : Schedule) (fuel : Nat) (hr : r.valid) :
    ∀ d ∈ backChain r fuel (r.dueBefore r.nextDue) [] ++ fwdChain r fuel r.nextDue, d.valid := by
  intro d hd
  rcases List.mem_append.mp hd with hb | hf
  · exact backChain_valid r hr fuel (r.dueBefore r.nextDue) [] (dueBefore_valid r r.nextDue hr hr)
      (fun _ h => by cases h) d hb
  · exact fwdChain_valid r hr fuel r.nextDue hr d hf

private theorem fwdChain_sorted (r : Schedule) (hr : r.valid) :
    ∀ n cur, cur.valid → strictlySorted (fwdChain r n cur) := by
  intro n
  induction n with
  | zero => intro _ _; trivial
  | succ k ih =>
    intro cur hcur
    cases k with
    | zero => trivial
    | succ m =>
      exact ⟨dueAfter_gt r cur hr hcur, ih (r.dueAfter cur) (dueAfter_valid r cur hr hcur)⟩

private theorem backChain_sorted (r : Schedule) (hr : r.valid) :
    ∀ n cur acc, cur.valid → strictlySorted acc →
      (∀ x, acc.head? = some x → calLt cur x = true) →
      strictlySorted (backChain r n cur acc) := by
  intro n
  induction n with
  | zero => intro _ _ _ hacc _; exact hacc
  | succ k ih =>
    intro cur acc hcur hacc hhead
    apply ih (r.dueBefore cur) (cur :: acc) (dueBefore_valid r cur hr hcur)
    · cases acc with
      | nil => trivial
      | cons x xs => exact ⟨hhead x rfl, hacc⟩
    · intro x hx
      simp only [List.head?_cons, Option.some.injEq] at hx
      subst hx
      exact dueBefore_lt r cur hr hcur

/-- **The full backward-and-forward chain of any valid schedule is strictly sorted.** -/
theorem dueChain_strictlySorted (r : Schedule) (fuel : Nat) (hr : r.valid) :
    strictlySorted (backChain r fuel (r.dueBefore r.nextDue) [] ++ fwdChain r fuel r.nextDue) := by
  rw [← backChain_append r fuel (r.dueBefore r.nextDue) [] (fwdChain r fuel r.nextDue)]
  simp only [List.nil_append]
  apply backChain_sorted r hr fuel (r.dueBefore r.nextDue) (fwdChain r fuel r.nextDue)
    (dueBefore_valid r r.nextDue hr hr) (fwdChain_sorted r hr fuel r.nextDue hr)
  intro x hx
  cases fuel with
  | zero => simp [fwdChain] at hx
  | succ k =>
    simp only [fwdChain, List.head?_cons, Option.some.injEq] at hx
    subst hx
    exact dueBefore_lt r r.nextDue hr hr

private theorem walkBack_eq_filter (r : Schedule) (fromDate untilDate : CalDate) (hr : r.valid) :
    ∀ n cur acc, cur.valid →
      walkBack r fromDate untilDate n cur (acc.filter (inRange fromDate untilDate)) =
        (backChain r n cur acc).filter (inRange fromDate untilDate) := by
  intro n
  induction n with
  | zero => intro cur acc _; rfl
  | succ k ih =>
    intro cur acc hcur
    unfold walkBack backChain
    by_cases hlt : calLt cur fromDate = true
    · rw [ite_eq_left hlt]
      have hdrop : ∀ m c a, c.valid → calLt c fromDate = true →
          (backChain r m c a).filter (inRange fromDate untilDate) =
          a.filter (inRange fromDate untilDate) := by
        intro m
        induction m with
        | zero => intro _ _ _ _; rfl
        | succ j ihj =>
          intro c a hcV hc
          unfold backChain
          have hprevV : (r.dueBefore c).valid := dueBefore_valid r c hr hcV
          have hprev : calLt (r.dueBefore c) fromDate = true :=
            calLt_trans (dueBefore_lt r c hr hcV) hc
          rw [ihj (r.dueBefore c) (c :: a) hprevV hprev]
          have hnf : inRange fromDate untilDate c = false := by
            unfold inRange
            have hle_f : calLe fromDate c = false := by
              cases h : calLe fromDate c
              · rfl
              · have := (calLe_iff_not_lt fromDate c).mp h; rw [hc] at this; cases this
            simp [hle_f]
          simp [hnf]
      rw [hdrop k (r.dueBefore cur) (cur :: acc) (dueBefore_valid r cur hr hcur)
        (calLt_trans (dueBefore_lt r cur hr hcur) hlt)]
      have hnf : inRange fromDate untilDate cur = false := by
        unfold inRange
        have hle_f : calLe fromDate cur = false := by
          cases h : calLe fromDate cur
          · rfl
          · have := (calLe_iff_not_lt fromDate cur).mp h; rw [hlt] at this; cases this
        simp [hle_f]
      simp [hnf]
    · have hge : calLe fromDate cur = true := by
        rw [calLe_iff_not_lt]
        cases hc : calLt cur fromDate
        · rfl
        · exact absurd hc hlt
      rw [ite_eq_right hlt]
      have hcons : (if calLe cur untilDate = true then cur :: acc.filter (inRange fromDate untilDate)
          else acc.filter (inRange fromDate untilDate)) =
          (cur :: acc).filter (inRange fromDate untilDate) := by
        unfold inRange
        by_cases hu : calLe cur untilDate = true
        · simp [hge, hu]
        · have huf : calLe cur untilDate = false := by
            cases h : calLe cur untilDate
            · rfl
            · exact absurd h hu
          simp [hge, huf]
      rw [hcons]
      exact ih (r.dueBefore cur) (cur :: acc) (dueBefore_valid r cur hr hcur)

private theorem walkFwd_eq_filter (r : Schedule) (fromDate untilDate : CalDate) (hr : r.valid) :
    ∀ n cur, cur.valid →
      walkFwd r fromDate untilDate n cur =
        (fwdChain r n cur).filter (inRange fromDate untilDate) := by
  intro n
  induction n with
  | zero => intro _ _; rfl
  | succ k ih =>
    intro cur hcur
    unfold walkFwd fwdChain
    by_cases hgt : calLt untilDate cur = true
    · rw [ite_eq_left hgt]
      have hdrop : ∀ m c, c.valid → calLt untilDate c = true →
          (fwdChain r m c).filter (inRange fromDate untilDate) = [] := by
        intro m
        induction m with
        | zero => intro _ _ _; rfl
        | succ j ihj =>
          intro c hcV hc
          unfold fwdChain
          have hnf : inRange fromDate untilDate c = false := by
            unfold inRange
            have hle_f : calLe c untilDate = false := by
              cases h : calLe c untilDate
              · rfl
              · have := (calLe_iff_not_lt c untilDate).mp h; rw [hc] at this; cases this
            simp [hle_f]
          simp [hnf, ihj (r.dueAfter c) (dueAfter_valid r c hr hcV)
            (calLt_trans hc (dueAfter_gt r c hr hcV))]
      have hnf : inRange fromDate untilDate cur = false := by
        unfold inRange
        have hle_f : calLe cur untilDate = false := by
          cases h : calLe cur untilDate
          · rfl
          · have := (calLe_iff_not_lt cur untilDate).mp h; rw [hgt] at this; cases this
        simp [hle_f]
      simp [hnf, hdrop k (r.dueAfter cur) (dueAfter_valid r cur hr hcur)
        (calLt_trans hgt (dueAfter_gt r cur hr hcur))]
    · have hle : calLe cur untilDate = true := by
        rw [calLe_iff_not_lt]
        cases hc : calLt untilDate cur
        · rfl
        · exact absurd hc hgt
      rw [ite_eq_right hgt, ih (r.dueAfter cur) (dueAfter_valid r cur hr hcur)]
      unfold inRange
      by_cases hf : calLe fromDate cur = true
      · simp [hf, hle]
      · have hff : calLe fromDate cur = false := by
          cases h : calLe fromDate cur
          · rfl
          · exact absurd h hf
        simp [hff, hle]

private theorem dueDates_split_fuel (r : Schedule) (fuel : Nat) (fromDate mid untilDate : CalDate)
    (hr : r.valid) (hmidV : mid.valid)
    (h1 : calLe fromDate mid = true)
    (h2 : calLe (nextDay mid) untilDate = true) :
    dueDates r fuel fromDate mid ++ dueDates r fuel (nextDay mid) untilDate =
      dueDates r fuel fromDate untilDate := by
  have heq : ∀ lo hi, dueDates r fuel lo hi =
      (backChain r fuel (r.dueBefore r.nextDue) [] ++
        fwdChain r fuel r.nextDue).filter (inRange lo hi) := by
    intro lo hi
    unfold dueDates
    rw [List.filter_append]
    have hb := walkBack_eq_filter r lo hi hr fuel (r.dueBefore r.nextDue) []
      (dueBefore_valid r r.nextDue hr hr)
    have hf := walkFwd_eq_filter r lo hi hr fuel r.nextDue hr
    simp only [List.filter_nil] at hb
    rw [hb, hf]
  rw [heq fromDate mid, heq (nextDay mid) untilDate, heq fromDate untilDate]
  exact sorted_filter_split _ fromDate mid untilDate
    (dueChain_valid r fuel hr) hmidV h1 h2 (dueChain_strictlySorted r fuel hr)

/-- **Two halves of a period give the same due dates as the whole (`domain.Recurring.DueDates`).**
Proved from the definitions for every cadence and every valid schedule (any valid `nextDue` and any
`dueDay`), using Go's step bound `maxDueDates = 2000`. If a window stretches more than `maxDueDates`
cadence steps before or after `nextDue`, dates beyond the 2000th step in that direction are omitted
from both the half and the whole (so split equality still holds); every vector in `coming.tsv`
stays well below `maxDueDates`. -/
theorem dueDates_split (r : Schedule) (fromDate mid untilDate : CalDate)
    (hr : r.valid) (hmidV : mid.valid)
    (h1 : calLe fromDate mid = true)
    (h2 : calLe (nextDay mid) untilDate = true) :
    dueDates r maxDueDates fromDate mid ++ dueDates r maxDueDates (nextDay mid) untilDate =
      dueDates r maxDueDates fromDate untilDate :=
  dueDates_split_fuel r maxDueDates fromDate mid untilDate hr hmidV h1 h2

/-! ### 5. Emergency fund (`emergencyfund.Derive`, `withoutBookings`, `Size`) -/

/-- One essential spending row (`cat` > 0, non-negative `amount`). -/
structure SpentRow where
  cat : Nat
  amount : Int
  deriving DecidableEq, Repr

/-- One less-than-monthly (or uncategorized) bill whose bookings are removed one by one.
`cat = 0` means uncategorized (exact-amount match only). -/
structure BillSpec where
  cat : Nat
  amount : Int
  bookings : Nat
  deriving DecidableEq, Repr

/-- Exact distance `|row.amount - b.amount|`. -/
def awayDist (rowAmt billAmt : Int) : Int :=
  max rowAmt billAmt - min rowAmt billAmt

/-- Maximum allowed match distance for bill `b`: `b.amount / 10` (for non-negative `b.amount`)
when categorized, or `0` when uncategorized. Mirrors `withoutBookings` in `derive.go`. -/
def matchTolerance (b : BillSpec) : Int :=
  if b.cat = 0 then 0 else b.amount / 10

/-- Whether `row` is eligible for bill `b` with distance `d`. -/
def billMatches (b : BillSpec) (row : SpentRow) : Bool :=
  (b.cat == 0 || row.cat == b.cat) && decide (awayDist row.amount b.amount ≤ matchTolerance b)

/-- Pure comparison between two optional `(index, distance)` match results: `some (_, d1)` beats
`none`, and `some (_, d2)` beats `some (_, d1)` iff `d2 < d1` (ties keep the earlier one). -/
def betterMatch (a b : Option (Nat × Int)) : Option (Nat × Int) :=
  match a, b with
  | none, y => y
  | some (i, d1), none => some (i, d1)
  | some (i, d1), some (j, d2) => if d2 < d1 then some (j, d2) else some (i, d1)

/-- Single-row match candidate at index `idx`. -/
def rowMatch (b : BillSpec) (idx : Nat) (row : SpentRow) : Option (Nat × Int) :=
  if (b.cat == 0 || row.cat == b.cat) && decide (awayDist row.amount b.amount ≤ matchTolerance b) then
    some (idx, awayDist row.amount b.amount)
  else none

/-- Find the first index with minimum `awayDist` among matching rows, mirroring `withoutBookings`. -/
def bestMatchIdx (b : BillSpec) : Nat → Option (Nat × Int) → List SpentRow → Option (Nat × Int)
  | _, cur, [] => cur
  | idx, cur, row :: rest =>
    bestMatchIdx b (idx + 1) (betterMatch cur (rowMatch b idx row)) rest

/-- Delete element at index `k` from a list. -/
def deleteAt : Nat → List α → List α
  | _, [] => []
  | 0, _ :: rest => rest
  | k + 1, x :: rest => x :: deleteAt k rest

/-- Remove at most one best-matching booking for bill `b`. -/
def removeOne (b : BillSpec) (rows : List SpentRow) : List SpentRow :=
  match bestMatchIdx b 0 none rows with
  | none => rows
  | some (idx, _) => deleteAt idx rows

/-- Apply `removeOne b` `count` times. -/
def removeMany (b : BillSpec) : Nat → List SpentRow → List SpentRow
  | 0, rows => rows
  | n + 1, rows => removeMany b n (removeOne b rows)

/-- Mirrors `emergencyfund.withoutBookings`. -/
def withoutBookings : List SpentRow → List BillSpec → List SpentRow
  | rows, [] => rows
  | rows, b :: rest => withoutBookings (removeMany b b.bookings rows) rest

/-- Category sum over remaining essential rows. -/
def catSum (c : Nat) (rows : List SpentRow) : Int :=
  ((rows.filter fun r => r.cat == c).map SpentRow.amount).sum

/-- Output of `emergencyfund.Derive` + `Size`. -/
structure DeriveOut where
  fixedMonthly : Int
  spendMonthly : Int
  essentialMonthly : Int
  threeMonth : Int
  sixMonth : Int
  deriving DecidableEq, Repr

/-- Mirrors `emergencyfund.Derive` + `EssentialMonthlyMinorChecked` + `Size`. -/
def deriveEssential (fixedMonthly : Int) (covered : Nat → Int)
    (rows : List SpentRow) (bills : List BillSpec) (months : Nat) (cats : List Nat) : DeriveOut :=
  let rem := withoutBookings rows bills
  let beyond := (cats.map fun c => max (catSum c rem - covered c * (months : Int)) 0).sum
  let spend := if months = 0 then 0 else round beyond months
  let em := max 0 fixedMonthly + max 0 spend
  ⟨fixedMonthly, spend, em, 3 * em, 6 * em⟩

/-- **A non-monthly (or uncategorized) bill and its exact booking count once.** -/
theorem withoutBookings_exact_booking_once (c : Nat) (amt : Int) (k : Nat) (ha : 0 ≤ amt) :
    withoutBookings [⟨c, amt⟩] [⟨c, amt, k + 1⟩] = [] := by
  have h0 : awayDist amt amt = 0 := by unfold awayDist; omega
  have htol : 0 ≤ matchTolerance ⟨c, amt, k + 1⟩ := by
    unfold matchTolerance
    by_cases hc : c = 0
    · simp [hc]
    · simp only [hc, ↓reduceIte]
      exact Int.ediv_nonneg ha (by omega)
  have hrem : removeOne ⟨c, amt, k + 1⟩ [⟨c, amt⟩] = [] := by
    unfold removeOne bestMatchIdx betterMatch rowMatch
    simp [h0, htol, bestMatchIdx, deleteAt]
  have hnil : ∀ n, removeMany ⟨c, amt, k + 1⟩ n [] = [] := by
    intro n
    induction n with
    | zero => rfl
    | succ m ih => simp [removeMany, removeOne, bestMatchIdx, ih]
  simp [withoutBookings, removeMany, hrem, hnil]

/-- **A monthly bill and its bookings count once**: when category spending over `months` equals
`covered * months`, excess essential spending is zero. -/
theorem derive_monthly_booking_once (fixedMonthly cov : Int) (months c : Nat) (hm : 0 < months) :
    let rem : List SpentRow := [⟨c, cov * (months : Int)⟩]
    let d := deriveEssential fixedMonthly (fun k => if k == c then cov else 0) rem [] months [c]
    d.spendMonthly = 0 ∧ d.essentialMonthly = max 0 fixedMonthly := by
  have h0 : round 0 months = 0 := by
    have := round_exact 0 months hm
    simpa using this
  have hne : months ≠ 0 := by omega
  simp [deriveEssential, withoutBookings, catSum, h0, hne]

/-- **Target sizing: 3-month and 6-month targets.** -/
theorem derive_size_three_six (fixedMonthly : Int) (covered : Nat → Int)
    (rows : List SpentRow) (bills : List BillSpec) (months : Nat) (cats : List Nat) :
    let d := deriveEssential fixedMonthly covered rows bills months cats
    0 ≤ d.essentialMonthly ∧
    d.threeMonth = 3 * d.essentialMonthly ∧
    d.sixMonth = 6 * d.essentialMonthly ∧
    d.sixMonth = 2 * d.threeMonth := by
  unfold deriveEssential
  dsimp only
  omega

/-- `PlusOne r xs ys` means `ys` is obtained by inserting one element `r` into `xs` at some position. -/
inductive PlusOne (r : SpentRow) : List SpentRow → List SpentRow → Prop where
  | here (xs : List SpentRow) : PlusOne r xs (r :: xs)
  | there (x : SpentRow) {xs ys : List SpentRow} : PlusOne r xs ys → PlusOne r (x :: xs) (x :: ys)

/-- `UpToOne xs ys` means `ys` is either equal to `xs` or has one extra non-negative row. -/
def UpToOne (xs ys : List SpentRow) : Prop :=
  xs = ys ∨ ∃ r, 0 ≤ r.amount ∧ PlusOne r xs ys

private theorem plusOne_catSum_le {r : SpentRow} {xs ys : List SpentRow}
    (hr : 0 ≤ r.amount) (h : PlusOne r xs ys) (c : Nat) :
    catSum c xs ≤ catSum c ys := by
  induction h with
  | here xs =>
    unfold catSum
    by_cases hc : r.cat == c <;> simp [hc] <;> omega
  | there x _ ih =>
    unfold catSum at ih ⊢
    by_cases hc : x.cat == c <;> simp [hc] <;> omega

private theorem upToOne_catSum_le {xs ys : List SpentRow} (h : UpToOne xs ys) (c : Nat) :
    catSum c xs ≤ catSum c ys := by
  rcases h with rfl | ⟨r, hr, hp⟩
  · exact Int.le_refl _
  · exact plusOne_catSum_le hr hp c

private theorem plusOne_deleteAt_self (r : SpentRow) (xs : List SpentRow) :
    deleteAt 0 (r :: xs) = xs := rfl

private theorem plusOne_deleteAt_of_lt {r : SpentRow} {xs ys : List SpentRow}
    (h : PlusOne r xs ys) :
    ∀ k, k < ys.length →
      deleteAt k ys = xs ∨
      ∃ k', k' < xs.length ∧ PlusOne r (deleteAt k' xs) (deleteAt k ys) := by
  induction h with
  | here xs =>
    intro k hk
    cases k with
    | zero => exact Or.inl rfl
    | succ m => exact Or.inr ⟨m, by simp at hk; omega, PlusOne.here _⟩
  | there x h ih =>
    intro k hk
    cases k with
    | zero => exact Or.inr ⟨0, by simp, h⟩
    | succ m =>
      rcases ih m (by simp at hk; omega) with heq | ⟨m', hm', hp'⟩
      · exact Or.inl (by simp [deleteAt, heq])
      · exact Or.inr ⟨m' + 1, by simp; omega, PlusOne.there x hp'⟩

private theorem deleteAt_plusOne {xs : List SpentRow} (k : Nat) (hk : k < xs.length) :
    PlusOne xs[k] (deleteAt k xs) xs := by
  induction xs generalizing k with
  | nil => simp at hk
  | cons x rest ih =>
    cases k with
    | zero => exact PlusOne.here rest
    | succ m =>
      exact PlusOne.there x (ih m (by simp at hk; omega))

private theorem betterMatch_assoc (a b c : Option (Nat × Int)) :
    betterMatch (betterMatch a b) c = betterMatch a (betterMatch b c) := by
  cases a with
  | none => rfl
  | some p1 =>
    cases b with
    | none => rfl
    | some p2 =>
      cases c with
      | none =>
        obtain ⟨i1, d1⟩ := p1; obtain ⟨i2, d2⟩ := p2
        by_cases h12 : d2 < d1 <;> simp [betterMatch, h12]
      | some p3 =>
        obtain ⟨i1, d1⟩ := p1; obtain ⟨i2, d2⟩ := p2; obtain ⟨i3, d3⟩ := p3
        by_cases h12 : d2 < d1 <;> by_cases h23 : d3 < d2 <;> by_cases h13 : d3 < d1 <;>
          simp [betterMatch, h12, h23, h13] <;> omega

private theorem bestMatchIdx_eq_fold (b : BillSpec) (rows : List SpentRow) :
    ∀ idx cur,
      bestMatchIdx b idx cur rows =
        betterMatch cur (bestMatchIdx b idx none rows) := by
  induction rows with
  | nil =>
    intro idx cur
    cases cur <;> rfl
  | cons row rest ih =>
    intro idx cur
    show bestMatchIdx b (idx + 1) (betterMatch cur (rowMatch b idx row)) rest =
      betterMatch cur (bestMatchIdx b (idx + 1) (betterMatch none (rowMatch b idx row)) rest)
    rw [ih (idx + 1) (betterMatch cur (rowMatch b idx row)),
        ih (idx + 1) (betterMatch none (rowMatch b idx row))]
    change betterMatch (betterMatch cur (rowMatch b idx row)) (bestMatchIdx b (idx + 1) none rest) =
      betterMatch cur (betterMatch (rowMatch b idx row) (bestMatchIdx b (idx + 1) none rest))
    exact betterMatch_assoc cur (rowMatch b idx row) (bestMatchIdx b (idx + 1) none rest)

private theorem shiftOpt_better (k : Nat) (a c : Option (Nat × Int)) :
    (betterMatch a c).map (fun p => (p.1 + k, p.2)) =
      betterMatch (a.map fun p => (p.1 + k, p.2)) (c.map fun p => (p.1 + k, p.2)) := by
  cases a with
  | none => rfl
  | some p1 =>
    cases c with
    | none => rfl
    | some p2 =>
      obtain ⟨i1, d1⟩ := p1; obtain ⟨i2, d2⟩ := p2
      by_cases h : d2 < d1 <;> simp [betterMatch, h]

private theorem bestMatchIdx_shift (b : BillSpec) (rows : List SpentRow) :
    ∀ idx k,
      bestMatchIdx b (idx + k) none rows =
        (bestMatchIdx b idx none rows).map (fun p => (p.1 + k, p.2)) := by
  induction rows with
  | nil => intro _ _; rfl
  | cons row rest ih =>
    intro idx k
    show bestMatchIdx b (idx + k + 1) (betterMatch none (rowMatch b (idx + k) row)) rest =
      (bestMatchIdx b (idx + 1) (betterMatch none (rowMatch b idx row)) rest).map (fun p => (p.1 + k, p.2))
    rw [bestMatchIdx_eq_fold b rest (idx + k + 1), bestMatchIdx_eq_fold b rest (idx + 1)]
    have hrm : rowMatch b (idx + k) row = (rowMatch b idx row).map (fun p => (p.1 + k, p.2)) := by
      unfold rowMatch
      split <;> simp
    have hidx : idx + k + 1 = (idx + 1) + k := by omega
    rw [hrm, hidx, ih (idx + 1) k]
    exact (shiftOpt_better k (rowMatch b idx row) (bestMatchIdx b (idx + 1) none rest)).symm

private theorem bestMatchIdx_append (b : BillSpec) (xs ys : List SpentRow) :
    ∀ idx,
      bestMatchIdx b idx none (xs ++ ys) =
        betterMatch (bestMatchIdx b idx none xs) (bestMatchIdx b (idx + xs.length) none ys) := by
  induction xs with
  | nil =>
    intro idx
    simp [bestMatchIdx, betterMatch]
  | cons x rest ih =>
    intro idx
    show bestMatchIdx b (idx + 1) (betterMatch none (rowMatch b idx x)) (rest ++ ys) =
      betterMatch (bestMatchIdx b (idx + 1) (betterMatch none (rowMatch b idx x)) rest)
        (bestMatchIdx b (idx + (x :: rest).length) none ys)
    rw [bestMatchIdx_eq_fold b (rest ++ ys), bestMatchIdx_eq_fold b rest]
    change betterMatch (rowMatch b idx x) (bestMatchIdx b (idx + 1) none (rest ++ ys)) =
      betterMatch (betterMatch (rowMatch b idx x) (bestMatchIdx b (idx + 1) none rest))
        (bestMatchIdx b (idx + (x :: rest).length) none ys)
    rw [ih (idx + 1), ← betterMatch_assoc]
    have hlen : idx + 1 + rest.length = idx + (x :: rest).length := by
      simp only [List.length_cons]; omega
    rw [hlen]

private theorem bestMatchIdx_bounds (b : BillSpec) (rows : List SpentRow) :
    ∀ idx k d,
      bestMatchIdx b idx none rows = some (k, d) → idx ≤ k ∧ k < idx + rows.length := by
  induction rows with
  | nil => intro _ _ _ h; simp [bestMatchIdx] at h
  | cons row rest ih =>
    intro idx k d h
    change bestMatchIdx b (idx + 1) (betterMatch none (rowMatch b idx row)) rest = some (k, d) at h
    rw [bestMatchIdx_eq_fold] at h
    change betterMatch (rowMatch b idx row) (bestMatchIdx b (idx + 1) none rest) = some (k, d) at h
    cases hrm : rowMatch b idx row with
    | none =>
      rw [hrm] at h; change bestMatchIdx b (idx + 1) none rest = some (k, d) at h
      have := ih (idx + 1) k d h
      simp only [List.length_cons]; omega
    | some p =>
      rw [hrm] at h
      have hp : p.1 = idx := by
        unfold rowMatch at hrm
        split at hrm
        · cases hrm; rfl
        · cases hrm
      cases hrest : bestMatchIdx b (idx + 1) none rest with
      | none =>
        rw [hrest] at h; change some p = some (k, d) at h
        cases h; simp only [List.length_cons]; omega
      | some q =>
        rw [hrest] at h; unfold betterMatch at h
        have hq := ih (idx + 1) q.1 q.2 hrest
        by_cases hlt : q.2 < p.2
        · simp only [hlt, ↓reduceIte, Option.some.injEq] at h
          cases h; simp only [List.length_cons]; omega
        · simp only [hlt, ↓reduceIte, Option.some.injEq] at h
          cases h; simp only [List.length_cons]; omega

private theorem plusOne_split {r : SpentRow} {xs ys : List SpentRow} (h : PlusOne r xs ys) :
    ∃ left right, xs = left ++ right ∧ ys = left ++ r :: right := by
  induction h with
  | here xs => exact ⟨[], xs, rfl, rfl⟩
  | there x _ ih =>
    obtain ⟨l, ri, rfl, rfl⟩ := ih
    exact ⟨x :: l, ri, rfl, rfl⟩

private theorem plusOne_of_split (r : SpentRow) (left right : List SpentRow) :
    PlusOne r (left ++ right) (left ++ r :: right) := by
  induction left with
  | nil => exact PlusOne.here right
  | cons x rest ih => exact PlusOne.there x ih

private theorem deleteAt_append_left {α : Type} (l r : List α) (k : Nat) (hk : k < l.length) :
    deleteAt k (l ++ r) = deleteAt k l ++ r := by
  induction l generalizing k with
  | nil => simp at hk
  | cons x rest ih =>
    cases k with
    | zero => rfl
    | succ m =>
      simp only [List.cons_append, deleteAt]
      exact congrArg (x :: ·) (ih m (by simp at hk; omega))

private theorem deleteAt_append_right {α : Type} (l r : List α) (k : Nat) :
    deleteAt (l.length + k) (l ++ r) = l ++ deleteAt k r := by
  induction l with
  | nil => simp
  | cons x rest ih =>
    simp only [List.length_cons, List.cons_append]
    have h : rest.length + 1 + k = (rest.length + k) + 1 := by omega
    rw [h]
    exact congrArg (x :: ·) ih

private theorem removeOne_nonneg (b : BillSpec) (rows : List SpentRow)
    (hnn : ∀ x ∈ rows, 0 ≤ x.amount) :
    ∀ x ∈ removeOne b rows, 0 ≤ x.amount := by
  have hdel : ∀ (xs : List SpentRow) (k : Nat) (x : SpentRow),
      x ∈ deleteAt k xs → x ∈ xs := by
    intro xs
    induction xs with
    | nil => intro _ _ hx; simp [deleteAt] at hx
    | cons y rest ih =>
      intro k x hx
      cases k with
      | zero => exact List.mem_cons_of_mem y hx
      | succ m =>
        simp only [deleteAt, List.mem_cons] at hx
        rcases hx with rfl | hx'
        · exact List.mem_cons_self
        · exact List.mem_cons_of_mem y (ih m x hx')
  unfold removeOne
  cases bestMatchIdx b 0 none rows with
  | none => exact hnn
  | some p => intro x hx; exact hnn x (hdel rows p.1 x hx)

private theorem removeMany_nonneg (b : BillSpec) (n : Nat) (rows : List SpentRow)
    (hnn : ∀ x ∈ rows, 0 ≤ x.amount) :
    ∀ x ∈ removeMany b n rows, 0 ≤ x.amount := by
  induction n generalizing rows with
  | zero => exact hnn
  | succ k ih => exact ih (removeOne b rows) (removeOne_nonneg b rows hnn)

private theorem withoutBookings_nonneg (rows : List SpentRow) (bills : List BillSpec)
    (hnn : ∀ x ∈ rows, 0 ≤ x.amount) :
    ∀ x ∈ withoutBookings rows bills, 0 ≤ x.amount := by
  induction bills generalizing rows with
  | nil => exact hnn
  | cons b rest ih => exact ih (removeMany b b.bookings rows) (removeMany_nonneg b b.bookings rows hnn)

/-- **Key induction step**: adding one non-negative row changes `removeOne` by at most one
non-negative row (`UpToOne`). -/
private theorem removeOne_upToOne (b : BillSpec) {xs ys : List SpentRow}
    (hnn : ∀ x ∈ xs, 0 ≤ x.amount) (h : UpToOne xs ys) :
    UpToOne (removeOne b xs) (removeOne b ys) := by
  rcases h with rfl | ⟨r, hr, hplus⟩
  · exact Or.inl rfl
  · obtain ⟨l, ri, rfl, rfl⟩ := plusOne_split hplus
    -- Compute `bestMatchIdx` on `l ++ ri` and `l ++ r :: ri`.
    have hxs : bestMatchIdx b 0 none (l ++ ri) =
        betterMatch (bestMatchIdx b 0 none l) (bestMatchIdx b l.length none ri) := by
      simpa using bestMatchIdx_append b l ri 0
    have hys : bestMatchIdx b 0 none (l ++ r :: ri) =
        betterMatch (bestMatchIdx b 0 none l)
          (betterMatch (rowMatch b l.length r) (bestMatchIdx b (l.length + 1) none ri)) := by
      have h1 := bestMatchIdx_append b l (r :: ri) 0
      simp only [Nat.zero_add] at h1
      rw [h1]
      congr 1
      change bestMatchIdx b (l.length + 1) (betterMatch none (rowMatch b l.length r)) ri = _
      rw [bestMatchIdx_eq_fold]
      rfl
    have hshift : bestMatchIdx b (l.length + 1) none ri =
        (bestMatchIdx b l.length none ri).map (fun p => (p.1 + 1, p.2)) :=
      bestMatchIdx_shift b ri l.length 1
    unfold removeOne
    rw [hxs, hys, hshift]
    cases hL : bestMatchIdx b 0 none l with
    | none =>
      cases hR : bestMatchIdx b l.length none ri with
      | none =>
        cases hM : rowMatch b l.length r with
        | none =>
          simp only [betterMatch, Option.map_none]
          exact Or.inr ⟨r, hr, plusOne_of_split r l ri⟩
        | some pM =>
          have hpM : pM.1 = l.length := by
            unfold rowMatch at hM; split at hM <;> simp at hM; cases hM; rfl
          simp only [betterMatch, Option.map_none, hpM]
          have hdel : deleteAt l.length (l ++ r :: ri) = l ++ ri := by
            simpa [deleteAt] using deleteAt_append_right l (r :: ri) 0
          rw [hdel]
          exact Or.inl rfl
      | some pR =>
        obtain ⟨hRlo, hRhi⟩ := bestMatchIdx_bounds b ri l.length pR.1 pR.2 hR
        cases hM : rowMatch b l.length r with
        | none =>
          simp only [betterMatch, Option.map_some]
          have h1 : deleteAt pR.1 (l ++ ri) = l ++ deleteAt (pR.1 - l.length) ri := by
            have := deleteAt_append_right l ri (pR.1 - l.length)
            rw [show l.length + (pR.1 - l.length) = pR.1 by omega] at this
            exact this
          have h2 : deleteAt (pR.1 + 1) (l ++ r :: ri) = l ++ r :: deleteAt (pR.1 - l.length) ri := by
            have := deleteAt_append_right l (r :: ri) (pR.1 - l.length + 1)
            rw [show l.length + (pR.1 - l.length + 1) = pR.1 + 1 by omega] at this
            simpa [deleteAt] using this
          rw [h1, h2]
          exact Or.inr ⟨r, hr, plusOne_of_split r l (deleteAt (pR.1 - l.length) ri)⟩
        | some pM =>
          have hpM : pM.1 = l.length := by
            unfold rowMatch at hM; split at hM <;> simp at hM; cases hM; rfl
          simp only [betterMatch, Option.map_some]
          by_cases hlt : pR.2 < pM.2
          · simp only [hlt, ↓reduceIte]
            have h1 : deleteAt pR.1 (l ++ ri) = l ++ deleteAt (pR.1 - l.length) ri := by
              have := deleteAt_append_right l ri (pR.1 - l.length)
              rw [show l.length + (pR.1 - l.length) = pR.1 by omega] at this
              exact this
            have h2 : deleteAt (pR.1 + 1) (l ++ r :: ri) = l ++ r :: deleteAt (pR.1 - l.length) ri := by
              have := deleteAt_append_right l (r :: ri) (pR.1 - l.length + 1)
              rw [show l.length + (pR.1 - l.length + 1) = pR.1 + 1 by omega] at this
              simpa [deleteAt] using this
            rw [h1, h2]
            exact Or.inr ⟨r, hr, plusOne_of_split r l (deleteAt (pR.1 - l.length) ri)⟩
          · simp only [hlt, ↓reduceIte, hpM]
            have hdel : deleteAt l.length (l ++ r :: ri) = l ++ ri := by
              simpa [deleteAt] using deleteAt_append_right l (r :: ri) 0
            rw [hdel]
            have hpR_lt : pR.1 < (l ++ ri).length := by simp; omega
            have hmem : (l ++ ri)[pR.1] ∈ l ++ ri := List.getElem_mem hpR_lt
            exact Or.inr ⟨(l ++ ri)[pR.1], hnn _ hmem, deleteAt_plusOne pR.1 hpR_lt⟩
    | some pL =>
      obtain ⟨_, hLhi⟩ := bestMatchIdx_bounds b l 0 pL.1 pL.2 hL
      simp only [Nat.zero_add] at hLhi
      cases hR : bestMatchIdx b l.length none ri with
      | none =>
        cases hM : rowMatch b l.length r with
        | none =>
          simp only [betterMatch, Option.map_none]
          rw [deleteAt_append_left l ri pL.1 hLhi, deleteAt_append_left l (r :: ri) pL.1 hLhi]
          exact Or.inr ⟨r, hr, plusOne_of_split r (deleteAt pL.1 l) ri⟩
        | some pM =>
          have hpM : pM.1 = l.length := by
            unfold rowMatch at hM; split at hM <;> simp at hM; cases hM; rfl
          simp only [betterMatch, Option.map_none]
          by_cases hlt : pM.2 < pL.2
          · simp only [hlt, ↓reduceIte, hpM]
            have hdel : deleteAt l.length (l ++ r :: ri) = l ++ ri := by
              simpa [deleteAt] using deleteAt_append_right l (r :: ri) 0
            rw [hdel]
            have hpL_lt : pL.1 < (l ++ ri).length := by simp; omega
            have hmem : (l ++ ri)[pL.1] ∈ l ++ ri := List.getElem_mem hpL_lt
            exact Or.inr ⟨(l ++ ri)[pL.1], hnn _ hmem, deleteAt_plusOne pL.1 hpL_lt⟩
          · simp only [hlt, ↓reduceIte]
            rw [deleteAt_append_left l ri pL.1 hLhi, deleteAt_append_left l (r :: ri) pL.1 hLhi]
            exact Or.inr ⟨r, hr, plusOne_of_split r (deleteAt pL.1 l) ri⟩
      | some pR =>
        obtain ⟨hRlo, hRhi⟩ := bestMatchIdx_bounds b ri l.length pR.1 pR.2 hR
        cases hM : rowMatch b l.length r with
        | none =>
          simp only [betterMatch, Option.map_some]
          by_cases hLR : pR.2 < pL.2
          · simp only [hLR, ↓reduceIte]
            have h1 : deleteAt pR.1 (l ++ ri) = l ++ deleteAt (pR.1 - l.length) ri := by
              have := deleteAt_append_right l ri (pR.1 - l.length)
              rw [show l.length + (pR.1 - l.length) = pR.1 by omega] at this
              exact this
            have h2 : deleteAt (pR.1 + 1) (l ++ r :: ri) = l ++ r :: deleteAt (pR.1 - l.length) ri := by
              have := deleteAt_append_right l (r :: ri) (pR.1 - l.length + 1)
              rw [show l.length + (pR.1 - l.length + 1) = pR.1 + 1 by omega] at this
              simpa [deleteAt] using this
            rw [h1, h2]
            exact Or.inr ⟨r, hr, plusOne_of_split r l (deleteAt (pR.1 - l.length) ri)⟩
          · simp only [hLR, ↓reduceIte]
            rw [deleteAt_append_left l ri pL.1 hLhi, deleteAt_append_left l (r :: ri) pL.1 hLhi]
            exact Or.inr ⟨r, hr, plusOne_of_split r (deleteAt pL.1 l) ri⟩
        | some pM =>
          have hpM : pM.1 = l.length := by
            unfold rowMatch at hM; split at hM <;> simp at hM; cases hM; rfl
          simp only [betterMatch, Option.map_some]
          by_cases hRM : pR.2 < pM.2
          · -- `pR` beats `pM`, so `betterMatch pM pR = pR`
            simp only [hRM, ↓reduceIte]
            by_cases hLR : pR.2 < pL.2
            · simp only [hLR, ↓reduceIte]
              have h1 : deleteAt pR.1 (l ++ ri) = l ++ deleteAt (pR.1 - l.length) ri := by
                have := deleteAt_append_right l ri (pR.1 - l.length)
                rw [show l.length + (pR.1 - l.length) = pR.1 by omega] at this
                exact this
              have h2 : deleteAt (pR.1 + 1) (l ++ r :: ri) = l ++ r :: deleteAt (pR.1 - l.length) ri := by
                have := deleteAt_append_right l (r :: ri) (pR.1 - l.length + 1)
                rw [show l.length + (pR.1 - l.length + 1) = pR.1 + 1 by omega] at this
                simpa [deleteAt] using this
              rw [h1, h2]
              exact Or.inr ⟨r, hr, plusOne_of_split r l (deleteAt (pR.1 - l.length) ri)⟩
            · simp only [hLR, ↓reduceIte]
              rw [deleteAt_append_left l ri pL.1 hLhi, deleteAt_append_left l (r :: ri) pL.1 hLhi]
              exact Or.inr ⟨r, hr, plusOne_of_split r (deleteAt pL.1 l) ri⟩
          · -- `pM` beats or ties `pR`, so `betterMatch pM pR = pM`
            simp only [hRM, ↓reduceIte]
            by_cases hLM : pM.2 < pL.2
            · simp only [hLM, ↓reduceIte, hpM]
              have hdel : deleteAt l.length (l ++ r :: ri) = l ++ ri := by
                simpa [deleteAt] using deleteAt_append_right l (r :: ri) 0
              rw [hdel]
              by_cases hLR : pR.2 < pL.2
              · simp only [hLR, ↓reduceIte]
                have hpR_lt : pR.1 < (l ++ ri).length := by simp; omega
                have hmem : (l ++ ri)[pR.1] ∈ l ++ ri := List.getElem_mem hpR_lt
                exact Or.inr ⟨(l ++ ri)[pR.1], hnn _ hmem, deleteAt_plusOne pR.1 hpR_lt⟩
              · simp only [hLR, ↓reduceIte]
                have hpL_lt : pL.1 < (l ++ ri).length := by simp; omega
                have hmem : (l ++ ri)[pL.1] ∈ l ++ ri := List.getElem_mem hpL_lt
                exact Or.inr ⟨(l ++ ri)[pL.1], hnn _ hmem, deleteAt_plusOne pL.1 hpL_lt⟩
            · -- `pL` beats or ties `pM`, and `pM` beats or ties `pR`, so `pL` also beats or ties `pR`!
              have hnotLR : ¬(pR.2 < pL.2) := by omega
              simp only [hLM, hnotLR, ↓reduceIte]
              rw [deleteAt_append_left l ri pL.1 hLhi, deleteAt_append_left l (r :: ri) pL.1 hLhi]
              exact Or.inr ⟨r, hr, plusOne_of_split r (deleteAt pL.1 l) ri⟩

private theorem removeMany_upToOne (b : BillSpec) (n : Nat) {xs ys : List SpentRow}
    (hnn : ∀ x ∈ xs, 0 ≤ x.amount) (h : UpToOne xs ys) :
    UpToOne (removeMany b n xs) (removeMany b n ys) := by
  induction n generalizing xs ys with
  | zero => exact h
  | succ k ih =>
    exact ih (removeOne_nonneg b xs hnn) (removeOne_upToOne b hnn h)

private theorem withoutBookings_upToOne (bills : List BillSpec) {xs ys : List SpentRow}
    (hnn : ∀ x ∈ xs, 0 ≤ x.amount) (h : UpToOne xs ys) :
    UpToOne (withoutBookings xs bills) (withoutBookings ys bills) := by
  induction bills generalizing xs ys with
  | nil => exact h
  | cons b rest ih =>
    exact ih (removeMany_nonneg b b.bookings xs hnn) (removeMany_upToOne b b.bookings hnn h)

/-- **Adding any non-negative spending row never lowers any category's remaining total.** -/
theorem withoutBookings_add_row_mono (rows : List SpentRow) (r : SpentRow) (bills : List BillSpec)
    (hnn : ∀ x ∈ rows, 0 ≤ x.amount) (hr : 0 ≤ r.amount) (c : Nat) :
    catSum c (withoutBookings rows bills) ≤ catSum c (withoutBookings (rows ++ [r]) bills) := by
  have hplus : PlusOne r rows (rows ++ [r]) := by
    have := plusOne_of_split r rows []
    simpa using this
  exact upToOne_catSum_le (withoutBookings_upToOne bills hnn (Or.inr ⟨r, hr, hplus⟩)) c

/-- **In the emergency fund, more spending never lowers the essential month or the target.** -/
theorem derive_more_spending_never_lowers (fixedMonthly : Int) (covered : Nat → Int)
    (rows : List SpentRow) (r : SpentRow) (bills : List BillSpec) (months : Nat) (cats : List Nat)
    (hnn : ∀ x ∈ rows, 0 ≤ x.amount) (hr : 0 ≤ r.amount) :
    let d1 := deriveEssential fixedMonthly covered rows bills months cats
    let d2 := deriveEssential fixedMonthly covered (rows ++ [r]) bills months cats
    d1.spendMonthly ≤ d2.spendMonthly ∧
    d1.essentialMonthly ≤ d2.essentialMonthly ∧
    d1.threeMonth ≤ d2.threeMonth ∧
    d1.sixMonth ≤ d2.sixMonth := by
  have hsum_le :
      (cats.map fun c => max (catSum c (withoutBookings rows bills) - covered c * (months : Int)) 0).sum ≤
      (cats.map fun c => max (catSum c (withoutBookings (rows ++ [r]) bills) - covered c * (months : Int)) 0).sum := by
    induction cats with
    | nil => simp
    | cons c rest ih =>
      have hc := withoutBookings_add_row_mono rows r bills hnn hr c
      simp only [List.map_cons, List.sum_cons]
      omega
  unfold deriveEssential
  dsimp only
  have hsp :
      (if months = 0 then (0 : Int)
       else round (cats.map fun c => max (catSum c (withoutBookings rows bills) - covered c * (months : Int)) 0).sum months) ≤
      (if months = 0 then (0 : Int)
       else round (cats.map fun c => max (catSum c (withoutBookings (rows ++ [r]) bills) - covered c * (months : Int)) 0).sum months) := by
    by_cases hm : months = 0
    · simp [hm]
    · simp only [hm, ↓reduceIte]
      exact round_mono months hsum_le
  omega

end CashFlux.Coming
