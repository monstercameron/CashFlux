/-
SPDX-License-Identifier: MIT

Multi-currency capital-gains gathering and conversion reconciliation.
Go: internal/capgains (capgains.go: Gather, Books.sale, Summary.add).

Each sale converts proceeds, total gain, and long-term gain once to the household currency
(respecting 0-, 2-, and 3-decimal minor-unit scales), then derives short-term gain = gain − long
and cost basis = proceeds − gain so that short + long = gain and proceeds − cost = gain hold to
the last minor unit both per sale and across the gathered summary.
-/
import CashFlux.CurrencyConvert

namespace CashFlux.CapGainsGather

open CashFlux CashFlux.MainCurrency CashFlux.CurrencyConvert

/-! ### Types -/

/-- Reason a sale is excluded from summary totals (`capgains.Why`). -/
inductive Why where
  | included
  | costUnknown
  | currencyUnclear
  | noRate
  deriving DecidableEq, Repr

/-- Exchange-rate info for a sale's currency relative to the household base currency:
`none` when no rate is known; `some (worth, fromScale)` when one major unit of the sale currency
is `fromScale` minor units and worth `worth` base major units. -/
abbrev RateInfo := Option (Worth × Nat)

/-- Raw realized sale entering `capgains.Gather` (already within `[from, until)`). -/
structure RawSale where
  knownCurrency : Bool
  currency : String
  costUnknown : Bool
  proceeds : Int
  gain : Int
  longGain : Int
  rate : RateInfo
  deriving DecidableEq, Repr

/-- Converted (or left-out) sale produced by `Books.sale`. -/
structure Sale where
  left : Why
  currency : String
  received : Int
  cost : Int
  gain : Int
  short : Int
  long : Int
  deriving DecidableEq, Repr

/-- Gathered capital-gains summary (`capgains.Summary`). -/
structure Summary where
  sales : List Sale
  shortTerm : Int
  longTerm : Int
  net : Int
  proceeds : Int
  basis : Int
  missing : List String
  noCost : Nat
  unclear : Nat
  deriving DecidableEq, Repr

/-- Inserts a currency code into a sorted deduplicated list. -/
def insertSorted (s : String) : List String → List String
  | [] => [s]
  | x :: xs =>
    if s == x then x :: xs
    else if s < x then s :: x :: xs
    else x :: insertSorted s xs

theorem mem_insertSorted (s t : String) (xs : List String) :
    t ∈ insertSorted s xs ↔ t = s ∨ t ∈ xs := by
  induction xs with
  | nil => simp [insertSorted]
  | cons x rest ih =>
    unfold insertSorted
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

/-! ### Single-sale conversion (`Books.sale`) -/

/-- Converts one realized sale to the household's base currency (with `baseScale` minor units per
major unit) and derives `short = gain - long` and `cost = received - gain`.
Mirrors `Books.sale` in `internal/capgains/capgains.go`. -/
def convertSale (base : String) (baseScale : Nat) (raw : RawSale) : Sale :=
  if !raw.knownCurrency then
    ⟨.currencyUnclear, raw.currency, 0, 0, 0, 0, 0⟩
  else if raw.costUnknown then
    ⟨.costUnknown, raw.currency, raw.proceeds, 0, 0, 0, 0⟩
  else
    match raw.rate with
    | none =>
      ⟨.noRate, raw.currency, raw.proceeds, raw.proceeds - raw.gain, raw.gain,
       raw.gain - raw.longGain, raw.longGain⟩
    | some (w, fromScale) =>
      let conv (x : Int) : Int := convertCross w one fromScale baseScale x
      let received := conv raw.proceeds
      let gain := conv raw.gain
      let long := conv raw.longGain
      ⟨.included, base, received, received - gain, gain, gain - long, long⟩

/-- **Per-sale short + long = gain**: holds for every sale regardless of currency, exchange rate,
or exclusion reason. -/
theorem convertSale_short_plus_long (base : String) (baseScale : Nat) (raw : RawSale) :
    let s := convertSale base baseScale raw
    s.short + s.long = s.gain := by
  unfold convertSale
  cases hk : raw.knownCurrency
  · simp
  · cases hc : raw.costUnknown
    · cases hr : raw.rate with
      | none => simp
      | some p => simp
    · simp

/-- **Per-sale proceeds − cost = gain**: holds for every sale whose cost is known (both converted
included sales and unrated sales in their own currency, as well as currency-unclear zero sales). -/
theorem convertSale_proceeds_sub_cost (base : String) (baseScale : Nat) (raw : RawSale)
    (hknownCost : raw.costUnknown = false ∨ raw.knownCurrency = false) :
    let s := convertSale base baseScale raw
    s.received - s.cost = s.gain := by
  unfold convertSale
  cases hk : raw.knownCurrency
  · simp
  · cases hc : raw.costUnknown
    · cases hr : raw.rate with
      | none => simp; omega
      | some p => simp; omega
    · rcases hknownCost with h1 | h2
      · rw [hc] at h1; cases h1
      · rw [hk] at h2; cases h2

/-- **Same-currency identity**: a sale already in the household currency (`w = 1/1`,
`fromScale = baseScale > 0`) converts without any rounding drift. -/
theorem convertSale_same_currency (base : String) (baseScale : Nat) (hs : 0 < baseScale)
    (raw : RawSale) (hk : raw.knownCurrency = true) (hc : raw.costUnknown = false)
    (hr : raw.rate = some (one, baseScale)) :
    convertSale base baseScale raw =
      ⟨.included, base, raw.proceeds, raw.proceeds - raw.gain, raw.gain,
       raw.gain - raw.longGain, raw.longGain⟩ := by
  unfold convertSale
  simp only [hk, hc, hr, Bool.not_true, Bool.false_eq_true, ↓reduceIte]
  have hsame : ∀ x, convertCross one one baseScale baseScale x = x := fun x =>
    convertCross_same one baseScale x (by decide) (by decide) hs
  rw [hsame raw.proceeds, hsame raw.gain, hsame raw.longGain]

/-- **Per-sale conversion accuracy**: for an included sale converted at rate `w` with positive
`w.den` and `fromScale`, `received`, `gain`, and `long` are each within half a base minor unit of
their exact rational value, and derived `short` and `cost` are each within one base minor unit of
their exact rational value. -/
theorem convertSale_accurate (base : String) (baseScale : Nat) (raw : RawSale)
    (w : Worth) (fromScale : Nat) (hwd : 0 < w.den) (hfs : 0 < fromScale)
    (hk : raw.knownCurrency = true) (hc : raw.costUnknown = false)
    (hr : raw.rate = some (w, fromScale)) :
    let s := convertSale base baseScale raw
    let den : Nat := w.den * 1 * fromScale
    let num : Int := ((w.num * 1 * baseScale : Nat) : Int)
    -- Direct conversions: within 1/2 base minor unit
    (2 * (s.received * den - raw.proceeds * num) ≤ den ∧
     -(den : Int) ≤ 2 * (s.received * den - raw.proceeds * num)) ∧
    (2 * (s.gain * den - raw.gain * num) ≤ den ∧
     -(den : Int) ≤ 2 * (s.gain * den - raw.gain * num)) ∧
    (2 * (s.long * den - raw.longGain * num) ≤ den ∧
     -(den : Int) ≤ 2 * (s.long * den - raw.longGain * num)) ∧
    -- Derived short and cost: within 1 base minor unit
    (s.short * den - (raw.gain - raw.longGain) * num ≤ den ∧
     -(den : Int) ≤ s.short * den - (raw.gain - raw.longGain) * num) ∧
    (s.cost * den - (raw.proceeds - raw.gain) * num ≤ den ∧
     -(den : Int) ≤ s.cost * den - (raw.proceeds - raw.gain) * num) := by
  have hrec := convertCross_accurate w one fromScale baseScale raw.proceeds hwd (by decide) hfs
  have hgain := convertCross_accurate w one fromScale baseScale raw.gain hwd (by decide) hfs
  have hlong := convertCross_accurate w one fromScale baseScale raw.longGain hwd (by decide) hfs
  unfold convertSale
  simp only [hk, hc, hr, Bool.not_true, Bool.false_eq_true, ↓reduceIte]
  dsimp only [one] at hrec hgain hlong ⊢
  refine ⟨hrec, hgain, hlong, ?_, ?_⟩
  · rw [Int.sub_mul, Int.sub_mul]
    constructor <;> omega
  · rw [Int.sub_mul, Int.sub_mul]
    constructor <;> omega

/-! ### Multi-currency gathering (`capgains.Gather`) -/

/-- Adds one converted sale into the running `Summary`. Mirrors `Gather` loop + `Summary.add`. -/
def gatherStep (acc : Summary) (s : Sale) : Summary :=
  let acc' := { acc with sales := acc.sales ++ [s] }
  match s.left with
  | .noRate => { acc' with missing := insertSorted s.currency acc'.missing }
  | .costUnknown => { acc' with noCost := acc'.noCost + 1 }
  | .currencyUnclear => { acc' with unclear := acc'.unclear + 1 }
  | .included =>
    { acc' with
      proceeds := acc'.proceeds + s.received
      basis := acc'.basis + s.cost
      net := acc'.net + s.gain
      shortTerm := acc'.shortTerm + s.short
      longTerm := acc'.longTerm + s.long }

/-- Gathers converted sales across any mix of currencies into a `Summary`.
Mirrors `capgains.Gather` in `internal/capgains/capgains.go`. -/
def gather (base : String) (baseScale : Nat) (raws : List RawSale) : Summary :=
  let converted := raws.map (convertSale base baseScale)
  converted.foldl gatherStep ⟨[], 0, 0, 0, 0, 0, [], 0, 0⟩

private theorem gather_foldl_invariants (sales : List Sale) (acc : Summary)
    (hsales : ∀ s ∈ sales, s.left = .included → s.short + s.long = s.gain ∧ s.received - s.cost = s.gain) :
    let res := sales.foldl gatherStep acc
    let inc := sales.filter fun s => s.left == .included
    res.shortTerm = acc.shortTerm + (inc.map (·.short)).sum ∧
    res.longTerm = acc.longTerm + (inc.map (·.long)).sum ∧
    res.net = acc.net + (inc.map (·.gain)).sum ∧
    res.proceeds = acc.proceeds + (inc.map (·.received)).sum ∧
    res.basis = acc.basis + (inc.map (·.cost)).sum ∧
    res.noCost = acc.noCost + (sales.filter fun s => s.left == .costUnknown).length ∧
    res.unclear = acc.unclear + (sales.filter fun s => s.left == .currencyUnclear).length ∧
    (∀ c, c ∈ res.missing ↔ c ∈ acc.missing ∨ ∃ s ∈ sales, s.left = .noRate ∧ s.currency = c) ∧
    (acc.shortTerm + acc.longTerm = acc.net → res.shortTerm + res.longTerm = res.net) ∧
    (acc.proceeds - acc.basis = acc.net → res.proceeds - res.basis = res.net) := by
  induction sales generalizing acc with
  | nil =>
    simp
  | cons s rest ih =>
    have hrest : ∀ x ∈ rest, x.left = .included → x.short + x.long = x.gain ∧ x.received - x.cost = x.gain :=
      fun x hx => hsales x (List.mem_cons_of_mem _ hx)
    have hih := ih (gatherStep acc s) hrest
    simp only [List.foldl_cons]
    unfold gatherStep at hih ⊢
    cases hl : s.left
    · -- .included
      have hs := hsales s List.mem_cons_self hl
      simp only [hl, beq_self_eq_true, List.filter_cons, ↓reduceIte,
        List.map_cons, List.sum_cons] at hih ⊢
      refine ⟨by omega, by omega, by omega, by omega, by omega, hih.2.2.2.2.2.1,
              hih.2.2.2.2.2.2.1, ?_, ?_, ?_⟩
      · intro c
        rw [hih.2.2.2.2.2.2.2.1 c]
        constructor
        · rintro (hm | ⟨x, hx, hxl, hxc⟩)
          · exact Or.inl hm
          · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, hxl, hxc⟩
        · rintro (hm | ⟨x, hx, hxl, hxc⟩)
          · exact Or.inl hm
          · rcases List.mem_cons.mp hx with rfl | hx'
            · rw [hl] at hxl; cases hxl
            · exact Or.inr ⟨x, hx', hxl, hxc⟩
      · intro hacc; exact hih.2.2.2.2.2.2.2.2.1 (by omega)
      · intro hacc; exact hih.2.2.2.2.2.2.2.2.2 (by omega)
    · -- .costUnknown
      simp only [hl, beq_self_eq_true, List.filter_cons, ↓reduceIte,
        List.length_cons] at hih ⊢
      refine ⟨hih.1, hih.2.1, hih.2.2.1, hih.2.2.2.1, hih.2.2.2.2.1,
              by omega, hih.2.2.2.2.2.2.1, ?_, hih.2.2.2.2.2.2.2.2.1, hih.2.2.2.2.2.2.2.2.2⟩
      intro c
      rw [hih.2.2.2.2.2.2.2.1 c]
      constructor
      · rintro (hm | ⟨x, hx, hxl, hxc⟩)
        · exact Or.inl hm
        · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, hxl, hxc⟩
      · rintro (hm | ⟨x, hx, hxl, hxc⟩)
        · exact Or.inl hm
        · rcases List.mem_cons.mp hx with rfl | hx'
          · rw [hl] at hxl; cases hxl
          · exact Or.inr ⟨x, hx', hxl, hxc⟩
    · -- .currencyUnclear
      simp only [hl, beq_self_eq_true, List.filter_cons, ↓reduceIte,
        List.length_cons] at hih ⊢
      refine ⟨hih.1, hih.2.1, hih.2.2.1, hih.2.2.2.1, hih.2.2.2.2.1,
              hih.2.2.2.2.2.1, by omega, ?_, hih.2.2.2.2.2.2.2.2.1, hih.2.2.2.2.2.2.2.2.2⟩
      intro c
      rw [hih.2.2.2.2.2.2.2.1 c]
      constructor
      · rintro (hm | ⟨x, hx, hxl, hxc⟩)
        · exact Or.inl hm
        · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, hxl, hxc⟩
      · rintro (hm | ⟨x, hx, hxl, hxc⟩)
        · exact Or.inl hm
        · rcases List.mem_cons.mp hx with rfl | hx'
          · rw [hl] at hxl; cases hxl
          · exact Or.inr ⟨x, hx', hxl, hxc⟩
    · -- .noRate
      simp only [hl, List.filter_cons] at hih ⊢
      refine ⟨hih.1, hih.2.1, hih.2.2.1, hih.2.2.2.1, hih.2.2.2.2.1,
              hih.2.2.2.2.2.1, hih.2.2.2.2.2.2.1, ?_, hih.2.2.2.2.2.2.2.2.1, hih.2.2.2.2.2.2.2.2.2⟩
      intro c
      rw [hih.2.2.2.2.2.2.2.1 c, mem_insertSorted]
      constructor
      · rintro ((rfl | hm) | ⟨x, hx, hxl, hxc⟩)
        · exact Or.inr ⟨s, List.mem_cons_self, hl, rfl⟩
        · exact Or.inl hm
        · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, hxl, hxc⟩
      · rintro (hm | ⟨x, hx, hxl, hxc⟩)
        · exact Or.inl (Or.inr hm)
        · rcases List.mem_cons.mp hx with rfl | hx'
          · exact Or.inl (Or.inl hxc.symm)
          · exact Or.inr ⟨x, hx', hxl, hxc⟩

/-- **Multi-currency Gather reconciliation**: after converting sales across any combination of
currencies (including 0-, 2-, and 3-decimal currencies, missing rates, unknown cost, and unclear
currency):
1. `shortTerm + longTerm = net` (to the cent);
2. `proceeds - basis = net` (to the cent);
3. each summary total equals the exact sum of the corresponding field over included sales;
4. `noCost` and `unclear` count the excluded sales accurately;
5. `missing` contains a currency iff some sale had no rate for that currency. -/
theorem gather_conserves (base : String) (baseScale : Nat) (raws : List RawSale) :
    let sum := gather base baseScale raws
    let conv := raws.map (convertSale base baseScale)
    let inc := conv.filter fun s => s.left == .included
    sum.shortTerm + sum.longTerm = sum.net ∧
    sum.proceeds - sum.basis = sum.net ∧
    sum.shortTerm = (inc.map (·.short)).sum ∧
    sum.longTerm = (inc.map (·.long)).sum ∧
    sum.net = (inc.map (·.gain)).sum ∧
    sum.proceeds = (inc.map (·.received)).sum ∧
    sum.basis = (inc.map (·.cost)).sum ∧
    sum.noCost = (conv.filter fun s => s.left == .costUnknown).length ∧
    sum.unclear = (conv.filter fun s => s.left == .currencyUnclear).length ∧
    ∀ c, c ∈ sum.missing ↔ ∃ s ∈ conv, s.left = .noRate ∧ s.currency = c := by
  have hsales : ∀ s ∈ raws.map (convertSale base baseScale), s.left = .included →
      s.short + s.long = s.gain ∧ s.received - s.cost = s.gain := by
    intro s hs hinc
    obtain ⟨raw, _, rfl⟩ := List.mem_map.mp hs
    have hknown : raw.costUnknown = false ∨ raw.knownCurrency = false := by
      cases hc : raw.costUnknown
      · exact Or.inl rfl
      · cases hk : raw.knownCurrency
        · exact Or.inr rfl
        · unfold convertSale at hinc
          simp [hk, hc] at hinc
    exact ⟨convertSale_short_plus_long base baseScale raw,
           convertSale_proceeds_sub_cost base baseScale raw hknown⟩
  have h := gather_foldl_invariants (raws.map (convertSale base baseScale))
    ⟨[], 0, 0, 0, 0, 0, [], 0, 0⟩ hsales
  unfold gather
  dsimp only at h ⊢
  refine ⟨h.2.2.2.2.2.2.2.2.1 rfl, h.2.2.2.2.2.2.2.2.2 rfl, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_⟩
  · simpa using h.1
  · simpa using h.2.1
  · simpa using h.2.2.1
  · simpa using h.2.2.2.1
  · simpa using h.2.2.2.2.1
  · simpa using h.2.2.2.2.2.1
  · simpa using h.2.2.2.2.2.2.1
  · intro c; simpa using h.2.2.2.2.2.2.2.1 c

/-- **Excluded sales contribute zero**: appending a sale with `knownCurrency = false`,
`costUnknown = true`, or `rate = none` changes none of the five money totals. -/
theorem gather_excluded_zero_effect (base : String) (baseScale : Nat)
    (raws : List RawSale) (extra : RawSale)
    (hexcl : extra.knownCurrency = false ∨ extra.costUnknown = true ∨ extra.rate = none) :
    let s1 := gather base baseScale raws
    let s2 := gather base baseScale (raws ++ [extra])
    s2.shortTerm = s1.shortTerm ∧ s2.longTerm = s1.longTerm ∧ s2.net = s1.net ∧
    s2.proceeds = s1.proceeds ∧ s2.basis = s1.basis := by
  have hnotInc : (convertSale base baseScale extra).left ≠ .included := by
    unfold convertSale
    rcases hexcl with hk | hc | hr
    · simp [hk]
    · cases hk : extra.knownCurrency
      · simp
      · simp [hc]
    · cases hk : extra.knownCurrency
      · simp
      · cases hc : extra.costUnknown
        · simp [hr]
        · simp
  unfold gather
  simp only [List.map_append, List.map_cons, List.map_nil, List.foldl_append, List.foldl_cons,
    List.foldl_nil]
  unfold gatherStep
  cases hl : (convertSale base baseScale extra).left
  · exact absurd hl hnotInc
  · exact ⟨rfl, rfl, rfl, rfl, rfl⟩
  · exact ⟨rfl, rfl, rfl, rfl, rfl⟩
  · exact ⟨rfl, rfl, rfl, rfl, rfl⟩

end CashFlux.CapGainsGather
