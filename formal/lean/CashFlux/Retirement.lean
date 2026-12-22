/-
SPDX-License-Identifier: MIT

Living on a balance: every year its spending is taken out first and what is left grows.
Go: retirement.RunDrawdown and retirement.YearsToFI.
-/
import CashFlux.Conversion

namespace CashFlux.Retirement

/-- What today's `amount` costs after some years, when prices are multiplied by `num / den` a year. -/
def inYear (num den : Nat) (amount : Int) (years : Nat) : Int := convert (num ^ years : Nat) (den ^ years) amount

/-- What that year's `amount` is worth in today's money. -/
def inToday (num den : Nat) (amount : Int) (years : Nat) : Int := convert (den ^ years : Nat) (num ^ years) amount

/-- How it ends: the years paid for in full, what was withdrawn in them, what the balance earned,
and what is left after them. `left` is what an unpaid year finds. -/
structure End where
  years : Nat
  withdrawn : Int
  earned : Int
  left : Int
  deriving DecidableEq, Repr

/-- Spends a balance on the years in the list. `grow` is what a year does with the balance after its
spending. -/
def spend (grow : Int → Int) : Int → List Int → End
  | balance, [] => ⟨0, 0, 0, balance⟩
  | balance, want :: later =>
    if balance < want then ⟨0, 0, 0, balance⟩
    else
      let rest := spend grow (grow (balance - want)) later
      ⟨rest.years + 1, rest.withdrawn + want, rest.earned + (grow (balance - want) - (balance - want)), rest.left⟩

/-- **Nothing appears or disappears.** The balance and what it earned are what was withdrawn and
what is left. -/
theorem spend_ties_out (grow : Int → Int) (wants : List Int) :
    ∀ balance, balance + (spend grow balance wants).earned =
      (spend grow balance wants).withdrawn + (spend grow balance wants).left := by
  induction wants with
  | nil => intro b; simp [spend]
  | cons w later ih =>
    intro b
    unfold spend
    split
    · simp
    · have := ih (grow (b - w)); simp only; omega

/-- **A year counts only when it was paid for in full.** What was withdrawn is the whole spending
of the years that count, to the cent. -/
theorem spend_pays_in_full (grow : Int → Int) (wants : List Int) :
    ∀ balance, (spend grow balance wants).withdrawn = (wants.take (spend grow balance wants).years).sum := by
  induction wants with
  | nil => intro b; simp [spend]
  | cons w later ih =>
    intro b
    unfold spend
    split
    · simp
    · have := ih (grow (b - w)); simp only [List.take_succ_cons, List.sum_cons]; omega

/-- **The balance never goes below zero** while growth does not turn savings into a debt. -/
theorem spend_never_negative (grow : Int → Int) (hg : ∀ b, 0 ≤ b → 0 ≤ grow b) (wants : List Int) :
    ∀ balance, 0 ≤ balance → 0 ≤ (spend grow balance wants).left := by
  induction wants with
  | nil => intro b hb; simpa [spend]
  | cons w later ih =>
    intro b hb
    unfold spend
    split
    · exact hb
    · exact ih _ (hg _ (by omega))

theorem spend_years_le (grow : Int → Int) (wants : List Int) :
    ∀ balance, (spend grow balance wants).years ≤ wants.length := by
  induction wants with
  | nil => intro b; simp [spend]
  | cons w later ih =>
    intro b
    unfold spend
    split
    · simp
    · have := ih (grow (b - w)); simp only [List.length_cons]; omega

/-- **The year after the last one that counts could not be paid.** So the money is never said to run
out while it covers another year. -/
theorem spend_stops_only_when_short (grow : Int → Int) (wants : List Int) :
    ∀ balance want, wants[(spend grow balance wants).years]? = some want →
      (spend grow balance wants).left < want := by
  induction wants with
  | nil => intro b w h; simp at h
  | cons v later ih =>
    intro b w h
    unfold spend at h ⊢
    split
    · rename_i short
      simp only [short, ite_true, List.getElem?_cons_zero, Option.some.injEq] at h
      simp only; omega
    · rename_i short
      simp only [short, ite_false, List.getElem?_cons_succ] at h
      exact ih _ _ h

/-- **Without growth and inflation the money lasts as many years as the spending fits into it**, and
the year that spends the last cent counts. -/
theorem spend_flat (want : Nat) (hw : 0 < want) (horizon : Nat) :
    ∀ balance : Nat, (spend id balance (List.replicate horizon (want : Int))).years = min horizon (balance / want) := by
  induction horizon with
  | zero => intro b; simp [spend]
  | succ n ih =>
    intro b
    simp only [List.replicate_succ, spend]
    split
    · rename_i short
      have : b / want = 0 := Nat.div_eq_of_lt (by omega)
      simp [this]
    · rename_i enough
      have hle : want ≤ b := by omega
      have cast : (b : Int) - (want : Int) = ((b - want : Nat) : Int) := by omega
      have step := Nat.div_eq_sub_div hw hle
      simp only [id, cast, ih (b - want)]
      omega

/-- The spending of each year: prices rise from today on, not from the first year of spending. -/
def wants (num den : Nat) (today : Int) (until' horizon : Nat) : List Int :=
  (List.range horizon).map fun i => inYear num den today (until' + i)

/-- **The first withdrawal buys what the amount buys today.** -/
theorem first_want (num den : Nat) (today : Int) (until' horizon : Nat) (h : 0 < horizon) :
    (wants num den today until' horizon)[0]? = some (inYear num den today until') := by
  simp [wants, h]

/-- A year of saving. -/
def save (num : Int) (den : Nat) (contribution balance : Int) : Int := convert num den balance + contribution

/-- The balance after some years of saving. -/
def saved (num : Int) (den : Nat) (contribution start : Int) : Nat → Int
  | 0 => start
  | n + 1 => save num den contribution (saved num den contribution start n)

/-- The first year from `year` on, at most `fuel` years away, whose balance reaches the target. -/
def reach (balance target : Nat → Int) : Nat → Nat → Option Nat
  | 0, _ => none
  | fuel + 1, year => if target year ≤ balance year then some year else reach balance target fuel (year + 1)

/-- **The year that is named is the first one that reaches the target.** -/
theorem reach_first (balance target : Nat → Int) (fuel : Nat) :
    ∀ start year, reach balance target fuel start = some year →
      target year ≤ balance year ∧ start ≤ year ∧ ∀ y, start ≤ y → y < year → balance y < target y := by
  induction fuel with
  | zero => intro s y h; simp [reach] at h
  | succ n ih =>
    intro s y h
    unfold reach at h
    split at h
    · rename_i there
      cases h
      exact ⟨there, Nat.le_refl _, fun z h1 h2 => by omega⟩
    · rename_i short
      obtain ⟨a, b, c⟩ := ih _ _ h
      refine ⟨a, by omega, fun z h1 h2 => ?_⟩
      by_cases hz : z = s
      · subst hz; omega
      · exact c z (by omega) h2

/-- **"Never" is only said when no year within the horizon reaches it.** -/
theorem reach_none (balance target : Nat → Int) (fuel : Nat) :
    ∀ start, reach balance target fuel start = none → ∀ y, start ≤ y → y < start + fuel → balance y < target y := by
  induction fuel with
  | zero => intro s _ y h1 h2; omega
  | succ n ih =>
    intro s h y h1 h2
    unfold reach at h
    split at h
    · simp at h
    · rename_i short
      by_cases hz : y = s
      · subst hz; omega
      · exact ih _ h y (by omega) (by omega)

end CashFlux.Retirement
