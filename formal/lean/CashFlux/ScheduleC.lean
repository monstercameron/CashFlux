/-
SPDX-License-Identifier: MIT

Schedule C tax-year form line mapping and deductible expense grouping for live app functions
(verified linked into cmd/cashflux-web):
- internal/schedulec (Form, LineOf)
- internal/kernel/reports/tax.go (deductible: TaxLine grouping, total conservation, missing FX rates)
-/
namespace CashFlux.ScheduleC

/-! ### Schedule C form-line taxonomy by tax year (`schedulec.Form`, `schedulec.LineOf`) -/

/-- The 22 Schedule C line slots on the 2018-2025 forms (key 8, vehicle loan interest,
did not have its own line and merged into slot 9, other interest). -/
def slotsBefore2026 : List Nat :=
  [1, 2, 3, 4, 5, 6, 7, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23]

/-- The 23 Schedule C line slots from 2026 onward (key 8 is line 16b, vehicle loan interest;
key 9 shifts to line 16c, other interest). -/
def slotsFrom2026 : List Nat :=
  [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23]

/-- Ordered Schedule C form slots for `year`, matching `schedulec.Form`. -/
def formSlots (year : Nat) : List Nat :=
  if year < 2026 then slotsBefore2026 else slotsFrom2026

/-- Maps a category's stored Schedule C key (`1..23`, or `0` / out-of-range when unassigned)
to the form slot of `year` (`0` means unassigned). Matching `schedulec.LineOf`:
before 2026, key `8` (`16-vehicle`) lands on slot `9` (`16b`, other interest). -/
def formSlot (key year : Nat) : Nat :=
  if 1 ≤ key ∧ key ≤ 23 then
    if key = 8 ∧ year < 2026 then 9 else key
  else 0

/-- Number of times `target` appears in `ks`. -/
def countEq (target : Nat) : List Nat → Nat
  | [] => 0
  | s :: rest => (if target = s then 1 else 0) + countEq target rest

theorem countEq_zero_slotsBefore2026 : countEq 0 slotsBefore2026 = 0 := rfl

theorem countEq_zero_slotsFrom2026 : countEq 0 slotsFrom2026 = 0 := rfl

theorem countEq_zero_formSlots (year : Nat) : countEq 0 (formSlots year) = 0 := by
  unfold formSlots
  by_cases h : year < 2026
  · rw [ite_eq_left h]; exact countEq_zero_slotsBefore2026
  · rw [ite_eq_right h]; exact countEq_zero_slotsFrom2026

theorem countEq_slotsBefore2026 : ∀ s, 1 ≤ s ∧ s ≤ 23 ∧ s ≠ 8 → countEq s slotsBefore2026 = 1
  | 0, h => by omega
  | 1, _ => rfl | 2, _ => rfl | 3, _ => rfl | 4, _ => rfl | 5, _ => rfl | 6, _ => rfl | 7, _ => rfl
  | 8, h => by omega
  | 9, _ => rfl | 10, _ => rfl | 11, _ => rfl | 12, _ => rfl | 13, _ => rfl | 14, _ => rfl
  | 15, _ => rfl | 16, _ => rfl | 17, _ => rfl | 18, _ => rfl | 19, _ => rfl | 20, _ => rfl
  | 21, _ => rfl | 22, _ => rfl | 23, _ => rfl
  | _ + 24, h => by omega

theorem countEq_slotsFrom2026 : ∀ s, 1 ≤ s ∧ s ≤ 23 → countEq s slotsFrom2026 = 1
  | 0, h => by omega
  | 1, _ => rfl | 2, _ => rfl | 3, _ => rfl | 4, _ => rfl | 5, _ => rfl | 6, _ => rfl | 7, _ => rfl
  | 8, _ => rfl | 9, _ => rfl | 10, _ => rfl | 11, _ => rfl | 12, _ => rfl | 13, _ => rfl
  | 14, _ => rfl | 15, _ => rfl | 16, _ => rfl | 17, _ => rfl | 18, _ => rfl | 19, _ => rfl
  | 20, _ => rfl | 21, _ => rfl | 22, _ => rfl | 23, _ => rfl
  | _ + 24, h => by omega

theorem countEq_formSlot_valid (key year : Nat) (hk : 1 ≤ key ∧ key ≤ 23) :
    countEq (formSlot key year) (formSlots year) = 1 := by
  unfold formSlot formSlots
  rw [ite_eq_left hk]
  by_cases hy : year < 2026
  · rw [ite_eq_left hy]
    by_cases h8 : key = 8
    · rw [ite_eq_left ⟨h8, hy⟩]
      exact countEq_slotsBefore2026 9 (by omega)
    · rw [ite_eq_right (fun hc => h8 hc.1)]
      exact countEq_slotsBefore2026 key (by omega)
  · rw [ite_eq_right hy, ite_eq_right (fun hc => hy hc.2)]
    exact countEq_slotsFrom2026 key hk

theorem formSlot_ne_zero (key year : Nat) (hk : 1 ≤ key ∧ key ≤ 23) :
    formSlot key year ≠ 0 := by
  unfold formSlot
  rw [ite_eq_left hk]
  by_cases h : key = 8 ∧ year < 2026
  · rw [ite_eq_left h]; omega
  · rw [ite_eq_right h]; omega

theorem formSlot_invalid (key year : Nat) (hk : ¬ (1 ≤ key ∧ key ≤ 23)) :
    formSlot key year = 0 := by
  unfold formSlot
  rw [ite_eq_right hk]

theorem indicatorSum_eq_count (ks : List Nat) (target : Nat) (v : Int) :
    (ks.map fun s => if target = s then v else 0).sum = (countEq target ks : Int) * v := by
  induction ks with
  | nil => simp [countEq]
  | cons s rest ih =>
    simp only [List.map_cons, List.sum_cons, countEq, ih]
    by_cases h : target = s
    · rw [ite_eq_left h, ite_eq_left h]
      have h1 : ((1 : Nat) : Int) = 1 := rfl
      rw [Int.natCast_add, h1, Int.add_mul, Int.one_mul]
    · rw [ite_eq_right h, ite_eq_right h, Nat.zero_add, Int.zero_add]

theorem sum_zero_map {α : Type} (l : List α) : (l.map fun _ => (0 : Int)).sum = 0 := by
  induction l with
  | nil => rfl
  | cons _ rest ih =>
    simp only [List.map_cons, List.sum_cons, ih]
    omega

theorem sum_map_add {α : Type} (l : List α) (f g : α → Int) :
    (l.map fun x => f x + g x).sum = (l.map f).sum + (l.map g).sum := by
  induction l with
  | nil => simp
  | cons x rest ih =>
    simp only [List.map_cons, List.sum_cons, ih]
    omega

theorem map_congr_sum {α : Type} (l : List α) (f g : α → Int) (h : ∀ x, f x = g x) :
    (l.map f).sum = (l.map g).sum := by
  induction l with
  | nil => rfl
  | cons x rest ih =>
    simp only [List.map_cons, List.sum_cons, h x, ih]

theorem sum_map_nonneg {α : Type} (l : List α) (f : α → Int) (h : ∀ x, 0 ≤ f x) :
    0 ≤ (l.map f).sum := by
  induction l with
  | nil => simp
  | cons x rest ih =>
    have hx := h x
    simp only [List.map_cons, List.sum_cons]
    omega

/-! ### Deductible grouping and missing-rate honesty (`kernel/reports/tax.go:deductible`) -/

/-- Classification of a ledger entry for Schedule C deductible rollups. -/
inductive EntryKind where
  | income
  | expense
  | transfer
  | excluded
  | checkpoint
  | outOfWindow
  deriving DecidableEq, Repr

/-- Whether an entry kind is a reportable movement inside the tax window. -/
def isReportable : EntryKind → Bool
  | .income => true
  | .expense => true
  | .transfer => false
  | .excluded => false
  | .checkpoint => false
  | .outOfWindow => false

/-- One ledger entry considered by `kernel/reports/tax.go:deductible`.
`noRate = true` means its currency lacks an exchange rate to the household's base currency. -/
structure Entry where
  kind : EntryKind
  amount : Int
  deductible : Bool
  lineKey : Nat
  noRate : Bool
  currency : String
  deriving DecidableEq, Repr

/-- Signed spending contribution of an `.expense` entry: negative outflows add their magnitude
and positive unlinked money-back entries lower spending by their amount (#922). -/
def spendDelta (amount : Int) : Int :=
  -amount

theorem spendDelta_nonneg (amount : Int) (h : amount ≤ 0) : 0 ≤ spendDelta amount := by
  unfold spendDelta; omega

/-- Contribution of one entry to rated deductible expenses (`kernel/reports/tax.go:deductible`).
Unrated entries never add to the base-currency total. -/
def deductibleContribution (e : Entry) : Int :=
  match e.kind, e.deductible, e.noRate with
  | .expense, true, false => spendDelta e.amount
  | _, _, _ => 0

/-- Whether an entry produces a missing-rate currency warning on the deductible total. -/
def isMissingRate (e : Entry) : Bool :=
  match e.kind, e.deductible, e.noRate with
  | .expense, true, true => decide (e.amount ≠ 0)
  | _, _, _ => false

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

/-- Sorted deduplicated currencies missing an exchange rate among deductible expenses. -/
def missingCurrencies : List Entry → List String
  | [] => []
  | e :: rest =>
    let tail := missingCurrencies rest
    if isMissingRate e then insertSorted e.currency tail else tail

/-- **Missing-rate honesty**: a currency appears in `Deductible.Missing` iff some unrated
deductible expense has that currency, and unrated entries never contribute to rated totals. -/
theorem missingCurrencies_mem (es : List Entry) (c : String) :
    c ∈ missingCurrencies es ↔ ∃ e ∈ es, isMissingRate e = true ∧ e.currency = c := by
  induction es with
  | nil => simp [missingCurrencies]
  | cons e rest ih =>
    unfold missingCurrencies
    cases hm : isMissingRate e
    · simp only [Bool.false_eq_true, ↓reduceIte, ih]
      constructor
      · rintro ⟨x, hx, hxm, hxc⟩
        exact ⟨x, List.mem_cons_of_mem _ hx, hxm, hxc⟩
      · rintro ⟨x, hx, hxm, hxc⟩
        rcases List.mem_cons.mp hx with rfl | hx'
        · rw [hm] at hxm; cases hxm
        · exact ⟨x, hx', hxm, hxc⟩
    · simp only [↓reduceIte, mem_insertSorted, ih]
      constructor
      · rintro (rfl | ⟨x, hx, hxm, hxc⟩)
        · exact ⟨e, List.mem_cons_self, hm, rfl⟩
        · exact ⟨x, List.mem_cons_of_mem _ hx, hxm, hxc⟩
      · rintro ⟨x, hx, hxm, hxc⟩
        rcases List.mem_cons.mp hx with rfl | hx'
        · exact Or.inl hxc.symm
        · exact Or.inr ⟨x, hx', hxm, hxc⟩

theorem unrated_zero_contribution (e : Entry) (h : e.noRate = true) :
    deductibleContribution e = 0 := by
  obtain ⟨k, a, d, l, nr, c⟩ := e
  simp only at h
  subst h
  cases k <;> cases d <;> rfl

/-- Total rated deductible expenses (`Deductible.Amount`). -/
def totalDeductions (es : List Entry) : Int :=
  (es.map deductibleContribution).sum

/-- Contribution of one entry to Schedule C line `slot` in `year`. -/
def lineContribution (year slot : Nat) (e : Entry) : Int :=
  if formSlot e.lineKey year = slot then deductibleContribution e else 0

/-- Total deductible spending grouped onto Schedule C line `slot` in `year`. -/
def lineTotal (year slot : Nat) (es : List Entry) : Int :=
  (es.map (lineContribution year slot)).sum

/-- Ordered slots emitted by `kernel/reports/tax.go:deductible`: all form slots followed by
slot `0` (unassigned). -/
def outputSlots (year : Nat) : List Nat :=
  formSlots year ++ [0]

/-- Sum of all classified Schedule C form lines for `year`. -/
def classifiedTotal (year : Nat) (es : List Entry) : Int :=
  ((formSlots year).map fun slot => lineTotal year slot es).sum

/-- Deductible spending in categories without a valid Schedule C line (slot `0`). -/
def unassignedTotal (year : Nat) (es : List Entry) : Int :=
  lineTotal year 0 es

/-- Sum of all emitted `TaxLine` rows (classified + unassigned) in `kernel/reports/tax.go:deductible`. -/
def outputLinesTotal (year : Nat) (es : List Entry) : Int :=
  ((outputSlots year).map fun slot => lineTotal year slot es).sum

/-! ### Conservation and reclassification theorems -/

theorem lineTotal_cons (year slot : Nat) (e : Entry) (rest : List Entry) :
    lineTotal year slot (e :: rest) = lineContribution year slot e + lineTotal year slot rest := by
  unfold lineTotal
  simp only [List.map_cons, List.sum_cons]

theorem classifiedTotal_nil (year : Nat) : classifiedTotal year [] = 0 := by
  unfold classifiedTotal lineTotal
  simp only [List.map_nil, List.sum_nil]
  exact sum_zero_map (formSlots year)

theorem classifiedTotal_cons (year : Nat) (e : Entry) (rest : List Entry) :
    classifiedTotal year (e :: rest) =
      ((formSlots year).map fun slot => lineContribution year slot e).sum +
        classifiedTotal year rest := by
  unfold classifiedTotal
  rw [map_congr_sum (formSlots year) _ _ (fun slot => lineTotal_cons year slot e rest)]
  exact sum_map_add (formSlots year) _ _

theorem entry_classified_eq (year : Nat) (e : Entry) :
    ((formSlots year).map fun slot => lineContribution year slot e).sum =
      if 1 ≤ e.lineKey ∧ e.lineKey ≤ 23 then deductibleContribution e else 0 := by
  unfold lineContribution
  rw [indicatorSum_eq_count (formSlots year) (formSlot e.lineKey year) (deductibleContribution e)]
  by_cases hk : 1 ≤ e.lineKey ∧ e.lineKey ≤ 23
  · rw [countEq_formSlot_valid e.lineKey year hk, ite_eq_left hk]
    have h1 : ((1 : Nat) : Int) = 1 := rfl
    rw [h1]; omega
  · rw [formSlot_invalid e.lineKey year hk, countEq_zero_formSlots year, ite_eq_right hk]
    have h0 : ((0 : Nat) : Int) = 0 := rfl
    rw [h0]; omega

theorem entry_unassigned_eq (year : Nat) (e : Entry) :
    lineContribution year 0 e =
      if 1 ≤ e.lineKey ∧ e.lineKey ≤ 23 then 0 else deductibleContribution e := by
  unfold lineContribution
  by_cases hk : 1 ≤ e.lineKey ∧ e.lineKey ≤ 23
  · rw [ite_eq_right (formSlot_ne_zero e.lineKey year hk), ite_eq_left hk]
  · rw [formSlot_invalid e.lineKey year hk, ite_eq_left rfl, ite_eq_right hk]

theorem entry_classified_add_unassigned (year : Nat) (e : Entry) :
    ((formSlots year).map fun slot => lineContribution year slot e).sum +
      lineContribution year 0 e = deductibleContribution e := by
  rw [entry_classified_eq, entry_unassigned_eq]
  by_cases hk : 1 ≤ e.lineKey ∧ e.lineKey ≤ 23
  · rw [ite_eq_left hk, ite_eq_left hk]; omega
  · rw [ite_eq_right hk, ite_eq_right hk]; omega

/-- **Schedule C line conservation**: the sum of all classified Schedule C line totals plus
unassigned deductible spending equals `Deductible.Amount`, to the cent. -/
theorem totalDeductions_eq_classified_add_unassigned (year : Nat) (es : List Entry) :
    classifiedTotal year es + unassignedTotal year es = totalDeductions es := by
  induction es with
  | nil =>
    rw [classifiedTotal_nil]
    simp [unassignedTotal, lineTotal, totalDeductions]
  | cons e rest ih =>
    rw [classifiedTotal_cons]
    unfold unassignedTotal totalDeductions at ih ⊢
    rw [lineTotal_cons]
    simp only [List.map_cons, List.sum_cons]
    have he := entry_classified_add_unassigned year e
    omega

/-- **Every emitted `TaxLine` adds up to `Deductible.Amount`**: the exact invariant of
`kernel/reports/tax.go:deductible`. -/
theorem outputLinesTotal_eq_totalDeductions (year : Nat) (es : List Entry) :
    outputLinesTotal year es = totalDeductions es := by
  unfold outputLinesTotal outputSlots
  simp only [List.map_append, List.sum_append, List.map_cons, List.map_nil, List.sum_cons,
    List.sum_nil, Int.add_zero]
  exact totalDeductions_eq_classified_add_unassigned year es

/-- **Tax-year reclassification conservation**: changing the form year preserves both classified
and unassigned deductible totals identically. -/
theorem year_reclassification_conserves (y1 y2 : Nat) (es : List Entry) :
    classifiedTotal y1 es = classifiedTotal y2 es ∧
      unassignedTotal y1 es = unassignedTotal y2 es := by
  induction es with
  | nil =>
    rw [classifiedTotal_nil, classifiedTotal_nil]
    simp [unassignedTotal, lineTotal]
  | cons e rest ih =>
    rw [classifiedTotal_cons, classifiedTotal_cons]
    rw [entry_classified_eq y1 e, entry_classified_eq y2 e]
    unfold unassignedTotal at ih ⊢
    rw [lineTotal_cons, lineTotal_cons, entry_unassigned_eq y1 e, entry_unassigned_eq y2 e]
    omega

theorem formSlot_eq_9_before_2026 (key year : Nat) (hy : year < 2026) :
    formSlot key year = 9 ↔ key = 8 ∨ key = 9 := by
  unfold formSlot
  by_cases hk : 1 ≤ key ∧ key ≤ 23
  · rw [ite_eq_left hk]
    by_cases h8 : key = 8
    · rw [ite_eq_left ⟨h8, hy⟩]
      exact ⟨fun _ => Or.inl h8, fun _ => rfl⟩
    · rw [ite_eq_right (fun hc => h8 hc.1)]
      exact ⟨fun h9 => Or.inr h9, fun h => by rcases h with h | h <;> omega⟩
  · rw [ite_eq_right hk]
    exact ⟨fun hc => by omega, fun h => by rcases h with h | h <;> omega⟩

/-- Before 2026, vehicle loan interest (key 8) merges into other interest (slot 9, line 16b). -/
theorem vehicleLoan_merges_before_2026 (year : Nat) (hy : year < 2026) (es : List Entry) :
    lineTotal year 9 es =
      (es.map fun e => if e.lineKey = 8 ∨ e.lineKey = 9 then deductibleContribution e else 0).sum := by
  unfold lineTotal
  apply map_congr_sum
  intro e
  unfold lineContribution
  by_cases h : e.lineKey = 8 ∨ e.lineKey = 9
  · rw [ite_eq_left ((formSlot_eq_9_before_2026 e.lineKey year hy).mpr h), ite_eq_left h]
  · have hne : formSlot e.lineKey year ≠ 9 :=
      fun heq => h ((formSlot_eq_9_before_2026 e.lineKey year hy).mp heq)
    rw [ite_eq_right hne, ite_eq_right h]

/-- From 2026 onward, vehicle loan interest (slot 8, line 16b) and other interest (slot 9, line 16c)
separate cleanly and conserve their combined total. -/
theorem vehicleLoan_splits_from_2026 (year : Nat) (hy : 2026 ≤ year) (es : List Entry) :
    lineTotal year 8 es + lineTotal year 9 es =
      (es.map fun e => if e.lineKey = 8 ∨ e.lineKey = 9 then deductibleContribution e else 0).sum := by
  unfold lineTotal
  rw [← sum_map_add]
  apply map_congr_sum
  intro e
  unfold lineContribution formSlot
  by_cases hk : 1 ≤ e.lineKey ∧ e.lineKey ≤ 23
  · rw [ite_eq_left hk, ite_eq_right (by omega : ¬ (e.lineKey = 8 ∧ year < 2026))]
    by_cases h8 : e.lineKey = 8
    · rw [ite_eq_left h8, ite_eq_right (by omega : ¬ e.lineKey = 9), ite_eq_left (Or.inl h8)]
      omega
    · by_cases h9 : e.lineKey = 9
      · rw [ite_eq_right h8, ite_eq_left h9, ite_eq_left (Or.inr h9)]
        omega
      · rw [ite_eq_right h8, ite_eq_right h9, ite_eq_right (by omega : ¬ (e.lineKey = 8 ∨ e.lineKey = 9))]
        omega
  · rw [ite_eq_right hk, ite_eq_right (by omega : ¬ (0 : Nat) = 8), ite_eq_right (by omega : ¬ (0 : Nat) = 9)]
    rw [ite_eq_right (by omega : ¬ (e.lineKey = 8 ∨ e.lineKey = 9))]
    omega

/-- Non-negativity of Schedule C totals when no `.expense` entry is positive money back. -/
theorem deductibleContribution_nonneg (e : Entry) (h : e.kind = .expense → e.amount ≤ 0) :
    0 ≤ deductibleContribution e := by
  obtain ⟨k, a, d, _, nr, _⟩ := e
  unfold deductibleContribution spendDelta
  cases k <;> cases d <;> cases nr <;> simp_all <;> omega

theorem lineContribution_nonneg (year slot : Nat) (e : Entry) (h : e.kind = .expense → e.amount ≤ 0) :
    0 ≤ lineContribution year slot e := by
  have hded := deductibleContribution_nonneg e h
  unfold lineContribution
  by_cases hs : formSlot e.lineKey year = slot
  · rw [ite_eq_left hs]; exact hded
  · rw [ite_eq_right hs]; omega

theorem lineTotal_nonneg (year slot : Nat) (es : List Entry)
    (h : ∀ e ∈ es, e.kind = .expense → e.amount ≤ 0) :
    0 ≤ lineTotal year slot es := by
  induction es with
  | nil => simp [lineTotal]
  | cons e rest ih =>
    rw [lineTotal_cons]
    have he := lineContribution_nonneg year slot e (h e List.mem_cons_self)
    have hr := ih fun x hx => h x (List.mem_cons_of_mem _ hx)
    omega

theorem totalDeductions_nonneg (es : List Entry)
    (h : ∀ e ∈ es, e.kind = .expense → e.amount ≤ 0) :
    0 ≤ totalDeductions es := by
  induction es with
  | nil => simp [totalDeductions]
  | cons e rest ih =>
    unfold totalDeductions
    simp only [List.map_cons, List.sum_cons]
    have he := deductibleContribution_nonneg e (h e List.mem_cons_self)
    have hr := ih fun x hx => h x (List.mem_cons_of_mem _ hx)
    unfold totalDeductions at hr
    omega

/-- **Unlinked money back lowers deductible expenses**: a positive rated deductible `.expense`
entry reduces `totalDeductions` by its amount. -/
theorem deductibleContribution_moneyBack (e : Entry)
    (hk : e.kind = .expense) (hd : e.deductible = true) (hnr : e.noRate = false) :
    deductibleContribution e = -e.amount := by
  obtain ⟨k, a, d, l, nr, c⟩ := e
  simp only at hk hd hnr
  subst hk; subst hd; subst hnr
  rfl

/-- **Exclusion invariance**: transfers, excluded entries, checkpoints, and out-of-window entries
never affect any Schedule C line total or `Deductible.Amount`. -/
theorem nonReportable_zero_deductible (e : Entry) (h : isReportable e.kind = false) :
    deductibleContribution e = 0 ∧ isMissingRate e = false := by
  obtain ⟨k, _, d, _, nr, _⟩ := e
  unfold isReportable at h
  unfold deductibleContribution isMissingRate
  cases k
  · cases h
  · cases h
  · exact ⟨rfl, rfl⟩
  · exact ⟨rfl, rfl⟩
  · exact ⟨rfl, rfl⟩
  · exact ⟨rfl, rfl⟩

end CashFlux.ScheduleC
