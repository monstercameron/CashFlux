/-
SPDX-License-Identifier: MIT

Age of Money (FIFO lot matching, window dollar-weighted average age, and equivalence between
the int64 fast rounding path and the big.Int rounding path).
Go: agemoney.Compute (internal/agemoney/agemoney.go) and weightedAmount.rounded
    (internal/agemoney/weighted.go).
-/
import CashFlux.Rounding

namespace CashFlux.AgeOfMoney

/-! ### Fast path vs big.Int rounding equivalence (`weighted.go`) -/

/-- Fast-path int64 rounding without overflow on `w + m/2`.
Mirrors the `sum.wide == nil` branch of `weightedAmount.rounded`. -/
def roundedFast (w m : Nat) : Nat :=
  let q := w / m
  let r := w % m
  if r ≥ m - m / 2 then q + 1 else q

/-- Wide `big.Int` rounding path `(w + m/2) / m`.
Mirrors the `sum.wide != nil` branch of `weightedAmount.rounded`. -/
def roundedBig (w m : Nat) : Nat :=
  (w + m / 2) / m

/-- **The fast path rounds identically to the `big.Int` path** for every non-negative weighted
sum `w` and every positive denominator `m` (both even and odd). -/
theorem roundedFast_eq_roundedBig (w m : Nat) (hm : 0 < m) :
    roundedFast w m = roundedBig w m := by
  unfold roundedFast roundedBig
  dsimp only
  have hdm := Nat.div_add_mod w m
  have hrm := Nat.mod_lt w hm
  have hhalf : m / 2 < m := Nat.div_lt_self hm (by omega)
  have hdecomp : w + m / 2 = w % m + m / 2 + w / m * m := by
    rw [Nat.mul_comm (w / m) m]; omega
  rw [hdecomp, Nat.add_mul_div_right _ _ hm]
  by_cases hge : w % m ≥ m - m / 2
  · rw [ite_eq_left hge]
    have h1 : m ≤ w % m + m / 2 := by omega
    have h2 : w % m + m / 2 < 2 * m := by omega
    have hdiv : (w % m + m / 2) / m = 1 := by
      have hlo := Nat.div_le_div_right (c := m) h1
      rw [Nat.div_self hm] at hlo
      have hhi : (w % m + m / 2) / m < 2 := (Nat.div_lt_iff_lt_mul hm).mpr (by omega)
      omega
    omega
  · rw [ite_eq_right hge]
    have hlt : w % m + m / 2 < m := by omega
    rw [Nat.div_eq_of_lt hlt]
    omega

/-- **Both rounding paths equal exact half-away-from-zero rounding (`roundNat`).** -/
theorem roundedBig_eq_roundNat (w m : Nat) :
    roundedBig w m = roundNat w m := by
  unfold roundedBig roundNat
  have h2m : 2 * m = m * 2 := Nat.mul_comm 2 m
  have heq : (2 * w + m) / (2 * m) = ((2 * w + m) / 2) / m := by
    rw [Nat.div_div_eq_div_mul, h2m]
  rw [heq]
  have hnum : (2 * w + m) / 2 = w + m / 2 := by omega
  rw [hnum]

/-- **Weighted-mean upper bound.** If `w ≤ M * m` (`m > 0`), then the rounded average is `≤ M`. -/
theorem roundedBig_le_bound (w m M : Nat) (hm : 0 < m) (h : w ≤ M * m) :
    roundedBig w m ≤ M := by
  unfold roundedBig
  have hhalf : m / 2 < m := Nat.div_lt_self hm (by omega)
  have hlt : w + m / 2 < (M + 1) * m := by
    rw [Nat.add_mul, Nat.one_mul]; omega
  have hdiv : (w + m / 2) / m < M + 1 := (Nat.div_lt_iff_lt_mul hm).mpr hlt
  omega

/-- **Exact constant-age identity.** If every unit has age `a`, the rounded average is `a`. -/
theorem roundedBig_exact (a m : Nat) (hm : 0 < m) :
    roundedBig (a * m) m = a := by
  unfold roundedBig
  have hhalf : m / 2 < m := Nat.div_lt_self hm (by omega)
  rw [Nat.add_comm, Nat.add_mul_div_right _ _ hm, Nat.div_eq_of_lt hhalf]
  omega

/-! ### FIFO lot queue and outflow matching (`agemoney.go`) -/

/-- A parcel of unspent income sitting in the FIFO queue (`agemoney.lot`). -/
structure Lot where
  day : Int
  remaining : Nat
  deriving DecidableEq, Repr

/-- One time-ordered cash movement in base minor units (`agemoney.Flow`).
Positive = inflow, negative = outflow, zero = ignored. -/
structure Flow where
  day : Int
  amount : Int
  deriving DecidableEq, Repr

/-- One aged outflow record (`agemoney.spend`). -/
structure Spend where
  day : Int
  matched : Nat
  weighted : Nat
  unmatched : Bool
  deriving DecidableEq, Repr

/-- Total remaining minor units across a FIFO lot queue. -/
def lotsTotal (lots : List Lot) : Nat :=
  (lots.map Lot.remaining).sum

/-- Total positive inflows across a list of flows. -/
def inflowsTotal (flows : List Flow) : Nat :=
  (flows.map fun f => if 0 < f.amount then f.amount.toNat else 0).sum

/-- Age in whole days of a dollar earned on `lotDay` and spent on `spendDay`, clamped to
`[0, maxAge]`. Mirrors the age clamping in `agemoney.Compute`. -/
def clampedAge (spendDay lotDay : Int) (maxAge : Nat) : Nat :=
  if spendDay ≤ lotDay then 0 else min maxAge (spendDay - lotDay).toNat

theorem clampedAge_le_maxAge (spendDay lotDay : Int) (maxAge : Nat) :
    clampedAge spendDay lotDay maxAge ≤ maxAge := by
  unfold clampedAge
  split
  · exact Nat.zero_le _
  · exact Nat.min_le_left ..

theorem clampedAge_anti_lotDay (spendDay : Int) {d1 d2 : Int} (maxAge : Nat) (h : d1 ≤ d2) :
    clampedAge spendDay d2 maxAge ≤ clampedAge spendDay d1 maxAge := by
  unfold clampedAge
  split
  · exact Nat.zero_le _
  · split
    · omega
    · omega

/-- Consume `need` minor units from the front of the FIFO lot queue `lots`.
Returns `(remainingLots, matched, weighted, unmatched)`.
Mirrors the inner `for need > 0 && head < len(lots)` loop of `agemoney.Compute`. -/
def consumeLots (spendDay : Int) (maxAge : Nat) :
    Nat → List Lot → List Lot × Nat × Nat × Bool
  | 0, lots => (lots, 0, 0, false)
  | _ + 1, [] => ([], 0, 0, true)
  | n + 1, l :: rest =>
    let need := n + 1
    let take := min need l.remaining
    let age := clampedAge spendDay l.day maxAge
    let w := take * age
    if l.remaining ≤ need then
      let (lots', m', w', u') := consumeLots spendDay maxAge (need - l.remaining) rest
      (lots', l.remaining + m', l.remaining * age + w', u')
    else
      ({ l with remaining := l.remaining - need } :: rest, need, w, false)

/-- **FIFO property (head-first consumption).**
1. If the oldest lot covers `need` strictly (`need < l.remaining`), only the oldest lot is reduced
   and every newer lot in `rest` is untouched.
2. If the oldest lot is completely exhausted (`l.remaining ≤ need`), it is removed before any
   newer lot in `rest` is touched. -/
theorem consumeLots_fifo (spendDay : Int) (maxAge need : Nat) (l : Lot) (rest : List Lot)
    (hpos : 0 < need) :
    (need < l.remaining →
      consumeLots spendDay maxAge need (l :: rest) =
      ({ l with remaining := l.remaining - need } :: rest,
        need, need * clampedAge spendDay l.day maxAge, false)) ∧
    (l.remaining ≤ need →
      let (lots', m', w', u') := consumeLots spendDay maxAge (need - l.remaining) rest
      consumeLots spendDay maxAge need (l :: rest) =
      (lots', l.remaining + m', l.remaining * clampedAge spendDay l.day maxAge + w', u')) := by
  cases need with
  | zero => omega
  | succ n =>
    constructor
    · intro hlt
      unfold consumeLots
      dsimp only
      rw [ite_eq_right (by omega), Nat.min_eq_left (by omega)]
    · intro hle
      dsimp only
      conv => lhs; unfold consumeLots
      dsimp only
      rw [ite_eq_left hle]

/-- **Single-outflow conservation and matching bounds.**
1. `matched + lotsTotal(after) = lotsTotal(before)`
2. `matched ≤ need`
3. `unmatched = false ↔ need ≤ lotsTotal(before)`
4. `unmatched = false → matched = need`. -/
theorem consumeLots_conserves (spendDay : Int) (maxAge : Nat) (lots : List Lot) (need : Nat) :
    let (lots', matched, _, unmatched) := consumeLots spendDay maxAge need lots
    matched + lotsTotal lots' = lotsTotal lots ∧
    matched ≤ need ∧
    (unmatched = false ↔ need ≤ lotsTotal lots) ∧
    (unmatched = false → matched = need) := by
  induction lots generalizing need with
  | nil =>
    cases need with
    | zero => simp [consumeLots, lotsTotal]
    | succ n => simp [consumeLots, lotsTotal]
  | cons l rest ih =>
    cases need with
    | zero => simp [consumeLots, lotsTotal]
    | succ n =>
      unfold consumeLots
      dsimp only
      by_cases hle : l.remaining ≤ n + 1
      · rw [ite_eq_left hle]
        have hsub := ih (n + 1 - l.remaining)
        generalize consumeLots spendDay maxAge (n + 1 - l.remaining) rest = r at hsub ⊢
        rcases r with ⟨lots', m', w', u'⟩
        obtain ⟨h1, h2, h3, h4⟩ := hsub
        simp only [lotsTotal, List.map_cons, List.sum_cons] at h1 h3 ⊢
        refine ⟨by omega, by omega, ?_, fun hu => ?_⟩
        · constructor <;> intro hc
          · have := h3.mp hc; omega
          · exact h3.mpr (by omega)
        · have := h4 hu; omega
      · rw [ite_eq_right hle]
        dsimp only
        simp only [lotsTotal, List.map_cons, List.sum_cons]
        exact ⟨by omega, by omega, ⟨fun _ => by omega, fun _ => trivial⟩, fun _ => trivial⟩

/-- **Single-outflow weighted-age bound.** If every lot in `lots` has clamped age at most `M`,
then `weighted ≤ matched * M`. -/
theorem consumeLots_weighted_le (spendDay : Int) (maxAge M : Nat) (lots : List Lot) (need : Nat)
    (hbound : ∀ l ∈ lots, clampedAge spendDay l.day maxAge ≤ M) :
    let (_, matched, weighted, _) := consumeLots spendDay maxAge need lots
    weighted ≤ matched * M := by
  induction lots generalizing need with
  | nil =>
    cases need <;> simp [consumeLots]
  | cons l rest ih =>
    cases need with
    | zero => simp [consumeLots]
    | succ n =>
      have hl : clampedAge spendDay l.day maxAge ≤ M := hbound l (by simp)
      have hr : ∀ x ∈ rest, clampedAge spendDay x.day maxAge ≤ M := fun x hx => hbound x (by simp [hx])
      unfold consumeLots
      dsimp only
      by_cases hle : l.remaining ≤ n + 1
      · rw [ite_eq_left hle]
        have hsub := ih (n + 1 - l.remaining) hr
        generalize consumeLots spendDay maxAge (n + 1 - l.remaining) rest = r at hsub ⊢
        rcases r with ⟨lots', m', w', u'⟩
        dsimp only at hsub ⊢
        have hmul : l.remaining * clampedAge spendDay l.day maxAge ≤ l.remaining * M :=
          Nat.mul_le_mul_left l.remaining hl
        rw [Nat.add_mul]
        omega
      · rw [ite_eq_right hle]
        dsimp only
        rw [Nat.min_eq_left (by omega)]
        exact Nat.mul_le_mul_left (n + 1) hl

/-- Remaining lots stay a subset of the original lot dates (needed for oldest-age bounds). -/
private theorem consumeLots_dates_subset (spendDay : Int) (maxAge : Nat)
    (lots : List Lot) (need : Nat) (minDay : Int)
    (hall : ∀ l ∈ lots, minDay ≤ l.day) :
    ∀ l ∈ (consumeLots spendDay maxAge need lots).1, minDay ≤ l.day := by
  induction lots generalizing need with
  | nil =>
    cases need <;> simp [consumeLots]
  | cons l rest ih =>
    cases need with
    | zero => simpa [consumeLots] using hall
    | succ n =>
      unfold consumeLots
      dsimp only
      by_cases hle : l.remaining ≤ n + 1
      · rw [ite_eq_left hle]
        exact ih (n + 1 - l.remaining) (fun x hx => hall x (by simp [hx]))
      · rw [ite_eq_right hle]
        intro x hx
        rcases List.mem_cons.mp hx with rfl | hmem
        · exact hall l (by simp)
        · exact hall x (by simp [hmem])

/-- State threaded through `Compute`'s single pass over time-ordered flows. -/
structure WalkState where
  lots : List Lot
  spendsRev : List Spend
  deriving DecidableEq, Repr

/-- Process one flow (positive = append lot, negative = FIFO consume, zero = ignore). -/
def stepFlow (maxAge : Nat) (st : WalkState) (f : Flow) : WalkState :=
  if 0 < f.amount then
    { st with lots := st.lots ++ [⟨f.day, f.amount.toNat⟩] }
  else if f.amount < 0 then
    let (lots', matched, weighted, unmatched) := consumeLots f.day maxAge f.amount.natAbs st.lots
    { lots := lots', spendsRev := ⟨f.day, matched, weighted, unmatched⟩ :: st.spendsRev }
  else
    st

/-- Walk all flows from an initial empty queue. -/
def walkFlows (maxAge : Nat) (flows : List Flow) : WalkState :=
  flows.foldl (stepFlow maxAge) ⟨[], []⟩

/-- Total matched spending across a list of spend records. -/
def spendsMatched (spends : List Spend) : Nat :=
  (spends.map Spend.matched).sum

private theorem lotsTotal_append (a b : List Lot) :
    lotsTotal (a ++ b) = lotsTotal a + lotsTotal b := by
  unfold lotsTotal
  rw [List.map_append, List.sum_append]

private theorem walkFlows_invariants (maxAge : Nat) (flows : List Flow) (init : WalkState)
    (minDay maxDay : Int)
    (hinitDates : ∀ l ∈ init.lots, minDay ≤ l.day)
    (hflowDates : ∀ f ∈ flows, minDay ≤ f.day ∧ f.day ≤ maxDay)
    (hinitW : ∀ s ∈ init.spendsRev, s.weighted ≤ s.matched * clampedAge maxDay minDay maxAge) :
    let fin := flows.foldl (stepFlow maxAge) init
    spendsMatched fin.spendsRev + lotsTotal fin.lots =
      spendsMatched init.spendsRev + lotsTotal init.lots + inflowsTotal flows ∧
    (∀ l ∈ fin.lots, minDay ≤ l.day) ∧
    (∀ s ∈ fin.spendsRev, s.weighted ≤ s.matched * clampedAge maxDay minDay maxAge) := by
  induction flows generalizing init with
  | nil =>
    exact ⟨by simp [inflowsTotal], hinitDates, hinitW⟩
  | cons f rest ih =>
    have hf := hflowDates f (by simp)
    have hrest : ∀ x ∈ rest, minDay ≤ x.day ∧ x.day ≤ maxDay :=
      fun x hx => hflowDates x (List.mem_cons_of_mem f hx)
    simp only [List.foldl_cons]
    have hstep :
        spendsMatched (stepFlow maxAge init f).spendsRev + lotsTotal (stepFlow maxAge init f).lots =
          spendsMatched init.spendsRev + lotsTotal init.lots + (if 0 < f.amount then f.amount.toNat else 0) ∧
        (∀ l ∈ (stepFlow maxAge init f).lots, minDay ≤ l.day) ∧
        (∀ s ∈ (stepFlow maxAge init f).spendsRev, s.weighted ≤ s.matched * clampedAge maxDay minDay maxAge) := by
      unfold stepFlow
      by_cases hpos : 0 < f.amount
      · rw [ite_eq_left hpos, ite_eq_left hpos]
        dsimp only
        rw [lotsTotal_append]
        refine ⟨by simp [lotsTotal]; omega, ?_, hinitW⟩
        intro l hl
        rcases List.mem_append.mp hl with h1 | h2
        · exact hinitDates l h1
        · simp only [List.mem_singleton] at h2; subst h2; exact hf.1
      · rw [ite_eq_right hpos, ite_eq_right hpos]
        by_cases hneg : f.amount < 0
        · rw [ite_eq_left hneg]
          dsimp only
          have hcons := consumeLots_conserves f.day maxAge init.lots f.amount.natAbs
          have hdates := consumeLots_dates_subset f.day maxAge init.lots f.amount.natAbs minDay hinitDates
          have hbound : ∀ l ∈ init.lots, clampedAge f.day l.day maxAge ≤ clampedAge maxDay minDay maxAge := by
            intro l hl
            have hld := hinitDates l hl
            unfold clampedAge
            split
            · exact Nat.zero_le _
            · split <;> omega
          have hw := consumeLots_weighted_le f.day maxAge (clampedAge maxDay minDay maxAge)
              init.lots f.amount.natAbs hbound
          generalize hc : consumeLots f.day maxAge f.amount.natAbs init.lots = r at hcons hdates hw ⊢
          rcases r with ⟨lots', m', w', u'⟩
          dsimp only at hcons hdates hw ⊢
          refine ⟨?_, hdates, ?_⟩
          · unfold spendsMatched
            simp only [List.map_cons, List.sum_cons]
            have := hcons.1
            unfold spendsMatched at *
            omega
          · intro s hs
            rcases List.mem_cons.mp hs with rfl | hmem
            · exact hw
            · exact hinitW s hmem
        · rw [ite_eq_right hneg]
          exact ⟨by omega, hinitDates, hinitW⟩
    obtain ⟨h1, h2, h3⟩ := ih (stepFlow maxAge init f) hstep.2.1 hrest hstep.2.2
    refine ⟨?_, h2, h3⟩
    unfold inflowsTotal at h1 ⊢
    simp only [List.map_cons, List.sum_cons]
    omega

/-- **Ledger-wide FIFO conservation.** Across any sequence of inflows and outflows,
`totalMatched + remainingLots = totalInflows`, to the cent. -/
theorem walkFlows_conserves (maxAge : Nat) (flows : List Flow) :
    let fin := walkFlows maxAge flows
    spendsMatched fin.spendsRev + lotsTotal fin.lots = inflowsTotal flows := by
  -- Pick trivial day bounds covering all flows so we can reuse `walkFlows_invariants`.
  let minDay : Int := flows.foldl (fun acc f => min acc f.day) 0
  let maxDay : Int := flows.foldl (fun acc f => max acc f.day) 0
  have hmin : ∀ (l : List Flow) (init : Int),
      l.foldl (fun acc f => min acc f.day) init ≤ init ∧
      ∀ f ∈ l, l.foldl (fun acc f => min acc f.day) init ≤ f.day := by
    intro l
    induction l with
    | nil => intro init; exact ⟨Int.le_refl _, fun _ h => by simp at h⟩
    | cons x xs ih =>
      intro init
      obtain ⟨h1, h2⟩ := ih (min init x.day)
      refine ⟨by simp only [List.foldl_cons]; omega, fun f hf => ?_⟩
      simp only [List.foldl_cons]
      rcases List.mem_cons.mp hf with rfl | hmem
      · omega
      · exact h2 f hmem
  have hmax : ∀ (l : List Flow) (init : Int),
      init ≤ l.foldl (fun acc f => max acc f.day) init ∧
      ∀ f ∈ l, f.day ≤ l.foldl (fun acc f => max acc f.day) init := by
    intro l
    induction l with
    | nil => intro init; exact ⟨Int.le_refl _, fun _ h => by simp at h⟩
    | cons x xs ih =>
      intro init
      obtain ⟨h1, h2⟩ := ih (max init x.day)
      refine ⟨by simp only [List.foldl_cons]; omega, fun f hf => ?_⟩
      simp only [List.foldl_cons]
      rcases List.mem_cons.mp hf with rfl | hmem
      · omega
      · exact h2 f hmem
  have hdates : ∀ f ∈ flows, minDay ≤ f.day ∧ f.day ≤ maxDay :=
    fun f hf => ⟨(hmin flows 0).2 f hf, (hmax flows 0).2 f hf⟩
  have hinv := (walkFlows_invariants maxAge flows ⟨[], []⟩ minDay maxDay
    (fun _ h => by simp at h) hdates (fun _ h => by simp at h)).1
  unfold walkFlows
  simp only [spendsMatched, lotsTotal, List.map_nil, List.sum_nil, Nat.zero_add] at hinv
  exact hinv

/-- **Zero-amount flows are completely ignored** (transfers netted to zero upstream cannot perturb
the FIFO queue or aged spend records). -/
theorem stepFlow_zero (maxAge : Nat) (st : WalkState) (day : Int) :
    stepFlow maxAge st ⟨day, 0⟩ = st := by
  simp [stepFlow]

/-! ### Trailing-window aggregation and final `Compute` result -/

/-- Final output of `agemoney.Compute`. -/
structure Result where
  days : Nat
  ready : Bool
  totalAged : Nat
  windowCount : Nat
  capped : Bool
  deriving DecidableEq, Repr

/-- Window sum of `(matched, weighted, allMatched)`. -/
def sumWindow : List Spend → Nat × Nat × Bool
  | [] => (0, 0, true)
  | s :: rest =>
    let (m, w, ok) := sumWindow rest
    (s.matched + m, s.weighted + w, (!s.unmatched) && ok)

/-- Compute Age of Money from time-ordered flows. Mirrors `agemoney.Compute` with positive
`window` and `maxAge` (defaults applied at entry: 10 and 365). -/
def compute (flows : List Flow) (window maxAge : Nat) : Result :=
  let effWin := if window = 0 then 10 else window
  let effMax := if maxAge = 0 then 365 else maxAge
  let fin := walkFlows effMax flows
  let spends := fin.spendsRev.reverse
  if spends.isEmpty then
    ⟨0, false, 0, 0, false⟩
  else
    let win := spends.drop (spends.length - effWin)
    let (totMatched, totWeighted, allMatched) := sumWindow win
    if !allMatched || totMatched = 0 then
      ⟨0, false, totMatched, win.length, false⟩
    else
      let raw := roundedFast totWeighted totMatched
      if raw ≥ effMax then
        ⟨effMax, true, totMatched, win.length, true⟩
      else
        ⟨raw, true, totMatched, win.length, false⟩

private theorem sumWindow_weighted_le (win : List Spend) (M : Nat)
    (h : ∀ s ∈ win, s.weighted ≤ s.matched * M) :
    let (m, w, _) := sumWindow win
    w ≤ m * M := by
  induction win with
  | nil => simp [sumWindow]
  | cons s rest ih =>
    have hs := h s (by simp)
    have hr := ih (fun x hx => h x (by simp [hx]))
    unfold sumWindow
    generalize sumWindow rest = r at hr ⊢
    rcases r with ⟨m, w, ok⟩
    dsimp only at hr ⊢
    rw [Nat.add_mul]
    omega

private theorem mem_drop {α : Type} {l : List α} {n : Nat} {x : α} (h : x ∈ l.drop n) : x ∈ l := by
  induction l generalizing n with
  | nil => simp at h
  | cons a as ih =>
    cases n with
    | zero => simpa using h
    | succ k =>
      simp only [List.drop_succ_cons] at h
      exact List.mem_cons_of_mem a (ih h)

/-- **The reported average always lies between `0` and the oldest possible age** (and never
exceeds `maxAge`). Whenever every flow falls in `[minDay, maxDay]`, `compute` yields
`0 ≤ res.days ≤ clampedAge maxDay minDay effMax ≤ effMax`, and `res.capped = true ↔ res.days = effMax`
when `res.ready = true`. -/
theorem compute_days_between_zero_and_oldest (flows : List Flow) (window maxAge : Nat)
    (minDay maxDay : Int) (hdates : ∀ f ∈ flows, minDay ≤ f.day ∧ f.day ≤ maxDay) :
    let effMax := if maxAge = 0 then 365 else maxAge
    let res := compute flows window maxAge
    res.days ≤ clampedAge maxDay minDay effMax ∧
    res.days ≤ effMax ∧
    (res.ready = true → (res.capped = true ↔ res.days = effMax)) := by
  let effWin := if window = 0 then 10 else window
  let effMax := if maxAge = 0 then 365 else maxAge
  have hinv := (walkFlows_invariants effMax flows ⟨[], []⟩ minDay maxDay
    (fun _ h => by simp at h) hdates (fun _ h => by simp at h)).2.2
  have hcapLe : clampedAge maxDay minDay effMax ≤ effMax := clampedAge_le_maxAge maxDay minDay effMax
  unfold compute
  dsimp only
  by_cases hemp : (walkFlows effMax flows).spendsRev.reverse.isEmpty = true
  · rw [ite_eq_left hemp]
    dsimp only
    exact ⟨Nat.zero_le _, Nat.zero_le _, fun h => Bool.noConfusion h⟩
  · rw [ite_eq_right hemp]
    have hwinBound : ∀ s ∈ (walkFlows effMax flows).spendsRev.reverse.drop
        ((walkFlows effMax flows).spendsRev.reverse.length - effWin),
        s.weighted ≤ s.matched * clampedAge maxDay minDay effMax := by
      intro s hs
      have hmem := List.mem_reverse.mp (mem_drop hs)
      exact hinv s hmem
    have hsw := sumWindow_weighted_le _ (clampedAge maxDay minDay effMax) hwinBound
    generalize hsum : sumWindow ((walkFlows effMax flows).spendsRev.reverse.drop
        ((walkFlows effMax flows).spendsRev.reverse.length - effWin)) = r at hsw ⊢
    rcases r with ⟨totM, totW, ok⟩
    dsimp only at hsw ⊢
    by_cases hnot : ((!ok || decide (totM = 0)) = true)
    · rw [ite_eq_left hnot]
      dsimp only
      exact ⟨Nat.zero_le _, Nat.zero_le _, fun h => Bool.noConfusion h⟩
    · rw [ite_eq_right hnot]
      have hmPos : 0 < totM := by
        cases ok
        · simp at hnot
        · simp only [Bool.not_true, Bool.false_or, decide_eq_true_eq] at hnot; omega
      have hfastEq : roundedFast totW totM = roundedBig totW totM :=
        roundedFast_eq_roundedBig totW totM hmPos
      have hleOld : roundedFast totW totM ≤ clampedAge maxDay minDay effMax := by
        rw [hfastEq]
        exact roundedBig_le_bound totW totM (clampedAge maxDay minDay effMax) hmPos
          (by rw [Nat.mul_comm]; exact hsw)
      by_cases hge : roundedFast totW totM ≥ effMax
      · rw [ite_eq_left hge]
        dsimp only [effMax] at hleOld hge ⊢
        exact ⟨by omega, Nat.le_refl _, fun _ => ⟨fun _ => rfl, fun _ => rfl⟩⟩
      · rw [ite_eq_right hge]
        dsimp only [effMax] at hleOld hge ⊢
        refine ⟨hleOld, by omega, fun _ => ⟨fun h => Bool.noConfusion h, fun heq => by omega⟩⟩

end CashFlux.AgeOfMoney
