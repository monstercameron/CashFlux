/-
SPDX-License-Identifier: MIT

Lookback cash-flow aggregation, row apportionment, proportional shares, running-difference
out-of-whole breakdown, largest-N remainder folding, and period-over-period row changes.
Go: internal/lookback (book.go: Flow; rows.go: Rows, Shares, OutOf, Largest, Changes, MostChanged).
-/
import CashFlux.Rounding
import CashFlux.Allocation

namespace CashFlux.Lookback

open CashFlux CashFlux.Allocation

/-! ### Core types and sorted currency sets -/

/-- Transaction classification from `internal/counted`. -/
inductive Kind where
  | nothing
  | spent
  | income
  | moved
  deriving DecidableEq, Repr

/-- Direction of cash flow: money out or money in. -/
inductive Side where
  | out
  | inc
  deriving DecidableEq, Repr

/-- Maps a `Side` to the corresponding `counted.Kind`. Mirrors `kindOn` in `book.go`. -/
def kindOn : Side → Kind
  | .out => .spent
  | .inc => .income

/-- Makes spending positive on the `Out` side while preserving income sign. Mirrors `onSide`. -/
def onSide (kind : Kind) (amount : Int) : Int :=
  if kind == .spent then -amount else amount

/-- Inserts a string into a sorted deduplicated list. -/
def insertSorted (s : String) : List String → List String
  | [] => [s]
  | x :: xs =>
    if s == x then x :: xs
    else if s < x then s :: x :: xs
    else x :: insertSorted s xs

/-- Sorted deduplicated union of two string lists. Mirrors `union` in `book.go`. -/
def unionSorted (a b : List String) : List String :=
  b.foldl (fun acc s => insertSorted s acc) (a.foldl (fun acc s => insertSorted s acc) [])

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

theorem mem_foldl_insertSorted (xs acc : List String) (t : String) :
    t ∈ xs.foldl (fun a s => insertSorted s a) acc ↔ t ∈ xs ∨ t ∈ acc := by
  induction xs generalizing acc with
  | nil => simp
  | cons x rest ih =>
    simp only [List.foldl_cons, List.mem_cons, ih, mem_insertSorted]
    constructor
    · rintro (h | rfl | h)
      · exact Or.inl (Or.inr h)
      · exact Or.inl (Or.inl rfl)
      · exact Or.inr h
    · rintro ((rfl | h) | h)
      · exact Or.inr (Or.inl rfl)
      · exact Or.inl h
      · exact Or.inr (Or.inr h)

theorem mem_unionSorted (a b : List String) (t : String) :
    t ∈ unionSorted a b ↔ t ∈ a ∨ t ∈ b := by
  unfold unionSorted
  rw [mem_foldl_insertSorted, mem_foldl_insertSorted]
  simp only [List.not_mem_nil, or_false]
  constructor
  · rintro (h | h); exact Or.inr h; exact Or.inl h
  · rintro (h | h); exact Or.inr h; exact Or.inl h

/-! ### Flow (`Book.Flow`) -/

/-- One counted entry entering `Book.Flow`. -/
structure FlowEntry where
  kind : Kind
  own : Int
  value : Int
  noRate : Bool
  currency : String
  deriving DecidableEq, Repr

/-- Total in the household currency with missing-rate currencies, how often money came in or was paid,
and the number of transactions, money back too. -/
structure Sum where
  amount : Int
  noRate : List String
  count : Nat
  entries : Nat
  deriving DecidableEq, Repr

/-- Cash flow over a period: money in, money out, and money kept. -/
structure FlowResult where
  inSum : Sum
  outSum : Sum
  keptSum : Sum
  deriving DecidableEq, Repr

/-- Whether an entry participates in a side (non-zero own or converted value). -/
def activeEntry (own value : Int) : Bool := !(own == 0 && value == 0)

/-- Whether an entry counts as money that came in or was paid. Money back is spent money with a positive
own amount, and no payment. Mirrors `Sum.add` in `book.go`. -/
def happened (e : FlowEntry) : Nat := if e.kind == .spent && 0 ≤ e.own then 0 else 1

/-- Accumulates `inSum` and `outSum` in one pass over entries. -/
def flowAccum : Sum → Sum → List FlowEntry → Sum × Sum
  | inS, outS, [] => (inS, outS)
  | inS, outS, e :: rest =>
    if !activeEntry e.own e.value then
      flowAccum inS outS rest
    else
      match e.kind with
      | .income =>
        let inS' :=
          if e.noRate then
            { inS with count := inS.count + happened e, entries := inS.entries + 1, noRate := insertSorted e.currency inS.noRate }
          else
            { inS with count := inS.count + happened e, entries := inS.entries + 1, amount := inS.amount + onSide e.kind e.value }
        flowAccum inS' outS rest
      | .spent =>
        let outS' :=
          if e.noRate then
            { outS with count := outS.count + happened e, entries := outS.entries + 1, noRate := insertSorted e.currency outS.noRate }
          else
            { outS with count := outS.count + happened e, entries := outS.entries + 1, amount := outS.amount + onSide e.kind e.value }
        flowAccum inS outS' rest
      | _ => flowAccum inS outS rest

/-- Cash flow over a list of counted entries. Mirrors `Book.Flow` in `book.go`. -/
def flow (entries : List FlowEntry) : FlowResult :=
  let (inS, outS) := flowAccum ⟨0, [], 0, 0⟩ ⟨0, [], 0, 0⟩ entries
  let keptS : Sum :=
    ⟨inS.amount - outS.amount, unionSorted inS.noRate outS.noRate, inS.count + outS.count, inS.entries + outS.entries⟩
  ⟨inS, outS, keptS⟩

/-- **Flow reconciliation**: kept plus spent equals income, and kept count is income plus spent
counts, to the last unit. -/
theorem flow_kept_reconciles (entries : List FlowEntry) :
    let f := flow entries
    f.keptSum.amount + f.outSum.amount = f.inSum.amount ∧
    f.keptSum.count = f.inSum.count + f.outSum.count ∧
    f.keptSum.entries = f.inSum.entries + f.outSum.entries := by
  unfold flow
  dsimp only
  omega

/-- **Missing-rate union**: a currency appears in `kept.noRate` iff it appears in `in.noRate` or
`out.noRate`. -/
theorem flow_noRate_union (entries : List FlowEntry) (c : String) :
    c ∈ (flow entries).keptSum.noRate ↔
      c ∈ (flow entries).inSum.noRate ∨ c ∈ (flow entries).outSum.noRate := by
  simp only [flow]
  exact mem_unionSorted _ _ c

private theorem flowAccum_side_amounts (inS outS : Sum) (entries : List FlowEntry) :
    (flowAccum inS outS entries).1.amount =
      inS.amount + ((entries.filter fun e => activeEntry e.own e.value && e.kind == .income && !e.noRate).map
        fun e => onSide e.kind e.value).sum ∧
    (flowAccum inS outS entries).2.amount =
      outS.amount + ((entries.filter fun e => activeEntry e.own e.value && e.kind == .spent && !e.noRate).map
        fun e => onSide e.kind e.value).sum := by
  induction entries generalizing inS outS with
  | nil => simp [flowAccum]
  | cons e rest ih =>
    unfold flowAccum
    by_cases hact : activeEntry e.own e.value = true
    · simp only [hact, Bool.not_true, Bool.false_eq_true, ↓reduceIte]
      cases hk : e.kind <;> cases hr : e.noRate
      all_goals
        obtain ⟨h1, h2⟩ := ih _ _
        simp only [List.filter_cons, hact, hk, hr, Bool.true_and, Bool.not_true, Bool.not_false,
          Bool.and_true, Bool.and_false, ↓reduceIte, Bool.false_eq_true, List.map_cons,
          List.sum_cons, beq_self_eq_true] at h1 h2 ⊢
        rw [h1, h2]
        constructor <;> (simp; try omega)
    · have hactF : activeEntry e.own e.value = false := Bool.eq_false_iff.mpr hact
      simp only [hactF, Bool.not_false, ↓reduceIte, Bool.false_and, List.filter_cons]
      exact ih inS outS

/-- Direct formula for `flow.inSum.amount` and `flow.outSum.amount` over rated active entries. -/
theorem flow_side_amounts (entries : List FlowEntry) :
    (flow entries).inSum.amount =
      ((entries.filter fun e => activeEntry e.own e.value && e.kind == .income && !e.noRate).map
        fun e => onSide e.kind e.value).sum ∧
    (flow entries).outSum.amount =
      ((entries.filter fun e => activeEntry e.own e.value && e.kind == .spent && !e.noRate).map
        fun e => onSide e.kind e.value).sum := by
  have h := flowAccum_side_amounts ⟨0, [], 0, 0⟩ ⟨0, [], 0, 0⟩ entries
  simp only [flow, Int.zero_add] at h ⊢
  exact h

private theorem flowAccum_noRate_mem (inS outS : Sum) (entries : List FlowEntry) (c : String) :
    (c ∈ (flowAccum inS outS entries).1.noRate ↔
      c ∈ inS.noRate ∨ ∃ e ∈ entries, activeEntry e.own e.value = true ∧ e.kind = .income ∧ e.noRate = true ∧ e.currency = c) ∧
    (c ∈ (flowAccum inS outS entries).2.noRate ↔
      c ∈ outS.noRate ∨ ∃ e ∈ entries, activeEntry e.own e.value = true ∧ e.kind = .spent ∧ e.noRate = true ∧ e.currency = c) := by
  induction entries generalizing inS outS with
  | nil => simp [flowAccum]
  | cons e rest ih =>
    unfold flowAccum
    by_cases hact : activeEntry e.own e.value = true
    · simp only [hact, Bool.not_true, Bool.false_eq_true, ↓reduceIte]
      cases hk : e.kind <;> cases hr : e.noRate
      all_goals
        simp only [↓reduceIte, Bool.false_eq_true]
        obtain ⟨h1, h2⟩ := ih _ _
        constructor
        · rw [h1]
          simp only [mem_insertSorted, List.mem_cons]
          constructor
          · intro h
            first
            | (rcases h with (rfl | hmem) | ⟨x, hx, hxa, hxk, hxr, hxc⟩
               · exact Or.inr ⟨e, Or.inl rfl, hact, hk, hr, rfl⟩
               · exact Or.inl hmem
               · exact Or.inr ⟨x, Or.inr hx, hxa, hxk, hxr, hxc⟩)
            | (rcases h with hmem | ⟨x, hx, hxa, hxk, hxr, hxc⟩
               · exact Or.inl hmem
               · exact Or.inr ⟨x, Or.inr hx, hxa, hxk, hxr, hxc⟩)
          · intro h
            rcases h with hmem | ⟨x, rfl | hx, hxa, hxk, hxr, hxc⟩
            · first | exact Or.inl (Or.inr hmem) | exact Or.inl hmem
            · first
              | (subst hxc; exact Or.inl (Or.inl rfl))
              | (exfalso; simp_all)
            · exact Or.inr ⟨x, hx, hxa, hxk, hxr, hxc⟩
        · rw [h2]
          simp only [mem_insertSorted, List.mem_cons]
          constructor
          · intro h
            first
            | (rcases h with (rfl | hmem) | ⟨x, hx, hxa, hxk, hxr, hxc⟩
               · exact Or.inr ⟨e, Or.inl rfl, hact, hk, hr, rfl⟩
               · exact Or.inl hmem
               · exact Or.inr ⟨x, Or.inr hx, hxa, hxk, hxr, hxc⟩)
            | (rcases h with hmem | ⟨x, hx, hxa, hxk, hxr, hxc⟩
               · exact Or.inl hmem
               · exact Or.inr ⟨x, Or.inr hx, hxa, hxk, hxr, hxc⟩)
          · intro h
            rcases h with hmem | ⟨x, rfl | hx, hxa, hxk, hxr, hxc⟩
            · first | exact Or.inl (Or.inr hmem) | exact Or.inl hmem
            · first
              | (subst hxc; exact Or.inl (Or.inl rfl))
              | (exfalso; simp_all)
            · exact Or.inr ⟨x, hx, hxa, hxk, hxr, hxc⟩
    · have hactF : activeEntry e.own e.value = false := Bool.eq_false_iff.mpr hact
      simp only [hactF, Bool.not_false, ↓reduceIte]
      obtain ⟨h1, h2⟩ := ih inS outS
      constructor
      · rw [h1]; constructor
        · rintro (h | ⟨x, hx, hxa, hxk, hxr, hxc⟩)
          · exact Or.inl h
          · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, hxa, hxk, hxr, hxc⟩
        · rintro (h | ⟨x, hx, hxa, hxk, hxr, hxc⟩)
          · exact Or.inl h
          · rcases List.mem_cons.mp hx with rfl | hx'
            · rw [hactF] at hxa; cases hxa
            · exact Or.inr ⟨x, hx', hxa, hxk, hxr, hxc⟩
      · rw [h2]; constructor
        · rintro (h | ⟨x, hx, hxa, hxk, hxr, hxc⟩)
          · exact Or.inl h
          · exact Or.inr ⟨x, List.mem_cons_of_mem _ hx, hxa, hxk, hxr, hxc⟩
        · rintro (h | ⟨x, hx, hxa, hxk, hxr, hxc⟩)
          · exact Or.inl h
          · rcases List.mem_cons.mp hx with rfl | hx'
            · rw [hactF] at hxa; cases hxa
            · exact Or.inr ⟨x, hx', hxa, hxk, hxr, hxc⟩

/-- **No-rate honesty**: a currency appears in `in.noRate` (resp. `out.noRate`) iff an active
unrated income (resp. spent) entry carries that currency. -/
theorem flow_noRate_mem (entries : List FlowEntry) (c : String) :
    (c ∈ (flow entries).inSum.noRate ↔
      ∃ e ∈ entries, activeEntry e.own e.value = true ∧ e.kind = .income ∧ e.noRate = true ∧ e.currency = c) ∧
    (c ∈ (flow entries).outSum.noRate ↔
      ∃ e ∈ entries, activeEntry e.own e.value = true ∧ e.kind = .spent ∧ e.noRate = true ∧ e.currency = c) := by
  have h := flowAccum_noRate_mem ⟨0, [], 0, 0⟩ ⟨0, [], 0, 0⟩ entries c
  simp only [flow, List.not_mem_nil, false_or] at h ⊢
  exact h

/-- **Signs of flow**: when rated income values are non-negative, `in.amount ≥ 0` and
`kept.amount ≥ 0 ↔ out.amount ≤ in.amount`, even when unlinked money back produces positive
`.spent` entries (so `out.amount` can be negative when more money came back than was spent). -/
theorem flow_signs (entries : List FlowEntry)
    (hin : ∀ e ∈ entries, e.kind = .income → e.noRate = false → 0 ≤ e.value) :
    let f := flow entries
    0 ≤ f.inSum.amount ∧
    (0 ≤ f.keptSum.amount ↔ f.outSum.amount ≤ f.inSum.amount) := by
  have sum_nonneg : ∀ (xs : List Int), (∀ x ∈ xs, 0 ≤ x) → 0 ≤ xs.sum := by
    intro xs hxs
    induction xs with
    | nil => simp
    | cons x rest ih =>
      have hx := hxs x List.mem_cons_self
      have hr := ih fun y hy => hxs y (List.mem_cons_of_mem _ hy)
      simp only [List.sum_cons]; omega
  obtain ⟨hIn, _⟩ := flow_side_amounts entries
  have hInPos : 0 ≤ (flow entries).inSum.amount := by
    rw [hIn]
    apply sum_nonneg
    intro x hx
    obtain ⟨e, he, rfl⟩ := List.mem_map.mp hx
    obtain ⟨heMem, hcond⟩ := List.mem_filter.mp he
    simp only [Bool.and_eq_true, beq_iff_eq, Bool.not_eq_true'] at hcond
    have := hin e heMem hcond.1.2 hcond.2
    simp only [onSide, hcond.1.2, reduceCtorEq, ↓reduceIte, beq_iff_eq]
    omega
  have hrec := (flow_kept_reconciles entries).1
  exact ⟨hInPos, by omega⟩

/-- **Non-negative spending without positive money-back entries**: when every rated `.spent` entry
is non-positive, `out.amount ≥ 0`. -/
theorem flow_out_nonneg_without_moneyBack (entries : List FlowEntry)
    (hout : ∀ e ∈ entries, e.kind = .spent → e.noRate = false → e.value ≤ 0) :
    0 ≤ (flow entries).outSum.amount := by
  have sum_nonneg : ∀ (xs : List Int), (∀ x ∈ xs, 0 ≤ x) → 0 ≤ xs.sum := by
    intro xs hxs
    induction xs with
    | nil => simp
    | cons x rest ih =>
      have hx := hxs x List.mem_cons_self
      have hr := ih fun y hy => hxs y (List.mem_cons_of_mem _ hy)
      simp only [List.sum_cons]; omega
  obtain ⟨_, hOut⟩ := flow_side_amounts entries
  rw [hOut]
  apply sum_nonneg
  intro x hx
  obtain ⟨e, he, rfl⟩ := List.mem_map.mp hx
  obtain ⟨heMem, hcond⟩ := List.mem_filter.mp he
  simp only [Bool.and_eq_true, beq_iff_eq, Bool.not_eq_true'] at hcond
  have := hout e heMem hcond.1.2 hcond.2
  simp only [onSide, hcond.1.2, beq_self_eq_true, ↓reduceIte]
  omega

private theorem flowAccum_counts (inS outS : Sum) (entries : List FlowEntry) :
    (flowAccum inS outS entries).1.count = inS.count + (entries.filter fun e =>
      activeEntry e.own e.value && e.kind == .income).length ∧
    (flowAccum inS outS entries).2.count = outS.count + (entries.filter fun e =>
      activeEntry e.own e.value && e.kind == .spent && decide (e.own < 0)).length := by
  induction entries generalizing inS outS with
  | nil => simp [flowAccum]
  | cons e rest ih =>
    unfold flowAccum
    by_cases hact : activeEntry e.own e.value = true
    · simp only [hact, Bool.not_true, Bool.false_eq_true, ↓reduceIte]
      cases hk : e.kind <;> cases hr : e.noRate
      all_goals
        obtain ⟨h1, h2⟩ := ih _ _
        simp only [↓reduceIte, Bool.false_eq_true]
        rw [h1, h2]
        by_cases hown : e.own < 0
        · have hneg : ¬ 0 ≤ e.own := by omega
          constructor <;> simp [hact, hk, happened, hown, hneg] <;> omega
        · have hpos : 0 ≤ e.own := by omega
          constructor <;> simp [hact, hk, happened, hown, hpos] <;> omega
    · have hactF : activeEntry e.own e.value = false := Bool.eq_false_iff.mpr hact
      simp only [hactF, Bool.not_false, ↓reduceIte, Bool.false_and, List.filter_cons]
      exact ih inS outS

/-- **Money back is no payment**: what came in is counted once for each income, and what was spent once
for each entry with money that left. -/
theorem flow_counts (entries : List FlowEntry) :
    (flow entries).inSum.count = (entries.filter fun e =>
      activeEntry e.own e.value && e.kind == .income).length ∧
    (flow entries).outSum.count = (entries.filter fun e =>
      activeEntry e.own e.value && e.kind == .spent && decide (e.own < 0)).length := by
  have h := flowAccum_counts ⟨0, [], 0, 0⟩ ⟨0, [], 0, 0⟩ entries
  simp only [flow, Nat.zero_add] at h ⊢
  exact h

/-- **Unlinked money back lowers spending and never adds to income**: prepending a rated positive
`.spent` entry leaves `in.amount` unchanged, lowers `out.amount` by `e.value`, and raises
`kept.amount` by `e.value`. -/
theorem flow_moneyBack_lowers_spending (e : FlowEntry) (rest : List FlowEntry)
    (hkind : e.kind = .spent) (hrate : e.noRate = false) (hpos : 0 < e.value) :
    let f0 := flow rest
    let f1 := flow (e :: rest)
    f1.inSum.amount = f0.inSum.amount ∧
    f1.outSum.amount = f0.outSum.amount - e.value ∧
    f1.keptSum.amount = f0.keptSum.amount + e.value := by
  obtain ⟨hIn0, hOut0⟩ := flow_side_amounts rest
  obtain ⟨hIn1, hOut1⟩ := flow_side_amounts (e :: rest)
  have hact : activeEntry e.own e.value = true := by
    unfold activeEntry
    have hne : e.value ≠ 0 := by omega
    simp [hne]
  have hInEq : (flow (e :: rest)).inSum.amount = (flow rest).inSum.amount := by
    rw [hIn1, hIn0]
    simp [hact, hkind]
  have hOutEq : (flow (e :: rest)).outSum.amount = (flow rest).outSum.amount - e.value := by
    rw [hOut1, hOut0]
    simp only [List.filter_cons, hact, hkind, beq_self_eq_true, hrate, Bool.not_false,
      Bool.and_self, ↓reduceIte, List.map_cons, List.sum_cons, onSide]
    omega
  have hrec0 := (flow_kept_reconciles rest).1
  have hrec1 := (flow_kept_reconciles (e :: rest)).1
  exact ⟨hInEq, hOutEq, by omega⟩

/-! ### Signed apportionment (`money.Allocate`) -/

/-- Apportions a signed integer `total` across non-negative weights using largest remainders,
matching `money.Allocate` in `internal/money/allocation.go`. -/
def allocateSigned (total : Int) (weights : List Nat) : List Int :=
  let parts := allocate total.natAbs weights
  if total < 0 then parts.map (fun (n : Nat) => -(n : Int)) else parts.map (fun (n : Nat) => (n : Int))

private theorem sum_map_natCast (xs : List Nat) :
    (xs.map fun (n : Nat) => (n : Int)).sum = (xs.sum : Int) := by
  induction xs with
  | nil => simp
  | cons x rest ih => simp [ih]

private theorem sum_map_neg_natCast (xs : List Nat) :
    (xs.map fun (n : Nat) => -(n : Int)).sum = -(xs.sum : Int) := by
  induction xs with
  | nil => simp
  | cons x rest ih => simp [ih]; omega

/-- **Signed allocation conservation**: shares always sum to `total`, for positive, zero, or
negative `total`. -/
theorem allocateSigned_sum (total : Int) (weights : List Nat) (hw : 0 < weights.sum) :
    (allocateSigned total weights).sum = total := by
  unfold allocateSigned
  dsimp only
  have hall := allocate_total total.natAbs weights hw
  by_cases hneg : total < 0
  · rw [ite_eq_left hneg, sum_map_neg_natCast, hall]; omega
  · rw [ite_eq_right hneg, sum_map_natCast, hall]; omega

private theorem award_length_lb (l : List Allocation.Part) : (award l).length = l.length := by
  induction l with
  | nil => rfl
  | cons p rest ih => unfold award; split <;> simp [ih]

private theorem awards_length_lb (n : Nat) (l : List Allocation.Part) :
    (awards n l).length = l.length := by
  induction n generalizing l with
  | zero => rfl
  | succ n ih => simp [awards, ih, award_length_lb]

theorem allocateSigned_length (total : Int) (weights : List Nat) :
    (allocateSigned total weights).length = weights.length := by
  unfold allocateSigned allocate
  dsimp only
  by_cases hneg : total < 0
  · rw [ite_eq_left hneg]; simp [awards_length_lb, floors]
  · rw [ite_eq_right hneg]; simp [awards_length_lb, floors]

/-- Zero weight always receives zero in `allocateSigned`. -/
theorem allocateSigned_zero_weight (total : Int) (weights : List Nat) (i : Nat)
    (h : weights[i]? = some 0) :
    (allocateSigned total weights)[i]? = some 0 := by
  obtain ⟨part, hpart, _, hzero⟩ := allocate_fair total.natAbs weights i 0 h
  have hp0 : part = 0 := hzero rfl
  subst hp0
  unfold allocateSigned
  dsimp only
  by_cases hneg : total < 0
  · rw [ite_eq_left hneg]; simp [hpart]
  · rw [ite_eq_right hneg]; simp [hpart]

private theorem allocate_zero_mem (weights : List Nat) (n : Nat) (hn : n ∈ allocate 0 weights) :
    n = 0 := by
  unfold allocate at hn
  dsimp only at hn
  have hfl : ∀ p ∈ floors 0 weights.sum weights, p = (0, 0) := by
    intro p hp
    obtain ⟨w, _, rfl⟩ := List.mem_map.mp hp
    simp
  have htot : Allocation.total (floors 0 weights.sum weights) = 0 := by
    unfold Allocation.total
    have hmap : (floors 0 weights.sum weights).map Prod.fst =
        (floors 0 weights.sum weights).map fun _ => 0 := by
      apply List.map_congr_left
      intro p hp; rw [hfl p hp]
    rw [hmap]
    induction floors 0 weights.sum weights <;> simp_all
  rw [htot] at hn
  simp only [Nat.sub_zero, awards] at hn
  obtain ⟨p, hp, rfl⟩ := List.mem_map.mp hn
  rw [hfl p hp]

/-- Sign preservation of `allocateSigned`. -/
theorem allocateSigned_sign (total : Int) (weights : List Nat) :
    (0 ≤ total → ∀ x ∈ allocateSigned total weights, 0 ≤ x) ∧
    (total ≤ 0 → ∀ x ∈ allocateSigned total weights, x ≤ 0) := by
  constructor
  · intro ht x hx
    unfold allocateSigned at hx
    dsimp only at hx
    rw [ite_eq_right (by omega)] at hx
    obtain ⟨n, _, rfl⟩ := List.mem_map.mp hx
    omega
  · intro ht x hx
    unfold allocateSigned at hx
    dsimp only at hx
    by_cases hneg : total < 0
    · rw [ite_eq_left hneg] at hx
      obtain ⟨n, _, rfl⟩ := List.mem_map.mp hx
      omega
    · have h0 : total = 0 := by omega
      subst h0
      rw [ite_eq_right (by omega)] at hx
      obtain ⟨n, hn, rfl⟩ := List.mem_map.mp hx
      have hnz : n = 0 := allocate_zero_mem weights n hn
      omega

/-! ### Rows (`Book.Rows`) -/

/-- A single row in a `Book.Rows` breakdown. -/
structure Row where
  key : String
  noRate : String
  amount : Int
  count : Nat
  deriving DecidableEq, Repr

/-- One split line of a transaction paired with its `(key, weight)` targets from `By`. -/
structure SplitLine where
  value : Int
  parts : List (String × Nat)
  deriving DecidableEq, Repr

/-- One counted entry with its split lines and `By` targets. -/
structure SplitEntry where
  kind : Kind
  own : Int
  value : Int
  noRate : Bool
  currency : String
  lines : List SplitLine
  deriving DecidableEq, Repr

/-- Projects a `SplitEntry` to its `FlowEntry`. -/
def SplitEntry.toFlowEntry (e : SplitEntry) : FlowEntry :=
  ⟨e.kind, e.own, e.value, e.noRate, e.currency⟩

/-- Adds `delta` to bucket `(key, noRate)`, incrementing `count` if `(key, noRate)` has not been
touched yet in the current transaction. -/
def addBucket (key noRate : String) (delta : Int) (incCount : Bool) : List Row → List Row
  | [] => [⟨key, noRate, delta, if incCount then 1 else 0⟩]
  | r :: rs =>
    if r.key == key && r.noRate == noRate then
      { r with amount := r.amount + delta, count := r.count + if incCount then 1 else 0 } :: rs
    else
      r :: addBucket key noRate delta incCount rs

/-- Applies a list of `(key, noRate, delta)` contributions from one transaction, updating `touched`
so each row's `count` rises by at most 1 per transaction. Mirrors `Book.Rows` inner closure. -/
def applyContribs (rows : List Row) (touched : List (String × String)) :
    List (String × String × Int) → List Row
  | [] => rows
  | (k, nr, amt) :: rest =>
    let seen := touched.any fun p => p.1 == k && p.2 == nr
    let rows' := addBucket k nr amt (!seen) rows
    let touched' := if seen then touched else (k, nr) :: touched
    applyContribs rows' touched' rest

/-- Contributions produced by one split line of a rated entry. -/
def lineContribs (kind : Kind) (ln : SplitLine) : List (String × String × Int) :=
  let amt := onSide kind ln.value
  let weights := ln.parts.map Prod.snd
  let shares := allocateSigned amt weights
  (ln.parts.zip shares).map fun (p, s) => (p.1, "", s)

/-- Contributions produced by one active entry on its side. Mirrors `Entry.share`. -/
def entryContribs (e : SplitEntry) : List (String × String × Int) :=
  if e.noRate then
    [("", e.currency, onSide e.kind e.own)]
  else
    e.lines.flatMap (lineContribs e.kind)

/-- Row ordering matching `Book.Rows`: `noRate` ascending, `amount` descending, `key` ascending. -/
def rowBefore (a b : Row) : Bool :=
  if a.noRate != b.noRate then a.noRate < b.noRate
  else if a.amount != b.amount then b.amount < a.amount
  else a.key < b.key

/-- Insertion sort for `List Row` using `rowBefore`. -/
def insertRow (r : Row) : List Row → List Row
  | [] => [r]
  | x :: xs => if rowBefore r x then r :: x :: xs else x :: insertRow r xs

def sortRows : List Row → List Row
  | [] => []
  | r :: rs => insertRow r (sortRows rs)

/-- Accumulates entries on `side` into unsorted buckets. -/
def rowsAccum (side : Side) (acc : List Row) : List SplitEntry → List Row
  | [] => acc
  | e :: rest =>
    if e.kind == kindOn side && activeEntry e.own e.value then
      rowsAccum side (applyContribs acc [] (entryContribs e)) rest
    else
      rowsAccum side acc rest

/-- Splits one side of a period into sorted rows. Mirrors `Book.Rows` in `rows.go`. -/
def rows (side : Side) (entries : List SplitEntry) : List Row :=
  sortRows (rowsAccum side [] entries)

/-- Sum of `amount` for rows matching a given `noRate` currency (`""` for rated rows). -/
def sumNoRate (nr : String) (rs : List Row) : Int :=
  ((rs.filter fun r => r.noRate == nr).map (·.amount)).sum

private theorem sumNoRate_insertRow (nr : String) (r : Row) (rs : List Row) :
    sumNoRate nr (insertRow r rs) = (if r.noRate == nr then r.amount else 0) + sumNoRate nr rs := by
  induction rs with
  | nil =>
    unfold insertRow sumNoRate
    cases h : (r.noRate == nr) <;> simp [h]
  | cons x xs ih =>
    unfold insertRow
    split
    · unfold sumNoRate
      cases hr : (r.noRate == nr) <;> cases hx : (x.noRate == nr) <;> simp [hr, hx]
    · unfold sumNoRate at ih ⊢
      cases hx : (x.noRate == nr) <;> simp only [List.filter_cons, hx, ↓reduceIte,
        Bool.false_eq_true, List.map_cons, List.sum_cons] at ih ⊢
      · exact ih
      · rw [ih]; omega

private theorem sumNoRate_sortRows (nr : String) (rs : List Row) :
    sumNoRate nr (sortRows rs) = sumNoRate nr rs := by
  induction rs with
  | nil => rfl
  | cons r rs ih =>
    unfold sortRows
    rw [sumNoRate_insertRow, ih]
    unfold sumNoRate
    cases hr : (r.noRate == nr) <;> simp [hr]

private theorem sumNoRate_addBucket (nr k nr' : String) (delta : Int) (inc : Bool) (rs : List Row) :
    sumNoRate nr (addBucket k nr' delta inc rs) =
      sumNoRate nr rs + if nr' == nr then delta else 0 := by
  induction rs with
  | nil =>
    unfold addBucket sumNoRate
    cases h : (nr' == nr) <;> simp [h]
  | cons r rest ih =>
    unfold addBucket
    by_cases hmatch : (r.key == k && r.noRate == nr') = true
    · simp only [hmatch, ↓reduceIte]
      have hnrEq : r.noRate = nr' := beq_iff_eq.mp (Bool.and_eq_true _ _ |>.mp hmatch).2
      unfold sumNoRate
      simp only [List.filter_cons, hnrEq]
      cases h : (nr' == nr) <;> simp only [↓reduceIte, Bool.false_eq_true,
        List.map_cons, List.sum_cons] <;> omega
    · simp only [hmatch, Bool.false_eq_true, ↓reduceIte]
      unfold sumNoRate at ih ⊢
      cases hr : (r.noRate == nr) <;> simp only [List.filter_cons, hr, ↓reduceIte,
        Bool.false_eq_true, List.map_cons, List.sum_cons]
      · exact ih
      · rw [ih]; omega

private theorem sumNoRate_applyContribs (nr : String) (rs : List Row)
    (touched : List (String × String)) (cs : List (String × String × Int)) :
    sumNoRate nr (applyContribs rs touched cs) =
      sumNoRate nr rs + ((cs.filter fun c => c.2.1 == nr).map fun c => c.2.2).sum := by
  induction cs generalizing rs touched with
  | nil => simp [applyContribs]
  | cons c rest ih =>
    obtain ⟨k, nr', amt⟩ := c
    unfold applyContribs
    rw [ih, sumNoRate_addBucket]
    cases h : (nr' == nr) <;> simp [h] <;> omega

private theorem map_snd_zip_eq {α β : Type} (xs : List α) (ys : List β) (h : xs.length = ys.length) :
    (xs.zip ys).map Prod.snd = ys := by
  induction xs generalizing ys with
  | nil => cases ys <;> simp_all
  | cons x xs ih =>
    cases ys with
    | nil => simp at h
    | cons y ys => simp only [List.length_cons] at h; simp [ih ys (by omega)]

private theorem lineContribs_sum_rated (kind : Kind) (ln : SplitLine)
    (hw : 0 < (ln.parts.map Prod.snd).sum) :
    (((lineContribs kind ln).filter fun c => c.2.1 == "").map fun c => c.2.2).sum =
      onSide kind ln.value := by
  unfold lineContribs
  have hfilt : ∀ (ps : List ((String × Nat) × Int)),
      (ps.map fun (p, s) => (p.1, "", s)).filter (fun c => c.2.1 == "") =
      ps.map fun (p, s) => (p.1, "", s) := by
    intro ps
    induction ps with
    | nil => rfl
    | cons x rest ih => simp [ih]
  rw [hfilt, List.map_map]
  have hcomp : ((fun c : String × String × Int => c.2.2) ∘ fun x : (String × Nat) × Int => (x.1.1, "", x.2)) =
      Prod.snd := rfl
  rw [hcomp]
  have hlen : ln.parts.length = (allocateSigned (onSide kind ln.value) (ln.parts.map Prod.snd)).length := by
    rw [allocateSigned_length, List.length_map]
  rw [map_snd_zip_eq _ _ hlen]
  exact allocateSigned_sum (onSide kind ln.value) (ln.parts.map Prod.snd) hw

private theorem flatMap_filter_map_sum {α : Type} (xs : List α) (f : α → List (String × String × Int))
    (nr : String) :
    (((xs.flatMap f).filter fun c => c.2.1 == nr).map fun c => c.2.2).sum =
      (xs.map fun x => (((f x).filter fun c => c.2.1 == nr).map fun c => c.2.2).sum).sum := by
  induction xs with
  | nil => simp
  | cons x rest ih =>
    simp only [List.flatMap_cons, List.filter_append, List.map_append, List.sum_append,
      List.map_cons, List.sum_cons, ih]

private theorem sum_onSide_lines (kind : Kind) (lns : List SplitLine) :
    (lns.map fun ln => onSide kind ln.value).sum = onSide kind (lns.map (·.value)).sum := by
  induction lns with
  | nil =>
    cases kind <;> simp [onSide]
  | cons ln rest ih =>
    simp only [List.map_cons, List.sum_cons, ih]
    cases kind <;> simp [onSide] <;> omega

private theorem rowsAccum_rated_sum (side : Side) (acc : List Row) (entries : List SplitEntry)
    (hlines : ∀ e ∈ entries, e.noRate = false → (e.lines.map (·.value)).sum = e.value)
    (hweights : ∀ e ∈ entries, e.noRate = false → ∀ ln ∈ e.lines, 0 < (ln.parts.map Prod.snd).sum)
    (hcurr : ∀ e ∈ entries, e.noRate = true → e.currency ≠ "") :
    sumNoRate "" (rowsAccum side acc entries) =
      sumNoRate "" acc +
        ((entries.filter fun e => activeEntry e.own e.value && e.kind == kindOn side && !e.noRate).map
          fun e => onSide e.kind e.value).sum := by
  induction entries generalizing acc with
  | nil => simp [rowsAccum]
  | cons e rest ih =>
    have hlinesR : ∀ x ∈ rest, x.noRate = false → (x.lines.map (·.value)).sum = x.value :=
      fun x hx => hlines x (List.mem_cons_of_mem _ hx)
    have hweightsR : ∀ x ∈ rest, x.noRate = false → ∀ ln ∈ x.lines, 0 < (ln.parts.map Prod.snd).sum :=
      fun x hx => hweights x (List.mem_cons_of_mem _ hx)
    have hcurrR : ∀ x ∈ rest, x.noRate = true → x.currency ≠ "" :=
      fun x hx => hcurr x (List.mem_cons_of_mem _ hx)
    unfold rowsAccum
    by_cases hmatch : (e.kind == kindOn side && activeEntry e.own e.value) = true
    · simp only [hmatch, ↓reduceIte]
      rw [ih _ hlinesR hweightsR hcurrR, sumNoRate_applyContribs]
      have ⟨hk, hact⟩ := Bool.and_eq_true _ _ |>.mp hmatch
      cases hr : e.noRate
      · -- rated entry
        have hcond : (activeEntry e.own e.value && e.kind == kindOn side && !e.noRate) = true := by
          simp [hact, hk, hr]
        simp only [List.filter_cons, hcond, ↓reduceIte, List.map_cons, List.sum_cons]
        unfold entryContribs
        simp only [hr, Bool.false_eq_true, ↓reduceIte]
        rw [flatMap_filter_map_sum]
        have hmap : e.lines.map (fun x => (((lineContribs e.kind x).filter fun c => c.2.1 == "").map fun c => c.2.2).sum) =
            e.lines.map (fun x => onSide e.kind x.value) := by
          apply List.map_congr_left
          intro ln hln
          exact lineContribs_sum_rated e.kind ln (hweights e List.mem_cons_self hr ln hln)
        rw [hmap, sum_onSide_lines, hlines e List.mem_cons_self hr]
        omega
      · -- unrated entry
        have hcond : (activeEntry e.own e.value && e.kind == kindOn side && !e.noRate) = false := by
          simp [hr]
        simp only [List.filter_cons, hcond, Bool.false_eq_true, ↓reduceIte]
        unfold entryContribs
        simp only [hr, ↓reduceIte]
        have hne : (e.currency == "") = false := beq_false_of_ne (hcurr e List.mem_cons_self hr)
        simp only [List.filter_cons, hne, Bool.false_eq_true, ↓reduceIte, List.filter_nil,
          List.map_nil, List.sum_nil]
        omega
    · simp only [hmatch, Bool.false_eq_true, ↓reduceIte]
      have hcond : (activeEntry e.own e.value && e.kind == kindOn side && !e.noRate) = false := by
        cases hact : activeEntry e.own e.value <;> cases hk : (e.kind == kindOn side) <;>
          simp_all
      simp only [List.filter_cons, hcond, Bool.false_eq_true, ↓reduceIte]
      exact ih acc hlinesR hweightsR hcurrR

/-- **Rows conserve Flow**: for either side (`Out` or `In`), the sum of all rated rows equals the
corresponding `Book.Flow` total, to the cent.
Preconditions guaranteed by Go:
- `hlines`: `counted.Counter.Count` and `counted.Entry.Of` build `entry.Value` as the sum of
  `line.Value` across `entry.Lines`.
- `hweights`: `Whole`, `ByCategory`, `ByTransaction`, `ByTag`, and `ByPerson` always emit
  non-negative weights with positive sum.
- `hcurr`: every unrated transaction carries a non-empty currency code (in `currency.Rates.Convert`,
  an empty currency would not match an unknown foreign code, and unrated rows carry `own.Currency`). -/
theorem rows_rated_sum_eq_flow (side : Side) (entries : List SplitEntry)
    (hlines : ∀ e ∈ entries, e.noRate = false → (e.lines.map (·.value)).sum = e.value)
    (hweights : ∀ e ∈ entries, e.noRate = false → ∀ ln ∈ e.lines, 0 < (ln.parts.map Prod.snd).sum)
    (hcurr : ∀ e ∈ entries, e.noRate = true → e.currency ≠ "") :
    sumNoRate "" (rows side entries) =
      match side with
      | .inc => (flow (entries.map SplitEntry.toFlowEntry)).inSum.amount
      | .out => (flow (entries.map SplitEntry.toFlowEntry)).outSum.amount := by
  unfold rows
  rw [sumNoRate_sortRows, rowsAccum_rated_sum side [] entries hlines hweights hcurr]
  obtain ⟨hIn, hOut⟩ := flow_side_amounts (entries.map SplitEntry.toFlowEntry)
  have hfiltMap : ∀ (l : List SplitEntry) (k : Kind),
      (((l.map SplitEntry.toFlowEntry).filter fun e =>
          activeEntry e.own e.value && e.kind == k && !e.noRate).map fun e => onSide e.kind e.value).sum =
      ((l.filter fun e =>
          activeEntry e.own e.value && e.kind == k && !e.noRate).map fun e => onSide e.kind e.value).sum := by
    intro l k
    induction l with
    | nil => simp
    | cons e rest ih =>
      simp only [List.map_cons, SplitEntry.toFlowEntry, List.filter_cons]
      split <;> simp [ih]
  cases side
  · -- .out
    rw [hOut, hfiltMap entries .spent]
    simp only [sumNoRate, List.filter_nil, List.map_nil, List.sum_nil, Int.zero_add]
    rfl
  · -- .inc
    rw [hIn, hfiltMap entries .income]
    simp only [sumNoRate, List.filter_nil, List.map_nil, List.sum_nil, Int.zero_add]
    rfl

private theorem lineContribs_filter_nonempty (kind : Kind) (ln : SplitLine) (c : String) (hc : c ≠ "") :
    (lineContribs kind ln).filter (fun x => x.2.1 == c) = [] := by
  unfold lineContribs
  have hne : ("" == c) = false := beq_false_of_ne hc.symm
  have hgen : ∀ (ps : List ((String × Nat) × Int)),
      (ps.map fun (p, s) => (p.1, "", s)).filter (fun x => x.2.1 == c) = [] := by
    intro ps
    induction ps with
    | nil => rfl
    | cons x rest ih => simp [hne, ih]
  exact hgen _

private theorem rowsAccum_unrated_sum (side : Side) (c : String) (hc : c ≠ "")
    (acc : List Row) (entries : List SplitEntry) :
    sumNoRate c (rowsAccum side acc entries) =
      sumNoRate c acc +
        ((entries.filter fun e =>
            e.kind == kindOn side && activeEntry e.own e.value && e.noRate && e.currency == c).map
          fun e => onSide e.kind e.own).sum := by
  induction entries generalizing acc with
  | nil => simp [rowsAccum]
  | cons e rest ih =>
    unfold rowsAccum
    by_cases hmatch : (e.kind == kindOn side && activeEntry e.own e.value) = true
    · simp only [hmatch, ↓reduceIte]
      rw [ih, sumNoRate_applyContribs]
      cases hr : e.noRate
      · -- rated: contributes 0 to non-empty c
        simp only [List.filter_cons, hmatch, hr, Bool.and_false, Bool.false_and,
          Bool.false_eq_true, ↓reduceIte]
        unfold entryContribs
        simp only [hr, Bool.false_eq_true, ↓reduceIte]
        rw [flatMap_filter_map_sum]
        have hz : (e.lines.map fun x => (((lineContribs e.kind x).filter fun y => y.2.1 == c).map fun y => y.2.2).sum).sum = 0 := by
          have : e.lines.map (fun x => (((lineContribs e.kind x).filter fun y => y.2.1 == c).map fun y => y.2.2).sum) =
              e.lines.map fun _ => (0 : Int) := by
            apply List.map_congr_left
            intro ln _
            rw [lineContribs_filter_nonempty e.kind ln c hc]
            rfl
          rw [this]
          clear this
          induction e.lines <;> simp_all
        rw [hz]; omega
      · -- unrated
        unfold entryContribs
        simp only [hr, ↓reduceIte]
        cases hcur : (e.currency == c)
        · simp only [List.filter_cons, hmatch, hr, hcur, Bool.and_true, Bool.and_false,
            Bool.false_eq_true, ↓reduceIte, List.filter_nil, List.map_nil, List.sum_nil]
          omega
        · simp only [List.filter_cons, hmatch, hr, hcur, Bool.and_true, ↓reduceIte,
            List.filter_nil, List.map_cons, List.map_nil, List.sum_cons, List.sum_nil]
          omega
    · simp only [hmatch, Bool.false_eq_true, ↓reduceIte]
      have hcond : (e.kind == kindOn side && activeEntry e.own e.value && e.noRate && e.currency == c) = false := by
        simp [hmatch]
      simp only [List.filter_cons, hcond, Bool.false_eq_true, ↓reduceIte]
      exact ih acc

/-- **Unrated currency conservation**: for every missing-rate currency `c ≠ ""`, the sum of unrated
rows for `c` equals the sum of `onSide(kind, own)` over active unrated entries in currency `c`. -/
theorem rows_unrated_sum_eq (side : Side) (c : String) (hc : c ≠ "") (entries : List SplitEntry) :
    sumNoRate c (rows side entries) =
      ((entries.filter fun e =>
          e.kind == kindOn side && activeEntry e.own e.value && e.noRate && e.currency == c).map
        fun e => onSide e.kind e.own).sum := by
  unfold rows
  rw [sumNoRate_sortRows, rowsAccum_unrated_sum side c hc [] entries]
  simp [sumNoRate]

/-! ### Shares (`lookback.Shares`) -/

/-- Proportional weights extracted from rows: positive rated amounts keep their magnitude;
zero or unrated rows get `0`. -/
def shareWeights (rs : List Row) : List Nat :=
  rs.map fun r => if r.noRate == "" && 0 < r.amount then r.amount.natAbs else 0

/-- Divides `whole` among `rs` in proportion to their amounts, returning `none` if any rated row
is negative or if there are no positive rated rows. Mirrors `lookback.Shares`. -/
def shares (rs : List Row) (whole : Int) : Option (List Int) :=
  if rs.any fun r => r.noRate == "" && decide (r.amount < 0) then
    none
  else
    let ws := shareWeights rs
    if ws.sum == 0 then none
    else some (allocateSigned whole ws)

/-- **Shares add up to the whole**: whenever `shares rs whole` succeeds, the shares sum to `whole`,
to the last unit. -/
theorem shares_sum (rs : List Row) (whole : Int) (xs : List Int)
    (h : shares rs whole = some xs) :
    xs.sum = whole := by
  unfold shares at h
  split at h
  · cases h
  · dsimp only at h
    split at h
    · cases h
    · rename_i hneg hpos
      have hw : 0 < (shareWeights rs).sum := by
        have hne : (shareWeights rs).sum ≠ 0 := fun hz => hpos (beq_iff_eq.mpr hz)
        omega
      cases h
      exact allocateSigned_sum whole (shareWeights rs) hw

/-- **Share count matches row count**. -/
theorem shares_length (rs : List Row) (whole : Int) (xs : List Int)
    (h : shares rs whole = some xs) :
    xs.length = rs.length := by
  unfold shares at h
  split at h
  · cases h
  · dsimp only at h
    split at h
    · cases h
    · cases h
      rw [allocateSigned_length]
      simp [shareWeights]

/-- **Unrated rows get zero share**: a row with `noRate ≠ ""` always receives `0`. -/
theorem shares_noRate_zero (rs : List Row) (whole : Int) (xs : List Int)
    (h : shares rs whole = some xs) (i : Nat) (r : Row) (hr : rs[i]? = some r)
    (hnr : r.noRate ≠ "") :
    xs[i]? = some 0 := by
  unfold shares at h
  split at h
  · cases h
  · dsimp only at h
    split at h
    · cases h
    · cases h
      have hw : (shareWeights rs)[i]? = some 0 := by
        simp only [shareWeights, List.getElem?_map, hr, Option.map_some]
        have hne : (r.noRate == "") = false := beq_false_of_ne hnr
        simp [hne]
      exact allocateSigned_zero_weight whole (shareWeights rs) i hw

/-- **Negative rated row rejects shares**: parts of a whole cannot be negative. -/
theorem shares_none_on_negative (rs : List Row) (whole : Int)
    (h : ∃ r ∈ rs, r.noRate = "" ∧ r.amount < 0) :
    shares rs whole = none := by
  obtain ⟨r, hr, hnr, hlt⟩ := h
  unfold shares
  have hany : (rs.any fun x => x.noRate == "" && decide (x.amount < 0)) = true := by
    rw [List.any_eq_true]
    exact ⟨r, hr, by simp [hnr, hlt]⟩
  simp [hany]

/-- **Share bounds**: for non-negative `whole`, every share lies in `[0, whole]`. -/
theorem shares_bounds (rs : List Row) (whole : Int) (hw : 0 ≤ whole) (xs : List Int)
    (h : shares rs whole = some xs) :
    ∀ x ∈ xs, 0 ≤ x ∧ x ≤ whole := by
  have hsum := shares_sum rs whole xs h
  have hnonneg : ∀ x ∈ xs, 0 ≤ x := by
    unfold shares at h
    split at h
    · cases h
    · dsimp only at h
      split at h
      · cases h
      · cases h
        exact (allocateSigned_sign whole (shareWeights rs)).1 hw
  have sum_nonneg : ∀ (m : List Int), (∀ y ∈ m, 0 ≤ y) → 0 ≤ m.sum := by
    intro m hm
    induction m with
    | nil => simp
    | cons b bs ihb =>
      have hb := hm b List.mem_cons_self
      have hbs := ihb fun y hy => hm y (List.mem_cons_of_mem _ hy)
      simp only [List.sum_cons]; omega
  have le_sum : ∀ (l : List Int), (∀ y ∈ l, 0 ≤ y) → ∀ y ∈ l, y ≤ l.sum := by
    intro l hl
    induction l with
    | nil => intro y hy; simp at hy
    | cons a rest ih =>
      have ha : 0 ≤ a := hl a List.mem_cons_self
      have hr : ∀ y ∈ rest, 0 ≤ y := fun y hy => hl y (List.mem_cons_of_mem _ hy)
      have hrsum : 0 ≤ rest.sum := sum_nonneg rest hr
      intro y hy
      rcases List.mem_cons.mp hy with rfl | hy'
      · simp only [List.sum_cons]; omega
      · have := ih hr y hy'
        simp only [List.sum_cons]; omega
  intro x hx
  have hle := le_sum xs hnonneg x hx
  exact ⟨hnonneg x hx, by omega⟩

/-! ### OutOf (`lookback.OutOf`) -/

/-- Running-difference breakdown from accumulated `sum` and previous rounded total `before`. -/
def outOfFrom (whole : Int) (total : Nat) (sum before : Int) : List Int → List Int
  | [] => []
  | p :: rest =>
    let sum' := sum + p
    let now := CashFlux.round (sum' * whole) total
    (now - before) :: outOfFrom whole total sum' now rest

/-- Breaks `whole` across `parts` of `total` (where `0 < total`) by taking the difference of
successively rounded running totals. Mirrors `lookback.OutOf`. -/
def outOf (whole : Int) (total : Nat) (parts : List Int) : List Int :=
  outOfFrom whole total 0 0 parts

private theorem outOfFrom_sum (whole : Int) (total : Nat) (parts : List Int) :
    ∀ sum before, before = CashFlux.round (sum * whole) total →
      (outOfFrom whole total sum before parts).sum =
        CashFlux.round ((sum + parts.sum) * whole) total - before := by
  induction parts with
  | nil =>
    intro sum before hb
    simp [outOfFrom, hb]
  | cons p rest ih =>
    intro sum before hb
    unfold outOfFrom
    simp only [List.sum_cons]
    have hrest := ih (sum + p) (CashFlux.round ((sum + p) * whole) total) rfl
    rw [hrest]
    rw [show sum + p + rest.sum = sum + (p + rest.sum) by omega]
    omega

/-- **OutOf telescopes**: the sum of the parts equals the rounded total of `parts.sum * whole / total`. -/
theorem outOf_telescopes (whole : Int) (total : Nat) (ht : 0 < total) (parts : List Int) :
    (outOf whole total parts).sum = CashFlux.round (parts.sum * whole) total := by
  have hzero : CashFlux.round ((0 : Int) * whole) total = 0 := by
    have hz : (0 : Int) * whole = 0 * (total : Int) := by omega
    rw [hz]
    exact CashFlux.round_exact 0 total ht
  unfold outOf
  rw [outOfFrom_sum whole total parts 0 0 hzero.symm]
  simp

/-- **OutOf conservation**: when `parts` add up to positive `total`, the shares add up to `whole`,
to the last unit, regardless of signs in `parts`. -/
theorem outOf_conserves (whole : Int) (total : Nat) (ht : 0 < total) (parts : List Int)
    (hsum : parts.sum = (total : Int)) :
    (outOf whole total parts).sum = whole := by
  rw [outOf_telescopes whole total ht parts, hsum, Int.mul_comm]
  exact CashFlux.round_exact whole total ht

/-- **OutOf preserves length**. -/
theorem outOf_length (whole : Int) (total : Nat) (parts : List Int) :
    (outOf whole total parts).length = parts.length := by
  have gen : ∀ sum before (ps : List Int), (outOfFrom whole total sum before ps).length = ps.length := by
    intro sum before ps
    induction ps generalizing sum before with
    | nil => rfl
    | cons p rest ih => simp [outOfFrom, ih]
  exact gen 0 0 parts

/-- **OutOf per-step accuracy**: every running difference is within 1 minor unit of its exact
proportion `p * whole / total`. -/
theorem outOf_step_near (whole : Int) (total : Nat) (ht : 0 < total) (sum p : Int) :
    (CashFlux.round ((sum + p) * whole) total - CashFlux.round (sum * whole) total) * total - p * whole ≤ total ∧
    -(total : Int) ≤
      (CashFlux.round ((sum + p) * whole) total - CashFlux.round (sum * whole) total) * total - p * whole := by
  obtain ⟨u1, l1⟩ := CashFlux.round_accurate ((sum + p) * whole) total ht
  obtain ⟨u2, l2⟩ := CashFlux.round_accurate (sum * whole) total ht
  rw [Int.sub_mul]
  have hadd : (sum + p) * whole = sum * whole + p * whole := Int.add_mul sum p whole
  rw [hadd] at u1 l1 ⊢
  constructor <;> omega

/-- **OutOf step direction**: for non-negative `whole`, a non-negative part yields a non-negative
share, a non-positive part yields a non-positive share, and a zero part yields zero. -/
theorem outOf_step_direction (whole : Int) (total : Nat) (hw : 0 ≤ whole) (sum p : Int) :
    (0 ≤ p → 0 ≤ CashFlux.round ((sum + p) * whole) total - CashFlux.round (sum * whole) total) ∧
    (p ≤ 0 → CashFlux.round ((sum + p) * whole) total - CashFlux.round (sum * whole) total ≤ 0) ∧
    (p = 0 → CashFlux.round ((sum + p) * whole) total - CashFlux.round (sum * whole) total = 0) := by
  refine ⟨?_, ?_, ?_⟩
  · intro hp
    have hle : sum * whole ≤ (sum + p) * whole :=
      Int.mul_le_mul_of_nonneg_right (by omega) hw
    have := CashFlux.round_mono total hle
    omega
  · intro hp
    have hle : (sum + p) * whole ≤ sum * whole :=
      Int.mul_le_mul_of_nonneg_right (by omega) hw
    have := CashFlux.round_mono total hle
    omega
  · intro hp; subst hp; simp

/-! ### Largest (`lookback.Largest`) -/

/-- Folds rows beyond the first `most` rated rows into a single remainder row, keeping all unrated
rows untouched. Mirrors `lookback.Largest`. -/
def largestGo (most : Nat) (kept : List Row) (rest : Option Row) : List Row → List Row × Option Row
  | [] => (kept.reverse, rest)
  | r :: rs =>
    if r.noRate != "" || kept.length < most then
      largestGo most (r :: kept) rest rs
    else
      let rest' := match rest with
        | none => some ⟨"", "", r.amount, r.count⟩
        | some acc => some { acc with amount := acc.amount + r.amount, count := acc.count + r.count }
      largestGo most kept rest' rs

def largest (rs : List Row) (most : Nat) : List Row × Option Row :=
  largestGo most [] none rs

/-- Sum of `count` for rows matching a given `noRate` currency. -/
def countNoRate (nr : String) (rs : List Row) : Nat :=
  ((rs.filter fun r => r.noRate == nr).map (·.count)).sum

private theorem sumNoRate_reverse (nr : String) (rs : List Row) :
    sumNoRate nr rs.reverse = sumNoRate nr rs := by
  induction rs with
  | nil => rfl
  | cons r rest ih =>
    unfold sumNoRate at ih ⊢
    simp only [List.reverse_cons, List.filter_append, List.map_append, List.sum_append,
      List.filter_cons, List.filter_nil]
    cases hr : (r.noRate == nr) <;> simp only [↓reduceIte, Bool.false_eq_true,
      List.map_cons, List.sum_cons, List.map_nil, List.sum_nil] at ih ⊢ <;> omega

private theorem countNoRate_reverse (nr : String) (rs : List Row) :
    countNoRate nr rs.reverse = countNoRate nr rs := by
  induction rs with
  | nil => rfl
  | cons r rest ih =>
    unfold countNoRate at ih ⊢
    simp only [List.reverse_cons, List.filter_append, List.map_append, List.sum_append,
      List.filter_cons, List.filter_nil]
    cases hr : (r.noRate == nr) <;> simp only [↓reduceIte, Bool.false_eq_true,
      List.map_cons, List.sum_cons, List.map_nil, List.sum_nil] at ih ⊢ <;> omega

private theorem largestGo_conserves (most : Nat) (kept : List Row) (rest : Option Row) (rs : List Row) :
    let res := largestGo most kept rest rs
    sumNoRate "" res.1 + (res.2.map (·.amount)).getD 0 =
      sumNoRate "" kept + (rest.map (·.amount)).getD 0 + sumNoRate "" rs ∧
    countNoRate "" res.1 + (res.2.map (·.count)).getD 0 =
      countNoRate "" kept + (rest.map (·.count)).getD 0 + countNoRate "" rs := by
  induction rs generalizing kept rest with
  | nil =>
    simp only [largestGo, sumNoRate_reverse, countNoRate_reverse]
    simp [sumNoRate, countNoRate]
  | cons r tail ih =>
    unfold largestGo
    split
    · have h := ih (r :: kept) rest
      simp only [sumNoRate, countNoRate, List.filter_cons] at h ⊢
      cases hr : (r.noRate == "") <;> simp only [hr, ↓reduceIte, Bool.false_eq_true,
        List.map_cons, List.sum_cons] at h ⊢ <;> omega
    · rename_i hnot
      have hnr : r.noRate == "" := by
        cases h : (r.noRate == "")
        · simp [bne, h] at hnot
        · rfl
      cases rest with
      | none =>
        have h := ih kept (some ⟨"", "", r.amount, r.count⟩)
        simp only [Option.map_some, Option.map_none, Option.getD_some, Option.getD_none,
          sumNoRate, countNoRate, List.filter_cons, hnr, ↓reduceIte, List.map_cons, List.sum_cons] at h ⊢
        omega
      | some acc =>
        have h := ih kept (some { acc with amount := acc.amount + r.amount, count := acc.count + r.count })
        simp only [Option.map_some, Option.getD_some, sumNoRate, countNoRate, List.filter_cons,
          hnr, ↓reduceIte, List.map_cons, List.sum_cons] at h ⊢
        omega

/-- **Largest conserves rated amounts and counts**: the kept rated rows plus the collapsed
remainder equal the original rated total and transaction count, to the cent. -/
theorem largest_conserves (rs : List Row) (most : Nat) :
    let (kept, rest) := largest rs most
    sumNoRate "" kept + (rest.map (·.amount)).getD 0 = sumNoRate "" rs ∧
    countNoRate "" kept + (rest.map (·.count)).getD 0 = countNoRate "" rs := by
  have h := largestGo_conserves most [] none rs
  simp only [largest, sumNoRate, countNoRate, List.filter_nil, List.map_nil, List.sum_nil,
    Option.map_none, Option.getD_none, Int.zero_add, Nat.zero_add] at h ⊢
  exact h

private theorem largestGo_kept_rated_le (most : Nat) (kept : List Row) (rest : Option Row)
    (rs : List Row) (hinit : (kept.filter fun r => r.noRate == "").length ≤ most) :
    ((largestGo most kept rest rs).1.filter fun r => r.noRate == "").length ≤ most := by
  induction rs generalizing kept rest with
  | nil =>
    simp only [largestGo, List.filter_reverse, List.length_reverse]
    exact hinit
  | cons r tail ih =>
    unfold largestGo
    split
    · rename_i hcond
      apply ih
      cases hr : (r.noRate == "")
      · simp [hr, hinit]
      · have hlt : kept.length < most := by
          simp [bne, hr] at hcond
          exact hcond
        have hle : (kept.filter fun r => r.noRate == "").length ≤ kept.length :=
          List.length_filter_le _ _
        simp only [List.filter_cons, hr, ↓reduceIte, List.length_cons]
        omega
    · exact ih kept _ hinit

/-- **Largest keeps at most `most` rated rows**. -/
theorem largest_kept_rated_le (rs : List Row) (most : Nat) :
    ((largest rs most).1.filter fun r => r.noRate == "").length ≤ most :=
  largestGo_kept_rated_le most [] none rs (by simp)

private theorem largestGo_unrated_sum (c : String) (hc : c ≠ "") (most : Nat)
    (kept : List Row) (rest : Option Row) (rs : List Row) :
    sumNoRate c (largestGo most kept rest rs).1 = sumNoRate c kept + sumNoRate c rs := by
  induction rs generalizing kept rest with
  | nil => simp [largestGo, sumNoRate]
  | cons r tail ih =>
    unfold largestGo
    split
    · rw [ih]
      unfold sumNoRate
      cases hr : (r.noRate == c)
      · simp only [List.filter_cons, hr, Bool.false_eq_true, ↓reduceIte]
      · simp only [List.filter_cons, hr, ↓reduceIte, List.map_cons, List.sum_cons]; omega
    · rename_i hnot
      have hnr : r.noRate = "" := by
        cases h : (r.noRate == "")
        · simp [bne, h] at hnot
        · exact beq_iff_eq.mp h
      have hne : (r.noRate == c) = false := by rw [hnr]; exact beq_false_of_ne hc.symm
      rw [ih]
      unfold sumNoRate
      simp [hne]

/-- **Largest preserves every unrated currency untouched**. -/
theorem largest_unrated_preserved (rs : List Row) (most : Nat) (c : String) (hc : c ≠ "") :
    sumNoRate c (largest rs most).1 = sumNoRate c rs := by
  have h := largestGo_unrated_sum c hc most [] none rs
  simp only [largest, sumNoRate, List.filter_nil, List.map_nil, List.sum_nil, Int.zero_add] at h ⊢
  exact h

private theorem largestGo_rest_rated (most : Nat) (kept : List Row) (rest : Option Row)
    (rs : List Row) (hrest : ∀ x, rest = some x → x.noRate = "") :
    ∀ x, (largestGo most kept rest rs).2 = some x → x.noRate = "" := by
  induction rs generalizing kept rest with
  | nil => exact hrest
  | cons r tail ih =>
    unfold largestGo
    split
    · exact ih (r :: kept) rest hrest
    · cases rest with
      | none =>
        apply ih kept (some ⟨"", "", r.amount, r.count⟩)
        intro x hx; cases hx; rfl
      | some acc =>
        apply ih kept (some { acc with amount := acc.amount + r.amount, count := acc.count + r.count })
        intro x hx; cases hx; exact hrest acc rfl

/-- The collapsed remainder row, when present, is always a rated row (`noRate = ""`). -/
theorem largest_rest_noRate_empty (rs : List Row) (most : Nat) (x : Row)
    (h : (largest rs most).2 = some x) : x.noRate = "" :=
  largestGo_rest_rated most [] none rs (by intro _ hc; cases hc) x h

/-- When `rs` has at most `most` rows, nothing is collapsed into `rest`. -/
theorem largest_short_no_rest (rs : List Row) (most : Nat) (h : rs.length ≤ most) :
    largest rs most = (rs, none) := by
  have gen : ∀ kept (tail : List Row), kept.length + tail.length ≤ most →
      largestGo most kept none tail = (kept.reverse ++ tail, none) := by
    intro kept tail hlen
    induction tail generalizing kept with
    | nil => simp [largestGo]
    | cons r rest ih =>
      have hlt : kept.length < most := by simp only [List.length_cons] at hlen; omega
      have hcond : (r.noRate != "" || decide (kept.length < most)) = true := by simp [hlt]
      unfold largestGo
      simp only [hcond, ↓reduceIte]
      rw [ih (r :: kept) (by simp only [List.length_cons] at hlen ⊢; omega)]
      simp [List.reverse_cons]
  have hres := gen [] rs (by simpa using h)
  simpa [largest] using hres

/-! ### Changes and MostChanged (`lookback.Changes`, `lookback.MostChanged`) -/

/-- A row together with its prior-period amount and period-over-period delta. -/
structure Change where
  row : Row
  before : Int
  change : Int
  isNew : Bool
  deriving DecidableEq, Repr

/-- Key identifying a row in `Changes`: `(key, noRate)`. -/
def Row.id (r : Row) : String × String := (r.key, r.noRate)

/-- Looks up the first row with matching `(key, noRate)`. -/
def findRow (id : String × String) : List Row → Option Row
  | [] => none
  | r :: rs => if r.id == id then some r else findRow id rs

/-- Joins rows of two periods in order of `now`, then remaining rows of `before`.
Mirrors `lookback.Changes` in `rows.go`. -/
def changes (now before : List Row) : List Change :=
  let fromNow := now.map fun r =>
    match findRow r.id before with
    | some was => ⟨r, was.amount, r.amount - was.amount, false⟩
    | none => ⟨r, 0, r.amount, true⟩
  let fromBefore := (before.filter fun r => (findRow r.id now).isNone).map fun r =>
    ⟨⟨r.key, r.noRate, 0, 0⟩, r.amount, -r.amount, false⟩
  fromNow ++ fromBefore

/-- **Row-level reconciliation**: every change row satisfies `before + change = amount`, and a
new row has `before = 0` and `change = amount`. -/
theorem changes_row_reconciles (now before : List Row) (c : Change)
    (hc : c ∈ changes now before) :
    c.before + c.change = c.row.amount ∧
    (c.isNew = true → c.before = 0 ∧ c.change = c.row.amount) := by
  unfold changes at hc
  rcases List.mem_append.mp hc with h1 | h2
  · obtain ⟨r, _, rfl⟩ := List.mem_map.mp h1
    cases hfind : findRow r.id before with
    | none => simp
    | some was => simp; omega
  · obtain ⟨r, _, rfl⟩ := List.mem_map.mp h2
    simp; omega

/-- Predicate stating that every row in `rs` has a distinct `(key, noRate)` identifier,
guaranteed by `Book.Rows` (which builds from `map[rowID]*Row`). -/
def UniqueRowIDs : List Row → Prop
  | [] => True
  | r :: rs => (∀ x ∈ rs, x.id ≠ r.id) ∧ UniqueRowIDs rs

private theorem findRow_none_iff (id : String × String) (rs : List Row) :
    findRow id rs = none ↔ ∀ r ∈ rs, r.id ≠ id := by
  induction rs with
  | nil => simp [findRow]
  | cons r rest ih =>
    unfold findRow
    by_cases h : (r.id == id) = true
    · have heq : r.id = id := beq_iff_eq.mp h
      simp only [h, ↓reduceIte]
      constructor
      · intro hc; cases hc
      · intro hall; exact absurd heq (hall r List.mem_cons_self)
    · have hne : r.id ≠ id := fun e => h (beq_iff_eq.mpr e)
      simp only [h, Bool.false_eq_true, ↓reduceIte, ih, List.mem_cons]
      constructor
      · intro hrest x hx
        rcases hx with rfl | hx'
        · exact hne
        · exact hrest x hx'
      · intro hall x hx
        exact hall x (Or.inr hx)

private theorem findRow_some_of_mem (rs : List Row) (huniq : UniqueRowIDs rs)
    (r : Row) (hr : r ∈ rs) : findRow r.id rs = some r := by
  induction rs with
  | nil => simp at hr
  | cons x rest ih =>
    obtain ⟨hfresh, hrest⟩ := huniq
    unfold findRow
    rcases List.mem_cons.mp hr with rfl | hr'
    · simp
    · have hne : x.id ≠ r.id := (hfresh r hr').symm
      have hbeq : (x.id == r.id) = false := beq_false_of_ne hne
      simp [hbeq, ih hrest hr']

private theorem findRow_some_mem (id : String × String) (rs : List Row) (w : Row)
    (h : findRow id rs = some w) : w ∈ rs ∧ w.id = id := by
  induction rs with
  | nil => simp [findRow] at h
  | cons x rest ih =>
    unfold findRow at h
    split at h
    · rename_i heq
      cases h
      exact ⟨List.mem_cons_self, beq_iff_eq.mp heq⟩
    · obtain ⟨hm, hid⟩ := ih h
      exact ⟨List.mem_cons_of_mem _ hm, hid⟩

private theorem sum_before_partition (nr : String) (now before : List Row)
    (hnow : UniqueRowIDs now) (hbefore : UniqueRowIDs before) :
    ((now.filter fun r => r.noRate == nr).map fun r =>
        match findRow r.id before with | some was => was.amount | none => 0).sum +
    ((before.filter fun r => (findRow r.id now).isNone && r.noRate == nr).map (·.amount)).sum =
      sumNoRate nr before := by
  induction before generalizing now with
  | nil =>
    have h0 : ∀ (l : List Row), (l.map fun (_ : Row) => (0 : Int)).sum = 0 := by
      intro l; induction l <;> simp_all
    have hmap : ((now.filter fun r => r.noRate == nr).map fun r =>
        match findRow r.id [] with | some was => was.amount | none => 0) =
        (now.filter fun r => r.noRate == nr).map fun _ => (0 : Int) := by
      apply List.map_congr_left; intro r _; rfl
    rw [hmap, h0]
    simp [sumNoRate]
  | cons b rest ih =>
    obtain ⟨hbfresh, hbrest⟩ := hbefore
    have ih' := ih now hnow hbrest
    -- Split on whether `b.id` appears in `now`.
    cases hfindB : findRow b.id now with
    | none =>
      -- `b` is not in `now`, so no `r ∈ now` matches `b.id`, and `b` stays in the `before` filter.
      have hnotMem : ∀ r ∈ now, r.id ≠ b.id := (findRow_none_iff b.id now).mp hfindB
      have hmapEq : (now.filter fun r => r.noRate == nr).map (fun r =>
            match findRow r.id (b :: rest) with | some was => was.amount | none => 0) =
          (now.filter fun r => r.noRate == nr).map (fun r =>
            match findRow r.id rest with | some was => was.amount | none => 0) := by
        apply List.map_congr_left
        intro r hr
        have hrMem := (List.mem_filter.mp hr).1
        have hne : (b.id == r.id) = false := beq_false_of_ne (hnotMem r hrMem).symm
        simp [findRow, hne]
      rw [hmapEq]
      unfold sumNoRate at ih' ⊢
      simp only [List.filter_cons, hfindB, Option.isNone_none, Bool.true_and]
      cases hbnr : (b.noRate == nr) <;> simp only [↓reduceIte, Bool.false_eq_true,
        List.map_cons, List.sum_cons] <;> omega
    | some rNow =>
      -- `b` matches `rNow ∈ now` (uniquely!). `b` is filtered out of `fromBefore`, and contributes
      -- `b.amount` at `rNow` in `fromNow`.
      -- Show the difference between `b :: rest` and `rest` summed over `now.filter (·.noRate == nr)`
      -- is `b.amount` if `b.noRate == nr`, else `0`.
      have hdiff : ∀ (l : List Row), UniqueRowIDs l →
          (∀ x ∈ l, x.id = b.id → findRow x.id rest = none) →
          ((l.filter fun r => r.noRate == nr).map fun r =>
              match findRow r.id (b :: rest) with | some was => was.amount | none => 0).sum =
          ((l.filter fun r => r.noRate == nr).map fun r =>
              match findRow r.id rest with | some was => was.amount | none => 0).sum +
          if (findRow b.id l).isSome && (b.noRate == nr) then b.amount else 0 := by
        intro l hl hnoneRest
        induction l with
        | nil => simp [findRow]
        | cons x xs ihx =>
          obtain ⟨hxfresh, hxs⟩ := hl
          have hih := ihx hxs (fun y hy => hnoneRest y (List.mem_cons_of_mem _ hy))
          by_cases hxb : x.id = b.id
          · have hnotInXs : findRow b.id xs = none := by
              rw [findRow_none_iff]
              intro y hy heq
              exact hxfresh y hy (heq.trans hxb.symm)
            have hfindX : findRow x.id rest = none := hnoneRest x List.mem_cons_self hxb
            have hxnr : x.noRate = b.noRate := congrArg Prod.snd hxb
            have hbx : (b.id == x.id) = true := beq_iff_eq.mpr hxb.symm
            have hxbB : (x.id == b.id) = true := beq_iff_eq.mpr hxb
            have hhead1 : findRow x.id (b :: rest) = some b := by simp [findRow, hbx]
            have hhead2 : findRow b.id (x :: xs) = some x := by simp [findRow, hxbB]
            rw [hnotInXs] at hih
            simp only [Option.isSome_none, Bool.false_and, Bool.false_eq_true, ↓reduceIte,
              Int.add_zero] at hih
            simp only [List.filter_cons, hhead2, Option.isSome_some, Bool.true_and, hxnr]
            cases hbnr : (b.noRate == nr) <;> simp only [↓reduceIte, Bool.false_eq_true,
              List.map_cons, List.sum_cons, hhead1, hfindX] <;> rw [hih] <;> omega
          · have hbx : (b.id == x.id) = false := beq_false_of_ne (Ne.symm hxb)
            have hxbB : (x.id == b.id) = false := beq_false_of_ne hxb
            have hhead1 : findRow x.id (b :: rest) = findRow x.id rest := by simp [findRow, hbx]
            have hhead2 : findRow b.id (x :: xs) = findRow b.id xs := by simp [findRow, hxbB]
            simp only [List.filter_cons, hhead2]
            cases hxnr : (x.noRate == nr) <;> simp only [↓reduceIte, Bool.false_eq_true,
              List.map_cons, List.sum_cons, hhead1] <;> rw [hih] <;> omega
      have hnoneRest : ∀ x ∈ now, x.id = b.id → findRow x.id rest = none := by
        intro x _ hxb
        rw [hxb, findRow_none_iff]
        exact hbfresh
      have hd := hdiff now hnow hnoneRest
      rw [hfindB] at hd
      simp only [Option.isSome_some, Bool.true_and] at hd
      unfold sumNoRate at ih' ⊢
      simp only [List.filter_cons, hfindB, Option.isNone_some, Bool.false_and,
        Bool.false_eq_true, ↓reduceIte]
      cases hbnr : (b.noRate == nr) <;> simp only [hbnr, ↓reduceIte, Bool.false_eq_true,
        List.map_cons, List.sum_cons] at hd ⊢ <;> omega

/-- **Changes conserve totals across both periods**: when `now` and `before` have unique row IDs
(guaranteed by `Book.Rows`), for any `noRate` bucket (`""` for rated rows, or any unrated
currency):
1. current amounts sum to `sumNoRate nr now`;
2. prior amounts sum to `sumNoRate nr before`;
3. deltas sum to `sumNoRate nr now - sumNoRate nr before`. -/
theorem changes_conserves (nr : String) (now before : List Row)
    (hnow : UniqueRowIDs now) (hbefore : UniqueRowIDs before) :
    let cs := (changes now before).filter fun c => c.row.noRate == nr
    (cs.map fun c => c.row.amount).sum = sumNoRate nr now ∧
    (cs.map (·.before)).sum = sumNoRate nr before ∧
    (cs.map (·.change)).sum = sumNoRate nr now - sumNoRate nr before := by
  have hnowPart : ∀ (l : List Row),
      ((((l.map fun r =>
          match findRow r.id before with
          | some was => Change.mk r was.amount (r.amount - was.amount) false
          | none => Change.mk r 0 r.amount true).filter fun c => c.row.noRate == nr).map
        fun c => c.row.amount).sum) = sumNoRate nr l := by
    intro l
    unfold sumNoRate
    induction l with
    | nil => simp
    | cons r rest ih =>
      simp only [List.map_cons, List.filter_cons]
      cases hfind : findRow r.id before <;>
        (dsimp only; cases hr : (r.noRate == nr) <;>
          simp only [↓reduceIte, Bool.false_eq_true, List.map_cons, List.sum_cons, ih])
  have hfromBeforeAmt : ∀ (l : List Row),
      ((((l.filter fun r => (findRow r.id now).isNone).map fun r =>
          Change.mk ⟨r.key, r.noRate, 0, 0⟩ r.amount (-r.amount) false).filter
        fun c => c.row.noRate == nr).map fun c => c.row.amount).sum = 0 := by
    intro l
    induction l with
    | nil => simp
    | cons b rest ih =>
      simp only [List.filter_cons]
      cases hnone : (findRow b.id now).isNone
      · simp only [Bool.false_eq_true, ↓reduceIte]; exact ih
      · simp only [↓reduceIte, List.map_cons, List.filter_cons]
        cases hbnr : (b.noRate == nr) <;>
          simp only [↓reduceIte, Bool.false_eq_true, List.map_cons, List.sum_cons, ih,
            Int.zero_add]
  have hnowBefore : ∀ (l : List Row),
      ((((l.map fun r =>
          match findRow r.id before with
          | some was => Change.mk r was.amount (r.amount - was.amount) false
          | none => Change.mk r 0 r.amount true).filter fun c => c.row.noRate == nr).map
        (·.before)).sum) =
      ((l.filter fun r => r.noRate == nr).map fun r =>
        match findRow r.id before with | some was => was.amount | none => 0).sum := by
    intro l
    induction l with
    | nil => simp
    | cons r rest ih =>
      simp only [List.map_cons, List.filter_cons]
      cases hfind : findRow r.id before <;>
        (dsimp only; cases hr : (r.noRate == nr) <;>
          simp only [hfind, ↓reduceIte, Bool.false_eq_true, List.map_cons, List.sum_cons, ih])
  have hbeforeBefore : ∀ (l : List Row),
      ((((l.filter fun r => (findRow r.id now).isNone).map fun r =>
          Change.mk ⟨r.key, r.noRate, 0, 0⟩ r.amount (-r.amount) false).filter
        fun c => c.row.noRate == nr).map (·.before)).sum =
      ((l.filter fun r => (findRow r.id now).isNone && r.noRate == nr).map (·.amount)).sum := by
    intro l
    induction l with
    | nil => simp
    | cons b rest ih =>
      simp only [List.filter_cons]
      cases hnone : (findRow b.id now).isNone <;>
        cases hbnr : (b.noRate == nr)
      · simp [ih]
      · simp [ih]
      · simp [hbnr, ih]
      · simp [hbnr, ih]
  have hsumAmt :
      (((changes now before).filter fun c => c.row.noRate == nr).map fun c => c.row.amount).sum =
        sumNoRate nr now := by
    unfold changes
    simp only [List.filter_append, List.map_append, List.sum_append]
    rw [hnowPart now, hfromBeforeAmt before]; omega
  have hsumBef :
      (((changes now before).filter fun c => c.row.noRate == nr).map (·.before)).sum =
        sumNoRate nr before := by
    unfold changes
    simp only [List.filter_append, List.map_append, List.sum_append]
    rw [hnowBefore now, hbeforeBefore before]
    exact sum_before_partition nr now before hnow hbefore
  have hrec : ∀ (l : List Change), (∀ c ∈ l, c.before + c.change = c.row.amount) →
      (l.map (·.before)).sum + (l.map (·.change)).sum = (l.map fun c => c.row.amount).sum := by
    intro l hl
    induction l with
    | nil => simp
    | cons c rest ih =>
      have hc := hl c List.mem_cons_self
      have hr := ih fun x hx => hl x (List.mem_cons_of_mem _ hx)
      simp only [List.map_cons, List.sum_cons]; omega
  have hrecAll := hrec ((changes now before).filter fun c => c.row.noRate == nr) (fun c hc =>
    (changes_row_reconciles now before c (List.mem_filter.mp hc).1).1)
  refine ⟨hsumAmt, hsumBef, ?_⟩
  omega

/-- **Comparing a period with itself**: every row has zero change and `isNew = false`. -/
theorem changes_self_zero (rs : List Row) (huniq : UniqueRowIDs rs) (c : Change)
    (hc : c ∈ changes rs rs) :
    c.change = 0 ∧ c.isNew = false := by
  unfold changes at hc
  rcases List.mem_append.mp hc with h1 | h2
  · obtain ⟨r, hr, rfl⟩ := List.mem_map.mp h1
    rw [findRow_some_of_mem rs huniq r hr]
    simp
  · obtain ⟨r, hr, _⟩ := List.mem_map.mp h2
    obtain ⟨hrMem, hnone⟩ := List.mem_filter.mp hr
    rw [findRow_some_of_mem rs huniq r hrMem] at hnone
    simp at hnone

/-- Baseline change amount for `mostChangedGo`: `b.change` when a winner exists, else `0`. -/
def bestChange : Option Change → Int
  | some b => b.change
  | none => 0

/-- Finds the rated row that grew most (`fell = false`) or fell most (`fell = true`).
Mirrors `lookback.MostChanged` in `rows.go`. -/
def mostChangedGo (fell : Bool) (best : Option Change) : List Change → Option Change
  | [] => best
  | c :: rest =>
    let than := bestChange best
    let better := c.row.noRate == "" &&
      ((fell && decide (c.change < than)) || (!fell && decide (than < c.change)))
    mostChangedGo fell (if better then some c else best) rest

def mostChanged (cs : List Change) (fell : Bool) : Option Change :=
  mostChangedGo fell none cs

private theorem mostChangedGo_grow (best : Option Change) (cs : List Change)
    (hbest : ∀ b, best = some b → b.row.noRate = "" ∧ 0 < b.change) :
    match mostChangedGo false best cs with
    | none => best = none ∧ ∀ c ∈ cs, c.row.noRate = "" → c.change ≤ 0
    | some b =>
      b.row.noRate = "" ∧ 0 < b.change ∧
      (∀ b0, best = some b0 → b0.change ≤ b.change) ∧
      ∀ c ∈ cs, c.row.noRate = "" → c.change ≤ b.change := by
  induction cs generalizing best with
  | nil =>
    cases best with
    | none => simp [mostChangedGo]
    | some b =>
      obtain ⟨hnr, hpos⟩ := hbest b rfl
      simp [mostChangedGo, hnr, hpos]
  | cons c rest ih =>
    unfold mostChangedGo
    dsimp only
    by_cases hbetter : (c.row.noRate == "" && decide (bestChange best < c.change)) = true
    · have hcond : (c.row.noRate == "" &&
          ((false && decide (c.change < bestChange best)) ||
           (!false && decide (bestChange best < c.change)))) = true := by
        simpa using hbetter
      rw [ite_eq_left hcond]
      have hnrC : c.row.noRate = "" := beq_iff_eq.mp (Bool.and_eq_true _ _ |>.mp hbetter).1
      have hltC : bestChange best < c.change := of_decide_eq_true (Bool.and_eq_true _ _ |>.mp hbetter).2
      have hposC : 0 < c.change := by
        cases best with
        | none => simp [bestChange] at hltC; omega
        | some b0 => simp [bestChange] at hltC; have := (hbest b0 rfl).2; omega
      have hih := ih (some c) (by intro b hb; cases hb; exact ⟨hnrC, hposC⟩)
      cases hres : mostChangedGo false (some c) rest with
      | none => rw [hres] at hih; cases hih.1
      | some b =>
        rw [hres] at hih
        obtain ⟨hbNr, hbPos, hbGeC, hbRest⟩ := hih
        have hcLeB : c.change ≤ b.change := hbGeC c rfl
        refine ⟨hbNr, hbPos, ?_, ?_⟩
        · intro b0 hb0; subst hb0; simp [bestChange] at hltC; omega
        · intro x hx hnrX
          rcases List.mem_cons.mp hx with rfl | hx'
          · exact hcLeB
          · exact hbRest x hx' hnrX
    · have hcond : ¬((c.row.noRate == "" &&
          ((false && decide (c.change < bestChange best)) ||
           (!false && decide (bestChange best < c.change)))) = true) := by
        intro hc; apply hbetter; simpa using hc
      rw [ite_eq_right hcond]
      have hih := ih best hbest
      have hnotBetter : c.row.noRate = "" → c.change ≤ bestChange best := by
        intro hnrC
        by_cases hgt : bestChange best < c.change
        · exfalso; apply hbetter; simp [hnrC, hgt]
        · omega
      cases hres : mostChangedGo false best rest with
      | none =>
        rw [hres] at hih
        obtain ⟨hbNone, hrest⟩ := hih
        refine ⟨hbNone, ?_⟩
        intro x hx hnrX
        rcases List.mem_cons.mp hx with rfl | hx'
        · subst hbNone; have := hnotBetter hnrX; simpa [bestChange] using this
        · exact hrest x hx' hnrX
      | some b =>
        rw [hres] at hih
        obtain ⟨hbNr, hbPos, hbGe0, hbRest⟩ := hih
        refine ⟨hbNr, hbPos, hbGe0, ?_⟩
        intro x hx hnrX
        rcases List.mem_cons.mp hx with rfl | hx'
        · have hcLe := hnotBetter hnrX
          cases best with
          | none => simp [bestChange] at hcLe; omega
          | some b0 => simp [bestChange] at hcLe; have := hbGe0 b0 rfl; omega
        · exact hbRest x hx' hnrX

private theorem mostChangedGo_fell (best : Option Change) (cs : List Change)
    (hbest : ∀ b, best = some b → b.row.noRate = "" ∧ b.change < 0) :
    match mostChangedGo true best cs with
    | none => best = none ∧ ∀ c ∈ cs, c.row.noRate = "" → 0 ≤ c.change
    | some b =>
      b.row.noRate = "" ∧ b.change < 0 ∧
      (∀ b0, best = some b0 → b.change ≤ b0.change) ∧
      ∀ c ∈ cs, c.row.noRate = "" → b.change ≤ c.change := by
  induction cs generalizing best with
  | nil =>
    cases best with
    | none => simp [mostChangedGo]
    | some b =>
      obtain ⟨hnr, hneg⟩ := hbest b rfl
      simp [mostChangedGo, hnr, hneg]
  | cons c rest ih =>
    unfold mostChangedGo
    dsimp only
    by_cases hbetter : (c.row.noRate == "" && decide (c.change < bestChange best)) = true
    · have hcond : (c.row.noRate == "" &&
          ((true && decide (c.change < bestChange best)) ||
           (!true && decide (bestChange best < c.change)))) = true := by
        simpa using hbetter
      rw [ite_eq_left hcond]
      have hnrC : c.row.noRate = "" := beq_iff_eq.mp (Bool.and_eq_true _ _ |>.mp hbetter).1
      have hltC : c.change < bestChange best := of_decide_eq_true (Bool.and_eq_true _ _ |>.mp hbetter).2
      have hnegC : c.change < 0 := by
        cases best with
        | none => simp [bestChange] at hltC; omega
        | some b0 => simp [bestChange] at hltC; have := (hbest b0 rfl).2; omega
      have hih := ih (some c) (by intro b hb; cases hb; exact ⟨hnrC, hnegC⟩)
      cases hres : mostChangedGo true (some c) rest with
      | none => rw [hres] at hih; cases hih.1
      | some b =>
        rw [hres] at hih
        obtain ⟨hbNr, hbNeg, hbLeC, hbRest⟩ := hih
        have hbLeC' : b.change ≤ c.change := hbLeC c rfl
        refine ⟨hbNr, hbNeg, ?_, ?_⟩
        · intro b0 hb0; subst hb0; simp [bestChange] at hltC; omega
        · intro x hx hnrX
          rcases List.mem_cons.mp hx with rfl | hx'
          · exact hbLeC'
          · exact hbRest x hx' hnrX
    · have hcond : ¬((c.row.noRate == "" &&
          ((true && decide (c.change < bestChange best)) ||
           (!true && decide (bestChange best < c.change)))) = true) := by
        intro hc; apply hbetter; simpa using hc
      rw [ite_eq_right hcond]
      have hih := ih best hbest
      have hnotBetter : c.row.noRate = "" → bestChange best ≤ c.change := by
        intro hnrC
        by_cases hlt : c.change < bestChange best
        · exfalso; apply hbetter; simp [hnrC, hlt]
        · omega
      cases hres : mostChangedGo true best rest with
      | none =>
        rw [hres] at hih
        obtain ⟨hbNone, hrest⟩ := hih
        refine ⟨hbNone, ?_⟩
        intro x hx hnrX
        rcases List.mem_cons.mp hx with rfl | hx'
        · subst hbNone; have := hnotBetter hnrX; simpa [bestChange] using this
        · exact hrest x hx' hnrX
      | some b =>
        rw [hres] at hih
        obtain ⟨hbNr, hbNeg, hbLe0, hbRest⟩ := hih
        refine ⟨hbNr, hbNeg, hbLe0, ?_⟩
        intro x hx hnrX
        rcases List.mem_cons.mp hx with rfl | hx'
        · have hcGe := hnotBetter hnrX
          cases best with
          | none => simp [bestChange] at hcGe; omega
          | some b0 => simp [bestChange] at hcGe; have := hbLe0 b0 rfl; omega
        · exact hbRest x hx' hnrX

/-- **MostChanged optimality**: for `fell = false`, returns the rated row with maximum strictly
positive growth (or `none` iff no rated row grew); for `fell = true`, returns the rated row with
minimum strictly negative drop (or `none` iff no rated row fell). -/
theorem mostChanged_optimal (cs : List Change) :
    (match mostChanged cs false with
      | none => ∀ c ∈ cs, c.row.noRate = "" → c.change ≤ 0
      | some b => b.row.noRate = "" ∧ 0 < b.change ∧ ∀ c ∈ cs, c.row.noRate = "" → c.change ≤ b.change) ∧
    (match mostChanged cs true with
      | none => ∀ c ∈ cs, c.row.noRate = "" → 0 ≤ c.change
      | some b => b.row.noRate = "" ∧ b.change < 0 ∧ ∀ c ∈ cs, c.row.noRate = "" → b.change ≤ c.change) := by
  have hg := mostChangedGo_grow none cs (by intro _ h; cases h)
  have hf := mostChangedGo_fell none cs (by intro _ h; cases h)
  unfold mostChanged
  constructor
  · cases h : mostChangedGo false none cs <;> rw [h] at hg
    · exact hg.2
    · exact ⟨hg.1, hg.2.1, hg.2.2.2⟩
  · cases h : mostChangedGo true none cs <;> rw [h] at hf
    · exact hf.2
    · exact ⟨hf.1, hf.2.1, hf.2.2.2⟩

end CashFlux.Lookback
