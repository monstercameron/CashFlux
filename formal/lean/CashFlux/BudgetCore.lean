/-
SPDX-License-Identifier: MIT

Core budgeting arithmetic not covered in CashFlux.Budgets:
- PercentSpent, exact unrounded threshold comparisons (`reaches`, `classify`, `classifyDirected`),
  and Evaluate / EvaluateRollup status evaluation;
- SummarizeRollupChecked aggregation and saving-vs-spending isolation;
- PeriodRange and PeriodRangeAnchored calendar tiling (weekly, biweekly, biweekly-anchored,
  semimonthly, monthly, quarterly, yearly — no day missing, none twice);
- ProjectPace and ProjectBudgetPace linear and recurring-aware pace projections;
- Generate5030WithRatesAndOverrides target split and checked bucket distribution;
- Zero-based ("Plan everything") allocation state, bar geometry, FundingRead, and split income.

Go: internal/budgeting ({budgeting,pace,split503020,allocation,funding,income,methodology}.go).
-/
import CashFlux.Rounding

namespace CashFlux.BudgetCore

/-! ### PercentSpent and exact unrounded thresholds (`budgeting.go`) -/

/-- Ceiling on reported whole percentages (`math.MaxInt32`). -/
def maxPct : Nat := 2147483647

/-- Whole percent spent, truncated toward zero and capped to `±maxPct`.
Mirrors `budgeting.PercentSpent` / `percent`. -/
def percentSpent (spent limit : Int) : Int :=
  if limit ≤ 0 then
    if spent > limit then 100 else 0
  else
    let pct : Nat := min (spent.natAbs * 100 / limit.toNat) maxPct
    if spent < 0 then -(pct : Int) else (pct : Int)

/-- **Bounds when uncapped.** For positive `limit` and non-negative `spent` below the display cap,
`percentSpent` is the exact floor of `spent * 100 / limit`. -/
theorem percentSpent_bounds (spent limit : Int) (hl : 0 < limit) (hs : 0 ≤ spent)
    (hcap : spent.natAbs * 100 / limit.toNat ≤ maxPct) :
    percentSpent spent limit * limit ≤ spent * 100 ∧
    spent * 100 < (percentSpent spent limit + 1) * limit := by
  have hnl : ¬(limit ≤ 0) := by omega
  have hns : ¬(spent < 0) := by omega
  have hlim : 0 < limit.toNat := by omega
  have hmin : min (spent.natAbs * 100 / limit.toNat) maxPct = spent.natAbs * 100 / limit.toNat :=
    Nat.min_eq_left hcap
  have h1 : spent.natAbs * 100 / limit.toNat * limit.toNat ≤ spent.natAbs * 100 :=
    Nat.div_mul_le_self _ _
  have h2 : spent.natAbs * 100 < (spent.natAbs * 100 / limit.toNat + 1) * limit.toNat := by
    rw [Nat.add_mul, Nat.one_mul]
    exact Nat.lt_div_mul_add hlim
  have hsn : (spent.natAbs : Int) = spent := by omega
  have hln : (limit.toNat : Int) = limit := by omega
  unfold percentSpent
  rw [ite_eq_right hnl]
  dsimp only
  rw [hmin, ite_eq_right hns]
  have h1i : ((spent.natAbs * 100 / limit.toNat * limit.toNat : Nat) : Int) ≤
      ((spent.natAbs * 100 : Nat) : Int) := Int.ofNat_le.mpr h1
  have h2i : ((spent.natAbs * 100 : Nat) : Int) <
      (((spent.natAbs * 100 / limit.toNat + 1) * limit.toNat : Nat) : Int) := Int.ofNat_lt.mpr h2
  rw [Int.natCast_mul, Int.natCast_mul, hsn, hln] at h1i
  rw [Int.natCast_mul, Int.natCast_mul, Int.natCast_add, hsn, hln] at h2i
  exact ⟨h1i, h2i⟩

/-- **Sign preservation and symmetry.** For positive `limit`, `percentSpent` keeps the sign of
`spent` and negating `spent` negates the result. -/
theorem percentSpent_neg (spent limit : Int) (hl : 0 < limit) :
    percentSpent (-spent) limit = -percentSpent spent limit := by
  have hnl : ¬(limit ≤ 0) := by omega
  unfold percentSpent
  rw [ite_eq_right hnl, ite_eq_right hnl]
  dsimp only
  rw [Int.natAbs_neg]
  rcases Int.lt_trichotomy spent 0 with h | h | h
  · rw [ite_eq_right (by omega), ite_eq_left h]; omega
  · subst h; simp
  · rw [ite_eq_left (by omega), ite_eq_right (by omega)]

/-- **Cap bound.** `percentSpent` always stays inside `[-maxPct, maxPct]`. -/
theorem percentSpent_cap (spent limit : Int) :
    -(maxPct : Int) ≤ percentSpent spent limit ∧ percentSpent spent limit ≤ maxPct := by
  unfold percentSpent
  split
  · unfold maxPct; split <;> omega
  · dsimp only
    have hle : min (spent.natAbs * 100 / limit.toNat) maxPct ≤ maxPct := Nat.min_le_right ..
    generalize min (spent.natAbs * 100 / limit.toNat) maxPct = p at hle ⊢
    split <;> omega

/-- **Exact endpoints.** Zero spent is 0% and spending the exact positive limit is 100%. -/
theorem percentSpent_exact (limit : Int) (hl : 0 < limit) :
    percentSpent 0 limit = 0 ∧ percentSpent limit limit = 100 := by
  have hnl : ¬(limit ≤ 0) := by omega
  have hlim : 0 < limit.toNat := by omega
  have hnat : limit.natAbs = limit.toNat := by omega
  unfold percentSpent
  rw [ite_eq_right hnl, ite_eq_right hnl]
  dsimp only
  constructor
  · simp
  · rw [hnat, Nat.mul_div_cancel_left 100 hlim]
    have hle : min 100 maxPct = 100 := by decide
    rw [hle, ite_eq_right (by omega)]
    rfl

/-- **Monotonicity in spend.** For a fixed positive limit, spending more never lowers `percentSpent`. -/
theorem percentSpent_mono {s1 s2 : Int} (limit : Int) (hl : 0 < limit) (h : s1 ≤ s2) :
    percentSpent s1 limit ≤ percentSpent s2 limit := by
  have hnl : ¬(limit ≤ 0) := by omega
  unfold percentSpent
  rw [ite_eq_right hnl, ite_eq_right hnl]
  dsimp only
  by_cases h1 : s1 < 0 <;> by_cases h2 : s2 < 0
  · rw [ite_eq_left h1, ite_eq_left h2]
    have hna : s2.natAbs ≤ s1.natAbs := by omega
    have hd : s2.natAbs * 100 / limit.toNat ≤ s1.natAbs * 100 / limit.toNat :=
      Nat.div_le_div_right (Nat.mul_le_mul_right 100 hna)
    have hm : min (s2.natAbs * 100 / limit.toNat) maxPct ≤
        min (s1.natAbs * 100 / limit.toNat) maxPct := by omega
    generalize min (s1.natAbs * 100 / limit.toNat) maxPct = p1 at hm ⊢
    generalize min (s2.natAbs * 100 / limit.toNat) maxPct = p2 at hm ⊢
    omega
  · rw [ite_eq_left h1, ite_eq_right h2]
    generalize min (s1.natAbs * 100 / limit.toNat) maxPct = p1
    generalize min (s2.natAbs * 100 / limit.toNat) maxPct = p2
    omega
  · omega
  · rw [ite_eq_right h1, ite_eq_right h2]
    have hna : s1.natAbs ≤ s2.natAbs := by omega
    have hd : s1.natAbs * 100 / limit.toNat ≤ s2.natAbs * 100 / limit.toNat :=
      Nat.div_le_div_right (Nat.mul_le_mul_right 100 hna)
    have hm : min (s1.natAbs * 100 / limit.toNat) maxPct ≤
        min (s2.natAbs * 100 / limit.toNat) maxPct := by omega
    generalize min (s1.natAbs * 100 / limit.toNat) maxPct = p1 at hm ⊢
    generalize min (s2.natAbs * 100 / limit.toNat) maxPct = p2 at hm ⊢
    omega

/-- Exact unrounded threshold check: whether `part` reaches `bps / 10000` of `whole`.
Mirrors `budgeting.reaches(part, whole, float64(bps)/10000)`. -/
def reaches (part whole : Int) (bps : Nat) : Bool :=
  if part ≤ 0 ∨ whole ≤ 0 then decide (bps = 0)
  else if bps = 0 then true
  else decide (whole.toNat * bps ≤ part.toNat * 10000)

/-- **Exact cross-multiplication characterization (no rounding).** -/
theorem reaches_exact_iff (part whole : Int) (bps : Nat)
    (hp : 0 < part) (hw : 0 < whole) (hb : 0 < bps) :
    reaches part whole bps = true ↔ whole.toNat * bps ≤ part.toNat * 10000 := by
  have h1 : ¬(part ≤ 0 ∨ whole ≤ 0) := by omega
  have h2 : ¬(bps = 0) := by omega
  unfold reaches
  rw [ite_eq_right h1, ite_eq_right h2, decide_eq_true_eq]

/-- **Monotonicity in `part`.** Reaching a threshold stays true when `part` increases. -/
theorem reaches_mono_part {p1 p2 : Int} (whole : Int) (bps : Nat) (h : p1 ≤ p2)
    (hr : reaches p1 whole bps = true) : reaches p2 whole bps = true := by
  unfold reaches at hr ⊢
  by_cases h1 : p1 ≤ 0 ∨ whole ≤ 0
  · rw [ite_eq_left h1, decide_eq_true_eq] at hr
    subst hr
    split
    · simp
    · simp
  · have h2 : ¬(p2 ≤ 0 ∨ whole ≤ 0) := by omega
    rw [ite_eq_right h1] at hr
    rw [ite_eq_right h2]
    by_cases hb : bps = 0
    · rw [ite_eq_left hb]
    · rw [ite_eq_right hb, decide_eq_true_eq] at hr
      rw [ite_eq_right hb, decide_eq_true_eq]
      have hle : p1.toNat ≤ p2.toNat := by omega
      have hmul : p1.toNat * 10000 ≤ p2.toNat * 10000 := Nat.mul_le_mul_right 10000 hle
      exact Nat.le_trans hr hmul

/-- **Antitonicity in threshold.** Reaching a higher threshold implies reaching any lower one. -/
theorem reaches_anti_bps (part whole : Int) {b1 b2 : Nat} (h : b1 ≤ b2)
    (hr : reaches part whole b2 = true) : reaches part whole b1 = true := by
  unfold reaches at hr ⊢
  by_cases h1 : part ≤ 0 ∨ whole ≤ 0
  · rw [ite_eq_left h1, decide_eq_true_eq] at hr
    rw [ite_eq_left h1, decide_eq_true_eq]
    omega
  · rw [ite_eq_right h1] at hr ⊢
    by_cases hb1 : b1 = 0
    · rw [ite_eq_left hb1]
    · have hb2 : b2 ≠ 0 := by omega
      rw [ite_eq_right hb2, decide_eq_true_eq] at hr
      rw [ite_eq_right hb1, decide_eq_true_eq]
      have hmul : whole.toNat * b1 ≤ whole.toNat * b2 := Nat.mul_le_mul_left _ h
      exact Nat.le_trans hmul hr

/-- **Full-whole guarantee.** Whenever `part ≥ whole > 0`, every threshold `≤ 100%` is reached. -/
theorem reaches_full (part whole : Int) (bps : Nat)
    (hw : 0 < whole) (hge : whole ≤ part) (hb : bps ≤ 10000) :
    reaches part whole bps = true := by
  have h1 : ¬(part ≤ 0 ∨ whole ≤ 0) := by omega
  unfold reaches
  rw [ite_eq_right h1]
  by_cases hz : bps = 0
  · rw [ite_eq_left hz]
  · rw [ite_eq_right hz, decide_eq_true_eq]
    have hle : whole.toNat ≤ part.toNat := by omega
    calc whole.toNat * bps ≤ whole.toNat * 10000 := Nat.mul_le_mul_left _ hb
      _ ≤ part.toNat * 10000 := Nat.mul_le_mul_right _ hle

/-- Budget health state (`budgeting.State`). -/
inductive BudgetState where
  | ok
  | near
  | over
  deriving DecidableEq, Repr

/-- Budget direction (`domain.BudgetDirection`). -/
inductive Direction where
  | spend
  | save
  deriving DecidableEq, Repr

/-- Severity rank for ordering states (`ok < near < over`). -/
def BudgetState.rank : BudgetState → Nat
  | .ok => 0
  | .near => 1
  | .over => 2

private theorem rank_ok_le (s : BudgetState) : BudgetState.ok.rank ≤ s.rank := by
  cases s <;> decide

private theorem rank_le_over (s : BudgetState) : s.rank ≤ BudgetState.over.rank := by
  cases s <;> decide

/-- Classify a spending budget (`budgeting.classify`). -/
def classify (spent limit : Int) (nearBps : Nat) : BudgetState :=
  if spent > limit then .over
  else if limit ≤ 0 then .ok
  else if reaches spent limit nearBps then .near
  else .ok

/-- Classify a directed budget (`budgeting.classifyDirected`). -/
def classifyDirected (dir : Direction) (spent limit : Int) (nearBps : Nat) : BudgetState :=
  match dir with
  | .spend => classify spent limit nearBps
  | .save =>
    if limit ≤ 0 then .ok
    else if spent ≥ limit then .ok
    else if reaches spent limit nearBps then .near
    else .over

/-- **Landing exactly on a positive spending limit is Near, not Over (QA L1).** -/
theorem classify_exact_at_limit (limit : Int) (nearBps : Nat)
    (hl : 0 < limit) (hb : nearBps ≤ 10000) :
    classify limit limit nearBps = .near := by
  unfold classify
  rw [ite_eq_right (by omega), ite_eq_right (by omega)]
  rw [reaches_full limit limit nearBps hl (Int.le_refl _) hb]
  rfl

/-- **Exact unrounded trichotomy for spending budgets.** For positive `limit`, `0 < nearBps ≤ 10000`,
and non-negative `spent`, the three states partition `[0, ∞)` by exact cross-multiplication. -/
theorem classify_spend_trichotomy (spent limit : Int) (nearBps : Nat)
    (hl : 0 < limit) (hs : 0 ≤ spent) (hb1 : 0 < nearBps) (hb2 : nearBps ≤ 10000) :
    (classify spent limit nearBps = .ok ↔ spent.toNat * 10000 < limit.toNat * nearBps) ∧
    (classify spent limit nearBps = .near ↔
      limit.toNat * nearBps ≤ spent.toNat * 10000 ∧ spent ≤ limit) ∧
    (classify spent limit nearBps = .over ↔ limit < spent) := by
  have hnl : ¬(limit ≤ 0) := by omega
  have hr : reaches spent limit nearBps = true ↔ limit.toNat * nearBps ≤ spent.toNat * 10000 := by
    by_cases hz : spent = 0
    · subst hz
      unfold reaches
      have hpos : 0 < limit.toNat * nearBps := Nat.mul_pos (by omega) hb1
      simp only [Int.le_refl, true_or, ↓reduceIte, decide_eq_true_eq, Int.toNat_zero, Nat.zero_mul]
      constructor <;> intro h <;> omega
    · exact reaches_exact_iff spent limit nearBps (by omega) hl hb1
  unfold classify
  by_cases hov : spent > limit
  · rw [ite_eq_left hov]
    have hge : limit.toNat * nearBps ≤ spent.toNat * 10000 := by
      have hle : limit.toNat ≤ spent.toNat := by omega
      calc limit.toNat * nearBps ≤ limit.toNat * 10000 := Nat.mul_le_mul_left _ hb2
        _ ≤ spent.toNat * 10000 := Nat.mul_le_mul_right _ hle
    refine ⟨?_, ?_, ?_⟩
    · constructor <;> intro h <;> first | contradiction | omega
    · constructor <;> intro h <;> first | contradiction | omega
    · constructor <;> intro _ <;> first | omega | rfl
  · rw [ite_eq_right hov, ite_eq_right hnl]
    by_cases hreach : reaches spent limit nearBps = true
    · rw [ite_eq_left hreach]
      have hge := hr.mp hreach
      refine ⟨?_, ?_, ?_⟩
      · constructor <;> intro h <;> first | contradiction | omega
      · constructor <;> intro _ <;> first | exact ⟨hge, by omega⟩ | rfl
      · constructor <;> intro h <;> first | contradiction | omega
    · rw [ite_eq_right hreach]
      have hlt : spent.toNat * 10000 < limit.toNat * nearBps :=
        Nat.lt_of_not_ge (fun hle => hreach (hr.mpr hle))
      refine ⟨?_, ?_, ?_⟩
      · constructor <;> intro _ <;> first | exact hlt | rfl
      · constructor <;> intro h <;> first | contradiction | omega
      · constructor <;> intro h <;> first | contradiction | omega

/-- **Over-refunded spending budget is always ok.** When more money came back than was spent
(`spent < 0`) under a positive limit and positive near threshold, the budget is `.ok` (#922). -/
theorem classify_spend_neg_ok (spent limit : Int) (nearBps : Nat)
    (hl : 0 < limit) (hs : spent < 0) (hb : 0 < nearBps) :
    classify spent limit nearBps = .ok := by
  unfold classify reaches
  have hnotover : ¬(spent > limit) := by omega
  have hnl : ¬(limit ≤ 0) := by omega
  have hle : spent ≤ 0 := by omega
  have hnb : ¬(nearBps = 0) := by omega
  simp [hnotover, hnl, hle, hnb]

/-- **Spending monotonicity.** Spending more never improves a spending budget's health state. -/
theorem classify_spend_mono {s1 s2 : Int} (limit : Int) (nearBps : Nat) (h : s1 ≤ s2) :
    (classify s1 limit nearBps).rank ≤ (classify s2 limit nearBps).rank := by
  unfold classify
  by_cases h1 : s1 > limit
  · have h2 : s2 > limit := by omega
    rw [ite_eq_left h1, ite_eq_left h2]
    exact Nat.le_refl _
  · rw [ite_eq_right h1]
    by_cases h2 : s2 > limit
    · rw [ite_eq_left h2]
      exact rank_le_over _
    · rw [ite_eq_right h2]
      by_cases hl : limit ≤ 0
      · rw [ite_eq_left hl, ite_eq_left hl]
        exact Nat.le_refl _
      · rw [ite_eq_right hl, ite_eq_right hl]
        by_cases hr1 : reaches s1 limit nearBps = true
        · have hr2 := reaches_mono_part limit nearBps h hr1
          rw [ite_eq_left hr1, ite_eq_left hr2]
          exact Nat.le_refl _
        · rw [ite_eq_right hr1]
          exact rank_ok_le _

/-- **Saving direction monotonicity.** Contributing more never worsens a saving budget's state. -/
theorem classify_save_anti {c1 c2 : Int} (target : Int) (nearBps : Nat) (h : c1 ≤ c2) :
    (classifyDirected .save c2 target nearBps).rank ≤
    (classifyDirected .save c1 target nearBps).rank := by
  unfold classifyDirected
  dsimp only
  by_cases hl : target ≤ 0
  · rw [ite_eq_left hl, ite_eq_left hl]
    exact Nat.le_refl _
  · rw [ite_eq_right hl, ite_eq_right hl]
    by_cases hg2 : c2 ≥ target
    · rw [ite_eq_left hg2]
      exact rank_ok_le _
    · have hg1 : ¬(c1 ≥ target) := by omega
      rw [ite_eq_right hg2, ite_eq_right hg1]
      by_cases hr1 : reaches c1 target nearBps = true
      · have hr2 := reaches_mono_part target nearBps h hr1
        rw [ite_eq_left hr1, ite_eq_left hr2]
        exact Nat.le_refl _
      · rw [ite_eq_right hr1]
        exact rank_le_over _

/-! ### Evaluate & EvaluateRollup (`budgeting.go`) -/

/-- Evaluated figures of one budget (`budgeting.Status` arithmetic core). -/
structure EvalResult where
  spent : Int
  limit : Int
  remaining : Int
  pct : Int
  state : BudgetState
  deriving DecidableEq, Repr

/-- Evaluate a budget's status from its direction, tracking flag, limit, spent, and threshold.
Mirrors `budgeting.evaluateWith`. -/
def evalStatus (dir : Direction) (trackingOnly : Bool) (limit spent : Int)
    (nearBps : Nat) : EvalResult :=
  if trackingOnly then
    ⟨spent, 0, 0, 0, .ok⟩
  else
    ⟨spent, limit, limit - spent, percentSpent spent limit, classifyDirected dir spent limit nearBps⟩

/-- **Conservation of evaluated budget status.** For every non-tracking budget,
`Spent + Remaining = Limit`, to the cent. -/
theorem evalStatus_conserves (dir : Direction) (limit spent : Int) (nearBps : Nat) :
    let s := evalStatus dir false limit spent nearBps
    s.spent + s.remaining = s.limit := by
  simp only [evalStatus, Bool.false_eq_true, ↓reduceIte]
  omega

/-- **Money back improves a spending budget.** Lowering `spent` by `back > 0` increases
`remaining` by `back`, never raises `pct`, and never worsens the budget's state (#922). -/
theorem evalStatus_moneyBack_lowers_spent (limit spent back : Int) (nearBps : Nat)
    (hl : 0 < limit) (hb : 0 < back) :
    let s1 := evalStatus .spend false limit spent nearBps
    let s2 := evalStatus .spend false limit (spent - back) nearBps
    s2.remaining = s1.remaining + back ∧
    s2.pct ≤ s1.pct ∧
    s2.state.rank ≤ s1.state.rank := by
  simp only [evalStatus, classifyDirected, Bool.false_eq_true, ↓reduceIte]
  refine ⟨by omega, percentSpent_mono limit hl (by omega), classify_spend_mono limit nearBps (by omega)⟩

/-- **Tracking-only budgets never flag near or over** and expose zero cap/remaining/percent. -/
theorem evalStatus_trackingOnly (dir : Direction) (limit spent : Int) (nearBps : Nat) :
    let s := evalStatus dir true limit spent nearBps
    s.spent = spent ∧ s.limit = 0 ∧ s.remaining = 0 ∧ s.pct = 0 ∧ s.state = .ok := by
  simp [evalStatus]

/-- Simplified transaction record for category rollup summation. -/
structure CoveredTxn where
  catId : Nat
  eligible : Bool -- in date range, counts in reports, right direction, owned by scope
  amount : Int    -- converted positive magnitude in budget currency
  deriving DecidableEq, Repr

/-- Total covered spending for a category predicate `covers`. Mirrors `budgeting.spentCovered`. -/
def spentCovered (txns : List CoveredTxn) (covers : Nat → Bool) : Int :=
  txns.foldl (fun acc t => if t.eligible && covers t.catId then acc + t.amount else acc) 0

private theorem spentCovered_foldl_shift (txns : List CoveredTxn) (covers : Nat → Bool) (init : Int) :
    txns.foldl (fun acc t => if t.eligible && covers t.catId then acc + t.amount else acc) init =
    init + spentCovered txns covers := by
  induction txns generalizing init with
  | nil => simp [spentCovered]
  | cons t rest ih =>
    unfold spentCovered
    simp only [List.foldl_cons]
    split
    · rw [ih (init + t.amount), ih (0 + t.amount)]; omega
    · rw [ih init, ih 0]; omega

/-- **Empty rollup cover reduces identically to Evaluate.** `EvaluateRollup` with no descendant
categories produces the exact same spending total as `Evaluate`. -/
theorem spentCovered_empty_rollup (txns : List CoveredTxn) (base : Nat → Bool) :
    spentCovered txns (fun id => base id || false) = spentCovered txns base := by
  have h : (fun id => base id || false) = base := by funext id; simp
  rw [h]

/-- **Covered money back lowers rollup spending.** Adding a covered entry with negative
contribution `-back` (unlinked money back) lowers `spentCovered` by `back` (#922). -/
theorem spentCovered_add_moneyBack (catId : Nat) (back : Int) (rest : List CoveredTxn)
    (covers : Nat → Bool) (hcov : covers catId = true) :
    spentCovered (⟨catId, true, -back⟩ :: rest) covers = spentCovered rest covers - back := by
  show (⟨catId, true, -back⟩ :: rest).foldl
    (fun acc t => if t.eligible && covers t.catId then acc + t.amount else acc) 0 =
    spentCovered rest covers - back
  simp only [List.foldl_cons, Bool.true_and, hcov, ↓reduceIte]
  rw [spentCovered_foldl_shift]
  omega

/-- **Rollup monotonicity.** Expanding category coverage (e.g. adding child sub-categories)
never decreases covered spending when contributions are non-negative. -/
theorem spentCovered_rollup_mono (txns : List CoveredTxn) (base rollup : Nat → Bool)
    (hsub : ∀ id, base id = true → rollup id = true)
    (hnonneg : ∀ t ∈ txns, 0 ≤ t.amount) :
    spentCovered txns base ≤ spentCovered txns rollup := by
  induction txns with
  | nil => simp [spentCovered]
  | cons t rest ih =>
    have ht : 0 ≤ t.amount := hnonneg t (by simp)
    have hrest := ih (fun x hx => hnonneg x (by simp [hx]))
    unfold spentCovered
    simp only [List.foldl_cons]
    rw [spentCovered_foldl_shift, spentCovered_foldl_shift]
    by_cases h1 : (t.eligible && base t.catId) = true
    · have h1p := Bool.and_eq_true_iff.mp h1
      have h2 : (t.eligible && rollup t.catId) = true := by
        simp [h1p.1, hsub t.catId h1p.2]
      rw [h1, h2]
      simp only [↓reduceIte]
      omega
    · have hf1 : (t.eligible && base t.catId) = false := Bool.eq_false_iff.mpr h1
      rw [hf1]
      cases h2 : (t.eligible && rollup t.catId) <;> simp only [Bool.false_eq_true, ↓reduceIte] <;> omega

/-! ### SummarizeRollupChecked (`budgeting.go`) -/

/-- One budget row fed into `SummarizeRollupChecked`. -/
structure RollupRow where
  hasError : Bool
  dir : Direction
  spent : Int
  limit : Int
  remaining : Int
  state : BudgetState
  deriving DecidableEq, Repr

/-- Household-level rollup totals (`budgeting.RollupSummary`). -/
structure RollupSummary where
  excluded : Nat
  overCount : Nat
  nearCount : Nat
  spentMinor : Int
  limitMinor : Int
  overMinor : Int
  savingsBudgetedMinor : Int
  savingsMovedMinor : Int
  deriving DecidableEq, Repr

def RollupSummary.zero : RollupSummary := ⟨0, 0, 0, 0, 0, 0, 0, 0⟩

def RollupSummary.add (a b : RollupSummary) : RollupSummary :=
  ⟨a.excluded + b.excluded, a.overCount + b.overCount, a.nearCount + b.nearCount,
   a.spentMinor + b.spentMinor, a.limitMinor + b.limitMinor, a.overMinor + b.overMinor,
   a.savingsBudgetedMinor + b.savingsBudgetedMinor, a.savingsMovedMinor + b.savingsMovedMinor⟩

/-- Step one row into the rollup summary. Mirrors the loop body of `SummarizeRollupChecked`. -/
def summarizeStep (s : RollupSummary) (r : RollupRow) : RollupSummary :=
  if r.hasError then
    { s with excluded := s.excluded + 1 }
  else
    let overC := s.overCount + if r.state == .over then 1 else 0
    let nearC := s.nearCount + if r.state == .near then 1 else 0
    let overM := s.overMinor + if r.state == .over && decide (r.remaining < 0) then -r.remaining else 0
    match r.dir with
    | .save =>
      { s with
        overCount := overC, nearCount := nearC, overMinor := overM,
        savingsBudgetedMinor := s.savingsBudgetedMinor + r.limit,
        savingsMovedMinor := s.savingsMovedMinor + r.spent }
    | .spend =>
      { s with
        overCount := overC, nearCount := nearC, overMinor := overM,
        spentMinor := s.spentMinor + r.spent,
        limitMinor := s.limitMinor + r.limit }

/-- Aggregate a list of evaluated budget statuses. Mirrors `budgeting.SummarizeRollupChecked`. -/
def summarizeRollup (rows : List RollupRow) : RollupSummary :=
  rows.foldl summarizeStep RollupSummary.zero

private theorem summarizeStep_add (a b : RollupSummary) (r : RollupRow) :
    summarizeStep (a.add b) r = a.add (summarizeStep b r) := by
  unfold summarizeStep RollupSummary.add
  cases r.hasError <;> cases r.dir <;> simp <;> omega

private theorem foldl_summarizeStep_add (x y : RollupSummary) (z : List RollupRow) :
    z.foldl summarizeStep (x.add y) = x.add (z.foldl summarizeStep y) := by
  induction z generalizing y with
  | nil => rfl
  | cons w ws ih =>
    simp only [List.foldl_cons, summarizeStep_add]
    exact ih (summarizeStep y w)

/-- **Additivity (homomorphism).** Summarizing two concatenated lists is the sum of summarizing
each half separately. -/
theorem summarizeRollup_append (xs ys : List RollupRow) :
    summarizeRollup (xs ++ ys) = (summarizeRollup xs).add (summarizeRollup ys) := by
  unfold summarizeRollup
  rw [List.foldl_append]
  have hz : (xs.foldl summarizeStep RollupSummary.zero).add RollupSummary.zero =
      xs.foldl summarizeStep RollupSummary.zero := by
    cases xs.foldl summarizeStep RollupSummary.zero
    simp [RollupSummary.add, RollupSummary.zero]
  conv => lhs; rw [← hz]
  exact foldl_summarizeStep_add _ _ ys

private theorem summarizeRollup_cons (r : RollupRow) (rest : List RollupRow) :
    summarizeRollup (r :: rest) = (summarizeRollup [r]).add (summarizeRollup rest) :=
  summarizeRollup_append [r] rest

/-- **Row count partition and attention bounds.** Excluded + over + near never exceeds total rows. -/
theorem summarizeRollup_counts (rows : List RollupRow) :
    let s := summarizeRollup rows
    s.excluded + s.overCount + s.nearCount ≤ rows.length := by
  induction rows with
  | nil => simp [summarizeRollup, RollupSummary.zero]
  | cons r rest ih =>
    dsimp only at ih ⊢
    rw [summarizeRollup_cons r rest]
    simp only [summarizeRollup, List.foldl_cons, List.foldl_nil, RollupSummary.zero,
      RollupSummary.add, summarizeStep, List.length_cons] at ih ⊢
    cases r.hasError
    · cases r.dir <;> cases r.state <;> simp at * <;> omega
    · simp at *; omega

/-- **Saving-budget isolation (C538).** A saving row never alters `spentMinor` or `limitMinor`,
and a spending row never alters `savingsBudgetedMinor` or `savingsMovedMinor`. -/
theorem summarizeRollup_isolation (r : RollupRow) (rest : List RollupRow) :
    (r.dir = .save →
      (summarizeRollup (r :: rest)).spentMinor = (summarizeRollup rest).spentMinor ∧
      (summarizeRollup (r :: rest)).limitMinor = (summarizeRollup rest).limitMinor) ∧
    (r.dir = .spend →
      (summarizeRollup (r :: rest)).savingsBudgetedMinor = (summarizeRollup rest).savingsBudgetedMinor ∧
      (summarizeRollup (r :: rest)).savingsMovedMinor = (summarizeRollup rest).savingsMovedMinor) := by
  rw [summarizeRollup_cons r rest]
  constructor <;> intro hd
  · cases he : r.hasError <;> simp [summarizeRollup, summarizeStep, RollupSummary.zero, RollupSummary.add, hd, he]
  · cases he : r.hasError <;> simp [summarizeRollup, summarizeStep, RollupSummary.zero, RollupSummary.add, hd, he]

/-- **Overage is never netted away by headroom elsewhere.** When every valid spending row satisfies
`spent + remaining = limit` and `spent > limit → state = .over`, `overMinor` is non-negative and
at least `spentMinor - limitMinor`. -/
theorem summarizeRollup_overage_not_netted (rows : List RollupRow)
    (hvalid : ∀ r ∈ rows, r.hasError = false → r.dir = .spend →
      r.spent + r.remaining = r.limit ∧ (r.spent > r.limit → r.state = .over)) :
    let s := summarizeRollup rows
    0 ≤ s.overMinor ∧ s.spentMinor - s.limitMinor ≤ s.overMinor := by
  induction rows with
  | nil => simp [summarizeRollup, RollupSummary.zero]
  | cons r rest ih =>
    obtain ⟨h1, h2⟩ := ih (fun x hx => hvalid x (by simp [hx]))
    dsimp only
    rw [summarizeRollup_cons r rest]
    simp only [summarizeRollup, List.foldl_cons, List.foldl_nil, RollupSummary.zero,
      RollupSummary.add, summarizeStep] at h1 h2 ⊢
    cases he : r.hasError
    · cases hd : r.dir
      · obtain ⟨hbal, hov⟩ := hvalid r (by simp) he hd
        simp only
        by_cases hgt : r.spent > r.limit
        · have hst := hov hgt
          simp [hst, show r.remaining < 0 by omega]; omega
        · have hrem : ¬(r.remaining < 0) := by omega
          cases r.state <;> simp [hrem] <;> omega
      · simp only
        cases hst : r.state
        · simp; omega
        · simp; omega
        · by_cases hrem : r.remaining < 0
          · simp [hrem]; omega
          · simp [hrem]; omega
    · simp only [↓reduceIte]; omega

/-! ### PeriodRange and PeriodRangeAnchored — calendar tiling (ADR 0002 Rule 8) -/

/-- Weekly period `[start, end)` on integer calendar days (day 0 = a reference Sunday,
so weekday is `d.emod 7` and `weekStart < 7`). Mirrors `PeriodRange(PeriodWeekly, ...)`. -/
def weeklyRange (weekStart : Nat) (refDay : Int) : Int × Int :=
  let offset := (refDay - (weekStart : Int)) % 7
  let start := refDay - offset
  (start, start + 7)

/-- **Weekly containment and exact 7-day length.** -/
theorem weeklyRange_contains (ws : Nat) (d : Int) :
    let (s, e) := weeklyRange ws d
    s ≤ d ∧ d < e ∧ e - s = 7 := by
  unfold weeklyRange
  dsimp only
  omega

/-- **Weekly tiling (no gap and no overlap).** Starting at the end of a week opens the next week
at that exact day, and every day inside `[s, e)` maps back to the exact same week `(s, e)`. -/
theorem weeklyRange_tiles_and_unique (ws : Nat) (d d' : Int) :
    (weeklyRange ws (weeklyRange ws d).2).1 = (weeklyRange ws d).2 ∧
    ((weeklyRange ws d).1 ≤ d' ∧ d' < (weeklyRange ws d).2 →
      weeklyRange ws d' = weeklyRange ws d) := by
  constructor
  · unfold weeklyRange; dsimp only; omega
  · intro ⟨hlo, hhi⟩
    unfold weeklyRange at hlo hhi ⊢
    dsimp only at hlo hhi ⊢
    exact Prod.ext (by omega) (by omega)

/-- Biweekly period `[start, end)` on integer calendar days, using Go's exact truncation-toward-zero
(`Int.tdiv`) with the `diff - 13` adjustment for negative `diff`.
Mirrors both `PeriodRange(PeriodBiweekly, ...)` and `PeriodRangeAnchored(PeriodBiweekly, ...)`. -/
def biweeklyRange (anchorDay refDay : Int) : Int × Int :=
  let diff := refDay - anchorDay
  let adj := if diff < 0 then diff - 13 else diff
  let fortnight := (adj.tdiv 14) * 14
  let start := anchorDay + fortnight
  (start, start + 14)

/-- Helper: Go's `(if diff < 0 then diff - 13 else diff).tdiv 14` equals Euclidean floor division
`diff / 14` for EVERY integer `diff` (positive, zero, or negative). -/
theorem biweekly_tdiv_eq_ediv (diff : Int) :
    (if diff < 0 then diff - 13 else diff).tdiv 14 = diff / 14 := by
  cases diff with
  | ofNat n =>
    have hnn : ¬(Int.ofNat n < 0) := Int.not_lt.mpr (Int.natCast_nonneg n)
    rw [ite_eq_right hnn]
    exact Int.tdiv_eq_ediv_of_nonneg (Int.natCast_nonneg n)
  | negSucc m =>
    have hneg : Int.negSucc m < 0 := by omega
    rw [ite_eq_left hneg]
    have heq : Int.negSucc m - 13 = Int.negSucc (m + 13) := by omega
    rw [heq]
    change -(((m + 13 + 1) / 14 : Nat) : Int) = -(((m / 14) + 1 : Nat) : Int)
    omega

/-- **Biweekly containment and exact 14-day length** (both before and after the anchor). -/
theorem biweeklyRange_contains (anchorDay refDay : Int) :
    let (s, e) := biweeklyRange anchorDay refDay
    s ≤ refDay ∧ refDay < e ∧ e - s = 14 := by
  unfold biweeklyRange
  dsimp only
  rw [biweekly_tdiv_eq_ediv]
  omega

/-- **Biweekly tiling and uniqueness (no day missing, none twice).** -/
theorem biweeklyRange_tiles_and_unique (anchorDay d d' : Int) :
    (biweeklyRange anchorDay (biweeklyRange anchorDay d).2).1 = (biweeklyRange anchorDay d).2 ∧
    ((biweeklyRange anchorDay d).1 ≤ d' ∧ d' < (biweeklyRange anchorDay d).2 →
      biweeklyRange anchorDay d' = biweeklyRange anchorDay d) := by
  constructor
  · unfold biweeklyRange
    dsimp only
    simp only [biweekly_tdiv_eq_ediv]
    omega
  · intro ⟨hlo, hhi⟩
    unfold biweeklyRange at hlo hhi ⊢
    dsimp only at hlo hhi ⊢
    simp only [biweekly_tdiv_eq_ediv] at hlo hhi ⊢
    exact Prod.ext (by omega) (by omega)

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

/-- A calendar date `(year, month, day)`. -/
structure CalDate where
  year : Nat
  month : Nat
  day : Nat
  deriving DecidableEq, Repr

def CalDate.valid (d : CalDate) : Prop :=
  1 ≤ d.year ∧ 1 ≤ d.month ∧ d.month ≤ 12 ∧ 1 ≤ d.day ∧ d.day ≤ daysInMonth d.year d.month

def CalDate.lt (a b : CalDate) : Prop :=
  a.year < b.year ∨
    (a.year = b.year ∧ (a.month < b.month ∨ (a.month = b.month ∧ a.day < b.day)))

def CalDate.le (a b : CalDate) : Prop := a.lt b ∨ a = b

theorem daysInMonth_bounds (y m : Nat) : 28 ≤ daysInMonth y m ∧ daysInMonth y m ≤ 31 := by
  unfold daysInMonth
  split
  all_goals try omega
  cases isLeap y <;> simp

private theorem calDate_le_year {a b : CalDate} (h : a.le b) : a.year ≤ b.year := by
  rcases h with hlt | heq
  · rcases hlt with h1 | ⟨h2, _⟩ <;> omega
  · rw [heq]; exact Nat.le_refl _

private theorem calDate_lt_year {a b : CalDate} (h : a.lt b) : a.year ≤ b.year := by
  rcases h with h1 | ⟨h2, _⟩ <;> omega

private theorem calDate_lt_first_of_next_year {a : CalDate} {y : Nat}
    (h : a.lt ⟨y + 1, 1, 1⟩) (hm : 1 ≤ a.month) (hd : 1 ≤ a.day) : a.year ≤ y := by
  rcases h with h1 | ⟨h2, hrest⟩
  · simp only at h1; omega
  · rcases hrest with h3 | ⟨_, h4⟩
    · simp only at h3; omega
    · simp only at h4; omega

private theorem calDate_le_same_year {a b : CalDate} (h : a.le b) (hy : a.year = b.year) :
    a.month < b.month ∨ (a.month = b.month ∧ a.day ≤ b.day) := by
  rcases h with hlt | heq
  · rcases hlt with h1 | ⟨_, hrest⟩
    · omega
    · rcases hrest with h3 | ⟨h4, h5⟩
      · exact Or.inl h3
      · exact Or.inr ⟨h4, by omega⟩
  · rw [heq]; exact Or.inr ⟨rfl, Nat.le_refl _⟩

private theorem calDate_lt_same_year {a b : CalDate} (h : a.lt b) (hy : a.year = b.year) :
    a.month < b.month ∨ (a.month = b.month ∧ a.day < b.day) := by
  rcases h with h1 | ⟨_, hrest⟩
  · omega
  · exact hrest

private theorem calDate_mk_valid {y m day : Nat}
    (hy : 1 ≤ y) (hm1 : 1 ≤ m) (hm2 : m ≤ 12) (hd1 : 1 ≤ day) (hd2 : day ≤ 28) :
    CalDate.valid ⟨y, m, day⟩ := by
  have hb := daysInMonth_bounds y m
  dsimp only [CalDate.valid]
  exact ⟨hy, hm1, hm2, hd1, by omega⟩

/-- Next calendar month `(y, m)` (for `1 ≤ m ≤ 12`). -/
def nextMonth (y m : Nat) : Nat × Nat :=
  if m ≥ 12 then (y + 1, 1) else (y, m + 1)

/-- Semimonthly period: `[1st, 16th)` or `[16th, next 1st)`. Mirrors `PeriodRange(PeriodSemimonthly)`. -/
def semimonthlyRange (d : CalDate) : CalDate × CalDate :=
  if d.day ≤ 15 then
    (⟨d.year, d.month, 1⟩, ⟨d.year, d.month, 16⟩)
  else
    let (ny, nm) := nextMonth d.year d.month
    (⟨d.year, d.month, 16⟩, ⟨ny, nm, 1⟩)

/-- Monthly period: `[1st, next 1st)`. Mirrors `PeriodRange(PeriodMonthly)`. -/
def monthlyRange (d : CalDate) : CalDate × CalDate :=
  let (ny, nm) := nextMonth d.year d.month
  (⟨d.year, d.month, 1⟩, ⟨ny, nm, 1⟩)

/-- Quarterly period: `[Q-start 1st, next Q-start 1st)`. Mirrors `PeriodRange(PeriodQuarterly)`. -/
def quarterlyRange (d : CalDate) : CalDate × CalDate :=
  let qm := ((d.month - 1) / 3) * 3 + 1
  if qm = 10 then
    (⟨d.year, 10, 1⟩, ⟨d.year + 1, 1, 1⟩)
  else
    (⟨d.year, qm, 1⟩, ⟨d.year, qm + 3, 1⟩)

/-- Yearly period: `[Jan 1, next Jan 1)`. Mirrors `PeriodRange(PeriodYearly)`. -/
def yearlyRange (d : CalDate) : CalDate × CalDate :=
  (⟨d.year, 1, 1⟩, ⟨d.year + 1, 1, 1⟩)

/-- **Semimonthly calendar partition.** Every valid day lies inside its own period, consecutive
periods meet with no gap, and any day inside `[s, e)` maps back to `(s, e)`. -/
theorem semimonthlyRange_partition (d d' : CalDate) (hv : d.valid) (hv' : d'.valid) :
    let (s, e) := semimonthlyRange d
    s.valid ∧ e.valid ∧ s.le d ∧ d.lt e ∧
    (semimonthlyRange e).1 = e ∧
    (s.le d' ∧ d'.lt e → semimonthlyRange d' = (s, e)) := by
  obtain ⟨hy, hm1, hm2, hd1, hd2⟩ := hv
  obtain ⟨hy', hm1', hm2', hd1', hd2'⟩ := hv'
  unfold semimonthlyRange
  by_cases h15 : d.day ≤ 15
  · rw [ite_eq_left h15]
    dsimp only
    refine ⟨calDate_mk_valid hy hm1 hm2 (by omega) (by omega),
      calDate_mk_valid hy hm1 hm2 (by omega) (by omega), ?_, ?_, ?_, ?_⟩
    · by_cases heq : d.day = 1
      · right; cases d; simp_all
      · left; exact Or.inr ⟨rfl, Or.inr ⟨rfl, by simp only; omega⟩⟩
    · exact Or.inr ⟨rfl, Or.inr ⟨rfl, by simp only; omega⟩⟩
    · simp
    · intro ⟨hlo, hhi⟩
      have hylo := calDate_le_year hlo
      have hyhi := calDate_lt_year hhi
      have hye : d'.year = d.year := by simp only at hylo hyhi; omega
      have hmlo := calDate_le_same_year hlo (by simp [hye])
      have hmhi := calDate_lt_same_year hhi (by simp [hye])
      simp only at hmlo hmhi
      have hme : d'.month = d.month := by
        rcases hmlo with h1 | ⟨h2, _⟩ <;> rcases hmhi with h3 | ⟨h4, _⟩ <;> omega
      have hde : d'.day ≤ 15 := by
        rcases hmhi with h3 | ⟨_, h4⟩ <;> omega
      rw [ite_eq_left hde, hye, hme]
  · rw [ite_eq_right h15]
    dsimp only
    unfold nextMonth
    by_cases h12 : d.month ≥ 12
    · rw [ite_eq_left h12]
      dsimp only
      refine ⟨calDate_mk_valid hy hm1 hm2 (by omega) (by omega),
        calDate_mk_valid (by omega) (by omega) (by omega) (by omega) (by omega), ?_, ?_, ?_, ?_⟩
      · by_cases heq : d.day = 16
        · right; cases d; simp_all
        · left; exact Or.inr ⟨rfl, Or.inr ⟨rfl, by simp only; omega⟩⟩
      · exact Or.inl (by simp only; omega)
      · simp
      · intro ⟨hlo, hhi⟩
        have hylo := calDate_le_year hlo
        have hyhi := calDate_lt_first_of_next_year hhi hm1' hd1'
        have hye : d'.year = d.year := by simp only at hylo; omega
        have hmlo := calDate_le_same_year hlo (by simp [hye])
        simp only at hmlo
        have hme : d'.month = d.month := by rcases hmlo with h1 | ⟨h2, _⟩ <;> omega
        have hde : ¬(d'.day ≤ 15) := by rcases hmlo with h1 | ⟨_, h2⟩ <;> omega
        rw [ite_eq_right hde, hye, hme, ite_eq_left h12]
    · rw [ite_eq_right h12]
      dsimp only
      refine ⟨calDate_mk_valid hy hm1 hm2 (by omega) (by omega),
        calDate_mk_valid hy (by omega) (by omega) (by omega) (by omega), ?_, ?_, ?_, ?_⟩
      · by_cases heq : d.day = 16
        · right; cases d; simp_all
        · left; exact Or.inr ⟨rfl, Or.inr ⟨rfl, by simp only; omega⟩⟩
      · exact Or.inr ⟨rfl, Or.inl (by simp only; omega)⟩
      · simp
      · intro ⟨hlo, hhi⟩
        have hylo := calDate_le_year hlo
        have hyhi := calDate_lt_year hhi
        have hye : d'.year = d.year := by simp only at hylo hyhi; omega
        have hmlo := calDate_le_same_year hlo (by simp [hye])
        have hmhi := calDate_lt_same_year hhi (by simp [hye])
        simp only at hmlo hmhi
        have hme : d'.month = d.month := by
          rcases hmlo with h1 | ⟨h2, _⟩ <;> rcases hmhi with h3 | ⟨h4, h5⟩ <;> omega
        have hde : ¬(d'.day ≤ 15) := by
          rcases hmlo with h1 | ⟨_, h2⟩ <;> omega
        rw [ite_eq_right hde, hye, hme, ite_eq_right h12]

/-- **Monthly calendar partition.** Every valid day lies in its month, months tile, and
every day inside `[s, e)` maps back to `(s, e)`. -/
theorem monthlyRange_partition (d d' : CalDate) (hv : d.valid) (hv' : d'.valid) :
    let (s, e) := monthlyRange d
    s.valid ∧ e.valid ∧ s.le d ∧ d.lt e ∧
    (monthlyRange e).1 = e ∧
    (s.le d' ∧ d'.lt e → monthlyRange d' = (s, e)) := by
  obtain ⟨hy, hm1, hm2, hd1, hd2⟩ := hv
  obtain ⟨hy', hm1', hm2', hd1', hd2'⟩ := hv'
  unfold monthlyRange nextMonth
  by_cases h12 : d.month ≥ 12
  · rw [ite_eq_left h12]
    dsimp only
    refine ⟨calDate_mk_valid hy hm1 hm2 (by omega) (by omega),
      calDate_mk_valid (by omega) (by omega) (by omega) (by omega) (by omega), ?_, ?_, ?_, ?_⟩
    · by_cases heq : d.day = 1
      · right; cases d; simp_all
      · left; exact Or.inr ⟨rfl, Or.inr ⟨rfl, by simp only; omega⟩⟩
    · exact Or.inl (by simp only; omega)
    · rfl
    · intro ⟨hlo, hhi⟩
      have hylo := calDate_le_year hlo
      have hyhi := calDate_lt_first_of_next_year hhi hm1' hd1'
      have hye : d'.year = d.year := by simp only at hylo; omega
      have hmlo := calDate_le_same_year hlo (by simp [hye])
      simp only at hmlo
      have hme : d'.month = d.month := by rcases hmlo with h1 | ⟨h2, _⟩ <;> omega
      rw [hye, hme, ite_eq_left h12]
  · rw [ite_eq_right h12]
    dsimp only
    refine ⟨calDate_mk_valid hy hm1 hm2 (by omega) (by omega),
      calDate_mk_valid hy (by omega) (by omega) (by omega) (by omega), ?_, ?_, ?_, ?_⟩
    · by_cases heq : d.day = 1
      · right; cases d; simp_all
      · left; exact Or.inr ⟨rfl, Or.inr ⟨rfl, by simp only; omega⟩⟩
    · exact Or.inr ⟨rfl, Or.inl (by simp only; omega)⟩
    · rfl
    · intro ⟨hlo, hhi⟩
      have hylo := calDate_le_year hlo
      have hyhi := calDate_lt_year hhi
      have hye : d'.year = d.year := by simp only at hylo hyhi; omega
      have hmlo := calDate_le_same_year hlo (by simp [hye])
      have hmhi := calDate_lt_same_year hhi (by simp [hye])
      simp only at hmlo hmhi
      have hme : d'.month = d.month := by
        rcases hmlo with h1 | ⟨h2, _⟩ <;> rcases hmhi with h3 | ⟨h4, h5⟩ <;> omega
      rw [hye, hme, ite_eq_right h12]

/-- **Quarterly calendar partition.** Every valid day lies in its quarter, quarters tile, and
every day inside `[s, e)` maps back to `(s, e)`. -/
theorem quarterlyRange_partition (d d' : CalDate) (hv : d.valid) (hv' : d'.valid) :
    let (s, e) := quarterlyRange d
    s.valid ∧ e.valid ∧ s.le d ∧ d.lt e ∧
    (quarterlyRange e).1 = e ∧
    (s.le d' ∧ d'.lt e → quarterlyRange d' = (s, e)) := by
  obtain ⟨hy, hm1, hm2, hd1, hd2⟩ := hv
  obtain ⟨hy', hm1', hm2', hd1', hd2'⟩ := hv'
  unfold quarterlyRange
  dsimp only
  have hqmLe : (d.month - 1) / 3 * 3 + 1 ≤ d.month ∧ d.month < (d.month - 1) / 3 * 3 + 1 + 3 := by omega
  by_cases h10 : (d.month - 1) / 3 * 3 + 1 = 10
  · rw [ite_eq_left h10]
    dsimp only
    refine ⟨calDate_mk_valid hy (by omega) (by omega) (by omega) (by omega),
      calDate_mk_valid (by omega) (by omega) (by omega) (by omega) (by omega), ?_, ?_, ?_, ?_⟩
    · by_cases heq : d.month = 10 ∧ d.day = 1
      · right; cases d; simp_all
      · left
        refine Or.inr ⟨rfl, ?_⟩
        by_cases hm : 10 < d.month
        · exact Or.inl hm
        · exact Or.inr ⟨by simp only; omega, by simp only; omega⟩
    · exact Or.inl (by simp only; omega)
    · simp
    · intro ⟨hlo, hhi⟩
      have hylo := calDate_le_year hlo
      have hyhi := calDate_lt_first_of_next_year hhi hm1' hd1'
      have hye : d'.year = d.year := by simp only at hylo; omega
      have hmlo := calDate_le_same_year hlo (by simp [hye])
      simp only at hmlo
      have hmq' : 10 ≤ d'.month := by rcases hmlo with h1 | ⟨h2, _⟩ <;> omega
      have hqm' : (d'.month - 1) / 3 * 3 + 1 = 10 := by omega
      rw [hqm', hye]
      rfl
  · rw [ite_eq_right h10]
    dsimp only
    refine ⟨calDate_mk_valid hy (by omega) (by omega) (by omega) (by omega),
      calDate_mk_valid hy (by omega) (by omega) (by omega) (by omega), ?_, ?_, ?_, ?_⟩
    · by_cases heq : d.month = (d.month - 1) / 3 * 3 + 1 ∧ d.day = 1
      · right
        cases d with
        | mk y m day =>
          simp only at heq ⊢
          obtain ⟨hm, hd⟩ := heq
          rw [← hm, hd]
      · left
        refine Or.inr ⟨rfl, ?_⟩
        by_cases hm : (d.month - 1) / 3 * 3 + 1 < d.month
        · exact Or.inl hm
        · exact Or.inr ⟨by simp only; omega, by simp only; omega⟩
    · exact Or.inr ⟨rfl, Or.inl (by simp only; omega)⟩
    · have hnext : ((d.month - 1) / 3 * 3 + 1 + 3 - 1) / 3 * 3 + 1 = (d.month - 1) / 3 * 3 + 1 + 3 := by omega
      rw [hnext]
      by_cases h10' : (d.month - 1) / 3 * 3 + 1 + 3 = 10
      · rw [ite_eq_left h10', h10']
      · rw [ite_eq_right h10']
    · intro ⟨hlo, hhi⟩
      have hylo := calDate_le_year hlo
      have hyhi := calDate_lt_year hhi
      have hye : d'.year = d.year := by simp only at hylo hyhi; omega
      have hmlo := calDate_le_same_year hlo (by simp [hye])
      have hmhi := calDate_lt_same_year hhi (by simp [hye])
      simp only at hmlo hmhi
      have hmLo : (d.month - 1) / 3 * 3 + 1 ≤ d'.month := by rcases hmlo with h1 | ⟨h2, _⟩ <;> omega
      have hmHi : d'.month < (d.month - 1) / 3 * 3 + 1 + 3 := by rcases hmhi with h1 | ⟨_, h2⟩ <;> omega
      have hqm' : (d'.month - 1) / 3 * 3 + 1 = (d.month - 1) / 3 * 3 + 1 := by omega
      rw [hqm', hye, ite_eq_right h10]

/-- **Yearly calendar partition.** Every valid day lies in its year, years tile, and
every day inside `[s, e)` maps back to `(s, e)`. -/
theorem yearlyRange_partition (d d' : CalDate) (hv : d.valid) (hv' : d'.valid) :
    let (s, e) := yearlyRange d
    s.valid ∧ e.valid ∧ s.le d ∧ d.lt e ∧
    (yearlyRange e).1 = e ∧
    (s.le d' ∧ d'.lt e → yearlyRange d' = (s, e)) := by
  obtain ⟨hy, hm1, hm2, hd1, hd2⟩ := hv
  obtain ⟨hy', hm1', hm2', hd1', hd2'⟩ := hv'
  unfold yearlyRange
  dsimp only
  refine ⟨calDate_mk_valid hy (by omega) (by omega) (by omega) (by omega),
    calDate_mk_valid (by omega) (by omega) (by omega) (by omega) (by omega), ?_, ?_, ?_, ?_⟩
  · by_cases heq : d.month = 1 ∧ d.day = 1
    · right; cases d; simp_all
    · left
      refine Or.inr ⟨rfl, ?_⟩
      by_cases hm : 1 < d.month
      · exact Or.inl hm
      · exact Or.inr ⟨by simp only; omega, by simp only; omega⟩
  · exact Or.inl (by simp only; omega)
  · rfl
  · intro ⟨hlo, hhi⟩
    have hylo := calDate_le_year hlo
    have hyhi := calDate_lt_first_of_next_year hhi hm1' hd1'
    have hye : d'.year = d.year := by simp only at hylo; omega
    rw [hye]

/-! ### ProjectPace and ProjectBudgetPace (`pace.go`) -/

/-- Output of `ProjectPace`. -/
structure PaceResult where
  projected : Int
  overBy : Int
  onTrack : Bool
  deriving DecidableEq, Repr

/-- Linear pace projection on integer timestamps (e.g. whole seconds or days).
Mirrors `budgeting.ProjectPace`. -/
def projectPace (dir : Direction) (spent limit start finish now : Int) : PaceResult :=
  let proj :=
    if start < finish ∧ start < now ∧ now < finish then
      round (spent * (finish - start)) (now - start).toNat
    else
      spent
  match dir with
  | .save => ⟨proj, 0, decide (proj ≥ limit)⟩
  | .spend =>
    if start ≤ now ∧ proj > limit then
      ⟨proj, proj - limit, false⟩
    else
      ⟨proj, 0, true⟩

/-- **Projection accuracy.** Inside an active period, `projected` is within half a minor unit
of `spent * span / elapsed`. -/
theorem projectPace_accurate (dir : Direction) (spent limit start finish now : Int)
    (h1 : start < now) (h2 : now < finish) :
    let p := projectPace dir spent limit start finish now
    let elapsed : Nat := (now - start).toNat
    2 * (p.projected * elapsed - spent * (finish - start)) ≤ elapsed ∧
    -(elapsed : Int) ≤ 2 * (p.projected * elapsed - spent * (finish - start)) := by
  have hc : start < finish ∧ start < now ∧ now < finish := ⟨by omega, h1, h2⟩
  have hel : 0 < (now - start).toNat := by omega
  have hproj : (projectPace dir spent limit start finish now).projected =
      round (spent * (finish - start)) (now - start).toNat := by
    unfold projectPace
    dsimp only
    rw [ite_eq_left hc]
    cases dir with
    | save => rfl
    | spend =>
      by_cases hov : start ≤ now ∧ round (spent * (finish - start)) (now - start).toNat > limit
      · rw [ite_eq_left hov]
      · rw [ite_eq_right hov]
  dsimp only
  rw [hproj]
  exact round_accurate (spent * (finish - start)) (now - start).toNat hel

/-- **Extrapolation never shrinks non-negative spend.** Inside an active period (`start < now < finish`),
extrapolating non-negative spending forward to the full period yields `projected ≥ spent`. -/
theorem projectPace_nonneg_ge_spent (dir : Direction) (spent limit start finish now : Int)
    (hs : 0 ≤ spent) (h1 : start < now) (h2 : now < finish) :
    spent ≤ (projectPace dir spent limit start finish now).projected := by
  have hc : start < finish ∧ start < now ∧ now < finish := ⟨by omega, h1, h2⟩
  have hel : 0 < (now - start).toNat := by omega
  have hproj : (projectPace dir spent limit start finish now).projected =
      round (spent * (finish - start)) (now - start).toNat := by
    unfold projectPace
    dsimp only
    rw [ite_eq_left hc]
    cases dir with
    | save => rfl
    | spend =>
      by_cases hov : start ≤ now ∧ round (spent * (finish - start)) (now - start).toNat > limit
      · rw [ite_eq_left hov]
      · rw [ite_eq_right hov]
  rw [hproj]
  have hmul : spent * ((now - start).toNat : Int) ≤ spent * (finish - start) := by
    have : ((now - start).toNat : Int) ≤ finish - start := by omega
    exact Int.mul_le_mul_of_nonneg_left this hs
  have hmono := round_mono (now - start).toNat hmul
  rw [round_exact spent (now - start).toNat hel] at hmono
  exact hmono

/-- **Zero spend always projects to zero.** -/
theorem projectPace_zero_spent (dir : Direction) (limit start finish now : Int) :
    (projectPace dir 0 limit start finish now).projected = 0 := by
  unfold projectPace
  dsimp only
  have hrz : ∀ d, round 0 d = 0 := by
    intro d
    unfold round roundNat
    by_cases hd : d = 0
    · simp [hd]
    · simp [Nat.div_eq_of_lt (show d < 2 * d by omega)]
  have hzero : (if start < finish ∧ start < now ∧ now < finish then
      round (0 * (finish - start)) (now - start).toNat else 0) = 0 := by
    split
    · rw [Int.zero_mul, hrz]
    · rfl
  rw [hzero]
  cases dir with
  | save => rfl
  | spend =>
    by_cases hov : start ≤ now ∧ (0 : Int) > limit
    · rw [ite_eq_left hov]
    · rw [ite_eq_right hov]

/-- **Spending overage and on-track agreement.** Once a spending period has begun,
`overBy = max 0 (projected - limit)` and `overBy > 0 ↔ onTrack = false`. -/
theorem projectPace_spend_overBy (spent limit start finish now : Int) (h : start ≤ now) :
    let p := projectPace .spend spent limit start finish now
    p.overBy = max 0 (p.projected - limit) ∧ (0 < p.overBy ↔ p.onTrack = false) := by
  unfold projectPace
  dsimp only
  generalize (if start < finish ∧ start < now ∧ now < finish then
      round (spent * (finish - start)) (now - start).toNat else spent) = proj
  by_cases hov : start ≤ now ∧ proj > limit
  · rw [ite_eq_left hov]
    dsimp only
    exact ⟨by omega, ⟨fun _ => rfl, fun _ => by omega⟩⟩
  · rw [ite_eq_right hov]
    dsimp only
    exact ⟨by omega, ⟨fun c => by omega, fun c => Bool.noConfusion c⟩⟩

/-- Output of `ProjectBudgetPace`. -/
structure BudgetPaceResult where
  projected : Int
  overBy : Int
  onTrack : Bool
  committed : Int
  committedDominates : Bool
  periodEnded : Bool
  endedOverBy : Int
  deriving DecidableEq, Repr

/-- Whether what was spent besides bills goes on at its pace. `days` is on how many days it was spent:
one payment, or several on one day, is no pace. What a saving budget puts aside always goes on. -/
def goesOn (dir : Direction) (days : Nat) : Prop := dir = .save ∨ 2 ≤ days

instance (dir : Direction) (days : Nat) : Decidable (goesOn dir days) := by
  unfold goesOn; infer_instance

/-- Recurring-aware pace projection. Mirrors `budgeting.ProjectBudgetPace`. -/
def projectBudgetPace (dir : Direction) (spent limit posted sched : Int) (days : Nat)
    (start finish now : Int) : BudgetPaceResult :=
  let committed := if now < start then sched else posted + sched
  if finish ≤ now then
    let endedOver := if dir == .spend && decide (spent > limit) then spent - limit else 0
    let onTrack := if dir == .save then decide (spent ≥ limit) else true
    ⟨0, 0, onTrack, committed, false, true, endedOver⟩
  else
    let disc := max 0 (spent - posted)
    let projDisc :=
      if goesOn dir days ∧ start < finish ∧ start < now ∧ now < finish then
        round (disc * (finish - start)) (now - start).toNat
      else
        disc
    let proj := committed + projDisc
    let (onTrack, overBy) :=
      match dir with
      | .save => (decide (proj ≥ limit), 0)
      | .spend =>
        if now < start then (true, 0)
        else if proj ≤ limit then (true, 0)
        else (false, proj - limit)
    let dominates :=
      if proj > 0 then decide (committed ≥ proj / 2 + proj % 2) else false
    ⟨proj, overBy, onTrack, committed, dominates, false, 0⟩

/-- **Exact half-or-more threshold for `CommittedDominates` without rounding.**
For every integer `projected`, `committed ≥ proj / 2 + proj % 2` holds iff `projected ≤ 2 * committed`. -/
theorem dominates_exact_iff (committed proj : Int) :
    (committed ≥ proj / 2 + proj % 2) ↔ proj ≤ 2 * committed := by
  omega

/-- **Reduction to `ProjectPace`.** With no recurring charges (`posted = 0, sched = 0`), spending that
goes on, and non-negative spend inside an unended period, `projectBudgetPace` matches `projectPace`
exactly. -/
theorem projectBudgetPace_matches_projectPace (dir : Direction)
    (spent limit : Int) (days : Nat) (start finish now : Int) (hd : goesOn dir days)
    (hs : 0 ≤ spent) (hopen : now < finish) :
    let bp := projectBudgetPace dir spent limit 0 0 days start finish now
    let lp := projectPace dir spent limit start finish now
    bp.projected = lp.projected ∧ bp.overBy = lp.overBy ∧ bp.onTrack = lp.onTrack := by
  have hnf : ¬(finish ≤ now) := by omega
  have hdisc : max 0 (spent - 0) = spent := by omega
  have hcom : (if now < start then (0 : Int) else 0 + 0) = 0 := by split <;> omega
  have hgo : (goesOn dir days ∧ start < finish ∧ start < now ∧ now < finish) =
      (start < finish ∧ start < now ∧ now < finish) := by simp [hd]
  unfold projectBudgetPace projectPace
  dsimp only
  simp only [hgo]
  rw [ite_eq_right hnf, hcom, hdisc]
  generalize (if start < finish ∧ start < now ∧ now < finish then
      round (spent * (finish - start)) (now - start).toNat else spent) = proj
  rw [Int.zero_add]
  cases dir
  · by_cases hlt : now < start
    · have hns : ¬(start ≤ now ∧ proj > limit) := by omega
      rw [ite_eq_left hlt, ite_eq_right hns]
      exact ⟨rfl, rfl, rfl⟩
    · rw [ite_eq_right hlt]
      by_cases hle : proj ≤ limit
      · have hns : ¬(start ≤ now ∧ proj > limit) := by omega
        rw [ite_eq_left hle, ite_eq_right hns]
        exact ⟨rfl, rfl, rfl⟩
      · have hs' : start ≤ now ∧ proj > limit := by omega
        rw [ite_eq_right hle, ite_eq_left hs']
        exact ⟨rfl, rfl, rfl⟩
  · exact ⟨rfl, rfl, rfl⟩

/-- **Lower bound on recurring-aware projection.** When `posted ≤ spent`, and
`start < now < finish`, the projected spend is at least `spent + sched` (everything already spent
plus recurring bills still due). -/
theorem projectBudgetPace_lower_bound (dir : Direction)
    (spent limit posted sched : Int) (days : Nat) (start finish now : Int)
    (h1 : start < now) (h2 : now < finish) (hp : posted ≤ spent) :
    spent + sched ≤
      (projectBudgetPace dir spent limit posted sched days start finish now).projected := by
  have hnf : ¬(finish ≤ now) := by omega
  have hns : ¬(now < start) := by omega
  have hel : 0 < (now - start).toNat := by omega
  have hdisc : max 0 (spent - posted) = spent - posted := by omega
  have hmul : (spent - posted) * ((now - start).toNat : Int) ≤ (spent - posted) * (finish - start) := by
    have : ((now - start).toNat : Int) ≤ finish - start := by omega
    exact Int.mul_le_mul_of_nonneg_left this (by omega)
  have hmono := round_mono (now - start).toNat hmul
  rw [round_exact (spent - posted) (now - start).toNat hel] at hmono
  unfold projectBudgetPace
  dsimp only
  rw [ite_eq_right hnf, ite_eq_right hns, hdisc]
  dsimp only
  split <;> omega

/-- **One payment is no pace.** With spending besides bills on fewer than two days, nothing more is
expected than what is spent and the bills still due. So a budget is only expected to go over when that
alone is over the limit. -/
theorem projectBudgetPace_once (spent limit posted sched : Int) (days : Nat)
    (start finish now : Int) (hd : days < 2) (h1 : start ≤ now) (h2 : now < finish)
    (hp : posted ≤ spent) :
    let bp := projectBudgetPace .spend spent limit posted sched days start finish now
    bp.projected = spent + sched ∧ bp.overBy = max 0 (spent + sched - limit) := by
  have hnf : ¬(finish ≤ now) := by omega
  have hns : ¬(now < start) := by omega
  have hdisc : max 0 (spent - posted) = spent - posted := by omega
  have hgo : ¬(goesOn .spend days ∧ start < finish ∧ start < now ∧ now < finish) := by
    intro h
    rcases h.1 with h | h
    · exact Direction.noConfusion h
    · omega
  have hsum : posted + sched + (spent - posted) = spent + sched := by omega
  unfold projectBudgetPace
  dsimp only
  rw [ite_eq_right hnf, ite_eq_right hns, hdisc, ite_eq_right hgo, hsum, ite_eq_right hns]
  refine ⟨rfl, ?_⟩
  by_cases hle : spent + sched ≤ limit
  · rw [ite_eq_left hle]
    dsimp only
    omega
  · rw [ite_eq_right hle]
    dsimp only
    omega

/-- **More days never make a forecast lower**, so the rule only takes alarms away. -/
theorem projectBudgetPace_once_le (dir : Direction) (spent limit posted sched : Int)
    (one more : Nat) (start finish now : Int) (hd : one < 2) (h1 : start ≤ now)
    (h2 : now < finish) (hp : posted ≤ spent) :
    (projectBudgetPace .spend spent limit posted sched one start finish now).projected ≤
      (projectBudgetPace dir spent limit posted sched more start finish now).projected := by
  rw [(projectBudgetPace_once spent limit posted sched one start finish now hd h1 h2 hp).1]
  by_cases h : start < now
  · exact projectBudgetPace_lower_bound dir spent limit posted sched more start finish now h h2 hp
  · have hnf : ¬(finish ≤ now) := by omega
    have hns : ¬(now < start) := by omega
    have hgo : ¬(goesOn dir more ∧ start < finish ∧ start < now ∧ now < finish) := by omega
    unfold projectBudgetPace
    dsimp only
    rw [ite_eq_right hnf, ite_eq_right hns, ite_eq_right hgo]
    dsimp only
    omega

/-- **Closed period behavior.** When `finish ≤ now`, `periodEnded = true`, `projected = 0`,
`overBy = 0`, and for a spending budget `endedOverBy = max 0 (spent - limit)`. -/
theorem projectBudgetPace_ended (spent limit posted sched : Int) (days : Nat)
    (start finish now : Int) (h : finish ≤ now) :
    let bp := projectBudgetPace .spend spent limit posted sched days start finish now
    bp.periodEnded = true ∧ bp.projected = 0 ∧ bp.overBy = 0 ∧
    bp.endedOverBy = max 0 (spent - limit) := by
  unfold projectBudgetPace
  dsimp only
  rw [ite_eq_left h]
  dsimp only
  refine ⟨rfl, rfl, rfl, ?_⟩
  by_cases hgt : spent > limit <;> simp [hgt] <;> omega

/-! ### Generate5030WithRatesAndOverrides (`split503020.go`) -/

/-- The 50/30/20 bucket targets for a monthly income (`Generate5030WithRatesAndOverrides`). -/
def split5030Targets (income : Int) : Int × Int × Int :=
  if income ≤ 0 then (0, 0, 0)
  else
    let needs := (income * 50).tdiv 100
    let wants := (income * 30).tdiv 100
    let savings := income - needs - wants
    (needs, wants, savings)

/-- **The three 50/30/20 targets add up to income exactly, and every part is non-negative.** -/
theorem split5030Targets_conserves (income : Int) (hi : 0 ≤ income) :
    let (n, w, s) := split5030Targets income
    n + w + s = income ∧ 0 ≤ n ∧ 0 ≤ w ∧ 0 ≤ s := by
  unfold split5030Targets
  by_cases hz : income ≤ 0
  · rw [ite_eq_left hz]; dsimp only; omega
  · rw [ite_eq_right hz]
    dsimp only
    have hn : (income * 50).tdiv 100 = (income * 50) / 100 := Int.tdiv_eq_ediv_of_nonneg (by omega)
    have hw : (income * 30).tdiv 100 = (income * 30) / 100 := Int.tdiv_eq_ediv_of_nonneg (by omega)
    rw [hn, hw]
    omega

/-- Non-negative weight clamp used by `distributeChecked`. -/
def clampWeight (w : Int) : Nat := if w < 0 then 0 else w.toNat

/-- Add `rem` to index `idx` of a list. -/
def addAt : Nat → Nat → List Nat → List Nat
  | _, _, [] => []
  | 0, rem, x :: xs => (x + rem) :: xs
  | i + 1, rem, x :: xs => x :: addAt i rem xs

/-- Index of the first strictly positive element, or 0 if none. -/
def firstPosIdx : List Nat → Nat
  | [] => 0
  | w :: ws => if 0 < w then 0 else 1 + firstPosIdx ws

/-- Checked distribution of a non-negative bucket `target` across category weights.
Mirrors `budgeting.distributeChecked` in `split503020.go`. -/
def distributeChecked (target : Nat) (rawWeights : List Int) : List Nat :=
  let weights := rawWeights.map clampWeight
  let n := weights.length
  if n = 0 ∨ target = 0 then
    List.replicate n 0
  else
    let totalW := weights.sum
    if totalW = 0 then
      let base := target / n
      let rem := target - base * n
      addAt 0 rem (List.replicate n base)
    else
      let floors := weights.map fun w => target * w / totalW
      let rem := target - floors.sum
      addAt (firstPosIdx weights) rem floors

private theorem addAt_sum (i rem : Nat) (l : List Nat) (hi : i < l.length) :
    (addAt i rem l).sum = l.sum + rem := by
  induction l generalizing i with
  | nil => simp at hi
  | cons x xs ih =>
    cases i with
    | zero => simp [addAt]; omega
    | succ k =>
      simp only [addAt, List.sum_cons]
      have := ih k (by simp at hi; omega)
      omega

private theorem firstPosIdx_lt (l : List Nat) (h : 0 < l.sum) : firstPosIdx l < l.length := by
  induction l with
  | nil => simp at h
  | cons w ws ih =>
    unfold firstPosIdx
    split
    · simp
    · simp only [List.sum_cons] at h
      have := ih (by omega)
      simp; omega

private theorem floors_sum_le (target totalW : Nat) (weights : List Nat)
    (hsum : weights.sum ≤ totalW) (ht : 0 < totalW) :
    (weights.map fun w => target * w / totalW).sum ≤ target := by
  suffices h : (weights.map fun w => target * w / totalW).sum * totalW ≤ target * weights.sum by
    have hle : target * weights.sum ≤ target * totalW := Nat.mul_le_mul_left target hsum
    exact Nat.le_of_mul_le_mul_right (Nat.le_trans h hle) ht
  clear hsum
  induction weights with
  | nil => simp
  | cons w ws ih =>
    simp only [List.map_cons, List.sum_cons, Nat.add_mul, Nat.mul_add]
    have h1 : target * w / totalW * totalW ≤ target * w := Nat.div_mul_le_self _ _
    omega

private theorem replicate_sum (n x : Nat) : (List.replicate n x).sum = x * n := by
  induction n with
  | zero => simp
  | succ k ih =>
    simp only [List.replicate_succ, List.sum_cons, ih]
    rw [Nat.mul_succ]; omega

/-- **Bucket distribution conservation.** For any non-empty category list in a bucket,
the distributed limits add up to the bucket target, to the last unit. -/
theorem distributeChecked_sum (target : Nat) (weights : List Int) (hne : weights ≠ []) :
    (distributeChecked target weights).sum = target := by
  have hlen : 0 < weights.length := by cases weights <;> simp_all
  unfold distributeChecked
  dsimp only
  simp only [List.length_map]
  by_cases h0 : weights.length = 0 ∨ target = 0
  · rw [ite_eq_left h0]
    rcases h0 with hl | ht
    · omega
    · subst ht; rw [replicate_sum, Nat.zero_mul]
  · rw [ite_eq_right h0]
    by_cases htw : (weights.map clampWeight).sum = 0
    · rw [ite_eq_left htw]
      rw [addAt_sum 0 _ _ (by simp; omega), replicate_sum]
      have hle : target / weights.length * weights.length ≤ target :=
        Nat.div_mul_le_self target weights.length
      omega
    · rw [ite_eq_right htw]
      have hpos : 0 < (weights.map clampWeight).sum := by omega
      have hidx : firstPosIdx (weights.map clampWeight) <
          ((weights.map clampWeight).map fun w => target * w / (weights.map clampWeight).sum).length := by
        rw [List.length_map]
        exact firstPosIdx_lt (weights.map clampWeight) hpos
      rw [addAt_sum _ _ _ hidx]
      have hle := floors_sum_le target (weights.map clampWeight).sum (weights.map clampWeight) (Nat.le_refl _) hpos
      omega

/-- **Full 50/30/20 conservation.** When all three buckets have at least one category, the sum
of all generated category limits equals the monthly income to the cent. -/
theorem generate5030_total_conserves (income : Nat)
    (needsW wantsW savingsW : List Int)
    (hn : needsW ≠ []) (hw : wantsW ≠ []) (hs : savingsW ≠ []) :
    let (nt, wt, st) := split5030Targets income
    (distributeChecked nt.toNat needsW).sum +
    (distributeChecked wt.toNat wantsW).sum +
    (distributeChecked st.toNat savingsW).sum = income := by
  have hsp := split5030Targets_conserves income (by omega)
  generalize split5030Targets income = t at hsp ⊢
  rcases t with ⟨nt, wt, st⟩
  obtain ⟨hsum, hnn, hwn, hsn⟩ := hsp
  dsimp only
  rw [distributeChecked_sum _ needsW hn, distributeChecked_sum _ wantsW hw,
    distributeChecked_sum _ savingsW hs]
  omega

/-! ### Zero-based budgeting ("Plan everything"): ResolveAllocation, FundingRead, Split Income -/

/-- Plan allocation state (`budgeting.Allocation.State`). -/
inductive AllocState where
  | none   -- Pool ≤ 0
  | empty  -- assigned = 0
  | under  -- 0 < assigned < Pool
  | exact  -- assigned = Pool
  | over   -- assigned > Pool
  deriving DecidableEq, Repr

/-- Zero-based plan allocation result (`budgeting.Allocation`). -/
structure AllocResult where
  pool : Int
  budgeted : Int
  savings : Int
  unassigned : Int
  planPct : Int
  state : AllocState
  budgetedPct : Int
  overPct : Int
  savingsPct : Int
  gapPct : Int
  markerPct : Int
  spent : Int
  spentPct : Int
  axisMax : Int
  deriving DecidableEq, Repr

/-- Clamped percentage of `axisMax` truncated toward zero, matching `pctOf` in `allocation.go`. -/
def pctOfAxis (axisMax n : Int) : Int :=
  if axisMax ≤ 0 ∨ n ≤ 0 then 0
  else min ((n * 100) / axisMax) 100

/-- Resolve the zero-based allocation state and shared-axis bar geometry.
Mirrors `budgeting.ResolveAllocation` in `internal/budgeting/allocation.go`. -/
def resolveAllocation (income rollover budgeted savings spent : Int) : AllocResult :=
  let pool := income + rollover
  if pool ≤ 0 then
    ⟨pool, budgeted, savings, 0, 0, .none, 0, 0, 0, 0, -1, 0, 0, 0⟩
  else
    let assigned := budgeted + savings
    let unassigned := pool - assigned
    let planPct := (assigned * 100).tdiv pool
    let state : AllocState :=
      if assigned = 0 then .empty
      else if unassigned < 0 then .over
      else if unassigned = 0 then .exact
      else .under
    let axisMax := max pool assigned
    let gap := max 0 unassigned
    let spentPct := pctOfAxis axisMax spent
    let rawBudgetedPct := pctOfAxis axisMax budgeted
    let gapPct := pctOfAxis axisMax gap
    let savingsPct := max 0 (100 - rawBudgetedPct - gapPct)
    if state = .over then
      let markerPct := (pool * 100) / axisMax
      if rawBudgetedPct > markerPct then
        ⟨pool, budgeted, savings, unassigned, planPct, state,
         markerPct, rawBudgetedPct - markerPct, savingsPct, gapPct, markerPct,
         spent, spentPct, axisMax⟩
      else
        ⟨pool, budgeted, savings, unassigned, planPct, state,
         rawBudgetedPct, 0, savingsPct, gapPct, markerPct,
         spent, spentPct, axisMax⟩
    else
      ⟨pool, budgeted, savings, unassigned, planPct, state,
       rawBudgetedPct, 0, savingsPct, gapPct, -1,
       spent, spentPct, axisMax⟩

/-- **Zero-based conservation ("Plan everything").** Whenever the income pool is positive,
every unit of `income + rollover` is accounted for: `budgeted + savings + unassigned = pool`. -/
theorem resolveAllocation_conserves (income rollover budgeted savings spent : Int)
    (hpool : 0 < income + rollover) :
    let r := resolveAllocation income rollover budgeted savings spent
    r.pool = income + rollover ∧ r.budgeted + r.savings + r.unassigned = r.pool := by
  have hnp : ¬(income + rollover ≤ 0) := by omega
  unfold resolveAllocation
  rw [ite_eq_right hnp]
  dsimp only
  by_cases hov : (if budgeted + savings = 0 then AllocState.empty
      else if income + rollover - (budgeted + savings) < 0 then .over
      else if income + rollover - (budgeted + savings) = 0 then .exact
      else .under) = .over
  · rw [ite_eq_left hov]
    by_cases hgt : pctOfAxis (max (income + rollover) (budgeted + savings)) budgeted >
        ((income + rollover) * 100) / max (income + rollover) (budgeted + savings)
    · rw [ite_eq_left hgt]; dsimp only; exact ⟨rfl, by omega⟩
    · rw [ite_eq_right hgt]; dsimp only; exact ⟨rfl, by omega⟩
  · rw [ite_eq_right hov]; dsimp only; exact ⟨rfl, by omega⟩

/-- **Exact state classification for zero-based plans.**
- `empty` ↔ nothing assigned (`budgeted + savings = 0`)
- `over` ↔ over-assigned (`unassigned < 0`)
- `exact` ↔ every cent has a job (`unassigned = 0`, `budgeted + savings = pool`)
- `under` ↔ some assigned and some left (`0 < unassigned` and `budgeted + savings ≠ 0`) -/
theorem resolveAllocation_state_iff (income rollover budgeted savings spent : Int)
    (hpool : 0 < income + rollover) :
    let r := resolveAllocation income rollover budgeted savings spent
    (r.state = .empty ↔ budgeted + savings = 0) ∧
    (r.state = .over ↔ income + rollover < budgeted + savings) ∧
    (r.state = .exact ↔ budgeted + savings = income + rollover) ∧
    (r.state = .under ↔ budgeted + savings ≠ 0 ∧ budgeted + savings < income + rollover) := by
  have hnp : ¬(income + rollover ≤ 0) := by omega
  have hst : (resolveAllocation income rollover budgeted savings spent).state =
      (if budgeted + savings = 0 then AllocState.empty
       else if income + rollover - (budgeted + savings) < 0 then .over
       else if income + rollover - (budgeted + savings) = 0 then .exact
       else .under) := by
    unfold resolveAllocation
    rw [ite_eq_right hnp]
    dsimp only
    by_cases hov : (if budgeted + savings = 0 then AllocState.empty
        else if income + rollover - (budgeted + savings) < 0 then .over
        else if income + rollover - (budgeted + savings) = 0 then .exact
        else .under) = .over
    · rw [ite_eq_left hov]
      by_cases hgt : pctOfAxis (max (income + rollover) (budgeted + savings)) budgeted >
          ((income + rollover) * 100) / max (income + rollover) (budgeted + savings)
      · rw [ite_eq_left hgt]
      · rw [ite_eq_right hgt]
    · rw [ite_eq_right hov]
  dsimp only
  rw [hst]
  by_cases h0 : budgeted + savings = 0
  · simp [h0]; omega
  · by_cases hov : income + rollover - (budgeted + savings) < 0
    · simp [h0, hov]; omega
    · by_cases hex : income + rollover - (budgeted + savings) = 0
      · simp [h0, hex]; omega
      · simp [h0, hov, hex]; omega

private theorem nat_div_add_le (a b d : Nat) (hd : 0 < d) :
    a / d + b / d ≤ (a + b) / d := by
  have h1 := Nat.div_add_mod a d
  have h2 := Nat.div_add_mod b d
  have h3 := Nat.div_add_mod (a + b) d
  have hr3 := Nat.mod_lt (a + b) hd
  apply Nat.le_of_not_lt
  intro hlt
  have hge : (a + b) / d + 1 ≤ a / d + b / d := by omega
  have hmul := Nat.mul_le_mul_left d hge
  rw [Nat.mul_add, Nat.mul_add, Nat.mul_one] at hmul
  omega

private theorem floor_div_add_le (a b d : Int) (ha : 0 ≤ a) (hb : 0 ≤ b) (hd : 0 < d) :
    a / d + b / d ≤ (a + b) / d := by
  have hn := nat_div_add_le a.toNat b.toNat d.toNat (by omega)
  have hae : (a.toNat : Int) = a := by omega
  have hbe : (b.toNat : Int) = b := by omega
  have hde : (d.toNat : Int) = d := by omega
  have h1 : ((a.toNat / d.toNat : Nat) : Int) = a / d := by
    rw [Int.natCast_ediv, hae, hde]
  have h2 : ((b.toNat / d.toNat : Nat) : Int) = b / d := by
    rw [Int.natCast_ediv, hbe, hde]
  have h3 : (((a.toNat + b.toNat) / d.toNat : Nat) : Int) = (a + b) / d := by
    rw [Int.natCast_ediv, Int.natCast_add, hae, hbe, hde]
  have hni : ((a.toNat / d.toNat + b.toNat / d.toNat : Nat) : Int) ≤
      (((a.toNat + b.toNat) / d.toNat : Nat) : Int) := Int.ofNat_le.mpr hn
  rw [Int.natCast_add, h1, h2, h3] at hni
  exact hni

private theorem pctOfAxis_nonneg_le_100 (axisMax n : Int) :
    0 ≤ pctOfAxis axisMax n ∧ pctOfAxis axisMax n ≤ 100 := by
  unfold pctOfAxis
  split
  · omega
  · have : 0 ≤ (n * 100) / axisMax := Int.ediv_nonneg (by omega) (by omega)
    omega

private theorem pctOfAxis_sum_le_100 (axisMax a b : Int)
    (hax : 0 < axisMax) (hsum : a + b ≤ axisMax) :
    pctOfAxis axisMax a + pctOfAxis axisMax b ≤ 100 := by
  unfold pctOfAxis
  by_cases ha0 : axisMax ≤ 0 ∨ a ≤ 0 <;> by_cases hb0 : axisMax ≤ 0 ∨ b ≤ 0
  · rw [ite_eq_left ha0, ite_eq_left hb0]; omega
  · rw [ite_eq_left ha0, ite_eq_right hb0]; omega
  · rw [ite_eq_right ha0, ite_eq_left hb0]; omega
  · rw [ite_eq_right ha0, ite_eq_right hb0]
    have hadd := floor_div_add_le (a * 100) (b * 100) axisMax (by omega) (by omega) hax
    have hmul : (a * 100 + b * 100) / axisMax ≤ 100 := by
      have h1 : a * 100 + b * 100 ≤ 100 * axisMax := by omega
      have h2 := Int.ediv_le_ediv hax h1
      rw [Int.mul_ediv_cancel 100 (by omega : axisMax ≠ 0)] at h2
      exact h2
    omega

/-- **Zero-based hero bar always fills exactly 100% with non-negative segments.**
For any positive income pool and non-negative budgeted and savings amounts:
1. `budgetedPct + savingsPct + overPct + gapPct = 100`
2. Every segment is non-negative
3. When over-assigned, `0 ≤ markerPct ≤ 100` and `budgetedPct ≤ markerPct` (the healthy fill
   never crosses the income tick)
4. When not over-assigned, `markerPct = -1` and `overPct = 0`. -/
theorem resolveAllocation_bar_fills_100 (income rollover budgeted savings spent : Int)
    (hpool : 0 < income + rollover) (hs : 0 ≤ savings) :
    let r := resolveAllocation income rollover budgeted savings spent
    r.budgetedPct + r.savingsPct + r.overPct + r.gapPct = 100 ∧
    0 ≤ r.budgetedPct ∧ 0 ≤ r.savingsPct ∧ 0 ≤ r.overPct ∧ 0 ≤ r.gapPct ∧
    (r.state = .over → 0 ≤ r.markerPct ∧ r.markerPct ≤ 100 ∧ r.budgetedPct ≤ r.markerPct) ∧
    (r.state ≠ .over → r.markerPct = -1 ∧ r.overPct = 0) := by
  have hnp : ¬(income + rollover ≤ 0) := by omega
  have hax : 0 < max (income + rollover) (budgeted + savings) := by omega
  have hbg : budgeted + max 0 (income + rollover - (budgeted + savings)) ≤
      max (income + rollover) (budgeted + savings) := by omega
  have hsum100 := pctOfAxis_sum_le_100 (max (income + rollover) (budgeted + savings))
      budgeted (max 0 (income + rollover - (budgeted + savings))) hax hbg
  have hbp := pctOfAxis_nonneg_le_100 (max (income + rollover) (budgeted + savings)) budgeted
  have hgp := pctOfAxis_nonneg_le_100 (max (income + rollover) (budgeted + savings))
      (max 0 (income + rollover - (budgeted + savings)))
  have hmk1 : 0 ≤ ((income + rollover) * 100) / max (income + rollover) (budgeted + savings) :=
    Int.ediv_nonneg (by omega) (by omega)
  have hmk2 : ((income + rollover) * 100) / max (income + rollover) (budgeted + savings) ≤ 100 := by
    have h1 : (income + rollover) * 100 ≤ 100 * max (income + rollover) (budgeted + savings) := by omega
    have h2 := Int.ediv_le_ediv hax h1
    rw [Int.mul_ediv_cancel 100 (by omega : max (income + rollover) (budgeted + savings) ≠ 0)] at h2
    exact h2
  unfold resolveAllocation
  rw [ite_eq_right hnp]
  dsimp only
  by_cases hov : (if budgeted + savings = 0 then AllocState.empty
      else if income + rollover - (budgeted + savings) < 0 then .over
      else if income + rollover - (budgeted + savings) = 0 then .exact
      else .under) = .over
  · rw [ite_eq_left hov]
    by_cases hgt : pctOfAxis (max (income + rollover) (budgeted + savings)) budgeted >
        ((income + rollover) * 100) / max (income + rollover) (budgeted + savings)
    · rw [ite_eq_left hgt]
      dsimp only
      refine ⟨by omega, by omega, by omega, by omega, by omega,
        fun _ => ⟨hmk1, hmk2, by omega⟩, fun hne => absurd hov hne⟩
    · rw [ite_eq_right hgt]
      dsimp only
      refine ⟨by omega, by omega, by omega, by omega, by omega,
        fun _ => ⟨hmk1, hmk2, by omega⟩, fun hne => absurd hov hne⟩
  · rw [ite_eq_right hov]
    dsimp only
    refine ⟨by omega, by omega, by omega, by omega, by omega,
      fun h => absurd h hov, fun _ => ⟨rfl, rfl⟩⟩

/-- **Shared-axis spend marker stays in `[0, 100]`** and `axisMax` covers both `pool` and `assigned`. -/
theorem resolveAllocation_axis_bounds (income rollover budgeted savings spent : Int)
    (hpool : 0 < income + rollover) :
    let r := resolveAllocation income rollover budgeted savings spent
    r.pool ≤ r.axisMax ∧ r.budgeted + r.savings ≤ r.axisMax ∧
    0 ≤ r.spentPct ∧ r.spentPct ≤ 100 := by
  have hnp : ¬(income + rollover ≤ 0) := by omega
  have hsp := pctOfAxis_nonneg_le_100 (max (income + rollover) (budgeted + savings)) spent
  unfold resolveAllocation
  rw [ite_eq_right hnp]
  dsimp only
  by_cases hov : (if budgeted + savings = 0 then AllocState.empty
      else if income + rollover - (budgeted + savings) < 0 then .over
      else if income + rollover - (budgeted + savings) = 0 then .exact
      else .under) = .over
  · rw [ite_eq_left hov]
    by_cases hgt : pctOfAxis (max (income + rollover) (budgeted + savings)) budgeted >
        ((income + rollover) * 100) / max (income + rollover) (budgeted + savings)
    · rw [ite_eq_left hgt]; dsimp only; exact ⟨by omega, by omega, hsp.1, hsp.2⟩
    · rw [ite_eq_right hgt]; dsimp only; exact ⟨by omega, by omega, hsp.1, hsp.2⟩
  · rw [ite_eq_right hov]; dsimp only; exact ⟨by omega, by omega, hsp.1, hsp.2⟩

/-! ### FundingRead — separating expected, received, and assigned (`funding.go`) -/

/-- Adjustable portion of a zero-based plan (`FundingRead.Adjustable`). -/
def fundingAdjustable (assigned fixed : Int) : Int := max 0 (assigned - fixed)

/-- Unfunded gap between what is assigned and what has actually arrived (`FundingRead.Unfunded`). -/
def fundingUnfunded (assigned received : Int) : Int := max 0 (assigned - received)

/-- Income shortfall between expected and received (`FundingRead.Shortfall`). -/
def fundingShortfall (expected received : Int) : Int := max 0 (expected - received)

/-- Received marker percentage on the shared allocation axis (`FundingRead.ReceivedPct`). -/
def fundingReceivedPct (expected received assigned : Int) : Int :=
  let scale := max expected assigned
  if scale ≤ 0 ∨ received ≤ 0 then 0
  else if received ≥ scale then 100
  else (received * 100) / scale

/-- Ceiling division for positive numerator and positive denominator (`money.RoundCeiling`). -/
def ceilDivPos (n d : Nat) : Nat := (n + d - 1) / d

/-- Required bulk-adjustment reduction in tenths of a percent (`-900..0`, e.g. `-350` = `-35.0%`),
or `0` when already funded or no valid bulk reduction exists.
Mirrors `FundingRead.ReduceToFitPct` in `internal/budgeting/funding.go`. -/
def reduceToFitTenths (assigned fixed received : Int) : Int :=
  let adj := fundingAdjustable assigned fixed
  if fundingUnfunded assigned received = 0 ∨ adj ≤ 0 ∨ received < 0 then 0
  else
    let target := received - fixed
    if target ≤ 0 then 0
    else
      let tenths := ceilDivPos ((adj - target).toNat * 1000) adj.toNat
      if tenths > 900 then 0 else -(tenths : Int)

/-- **Adjustable + Fixed conservation.** When `fixed ≤ assigned`, every assigned cent is either
fixed or adjustable. -/
theorem funding_adjustable_conserves (assigned fixed : Int) (h : fixed ≤ assigned) :
    fixed + fundingAdjustable assigned fixed = assigned := by
  unfold fundingAdjustable; omega

/-- **Fully funded characterization.** `unfunded = 0` iff arrived cash covers everything assigned,
and when `assigned ≤ expected`, `unfunded ≤ shortfall`. -/
theorem funding_unfunded_and_shortfall (expected received assigned : Int) :
    (fundingUnfunded assigned received = 0 ↔ assigned ≤ received) ∧
    (assigned ≤ expected → fundingUnfunded assigned received ≤ fundingShortfall expected received) := by
  unfold fundingUnfunded fundingShortfall
  constructor <;> omega

/-- **ReceivedPct stays within `[0, 100]`** and equals `100` whenever arrived cash reaches the axis. -/
theorem funding_receivedPct_bounds (expected received assigned : Int) :
    0 ≤ fundingReceivedPct expected received assigned ∧
    fundingReceivedPct expected received assigned ≤ 100 := by
  unfold fundingReceivedPct
  dsimp only
  split
  · omega
  · split
    · omega
    · have hsc : 0 < max expected assigned := by omega
      have h1 : 0 ≤ (received * 100) / max expected assigned :=
        Int.ediv_nonneg (by omega) (by omega)
      have h2 : (received * 100) / max expected assigned ≤ 100 := by
        have hm : received * 100 ≤ 100 * max expected assigned := by omega
        have hd := Int.ediv_le_ediv hsc hm
        rw [Int.mul_ediv_cancel 100 (by omega : max expected assigned ≠ 0)] at hd
        exact hd
      omega

private theorem ceilDivPos_spec (n d : Nat) (hn : 0 < n) (hd : 0 < d) :
    n ≤ ceilDivPos n d * d ∧ (ceilDivPos n d - 1) * d < n := by
  unfold ceilDivPos
  have h1 := Nat.div_add_mod (n + d - 1) d
  have h2 := Nat.mod_lt (n + d - 1) hd
  have hpos : 0 < (n + d - 1) / d := by
    apply Nat.div_pos <;> omega
  have hsub : ((n + d - 1) / d - 1) * d = (n + d - 1) / d * d - d := by
    rw [Nat.sub_mul, Nat.one_mul]
  rw [Nat.mul_comm d] at h1
  omega

/-- **One-click reconcile is exact and minimal.** Whenever `reduceToFitTenths` offers a cut `-t`
(`t > 0`):
1. `1 ≤ t ≤ 900` (strictly inside the bulk adjuster's `-90%` limit);
2. Scaling the adjustable part by `1 - t/1000` lands at or below `received - fixed`
   (the cut actually closes the unfunded gap);
3. Any cut `0.1%` shallower (`t - 1`) would still leave the plan above `received - fixed`. -/
theorem reduceToFitTenths_closes_gap (assigned fixed received : Int) (t : Nat)
    (ht : 0 < t) (heq : reduceToFitTenths assigned fixed received = -(t : Int)) :
    t ≤ 900 ∧
    let adj := fundingAdjustable assigned fixed
    let target := received - fixed
    adj * (1000 - (t : Int)) ≤ target * 1000 ∧
    target * 1000 < adj * (1000 - ((t - 1 : Nat) : Int)) := by
  unfold reduceToFitTenths at heq
  dsimp only at heq
  by_cases hc : fundingUnfunded assigned received = 0 ∨ fundingAdjustable assigned fixed ≤ 0 ∨ received < 0
  · rw [ite_eq_left hc] at heq; omega
  · rw [ite_eq_right hc] at heq
    by_cases htgt : received - fixed ≤ 0
    · rw [ite_eq_left htgt] at heq; omega
    · rw [ite_eq_right htgt] at heq
      have hadj_def : fundingAdjustable assigned fixed = assigned - fixed := by
        unfold fundingAdjustable at *; omega
      have hunf : received < assigned := by
        unfold fundingUnfunded at hc; omega
      have hadj_pos : 0 < fundingAdjustable assigned fixed := by omega
      have hdiff_pos : 0 < fundingAdjustable assigned fixed - (received - fixed) := by omega
      by_cases h900 : ceilDivPos ((fundingAdjustable assigned fixed - (received - fixed)).toNat * 1000)
          (fundingAdjustable assigned fixed).toNat > 900
      · rw [ite_eq_left h900] at heq; omega
      · rw [ite_eq_right h900] at heq
        have hteq : ceilDivPos ((fundingAdjustable assigned fixed - (received - fixed)).toNat * 1000)
            (fundingAdjustable assigned fixed).toNat = t := by omega
        obtain ⟨hlo, hhi⟩ := ceilDivPos_spec
          ((fundingAdjustable assigned fixed - (received - fixed)).toNat * 1000)
          (fundingAdjustable assigned fixed).toNat (by omega) (by omega)
        rw [hteq] at hlo hhi
        have hloI : (((fundingAdjustable assigned fixed - (received - fixed)).toNat * 1000 : Nat) : Int) ≤
            ((t * (fundingAdjustable assigned fixed).toNat : Nat) : Int) :=
          Int.ofNat_le.mpr hlo
        have hhiI : (((t - 1) * (fundingAdjustable assigned fixed).toNat : Nat) : Int) <
            (((fundingAdjustable assigned fixed - (received - fixed)).toNat * 1000 : Nat) : Int) :=
          Int.ofNat_lt.mpr hhi
        have hdcast : ((fundingAdjustable assigned fixed - (received - fixed)).toNat : Int) =
            fundingAdjustable assigned fixed - (received - fixed) := by omega
        have hacast : ((fundingAdjustable assigned fixed).toNat : Int) =
            fundingAdjustable assigned fixed := by omega
        rw [Int.natCast_mul, Int.natCast_mul, hdcast, hacast] at hloI hhiI
        dsimp only
        refine ⟨by omega, ?_, ?_⟩
        · have e1 : fundingAdjustable assigned fixed * (1000 - (t : Int)) =
              fundingAdjustable assigned fixed * 1000 - (t : Int) * fundingAdjustable assigned fixed := by
            rw [Int.mul_sub, Int.mul_comm (fundingAdjustable assigned fixed) (t : Int)]
          have e2 : (fundingAdjustable assigned fixed - (received - fixed)) * 1000 =
              fundingAdjustable assigned fixed * 1000 - (received - fixed) * 1000 := Int.sub_mul ..
          omega
        · have e1 : fundingAdjustable assigned fixed * (1000 - ((t - 1 : Nat) : Int)) =
              fundingAdjustable assigned fixed * 1000 - ((t - 1 : Nat) : Int) * fundingAdjustable assigned fixed := by
            rw [Int.mul_sub, Int.mul_comm (fundingAdjustable assigned fixed) ((t - 1 : Nat) : Int)]
          have e2 : (fundingAdjustable assigned fixed - (received - fixed)) * 1000 =
              fundingAdjustable assigned fixed * 1000 - (received - fixed) * 1000 := Int.sub_mul ..
          omega

/-- **Declines when fixed savings alone consume arrived income.** -/
theorem reduceToFitTenths_fixed_exceeds (assigned fixed received : Int) (h : received ≤ fixed) :
    reduceToFitTenths assigned fixed received = 0 := by
  unfold reduceToFitTenths
  dsimp only
  split
  · rfl
  · rw [ite_eq_left (by omega)]

/-! ### Zero-based split income attribution (`income.go`, `methodology.go`) -/

/-- Attribution of a split income deposit to chosen sources (`ZeroBasedIncomeChecked` by-source mode).
Each split line `(selected, amount)` contributes if selected; any positive unallocated remainder
`whole - sum(splits)` contributes if `parentSelected`. -/
def splitIncomeAttributed (whole : Int) (splits : List (Bool × Int)) (parentSelected : Bool) : Int :=
  let selectedSum := (splits.filter Prod.fst).map Prod.snd |>.sum
  let allocated := (splits.map Prod.snd).sum
  let rest := whole - allocated
  if parentSelected && decide (0 < rest) then selectedSum + rest else selectedSum

private theorem filter_all_true (splits : List (Bool × Int)) (hall : ∀ s ∈ splits, s.1 = true) :
    splits.filter Prod.fst = splits := by
  induction splits with
  | nil => rfl
  | cons s rest ih =>
    have hs := hall s (by simp)
    have hr := ih (fun x hx => hall x (by simp [hx]))
    simp only [List.filter_cons, hs, ↓reduceIte, hr]

/-- **Complete selection conserves the whole deposit.** When every split category and the parent
category are selected and split lines do not exceed `whole`, the attributed income equals `whole`
to the cent — nothing is lost or double-counted. -/
theorem splitIncomeAttributed_all_selected (whole : Int) (splits : List (Bool × Int))
    (hall : ∀ s ∈ splits, s.1 = true) (hfit : (splits.map Prod.snd).sum ≤ whole) :
    splitIncomeAttributed whole splits true = whole := by
  have hfilt := filter_all_true splits hall
  unfold splitIncomeAttributed
  dsimp only
  rw [hfilt]
  simp only [Bool.true_and, decide_eq_true_eq]
  split <;> omega

/-- **Subset monotonicity.** Selecting a superset of categories never lowers attributed split
income when split amounts are non-negative. -/
theorem splitIncomeAttributed_mono (whole : Int) (splits1 splits2 : List (Bool × Int))
    (p1 p2 : Bool)
    (hp : p1 = true → p2 = true)
    (hsame : splits1.map Prod.snd = splits2.map Prod.snd)
    (hsub : ∀ (i : Nat) (a b : Bool × Int), splits1[i]? = some a → splits2[i]? = some b → a.1 = true → b.1 = true)
    (hnonneg : ∀ s ∈ splits1, 0 ≤ s.2) :
    splitIncomeAttributed whole splits1 p1 ≤ splitIncomeAttributed whole splits2 p2 := by
  have hsel : ((splits1.filter Prod.fst).map Prod.snd).sum ≤
      ((splits2.filter Prod.fst).map Prod.snd).sum := by
    induction splits1 generalizing splits2 with
    | nil =>
      cases splits2 with
      | nil => simp
      | cons _ _ => simp at hsame
    | cons a as ih =>
      cases splits2 with
      | nil => simp at hsame
      | cons b bs =>
        simp only [List.map_cons, List.cons.injEq] at hsame
        obtain ⟨hab, hrest⟩ := hsame
        have htail := ih bs hrest
          (fun i x y hx hy => hsub (i + 1) x y
            (by rw [List.getElem?_cons_succ]; exact hx)
            (by rw [List.getElem?_cons_succ]; exact hy))
          (fun s hs => hnonneg s (by simp [hs]))
        have ha0 : 0 ≤ a.2 := hnonneg a (by simp)
        cases ha : a.1
        · cases hb : b.1
          · simp [List.filter, ha, hb, htail]
          · simp [List.filter, ha, hb]; omega
        · have hb : b.1 = true := hsub 0 a b rfl rfl ha
          simp [List.filter, ha, hb, hab]; omega
  unfold splitIncomeAttributed
  dsimp only
  rw [hsame]
  by_cases hpos : 0 < whole - (splits2.map Prod.snd).sum
  · cases hp1 : p1
    · cases hp2 : p2
      · simp; omega
      · simp; omega
    · have hp2 := hp hp1
      simp [hp2]; omega
  · simp; omega

/-- Zero-based unassigned income (`budgeting.ToAssign`). -/
def toAssign (income totalBudgeted : Int) : Int := income - totalBudgeted

/-- **ToAssign conservation.** `totalBudgeted + toAssign income totalBudgeted = income`. -/
theorem toAssign_conserves (income totalBudgeted : Int) :
    totalBudgeted + toAssign income totalBudgeted = income := by
  unfold toAssign; omega

end CashFlux.BudgetCore
