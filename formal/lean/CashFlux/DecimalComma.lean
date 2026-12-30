/-
SPDX-License-Identifier: MIT

A comma before the decimals: `money.PointDecimals` (`internal/money/comma.go`).

People type "12,50" and "1.234,56", in Spanish and on phones without a point. `PointDecimals` writes such a number with a
point, and `money.ReadTyped` (`ungroupTypedChars` in `ReadNumbers.lean`) reads it. Proved here:

* `pointDecimals_keeps_readable`: a number that was read before is not touched, so no amount changes;
* `pointDecimals_keeps_digits`: no digit is lost, added or moved;
* `pointDecimals_reads_comma`: digits, a comma and other than three digits are read as those decimals;
* `pointDecimals_refuses_unclear`: with more than two decimals possible, "1,234" is refused.

The Go code is compared with the model in `internal/money/comma_model_test.go`.
-/
import CashFlux.ReadNumbers

namespace CashFlux.DecimalComma

open CashFlux.ReadNumbers

/-- Mirror of `money.PointDecimals` for one number, which begins and ends with a digit. `none` is
`money.ErrSeparators`. -/
def pointDecimals (cs : List Char) (decimals : Nat) : Option (List Char) :=
  match splitFirst ',' cs with
  | (whole, frac, found) =>
    if !found || frac.contains '.' || frac.contains ',' then some cs
    else if whole.contains '.' then
      let groups := splitAll '.' whole
      if (groups.headD []).length > 3 || (groups.headD []).head? == some '0' || (groups.drop 1).any (fun g => g.length != 3)
      then some cs
      else some (whole.filter (· != '.') ++ '.' :: frac)
    else if frac.length == 3 && decide (whole.length ≤ 3) && whole.head? != some '0' then
      if decimals > 2 then none else some cs
    else some (whole ++ '.' :: frac)

/-- What `splitFirst` found is the text again. -/
private theorem splitFirst_spec (sep : Char) (cs : List Char) :
    ((splitFirst sep cs).2.2 = false ∧ (splitFirst sep cs).1 = cs ∧ ∀ c ∈ cs, c ≠ sep) ∨
    ((splitFirst sep cs).2.2 = true ∧ cs = (splitFirst sep cs).1 ++ sep :: (splitFirst sep cs).2.1 ∧
      ∀ c ∈ (splitFirst sep cs).1, c ≠ sep) := by
  induction cs with
  | nil => simp [splitFirst]
  | cons x xs ih =>
    by_cases hx : x = sep
    · subst hx; simp [splitFirst]
    · have hb : (x == sep) = false := beq_eq_false_iff_ne.mpr hx
      simp only [splitFirst, hb, Bool.false_eq_true, ↓reduceIte]
      rcases ih with ⟨h1, h2, h3⟩ | ⟨h1, h2, h3⟩
      · left
        refine ⟨h1, by rw [h2], ?_⟩
        intro c hc
        rcases List.mem_cons.mp hc with rfl | hc
        · exact hx
        · exact h3 c hc
      · right
        refine ⟨h1, by rw [List.cons_append, ← h2], ?_⟩
        intro c hc
        rcases List.mem_cons.mp hc with rfl | hc
        · exact hx
        · exact h3 c hc

private theorem splitAllGo_plain (sep : Char) (acc cs : List Char) (h : ∀ c ∈ cs, c ≠ sep) :
    splitAllGo sep acc cs = [acc.reverse ++ cs] := by
  induction cs generalizing acc with
  | nil => simp [splitAllGo]
  | cons c rest ih =>
    have hb : (c == sep) = false := beq_eq_false_iff_ne.mpr (h c (by simp))
    simp only [splitAllGo, hb, Bool.false_eq_true, ↓reduceIte]
    rw [ih (c :: acc) (fun d hd => h d (by simp [hd]))]
    simp

private theorem splitAllGo_at (sep : Char) (acc a b : List Char) (h : ∀ c ∈ a, c ≠ sep) :
    splitAllGo sep acc (a ++ sep :: b) = (acc.reverse ++ a) :: splitAllGo sep [] b := by
  induction a generalizing acc with
  | nil => simp [splitAllGo]
  | cons c rest ih =>
    have hb : (c == sep) = false := beq_eq_false_iff_ne.mpr (h c (by simp))
    simp only [List.cons_append, splitAllGo, hb, Bool.false_eq_true, ↓reduceIte]
    rw [ih (c :: acc) (fun d hd => h d (by simp [hd]))]
    simp

private theorem splitFirst_plain (sep : Char) (cs : List Char) (h : ∀ c ∈ cs, c ≠ sep) :
    splitFirst sep cs = (cs, [], false) := by
  induction cs with
  | nil => rfl
  | cons c rest ih =>
    have hb : (c == sep) = false := beq_eq_false_iff_ne.mpr (h c (by simp))
    simp only [splitFirst, hb, Bool.false_eq_true, ↓reduceIte]
    rw [ih (fun d hd => h d (by simp [hd]))]

private theorem splitFirst_at (sep : Char) (a b : List Char) (h : ∀ c ∈ a, c ≠ sep) :
    splitFirst sep (a ++ sep :: b) = (a, b, true) := by
  induction a with
  | nil => simp [splitFirst]
  | cons c rest ih =>
    have hb : (c == sep) = false := beq_eq_false_iff_ne.mpr (h c (by simp))
    simp only [List.cons_append, splitFirst, hb, Bool.false_eq_true, ↓reduceIte]
    rw [ih (fun d hd => h d (by simp [hd]))]

private theorem not_contains {c : Char} {cs : List Char} (h : cs.contains c = false) : ∀ d ∈ cs, d ≠ c := by
  intro d hd he
  subst he
  simp [hd] at h

/-- **A number that was read before is not touched**, so what the app writes itself keeps its amount. The
number begins with no sign, as in the Go code, where a sign stands before the number. -/
theorem pointDecimals_keeps_readable (cs plain : List Char) (hsign : ∀ c, cs.head? = some c → isSignChar c = false)
    (hread : ungroupTypedChars cs = some plain) : pointDecimals cs 2 = some cs := by
  rcases splitFirst_spec ',' cs with ⟨hf, _, _⟩ | ⟨hf, hcs, hw⟩
  · simp [pointDecimals, hf]
  · generalize hwd : (splitFirst ',' cs).1 = whole at hcs hw
    generalize hfd : (splitFirst ',' cs).2.1 = frac at hcs
    have hsplit : splitFirst ',' cs = (whole, frac, true) := by
      rw [← hwd, ← hfd, ← hf]
    simp only [pointDecimals, hsplit]
    by_cases hdot : frac.contains '.' = true
    · simp only [hdot, Bool.or_true, Bool.true_or, ↓reduceIte]
    by_cases hcomma : frac.contains ',' = true
    · simp only [hcomma, Bool.or_true, ↓reduceIte]
    have hdot' : frac.contains '.' = false := by simpa using hdot
    have hcomma' : frac.contains ',' = false := by simpa using hcomma
    simp only [hdot', hcomma', Bool.not_true, Bool.or_self, Bool.false_eq_true, ↓reduceIte]
    by_cases hpoint : whole.contains '.' = true
    · -- the comma stands behind a point, which `ungroupTypedChars` refuses
      exfalso
      rcases splitFirst_spec '.' whole with ⟨_, _, hno⟩ | ⟨_, hwh, ha⟩
      · exact hno '.' (List.contains_iff_mem.mp hpoint) rfl
      · generalize (splitFirst '.' whole).1 = a at hwh ha
        generalize (splitFirst '.' whole).2.1 = b at hwh
        have hs : splitFirst '.' cs = (a, b ++ ',' :: frac, true) := by
          rw [hcs, hwh, List.append_assoc, List.cons_append]
          exact splitFirst_at '.' a _ ha
        simp [ungroupTypedChars, hs] at hread
    · have hpoint' : whole.contains '.' = false := by simpa using hpoint
      have hall : ∀ c ∈ cs, c ≠ '.' := by
        intro c hc
        rw [hcs] at hc
        rcases List.mem_append.mp hc with hc | hc
        · exact not_contains hpoint' c hc
        · rcases List.mem_cons.mp hc with rfl | hc
          · decide
          · exact not_contains hdot' c hc
      have hgroups : splitAll ',' cs = [whole, frac] := by
        unfold splitAll
        rw [hcs, splitAllGo_at ',' [] whole frac hw, splitAllGo_plain ',' [] frac (not_contains hcomma')]
        simp
      have hfirst : dropWhileLeft isSignChar whole = whole := by
        cases whole with
        | nil => rfl
        | cons c rest =>
          have := hsign c (by rw [hcs]; rfl)
          simp [dropWhileLeft, this]
      simp +zetaHave [ungroupTypedChars, splitFirst_plain '.' cs hall, hgroups, hfirst] at hread
      obtain ⟨⟨⟨_, h3⟩, h0⟩, hlen⟩ := hread.1
      simp only [hpoint', Bool.false_eq_true, ↓reduceIte]
      simp [hlen, h0]
      omega

/-- The digits of a number are what is left without its points and commas. -/
def digitsOf (cs : List Char) : List Char := cs.filter (fun c => c != '.' && c != ',')

/-- **No digit is lost, added or moved.** -/
theorem pointDecimals_keeps_digits (cs out : List Char) (decimals : Nat) (h : pointDecimals cs decimals = some out) :
    digitsOf out = digitsOf cs := by
  rcases splitFirst_spec ',' cs with ⟨hf, _, _⟩ | ⟨hf, hcs, _⟩
  · simp [pointDecimals, hf] at h; rw [h]
  · generalize hwd : (splitFirst ',' cs).1 = whole at hcs
    generalize hfd : (splitFirst ',' cs).2.1 = frac at hcs
    have hsplit : splitFirst ',' cs = (whole, frac, true) := by rw [← hwd, ← hfd, ← hf]
    simp only [pointDecimals, hsplit] at h
    have pointed : digitsOf (whole.filter (· != '.') ++ '.' :: frac) = digitsOf cs := by
      rw [hcs]
      simp only [digitsOf, List.filter_append, List.filter_filter]
      congr 1
      apply List.filter_congr
      intro c _
      cases h1 : (c != '.') <;> simp
    have plain : digitsOf (whole ++ '.' :: frac) = digitsOf cs := by
      rw [hcs]; simp [digitsOf]
    split at h
    · injection h with h; rw [h]
    · split at h
      · split at h
        · injection h with h; rw [h]
        · injection h with h; rw [← h]; exact pointed
      · split at h
        · split at h
          · contradiction
          · injection h with h; rw [h]
        · injection h with h; rw [← h]; exact plain

/-- **A comma that cannot stand between thousands is the start of the decimals**: "12,50" is 12.50. -/
theorem pointDecimals_reads_comma (whole frac : List Char) (decimals : Nat)
    (hw : allDigits whole = true) (hf : allDigits frac = true) (hlen : frac.length ≠ 3) :
    pointDecimals (whole ++ ',' :: frac) decimals = some (whole ++ '.' :: frac) := by
  have digit : ∀ (cs : List Char), allDigits cs = true → ∀ (sep : Char), isAsciiDigit sep = false → ∀ c ∈ cs, c ≠ sep := by
    intro cs h sep hs c hc he
    subst he
    simp [allDigits] at h
    simp [h c hc] at hs
  have none (cs : List Char) (h : allDigits cs = true) (sep : Char) (hs : isAsciiDigit sep = false) : cs.contains sep = false := by
    cases hc : cs.contains sep with
    | false => rfl
    | true => exact absurd rfl (digit cs h sep hs sep (List.contains_iff_mem.mp hc))
  simp only [pointDecimals, splitFirst_at ',' whole frac (digit whole hw ',' (by decide)), none frac hf '.' (by decide),
    none frac hf ',' (by decide), none whole hw '.' (by decide)]
  simp [hlen]

/-- **"1,234" is a thousand or one and a bit** where a number can have more than two decimals, so it is refused. -/
theorem pointDecimals_refuses_unclear :
    pointDecimals "1,234".toList 8 = none ∧ pointDecimals "123,456".toList 3 = none ∧
      pointDecimals "0,125".toList 8 = some "0.125".toList ∧ pointDecimals "1234,567".toList 8 = some "1234.567".toList := by decide

theorem pointDecimals_examples :
    pointDecimals "12,50".toList 2 = some "12.50".toList ∧ pointDecimals "1.234,56".toList 2 = some "1234.56".toList ∧
      pointDecimals "1,234".toList 2 = some "1,234".toList ∧ pointDecimals "1.234".toList 2 = some "1.234".toList ∧
      pointDecimals "12.34,56".toList 2 = some "12.34,56".toList ∧ pointDecimals "1,234.50".toList 2 = some "1,234.50".toList := by decide

end CashFlux.DecimalComma
