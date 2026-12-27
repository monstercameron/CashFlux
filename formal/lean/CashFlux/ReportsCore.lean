/-
SPDX-License-Identifier: MIT

Core reporting arithmetic in internal/reports:
- AllocatePer100Checked, Per100Checked, PositiveSavingsPer100, TrimTargets (annual.go)
- EstimateRunway, MonthlyAveragesChecked (runway.go)
- InvestmentPerformanceChecked (investperf.go)
- CostOfMoney (costs.go)
- DeductibleTotals (deductible.go)
- YearTax (yeartax.go)
- RollUpByParentChecked (rollup.go)

Imports CashFlux.ReportView for `truncDiv` without repeating any definitions from it.
-/
import CashFlux.Rounding
import CashFlux.Allocation
import CashFlux.ReportView

namespace CashFlux.ReportsCore

open CashFlux CashFlux.Allocation CashFlux.ReportView

/-! ### Shared helpers -/

/-- Exact magnitude of a signed integer. -/
def absInt (x : Int) : Int := (x.natAbs : Int)

theorem absInt_nonneg (x : Int) : 0 ≤ absInt x := Int.natCast_nonneg _

theorem truncDiv_nonneg_eq (n : Int) (d : Nat) (hn : 0 ≤ n) :
    truncDiv n d = ((n.natAbs / d : Nat) : Int) := by
  unfold truncDiv
  rw [ite_eq_right (by omega)]

theorem truncDiv_bounds_nonneg (n : Int) (d : Nat) (hn : 0 ≤ n) (hd : 0 < d) :
    truncDiv n d * d ≤ n ∧ n < (truncDiv n d + 1) * d := by
  rw [truncDiv_nonneg_eq n d hn]
  have hdm := Nat.div_add_mod n.natAbs d
  have hlt := Nat.mod_lt n.natAbs hd
  have hna : (n.natAbs : Int) = n := by omega
  have hmul : ((n.natAbs / d : Nat) : Int) * (d : Int) = ((d * (n.natAbs / d) : Nat) : Int) := by
    rw [Int.natCast_mul, Int.mul_comm]
  rw [Int.add_mul, Int.one_mul, hmul]
  constructor <;> omega

theorem truncDiv_bounds_signed (n : Int) (d : Nat) (hd : 0 < d) :
    truncDiv n d * d - n < (d : Int) ∧ -(d : Int) < truncDiv n d * d - n := by
  have hdm := Nat.div_add_mod n.natAbs d
  have hlt := Nat.mod_lt n.natAbs hd
  unfold truncDiv
  split
  · have hna : (n.natAbs : Int) = -n := by omega
    have hmul : (-((n.natAbs / d : Nat) : Int)) * (d : Int) = -((d * (n.natAbs / d) : Nat) : Int) := by
      rw [Int.neg_mul, Int.natCast_mul, Int.mul_comm]
    rw [hmul]
    constructor <;> omega
  · have hna : (n.natAbs : Int) = n := by omega
    have hmul : ((n.natAbs / d : Nat) : Int) * (d : Int) = ((d * (n.natAbs / d) : Nat) : Int) := by
      rw [Int.natCast_mul, Int.mul_comm]
    rw [hmul]
    constructor <;> omega

theorem truncDiv_neg (n : Int) (d : Nat) : truncDiv (-n) d = -truncDiv n d := by
  unfold truncDiv
  rw [Int.natAbs_neg]
  rcases Int.lt_trichotomy n 0 with h | rfl | h
  · rw [ite_eq_right (by omega), ite_eq_left h]; omega
  · simp
  · rw [ite_eq_left (by omega), ite_eq_right (by omega)]

/-- Inserts a string into a sorted deduplicated list. -/
def insertSortedStr (s : String) : List String → List String
  | [] => [s]
  | x :: xs =>
    if s == x then x :: xs
    else if s < x then s :: x :: xs
    else x :: insertSortedStr s xs

theorem mem_insertSortedStr (s t : String) (xs : List String) :
    t ∈ insertSortedStr s xs ↔ t = s ∨ t ∈ xs := by
  induction xs with
  | nil => simp [insertSortedStr]
  | cons x rest ih =>
    unfold insertSortedStr
    by_cases h1 : s == x
    · have heq : s = x := beq_iff_eq.mp h1
      subst heq
      simp only [beq_self_eq_true, ↓reduceIte, List.mem_cons]
      constructor
      · intro h; exact Or.inr h
      · rintro (rfl | h); exact Or.inl rfl; exact h
    · simp only [h1, Bool.false_eq_true, ↓reduceIte]
      by_cases h2 : s < x
      · simp only [h2, ↓reduceIte, List.mem_cons]
      · simp only [h2, ↓reduceIte, List.mem_cons, ih]
        constructor
        · rintro (rfl | rfl | h)
          · exact Or.inr (Or.inl rfl)
          · exact Or.inl rfl
          · exact Or.inr (Or.inr h)
        · rintro (rfl | rfl | h)
          · exact Or.inr (Or.inl rfl)
          · exact Or.inl rfl
          · exact Or.inr (Or.inr h)

/-! ### 1–3. Per-100 income breakdown (`Per100Checked`, `PositiveSavingsPer100`, `AllocatePer100Checked`) -/

/-- One row in the per-$100 breakdown table (`reports.Per100Row`). -/
structure Per100Row where
  categoryID : String
  amountMinor : Int
  per100 : Int
  tenths : Int
  deriving DecidableEq, Repr

/-- Splits a non-negative tenths count into `(whole, tenths)`. -/
def splitTenths (scaled : Int) : Int × Int :=
  (truncDiv scaled 10, scaled - truncDiv scaled 10 * 10)

/-- Splits allocated units according to `decimals`: `decimals == 0` yields whole units with `0`
tenths; `decimals > 0` splits tenths into `(units / 10, units % 10)`. -/
def splitShare (decimals : Nat) (units : Int) : Int × Int :=
  if decimals = 0 then (units, 0) else splitTenths units

theorem splitTenths_recombines (scaled : Int) :
    (splitTenths scaled).1 * 10 + (splitTenths scaled).2 = scaled := by
  unfold splitTenths; dsimp only; omega

theorem splitTenths_bounds (scaled : Int) (hs : 0 ≤ scaled) :
    0 ≤ (splitTenths scaled).2 ∧ (splitTenths scaled).2 < 10 := by
  have hb := truncDiv_bounds_nonneg scaled 10 hs (by decide)
  unfold splitTenths; dsimp only; omega

/-- Folds input `(categoryID, signedAmount)` rows into top `n` by original index plus a collapsed
remainder sum, skipping zero amounts. Mirrors the fold loop in `Per100Checked` and
`AllocatePer100Checked`. -/
def foldTopN (n : Nat) : Nat → List (String × Int) → List (String × Int) × Int
  | _, [] => ([], 0)
  | idx, (cid, amt) :: rest =>
    let a := absInt amt
    let (top, rem) := foldTopN n (idx + 1) rest
    if a = 0 then (top, rem)
    else if idx < n then ((cid, a) :: top, rem)
    else (top, a + rem)

/-- Collapsed category list: top `n` non-zero rows followed by `("", restMinor)` when `restMinor > 0`. -/
def collapsedCats (rows : List (String × Int)) (n : Nat) : List (String × Int) :=
  let (top, rem) := foldTopN n 0 rows
  if 0 < rem then top ++ [("", rem)] else top

private theorem foldTopN_conserves (n idx : Nat) (rows : List (String × Int)) :
    let (top, rem) := foldTopN n idx rows
    (top.map Prod.snd).sum + rem = (rows.map fun r => absInt r.2).sum ∧
    (∀ p ∈ top, 0 < p.2) ∧ 0 ≤ rem := by
  induction rows generalizing idx with
  | nil => simp [foldTopN]
  | cons r rest ih =>
    obtain ⟨cid, amt⟩ := r
    obtain ⟨hsum, hpos, hrem⟩ := ih (idx + 1)
    unfold foldTopN
    dsimp only
    have ha : 0 ≤ absInt amt := absInt_nonneg amt
    by_cases hz : absInt amt = 0
    · rw [ite_eq_left hz]
      simp only [List.map_cons, List.sum_cons, hz]
      exact ⟨by omega, hpos, hrem⟩
    · rw [ite_eq_right hz]
      by_cases hlt : idx < n
      · rw [ite_eq_left hlt]
        refine ⟨?_, ?_, hrem⟩
        · simp only [List.map_cons, List.sum_cons]; omega
        · intro p hp
          rcases List.mem_cons.mp hp with rfl | hp'
          · omega
          · exact hpos p hp'
      · rw [ite_eq_right hlt]
        refine ⟨?_, hpos, by omega⟩
        simp only [List.map_cons, List.sum_cons]; omega

private theorem foldTopN_length_le (n idx : Nat) (rows : List (String × Int)) :
    (foldTopN n idx rows).1.length ≤ n - idx := by
  induction rows generalizing idx with
  | nil => simp [foldTopN]
  | cons r rest ih =>
    obtain ⟨cid, amt⟩ := r
    have hrest := ih (idx + 1)
    unfold foldTopN
    dsimp only
    by_cases hz : absInt amt = 0
    · rw [ite_eq_left hz]; dsimp only; omega
    · rw [ite_eq_right hz]
      by_cases hlt : idx < n
      · rw [ite_eq_left hlt]; dsimp only; simp only [List.length_cons]; omega
      · rw [ite_eq_right hlt]; dsimp only; omega

/-- **Collapsed categories conserve total absolute spend**. -/
theorem collapsedCats_conserves (rows : List (String × Int)) (n : Nat) :
    ((collapsedCats rows n).map Prod.snd).sum = (rows.map fun r => absInt r.2).sum ∧
    (∀ p ∈ collapsedCats rows n, 0 < p.2) ∧
    (collapsedCats rows n).length ≤ n + 1 := by
  obtain ⟨hsum, hpos, hrem⟩ := foldTopN_conserves n 0 rows
  have hlen := foldTopN_length_le n 0 rows
  unfold collapsedCats
  dsimp only
  by_cases hposR : 0 < (foldTopN n 0 rows).2
  · rw [ite_eq_left hposR]
    refine ⟨?_, ?_, ?_⟩
    · simp only [List.map_append, List.sum_append, List.map_cons, List.map_nil, List.sum_cons,
        List.sum_nil]; omega
    · intro p hp
      rcases List.mem_append.mp hp with h1 | h2
      · exact hpos p h1
      · simp at h2; subst h2; exact hposR
    · simp only [List.length_append, List.length_cons, List.length_nil]; omega
  · rw [ite_eq_right hposR]
    refine ⟨by omega, hpos, by omega⟩

/-- Truncated tenths-per-100 breakdown (`reports.Per100Checked`). -/
def per100 (rows : List (String × Int)) (income : Int) (n : Nat) : List Per100Row :=
  if income ≤ 0 ∨ rows.isEmpty ∨ n = 0 then []
  else
    (collapsedCats rows n).map fun (cid, a) =>
      let scaled := truncDiv (a * 1000) income.natAbs
      let (p, t) := splitTenths scaled
      ⟨cid, a, p, t⟩

/-- **Per100Checked amount conservation and floor bounds**: amounts sum to total absolute spend,
at most `n + 1` rows are emitted, and every row's displayed tenths is the exact floor of
`1000 * amount / income` with `0 ≤ tenths < 10`. -/
theorem per100_properties (rows : List (String × Int)) (income : Int) (n : Nat)
    (hi : 0 < income) (hne : rows ≠ []) (hn : 0 < n) :
    let out := per100 rows income n
    (out.map (·.amountMinor)).sum = (rows.map fun r => absInt r.2).sum ∧
    out.length ≤ n + 1 ∧
    ∀ r ∈ out,
      0 ≤ r.tenths ∧ r.tenths < 10 ∧
      (r.per100 * 10 + r.tenths) * income ≤ r.amountMinor * 1000 ∧
      r.amountMinor * 1000 < (r.per100 * 10 + r.tenths + 1) * income := by
  have hcond : ¬(income ≤ 0 ∨ rows.isEmpty = true ∨ n = 0) := by
    cases rows with
    | nil => exact absurd rfl hne
    | cons _ _ => simp; omega
  obtain ⟨hsum, hpos, hlen⟩ := collapsedCats_conserves rows n
  have hEq : per100 rows income n = (collapsedCats rows n).map fun (cid, a) =>
      let scaled := truncDiv (a * 1000) income.natAbs
      let (p, t) := splitTenths scaled
      ⟨cid, a, p, t⟩ := by
    unfold per100; rw [ite_eq_right hcond]
  rw [hEq]
  refine ⟨?_, ?_, ?_⟩
  · rw [List.map_map]
    have hcomp : ((fun r : Per100Row => r.amountMinor) ∘ fun x : String × Int =>
        let scaled := truncDiv (x.2 * 1000) income.natAbs
        let p := splitTenths scaled
        Per100Row.mk x.1 x.2 p.1 p.2) = Prod.snd := rfl
    rw [hcomp, hsum]
  · simp [hlen]
  · intro r hr
    obtain ⟨⟨cid, a⟩, hmem, rfl⟩ := List.mem_map.mp hr
    have ha : 0 < a := hpos (cid, a) hmem
    have hscNonneg : 0 ≤ truncDiv (a * 1000) income.natAbs := by
      rw [truncDiv_nonneg_eq _ _ (by omega)]; exact Int.natCast_nonneg _
    obtain ⟨ht0, ht10⟩ := splitTenths_bounds _ hscNonneg
    have hrec := splitTenths_recombines (truncDiv (a * 1000) income.natAbs)
    obtain ⟨hlo, hhi⟩ := truncDiv_bounds_nonneg (a * 1000) income.natAbs (by omega) (by omega)
    have hnat : (income.natAbs : Int) = income := by omega
    rw [hnat] at hlo hhi
    dsimp only
    rw [hrec]
    exact ⟨ht0, ht10, hlo, hhi⟩

/-- **Per100Checked share sum bound**: when total absolute spending does not exceed positive income,
the sum of all truncated tenths never exceeds `1000` (100.0). -/
theorem per100_sum_le_1000 (rows : List (String × Int)) (income : Int) (n : Nat)
    (hi : 0 < income) (hne : rows ≠ []) (hn : 0 < n)
    (hspend : (rows.map fun r => absInt r.2).sum ≤ income) :
    ((per100 rows income n).map fun r => r.per100 * 10 + r.tenths).sum ≤ 1000 := by
  obtain ⟨hsum, _, hrows⟩ := per100_properties rows income n hi hne hn
  have hmul : ∀ (l : List Per100Row),
      (∀ r ∈ l, (r.per100 * 10 + r.tenths) * income ≤ r.amountMinor * 1000) →
      (l.map fun r => r.per100 * 10 + r.tenths).sum * income ≤ (l.map (·.amountMinor)).sum * 1000 := by
    intro l hl
    induction l with
    | nil => simp
    | cons r rest ih =>
      have hr := hl r List.mem_cons_self
      have hrest := ih fun x hx => hl x (List.mem_cons_of_mem _ hx)
      simp only [List.map_cons, List.sum_cons]
      rw [Int.add_mul (r.per100 * 10 + r.tenths), Int.add_mul r.amountMinor]
      omega
  have h1 := hmul (per100 rows income n) (fun r hr => (hrows r hr).2.2.1)
  rw [hsum] at h1
  have hlt : ((per100 rows income n).map fun r => r.per100 * 10 + r.tenths).sum * income < 1001 * income := by
    omega
  have h2 := Int.lt_of_mul_lt_mul_right hlt (by omega)
  omega

/-- Positive savings per 100 units of income (`reports.PositiveSavingsPer100`). -/
def positiveSavingsPer100 (income expense : Int) : Option (Int × Int) :=
  if income ≤ 0 then none
  else
    let saved := income - expense
    if saved ≤ 0 then none
    else some (splitTenths (truncDiv (saved * 1000) income.natAbs))

/-- **PositiveSavingsPer100 characterization**: succeeds iff `0 < income` and `expense < income`,
with exact floor bounds and `0 ≤ tenths < 10`. -/
theorem positiveSavingsPer100_spec (income expense : Int) :
    (positiveSavingsPer100 income expense = none ↔ income ≤ 0 ∨ income ≤ expense) ∧
    ∀ w t, positiveSavingsPer100 income expense = some (w, t) →
      0 < income ∧ expense < income ∧ 0 ≤ t ∧ t < 10 ∧
      (w * 10 + t) * income ≤ (income - expense) * 1000 ∧
      (income - expense) * 1000 < (w * 10 + t + 1) * income := by
  constructor
  · unfold positiveSavingsPer100
    by_cases hi : income ≤ 0
    · simp [hi]
    · rw [ite_eq_right hi]; dsimp only
      by_cases hs : income - expense ≤ 0
      · rw [ite_eq_left hs]; constructor <;> intro _ <;> first | rfl | omega
      · rw [ite_eq_right hs]; constructor
        · intro hc; cases hc
        · intro h; omega
  · intro w t h
    unfold positiveSavingsPer100 at h
    by_cases hi : income ≤ 0
    · rw [ite_eq_left hi] at h; cases h
    · rw [ite_eq_right hi] at h; dsimp only at h
      by_cases hs : income - expense ≤ 0
      · rw [ite_eq_left hs] at h; cases h
      · rw [ite_eq_right hs] at h
        cases h
        have hsc : 0 ≤ truncDiv ((income - expense) * 1000) income.natAbs := by
          rw [truncDiv_nonneg_eq _ _ (by omega)]; exact Int.natCast_nonneg _
        obtain ⟨ht0, ht10⟩ := splitTenths_bounds _ hsc
        have hrec := splitTenths_recombines (truncDiv ((income - expense) * 1000) income.natAbs)
        obtain ⟨hlo, hhi⟩ := truncDiv_bounds_nonneg ((income - expense) * 1000) income.natAbs (by omega) (by omega)
        have hnat : (income.natAbs : Int) = income := by omega
        rw [hnat] at hlo hhi
        unfold splitTenths at ht0 ht10 hrec
        dsimp only at ht0 ht10 hrec
        rw [hrec]
        exact ⟨by omega, by omega, ht0, ht10, hlo, hhi⟩

/-- Zero spending against positive income yields 100.0 savings per 100. -/
theorem positiveSavingsPer100_zero_expense (income : Int) (hi : 0 < income) :
    positiveSavingsPer100 income 0 = some (100, 0) := by
  unfold positiveSavingsPer100
  rw [ite_eq_right (by omega)]
  dsimp only
  rw [ite_eq_right (by omega)]
  have hcast : (income - 0) * 1000 = 1000 * (income.natAbs : Int) := by omega
  rw [hcast, truncDiv_exact 1000 income.natAbs (by omega)]
  decide

/-- Result of `AllocatePer100Checked`: category rows plus optional positive-savings row. -/
structure AllocPer100Result where
  cats : List Per100Row
  savings : Per100Row
  hasSavings : Bool
  deriving DecidableEq, Repr

/-- Apportions 100 (or 100.0) units of income across top `n` spending categories and positive
savings via Hamilton's method when spending fits within income, falling back to half-away-from-zero
rounding when overspent. Mirrors `reports.AllocatePer100Checked`. -/
def allocatePer100 (rows : List (String × Int)) (income expense : Int) (n decimals : Nat) :
    AllocPer100Result :=
  if income ≤ 0 then ⟨[], ⟨"", 0, 0, 0⟩, false⟩
  else
    let totalUnits : Nat := if decimals = 0 then 100 else 1000
    let cats0 := collapsedCats rows n
    let totalSpend := (cats0.map Prod.snd).sum
    let saved := income - expense
    let hasSav := decide (0 < saved)
    let used := totalSpend + if hasSav then saved else 0
    if totalSpend ≤ income ∧ used ≤ income then
      let catWeights := cats0.map fun p => p.2.natAbs
      let savWeights := if hasSav then [saved.natAbs] else []
      let gapWeights := if used < income then [(income - used).natAbs] else []
      let weights := catWeights ++ savWeights ++ gapWeights
      let parts := allocate totalUnits weights
      let catRows := (cats0.zip parts).map fun ((cid, amt), u) =>
        let (w, t) := splitShare decimals (u : Int)
        ⟨cid, amt, w, t⟩
      let savRow :=
        if hasSav then
          let u := (parts[cats0.length]?).getD 0
          let (w, t) := splitShare decimals (u : Int)
          ⟨"", saved, w, t⟩
        else ⟨"", 0, 0, 0⟩
      if catRows.isEmpty && !hasSav then ⟨[], ⟨"", 0, 0, 0⟩, false⟩
      else ⟨catRows, savRow, hasSav⟩
    else
      let roundRow (cid : String) (amt : Int) : Per100Row :=
        let scaled := CashFlux.round (amt * (totalUnits : Int)) income.natAbs
        let (w, t) := splitShare decimals scaled
        ⟨cid, amt, w, t⟩
      let catRows := cats0.map fun (cid, amt) => roundRow cid amt
      let savRow := if hasSav then roundRow "" saved else ⟨"", 0, 0, 0⟩
      if catRows.isEmpty && !hasSav then ⟨[], ⟨"", 0, 0, 0⟩, false⟩
      else ⟨catRows, savRow, hasSav⟩

private theorem award_length_rc (l : List Allocation.Part) : (award l).length = l.length := by
  induction l with
  | nil => rfl
  | cons p rest ih => unfold award; split <;> simp [ih]

private theorem awards_length_rc (n : Nat) (l : List Allocation.Part) :
    (awards n l).length = l.length := by
  induction n generalizing l with
  | zero => rfl
  | succ n ih => simp [awards, ih, award_length_rc]

private theorem allocate_length_rc (amount : Nat) (ws : List Nat) :
    (allocate amount ws).length = ws.length := by
  simp [allocate, awards_length_rc, floors]

/-- Displayed units of a `Per100Row`: whole units when `decimals = 0`, tenths when `decimals > 0`. -/
def rowUnits (decimals : Nat) (r : Per100Row) : Int :=
  if decimals = 0 then r.per100 else r.per100 * 10 + r.tenths

private theorem rowUnits_splitShare (decimals : Nat) (u : Int) :
    let (w, t) := splitShare decimals u
    rowUnits decimals ⟨"", 0, w, t⟩ = u := by
  by_cases h : decimals = 0 <;> simp [splitShare, rowUnits, h, splitTenths_recombines]

private theorem zip_map_rowUnits (decimals : Nat) (cs : List (String × Int)) (ps : List Nat)
    (hlen : cs.length ≤ ps.length) :
    (((cs.zip ps).map fun ((cid, amt), u) =>
        let (w, t) := splitShare decimals (u : Int)
        Per100Row.mk cid amt w t).map (rowUnits decimals)).sum =
    ((ps.take cs.length).sum : Int) := by
  induction cs generalizing ps with
  | nil => simp
  | cons c rest ih =>
    cases ps with
    | nil => simp at hlen
    | cons p prest =>
      simp only [List.length_cons] at hlen
      have hrest := ih prest (by omega)
      simp only [List.zip_cons_cons, List.map_cons, List.sum_cons, List.length_cons,
        List.take_succ_cons, Int.natCast_add]
      have hu : rowUnits decimals
          (let x := splitShare decimals (p : Int); Per100Row.mk c.1 c.2 x.1 x.2) = (p : Int) := by
        by_cases h : decimals = 0 <;> simp [splitShare, rowUnits, h, splitTenths_recombines]
      rw [hu, hrest]

/-- **AllocatePer100Checked conservation**: when `0 < income`, `expense ≤ income`, and the supplied
category rows account for `expense` (so `totalSpend = expense`), the allocated shares of categories
and positive savings sum to **exact** `100` (when `decimals = 0`) or **exact** `1000` tenths
(`100.0`, when `decimals > 0`)! -/
theorem allocatePer100_conserves (rows : List (String × Int)) (income expense : Int)
    (n decimals : Nat)
    (hi : 0 < income) (hle : expense ≤ income)
    (hmatch : (rows.map fun r => absInt r.2).sum = expense) :
    let res := allocatePer100 rows income expense n decimals
    (res.cats.map (rowUnits decimals)).sum +
      (if res.hasSavings then rowUnits decimals res.savings else 0) =
    if decimals = 0 then 100 else 1000 := by
  obtain ⟨hsum, hpos, _⟩ := collapsedCats_conserves rows n
  have hspend : ((collapsedCats rows n).map Prod.snd).sum = expense := by rw [hsum, hmatch]
  have hexpNonneg : 0 ≤ expense := by
    have hnonneg : ∀ (l : List (String × Int)), (∀ p ∈ l, 0 < p.2) → 0 ≤ (l.map Prod.snd).sum := by
      intro l hl
      induction l with
      | nil => simp
      | cons x xs ih =>
        have hx := hl x List.mem_cons_self
        have hxs := ih fun y hy => hl y (List.mem_cons_of_mem _ hy)
        simp only [List.map_cons, List.sum_cons]; omega
    rw [← hspend]
    exact hnonneg _ hpos
  have hsumCatNat : ((((collapsedCats rows n).map fun p => p.2.natAbs).sum : Nat) : Int) = expense := by
    have hcast : ∀ (l : List (String × Int)), (∀ p ∈ l, 0 < p.2) →
        (((l.map fun p => p.2.natAbs).sum : Nat) : Int) = (l.map Prod.snd).sum := by
      intro l hl
      induction l with
      | nil => simp
      | cons x xs ih =>
        have hx := hl x List.mem_cons_self
        have hxs := ih fun y hy => hl y (List.mem_cons_of_mem _ hy)
        simp only [List.map_cons, List.sum_cons]
        rw [Int.natCast_add, hxs]
        omega
    rw [hcast _ hpos, hspend]
  unfold allocatePer100
  rw [ite_eq_right (by omega)]
  dsimp only
  rw [hspend]
  by_cases hsav : 0 < income - expense
  · -- Positive savings case: used = expense + (income - expense) = income, no gap weight.
    have hhasSav : decide (0 < income - expense) = true := decide_eq_true hsav
    have hbranch : expense ≤ income ∧
        expense + (if decide (0 < income - expense) = true then income - expense else 0) ≤ income := by
      rw [hhasSav]; simp; omega
    rw [ite_eq_left hbranch]
    have hnotGap : ¬(expense + (income - expense) < income) := by omega
    simp only [hhasSav, ↓reduceIte, hnotGap, Bool.not_true, Bool.and_false, Bool.false_eq_true,
      List.append_nil]
    let totalUnits : Nat := if decimals = 0 then 100 else 1000
    let cs := collapsedCats rows n
    let ws := (cs.map fun p => p.2.natAbs) ++ [(income - expense).natAbs]
    have hwsum : ws.sum = income.natAbs := by
      have : (ws.sum : Int) = income := by
        simp only [ws, cs, List.sum_append, List.sum_cons, List.sum_nil, Int.natCast_add]
        omega
      omega
    have hwpos : 0 < ws.sum := by omega
    have hplen : (allocate totalUnits ws).length = cs.length + 1 := by
      rw [allocate_length_rc]
      simp [ws]
    have htot := allocate_total totalUnits ws hwpos
    have hzip := zip_map_rowUnits decimals cs (allocate totalUnits ws) (by omega)
    change (((cs.zip (allocate totalUnits ws)).map fun ((cid, amt), u) =>
        let x := splitShare decimals (u : Int)
        Per100Row.mk cid amt x.1 x.2).map (rowUnits decimals)).sum +
        rowUnits decimals (let x := splitShare decimals (((allocate totalUnits ws)[cs.length]?).getD 0 : Int)
          Per100Row.mk "" (income - expense) x.1 x.2) =
      if decimals = 0 then 100 else 1000
    rw [hzip]
    have hlast : (allocate totalUnits ws)[cs.length]? = some ((allocate totalUnits ws)[cs.length]'(by omega)) :=
      List.getElem?_eq_getElem (by omega)
    rw [hlast, Option.getD_some]
    have hruSav : rowUnits decimals
        (let x := splitShare decimals (((allocate totalUnits ws)[cs.length]'(by omega)) : Int)
         Per100Row.mk "" (income - expense) x.1 x.2) =
        (((allocate totalUnits ws)[cs.length]'(by omega)) : Int) := by
      by_cases h : decimals = 0 <;> simp [splitShare, rowUnits, h, splitTenths_recombines]
    rw [hruSav]
    have hsplitList : ∀ (l : List Nat) (k : Nat) (hk : l.length = k + 1),
        (l.take k).sum + l[k] = l.sum := by
      intro l k hk
      induction l generalizing k with
      | nil => simp at hk
      | cons a rest ih =>
        cases k with
        | zero =>
          cases rest with
          | nil => simp
          | cons _ _ => simp at hk
        | succ m =>
          simp only [List.length_cons] at hk
          have hih := ih m (by omega)
          simp only [List.take_succ_cons, List.sum_cons, List.getElem_cons_succ]
          omega
    have hsumAll := hsplitList (allocate totalUnits ws) cs.length hplen
    rw [htot] at hsumAll
    have hcastTot : (((allocate totalUnits ws).take cs.length).sum : Int) +
        (((allocate totalUnits ws)[cs.length]'(by omega)) : Int) = (totalUnits : Int) := by
      omega
    rw [hcastTot]
    simp only [totalUnits]
    split <;> rfl
  · -- Zero savings case: expense = income, so totalSpend = income > 0, cats non-empty!
    have hexpEq : expense = income := by omega
    have hhasSav : decide (0 < income - expense) = false := by simp [hexpEq]
    have hbranch : expense ≤ income ∧
        expense + (if decide (0 < income - expense) = true then income - expense else 0) ≤ income := by
      simp [hexpEq]
    rw [ite_eq_left hbranch]
    have hnotGap : ¬(expense + 0 < income) := by omega
    simp only [hhasSav, Bool.false_eq_true, ↓reduceIte, hnotGap, List.append_nil, Bool.not_false,
      Bool.and_true]
    let totalUnits : Nat := if decimals = 0 then 100 else 1000
    let cs := collapsedCats rows n
    let ws := cs.map fun p => p.2.natAbs
    have hwsum : ws.sum = income.natAbs := by
      have : (ws.sum : Int) = income := by simp only [ws, cs]; omega
      omega
    have hwpos : 0 < ws.sum := by omega
    have hcsNe : cs ≠ [] := by
      intro hempty
      dsimp only [ws] at hwsum
      rw [hempty] at hwsum
      simp at hwsum
      omega
    have hplen : (allocate totalUnits ws).length = cs.length := by
      rw [allocate_length_rc]; simp [ws]
    have hnotEmpty : ((cs.zip (allocate totalUnits ws)).map fun x =>
        Per100Row.mk x.1.1 x.1.2 (splitShare decimals (x.2 : Int)).1
          (splitShare decimals (x.2 : Int)).2).isEmpty = false := by
      cases hcs : cs with
      | nil => exact absurd hcs hcsNe
      | cons c rest =>
        cases hp : allocate totalUnits ws with
        | nil => rw [hp, hcs] at hplen; simp at hplen
        | cons p prest => simp
    change ((if (((cs.zip (allocate totalUnits ws)).map fun x =>
        Per100Row.mk x.1.1 x.1.2 (splitShare decimals (x.2 : Int)).1
          (splitShare decimals (x.2 : Int)).2).isEmpty = true) then
        AllocPer100Result.mk [] ⟨"", 0, 0, 0⟩ false
      else
        AllocPer100Result.mk ((cs.zip (allocate totalUnits ws)).map fun x =>
          Per100Row.mk x.1.1 x.1.2 (splitShare decimals (x.2 : Int)).1
            (splitShare decimals (x.2 : Int)).2) ⟨"", 0, 0, 0⟩ false).cats.map (rowUnits decimals)).sum +
      (if (if (((cs.zip (allocate totalUnits ws)).map fun x =>
        Per100Row.mk x.1.1 x.1.2 (splitShare decimals (x.2 : Int)).1
          (splitShare decimals (x.2 : Int)).2).isEmpty = true) then
        AllocPer100Result.mk [] ⟨"", 0, 0, 0⟩ false
      else
        AllocPer100Result.mk ((cs.zip (allocate totalUnits ws)).map fun x =>
          Per100Row.mk x.1.1 x.1.2 (splitShare decimals (x.2 : Int)).1
            (splitShare decimals (x.2 : Int)).2) ⟨"", 0, 0, 0⟩ false).hasSavings = true then
        rowUnits decimals (if (((cs.zip (allocate totalUnits ws)).map fun x =>
          Per100Row.mk x.1.1 x.1.2 (splitShare decimals (x.2 : Int)).1
            (splitShare decimals (x.2 : Int)).2).isEmpty = true) then
          AllocPer100Result.mk [] ⟨"", 0, 0, 0⟩ false
        else
          AllocPer100Result.mk ((cs.zip (allocate totalUnits ws)).map fun x =>
            Per100Row.mk x.1.1 x.1.2 (splitShare decimals (x.2 : Int)).1
              (splitShare decimals (x.2 : Int)).2) ⟨"", 0, 0, 0⟩ false).savings
      else 0) = if decimals = 0 then 100 else 1000
    rw [hnotEmpty]
    simp only [Bool.false_eq_true, ↓reduceIte, Int.add_zero]
    have hzip := zip_map_rowUnits decimals cs (allocate totalUnits ws) (by omega)
    rw [hzip]
    have htake : (allocate totalUnits ws).take cs.length = allocate totalUnits ws := by
      rw [List.take_of_length_le (by omega)]
    rw [htake, allocate_total totalUnits ws hwpos]
    simp only [totalUnits]
    split <;> rfl

/-! ### 4. Runway estimation (`reports.EstimateRunway`) -/

/-- Runway in whole months and extra days (0–29), or `sustainable` when burn ≤ 0. -/
structure RunwayEst where
  months : Int
  days : Int
  sustainable : Bool
  deriving DecidableEq, Repr

/-- Estimates cash runway from balance and monthly burn. Mirrors `reports.EstimateRunway`. -/
def estimateRunway (balance burn : Int) : RunwayEst :=
  if burn ≤ 0 then ⟨0, 0, true⟩
  else if balance ≤ 0 then ⟨0, 0, false⟩
  else
    let months : Int := ((balance.natAbs / burn.natAbs : Nat) : Int)
    let rem : Nat := balance.natAbs % burn.natAbs
    let days : Int := ((rem * 30 / burn.natAbs : Nat) : Int)
    ⟨months, days, false⟩

/-- Sustainable iff burn is non-positive. -/
theorem estimateRunway_sustainable_iff (balance burn : Int) :
    (estimateRunway balance burn).sustainable = true ↔ burn ≤ 0 := by
  unfold estimateRunway
  by_cases hb : burn ≤ 0
  · simp [hb]
  · rw [ite_eq_right hb]
    by_cases hbal : balance ≤ 0 <;> simp [hbal, hb]

/-- **Days lie strictly in `[0, 29]`**. -/
theorem estimateRunway_days_lt_30 (balance burn : Int) :
    0 ≤ (estimateRunway balance burn).days ∧ (estimateRunway balance burn).days < 30 := by
  unfold estimateRunway
  by_cases hb : burn ≤ 0
  · simp [hb]
  · rw [ite_eq_right hb]
    by_cases hbal : balance ≤ 0
    · simp [hbal]
    · rw [ite_eq_right hbal]
      dsimp only
      have hrem : balance.natAbs % burn.natAbs < burn.natAbs := Nat.mod_lt _ (by omega)
      have hmul : balance.natAbs % burn.natAbs * 30 < 30 * burn.natAbs := by
        have := Nat.mul_lt_mul_of_pos_right hrem (by decide : 0 < 30)
        rw [Nat.mul_comm burn.natAbs 30] at this
        exact this
      have hdiv : balance.natAbs % burn.natAbs * 30 / burn.natAbs < 30 :=
        (Nat.div_lt_iff_lt_mul (show 0 < burn.natAbs by omega)).mpr hmul
      exact ⟨Int.natCast_nonneg _, Int.ofNat_lt.mpr hdiv⟩

/-- **Exact 30-day floor identity**: for positive burn and non-negative balance,
`months * 30 + days` is the exact floor of `balance * 30 / burn`. -/
theorem estimateRunway_total_days_bounds (balance burn : Int) (hbal : 0 ≤ balance) (hb : 0 < burn) :
    let r := estimateRunway balance burn
    (r.months * 30 + r.days) * burn ≤ balance * 30 ∧
    balance * 30 < (r.months * 30 + r.days + 1) * burn := by
  by_cases hz : balance = 0
  · subst hz
    unfold estimateRunway
    rw [ite_eq_right (by omega), ite_eq_left (by omega)]
    simp; omega
  · unfold estimateRunway
    rw [ite_eq_right (by omega), ite_eq_right (by omega)]
    dsimp only
    let b := balance.natAbs
    let d := burn.natAbs
    have hbEq : (b : Int) = balance := by omega
    have hdEq : (d : Int) = burn := by omega
    have hdPos : 0 < d := by omega
    have hdm := Nat.div_add_mod b d
    have hremDiv := Nat.div_add_mod (b % d * 30) d
    have hremLt := Nat.mod_lt (b % d * 30) hdPos
    have hnat : (b / d * 30 + b % d * 30 / d) * d ≤ b * 30 ∧
        b * 30 < (b / d * 30 + b % d * 30 / d + 1) * d := by
      have h1 : (b / d * 30 + b % d * 30 / d) * d = d * (b / d) * 30 + d * (b % d * 30 / d) := by
        rw [Nat.add_mul, Nat.mul_comm (b / d * 30) d, ← Nat.mul_assoc,
            Nat.mul_comm d (b / d), Nat.mul_comm (b % d * 30 / d) d]
      have h2 : b * 30 = d * (b / d) * 30 + b % d * 30 := by
        have := congrArg (· * 30) hdm
        rw [Nat.add_mul] at this
        omega
      rw [h1, h2]
      have h3 : (b / d * 30 + b % d * 30 / d + 1) * d =
          d * (b / d) * 30 + d * (b % d * 30 / d) + d := by
        rw [Nat.add_mul, Nat.one_mul, h1]
      rw [h3]
      omega
    have hcast1 : (((b / d : Nat) : Int) * 30 + ((b % d * 30 / d : Nat) : Int)) * (d : Int) =
        (((b / d * 30 + b % d * 30 / d) * d : Nat) : Int) := by
      simp only [Int.natCast_mul, Int.natCast_add]; rfl
    have hcast2 : (((b / d : Nat) : Int) * 30 + ((b % d * 30 / d : Nat) : Int) + 1) * (d : Int) =
        (((b / d * 30 + b % d * 30 / d + 1) * d : Nat) : Int) := by
      simp only [Int.natCast_mul, Int.natCast_add]; rfl
    have hcast3 : (b : Int) * 30 = ((b * 30 : Nat) : Int) := by
      simp only [Int.natCast_mul]; rfl
    change (((b / d : Nat) : Int) * 30 + ((b % d * 30 / d : Nat) : Int)) * burn ≤ balance * 30 ∧
      balance * 30 < (((b / d : Nat) : Int) * 30 + ((b % d * 30 / d : Nat) : Int) + 1) * burn
    rw [← hbEq, ← hdEq, hcast1, hcast2, hcast3]
    exact ⟨Int.ofNat_le.mpr hnat.1, Int.ofNat_lt.mpr hnat.2⟩

/-! ### 5. Monthly averages (`reports.MonthlyAveragesChecked`) -/

/-- Active-month income and expense averages (`reports.MonthlyAveragesChecked`). -/
def monthlyAverages (flows : List (Int × Int)) : Int × Int × Nat :=
  let active := flows.filter fun f => !(f.1 == 0 && f.2 == 0)
  let n := active.length
  if n = 0 then (0, 0, 0)
  else
    let incSum := (active.map Prod.fst).sum
    let expSum := (active.map Prod.snd).sum
    (truncDiv incSum n, truncDiv expSum n, n)

/-- **Zero-activity months do not dilute averages**: prepending `(0, 0)` leaves the result
unchanged. -/
theorem monthlyAverages_ignores_zero (flows : List (Int × Int)) :
    monthlyAverages ((0, 0) :: flows) = monthlyAverages flows := by
  unfold monthlyAverages
  simp only [List.filter_cons, beq_self_eq_true, Bool.and_self, Bool.not_true,
    Bool.false_eq_true, ↓reduceIte]

/-- **Truncation accuracy of monthly averages**: when `active > 0`, `avg * active` is strictly
within `active` minor units of the exact active sum, for both income and expense. -/
theorem monthlyAverages_accurate (flows : List (Int × Int)) :
    let active := flows.filter fun f => !(f.1 == 0 && f.2 == 0)
    let (avgInc, avgExp, n) := monthlyAverages flows
    n = active.length ∧
    (0 < n →
      avgInc * n - (active.map Prod.fst).sum < n ∧ -(n : Int) < avgInc * n - (active.map Prod.fst).sum ∧
      avgExp * n - (active.map Prod.snd).sum < n ∧ -(n : Int) < avgExp * n - (active.map Prod.snd).sum) := by
  unfold monthlyAverages
  dsimp only
  let active := flows.filter fun f => !(f.1 == 0 && f.2 == 0)
  by_cases hn : active.length = 0
  · rw [ite_eq_left hn]
    dsimp only
    exact ⟨hn.symm, fun h => by omega⟩
  · rw [ite_eq_right hn]
    dsimp only
    refine ⟨rfl, fun hpos => ?_⟩
    obtain ⟨u1, l1⟩ := truncDiv_bounds_signed (active.map Prod.fst).sum active.length hpos
    obtain ⟨u2, l2⟩ := truncDiv_bounds_signed (active.map Prod.snd).sum active.length hpos
    exact ⟨u1, l1, u2, l2⟩

/-- **Constant active months identity**: `k > 0` identical non-zero months `(inc, exp)` average to
`(inc, exp, k)`. -/
theorem monthlyAverages_replicate (k : Nat) (hk : 0 < k) (inc exp : Int)
    (hact : inc ≠ 0 ∨ exp ≠ 0) :
    monthlyAverages (List.replicate k (inc, exp)) = (inc, exp, k) := by
  have hkeep : (!(inc == 0 && exp == 0)) = true := by
    rcases hact with h | h
    · simp [beq_false_of_ne h]
    · simp [beq_false_of_ne h]
  have hfilt : ∀ m, (List.replicate m (inc, exp)).filter (fun f => !(f.1 == 0 && f.2 == 0)) =
      List.replicate m (inc, exp) := by
    intro m
    induction m with
    | zero => rfl
    | succ m ih =>
      simp only [List.replicate_succ, List.filter_cons]
      rw [hkeep]
      simp only [↓reduceIte, ih]
  have hsumFst : ∀ m, ((List.replicate m (inc, exp)).map Prod.fst).sum = inc * (m : Int) := by
    intro m
    induction m with
    | zero => simp
    | succ m ih =>
      simp only [List.replicate_succ, List.map_cons, List.sum_cons, ih]
      have hcast : ((m + 1 : Nat) : Int) = (m : Int) + 1 := by omega
      rw [hcast, Int.mul_add, Int.mul_one]; omega
  have hsumSnd : ∀ m, ((List.replicate m (inc, exp)).map Prod.snd).sum = exp * (m : Int) := by
    intro m
    induction m with
    | zero => simp
    | succ m ih =>
      simp only [List.replicate_succ, List.map_cons, List.sum_cons, ih]
      have hcast : ((m + 1 : Nat) : Int) = (m : Int) + 1 := by omega
      rw [hcast, Int.mul_add, Int.mul_one]; omega
  unfold monthlyAverages
  dsimp only
  rw [hfilt k, List.length_replicate, ite_eq_right (by omega), hsumFst k, hsumSnd k,
      truncDiv_exact inc k hk, truncDiv_exact exp k hk]

/-! ### 6. Investment performance (`reports.InvestmentPerformanceChecked`) -/

/-- One converted transaction on an investment account: `(isTransfer, convertedBaseAmount)`. -/
abbrev InvestTxn := Bool × Int

/-- Performance figures for one investment account (`reports.AccountPerformance`). -/
structure InvestPerf where
  invested : Int
  current : Int
  gain : Int
  returnBips : Int
  deriving DecidableEq, Repr

/-- Computes cost basis, current value, gain, and return in basis points for one investment
account. Mirrors `reports.InvestmentPerformanceChecked`. -/
def investPerf (opening : Int) (txns : List InvestTxn) : InvestPerf :=
  let allTxns := (txns.map Prod.snd).sum
  let transfersIn := ((txns.filter Prod.fst).map Prod.snd).sum
  let invested := opening + transfersIn
  let current := opening + allTxns
  let gain := current - invested
  let bips := if 0 < invested then truncDiv (gain * 10000) invested.natAbs else 0
  ⟨invested, current, gain, bips⟩

/-- **Investment reconciliation**: `invested + gain = current`, to the cent. -/
theorem investPerf_reconciles (opening : Int) (txns : List InvestTxn) :
    let p := investPerf opening txns
    p.invested + p.gain = p.current := by
  unfold investPerf; dsimp only; omega

/-- **Gain equals non-transfer activity**: `gain` equals the sum of converted non-transfer
transactions, independent of opening balance and transfers in/out. -/
theorem investPerf_gain_eq_nonTransfers (opening : Int) (txns : List InvestTxn) :
    (investPerf opening txns).gain = ((txns.filter fun t => !t.1).map Prod.snd).sum := by
  have hpart : ∀ (l : List InvestTxn),
      ((l.filter Prod.fst).map Prod.snd).sum + ((l.filter fun t => !t.1).map Prod.snd).sum =
      (l.map Prod.snd).sum := by
    intro l
    induction l with
    | nil => simp
    | cons t rest ih =>
      obtain ⟨tr, amt⟩ := t
      cases tr
      · simp only [List.filter_cons, Bool.false_eq_true, ↓reduceIte, Bool.not_false,
          List.map_cons, List.sum_cons]; omega
      · simp only [List.filter_cons, ↓reduceIte, Bool.not_true, Bool.false_eq_true,
          List.map_cons, List.sum_cons]; omega
  have h := hpart txns
  unfold investPerf; dsimp only; omega

/-- **Return basis points accuracy & symmetry**: when `invested > 0`, `returnBips` is strictly
within 1 basis point of `10000 * gain / invested`, `0` when `invested ≤ 0`, and `10000` when
`gain = invested`. -/
theorem investPerf_returnBips_spec (opening : Int) (txns : List InvestTxn) :
    let p := investPerf opening txns
    (p.invested ≤ 0 → p.returnBips = 0) ∧
    (0 < p.invested →
      p.returnBips * p.invested - p.gain * 10000 < p.invested ∧
      -p.invested < p.returnBips * p.invested - p.gain * 10000) := by
  unfold investPerf; dsimp only
  constructor
  · intro hle; rw [ite_eq_right (by omega)]
  · intro hpos
    rw [ite_eq_left hpos]
    obtain ⟨u, l⟩ := truncDiv_bounds_signed
      ((opening + (txns.map Prod.snd).sum - (opening + ((txns.filter Prod.fst).map Prod.snd).sum)) * 10000)
      (opening + ((txns.filter Prod.fst).map Prod.snd).sum).natAbs (by omega)
    have hnat : ((opening + ((txns.filter Prod.fst).map Prod.snd).sum).natAbs : Int) =
        opening + ((txns.filter Prod.fst).map Prod.snd).sum := by omega
    rw [hnat] at u l
    exact ⟨u, l⟩

/-! ### 7. Cost of money (`reports.CostOfMoney`) -/

/-- One matched fee or interest charge (`reports.CostCharge`). -/
structure CostItem where
  amount : Int
  interest : Bool
  deriving DecidableEq, Repr

/-- Aggregated cost-of-money summary (`reports.MoneyCosts`). -/
structure MoneyCosts where
  feeTotal : Int
  feeCount : Nat
  interestTotal : Int
  interestCount : Nat
  items : List CostItem
  deriving DecidableEq, Repr

/-- Stable descending sort by `amount` matching `sort.SliceStable(items, a.Amount > b.Amount)`. -/
def insertCostDesc (c : CostItem) : List CostItem → List CostItem
  | [] => [c]
  | x :: xs => if x.amount ≤ c.amount then c :: x :: xs else x :: insertCostDesc c xs

def sortCostsDesc : List CostItem → List CostItem
  | [] => []
  | c :: cs => insertCostDesc c (sortCostsDesc cs)

/-- Classifies each filtered transaction `(isInterest, convertedSignedAmount)` into fee and
interest totals plus descending items. Mirrors `reports.CostOfMoney`. -/
def costOfMoney (charges : List (Bool × Int)) : MoneyCosts :=
  let rawItems : List CostItem := charges.map fun (isInt, conv) => ⟨absInt conv, isInt⟩
  let feeItems := rawItems.filter fun c => !c.interest
  let intItems := rawItems.filter fun c => c.interest
  ⟨(feeItems.map (·.amount)).sum, feeItems.length,
   (intItems.map (·.amount)).sum, intItems.length,
   sortCostsDesc rawItems⟩

private theorem sum_insertCostDesc (p : CostItem → Bool) (c : CostItem) (xs : List CostItem) :
    (((insertCostDesc c xs).filter p).map (·.amount)).sum =
      (if p c then c.amount else 0) + ((xs.filter p).map (·.amount)).sum := by
  induction xs with
  | nil =>
    unfold insertCostDesc
    cases hp : p c <;> simp [hp]
  | cons x rest ih =>
    unfold insertCostDesc
    split
    · cases hp : p c <;> cases hx : p x <;> simp [hp, hx]
    · cases hx : p x
      · simp only [List.filter_cons, hx, Bool.false_eq_true, ↓reduceIte]; exact ih
      · simp only [List.filter_cons, hx, ↓reduceIte, List.map_cons, List.sum_cons, ih]; omega

private theorem len_insertCostDesc (p : CostItem → Bool) (c : CostItem) (xs : List CostItem) :
    ((insertCostDesc c xs).filter p).length =
      (if p c then 1 else 0) + (xs.filter p).length := by
  induction xs with
  | nil =>
    unfold insertCostDesc
    cases hp : p c <;> simp [hp]
  | cons x rest ih =>
    unfold insertCostDesc
    split
    · cases hp : p c <;> cases hx : p x <;> simp [hp, hx] <;> omega
    · cases hx : p x
      · simp only [List.filter_cons, hx, Bool.false_eq_true, ↓reduceIte]; exact ih
      · simp only [List.filter_cons, hx, ↓reduceIte, List.length_cons, ih]; omega

private theorem sum_sortCostsDesc (p : CostItem → Bool) (xs : List CostItem) :
    (((sortCostsDesc xs).filter p).map (·.amount)).sum = ((xs.filter p).map (·.amount)).sum := by
  induction xs with
  | nil => rfl
  | cons c rest ih =>
    unfold sortCostsDesc
    rw [sum_insertCostDesc, ih]
    cases hp : p c <;> simp [hp]

private theorem len_sortCostsDesc (p : CostItem → Bool) (xs : List CostItem) :
    ((sortCostsDesc xs).filter p).length = (xs.filter p).length := by
  induction xs with
  | nil => rfl
  | cons c rest ih =>
    unfold sortCostsDesc
    rw [len_insertCostDesc, ih]
    cases hp : p c <;> simp [hp] <;> omega

/-- **CostOfMoney conservation**: fee total and interest total equal the sums of their matching
items, `feeTotal + interestTotal = sum(items)`, `feeCount + interestCount = items.length`, and
all totals are non-negative. -/
theorem costOfMoney_conserves (charges : List (Bool × Int)) :
    let m := costOfMoney charges
    m.feeTotal = ((m.items.filter fun c => !c.interest).map (·.amount)).sum ∧
    m.interestTotal = ((m.items.filter fun c => c.interest).map (·.amount)).sum ∧
    m.feeTotal + m.interestTotal = (m.items.map (·.amount)).sum ∧
    m.feeCount + m.interestCount = m.items.length ∧
    0 ≤ m.feeTotal ∧ 0 ≤ m.interestTotal := by
  have hpartSum : ∀ (l : List CostItem),
      ((l.filter fun c => !c.interest).map (·.amount)).sum +
      ((l.filter fun c => c.interest).map (·.amount)).sum = (l.map (·.amount)).sum := by
    intro l
    induction l with
    | nil => simp
    | cons c rest ih => cases hc : c.interest <;> simp [hc] <;> omega
  have hpartLen : ∀ (l : List CostItem),
      (l.filter fun c => !c.interest).length + (l.filter fun c => c.interest).length = l.length := by
    intro l
    induction l with
    | nil => simp
    | cons c rest ih => cases hc : c.interest <;> simp [hc] <;> omega
  have hnonneg : ∀ (l : List CostItem), (∀ c ∈ l, 0 ≤ c.amount) → 0 ≤ (l.map (·.amount)).sum := by
    intro l hl
    induction l with
    | nil => simp
    | cons c rest ih =>
      have hc := hl c List.mem_cons_self
      have hr := ih fun x hx => hl x (List.mem_cons_of_mem _ hx)
      simp only [List.map_cons, List.sum_cons]; omega
  unfold costOfMoney; dsimp only
  let raw := charges.map fun (isInt, conv) => CostItem.mk (absInt conv) isInt
  have hrawNN : ∀ c ∈ raw, 0 ≤ c.amount := by
    intro c hc
    obtain ⟨⟨_, conv⟩, _, rfl⟩ := List.mem_map.mp hc
    exact absInt_nonneg conv
  have hfeeEq : (((sortCostsDesc raw).filter fun c => !c.interest).map (·.amount)).sum =
      ((raw.filter fun c => !c.interest).map (·.amount)).sum := sum_sortCostsDesc _ raw
  have hintEq : (((sortCostsDesc raw).filter fun c => c.interest).map (·.amount)).sum =
      ((raw.filter fun c => c.interest).map (·.amount)).sum := sum_sortCostsDesc _ raw
  have hfeeLen : ((sortCostsDesc raw).filter fun c => !c.interest).length =
      (raw.filter fun c => !c.interest).length := len_sortCostsDesc _ raw
  have hintLen : ((sortCostsDesc raw).filter fun c => c.interest).length =
      (raw.filter fun c => c.interest).length := len_sortCostsDesc _ raw
  refine ⟨hfeeEq.symm, hintEq.symm, ?_, ?_, ?_, ?_⟩
  · rw [← hfeeEq, ← hintEq]; exact hpartSum (sortCostsDesc raw)
  · rw [← hfeeLen, ← hintLen]; exact hpartLen (sortCostsDesc raw)
  · exact hnonneg _ (fun c hc => hrawNN c (List.mem_filter.mp hc).1)
  · exact hnonneg _ (fun c hc => hrawNN c (List.mem_filter.mp hc).1)

/-! ### 8. Deductible totals (`reports.DeductibleTotals`) -/

/-- One deductible category total (`reports.DeductibleRow`). -/
structure DeductibleRow where
  categoryID : String
  amount : Int
  deriving DecidableEq, Repr

/-- Adds a contribution to an association list of `(categoryID, amount)` totals. -/
def addCatTotal (cid : String) (amt : Int) : List DeductibleRow → List DeductibleRow
  | [] => [⟨cid, amt⟩]
  | r :: rs =>
    if r.categoryID == cid then { r with amount := r.amount + amt } :: rs
    else r :: addCatTotal cid amt rs

/-- Sort deductible rows by amount descending, then categoryID ascending. -/
def dedRowBefore (a b : DeductibleRow) : Bool :=
  if a.amount != b.amount then b.amount < a.amount else a.categoryID < b.categoryID

def insertDedRow (r : DeductibleRow) : List DeductibleRow → List DeductibleRow
  | [] => [r]
  | x :: xs => if dedRowBefore r x then r :: x :: xs else x :: insertDedRow r xs

def sortDedRows : List DeductibleRow → List DeductibleRow
  | [] => []
  | r :: rs => insertDedRow r (sortDedRows rs)

/-- Aggregates filtered deductible `(categoryID, contribution)` items into sorted non-zero rows
and their grand total. Mirrors `reports.DeductibleTotals`. -/
def deductibleTotals (deductibleCats : List String) (contribs : List (String × Int)) :
    List DeductibleRow × Int :=
  let filtered := contribs.filter fun p => deductibleCats.any (· == p.1)
  let acc := filtered.foldl (fun rs p => addCatTotal p.1 p.2 rs) []
  let nonZero := acc.filter fun r => r.amount != 0
  let sorted := sortDedRows nonZero
  (sorted, (sorted.map (·.amount)).sum)

private theorem sum_addCatTotal (cid : String) (amt : Int) (rs : List DeductibleRow) :
    ((addCatTotal cid amt rs).map (·.amount)).sum = (rs.map (·.amount)).sum + amt := by
  induction rs with
  | nil => simp [addCatTotal]
  | cons r rest ih =>
    unfold addCatTotal
    split
    · simp only [List.map_cons, List.sum_cons]; omega
    · simp only [List.map_cons, List.sum_cons, ih]; omega

private theorem sum_insertDedRow (r : DeductibleRow) (rs : List DeductibleRow) :
    ((insertDedRow r rs).map (·.amount)).sum = r.amount + (rs.map (·.amount)).sum := by
  induction rs with
  | nil => simp [insertDedRow]
  | cons x rest ih =>
    unfold insertDedRow
    split
    · simp
    · simp only [List.map_cons, List.sum_cons, ih]; omega

private theorem sum_sortDedRows (rs : List DeductibleRow) :
    ((sortDedRows rs).map (·.amount)).sum = (rs.map (·.amount)).sum := by
  induction rs with
  | nil => rfl
  | cons r rest ih => simp [sortDedRows, sum_insertDedRow, ih]

private theorem sum_filter_nonzero_ded (rs : List DeductibleRow) :
    ((rs.filter fun r => r.amount != 0).map (·.amount)).sum = (rs.map (·.amount)).sum := by
  induction rs with
  | nil => rfl
  | cons r rest ih =>
    by_cases hz : r.amount = 0
    · simp [hz, ih]
    · have hne : (r.amount != 0) = true := by simp [bne, beq_false_of_ne hz]
      simp [hne, ih]

private theorem sum_foldl_addCatTotal (cs : List (String × Int)) (acc : List DeductibleRow) :
    ((cs.foldl (fun rs p => addCatTotal p.1 p.2 rs) acc).map (·.amount)).sum =
      (acc.map (·.amount)).sum + (cs.map Prod.snd).sum := by
  induction cs generalizing acc with
  | nil => simp
  | cons p rest ih =>
    simp only [List.foldl_cons, List.map_cons, List.sum_cons, ih, sum_addCatTotal]
    omega

/-- **DeductibleTotals conservation**: the rows sum to the grand total, and that grand total
equals the sum of all contributions belonging to deductible categories; no zero rows appear. -/
theorem deductibleTotals_conserves (deductibleCats : List String) (contribs : List (String × Int)) :
    let (rows, total) := deductibleTotals deductibleCats contribs
    (rows.map (·.amount)).sum = total ∧
    total = ((contribs.filter fun p => deductibleCats.any (· == p.1)).map Prod.snd).sum ∧
    ∀ r ∈ rows, r.amount ≠ 0 := by
  have hmem_insert : ∀ (x y : DeductibleRow) (l : List DeductibleRow),
      y ∈ insertDedRow x l ↔ y = x ∨ y ∈ l := by
    intro x y l
    induction l with
    | nil => simp [insertDedRow]
    | cons a rest ih =>
      unfold insertDedRow
      split
      · simp
      · simp only [List.mem_cons, ih]
        constructor
        · rintro (rfl | rfl | h)
          · exact Or.inr (Or.inl rfl)
          · exact Or.inl rfl
          · exact Or.inr (Or.inr h)
        · rintro (rfl | rfl | h)
          · exact Or.inr (Or.inl rfl)
          · exact Or.inl rfl
          · exact Or.inr (Or.inr h)
  have hmem_sort : ∀ (y : DeductibleRow) (l : List DeductibleRow),
      y ∈ sortDedRows l ↔ y ∈ l := by
    intro y l
    induction l with
    | nil => simp [sortDedRows]
    | cons a rest ih => simp [sortDedRows, hmem_insert, ih]
  unfold deductibleTotals
  dsimp only
  refine ⟨rfl, ?_, ?_⟩
  · rw [sum_sortDedRows, sum_filter_nonzero_ded, sum_foldl_addCatTotal]
    simp
  · intro r hr
    rw [hmem_sort] at hr
    have hnz := (List.mem_filter.mp hr).2
    intro heq
    rw [heq] at hnz
    simp at hnz

/-! ### 9. Year-end tax summary (`reports.YearTax`) -/

/-- One converted or missing-rate posting entering `YearTax`. -/
structure TaxPosting where
  isIncome : Bool
  categoryID : String
  amount : Int        -- converted positive (or signed split) contribution on its side
  noRate : Bool
  currency : String
  deriving DecidableEq, Repr

/-- One category row in `YearTaxSummary`. -/
structure YearTaxRow where
  categoryID : String
  income : Int
  expense : Int
  net : Int
  deriving DecidableEq, Repr

/-- Year-end tax summary (`reports.YearTaxSummary`). -/
structure YearTaxSummary where
  rows : List YearTaxRow
  totalIncome : Int
  totalExpense : Int
  netIncome : Int
  missing : List String
  deriving DecidableEq, Repr

/-- Adds an income or expense posting to the per-category row list. -/
def addTaxRow (isInc : Bool) (cid : String) (amt : Int) : List YearTaxRow → List YearTaxRow
  | [] =>
    if isInc then [⟨cid, amt, 0, amt⟩] else [⟨cid, 0, amt, -amt⟩]
  | r :: rs =>
    if r.categoryID == cid then
      let inc' := r.income + if isInc then amt else 0
      let exp' := r.expense + if isInc then 0 else amt
      ⟨cid, inc', exp', inc' - exp'⟩ :: rs
    else
      r :: addTaxRow isInc cid amt rs

def taxRowBefore (a b : YearTaxRow) : Bool :=
  let ai := absInt a.net
  let aj := absInt b.net
  if ai != aj then aj < ai else a.categoryID < b.categoryID

def insertTaxRow (r : YearTaxRow) : List YearTaxRow → List YearTaxRow
  | [] => [r]
  | x :: xs => if taxRowBefore r x then r :: x :: xs else x :: insertTaxRow r xs

def sortTaxRows : List YearTaxRow → List YearTaxRow
  | [] => []
  | r :: rs => insertTaxRow r (sortTaxRows rs)

/-- Aggregates in-range postings into category rows, totals, net income, and sorted missing
currencies. Mirrors `reports.YearTax`. -/
def yearTax (postings : List TaxPosting) : YearTaxSummary :=
  let (unsorted, missing) := postings.foldl
    (fun (acc : List YearTaxRow × List String) p =>
      if p.noRate then (acc.1, insertSortedStr p.currency acc.2)
      else (addTaxRow p.isIncome p.categoryID p.amount acc.1, acc.2))
    ([], [])
  let sorted := sortTaxRows unsorted
  let totInc := (sorted.map (·.income)).sum
  let totExp := (sorted.map (·.expense)).sum
  ⟨sorted, totInc, totExp, totInc - totExp, missing⟩

private theorem addTaxRow_props (isInc : Bool) (cid : String) (amt : Int) (rs : List YearTaxRow)
    (hrec : ∀ r ∈ rs, r.income - r.expense = r.net) :
    ((addTaxRow isInc cid amt rs).map (·.income)).sum =
      (rs.map (·.income)).sum + (if isInc then amt else 0) ∧
    ((addTaxRow isInc cid amt rs).map (·.expense)).sum =
      (rs.map (·.expense)).sum + (if isInc then 0 else amt) ∧
    ∀ r ∈ addTaxRow isInc cid amt rs, r.income - r.expense = r.net := by
  induction rs with
  | nil =>
    cases isInc <;> simp [addTaxRow] <;> omega
  | cons r rest ih =>
    have hr := hrec r List.mem_cons_self
    have hrest := ih (fun x hx => hrec x (List.mem_cons_of_mem _ hx))
    unfold addTaxRow
    split
    · refine ⟨?_, ?_, ?_⟩
      · simp only [List.map_cons, List.sum_cons]; omega
      · simp only [List.map_cons, List.sum_cons]; omega
      · intro x hx
        rcases List.mem_cons.mp hx with rfl | hx'
        · rfl
        · exact hrec x (List.mem_cons_of_mem _ hx')
    · refine ⟨?_, ?_, ?_⟩
      · simp only [List.map_cons, List.sum_cons, hrest.1]; omega
      · simp only [List.map_cons, List.sum_cons, hrest.2.1]; omega
      · intro x hx
        rcases List.mem_cons.mp hx with rfl | hx'
        · exact hr
        · exact hrest.2.2 x hx'

private theorem sortTaxRows_props (rs : List YearTaxRow) :
    ((sortTaxRows rs).map (·.income)).sum = (rs.map (·.income)).sum ∧
    ((sortTaxRows rs).map (·.expense)).sum = (rs.map (·.expense)).sum ∧
    ∀ x, x ∈ sortTaxRows rs ↔ x ∈ rs := by
  have hins : ∀ (a : YearTaxRow) (l : List YearTaxRow),
      ((insertTaxRow a l).map (·.income)).sum = a.income + (l.map (·.income)).sum ∧
      ((insertTaxRow a l).map (·.expense)).sum = a.expense + (l.map (·.expense)).sum ∧
      ∀ x, x ∈ insertTaxRow a l ↔ x = a ∨ x ∈ l := by
    intro a l
    induction l with
    | nil => simp [insertTaxRow]
    | cons b rest ih =>
      unfold insertTaxRow
      split
      · simp
      · refine ⟨by simp [ih.1]; omega, by simp [ih.2.1]; omega, ?_⟩
        intro x
        simp only [List.mem_cons, ih.2.2]
        constructor
        · rintro (rfl | rfl | h)
          · exact Or.inr (Or.inl rfl)
          · exact Or.inl rfl
          · exact Or.inr (Or.inr h)
        · rintro (rfl | rfl | h)
          · exact Or.inr (Or.inl rfl)
          · exact Or.inl rfl
          · exact Or.inr (Or.inr h)
  induction rs with
  | nil => simp [sortTaxRows]
  | cons a rest ih =>
    unfold sortTaxRows
    have h := hins a (sortTaxRows rest)
    refine ⟨by rw [h.1, ih.1]; simp, by rw [h.2.1, ih.2.1]; simp, ?_⟩
    intro x
    rw [h.2.2, ih.2.2]
    simp

/-- **YearTax conservation and missing-rate honesty**:
1. every row satisfies `income - expense = net`;
2. `totalIncome` and `totalExpense` equal the sums of rated income and expense postings;
3. `(rows.map (·.net)).sum = netIncome = totalIncome - totalExpense`;
4. a currency is listed in `missing` iff some unrated posting had that currency. -/
theorem yearTax_conserves (postings : List TaxPosting) :
    let s := yearTax postings
    (∀ r ∈ s.rows, r.income - r.expense = r.net) ∧
    s.totalIncome = ((postings.filter fun p => !p.noRate && p.isIncome).map (·.amount)).sum ∧
    s.totalExpense = ((postings.filter fun p => !p.noRate && !p.isIncome).map (·.amount)).sum ∧
    (s.rows.map (·.net)).sum = s.netIncome ∧
    s.netIncome + s.totalExpense = s.totalIncome ∧
    ∀ c, c ∈ s.missing ↔ ∃ p ∈ postings, p.noRate = true ∧ p.currency = c := by
  have hfold : ∀ (ps : List TaxPosting) (rs : List YearTaxRow) (ms : List String),
      (∀ r ∈ rs, r.income - r.expense = r.net) →
      let res := ps.foldl
        (fun (acc : List YearTaxRow × List String) p =>
          if p.noRate then (acc.1, insertSortedStr p.currency acc.2)
          else (addTaxRow p.isIncome p.categoryID p.amount acc.1, acc.2))
        (rs, ms)
      (∀ r ∈ res.1, r.income - r.expense = r.net) ∧
      (res.1.map (·.income)).sum = (rs.map (·.income)).sum +
        ((ps.filter fun p => !p.noRate && p.isIncome).map (·.amount)).sum ∧
      (res.1.map (·.expense)).sum = (rs.map (·.expense)).sum +
        ((ps.filter fun p => !p.noRate && !p.isIncome).map (·.amount)).sum ∧
      ∀ c, c ∈ res.2 ↔ c ∈ ms ∨ ∃ p ∈ ps, p.noRate = true ∧ p.currency = c := by
    intro ps
    induction ps with
    | nil => intro rs ms hrec; exact ⟨hrec, by simp, by simp, by intro c; simp⟩
    | cons p rest ih =>
      intro rs ms hrec
      simp only [List.foldl_cons]
      cases hnr : p.noRate
      · simp only [Bool.false_eq_true, ↓reduceIte]
        have hadd := addTaxRow_props p.isIncome p.categoryID p.amount rs hrec
        have hih := ih _ ms hadd.2.2
        refine ⟨hih.1, ?_, ?_, ?_⟩
        · rw [hih.2.1, hadd.1]
          cases hi : p.isIncome <;> simp [hnr, hi] <;> omega
        · rw [hih.2.2.1, hadd.2.1]
          cases hi : p.isIncome <;> simp [hnr, hi] <;> omega
        · intro c
          rw [hih.2.2.2 c]
          constructor
          · rintro (hm | ⟨q, hq, hqn, hqc⟩)
            · exact Or.inl hm
            · exact Or.inr ⟨q, List.mem_cons_of_mem _ hq, hqn, hqc⟩
          · rintro (hm | ⟨q, hq, hqn, hqc⟩)
            · exact Or.inl hm
            · rcases List.mem_cons.mp hq with rfl | hq'
              · rw [hnr] at hqn; cases hqn
              · exact Or.inr ⟨q, hq', hqn, hqc⟩
      · simp only [↓reduceIte]
        have hih := ih rs (insertSortedStr p.currency ms) hrec
        refine ⟨hih.1, ?_, ?_, ?_⟩
        · rw [hih.2.1]; simp [hnr]
        · rw [hih.2.2.1]; simp [hnr]
        · intro c
          rw [hih.2.2.2 c, mem_insertSortedStr]
          constructor
          · rintro ((rfl | hm) | ⟨q, hq, hqn, hqc⟩)
            · exact Or.inr ⟨p, List.mem_cons_self, hnr, rfl⟩
            · exact Or.inl hm
            · exact Or.inr ⟨q, List.mem_cons_of_mem _ hq, hqn, hqc⟩
          · rintro (hm | ⟨q, hq, hqn, hqc⟩)
            · exact Or.inl (Or.inr hm)
            · rcases List.mem_cons.mp hq with rfl | hq'
              · exact Or.inl (Or.inl hqc.symm)
              · exact Or.inr ⟨q, hq', hqn, hqc⟩
  have hnetSum : ∀ (l : List YearTaxRow), (∀ r ∈ l, r.income - r.expense = r.net) →
      (l.map (·.net)).sum = (l.map (·.income)).sum - (l.map (·.expense)).sum := by
    intro l hl
    induction l with
    | nil => simp
    | cons r rest ih =>
      have hr := hl r List.mem_cons_self
      have hrest := ih fun x hx => hl x (List.mem_cons_of_mem _ hx)
      simp only [List.map_cons, List.sum_cons]; omega
  have hf := hfold postings [] [] (by intro _ h; cases h)
  unfold yearTax
  dsimp only
  let acc := postings.foldl
    (fun (acc : List YearTaxRow × List String) p =>
      if p.noRate then (acc.1, insertSortedStr p.currency acc.2)
      else (addTaxRow p.isIncome p.categoryID p.amount acc.1, acc.2))
    ([], [])
  have hsort := sortTaxRows_props acc.1
  have hrecSorted : ∀ r ∈ sortTaxRows acc.1, r.income - r.expense = r.net := by
    intro r hr; exact hf.1 r ((hsort.2.2 r).mp hr)
  refine ⟨hrecSorted, ?_, ?_, ?_, by omega, ?_⟩
  · rw [hsort.1, hf.2.1]; simp
  · rw [hsort.2.1, hf.2.2.1]; simp
  · exact hnetSum _ hrecSorted
  · intro c; have hc := hf.2.2.2 c; simpa using hc

/-! ### 10. Parent category rollup (`reports.RollUpByParentChecked`) -/

/-- Category spend row entering/leaving `RollUpByParentChecked`. -/
structure SpendRow where
  categoryID : String
  amount : Int
  prior : Int
  deltaPct : Int
  hasDelta : Bool
  priorZero : Bool
  deriving DecidableEq, Repr

/-- Accumulates `(amount, prior)` under a root category ID. -/
def addSpendRoot (root : String) (amt prior : Int) : List (String × Int × Int) → List (String × Int × Int)
  | [] => [(root, amt, prior)]
  | (id, a, p) :: rest =>
    if id == root then (id, a + amt, p + prior) :: rest
    else (id, a, p) :: addSpendRoot root amt prior rest

def spendRowBefore (a b : SpendRow) : Bool :=
  if a.amount != b.amount then b.amount < a.amount else a.categoryID < b.categoryID

def insertSpendRow (r : SpendRow) : List SpendRow → List SpendRow
  | [] => [r]
  | x :: xs => if spendRowBefore r x then r :: x :: xs else x :: insertSpendRow r xs

def sortSpendRows : List SpendRow → List SpendRow
  | [] => []
  | r :: rs => insertSpendRow r (sortSpendRows rs)

/-- Rolls per-category spend rows up to their top-level ancestor (given by `rootOf`), recomputing
`deltaPct`, `hasDelta`, and `priorZero`. Mirrors `reports.RollUpByParentChecked`. -/
def rollUpByParent (rootOf : String → String) (rows : List SpendRow) : List SpendRow :=
  let comparisonRan := rows.any fun r => r.hasDelta || r.priorZero
  let grouped := rows.foldl (fun acc r =>
    let root := rootOf r.categoryID
    let target := if root == "" then r.categoryID else root
    addSpendRoot target r.amount r.prior acc) []
  let built := grouped.map fun (id, amt, prior) =>
    if 0 < prior then
      ⟨id, amt, prior, truncDiv ((amt - prior) * 100) prior.natAbs, true, false⟩
    else if comparisonRan && decide (0 < amt) then
      ⟨id, amt, prior, 0, false, true⟩
    else
      ⟨id, amt, prior, 0, false, false⟩
  sortSpendRows built

private theorem addSpendRoot_sum (root : String) (amt prior : Int) (acc : List (String × Int × Int)) :
    ((addSpendRoot root amt prior acc).map fun x => x.2.1).sum =
      (acc.map fun x => x.2.1).sum + amt ∧
    ((addSpendRoot root amt prior acc).map fun x => x.2.2).sum =
      (acc.map fun x => x.2.2).sum + prior := by
  induction acc with
  | nil => simp [addSpendRoot]
  | cons x rest ih =>
    obtain ⟨id, a, p⟩ := x
    unfold addSpendRoot
    split
    · simp only [List.map_cons, List.sum_cons]; constructor <;> omega
    · simp only [List.map_cons, List.sum_cons, ih.1, ih.2]; constructor <;> omega

private theorem sortSpendRows_props (rs : List SpendRow) :
    ((sortSpendRows rs).map (·.amount)).sum = (rs.map (·.amount)).sum ∧
    ((sortSpendRows rs).map (·.prior)).sum = (rs.map (·.prior)).sum ∧
    ∀ x, x ∈ sortSpendRows rs ↔ x ∈ rs := by
  have hins : ∀ (a : SpendRow) (l : List SpendRow),
      ((insertSpendRow a l).map (·.amount)).sum = a.amount + (l.map (·.amount)).sum ∧
      ((insertSpendRow a l).map (·.prior)).sum = a.prior + (l.map (·.prior)).sum ∧
      ∀ x, x ∈ insertSpendRow a l ↔ x = a ∨ x ∈ l := by
    intro a l
    induction l with
    | nil => simp [insertSpendRow]
    | cons b rest ih =>
      unfold insertSpendRow
      split
      · simp
      · refine ⟨by simp [ih.1]; omega, by simp [ih.2.1]; omega, ?_⟩
        intro x
        simp only [List.mem_cons, ih.2.2]
        constructor
        · rintro (rfl | rfl | h)
          · exact Or.inr (Or.inl rfl)
          · exact Or.inl rfl
          · exact Or.inr (Or.inr h)
        · rintro (rfl | rfl | h)
          · exact Or.inr (Or.inl rfl)
          · exact Or.inl rfl
          · exact Or.inr (Or.inr h)
  induction rs with
  | nil => simp [sortSpendRows]
  | cons a rest ih =>
    unfold sortSpendRows
    have h := hins a (sortSpendRows rest)
    refine ⟨by rw [h.1, ih.1]; simp, by rw [h.2.1, ih.2.1]; simp, ?_⟩
    intro x
    rw [h.2.2, ih.2.2]
    simp

/-- **RollUpByParentChecked conservation and delta invariants**:
1. current amounts sum to the original current total;
2. prior amounts sum to the original prior total;
3. `hasDelta` and `priorZero` are mutually exclusive;
4. `hasDelta = true` implies `0 < prior` and exact truncated percentage change;
5. `priorZero = true` implies `prior ≤ 0 ∧ 0 < amount`. -/
theorem rollUpByParent_conserves (rootOf : String → String) (rows : List SpendRow) :
    let out := rollUpByParent rootOf rows
    (out.map (·.amount)).sum = (rows.map (·.amount)).sum ∧
    (out.map (·.prior)).sum = (rows.map (·.prior)).sum ∧
    ∀ r ∈ out,
      ¬(r.hasDelta = true ∧ r.priorZero = true) ∧
      (r.hasDelta = true → 0 < r.prior ∧ r.deltaPct = truncDiv ((r.amount - r.prior) * 100) r.prior.natAbs) ∧
      (r.priorZero = true → r.prior ≤ 0 ∧ 0 < r.amount) := by
  have hfold : ∀ (rs : List SpendRow) (acc : List (String × Int × Int)),
      let g := rs.foldl (fun a r =>
        let root := rootOf r.categoryID
        let target := if root == "" then r.categoryID else root
        addSpendRoot target r.amount r.prior a) acc
      (g.map fun x => x.2.1).sum = (acc.map fun x => x.2.1).sum + (rs.map (·.amount)).sum ∧
      (g.map fun x => x.2.2).sum = (acc.map fun x => x.2.2).sum + (rs.map (·.prior)).sum := by
    intro rs
    induction rs with
    | nil => intro acc; simp
    | cons r rest ih =>
      intro acc
      dsimp only
      simp only [List.foldl_cons, List.map_cons, List.sum_cons]
      let target := if (rootOf r.categoryID == "") = true then r.categoryID else rootOf r.categoryID
      have hih := ih (addSpendRoot target r.amount r.prior acc)
      have hadd := addSpendRoot_sum target r.amount r.prior acc
      dsimp only at hih
      constructor
      · rw [hih.1, hadd.1]; omega
      · rw [hih.2, hadd.2]; omega
  have hbuiltSum : ∀ (comp : Bool) (g : List (String × Int × Int)),
      ((g.map fun x =>
          if 0 < x.2.2 then SpendRow.mk x.1 x.2.1 x.2.2 (truncDiv ((x.2.1 - x.2.2) * 100) x.2.2.natAbs) true false
          else if comp && decide (0 < x.2.1) then SpendRow.mk x.1 x.2.1 x.2.2 0 false true
          else SpendRow.mk x.1 x.2.1 x.2.2 0 false false).map (·.amount)).sum =
        (g.map fun x => x.2.1).sum ∧
      ((g.map fun x =>
          if 0 < x.2.2 then SpendRow.mk x.1 x.2.1 x.2.2 (truncDiv ((x.2.1 - x.2.2) * 100) x.2.2.natAbs) true false
          else if comp && decide (0 < x.2.1) then SpendRow.mk x.1 x.2.1 x.2.2 0 false true
          else SpendRow.mk x.1 x.2.1 x.2.2 0 false false).map (·.prior)).sum =
        (g.map fun x => x.2.2).sum := by
    intro comp g
    induction g with
    | nil => simp
    | cons x rest ih =>
      obtain ⟨id, amt, prior⟩ := x
      simp only [List.map_cons, List.sum_cons]
      by_cases hp : 0 < prior
      · simp only [hp, ↓reduceIte, ih.1, ih.2, and_self]
      · simp only [hp, ↓reduceIte]
        by_cases hc : comp && decide (0 < amt)
        · simp only [hc, ↓reduceIte, ih.1, ih.2, and_self]
        · simp only [hc, Bool.false_eq_true, ↓reduceIte, ih.1, ih.2, and_self]
  unfold rollUpByParent
  dsimp only
  let comp := rows.any fun r => r.hasDelta || r.priorZero
  let grouped := rows.foldl (fun acc r =>
    let root := rootOf r.categoryID
    let target := if root == "" then r.categoryID else root
    addSpendRoot target r.amount r.prior acc) []
  let built := grouped.map fun x =>
    if 0 < x.2.2 then SpendRow.mk x.1 x.2.1 x.2.2 (truncDiv ((x.2.1 - x.2.2) * 100) x.2.2.natAbs) true false
    else if comp && decide (0 < x.2.1) then SpendRow.mk x.1 x.2.1 x.2.2 0 false true
    else SpendRow.mk x.1 x.2.1 x.2.2 0 false false
  have hsort := sortSpendRows_props built
  have hbs := hbuiltSum comp grouped
  have hf := hfold rows []
  refine ⟨?_, ?_, ?_⟩
  · change ((sortSpendRows built).map (·.amount)).sum = (rows.map (·.amount)).sum
    rw [hsort.1, hbs.1, hf.1]; simp
  · change ((sortSpendRows built).map (·.prior)).sum = (rows.map (·.prior)).sum
    rw [hsort.2.1, hbs.2, hf.2]; simp
  · intro r hr
    have hmem := (hsort.2.2 r).mp hr
    obtain ⟨⟨id, amt, prior⟩, _, rfl⟩ := List.mem_map.mp hmem
    by_cases hp : 0 < prior
    · simp [hp]
    · rw [ite_eq_right hp]
      by_cases hc : comp && decide (0 < amt)
      · rw [ite_eq_left hc]
        have hamt : 0 < amt := of_decide_eq_true (Bool.and_eq_true _ _ |>.mp hc).2
        simp; omega
      · rw [ite_eq_right hc]; simp

/-! ### 11. Trim targets (`reports.TrimTargets`) -/

/-- One trim suggestion (`reports.TrimTarget`). -/
structure TrimTarget where
  categoryID : String
  medianMinor : Int
  recentAvgMinor : Int
  monthlySaveMinor : Int
  deriving DecidableEq, Repr

/-- Insertion sort for `List Int` ascending. -/
def insertIntAsc (x : Int) : List Int → List Int
  | [] => [x]
  | y :: ys => if x < y then x :: y :: ys else y :: insertIntAsc x ys

def sortIntAsc : List Int → List Int
  | [] => []
  | x :: xs => insertIntAsc x (sortIntAsc xs)

/-- Exact median of a non-empty list of integers, matching `medianInt64` in `annual.go`
(middle element for odd length, truncated average of the two middle elements for even length). -/
def medianInt (vs : List Int) : Int :=
  let s := sortIntAsc vs
  let mid := s.length / 2
  if s.length % 2 = 1 then
    (s[mid]?).getD 0
  else
    truncDiv ((s[mid - 1]?).getD 0 + (s[mid]?).getD 0) 2

/-- Last 3 elements of a list (assumes length ≥ 3). -/
def lastThree (vs : List Int) : List Int :=
  vs.drop (vs.length - 3)

def insertTrimDesc (t : TrimTarget) : List TrimTarget → List TrimTarget
  | [] => [t]
  | x :: xs => if x.monthlySaveMinor ≤ t.monthlySaveMinor then t :: x :: xs else x :: insertTrimDesc t xs

def sortTrimsDesc : List TrimTarget → List TrimTarget
  | [] => []
  | t :: ts => insertTrimDesc t (sortTrimsDesc ts)

/-- Evaluates a single `(categoryID, spendSeries)` trend for a trim target. -/
def evalTrim (minMonthly : Int) (cid : String) (spend : List Int) : Option TrimTarget :=
  if spend.length < 4 then none
  else
    let med := medianInt spend
    if med ≤ 0 then none
    else
      let recent := lastThree spend
      let avg := truncDiv recent.sum 3
      if avg < minMonthly then none
      else
        let save := avg - med
        if 0 < save then some ⟨cid, med, avg, save⟩ else none

/-- Scans category monthly trends for trim targets, returning the top `n` by monthly savings
(descending, stable on ties). Mirrors `reports.TrimTargets`. -/
def trimTargets (trends : List (String × List Int)) (minMonthly : Int) (n : Nat) : List TrimTarget :=
  let raw := trends.filterMap fun (cid, spend) => evalTrim minMonthly cid spend
  (sortTrimsDesc raw).take n

private theorem mem_insertTrimDesc (t x : TrimTarget) (l : List TrimTarget) :
    x ∈ insertTrimDesc t l ↔ x = t ∨ x ∈ l := by
  induction l with
  | nil => simp [insertTrimDesc]
  | cons a rest ih =>
    unfold insertTrimDesc
    split
    · simp
    · simp only [List.mem_cons, ih]
      constructor
      · rintro (rfl | rfl | h)
        · exact Or.inr (Or.inl rfl)
        · exact Or.inl rfl
        · exact Or.inr (Or.inr h)
      · rintro (rfl | rfl | h)
        · exact Or.inr (Or.inl rfl)
        · exact Or.inl rfl
        · exact Or.inr (Or.inr h)

private theorem mem_sortTrimsDesc (x : TrimTarget) (l : List TrimTarget) :
    x ∈ sortTrimsDesc l ↔ x ∈ l := by
  induction l with
  | nil => simp [sortTrimsDesc]
  | cons a rest ih => simp [sortTrimsDesc, mem_insertTrimDesc, ih]

/-- **TrimTargets invariants**: at most `n` targets are returned, and every returned target has
`0 < median`, `minMonthly ≤ recentAvg`, `0 < monthlySave`, and `median + monthlySave = recentAvg`. -/
theorem trimTargets_valid (trends : List (String × List Int)) (minMonthly : Int) (n : Nat) :
    let out := trimTargets trends minMonthly n
    out.length ≤ n ∧
    ∀ t ∈ out,
      0 < t.medianMinor ∧
      minMonthly ≤ t.recentAvgMinor ∧
      0 < t.monthlySaveMinor ∧
      t.medianMinor + t.monthlySaveMinor = t.recentAvgMinor := by
  unfold trimTargets
  dsimp only
  refine ⟨List.length_take_le n _, ?_⟩
  intro t ht
  have hmem := (mem_sortTrimsDesc t _).mp (List.mem_of_mem_take ht)
  obtain ⟨⟨cid, spend⟩, _, heval⟩ := List.mem_filterMap.mp hmem
  unfold evalTrim at heval
  by_cases hlen : spend.length < 4
  · rw [ite_eq_left hlen] at heval; cases heval
  · rw [ite_eq_right hlen] at heval; dsimp only at heval
    by_cases hmed : medianInt spend ≤ 0
    · rw [ite_eq_left hmed] at heval; cases heval
    · rw [ite_eq_right hmed] at heval
      by_cases havg : truncDiv (lastThree spend).sum 3 < minMonthly
      · rw [ite_eq_left havg] at heval; cases heval
      · rw [ite_eq_right havg] at heval
        by_cases hsave : 0 < truncDiv (lastThree spend).sum 3 - medianInt spend
        · rw [ite_eq_left hsave] at heval
          cases heval
          dsimp only
          exact ⟨by omega, by omega, hsave, by omega⟩
        · rw [ite_eq_right hsave] at heval; cases heval

/-- **Constant spending produces no trim target**: a category spending the same amount `c` every
month has `median = recentAvg = c`, so `monthlySave = 0` and it is never flagged. -/
theorem evalTrim_constant (minMonthly : Int) (cid : String) (k : Nat) (c : Int) :
    evalTrim minMonthly cid (List.replicate k c) = none := by
  have hins : ∀ (j : Nat), insertIntAsc c (List.replicate j c) = List.replicate (j + 1) c := by
    intro j
    induction j with
    | zero => rfl
    | succ q ihq =>
      simp only [List.replicate_succ, insertIntAsc]
      rw [ite_eq_right (by omega), ihq]
      rfl
  have hsortRep : ∀ (m : Nat), sortIntAsc (List.replicate m c) = List.replicate m c := by
    intro m
    induction m with
    | zero => rfl
    | succ m ih =>
      simp only [List.replicate_succ, sortIntAsc, ih]
      exact hins m
  have hgetRep : ∀ (m i : Nat), i < m → ((List.replicate m c)[i]?).getD 0 = c := by
    intro m i hi
    rw [List.getElem?_replicate, ite_eq_left hi]
    rfl
  unfold evalTrim
  by_cases hlen : (List.replicate k c).length < 4
  · rw [ite_eq_left hlen]
  · rw [ite_eq_right hlen]; dsimp only
    rw [List.length_replicate] at hlen
    have hmed : medianInt (List.replicate k c) = c := by
      unfold medianInt
      dsimp only
      rw [hsortRep k, List.length_replicate]
      by_cases hodd : k % 2 = 1
      · rw [ite_eq_left hodd]
        exact hgetRep k (k / 2) (by omega)
      · rw [ite_eq_right hodd]
        rw [hgetRep k (k / 2 - 1) (by omega), hgetRep k (k / 2) (by omega)]
        have h2 : c + c = c * (2 : Nat) := by omega
        rw [h2]
        exact truncDiv_exact c 2 (by decide)
    rw [hmed]
    by_cases hc : c ≤ 0
    · rw [ite_eq_left hc]
    · rw [ite_eq_right hc]
      have hlast : lastThree (List.replicate k c) = [c, c, c] := by
        unfold lastThree
        rw [List.length_replicate, List.drop_replicate]
        have h3 : k - (k - 3) = 3 := by omega
        rw [h3]; rfl
      rw [hlast]
      have hsum3 : ([c, c, c] : List Int).sum = c * (3 : Nat) := by simp; omega
      rw [hsum3, truncDiv_exact c 3 (by decide)]
      by_cases hmin : c < minMonthly
      · rw [ite_eq_left hmin]
      · rw [ite_eq_right hmin]; rw [ite_eq_right (by omega)]

end CashFlux.ReportsCore
