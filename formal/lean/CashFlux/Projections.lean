/-
SPDX-License-Identifier: MIT

Forward balance and budget projections:
- Daily single-account projection (`internal/acctproject`: Project, Series, FirstNegative)
- Monthly cash-flow forecast (`internal/forecast`: MonthlyNetChecked, ProjectChecked)
- Annual budget plan (`internal/budgetplan`: ScaleMonthlyIncome, Project, PerBudget, TotalUnique)
-/
import CashFlux.Rounding

namespace CashFlux.Projections

/-! ### 1. Daily single-account projection (`acctproject.Project`, `Series`, `FirstNegative`) -/

/-- A dated cash-flow driver: day offset relative to `asOf` (negative = overdue, lands on day 0;
greater than `horizon` = outside window, dropped) and signed minor-unit amount. -/
structure Driver where
  day : Int
  amount : Int
  deriving DecidableEq, Repr

/-- Clamp overdue drivers to day 0 and keep only drivers inside `[0, horizon]`. -/
def inWindow (horizon : Nat) (drivers : List Driver) : List (Nat × Int) :=
  drivers.filterMap fun d =>
    let eff : Int := if d.day < 0 then 0 else d.day
    if eff ≤ horizon then some (eff.toNat, d.amount) else none

/-- Signed amounts landing on day `d`. -/
def onDay (d : Nat) (ws : List (Nat × Int)) : List Int :=
  ws.filterMap fun p => if p.1 = d then some p.2 else none

/-- Total inflows on day `d` (positive amounts). -/
def dayIn (d : Nat) (ws : List (Nat × Int)) : Int :=
  ((onDay d ws).filter (fun a => decide (0 < a))).sum

/-- Total outflows on day `d` (magnitude of non-positive amounts). -/
def dayOut (d : Nat) (ws : List (Nat × Int)) : Int :=
  ((onDay d ws).filter (fun a => decide (a ≤ 0))).map (fun a => -a) |>.sum

/-- Net change on day `d`. -/
def dayNet (d : Nat) (ws : List (Nat × Int)) : Int :=
  (onDay d ws).sum

/-- One point of `acctproject.Projection.Series`. -/
structure SeriesPoint where
  day : Nat
  balance : Int
  inAmt : Int
  outAmt : Int
  deriving DecidableEq, Repr

/-- Summary of `acctproject.Project` and `FirstNegative`. -/
structure AcctSummary where
  low : Int
  lowDay : Nat
  endBal : Int
  firstNeg : Option Nat
  deriving DecidableEq, Repr

/-- Walk days `d, d+1, ..., d+count-1` computing daily closing balances and `SeriesPoint`s. -/
def buildSeries (ws : List (Nat × Int)) : Nat → Nat → Int → List SeriesPoint
  | _, 0, _ => []
  | d, count + 1, bal =>
    let inA := dayIn d ws
    let outA := dayOut d ws
    let next := bal + dayNet d ws
    ⟨d, next, inA, outA⟩ :: buildSeries ws (d + 1) count next

/-- Daily series over `[0, horizon]` (empty when `horizon = 0`, matching `acctproject.Series`). -/
def acctSeries (start : Int) (horizon : Nat) (drivers : List Driver) : List SeriesPoint :=
  if horizon = 0 then []
  else buildSeries (inWindow horizon drivers) 0 (horizon + 1) start

/-- Walk a `SeriesPoint` list to compute `(low, lowDay, endBal, firstNeg)`. -/
def scanPoints : Int → Nat → Int → Option Nat → List SeriesPoint → AcctSummary
  | low, lowDay, bal, fNeg, [] => ⟨low, lowDay, bal, fNeg⟩
  | low, lowDay, _, fNeg, pt :: rest =>
    let (low', lowDay') := if pt.balance < low then (pt.balance, pt.day) else (low, lowDay)
    let fNeg' := match fNeg with
      | some d => some d
      | none => if pt.balance < 0 then some pt.day else none
    scanPoints low' lowDay' pt.balance fNeg' rest

/-- Single-account projection matching `acctproject.Project` and `FirstNegative`.
When `horizon = 0`, returns a flat projection at `start` (and `firstNeg = some 0` iff `start < 0`).
When `start < 0`, `firstNeg` is immediately `some 0` even if day 0 recovers. -/
def acctProject (start : Int) (horizon : Nat) (drivers : List Driver) : AcctSummary :=
  let initNeg := if start < 0 then some 0 else none
  if horizon = 0 then ⟨start, 0, start, initNeg⟩
  else scanPoints start 0 start initNeg (acctSeries start horizon drivers)

/-- Net of a list of signed amounts equals inflows minus outflows. -/
theorem amounts_in_sub_out (xs : List Int) :
    xs.sum = (xs.filter (fun a => decide (0 < a))).sum -
      ((xs.filter (fun a => decide (a ≤ 0))).map (fun a => -a)).sum := by
  induction xs with
  | nil => simp
  | cons a rest ih =>
    by_cases h : 0 < a
    · have hle : ¬(a ≤ 0) := by omega
      simp only [List.sum_cons, List.filter_cons, decide_eq_true h, decide_eq_false hle,
        Bool.false_eq_true, ↓reduceIte]
      omega
    · have hle : a ≤ 0 := by omega
      simp only [List.sum_cons, List.filter_cons, decide_eq_false h, decide_eq_true hle,
        Bool.false_eq_true, ↓reduceIte, List.map_cons, List.sum_cons]
      omega

/-- **Daily balance equation.** Every day's net equals `dayIn - dayOut`. -/
theorem dayNet_eq_in_sub_out (d : Nat) (ws : List (Nat × Int)) :
    dayNet d ws = dayIn d ws - dayOut d ws :=
  amounts_in_sub_out (onDay d ws)

/-- Helper: `List.sum` is invariant under permutations. -/
private theorem sum_perm {a b : List Int} (h : a.Perm b) : a.sum = b.sum := by
  induction h with
  | nil => rfl
  | cons _ _ ih => simp only [List.sum_cons]; omega
  | swap _ _ _ => simp only [List.sum_cons]; omega
  | trans _ _ ih1 ih2 => omega

/-- Helper: `inWindow` preserves permutations. -/
private theorem inWindow_perm (horizon : Nat) {a b : List Driver} (h : a.Perm b) :
    (inWindow horizon a).Perm (inWindow horizon b) :=
  h.filterMap _

/-- Helper: `onDay` preserves permutations. -/
private theorem onDay_perm (d : Nat) {a b : List (Nat × Int)} (h : a.Perm b) :
    (onDay d a).Perm (onDay d b) :=
  h.filterMap _

/-- **Same-day order independence (day aggregates).** Permuting drivers (including reordering drivers
within the same day) leaves `dayNet`, `dayIn`, and `dayOut` identical on every day. -/
theorem day_aggregates_perm (d : Nat) {a b : List (Nat × Int)} (h : a.Perm b) :
    dayNet d a = dayNet d b ∧ dayIn d a = dayIn d b ∧ dayOut d a = dayOut d b := by
  have hp := onDay_perm d h
  refine ⟨sum_perm hp, sum_perm (hp.filter _), sum_perm ((hp.filter _).map _)⟩

private theorem buildSeries_perm {a b : List (Nat × Int)} (h : a.Perm b) :
    ∀ d count bal, buildSeries a d count bal = buildSeries b d count bal := by
  intro d count
  induction count generalizing d with
  | zero => intro _; rfl
  | succ k ih =>
    intro bal
    obtain ⟨hn, hi, ho⟩ := day_aggregates_perm d h
    simp only [buildSeries, hn, hi, ho, ih]

/-- **Daily series is independent of intra-day driver order.** -/
theorem acctSeries_perm (start : Int) (horizon : Nat) {a b : List Driver} (h : a.Perm b) :
    acctSeries start horizon a = acctSeries start horizon b := by
  unfold acctSeries
  split
  · rfl
  · exact buildSeries_perm (inWindow_perm horizon h) 0 (horizon + 1) start

/-- **Closing low, low day, end balance, and first negative day do not depend on driver order
within a day.** -/
theorem acctProject_perm (start : Int) (horizon : Nat) {a b : List Driver} (h : a.Perm b) :
    acctProject start horizon a = acctProject start horizon b := by
  unfold acctProject
  rw [acctSeries_perm start horizon h]

/-- Helper: sum of `dayNet` over days `[d, d+count)` equals sum of all window entries in that range. -/
private theorem sum_dayNet_range (ws : List (Nat × Int)) (d count : Nat) :
    ((List.range count).map fun i => dayNet (d + i) ws).sum =
      ((ws.filter fun p => decide (d ≤ p.1 ∧ p.1 < d + count)).map Prod.snd).sum := by
  induction ws with
  | nil =>
    have h0 : ∀ n, ((List.range n).map fun (_ : Nat) => (0 : Int)).sum = 0 := by
      intro n
      induction n with
      | zero => rfl
      | succ k ih => simp [List.range_succ, List.map_append, List.sum_append, ih]
    simpa [dayNet, onDay] using h0 count
  | cons p rest ih =>
    obtain ⟨pd, pa⟩ := p
    have hcons : ∀ k, dayNet k ((pd, pa) :: rest) = (if pd = k then pa else 0) + dayNet k rest := by
      intro k
      unfold dayNet onDay
      by_cases heq : pd = k <;> simp [heq]
    have hsplit : ((List.range count).map fun i => dayNet (d + i) ((pd, pa) :: rest)).sum =
        ((List.range count).map fun i => if pd = d + i then pa else 0).sum +
        ((List.range count).map fun i => dayNet (d + i) rest).sum := by
      have hadd : ∀ (xs : List Nat) (f g : Nat → Int),
          (xs.map fun i => f i + g i).sum = (xs.map f).sum + (xs.map g).sum := by
        intro xs f g
        induction xs with
        | nil => simp
        | cons x r ihr => simp only [List.map_cons, List.sum_cons, ihr]; omega
      simp only [hcons]
      exact hadd (List.range count) (fun i => if pd = d + i then pa else 0) (fun i => dayNet (d + i) rest)
    have hhit : ∀ m, ((List.range m).map fun i => if pd = d + i then pa else 0).sum =
        if d ≤ pd ∧ pd < d + m then pa else 0 := by
      intro m
      induction m with
      | zero => simp; omega
      | succ k ihk =>
        rw [List.range_succ, List.map_append, List.sum_append, ihk]
        simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Int.add_zero]
        by_cases h1 : d ≤ pd ∧ pd < d + k
        · have h2 : pd ≠ d + k := by omega
          have h3 : d ≤ pd ∧ pd < d + (k + 1) := by omega
          simp [h1, h2, h3]
        · by_cases h2 : pd = d + k
          · have h3 : d ≤ pd ∧ pd < d + (k + 1) := by omega
            simp [h2]
          · have h3 : ¬(d ≤ pd ∧ pd < d + (k + 1)) := by omega
            simp [h1, h2, h3]
    rw [hsplit, hhit, ih]
    by_cases hmem : d ≤ pd ∧ pd < d + count
    · simp [hmem]
    · simp [hmem]

private theorem scanPoints_endBal (low : Int) (lowDay : Nat) (bal : Int) (fNeg : Option Nat)
    (pts : List SeriesPoint) :
    (scanPoints low lowDay bal fNeg pts).endBal =
      match pts.getLast? with
      | some last => last.balance
      | none => bal := by
  induction pts generalizing low lowDay bal fNeg with
  | nil => simp [scanPoints]
  | cons pt rest ih =>
    unfold scanPoints
    rw [ih]
    cases rest with
    | nil => rfl
    | cons h t =>
      have hne : (h :: t).getLast? ≠ none := by simp
      cases hgl : (h :: t).getLast? with
      | none => exact absurd hgl hne
      | some last => simp [List.getLast?_cons_cons, hgl]

private theorem buildSeries_last_bal (ws : List (Nat × Int)) :
    ∀ d count bal,
      (match (buildSeries ws d count bal).getLast? with
       | some last => last.balance
       | none => bal) = bal + ((List.range count).map fun i => dayNet (d + i) ws).sum := by
  intro d count
  induction count generalizing d with
  | zero => intro bal; simp [buildSeries]
  | succ k ih =>
    intro bal
    simp only [buildSeries]
    have hlast : (match (⟨d, bal + dayNet d ws, dayIn d ws, dayOut d ws⟩ ::
        buildSeries ws (d + 1) k (bal + dayNet d ws)).getLast? with
      | some last => last.balance
      | none => bal) =
      (match (buildSeries ws (d + 1) k (bal + dayNet d ws)).getLast? with
      | some last => last.balance
      | none => bal + dayNet d ws) := by
      cases buildSeries ws (d + 1) k (bal + dayNet d ws) <;> rfl
    rw [hlast, ih]
    have hrange : ((List.range (k + 1)).map fun i => dayNet (d + i) ws).sum =
        dayNet d ws + ((List.range k).map fun i => dayNet (d + 1 + i) ws).sum := by
      rw [List.range_succ_eq_map, List.map_cons, List.sum_cons, List.map_map]
      have hfn : ((fun i => dayNet (d + i) ws) ∘ Nat.succ) = (fun i => dayNet (d + 1 + i) ws) := by
        funext i
        show dayNet (d + (i + 1)) ws = dayNet (d + 1 + i) ws
        congr 1
        omega
      rw [hfn]
      simp
    rw [hrange]
    omega

/-- **Closing balance conservation for `acctproject.Project`.** The ending balance equals `start`
plus the sum of all drivers in `[asOf, asOf + horizon]` (with overdue drivers folded into day 0). -/
theorem acctProject_endBal_conservation (start : Int) (horizon : Nat) (drivers : List Driver)
    (hh : 0 < horizon) :
    (acctProject start horizon drivers).endBal =
      start + ((inWindow horizon drivers).map Prod.snd).sum := by
  unfold acctProject acctSeries
  have hne : horizon ≠ 0 := by omega
  rw [ite_eq_right hne, ite_eq_right hne]
  rw [scanPoints_endBal, buildSeries_last_bal, sum_dayNet_range]
  have hall : ∀ ws : List (Nat × Int), (∀ p ∈ ws, p.1 ≤ horizon) →
      ws.filter (fun p => decide (0 ≤ p.1 ∧ p.1 < 0 + (horizon + 1))) = ws := by
    intro ws hle
    induction ws with
    | nil => rfl
    | cons p rest ih =>
      have hp : p.1 ≤ horizon := hle p (by simp)
      have hcond : decide (0 ≤ p.1 ∧ p.1 < 0 + (horizon + 1)) = true := by
        simp; omega
      simp only [List.filter_cons, hcond, ↓reduceIte]
      exact congrArg (p :: ·) (ih fun q hq => hle q (by simp [hq]))
  have hbound : ∀ p ∈ inWindow horizon drivers, p.1 ≤ horizon := by
    intro p hp
    unfold inWindow at hp
    simp only [List.mem_filterMap] at hp
    obtain ⟨d, _, hd⟩ := hp
    by_cases hneg : d.day < 0
    · simp only [hneg, ↓reduceIte] at hd
      split at hd
      · simp only [Option.some.injEq] at hd
        subst hd
        simp
      · simp at hd
    · simp only [hneg, ↓reduceIte] at hd
      split at hd
      · simp only [Option.some.injEq] at hd
        subst hd
        simp only
        omega
      · simp at hd
  rw [hall _ hbound]

private theorem scanPoints_low_le (low : Int) (lowDay : Nat) (bal : Int) (fNeg : Option Nat)
    (pts : List SeriesPoint) (hle : low ≤ bal) :
    (scanPoints low lowDay bal fNeg pts).low ≤ low ∧
    (scanPoints low lowDay bal fNeg pts).low ≤ (scanPoints low lowDay bal fNeg pts).endBal := by
  induction pts generalizing low lowDay bal fNeg with
  | nil => simp [scanPoints]; omega
  | cons pt rest ih =>
    unfold scanPoints
    by_cases hlt : pt.balance < low
    · simp only [hlt, ↓reduceIte]
      have h := ih pt.balance pt.day pt.balance
        (match fNeg with | some d => some d | none => if pt.balance < 0 then some pt.day else none)
        (Int.le_refl _)
      omega
    · simp only [hlt, ↓reduceIte]
      have h := ih low lowDay pt.balance
        (match fNeg with | some d => some d | none => if pt.balance < 0 then some pt.day else none)
        (by omega)
      omega

/-- **Low-point bounds.** The projected low never exceeds `start` or `endBal`. -/
theorem acctProject_low_bounds (start : Int) (horizon : Nat) (drivers : List Driver) :
    (acctProject start horizon drivers).low ≤ start ∧
    (acctProject start horizon drivers).low ≤ (acctProject start horizon drivers).endBal := by
  unfold acctProject
  by_cases hz : horizon = 0
  · simp [hz]
  · simp only [hz, ↓reduceIte]
    exact scanPoints_low_le start 0 start _ _ (Int.le_refl _)

private theorem scanPoints_firstNeg_iff (low : Int) (lowDay : Nat) (bal : Int) (fNeg : Option Nat)
    (pts : List SeriesPoint) (hcur : fNeg.isSome = decide (low < 0)) :
    (scanPoints low lowDay bal fNeg pts).firstNeg.isSome =
      decide ((scanPoints low lowDay bal fNeg pts).low < 0) := by
  induction pts generalizing low lowDay bal fNeg with
  | nil => exact hcur
  | cons pt rest ih =>
    unfold scanPoints
    cases hfn : fNeg with
    | some d =>
      rw [hfn] at hcur
      have hlow : low < 0 := by simpa using hcur
      by_cases hlt : pt.balance < low
      · simp only [hlt, ↓reduceIte]
        apply ih
        have : pt.balance < 0 := by omega
        simp [this]
      · simp only [hlt, ↓reduceIte]
        apply ih
        simp [hlow]
    | none =>
      rw [hfn] at hcur
      have hlow : ¬(low < 0) := by simpa using hcur
      by_cases hlt : pt.balance < low <;> by_cases hneg : pt.balance < 0
      · simp only [hlt, hneg, ↓reduceIte]
        apply ih
        simp [hneg]
      · simp only [hlt, hneg, ↓reduceIte]
        apply ih
        simp [hneg]
      · omega
      · simp only [hlt, hneg, ↓reduceIte]
        apply ih
        simp [hlow]

/-- **FirstNegative agrees with Low.** A projection goes negative (`firstNeg.isSome`) if and only if
its closing `low < 0`. -/
theorem acctProject_firstNeg_iff_low_neg (start : Int) (horizon : Nat) (drivers : List Driver) :
    (acctProject start horizon drivers).firstNeg.isSome =
      decide ((acctProject start horizon drivers).low < 0) := by
  unfold acctProject
  by_cases hz : horizon = 0
  · simp only [hz, ↓reduceIte]
    by_cases hs : start < 0 <;> simp [hs]
  · simp only [hz, ↓reduceIte]
    apply scanPoints_firstNeg_iff
    by_cases hs : start < 0 <;> simp [hs]

/-! ### 2. Monthly cash-flow forecast (`forecast.MonthlyNetChecked`, `ProjectChecked`) -/

/-- Sum of recurring monthly flows (`forecast.MonthlyNetChecked`). -/
def monthlyNet (recurring : List Int) : Int := recurring.sum

/-- Sum of one-time flows scheduled in 1-based month `m`. -/
def oneTimeAt (oneTimes : List (Nat × Int)) (m : Nat) : Int :=
  (oneTimes.filterMap fun o => if o.1 = m then some o.2 else none).sum

/-- Walk months `m, m+1, ..., m+count-1` applying `net` plus each month's one-time events. -/
def walkForecast (net : Int) (oneTimes : List (Nat × Int)) : Nat → Nat → Int → List Int
  | _, 0, _ => []
  | m, count + 1, bal =>
    let next := bal + net + oneTimeAt oneTimes m
    next :: walkForecast net oneTimes (m + 1) count next

/-- Monthly forecast curve matching `forecast.ProjectChecked`. -/
def forecastProject (start : Int) (recurring : List Int) (oneTimes : List (Nat × Int))
    (months : Nat) : List Int :=
  walkForecast (monthlyNet recurring) oneTimes 1 months start

/-- Forecast produces exactly `months` monthly balances. -/
theorem forecastProject_length (start : Int) (recurring : List Int) (oneTimes : List (Nat × Int))
    (months : Nat) : (forecastProject start recurring oneTimes months).length = months := by
  have hlen : ∀ m count bal, (walkForecast (monthlyNet recurring) oneTimes m count bal).length = count := by
    intro m count
    induction count generalizing m with
    | zero => intro _; rfl
    | succ k ih => intro bal; simp [walkForecast, ih]
  exact hlen 1 months start

private theorem oneTimeAt_perm {a b : List (Nat × Int)} (h : a.Perm b) (m : Nat) :
    oneTimeAt a m = oneTimeAt b m :=
  sum_perm (h.filterMap _)

private theorem walkForecast_congr {n1 n2 : Int} {o1 o2 : List (Nat × Int)}
    (hn : n1 = n2) (ho : ∀ m, oneTimeAt o1 m = oneTimeAt o2 m) :
    ∀ m count bal, walkForecast n1 o1 m count bal = walkForecast n2 o2 m count bal := by
  subst hn
  intro m count
  induction count generalizing m with
  | zero => intro _; rfl
  | succ k ih =>
    intro bal
    simp only [walkForecast, ho m]
    exact congrArg _ (ih (m + 1) _)

/-- **Order independence in forecasts.** Permuting recurring flows or one-time events leaves every
projected month's balance identical. -/
theorem forecastProject_perm (start : Int) {r1 r2 : List Int} {o1 o2 : List (Nat × Int)}
    (hr : r1.Perm r2) (ho : o1.Perm o2) (months : Nat) :
    forecastProject start r1 o1 months = forecastProject start r2 o2 months :=
  walkForecast_congr (sum_perm hr) (oneTimeAt_perm ho) 1 months start

private theorem sum_oneTimeAt_range (oneTimes : List (Nat × Int)) (m count : Nat) :
    ((List.range count).map fun i => oneTimeAt oneTimes (m + i)).sum =
      ((oneTimes.filter fun o => decide (m ≤ o.1 ∧ o.1 < m + count)).map Prod.snd).sum := by
  induction oneTimes with
  | nil =>
    have h0 : ∀ n, ((List.range n).map fun (_ : Nat) => (0 : Int)).sum = 0 := by
      intro n
      induction n with
      | zero => rfl
      | succ k ih => simp [List.range_succ, List.map_append, List.sum_append, ih]
    simpa [oneTimeAt] using h0 count
  | cons o rest ih =>
    obtain ⟨om, oa⟩ := o
    have hcons : ∀ k, oneTimeAt ((om, oa) :: rest) k = (if om = k then oa else 0) + oneTimeAt rest k := by
      intro k
      unfold oneTimeAt
      by_cases heq : om = k <;> simp [heq]
    have hadd : ∀ (xs : List Nat) (f g : Nat → Int),
        (xs.map fun i => f i + g i).sum = (xs.map f).sum + (xs.map g).sum := by
      intro xs f g
      induction xs with
      | nil => simp
      | cons x r ihr => simp only [List.map_cons, List.sum_cons, ihr]; omega
    have hsplit : ((List.range count).map fun i => oneTimeAt ((om, oa) :: rest) (m + i)).sum =
        ((List.range count).map fun i => if om = m + i then oa else 0).sum +
        ((List.range count).map fun i => oneTimeAt rest (m + i)).sum := by
      simp only [hcons]
      exact hadd (List.range count) (fun i => if om = m + i then oa else 0) (fun i => oneTimeAt rest (m + i))
    have hhit : ∀ k, ((List.range k).map fun i => if om = m + i then oa else 0).sum =
        if m ≤ om ∧ om < m + k then oa else 0 := by
      intro k
      induction k with
      | zero => simp; omega
      | succ j ihj =>
        rw [List.range_succ, List.map_append, List.sum_append, ihj]
        simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Int.add_zero]
        by_cases h1 : m ≤ om ∧ om < m + j
        · have h2 : om ≠ m + j := by omega
          have h3 : m ≤ om ∧ om < m + (j + 1) := by omega
          simp [h1, h2, h3]
        · by_cases h2 : om = m + j
          · have h3 : m ≤ om ∧ om < m + (j + 1) := by omega
            simp [h2]
          · have h3 : ¬(m ≤ om ∧ om < m + (j + 1)) := by omega
            simp [h1, h2, h3]
    rw [hsplit, hhit, ih]
    by_cases hmem : m ≤ om ∧ om < m + count <;> simp [hmem]

private theorem walkForecast_last (net : Int) (oneTimes : List (Nat × Int)) :
    ∀ m count bal,
      (walkForecast net oneTimes m count bal).getLast?.getD bal =
        bal + (count : Int) * net + ((List.range count).map fun i => oneTimeAt oneTimes (m + i)).sum := by
  intro m count
  induction count generalizing m with
  | zero => intro bal; simp [walkForecast]
  | succ k ih =>
    intro bal
    simp only [walkForecast]
    have hlast : ((bal + net + oneTimeAt oneTimes m) ::
        walkForecast net oneTimes (m + 1) k (bal + net + oneTimeAt oneTimes m)).getLast?.getD bal =
      (walkForecast net oneTimes (m + 1) k (bal + net + oneTimeAt oneTimes m)).getLast?.getD
        (bal + net + oneTimeAt oneTimes m) := by
      cases walkForecast net oneTimes (m + 1) k (bal + net + oneTimeAt oneTimes m) <;> rfl
    rw [hlast, ih]
    have hrange : ((List.range (k + 1)).map fun i => oneTimeAt oneTimes (m + i)).sum =
        oneTimeAt oneTimes m + ((List.range k).map fun i => oneTimeAt oneTimes (m + 1 + i)).sum := by
      rw [List.range_succ_eq_map, List.map_cons, List.sum_cons, List.map_map]
      have hfn : ((fun i => oneTimeAt oneTimes (m + i)) ∘ Nat.succ) =
          (fun i => oneTimeAt oneTimes (m + 1 + i)) := by
        funext i
        show oneTimeAt oneTimes (m + (i + 1)) = oneTimeAt oneTimes (m + 1 + i)
        congr 1
        omega
      rw [hfn]
      simp
    rw [hrange]
    have hmul : ((k + 1 : Nat) : Int) * net = (k : Int) * net + net := by
      have : ((k + 1 : Nat) : Int) = (k : Int) + 1 := by omega
      rw [this, Int.add_mul, Int.one_mul]
    rw [hmul]
    omega

/-- **Nothing lost between months (forecast conservation).** The final balance after `months` months
equals `start + months * monthlyNet recurring` plus the sum of every one-time flow in `1..months`. -/
theorem forecastProject_conservation (start : Int) (recurring : List Int)
    (oneTimes : List (Nat × Int)) (months : Nat) :
    (forecastProject start recurring oneTimes months).getLast?.getD start =
      start + (months : Int) * monthlyNet recurring +
        ((oneTimes.filter fun o => decide (1 ≤ o.1 ∧ o.1 ≤ months)).map Prod.snd).sum := by
  unfold forecastProject
  rw [walkForecast_last, sum_oneTimeAt_range]
  have heq : (fun o : Nat × Int => decide (1 ≤ o.1 ∧ o.1 < 1 + months)) =
      (fun o : Nat × Int => decide (1 ≤ o.1 ∧ o.1 ≤ months)) := by
    funext o
    by_cases h : 1 ≤ o.1 ∧ o.1 ≤ months
    · have h' : 1 ≤ o.1 ∧ o.1 < 1 + months := by omega
      simp [h, h']
    · have h' : ¬(1 ≤ o.1 ∧ o.1 < 1 + months) := by omega
      simp [h, h']
  rw [heq]

private theorem walkForecast_append (net : Int) (oneTimes : List (Nat × Int)) :
    ∀ m a b bal,
      walkForecast net oneTimes m (a + b) bal =
        walkForecast net oneTimes m a bal ++
        walkForecast net oneTimes (m + a) b ((walkForecast net oneTimes m a bal).getLast?.getD bal) := by
  intro m a
  induction a generalizing m with
  | zero => intro b bal; simp [walkForecast]
  | succ k ih =>
    intro b bal
    have heq : k + 1 + b = (k + b) + 1 := by omega
    rw [heq]
    simp only [walkForecast, List.cons_append]
    have hlast : ((bal + net + oneTimeAt oneTimes m) ::
        walkForecast net oneTimes (m + 1) k (bal + net + oneTimeAt oneTimes m)).getLast?.getD bal =
      (walkForecast net oneTimes (m + 1) k (bal + net + oneTimeAt oneTimes m)).getLast?.getD
        (bal + net + oneTimeAt oneTimes m) := by
      cases walkForecast net oneTimes (m + 1) k (bal + net + oneTimeAt oneTimes m) <;> rfl
    rw [hlast]
    have hm : m + 1 + k = m + (k + 1) := by omega
    rw [← hm]
    exact congrArg _ (ih (m + 1) b (bal + net + oneTimeAt oneTimes m))

/-- **Multi-month continuity.** Splitting an `a + b` month forecast into the first `a` months
followed by `b` months starting from month `a`'s closing balance produces the exact same curve. -/
theorem forecastProject_split (start : Int) (recurring : List Int) (oneTimes : List (Nat × Int))
    (a b : Nat) :
    forecastProject start recurring oneTimes (a + b) =
      forecastProject start recurring oneTimes a ++
      walkForecast (monthlyNet recurring) oneTimes (1 + a) b
        ((forecastProject start recurring oneTimes a).getLast?.getD start) :=
  walkForecast_append (monthlyNet recurring) oneTimes 1 a b start

/-! ### 3. Annual budget plan (`budgetplan.ScaleMonthlyIncome`, `Project`, `PerBudget`, `TotalUnique`) -/

/-- Scale a monthly income across calendar-month segments `(days, monthDays)`, rounding each segment
half away from zero (`budgetplan.ScaleMonthlyIncome`). -/
def scaleMonthlyIncome (monthly : Int) (segments : List (Nat × Nat)) : Int :=
  (segments.map fun s => round (monthly * (s.1 : Int)) s.2).sum

/-- **Full calendar months are exact.** Across `k` whole calendar months (`days = monthDays > 0`),
nothing is lost or gained to rounding: the total is exactly `k * monthly`. -/
theorem scaleMonthlyIncome_full_months (monthly : Int) (segments : List (Nat × Nat))
    (hfull : ∀ s ∈ segments, s.1 = s.2 ∧ 0 < s.2) :
    scaleMonthlyIncome monthly segments = (segments.length : Int) * monthly := by
  induction segments with
  | nil => simp [scaleMonthlyIncome]
  | cons s rest ih =>
    obtain ⟨heq, hpos⟩ := hfull s (by simp)
    have hrest := ih fun t ht => hfull t (by simp [ht])
    unfold scaleMonthlyIncome at hrest ⊢
    simp only [List.map_cons, List.sum_cons, List.length_cons]
    rw [heq, round_exact monthly s.2 hpos, hrest]
    have hcast : ((rest.length + 1 : Nat) : Int) = (rest.length : Int) + 1 := by omega
    rw [hcast, Int.add_mul, Int.one_mul]
    omega

/-- **Symmetry of income scaling.** -/
theorem scaleMonthlyIncome_neg (monthly : Int) (segments : List (Nat × Nat)) :
    scaleMonthlyIncome (-monthly) segments = -scaleMonthlyIncome monthly segments := by
  induction segments with
  | nil => simp [scaleMonthlyIncome]
  | cons s rest ih =>
    unfold scaleMonthlyIncome at ih ⊢
    simp only [List.map_cons, List.sum_cons]
    rw [Int.neg_mul, round_neg, ih]
    omega

/-- **Monotonicity of income scaling.** Higher monthly income never scales to a smaller estimate. -/
theorem scaleMonthlyIncome_mono {m1 m2 : Int} (h : m1 ≤ m2) (segments : List (Nat × Nat)) :
    scaleMonthlyIncome m1 segments ≤ scaleMonthlyIncome m2 segments := by
  induction segments with
  | nil => simp [scaleMonthlyIncome]
  | cons s rest ih =>
    unfold scaleMonthlyIncome at ih ⊢
    simp only [List.map_cons, List.sum_cons]
    have hmul : m1 * (s.1 : Int) ≤ m2 * (s.1 : Int) :=
      Int.mul_le_mul_of_nonneg_right h (Int.natCast_nonneg s.1)
    have hr := round_mono s.2 hmul
    omega

/-- **Splitting one calendar month loses at most 1 minor unit.** Prorating a month of `M` days into
two segments `d1 + d2 = M` sums to within 1 minor unit of `monthly`. -/
theorem scaleMonthlyIncome_split_month (monthly : Int) (d1 d2 M : Nat) (hM : 0 < M)
    (hsum : d1 + d2 = M) :
    monthly - 1 ≤ scaleMonthlyIncome monthly [(d1, M), (d2, M)] ∧
    scaleMonthlyIncome monthly [(d1, M), (d2, M)] ≤ monthly + 1 := by
  obtain ⟨u1, l1⟩ := round_accurate (monthly * (d1 : Int)) M hM
  obtain ⟨u2, l2⟩ := round_accurate (monthly * (d2 : Int)) M hM
  unfold scaleMonthlyIncome
  simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Int.add_zero]
  let r1 := round (monthly * (d1 : Int)) M
  let r2 := round (monthly * (d2 : Int)) M
  have hcast : (d1 : Int) + (d2 : Int) = (M : Int) := by omega
  have htot : monthly * (d1 : Int) + monthly * (d2 : Int) = monthly * (M : Int) := by
    rw [← Int.mul_add, hcast]
  have hmul : (r1 + r2 - monthly) * (M : Int) =
      (r1 * (M : Int) - monthly * (d1 : Int)) + (r2 * (M : Int) - monthly * (d2 : Int)) := by
    rw [Int.sub_mul, Int.add_mul, ← htot]
    omega
  have hhi : (r1 + r2 - monthly) * (M : Int) ≤ 1 * (M : Int) := by
    have : 2 * (r1 * (M : Int) - monthly * (d1 : Int)) ≤ (M : Int) := u1
    have : 2 * (r2 * (M : Int) - monthly * (d2 : Int)) ≤ (M : Int) := u2
    omega
  have hlo : (-1) * (M : Int) ≤ (r1 + r2 - monthly) * (M : Int) := by
    have : -(M : Int) ≤ 2 * (r1 * (M : Int) - monthly * (d1 : Int)) := l1
    have : -(M : Int) ≤ 2 * (r2 * (M : Int) - monthly * (d2 : Int)) := l2
    omega
  have hM' : (0 : Int) < (M : Int) := by omega
  have a := Int.le_of_mul_le_mul_right hhi hM'
  have b := Int.le_of_mul_le_mul_right hlo hM'
  show monthly - 1 ≤ r1 + r2 ∧ r1 + r2 ≤ monthly + 1
  omega

/-- Goal monthly schedule over `n` remaining months (`goalMonths` in `internal/budgetplan/projection.go`):
each month receives `min part lacks`, reducing `lacks` until the goal is reached. -/
def goalMonthsSchedule (part : Nat) : Nat → Nat → List Nat
  | 0, _ => []
  | n + 1, lacks =>
    let take := min part lacks
    take :: goalMonthsSchedule part n (lacks - take)

/-- **Goal schedule conservation.** Across `n` months, the goal receives `min (n * part) lacks`:
nothing is lost between months, and the goal is never over-funded beyond `lacks`. -/
theorem goalMonthsSchedule_sum (part n lacks : Nat) :
    (goalMonthsSchedule part n lacks).sum = min (n * part) lacks := by
  induction n generalizing lacks with
  | zero => simp [goalMonthsSchedule]
  | succ k ih =>
    simp only [goalMonthsSchedule, List.sum_cons, ih]
    have hmul : (k + 1) * part = part + k * part := by
      rw [Nat.succ_mul, Nat.add_comm]
    rw [hmul]
    omega

/-- Even split of a monthly goal amount across `count` linked budgets (`splitGoalMonths` in
`internal/budgetplan/projection.go`): remainders go to the earliest sorted budget IDs. -/
def splitGoal (amount count : Nat) : List Nat :=
  (List.range count).map fun i => amount / count + (if i < amount % count then 1 else 0)

/-- **Split conservation.** Splitting a goal across `count > 0` linked budgets preserves every cent. -/
theorem splitGoal_sum (amount count : Nat) (hc : 0 < count) :
    (splitGoal amount count).sum = amount := by
  have hrem : amount % count < count := Nat.mod_lt amount hc
  have hsum : ∀ k, k ≤ count →
      ((List.range k).map fun i => amount / count + (if i < amount % count then 1 else 0)).sum =
        k * (amount / count) + min k (amount % count) := by
    intro k hk
    induction k with
    | zero => simp
    | succ j ih =>
      rw [List.range_succ, List.map_append, List.sum_append, ih (by omega)]
      simp only [List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, Nat.add_zero]
      have hm : (j + 1) * (amount / count) = j * (amount / count) + amount / count := by
        rw [Nat.succ_mul]
      rw [hm]
      by_cases hlt : j < amount % count <;> simp [hlt] <;> omega
  unfold splitGoal
  rw [hsum count (Nat.le_refl count), Nat.min_eq_right (Nat.le_of_lt hrem)]
  exact Nat.div_add_mod amount count

/-- Remove duplicate IDs preserving first occurrence (matches `seen` map in `PerBudget`/`TotalUnique`). -/
def dedup : List Nat → List Nat
  | [] => []
  | x :: rest => x :: (dedup rest).filter (· != x)

/-- Projected total for one budget in one month (`PerBudget`): sums its unique covered categories
plus its direct budget-linked goal amount. -/
def perBudgetMonth (catProj budgetGoal : Nat → Int) (budgetID : Nat) (cats : List Nat) : Int :=
  ((dedup cats).map catProj).sum + budgetGoal budgetID

/-- Unique projected total across budgets in one month (`TotalUnique`): each covered category is
counted once across all budgets, plus each budget's direct goal amount. -/
def totalUniqueMonth (catProj budgetGoal : Nat → Int) (budgets : List (Nat × List Nat)) : Int :=
  ((dedup (budgets.flatMap Prod.snd)).map catProj).sum +
  (budgets.map fun b => budgetGoal b.1).sum

private theorem mem_dedup {x : Nat} {xs : List Nat} : x ∈ dedup xs ↔ x ∈ xs := by
  induction xs with
  | nil => simp [dedup]
  | cons y rest ih =>
    simp only [dedup, List.mem_cons, List.mem_filter, bne_iff_ne, ne_eq, ih]
    by_cases h : x = y
    · subst h; simp
    · simp [h]

private theorem dedup_nodup (xs : List Nat) : (dedup xs).Nodup := by
  induction xs with
  | nil => simp [dedup]
  | cons y rest ih =>
    simp [dedup, List.nodup_cons]
    exact ih.filter _

private theorem dedup_perm_of_same_mem {a b : List Nat} (h : ∀ x, x ∈ a ↔ x ∈ b) :
    (dedup a).Perm (dedup b) :=
  (List.perm_ext_iff_of_nodup (dedup_nodup a) (dedup_nodup b)).mpr fun x => by
    rw [mem_dedup, mem_dedup, h]

/-- **Category order independence.** Reordering or repeating categories inside a budget's cover set
does not change `perBudgetMonth` or `totalUniqueMonth`. -/
theorem perBudgetMonth_perm (catProj budgetGoal : Nat → Int) (budgetID : Nat)
    {c1 c2 : List Nat} (h : ∀ x, x ∈ c1 ↔ x ∈ c2) :
    perBudgetMonth catProj budgetGoal budgetID c1 = perBudgetMonth catProj budgetGoal budgetID c2 := by
  unfold perBudgetMonth
  rw [sum_perm ((dedup_perm_of_same_mem h).map catProj)]

private theorem dedup_append_disjoint (a b : List Nat) (hdisj : ∀ x, x ∈ a → x ∉ b) :
    (dedup (a ++ b)).Perm (dedup a ++ dedup b) := by
  have hnodup : (dedup a ++ dedup b).Nodup := by
    rw [List.nodup_append]
    refine ⟨dedup_nodup a, dedup_nodup b, ?_⟩
    intro x ha y hb heq
    subst heq
    exact hdisj x (mem_dedup.mp ha) (mem_dedup.mp hb)
  exact (List.perm_ext_iff_of_nodup (dedup_nodup (a ++ b)) hnodup).mpr fun x => by
    simp [mem_dedup]

/-- **Disjoint budgets tie out to the cent.** When two budgets cover disjoint category sets, their
`PerBudget` rows add up exactly to `TotalUnique`. -/
theorem perBudget_sum_eq_totalUnique_disjoint (catProj budgetGoal : Nat → Int)
    (b1 b2 : Nat) (c1 c2 : List Nat) (hdisj : ∀ x, x ∈ c1 → x ∉ c2) :
    perBudgetMonth catProj budgetGoal b1 c1 + perBudgetMonth catProj budgetGoal b2 c2 =
      totalUniqueMonth catProj budgetGoal [(b1, c1), (b2, c2)] := by
  unfold perBudgetMonth totalUniqueMonth
  simp only [List.flatMap_cons, List.flatMap_nil, List.append_nil, List.map_cons, List.map_nil,
    List.sum_cons, List.sum_nil, Int.add_zero]
  have hp := dedup_append_disjoint c1 c2 hdisj
  rw [sum_perm (hp.map catProj), List.map_append, List.sum_append]
  omega

private theorem sum_filter_le (f : Nat → Int) (hf : ∀ x, 0 ≤ f x) (p : Nat → Bool) (xs : List Nat) :
    ((xs.filter p).map f).sum ≤ (xs.map f).sum := by
  induction xs with
  | nil => simp
  | cons x rest ih =>
    have hx := hf x
    cases hp : p x
    · simp only [List.filter_cons, hp, Bool.false_eq_true, ↓reduceIte, List.map_cons, List.sum_cons]
      omega
    · simp only [List.filter_cons, hp, ↓reduceIte, List.map_cons, List.sum_cons]
      omega

private theorem dedup_append_le (f : Nat → Int) (hf : ∀ x, 0 ≤ f x) (a b : List Nat) :
    ((dedup (a ++ b)).map f).sum ≤ ((dedup a).map f).sum + ((dedup b).map f).sum := by
  have hsub : (dedup (a ++ b)).Perm (dedup a ++ (dedup b).filter (fun x => !a.contains x)) := by
    have hnodup : (dedup a ++ (dedup b).filter (fun x => !a.contains x)).Nodup := by
      rw [List.nodup_append]
      refine ⟨dedup_nodup a, (dedup_nodup b).filter _, ?_⟩
      intro x ha y hb heq
      subst heq
      simp only [List.mem_filter, Bool.not_eq_true', List.contains_eq_mem, decide_eq_false_iff_not] at hb
      exact hb.2 (mem_dedup.mp ha)
    exact (List.perm_ext_iff_of_nodup (dedup_nodup (a ++ b)) hnodup).mpr fun x => by
      simp only [mem_dedup, List.mem_append, List.mem_filter, Bool.not_eq_true',
        List.contains_eq_mem, decide_eq_false_iff_not]
      by_cases h : x ∈ a <;> simp [h]
  rw [sum_perm (hsub.map f), List.map_append, List.sum_append]
  have hle := sum_filter_le f hf (fun x => !a.contains x) (dedup b)
  omega

/-- **Overlapping budgets never double-count in `TotalUnique`.** When category projections are
non-negative (as in `budgetplan.Project`, where recurring outflows and goal contributions are
non-negative), `TotalUnique` never exceeds the sum of `PerBudget` rows. -/
theorem totalUnique_le_perBudget_sum (catProj budgetGoal : Nat → Int)
    (hnonneg : ∀ c, 0 ≤ catProj c) (budgets : List (Nat × List Nat)) :
    totalUniqueMonth catProj budgetGoal budgets ≤
      (budgets.map fun b => perBudgetMonth catProj budgetGoal b.1 b.2).sum := by
  induction budgets with
  | nil => simp [totalUniqueMonth, dedup]
  | cons b rest ih =>
    unfold totalUniqueMonth at ih ⊢
    simp only [List.flatMap_cons, List.map_cons, List.sum_cons]
    have hle := dedup_append_le catProj hnonneg b.2 (rest.flatMap Prod.snd)
    have hpb : perBudgetMonth catProj budgetGoal b.1 b.2 =
        ((dedup b.2).map catProj).sum + budgetGoal b.1 := rfl
    rw [hpb]
    omega

end CashFlux.Projections
