/-
SPDX-License-Identifier: MIT

What investment accounts earned in a year, what the same money would be in an index, and the parts of the
mix, from the records on.

1. The window opens twelve months ago, or with the first record. What an account held when it was opened is
   money paid in, and what one account sends to another is neither paid in nor earned.
2. The index gets the same payments on the same days.
3. Holdings are added up by a word, whatever its case, and a wanted class without holdings is a part of zero.

Amounts are in the currency of an account, which is worth a whole number of units of the household's here.
`Rounding` and `Conversion` have the other rates.

Go: internal/kernel/investments/result.go (`opens`, `lastYear`, `lastCompared`, `compare`), history.go
(`history`, `add`, `take`, `flows`), mix.go (`gather`, `withWanted`); internal/holdings/index.go.
-/
import CashFlux.Investments

namespace CashFlux.InvestmentYear

open CashFlux.Investments (scaled index_still)

inductive Kind where
  | paid | income | spent | other
  deriving DecidableEq, Repr

/-- A transaction. Days count from today, so none of the past is above zero. -/
structure Entry where
  day : Int
  amount : Int
  kind : Kind
  deriving Repr, DecidableEq

structure Account where
  opening : Int
  rate : Nat
  entries : List Entry
  deriving Repr

/-! ### 1. What was earned -/

def sumOf (f : Entry → Int) (entries : List Entry) : Int := (entries.map f).sum

theorem sumOf_cons (f : Entry → Int) (e : Entry) (rest : List Entry) :
    sumOf f (e :: rest) = f e + sumOf f rest := by simp [sumOf]

/-- The first record of an account: 1 when there is none up to today. -/
def firstDay (entries : List Entry) : Int := (entries.map (·.day)).foldl min 1

/-- The day whose end opens the window: so many days ago, or the first record. -/
def opens (ago first : Int) : Int := max (-ago) first

/-- An account that began after the window opened was empty then, and what it held is paid in. -/
def joined (from_ : Int) (a : Account) : List Entry :=
  if from_ < firstDay a.entries ∧ firstDay a.entries ≤ 0 then ⟨firstDay a.entries, a.opening, .paid⟩ :: a.entries
  else ⟨from_, a.opening, .other⟩ :: a.entries

def worthAt (day : Int) (entries : List Entry) : Int :=
  sumOf (fun e => if e.day ≤ day then e.amount else 0) entries

/-- What was paid in less what was taken out, after the window opened and up to a day. -/
def paidTo (from_ day : Int) (entries : List Entry) : Int :=
  sumOf (fun e => if from_ < e.day ∧ e.day ≤ day ∧ e.kind = .paid then e.amount else 0) entries

def earned (from_ : Int) (entries : List Entry) : Int :=
  worthAt 0 entries - (worthAt from_ entries + paidTo from_ 0 entries)

/-- **What was earned is everything that happened in the window and that nobody paid**: income, costs and
changes of price. -/
theorem earned_is_what_nobody_paid (from_ : Int) (h : from_ ≤ 0) (entries : List Entry) :
    earned from_ entries
      = sumOf (fun e => if from_ < e.day ∧ e.day ≤ 0 ∧ e.kind ≠ .paid then e.amount else 0) entries := by
  unfold earned worthAt paidTo
  induction entries with
  | nil => simp [sumOf]
  | cons e rest ih =>
    simp only [sumOf_cons]
    rw [← ih]
    by_cases h1 : e.day ≤ from_
    · have h2 : e.day ≤ 0 := by omega
      have h3 : ¬ from_ < e.day := by omega
      simp only [h1, h2, h3, ite_true, false_and, ite_false]; omega
    · have h3 : from_ < e.day := by omega
      by_cases h2 : e.day ≤ 0 <;> by_cases h4 : e.kind = .paid <;>
        simp only [h1, h2, h3, h4, ite_true, ite_false, true_and, false_and, and_false, ne_eq, not_true_eq_false,
          not_false_eq_true] <;> omega

/-- **Paying money in earns nothing**, on whatever day, and neither does taking it out. -/
theorem paying_in_earns_nothing (from_ day amount : Int) (h : from_ ≤ 0) (entries : List Entry) :
    earned from_ (⟨day, amount, .paid⟩ :: entries) = earned from_ entries := by
  rw [earned_is_what_nobody_paid _ h, earned_is_what_nobody_paid _ h, sumOf_cons]
  simp

/-- **An account that was opened in the window does not make a gain of what it held.** -/
theorem opening_is_no_gain (from_ : Int) (h : from_ ≤ 0) (a : Account) :
    earned from_ (joined from_ a) = earned from_ a.entries := by
  unfold joined
  split
  · exact paying_in_earns_nothing _ _ _ h _
  · rw [earned_is_what_nobody_paid _ h, earned_is_what_nobody_paid _ h, sumOf_cons]
    simp

def earnedBy (from_ : Int) (accounts : List Account) : Int :=
  (accounts.map fun a => (a.rate : Int) * earned from_ (joined from_ a)).sum

/-- **Money that goes from one account to another of the same currency earns nothing.** -/
theorem moving_earns_nothing (from_ day amount : Int) (h : from_ ≤ 0) (a b : Account) (hr : a.rate = b.rate)
    (ha : from_ < day ∧ day ≤ 0) :
    earnedBy from_ [{ a with entries := ⟨day, -amount, .other⟩ :: a.entries },
        { b with entries := ⟨day, amount, .other⟩ :: b.entries }]
      = earnedBy from_ [a, b] := by
  simp only [earnedBy, List.map_cons, List.map_nil, List.sum_cons, List.sum_nil, opening_is_no_gain _ h]
  simp only [earned_is_what_nobody_paid _ h, sumOf_cons]
  rw [ite_eq_left ⟨ha.1, ha.2, by simp⟩, ite_eq_left ⟨ha.1, ha.2, by simp⟩, hr, Int.mul_add, Int.mul_add, Int.mul_neg]
  omega

/-- How many months the sentence names: the first count that goes back to where the window opens. `ends` are
the days so many months ago, the nearest first. -/
def monthsOf (from_ : Int) : List Int → Nat
  | [] => 1
  | e :: rest => if e > from_ then 1 + monthsOf from_ rest else 1

/-! ### 2. The same money in an index -/

structure Point where
  day : Int
  value : Nat
  deriving Repr, DecidableEq

/-- The value of a day is the last one known then, up to a week after the last of all. -/
def valueAt (points : List Point) (day : Int) : Option Nat :=
  match points.getLast?, points.head? with
  | some last, some first =>
    if day < first.day ∨ last.day + 7 < day then none
    else match (points.filter fun p => p.day ≤ day).getLast? with
      | some p => if p.value = 0 then none else some p.value
      | none => none
  | _, _ => none

/-- Up to which day a window can be compared. -/
def lastCompared (points : List Point) (from_ : Int) : Option Int :=
  match points.getLast?, points.head? with
  | some last, some first =>
    if from_ < first.day then none
    else
      let until_ := if (valueAt points 0).isSome then 0 else last.day
      if (valueAt points until_).isSome ∧ from_ < until_ then some until_ else none
  | _, _ => none

/-- The days on which something was paid, each once, with what came to in all accounts. -/
def flowOn (from_ : Int) (accounts : List Account) (day : Int) : Int :=
  (accounts.map fun a =>
    (a.rate : Int) * sumOf (fun e => if e.day = day ∧ from_ < e.day ∧ e.kind = .paid then e.amount else 0) (joined from_ a)).sum

def startOf (from_ : Int) (accounts : List Account) : Int :=
  (accounts.map fun a => (a.rate : Int) * worthAt from_ (joined from_ a)).sum

def worthOf (day from_ : Int) (accounts : List Account) : Int :=
  (accounts.map fun a => (a.rate : Int) * worthAt day (joined from_ a)).sum

/-- What the money would be in the index, and how much more that is than what there is. -/
def compare (points : List Point) (from_ until_ : Int) (accounts : List Account) : Option (Int × Int) := do
  let start ← valueAt points from_
  let now ← valueAt points until_
  let days := (List.range (until_ - from_).toNat).map fun (i : Nat) => from_ + 1 + (i : Int)
  let paid ← (days.filter fun d => flowOn from_ accounts d ≠ 0).mapM fun d =>
    (valueAt points d).map fun v => (flowOn from_ accounts d, v)
  let same := scaled ((startOf from_ accounts, start) :: paid) now
  return (same, same - worthOf until_ from_ accounts)

/-- **In an index that stands still the money is what was paid in**, so the gap is what the household lost, or
has earned less. -/
theorem still_index_gives_what_was_paid (start : Int) (v : Nat) (hv : 0 < v) (paid : List (Int × Nat))
    (h : ∀ p ∈ paid, p.2 = v) : scaled ((start, v) :: paid) v = start + (paid.map Prod.fst).sum := by
  rw [index_still _ v hv]
  · simp
  · intro p hp
    cases hp with
    | head => rfl
    | tail _ hp => exact h p hp

/-! ### 3. The parts of the mix -/

/-- A holding with its word. `word` is what is left without case and blanks around it, 0 for no word, and
`written` the way it is written. -/
structure Holding where
  word : Nat
  written : Nat
  worth : Nat
  deriving Repr, DecidableEq

structure Part where
  word : Nat
  written : Nat
  worth : Nat
  deriving Repr, DecidableEq

def put (h : Holding) : List Part → List Part
  | [] => [⟨h.word, h.written, h.worth⟩]
  | p :: rest => if p.word = h.word then { p with worth := p.worth + h.worth } :: rest else p :: put h rest

def gather (largestFirst : List Holding) : List Part := largestFirst.foldl (fun parts h => put h parts) []

def worthOfParts (parts : List Part) : Nat := (parts.map (·.worth)).sum

theorem put_worth (h : Holding) (parts : List Part) : worthOfParts (put h parts) = worthOfParts parts + h.worth := by
  induction parts with
  | nil => simp [put, worthOfParts]
  | cons p rest ih =>
    unfold put
    split
    · simp [worthOfParts]; omega
    · simp only [worthOfParts, List.map_cons, List.sum_cons] at ih ⊢; omega

/-- **No holding is lost or counted in two parts**: together they are worth what the holdings are. -/
theorem gather_keeps_the_worth (list : List Holding) : worthOfParts (gather list) = (list.map (·.worth)).sum := by
  unfold gather
  suffices h : ∀ parts, worthOfParts (list.foldl (fun parts h => put h parts) parts)
      = worthOfParts parts + (list.map (·.worth)).sum by simpa [worthOfParts] using h []
  induction list with
  | nil => intro parts; simp
  | cons x rest ih => intro parts; simp only [List.foldl_cons, ih, put_worth, List.map_cons, List.sum_cons]; omega

theorem put_words (h : Holding) (parts : List Part) :
    ∀ w, w ∈ (put h parts).map (·.word) ↔ w = h.word ∨ w ∈ parts.map (·.word) := by
  intro w
  induction parts with
  | nil => simp [put]
  | cons p rest ih =>
    unfold put
    split
    · rename_i heq; simp only [List.map_cons, List.mem_cons]; rw [heq]; constructor
      · intro x; exact Or.inr x
      · rintro (x | x)
        · exact Or.inl x
        · exact x
    · simp only [List.map_cons, List.mem_cons, ih]
      constructor
      · rintro (x | x | x)
        · exact Or.inr (Or.inl x)
        · exact Or.inl x
        · exact Or.inr (Or.inr x)
      · rintro (x | x | x)
        · exact Or.inr (Or.inl x)
        · exact Or.inl x
        · exact Or.inr (Or.inr x)

theorem put_once (h : Holding) (parts : List Part) (hn : (parts.map (·.word)).Nodup) :
    ((put h parts).map (·.word)).Nodup := by
  induction parts with
  | nil => simp [put]
  | cons p rest ih =>
    simp only [List.map_cons, List.nodup_cons] at hn
    unfold put
    split
    · simpa using hn
    · rename_i hne
      simp only [List.map_cons, List.nodup_cons]
      refine ⟨?_, ih hn.2⟩
      rw [put_words]
      rintro (x | x)
      · exact hne x
      · exact hn.1 x

/-- **Words that differ only in case are one part.** -/
theorem gather_names_each_word_once (list : List Holding) : ((gather list).map (·.word)).Nodup := by
  unfold gather
  suffices h : ∀ parts : List Part, (parts.map (·.word)).Nodup →
      ((list.foldl (fun parts h => put h parts) parts).map (·.word)).Nodup from h [] (by simp)
  induction list with
  | nil => intro parts h; exact h
  | cons x rest ih => intro parts h; exact ih _ (put_once x parts h)

/-- A wanted class without holdings is added with nothing in it. -/
def withWanted (parts : List Part) (wanted : List Nat) : List Part :=
  parts ++ (wanted.filter fun w => !(parts.any fun p => p.word == w)).map fun w => ⟨w, 0, 0⟩

/-- **Every wanted class is there, and wanting changes the worth of nothing.** -/
theorem wanted_are_there (parts : List Part) (wanted : List Nat) :
    (∀ w ∈ wanted, ∃ p ∈ withWanted parts wanted, p.word = w)
      ∧ worthOfParts (withWanted parts wanted) = worthOfParts parts := by
  constructor
  · intro w hw
    by_cases h : parts.any (fun p => p.word == w) = true
    · obtain ⟨p, hp, he⟩ := List.any_eq_true.mp h
      exact ⟨p, by simp [withWanted, hp], by simpa using he⟩
    · refine ⟨⟨w, 0, 0⟩, ?_, rfl⟩
      simp only [withWanted, List.mem_append, List.mem_map, List.mem_filter]
      exact Or.inr ⟨w, ⟨hw, by simpa using h⟩, rfl⟩
  · unfold withWanted worthOfParts
    rw [List.map_append, List.sum_append]
    suffices h : ∀ l : List Nat, ((l.map fun w => (⟨w, 0, 0⟩ : Part)).map (·.worth)).sum = 0 by rw [h]; rfl
    intro l
    induction l with
    | nil => rfl
    | cons x rest ih => simpa using ih

end CashFlux.InvestmentYear
