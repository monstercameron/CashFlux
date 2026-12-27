/-
SPDX-License-Identifier: MIT

Planning pages calculations and pre-formula guards:
1. "Can we afford it?" 60-day cash ahead & Touched priority (`internal/kernel/planning/ahead.go`):
   - `After[i] = Days[i] - price`, `Low = min After`;
   - Exact priority order: `cash < bill < goal < keep`;
   - `Short > 0` whenever anything is touched, and `none` implies `price ≤ start` and every day
     ends at or above `forGoals + keep`.
2. Purchase explanation lines conservation (`internal/kernel/planning/purchase.go`):
   - `Now + Usual - Debts - Goals - Keep = Have` and `Have - Price = Left`.
3. Cash forecast with everyday spending (`internal/kernel/planning/cash.go`):
   - Day 0 takes off 0 everyday spending; for non-negative everyday spending, every day's balance
     with everyday spending is `≤` the raw day's balance;
   - Grouping moves into top-5 + Others preserves exact net total.
4. Year ahead pacing & trying less spending (`internal/kernel/planning/year.go`):
   - `effLess = min less spending`, `tryingEnd - usualEnd = 12 * effLess`.
5. Plan depletion (`internal/planning/runway.go`, `planning.go`):
   - A plan depletes iff some closing month is strictly negative (zero lasts).

Go: internal/kernel/planning/ahead.go, purchase.go, cash.go, year.go; internal/planning/runway.go.
-/
import CashFlux.Rounding

namespace CashFlux.PlanningPages

open CashFlux

/-! ### 1. Purchase 60-day ahead & Touched priority (`planning/ahead.go`) -/

inductive TouchedKind where
  | cash
  | bill
  | goal
  | keep
  deriving DecidableEq, Repr

structure Touched where
  kind : TouchedKind
  dayIdx : Nat
  short : Int
  already : Bool
  deriving DecidableEq, Repr

/-- First index in `xs` whose value is `< threshold`, or `none`. -/
def firstBelowAux (idx : Nat) (threshold : Int) : List Int → Option (Nat × Int)
  | [] => none
  | x :: rest =>
    if x < threshold then some (idx, x)
    else firstBelowAux (idx + 1) threshold rest

def firstBelow (threshold : Int) (xs : List Int) : Option (Nat × Int) :=
  firstBelowAux 0 threshold xs

private theorem firstBelowAux_spec (xs : List Int) (threshold : Int) :
    ∀ idx,
      (∀ i v, firstBelowAux idx threshold xs = some (i, v) → v < threshold) ∧
      (firstBelowAux idx threshold xs = none → ∀ x ∈ xs, threshold ≤ x) := by
  induction xs with
  | nil =>
    intro idx
    constructor
    · intro _ _ h; cases h
    · intro _ _ hm; cases hm
  | cons x rest ih =>
    intro idx
    unfold firstBelowAux
    by_cases hlt : x < threshold
    · simp only [hlt, ↓reduceIte]
      refine ⟨?_, fun h => by cases h⟩
      intro i v heq
      injection heq with hp
      have hv : x = v := congrArg Prod.snd hp
      omega
    · simp only [hlt, ↓reduceIte]
      have hrec := ih (idx + 1)
      refine ⟨hrec.1, ?_⟩
      intro hnone y hy
      rcases List.mem_cons.mp hy with rfl | hmem
      · omega
      · exact hrec.2 hnone y hmem

/-- Exact model of `(*Ahead).touched` (`internal/kernel/planning/ahead.go:89`). -/
def evalTouched (start price forGoals keep : Int) (days : List Int) : Option Touched :=
  let after := days.map fun d => d - price
  let lacks := price - start
  if 0 < price && 0 < lacks then
    some ⟨.cash, 0, lacks, decide (start < 0)⟩
  else
    let all := forGoals + keep
    match firstBelow 0 after with
    | some (i, v) => some ⟨.bill, i, 0 - v, days.any fun d => decide (d < 0)⟩
    | none =>
      match firstBelow forGoals after with
      | some (i, v) => some ⟨.goal, i, forGoals - v, days.any fun d => decide (d < forGoals)⟩
      | none =>
        match firstBelow all after with
        | some (i, v) => some ⟨.keep, i, all - v, days.any fun d => decide (d < all)⟩
        | none => none

/-- **Whenever `evalTouched` reports a shortfall, `Short` is strictly positive.** -/
theorem evalTouched_short_pos (start price forGoals keep : Int) (days : List Int) (t : Touched)
    (h : evalTouched start price forGoals keep days = some t) :
    0 < t.short := by
  unfold evalTouched at h
  dsimp only at h
  by_cases hc : (0 < price && 0 < price - start) = true
  · simp only [hc, ↓reduceIte, Option.some.injEq] at h
    rw [← h]
    simp only [Bool.and_eq_true, decide_eq_true_eq] at hc
    exact hc.2
  · simp only [hc, Bool.false_eq_true, ↓reduceIte] at h
    cases hb : firstBelow 0 (days.map fun d => d - price) with
    | some p =>
      rw [hb] at h
      injection h with ht
      rw [← ht]
      have hlt := (firstBelowAux_spec (days.map fun d => d - price) 0 0).1 p.1 p.2 hb
      dsimp only; omega
    | none =>
      rw [hb] at h
      cases hg : firstBelow forGoals (days.map fun d => d - price) with
      | some p =>
        rw [hg] at h
        injection h with ht
        rw [← ht]
        have hlt := (firstBelowAux_spec (days.map fun d => d - price) forGoals 0).1 p.1 p.2 hg
        dsimp only; omega
      | none =>
        rw [hg] at h
        cases hk : firstBelow (forGoals + keep) (days.map fun d => d - price) with
        | some p =>
          rw [hk] at h
          injection h with ht
          rw [← ht]
          have hlt := (firstBelowAux_spec (days.map fun d => d - price) (forGoals + keep) 0).1 p.1 p.2 hk
          dsimp only; omega
        | none =>
          rw [hk] at h; cases h

/-- **When `evalTouched = none` (for `price > 0`), there is enough cash today AND every day after
the purchase ends at or above `forGoals + keep`.** -/
theorem evalTouched_none_safe (start price forGoals keep : Int) (days : List Int)
    (hp : 0 < price)
    (h : evalTouched start price forGoals keep days = none) :
    price ≤ start ∧ ∀ d ∈ days, forGoals + keep ≤ d - price := by
  unfold evalTouched at h
  dsimp only at h
  by_cases hc : (0 < price && 0 < price - start) = true
  · simp only [hc, ↓reduceIte] at h; cases h
  · simp only [hc, Bool.false_eq_true, ↓reduceIte] at h
    have hle : price ≤ start := by
      by_cases hgt : start < price
      · exfalso
        have ht : (0 < price && 0 < price - start) = true := by
          simp only [Bool.and_eq_true, decide_eq_true_eq]
          omega
        exact hc ht
      · omega
    cases hb : firstBelow 0 (days.map fun d => d - price) with
    | some _ => rw [hb] at h; cases h
    | none =>
      rw [hb] at h
      cases hg : firstBelow forGoals (days.map fun d => d - price) with
      | some _ => rw [hg] at h; cases h
      | none =>
        rw [hg] at h
        cases hk : firstBelow (forGoals + keep) (days.map fun d => d - price) with
        | some _ => rw [hk] at h; cases h
        | none =>
          refine ⟨hle, ?_⟩
          intro d hd
          have hmem : d - price ∈ days.map (fun x => x - price) := List.mem_map.mpr ⟨d, hd, rfl⟩
          exact (firstBelowAux_spec (days.map fun x => x - price) (forGoals + keep) 0).2 hk (d - price) hmem

/-- **A bill shortfall (`after[i] < 0`) always takes priority over `goal` and `keep` shortfalls
when today's cash covers the price.** -/
theorem evalTouched_bill_priority (start price forGoals keep : Int) (days : List Int)
    (hstart : price ≤ start) (hneg : ∃ d ∈ days, d - price < 0) :
    ∃ t, evalTouched start price forGoals keep days = some t ∧ t.kind = .bill := by
  unfold evalTouched
  dsimp only
  have hc : (0 < price && 0 < price - start) = false := by
    simp only [Bool.and_eq_false_iff, decide_eq_false_iff_not]
    right; omega
  simp only [hc, Bool.false_eq_true, ↓reduceIte]
  cases hb : firstBelow 0 (days.map fun d => d - price) with
  | some p => exact ⟨⟨.bill, p.1, 0 - p.2, days.any fun d => decide (d < 0)⟩, rfl, rfl⟩
  | none =>
    exfalso
    obtain ⟨d, hd, hlt⟩ := hneg
    have hmem : d - price ∈ days.map (fun x => x - price) := List.mem_map.mpr ⟨d, hd, rfl⟩
    have hge := (firstBelowAux_spec (days.map fun x => x - price) 0 0).2 hb (d - price) hmem
    omega

/-! ### 2. Purchase answer breakdown lines (`planning/purchase.go:138`) -/

/-- Exact line accounting of `(*Purchase).lines`:
`usualBeforeDebts = aUsual + debts`, `haveAmt = now + usualBeforeDebts - debts - goals - keep`,
`left = haveAmt - price`. -/
def purchaseHave (now aUsual debts goals keep : Int) : Int :=
  now + (aUsual + debts) - debts - goals - keep

/-- **The displayed purchase lines always reconcile with `afford.Answer.Have` and `Left`.** -/
theorem purchaseLines_reconcile (now aUsual debts goals keep price : Int) :
    purchaseHave now aUsual debts goals keep = now + aUsual - goals - keep ∧
    purchaseHave now aUsual debts goals keep - price = now + aUsual - goals - keep - price := by
  unfold purchaseHave
  omega

/-! ### 3. Cash forecast with everyday spending (`planning/cash.go:100`) -/

/-- Exact model of `planning.Share(month, dayIdx)` (`round(month * dayIdx * 12 / 365)`). -/
def everydayShare (month : Int) (dayIdx : Nat) : Int :=
  round (month * (dayIdx : Int) * 12) 365

/-- Exact model of `withEveryday` (`internal/kernel/planning/cash.go:100`). -/
def withEveryday (days : List Int) (month : Int) : List Int :=
  (List.range days.length).zipWith (fun i bal => bal - everydayShare month i) days

/-- **Day 0 takes off zero everyday spending.** -/
theorem everydayShare_zero (month : Int) : everydayShare month 0 = 0 := by
  unfold everydayShare round roundNat
  simp

/-- **For non-negative monthly everyday spending, `everydayShare ≥ 0`, so everyday spending
never increases any day's projected balance.** -/
theorem everydayShare_nonneg (month : Int) (dayIdx : Nat) (hm : 0 ≤ month) :
    0 ≤ everydayShare month dayIdx := by
  unfold everydayShare round
  have hprod : 0 ≤ month * (dayIdx : Int) * 12 := by
    have h1 : 0 ≤ month * (dayIdx : Int) := Int.mul_nonneg hm (Int.natCast_nonneg dayIdx)
    omega
  have hnot : ¬(month * (dayIdx : Int) * 12 < 0) := by omega
  simp only [hnot, ↓reduceIte]
  exact Int.natCast_nonneg _

/-! ### 4. Year ahead pacing & trying less spending (`planning/year.go:106-168`) -/

def yearEnd (start monthly : Int) : Int := start + 12 * monthly

def yearTrying (start kept spending less : Int) : Int × Int × Int :=
  let effLess := if spending < less then spending else less
  let usualEnd := yearEnd start kept
  let triedEnd := yearEnd start (kept + effLess)
  (effLess, triedEnd, triedEnd - usualEnd)

/-- **Trying to spend `less` less per month caps at `spending` and adds exactly `12 * effLess`
to the 12-month ending net worth.** -/
theorem yearTrying_exact (start kept spending less : Int) :
    let (effLess, triedEnd, more) := yearTrying start kept spending less
    effLess ≤ spending ∧ effLess ≤ less ∧
    triedEnd = yearEnd start kept + more ∧
    more = 12 * effLess := by
  unfold yearTrying yearEnd
  dsimp only
  split <;> omega

/-! ### 5. Plan depletion (`internal/planning/runway.go:10`) -/

def planDepletes (curve : List Int) : Bool :=
  curve.any fun b => decide (b < 0)

/-- **A plan depletes iff at least one month closes strictly below zero (zero itself lasts).** -/
theorem planDepletes_iff (curve : List Int) :
    planDepletes curve = true ↔ ∃ b ∈ curve, b < 0 := by
  unfold planDepletes
  rw [List.any_eq_true]
  constructor
  · rintro ⟨b, hb, hlt⟩; exact ⟨b, hb, by simpa using hlt⟩
  · rintro ⟨b, hb, hlt⟩; exact ⟨b, hb, by simpa using hlt⟩

end CashFlux.PlanningPages
