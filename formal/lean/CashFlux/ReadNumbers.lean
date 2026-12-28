/-
SPDX-License-Identifier: MIT

Reading and writing amounts across CashFlux:
- `money`: FormatMinorChecked, Group, FormatAccountingChecked, ParseMinor (internal/money/format.go)
- `amountmath`: Read, Unsigned, Plain, decimalMark, ungroup (internal/amountmath/written.go)
- `ofx`: ParseAmount (internal/ofx/ofx.go)
- `statement`: reader.effect, reader.outAndIn, reader.fee, reader.value (internal/statement/direction.go, lines.go)
- `webui/design`: readDecimal, readTerm, readAmount, writeAmount (internal/webui/design/numbers.go)
- `quantity`: Parse, Nearest, Decimal.String, Decimal.Minor (internal/quantity/quantity.go)
- `currency`: ParseQuote (internal/currency/quote.go)

Proves:
1. Reading what was written gives back the exact same amount in every precision 0..18 (including 0,
   2 and 3 decimals) up to MinInt64 and MaxInt64, across plain, grouped, page U+2212 + U+2060
   minus formatting, and quantity formatting.
2. Unambiguous decoding: no two amounts share a written representation, too-fine decimals and
   out-of-range numbers are refused (never rounded or truncated), and misplaced or conflicting
   separators are refused.
3. Money out and money in never swap across '-', U+2212 (+ U+2060), trailing '-', '(...)', DR, CR,
   and statement direction/two-column/turned rules; conflicting signs are refused.
4. Rounding in `quantity.Nearest` and `quantity.Decimal.Minor` equals exact half-away-from-zero
   rounding (`CashFlux.round`): never moves by more than half a unit, exact inputs never drift,
   and negation is symmetric.
-/
import CashFlux.Rounding

namespace CashFlux.ReadNumbers

/-! ### Constants and exact int64 bounds -/

def maxDecimals : Nat := 18
def maxAmountBytes : Nat := 128
def qtyPlaces : Nat := 8
def qtyOne : Nat := 100000000
def quoteDigits : Nat := 12

def minInt64 : Int := -(2 ^ 63)
def maxInt64 : Int := 2 ^ 63 - 1

def fits64 (n : Int) : Bool := decide (minInt64 ≤ n ∧ n ≤ maxInt64)

/-! ### Character classification and list helpers -/

def isAsciiDigit (c : Char) : Bool :=
  c == '0' || c == '1' || c == '2' || c == '3' || c == '4' ||
  c == '5' || c == '6' || c == '7' || c == '8' || c == '9'

def digitVal (c : Char) : Nat :=
  match c with
  | '0' => 0 | '1' => 1 | '2' => 2 | '3' => 3 | '4' => 4
  | '5' => 5 | '6' => 6 | '7' => 7 | '8' => 8 | '9' => 9
  | _ => 0

def digitChar (d : Nat) : Char :=
  match d with
  | 0 => '0' | 1 => '1' | 2 => '2' | 3 => '3' | 4 => '4'
  | 5 => '5' | 6 => '6' | 7 => '7' | 8 => '8' | _ => '9'

def allDigits (cs : List Char) : Bool := cs.all isAsciiDigit

/-- Unicode whitespace matching Go's `unicode.IsSpace` for BMP characters used in inputs. -/
def isSpaceChar (c : Char) : Bool :=
  c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\x0b' || c == '\x0c' ||
  c == '\u0085' || c == '\u00a0' || c == '\u1680' ||
  ('\u2000'.toNat ≤ c.toNat && c.toNat ≤ '\u200a'.toNat) ||
  c == '\u2028' || c == '\u2029' || c == '\u202f' || c == '\u205f' || c == '\u3000'

def isSymbolChar (c : Char) : Bool := c == '$' || c == '£' || c == '€' || c == '¥'

def isBlankChar (c : Char) : Bool :=
  c == ' ' || c == '\u00a0' || c == '\u2009' || c == '\u202f' || c == '\'' || c == '\u2019'

def isSignChar (c : Char) : Bool := c == '+' || c == '-'

def dropWhileLeft (p : Char → Bool) : List Char → List Char
  | [] => []
  | c :: cs => if p c then dropWhileLeft p cs else c :: cs

def dropWhileRight (p : Char → Bool) (cs : List Char) : List Char :=
  (dropWhileLeft p cs.reverse).reverse

def trimChars (p : Char → Bool) (cs : List Char) : List Char :=
  dropWhileRight p (dropWhileLeft p cs)

def trimSpaceChars (cs : List Char) : List Char := trimChars isSpaceChar cs

def utf8Len : List Char → Nat
  | [] => 0
  | c :: cs => c.utf8Size + utf8Len cs

def splitFirst (sep : Char) : List Char → List Char × List Char × Bool
  | [] => ([], [], false)
  | c :: cs =>
    if c == sep then ([], cs, true)
    else
      let (l, r, found) := splitFirst sep cs
      (c :: l, r, found)

def splitAllGo (sep : Char) : List Char → List Char → List (List Char)
  | acc, [] => [acc.reverse]
  | acc, c :: cs =>
    if c == sep then acc.reverse :: splitAllGo sep [] cs
    else splitAllGo sep (c :: acc) cs

def splitAll (sep : Char) (cs : List Char) : List (List Char) :=
  splitAllGo sep [] cs

def lastIndexOfGo (target : Char) (idx : Nat) (best : Option Nat) : List Char → Option Nat
  | [] => best
  | c :: cs => lastIndexOfGo target (idx + 1) (if c == target then some idx else best) cs

def lastIndexOf (target : Char) (cs : List Char) : Option Nat :=
  lastIndexOfGo target 0 none cs

def countChar (target : Char) : List Char → Nat
  | [] => 0
  | c :: cs => (if c == target then 1 else 0) + countChar target cs

def asciiUpper (c : Char) : Char :=
  if 'a' ≤ c && c ≤ 'z' then Char.ofNat (c.toNat - 32) else c

def asciiLower (c : Char) : Char :=
  if 'A' ≤ c && c ≤ 'Z' then Char.ofNat (c.toNat + 32) else c

def stripSuffixCaseInsensitive (cs suf : List Char) : Option (List Char) :=
  if cs.length < suf.length then none
  else
    let k := cs.length - suf.length
    if (cs.drop k).map asciiUpper == suf.map asciiUpper then some (cs.take k)
    else none

def stripPrefixChars (cs pref : List Char) : Option (List Char) :=
  if cs.length < pref.length then none
  else if cs.take pref.length == pref then some (cs.drop pref.length)
  else none

def replaceMinusChars : List Char → List Char
  | [] => []
  | c :: cs =>
    if c == '\u2060' then replaceMinusChars cs
    else if c == '\u2212' then '-' :: replaceMinusChars cs
    else c :: replaceMinusChars cs

def replaceSublist (pat rep : List Char) : List Char → List Char
  | [] => []
  | c :: cs =>
    match pat with
    | [] => c :: cs
    | p :: ps =>
      if c == p && cs.take ps.length == ps then
        rep ++ replaceSublist pat rep (cs.drop ps.length)
      else c :: replaceSublist pat rep cs
termination_by cs => cs.length

/-! ### Base-10 digit conversion -/

def natToDigitsPos (n : Nat) : List Char :=
  if _ : n < 10 then [digitChar n]
  else natToDigitsPos (n / 10) ++ [digitChar (n % 10)]
termination_by n

def digitsToNat : List Char → Nat
  | [] => 0
  | c :: cs => digitVal c * 10 ^ cs.length + digitsToNat cs

/-! ### Fundamental digit and list lemmas -/

private theorem getLast?_append_right {α : Type} (a : List α) {b : List α} (hb : b ≠ []) :
    (a ++ b).getLast? = b.getLast? := by
  cases hrev : b.reverse with
  | nil => exact absurd (List.reverse_eq_nil_iff.mp hrev) hb
  | cons y ys =>
    rw [← List.head?_reverse, List.reverse_append, hrev]
    simp [← List.head?_reverse, hrev]

private theorem getLast?_drop_right {α : Type} (xs : List α) (k : Nat) (hk : k < xs.length) :
    (xs.drop k).getLast? = xs.getLast? := by
  have hne : xs.drop k ≠ [] := by
    intro h0
    have hl := congrArg List.length h0
    rw [List.length_drop, List.length_nil] at hl
    omega
  have h1 := getLast?_append_right (xs.take k) hne
  rw [List.take_append_drop] at h1
  exact h1.symm

private theorem isAsciiDigit_cases {c : Char} (h : isAsciiDigit c = true) :
    c = '0' ∨ c = '1' ∨ c = '2' ∨ c = '3' ∨ c = '4' ∨
    c = '5' ∨ c = '6' ∨ c = '7' ∨ c = '8' ∨ c = '9' := by
  unfold isAsciiDigit at h
  simp only [Bool.or_eq_true, beq_iff_eq] at h
  rcases h with ((((((((h | h) | h) | h) | h) | h) | h) | h) | h) | h <;> simp [h]

private theorem digitChar_isAsciiDigit {d : Nat} (hd : d < 10) :
    isAsciiDigit (digitChar d) = true := by
  have : d = 0 ∨ d = 1 ∨ d = 2 ∨ d = 3 ∨ d = 4 ∨ d = 5 ∨ d = 6 ∨ d = 7 ∨ d = 8 ∨ d = 9 := by omega
  rcases this with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide

private theorem digitVal_digitChar {d : Nat} (hd : d < 10) : digitVal (digitChar d) = d := by
  have : d = 0 ∨ d = 1 ∨ d = 2 ∨ d = 3 ∨ d = 4 ∨ d = 5 ∨ d = 6 ∨ d = 7 ∨ d = 8 ∨ d = 9 := by omega
  rcases this with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide

private theorem digitVal_lt_10 {c : Char} (hc : isAsciiDigit c = true) : digitVal c < 10 := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide

private theorem digitChar_not_space {c : Char} (hc : isAsciiDigit c = true) :
    isSpaceChar c = false := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide

private theorem digitChar_not_dot {c : Char} (hc : isAsciiDigit c = true) : c ≠ '.' := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide

private theorem digitChar_not_comma {c : Char} (hc : isAsciiDigit c = true) : c ≠ ',' := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide

private theorem digitChar_not_sign {c : Char} (hc : isAsciiDigit c = true) :
    isSignChar c = false := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide

private theorem digitChar_not_symbol {c : Char} (hc : isAsciiDigit c = true) :
    isSymbolChar c = false := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide

private theorem digitChar_not_paren {c : Char} (hc : isAsciiDigit c = true) :
    c ≠ '(' ∧ c ≠ ')' := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide

private theorem digitChar_not_unicodeMinus {c : Char} (hc : isAsciiDigit c = true) :
    c ≠ '\u2060' ∧ c ≠ '\u2212' := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide

private theorem digitChar_utf8Size {c : Char} (hc : isAsciiDigit c = true) : c.utf8Size = 1 := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide

private theorem digitChar_ne_minus {c : Char} (hc : isAsciiDigit c = true) : c ≠ '-' := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide

private theorem digitChar_ne_plus {c : Char} (hc : isAsciiDigit c = true) : c ≠ '+' := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide

private theorem match_sign_digit {c : Char} {rest : List Char} (hc : isAsciiDigit c = true) :
    (match c :: rest with
      | '-' :: r => (true, r)
      | '+' :: r => (false, r)
      | _ => (false, c :: rest)) = (false, c :: rest) := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> rfl

private theorem match_minus_digit {c : Char} {rest : List Char} (hc : isAsciiDigit c = true) :
    (match c :: rest with | '-' :: t => (true, t) | _ => (false, c :: rest)) = (false, c :: rest) := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> rfl

private theorem match_paren_digit {c : Char} {rest : List Char} (hc : isAsciiDigit c = true) :
    (match c :: rest with
      | '(' :: r => match r.reverse with
        | ')' :: innerRev =>
          if (trimSpaceChars innerRev.reverse).any isSignChar = true then none
          else some (true, trimSpaceChars innerRev.reverse)
        | _ => some (false, c :: rest)
      | _ => some (false, c :: rest)) = some (false, c :: rest) := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> rfl

private theorem match_paren_minus {rest : List Char} :
    (match '-' :: rest with
      | '(' :: r => match r.reverse with
        | ')' :: innerRev =>
          if (trimSpaceChars innerRev.reverse).any isSignChar = true then none
          else some (true, trimSpaceChars innerRev.reverse)
        | _ => some (false, '-' :: rest)
      | _ => some (false, '-' :: rest)) = some (false, '-' :: rest) := rfl

private theorem match_sign_triple_digit {c : Char} {rest : List Char} (hc : isAsciiDigit c = true)
    (fallback : Bool × Bool × List Char) :
    (match c :: rest with
      | '-' :: r => (true, false, r)
      | '+' :: r => (false, true, r)
      | _ => fallback) = fallback := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> rfl

private theorem match_rev_minus_digit {c : Char} {rest : List Char} (hc : isAsciiDigit c = true)
    (fallback : Bool × Bool × List Char) :
    (match c :: rest with
      | '-' :: r => (true, false, r.reverse)
      | _ => fallback) = fallback := by
  rcases isAsciiDigit_cases hc with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> rfl

private theorem digitsToNat_append (a b : List Char) :
    digitsToNat (a ++ b) = digitsToNat a * 10 ^ b.length + digitsToNat b := by
  induction a with
  | nil => simp [digitsToNat]
  | cons c cs ih =>
    simp only [List.cons_append, digitsToNat, List.length_append, ih]
    rw [Nat.pow_add, Nat.add_mul, Nat.mul_assoc]
    omega

private theorem digitsToNat_replicate_zero (k : Nat) :
    digitsToNat (List.replicate k '0') = 0 := by
  induction k with
  | zero => rfl
  | succ n ih =>
    rw [List.replicate_succ]
    simp only [digitsToNat, digitVal, Nat.zero_mul, Nat.zero_add]
    exact ih

private theorem digitsToNat_lt_pow (cs : List Char) (h : allDigits cs = true) :
    digitsToNat cs < 10 ^ cs.length := by
  induction cs with
  | nil => simp [digitsToNat]
  | cons c cs ih =>
    simp only [allDigits, List.all_cons, Bool.and_eq_true] at h
    have hd := digitVal_lt_10 h.1
    have hrest := ih h.2
    simp only [digitsToNat, List.length_cons, Nat.pow_succ]
    have hmul : (digitVal c + 1) * 10 ^ cs.length ≤ 10 * 10 ^ cs.length :=
      Nat.mul_le_mul_right _ (by omega)
    rw [Nat.add_mul, Nat.one_mul] at hmul
    omega

private theorem natToDigitsPos_allDigits (n : Nat) : allDigits (natToDigitsPos n) = true := by
  induction n using Nat.strongRecOn with
  | ind n ih =>
    unfold natToDigitsPos
    split
    · rename_i hlt; simp [allDigits, digitChar_isAsciiDigit hlt]
    · rename_i hge
      have hdiv : n / 10 < n := Nat.div_lt_self (by omega) (by omega)
      simp only [allDigits, List.all_append, List.all_cons, List.all_nil, Bool.and_true, Bool.and_eq_true]
      exact ⟨ih (n / 10) hdiv, digitChar_isAsciiDigit (Nat.mod_lt n (by omega))⟩

private theorem natToDigitsPos_nonempty (n : Nat) : 0 < (natToDigitsPos n).length := by
  unfold natToDigitsPos
  split <;> simp

private theorem digitsToNat_natToDigitsPos (n : Nat) : digitsToNat (natToDigitsPos n) = n := by
  induction n using Nat.strongRecOn with
  | ind n ih =>
    unfold natToDigitsPos
    split
    · rename_i hlt; simp [digitsToNat, digitVal_digitChar hlt]
    · rename_i hge
      have hdiv : n / 10 < n := Nat.div_lt_self (by omega) (by omega)
      rw [digitsToNat_append, ih (n / 10) hdiv]
      simp only [List.length_singleton, Nat.pow_one, digitsToNat, List.length_nil, Nat.pow_zero,
        Nat.mul_one, Nat.add_zero, digitVal_digitChar (Nat.mod_lt n (by omega))]
      omega

private theorem natToDigitsPos_head_ne_zero (n : Nat) (hn : 0 < n) :
    (natToDigitsPos n).head? ≠ some '0' := by
  induction n using Nat.strongRecOn with
  | ind n ih =>
    unfold natToDigitsPos
    split
    · rename_i hlt
      simp only [List.head?_cons]
      have : n = 1 ∨ n = 2 ∨ n = 3 ∨ n = 4 ∨ n = 5 ∨ n = 6 ∨ n = 7 ∨ n = 8 ∨ n = 9 := by omega
      rcases this with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;> decide
    · rename_i hge
      have hdiv_pos : 0 < n / 10 := by omega
      have hdiv_lt : n / 10 < n := Nat.div_lt_self hn (by omega)
      have hne := natToDigitsPos_nonempty (n / 10)
      cases hq : natToDigitsPos (n / 10) with
      | nil => simp [hq] at hne
      | cons c cs =>
        have hih := ih (n / 10) hdiv_lt hdiv_pos
        rw [hq] at hih
        simpa using hih

private theorem natToDigitsPos_len_le (n k : Nat) (hk : 0 < k) (h : n < 10 ^ k) :
    (natToDigitsPos n).length ≤ k := by
  induction k generalizing n with
  | zero => omega
  | succ m ih =>
    unfold natToDigitsPos
    split
    · simp
    · rename_i hge
      have hm : 0 < m := by cases m with | zero => simp at h; omega | succ _ => omega
      have hdiv : n / 10 < 10 ^ m := by rw [Nat.pow_succ] at h; omega
      have hrec := ih (n / 10) hm hdiv
      simp only [List.length_append, List.length_singleton]
      omega

private theorem natToDigitsPos_len_64 (n : Nat) (h : n ≤ 2 ^ 63) :
    (natToDigitsPos n).length ≤ 19 :=
  natToDigitsPos_len_le n 19 (by omega) (by omega)

private theorem allDigits_append {a b : List Char} (ha : allDigits a = true) (hb : allDigits b = true) :
    allDigits (a ++ b) = true := by
  simp only [allDigits, List.all_append, Bool.and_eq_true]; exact ⟨ha, hb⟩

private theorem allDigits_take {cs : List Char} (h : allDigits cs = true) (k : Nat) :
    allDigits (cs.take k) = true := by
  induction cs generalizing k with
  | nil => simp [allDigits]
  | cons c cs ih =>
    cases k with
    | zero => simp [allDigits]
    | succ m =>
      simp only [allDigits, List.all_cons, Bool.and_eq_true] at h
      simp only [List.take_succ_cons, allDigits, List.all_cons, Bool.and_eq_true]
      exact ⟨h.1, ih h.2 m⟩

private theorem allDigits_drop {cs : List Char} (h : allDigits cs = true) (k : Nat) :
    allDigits (cs.drop k) = true := by
  induction cs generalizing k with
  | nil => simp [allDigits]
  | cons c cs ih =>
    cases k with
    | zero => exact h
    | succ m =>
      simp only [allDigits, List.all_cons, Bool.and_eq_true] at h
      exact ih h.2 m

private theorem allDigits_replicate_zero (k : Nat) : allDigits (List.replicate k '0') = true := by
  induction k with
  | zero => simp [allDigits]
  | succ n ih =>
    rw [List.replicate_succ]
    simp only [allDigits, List.all_cons, Bool.and_eq_true]
    exact ⟨by decide, ih⟩

private theorem allDigits_mem {cs : List Char} (h : allDigits cs = true) {c : Char} (hc : c ∈ cs) :
    isAsciiDigit c = true := List.all_eq_true.mp h c hc

private theorem allDigits_not_dot {cs : List Char} (h : allDigits cs = true) :
    ∀ c ∈ cs, c ≠ '.' := fun _ hc => digitChar_not_dot (allDigits_mem h hc)

private theorem allDigits_not_comma {cs : List Char} (h : allDigits cs = true) :
    ∀ c ∈ cs, c ≠ ',' := fun _ hc => digitChar_not_comma (allDigits_mem h hc)

private theorem splitFirst_no_sep (sep : Char) (cs : List Char) (h : ∀ c ∈ cs, c ≠ sep) :
    splitFirst sep cs = (cs, [], false) := by
  induction cs with
  | nil => rfl
  | cons c cs ih =>
    have hbeq : (c == sep) = false := beq_eq_false_iff_ne.mpr (h c (by simp))
    simp only [splitFirst, hbeq, Bool.false_eq_true, ↓reduceIte]
    rw [ih (fun x hx => h x (by simp [hx]))]

private theorem splitFirst_append_sep (sep : Char) (a b : List Char) (h : ∀ c ∈ a, c ≠ sep) :
    splitFirst sep (a ++ sep :: b) = (a, b, true) := by
  induction a with
  | nil => simp [splitFirst]
  | cons c cs ih =>
    have hbeq : (c == sep) = false := beq_eq_false_iff_ne.mpr (h c (by simp))
    simp only [List.cons_append, splitFirst, hbeq, Bool.false_eq_true, ↓reduceIte]
    rw [ih (fun x hx => h x (by simp [hx]))]

private theorem utf8Len_append (a b : List Char) :
    utf8Len (a ++ b) = utf8Len a + utf8Len b := by
  induction a with
  | nil => simp [utf8Len]
  | cons c cs ih => simp only [List.cons_append, utf8Len, ih]; omega

private theorem utf8Len_allDigits {cs : List Char} (h : allDigits cs = true) :
    utf8Len cs = cs.length := by
  induction cs with
  | nil => simp [utf8Len]
  | cons c cs ih =>
    simp only [allDigits, List.all_cons, Bool.and_eq_true] at h
    simp only [utf8Len, digitChar_utf8Size h.1, ih h.2, List.length_cons]
    omega

private theorem dropWhileLeft_id {p : Char → Bool} (cs : List Char)
    (hl : ∀ c, cs.head? = some c → p c = false) : dropWhileLeft p cs = cs := by
  cases cs with
  | nil => rfl
  | cons c rest => simp [dropWhileLeft, hl c rfl]

private theorem dropWhileRight_id {p : Char → Bool} (cs : List Char)
    (hr : ∀ c, cs.getLast? = some c → p c = false) : dropWhileRight p cs = cs := by
  unfold dropWhileRight
  cases hrev : cs.reverse with
  | nil => rw [List.reverse_eq_nil_iff.mp hrev]; rfl
  | cons c rest =>
    have hlast : cs.getLast? = some c := by rw [← List.head?_reverse, hrev]; rfl
    simp [dropWhileLeft, hr c hlast, ← hrev]

private theorem trimChars_id {p : Char → Bool} (cs : List Char)
    (hl : ∀ c, cs.head? = some c → p c = false)
    (hr : ∀ c, cs.getLast? = some c → p c = false) : trimChars p cs = cs := by
  unfold trimChars
  rw [dropWhileLeft_id cs hl, dropWhileRight_id cs hr]

private theorem getLast?_mem {cs : List Char} {c : Char} (h : cs.getLast? = some c) : c ∈ cs := by
  rw [← List.head?_reverse] at h
  cases hrev : cs.reverse with
  | nil => rw [hrev] at h; contradiction
  | cons x xs =>
    rw [hrev] at h
    simp only [List.head?_cons, Option.some.injEq] at h
    subst h
    exact List.mem_reverse.mp (by rw [hrev]; simp)

private theorem head?_mem {cs : List Char} {c : Char} (h : cs.head? = some c) : c ∈ cs := by
  cases cs with
  | nil => contradiction
  | cons x xs => simp only [List.head?_cons, Option.some.injEq] at h; subst h; simp

private theorem replaceMinus_id (cs : List Char)
    (h : ∀ c ∈ cs, c ≠ '\u2060' ∧ c ≠ '\u2212') : replaceMinusChars cs = cs := by
  induction cs with
  | nil => rfl
  | cons c rest ih =>
    have ⟨h1, h2⟩ := h c (by simp)
    simp only [replaceMinusChars, beq_eq_false_iff_ne.mpr h1, beq_eq_false_iff_ne.mpr h2,
      Bool.false_eq_true, ↓reduceIte]
    rw [ih (fun x hx => h x (by simp [hx]))]

/-! ### 1. `money`: FormatMinorChecked, Group, FormatAccountingChecked, ParseMinor -/

/-- Exact mirror of `money.FormatMinorChecked` (`internal/money/format.go:40`). -/
def formatMinorChars (amount : Int) (decimals : Nat) : Option (List Char) :=
  if decimals > maxDecimals then none
  else
    let digits := natToDigitsPos amount.natAbs
    let body :=
      if decimals > 0 then
        let padded :=
          if digits.length ≤ decimals then
            List.replicate (decimals + 1 - digits.length) '0' ++ digits
          else digits
        let point := padded.length - decimals
        padded.take point ++ '.' :: padded.drop point
      else digits
    some (if amount < 0 then '-' :: body else body)

def formatMinor (amount : Int) (decimals : Nat) : Option String :=
  (formatMinorChars amount decimals).map String.ofList

def groupChunks : List Char → List Char
  | [] => []
  | a :: b :: c :: rest =>
    match rest with
    | [] => [a, b, c]
    | _ => a :: b :: c :: ',' :: groupChunks rest
  | xs => xs

/-- Exact mirror of `money.groupDigits` (`internal/money/format.go:98`). -/
def groupDigitChars (cs : List Char) : List Char :=
  if cs.length ≤ 3 then cs
  else
    let pre := cs.length % 3
    if pre == 0 then groupChunks cs
    else cs.take pre ++ ',' :: groupChunks (cs.drop pre)

/-- Exact mirror of `money.Group` (`internal/money/format.go:81`). -/
def groupChars (cs : List Char) : List Char :=
  let (neg, rest) := match cs with | '-' :: t => (true, t) | _ => (false, cs)
  let (intPart, fracPart, hasDot) := splitFirst '.' rest
  let grouped := groupDigitChars intPart ++ if hasDot then '.' :: fracPart else []
  if neg then '-' :: grouped else grouped

def groupStr (s : String) : String := String.ofList (groupChars s.toList)

/-- Exact mirror of `money.FormatAccountingChecked` (`internal/money/format.go:132`). -/
def formatAccountingChars (amount : Int) (decimals : Nat) (symbol : List Char) : Option (List Char) := do
  let plain ← formatMinorChars amount decimals
  let unsigned := match plain with | '-' :: rest => rest | _ => plain
  let body := symbol ++ groupChars unsigned
  if amount < 0 then some ('(' :: body ++ [')']) else some body

def formatAccounting (amount : Int) (decimals : Nat) (symbol : String) : Option String :=
  (formatAccountingChars amount decimals symbol.toList).map String.ofList

/-- Exact mirror of `money.ParseMinor` (`internal/money/format.go:150`). -/
def parseMinorChars (cs : List Char) (decimals : Nat) : Option Int :=
  if decimals > maxDecimals then none
  else if utf8Len cs > maxAmountBytes then none
  else
    let s := trimSpaceChars cs
    match s with
    | [] => none
    | _ =>
      let (neg, body) :=
        match s with
        | '-' :: rest => (true, rest)
        | '+' :: rest => (false, rest)
        | _ => (false, s)
      let (intPart, fracPart, _) := splitFirst '.' body
      if (intPart.isEmpty && fracPart.isEmpty) || !allDigits intPart || !allDigits fracPart then none
      else if fracPart.length > decimals then none
      else
        let val :=
          digitsToNat intPart * 10 ^ decimals +
          digitsToNat fracPart * 10 ^ (decimals - fracPart.length)
        let limit : Nat := if neg then 2 ^ 63 else 2 ^ 63 - 1
        if val > limit then none
        else some (if neg then -(val : Int) else (val : Int))

def parseMinor (s : String) (decimals : Nat) : Option Int :=
  parseMinorChars s.toList decimals

/-- Structural description of `formatMinorChars`. -/
private theorem formatMinorChars_spec (amount : Int) (decimals : Nat)
    (hfit : fits64 amount = true) (hd : decimals ≤ maxDecimals) :
    ∃ (body intPart fracPart : List Char),
      formatMinorChars amount decimals = some (if amount < 0 then '-' :: body else body) ∧
      body = (if decimals > 0 then intPart ++ '.' :: fracPart else intPart) ∧
      splitFirst '.' body = (intPart, fracPart, decide (decimals > 0)) ∧
      allDigits intPart = true ∧
      allDigits fracPart = true ∧
      0 < intPart.length ∧
      intPart.length ≤ 19 ∧
      (intPart.length > 1 → intPart.head? ≠ some '0') ∧
      fracPart.length = decimals ∧
      digitsToNat intPart * 10 ^ decimals + digitsToNat fracPart = amount.natAbs ∧
      utf8Len (if amount < 0 then '-' :: body else body) ≤ maxAmountBytes ∧
      (∀ c ∈ body, isAsciiDigit c = true ∨ c = '.') ∧
      (∀ c, body.head? = some c → isAsciiDigit c = true) ∧
      (∀ c, body.getLast? = some c → isAsciiDigit c = true) := by
  have hfit' : minInt64 ≤ amount ∧ amount ≤ maxInt64 := by simpa [fits64] using hfit
  have hnat_le : amount.natAbs ≤ 2 ^ 63 := by simp only [minInt64, maxInt64] at hfit'; omega
  have hdig_all := natToDigitsPos_allDigits amount.natAbs
  have hdig_ne := natToDigitsPos_nonempty amount.natAbs
  have hdig_val := digitsToNat_natToDigitsPos amount.natAbs
  have hdig_len := natToDigitsPos_len_64 amount.natAbs hnat_le
  by_cases hdec : decimals > 0
  · let digits := natToDigitsPos amount.natAbs
    let padded :=
      if digits.length ≤ decimals then
        List.replicate (decimals + 1 - digits.length) '0' ++ digits
      else digits
    let point := padded.length - decimals
    let intPart := padded.take point
    let fracPart := padded.drop point
    let body := intPart ++ '.' :: fracPart
    have hfmt : formatMinorChars amount decimals = some (if amount < 0 then '-' :: body else body) := by
      unfold formatMinorChars
      rw [ite_eq_right (by omega)]
      dsimp +zetaHave only
      rw [ite_eq_left hdec]
    have hpad_all : allDigits padded = true := by
      dsimp only [padded]; split
      · exact allDigits_append (allDigits_replicate_zero _) hdig_all
      · exact hdig_all
    have hpad_len_gt : decimals < padded.length := by
      dsimp only [padded]; split
      · simp only [List.length_append, List.length_replicate]; omega
      · omega
    have hpad_len_le : padded.length ≤ 19 := by
      dsimp only [padded]; split
      · simp only [List.length_append, List.length_replicate]; unfold maxDecimals at hd; omega
      · omega
    have hpad_val : digitsToNat padded = amount.natAbs := by
      dsimp only [padded]; split
      · rw [digitsToNat_append, digitsToNat_replicate_zero, Nat.zero_mul, Nat.zero_add]; exact hdig_val
      · exact hdig_val
    have hint_all : allDigits intPart = true := allDigits_take hpad_all point
    have hfrac_all : allDigits fracPart = true := allDigits_drop hpad_all point
    have hint_len : intPart.length = point := by simp only [intPart, List.length_take]; omega
    have hfrac_len : fracPart.length = decimals := by simp only [fracPart, List.length_drop]; omega
    have hint_no_lead0 : intPart.length > 1 → intPart.head? ≠ some '0' := by
      intro hgt1
      have hgt : ¬ digits.length ≤ decimals := by
        intro hle
        have hpad_eq : padded = List.replicate (decimals + 1 - digits.length) '0' ++ digits := by
          dsimp only [padded]; rw [ite_eq_left hle]
        have hplen : padded.length = decimals + 1 := by
          rw [hpad_eq, List.length_append, List.length_replicate]; omega
        omega
      have hpad_eq : padded = digits := by dsimp only [padded]; rw [ite_eq_right hgt]
      have hpos : 0 < amount.natAbs := by
        by_cases ha0 : amount.natAbs = 0
        · have hlen1 : digits.length = 1 := by dsimp only [digits]; rw [ha0]; unfold natToDigitsPos; rfl
          omega
        · omega
      have hhead := natToDigitsPos_head_ne_zero amount.natAbs hpos
      have htake_head : intPart.head? = digits.head? := by
        dsimp only [intPart]; rw [hpad_eq]
        cases hdg : digits with
        | nil => dsimp only [digits] at hdg; rw [hdg] at hdig_ne; simp at hdig_ne
        | cons x xs =>
          cases hp : point with
          | zero => omega
          | succ k => simp [List.take_succ_cons]
      rw [htake_head]; exact hhead
    have hval : digitsToNat intPart * 10 ^ decimals + digitsToNat fracPart = amount.natAbs := by
      have h1 := digitsToNat_append intPart fracPart
      rw [List.take_append_drop, hfrac_len, hpad_val] at h1
      omega
    have hsplit : splitFirst '.' body = (intPart, fracPart, true) :=
      splitFirst_append_sep '.' intPart fracPart (allDigits_not_dot hint_all)
    have hbody_utf8 : utf8Len body = padded.length + 1 := by
      dsimp only [body]
      rw [utf8Len_append, utf8Len, utf8Len_allDigits hint_all, utf8Len_allDigits hfrac_all]
      have hdot : ('.').utf8Size = 1 := by decide
      rw [hdot, hint_len, hfrac_len]; omega
    have hfull_utf8 : utf8Len (if amount < 0 then '-' :: body else body) ≤ maxAmountBytes := by
      unfold maxAmountBytes; split
      · simp only [utf8Len]; rw [hbody_utf8]
        have hmin : ('-').utf8Size = 1 := by decide
        rw [hmin]; omega
      · rw [hbody_utf8]; omega
    have hbody_mem : ∀ c ∈ body, isAsciiDigit c = true ∨ c = '.' := by
      intro c hc; dsimp only [body] at hc
      simp only [List.mem_append, List.mem_cons] at hc
      rcases hc with h1 | rfl | h2
      · exact Or.inl (allDigits_mem hint_all h1)
      · exact Or.inr rfl
      · exact Or.inl (allDigits_mem hfrac_all h2)
    have hbody_head : ∀ c, body.head? = some c → isAsciiDigit c = true := by
      intro c hc
      cases hi : intPart with
      | nil => rw [hi] at hint_len; simp at hint_len; omega
      | cons x xs =>
        dsimp only [body] at hc; rw [hi] at hc hint_all
        simp only [List.cons_append, List.head?_cons, Option.some.injEq] at hc
        subst hc; exact allDigits_mem hint_all (by simp)
    have hbody_last : ∀ c, body.getLast? = some c → isAsciiDigit c = true := by
      intro c hc; dsimp only [body] at hc
      rw [getLast?_append_right _ (by simp)] at hc
      cases hf : fracPart with
      | nil => rw [hf] at hfrac_len; simp at hfrac_len; omega
      | cons y ys =>
        rw [hf] at hc hfrac_all
        simp only [List.getLast?_cons_cons] at hc
        exact allDigits_mem hfrac_all (getLast?_mem hc)
    refine ⟨body, intPart, fracPart, hfmt, by rw [ite_eq_left hdec], ?_, hint_all, hfrac_all,
      by omega, by omega, hint_no_lead0, hfrac_len, hval, hfull_utf8, hbody_mem, hbody_head, hbody_last⟩
    simpa [hdec] using hsplit
  · have hd0 : decimals = 0 := by omega
    subst hd0
    let digits := natToDigitsPos amount.natAbs
    have hfmt : formatMinorChars amount 0 = some (if amount < 0 then '-' :: digits else digits) := by
      simp +zetaHave only [formatMinorChars, show ¬ (0 : Nat) > maxDecimals by decide,
        Nat.not_lt_zero, ↓reduceIte]
      rfl
    have hno_lead0 : digits.length > 1 → digits.head? ≠ some '0' := by
      intro hgt1
      have hpos : 0 < amount.natAbs := by
        by_cases ha0 : amount.natAbs = 0
        · have hlen1 : digits.length = 1 := by dsimp only [digits]; rw [ha0]; unfold natToDigitsPos; rfl
          omega
        · omega
      exact natToDigitsPos_head_ne_zero amount.natAbs hpos
    have hsplit : splitFirst '.' digits = (digits, [], false) :=
      splitFirst_no_sep '.' digits (allDigits_not_dot hdig_all)
    have hfull_utf8 : utf8Len (if amount < 0 then '-' :: digits else digits) ≤ maxAmountBytes := by
      unfold maxAmountBytes
      have hu : utf8Len digits = digits.length := utf8Len_allDigits hdig_all
      have hl : digits.length ≤ 19 := hdig_len
      split
      · simp only [utf8Len]
        have hmin : ('-').utf8Size = 1 := by decide
        omega
      · omega
    refine ⟨digits, digits, [], hfmt, rfl, hsplit, hdig_all, by simp [allDigits], hdig_ne,
      hdig_len, hno_lead0, rfl, by simp [digitsToNat, digits, hdig_val], hfull_utf8,
      fun c hc => Or.inl (allDigits_mem hdig_all hc),
      fun c hc => allDigits_mem hdig_all (head?_mem hc),
      fun c hc => allDigits_mem hdig_all (getLast?_mem hc)⟩

/-- **Round-trip of `money.ParseMinor` and `money.FormatMinorChecked`.**
Reading what was written gives back the exact same amount in every currency precision `0..18`
(including 0, 2 and 3 decimals) and across the entire `int64` range including `MinInt64` and `MaxInt64`. -/
theorem parseMinorChars_formatMinorChars (amount : Int) (decimals : Nat)
    (hfit : fits64 amount = true) (hd : decimals ≤ maxDecimals) {cs : List Char}
    (hfmt : formatMinorChars amount decimals = some cs) :
    parseMinorChars cs decimals = some amount := by
  obtain ⟨body, intPart, fracPart, hfmt', _, hsplit, hint_all, hfrac_all, hint_pos, _, _,
    hfrac_len, hval, hutf8, _, hhead, hlast⟩ := formatMinorChars_spec amount decimals hfit hd
  rw [hfmt'] at hfmt; injection hfmt with hcs; subst hcs
  have hfit' : minInt64 ≤ amount ∧ amount ≤ maxInt64 := by simpa [fits64] using hfit
  have hbody_ne : body ≠ [] := by
    intro hnil; rw [hnil] at hsplit; simp only [splitFirst, Prod.mk.injEq] at hsplit
    rw [← hsplit.1] at hint_pos; simp at hint_pos
  have htrim : trimSpaceChars (if amount < 0 then '-' :: body else body) =
      (if amount < 0 then '-' :: body else body) := by
    apply trimChars_id
    · intro c hc; split at hc
      · simp only [List.head?_cons, Option.some.injEq] at hc; subst hc; decide
      · exact digitChar_not_space (hhead c hc)
    · intro c hc; split at hc
      · cases hb : body with
        | nil => exact absurd hb hbody_ne
        | cons x xs =>
          rw [hb] at hc hlast; simp only [List.getLast?_cons_cons] at hc
          exact digitChar_not_space (hlast c hc)
      · exact digitChar_not_space (hlast c hc)
  have hint_nonempty : intPart.isEmpty = false := by
    cases hi : intPart with | nil => rw [hi] at hint_pos; simp at hint_pos | cons _ _ => rfl
  have hnot_bad : ((intPart.isEmpty && fracPart.isEmpty) || !allDigits intPart || !allDigits fracPart) = false := by
    simp [hint_nonempty, hint_all, hfrac_all]
  by_cases hneg : amount < 0
  · rw [ite_eq_left hneg] at htrim hutf8 ⊢
    have hle : ¬ amount.natAbs > 2 ^ 63 := by
      have h1 : minInt64 = -9223372036854775808 := by decide
      have h2 : (2 ^ 63 : Nat) = 9223372036854775808 := by decide
      rw [h1] at hfit'; rw [h2]; omega
    simp +zetaHave only [parseMinorChars, show ¬ decimals > maxDecimals by omega,
      show ¬ utf8Len ('-' :: body) > maxAmountBytes by omega, ↓reduceIte, htrim, hsplit,
      hnot_bad, Bool.false_eq_true, hfrac_len, Nat.lt_irrefl, Nat.sub_self, Nat.pow_zero,
      Nat.mul_one, hval, hle]
    congr 1; omega
  · rw [ite_eq_right hneg] at htrim hutf8 ⊢
    cases hb : body with
    | nil => exact absurd hb hbody_ne
    | cons c cs' =>
      have hcd : isAsciiDigit c = true := hhead c (by rw [hb]; rfl)
      rw [hb] at htrim hutf8
      have hle : ¬ amount.natAbs > 2 ^ 63 - 1 := by
        have h1 : maxInt64 = 9223372036854775807 := by decide
        have h2 : (2 ^ 63 - 1 : Nat) = 9223372036854775807 := by decide
        rw [h1] at hfit'; rw [h2]; omega
      simp +zetaHave only [parseMinorChars, show ¬ decimals > maxDecimals by omega,
        show ¬ utf8Len (c :: cs') > maxAmountBytes by omega, ↓reduceIte, htrim]
      split
      · exfalso; rename_i r heq; injection heq with h1 _; subst h1; exact absurd hcd (by decide)
      · exfalso; rename_i r heq; injection heq with h1 _; subst h1; exact absurd hcd (by decide)
      · dsimp only
        rw [← hb]
        simp only [hsplit, hnot_bad, Bool.false_eq_true, ↓reduceIte, hfrac_len, Nat.lt_irrefl,
          Nat.sub_self, Nat.pow_zero, Nat.mul_one, hval, hle]
        congr 1; omega

/-- String-level round-trip theorem for `money.FormatMinorChecked` → `money.ParseMinor`. -/
theorem parseMinor_formatMinor (amount : Int) (decimals : Nat)
    (hfit : fits64 amount = true) (hd : decimals ≤ maxDecimals) {s : String}
    (hfmt : formatMinor amount decimals = some s) :
    parseMinor s decimals = some amount := by
  unfold formatMinor at hfmt
  cases hfc : formatMinorChars amount decimals with
  | none => rw [hfc] at hfmt; contradiction
  | some cs =>
    rw [hfc] at hfmt; simp only [Option.map_some, Option.some.injEq] at hfmt; subst hfmt
    unfold parseMinor; rw [String.toList_ofList]
    exact parseMinorChars_formatMinorChars amount decimals hfit hd hfc

/-- **No two distinct amounts share a written representation.** -/
theorem formatMinor_injective {a b : Int} {d : Nat} {s : String}
    (ha : fits64 a = true) (hb : fits64 b = true) (hd : d ≤ maxDecimals)
    (hfa : formatMinor a d = some s) (hfb : formatMinor b d = some s) :
    a = b := by
  have pa := parseMinor_formatMinor a d ha hd hfa
  have pb := parseMinor_formatMinor b d hb hd hfb
  rw [pa] at pb
  exact Option.some.inj pb

/-- **Every result of `parseMinorChars` fits in `int64`.** -/
theorem parseMinorChars_fits64 {cs : List Char} {d : Nat} {a : Int}
    (h : parseMinorChars cs d = some a) :
    fits64 a = true := by
  simp +zetaHave only [parseMinorChars] at h
  split at h; · contradiction
  split at h; · contradiction
  cases hs : trimSpaceChars cs with
  | nil => rw [hs] at h; contradiction
  | cons x xs =>
    rw [hs] at h
    generalize hnp : (match x :: xs with
      | '-' :: rest => (true, rest)
      | '+' :: rest => (false, rest)
      | _ => (false, x :: xs)) = pair at h
    rcases pair with ⟨neg, body⟩
    generalize hsp : splitFirst '.' body = wf at h
    rcases wf with ⟨ip, fp, _⟩
    dsimp only at h
    split at h; · contradiction
    split at h; · contradiction
    cases neg
    · simp only [Bool.false_eq_true, ↓reduceIte] at h
      by_cases hgt : digitsToNat ip * 10 ^ d + digitsToNat fp * 10 ^ (d - fp.length) > 2 ^ 63 - 1
      · rw [ite_eq_left hgt] at h; contradiction
      · rw [ite_eq_right hgt] at h
        injection h with ha; subst ha
        have h1 : minInt64 = -9223372036854775808 := by decide
        have h2 : maxInt64 = 9223372036854775807 := by decide
        have h3 : (2 ^ 63 - 1 : Nat) = 9223372036854775807 := by decide
        rw [h3] at hgt
        simp only [fits64, h1, h2, decide_eq_true_eq]
        omega
    · simp only [↓reduceIte] at h
      by_cases hgt : digitsToNat ip * 10 ^ d + digitsToNat fp * 10 ^ (d - fp.length) > 2 ^ 63
      · rw [ite_eq_left hgt] at h; contradiction
      · rw [ite_eq_right hgt] at h
        injection h with ha; subst ha
        have h1 : minInt64 = -9223372036854775808 := by decide
        have h2 : maxInt64 = 9223372036854775807 := by decide
        have h3 : (2 ^ 63 : Nat) = 9223372036854775808 := by decide
        rw [h3] at hgt
        simp only [fits64, h1, h2, decide_eq_true_eq]
        omega

/-- **Refusal of excess decimals (no silent rounding or truncation).**
A plain decimal with more fractional digits than `decimals` is always refused by `parseMinor`. -/
theorem parseMinorChars_refuses_too_fine (intPart fracPart : List Char) (d : Nat)
    (hint : allDigits intPart = true) (hfrac : allDigits fracPart = true)
    (hgt : fracPart.length > d) :
    parseMinorChars (intPart ++ '.' :: fracPart) d = none := by
  simp +zetaHave only [parseMinorChars]
  split; · rfl
  split; · rfl
  have htrim : trimSpaceChars (intPart ++ '.' :: fracPart) = intPart ++ '.' :: fracPart := by
    apply trimChars_id
    · intro c hc
      cases hi : intPart with
      | nil => rw [hi] at hc; simp only [List.nil_append, List.head?_cons, Option.some.injEq] at hc; subst hc; decide
      | cons x xs =>
        rw [hi] at hc hint; simp only [List.cons_append, List.head?_cons, Option.some.injEq] at hc
        subst hc; exact digitChar_not_space (allDigits_mem hint (by simp))
    · intro c hc
      rw [getLast?_append_right _ (by simp)] at hc
      cases hf : fracPart with
      | nil => rw [hf] at hgt; simp at hgt
      | cons y ys =>
        rw [hf] at hc hfrac; simp only [List.getLast?_cons_cons] at hc
        exact digitChar_not_space (allDigits_mem hfrac (getLast?_mem hc))
  rw [htrim]
  have hmatch_full : (match intPart ++ '.' :: fracPart with
      | '-' :: r => (true, r)
      | '+' :: r => (false, r)
      | _ => (false, intPart ++ '.' :: fracPart)) = (false, intPart ++ '.' :: fracPart) := by
    cases hi : intPart with
    | nil => rfl
    | cons x xs =>
      rw [hi] at hint
      simpa using match_sign_digit (rest := xs ++ '.' :: fracPart) (allDigits_mem hint (by simp))
  cases hfull : intPart ++ '.' :: fracPart with
  | nil => simp at hfull
  | cons c rest =>
    rw [← hfull]
    simp only [hmatch_full, splitFirst_append_sep '.' intPart fracPart (allDigits_not_dot hint),
      hgt, ↓reduceIte]
    simp

/-- **Sign preservation of `parseMinorChars`: a leading `'-'` never produces a positive amount.** -/
theorem parseMinorChars_sign_neg (body : List Char) (d : Nat)
    (_hhead : ∀ c, body.head? = some c → isSpaceChar c = false)
    (hlast : ∀ c, body.getLast? = some c → isSpaceChar c = false)
    {a : Int} (h : parseMinorChars ('-' :: body) d = some a) :
    a ≤ 0 := by
  have htrim : trimSpaceChars ('-' :: body) = '-' :: body := by
    apply trimChars_id
    · intro c hc; simp only [List.head?_cons, Option.some.injEq] at hc; subst hc; decide
    · intro c hc
      cases hb : body with
      | nil => rw [hb] at hc; simp only [List.getLast?_singleton, Option.some.injEq] at hc; subst hc; decide
      | cons x xs => rw [hb] at hc hlast; simp only [List.getLast?_cons_cons] at hc; exact hlast c hc
  simp +zetaHave only [parseMinorChars] at h
  split at h; · contradiction
  split at h; · contradiction
  rw [htrim] at h
  generalize hsp : splitFirst '.' body = wf at h
  rcases wf with ⟨ip, fp, _⟩
  simp only [↓reduceIte] at h
  split at h; · contradiction
  split at h; · contradiction
  split at h; · contradiction
  injection h with ha; omega

/-- **Sign preservation of `parseMinorChars`: an unsigned/positive input never produces a negative amount.** -/
theorem parseMinorChars_sign_nonneg (body : List Char) (d : Nat)
    (hhead : ∀ c, body.head? = some c → isSpaceChar c = false ∧ c ≠ '-')
    (hlast : ∀ c, body.getLast? = some c → isSpaceChar c = false)
    {a : Int} (h : parseMinorChars body d = some a) :
    0 ≤ a := by
  have htrim : trimSpaceChars body = body :=
    trimChars_id body (fun c hc => (hhead c hc).1) hlast
  simp +zetaHave only [parseMinorChars] at h
  split at h; · contradiction
  split at h; · contradiction
  rw [htrim] at h
  cases hb : body with
  | nil => rw [hb] at h; contradiction
  | cons c rest =>
    rw [hb] at h
    have hne := (hhead c (by rw [hb]; rfl)).2
    have hneg_false : (match c :: rest with
        | '-' :: r => (true, r)
        | '+' :: r => (false, r)
        | _ => (false, c :: rest)).1 = false := by split <;> simp_all
    generalize hm : (match c :: rest with
        | '-' :: r => (true, r)
        | '+' :: r => (false, r)
        | _ => (false, c :: rest)) = pair at h hneg_false
    rcases pair with ⟨neg, b⟩
    simp only at hneg_false; subst hneg_false
    generalize hsp : splitFirst '.' b = wf at h
    rcases wf with ⟨ip, fp, _⟩
    simp only [Bool.false_eq_true, ↓reduceIte] at h
    split at h; · contradiction
    split at h; · contradiction
    split at h; · contradiction
    injection h with ha; omega

/-! ### 2. `amountmath`: Read, Unsigned, Plain, decimalMark, ungroup -/

/-- Exact mirror of `amountmath.decimalMark` (`internal/amountmath/written.go:114`). -/
def decimalMarkChars (cs : List Char) (decimals : Nat) : Option Char :=
  match lastIndexOf '.' cs, lastIndexOf ',' cs with
  | some dot, some comma => if dot > comma then some '.' else some ','
  | none, none => none
  | dotOpt, commaOpt =>
    let (mark, atIdx) :=
      match commaOpt with
      | some c => (',', c)
      | none => ('.', dotOpt.getD 0)
    if countChar mark cs > 1 then none
    else
      let before := cs.take atIdx
      let afterLen := cs.length - atIdx - 1
      let thousands :=
        mark == ',' && afterLen == 3 &&
        !(before.any isBlankChar) &&
        !(decimals == 3 && before.all (· == '0'))
      if thousands then none else some mark

/-- Helper scanning `whole` for grouping separator consistency. -/
def scanGroupSep (group mark : Option Char) (used : Option Char) : List Char → Option (Option Char)
  | [] => some used
  | r :: rest =>
    if isAsciiDigit r then scanGroupSep group mark used rest
    else if some r == mark || !(r == '.' || r == ',' || isBlankChar r) then none
    else if (used.isSome && used != some r) || (group.isSome && group != some r && !isBlankChar r) then none
    else scanGroupSep group mark (some r) rest

/-- Exact mirror of `amountmath.ungroup` (`internal/amountmath/written.go:141`). -/
def ungroupChars (whole : List Char) (group mark : Option Char) : Option (List Char) :=
  if allDigits whole then some whole
  else
    match scanGroupSep group mark none whole with
    | none => none
    | some none => some whole
    | some (some used) =>
      let groups := splitAll used whole
      match groups with
      | [] => none
      | first :: rest =>
        match rest.reverse with
        | [] => none
        | last :: midRev =>
          let middle := midRev.reverse
          if first.isEmpty || first.length > 3 || first.head? == some '0' || last.length != 3 ||
              middle.any (fun g => g.length != 3 && g.length != 2) then
            none
          else
            some groups.flatten

/-- Exact mirror of `amountmath.Plain` (`internal/amountmath/written.go:87`). -/
def plainChars (s : List Char) (decimals : Nat) (sepDec sepGrp : Option Char) : Option (List Char) :=
  if decimals > maxDecimals then none
  else
    let mark := match sepDec with | some m => some m | none => decimalMarkChars s decimals
    let (whole, frac) :=
      match mark with
      | some m => let (w, f, _) := splitFirst m s; (w, f)
      | none => (s, [])
    if (whole.isEmpty && frac.isEmpty) || !allDigits frac then none
    else
      match ungroupChars whole sepGrp mark with
      | none => none
      | some whole' =>
        let frac' :=
          if frac.length > decimals && frac.length != 3 && (frac.drop decimals).all (· == '0') then
            frac.take decimals
          else frac
        if frac'.isEmpty then some whole'
        else some (whole' ++ '.' :: frac')

/-- Exact mirror of `amountmath.Unsigned` (`internal/amountmath/written.go:51`). -/
def unsignedChars (text : List Char) (decimals : Nat) (sepDec sepGrp : Option Char) :
    Option (List Char × Bool) :=
  if utf8Len text > maxAmountBytes then none
  else
    let s0 := trimSpaceChars (replaceMinusChars text)
    let (out0, in0, s1) :=
      match stripSuffixCaseInsensitive s0 ['D', 'R'] with
      | some rest => (true, false, trimSpaceChars rest)
      | none =>
        match stripSuffixCaseInsensitive s0 ['C', 'R'] with
        | some rest => (false, true, trimSpaceChars rest)
        | none => (false, false, s0)
    let parenStep : Option (Bool × List Char) :=
      match s1 with
      | '(' :: rest =>
        match rest.reverse with
        | ')' :: innerRev =>
          let inner := trimSpaceChars innerRev.reverse
          if inner.any isSignChar then none else some (true, inner)
        | _ => some (out0, s1)
      | _ => some (out0, s1)
    match parenStep with
    | none => none
    | some (out1, s2) =>
      let s3 := trimSpaceChars (dropWhileLeft isSymbolChar s2)
      let (out2, in2, s4) :=
        match s3 with
        | '-' :: rest => (true, in0, rest)
        | '+' :: rest => (out1, true, rest)
        | _ =>
          match s3.reverse with
          | '-' :: restRev => (true, in0, restRev.reverse)
          | _ => (out1, in0, s3)
      if (in2 && out2) || s4.any isSignChar then none
      else
        let s5 := trimSpaceChars (trimChars isSymbolChar (trimSpaceChars s4))
        match plainChars s5 decimals sepDec sepGrp with
        | none => none
        | some p => some (p, out2)

/-- Exact mirror of `amountmath.Read` (`internal/amountmath/written.go:41`). -/
def readWrittenChars (text : List Char) (decimals : Nat) (sepDec sepGrp : Option Char) : Option Int :=
  match unsignedChars text decimals sepDec sepGrp with
  | none => none
  | some (p, out) => parseMinorChars (if out then '-' :: p else p) decimals

def readWritten (text : String) (decimals : Nat) (sepDec sepGrp : Option Char) : Option Int :=
  readWrittenChars text.toList decimals sepDec sepGrp

/-! ### Grouping helpers and `amountmath` proofs -/

private theorem groupChunks_cons3 (a b c : Char) {rest : List Char} (hne : rest ≠ []) :
    groupChunks (a :: b :: c :: rest) = a :: b :: c :: ',' :: groupChunks rest := by
  cases rest with
  | nil => exact absurd rfl hne
  | cons _ _ => rfl

private theorem groupChunks_short {xs : List Char} (h : xs.length ≤ 3) : groupChunks xs = xs := by
  cases xs with
  | nil => rfl
  | cons a t1 =>
    cases t1 with
    | nil => rfl
    | cons b t2 =>
      cases t2 with
      | nil => rfl
      | cons c t3 =>
        cases t3 with
        | nil => rfl
        | cons _ _ => simp at h

private theorem groupChunks_nonempty {xs : List Char} (hne : xs ≠ []) : groupChunks xs ≠ [] := by
  cases xs with
  | nil => exact absurd rfl hne
  | cons a t1 =>
    cases t1 with
    | nil => simp [groupChunks]
    | cons b t2 =>
      cases t2 with
      | nil => simp [groupChunks]
      | cons c t3 =>
        cases t3 with
        | nil => simp [groupChunks]
        | cons _ _ => simp [groupChunks]

private theorem groupChunks_chars {xs : List Char} (h : allDigits xs = true) :
    ∀ c ∈ groupChunks xs, isAsciiDigit c = true ∨ c = ',' := by
  induction xs using groupChunks.induct with
  | case1 => intro c hc; simp [groupChunks] at hc
  | case2 a b c =>
    intro y hy; simp only [groupChunks, List.mem_cons, List.not_mem_nil, or_false] at hy
    simp only [allDigits, List.all_cons, List.all_nil, Bool.and_true, Bool.and_eq_true] at h
    rcases hy with rfl | rfl | rfl
    · exact Or.inl h.1
    · exact Or.inl h.2.1
    · exact Or.inl h.2.2
  | case3 a b c rest hne ih =>
    intro y hy; rw [groupChunks_cons3 a b c hne] at hy
    simp only [allDigits, List.all_cons, Bool.and_eq_true] at h
    simp only [List.mem_cons] at hy
    rcases hy with rfl | rfl | rfl | rfl | hy'
    · exact Or.inl h.1
    · exact Or.inl h.2.1
    · exact Or.inl h.2.2.1
    · exact Or.inr rfl
    · exact ih h.2.2.2 y hy'
  | case4 xs h1 h2 =>
    intro y hy
    have hlen : xs.length ≤ 3 := by
      cases xs with
      | nil => exact absurd rfl h1
      | cons a t1 => cases t1 with
        | nil => simp
        | cons b t2 => cases t2 with
          | nil => simp
          | cons c t3 => exact absurd rfl (h2 a b c t3)
    rw [groupChunks_short hlen] at hy; exact Or.inl (allDigits_mem h hy)

private theorem groupChunks_utf8 {xs : List Char} (h : allDigits xs = true) :
    utf8Len (groupChunks xs) ≤ 2 * xs.length := by
  induction xs using groupChunks.induct with
  | case1 => simp [groupChunks, utf8Len]
  | case2 a b c =>
    simp only [allDigits, List.all_cons, List.all_nil, Bool.and_true, Bool.and_eq_true] at h
    simp [groupChunks, utf8Len, digitChar_utf8Size h.1, digitChar_utf8Size h.2.1, digitChar_utf8Size h.2.2]
  | case3 a b c rest hne ih =>
    rw [groupChunks_cons3 a b c hne]
    simp only [allDigits, List.all_cons, Bool.and_eq_true] at h
    simp only [utf8Len, digitChar_utf8Size h.1, digitChar_utf8Size h.2.1, digitChar_utf8Size h.2.2.1,
      List.length_cons]
    have hcm : (',').utf8Size = 1 := by decide
    have hih := ih h.2.2.2
    omega
  | case4 xs h1 h2 =>
    have hlen : xs.length ≤ 3 := by
      cases xs with
      | nil => exact absurd rfl h1
      | cons a t1 => cases t1 with
        | nil => simp
        | cons b t2 => cases t2 with
          | nil => simp
          | cons c t3 => exact absurd rfl (h2 a b c t3)
    rw [groupChunks_short hlen, utf8Len_allDigits h]; omega

private theorem groupChunks_head {xs : List Char} (h : allDigits xs = true) :
    ∀ c, (groupChunks xs).head? = some c → isAsciiDigit c = true := by
  induction xs using groupChunks.induct with
  | case1 => intro c hc; simp [groupChunks] at hc
  | case2 a b c =>
    intro y hy; simp only [groupChunks, List.head?_cons, Option.some.injEq] at hy; subst hy
    exact allDigits_mem h (by simp)
  | case3 a b c rest hne _ =>
    intro y hy; rw [groupChunks_cons3 a b c hne] at hy
    simp only [List.head?_cons, Option.some.injEq] at hy; subst hy
    exact allDigits_mem h (by simp)
  | case4 xs h1 h2 =>
    intro y hy
    have hlen : xs.length ≤ 3 := by
      cases xs with
      | nil => exact absurd rfl h1
      | cons a t1 => cases t1 with
        | nil => simp
        | cons b t2 => cases t2 with
          | nil => simp
          | cons c t3 => exact absurd rfl (h2 a b c t3)
    rw [groupChunks_short hlen] at hy; exact allDigits_mem h (head?_mem hy)

private theorem groupChunks_last {xs : List Char} (h : allDigits xs = true) :
    ∀ c, (groupChunks xs).getLast? = some c → isAsciiDigit c = true := by
  induction xs using groupChunks.induct with
  | case1 => intro c hc; simp [groupChunks] at hc
  | case2 a b c =>
    intro y hy; simp only [groupChunks, List.getLast?_cons_cons, List.getLast?_singleton, Option.some.injEq] at hy
    subst hy; exact allDigits_mem h (by simp)
  | case3 a b c rest hne ih =>
    intro y hy; rw [groupChunks_cons3 a b c hne] at hy
    cases hgr : groupChunks rest with
    | nil => exact absurd hgr (groupChunks_nonempty hne)
    | cons g gs =>
      rw [hgr] at hy; simp only [List.getLast?_cons_cons] at hy
      simp only [allDigits, List.all_cons, Bool.and_eq_true] at h
      exact ih h.2.2.2 y (by rw [hgr]; exact hy)
  | case4 xs h1 h2 =>
    intro y hy
    have hlen : xs.length ≤ 3 := by
      cases xs with
      | nil => exact absurd rfl h1
      | cons a t1 => cases t1 with
        | nil => simp
        | cons b t2 => cases t2 with
          | nil => simp
          | cons c t3 => exact absurd rfl (h2 a b c t3)
    rw [groupChunks_short hlen] at hy; exact allDigits_mem h (getLast?_mem hy)

private theorem groupDigitChars_props {ds : List Char} (h : allDigits ds = true) (hne : 0 < ds.length) :
    (∀ c ∈ groupDigitChars ds, isAsciiDigit c = true ∨ c = ',') ∧
    utf8Len (groupDigitChars ds) ≤ 2 * ds.length ∧
    (∀ c, (groupDigitChars ds).head? = some c → isAsciiDigit c = true) ∧
    (∀ c, (groupDigitChars ds).getLast? = some c → isAsciiDigit c = true) ∧
    groupDigitChars ds ≠ [] := by
  simp only [groupDigitChars]
  by_cases hle : ds.length ≤ 3
  · rw [ite_eq_left hle]
    refine ⟨fun c hc => Or.inl (allDigits_mem h hc), by rw [utf8Len_allDigits h]; omega,
      fun c hc => allDigits_mem h (head?_mem hc), fun c hc => allDigits_mem h (getLast?_mem hc),
      by cases ds <;> simp_all⟩
  · rw [ite_eq_right hle]
    by_cases hmod : (ds.length % 3 == 0) = true
    · rw [ite_eq_left hmod]
      have hdne : ds ≠ [] := by cases ds <;> simp_all
      exact ⟨groupChunks_chars h, groupChunks_utf8 h, groupChunks_head h, groupChunks_last h,
        groupChunks_nonempty hdne⟩
    · rw [ite_eq_right hmod]
      have hpre_pos : 0 < ds.length % 3 := by
        have : ds.length % 3 ≠ 0 := by intro h0; simp [h0] at hmod
        omega
      have hq_ne : ds.drop (ds.length % 3) ≠ [] := by
        intro h0; have hl := congrArg List.length h0; rw [List.length_drop, List.length_nil] at hl; omega
      have htake_d := allDigits_take h (ds.length % 3)
      have hdrop_d := allDigits_drop h (ds.length % 3)
      refine ⟨?_, ?_, ?_, ?_, by simp⟩
      · intro c hc; simp only [List.mem_append, List.mem_cons] at hc
        rcases hc with h1 | rfl | h2
        · exact Or.inl (allDigits_mem htake_d h1)
        · exact Or.inr rfl
        · exact groupChunks_chars hdrop_d c h2
      · rw [utf8Len_append, utf8Len, utf8Len_allDigits htake_d]
        have hcm : (',').utf8Size = 1 := by decide
        have h1 := groupChunks_utf8 hdrop_d
        simp only [List.length_take, List.length_drop] at h1 ⊢
        omega
      · intro c hc
        cases hds : ds with
        | nil => rw [hds] at hne; simp at hne
        | cons x xs =>
          rw [hds] at hc h hpre_pos
          cases hp : (x :: xs).length % 3 with
          | zero => omega
          | succ k =>
            rw [hp] at hc
            simp only [List.take_succ_cons, List.cons_append, List.head?_cons, Option.some.injEq] at hc
            subst hc; exact allDigits_mem h (by simp)
      · intro c hc
        rw [getLast?_append_right _ (by simp)] at hc
        cases hgr : groupChunks (ds.drop (ds.length % 3)) with
        | nil => exact absurd hgr (groupChunks_nonempty hq_ne)
        | cons g gs =>
          rw [hgr] at hc; simp only [List.getLast?_cons_cons] at hc
          exact groupChunks_last hdrop_d c (by rw [hgr]; exact hc)

private theorem scanGroupSep_digits {group mark : Option Char} {used : Option Char} {cs : List Char}
    (h : allDigits cs = true) :
    scanGroupSep group mark used cs = some used := by
  induction cs with
  | nil => rfl
  | cons c rest ih =>
    simp only [allDigits, List.all_cons, Bool.and_eq_true] at h
    simp only [scanGroupSep, h.1, ↓reduceIte]
    exact ih h.2

private theorem scanGroupSep_append {group mark : Option Char} (a b : List Char) (used : Option Char) :
    scanGroupSep group mark used (a ++ b) =
      match scanGroupSep group mark used a with
      | none => none
      | some u => scanGroupSep group mark u b := by
  induction a generalizing used with
  | nil => rfl
  | cons c cs ih =>
    simp only [List.cons_append, scanGroupSep]
    cases h1 : isAsciiDigit c
    · simp only [Bool.false_eq_true, ↓reduceIte]
      cases h2 : (some c == mark || !(c == '.' || c == ',' || isBlankChar c))
      · simp only [Bool.false_eq_true, ↓reduceIte]
        cases h3 : ((used.isSome && used != some c) || (group.isSome && group != some c && !isBlankChar c))
        · simp only [Bool.false_eq_true, ↓reduceIte]; exact ih (some c)
        · simp
      · simp
    · simp only [↓reduceIte]; exact ih used

private theorem scanGroupSep_groupChunks {cs : List Char} (h : allDigits cs = true)
    (u : Option Char) (hu : u = none ∨ u = some ',') :
    scanGroupSep (some ',') (some '.') u (groupChunks cs) =
      some (if cs.length ≤ 3 then u else some ',') := by
  induction cs using groupChunks.induct generalizing u with
  | case1 => simp [groupChunks, scanGroupSep]
  | case2 a b c =>
    simp only [allDigits, List.all_cons, List.all_nil, Bool.and_true, Bool.and_eq_true] at h
    simp [groupChunks, scanGroupSep, h.1, h.2.1, h.2.2]
  | case3 a b c rest hne ih =>
    simp only [allDigits, List.all_cons, Bool.and_eq_true] at h
    have hrest_pos : 0 < rest.length := by cases rest with | nil => exact absurd rfl hne | cons _ _ => simp
    have hgt3 : ¬ (a :: b :: c :: rest).length ≤ 3 := by simp; omega
    rw [ite_eq_right hgt3, groupChunks_cons3 a b c hne]
    have hcomma_not_dig : isAsciiDigit ',' = false := by decide
    have hcomma_not_dot : (some ',' == some '.') = false := by decide
    have hcomma_ok : (',' == '.' || ',' == ',' || isBlankChar ',') = true := by decide
    have hu_ok : (u.isSome && u != some ',') = false := by rcases hu with rfl | rfl <;> decide
    have hgrp_ok : ((some ',' : Option Char).isSome && (some ',' : Option Char) != some ',' && !isBlankChar ',') = false := by
      decide
    simp only [scanGroupSep, h.1, h.2.1, h.2.2.1, ↓reduceIte, hcomma_not_dig, hcomma_not_dot,
      hcomma_ok, Bool.not_true, Bool.or_self, Bool.false_eq_true, hu_ok, hgrp_ok]
    rw [ih h.2.2.2 (some ',') (Or.inr rfl)]
    by_cases hrl : rest.length ≤ 3 <;> simp [hrl]
  | case4 xs h1 h2 =>
    have hlen : xs.length ≤ 3 := by
      cases xs with
      | nil => exact absurd rfl h1
      | cons a t1 => cases t1 with
        | nil => simp
        | cons b t2 => cases t2 with
          | nil => simp
          | cons c t3 => exact absurd rfl (h2 a b c t3)
    rw [ite_eq_left hlen, groupChunks_short hlen]
    exact scanGroupSep_digits h

private theorem splitAllGo_digits (sep : Char) (acc cs : List Char) (h : ∀ c ∈ cs, c ≠ sep) :
    splitAllGo sep acc cs = [acc.reverse ++ cs] := by
  induction cs generalizing acc with
  | nil => simp [splitAllGo]
  | cons c rest ih =>
    have hbeq : (c == sep) = false := beq_eq_false_iff_ne.mpr (h c (by simp))
    simp only [splitAllGo, hbeq, Bool.false_eq_true, ↓reduceIte]
    rw [ih (c :: acc) (fun x hx => h x (by simp [hx]))]
    simp [List.reverse_cons]

private theorem splitAllGo_append_sep (sep : Char) (acc a b : List Char) (h : ∀ c ∈ a, c ≠ sep) :
    splitAllGo sep acc (a ++ sep :: b) = (acc.reverse ++ a) :: splitAllGo sep [] b := by
  induction a generalizing acc with
  | nil => simp [splitAllGo]
  | cons c cs ih =>
    have hbeq : (c == sep) = false := beq_eq_false_iff_ne.mpr (h c (by simp))
    simp only [List.cons_append, splitAllGo, hbeq, Bool.false_eq_true, ↓reduceIte]
    rw [ih (c :: acc) (fun x hx => h x (by simp [hx]))]
    simp [List.reverse_cons]

private theorem splitAll_groupChunks {cs : List Char} (h : allDigits cs = true) (h3 : cs.length % 3 = 0)
    (hne : cs ≠ []) :
    (splitAll ',' (groupChunks cs)).flatten = cs ∧
    (∀ g ∈ splitAll ',' (groupChunks cs), g.length = 3) ∧
    (splitAll ',' (groupChunks cs)).head?.bind List.head? = cs.head? := by
  induction cs using groupChunks.induct with
  | case1 => exact absurd rfl hne
  | case2 a b c =>
    simp only [allDigits, List.all_cons, List.all_nil, Bool.and_true, Bool.and_eq_true] at h
    have hsp : splitAll ',' [a, b, c] = [[a, b, c]] := by
      unfold splitAll
      have hnc : ∀ x ∈ [a, b, c], x ≠ ',' := allDigits_not_comma (by simp [allDigits, h])
      simpa using splitAllGo_digits ',' [] [a, b, c] hnc
    simp [groupChunks, hsp]
  | case3 a b c rest hne' ih =>
    simp only [allDigits, List.all_cons, Bool.and_eq_true] at h
    have hgc : groupChunks (a :: b :: c :: rest) = [a, b, c] ++ ',' :: groupChunks rest :=
      groupChunks_cons3 a b c hne'
    have hnc : ∀ x ∈ [a, b, c], x ≠ ',' := allDigits_not_comma (by simp [allDigits, h.1, h.2.1, h.2.2.1])
    have hsp : splitAll ',' (groupChunks (a :: b :: c :: rest)) =
        [a, b, c] :: splitAll ',' (groupChunks rest) := by
      rw [hgc]; unfold splitAll
      simpa using splitAllGo_append_sep ',' [] [a, b, c] (groupChunks rest) hnc
    have h3' : rest.length % 3 = 0 := by simp only [List.length_cons] at h3; omega
    obtain ⟨hflat, hlen, _⟩ := ih h.2.2.2 h3' hne'
    rw [hsp]
    refine ⟨by simp [List.flatten_cons, hflat], ?_, rfl⟩
    intro g hg
    simp only [List.mem_cons] at hg
    rcases hg with rfl | hg'
    · rfl
    · exact hlen g hg'
  | case4 xs h1 h2 =>
    cases xs with
    | nil => exact absurd rfl h1
    | cons a t1 => cases t1 with
      | nil => simp at h3
      | cons b t2 => cases t2 with
        | nil => simp at h3
        | cons c t3 => exact absurd rfl (h2 a b c t3)

/-- **Grouping round-trip: `ungroup` always reverses `groupDigits` on canonical digits.** -/
theorem ungroupChars_groupDigitChars (ds : List Char)
    (hdig : allDigits ds = true) (hne : 0 < ds.length)
    (hlead : ds.length > 1 → ds.head? ≠ some '0') :
    ungroupChars (groupDigitChars ds) (some ',') (some '.') = some ds := by
  simp +zetaHave only [groupDigitChars]
  by_cases hle : ds.length ≤ 3
  · rw [ite_eq_left hle]; simp [ungroupChars, hdig]
  · rw [ite_eq_right hle]
    have hnot_all : ∀ s, ',' ∈ s → allDigits s = false := by
      intro s hmem
      cases h' : allDigits s
      · rfl
      · exact absurd rfl (digitChar_not_comma (allDigits_mem h' hmem))
    have hlead' : ds.head? ≠ some '0' := hlead (by omega)
    by_cases hmod : ds.length % 3 = 0
    · rw [ite_eq_left (by simp [hmod])]
      have hscan := scanGroupSep_groupChunks hdig none (Or.inl rfl)
      rw [ite_eq_right hle] at hscan
      have hds_ne : ds ≠ [] := by cases ds <;> simp_all
      obtain ⟨hflat, hglen, hhead⟩ := splitAll_groupChunks hdig hmod hds_ne
      have hmem_comma : ',' ∈ groupChunks ds := by
        cases ds with
        | nil => simp at hle
        | cons a t1 => cases t1 with
          | nil => simp at hle
          | cons b t2 => cases t2 with
            | nil => simp at hle
            | cons c t3 => cases t3 with
              | nil => simp at hle
              | cons d t4 => simp [groupChunks]
      simp +zetaHave only [ungroupChars, hnot_all _ hmem_comma, Bool.false_eq_true, ↓reduceIte, hscan]
      cases hgs : splitAll ',' (groupChunks ds) with
      | nil => rw [hgs] at hflat; simp at hflat; exact absurd hflat.symm (Ne.symm hds_ne)
      | cons first rest =>
        dsimp only
        cases hrev : rest.reverse with
        | nil =>
          have hrnil : rest = [] := List.reverse_eq_nil_iff.mp hrev
          subst hrnil; rw [hgs] at hflat hglen
          have hfl3 : first.length = 3 := hglen first (by simp)
          simp only [List.flatten_cons, List.flatten_nil, List.append_nil] at hflat
          rw [← hflat] at hle; omega
        | cons last midRev =>
          dsimp only
          have hfirst3 : first.length = 3 := hglen first (by rw [hgs]; simp)
          have hfirst_ne : first.isEmpty = false := by cases hf : first with | nil => rw [hf] at hfirst3; simp at hfirst3 | cons _ _ => rfl
          have hfirst_hd : first.head? ≠ some '0' := by
            rw [hgs] at hhead; simp only [List.head?_cons, Option.bind_some] at hhead
            rw [hhead]; exact hlead'
          have hlast_mem : last ∈ rest := List.mem_reverse.mp (by rw [hrev]; simp)
          have hlast3 : last.length = 3 := hglen last (by rw [hgs]; simp [hlast_mem])
          have hmid_all : (midRev.reverse.any (fun g => g.length != 3 && g.length != 2)) = false := by
            rw [List.any_eq_false]; intro g hg
            have hg' : g ∈ rest := List.mem_reverse.mp (by rw [hrev]; exact List.mem_cons_of_mem _ (List.mem_reverse.mp hg))
            simp [hglen g (by rw [hgs]; simp [hg'])]
          have hfirst_hd_b : (first.head? == some '0') = false := beq_eq_false_iff_ne.mpr hfirst_hd
          have h3gt3 : decide (3 > 3) = false := by decide
          simp only [hfirst_ne, hfirst3, hfirst_hd_b, hlast3, hmid_all,
            h3gt3, bne_self_eq_false, Bool.or_self, Bool.false_eq_true, ↓reduceIte]
          rw [← hgs, hflat]
    · rw [ite_eq_right (by simp [hmod])]
      let pre := ds.length % 3
      let p := ds.take pre
      let q := ds.drop pre
      have hp_dig : allDigits p = true := allDigits_take hdig pre
      have hq_dig : allDigits q = true := allDigits_drop hdig pre
      have hp_len : p.length = pre := by simp only [p, List.length_take]; omega
      have hq_len : q.length = ds.length - pre := by simp only [q, List.length_drop]
      have hq_mod : q.length % 3 = 0 := by omega
      have hq_ne : q ≠ [] := by intro h0; rw [h0] at hq_len; simp at hq_len; omega
      have hmem_comma : ',' ∈ p ++ ',' :: groupChunks q := by simp
      have hscan : scanGroupSep (some ',') (some '.') none (p ++ ',' :: groupChunks q) = some (some ',') := by
        rw [scanGroupSep_append, scanGroupSep_digits hp_dig]
        have hcomma_not_dig : isAsciiDigit ',' = false := by decide
        have hcomma_not_dot : (some ',' == some '.') = false := by decide
        have hcomma_ok : (',' == '.' || ',' == ',' || isBlankChar ',') = true := by decide
        have hgrp_ok : ((some ',' : Option Char).isSome && (some ',' : Option Char) != some ',' && !isBlankChar ',') = false := by
          decide
        simp only [scanGroupSep, hcomma_not_dig, hcomma_not_dot, hcomma_ok, Bool.not_true,
          Bool.or_self, Bool.false_eq_true, Option.isSome_none, Bool.false_and, hgrp_ok, ↓reduceIte]
        rw [scanGroupSep_groupChunks hq_dig (some ',') (Or.inr rfl)]
        by_cases hql : q.length ≤ 3 <;> simp [hql]
      have hsp : splitAll ',' (p ++ ',' :: groupChunks q) = p :: splitAll ',' (groupChunks q) := by
        unfold splitAll
        simpa using splitAllGo_append_sep ',' [] p (groupChunks q) (allDigits_not_comma hp_dig)
      obtain ⟨hflat, hglen, _⟩ := splitAll_groupChunks hq_dig hq_mod hq_ne
      change ungroupChars (p ++ ',' :: groupChunks q) (some ',') (some '.') = some ds
      simp +zetaHave only [ungroupChars, hnot_all _ hmem_comma, Bool.false_eq_true, ↓reduceIte, hscan, hsp]
      cases hrev : (splitAll ',' (groupChunks q)).reverse with
      | nil =>
        have h0 := List.reverse_eq_nil_iff.mp hrev
        rw [h0] at hflat; simp at hflat; exact absurd hflat.symm (Ne.symm hq_ne)
      | cons last midRev =>
        dsimp only
        have hp_ne : p.isEmpty = false := by cases hp : p with | nil => rw [hp] at hp_len; simp at hp_len; omega | cons _ _ => rfl
        have hp_le3 : ¬ p.length > 3 := by omega
        have hp_hd : p.head? ≠ some '0' := by
          have hph : p.head? = ds.head? := by
            dsimp only [p]; cases hds : ds with
            | nil => simp [hds] at hne
            | cons x xs => cases hpre : pre with | zero => omega | succ k => simp [List.take_succ_cons]
          rw [hph]; exact hlead'
        have hlast_mem : last ∈ splitAll ',' (groupChunks q) := List.mem_reverse.mp (by rw [hrev]; simp)
        have hlast3 : last.length = 3 := hglen last hlast_mem
        have hmid_all : (midRev.reverse.any (fun g => g.length != 3 && g.length != 2)) = false := by
          rw [List.any_eq_false]; intro g hg
          have hg' : g ∈ splitAll ',' (groupChunks q) :=
            List.mem_reverse.mp (by rw [hrev]; exact List.mem_cons_of_mem _ (List.mem_reverse.mp hg))
          simp [hglen g hg']
        have hp_hd_b : (p.head? == some '0') = false := beq_eq_false_iff_ne.mpr hp_hd
        have hp_le3_b : decide (p.length > 3) = false := by simp [hp_le3]
        simp only [hp_ne, hp_le3_b, hp_hd_b, hlast3, hmid_all,
          bne_self_eq_false, Bool.or_self, Bool.false_eq_true, ↓reduceIte]
        have hjoin : (p :: splitAll ',' (groupChunks q)).flatten = ds := by
          simp only [List.flatten_cons, hflat, p, q, List.take_append_drop]
        rw [hjoin]

/-- Shared lemma: `ungroupChars` only ever outputs ASCII digits. -/
private theorem ungroupChars_allDigits {whole : List Char} {grp mark : Option Char} {w' : List Char}
    (hug : ungroupChars whole grp mark = some w') :
    allDigits w' = true := by
  simp +zetaHave only [ungroupChars] at hug
  by_cases hdig : allDigits whole = true
  · rw [ite_eq_left hdig] at hug; injection hug with heq; subst heq; exact hdig
  · rw [ite_eq_right hdig] at hug
    cases hsc : scanGroupSep grp mark none whole with
    | none => rw [hsc] at hug; contradiction
    | some uOpt =>
      rw [hsc] at hug
      cases uOpt with
      | none =>
        exfalso
        have hfound : ∀ (u : Option Char) (cs : List Char),
            allDigits cs = false → scanGroupSep grp mark u cs ≠ some none := by
          intro u cs
          induction cs generalizing u with
          | nil => intro h; simp [allDigits] at h
          | cons x xs ih =>
            intro h; simp only [scanGroupSep]
            cases hx : isAsciiDigit x
            · simp only [Bool.false_eq_true, ↓reduceIte]
              split; · simp
              · split; · simp
                · intro hcontra
                  have hkeep : ∀ (v : Char) (ys : List Char),
                      scanGroupSep grp mark (some v) ys ≠ some none := by
                    intro v ys
                    induction ys generalizing v with
                    | nil => simp [scanGroupSep]
                    | cons y ys' ihy =>
                      simp only [scanGroupSep]
                      split; · exact ihy v
                      · split; · simp
                        · split; · simp
                          · exact ihy y
                  exact hkeep x xs hcontra
            · simp only [allDigits, List.all_cons, hx, Bool.true_and] at h
              simp only [↓reduceIte]; exact ih u h
        exact hfound none whole (by cases h' : allDigits whole <;> simp_all) hsc
      | some used =>
        simp only at hug
        cases hgs : splitAll used whole with
        | nil => rw [hgs] at hug; simp at hug
        | cons first rest =>
          rw [hgs] at hug
          simp only at hug
          cases hrev : rest.reverse with
          | nil => rw [hrev] at hug; simp at hug
          | cons last midRev =>
            rw [hrev] at hug
            simp only at hug
            split at hug; · contradiction
            injection hug with heq; subst heq
            have hkeep_eq : ∀ (v : Char) (ys : List Char),
                scanGroupSep grp mark (some v) ys = some (some used) → v = used := by
              intro v ys
              induction ys generalizing v with
              | nil => intro h'; simp [scanGroupSep] at h'; exact h'
              | cons y ys' ihy =>
                intro h'; simp only [scanGroupSep] at h'
                split at h'; · exact ihy v h'
                · split at h'; · contradiction
                  split at h'; · contradiction
                  rename_i hok
                  have hv : v = y := by
                    by_cases hvy : v = y
                    · exact hvy
                    · exfalso; apply hok
                      simp only [Bool.or_eq_true, Bool.and_eq_true, Option.isSome_some,
                        Bool.true_and, bne_iff_ne]
                      exact Or.inl (by simp [hvy])
                  rw [hv]; exact ihy y h'
            have hsc_dig : ∀ (u : Option Char) (cs : List Char),
                scanGroupSep grp mark u cs = some (some used) →
                ∀ c ∈ cs, c ≠ used → isAsciiDigit c = true := by
              intro u cs
              induction cs generalizing u with
              | nil => intro _ c hc; cases hc
              | cons x xs ih =>
                intro h c hc hne; simp only [scanGroupSep] at h
                split at h
                · rename_i hdx
                  simp only [List.mem_cons] at hc
                  rcases hc with rfl | hc'
                  · exact hdx
                  · exact ih u h c hc' hne
                · split at h; · contradiction
                  split at h; · contradiction
                  have hxu : x = used := hkeep_eq x xs h
                  simp only [List.mem_cons] at hc
                  rcases hc with rfl | hc'
                  · exact absurd hxu hne
                  · exact ih (some x) h c hc' hne
            have hsp_ne : ∀ (acc cs : List Char), (∀ c ∈ acc, c ≠ used) →
                ∀ g ∈ splitAllGo used acc cs, ∀ c ∈ g, c ≠ used ∧ c ∈ acc ++ cs := by
              intro acc cs
              induction cs generalizing acc with
              | nil =>
                intro hacc g hg c hc
                simp only [splitAllGo, List.mem_singleton] at hg; subst hg
                have hcm : c ∈ acc := List.mem_reverse.mp hc
                exact ⟨hacc c hcm, by simp [hcm]⟩
              | cons x xs ih =>
                intro hacc g hg c hc; simp only [splitAllGo] at hg
                split at hg
                · simp only [List.mem_cons] at hg
                  rcases hg with rfl | hg'
                  · have hcm : c ∈ acc := List.mem_reverse.mp hc
                    exact ⟨hacc c hcm, by simp [hcm]⟩
                  · obtain ⟨h1, h2⟩ := ih [] (by simp) g hg' c hc
                    exact ⟨h1, by simp at h2; simp [h2]⟩
                · rename_i hne
                  have hxne : x ≠ used := fun heq => hne (beq_iff_eq.mpr heq)
                  have hacc' : ∀ y ∈ x :: acc, y ≠ used := by
                    intro y hy; simp only [List.mem_cons] at hy
                    rcases hy with rfl | hy'
                    · exact hxne
                    · exact hacc y hy'
                  obtain ⟨h1, h2⟩ := ih (x :: acc) hacc' g hg c hc
                  simp only [List.mem_append, List.mem_cons] at h2 ⊢
                  rcases h2 with (rfl | h2a) | h2b
                  · exact ⟨h1, Or.inr (Or.inl rfl)⟩
                  · exact ⟨h1, Or.inl h2a⟩
                  · exact ⟨h1, Or.inr (Or.inr h2b)⟩
            rw [allDigits, List.all_eq_true]; intro c hc
            rw [← hgs, List.mem_flatten] at hc
            obtain ⟨g, hg, hcg⟩ := hc
            obtain ⟨hne, hmem⟩ := hsp_ne [] whole (by simp) g hg c hcg
            simp only [List.nil_append] at hmem
            exact hsc_dig none whole hsc c hmem hne

/-- Shared lemma: `plainChars` outputs only ASCII digits and `'.'`. -/
private theorem plainChars_chars {s : List Char} {d : Nat} {sepDec sepGrp : Option Char} {p : List Char}
    (hp : plainChars s d sepDec sepGrp = some p) :
    ∀ c ∈ p, isAsciiDigit c = true ∨ c = '.' := by
  simp +zetaHave only [plainChars] at hp
  split at hp; · contradiction
  generalize hm : (match sepDec with | some m => some m | none => decimalMarkChars s d) = mark at hp
  generalize hwf : (match mark with | some m => let (w, f, _) := splitFirst m s; (w, f) | none => (s, [])) = wf at hp
  rcases wf with ⟨whole, frac⟩
  dsimp only at hp
  split at hp; · contradiction
  rename_i hvalid
  have hfrac_dig : allDigits frac = true := by
    cases hf : allDigits frac
    · exfalso; apply hvalid; simp [hf]
    · rfl
  cases hug : ungroupChars whole sepGrp mark with
  | none => rw [hug] at hp; contradiction
  | some w' =>
    rw [hug] at hp
    have hw'_dig := ungroupChars_allDigits hug
    simp only at hp
    generalize hfr' : (if frac.length > d && frac.length != 3 && (frac.drop d).all (· == '0') then frac.take d else frac) = frac' at hp
    have hf'_dig : allDigits frac' = true := by
      rw [← hfr']
      split
      · exact allDigits_take hfrac_dig d
      · exact hfrac_dig
    split at hp
    · injection hp with hp'; subst hp'
      intro c hc; exact Or.inl (allDigits_mem hw'_dig hc)
    · injection hp with hp'; subst hp'
      intro c hc
      simp only [List.mem_append, List.mem_cons] at hc
      rcases hc with h1 | rfl | h2
      · exact Or.inl (allDigits_mem hw'_dig h1)
      · exact Or.inr rfl
      · exact Or.inl (allDigits_mem hf'_dig h2)

/-- Helper extracting `plainChars` from `unsignedChars`. -/
private theorem unsignedChars_plain_chars {text : List Char} {d : Nat} {sepDec sepGrp : Option Char}
    {p : List Char} {out : Bool}
    (hu : unsignedChars text d sepDec sepGrp = some (p, out)) :
    ∀ c ∈ p, isAsciiDigit c = true ∨ c = '.' := by
  simp +zetaHave only [unsignedChars] at hu
  split at hu; · contradiction
  generalize hp0 : (match stripSuffixCaseInsensitive (trimSpaceChars (replaceMinusChars text)) ['D', 'R'] with
    | some rest => (true, false, trimSpaceChars rest)
    | none => match stripSuffixCaseInsensitive (trimSpaceChars (replaceMinusChars text)) ['C', 'R'] with
      | some rest => (false, true, trimSpaceChars rest)
      | none => (false, false, trimSpaceChars (replaceMinusChars text))) = st0 at hu
  rcases st0 with ⟨out0, in0, s1⟩
  dsimp only at hu
  generalize hp1 : (match s1 with
    | '(' :: rest => match rest.reverse with
      | ')' :: innerRev => let inner := trimSpaceChars innerRev.reverse; if inner.any isSignChar then none else some (true, inner)
      | _ => some (out0, s1)
    | _ => some (out0, s1)) = st1 at hu
  cases st1 with
  | none => simp at hu
  | some pair1 =>
    rcases pair1 with ⟨out1, s2⟩
    dsimp only at hu
    generalize hp2 : (match trimSpaceChars (dropWhileLeft isSymbolChar s2) with
      | '-' :: rest => (true, in0, rest)
      | '+' :: rest => (out1, true, rest)
      | _ => match (trimSpaceChars (dropWhileLeft isSymbolChar s2)).reverse with
        | '-' :: restRev => (true, in0, restRev.reverse)
        | _ => (out1, in0, trimSpaceChars (dropWhileLeft isSymbolChar s2))) = st2 at hu
    rcases st2 with ⟨out2, in2, s4⟩
    dsimp only at hu
    split at hu; · contradiction
    cases hp : plainChars (trimSpaceChars (trimChars isSymbolChar (trimSpaceChars s4))) d sepDec sepGrp with
    | none => rw [hp] at hu; simp at hu
    | some p' =>
      rw [hp] at hu; simp only [Option.some.injEq, Prod.mk.injEq] at hu
      rw [← hu.1]
      exact plainChars_chars hp

/-- **Sign preservation of `amountmath.Read`: money out is never positive.** -/
theorem readWrittenChars_out_nonpos {text : List Char} {d : Nat} {sepDec sepGrp : Option Char}
    {p : List Char} {a : Int}
    (hu : unsignedChars text d sepDec sepGrp = some (p, true))
    (hr : readWrittenChars text d sepDec sepGrp = some a) :
    a ≤ 0 := by
  simp only [readWrittenChars, hu] at hr
  have hpc := unsignedChars_plain_chars hu
  have hns : ∀ c ∈ p, isSpaceChar c = false := fun c hc => by
    rcases hpc c hc with hd | rfl
    · exact digitChar_not_space hd
    · decide
  exact parseMinorChars_sign_neg p d
    (fun c hc => hns c (head?_mem hc))
    (fun c hc => hns c (getLast?_mem hc)) hr

/-- **Sign preservation of `amountmath.Read`: money in is never negative.** -/
theorem readWrittenChars_in_nonneg {text : List Char} {d : Nat} {sepDec sepGrp : Option Char}
    {p : List Char} {a : Int}
    (hu : unsignedChars text d sepDec sepGrp = some (p, false))
    (hr : readWrittenChars text d sepDec sepGrp = some a) :
    0 ≤ a := by
  simp only [readWrittenChars, hu] at hr
  have hpc := unsignedChars_plain_chars hu
  have hns : ∀ c ∈ p, isSpaceChar c = false ∧ c ≠ '-' := fun c hc => by
    rcases hpc c hc with hd | rfl
    · exact ⟨digitChar_not_space hd, digitChar_ne_minus hd⟩
    · decide
  exact parseMinorChars_sign_nonneg p d
    (fun c hc => hns c (head?_mem hc))
    (fun c hc => (hns c (getLast?_mem hc)).1) hr

/-- **Conflicting signs inside parentheses are always refused.** -/
theorem unsignedChars_refuses_signed_parens (inner : List Char) (d : Nat)
    (sepDec sepGrp : Option Char)
    (hinner : ∀ c ∈ inner, c ≠ '\u2060' ∧ c ≠ '\u2212')
    (hsign : inner.any isSignChar = true) :
    unsignedChars ('(' :: inner ++ [')']) d sepDec sepGrp = none := by
  simp +zetaHave only [unsignedChars]
  split; · rfl
  have hrep : replaceMinusChars ('(' :: inner ++ [')']) = '(' :: inner ++ [')'] := by
    apply replaceMinus_id; intro c hc
    simp only [List.cons_append, List.mem_cons, List.mem_append] at hc
    rcases hc with rfl | h1 | h2
    · decide
    · exact hinner c h1
    · rcases h2 with rfl | h3
      · decide
      · cases h3
  have htrim : trimSpaceChars ('(' :: inner ++ [')']) = '(' :: inner ++ [')'] := by
    apply trimChars_id
    · intro c hc; simp only [List.cons_append, List.head?_cons, Option.some.injEq] at hc; rw [← hc]; decide
    · intro c hc
      rw [getLast?_append_right _ (by simp)] at hc
      simp only [List.getLast?_singleton, Option.some.injEq] at hc; rw [← hc]; decide
  have hno_suf : ∀ suf : List Char, suf = ['D', 'R'] ∨ suf = ['C', 'R'] →
      stripSuffixCaseInsensitive ('(' :: inner ++ [')']) suf = none := by
    intro suf hsuf; simp +zetaHave only [stripSuffixCaseInsensitive]
    split; · rfl
    · rename_i hge
      have hlast_eq : (('(' :: inner ++ [')']).drop (('(' :: inner ++ [')']).length - suf.length)).getLast? = some ')' := by
        rw [getLast?_drop_right]
        · rw [getLast?_append_right _ (by simp)]; rfl
        · rcases hsuf with rfl | rfl <;> simp at hge ⊢ <;> omega
      have hne : ((('(' :: inner ++ [')']).drop (('(' :: inner ++ [')']).length - suf.length)).map asciiUpper == suf.map asciiUpper) = false := by
        rw [beq_eq_false_iff_ne]; intro heq
        have hgl := congrArg List.getLast? heq
        rw [List.getLast?_map, hlast_eq] at hgl
        rcases hsuf with rfl | rfl <;> simp [asciiUpper] at hgl
      rw [hne]; rfl
  have hstill : (trimSpaceChars inner).any isSignChar = true := by
    rw [List.any_eq_true] at hsign ⊢
    obtain ⟨c, hc, hcs⟩ := hsign
    have hnot_sp : isSpaceChar c = false := by
      unfold isSignChar at hcs; simp only [Bool.or_eq_true, beq_iff_eq] at hcs
      rcases hcs with rfl | rfl <;> decide
    have hmem_dropL : ∀ (xs : List Char), c ∈ xs → c ∈ dropWhileLeft isSpaceChar xs := by
      intro xs; induction xs with
      | nil => intro h; cases h
      | cons x xs' ih =>
        intro hx; simp only [dropWhileLeft]; split
        · rename_i hsp; simp only [List.mem_cons] at hx
          rcases hx with rfl | hx'
          · rw [hnot_sp] at hsp; contradiction
          · exact ih hx'
        · exact hx
    have h1 := hmem_dropL inner hc
    have h2 : c ∈ (dropWhileLeft isSpaceChar (dropWhileLeft isSpaceChar inner).reverse).reverse :=
      List.mem_reverse.mpr (hmem_dropL _ (List.mem_reverse.mpr h1))
    exact ⟨c, h2, hcs⟩
  rw [hrep, htrim, hno_suf ['D', 'R'] (Or.inl rfl), hno_suf ['C', 'R'] (Or.inr rfl)]
  simp [hstill]

private theorem lastIndexOfGo_none {c : Char} {cs : List Char} (h : ∀ x ∈ cs, x ≠ c) :
    ∀ idx best, lastIndexOfGo c idx best cs = best := by
  induction cs with
  | nil => intro _ _; rfl
  | cons x xs ih =>
    intro idx best
    have hx : (x == c) = false := beq_eq_false_iff_ne.mpr (h x (by simp))
    simp only [lastIndexOfGo, hx, Bool.false_eq_true, ↓reduceIte]
    exact ih (fun y hy => h y (by simp [hy])) (idx + 1) best

private theorem lastIndexOfGo_append_sep {c : Char} {a b : List Char}
    (ha : ∀ x ∈ a, x ≠ c) (hb : ∀ x ∈ b, x ≠ c) :
    ∀ idx best, lastIndexOfGo c idx best (a ++ c :: b) = some (idx + a.length) := by
  induction a with
  | nil =>
    intro idx best
    simp only [List.nil_append, lastIndexOfGo, beq_self_eq_true, ↓reduceIte, List.length_nil, Nat.add_zero]
    exact lastIndexOfGo_none hb (idx + 1) (some idx)
  | cons x xs ih =>
    intro idx best
    have hx : (x == c) = false := beq_eq_false_iff_ne.mpr (ha x (by simp))
    simp only [List.cons_append, lastIndexOfGo, hx, Bool.false_eq_true, ↓reduceIte, List.length_cons]
    rw [ih (fun y hy => ha y (by simp [hy])) (idx + 1) best]
    congr 1; omega

private theorem countChar_none {c : Char} {cs : List Char} (h : ∀ x ∈ cs, x ≠ c) :
    countChar c cs = 0 := by
  induction cs with
  | nil => rfl
  | cons x xs ih =>
    have hx : (x == c) = false := beq_eq_false_iff_ne.mpr (h x (by simp))
    simp only [countChar, hx, Bool.false_eq_true, ↓reduceIte, Nat.zero_add]
    exact ih (fun y hy => h y (by simp [hy]))

private theorem countChar_append (c : Char) (a b : List Char) :
    countChar c (a ++ b) = countChar c a + countChar c b := by
  induction a with
  | nil => simp [countChar]
  | cons x xs ih =>
    simp only [List.cons_append, countChar, ih]
    omega

/-- **Ambiguity refusal: a single dot before 3 digits (such as `"1.234"` or `"1.000"`) in a
currency with fewer than 3 decimals is always refused when separators are not told.**
It is never read as thousands and never rounded. -/
theorem readWrittenChars_refuses_ambiguous_dot3 (intPart : List Char) (d1 d2 d3 : Char) (d : Nat)
    (hint : allDigits intPart = true) (hne : 0 < intPart.length)
    (h1 : isAsciiDigit d1 = true) (h2 : isAsciiDigit d2 = true) (h3 : isAsciiDigit d3 = true)
    (hd : d < 3) :
    readWrittenChars (intPart ++ ['.', d1, d2, d3]) d none none = none := by
  let frac := [d1, d2, d3]
  let s := intPart ++ '.' :: frac
  have hfrac_dig : allDigits frac = true := by simp [frac, allDigits, h1, h2, h3]
  have hnot_comma : ∀ x ∈ s, x ≠ ',' := by
    intro x hx; simp only [s, frac, List.mem_append, List.mem_cons, List.mem_nil_iff, or_false] at hx
    rcases hx with hi | rfl | rfl | rfl | rfl
    · exact digitChar_not_comma (allDigits_mem hint hi)
    · decide
    · exact digitChar_not_comma h1
    · exact digitChar_not_comma h2
    · exact digitChar_not_comma h3
  have hdot_idx : lastIndexOf '.' s = some intPart.length := by
    simpa [lastIndexOf, s] using lastIndexOfGo_append_sep (allDigits_not_dot hint) (allDigits_not_dot hfrac_dig) 0 none
  have hcomma_idx : lastIndexOf ',' s = none := by
    simpa [lastIndexOf] using lastIndexOfGo_none hnot_comma 0 none
  have hdot_cnt : countChar '.' s = 1 := by
    dsimp only [s]; rw [countChar_append, countChar_none (allDigits_not_dot hint)]
    have hdot_one : countChar '.' ('.' :: frac) = 1 + countChar '.' frac := by
      simp [countChar]
    rw [hdot_one, countChar_none (allDigits_not_dot hfrac_dig)]
  have hmark : decimalMarkChars s d = some '.' := by
    simp +zetaHave only [decimalMarkChars, hdot_idx, hcomma_idx, hdot_cnt]
    simp
  have hplain : plainChars s d none none = some s := by
    have hd_le : ¬ d > maxDecimals := by unfold maxDecimals; omega
    have hsp : splitFirst '.' s = (intPart, frac, true) :=
      splitFirst_append_sep '.' intPart frac (allDigits_not_dot hint)
    have hint_ne : intPart.isEmpty = false := by cases hi : intPart with | nil => rw [hi] at hne; simp at hne | cons _ _ => rfl
    have hung : ungroupChars intPart none (some '.') = some intPart := by simp [ungroupChars, hint]
    have hfl3 : (frac.length != 3) = false := by simp [frac]
    have hfrac_ne : frac.isEmpty = false := by simp [frac]
    simp +zetaHave only [plainChars, hd_le, ↓reduceIte, hmark, hsp, hint_ne, hfrac_dig,
      Bool.false_and, Bool.not_true, Bool.or_self, Bool.false_eq_true, hung, hfl3, Bool.and_false,
      hfrac_ne, s]
  have hs_chars : ∀ c ∈ s, isAsciiDigit c = true ∨ c = '.' := by
    intro c hc; simp only [s, List.mem_append, List.mem_cons] at hc
    rcases hc with hi | rfl | hf
    · exact Or.inl (allDigits_mem hint hi)
    · exact Or.inr rfl
    · exact Or.inl (allDigits_mem hfrac_dig hf)
  have hs_head : ∀ c, s.head? = some c → isAsciiDigit c = true := fun c hc => by
    cases hi : intPart with
    | nil => rw [hi] at hne; simp at hne
    | cons x xs =>
      dsimp only [s] at hc; rw [hi] at hc hint; simp only [List.cons_append, List.head?_cons, Option.some.injEq] at hc
      subst hc; exact allDigits_mem hint (by simp)
  have hs_last : ∀ c, s.getLast? = some c → isAsciiDigit c = true := fun c hc => by
    dsimp only [s, frac] at hc; rw [getLast?_append_right _ (by simp)] at hc
    simp only [List.getLast?_cons_cons, List.getLast?_singleton, Option.some.injEq] at hc
    subst hc; exact h3
  change readWrittenChars s d none none = none
  cases hres : unsignedChars s d none none with
  | none => simp [readWrittenChars, hres]
  | some p =>
    rcases p with ⟨plain, out⟩
    have hpair_eq : plain = s ∧ out = false := by
      simp +zetaHave only [unsignedChars] at hres
      split at hres; · contradiction
      have hrep : replaceMinusChars s = s := replaceMinus_id s (fun c hc => by
        rcases hs_chars c hc with hd' | rfl
        · exact digitChar_not_unicodeMinus hd'
        · decide)
      have htrim : trimSpaceChars s = s :=
        trimChars_id s (fun c hc => digitChar_not_space (hs_head c hc))
          (fun c hc => digitChar_not_space (hs_last c hc))
      have hno_suf : ∀ suf : List Char, suf = ['D', 'R'] ∨ suf = ['C', 'R'] →
          stripSuffixCaseInsensitive s suf = none := by
        intro suf hsuf; simp +zetaHave only [stripSuffixCaseInsensitive]
        split; · rfl
        · rename_i hge
          have hgl : s.getLast? = some d3 := by
            dsimp only [s, frac]; rw [getLast?_append_right _ (by simp)]; rfl
          have hdl : (s.drop (s.length - suf.length)).getLast? = some d3 := by
            rw [getLast?_drop_right _ _ (by rcases hsuf with rfl | rfl <;> simp at hge ⊢ <;> omega)]; exact hgl
          have hne' : ((s.drop (s.length - suf.length)).map asciiUpper == suf.map asciiUpper) = false := by
            rw [beq_eq_false_iff_ne]; intro heq
            have hcon := congrArg List.getLast? heq; rw [List.getLast?_map, hdl] at hcon
            rcases hsuf with rfl | rfl <;>
              (rcases isAsciiDigit_cases h3 with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
               simp [asciiUpper] at hcon)
          rw [hne']; rfl
      rw [hrep, htrim, hno_suf ['D', 'R'] (Or.inl rfl), hno_suf ['C', 'R'] (Or.inr rfl)] at hres
      cases hs_cons : s with
      | nil => dsimp only [s] at hs_cons; simp at hs_cons
      | cons x xs =>
        have hxd : isAsciiDigit x = true := hs_head x (by rw [hs_cons]; rfl)
        rw [hs_cons] at hres
        split at hres; · contradiction
        rename_i _ out1 s2 heq
        split at heq
        · rename_i r h; injection h with h1' _; subst h1'; exact absurd hxd (by decide)
        · injection heq with hp; injection hp with ho hss; subst ho hss
          rw [← hs_cons] at hres
          have hdrop : dropWhileLeft isSymbolChar s = s :=
            dropWhileLeft_id s (fun c hc => digitChar_not_symbol (hs_head c hc))
          have htrim_sym : trimChars isSymbolChar s = s :=
            trimChars_id s (fun c hc => digitChar_not_symbol (hs_head c hc))
              (fun c hc => digitChar_not_symbol (hs_last c hc))
          rw [hdrop, htrim, hs_cons] at hres
          have hsign_eq : (match x :: xs with
              | '-' :: rest => (true, false, rest)
              | '+' :: rest => (false, true, rest)
              | _ => match (x :: xs).reverse with
                | '-' :: restRev => (true, false, restRev.reverse)
                | _ => (false, false, x :: xs)) = (false, false, x :: xs) := by
            split
            · rename_i r h; injection h with h1' _; subst h1'; exact absurd hxd (by decide)
            · rename_i r h; injection h with h1' _; subst h1'; exact absurd hxd (by decide)
            · split
              · rename_i restRev h
                have hl : s.getLast? = some '-' := by rw [← List.head?_reverse, hs_cons, h]; rfl
                exact absurd (hs_last '-' hl) (by decide)
              · rfl
          rw [hsign_eq, ← hs_cons] at hres
          split at hres; · contradiction
          rw [htrim, htrim_sym, htrim, hplain] at hres
          injection hres with hpair; injection hpair with hp' ho'
          rw [← hs_cons]; exact ⟨hp'.symm, ho'.symm⟩
    rcases hpair_eq with ⟨rfl, rfl⟩
    simp only [readWrittenChars, hres, Bool.false_eq_true, ↓reduceIte]
    exact parseMinorChars_refuses_too_fine intPart frac d hint hfrac_dig (by simp [frac]; omega)

/-- **Ambiguity refusal: `"0,d1d2d3"` (such as `"0,125"` or `"0,500"`) in a currency with fewer
than 3 decimals is always refused by `amountmath.Plain` (never read as `125` or `500` units).** -/
theorem plainChars_refuses_leading_zero_comma3 (d1 d2 d3 : Char) (d : Nat)
    (h1 : isAsciiDigit d1 = true) (h2 : isAsciiDigit d2 = true) (h3 : isAsciiDigit d3 = true)
    (hd : d < 3) :
    plainChars ['0', ',', d1, d2, d3] d none none = none := by
  have hd_le : ¬ d > maxDecimals := by unfold maxDecimals; omega
  have hfrac_dig : allDigits [d1, d2, d3] = true := by simp [allDigits, h1, h2, h3]
  have hnot_dot : ∀ x ∈ ['0', ',', d1, d2, d3], x ≠ '.' := by
    intro x hx; simp only [List.mem_cons, List.mem_nil_iff, or_false] at hx
    rcases hx with rfl | rfl | rfl | rfl | rfl
    · decide
    · decide
    · exact digitChar_not_dot h1
    · exact digitChar_not_dot h2
    · exact digitChar_not_dot h3
  have hdot_idx : lastIndexOf '.' ['0', ',', d1, d2, d3] = none := by
    simpa [lastIndexOf] using lastIndexOfGo_none hnot_dot 0 none
  have hcomma_idx : lastIndexOf ',' ['0', ',', d1, d2, d3] = some 1 := by
    have h0 : ∀ x ∈ ['0'], x ≠ ',' := by intro x hx; simp at hx; subst hx; decide
    simpa [lastIndexOf] using lastIndexOfGo_append_sep h0 (allDigits_not_comma hfrac_dig) 0 none
  have hcomma_cnt : countChar ',' ['0', ',', d1, d2, d3] = 1 := by
    have h0 : countChar ',' ['0', ','] = 1 := by decide
    have := countChar_append ',' ['0', ','] [d1, d2, d3]
    simpa [h0, countChar_none (allDigits_not_comma hfrac_dig)] using this
  have hdec_ne3 : (d == 3) = false := beq_eq_false_iff_ne.mpr (by omega)
  have hmark : decimalMarkChars ['0', ',', d1, d2, d3] d = none := by
    simp +zetaHave only [decimalMarkChars, hdot_idx, hcomma_idx, hcomma_cnt, hdec_ne3]
    simp [isBlankChar]
  have hnot_all : allDigits ['0', ',', d1, d2, d3] = false := by
    simp only [allDigits, List.all_cons, show isAsciiDigit ',' = false by decide, Bool.false_and, Bool.and_false]
  have hscan : scanGroupSep none none none ['0', ',', d1, d2, d3] = some (some ',') := by
    simp only [scanGroupSep, show isAsciiDigit '0' = true by decide,
      show isAsciiDigit ',' = false by decide, h1, h2, h3, ↓reduceIte, Bool.false_eq_true, isBlankChar]
    decide
  have hsp : splitAll ',' ['0', ',', d1, d2, d3] = [['0'], [d1, d2, d3]] := by
    unfold splitAll
    have h0 : ∀ x ∈ ['0'], x ≠ ',' := by intro x hx; simp at hx; subst hx; decide
    have h1' := splitAllGo_append_sep ',' [] ['0'] [d1, d2, d3] h0
    have h2' := splitAllGo_digits ',' [] [d1, d2, d3] (allDigits_not_comma hfrac_dig)
    simpa [h2'] using h1'
  have hung : ungroupChars ['0', ',', d1, d2, d3] none none = none := by
    simp +zetaHave only [ungroupChars, hnot_all, Bool.false_eq_true, ↓reduceIte, hscan, hsp]
    simp
  simp +zetaHave only [plainChars, hd_le, ↓reduceIte, hmark, hung]
  simp

/-- Helper expressing `groupChars` of `formatMinorChars`. -/
private theorem groupChars_of_formatMinor (amount : Int) (decimals : Nat)
    (hfit : fits64 amount = true) (hd : decimals ≤ maxDecimals) {cs : List Char}
    (hfmt : formatMinorChars amount decimals = some cs) :
    ∃ (body intPart fracPart : List Char),
      cs = (if amount < 0 then '-' :: body else body) ∧
      body = (if decimals > 0 then intPart ++ '.' :: fracPart else intPart) ∧
      groupChars cs =
        (if amount < 0 then '-' :: (groupDigitChars intPart ++ if decimals > 0 then '.' :: fracPart else [])
         else groupDigitChars intPart ++ if decimals > 0 then '.' :: fracPart else []) ∧
      allDigits intPart = true ∧ allDigits fracPart = true ∧
      0 < intPart.length ∧ intPart.length ≤ 19 ∧
      (intPart.length > 1 → intPart.head? ≠ some '0') ∧
      fracPart.length = decimals := by
  obtain ⟨body, intPart, fracPart, hfmt', hbody_eq, hsplit, hint_all, hfrac_all, hint_pos,
    hint_le19, hint_lead, hfrac_len, _, _, _, hhead, _⟩ := formatMinorChars_spec amount decimals hfit hd
  rw [hfmt'] at hfmt; injection hfmt with hcs; subst hcs
  have hgroup : groupChars (if amount < 0 then '-' :: body else body) =
      (if amount < 0 then '-' :: (groupDigitChars intPart ++ if decimals > 0 then '.' :: fracPart else [])
       else groupDigitChars intPart ++ if decimals > 0 then '.' :: fracPart else []) := by
    by_cases hneg : amount < 0
    · rw [ite_eq_left hneg, ite_eq_left hneg]
      simp +zetaHave only [groupChars, hsplit, ↓reduceIte]
      by_cases hdp : decimals > 0 <;> simp [hdp]
    · rw [ite_eq_right hneg, ite_eq_right hneg]
      cases hb : body with
      | nil => rw [hb] at hsplit; simp only [splitFirst, Prod.mk.injEq] at hsplit; rw [← hsplit.1] at hint_pos; simp at hint_pos
      | cons x xs =>
        have hxd : isAsciiDigit x = true := hhead x (by rw [hb]; rfl)
        simp +zetaHave only [groupChars]
        split
        · exfalso; rename_i t heq; injection heq with h1 _; subst h1; exact absurd hxd (by decide)
        · dsimp only
          rw [← hb, hsplit]
          by_cases hdp : decimals > 0 <;> simp [hdp]
  exact ⟨body, intPart, fracPart, rfl, hbody_eq, hgroup, hint_all, hfrac_all, hint_pos, hint_le19, hint_lead, hfrac_len⟩

/-- **Round-trip of `amountmath.Read` on grouped `money.FormatMinorChecked`.** -/
theorem readWrittenChars_group_formatMinor (amount : Int) (decimals : Nat)
    (hfit : fits64 amount = true) (hd : decimals ≤ maxDecimals) {cs : List Char}
    (hfmt : formatMinorChars amount decimals = some cs) :
    readWrittenChars (groupChars cs) decimals (some '.') (some ',') = some amount := by
  obtain ⟨body, intPart, fracPart, hcs_eq, hbody_eq, hgroup_eq, hint_all, hfrac_all, hint_pos,
    hint_le19, hint_lead, hfrac_len⟩ := groupChars_of_formatMinor amount decimals hfit hd hfmt
  rw [hgroup_eq]
  let gInt := groupDigitChars intPart
  let gBody := gInt ++ if decimals > 0 then '.' :: fracPart else []
  obtain ⟨hgInt_chars, hgInt_utf8, hgInt_head, hgInt_last, hgInt_ne⟩ :=
    groupDigitChars_props hint_all hint_pos
  have hgBody_chars : ∀ c ∈ gBody, isAsciiDigit c = true ∨ c = ',' ∨ c = '.' := by
    intro c hc; dsimp only [gBody] at hc; simp only [List.mem_append] at hc
    rcases hc with h1 | h2
    · rcases hgInt_chars c h1 with ha | hb
      · exact Or.inl ha
      · exact Or.inr (Or.inl hb)
    · split at h2
      · simp only [List.mem_cons] at h2
        rcases h2 with rfl | h2'
        · exact Or.inr (Or.inr rfl)
        · exact Or.inl (allDigits_mem hfrac_all h2')
      · cases h2
  have hgBody_utf8 : utf8Len gBody ≤ 58 := by
    have hgu : utf8Len gInt ≤ 2 * intPart.length := hgInt_utf8
    dsimp only [gBody]; rw [utf8Len_append]; split
    · simp only [utf8Len, utf8Len_allDigits hfrac_all]
      have hdot : ('.').utf8Size = 1 := by decide
      unfold maxDecimals at hd; omega
    · simp only [utf8Len]; omega
  have hgBody_head : ∀ c, gBody.head? = some c → isAsciiDigit c = true := by
    intro c hc; cases hg : gInt with
    | nil => exact absurd hg hgInt_ne
    | cons x xs =>
      dsimp only [gBody] at hc; rw [hg] at hc
      simp only [List.cons_append, List.head?_cons, Option.some.injEq] at hc
      subst hc; exact hgInt_head x (by dsimp only [gInt] at hg; rw [hg]; rfl)
  have hgBody_last : ∀ c, gBody.getLast? = some c → isAsciiDigit c = true := by
    intro c hc; dsimp only [gBody] at hc; split at hc
    · rw [getLast?_append_right _ (by simp)] at hc
      cases hf : fracPart with
      | nil => rw [hf] at hfrac_len; simp at hfrac_len; omega
      | cons y ys =>
        rw [hf] at hc hfrac_all; simp only [List.getLast?_cons_cons] at hc
        exact allDigits_mem hfrac_all (getLast?_mem hc)
    · simp only [List.append_nil] at hc; exact hgInt_last c hc
  have hgb_ne : gBody ≠ [] := fun h0 => hgInt_ne (List.append_eq_nil_iff.mp h0).1
  have hplain_gBody : plainChars gBody decimals (some '.') (some ',') = some body := by
    have hgInt_not_dot : ∀ c ∈ gInt, c ≠ '.' := fun c hc => by
      rcases hgInt_chars c hc with hd' | rfl
      · exact digitChar_not_dot hd'
      · decide
    have hsp : splitFirst '.' gBody = (gInt, if decimals > 0 then fracPart else [], decide (decimals > 0)) := by
      dsimp only [gBody]; split
      · rename_i hdp; simpa [hdp] using splitFirst_append_sep '.' gInt fracPart hgInt_not_dot
      · rename_i hdn; simp only [List.append_nil]; simpa [hdn] using splitFirst_no_sep '.' gInt hgInt_not_dot
    have hgInt_isEmpty : gInt.isEmpty = false := by cases hg : gInt with | nil => exact absurd hg hgInt_ne | cons _ _ => rfl
    have hfrac_if_dig : allDigits (if decimals > 0 then fracPart else []) = true := by
      split
      · exact hfrac_all
      · simp [allDigits]
    have hung : ungroupChars gInt (some ',') (some '.') = some intPart :=
      ungroupChars_groupDigitChars intPart hint_all hint_pos hint_lead
    simp +zetaHave only [plainChars, show ¬ decimals > maxDecimals by omega, ↓reduceIte, hsp]
    have hnot_bad : ((gInt.isEmpty && (if decimals > 0 then fracPart else []).isEmpty) || !allDigits (if decimals > 0 then fracPart else [])) = false := by
      simp [hgInt_isEmpty, hfrac_if_dig]
    simp only [hnot_bad, Bool.false_eq_true, ↓reduceIte, hung]
    by_cases hdp : decimals > 0
    · have hlen_le : ¬ fracPart.length > decimals := by omega
      have hfrac_ne : fracPart.isEmpty = false := by
        cases hf : fracPart with | nil => rw [hf] at hfrac_len; simp at hfrac_len; omega | cons _ _ => rfl
      simp [hdp, hlen_le, hfrac_ne, hbody_eq]
    · simp [hdp, hbody_eq]
  have hno_suf : ∀ (xs : List Char) (suf : List Char),
      (∀ c, xs.getLast? = some c → isAsciiDigit c = true) →
      (suf = ['D', 'R'] ∨ suf = ['C', 'R']) → stripSuffixCaseInsensitive xs suf = none := by
    intro xs suf hxl hsuf; simp +zetaHave only [stripSuffixCaseInsensitive]
    split; · rfl
    · rename_i hge
      cases hgl : xs.getLast? with
      | none =>
        have hx0 : xs = [] := List.getLast?_eq_none_iff.mp hgl
        subst hx0; rcases hsuf with rfl | rfl <;> simp at hge
      | some lc =>
        have hld := hxl lc hgl
        have hdl : (xs.drop (xs.length - suf.length)).getLast? = some lc := by
          rw [getLast?_drop_right _ _ (by rcases hsuf with rfl | rfl <;> simp at hge ⊢ <;> omega)]; exact hgl
        have hne : ((xs.drop (xs.length - suf.length)).map asciiUpper == suf.map asciiUpper) = false := by
          rw [beq_eq_false_iff_ne]; intro heq
          have h1 := congrArg List.getLast? heq; rw [List.getLast?_map, hdl] at h1
          rcases hsuf with rfl | rfl <;>
            (rcases isAsciiDigit_cases hld with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl <;>
             simp [asciiUpper] at h1)
        rw [hne]; rfl
  have hgBody_no_um : ∀ c ∈ gBody, c ≠ '\u2060' ∧ c ≠ '\u2212' := fun c hc => by
    rcases hgBody_chars c hc with hd' | rfl | rfl
    · exact digitChar_not_unicodeMinus hd'
    · decide
    · decide
  have hgBody_no_sign : gBody.any isSignChar = false := by
    rw [List.any_eq_false]; intro c hc
    rcases hgBody_chars c hc with hd' | rfl | rfl
    · rw [digitChar_not_sign hd']; decide
    · decide
    · decide
  have hgBody_trim_sp : trimSpaceChars gBody = gBody :=
    trimChars_id gBody (fun c hc => digitChar_not_space (hgBody_head c hc))
      (fun c hc => digitChar_not_space (hgBody_last c hc))
  have hgBody_trim_sym : trimChars isSymbolChar gBody = gBody :=
    trimChars_id gBody (fun c hc => digitChar_not_symbol (hgBody_head c hc))
      (fun c hc => digitChar_not_symbol (hgBody_last c hc))
  have hgBody_drop_sym : dropWhileLeft isSymbolChar gBody = gBody :=
    dropWhileLeft_id gBody (fun c hc => digitChar_not_symbol (hgBody_head c hc))
  have huns : unsignedChars (if amount < 0 then '-' :: gBody else gBody) decimals (some '.') (some ',') =
      some (body, decide (amount < 0)) := by
    by_cases hneg : amount < 0
    · have hu_le : ¬ utf8Len ('-' :: gBody) > maxAmountBytes := by
        simp only [utf8Len]; have hmin : ('-').utf8Size = 1 := by decide
        unfold maxAmountBytes; rw [hmin]; omega
      have hrep : replaceMinusChars ('-' :: gBody) = '-' :: gBody :=
        replaceMinus_id _ (fun c hc => by
          simp only [List.mem_cons] at hc
          rcases hc with rfl | hc'
          · decide
          · exact hgBody_no_um c hc')
      have hlast_m : ∀ c, ('-' :: gBody).getLast? = some c → isAsciiDigit c = true := fun c hc => by
        cases hgb : gBody with
        | nil => exact absurd hgb hgb_ne
        | cons x xs => rw [hgb] at hc hgBody_last; simp only [List.getLast?_cons_cons] at hc; exact hgBody_last c hc
      have htrim_m : trimSpaceChars ('-' :: gBody) = '-' :: gBody :=
        trimChars_id _ (fun c hc => by simp only [List.head?_cons, Option.some.injEq] at hc; subst hc; decide)
          (fun c hc => digitChar_not_space (hlast_m c hc))
      have hdrop_m : dropWhileLeft isSymbolChar ('-' :: gBody) = '-' :: gBody := by simp [dropWhileLeft, isSymbolChar]
      simp +zetaHave only [hneg, ↓reduceIte, unsignedChars, hu_le, hrep, htrim_m,
        hno_suf _ _ hlast_m (Or.inl rfl), hno_suf _ _ hlast_m (Or.inr rfl), match_paren_minus,
        hdrop_m, hgBody_no_sign, Bool.false_and, Bool.or_self, Bool.false_eq_true,
        hgBody_trim_sp, hgBody_trim_sym, hplain_gBody, decide_true]
    · have hu_le : ¬ utf8Len gBody > maxAmountBytes := by unfold maxAmountBytes; omega
      simp +zetaHave only [hneg, ↓reduceIte, unsignedChars, hu_le, replaceMinus_id gBody hgBody_no_um,
        hgBody_trim_sp, hno_suf _ _ hgBody_last (Or.inl rfl), hno_suf _ _ hgBody_last (Or.inr rfl)]
      cases hgb : gBody with
      | nil => exact absurd hgb hgb_ne
      | cons x xs =>
        have hxd := hgBody_head x (by rw [hgb]; rfl)
        split
        · exfalso; rename_i _ heq; split at heq
          · rename_i rest h; injection h with h1 _; subst h1; exact absurd hxd (by decide)
          · simp at heq
        · rename_i _ out1 s2 heq; split at heq
          · exfalso; rename_i rest h; injection h with h1 _; subst h1; exact absurd hxd (by decide)
          · injection heq with hp; injection hp with ho hs; subst ho hs
            rw [← hgb, hgBody_drop_sym, hgBody_trim_sp, hgb]
            have hsign_eq : (match x :: xs with
                | '-' :: rest => (true, false, rest)
                | '+' :: rest => (false, true, rest)
                | _ => match (x :: xs).reverse with
                  | '-' :: restRev => (true, false, restRev.reverse)
                  | _ => (false, false, x :: xs)) = (false, false, x :: xs) := by
              split
              · exfalso; rename_i rest h; injection h with h1 _; subst h1; exact absurd hxd (by decide)
              · exfalso; rename_i rest h; injection h with h1 _; subst h1; exact absurd hxd (by decide)
              · split
                · exfalso; rename_i restRev h
                  have hl : gBody.getLast? = some '-' := by rw [← List.head?_reverse, hgb, h]; rfl
                  exact absurd (hgBody_last '-' hl) (by decide)
                · rfl
            rw [hsign_eq, ← hgb]
            simp only [hgBody_no_sign, Bool.and_self, Bool.or_self, Bool.false_eq_true, ↓reduceIte,
              hgBody_trim_sp, hgBody_trim_sym, hplain_gBody, decide_false]
  simp only [readWrittenChars]
  rw [huns]
  have hpm := parseMinorChars_formatMinorChars amount decimals hfit hd hfmt
  rw [hcs_eq] at hpm
  by_cases hneg : amount < 0
  · rw [ite_eq_left hneg] at hpm; simp [hneg, hpm]
  · rw [ite_eq_right hneg] at hpm; simp [hneg, hpm]

/-- **U+2212 + U+2060 copied negative amount round-trip.**
Since 27 December pages write a minus sign as `U+2212` followed by invisible `U+2060`.
Replacing the leading `'-'` of any grouped negative amount with `"\u2212\u2060"` reads back to the
exact same amount in `amountmath.Read`. -/
theorem readWrittenChars_unicodeMinusJoiner (amount : Int) (decimals : Nat)
    (hfit : fits64 amount = true) (hd : decimals ≤ maxDecimals) (hneg : amount < 0)
    {cs : List Char} (hfmt : formatMinorChars amount decimals = some cs) :
    match groupChars cs with
    | '-' :: rest =>
      readWrittenChars ('\u2212' :: '\u2060' :: rest) decimals (some '.') (some ',') = some amount
    | _ => True := by
  have hrt := readWrittenChars_group_formatMinor amount decimals hfit hd hfmt
  obtain ⟨body, intPart, fracPart, _, _, hgroup_eq, hint_all, hfrac_all, hint_pos, hint_le19, _, hfrac_len⟩ :=
    groupChars_of_formatMinor amount decimals hfit hd hfmt
  rw [hgroup_eq, ite_eq_left hneg] at hrt ⊢
  obtain ⟨_, hgInt_utf8, _, _, _⟩ := groupDigitChars_props hint_all hint_pos
  have hrest_le : utf8Len (groupDigitChars intPart ++ if decimals > 0 then '.' :: fracPart else []) ≤ 58 := by
    rw [utf8Len_append]; split
    · simp only [utf8Len, utf8Len_allDigits hfrac_all]
      have hdot : ('.').utf8Size = 1 := by decide
      unfold maxDecimals at hd; omega
    · simp only [utf8Len]; omega
  have hlen1 : ¬ utf8Len ('\u2212' :: '\u2060' :: (groupDigitChars intPart ++ if decimals > 0 then '.' :: fracPart else [])) > maxAmountBytes := by
    simp only [utf8Len]
    have h1 : ('\u2212').utf8Size = 3 := by decide
    have h2 : ('\u2060').utf8Size = 3 := by decide
    unfold maxAmountBytes; omega
  have hlen2 : ¬ utf8Len ('-' :: (groupDigitChars intPart ++ if decimals > 0 then '.' :: fracPart else [])) > maxAmountBytes := by
    simp only [utf8Len]
    have h3 : ('-').utf8Size = 1 := by decide
    unfold maxAmountBytes; omega
  simp +zetaHave only [readWrittenChars, unsignedChars, hlen1, hlen2, ↓reduceIte, replaceMinusChars] at hrt ⊢
  exact hrt

/-! ### 3. `ofx`: ParseAmount -/

/-- Exact mirror of `ofx.ParseAmount` (`internal/ofx/ofx.go:138`). -/
def ofxParseAmountChars (cs : List Char) (decimals : Nat) : Option Int :=
  let s := trimSpaceChars cs
  let s' :=
    if !(s.contains '.') && countChar ',' s == 1 then
      s.map (fun c => if c == ',' then '.' else c)
    else s
  readWrittenChars s' decimals (some '.') none

def ofxParseAmount (s : String) (decimals : Nat) : Option Int :=
  ofxParseAmountChars s.toList decimals

/-! ### 4. `statement`: reader.effect, reader.outAndIn, reader.fee, reader.value -/

/-- Exact mirror of `statement.reader.value` (non-spreadsheet, `internal/statement/lines.go:288`).
Rejects `MinInt64` so that negation (`direction`, `outAndIn`, `Turned`) can never overflow. -/
def statementReadCell (cell : List Char) (decimals : Nat) (decMark : Option Char) : Option Int :=
  match readWrittenChars cell decimals decMark none with
  | none => none
  | some v => if v == minInt64 then none else some v

private def normalizeDirWord (cs : List Char) : List Char :=
  let low := cs.map (fun c => let l := asciiLower c; if l == '_' || l == '-' then ' ' else l)
  let rec collapse (inSp : Bool) : List Char → List Char
    | [] => []
    | c :: rest =>
      if isSpaceChar c then
        if inSp then collapse true rest else ' ' :: collapse true rest
      else c :: collapse false rest
  trimSpaceChars (collapse true low)

/-- Exact mirror of `statement.Reading.direction` without the meanings a person gave, with
`amountmath.DirectionOf`. Words with accents are folded in Go before that, which the model leaves out. -/
def statementDirectionChars (word : List Char) (card : Bool) : Int :=
  let norm := if word == ['-'] then word else (dropWhileRight (· == '.') (normalizeDirWord word))
  let norm' :=
    if norm == "payment".toList then
      (if card then "credit".toList else "debit".toList)
    else norm
  let outWords :=
    ["debit", "debits", "dr", "db", "dbit", "d", "rc", "out", "money out", "paid out", "outflow", "outgoing",
     "withdrawal", "expense", "charge", "purchase", "sale", "fee", "spent", "-",
     "af", "afschrijving", "debet", "uitgaand",
     "soll", "s", "lastschrift", "belastung", "abbuchung", "auszahlung", "ausgang", "ausgabe", "abgang",
     "debiteur", "sortie", "retrait", "depense",
     "debito", "cargo", "debe", "gasto", "egreso", "retiro", "salida", "adeudo",
     "addebito", "dare", "uscita", "prelievo",
     "saida", "levantamento", "saque", "despesa",
     "uttag", "utgift", "ut", "haevet", "udgift", "ud", "uttak", "belastet",
     "otto", "veloitus", "obciazenie", "wydatek", "wyplata", "wychodzace",
     "vydaj", "odchozi", "odchozi platba", "terheles", "borc"].map String.toList
  let inWords :=
    ["credit", "credits", "kredit", "k", "cr", "crdt", "c", "rd", "in", "money in", "paid in", "inflow", "incoming",
     "deposit", "refund", "return", "income", "received", "+",
     "bij", "bijschrijving", "inkomend",
     "haben", "h", "gutschrift", "einzahlung", "eingang", "einnahme", "zugang",
     "crediteur", "entree", "depot", "versement", "recette",
     "credito", "abono", "haber", "ingreso", "deposito", "entrada",
     "accredito", "avere", "entrata", "versamento", "receita",
     "insattning", "inkomst", "indsat", "indtaegt", "ind", "innskudd", "inntekt", "inn", "godskrevet",
     "pano", "hyvitys", "uznanie", "wplyw", "wplata", "przychodzace",
     "prijem", "prichozi", "prichozi platba", "jovairas", "alacak"].map String.toList
  if outWords.contains norm' then -1
  else if inWords.contains norm' then 1
  else 0

def statementDirection (word : String) (card : Bool) : Int :=
  statementDirectionChars word.toList card

/-- Exact mirror of `statement.reader.outAndIn` (`internal/statement/lines.go:274`). -/
def statementOutAndIn (outText inText : List Char) (decimals : Nat) (decMark : Option Char)
    (outNegative inNegative : Bool) : Option Int :=
  let outRes := statementReadCell outText decimals decMark
  let inRes := statementReadCell inText decimals decMark
  let outVal := outRes.getD 0
  let inVal := inRes.getD 0
  if (!outText.isEmpty && outRes.isNone) || (!inText.isEmpty && inRes.isNone) ||
      (outRes.isNone && inRes.isNone) || (outVal != 0 && inVal != 0) then
    none
  else if outVal == 0 then
    some (if inNegative then -inVal else inVal)
  else if outNegative then
    some outVal
  else
    some (-outVal)

/-- What a line moves beside its fee: the first part of `statement.reader.effect`
(`internal/statement/direction.go`). `directed` is a file whose words say the direction. -/
def statementBase (hasAmountCol directed card outNegative inNegative turned : Bool)
    (amtCell outCell inCell : List Char) (dirWord : String)
    (decimals : Nat) (decMark : Option Char) : Option Int :=
  if hasAmountCol then
    match statementReadCell amtCell decimals decMark with
    | none => none
    | some v =>
      let way := if directed then v * statementDirection dirWord card else v
      some (if turned then -way else way)
  else
    statementOutAndIn outCell inCell decimals decMark outNegative inNegative

/-- Exact mirror of `statement.reader.fee`: a blank cell is no fee, and in a column that writes all of them
with a minus the minus says nothing. -/
def statementFee (feeCell : List Char) (decimals : Nat) (decMark : Option Char) (feeNegative : Bool) : Option Int :=
  if feeCell.isEmpty then some 0
  else (statementReadCell feeCell decimals decMark).map fun fee => if feeNegative then -fee else fee

/-- Exact mirror of `statement.reader.effect`: a fee leaves the account beside the amount. -/
def statementAmount (hasAmountCol directed card outNegative inNegative turned : Bool)
    (amtCell outCell inCell feeCell : List Char) (dirWord : String)
    (decimals : Nat) (decMark : Option Char) : Option Int :=
  match statementBase hasAmountCol directed card outNegative inNegative turned amtCell outCell inCell dirWord decimals decMark,
      statementFee feeCell decimals decMark false with
  | some base, some fee => if fits64 (base - fee) then some (base - fee) else none
  | _, _ => none

/-- **`statementReadCell` never returns `MinInt64`, so negation never overflows or swaps sign.** -/
theorem statementReadCell_bounds {cell : List Char} {d : Nat} {decMark : Option Char} {v : Int}
    (h : statementReadCell cell d decMark = some v) :
    minInt64 < v ∧ v ≤ maxInt64 ∧ fits64 (-v) = true := by
  simp only [statementReadCell] at h
  cases hr : readWrittenChars cell d decMark none with
  | none => rw [hr] at h; contradiction
  | some w =>
    rw [hr] at h
    by_cases hmin : (w == minInt64) = true
    · simp [hmin] at h
    · simp only [hmin] at h
      injection h with hwv
      subst hwv
      have hfit : fits64 w = true := by
        simp only [readWrittenChars] at hr
        cases hu : unsignedChars cell d decMark none with
        | none => rw [hu] at hr; contradiction
        | some p => rw [hu] at hr; exact parseMinorChars_fits64 hr
      have hne' : w ≠ minInt64 := fun heq => hmin (beq_iff_eq.mpr heq)
      have h1 : minInt64 = -9223372036854775808 := by decide
      have h2 : maxInt64 = 9223372036854775807 := by decide
      simp only [fits64, decide_eq_true_eq, h1, h2] at hfit hne' ⊢
      omega

/-- **Turning the signs of a statement is exact negation** of what its lines move beside their fees. -/
theorem statementBase_turned (directed card outNegative inNegative : Bool)
    (amtCell outCell inCell : List Char) (dirWord : String)
    (d : Nat) (decMark : Option Char) :
    statementBase true directed card outNegative inNegative true amtCell outCell inCell dirWord d decMark =
    (statementBase true directed card outNegative inNegative false amtCell outCell inCell dirWord d decMark).map (- ·) := by
  simp only [statementBase, ↓reduceIte]
  cases statementReadCell amtCell d decMark <;> simp

/-- **A fee is part of what left the account**, whichever way the rest of the line went. -/
theorem statementAmount_fee {ha dir card on inn turn : Bool} {ac oc ic fc : List Char} {dw : String}
    {d : Nat} {m : Option Char} {v : Int} (h : statementAmount ha dir card on inn turn ac oc ic fc dw d m = some v) :
    ∃ base fee, statementBase ha dir card on inn turn ac oc ic dw d m = some base ∧
      statementFee fc d m false = some fee ∧ v = base - fee := by
  simp only [statementAmount] at h
  split at h
  · rename_i base fee hb hf
    split at h
    · injection h with h
      exact ⟨base, fee, hb, hf, h.symm⟩
    · contradiction
  · contradiction

/-- **Two-column statement refuses a row that fills both Out and In with non-zero amounts.** -/
theorem statementOutAndIn_refuses_both (outText inText : List Char) (d : Nat) (decMark : Option Char)
    (outNegative inNegative : Bool) {vo vi : Int}
    (ho : statementReadCell outText d decMark = some vo)
    (hi : statementReadCell inText d decMark = some vi)
    (hvo : vo ≠ 0) (hvi : vi ≠ 0) :
    statementOutAndIn outText inText d decMark outNegative inNegative = none := by
  simp [statementOutAndIn, ho, hi, hvo, hvi]

private theorem statementReadCell_nil (d : Nat) (decMark : Option Char) : statementReadCell [] d decMark = none := by
  have hp : plainChars [] d decMark none = none := by
    simp only [plainChars]
    split; · rfl
    · cases decMark <;> simp [decimalMarkChars, lastIndexOf, lastIndexOfGo, splitFirst]
  simp [statementReadCell, readWrittenChars, unsignedChars, utf8Len, maxAmountBytes,
    replaceMinusChars, trimSpaceChars, trimChars, dropWhileLeft, dropWhileRight,
    stripSuffixCaseInsensitive, hp]

/-- **Two-column statement preserves direction: positive debit becomes money out (`< 0`),
and already-negative debit stays money out (`< 0`).** -/
theorem statementOutAndIn_debit_out (outText : List Char) (d : Nat) (decMark : Option Char)
    (outNegative inNegative : Bool) {vo : Int}
    (ho : statementReadCell outText d decMark = some vo)
    (hsgn : if outNegative then vo < 0 else 0 < vo) :
    ∃ v, statementOutAndIn outText [] d decMark outNegative inNegative = some v ∧ v < 0 := by
  simp only [statementOutAndIn, ho, statementReadCell_nil, Option.isNone_some, Bool.and_false, List.isEmpty_nil,
    Bool.not_true, Bool.false_and, Option.getD_some, Option.getD_none, bne_self_eq_false,
    Bool.or_self, Bool.false_eq_true, ↓reduceIte]
  cases outNegative
  · simp only [Bool.false_eq_true, ↓reduceIte] at hsgn
    have hne0 : (vo == 0) = false := beq_eq_false_iff_ne.mpr (by omega)
    simp only [hne0, Bool.false_eq_true, ↓reduceIte]
    exact ⟨-vo, rfl, by omega⟩
  · simp only [↓reduceIte] at hsgn
    have hne0 : (vo == 0) = false := beq_eq_false_iff_ne.mpr (by omega)
    simp only [hne0, Bool.false_eq_true, ↓reduceIte]
    exact ⟨vo, rfl, hsgn⟩

/-- **The column for money in is money in**, also at a bank that writes everything in it with a minus. -/
theorem statementOutAndIn_credit_in (inText : List Char) (d : Nat) (decMark : Option Char)
    (outNegative inNegative : Bool) {vi : Int}
    (hi : statementReadCell inText d decMark = some vi)
    (hsgn : if inNegative then vi < 0 else 0 < vi) :
    ∃ v, statementOutAndIn [] inText d decMark outNegative inNegative = some v ∧ 0 < v := by
  simp only [statementOutAndIn, hi, statementReadCell_nil, Option.isNone_some, Bool.and_false, List.isEmpty_nil,
    Bool.not_true, Bool.false_and, Option.getD_some, Option.getD_none, bne_self_eq_false,
    Bool.or_self, Bool.false_eq_true, ↓reduceIte, beq_self_eq_true]
  cases inNegative
  · simp only [Bool.false_eq_true, ↓reduceIte] at hsgn ⊢
    exact ⟨vi, rfl, hsgn⟩
  · simp only [↓reduceIte] at hsgn ⊢
    exact ⟨-vi, rfl, by omega⟩

/-- **Directed statement signs: `"payment"` is money in on a card and money out on a checking account.** -/
theorem statementDirection_payment :
    statementDirection "Payment" true = 1 ∧ statementDirection "Payment" false = -1 := by
  decide

/-- **"Af" and "Bij" of a Dutch bank are money out and money in.** -/
theorem statementDirection_dutch : statementDirection "Af" false = -1 ∧ statementDirection "Bij" false = 1 := by
  decide

/-! ### 5. `webui/design`: readDecimal, readTerm, readAmount, writeAmount -/

/-- Exact mirror of `money.ReadTyped` (`internal/money/typed.go`), which `design.readDecimal` calls. -/
def readPageDecimalChars (cs : List Char) (decimals : Nat) : Option Int :=
  let (whole, frac, _) := splitFirst '.' cs
  let groups := splitAll ',' whole
  let first := dropWhileLeft isSignChar (groups.headD [])
  let misplaced :=
    frac.contains ',' ||
    (groups.length > 1 && (first.isEmpty || first.length > 3 || first.head? == some '0')) ||
    (groups.drop 1).any (fun g => g.length != 3)
  if misplaced then none
  else
    let plain := groups.flatten ++ if frac.isEmpty then [] else '.' :: frac
    parseMinorChars plain decimals

def readPageDecimal (s : String) (decimals : Nat) : Option Int :=
  readPageDecimalChars s.toList decimals

/-- Mirror of one term in `currency.Units.ReadTyped` (`internal/currency/typed.go`), with the mark before
the number. The Go code also takes one after it (`"20 EUR"`), which the vectors do not have. -/
def readPageTermChars (cs : List Char) (decimals : Nat) (sym code mark : List Char) : Option Int :=
  let trimmed := trimSpaceChars cs
  let (neg, rest0) :=
    match trimmed with
    | '-' :: r => (true, trimSpaceChars r)
    | _ => (false, trimmed)
  let rest1 :=
    match if sym.isEmpty then none else stripPrefixChars rest0 sym with
    | some r => trimSpaceChars r
    | none =>
      match if code.isEmpty then none else stripPrefixChars rest0 code with
      | some r => trimSpaceChars r
      | none =>
        match if mark.isEmpty then none else stripPrefixChars rest0 mark with
        | some r => trimSpaceChars r
        | none => rest0
  let final := if neg then '-' :: rest1 else rest1
  readPageDecimalChars final decimals

/-- Mirror of the sum in `currency.Units.ReadTyped`, which `design.readAmount` calls. -/
def sumTerms (decimals : Nat) (sym code mark : List Char) (total : Int) : List (List Char) → Option Int
  | [] => some total
  | term :: rest =>
    match readPageTermChars term decimals sym code mark with
    | none => none
    | some amt =>
      let next := total + amt
      if fits64 next then sumTerms decimals sym code mark next rest else none

def readPageAmountChars (cs : List Char) (decimals : Nat) (sym code mark : List Char) : Option Int :=
  let t1 := replaceMinusChars cs
  let t2 := replaceSublist [' ', '-', ' '] ['+', '-'] t1
  let t3 := trimSpaceChars t2
  let t4 := match t3 with | '+' :: r => r | _ => t3
  sumTerms decimals sym code mark 0 (splitAll '+' t4)

def readPageAmount (s : String) (decimals : Nat) (sym code mark : String) : Option Int :=
  readPageAmountChars s.toList decimals sym.toList code.toList mark.toList

/-- **Page reader/writer round-trip: `readPageDecimal` reads back `writeAmount` (`Group(FormatMinor)`).** -/
theorem readPageDecimalChars_writeAmount (amount : Int) (decimals : Nat)
    (hfit : fits64 amount = true) (hd : decimals ≤ maxDecimals) {cs : List Char}
    (hfmt : formatMinorChars amount decimals = some cs) :
    readPageDecimalChars (groupChars cs) decimals = some amount := by
  obtain ⟨body, intPart, fracPart, hcs_eq, hbody_eq, hgroup_eq, hint_all, hfrac_all, hint_pos,
    _, hint_lead, hfrac_len⟩ := groupChars_of_formatMinor amount decimals hfit hd hfmt
  rw [hgroup_eq]
  let gInt := groupDigitChars intPart
  let signedG := if amount < 0 then '-' :: gInt else gInt
  have hreassoc : (if amount < 0 then '-' :: (gInt ++ if decimals > 0 then '.' :: fracPart else [])
      else gInt ++ if decimals > 0 then '.' :: fracPart else []) =
      signedG ++ (if decimals > 0 then '.' :: fracPart else []) := by
    dsimp only [signedG]; split <;> simp
  rw [hreassoc]
  obtain ⟨hgInt_chars, _, _, _, _⟩ := groupDigitChars_props hint_all hint_pos
  have hsigned_not_dot : ∀ c ∈ signedG, c ≠ '.' := fun c hc => by
    dsimp only [signedG] at hc; split at hc
    · simp only [List.mem_cons] at hc
      rcases hc with rfl | hc'
      · decide
      · rcases hgInt_chars c hc' with hd' | rfl
        · exact digitChar_not_dot hd'
        · decide
    · rcases hgInt_chars c hc with hd' | rfl
      · exact digitChar_not_dot hd'
      · decide
  have hsp : splitFirst '.' (signedG ++ if decimals > 0 then '.' :: fracPart else []) =
      (signedG, if decimals > 0 then fracPart else [], decide (decimals > 0)) := by
    split
    · rename_i hdp; simpa [hdp] using splitFirst_append_sep '.' signedG fracPart hsigned_not_dot
    · rename_i hdn; simp only [List.append_nil]; simpa [hdn] using splitFirst_no_sep '.' signedG hsigned_not_dot
  have hsp_gInt : ∃ (first : List Char) (tail : List (List Char)),
      splitAll ',' gInt = first :: tail ∧
      allDigits first = true ∧
      0 < first.length ∧ first.length ≤ 3 ∧
      (tail ≠ [] → first.head? ≠ some '0') ∧
      (∀ g ∈ tail, g.length = 3) ∧
      (first :: tail).flatten = intPart := by
    dsimp only [gInt]; simp only [groupDigitChars]
    by_cases hle : intPart.length ≤ 3
    · rw [ite_eq_left hle]
      refine ⟨intPart, [], ?_, hint_all, hint_pos, hle, fun h => absurd rfl h, by simp, by simp⟩
      unfold splitAll; simpa using splitAllGo_digits ',' [] intPart (allDigits_not_comma hint_all)
    · rw [ite_eq_right hle]
      by_cases hmod : intPart.length % 3 = 0
      · rw [ite_eq_left (by simp [hmod])]
        have hne : intPart ≠ [] := by cases intPart <;> simp_all
        obtain ⟨hflat, hglen, hhead⟩ := splitAll_groupChunks hint_all hmod hne
        cases hgs : splitAll ',' (groupChunks intPart) with
        | nil => rw [hgs] at hflat; simp at hflat; exact absurd hflat.symm (Ne.symm hne)
        | cons f ts =>
          rw [hgs] at hflat hglen hhead
          have hf_dig : allDigits f = true := by
            rw [allDigits, List.all_eq_true]; intro c hc; apply allDigits_mem hint_all
            rw [← hflat, List.mem_flatten]; exact ⟨f, by simp, hc⟩
          have hf3 : f.length = 3 := hglen f (by simp)
          have hf_hd : f.head? ≠ some '0' := by
            simp only [List.head?_cons, Option.bind_some] at hhead
            rw [hhead]; exact hint_lead (by omega)
          exact ⟨f, ts, rfl, hf_dig, by omega, by omega, fun _ => hf_hd, fun g hg => hglen g (by simp [hg]), hflat⟩
      · rw [ite_eq_right (by simp [hmod])]
        let pre := intPart.length % 3
        let p := intPart.take pre
        let q := intPart.drop pre
        have hp_dig : allDigits p = true := allDigits_take hint_all pre
        have hq_dig : allDigits q = true := allDigits_drop hint_all pre
        have hq_mod : q.length % 3 = 0 := by simp only [q, List.length_drop]; omega
        have hq_ne : q ≠ [] := by
          intro h0; have hl := congrArg List.length h0; simp only [q, List.length_drop, List.length_nil] at hl; omega
        obtain ⟨hflat, hglen, _⟩ := splitAll_groupChunks hq_dig hq_mod hq_ne
        have hsp' : splitAll ',' (p ++ ',' :: groupChunks q) = p :: splitAll ',' (groupChunks q) := by
          unfold splitAll; simpa using splitAllGo_append_sep ',' [] p (groupChunks q) (allDigits_not_comma hp_dig)
        have hp_len : p.length = pre := by simp only [p, List.length_take]; omega
        have hpre_pos : 0 < pre := by dsimp only [pre]; omega
        have hpre_le3 : pre ≤ 3 := by dsimp only [pre]; omega
        have hp_hd : p.head? ≠ some '0' := by
          have hph : p.head? = intPart.head? := by
            dsimp only [p]; cases hi : intPart with
            | nil => rw [hi] at hint_pos; simp at hint_pos
            | cons x xs => cases hpre : pre with | zero => omega | succ k => simp [List.take_succ_cons]
          rw [hph]; exact hint_lead (by omega)
        exact ⟨p, splitAll ',' (groupChunks q), hsp', hp_dig, by omega, by omega, fun _ => hp_hd, hglen,
          by simp only [List.flatten_cons, hflat, p, q, List.take_append_drop]⟩
  obtain ⟨first, tail, hgs, hf_dig, hf_pos, hf_le3, hf_hd, htail3, hflat⟩ := hsp_gInt
  have hsp_signed : splitAll ',' signedG =
      (if amount < 0 then '-' :: first else first) :: tail := by
    dsimp only [signedG]; split
    · unfold splitAll at hgs ⊢
      have hgo : ∀ (acc ys : List Char),
          splitAllGo ',' (acc ++ ['-']) ys =
            match splitAllGo ',' acc ys with
            | [] => []
            | g :: gs => ('-' :: g) :: gs := by
        intro acc ys; induction ys generalizing acc with
        | nil => simp [splitAllGo]
        | cons y ys' ih =>
          simp only [splitAllGo]; split
          · simp
          · have := ih (y :: acc); simpa [List.cons_append] using this
      have hdash : ('-' == ',') = false := by decide
      simp only [splitAllGo, hdash, Bool.false_eq_true, ↓reduceIte]
      have h0 := hgo [] gInt; simp only [List.nil_append] at h0
      rw [h0, hgs]
    · exact hgs
  have hfrac_no_comma : (if decimals > 0 then fracPart else []).contains ',' = false := by
    split
    · rw [List.contains_eq_any_beq, List.any_eq_false]
      intro c hc; simp [Ne.symm (digitChar_not_comma (allDigits_mem hfrac_all hc))]
    · rfl
  have hdrop_first : dropWhileLeft isSignChar (if amount < 0 then '-' :: first else first) = first := by
    have hnot : dropWhileLeft isSignChar first = first :=
      dropWhileLeft_id first (fun c hc => digitChar_not_sign (allDigits_mem hf_dig (head?_mem hc)))
    split
    · simp [dropWhileLeft, isSignChar, hnot]
    · exact hnot
  have hf_ne : first.isEmpty = false := by cases hf : first with | nil => rw [hf] at hf_pos; simp at hf_pos | cons _ _ => rfl
  have hf_le3_b : decide (first.length > 3) = false := by simp; omega
  have hgrp_ok : (decide (((if amount < 0 then '-' :: first else first) :: tail).length > 1) &&
      (first.isEmpty || decide (first.length > 3) || first.head? == some '0')) = false := by
    cases ht : tail with
    | nil => simp
    | cons _ _ =>
      have hhd_b : (first.head? == some '0') = false := beq_eq_false_iff_ne.mpr (hf_hd (by simp [ht]))
      simp [hf_ne, hf_le3_b, hhd_b]
  have htail_ok : (tail.any (fun g => g.length != 3)) = false := by
    rw [List.any_eq_false]; intro g hg; simp [htail3 g hg]
  have hflat_signed : ((if amount < 0 then '-' :: first else first) :: tail).flatten =
      if amount < 0 then '-' :: intPart else intPart := by
    split
    · simp only [List.flatten_cons, List.cons_append]; rw [← List.flatten_cons, hflat]
    · exact hflat
  have hplain_eq : (if amount < 0 then '-' :: intPart else intPart) ++
      (if (if decimals > 0 then fracPart else []).isEmpty then [] else '.' :: (if decimals > 0 then fracPart else [])) = cs := by
    rw [hcs_eq, hbody_eq]
    by_cases hdp : decimals > 0
    · have hfne : fracPart.isEmpty = false := by
        cases hf : fracPart with | nil => rw [hf] at hfrac_len; simp at hfrac_len; omega | cons _ _ => rfl
      simp [hdp, hfne]; split <;> simp
    · simp [hdp]
  simp +zetaHave only [readPageDecimalChars, hsp, hsp_signed, List.headD_cons, hfrac_no_comma, hdrop_first,
    hgrp_ok, List.drop_succ_cons, List.drop_zero, htail_ok, Bool.or_self,
    Bool.false_eq_true, ↓reduceIte, hflat_signed, hplain_eq]
  exact parseMinorChars_formatMinorChars amount decimals hfit hd hfmt

private theorem splitFirst_append_left (sep : Char) (a b : List Char) (ha : ∀ c ∈ a, c ≠ sep) :
    let (w, f, found) := splitFirst sep b
    splitFirst sep (a ++ b) = (a ++ w, f, found) := by
  induction a with
  | nil => simp
  | cons x xs ih =>
    have hx : (x == sep) = false := beq_eq_false_iff_ne.mpr (ha x (by simp))
    have hih := ih (fun c hc => ha c (by simp [hc]))
    dsimp only at hih ⊢
    simp only [List.cons_append, splitFirst, hx, Bool.false_eq_true, ↓reduceIte, hih]

private theorem splitAllGo_nonempty (sep : Char) (acc cs : List Char) :
    0 < (splitAllGo sep acc cs).length := by
  induction cs generalizing acc with
  | nil => simp [splitAllGo]
  | cons x xs ih =>
    simp only [splitAllGo]; split
    · simp
    · exact ih (x :: acc)

private theorem dropWhileLeft_append_true {p : Char → Bool} {a b : List Char}
    (ha : ∀ c ∈ a, p c = true) :
    dropWhileLeft p (a ++ b) = dropWhileLeft p b := by
  induction a with
  | nil => rfl
  | cons x xs ih =>
    simp only [List.cons_append, dropWhileLeft, ha x (by simp), ↓reduceIte]
    exact ih (fun c hc => ha c (by simp [hc]))

/-- **Leading zero before a comma is always refused by `design.readDecimal`, for every number
of decimals (covers `"0,125"`, `"0,500"`, `"-0,125"`, `"01,234"`, and leading-zero terms in sums).** -/
theorem readPageDecimalChars_refuses_leading_zero_comma (signs prefixRest rest : List Char)
    (decimals : Nat)
    (hsigns : ∀ c ∈ signs, isSignChar c = true)
    (hpre : ∀ c ∈ prefixRest, c ≠ '.' ∧ c ≠ ',') :
    readPageDecimalChars (signs ++ '0' :: prefixRest ++ ',' :: rest) decimals = none := by
  have hsign_ne : ∀ c ∈ signs, c ≠ '.' ∧ c ≠ ',' := by
    intro c hc; have hs := hsigns c hc
    unfold isSignChar at hs; simp only [Bool.or_eq_true, beq_iff_eq] at hs
    rcases hs with rfl | rfl <;> decide
  have hleft_nodot : ∀ c ∈ signs ++ '0' :: prefixRest ++ [','], c ≠ '.' := by
    intro c hc; simp only [List.mem_append, List.mem_cons, List.mem_nil_iff, or_false] at hc
    rcases hc with (hs | rfl | hp) | rfl
    · exact (hsign_ne c hs).1
    · decide
    · exact (hpre c hp).1
    · decide
  have hleft_nocomma : ∀ c ∈ signs ++ '0' :: prefixRest, c ≠ ',' := by
    intro c hc; simp only [List.mem_append, List.mem_cons] at hc
    rcases hc with hs | rfl | hp
    · exact (hsign_ne c hs).2
    · decide
    · exact (hpre c hp).2
  have hcat : signs ++ '0' :: prefixRest ++ ',' :: rest = (signs ++ '0' :: prefixRest ++ [',']) ++ rest := by
    simp [List.append_assoc]
  have hsf := splitFirst_append_left '.' (signs ++ '0' :: prefixRest ++ [',']) rest hleft_nodot
  generalize hsb : splitFirst '.' rest = sf at hsf
  rcases sf with ⟨rw_, rf_, found_⟩
  dsimp only at hsf
  have hsp_full : splitFirst '.' (signs ++ '0' :: prefixRest ++ ',' :: rest) =
      (signs ++ '0' :: prefixRest ++ ',' :: rw_, rf_, found_) := by
    rw [hcat, hsf]; simp [List.append_assoc]
  have hgroups : splitAll ',' (signs ++ '0' :: prefixRest ++ ',' :: rw_) =
      (signs ++ '0' :: prefixRest) :: splitAll ',' rw_ := by
    unfold splitAll
    simpa using splitAllGo_append_sep ',' [] (signs ++ '0' :: prefixRest) rw_ hleft_nocomma
  have hgt1 : ((signs ++ '0' :: prefixRest) :: splitAll ',' rw_).length > 1 := by
    have hpos : 0 < (splitAll ',' rw_).length := splitAllGo_nonempty ',' [] rw_
    simp only [List.length_cons]; omega
  have hdrop : dropWhileLeft isSignChar (signs ++ '0' :: prefixRest) = '0' :: prefixRest := by
    rw [dropWhileLeft_append_true hsigns]
    simp [dropWhileLeft, isSignChar]
  simp +zetaHave only [readPageDecimalChars, hsp_full, hgroups, List.headD_cons, hdrop,
    List.head?_cons, beq_self_eq_true, Bool.or_true, decide_eq_true hgt1, Bool.and_true,
    Bool.true_or, ↓reduceIte]

/-! ### 6. `quantity`: Parse, Nearest, Decimal.String, Decimal.Minor -/

/-- Exact mirror of `quantity.Decimal.String` (`internal/quantity/quantity.go:115`). -/
def formatQuantityChars (q : Int) : List Char :=
  let digits := natToDigitsPos q.natAbs
  let padded :=
    if digits.length ≤ qtyPlaces then
      List.replicate (qtyPlaces + 1 - digits.length) '0' ++ digits
    else digits
  let cut := padded.length - qtyPlaces
  let intPart := padded.take cut
  let fracPart := dropWhileRight (· == '0') (padded.drop cut)
  let body := if fracPart.isEmpty then intPart else intPart ++ '.' :: fracPart
  if q < 0 then '-' :: body else body

def formatQuantity (q : Int) : String := String.ofList (formatQuantityChars q)

/-- Exact mirror of `quantity.Parse` (`internal/quantity/quantity.go:40`). -/
def parseQuantityChars (cs : List Char) : Option Int :=
  let s := trimSpaceChars cs
  let (neg, digits) :=
    match s with
    | '-' :: r => (true, r)
    | '+' :: r => (false, r)
    | _ => (false, s)
  let (whole, frac0, _) := splitFirst '.' digits
  if (whole.isEmpty && frac0.isEmpty) || !allDigits whole || !allDigits frac0 then none
  else
    let frac := dropWhileRight (· == '0') frac0
    if frac.length > qtyPlaces then none
    else
      let val :=
        digitsToNat whole * qtyOne +
        digitsToNat frac * 10 ^ (qtyPlaces - frac.length)
      let limit : Nat := if neg then 2 ^ 63 else 2 ^ 63 - 1
      if val > limit then none
      else some (if neg then -(val : Int) else (val : Int))

def parseQuantity (s : String) : Option Int := parseQuantityChars s.toList

/-- Exact mirror of `quantity.Nearest` (`internal/quantity/quantity.go:67`). -/
def nearestQuantityChars (cs : List Char) : Option Int :=
  let s := trimSpaceChars cs
  let (neg, digits) :=
    match s with
    | '-' :: r => (true, r)
    | '+' :: r => (false, r)
    | _ => (false, s)
  let (whole, frac0, _) := splitFirst '.' digits
  if (whole.isEmpty && frac0.isEmpty) || !allDigits whole || !allDigits frac0 then none
  else
    let frac := dropWhileRight (· == '0') frac0
    if frac.length ≤ qtyPlaces then
      let val :=
        digitsToNat whole * qtyOne +
        digitsToNat frac * 10 ^ (qtyPlaces - frac.length)
      let limit : Nat := if neg then 2 ^ 63 else 2 ^ 63 - 1
      if val > limit then none
      else some (if neg then -(val : Int) else (val : Int))
    else
      let head8 := frac0.take qtyPlaces
      let truncVal := digitsToNat whole * qtyOne + digitsToNat head8
      let d9 := (frac0[qtyPlaces]?).map digitVal |>.getD 0
      let roundedMag := if d9 ≥ 5 then truncVal + 1 else truncVal
      let limit : Nat := if neg then 2 ^ 63 else 2 ^ 63 - 1
      if roundedMag > limit then none
      else some (if neg then -(roundedMag : Int) else (roundedMag : Int))

def nearestQuantity (s : String) : Option Int := nearestQuantityChars s.toList

/-- Exact mirror of `quantity.Decimal.Minor` (`internal/quantity/quantity.go:217`). -/
def quantityMinor (q : Int) (decimals : Nat) : Option Int :=
  if decimals > qtyPlaces then none
  else
    let r := CashFlux.round (q * ((10 ^ decimals : Nat) : Int)) qtyOne
    if fits64 r then some r else none

private theorem digitsToNat_dropWhileRight_zero (cs : List Char) :
    digitsToNat (dropWhileRight (· == '0') cs) * 10 ^ (cs.length - (dropWhileRight (· == '0') cs).length) =
    digitsToNat cs ∧
    (dropWhileRight (· == '0') cs).length ≤ cs.length := by
  suffices h : ∀ (rev : List Char),
      digitsToNat (dropWhileLeft (· == '0') rev).reverse *
        10 ^ (rev.length - (dropWhileLeft (· == '0') rev).length) = digitsToNat rev.reverse ∧
      (dropWhileLeft (· == '0') rev).length ≤ rev.length by
    simpa [dropWhileRight] using h cs.reverse
  intro rev; induction rev with
  | nil => simp [dropWhileLeft, digitsToNat]
  | cons c rest ih =>
    simp only [dropWhileLeft]; split
    · rename_i hc0; have hc : c = '0' := beq_iff_eq.mp hc0; subst hc
      obtain ⟨hval, hlen⟩ := ih
      simp only [List.length_cons, List.reverse_cons, digitsToNat_append,
        digitsToNat, List.length_nil, Nat.pow_zero, Nat.mul_one, Nat.add_zero, digitVal]
      have hsub : rest.length + 1 - (dropWhileLeft (· == '0') rest).length =
          (rest.length - (dropWhileLeft (· == '0') rest).length) + 1 := by omega
      rw [hsub, Nat.pow_succ, ← Nat.mul_assoc, hval]
      exact ⟨by omega, by omega⟩
    · simp

private theorem allDigits_dropWhileRight_zero {cs : List Char} (h : allDigits cs = true) :
    allDigits (dropWhileRight (· == '0') cs) = true := by
  have hrev : allDigits cs.reverse = true := by
    rw [allDigits, List.all_eq_true] at h ⊢; intro c hc; exact h c (List.mem_reverse.mp hc)
  have hdl : ∀ xs : List Char, allDigits xs = true → allDigits (dropWhileLeft (· == '0') xs) = true := by
    intro xs; induction xs with
    | nil => intro _; simp [dropWhileLeft, allDigits]
    | cons x xs' ih =>
      intro hxs; simp only [allDigits, List.all_cons, Bool.and_eq_true] at hxs
      simp only [dropWhileLeft]; split
      · exact ih hxs.2
      · simp only [allDigits, List.all_cons, Bool.and_eq_true]; exact hxs
  have h1 := hdl cs.reverse hrev
  unfold dropWhileRight; rw [allDigits, List.all_eq_true] at h1 ⊢
  intro c hc; exact h1 c (List.mem_reverse.mp hc)

private theorem dropWhileRight_zero_idem (cs : List Char) :
    dropWhileRight (· == '0') (dropWhileRight (· == '0') cs) = dropWhileRight (· == '0') cs := by
  unfold dropWhileRight; rw [List.reverse_reverse]
  have hid : ∀ xs : List Char,
      dropWhileLeft (· == '0') (dropWhileLeft (· == '0') xs) = dropWhileLeft (· == '0') xs := by
    intro xs; induction xs with
    | nil => rfl
    | cons x xs' ih =>
      cases hx : (x == '0')
      · simp [dropWhileLeft, hx]
      · simp only [dropWhileLeft, hx, ↓reduceIte]; exact ih
  rw [hid]

private theorem parseQuantityChars_eval (cs digits whole frac0 : List Char) (neg hasDot : Bool)
    (hs : (match trimSpaceChars cs with
      | '-' :: r => (true, r) | '+' :: r => (false, r) | _ => (false, trimSpaceChars cs)) = (neg, digits))
    (hsp : splitFirst '.' digits = (whole, frac0, hasDot))
    (hbad : ((whole.isEmpty && frac0.isEmpty) || !allDigits whole || !allDigits frac0) = false)
    (hdrop : dropWhileRight (· == '0') frac0 = frac0)
    (hfine : ¬ frac0.length > qtyPlaces)
    (hle : ¬ (digitsToNat whole * qtyOne + digitsToNat frac0 * 10 ^ (qtyPlaces - frac0.length)) >
      (if neg then 2 ^ 63 else 2 ^ 63 - 1)) :
    parseQuantityChars cs =
    some (if neg then -((digitsToNat whole * qtyOne + digitsToNat frac0 * 10 ^ (qtyPlaces - frac0.length) : Nat) : Int)
      else ((digitsToNat whole * qtyOne + digitsToNat frac0 * 10 ^ (qtyPlaces - frac0.length) : Nat) : Int)) := by
  simp +zetaHave only [parseQuantityChars, hs, hsp, hbad, Bool.false_eq_true, ↓reduceIte, hdrop, hfine, hle]

/-- **Quantity write-then-read round-trip for ALL `int64` values including `MinInt64` and `MaxInt64`.** -/
theorem parseQuantity_formatQuantity (q : Int) (hfit : fits64 q = true) :
    parseQuantity (formatQuantity q) = some q := by
  unfold parseQuantity formatQuantity; rw [String.toList_ofList]
  have hfit' : minInt64 ≤ q ∧ q ≤ maxInt64 := by simpa [fits64] using hfit
  have hdig_all := natToDigitsPos_allDigits q.natAbs
  have hdig_val := digitsToNat_natToDigitsPos q.natAbs
  let digits := natToDigitsPos q.natAbs
  let padded :=
    if digits.length ≤ qtyPlaces then
      List.replicate (qtyPlaces + 1 - digits.length) '0' ++ digits
    else digits
  let cut := padded.length - qtyPlaces
  let intPart := padded.take cut
  let fracRaw := padded.drop cut
  let fracPart := dropWhileRight (· == '0') fracRaw
  let body := if fracPart.isEmpty then intPart else intPart ++ '.' :: fracPart
  have hpad_all : allDigits padded = true := by
    dsimp only [padded]; split
    · exact allDigits_append (allDigits_replicate_zero _) hdig_all
    · exact hdig_all
  have hpad_len_gt : qtyPlaces < padded.length := by
    dsimp only [padded]; split
    · simp only [List.length_append, List.length_replicate]; omega
    · omega
  have hpad_val : digitsToNat padded = q.natAbs := by
    dsimp only [padded]; split
    · rw [digitsToNat_append, digitsToNat_replicate_zero, Nat.zero_mul, Nat.zero_add]; exact hdig_val
    · exact hdig_val
  have hint_all : allDigits intPart = true := allDigits_take hpad_all cut
  have hfracRaw_all : allDigits fracRaw = true := allDigits_drop hpad_all cut
  have hfrac_all : allDigits fracPart = true := allDigits_dropWhileRight_zero hfracRaw_all
  have hint_pos : 0 < intPart.length := by simp only [intPart, List.length_take]; omega
  have hfracRaw_len : fracRaw.length = qtyPlaces := by simp only [fracRaw, List.length_drop]; omega
  obtain ⟨hfrac_scale, hfrac_le⟩ := digitsToNat_dropWhileRight_zero fracRaw
  rw [hfracRaw_len] at hfrac_scale hfrac_le
  have hval : digitsToNat intPart * qtyOne + digitsToNat fracPart * 10 ^ (qtyPlaces - fracPart.length) = q.natAbs := by
    have h1 := digitsToNat_append intPart fracRaw
    rw [List.take_append_drop, hfracRaw_len, hpad_val] at h1
    have hone : qtyOne = 10 ^ qtyPlaces := by decide
    rw [hone, hfrac_scale]; exact h1.symm
  have hbody_head : ∀ c, body.head? = some c → isAsciiDigit c = true := fun c hc => by
    dsimp only [body] at hc; split at hc
    · exact allDigits_mem hint_all (head?_mem hc)
    · cases hi : intPart with
      | nil => rw [hi] at hint_pos; simp at hint_pos
      | cons x xs =>
        rw [hi] at hc hint_all; simp only [List.cons_append, List.head?_cons, Option.some.injEq] at hc
        subst hc; exact allDigits_mem hint_all (by simp)
  have hbody_last : ∀ c, body.getLast? = some c → isAsciiDigit c = true := fun c hc => by
    dsimp only [body] at hc; split at hc
    · exact allDigits_mem hint_all (getLast?_mem hc)
    · rename_i hfne
      rw [getLast?_append_right _ (by simp)] at hc
      cases hf : fracPart with
      | nil => rw [hf] at hfne; simp at hfne
      | cons y ys =>
        rw [hf] at hc hfrac_all; simp only [List.getLast?_cons_cons] at hc
        exact allDigits_mem hfrac_all (getLast?_mem hc)
  have hbody_ne : body ≠ [] := by
    intro h0; dsimp only [body] at h0; split at h0
    · rw [h0] at hint_pos; simp at hint_pos
    · simp at h0
  have hsplit_body : splitFirst '.' body = (intPart, fracPart, !fracPart.isEmpty) := by
    dsimp only [body]; split
    · rename_i hfe; have hf0 : fracPart = [] := List.isEmpty_iff.mp hfe
      rw [hf0]; simp [splitFirst_no_sep '.' intPart (allDigits_not_dot hint_all)]
    · rename_i hfne; have hfb : fracPart.isEmpty = false := by cases h' : fracPart.isEmpty <;> simp_all
      rw [hfb]; simp [splitFirst_append_sep '.' intPart fracPart (allDigits_not_dot hint_all)]
  have hint_isEmpty : intPart.isEmpty = false := by
    cases hi : intPart with | nil => rw [hi] at hint_pos; simp at hint_pos | cons _ _ => rfl
  have htrim : trimSpaceChars (if q < 0 then '-' :: body else body) =
      (if q < 0 then '-' :: body else body) := by
    apply trimChars_id
    · intro c hc; split at hc
      · simp only [List.head?_cons, Option.some.injEq] at hc; subst hc; decide
      · exact digitChar_not_space (hbody_head c hc)
    · intro c hc; split at hc
      · cases hb : body with
        | nil => exact absurd hb hbody_ne
        | cons x xs => rw [hb] at hc hbody_last; simp only [List.getLast?_cons_cons] at hc; exact digitChar_not_space (hbody_last c hc)
      · exact digitChar_not_space (hbody_last c hc)
  have hfmt_eq : formatQuantityChars q = if q < 0 then '-' :: body else body := rfl
  rw [hfmt_eq]
  have hnot_bad : ((intPart.isEmpty && fracPart.isEmpty) || !allDigits intPart || !allDigits fracPart) = false := by
    simp [hint_isEmpty, hint_all, hfrac_all]
  have hnot_fine : ¬ fracPart.length > qtyPlaces := by dsimp only [fracPart]; omega
  have hdrop : dropWhileRight (· == '0') fracPart = fracPart := dropWhileRight_zero_idem fracRaw
  by_cases hneg : q < 0
  · rw [ite_eq_left hneg] at htrim ⊢
    have hle : ¬ (digitsToNat intPart * qtyOne + digitsToNat fracPart * 10 ^ (qtyPlaces - fracPart.length)) >
        (if true then 2 ^ 63 else 2 ^ 63 - 1) := by
      rw [hval]
      have h1 : minInt64 = -9223372036854775808 := by decide
      have h2 : (2 ^ 63 : Nat) = 9223372036854775808 := by decide
      rw [h1] at hfit'; simp only [↓reduceIte, h2]; omega
    rw [parseQuantityChars_eval _ body intPart fracPart true (!fracPart.isEmpty)
      (by rw [htrim]; rfl) hsplit_body hnot_bad hdrop hnot_fine hle, hval]
    simp only [↓reduceIte]; congr 1; omega
  · rw [ite_eq_right hneg] at htrim ⊢
    cases hb : body with
    | nil => exact absurd hb hbody_ne
    | cons x xs =>
      have hxd : isAsciiDigit x = true := hbody_head x (by rw [hb]; rfl)
      have hle : ¬ (digitsToNat intPart * qtyOne + digitsToNat fracPart * 10 ^ (qtyPlaces - fracPart.length)) >
          (if false then 2 ^ 63 else 2 ^ 63 - 1) := by
        rw [hval]
        have h1 : maxInt64 = 9223372036854775807 := by decide
        have h2 : (2 ^ 63 - 1 : Nat) = 9223372036854775807 := by decide
        rw [h1] at hfit'; simp only [Bool.false_eq_true, ↓reduceIte, h2]; omega
      have hs : (match trimSpaceChars (x :: xs) with
          | '-' :: r => (true, r) | '+' :: r => (false, r) | _ => (false, trimSpaceChars (x :: xs))) = (false, x :: xs) := by
        rw [← hb, htrim, hb]
        split
        · exfalso; rename_i r h; injection h with h1 _; subst h1; exact absurd hxd (by decide)
        · exfalso; rename_i r h; injection h with h1 _; subst h1; exact absurd hxd (by decide)
        · rfl
      rw [parseQuantityChars_eval _ (x :: xs) intPart fracPart false (!fracPart.isEmpty)
        hs (by rw [← hb]; exact hsplit_body) hnot_bad hdrop hnot_fine hle, hval]
      simp only [Bool.false_eq_true, ↓reduceIte]; congr 1; omega

/-- **No drift on exact quantities.** Whenever `quantity.Parse` accepts an input, `quantity.Nearest`
returns the exact same value. -/
theorem nearestQuantity_exact (s : String) {q : Int} (h : parseQuantity s = some q) :
    nearestQuantity s = some q := by
  simp +zetaHave only [parseQuantity, parseQuantityChars] at h
  simp +zetaHave only [nearestQuantity, nearestQuantityChars]
  generalize hpair : (match trimSpaceChars s.toList with
    | '-' :: r => (true, r) | '+' :: r => (false, r) | _ => (false, trimSpaceChars s.toList)) = nd at h ⊢
  rcases nd with ⟨neg, digits⟩
  generalize hsp : splitFirst '.' digits = wf at h ⊢
  rcases wf with ⟨whole, frac0, _⟩
  dsimp only at h ⊢
  by_cases hbad : ((whole.isEmpty && frac0.isEmpty) || !allDigits whole || !allDigits frac0) = true
  · simp [hbad] at h
  · simp only [hbad] at h ⊢
    by_cases hfine : (dropWhileRight (· == '0') frac0).length > qtyPlaces
    · simp [hfine] at h
    · simp only [hfine, ↓reduceIte] at h
      simp only [show (dropWhileRight (· == '0') frac0).length ≤ qtyPlaces by omega, ↓reduceIte]
      exact h

/-- **Core rounding equivalence for `quantity.Nearest`.**
Truncating a decimal fraction with `k > 8` fractional digits to 8 places and incrementing iff the
9th fractional digit is `≥ 5` equals `CashFlux.roundNat` of the exact numerator over `10^(k - 8)`. -/
theorem digit9_eq_roundNat (wholeVal : Nat) (frac0 : List Char)
    (hfrac : allDigits frac0 = true) (hgt : qtyPlaces < frac0.length) :
    (if ((frac0[qtyPlaces]?).map digitVal |>.getD 0) ≥ 5 then
      wholeVal * qtyOne + digitsToNat (frac0.take qtyPlaces) + 1
    else wholeVal * qtyOne + digitsToNat (frac0.take qtyPlaces)) =
    CashFlux.roundNat (wholeVal * 10 ^ frac0.length + digitsToNat frac0)
      (10 ^ (frac0.length - qtyPlaces)) := by
  let head8 := frac0.take qtyPlaces
  let rest := frac0.drop qtyPlaces
  have hrest_pos : 0 < rest.length := by simp only [rest, List.length_drop]; omega
  cases hr : rest with
  | nil => rw [hr] at hrest_pos; simp at hrest_pos
  | cons c9 tail =>
    have hcat : frac0 = head8 ++ c9 :: tail := by rw [← hr]; exact (List.take_append_drop qtyPlaces frac0).symm
    have hh8_len : head8.length = qtyPlaces := by simp only [head8, List.length_take]; omega
    have hget9 : frac0[qtyPlaces]? = some c9 := by
      have h1 : frac0[qtyPlaces]? = rest[0]? := by simp only [rest, List.getElem?_drop, Nat.add_zero]
      rw [h1, hr]; rfl
    have hc9_dig : isAsciiDigit c9 = true := allDigits_mem hfrac (by rw [hcat]; simp)
    have htail_dig : allDigits tail = true := by
      have : allDigits (c9 :: tail) = true := by rw [← hr]; exact allDigits_drop hfrac qtyPlaces
      simp only [allDigits, List.all_cons, Bool.and_eq_true] at this; exact this.2
    have hd9_lt : digitVal c9 < 10 := digitVal_lt_10 hc9_dig
    have htail_lt : digitsToNat tail < 10 ^ tail.length := digitsToNat_lt_pow tail htail_dig
    have hflen : frac0.length = qtyPlaces + (tail.length + 1) := by
      rw [hcat, List.length_append, List.length_cons, hh8_len]
    have hsub : frac0.length - qtyPlaces = tail.length + 1 := by omega
    have hN : wholeVal * 10 ^ frac0.length + digitsToNat frac0 =
        (wholeVal * qtyOne + digitsToNat head8) * 10 ^ (tail.length + 1) +
        digitVal c9 * 10 ^ tail.length + digitsToNat tail := by
      have hone : qtyOne = 10 ^ qtyPlaces := by decide
      have hd_cat : digitsToNat frac0 =
          digitsToNat head8 * 10 ^ (tail.length + 1) + digitVal c9 * 10 ^ tail.length + digitsToNat tail := by
        rw [hcat, digitsToNat_append]
        simp only [digitsToNat, List.length_cons]
        omega
      rw [hflen, hd_cat, hone, Nat.pow_add, Nat.add_mul, Nat.mul_assoc]
      omega
    let T := wholeVal * qtyOne + digitsToNat head8
    let P := 10 ^ tail.length
    have hP_pos : 0 < P := Nat.pow_pos (by omega)
    have hpow_step : 10 ^ (tail.length + 1) = 10 * P := by rw [Nat.pow_succ, Nat.mul_comm]
    have hD : 10 ^ (frac0.length - qtyPlaces) = 10 * P := by rw [hsub, hpow_step]
    rw [hget9]; simp only [Option.map_some, Option.getD_some]
    unfold CashFlux.roundNat
    rw [hN, hD, hpow_step]
    have h2mul : 2 * (T * (10 * P) + digitVal c9 * P + digitsToNat tail) + 10 * P =
        T * (2 * (10 * P)) + ((2 * digitVal c9 + 10) * P + 2 * digitsToNat tail) := by
      have h1 : (2 * digitVal c9 + 10) * P = 2 * (digitVal c9 * P) + 10 * P := by
        rw [Nat.add_mul, Nat.mul_assoc]
      have h2 : 2 * (T * (10 * P)) = T * (2 * (10 * P)) := by rw [Nat.mul_left_comm]
      omega
    change (if digitVal c9 ≥ 5 then T + 1 else T) =
      (2 * (T * (10 * P) + digitVal c9 * P + digitsToNat tail) + 10 * P) / (2 * (10 * P))
    rw [h2mul]
    have h2D_pos : 0 < 2 * (10 * P) := by omega
    rw [Nat.mul_comm T (2 * (10 * P)), Nat.mul_add_div h2D_pos]
    by_cases h5 : digitVal c9 ≥ 5
    · rw [ite_eq_left h5]
      have hge1 : 1 * (2 * (10 * P)) ≤ (2 * digitVal c9 + 10) * P + 2 * digitsToNat tail := by
        have h1 : 20 * P ≤ (2 * digitVal c9 + 10) * P := Nat.mul_le_mul_right P (by omega)
        omega
      have hlt2 : (2 * digitVal c9 + 10) * P + 2 * digitsToNat tail < 2 * (2 * (10 * P)) := by
        have h1 : (2 * digitVal c9 + 10) * P ≤ 28 * P := Nat.mul_le_mul_right P (by omega)
        omega
      have hq_ge : 1 ≤ ((2 * digitVal c9 + 10) * P + 2 * digitsToNat tail) / (2 * (10 * P)) :=
        (Nat.le_div_iff_mul_le h2D_pos).mpr hge1
      have hq_lt : ((2 * digitVal c9 + 10) * P + 2 * digitsToNat tail) / (2 * (10 * P)) < 2 :=
        (Nat.div_lt_iff_lt_mul h2D_pos).mpr hlt2
      omega
    · rw [ite_eq_right h5]
      have hlt1 : (2 * digitVal c9 + 10) * P ≤ 18 * P := Nat.mul_le_mul_right P (by omega)
      rw [Nat.div_eq_of_lt (by omega), Nat.add_zero]

/-- **Accuracy of `quantity.Nearest`: rounding goes to the nearest hundred-millionth and never
moves by more than half a unit (`1/2 × 10^-8`), with exact halves going away from zero.** -/
theorem nearestQuantity_accurate (neg : Bool) (whole frac0 : List Char)
    (hf : allDigits frac0 = true) (hgt : qtyPlaces < frac0.length) :
    let exactMag : Nat := digitsToNat whole * 10 ^ frac0.length + digitsToNat frac0
    let exact : Int := if neg then -(exactMag : Int) else (exactMag : Int)
    let den : Nat := 10 ^ (frac0.length - qtyPlaces)
    let roundedMag : Nat :=
      if ((frac0[qtyPlaces]?).map digitVal |>.getD 0) ≥ 5 then
        digitsToNat whole * qtyOne + digitsToNat (frac0.take qtyPlaces) + 1
      else digitsToNat whole * qtyOne + digitsToNat (frac0.take qtyPlaces)
    let res : Int := if neg then -(roundedMag : Int) else (roundedMag : Int)
    res = CashFlux.round exact den ∧
    2 * (res * den - exact) ≤ den ∧
    -(den : Int) ≤ 2 * (res * den - exact) := by
  have heq := digit9_eq_roundNat (digitsToNat whole) frac0 hf hgt
  have hden_pos : 0 < 10 ^ (frac0.length - qtyPlaces) := Nat.pow_pos (by omega)
  let exactMag : Nat := digitsToNat whole * 10 ^ frac0.length + digitsToNat frac0
  let den : Nat := 10 ^ (frac0.length - qtyPlaces)
  let roundedMag : Nat :=
    if ((frac0[qtyPlaces]?).map digitVal |>.getD 0) ≥ 5 then
      digitsToNat whole * qtyOne + digitsToNat (frac0.take qtyPlaces) + 1
    else digitsToNat whole * qtyOne + digitsToNat (frac0.take qtyPlaces)
  have hrm : roundedMag = CashFlux.roundNat exactMag den := heq
  have hres : (if neg then -(roundedMag : Int) else (roundedMag : Int)) =
      CashFlux.round (if neg then -(exactMag : Int) else (exactMag : Int)) den := by
    rw [hrm]; unfold CashFlux.round
    cases neg
    · simp only [Bool.false_eq_true, ↓reduceIte, Int.natAbs_natCast]
      rw [ite_eq_right (by omega)]
    · simp only [↓reduceIte, Int.natAbs_neg, Int.natAbs_natCast]
      by_cases hz : exactMag = 0
      · rw [hz]
        have hr0 : CashFlux.roundNat 0 den = 0 := by unfold CashFlux.roundNat; exact Nat.div_eq_of_lt (by omega)
        simp [hr0]
      · rw [ite_eq_left (by omega)]
  refine ⟨hres, ?_⟩
  have hacc := CashFlux.round_accurate (if neg then -(exactMag : Int) else (exactMag : Int)) den hden_pos
  rw [← hres] at hacc
  exact hacc

/-- **Accuracy of `quantity.Decimal.Minor`: never moves by more than half a minor unit.** -/
theorem quantityMinor_accurate (q : Int) (d : Nat) {m : Int}
    (hm : quantityMinor q d = some m) :
    2 * (m * qtyOne - q * ((10 ^ d : Nat) : Int)) ≤ qtyOne ∧
    -(qtyOne : Int) ≤ 2 * (m * qtyOne - q * ((10 ^ d : Nat) : Int)) := by
  simp only [quantityMinor] at hm
  split at hm; · contradiction
  split at hm
  · injection hm with hmeq; subst hmeq
    exact CashFlux.round_accurate _ qtyOne (by decide)
  · contradiction

/-- **Symmetry of `quantity.Decimal.Minor`.** -/
theorem quantityMinor_neg (q : Int) (d : Nat) (hd : d ≤ qtyPlaces)
    (hfit : fits64 (CashFlux.round (q * ((10 ^ d : Nat) : Int)) qtyOne) = true)
    (hfitNeg : fits64 (-(CashFlux.round (q * ((10 ^ d : Nat) : Int)) qtyOne)) = true) :
    quantityMinor (-q) d = (quantityMinor q d).map (- ·) := by
  simp only [quantityMinor, show ¬ d > qtyPlaces by omega, ↓reduceIte, Int.neg_mul,
    CashFlux.round_neg, hfit, hfitNeg, Option.map_some]

/-! ### 7. `currency`: ParseQuote -/

/-- Exact mirror of `money.Ungroup` (`internal/money/typed.go`): takes the commas between thousands
out of a number, and refuses commas in other places. -/
def ungroupTypedChars (cs : List Char) : Option (List Char) :=
  let (whole, frac, _) := splitFirst '.' cs
  let groups := splitAll ',' whole
  let first := dropWhileLeft isSignChar (groups.headD [])
  let misplaced :=
    frac.contains ',' ||
    (groups.length > 1 && (first.isEmpty || first.length > 3 || first.head? == some '0')) ||
    (groups.drop 1).any (fun g => g.length != 3)
  if misplaced then none
  else some (groups.flatten ++ if frac.isEmpty then [] else '.' :: frac)

/-- **The amount fields and the rate field take commas by one rule**: `money.ReadTyped` is
`money.Ungroup` followed by `money.ParseMinor`. -/
theorem readPageDecimalChars_ungroups (cs : List Char) (decimals : Nat) :
    readPageDecimalChars cs decimals = (ungroupTypedChars cs).bind (parseMinorChars · decimals) := by
  simp +zetaHave only [readPageDecimalChars, ungroupTypedChars]
  split <;> rfl

/-- Exact mirror of `currency.ParseQuote` (`internal/currency/quote.go`).
Returns `(num, den)` representing the exact positive fraction `num / den` (before GCD reduction). -/
def parseQuoteChars (cs : List Char) : Option (Nat × Nat) :=
  let trimmed := trimSpaceChars cs
  if (splitAll ',' trimmed).length == 2 && !trimmed.contains '.' then none
  else
    match ungroupTypedChars trimmed with
    | none => none
    | some plain =>
      let (whole, decs, _) := splitFirst '.' plain
      if (whole.isEmpty && decs.isEmpty) || !allDigits whole || !allDigits decs then none
      else
        let sigWhole := dropWhileLeft (· == '0') whole
        let sigDecs := dropWhileRight (· == '0') decs
        if sigWhole.length > quoteDigits || sigDecs.length > quoteDigits then none
        else
          let num := digitsToNat sigWhole * 10 ^ sigDecs.length + digitsToNat sigDecs
          let den := 10 ^ sigDecs.length
          if num == 0 then none else some (num, den)

def parseQuote (s : String) : Option (Nat × Nat) := parseQuoteChars s.toList

/-- **`currency.ParseQuote` always returns a strictly positive exact fraction.** -/
theorem parseQuote_positive {s : String} {num den : Nat} (h : parseQuote s = some (num, den)) :
    0 < num ∧ 0 < den := by
  simp +zetaHave only [parseQuote, parseQuoteChars] at h
  split at h; · contradiction
  split at h; · contradiction
  rename_i plain _
  generalize splitFirst '.' plain = wf at h
  rcases wf with ⟨whole, decs, _⟩
  dsimp only at h
  split at h; · contradiction
  split at h; · contradiction
  split at h; · contradiction
  rename_i hnz
  injection h with hp
  injection hp with hnum hden
  have h1 : num ≠ 0 := by
    intro h0; rw [h0] at hnum; exact hnz (beq_iff_eq.mpr hnum)
  have hpow : 0 < 10 ^ (dropWhileRight (· == '0') decs).length := Nat.pow_pos (by omega)
  exact ⟨by omega, by rw [← hden]; exact hpow⟩

private theorem mem_splitFirst (sep : Char) (cs : List Char) {c : Char} (hc : c ∈ cs) :
    c = sep ∨ c ∈ (splitFirst sep cs).1 ∨ c ∈ (splitFirst sep cs).2.1 := by
  induction cs with
  | nil => simp at hc
  | cons x xs ih =>
    simp only [splitFirst]
    by_cases hx : (x == sep) = true
    · rw [ite_eq_left hx]
      rcases List.mem_cons.mp hc with rfl | h
      · exact Or.inl (beq_iff_eq.mp hx)
      · exact Or.inr (Or.inr h)
    · rw [ite_eq_right hx]
      rcases List.mem_cons.mp hc with rfl | h
      · exact Or.inr (Or.inl (by simp))
      · rcases ih h with h | h | h
        · exact Or.inl h
        · exact Or.inr (Or.inl (by simp [h]))
        · exact Or.inr (Or.inr h)

private theorem mem_splitAllGo (sep : Char) (acc cs : List Char) {c : Char} (hc : c ∈ acc ∨ c ∈ cs) :
    c = sep ∨ c ∈ (splitAllGo sep acc cs).flatten := by
  induction cs generalizing acc with
  | nil =>
    rcases hc with h | h
    · exact Or.inr (by simp [splitAllGo, h])
    · simp at h
  | cons x xs ih =>
    simp only [splitAllGo]
    by_cases hx : (x == sep) = true
    · rw [ite_eq_left hx]
      rcases hc with h | h
      · exact Or.inr (by simp [h])
      · rcases List.mem_cons.mp h with rfl | h
        · exact Or.inl (beq_iff_eq.mp hx)
        · rcases ih [] (Or.inr h) with h | h
          · exact Or.inl h
          · exact Or.inr (by simp only [List.flatten_cons, List.mem_append]; exact Or.inr h)
    · rw [ite_eq_right hx]
      apply ih
      rcases hc with h | h
      · exact Or.inl (by simp [h])
      · rcases List.mem_cons.mp h with rfl | h
        · exact Or.inl (by simp)
        · exact Or.inr h

/-- What `ungroupTypedChars` takes out of a number is commas and nothing else. -/
private theorem mem_ungroup {cs plain : List Char} (h : ungroupTypedChars cs = some plain) {c : Char} (hc : c ∈ cs) :
    c = '.' ∨ c = ',' ∨ c ∈ plain := by
  simp +zetaHave only [ungroupTypedChars] at h
  split at h; · contradiction
  injection h with h
  subst h
  rcases mem_splitFirst '.' cs hc with h | h | h
  · exact Or.inl h
  · rcases mem_splitAllGo ',' [] _ (Or.inr h) with h | h
    · exact Or.inr (Or.inl h)
    · exact Or.inr (Or.inr (by simp only [splitAll, List.mem_append]; exact Or.inl h))
  · refine Or.inr (Or.inr ?_)
    cases hf : (splitFirst '.' cs).2.1 with
    | nil => rw [hf] at h; simp at h
    | cons x xs => rw [hf] at h; simp only [List.isEmpty_cons, Bool.false_eq_true, ↓reduceIte, List.mem_append, List.mem_cons] at h ⊢; exact Or.inr (Or.inr h)

/-- **A rate has nothing in it but digits, commas and points.** So a space inside it is refused, wherever
it stands (`"1,2 34"`, `"1.2 34"`, `"1 234.5"`), and so are signs, letters and the sign of a currency. -/
theorem parseQuote_only_digits_and_separators {cs : List Char} {r : Nat × Nat}
    (h : parseQuoteChars cs = some r) :
    ∀ c ∈ trimSpaceChars cs, isAsciiDigit c = true ∨ c = ',' ∨ c = '.' := by
  intro c hc
  simp +zetaHave only [parseQuoteChars] at h
  split at h; · contradiction
  split at h; · contradiction
  rename_i plain hplain
  have hparts := fun hm => mem_splitFirst '.' plain (c := c) hm
  generalize splitFirst '.' plain = wf at h hparts
  rcases wf with ⟨whole, decs, _⟩
  dsimp only at h hparts
  split at h; · contradiction
  rename_i hdig
  simp only [Bool.or_eq_true, Bool.and_eq_true, Bool.not_eq_true', not_or, Bool.not_eq_false] at hdig
  rcases mem_ungroup hplain hc with h1 | h1 | h1
  · exact Or.inr (Or.inr h1)
  · exact Or.inr (Or.inl h1)
  · rcases hparts h1 with h2 | h2 | h2
    · exact Or.inr (Or.inr h2)
    · exact Or.inl (allDigits_mem hdig.1.2 h2)
    · exact Or.inl (allDigits_mem hdig.2 h2)

/-- **A single comma without a point is always refused by `currency.ParseQuote`**, whatever stands
around it. `"1,08"` is refused as in every amount field, and `"1,234"` because it could be 1.234,
a thousand times less. -/
theorem parseQuote_refuses_single_comma (cs w d : List Char)
    (hcs : trimSpaceChars cs = w ++ ',' :: d)
    (hw : ∀ c ∈ w, c ≠ ',' ∧ c ≠ '.') (hd : ∀ c ∈ d, c ≠ ',' ∧ c ≠ '.') :
    parseQuoteChars cs = none := by
  have hsplit : splitAll ',' (w ++ ',' :: d) = [w, d] := by
    unfold splitAll
    have hrest : splitAllGo ',' [] d = [d] := by
      simpa [splitAll] using splitAllGo_digits ',' [] d (fun c hc => (hd c hc).1)
    simpa [hrest] using splitAllGo_append_sep ',' [] w d (fun c hc => (hw c hc).1)
  have hpoint : (w ++ ',' :: d).contains '.' = false := by
    rw [List.contains_eq_any_beq, List.any_eq_false]
    intro c hc
    simp only [List.mem_append, List.mem_cons] at hc
    rcases hc with h | rfl | h
    · simpa using Ne.symm (hw c h).2
    · decide
    · simpa using Ne.symm (hd c h).2
  simp +zetaHave only [parseQuoteChars, hcs, hsplit, hpoint]
  exact ite_eq_left (by simp)

/-- Concrete checks of `currency.ParseQuote`: what an amount field refuses, a rate refuses. -/
theorem parseQuote_examples :
    parseQuote "1,2 34" = none ∧
      parseQuote "1.2 34" = none ∧
      parseQuote "1 234.5" = none ∧
      parseQuote "1,08" = none ∧
      parseQuote "1,234" = none ∧
      parseQuote "1.234,50" = none ∧
      parseQuote "1,234.5" = some (12345, 10) ∧
      parseQuote " 1.08 " = some (108, 100) := by decide

end CashFlux.ReadNumbers
