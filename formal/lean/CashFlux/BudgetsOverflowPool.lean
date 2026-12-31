/-
SPDX-License-Identifier: MIT

Budget rollover modes and shared overflow pool arithmetic:
- 3-way rollover mode (`reset`, `category`, `pool`), unconditional 5-part month-end conservation
  (`leftStays + leftPooled + leftGoes + leftAdded - leftUncovered = leftAll`) and non-negative
  `publicLeft`, overspend netting that caps the pool, single-counting of overlapping
  purchases/bills across modes, and set-aside deduction;
- Signed pool balance, shortfall tracking, chronological safety across future checkpoints,
  blocking draws during shortfall, future-contribution isolation, and subsequent-contribution
  shortfall offset;
- Pool-first + weighted donor cover planning (reusing `CashFlux.Budgets.rounds`, matching
  production `budgeting.CoverSplit`) and legacy ordered helper (`CashFlux.Budgets.pinned`), plus
  atomic draw/undo conservation.

Reuses `CashFlux.Budgets` (`rounds`, `given`, `caps`, `Within`, `pinned`).
Go: internal/kernel/budgets (Wave 1-H3 overflow pool & rollover modes).
-/
import CashFlux.Budgets

namespace CashFlux.BudgetsOverflowPool

/-! ### 1. 3-way rollover mode & disjoint 4-way month-end conservation -/

/-- How a spending budget handles unused allowance when a period ends. -/
inductive RolloverMode where
  | reset
  | category
  | pool
  deriving DecidableEq, Repr

/-- One budget evaluated at month end, with its rollover mode, total limit, unfunded top-up,
and isolation flags. -/
structure EndedBudget where
  mode : RolloverMode
  limit : Int
  topup : Nat
  saving : Bool
  trackingOnly : Bool
  deriving DecidableEq, Repr

/-- Whether a budget participates in spending month-end totals. Saving and tracking-only budgets
are isolated. -/
def EndedBudget.isSpending (b : EndedBudget) : Bool :=
  !b.saving && !b.trackingOnly

/-- One purchase or bill (`spent + paidByTransfer + setAside`), recorded once with flags indicating
which rollover modes include a spending budget tracking it. -/
structure EndedPurchase where
  amount : Int
  inCat : Bool
  inPool : Bool
  inReset : Bool
  deriving DecidableEq, Repr

/-- Total amount charged for a single purchase or bill including transfer-paid and set-aside
parts. -/
def purchaseCharge (spent paidByTransfer setAside : Int) : Int :=
  spent + paidByTransfer + setAside

/-- Sum of limits minus sum of counted charges, each purchase counted at most once. -/
def leftOnce (limits gone : List Int) : Int :=
  limits.sum - gone.sum

/-- What all spending budgets allowed less every purchase tracked by at least one spending budget,
counted once. -/
def leftAll (bs : List EndedBudget) (ps : List EndedPurchase) : Int :=
  leftOnce
    (bs.map fun b => if b.isSpending then b.limit else 0)
    (ps.map fun p => if p.inCat || p.inPool || p.inReset then p.amount else 0)

/-- What `category`-mode spending budgets allowed less purchases tracked by a `category` budget. -/
def leftStays (bs : List EndedBudget) (ps : List EndedPurchase) : Int :=
  leftOnce
    (bs.map fun b => if b.isSpending && b.mode == .category then b.limit else 0)
    (ps.map fun p => if p.inCat then p.amount else 0)

/-- What remains after `category` budgets keep their share, floored at zero. -/
def residual (bs : List EndedBudget) (ps : List EndedPurchase) : Int :=
  max 0 (leftAll bs ps - leftStays bs ps)

/-- Sum of unfunded top-ups across non-`category` spending budgets (`reset` and `pool`). -/
def nonCatTopups (bs : List EndedBudget) : Int :=
  (bs.map fun b => if b.isSpending && b.mode != .category then (b.topup : Int) else 0).sum

/-- Part of `residual` explained by unfunded top-ups on non-`category` budgets. -/
def leftAdded (bs : List EndedBudget) (ps : List EndedPurchase) : Int :=
  min (nonCatTopups bs) (residual bs ps)

/-- Funded portion of `residual` available for the shared overflow pool or next month's income. -/
def fundedResidual (bs : List EndedBudget) (ps : List EndedPurchase) : Int :=
  residual bs ps - leftAdded bs ps

/-- What `category` and `pool` spending budgets allowed together, less purchases tracked by
either mode (counted once). -/
def leftKeepAndPool (bs : List EndedBudget) (ps : List EndedPurchase) : Int :=
  leftOnce
    (bs.map fun b => if b.isSpending && (b.mode == .category || b.mode == .pool) then b.limit else 0)
    (ps.map fun p => if p.inCat || p.inPool then p.amount else 0)

/-- Pool budgets' standalone contribution after subtracting `category` budgets and purchases
already charged to `category`. -/
def poolAfterCat (bs : List EndedBudget) (ps : List EndedPurchase) : Int :=
  leftKeepAndPool bs ps - leftStays bs ps

/-- Sum of unfunded top-ups across `pool`-mode spending budgets. -/
def poolTopups (bs : List EndedBudget) : Int :=
  (bs.map fun b => if b.isSpending && b.mode == .pool then (b.topup : Int) else 0).sum

/-- Funded surplus entering the shared overflow pool, capped by both the pool budgets' own funded
surplus and the household's funded residual. -/
def leftPooled (bs : List EndedBudget) (ps : List EndedPurchase) : Int :=
  min (max 0 (poolAfterCat bs ps - poolTopups bs)) (fundedResidual bs ps)

/-- Funded surplus that rolls into next month's income (`reset` remainder after the pool share). -/
def leftGoes (bs : List EndedBudget) (ps : List EndedPurchase) : Int :=
  fundedResidual bs ps - leftPooled bs ps

/-- Deficit when `category`-mode carry exceeds collective month-end leftover; zero otherwise. -/
def leftUncovered (bs : List EndedBudget) (ps : List EndedPurchase) : Int :=
  max 0 (leftStays bs ps - leftAll bs ps)

/-- Collective non-negative month-end leftover reported publicly by `budgets.API.Closing`. -/
def publicLeft (bs : List EndedBudget) (ps : List EndedPurchase) : Int :=
  max 0 (leftAll bs ps)

private theorem nonCatTopups_nonneg (bs : List EndedBudget) : 0 ≤ nonCatTopups bs := by
  unfold nonCatTopups
  induction bs with
  | nil => simp
  | cons b rest ih =>
    simp only [List.map_cons, List.sum_cons]
    split <;> omega

private theorem poolTopups_nonneg (bs : List EndedBudget) : 0 ≤ poolTopups bs := by
  unfold poolTopups
  induction bs with
  | nil => simp
  | cons b rest ih =>
    simp only [List.map_cons, List.sum_cons]
    split <;> omega

/-- **The remainder after `category` budgets equals non-`category` limits minus purchases tracked
only outside `category`.** -/
theorem leftAll_sub_leftStays (bs : List EndedBudget) (ps : List EndedPurchase) :
    leftAll bs ps - leftStays bs ps =
      leftOnce
        (bs.map fun b => if b.isSpending && b.mode != .category then b.limit else 0)
        (ps.map fun p => if !p.inCat && (p.inPool || p.inReset) then p.amount else 0) := by
  have hb : (bs.map fun b => if b.isSpending then b.limit else 0).sum =
      (bs.map fun b => if b.isSpending && b.mode == .category then b.limit else 0).sum +
      (bs.map fun b => if b.isSpending && b.mode != .category then b.limit else 0).sum := by
    induction bs with
    | nil => simp
    | cons b rest ih =>
      simp only [List.map_cons, List.sum_cons]
      cases b.isSpending <;> cases b.mode <;> simp at ih ⊢ <;> omega
  have hp : (ps.map fun p => if p.inCat || p.inPool || p.inReset then p.amount else 0).sum =
      (ps.map fun p => if p.inCat then p.amount else 0).sum +
      (ps.map fun p => if !p.inCat && (p.inPool || p.inReset) then p.amount else 0).sum := by
    induction ps with
    | nil => simp
    | cons p rest ih =>
      simp only [List.map_cons, List.sum_cons]
      cases p.inCat <;> cases p.inPool <;> cases p.inReset <;> simp at ih ⊢ <;> omega
  unfold leftAll leftStays leftOnce
  omega

/-- **The pool contribution after `category` equals `pool` limits minus purchases tracked by
`pool` and not already charged to `category`.** -/
theorem poolAfterCat_eq (bs : List EndedBudget) (ps : List EndedPurchase) :
    poolAfterCat bs ps =
      leftOnce
        (bs.map fun b => if b.isSpending && b.mode == .pool then b.limit else 0)
        (ps.map fun p => if p.inPool && !p.inCat then p.amount else 0) := by
  have hb : (bs.map fun b => if b.isSpending && (b.mode == .category || b.mode == .pool) then b.limit else 0).sum =
      (bs.map fun b => if b.isSpending && b.mode == .category then b.limit else 0).sum +
      (bs.map fun b => if b.isSpending && b.mode == .pool then b.limit else 0).sum := by
    induction bs with
    | nil => simp
    | cons b rest ih =>
      simp only [List.map_cons, List.sum_cons]
      cases b.isSpending <;> cases b.mode <;> simp at ih ⊢ <;> omega
  have hp : (ps.map fun p => if p.inCat || p.inPool then p.amount else 0).sum =
      (ps.map fun p => if p.inCat then p.amount else 0).sum +
      (ps.map fun p => if p.inPool && !p.inCat then p.amount else 0).sum := by
    induction ps with
    | nil => simp
    | cons p rest ih =>
      simp only [List.map_cons, List.sum_cons]
      cases p.inCat <;> cases p.inPool <;> simp at ih ⊢ <;> omega
  unfold poolAfterCat leftKeepAndPool leftStays leftOnce
  omega

/-- **Saving and tracking-only budgets are isolated from every 4-way month-end quantity.** -/
theorem saving_and_tracking_isolated (b : EndedBudget) (bs : List EndedBudget) (ps : List EndedPurchase)
    (h : b.saving = true ∨ b.trackingOnly = true) :
    leftAll (b :: bs) ps = leftAll bs ps ∧
    leftStays (b :: bs) ps = leftStays bs ps ∧
    leftKeepAndPool (b :: bs) ps = leftKeepAndPool bs ps ∧
    leftPooled (b :: bs) ps = leftPooled bs ps ∧
    leftGoes (b :: bs) ps = leftGoes bs ps ∧
    leftAdded (b :: bs) ps = leftAdded bs ps := by
  have hs : b.isSpending = false := by
    unfold EndedBudget.isSpending
    rcases h with h1 | h2
    · simp [h1]
    · simp [h2]
  have ha : leftAll (b :: bs) ps = leftAll bs ps := by
    unfold leftAll leftOnce; simp [hs]
  have hk : leftStays (b :: bs) ps = leftStays bs ps := by
    unfold leftStays leftOnce; simp [hs]
  have hkp : leftKeepAndPool (b :: bs) ps = leftKeepAndPool bs ps := by
    unfold leftKeepAndPool leftOnce; simp [hs]
  have hn : nonCatTopups (b :: bs) = nonCatTopups bs := by
    unfold nonCatTopups; simp [hs]
  have hp : poolTopups (b :: bs) = poolTopups bs := by
    unfold poolTopups; simp [hs]
  have hres : residual (b :: bs) ps = residual bs ps := by
    unfold residual; rw [ha, hk]
  have hadd : leftAdded (b :: bs) ps = leftAdded bs ps := by
    unfold leftAdded; rw [hn, hres]
  have hfr : fundedResidual (b :: bs) ps = fundedResidual bs ps := by
    unfold fundedResidual; rw [hres, hadd]
  have hpac : poolAfterCat (b :: bs) ps = poolAfterCat bs ps := by
    unfold poolAfterCat; rw [hkp, hk]
  have hpl : leftPooled (b :: bs) ps = leftPooled bs ps := by
    unfold leftPooled; rw [hpac, hp, hfr]
  have hgo : leftGoes (b :: bs) ps = leftGoes bs ps := by
    unfold leftGoes; rw [hfr, hpl]
  exact ⟨ha, hk, hkp, hpl, hgo, hadd⟩

/-- **Unconditional month-end conservation including deficit cases.**
With zero preconditions, `leftStays + leftPooled + leftGoes + leftAdded - leftUncovered = leftAll`. -/
theorem overflow_conservation_unconditional (bs : List EndedBudget) (ps : List EndedPurchase) :
    leftStays bs ps + leftPooled bs ps + leftGoes bs ps + leftAdded bs ps - leftUncovered bs ps =
      leftAll bs ps := by
  have hnt := nonCatTopups_nonneg bs
  have hpt := poolTopups_nonneg bs
  unfold leftUncovered leftGoes leftPooled fundedResidual leftAdded residual
  omega

/-- **Public non-negative leftover equals the non-negative part of the 5-part partition.** -/
theorem publicLeft_eq (bs : List EndedBudget) (ps : List EndedPurchase) :
    publicLeft bs ps =
      max 0 (leftStays bs ps + leftPooled bs ps + leftGoes bs ps + leftAdded bs ps - leftUncovered bs ps) := by
  unfold publicLeft
  rw [overflow_conservation_unconditional]

/-- **Disjoint 4-way month-end conservation.**
1. Pooled, goes, and added parts are all non-negative.
2. `leftPooled ≤ fundedResidual`.
3. When `leftStays ≤ leftAll` (`leftUncovered = 0`), the four parts add up exactly to `leftAll`.
4. When `leftAll ≤ leftStays`, pooled, goes, and added are all zero. -/
theorem overflow_conservation (bs : List EndedBudget) (ps : List EndedPurchase) :
    (0 ≤ leftPooled bs ps ∧ 0 ≤ leftGoes bs ps ∧ 0 ≤ leftAdded bs ps) ∧
    leftPooled bs ps ≤ fundedResidual bs ps ∧
    (leftStays bs ps ≤ leftAll bs ps →
      leftStays bs ps + leftPooled bs ps + leftGoes bs ps + leftAdded bs ps = leftAll bs ps) ∧
    (leftAll bs ps ≤ leftStays bs ps →
      leftPooled bs ps = 0 ∧ leftGoes bs ps = 0 ∧ leftAdded bs ps = 0) := by
  have hnt := nonCatTopups_nonneg bs
  have hpt := poolTopups_nonneg bs
  have hunc := overflow_conservation_unconditional bs ps
  refine ⟨?_, ?_, ?_, ?_⟩
  · unfold leftGoes leftPooled fundedResidual leftAdded residual; omega
  · unfold leftPooled fundedResidual leftAdded residual; omega
  · intro hle
    have hz : leftUncovered bs ps = 0 := by unfold leftUncovered; omega
    omega
  · intro hge
    unfold leftGoes leftPooled fundedResidual leftAdded residual; omega

/-- **Concrete deficit case: category carry exceeds collective leftover.**
With `leftStays = 98` and `leftAll = 74`, `leftUncovered = 24`, while `leftPooled = leftGoes =
leftAdded = 0` and `98 + 0 + 0 + 0 - 24 = 74`. -/
theorem overflow_deficit_concrete :
    let bs : List EndedBudget :=
      [⟨.category, 98, 0, false, false⟩, ⟨.pool, 10, 0, false, false⟩, ⟨.reset, 10, 0, false, false⟩]
    let ps : List EndedPurchase := [⟨44, false, true, false⟩]
    leftStays bs ps = 98 ∧
    leftAll bs ps = 74 ∧
    leftUncovered bs ps = 24 ∧
    leftPooled bs ps = 0 ∧
    leftGoes bs ps = 0 ∧
    leftAdded bs ps = 0 ∧
    publicLeft bs ps = 74 ∧
    leftStays bs ps + leftPooled bs ps + leftGoes bs ps + leftAdded bs ps - leftUncovered bs ps =
      leftAll bs ps := by
  decide

/-- **Overspending caps the overflow pool (concrete + general).**
If Groceries (`pool`) has $100 left and Fuel (`reset`) is $80 over, then only $20 enters the
pool and $0 goes to next month (never $100). Generally, whenever net non-pool spending pulls
`fundedResidual` below the pool budgets' own funded surplus, `leftPooled` equals `fundedResidual`
and `leftGoes = 0`. -/
theorem overflow_overspend_caps_pool :
    (let bs : List EndedBudget := [⟨.pool, 10000, 0, false, false⟩, ⟨.reset, 10000, 0, false, false⟩]
     let ps : List EndedPurchase := [⟨18000, false, false, true⟩]
     leftPooled bs ps = 2000 ∧ leftGoes bs ps = 0 ∧ leftPooled bs ps ≠ 10000) ∧
    (∀ (bs : List EndedBudget) (ps : List EndedPurchase),
      fundedResidual bs ps < poolAfterCat bs ps - poolTopups bs →
      leftPooled bs ps = fundedResidual bs ps ∧
      leftPooled bs ps < poolAfterCat bs ps - poolTopups bs ∧
      leftGoes bs ps = 0) := by
  refine ⟨by decide, ?_⟩
  intro bs ps hcap
  have hnt := nonCatTopups_nonneg bs
  unfold leftGoes leftPooled
  omega

/-- **Overlapping purchases are charged once.**
Two $100 budgets — one `pool`, one `reset` — tracking the same $80 purchase yield `leftPooled = 20`,
`leftGoes = 100`, `leftAll = 120`, and `20 + 100 = 120` (never double-subtracting the $80). -/
theorem overflow_overlap_charged_once :
    let bs : List EndedBudget := [⟨.pool, 10000, 0, false, false⟩, ⟨.reset, 10000, 0, false, false⟩]
    let ps : List EndedPurchase := [⟨8000, false, true, true⟩]
    leftPooled bs ps = 2000 ∧
    leftGoes bs ps = 10000 ∧
    leftAll bs ps = 12000 ∧
    leftPooled bs ps + leftGoes bs ps = leftAll bs ps := by
  decide

/-- **Set-aside reduces what enters the overflow pool.**
A $120 `pool` budget with $30 spent, $20 paid by transfer, and $40 set aside contributes exactly
$30 into the pool (never $70). -/
theorem overflow_setaside_reduces_pool :
    (let bs : List EndedBudget := [⟨.pool, 12000, 0, false, false⟩]
     let ps : List EndedPurchase := [⟨purchaseCharge 3000 2000 4000, false, true, false⟩]
     let psNoSetAside : List EndedPurchase := [⟨purchaseCharge 3000 2000 0, false, true, false⟩]
     leftPooled bs ps = 3000 ∧ leftPooled bs psNoSetAside = 7000 ∧ leftPooled bs ps ≠ 7000) ∧
    (∀ (limit spent paidByTransfer setAside : Int),
      0 ≤ setAside →
      let bs : List EndedBudget := [⟨.pool, limit, 0, false, false⟩]
      let psWith : List EndedPurchase := [⟨purchaseCharge spent paidByTransfer setAside, false, true, false⟩]
      let psWithout : List EndedPurchase := [⟨purchaseCharge spent paidByTransfer 0, false, true, false⟩]
      leftPooled bs psWith ≤ leftPooled bs psWithout) := by
  refine ⟨by decide, ?_⟩
  intro limit spent paidByTransfer setAside hs
  simp only [leftPooled, poolAfterCat, leftKeepAndPool, leftStays, poolTopups, fundedResidual,
    residual, leftAdded, nonCatTopups, leftAll, leftOnce, purchaseCharge, EndedBudget.isSpending,
    List.map_cons, List.map_nil, List.sum_cons, List.sum_nil,
    Bool.not_false, Bool.and_self, Bool.false_or, Bool.or_false,
    Bool.false_eq_true, ↓reduceIte, beq_self_eq_true,
    Int.natCast_zero, Int.add_zero, Int.sub_zero]
  omega

/-! ### 2. Signed pool balance, shortfall, and chronological safety -/

/-- Sum of `(day, amount)` events settling on or before `asOf`. -/
def eventsUpTo (evts : List (Nat × Nat)) (asOf : Nat) : Int :=
  (evts.map fun e => if e.1 ≤ asOf then (e.2 : Int) else 0).sum

/-- Signed pool balance at `asOf`: opening balance plus settled contributions minus draws. -/
def signedBalance (opening : Int) (contribs draws : List (Nat × Nat)) (asOf : Nat) : Int :=
  opening + eventsUpTo contribs asOf - eventsUpTo draws asOf

/-- Minimum signed balance across `fromDay` and every checkpoint `t ≥ fromDay`. -/
def minFutureBalance (opening : Int) (contribs draws : List (Nat × Nat))
    (fromDay : Nat) (checkpoints : List Nat) : Int :=
  (checkpoints.filter (fun t => fromDay ≤ t)).foldl
    (fun acc t => min acc (signedBalance opening contribs draws t))
    (signedBalance opening contribs draws fromDay)

/-- Chronologically safe amount available to draw on `day`, protecting every future checkpoint
from dropping below zero. -/
def availableAt (opening : Int) (contribs draws : List (Nat × Nat))
    (day : Nat) (checkpoints : List Nat) : Nat :=
  (max 0 (min (signedBalance opening contribs draws day)
              (minFutureBalance opening contribs draws day checkpoints))).toNat

/-- Non-negative shortfall magnitude at `day` when `signedBalance < 0`. -/
def shortfallAt (opening : Int) (contribs draws : List (Nat × Nat)) (day : Nat) : Nat :=
  (max 0 (-signedBalance opening contribs draws day)).toNat

private theorem foldl_min_le_init (f : Nat → Int) (ts : List Nat) (init : Int) :
    ts.foldl (fun acc t => min acc (f t)) init ≤ init := by
  induction ts generalizing init with
  | nil => simp only [List.foldl_nil]; omega
  | cons t rest ih =>
    simp only [List.foldl_cons]
    have h := ih (min init (f t))
    omega

private theorem foldl_min_le_mem (f : Nat → Int) (ts : List Nat) (init : Int) (x : Nat)
    (hx : x ∈ ts) : ts.foldl (fun acc t => min acc (f t)) init ≤ f x := by
  induction ts generalizing init with
  | nil => simp at hx
  | cons t rest ih =>
    simp only [List.foldl_cons]
    rcases List.mem_cons.mp hx with rfl | hrest
    · have h := foldl_min_le_init f rest (min init (f x))
      omega
    · exact ih (min init (f t)) hrest

private theorem signedBalance_cons_draw (opening : Int) (contribs draws : List (Nat × Nat))
    (day d t : Nat) :
    signedBalance opening contribs ((day, d) :: draws) t =
      if day ≤ t then signedBalance opening contribs draws t - (d : Int)
      else signedBalance opening contribs draws t := by
  unfold signedBalance eventsUpTo
  simp only [List.map_cons, List.sum_cons]
  split <;> omega

private theorem signedBalance_cons_contrib (opening : Int) (contribs draws : List (Nat × Nat))
    (day amt t : Nat) :
    signedBalance opening ((day, amt) :: contribs) draws t =
      if day ≤ t then signedBalance opening contribs draws t + (amt : Int)
      else signedBalance opening contribs draws t := by
  unfold signedBalance eventsUpTo
  simp only [List.map_cons, List.sum_cons]
  split <;> omega

/-- **Signed balance splits cleanly into non-negative headroom and shortfall.** -/
theorem signedBalance_partition (opening : Int) (contribs draws : List (Nat × Nat)) (day : Nat) :
    max 0 (signedBalance opening contribs draws day) - (shortfallAt opening contribs draws day : Int) =
      signedBalance opening contribs draws day := by
  unfold shortfallAt
  omega

/-- **A chronologically safe draw preserves non-negative history.**
If `0 < d ≤ availableAt opening contribs draws day checkpoints`, adding draw `(day, d)` leaves
`signedBalance ≥ 0` on `day` and at every checkpoint `t ≥ day`, and leaves every day before `day`
unchanged. -/
theorem draw_preserves_nonneg_history (opening : Int) (contribs draws : List (Nat × Nat))
    (day d : Nat) (checkpoints : List Nat)
    (hpos : 0 < d) (hd : d ≤ availableAt opening contribs draws day checkpoints) :
    0 ≤ signedBalance opening contribs ((day, d) :: draws) day ∧
    (∀ t ∈ checkpoints, day ≤ t → 0 ≤ signedBalance opening contribs ((day, d) :: draws) t) ∧
    (∀ t, t < day →
      signedBalance opening contribs ((day, d) :: draws) t =
      signedBalance opening contribs draws t) := by
  unfold availableAt minFutureBalance at hd
  have hday : (d : Int) ≤ signedBalance opening contribs draws day := by omega
  have hmin : (d : Int) ≤
      (checkpoints.filter (fun t => day ≤ t)).foldl
        (fun acc t => min acc (signedBalance opening contribs draws t))
        (signedBalance opening contribs draws day) := by omega
  refine ⟨?_, ?_, ?_⟩
  · rw [signedBalance_cons_draw]; simp only [Nat.le_refl, ↓reduceIte]; omega
  · intro t ht hge
    have hmem : t ∈ checkpoints.filter (fun x => day ≤ x) := by
      simp [List.mem_filter, ht, hge]
    have hle := foldl_min_le_mem (signedBalance opening contribs draws)
      (checkpoints.filter (fun x => day ≤ x))
      (signedBalance opening contribs draws day) t hmem
    rw [signedBalance_cons_draw]
    simp only [hge, ↓reduceIte]
    omega
  · intro t hlt
    rw [signedBalance_cons_draw]
    have hnot : ¬ day ≤ t := by omega
    simp only [hnot, ↓reduceIte]

/-- **A negative pool balance blocks every draw and records a positive shortfall.** -/
theorem shortfall_blocks_draw (opening : Int) (contribs draws : List (Nat × Nat))
    (day : Nat) (checkpoints : List Nat)
    (hneg : signedBalance opening contribs draws day < 0) :
    availableAt opening contribs draws day checkpoints = 0 ∧
    0 < shortfallAt opening contribs draws day := by
  unfold availableAt shortfallAt
  omega

/-- **A future contribution cannot fund an earlier draw.**
Adding a contribution at `t2 > day` leaves `signedBalance` at `day` unchanged, and can never
raise `availableAt` above the day's own balance. -/
theorem future_contrib_cannot_fund_earlier_draw (opening : Int) (contribs draws : List (Nat × Nat))
    (day t2 amt : Nat) (checkpoints : List Nat) (hfut : day < t2) :
    signedBalance opening ((t2, amt) :: contribs) draws day =
      signedBalance opening contribs draws day ∧
    (availableAt opening ((t2, amt) :: contribs) draws day checkpoints : Int) ≤
      max 0 (signedBalance opening contribs draws day) := by
  have heq : signedBalance opening ((t2, amt) :: contribs) draws day =
      signedBalance opening contribs draws day := by
    rw [signedBalance_cons_contrib]
    have hnot : ¬ t2 ≤ day := by omega
    simp [hnot]
  refine ⟨heq, ?_⟩
  unfold availableAt
  rw [heq]
  omega

/-- **A subsequent contribution offsets a prior shortfall instead of discarding it.**
If the balance is `-50` on day 1 and day 2 contributes `+80`, the balance on day 2 is `+30`
(never `+80`). Generally, adding `(day2, amt)` on top of `bal1` produces `bal1 + amt`. -/
theorem subsequent_contrib_offsets_shortfall :
    (signedBalance (-5000) [(2, 8000)] [] 1 = -5000 ∧
     shortfallAt (-5000) [(2, 8000)] [] 1 = 5000 ∧
     signedBalance (-5000) [(2, 8000)] [] 2 = 3000 ∧
     signedBalance (-5000) [(2, 8000)] [] 2 ≠ 8000 ∧
     shortfallAt (-5000) [(2, 8000)] [] 2 = 0) ∧
    (∀ (opening : Int) (contribs draws : List (Nat × Nat)) (amt : Nat),
      signedBalance opening contribs draws 1 = -5000 →
      signedBalance opening ((2, amt) :: contribs) draws 1 = -5000 ∧
      signedBalance opening ((2, amt) :: contribs) draws 2 =
        signedBalance opening contribs draws 2 + (amt : Int)) := by
  refine ⟨by decide, ?_⟩
  intro opening contribs draws amt h1
  constructor
  · rw [signedBalance_cons_contrib]
    simp [h1]
  · rw [signedBalance_cons_contrib]
    simp

/-! ### 3. Pool-first + weighted donor cover planning & atomic undo -/

/-- Cover `need` by drawing from the shared overflow pool first (`min need poolAvail`), then
splitting any remainder across weighted donor sources using `CashFlux.Budgets.rounds` (matching
production `budgeting.CoverSplit`), and reporting any remaining shortfall `short`. -/
def poolFirstWeightedCover (need poolAvail : Nat) (sources : List Budgets.Source) :
    Nat × List Budgets.Source × Nat :=
  let poolDraw := min need poolAvail
  let rem := need - poolDraw
  let after := Budgets.rounds (sources.length + 1) rem sources
  let short := rem - (Budgets.given after - Budgets.given sources)
  (poolDraw, after, short)

private theorem openCount_le_length (l : List Budgets.Source) : Budgets.openCount l ≤ l.length := by
  unfold Budgets.openCount
  exact List.countP_le_length

private theorem given_eq_zero_of_all_zero :
    ∀ (l : List Budgets.Source), (∀ s ∈ l, s.given = 0) → Budgets.given l = 0
  | [], _ => rfl
  | s :: rest, h => by
    rw [Budgets.given_cons, h s List.mem_cons_self,
      given_eq_zero_of_all_zero rest (fun x hx => h x (List.mem_cons_of_mem _ hx))]

/-- **Weighted pool-first cover respects pool bounds and every donor cap** when donors start at
`given = 0`. -/
theorem poolFirstWeightedCover_within (need poolAvail : Nat) (sources : List Budgets.Source)
    (hzero : ∀ s ∈ sources, s.given = 0) :
    let (poolDraw, after, _) := poolFirstWeightedCover need poolAvail sources
    poolDraw ≤ poolAvail ∧ poolDraw ≤ need ∧ Budgets.Within after := by
  unfold poolFirstWeightedCover
  dsimp only
  have hw : Budgets.Within sources := by
    intro s hs
    have := hzero s hs
    omega
  exact ⟨Nat.min_le_right .., Nat.min_le_left ..,
    Budgets.rounds_within (sources.length + 1) (need - min need poolAvail) sources hw⟩

/-- **Weighted pool-first cover conserves `need`, maximizes funded coverage, and respects pool bounds.**
When every donor starts at `given = 0`:
1. `poolDraw ≤ poolAvail` and `poolDraw ≤ need`.
2. `poolDraw + Budgets.given after + short = need`.
3. `poolDraw + Budgets.given after = min need (poolAvail + Budgets.caps sources)`.
4. `short = 0 ↔ need ≤ poolAvail + Budgets.caps sources`. -/
theorem poolFirstWeightedCover_exact (need poolAvail : Nat) (sources : List Budgets.Source)
    (hzero : ∀ s ∈ sources, s.given = 0) :
    let (poolDraw, after, short) := poolFirstWeightedCover need poolAvail sources
    poolDraw ≤ poolAvail ∧
    poolDraw ≤ need ∧
    poolDraw + Budgets.given after + short = need ∧
    poolDraw + Budgets.given after = min need (poolAvail + Budgets.caps sources) ∧
    (short = 0 ↔ need ≤ poolAvail + Budgets.caps sources) := by
  unfold poolFirstWeightedCover
  dsimp only
  have hw : Budgets.Within sources := by
    intro s hs
    have := hzero s hs
    omega
  have hg0 : Budgets.given sources = 0 := given_eq_zero_of_all_zero sources hzero
  have hopen : Budgets.openCount sources < sources.length + 1 :=
    Nat.lt_succ_of_le (openCount_le_length sources)
  have hrounds := Budgets.rounds_given (sources.length + 1) (need - min need poolAvail) sources hw hopen
  rw [hg0, Nat.zero_add] at hrounds
  rw [hg0, Nat.sub_zero]
  refine ⟨Nat.min_le_right .., Nat.min_le_left .., ?_, ?_, ?_⟩ <;> omega

/-- Cover `need` by drawing from the shared overflow pool first (`min need poolAvail`), then
splitting any remainder across `donors` in order (reusing `Budgets.pinned`), and reporting any
remaining shortfall `short`. -/
def coverWithPool (need poolAvail : Nat) (donors : List Nat) : Nat × List Nat × Nat :=
  let poolDraw := min need poolAvail
  let rem := need - poolDraw
  let gives := Budgets.pinned rem donors
  let short := rem - gives.sum
  (poolDraw, gives, short)

private theorem pinned_length (caps : List Nat) : ∀ r, (Budgets.pinned r caps).length = caps.length := by
  induction caps with
  | nil => intro r; rfl
  | cons c rest ih => intro r; simp [Budgets.pinned, ih]

private theorem pinned_le_caps (caps : List Nat) :
    ∀ (r i g cap : Nat),
      (Budgets.pinned r caps)[i]? = some g → caps[i]? = some cap → g ≤ cap := by
  induction caps with
  | nil => intro r i g cap _ hc; simp at hc
  | cons c rest ih =>
    intro r i g cap hg hc
    cases i with
    | zero =>
      simp only [Budgets.pinned, List.getElem?_cons_zero, Option.some.injEq] at hg hc
      omega
    | succ k =>
      simp only [Budgets.pinned, List.getElem?_cons_succ] at hg hc
      exact ih (r - min c r) k g cap hg hc

/-- **Pool-first + donor cover conserves the need and respects every cap.**
1. `poolDraw ≤ poolAvail`.
2. `gives.length = donors.length` and every `gives[i] ≤ donors[i]`.
3. `poolDraw + gives.sum + short = need`.
4. `short = 0 ↔ need ≤ poolAvail + donors.sum`. -/
theorem coverWithPool_conserves (need poolAvail : Nat) (donors : List Nat) :
    let (poolDraw, gives, short) := coverWithPool need poolAvail donors
    poolDraw ≤ poolAvail ∧
    gives.length = donors.length ∧
    (∀ (i g cap : Nat), gives[i]? = some g → donors[i]? = some cap → g ≤ cap) ∧
    poolDraw + gives.sum + short = need ∧
    (short = 0 ↔ need ≤ poolAvail + donors.sum) := by
  unfold coverWithPool
  dsimp only
  have hsum := Budgets.pinned_total donors (need - min need poolAvail)
  refine ⟨Nat.min_le_right .., pinned_length donors _, ?_, ?_, ?_⟩
  · intro i g cap hg hc
    exact pinned_le_caps donors (need - min need poolAvail) i g cap hg hc
  · omega
  · omega

/-- Coupled pool balance and destination budget limit for a single draw. -/
structure PoolDestState where
  poolBal : Int
  destLimit : Int
  deriving DecidableEq, Repr

/-- Apply a draw of `d` atomically from the pool to a destination budget. -/
def applyPoolDraw (d : Nat) (st : PoolDestState) : PoolDestState :=
  ⟨st.poolBal - (d : Int), st.destLimit + (d : Int)⟩

/-- Undo a draw of `d` atomically, returning `d` from the destination budget to the pool. -/
def undoPoolDraw (d : Nat) (st : PoolDestState) : PoolDestState :=
  ⟨st.poolBal + (d : Int), st.destLimit - (d : Int)⟩

/-- **Atomic pool draw conserves total capacity and undoes identically.** -/
theorem poolDraw_undo_exact (d : Nat) (st : PoolDestState) :
    (applyPoolDraw d st).poolBal + (applyPoolDraw d st).destLimit = st.poolBal + st.destLimit ∧
    undoPoolDraw d (applyPoolDraw d st) = st ∧
    applyPoolDraw d (undoPoolDraw d st) = st ∧
    ((d : Int) ≤ st.poolBal → 0 ≤ (applyPoolDraw d st).poolBal) := by
  cases st
  unfold applyPoolDraw undoPoolDraw
  refine ⟨by simp only; omega, ?_, ?_, by simp only; omega⟩ <;> (simp only; congr 1 <;> omega)

end CashFlux.BudgetsOverflowPool
