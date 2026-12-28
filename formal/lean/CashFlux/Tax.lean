/-
SPDX-License-Identifier: MIT

What to send of this year's tax, and by when. Go: internal/esttax, For.

The tax of the year is the income so far, scaled to all days of the year, at the household's own rate.
Nine tenths of it avoid a penalty, and so does a share of last year's tax. The smaller of the two is the
target, and a quarter of it is due on each of the four dates.
-/
import CashFlux.Rounding

namespace CashFlux.Tax

/-- The tax of the whole year: `net` so far, after `passed` of `days` days, at `num / den`. -/
def year (net : Nat) (days passed num den : Nat) : Nat := roundNat (net * days * num) (passed * den)

/-- The amount that avoids a penalty: `percent` of last year's tax. -/
def safe (last percent : Nat) : Nat := roundNat (last * percent) 100

/-- The part of this year's tax that avoids a penalty. -/
def enough (tax : Nat) : Nat := roundNat (tax * 90) 100

/-- What to send for the year. Last year's tax may be unknown. -/
def target (tax : Nat) : Option Nat → Nat
  | none => enough tax
  | some s => min (enough tax) s

/-- What should have been sent by date `k` of four. -/
def by_date (goal k : Nat) : Nat := roundNat (goal * k) 4

/-- What is left to send by date `k`. Negative when more was sent. -/
def due (goal k sent : Nat) : Int := (by_date goal k : Int) - sent

/-- What avoids a penalty is never more than the tax itself. -/
theorem enough_le (tax : Nat) : enough tax ≤ tax := by unfold enough roundNat; omega

/-- **Nobody is asked for more than the tax of the year, or than what is safe**, and what is asked for
is one of the two amounts that avoid a penalty. -/
theorem target_least (tax s : Nat) :
    target tax (some s) ≤ tax ∧ target tax (some s) ≤ s ∧
    (target tax (some s) = enough tax ∨ target tax (some s) = s) := by
  have := enough_le tax
  simp only [target]; omega

/-- **On the last date the whole target is due**, to the cent. -/
theorem last_is_all (goal : Nat) : by_date goal 4 = goal := by
  unfold by_date roundNat; omega

/-- **Nobody is asked for more than the target**, on any of the dates. -/
theorem by_date_le (goal k : Nat) (h : k ≤ 4) : by_date goal k ≤ goal := by
  have : goal * k ≤ goal * 4 := Nat.mul_le_mul_left goal h
  unfold by_date roundNat; omega

/-- **The dates only add.** What is due by one of them never drops at the next. -/
theorem by_date_mono (goal k : Nat) : by_date goal k ≤ by_date goal (k + 1) := by
  have : goal * k ≤ goal * (k + 1) := Nat.mul_le_mul_left goal (by omega)
  unfold by_date roundNat; omega

/-- **Sending what is due settles the date**, whatever was sent before. -/
theorem due_settles (goal k sent : Nat) : (sent : Int) + due goal k sent = by_date goal k := by
  unfold due; omega

/-- **Once the year is over nothing is projected**: the tax is the rate on what came in. -/
theorem year_over (net days num den : Nat) (hd : 0 < days) :
    year net days days num den = roundNat (net * num) den := by
  unfold year roundNat
  rw [show 2 * (net * days * num) + days * den = days * (2 * (net * num) + den) by
        rw [Nat.mul_add, Nat.mul_right_comm net days num, Nat.mul_comm (net * num) days]
        rw [← Nat.mul_assoc 2 days, Nat.mul_comm 2 days, Nat.mul_assoc]]
  rw [show 2 * (days * den) = days * (2 * den) by rw [Nat.mul_left_comm]]
  exact Nat.mul_div_mul_left _ _ hd

/-! ### Capital-gains holding period (Go: internal/holdings, HeldLong)

Shares bought on `bought` and sold on `sold` are long-term iff `sold` is strictly after the
one-year anniversary of `bought` (IRS Publication 550):
- For February 29, the one-year anniversary is February 28 of the next year, so March 1 is long-term.
- For every other date `(y, m, d)`, the one-year anniversary is `(y + 1, m, d)`. -/

/-- A calendar date `(year, month, day)`. -/
structure CalendarDay where
  year : Nat
  month : Nat
  day : Nat
deriving Repr, DecidableEq

/-- Lexicographic strict order on calendar dates: `a` is strictly after `b`. -/
def CalendarDay.after (a b : CalendarDay) : Bool :=
  if a.year > b.year then true
  else if a.year < b.year then false
  else if a.month > b.month then true
  else if a.month < b.month then false
  else decide (a.day > b.day)

/-- `CalendarDay.after` as a proposition. -/
def CalendarDay.After (a b : CalendarDay) : Prop :=
  b.year < a.year ∨
    (a.year = b.year ∧ (b.month < a.month ∨ (a.month = b.month ∧ b.day < a.day)))

theorem CalendarDay.after_iff (a b : CalendarDay) :
    a.after b = true ↔ a.After b := by
  unfold CalendarDay.after CalendarDay.After
  by_cases h1 : a.year > b.year
  · rw [ite_eq_left h1]
    exact ⟨fun _ => Or.inl h1, fun _ => rfl⟩
  · rw [ite_eq_right h1]
    by_cases h2 : a.year < b.year
    · rw [ite_eq_left h2]
      constructor
      · intro h; cases h
      · intro h
        rcases h with h | ⟨heq, _⟩ <;> omega
    · rw [ite_eq_right h2]
      have hy : a.year = b.year := by omega
      by_cases h3 : a.month > b.month
      · rw [ite_eq_left h3]
        exact ⟨fun _ => Or.inr ⟨hy, Or.inl h3⟩, fun _ => rfl⟩
      · rw [ite_eq_right h3]
        by_cases h4 : a.month < b.month
        · rw [ite_eq_left h4]
          constructor
          · intro h; cases h
          · intro h
            rcases h with h | ⟨_, h | ⟨hm, _⟩⟩ <;> omega
        · rw [ite_eq_right h4]
          have hm : a.month = b.month := by omega
          simp only [decide_eq_true_eq]
          constructor
          · intro hd; exact Or.inr ⟨hy, Or.inr ⟨hm, hd⟩⟩
          · intro h
            rcases h with h | ⟨_, h | ⟨_, hd⟩⟩ <;> omega

theorem CalendarDay.After_trans {a b c : CalendarDay} (hab : a.After b) (hbc : b.After c) :
    a.After c := by
  unfold CalendarDay.After at *
  by_cases hy : c.year < a.year
  · exact Or.inl hy
  · have hya : a.year = c.year := by
      rcases hab with h1 | ⟨h1, _⟩ <;> rcases hbc with h2 | ⟨h2, _⟩ <;> omega
    have hyb : a.year = b.year ∧ b.year = c.year := by
      rcases hab with h1 | ⟨h1, _⟩ <;> rcases hbc with h2 | ⟨h2, _⟩ <;> omega
    have hmab : b.month < a.month ∨ (a.month = b.month ∧ b.day < a.day) := by
      rcases hab with h1 | ⟨_, h1⟩
      · omega
      · exact h1
    have hmbc : c.month < b.month ∨ (b.month = c.month ∧ c.day < b.day) := by
      rcases hbc with h2 | ⟨_, h2⟩
      · omega
      · exact h2
    refine Or.inr ⟨hya, ?_⟩
    by_cases hm : c.month < a.month
    · exact Or.inl hm
    · have hma : a.month = c.month := by
        rcases hmab with h1 | ⟨h1, _⟩ <;> rcases hmbc with h2 | ⟨h2, _⟩ <;> omega
      have hmb : a.month = b.month ∧ b.month = c.month := by
        rcases hmab with h1 | ⟨h1, _⟩ <;> rcases hmbc with h2 | ⟨h2, _⟩ <;> omega
      have hdab : b.day < a.day := by
        rcases hmab with h1 | ⟨_, h1⟩
        · omega
        · exact h1
      have hdbc : c.day < b.day := by
        rcases hmbc with h2 | ⟨_, h2⟩
        · omega
        · exact h2
      exact Or.inr ⟨hma, by omega⟩

/-- Whether a year has a February 29. -/
def isLeapYear (y : Nat) : Bool :=
  (y % 4 == 0 && y % 100 != 0) || y % 400 == 0

/-- The last day of February. In every other month it is the same each year. -/
def lastOfFebruary (y : Nat) : Nat := if isLeapYear y then 29 else 28

/-- The one-year anniversary of `bought` (the last day that is still short-term).
Shares bought on the last day of a month are held for more than a year from the first day of the
thirteenth month after (Revenue Ruling 66-7), so for the last day of February it is the last day of the
next February, whether that is the 28th or the 29th. -/
def anniversary (bought : CalendarDay) : CalendarDay :=
  if bought.month = 2 ∧ bought.day = lastOfFebruary bought.year then
    ⟨bought.year + 1, 2, lastOfFebruary (bought.year + 1)⟩
  else
    ⟨bought.year + 1, bought.month, bought.day⟩

theorem anniversary_year (d : CalendarDay) : (anniversary d).year = d.year + 1 := by
  unfold anniversary; split <;> rfl

/-- `true` iff shares bought on `bought` and sold on `sold` were held strictly more than one
calendar year (long-term). -/
def heldLong (bought sold : CalendarDay) : Bool :=
  sold.after (anniversary bought)

/-- **One-year holding rule.** Shares are long-term iff sold strictly after the one-year anniversary. -/
theorem heldLong_iff (bought sold : CalendarDay) :
    heldLong bought sold = true ↔ sold.After (anniversary bought) :=
  CalendarDay.after_iff sold (anniversary bought)

/-- Selling on the day of purchase is short-term. -/
theorem heldLong_same_day_short (d : CalendarDay) : heldLong d d = false := by
  cases hc : heldLong d d with
  | false => rfl
  | true =>
    have ha := (heldLong_iff d d).mp hc
    unfold CalendarDay.After at ha
    rw [anniversary_year] at ha
    rcases ha with h | ⟨h, _⟩ <;> omega

/-- **Exact one-year anniversary is still short-term** ("a year or less"). -/
theorem heldLong_anniversary_short (bought : CalendarDay) :
    heldLong bought (anniversary bought) = false := by
  cases hc : heldLong bought (anniversary bought) with
  | false => rfl
  | true =>
    have ha := (heldLong_iff bought (anniversary bought)).mp hc
    unfold CalendarDay.After at ha
    rcases ha with h | ⟨_, h | ⟨_, h⟩⟩ <;> omega

/-- Selling the day after the one-year anniversary in the same month is long-term. -/
theorem heldLong_day_after_anniversary (bought : CalendarDay) :
    heldLong bought ⟨(anniversary bought).year, (anniversary bought).month, (anniversary bought).day + 1⟩ = true := by
  rw [heldLong_iff]
  exact Or.inr ⟨rfl, Or.inr ⟨rfl, Nat.lt_succ_self _⟩⟩

/-- **End-of-February rule.** Shares bought on the last day of February are short-term on the last day
of the next February and long-term from March 1. -/
theorem heldLong_end_of_february (y : Nat) :
    heldLong ⟨y, 2, lastOfFebruary y⟩ ⟨y + 1, 2, lastOfFebruary (y + 1)⟩ = false ∧
    heldLong ⟨y, 2, lastOfFebruary y⟩ ⟨y + 1, 3, 1⟩ = true := by
  have hann : anniversary ⟨y, 2, lastOfFebruary y⟩ = ⟨y + 1, 2, lastOfFebruary (y + 1)⟩ := by
    simp [anniversary]
  constructor
  · rw [← hann]
    exact heldLong_anniversary_short ⟨y, 2, lastOfFebruary y⟩
  · rw [heldLong_iff, hann]
    exact Or.inr ⟨rfl, Or.inl (by show 2 < 3; omega)⟩

/-- **Leap-day rule.** Shares bought on February 29 are short-term on February 28 of the next year
and long-term starting on March 1 of the next year. -/
theorem heldLong_feb29_boundary (y : Nat) (hleap : isLeapYear y = true) :
    heldLong ⟨y, 2, 29⟩ ⟨y + 1, 2, 28⟩ = false ∧ heldLong ⟨y, 2, 29⟩ ⟨y + 1, 3, 1⟩ = true := by
  have hnext : isLeapYear (y + 1) = false := by
    simp [isLeapYear] at hleap ⊢
    omega
  have h := heldLong_end_of_february y
  simpa [lastOfFebruary, hleap, hnext] using h

/-- **February 28 before a leap year.** Shares bought on February 28, the last of the month, are still
short-term on February 29 of the next year. -/
theorem heldLong_feb28_before_leap (y : Nat) (hleap : isLeapYear (y + 1) = true) :
    heldLong ⟨y, 2, 28⟩ ⟨y + 1, 2, 29⟩ = false ∧ heldLong ⟨y, 2, 28⟩ ⟨y + 1, 3, 1⟩ = true := by
  have hthis : isLeapYear y = false := by
    simp [isLeapYear] at hleap ⊢
    omega
  have h := heldLong_end_of_february y
  simpa [lastOfFebruary, hleap, hthis] using h

/-- **Regular anniversary boundary.** For any date other than the last of February, selling on
`(y + 1, m, d)` is short-term and selling on `(y + 1, m, d + 1)` is long-term. -/
theorem heldLong_regular_boundary (y m d : Nat) (h : ¬ (m = 2 ∧ d = lastOfFebruary y)) :
    heldLong ⟨y, m, d⟩ ⟨y + 1, m, d⟩ = false ∧ heldLong ⟨y, m, d⟩ ⟨y + 1, m, d + 1⟩ = true := by
  have hann : anniversary ⟨y, m, d⟩ = ⟨y + 1, m, d⟩ := by
    simp only [anniversary]
    exact ite_eq_right h
  constructor
  · rw [show heldLong ⟨y, m, d⟩ ⟨y + 1, m, d⟩ = heldLong ⟨y, m, d⟩ (anniversary ⟨y, m, d⟩) by rw [hann]]
    exact heldLong_anniversary_short ⟨y, m, d⟩
  · rw [heldLong_iff, hann]
    exact Or.inr ⟨rfl, Or.inr ⟨rfl, Nat.lt_succ_self d⟩⟩

/-- Shares sold in the same calendar year or earlier are never long-term. -/
theorem heldLong_le_year_short (bought sold : CalendarDay) (h : sold.year ≤ bought.year) :
    heldLong bought sold = false := by
  cases hc : heldLong bought sold with
  | false => rfl
  | true =>
    have ha := (heldLong_iff bought sold).mp hc
    unfold CalendarDay.After at ha
    rw [anniversary_year] at ha
    rcases ha with hy | ⟨hy, _⟩ <;> omega

/-- Shares sold at least two calendar years later are always long-term. -/
theorem heldLong_later_year_long (bought sold : CalendarDay) (h : bought.year + 2 ≤ sold.year) :
    heldLong bought sold = true := by
  rw [heldLong_iff]
  unfold CalendarDay.After
  rw [anniversary_year]
  exact Or.inl (by omega)

/-- **Monotonicity.** Holding longer never turns a long-term lot back into short-term. -/
theorem heldLong_mono (bought s1 s2 : CalendarDay) (h1 : heldLong bought s1 = true)
    (h12 : s2.after s1 = true) : heldLong bought s2 = true := by
  rw [heldLong_iff] at h1 ⊢
  exact CalendarDay.After_trans ((CalendarDay.after_iff s2 s1).mp h12) h1

/-! ### Annual net capital-loss deduction limit (Go: internal/capgains, DeductibleLossMinor)

Under IRC §1211(b), at most $3,000 (300,000 cents) of net capital loss is deductible against
ordinary income in one year, and half of it on the separate return of somebody who is married; the
remaining excess carries forward. -/

/-- The annual net capital-loss deduction limit in cents: $3,000, or $1,500 on a separate return. -/
def lossLimit (separate : Bool) : Nat := if separate then 150000 else 300000

/-- **Separate returns.** Two separate returns together deduct no more than one joint return. -/
theorem lossLimit_separate_half : lossLimit true + lossLimit true = lossLimit false := rfl

theorem lossLimit_pos (separate : Bool) : 0 < lossLimit separate := by
  cases separate <;> decide

/-- The magnitude of a net capital loss (0 when `net ≥ 0`, `-net` when `net < 0`). -/
def netLoss (net : Int) : Nat := if net < 0 then net.natAbs else 0

/-- Whether a deductible loss applies (USD household with a strictly negative net capital gain). -/
def hasDeductibleLoss (net : Int) (isUSD : Bool) : Bool :=
  if isUSD = true ∧ net < 0 then true else false

/-- The deductible capital loss for the current year, in cents. -/
def deductibleLoss (net : Int) (isUSD separate : Bool) : Nat :=
  if isUSD = true ∧ net < 0 then min net.natAbs (lossLimit separate) else 0

/-- The excess net capital loss carried forward to future years, in cents. -/
def carryforwardLoss (net : Int) (isUSD separate : Bool) : Nat :=
  if isUSD = true ∧ net < 0 then net.natAbs - min net.natAbs (lossLimit separate) else 0

/-- **Cap.** The deductible capital loss never exceeds the limit of the return. -/
theorem deductibleLoss_le_cap (net : Int) (isUSD separate : Bool) :
    deductibleLoss net isUSD separate ≤ lossLimit separate := by
  unfold deductibleLoss
  split <;> omega

/-- **Carryforward.** For a USD household, carryforward is the excess over the limit (0 when within cap). -/
theorem carryforwardLoss_exact (net : Int) (separate : Bool) :
    carryforwardLoss net true separate = netLoss net - lossLimit separate := by
  unfold carryforwardLoss netLoss
  by_cases h : net < 0 <;> simp [h] <;> omega

/-- **Conservation of loss.** For a USD household, deductible loss plus carryforward equals the
total net capital loss, to the cent. -/
theorem deductible_add_carryforward (net : Int) (separate : Bool) :
    deductibleLoss net true separate + carryforwardLoss net true separate = netLoss net := by
  unfold deductibleLoss carryforwardLoss netLoss
  by_cases h : net < 0 <;> simp [h] <;> omega

/-- **Signed conservation.** For a USD net loss `net < 0`, deducting and carrying forward account
for `net` exactly. -/
theorem deductible_add_carryforward_int (net : Int) (separate : Bool) (h : net < 0) :
    -((deductibleLoss net true separate : Int) + (carryforwardLoss net true separate : Int)) = net := by
  have hsum := deductible_add_carryforward net separate
  unfold netLoss at hsum
  rw [ite_eq_left h] at hsum
  omega

/-- A profitable or break-even year has no deductible loss and no carryforward. -/
theorem deductibleLoss_nonneg_net (net : Int) (isUSD separate : Bool) (h : 0 ≤ net) :
    hasDeductibleLoss net isUSD = false ∧
    deductibleLoss net isUSD separate = 0 ∧
    carryforwardLoss net isUSD separate = 0 := by
  have hnot : ¬ (isUSD = true ∧ net < 0) := fun hc => absurd hc.2 (by omega)
  simp [hasDeductibleLoss, deductibleLoss, carryforwardLoss, hnot]

/-- The limit in dollars is not applied to non-USD households. -/
theorem deductibleLoss_non_usd (net : Int) (separate : Bool) :
    hasDeductibleLoss net false = false ∧
    deductibleLoss net false separate = 0 ∧
    carryforwardLoss net false separate = 0 := by
  simp [hasDeductibleLoss, deductibleLoss, carryforwardLoss]

/-- A USD loss up to the limit is deducted in full with zero carryforward. -/
theorem deductibleLoss_within_cap (net : Int) (separate : Bool) (hneg : net < 0) (hle : -(lossLimit separate : Int) ≤ net) :
    deductibleLoss net true separate = net.natAbs ∧ carryforwardLoss net true separate = 0 := by
  unfold deductibleLoss carryforwardLoss at *
  simp [hneg]
  omega

/-- A USD loss above the limit deducts exactly the limit and carries the positive excess forward. -/
theorem deductibleLoss_above_cap (net : Int) (separate : Bool) (hgt : net < -(lossLimit separate : Int)) :
    deductibleLoss net true separate = lossLimit separate ∧
    0 < carryforwardLoss net true separate ∧
    (carryforwardLoss net true separate : Int) = -(net + lossLimit separate) := by
  have hneg : net < 0 := by omega
  unfold deductibleLoss carryforwardLoss at *
  simp [hneg]
  omega

/-! ### A loss that goes over (Go: internal/capgains, Summary.Settle)

IRC §1212(b) carries what was not deducted into the next year and keeps short-term and long-term
losses apart. What was deducted counts there as a short-term gain, so it uses up the short-term loss
first. `short` and `long` are the sums of a year with what came over taken off. -/

/-- What becomes of the loss of a year, all in cents and zero or more. -/
structure Settled where
  now : Nat
  shortLater : Nat
  longLater : Nat
  deriving DecidableEq, Repr

/-- `Summary.Settle`: `limit` is what can be deducted in a year. -/
def settle (short long : Int) (limit : Nat) : Settled :=
  if short + long < 0 then
    let now := min (short + long).natAbs limit
    { now := now
      shortLater := (-(short + now) - max long 0).toNat
      longLater := (-long - max (short + now) 0).toNat }
  else ⟨0, 0, 0⟩

/-- **Nothing gets lost.** What is deducted and what goes over are together the whole net loss. -/
theorem settle_conserves (short long : Int) (limit : Nat) :
    (settle short long limit).now + (settle short long limit).shortLater +
      (settle short long limit).longLater = netLoss (short + long) := by
  unfold settle netLoss
  split <;> simp only [] <;> omega

/-- No more than the limit is deducted. -/
theorem settle_le_limit (short long : Int) (limit : Nat) : (settle short long limit).now ≤ limit := by
  unfold settle
  split <;> simp only [] <;> omega

/-- The sum that goes over is the one of `carryforwardLoss`. -/
theorem settle_carryforward (short long : Int) (separate : Bool) :
    (settle short long (lossLimit separate)).shortLater + (settle short long (lossLimit separate)).longLater =
      carryforwardLoss (short + long) true separate := by
  unfold settle carryforwardLoss
  split <;> simp_all <;> omega

/-- **Short-term losses go first.** While some of them is left, all of the long-term loss goes over. -/
theorem settle_short_first (short long : Int) (limit : Nat)
    (h : 0 < (settle short long limit).shortLater) :
    (settle short long limit).longLater = (-long).toNat := by
  unfold settle at h ⊢
  split at h <;> simp_all <;> omega

/-- A year with a gain, or without either, leaves nothing over. -/
theorem settle_gain (short long : Int) (limit : Nat) (h : 0 ≤ short + long) :
    settle short long limit = ⟨0, 0, 0⟩ := by
  unfold settle
  rw [ite_eq_right (by omega)]

/-- **A year without a sale** uses up the limit of what came over, or all of it. -/
theorem settle_idle (short long limit : Nat) :
    (settle (-(short : Int)) (-(long : Int)) limit).now = min (short + long) limit := by
  unfold settle
  split <;> simp only [] <;> omega

end CashFlux.Tax
