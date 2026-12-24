/-
SPDX-License-Identifier: MIT

Saving towards an amount in an account with a yield. A yield (APY) says how much a balance grows in
a whole year, so a month's growth is its twelfth root, and not a twelfth of it.
Go: money.Rate.Root and goalinterest.Project.
-/
import CashFlux.Retirement

namespace CashFlux.SavingGrowth

open CashFlux.Retirement

/-- Finds a root bit by bit, from the highest one down. -/
def bits (n size : Nat) : Nat → Nat → Nat
  | 0, found => found
  | k + 1, found => bits n size k (if (found + 2 ^ k) ^ n ≤ size then found + 2 ^ k else found)

/-- The largest whole number whose nth power is not above `size`. -/
def root (n size : Nat) : Nat := bits n size (size.log2 + 1) 0

theorem bits_bounds (n size : Nat) :
    ∀ k found, found ^ n ≤ size → size < (found + 2 ^ k) ^ n →
      bits n size k found ^ n ≤ size ∧ size < (bits n size k found + 1) ^ n := by
  intro k
  induction k with
  | zero => intro f h1 h2; exact ⟨h1, by simpa [bits] using h2⟩
  | succ k ih =>
    intro f h1 h2
    unfold bits
    split
    · rename_i h
      refine ih _ h ?_
      have : f + 2 ^ k + 2 ^ k = f + 2 ^ (k + 1) := by rw [Nat.pow_succ]; omega
      rwa [this]
    · rename_i h
      exact ih _ h1 (Nat.lt_of_not_le h)

/-- **The root is the right one**: its power fits, and the power of the next number does not. -/
theorem root_bounds (n size : Nat) (hn : 0 < n) : root n size ^ n ≤ size ∧ size < (root n size + 1) ^ n := by
  refine bits_bounds n size _ 0 ?_ ?_
  · rw [Nat.zero_pow hn]; exact Nat.zero_le _
  · rw [Nat.zero_add]
    exact Nat.lt_of_lt_of_le Nat.lt_log2_self (Nat.le_self_pow (by omega) _)

/-- What a balance is multiplied by in a month, in units of `1 / unit`, when it is multiplied by
`num / den` in a year. -/
def monthly (unit num den : Nat) : Nat := root 12 (num * unit ^ 12 / den)

/-- **Twelve months give the yearly yield**, and not more: the factor of a year is reached from
below, and one more unit in the monthly factor would be above it. With 10^30 as the unit this is
far less than a cent on any balance. -/
theorem twelve_months (unit num den : Nat) (hd : 0 < den) :
    monthly unit num den ^ 12 * den ≤ num * unit ^ 12 ∧
      num * unit ^ 12 < (monthly unit num den + 1) ^ 12 * den := by
  obtain ⟨a, b⟩ := root_bounds 12 (num * unit ^ 12 / den) (by decide)
  exact ⟨(Nat.le_div_iff_mul_le hd).mp a, (Nat.div_lt_iff_lt_mul hd).mp b⟩

/-- **A yield of zero changes nothing.** -/
theorem monthly_zero (unit den : Nat) (hd : 0 < den) : monthly unit den den = unit := by
  obtain ⟨a, b⟩ := twelve_months unit den den hd
  have a' : monthly unit den den ^ 12 ≤ unit ^ 12 := Nat.le_of_mul_le_mul_left (by rwa [Nat.mul_comm] at a) hd
  have b' : unit ^ 12 < (monthly unit den den + 1) ^ 12 := by
    rw [Nat.mul_comm] at b; exact Nat.lt_of_mul_lt_mul_right b
  have lo := (Nat.pow_le_pow_iff_left (by decide)).mp a'
  have hi := (Nat.pow_lt_pow_iff_left (by decide)).mp b'
  omega

/-- The balance some months from now. The first amount is saved this month; after that every month
adds its interest and then the next amount. -/
def balance (num : Int) (den : Nat) (contribution start : Int) (months : Nat) : Int :=
  saved num den contribution (start + contribution) months

/-- The interest of the months so far. -/
def interest (num : Int) (den : Nat) (contribution start : Int) : Nat → Int
  | 0 => 0
  | n + 1 => interest num den contribution start n +
      (convert num den (balance num den contribution start n) - balance num den contribution start n)

/-- **The parts make the whole.** The balance is what was there, every amount that was saved and
the interest, to the cent. -/
theorem balance_ties_out (num : Int) (den : Nat) (contribution start : Int) (months : Nat) :
    balance num den contribution start months =
      start + contribution * (months + 1) + interest num den contribution start months := by
  induction months with
  | zero => simp [balance, saved, interest]
  | succ n ih =>
    have step : balance num den contribution start (n + 1) =
        convert num den (balance num den contribution start n) + contribution := rfl
    have : contribution * ((n + 1 : Nat) + 1 : Int) = contribution * (n + 1) + contribution := by grind
    rw [step, interest, this]
    omega

/-- A growing balance grows: a factor of one or more never takes anything away. -/
theorem convert_grows (num : Int) (den : Nat) (hd : 0 < den) (h : (den : Int) ≤ num) (amount : Int)
    (ha : 0 ≤ amount) : amount ≤ convert num den amount := by
  have := round_mono den (Int.mul_le_mul_of_nonneg_left h ha)
  rwa [round_exact amount den hd] at this

/-- **Interest never makes a goal later.** At any month the balance is at least what saving alone
would have brought. -/
theorem never_later (num : Int) (den : Nat) (hd : 0 < den) (h : (den : Int) ≤ num)
    (contribution start : Int) (hc : 0 ≤ contribution) (hs : 0 ≤ start) (months : Nat) :
    start + contribution * (months + 1) ≤ balance num den contribution start months := by
  have both : 0 ≤ balance num den contribution start months ∧
      start + contribution * (months + 1) ≤ balance num den contribution start months := by
    induction months with
    | zero => simp [balance, saved]; omega
    | succ n ih =>
      have step : balance num den contribution start (n + 1) =
          convert num den (balance num den contribution start n) + contribution := rfl
      have g := convert_grows num den hd h _ ih.1
      have : contribution * ((n + 1 : Nat) + 1 : Int) = contribution * (n + 1) + contribution := by grind
      rw [step, this]
      omega
  exact both.2

/-- Looks for the first month whose balance reaches the target, and returns it with that balance and
its interest. The balance and the interest are carried along, as the Go does. -/
def search (num : Int) (den : Nat) (contribution target : Int) : Nat → Nat → Int → Int → Option (Nat × Int × Int)
  | 0, _, _, _ => none
  | fuel + 1, month, now, earned =>
    if target ≤ now then some (month, now, earned)
    else search num den contribution target fuel (month + 1) (convert num den now + contribution)
      (earned + (convert num den now - now))

/-- **The month that is named is the first one that reaches the target**, and its balance and
interest are the ones above. -/
theorem search_first (num : Int) (den : Nat) (contribution start target : Int) (fuel : Nat) :
    ∀ from' month last earned,
      search num den contribution target fuel from' (balance num den contribution start from')
        (interest num den contribution start from') = some (month, last, earned) →
      last = balance num den contribution start month ∧ earned = interest num den contribution start month ∧
        target ≤ last ∧ ∀ m, from' ≤ m → m < month → balance num den contribution start m < target := by
  induction fuel with
  | zero => intro f m l e h; simp [search] at h
  | succ n ih =>
    intro f m l e h
    unfold search at h
    split at h
    · rename_i there
      simp only [Option.some.injEq, Prod.mk.injEq] at h
      obtain ⟨rfl, rfl, rfl⟩ := h
      exact ⟨rfl, rfl, there, fun m h1 h2 => by omega⟩
    · rename_i short
      obtain ⟨a, b, c, d⟩ := ih (f + 1) m l e h
      refine ⟨a, b, c, fun k h1 h2 => ?_⟩
      by_cases hk : k = f
      · subst hk; omega
      · exact d k (by omega) h2

/-- **"Never" is only said when no month within the limit reaches it.** -/
theorem search_none (num : Int) (den : Nat) (contribution start target : Int) (fuel : Nat) :
    ∀ from', search num den contribution target fuel from' (balance num den contribution start from')
        (interest num den contribution start from') = none →
      ∀ m, from' ≤ m → m < from' + fuel → balance num den contribution start m < target := by
  induction fuel with
  | zero => intro f _ m h1 h2; omega
  | succ n ih =>
    intro f h m h1 h2
    unfold search at h
    split at h
    · simp at h
    · rename_i short
      by_cases hm : m = f
      · subst hm; omega
      · exact ih (f + 1) h m (by omega) (by omega)

end CashFlux.SavingGrowth
