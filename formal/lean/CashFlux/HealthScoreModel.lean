/-
SPDX-License-Identifier: MIT

Household financial health score (`internal/healthscore`: Evaluate, Points, BandFor)
and credit-health scoring primitives (`internal/credithealth`: UtilScore, BandFor,
PaymentRecord.Score, Cross).
-/
import CashFlux.Rounding

namespace CashFlux.HealthScoreModel

/-! ### 1. Shared 5-tier score bands (`healthscore.BandFor`, `credithealth.BandFor`) -/

/-- Qualitative score tier shared by `healthscore.BandFor` and `credithealth.BandFor`. -/
inductive ScoreBand
  | critical
  | needsWork
  | fair
  | good
  | excellent
  | noData
  deriving DecidableEq, Repr

/-- Rank of a scored band from worst (0) to best (4). -/
def scoreBandRank : ScoreBand → Nat
  | .critical => 0
  | .needsWork => 1
  | .fair => 2
  | .good => 3
  | .excellent => 4
  | .noData => 0

/-- Maps a 0-100 score to its qualitative tier (`healthscore.BandFor` and `credithealth.BandFor`). -/
def bandFor (score : Int) : ScoreBand :=
  if 80 ≤ score then .excellent
  else if 60 ≤ score then .good
  else if 40 ≤ score then .fair
  else if 25 ≤ score then .needsWork
  else .critical

/-- **Band monotonicity.** A higher score never lands in a worse band. -/
theorem bandFor_mono {a b : Int} (h : a ≤ b) :
    scoreBandRank (bandFor a) ≤ scoreBandRank (bandFor b) := by
  unfold bandFor
  by_cases ha80 : 80 ≤ a
  · have hb80 : 80 ≤ b := by omega
    simp [ha80, hb80, scoreBandRank]
  · by_cases ha60 : 60 ≤ a
    · by_cases hb80 : 80 ≤ b
      · simp [ha80, ha60, hb80, scoreBandRank]
      · have hb60 : 60 ≤ b := by omega
        simp [ha80, ha60, hb80, hb60, scoreBandRank]
    · by_cases ha40 : 40 ≤ a
      · by_cases hb80 : 80 ≤ b
        · simp [ha80, ha60, ha40, hb80, scoreBandRank]
        · by_cases hb60 : 60 ≤ b
          · simp [ha80, ha60, ha40, hb80, hb60, scoreBandRank]
          · have hb40 : 40 ≤ b := by omega
            simp [ha80, ha60, ha40, hb80, hb60, hb40, scoreBandRank]
      · by_cases ha25 : 25 ≤ a
        · by_cases hb80 : 80 ≤ b
          · simp [ha80, ha60, ha40, ha25, hb80, scoreBandRank]
          · by_cases hb60 : 60 ≤ b
            · simp [ha80, ha60, ha40, ha25, hb80, hb60, scoreBandRank]
            · by_cases hb40 : 40 ≤ b
              · simp [ha80, ha60, ha40, ha25, hb80, hb60, hb40, scoreBandRank]
              · have hb25 : 25 ≤ b := by omega
                simp [ha80, ha60, ha40, ha25, hb80, hb60, hb40, hb25, scoreBandRank]
        · simp [ha80, ha60, ha40, ha25, scoreBandRank]

/-- **Band boundaries.** Exact transitions at 25, 40, 60, and 80. -/
theorem bandFor_boundaries :
    bandFor 24 = .critical ∧ bandFor 25 = .needsWork ∧
    bandFor 39 = .needsWork ∧ bandFor 40 = .fair ∧
    bandFor 59 = .fair ∧ bandFor 60 = .good ∧
    bandFor 79 = .good ∧ bandFor 80 = .excellent := by
  decide

/-! ### 2. Household health score (`healthscore.Evaluate`, `healthscore.Points`) -/

/-- Clamp an integer to `[0, 100]` (`healthscore.clampPct`). -/
def clampPct (v : Int) : Nat :=
  if v ≤ 0 then 0 else if 100 ≤ v then 100 else v.toNat

/-- Linear interpolation on `[x0, x1]` from `y0` to `y1`, rounded half up (`healthscore.between`). -/
def between (x x0 y0 x1 y1 : Int) : Nat :=
  ((2 * (y0 * (x1 - x0) + (x - x0) * (y1 - y0)) + (x1 - x0)) / (2 * (x1 - x0))).toNat

/-- Savings-rate factor score (`healthscore.savingsScore`): 0% -> 0, 20%+ -> 100. -/
def savingsScore (pct : Int) : Nat :=
  between (min (max pct 0) 20) 0 0 20 100

/-- Emergency-fund factor score in tenths of a month (`healthscore.emergencyScore`):
piecewise-linear through (0,0), (10,25), (30,60), (60,100). -/
def emergencyScore (tenths : Int) : Nat :=
  if tenths ≤ 0 then 0
  else if tenths < 10 then between tenths 0 0 10 25
  else if tenths < 30 then between tenths 10 25 30 60
  else if tenths < 60 then between tenths 30 60 60 100
  else 100

/-- Debt-obligation factor score (`healthscore.obligationScore`): no liabilities or <= 15% -> 100,
linear through (36,50), (43,0). -/
def obligationScore (pct : Int) (hasLiabilities : Bool) : Nat :=
  if !hasLiabilities || pct ≤ 15 then 100
  else if pct < 36 then between pct 15 100 36 50
  else if pct < 43 then between pct 36 50 43 0
  else 0

/-- Budget-adherence factor score (`clampPct`). -/
def budgetScore (pct : Int) : Nat := clampPct pct

/-- Credit-utilization factor score (`healthscore.utilizationScore`):
<= 10% -> 100, linear through (30,70), (80,0). -/
def hsUtilScore (pct : Int) : Nat :=
  if pct ≤ 10 then 100
  else if pct < 30 then between pct 10 100 30 70
  else if pct < 80 then between pct 30 70 80 0
  else 0

/-- Net-worth trend factor score in tenths of a percent (`healthscore.nwTrendScore`):
piecewise-linear through (-100,0), (20,40), (50,80), (100,100). -/
def nwTrendScore (tenths : Int) : Nat :=
  if tenths ≤ -100 then 0
  else if tenths < 20 then between tenths (-100) 0 20 40
  else if tenths < 50 then between tenths 20 40 50 80
  else if tenths < 100 then between tenths 50 80 100 100
  else 100

theorem clampPct_le_100 (v : Int) : clampPct v ≤ 100 := by
  unfold clampPct
  split
  · omega
  · split <;> omega

/-- Every healthscore factor curve lands in `[0, 100]`. -/
theorem factor_scores_le_100 (x : Int) (hl : Bool) :
    savingsScore x ≤ 100 ∧ emergencyScore x ≤ 100 ∧ obligationScore x hl ≤ 100 ∧
    budgetScore x ≤ 100 ∧ hsUtilScore x ≤ 100 ∧ nwTrendScore x ≤ 100 := by
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩
  · unfold savingsScore between; omega
  · unfold emergencyScore between
    by_cases h1 : x ≤ 0
    · simp [h1]
    · by_cases h2 : x < 10
      · simp only [h1, h2, ↓reduceIte]; omega
      · by_cases h3 : x < 30
        · simp only [h1, h2, h3, ↓reduceIte]; omega
        · by_cases h4 : x < 60
          · simp only [h1, h2, h3, h4, ↓reduceIte]; omega
          · simp [h1, h2, h3, h4]
  · unfold obligationScore between
    by_cases h1 : !hl || x ≤ 15
    · simp [h1]
    · have hx : ¬(x ≤ 15) := by
        intro hle
        apply h1
        simp [hle]
      by_cases h2 : x < 36
      · simp only [h1, Bool.false_eq_true, h2, ↓reduceIte]; omega
      · by_cases h3 : x < 43
        · simp only [h1, Bool.false_eq_true, h2, h3, ↓reduceIte]; omega
        · simp [h1, h2, h3]
  · exact clampPct_le_100 x
  · unfold hsUtilScore between
    by_cases h1 : x ≤ 10
    · simp [h1]
    · by_cases h2 : x < 30
      · simp only [h1, h2, ↓reduceIte]; omega
      · by_cases h3 : x < 80
        · simp only [h1, h2, h3, ↓reduceIte]; omega
        · simp [h1, h2, h3]
  · unfold nwTrendScore between
    by_cases h1 : x ≤ -100
    · simp [h1]
    · by_cases h2 : x < 20
      · simp only [h1, h2, ↓reduceIte]; omega
      · by_cases h3 : x < 50
        · simp only [h1, h2, h3, ↓reduceIte]; omega
        · by_cases h4 : x < 100
          · simp only [h1, h2, h3, h4, ↓reduceIte]; omega
          · simp [h1, h2, h3, h4]

/-- **Savings score is monotone.** Higher savings rate never lowers the score. -/
theorem savingsScore_mono {a b : Int} (h : a ≤ b) : savingsScore a ≤ savingsScore b := by
  unfold savingsScore between; omega

/-- **Healthscore utilization score is antitone.** Higher utilization never raises the score. -/
theorem hsUtilScore_anti {a b : Int} (h : a ≤ b) : hsUtilScore b ≤ hsUtilScore a := by
  unfold hsUtilScore between
  by_cases ha1 : a ≤ 10
  · simp only [ha1, ↓reduceIte]
    by_cases hb1 : b ≤ 10
    · simp [hb1]
    · by_cases hb2 : b < 30
      · simp only [hb1, hb2, ↓reduceIte]; omega
      · by_cases hb3 : b < 80
        · simp only [hb1, hb2, hb3, ↓reduceIte]; omega
        · simp [hb1, hb2, hb3]
  · have hb1 : ¬(b ≤ 10) := by omega
    by_cases ha2 : a < 30
    · simp only [ha1, ha2, hb1, ↓reduceIte]
      by_cases hb2 : b < 30
      · simp only [hb2, ↓reduceIte]; omega
      · by_cases hb3 : b < 80
        · simp only [hb2, hb3, ↓reduceIte]; omega
        · simp [hb2, hb3]
    · have hb2 : ¬(b < 30) := by omega
      by_cases ha3 : a < 80
      · simp only [ha1, ha2, ha3, hb1, hb2, ↓reduceIte]
        by_cases hb3 : b < 80
        · simp only [hb3, ↓reduceIte]; omega
        · simp [hb3]
      · have hb3 : ¬(b < 80) := by omega
        simp [ha1, ha2, ha3, hb1, hb2, hb3]

/-- Negative cash-flow penalty (`healthscore.negativeCashFlowPenalty`). -/
def negativeCashFlowPenalty : Nat := 15

/-- Integer weighted average of applicable `(weight, score)` pairs (`Result.average`),
rounded half up. -/
def weightedAverage (items : List (Nat × Nat)) : Nat :=
  let whole := (items.map Prod.fst).sum
  let sum := (items.map fun p => p.1 * p.2).sum
  if whole = 0 then 0 else roundNat sum whole

/-- **Weighted average bounds.** When every factor score is in `[0, 100]`, the weighted average is
in `[0, 100]`. -/
theorem weightedAverage_le_100 (items : List (Nat × Nat)) (h : ∀ p ∈ items, p.2 ≤ 100) :
    weightedAverage items ≤ 100 := by
  have hsum : (items.map fun p => p.1 * p.2).sum ≤ (items.map Prod.fst).sum * 100 := by
    induction items with
    | nil => simp
    | cons p rest ih =>
      have hp := h p (by simp)
      have hr := ih fun q hq => h q (by simp [hq])
      simp only [List.map_cons, List.sum_cons, Nat.add_mul]
      have hmul : p.1 * p.2 ≤ p.1 * 100 := Nat.mul_le_mul_left p.1 hp
      omega
  unfold weightedAverage roundNat
  dsimp only
  split
  · omega
  · rename_i hne
    have hpos : 0 < (items.map Prod.fst).sum := by omega
    have hle : 2 * (items.map fun p => p.1 * p.2).sum + (items.map Prod.fst).sum <
        101 * (2 * (items.map Prod.fst).sum) := by omega
    have hdiv : (2 * (items.map fun p => p.1 * p.2).sum + (items.map Prod.fst).sum) /
        (2 * (items.map Prod.fst).sum) < 101 :=
      (Nat.div_lt_iff_lt_mul (by omega)).mpr hle
    omega

/-- Inputs to `healthscore.Evaluate` (with `EmergencyMonths` and `NWTrendPct` already in tenths,
matching `tenths(...)` in Go). -/
structure HSInputs where
  tooSoon : Bool
  hasIncome : Bool
  spentOnly : Bool
  overspent : Bool
  savingsRatePct : Int
  hasLiquid : Bool
  emergencyTenths : Int
  hasLiabilities : Bool
  obligationPct : Int
  hasBudgets : Bool
  budgetPct : Int
  hasCredit : Bool
  utilPct : Int
  hasNWTrend : Bool
  nwTrendTenths : Int
  deriving DecidableEq, Repr

/-- Extract the applicable `(weight, score)` list from `HSInputs`, in canonical factor order. -/
def applicableFactors (inp : HSInputs) : List (Nat × Nat) :=
  let hasFlow := inp.hasIncome || inp.spentOnly
  let savScore := if inp.hasIncome then savingsScore inp.savingsRatePct else 0
  let debtScore := if inp.hasIncome || !inp.hasLiabilities then obligationScore inp.obligationPct inp.hasLiabilities else 0
  let raw : List (Bool × Nat × Nat) :=
    [ (hasFlow, 25, savScore),
      (inp.hasLiquid, 25, emergencyScore inp.emergencyTenths),
      (hasFlow, 20, debtScore),
      (inp.hasBudgets, 10, budgetScore inp.budgetPct),
      (inp.hasCredit, 10, hsUtilScore inp.utilPct),
      (inp.hasNWTrend, 10, nwTrendScore inp.nwTrendTenths) ]
  raw.filterMap fun t => if t.1 then some (t.2.1, t.2.2) else none

/-- Overall evaluation output matching `healthscore.Evaluate`. -/
structure HSResult where
  score : Nat
  band : ScoreBand
  negativeCashFlow : Bool
  applicableCount : Nat
  items : List (Nat × Nat)
  deriving DecidableEq, Repr

/-- Exact model of `healthscore.Evaluate`. -/
def evaluateHS (inp : HSInputs) : HSResult :=
  let items := applicableFactors inp
  let count := items.length
  let hasFlow := inp.hasIncome || inp.spentOnly
  let negCF := hasFlow && (inp.overspent || decide (inp.savingsRatePct < 0))
  if count < 2 || inp.tooSoon then
    ⟨0, .noData, negCF, count, items⟩
  else
    let avg := weightedAverage items
    let score := if negCF then avg - negativeCashFlowPenalty else avg
    ⟨score, bandFor (score : Int), negCF, count, items⟩

/-! ### 3. Exact `healthscore.Points` and proof that the parts add up to the score -/

/-- Indexed largest-remainder distribution mirroring `healthscore.divide`.
Each entry `i` starts at `base[i] = max (parts[i] / by) (least[i])`; entries that were not
raised by `least` and have `parts[i] % by > 0` are stably sorted by descending remainder
`parts[i] % by` (earliest index breaks ties), and the first `total - sum(base)` entries get `+1`. -/
def divide (parts : List Nat) (byDiv total : Nat) (least : List Nat) : List Nat :=
  let n := parts.length
  let base : List Nat := (List.range n).map fun i =>
    let p := parts.getD i 0
    let q := p / byDiv
    let l := least.getD i 0
    if l > q then l else q
  let elig : List Nat := (List.range n).filter fun i =>
    let p := parts.getD i 0
    let q := p / byDiv
    let l := least.getD i 0
    !(l > q) && (p % byDiv > 0)
  let cmp (a b : Nat) : Bool :=
    let ra := parts.getD a 0 % byDiv
    let rb := parts.getD b 0 % byDiv
    if ra = rb then decide (a ≤ b) else decide (rb < ra)
  let sorted := elig.mergeSort cmp
  let rem := total - base.sum
  let bumped := sorted.take rem
  (List.range n).map fun i =>
    base.getD i 0 + (if bumped.contains i then 1 else 0)

/-- One factor's displayed point share (`healthscore.Share`). -/
structure PointShare where
  ofPts : Nat
  pts : Nat
  deriving DecidableEq, Repr

/-- Exact model of `healthscore.Points`: returns `(shares, deducted)`. -/
def pointsOf (r : HSResult) : List PointShare × Nat :=
  if r.band = .noData then ([], 0)
  else
    let whole := (r.items.map Prod.fst).sum
    let weights := r.items.map fun p => p.1 * 100
    let losses := r.items.map fun p => p.1 * (100 - p.2)
    let avg := weightedAverage r.items
    let lost := divide losses whole (100 - avg) []
    let ofList := divide weights whole 100 lost
    let shares := (List.range r.items.length).map fun i =>
      let o := ofList.getD i 0
      let l := lost.getD i 0
      ⟨o, o - l⟩
    (shares, avg - r.score)

/-! #### Proofs for `divide` and `pointsOf` -/

private theorem range_map_getD_add (n : Nat) (f : Nat → Nat) (bump : Nat → Bool) :
    ((List.range n).map fun i => f i + (if bump i then 1 else 0)).sum =
      ((List.range n).map f).sum + ((List.range n).filter bump).length := by
  induction n with
  | zero => simp
  | succ k ih =>
    rw [List.range_succ, List.map_append, List.sum_append, List.map_append, List.sum_append,
        List.filter_append, List.length_append, ih]
    simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Nat.add_zero,
      List.filter_cons, List.filter_nil]
    cases hb : bump k <;> simp <;> omega

private theorem filter_contains_nodup (n : Nat) (xs : List Nat) (hnd : xs.Nodup)
    (hlt : ∀ x ∈ xs, x < n) :
    ((List.range n).filter (fun i => xs.contains i)).length = xs.length := by
  have hp : ((List.range n).filter (fun i => xs.contains i)).Perm xs := by
    refine (List.perm_ext_iff_of_nodup (List.nodup_range.filter _) hnd).mpr ?_
    intro x
    simp only [List.mem_filter, List.mem_range, List.contains_eq_mem, decide_eq_true_eq]
    exact ⟨fun h => h.2, fun h => ⟨hlt x h, h⟩⟩
  exact hp.length_eq

/-- Helper: `(List.range xs.length).map (fun i => xs.getD i 0) = xs`. -/
private theorem range_map_getD_eq (xs : List Nat) :
    (List.range xs.length).map (fun i => xs.getD i 0) = xs := by
  apply List.ext_getElem (by simp)
  intro i hi1 hi2
  simp only [List.getElem_map, List.getElem_range]
  rw [List.getD_eq_getElem?_getD, List.getElem?_eq_getElem hi2]
  rfl

/-- **General sum conservation of `divide`.** Whenever `base.sum ≤ total` and
`total - base.sum ≤ elig.length`, the output of `divide` sums to exact `total`. -/
theorem divide_sum (parts : List Nat) (byDiv total : Nat) (least : List Nat)
    (hlo : ((List.range parts.length).map fun i =>
              let p := parts.getD i 0; let q := p / byDiv; let l := least.getD i 0
              if l > q then l else q).sum ≤ total)
    (hhi : total - ((List.range parts.length).map fun i =>
              let p := parts.getD i 0; let q := p / byDiv; let l := least.getD i 0
              if l > q then l else q).sum ≤
           ((List.range parts.length).filter fun i =>
              let p := parts.getD i 0; let q := p / byDiv; let l := least.getD i 0
              !(l > q) && (p % byDiv > 0)).length) :
    (divide parts byDiv total least).sum = total := by
  unfold divide
  dsimp only
  let n := parts.length
  let base : List Nat := (List.range n).map fun i =>
    let p := parts.getD i 0; let q := p / byDiv; let l := least.getD i 0
    if l > q then l else q
  let elig : List Nat := (List.range n).filter fun i =>
    let p := parts.getD i 0; let q := p / byDiv; let l := least.getD i 0
    !(l > q) && (p % byDiv > 0)
  let cmp : Nat → Nat → Bool := fun a b =>
    let ra := parts.getD a 0 % byDiv; let rb := parts.getD b 0 % byDiv
    if ra = rb then decide (a ≤ b) else decide (rb < ra)
  let sorted := elig.mergeSort cmp
  let rem := total - base.sum
  let bumped := sorted.take rem
  have hperm : sorted.Perm elig := List.mergeSort_perm elig cmp
  have helig_nd : elig.Nodup := List.nodup_range.filter _
  have hsorted_nd : sorted.Nodup := hperm.nodup_iff.mpr helig_nd
  have hbumped_nd : bumped.Nodup := hsorted_nd.sublist (List.take_sublist _ _)
  have hbumped_lt : ∀ x ∈ bumped, x < n := by
    intro x hx
    have hx' : x ∈ sorted := List.mem_of_mem_take hx
    have hx'' : x ∈ elig := hperm.mem_iff.mp hx'
    exact List.mem_range.mp (List.mem_filter.mp hx'').1
  have hget : ((List.range n).map fun i => base.getD i 0).sum = base.sum := by
    have hlen : base.length = n := by simp [base]
    rw [← hlen, range_map_getD_eq]
  have htake : bumped.length = rem := by
    rw [List.length_take, hperm.length_eq]
    exact Nat.min_eq_left hhi
  have hbase_le : base.sum ≤ total := hlo
  change ((List.range n).map fun i => base.getD i 0 + (if bumped.contains i then 1 else 0)).sum = total
  rw [range_map_getD_add, hget, filter_contains_nodup n bumped hbumped_nd hbumped_lt, htake]
  omega

/-- **Each entry of `divide` is at least its floor `least[i]`.** -/
theorem divide_ge_least (parts : List Nat) (byDiv total : Nat) (least : List Nat) (i : Nat)
    (hi : i < parts.length) :
    least.getD i 0 ≤ (divide parts byDiv total least).getD i 0 := by
  unfold divide
  dsimp only
  have h1 : (((List.range parts.length).map fun j =>
      ((List.range parts.length).map fun k =>
        let p := parts.getD k 0; let q := p / byDiv; let l := least.getD k 0
        if l > q then l else q).getD j 0 +
      (if ((((List.range parts.length).filter fun k =>
        let p := parts.getD k 0; let q := p / byDiv; let l := least.getD k 0
        !(l > q) && (p % byDiv > 0)).mergeSort fun a b =>
          let ra := parts.getD a 0 % byDiv; let rb := parts.getD b 0 % byDiv
          if ra = rb then decide (a ≤ b) else decide (rb < ra)).take
        (total - ((List.range parts.length).map fun k =>
          let p := parts.getD k 0; let q := p / byDiv; let l := least.getD k 0
          if l > q then l else q).sum)).contains j then 1 else 0)).getD i 0) =
      ((List.range parts.length).map fun k =>
        let p := parts.getD k 0; let q := p / byDiv; let l := least.getD k 0
        if l > q then l else q).getD i 0 +
      (if ((((List.range parts.length).filter fun k =>
        let p := parts.getD k 0; let q := p / byDiv; let l := least.getD k 0
        !(l > q) && (p % byDiv > 0)).mergeSort fun a b =>
          let ra := parts.getD a 0 % byDiv; let rb := parts.getD b 0 % byDiv
          if ra = rb then decide (a ≤ b) else decide (rb < ra)).take
        (total - ((List.range parts.length).map fun k =>
          let p := parts.getD k 0; let q := p / byDiv; let l := least.getD k 0
          if l > q then l else q).sum)).contains i then 1 else 0) := by
    rw [List.getD_eq_getElem?_getD, List.getElem?_map, List.getElem?_range hi]
    rfl
  have h2 : ((List.range parts.length).map fun k =>
      let p := parts.getD k 0; let q := p / byDiv; let l := least.getD k 0
      if l > q then l else q).getD i 0 =
      (if least.getD i 0 > parts.getD i 0 / byDiv then least.getD i 0 else parts.getD i 0 / byDiv) := by
    rw [List.getD_eq_getElem?_getD, List.getElem?_map, List.getElem?_range hi]
    rfl
  rw [h1, h2]
  split <;> omega

/-- **A zero part with no floor receives zero points in `divide`.** (Used to prove a perfect factor
loses 0 points and keeps all of its `of` points.) -/
theorem divide_zero_part (parts : List Nat) (byDiv total : Nat) (i : Nat)
    (hi : i < parts.length) (hzero : parts.getD i 0 = 0) :
    (divide parts byDiv total []).getD i 0 = 0 := by
  unfold divide
  dsimp only
  let base : List Nat := (List.range parts.length).map fun k =>
    let p := parts.getD k 0; let q := p / byDiv; let l := ([] : List Nat).getD k 0
    if l > q then l else q
  let elig : List Nat := (List.range parts.length).filter fun k =>
    let p := parts.getD k 0; let q := p / byDiv; let l := ([] : List Nat).getD k 0
    !(l > q) && (p % byDiv > 0)
  let cmp : Nat → Nat → Bool := fun a b =>
    let ra := parts.getD a 0 % byDiv; let rb := parts.getD b 0 % byDiv
    if ra = rb then decide (a ≤ b) else decide (rb < ra)
  let bumped := (elig.mergeSort cmp).take (total - base.sum)
  have h1 : ((List.range parts.length).map fun j => base.getD j 0 + (if bumped.contains j then 1 else 0)).getD i 0 =
      base.getD i 0 + (if bumped.contains i then 1 else 0) := by
    rw [List.getD_eq_getElem?_getD, List.getElem?_map, List.getElem?_range hi]
    rfl
  have hbase : base.getD i 0 = 0 := by
    rw [List.getD_eq_getElem?_getD, List.getElem?_map, List.getElem?_range hi]
    simp only [Option.map_some, Option.getD_some, hzero, Nat.zero_div, List.getD_nil,
      Nat.lt_irrefl, ↓reduceIte]
  have hnotmem : i ∉ elig := by
    intro hm
    have hf := (List.mem_filter.mp hm).2
    simp only [hzero, Nat.zero_mod, Nat.lt_irrefl, decide_false, Bool.and_false, Bool.false_eq_true] at hf
  have hnotbump : i ∉ bumped := by
    intro hmem
    have ha := List.mem_of_mem_take hmem
    have hb := (List.mergeSort_perm elig cmp).mem_iff.mp ha
    exact hnotmem hb
  have hcont : bumped.contains i = false := by
    simp [List.contains_eq_mem, hnotbump]
  change ((List.range parts.length).map fun j => base.getD j 0 + (if bumped.contains j then 1 else 0)).getD i 0 = 0
  rw [h1, hbase, hcont]
  rfl

/-- Helper: sum of `of - lost` equals `sum of - sum lost` whenever `lost[i] ≤ of[i]` for all `i`. -/
private theorem sum_sub_eq (n : Nat) (ofList lost : List Nat)
    (hle : ∀ i < n, lost.getD i 0 ≤ ofList.getD i 0) :
    ((List.range n).map fun i => ofList.getD i 0 - lost.getD i 0).sum +
      ((List.range n).map fun i => lost.getD i 0).sum =
      ((List.range n).map fun i => ofList.getD i 0).sum := by
  induction n with
  | zero => simp
  | succ k ih =>
    rw [List.range_succ, List.map_append, List.sum_append, List.map_append, List.sum_append,
        List.map_append, List.sum_append]
    have hlast := hle k (by omega)
    have hprev := ih fun i hi => hle i (by omega)
    simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Nat.add_zero]
    omega

/-- Helper: sum of `losses / whole` and count of positive remainders bracket `100 - avg`. -/
private theorem losses_divide_bounds (items : List (Nat × Nat))
    (hpos : 0 < (items.map Prod.fst).sum) (hle100 : ∀ p ∈ items, p.2 ≤ 100) :
    let whole := (items.map Prod.fst).sum
    let losses := items.map fun p => p.1 * (100 - p.2)
    let avg := weightedAverage items
    let qs := (List.range losses.length).map fun i => losses.getD i 0 / whole
    let posRem := ((List.range losses.length).filter fun i => losses.getD i 0 % whole > 0).length
    qs.sum ≤ 100 - avg ∧ 100 - avg - qs.sum ≤ posRem := by
  intro whole losses avg qs posRem
  have hsum_rel : losses.sum + (items.map fun p => p.1 * p.2).sum = whole * 100 := by
    have haux : ∀ (xs : List (Nat × Nat)), (∀ p ∈ xs, p.2 ≤ 100) →
        (xs.map fun p => p.1 * (100 - p.2)).sum + (xs.map fun p => p.1 * p.2).sum =
          (xs.map Prod.fst).sum * 100 := by
      intro xs hxs
      induction xs with
      | nil => simp
      | cons p rest ih =>
        have hp := hxs p (by simp)
        have hr := ih fun q hq => hxs q (by simp [hq])
        simp only [List.map_cons, List.sum_cons, Nat.add_mul]
        have hmul : p.1 * (100 - p.2) + p.1 * p.2 = p.1 * 100 := by
          rw [← Nat.mul_add, Nat.sub_add_cancel hp]
        omega
    exact haux items hle100
  have havg_le : avg ≤ 100 := weightedAverage_le_100 items hle100
  have hrb := roundNat_bounds (items.map fun p => p.1 * p.2).sum whole hpos
  have havg_eq : avg = roundNat (items.map fun p => p.1 * p.2).sum whole := by
    unfold avg weightedAverage
    have hne : whole ≠ 0 := by omega
    simp [whole, hne]
  rw [← havg_eq] at hrb
  have hmap_fn : ∀ (xs : List Nat) (f : Nat → Nat),
      (List.range xs.length).map (fun i => f (xs.getD i 0)) = xs.map f := by
    intro xs f
    have hcomp : (fun i => f (xs.getD i 0)) = f ∘ (fun i => xs.getD i 0) := rfl
    rw [hcomp, ← List.map_map, range_map_getD_eq]
  have hdivmod : ∀ (xs : List Nat),
      ((List.range xs.length).map fun i => xs.getD i 0 / whole).sum * whole +
      ((List.range xs.length).map fun i => xs.getD i 0 % whole).sum = xs.sum := by
    intro xs
    have haux : ∀ (ys : List Nat), (ys.map (· / whole)).sum * whole + (ys.map (· % whole)).sum = ys.sum := by
      intro ys
      induction ys with
      | nil => simp
      | cons y r ih =>
        simp only [List.map_cons, List.sum_cons, Nat.add_mul]
        have hdm := Nat.div_add_mod y whole
        rw [Nat.mul_comm] at hdm
        omega
    rw [hmap_fn xs (· / whole), hmap_fn xs (· % whole)]
    exact haux xs
  have hrem_bound : ∀ (xs : List Nat),
      ((List.range xs.length).map fun i => xs.getD i 0 % whole).sum ≤
        ((List.range xs.length).filter fun i => xs.getD i 0 % whole > 0).length * (whole - 1) := by
    intro xs
    have haux : ∀ (ys : List Nat),
        (ys.map (· % whole)).sum ≤ (ys.filter (fun y => decide (y % whole > 0))).length * (whole - 1) := by
      intro ys
      induction ys with
      | nil => simp
      | cons y r ih =>
        simp only [List.map_cons, List.sum_cons, List.filter_cons]
        have hlt : y % whole < whole := Nat.mod_lt y hpos
        by_cases hm : y % whole > 0
        · simp only [decide_eq_true hm, ↓reduceIte, List.length_cons, Nat.succ_mul]
          omega
        · simp only [decide_eq_false hm, Bool.false_eq_true, ↓reduceIte]
          omega
    rw [hmap_fn xs (· % whole)]
    have h2 : ∀ (ys : List Nat) (p : Nat → Bool),
        ((List.range ys.length).filter fun i => p (ys.getD i 0)).length = (ys.filter p).length := by
      intro ys p
      have hmap : ((List.range ys.length).filter fun i => p (ys.getD i 0)).map (fun i => ys.getD i 0) =
          ys.filter p := by
        have hcomp : (fun i => p (ys.getD i 0)) = p ∘ (fun i => ys.getD i 0) := rfl
        rw [hcomp, ← List.filter_map, range_map_getD_eq]
      rw [← hmap, List.length_map]
    rw [h2 xs (fun y => decide (y % whole > 0))]
    exact haux xs
  have hdm : qs.sum * whole + ((List.range losses.length).map fun i => losses.getD i 0 % whole).sum = losses.sum :=
    hdivmod losses
  have hrbnd : ((List.range losses.length).map fun i => losses.getD i 0 % whole).sum ≤ posRem * (whole - 1) :=
    hrem_bound losses
  have h100 : (100 - avg) * whole + avg * whole = whole * 100 := by
    rw [← Nat.add_mul, Nat.sub_add_cancel havg_le, Nat.mul_comm]
  have hmul_comm : 2 * whole * avg = 2 * (avg * whole) := by ac_rfl
  rw [hmul_comm] at hrb
  have hlo_ineq : 2 * (qs.sum * whole) ≤ 2 * ((100 - avg) * whole) + whole := by omega
  have hlo : qs.sum ≤ 100 - avg := by
    apply Nat.le_of_not_lt
    intro hgt
    have hge : 100 - avg + 1 ≤ qs.sum := by omega
    have hmul := Nat.mul_le_mul_right whole hge
    rw [Nat.add_mul, Nat.one_mul] at hmul
    omega
  have hhi : 100 - avg - qs.sum ≤ posRem := by
    apply Nat.le_of_not_lt
    intro hgt
    have hsum_ge : qs.sum + posRem + 1 ≤ 100 - avg := by omega
    have hmul := Nat.mul_le_mul_right whole hsum_ge
    rw [Nat.add_mul, Nat.add_mul, Nat.one_mul] at hmul
    have hrbnd' : ((List.range losses.length).map fun i => losses.getD i 0 % whole).sum ≤
        posRem * whole := by
      have : posRem * (whole - 1) ≤ posRem * whole := Nat.mul_le_mul_left posRem (by omega)
      omega
    omega
  exact ⟨hlo, hhi⟩

/-- **Points conservation whenever `of`'s floor sum fits in 100.**
For any scored result `r` with positive total weight and factor scores in `[0, 100]`,
if `divide weights whole 100 lost` has base sum `≤ 100`, then:
1. `of` sums to exact `100`;
2. `points` minus `deducted` equals `r.score`;
3. every factor has `0 ≤ pts ≤ ofPts`;
4. every perfect factor (`score = 100`) keeps all of its own points (`pts = ofPts`). -/
theorem pointsOf_ties_out (r : HSResult)
    (hscored : r.band ≠ .noData)
    (hpos : 0 < (r.items.map Prod.fst).sum)
    (hle100 : ∀ p ∈ r.items, p.2 ≤ 100)
    (hscore_le : r.score ≤ weightedAverage r.items)
    (hfloor_le :
      let whole := (r.items.map Prod.fst).sum
      let weights := r.items.map fun p => p.1 * 100
      let losses := r.items.map fun p => p.1 * (100 - p.2)
      let avg := weightedAverage r.items
      let lost := divide losses whole (100 - avg) []
      ((List.range weights.length).map fun i =>
        let p := weights.getD i 0; let q := p / whole; let l := lost.getD i 0
        if l > q then l else q).sum ≤ 100) :
    let (shares, deducted) := pointsOf r
    (shares.map PointShare.ofPts).sum = 100 ∧
    (shares.map PointShare.pts).sum - deducted = r.score ∧
    (∀ sh ∈ shares, sh.pts ≤ sh.ofPts) ∧
    (∀ i, i < r.items.length → (r.items.getD i (0, 0)).2 = 100 →
      (shares.getD i ⟨0, 0⟩).pts = (shares.getD i ⟨0, 0⟩).ofPts) := by
  let whole := (r.items.map Prod.fst).sum
  let weights := r.items.map fun p => p.1 * 100
  let losses := r.items.map fun p => p.1 * (100 - p.2)
  let avg := weightedAverage r.items
  let lost := divide losses whole (100 - avg) []
  let ofList := divide weights whole 100 lost
  have hlb := losses_divide_bounds r.items hpos hle100
  have hlost_sum : lost.sum = 100 - avg := by
    apply divide_sum losses whole (100 - avg) []
    · simp only [List.getD_nil, Nat.not_lt_zero, ↓reduceIte]
      exact hlb.1
    · simp only [List.getD_nil, Nat.not_lt_zero, ↓reduceIte, decide_false, Bool.not_false, Bool.true_and]
      exact hlb.2
  have hof_hi : 100 - ((List.range weights.length).map fun i =>
      let p := weights.getD i 0; let q := p / whole; let l := lost.getD i 0
      if l > q then l else q).sum ≤
      ((List.range weights.length).filter fun i =>
      let p := weights.getD i 0; let q := p / whole; let l := lost.getD i 0
      !(l > q) && (p % whole > 0)).length := by
    have hsum_w : weights.sum = whole * 100 := by
      have haux : ∀ (xs : List (Nat × Nat)), (xs.map fun p => p.1 * 100).sum = (xs.map Prod.fst).sum * 100 := by
        intro xs
        induction xs with
        | nil => simp
        | cons p rest ih => simp only [List.map_cons, List.sum_cons, Nat.add_mul, ih]
      exact haux r.items
    have hceil : ∀ (k : Nat),
        ((List.range k).map fun i =>
          let p := weights.getD i 0; let q := p / whole; let l := lost.getD i 0
          if l > q then l else q).sum * whole +
        ((List.range k).filter fun i =>
          let p := weights.getD i 0; let q := p / whole; let l := lost.getD i 0
          !(l > q) && (p % whole > 0)).length * whole ≥
        ((List.range k).map fun i => weights.getD i 0).sum := by
      intro k
      induction k with
      | zero => simp
      | succ j ih =>
        rw [List.range_succ, List.map_append, List.sum_append, List.filter_append, List.length_append,
            List.map_append, List.sum_append, Nat.add_mul, Nat.add_mul]
        dsimp only at ih ⊢
        simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Nat.add_zero,
          List.filter_cons, List.filter_nil]
        have hdm := Nat.div_add_mod (weights.getD j 0) whole
        rw [Nat.mul_comm] at hdm
        have hlt : weights.getD j 0 % whole < whole := Nat.mod_lt (weights.getD j 0) hpos
        by_cases hgt : lost.getD j 0 > weights.getD j 0 / whole
        · simp only [hgt, ↓reduceIte, decide_true, Bool.not_true, Bool.false_and, Bool.false_eq_true,
            List.length_nil, Nat.zero_mul]
          have hge : (weights.getD j 0 / whole + 1) * whole ≤ lost.getD j 0 * whole :=
            Nat.mul_le_mul_right whole (by omega)
          rw [Nat.add_mul, Nat.one_mul] at hge
          omega
        · by_cases hrm : weights.getD j 0 % whole > 0
          · simp only [hgt, ↓reduceIte, decide_false, Bool.not_false, Bool.true_and, decide_eq_true hrm,
              List.length_singleton, Nat.one_mul]
            omega
          · simp only [hgt, ↓reduceIte, decide_false, Bool.not_false, Bool.true_and, decide_eq_false hrm,
              Bool.false_eq_true, List.length_nil, Nat.zero_mul]
            omega
    have hc := hceil weights.length
    rw [range_map_getD_eq, hsum_w] at hc
    rw [← Nat.add_mul] at hc
    have hge100 : 100 ≤ ((List.range weights.length).map fun i =>
        let p := weights.getD i 0; let q := p / whole; let l := lost.getD i 0
        if l > q then l else q).sum +
      ((List.range weights.length).filter fun i =>
        let p := weights.getD i 0; let q := p / whole; let l := lost.getD i 0
        !(l > q) && (p % whole > 0)).length := by
      rw [Nat.mul_comm] at hc
      exact Nat.le_of_mul_le_mul_left hc hpos
    omega
  have hof_sum : ofList.sum = 100 := divide_sum weights whole 100 lost hfloor_le hof_hi
  have hlen_w : weights.length = r.items.length := by simp [weights]
  have hlen_l : losses.length = r.items.length := by simp [losses]
  have hlen_lost : lost.length = r.items.length := by simp [lost, divide, hlen_l]
  have hlen_of : ofList.length = r.items.length := by simp [ofList, divide, hlen_w]
  have hof_ge : ∀ i < r.items.length, lost.getD i 0 ≤ ofList.getD i 0 := fun i hi =>
    divide_ge_least weights whole 100 lost i (by omega)
  have havg_le : avg ≤ 100 := weightedAverage_le_100 r.items hle100
  unfold pointsOf
  rw [ite_eq_right hscored]
  dsimp only
  refine ⟨?_, ?_, ?_, ?_⟩
  · have hmap : ((List.range r.items.length).map fun i => (PointShare.mk (ofList.getD i 0) (ofList.getD i 0 - lost.getD i 0)).ofPts) =
        (List.range ofList.length).map (fun i => ofList.getD i 0) := by
      rw [hlen_of]
    rw [List.map_map]
    change ((List.range r.items.length).map fun i => (PointShare.mk (ofList.getD i 0) (ofList.getD i 0 - lost.getD i 0)).ofPts).sum = 100
    rw [hmap, range_map_getD_eq]
    exact hof_sum
  · rw [List.map_map]
    have hsub := sum_sub_eq r.items.length ofList lost hof_ge
    have h1 : ((List.range r.items.length).map fun i => lost.getD i 0).sum = lost.sum := by
      rw [← hlen_lost, range_map_getD_eq]
    have h2 : ((List.range r.items.length).map fun i => ofList.getD i 0).sum = ofList.sum := by
      rw [← hlen_of, range_map_getD_eq]
    rw [h1, h2, hlost_sum, hof_sum] at hsub
    change ((List.range r.items.length).map fun i => ofList.getD i 0 - lost.getD i 0).sum - (avg - r.score) = r.score
    omega
  · intro sh hsh
    simp only [List.mem_map, List.mem_range] at hsh
    obtain ⟨i, _, rfl⟩ := hsh
    simp only
    exact Nat.sub_le _ _
  · intro i hi hperf
    rw [List.getD_eq_getElem?_getD, List.getElem?_map, List.getElem?_range hi]
    simp only [Option.map_some, Option.getD_some]
    have hzero : losses.getD i 0 = 0 := by
      rw [List.getD_eq_getElem?_getD, List.getElem?_map]
      have hget : r.items[i]? = some (r.items.getD i (0, 0)) := by
        rw [List.getD_eq_getElem?_getD, List.getElem?_eq_getElem hi]; rfl
      rw [hget]
      simp only [Option.map_some, Option.getD_some, hperf, Nat.sub_self, Nat.mul_zero]
    have hl0 : lost.getD i 0 = 0 := divide_zero_part losses whole (100 - avg) i (by omega) hzero
    rw [hl0, Nat.sub_zero]

/-- **Sufficient weight-subset check for `hfloor_le`.**
Given a list of factor weights `ws` with `whole = ws.sum > 0` and remainders `u[i] = (100 * ws[i]) % whole`,
`t = (u.sum) / whole = 100 - sum(100 * ws[i] / whole)`.
If for every nonempty sublist `sub` of `u` with `sub.length > t`, we have
`2 * (sub.sum + (ws.length - sub.length) * min(sub)) + whole ≤ 2 * sub.length * whole`,
then for ALL scores `0 ≤ s[i] ≤ 100`, the `lost` floor in `divide weights whole 100 lost` never
exceeds 100 (`B.length ≤ t`). -/
def sublists {α : Type} : List α → List (List α)
  | [] => [[]]
  | x :: rest =>
    let r := sublists rest
    r ++ r.map (x :: ·)

def listMin : List Nat → Nat
  | [] => 0
  | [x] => x
  | x :: rest => min x (listMin rest)

def weightSubsetSafe (ws : List Nat) : Bool :=
  let whole := ws.sum
  if whole = 0 then true
  else
    let us := ws.map fun w => (w * 100) % whole
    let t := us.sum / whole
    (sublists us).all fun sub =>
      if sub.length ≤ t then true
      else decide (2 * (sub.sum + (ws.length - sub.length) * listMin sub) + whole ≤ 2 * sub.length * whole)

/-- **Every applicable subset of CashFlux's six factor weights `[25, 25, 20, 10, 10, 10]` passes the
exact `weightSubsetSafe` inequality.** Checked by the Lean kernel across all 64 subsets. -/
theorem canonical_subsets_safe :
    (sublists [25, 25, 20, 10, 10, 10]).all weightSubsetSafe = true := by
  decide

private theorem sublist_mem_sublists {α : Type} {a b : List α} (h : a.Sublist b) : a ∈ sublists b := by
  induction h with
  | slnil => simp [sublists]
  | cons x _ ih => simp [sublists, ih]
  | cons_cons x _ ih =>
    simp only [sublists, List.mem_append, List.mem_map]
    exact Or.inr ⟨_, ih, rfl⟩

private theorem listMin_le_of_mem {xs : List Nat} {x : Nat} (hx : x ∈ xs) : listMin xs ≤ x := by
  induction xs with
  | nil => simp at hx
  | cons a rest ih =>
    cases rest with
    | nil =>
      simp only [List.mem_singleton] at hx
      subst hx
      simp [listMin]
    | cons b tail =>
      simp only [List.mem_cons] at hx
      simp only [listMin]
      rcases hx with rfl | hmem
      · exact Nat.min_le_left _ _
      · exact Nat.le_trans (Nat.min_le_right _ _) (ih (List.mem_cons.mpr hmem))

private theorem listMin_mem {xs : List Nat} (hne : xs ≠ []) : listMin xs ∈ xs := by
  induction xs with
  | nil => exact absurd rfl hne
  | cons a rest ih =>
    cases rest with
    | nil => simp [listMin]
    | cons b tail =>
      simp only [listMin]
      by_cases h : a ≤ listMin (b :: tail)
      · rw [Nat.min_eq_left h]; simp
      · rw [Nat.min_eq_right (by omega)]
        exact List.mem_cons_of_mem a (ih (by simp))

private theorem listMin_map_le {α : Type} (f g : α → Nat) (xs : List α)
    (hle : ∀ x ∈ xs, f x ≤ g x) : listMin (xs.map f) ≤ listMin (xs.map g) := by
  induction xs with
  | nil => simp [listMin]
  | cons a rest ih =>
    cases rest with
    | nil => simpa [listMin] using hle a (by simp)
    | cons b tail =>
      have ha := hle a (by simp)
      have hr := ih fun x hx => hle x (by simp [hx])
      simp only [List.map_cons, listMin] at hr ⊢
      omega

private theorem pairwise_take_lt {α : Type} {R : α → α → Prop} {xs : List α}
    (hp : xs.Pairwise R) (k : Nat) {x y : α}
    (hx : x ∈ xs.take k) (hy : y ∈ xs) (hnot : y ∉ xs.take k) : R x y := by
  induction xs generalizing k with
  | nil => simp at hx
  | cons a rest ih =>
    cases k with
    | zero => simp at hx
    | succ m =>
      simp only [List.take_succ_cons, List.mem_cons] at hx hnot
      simp only [List.mem_cons] at hy
      rw [List.pairwise_cons] at hp
      rcases hx with rfl | hx'
      · rcases hy with rfl | hy'
        · exact absurd (Or.inl rfl) hnot
        · exact hp.1 y hy'
      · rcases hy with rfl | hy'
        · exact absurd (Or.inl rfl) hnot
        · exact ih hp.2 m hx' hy' (fun hm => hnot (Or.inr hm))

/-- **Any weight list passing `weightSubsetSafe` satisfies `hfloor_le` for ALL scores in `[0, 100]`.** -/
theorem weightSubsetSafe_floor_le (items : List (Nat × Nat))
    (hpos : 0 < (items.map Prod.fst).sum)
    (hle100 : ∀ p ∈ items, p.2 ≤ 100)
    (hsafe : weightSubsetSafe (items.map Prod.fst) = true) :
    let whole := (items.map Prod.fst).sum
    let weights := items.map fun p => p.1 * 100
    let losses := items.map fun p => p.1 * (100 - p.2)
    let avg := weightedAverage items
    let lost := divide losses whole (100 - avg) []
    ((List.range weights.length).map fun i =>
      let p := weights.getD i 0; let q := p / whole; let l := lost.getD i 0
      if l > q then l else q).sum ≤ 100 := by
  let ws := items.map Prod.fst
  let whole := ws.sum
  let weights := items.map fun p => p.1 * 100
  let losses := items.map fun p => p.1 * (100 - p.2)
  let avg := weightedAverage items
  let n := items.length
  let lost := divide losses whole (100 - avg) []
  let elig : List Nat := (List.range n).filter fun i =>
    let p := losses.getD i 0; let q := p / whole; let l := ([] : List Nat).getD i 0
    !(l > q) && (p % whole > 0)
  let cmp : Nat → Nat → Bool := fun a b =>
    let ra := losses.getD a 0 % whole; let rb := losses.getD b 0 % whole
    if ra = rb then decide (a ≤ b) else decide (rb < ra)
  let sorted := elig.mergeSort cmp
  let qs : List Nat := (List.range n).map fun i => losses.getD i 0 / whole
  let rem := (100 - avg) - qs.sum
  let bumped := sorted.take rem
  have hlen_w : weights.length = n := by simp [weights, n]
  have hlen_l : losses.length = n := by simp [losses, n]
  have hlen_ws : ws.length = n := by simp [ws, n]
  have hlb := losses_divide_bounds items hpos hle100
  have hrem_le : rem ≤ elig.length := by
    have h2 := hlb.2
    simpa only [losses, whole, ws, avg, qs, elig, n, hlen_l, List.getD_nil, Nat.not_lt_zero,
      decide_false, Bool.not_false, Bool.true_and] using h2
  have hperm : sorted.Perm elig := List.mergeSort_perm elig cmp
  have hbumped_len : bumped.length = rem := by
    rw [List.length_take, hperm.length_eq]
    exact Nat.min_eq_left hrem_le
  -- Explicit formula for `lost.getD i 0`
  have hlost_eq : ∀ i < n, lost.getD i 0 = losses.getD i 0 / whole + (if bumped.contains i then 1 else 0) := by
    intro i hi
    unfold lost divide
    simp only [hlen_l, List.getD_nil, Nat.not_lt_zero, ↓reduceIte]
    rw [List.getD_eq_getElem?_getD, List.getElem?_map, List.getElem?_range hi]
    simp only [Option.map_some, Option.getD_some]
    rw [List.getD_eq_getElem?_getD, List.getElem?_map, List.getElem?_range hi]
    rfl
  -- For every i < n, losses[i] ≤ weights[i]
  have hlw : ∀ i < n, losses.getD i 0 ≤ weights.getD i 0 := by
    intro i hi
    rw [List.getD_eq_getElem?_getD, List.getElem?_map, List.getElem?_eq_getElem hi]
    rw [List.getD_eq_getElem?_getD, List.getElem?_map, List.getElem?_eq_getElem hi]
    simp only [Option.map_some, Option.getD_some]
    exact Nat.mul_le_mul_left _ (Nat.sub_le _ _)
  -- Partition indices where lost[i] > weights[i]/whole
  let B : List Nat := (List.range n).filter fun i => decide (lost.getD i 0 > weights.getD i 0 / whole)
  -- Characterize membership in B
  have hB_props : ∀ i ∈ B, i < n ∧ lost.getD i 0 = weights.getD i 0 / whole + 1 ∧
      i ∈ bumped ∧ losses.getD i 0 % whole ≤ weights.getD i 0 % whole := by
    intro i hi
    have hf := List.mem_filter.mp hi
    have hilt : i < n := List.mem_range.mp hf.1
    have hgt : lost.getD i 0 > weights.getD i 0 / whole := by simpa using hf.2
    have hle := hlost_eq i hilt
    have hqle : losses.getD i 0 / whole ≤ weights.getD i 0 / whole :=
      Nat.div_le_div_right (hlw i hilt)
    have hcont : bumped.contains i = true := by
      cases hc : bumped.contains i
      · rw [hc] at hle
        simp only [Bool.false_eq_true, ↓reduceIte, Nat.add_zero] at hle
        omega
      · rfl
    have hqeq : losses.getD i 0 / whole = weights.getD i 0 / whole := by
      rw [hcont] at hle
      simp only [↓reduceIte] at hle
      omega
    have hdm1 := Nat.div_add_mod (losses.getD i 0) whole
    have hdm2 := Nat.div_add_mod (weights.getD i 0) whole
    have hlw_i := hlw i hilt
    refine ⟨hilt, by rw [hcont] at hle; simp only [↓reduceIte] at hle; omega,
      List.contains_iff_mem.mp hcont, ?_⟩
    rw [hqeq] at hdm1
    omega
  -- Sum of floor equals sum(weights[i]/whole) + B.length
  have hfloor_eq : ((List.range n).map fun i =>
      if lost.getD i 0 > weights.getD i 0 / whole then lost.getD i 0 else weights.getD i 0 / whole).sum =
      ((List.range n).map fun i => weights.getD i 0 / whole).sum + B.length := by
    have hstep : ∀ k ≤ n, ((List.range k).map fun i =>
        if lost.getD i 0 > weights.getD i 0 / whole then lost.getD i 0 else weights.getD i 0 / whole).sum =
        ((List.range k).map fun i => weights.getD i 0 / whole).sum +
        ((List.range k).filter fun i => decide (lost.getD i 0 > weights.getD i 0 / whole)).length := by
      intro k hk
      induction k with
      | zero => simp
      | succ j ih =>
        rw [List.range_succ, List.map_append, List.sum_append, List.map_append, List.sum_append,
            List.filter_append, List.length_append, ih (by omega)]
        simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Nat.add_zero,
          List.filter_cons, List.filter_nil]
        by_cases hgt : lost.getD j 0 > weights.getD j 0 / whole
        · have hjB : j ∈ B := List.mem_filter.mpr ⟨List.mem_range.mpr (by omega), by simpa using hgt⟩
          have heq := (hB_props j hjB).2.1
          simp only [hgt, decide_true, ↓reduceIte, List.length_singleton]
          omega
        · simp only [hgt, decide_false, Bool.false_eq_true, ↓reduceIte, List.length_nil]
          omega
    exact hstep n (Nat.le_refl n)
  -- Relate sum(weights[i]/whole) and t = us.sum / whole
  let us := ws.map fun w => (w * 100) % whole
  let t := us.sum / whole
  have hus_eq : ∀ i < n, weights.getD i 0 % whole = us.getD i 0 := by
    intro i hi
    simp only [weights, us, ws, List.map_map, Function.comp_def]
    rw [List.getD_eq_getElem?_getD, List.getElem?_map, List.getElem?_eq_getElem hi]
    rw [List.getD_eq_getElem?_getD, List.getElem?_map, List.getElem?_eq_getElem hi]
    rfl
  have hsum_pq : ((List.range n).map fun i => weights.getD i 0 / whole).sum + t = 100 := by
    have hdivmod : ((List.range n).map fun i => weights.getD i 0 / whole).sum * whole + us.sum = whole * 100 := by
      have haux : ∀ (xs : List (Nat × Nat)),
          (xs.map fun p => (p.1 * 100) / whole).sum * whole +
          (xs.map fun p => (p.1 * 100) % whole).sum = (xs.map Prod.fst).sum * 100 := by
        intro xs
        induction xs with
        | nil => simp
        | cons p r ih =>
          simp only [List.map_cons, List.sum_cons, Nat.add_mul]
          have hdm := Nat.div_add_mod (p.1 * 100) whole
          rw [Nat.mul_comm] at hdm
          omega
      have hqmap : (List.range n).map (fun i => weights.getD i 0 / whole) =
          items.map (fun p => (p.1 * 100) / whole) := by
        have hcomp : (fun i => weights.getD i 0 / whole) = (· / whole) ∘ (fun i => weights.getD i 0) := rfl
        rw [← hlen_w, hcomp, ← List.map_map, range_map_getD_eq]
        simp [weights, List.map_map, Function.comp_def]
      have humap : us = items.map (fun p => (p.1 * 100) % whole) := by
        simp [us, ws, List.map_map, Function.comp_def]
      rw [hqmap, humap]
      exact haux items
    have hmul : (((List.range n).map fun i => weights.getD i 0 / whole).sum + t) * whole = 100 * whole := by
      have hmod0 : us.sum % whole = 0 := by
        have h1 : (whole * 100) % whole = 0 := Nat.mul_mod_right whole 100
        have h2 : (((List.range n).map fun i => weights.getD i 0 / whole).sum * whole + us.sum) % whole =
            us.sum % whole := by
          rw [Nat.add_comm, Nat.add_mul_mod_self_right]
        rw [← hdivmod, h2] at h1
        exact h1
      have hdm := Nat.div_add_mod us.sum whole
      rw [hmod0, Nat.add_zero] at hdm
      rw [Nat.add_mul]
      change ((List.range n).map fun i => weights.getD i 0 / whole).sum * whole + (us.sum / whole) * whole = 100 * whole
      rw [Nat.mul_comm (us.sum / whole) whole, hdm, Nat.mul_comm 100 whole]
      exact hdivmod
    exact Nat.eq_of_mul_eq_mul_right hpos hmul
  -- Suffices to show B.length ≤ t
  have hB_le_t : B.length ≤ t := by
    apply Nat.le_of_not_lt
    intro hgt
    -- sub = B.map (weights[i] % whole) is a sublist of us
    have hsub_us : (B.map fun i => weights.getD i 0 % whole).Sublist us := by
      have h1 : B.Sublist (List.range n) := List.filter_sublist
      have h2 : (B.map fun i => us.getD i 0).Sublist ((List.range n).map fun i => us.getD i 0) :=
        h1.map _
      have heq_map : B.map (fun i => weights.getD i 0 % whole) = B.map (fun i => us.getD i 0) := by
        apply List.map_congr_left
        intro i hi
        exact hus_eq i (hB_props i hi).1
      rw [heq_map]
      have hlen_us : n = us.length := by simp [us, ws, n]
      rw [hlen_us, range_map_getD_eq] at h2
      exact h2
    have hsub_mem : (B.map fun i => weights.getD i 0 % whole) ∈ sublists us :=
      sublist_mem_sublists hsub_us
    -- Extract the safe inequality for sub from hsafe
    have hsafe_ineq : 2 * ((B.map fun i => weights.getD i 0 % whole).sum +
        (n - B.length) * listMin (B.map fun i => weights.getD i 0 % whole)) + whole ≤
        2 * B.length * whole := by
      unfold weightSubsetSafe at hsafe
      have hne : whole ≠ 0 := by
        change (items.map Prod.fst).sum ≠ 0
        omega
      change (if whole = 0 then true else (sublists us).all fun sub =>
        if sub.length ≤ t then true
        else decide (2 * (sub.sum + (ws.length - sub.length) * listMin sub) + whole ≤ 2 * sub.length * whole)) = true at hsafe
      rw [ite_eq_right hne, List.all_eq_true] at hsafe
      have hsp := hsafe _ hsub_mem
      have hnotle : ¬((B.map fun i => weights.getD i 0 % whole).length ≤ t) := by
        rw [List.length_map]; omega
      rw [ite_eq_right hnotle, decide_eq_true_eq] at hsp
      simp only [List.length_map, hlen_ws] at hsp
      exact hsp
    -- Minimum loss remainder over B
    have hB_ne : B ≠ [] := by intro he; simp [he] at hgt
    let B_rem := B.map fun i => losses.getD i 0 % whole
    let m := listMin B_rem
    have hm_le_sub : m ≤ listMin (B.map fun i => weights.getD i 0 % whole) :=
      listMin_map_le _ _ B (fun i hi => (hB_props i hi).2.2.2)
    have hm_mem : m ∈ B_rem := listMin_mem (by simp [B_rem, hB_ne])
    obtain ⟨i0, hi0_B, hi0_eq⟩ := List.mem_map.mp hm_mem
    have hi0_bumped : i0 ∈ bumped := (hB_props i0 hi0_B).2.2.1
    -- sorted is pairwise ordered by cmp
    have hcmp_trans : ∀ a b c, cmp a b = true → cmp b c = true → cmp a c = true := by
      intro a b c hab hbc
      unfold cmp at hab hbc ⊢
      dsimp only at hab hbc ⊢
      split at hab <;> split at hbc <;> split <;> simp only [decide_eq_true_eq] at hab hbc ⊢ <;> omega
    have hcmp_total : ∀ a b, (cmp a b || cmp b a) = true := by
      intro a b
      rw [Bool.or_eq_true]
      unfold cmp
      dsimp only
      split <;> split <;> simp only [decide_eq_true_eq] <;> omega
    have hpw : sorted.Pairwise (fun a b => cmp a b = true) :=
      List.pairwise_mergeSort hcmp_trans hcmp_total elig
    -- Every j < n with j ∉ bumped has losses[j] % whole ≤ m
    have hnot_bumped_le : ∀ j < n, j ∉ bumped → losses.getD j 0 % whole ≤ m := by
      intro j hj hnb
      by_cases hz : losses.getD j 0 % whole = 0
      · omega
      · have hj_elig : j ∈ elig := by
          simp only [elig, List.mem_filter, List.mem_range, List.getD_nil, Nat.not_lt_zero,
            decide_false, Bool.not_false, Bool.true_and, decide_eq_true_eq]
          exact ⟨hj, by omega⟩
        have hj_sorted : j ∈ sorted := hperm.mem_iff.mpr hj_elig
        have hcmp_ij : cmp i0 j = true := pairwise_take_lt hpw rem hi0_bumped hj_sorted hnb
        unfold cmp at hcmp_ij
        by_cases heq : losses.getD i0 0 % whole = losses.getD j 0 % whole
        · omega
        · simp only [heq, ↓reduceIte, decide_eq_true_eq] at hcmp_ij
          omega
    -- Upper bound on sum of all remainders losses[k] % whole over k < n
    have hrem_sum_bound : ((List.range n).map fun k => losses.getD k 0 % whole).sum ≤
        (B.map fun i => weights.getD i 0 % whole).sum +
        (bumped.length - B.length) * (whole - 1) +
        (n - bumped.length) * m := by
      -- Prove by induction on k ≤ n tracking counts of B, bumped\B, and ¬bumped in [0, k)
      have hpart : ∀ k ≤ n,
          ((List.range k).map fun j => losses.getD j 0 % whole).sum ≤
          (((List.range k).filter fun j => decide (lost.getD j 0 > weights.getD j 0 / whole)).map
            fun j => weights.getD j 0 % whole).sum +
          (((List.range k).filter fun j => bumped.contains j && !decide (lost.getD j 0 > weights.getD j 0 / whole)).length) * (whole - 1) +
          (((List.range k).filter fun j => !bumped.contains j).length) * m := by
        intro k hk
        induction k with
        | zero => simp
        | succ j ih =>
          rw [List.range_succ, List.map_append, List.sum_append, List.filter_append, List.map_append,
              List.sum_append, List.filter_append, List.length_append, List.filter_append, List.length_append,
              Nat.add_mul, Nat.add_mul]
          have hprev := ih (by omega)
          simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Nat.add_zero,
            List.filter_cons, List.filter_nil]
          by_cases hgtB : lost.getD j 0 > weights.getD j 0 / whole
          · have hjB : j ∈ B := List.mem_filter.mpr ⟨List.mem_range.mpr (by omega), by simpa using hgtB⟩
            have hjp := hB_props j hjB
            have hbc : bumped.contains j = true := List.contains_iff_mem.mpr hjp.2.2.1
            simp only [hgtB, hbc, decide_true, Bool.not_true, Bool.and_false, Bool.false_eq_true,
              ↓reduceIte, List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Nat.add_zero,
              List.length_nil, Nat.zero_mul]
            omega
          · by_cases hbc : bumped.contains j = true
            · have hlt : losses.getD j 0 % whole < whole := Nat.mod_lt (losses.getD j 0) hpos
              simp only [hgtB, hbc, decide_false, Bool.not_false, Bool.and_true, Bool.not_true,
                Bool.false_eq_true, ↓reduceIte, List.map_nil, List.sum_nil, List.length_singleton,
                Nat.one_mul, List.length_nil, Nat.zero_mul]
              omega
            · have hnb : j ∉ bumped := by
                intro hm; exact hbc (List.contains_iff_mem.mpr hm)
              have hle_m := hnot_bumped_le j (by omega) hnb
              simp only [hgtB, hbc, decide_false, Bool.false_and, Bool.not_false, Bool.false_eq_true,
                ↓reduceIte, List.map_nil, List.sum_nil, List.length_nil, Nat.zero_mul,
                List.length_singleton, Nat.one_mul]
              omega
      have hp := hpart n (Nat.le_refl n)
      -- Count identities over [0, n)
      have hcnt : ∀ k ≤ n,
          ((List.range k).filter fun j => bumped.contains j && !decide (lost.getD j 0 > weights.getD j 0 / whole)).length +
          ((List.range k).filter fun j => decide (lost.getD j 0 > weights.getD j 0 / whole)).length =
          ((List.range k).filter fun j => bumped.contains j).length ∧
          ((List.range k).filter fun j => bumped.contains j).length +
          ((List.range k).filter fun j => !bumped.contains j).length = k := by
        intro k hk
        induction k with
        | zero => simp
        | succ j ih =>
          rw [List.range_succ, List.filter_append, List.filter_append, List.filter_append, List.filter_append,
              List.length_append, List.length_append, List.length_append, List.length_append]
          have hprev := ih (by omega)
          simp only [List.filter_cons, List.filter_nil]
          by_cases hgtB : lost.getD j 0 > weights.getD j 0 / whole
          · have hjB : j ∈ B := List.mem_filter.mpr ⟨List.mem_range.mpr (by omega), by simpa using hgtB⟩
            have hbc : bumped.contains j = true := List.contains_iff_mem.mpr (hB_props j hjB).2.2.1
            simp only [hgtB, hbc, decide_true, Bool.not_true, Bool.and_false, Bool.false_eq_true,
              ↓reduceIte, List.length_nil, List.length_singleton]
            omega
          · by_cases hbc : bumped.contains j = true
            · simp only [hgtB, hbc, decide_false, Bool.not_false, Bool.and_true, Bool.not_true,
                Bool.false_eq_true, ↓reduceIte, List.length_nil, List.length_singleton]
              omega
            · simp only [hgtB, hbc, decide_false, Bool.false_and, Bool.not_false, Bool.false_eq_true,
                ↓reduceIte, List.length_nil, List.length_singleton]
              omega
      have hc := hcnt n (Nat.le_refl n)
      have hbumped_nd : bumped.Nodup := (hperm.nodup_iff.mpr (List.nodup_range.filter _)).sublist (List.take_sublist _ _)
      have hbumped_lt : ∀ x ∈ bumped, x < n := fun x hx =>
        List.mem_range.mp (List.mem_filter.mp (hperm.mem_iff.mp (List.mem_of_mem_take hx))).1
      have hfb := filter_contains_nodup n bumped hbumped_nd hbumped_lt
      have heq1 : ((List.range n).filter fun j => bumped.contains j && !decide (lost.getD j 0 > weights.getD j 0 / whole)).length =
          bumped.length - B.length := by
        change _ = bumped.length - ((List.range n).filter fun j => decide (lost.getD j 0 > weights.getD j 0 / whole)).length
        omega
      have heq2 : ((List.range n).filter fun j => !bumped.contains j).length = n - bumped.length := by omega
      rw [heq1, heq2] at hp
      exact hp
    -- Now combine with roundNat_bounds: 2 * bumped.length * whole < 2 * sum(losses % whole) + whole
    have hrem_strict : 2 * (bumped.length * whole) <
        2 * ((List.range n).map fun k => losses.getD k 0 % whole).sum + whole := by
      have havg_le : avg ≤ 100 := weightedAverage_le_100 items hle100
      have hrb := roundNat_bounds (items.map fun p => p.1 * p.2).sum whole hpos
      have havg_eq : avg = roundNat (items.map fun p => p.1 * p.2).sum whole := by
        unfold avg weightedAverage
        have hne : whole ≠ 0 := by omega
        simp [whole, ws, hne]
      rw [← havg_eq] at hrb
      have hsum_rel : losses.sum + (items.map fun p => p.1 * p.2).sum = whole * 100 := by
        have haux : ∀ (xs : List (Nat × Nat)), (∀ p ∈ xs, p.2 ≤ 100) →
            (xs.map fun p => p.1 * (100 - p.2)).sum + (xs.map fun p => p.1 * p.2).sum =
              (xs.map Prod.fst).sum * 100 := by
          intro xs hxs
          induction xs with
          | nil => simp
          | cons p r ih =>
            have hp := hxs p (by simp)
            have hr := ih fun q hq => hxs q (by simp [hq])
            simp only [List.map_cons, List.sum_cons, Nat.add_mul]
            have hmul : p.1 * (100 - p.2) + p.1 * p.2 = p.1 * 100 := by
              rw [← Nat.mul_add, Nat.sub_add_cancel hp]
            omega
        exact haux items hle100
      have hdm : qs.sum * whole + ((List.range n).map fun k => losses.getD k 0 % whole).sum = losses.sum := by
        have haux : ∀ (ys : List Nat), (ys.map (· / whole)).sum * whole + (ys.map (· % whole)).sum = ys.sum := by
          intro ys
          induction ys with
          | nil => simp
          | cons y r ih =>
            simp only [List.map_cons, List.sum_cons, Nat.add_mul]
            have hdm := Nat.div_add_mod y whole
            rw [Nat.mul_comm] at hdm
            omega
        have h1 : qs = losses.map (· / whole) := by
          have hcomp : (fun i => losses.getD i 0 / whole) = (· / whole) ∘ (fun i => losses.getD i 0) := rfl
          change (List.range n).map (fun i => losses.getD i 0 / whole) = _
          rw [← hlen_l, hcomp, ← List.map_map, range_map_getD_eq]
        have h2 : (List.range n).map (fun k => losses.getD k 0 % whole) = losses.map (· % whole) := by
          have hcomp : (fun k => losses.getD k 0 % whole) = (· % whole) ∘ (fun k => losses.getD k 0) := rfl
          rw [← hlen_l, hcomp, ← List.map_map, range_map_getD_eq]
        rw [h1, h2]
        exact haux losses
      have h100 : (100 - avg) * whole + avg * whole = whole * 100 := by
        rw [← Nat.add_mul, Nat.sub_add_cancel havg_le, Nat.mul_comm]
      have hmul_comm : 2 * whole * avg = 2 * (avg * whole) := by ac_rfl
      rw [hmul_comm] at hrb
      have hqs_le : qs.sum ≤ 100 - avg := by
        have h1 := hlb.1
        simpa only [losses, whole, ws, avg, qs, n, hlen_l] using h1
      have hbl : bumped.length * whole + qs.sum * whole = (100 - avg) * whole := by
        rw [hbumped_len, ← Nat.add_mul, Nat.sub_add_cancel hqs_le]
      omega
    -- Finally derive the contradiction
    have hB_le_bumped : B.length ≤ bumped.length := by
      have hsub : ∀ x ∈ B, x ∈ bumped := fun x hx => (hB_props x hx).2.2.1
      have hnd : B.Nodup := List.nodup_range.filter _
      have hle := List.Sublist.length_le (List.filter_sublist (l := List.range n) (p := fun j => bumped.contains j))
      have hbl_eq := filter_contains_nodup n bumped
        ((hperm.nodup_iff.mpr (List.nodup_range.filter _)).sublist (List.take_sublist _ _))
        (fun x hx => List.mem_range.mp (List.mem_filter.mp (hperm.mem_iff.mp (List.mem_of_mem_take hx))).1)
      have hsub_len : ∀ k ≤ n,
          ((List.range k).filter fun j => decide (lost.getD j 0 > weights.getD j 0 / whole)).length ≤
          ((List.range k).filter fun j => bumped.contains j).length := by
        intro k hk
        induction k with
        | zero => simp
        | succ j ih =>
          rw [List.range_succ, List.filter_append, List.filter_append, List.length_append, List.length_append]
          have hprev := ih (by omega)
          simp only [List.filter_cons, List.filter_nil]
          by_cases hgtB : lost.getD j 0 > weights.getD j 0 / whole
          · have hjB : j ∈ B := List.mem_filter.mpr ⟨List.mem_range.mpr (by omega), by simpa using hgtB⟩
            have hbc : bumped.contains j = true := List.contains_iff_mem.mpr (hsub j hjB)
            simp only [hgtB, hbc, decide_true, ↓reduceIte, List.length_singleton]
            omega
          · simp only [hgtB, decide_false, Bool.false_eq_true, ↓reduceIte, List.length_nil]
            omega
      have := hsub_len n (Nat.le_refl n)
      rw [hbl_eq] at this
      exact this
    have h1 : (bumped.length - B.length) * (whole - 1) ≤ (bumped.length - B.length) * whole :=
      Nat.mul_le_mul_left _ (by omega)
    have h2 : (n - bumped.length) * m ≤ (n - B.length) * listMin (B.map fun i => weights.getD i 0 % whole) :=
      Nat.mul_le_mul (by omega) hm_le_sub
    have h3 : B.length * whole + (bumped.length - B.length) * whole = bumped.length * whole := by
      rw [← Nat.add_mul, Nat.add_sub_of_le hB_le_bumped]
    have h4 : 2 * B.length * whole = 2 * (B.length * whole) := by ac_rfl
    omega
  dsimp only
  change ((List.range weights.length).map fun i =>
      if lost.getD i 0 > weights.getD i 0 / whole then lost.getD i 0 else weights.getD i 0 / whole).sum ≤ 100
  rw [hlen_w, hfloor_eq]
  omega

/-- **Unconditional points conservation for `healthscore.Evaluate` and `healthscore.Points`.**
For EVERY possible household input `inp` that produces a score (`r.band ≠ .noData`), with no
extra assumptions:
1. the displayed `of` points add up to exact `100`;
2. the displayed `points` minus `deducted` equal `r.score`;
3. every factor has `0 ≤ pts ≤ ofPts`;
4. every perfect factor (`score = 100`) keeps all of its own points (`pts = ofPts`). -/
theorem evaluateHS_points_add_up (inp : HSInputs) (hscored : (evaluateHS inp).band ≠ .noData) :
    let r := evaluateHS inp
    let (shares, deducted) := pointsOf r
    (shares.map PointShare.ofPts).sum = 100 ∧
    (shares.map PointShare.pts).sum - deducted = r.score ∧
    (∀ sh ∈ shares, sh.pts ≤ sh.ofPts) ∧
    (∀ i, i < r.items.length → (r.items.getD i (0, 0)).2 = 100 →
      (shares.getD i ⟨0, 0⟩).pts = (shares.getD i ⟨0, 0⟩).ofPts) := by
  have hnot_nd : ¬((applicableFactors inp).length < 2 || inp.tooSoon) = true := by
    intro h
    apply hscored
    unfold evaluateHS
    simp [h]
  have hlen_ge2 : 2 ≤ (applicableFactors inp).length := by
    by_cases h : (applicableFactors inp).length < 2
    · exact absurd (by simp [h]) hnot_nd
    · omega
  have hsub_w : ((applicableFactors inp).map Prod.fst).Sublist [25, 25, 20, 10, 10, 10] := by
    unfold applicableFactors
    dsimp only
    cases (inp.hasIncome || inp.spentOnly) <;> cases inp.hasLiquid <;>
    cases inp.hasBudgets <;> cases inp.hasCredit <;> cases inp.hasNWTrend <;>
    (simp only [List.filterMap, List.map, ↓reduceIte, Bool.false_eq_true]; decide)
  have hsafe : weightSubsetSafe ((applicableFactors inp).map Prod.fst) = true :=
    (List.all_eq_true.mp canonical_subsets_safe) _ (sublist_mem_sublists hsub_w)
  have hpos : 0 < ((applicableFactors inp).map Prod.fst).sum := by
    have hmem_pos : ∀ w ∈ (applicableFactors inp).map Prod.fst, 0 < w := by
      intro w hw
      have h2 := hsub_w.subset hw
      simp at h2
      omega
    cases hxs : (applicableFactors inp).map Prod.fst with
    | nil =>
      have hlen0 : (applicableFactors inp).length = 0 := by
        have := congrArg List.length hxs
        simpa using this
      omega
    | cons w rest =>
      have hw : 0 < w := hmem_pos w (by rw [hxs]; simp)
      simp only [List.sum_cons]
      omega
  have hle100 : ∀ p ∈ applicableFactors inp, p.2 ≤ 100 := by
    have hf1 := (factor_scores_le_100 inp.savingsRatePct inp.hasLiabilities).1
    have hf2 := (factor_scores_le_100 inp.emergencyTenths inp.hasLiabilities).2.1
    have hf3 := (factor_scores_le_100 inp.obligationPct inp.hasLiabilities).2.2.1
    have hf4 := (factor_scores_le_100 inp.budgetPct inp.hasLiabilities).2.2.2.1
    have hf5 := (factor_scores_le_100 inp.utilPct inp.hasLiabilities).2.2.2.2.1
    have hf6 := (factor_scores_le_100 inp.nwTrendTenths inp.hasLiabilities).2.2.2.2.2
    intro p hp
    unfold applicableFactors at hp
    dsimp only at hp
    simp only [List.mem_filterMap, List.mem_cons, List.not_mem_nil, or_false] at hp
    obtain ⟨t, ht, hsome⟩ := hp
    rcases ht with rfl | rfl | rfl | rfl | rfl | rfl
    all_goals
      simp only at hsome
      split at hsome
      · simp only [Option.some.injEq] at hsome
        subst hsome
        dsimp only
        try split <;> omega
        try omega
      · simp at hsome
  have hitems_eq : (evaluateHS inp).items = applicableFactors inp := by
    unfold evaluateHS; dsimp only; split <;> rfl
  have hscore_le : (evaluateHS inp).score ≤ weightedAverage (evaluateHS inp).items := by
    unfold evaluateHS
    dsimp only
    rw [ite_eq_right hnot_nd]
    dsimp only
    split <;> omega
  have hfloor := weightSubsetSafe_floor_le (applicableFactors inp) hpos hle100 hsafe
  rw [← hitems_eq] at hpos hle100 hfloor
  exact pointsOf_ties_out (evaluateHS inp) hscored hpos hle100 hscore_le hfloor

theorem bandFor_ne_noData (s : Int) : bandFor s ≠ ScoreBand.noData := by
  unfold bandFor
  by_cases h1 : 80 ≤ s
  · simp [h1]
  · by_cases h2 : 60 ≤ s
    · simp [h1, h2]
    · by_cases h3 : 40 ≤ s
      · simp [h1, h2, h3]
      · by_cases h4 : 25 ≤ s <;> simp [h1, h2, h3, h4]

/-- **Deduction bounds.** Negative cash flow deducts at most 15 points (capped by the average),
and positive cash flow deducts 0. -/
theorem evaluateHS_deducted_bounds (inp : HSInputs) :
    let r := evaluateHS inp
    let (_, deducted) := pointsOf r
    (r.band = .noData → deducted = 0) ∧
    deducted ≤ negativeCashFlowPenalty ∧
    (r.negativeCashFlow = false → deducted = 0) := by
  unfold evaluateHS pointsOf
  dsimp only
  by_cases hnd : (applicableFactors inp).length < 2 || inp.tooSoon
  · simp [hnd]
  · simp only [hnd, Bool.false_eq_true, ↓reduceIte, bandFor_ne_noData]
    by_cases hcf : ((inp.hasIncome || inp.spentOnly) && (inp.overspent || decide (inp.savingsRatePct < 0))) = true
    · simp only [hcf, ↓reduceIte]
      exact ⟨False.elim, by omega, fun h => absurd h (by decide)⟩
    · simp only [hcf, Bool.false_eq_true, ↓reduceIte]
      exact ⟨False.elim, by omega, fun _ => by omega⟩

/-! ### 4. Credit health (`credithealth.UtilScore`, `BandFor`, `PaymentRecord.Score`, `Cross`) -/

/-- Credit-utilization qualitative band (`credithealth.UtilBand`). -/
inductive UtilBand
  | noData
  | best
  | good
  | fair
  | poor
  | worst
  deriving DecidableEq, Repr

/-- Rank of a utilization band from best (0) to worst (4), matching `credithealth.bandRank`.
`noData` ranks with `best` (0) so a missing limit never fires a worsened warning. -/
def utilBandRank : UtilBand → Nat
  | .noData => 0
  | .best => 0
  | .good => 1
  | .fair => 2
  | .poor => 3
  | .worst => 4

/-- Maps a utilization percentage to its tier (`credithealth.UtilBandFor`). -/
def utilBandFor (pct : Int) : UtilBand :=
  if pct < 0 then .noData
  else if pct ≤ 10 then .best
  else if pct ≤ 30 then .good
  else if pct ≤ 50 then .fair
  else if pct ≤ 80 then .poor
  else .worst

/-- Credit-utilization 0-100 score (`credithealth.UtilScore`). -/
def creditUtilScore (pct : Int) : Nat :=
  if pct < 0 then 0
  else if pct ≤ 10 then 100
  else if pct < 30 then clampPct (100 - (pct - 10) * 3 / 2)
  else if pct < 80 then clampPct (70 - (pct - 30) * 70 / 50)
  else 0

/-- **Credit utilization score bounds and anchors.** -/
theorem creditUtilScore_bounds (pct : Int) : creditUtilScore pct ≤ 100 := by
  unfold creditUtilScore
  by_cases h0 : pct < 0
  · simp [h0]
  · by_cases h1 : pct ≤ 10
    · simp [h0, h1]
    · by_cases h2 : pct < 30
      · simp only [h0, h1, h2, ↓reduceIte]; exact clampPct_le_100 _
      · by_cases h3 : pct < 80
        · simp only [h0, h1, h2, h3, ↓reduceIte]; exact clampPct_le_100 _
        · simp [h0, h1, h2, h3]

theorem creditUtilScore_anchors :
    creditUtilScore (-1) = 0 ∧ creditUtilScore 0 = 100 ∧ creditUtilScore 10 = 100 ∧
    creditUtilScore 30 = 70 ∧ creditUtilScore 80 = 0 ∧ creditUtilScore 120 = 0 := by
  decide

theorem clampPct_mono {a b : Int} (h : a ≤ b) : clampPct a ≤ clampPct b := by
  unfold clampPct
  by_cases ha0 : a ≤ 0
  · simp [ha0]
  · have hb0 : ¬(b ≤ 0) := by omega
    by_cases ha100 : 100 ≤ a
    · have hb100 : 100 ≤ b := by omega
      simp [ha0, hb0, ha100, hb100]
    · by_cases hb100 : 100 ≤ b
      · simp only [ha0, hb0, ha100, hb100, ↓reduceIte]; omega
      · simp only [ha0, hb0, ha100, hb100, ↓reduceIte]; omega

/-- **Credit utilization score is antitone for non-negative utilization.** -/
theorem creditUtilScore_anti {a b : Int} (ha : 0 ≤ a) (h : a ≤ b) :
    creditUtilScore b ≤ creditUtilScore a := by
  unfold creditUtilScore
  have ha0 : ¬(a < 0) := by omega
  have hb0 : ¬(b < 0) := by omega
  simp only [ha0, hb0, ↓reduceIte]
  by_cases ha1 : a ≤ 10
  · simp only [ha1, ↓reduceIte]
    by_cases hb1 : b ≤ 10
    · simp [hb1]
    · by_cases hb2 : b < 30
      · simp only [hb1, hb2, ↓reduceIte]; exact clampPct_le_100 _
      · by_cases hb3 : b < 80
        · simp only [hb1, hb2, hb3, ↓reduceIte]; exact clampPct_le_100 _
        · simp [hb1, hb2, hb3]
  · have hb1 : ¬(b ≤ 10) := by omega
    by_cases ha2 : a < 30
    · simp only [ha1, ha2, hb1, ↓reduceIte]
      by_cases hb2 : b < 30
      · simp only [hb2, ↓reduceIte]; exact clampPct_mono (by omega)
      · by_cases hb3 : b < 80
        · simp only [hb2, hb3, ↓reduceIte]; exact clampPct_mono (by omega)
        · simp [hb2, hb3]
    · have hb2 : ¬(b < 30) := by omega
      by_cases ha3 : a < 80
      · simp only [ha1, ha2, ha3, hb1, hb2, ↓reduceIte]
        by_cases hb3 : b < 80
        · simp only [hb3, ↓reduceIte]; exact clampPct_mono (by omega)
        · simp [hb3]
      · have hb3 : ¬(b < 80) := by omega
        simp [ha1, ha2, ha3, hb1, hb2, hb3]

/-- On-time payment record score (`credithealth.PaymentRecord.Score`):
`-1` when `judged = 0`, else `paid * 100 / judged`. -/
def paymentRecordScore (paid judged : Nat) : Int :=
  if judged = 0 then -1 else ((paid * 100 / judged : Nat) : Int)

/-- **Zero judged due dates returns sentinel `-1`.** -/
theorem paymentRecordScore_none (paid : Nat) : paymentRecordScore paid 0 = -1 := by
  simp [paymentRecordScore]

/-- **Exact floor bounds and `[0, 100]` range for `PaymentRecord.Score`.** -/
theorem paymentRecordScore_bounds (paid judged : Nat) (hj : 0 < judged) (hle : paid ≤ judged) :
    0 ≤ paymentRecordScore paid judged ∧
    paymentRecordScore paid judged ≤ 100 ∧
    (paymentRecordScore paid judged).toNat * judged ≤ paid * 100 ∧
    paid * 100 < ((paymentRecordScore paid judged).toNat + 1) * judged := by
  have hne : judged ≠ 0 := by omega
  unfold paymentRecordScore
  rw [ite_eq_right hne]
  have hle100 : paid * 100 / judged ≤ 100 := by
    have : paid * 100 < 101 * judged := by omega
    have hlt : paid * 100 / judged < 101 := (Nat.div_lt_iff_lt_mul hj).mpr this
    omega
  have hto : (((paid * 100 / judged : Nat) : Int)).toNat = paid * 100 / judged := Int.toNat_natCast _
  refine ⟨Int.natCast_nonneg _, by omega, ?_, ?_⟩
  · rw [hto]; exact Nat.div_mul_le_self (paid * 100) judged
  · rw [hto, Nat.add_mul, Nat.one_mul]; exact Nat.lt_div_mul_add (a := paid * 100) hj

/-- **Perfect payment record scores 100; zero paid scores 0.** -/
theorem paymentRecordScore_endpoints (judged : Nat) (hj : 0 < judged) :
    paymentRecordScore judged judged = 100 ∧ paymentRecordScore 0 judged = 0 := by
  have hne : judged ≠ 0 := by omega
  unfold paymentRecordScore
  rw [ite_eq_right hne, ite_eq_right hne, Nat.mul_div_cancel_left 100 hj, Nat.zero_mul, Nat.zero_div]
  exact ⟨rfl, rfl⟩

/-- **Monotonicity of `PaymentRecord.Score` in paid count.** -/
theorem paymentRecordScore_mono {p1 p2 : Nat} (judged : Nat) (h : p1 ≤ p2) :
    paymentRecordScore p1 judged ≤ paymentRecordScore p2 judged := by
  unfold paymentRecordScore
  split
  · exact Int.le_refl _
  · have := Nat.div_le_div_right (c := judged) (Nat.mul_le_mul_right 100 h)
    omega

/-- Band-crossing outcome (`credithealth.Cross`, `Crossing.Worsened`, `Crossing.Improved`). -/
structure Crossing where
  fromBand : UtilBand
  toBand : UtilBand
  deriving DecidableEq, Repr

def Crossing.worsened (c : Crossing) : Bool := decide (utilBandRank c.fromBand < utilBandRank c.toBand)
def Crossing.improved (c : Crossing) : Bool := decide (utilBandRank c.toBand < utilBandRank c.fromBand)

/-- Exact model of `credithealth.Cross`. -/
def cross (fromPct toPct : Int) : Option Crossing :=
  if fromPct < 0 || toPct < 0 then none
  else
    let f := utilBandFor fromPct
    let t := utilBandFor toPct
    if f = t then none else some ⟨f, t⟩

/-- **Missing limit (`< 0`) never crosses.** -/
theorem cross_neg_none (fromPct toPct : Int) (h : fromPct < 0 ∨ toPct < 0) :
    cross fromPct toPct = none := by
  unfold cross
  rcases h with h | h <;> simp [h]

/-- **Same utilization never crosses.** -/
theorem cross_refl_none (pct : Int) : cross pct pct = none := by
  unfold cross
  split <;> simp

/-- Helper: `utilBandRank` strictly increases with percentage across distinct non-negative bands. -/
private theorem utilBand_order {a b : Int} (ha : 0 ≤ a) (hb : 0 ≤ b)
    (hne : utilBandFor a ≠ utilBandFor b) :
    (utilBandRank (utilBandFor a) < utilBandRank (utilBandFor b) ∧ a < b) ∨
    (utilBandRank (utilBandFor b) < utilBandRank (utilBandFor a) ∧ b < a) := by
  have ha0 : ¬(a < 0) := by omega
  have hb0 : ¬(b < 0) := by omega
  unfold utilBandFor at hne ⊢
  simp only [ha0, hb0, ↓reduceIte] at hne ⊢
  by_cases ha1 : a ≤ 10 <;> by_cases hb1 : b ≤ 10
  · simp [ha1, hb1] at hne
  · left; simp only [ha1, hb1, ↓reduceIte, utilBandRank]
    by_cases hb2 : b ≤ 30
    · simp [hb2]; omega
    · by_cases hb3 : b ≤ 50
      · simp [hb2, hb3]; omega
      · by_cases hb4 : b ≤ 80 <;> simp [hb2, hb3, hb4] <;> omega
  · right; simp only [ha1, hb1, ↓reduceIte, utilBandRank]
    by_cases ha2 : a ≤ 30
    · simp [ha2]; omega
    · by_cases ha3 : a ≤ 50
      · simp [ha2, ha3]; omega
      · by_cases ha4 : a ≤ 80 <;> simp [ha2, ha3, ha4] <;> omega
  · simp only [ha1, hb1, ↓reduceIte] at hne ⊢
    by_cases ha2 : a ≤ 30 <;> by_cases hb2 : b ≤ 30
    · simp [ha2, hb2] at hne
    · left; simp only [ha2, hb2, ↓reduceIte, utilBandRank]
      by_cases hb3 : b ≤ 50
      · simp [hb3]; omega
      · by_cases hb4 : b ≤ 80 <;> simp [hb3, hb4] <;> omega
    · right; simp only [ha2, hb2, ↓reduceIte, utilBandRank]
      by_cases ha3 : a ≤ 50
      · simp [ha3]; omega
      · by_cases ha4 : a ≤ 80 <;> simp [ha3, ha4] <;> omega
    · simp only [ha2, hb2, ↓reduceIte] at hne ⊢
      by_cases ha3 : a ≤ 50 <;> by_cases hb3 : b ≤ 50
      · simp [ha3, hb3] at hne
      · left; simp only [ha3, hb3, ↓reduceIte, utilBandRank]
        by_cases hb4 : b ≤ 80 <;> simp [hb4] <;> omega
      · right; simp only [ha3, hb3, ↓reduceIte, utilBandRank]
        by_cases ha4 : a ≤ 80 <;> simp [ha4] <;> omega
      · simp only [ha3, hb3, ↓reduceIte] at hne ⊢
        by_cases ha4 : a ≤ 80 <;> by_cases hb4 : b ≤ 80
        · simp [ha4, hb4] at hne
        · left; simp [ha4, hb4, utilBandRank]; omega
        · right; simp [ha4, hb4, utilBandRank]; omega
        · simp [ha4, hb4] at hne

/-- **Every crossing is strictly worsened or strictly improved (never both, never neither), and
direction agrees with utilization order.** -/
theorem cross_direction (fromPct toPct : Int) (c : Crossing) (h : cross fromPct toPct = some c) :
    (c.worsened = true ∧ c.improved = false ∧ fromPct < toPct) ∨
    (c.improved = true ∧ c.worsened = false ∧ toPct < fromPct) := by
  unfold cross at h
  by_cases hneg : fromPct < 0 ∨ toPct < 0
  · rcases hneg with hn | hn <;> simp [hn] at h
  · have hf : ¬(fromPct < 0) := fun x => hneg (Or.inl x)
    have ht : ¬(toPct < 0) := fun x => hneg (Or.inr x)
    simp only [hf, ht, decide_false, Bool.or_false, Bool.false_eq_true, ↓reduceIte] at h
    by_cases heq : utilBandFor fromPct = utilBandFor toPct
    · simp [heq] at h
    · simp only [heq, ↓reduceIte, Option.some.injEq] at h
      subst h
      rcases utilBand_order (by omega) (by omega) heq with ⟨hr, hlt⟩ | ⟨hr, hlt⟩
      · left
        have hnot : ¬(utilBandRank (utilBandFor toPct) < utilBandRank (utilBandFor fromPct)) := by omega
        exact ⟨by simp [Crossing.worsened, hr], by simp [Crossing.improved, hnot], hlt⟩
      · right
        have hnot : ¬(utilBandRank (utilBandFor fromPct) < utilBandRank (utilBandFor toPct)) := by omega
        exact ⟨by simp [Crossing.improved, hr], by simp [Crossing.worsened, hnot], hlt⟩

/-- **Reversing a crossing swaps worsened and improved.** -/
theorem cross_symm (a b : Int) (c : Crossing) (h : cross a b = some c) :
    cross b a = some ⟨c.toBand, c.fromBand⟩ := by
  unfold cross at h ⊢
  by_cases hneg : a < 0 ∨ b < 0
  · rcases hneg with hn | hn <;> simp [hn] at h
  · have ha : ¬(a < 0) := fun x => hneg (Or.inl x)
    have hb : ¬(b < 0) := fun x => hneg (Or.inr x)
    simp only [ha, hb, decide_false, Bool.or_false, Bool.false_eq_true, ↓reduceIte] at h ⊢
    by_cases heq : utilBandFor a = utilBandFor b
    · simp [heq] at h
    · have heq' : utilBandFor b ≠ utilBandFor a := Ne.symm heq
      simp only [heq, ↓reduceIte, Option.some.injEq] at h
      subst h
      simp [heq']

end CashFlux.HealthScoreModel
