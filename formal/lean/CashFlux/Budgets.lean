/-
SPDX-License-Identifier: MIT

The arithmetic of budgets: changing every limit by a percentage, taking what one budget is short
from others, carrying what is left into the next period, setting money aside for a yearly bill,
what a budget usually needs, and making a plan fit.
Go: budgeting.AdjustedLimitBPS, budgeting.CoverSplit, budgeting.BuildRolloverChain, smoothing.SetAside,
budgeting.UsualSpend, budgeting.FitRest, budgeting.PartitionCommitted, budgeting.CoverSourceFunds.
-/
import CashFlux.Allocation
import CashFlux.Rounding

namespace CashFlux.Budgets

/-! ### Changing a limit by hundredths of a percent -/

/-- A limit after a change of `h` hundredths of a percent. A limit never falls below one unit. -/
def adjusted (limit h : Int) : Int := max (limit + round (limit * h) 10000) 1

theorem adjusted_positive (limit h : Int) : 0 < adjusted limit h := by unfold adjusted; omega

/-- A change of nothing changes nothing. -/
theorem adjusted_zero (limit : Int) (h : 1 ≤ limit) : adjusted limit 0 = limit := by
  have := round_exact 0 10000 (by omega)
  simp at this
  simp [adjusted, this]; omega

/-- **A raise never lowers a limit and a cut never raises one.** -/
theorem adjusted_direction (limit h : Int) (hl : 1 ≤ limit) :
    (0 ≤ h → limit ≤ adjusted limit h) ∧ (h ≤ 0 → adjusted limit h ≤ limit) := by
  have zero := round_exact 0 10000 (by omega)
  simp only [Int.zero_mul] at zero
  unfold adjusted
  constructor <;> intro hh
  · have := round_mono 10000 (Int.mul_nonneg (by omega : 0 ≤ limit) hh)
    omega
  · have := round_mono 10000 (Int.mul_nonpos_of_nonneg_of_nonpos (by omega : 0 ≤ limit) hh)
    omega

/-! ### Taking what one budget is short from others -/

/-- A budget that can give: its weight, the most it can give, and what it gives so far. -/
structure Source where
  weight : Nat
  cap : Nat
  given : Nat

def Source.isOpen (s : Source) : Bool := s.given < s.cap

def given (l : List Source) : Nat := (l.map Source.given).sum
def caps (l : List Source) : Nat := (l.map Source.cap).sum
def openCount (l : List Source) : Nat := l.countP Source.isOpen
def openWeight (l : List Source) : Nat := ((l.filter Source.isOpen).map Source.weight).sum

/-- What a source is asked for: its part of `r` rounded down, or all that is `left` when nobody
after it can give. -/
def ask (r w left : Nat) (s : Source) (rest : List Source) : Nat :=
  if openCount rest = 0 then left else min (r * s.weight / w) left

def Source.give (s : Source) (want : Nat) : Source :=
  { s with given := s.given + min want (s.cap - s.given) }

/-- One round: everyone who can still give is asked, and gives what they can. `left` is what has
not been asked for yet. -/
def spread (r w : Nat) : Nat → List Source → List Source
  | _, [] => []
  | left, s :: rest =>
    if s.isOpen then s.give (ask r w left s rest) :: spread r w (left - ask r w left s rest) rest
    else s :: spread r w left rest

/-- Rounds until everything is found or nobody can give more. -/
def rounds : Nat → Nat → List Source → List Source
  | 0, _, l => l
  | n + 1, r, l =>
    if r = 0 ∨ openCount l = 0 then l else
      let next := spread r (openWeight l) r l
      rounds n (r - (given next - given l)) next

def Within (l : List Source) : Prop := ∀ s ∈ l, s.given ≤ s.cap

theorem ask_le (r w left : Nat) (s : Source) (rest : List Source) : ask r w left s rest ≤ left := by
  unfold ask; split <;> omega

theorem count_cons (s : Source) (rest : List Source) :
    openCount (s :: rest) = openCount rest + if s.isOpen then 1 else 0 := by
  simp [openCount, List.countP_cons]

theorem given_cons (s : Source) (rest : List Source) : given (s :: rest) = s.given + given rest := by
  simp [given]

theorem caps_cons (s : Source) (rest : List Source) : caps (s :: rest) = s.cap + caps rest := by
  simp [caps]

theorem spread_within (r w : Nat) (l : List Source) : ∀ left, Within l → Within (spread r w left l) := by
  induction l with
  | nil => intro left h; exact h
  | cons s rest ih =>
    intro left h
    have hs := h s List.mem_cons_self
    have hr : Within rest := fun x hx => h x (List.mem_cons_of_mem _ hx)
    unfold spread
    split
    · intro x hx
      rcases List.mem_cons.mp hx with rfl | hx
      · simp only [Source.give]; omega
      · exact ih _ hr x hx
    · intro x hx
      rcases List.mem_cons.mp hx with rfl | hx
      · exact hs
      · exact ih _ hr x hx

theorem spread_caps (r w : Nat) (l : List Source) : ∀ left, caps (spread r w left l) = caps l := by
  induction l with
  | nil => intro left; rfl
  | cons s rest ih =>
    intro left
    unfold spread
    split <;> simp only [caps_cons, ih, Source.give]

/-- A round takes no more than was asked for, and takes nothing back. -/
theorem spread_given (r w : Nat) (l : List Source) :
    ∀ left, given l ≤ given (spread r w left l) ∧ given (spread r w left l) ≤ given l + left := by
  induction l with
  | nil => intro left; simp [spread, given]
  | cons s rest ih =>
    intro left
    unfold spread
    have := ask_le r w left s rest
    split
    · have := ih (left - ask r w left s rest)
      simp only [given_cons, Source.give]
      omega
    · have := ih left
      simp only [given_cons]
      omega

theorem spread_count (r w : Nat) (l : List Source) :
    ∀ left, openCount (spread r w left l) ≤ openCount l := by
  induction l with
  | nil => intro left; simp [spread]
  | cons s rest ih =>
    intro left
    unfold spread
    split
    · rename_i o
      have := ih (left - ask r w left s rest)
      rw [count_cons, count_cons, ite_eq_left o]
      split <;> omega
    · have := ih left
      rw [count_cons, count_cons]
      omega

theorem spread_closed (r w : Nat) (l : List Source) (h : openCount l = 0) :
    ∀ left, spread r w left l = l := by
  induction l with
  | nil => intro left; rfl
  | cons s rest ih =>
    intro left
    rw [count_cons] at h
    have hs : ¬ s.isOpen = true := by intro c; rw [ite_eq_left c] at h; omega
    unfold spread
    rw [ite_eq_right hs, ih (by omega)]

/-- A round finds everything, or leaves fewer who can still give. -/
theorem spread_progress (r w : Nat) (l : List Source) : ∀ left, 0 < openCount l →
    given (spread r w left l) = given l + left ∨ openCount (spread r w left l) < openCount l := by
  induction l with
  | nil => intro left h; simp [openCount] at h
  | cons s rest ih =>
    intro left h
    have wl := ask_le r w left s rest
    unfold spread
    split
    · rename_i o
      have o' : s.given < s.cap := by simpa [Source.isOpen] using o
      by_cases clip : s.cap - s.given ≤ ask r w left s rest
      · right
        have := spread_count r w rest (left - ask r w left s rest)
        have full : ¬ (s.give (ask r w left s rest)).isOpen = true := by
          simp only [Source.isOpen, Source.give]
          exact fun c => absurd (of_decide_eq_true c) (by omega)
        rw [count_cons, count_cons, ite_eq_right full, ite_eq_left o]
        omega
      · by_cases none : openCount rest = 0
        · left
          rw [spread_closed r w rest none, given_cons, given_cons]
          have : ask r w left s rest = left := by unfold ask; rw [ite_eq_left none]
          simp only [Source.give]
          omega
        · rcases ih (left - ask r w left s rest) (by omega) with a | b
          · left
            rw [given_cons, given_cons, a]
            simp only [Source.give]
            omega
          · right
            rw [count_cons, count_cons, ite_eq_left o]
            split <;> omega
    · rename_i o
      rw [count_cons, ite_eq_right o] at h
      rcases ih left (by omega) with a | b
      · left
        rw [given_cons, given_cons, a]
        omega
      · right
        rw [count_cons, count_cons]
        omega

theorem closed_given (l : List Source) (h : Within l) (none : openCount l = 0) : given l = caps l := by
  induction l with
  | nil => rfl
  | cons s rest ih =>
    rw [count_cons] at none
    have hs : ¬ s.isOpen = true := by intro c; rw [ite_eq_left c] at none; omega
    have := h s List.mem_cons_self
    have := ih (fun x hx => h x (List.mem_cons_of_mem _ hx)) (by omega)
    simp only [Source.isOpen, decide_eq_true_eq] at hs
    rw [given_cons, caps_cons]
    omega

theorem within_given (l : List Source) (h : Within l) : given l ≤ caps l := by
  induction l with
  | nil => simp [given, caps]
  | cons s rest ih =>
    have := h s List.mem_cons_self
    have := ih fun x hx => h x (List.mem_cons_of_mem _ hx)
    rw [given_cons, caps_cons]
    omega

/-- **Nobody gives more than they can.** -/
theorem rounds_within (n : Nat) : ∀ (r : Nat) (l : List Source), Within l → Within (rounds n r l) := by
  induction n with
  | zero => intro r l h; exact h
  | succ n ih =>
    intro r l h
    unfold rounds
    split
    · exact h
    · exact ih _ _ (spread_within _ _ _ _ h)

/-- **Everything that can be found is found, and not a unit more**: the sources together give what
is needed, or all they have. -/
theorem rounds_given (n : Nat) : ∀ (r : Nat) (l : List Source), Within l → openCount l < n →
    given (rounds n r l) = min (given l + r) (caps l) := by
  induction n with
  | zero => intro r l _ h; omega
  | succ n ih =>
    intro r l h hn
    have le := within_given l h
    unfold rounds
    split
    · rename_i c
      rcases c with rfl | c
      · omega
      · have := closed_given l h c; omega
    · rename_i c
      have some : 0 < openCount l := by omega
      have within := spread_within r (openWeight l) l r h
      have bound := spread_given r (openWeight l) l r
      have cap := spread_caps r (openWeight l) l r
      have count := spread_count r (openWeight l) l r
      simp only
      rcases spread_progress r (openWeight l) l r some with all | fewer
      · have most := within_given _ within
        rw [all, show r - (given l + r - given l) = 0 by omega]
        have stop : rounds n 0 (spread r (openWeight l) r l) = spread r (openWeight l) r l := by
          cases n <;> simp [rounds]
        rw [stop, all]; omega
      · rw [ih _ _ within (by omega), cap]
        omega

/-- Sources that give everything they have before the others are asked. -/
def pinned : Nat → List Nat → List Nat
  | _, [] => []
  | r, cap :: rest => min cap r :: pinned (r - min cap r) rest

theorem pinned_total (l : List Nat) : ∀ r, (pinned r l).sum = min r l.sum := by
  induction l with
  | nil => intro r; simp [pinned]
  | cons c rest ih => intro r; simp only [pinned, List.sum_cons, ih]; omega

/-- What sources keep after `pinned`. -/
def kept (r : Nat) (l : List Nat) : List Nat := List.zipWith (· - ·) l (pinned r l)

/-- **What a source gives and what it keeps is what it had.** -/
theorem pinned_kept (l : List Nat) : ∀ r, List.zipWith (· + ·) (pinned r l) (kept r l) = l := by
  induction l with
  | nil => intro r; simp [kept, pinned]
  | cons c rest ih =>
    intro r
    have := ih (r - min c r)
    simp only [kept, pinned, List.zipWith_cons_cons] at this ⊢
    rw [this, show min c r + (c - min c r) = c by omega]

theorem kept_total (l : List Nat) : ∀ r, (kept r l).sum = l.sum - min r l.sum := by
  induction l with
  | nil => intro r; simp [kept, pinned]
  | cons c rest ih =>
    intro r
    have := ih (r - min c r)
    simp only [kept, pinned, List.zipWith_cons_cons, List.sum_cons] at this ⊢
    omega

/-- Money for several budgets out of the same sources: the first takes what it needs, the next goes
on with what is left. -/
def deliver : List Nat → List Nat → List (List Nat)
  | [], _ => []
  | need :: needs, gives => pinned need gives :: deliver needs (kept need gives)

/-- **Everything given arrives, and nobody gets more than they need.** -/
theorem deliver_total (needs : List Nat) : ∀ gives,
    ((deliver needs gives).map List.sum).sum = min needs.sum gives.sum := by
  induction needs with
  | nil => intro gives; simp [deliver]
  | cons need needs ih =>
    intro gives
    simp only [deliver, List.map_cons, List.sum_cons, ih, pinned_total, kept_total]
    omega

theorem deliver_within (needs : List Nat) : ∀ gives,
    ∀ p ∈ (deliver needs gives).zip needs, p.1.sum ≤ p.2 := by
  induction needs with
  | nil => intro gives p hp; simp [deliver] at hp
  | cons need needs ih =>
    intro gives p hp
    simp only [deliver, List.zip_cons_cons, List.mem_cons] at hp
    rcases hp with rfl | hp
    · simp only [pinned_total]; omega
    · exact ih _ p hp

/-! ### Carrying what is left into the next period -/

/-- What may be carried into a period: with a limit on it, at most `n` times the ordinary plan of a whole
period (never moved by a one-period boost). An overspent period is carried in full. -/
def carriedIn (n whole carry : Int) : Int := if 0 < n ∧ 0 < carry then min carry (whole * n) else carry

/-- Effective cap of a period with ordinary plan `base`, one-period adjustment `boost`, and
carried-in amount `carry` (which was capped against `whole` alone). `base` is less than the plan `whole`
of a whole period when another rhythm cut the period short. -/
def effectiveBoosted (n whole base boost carry : Int) : Int := base + boost + carriedIn n whole carry

/-- What is left at the end of a period with a plan, a spending and what came in. -/
def left (base spent carry : Int) : Int := base + carry - spent

/-- What is left at the end of a period with ordinary plan `base`, one-period `boost`, spending,
and carried-in amount `carry`. -/
def leftBoosted (base boost spent carry : Int) : Int := base + boost + carry - spent

/-- The end of the last period, going through them one by one. -/
def roll (n : Int) (start : Int) (periods : List (Int × Int)) : Int :=
  periods.foldl (fun carry p => left p.1 p.2 (carriedIn n p.1 carry)) start

/-- One link of a boosted rollover chain: `(carryIn, effectiveCap, carryOut)` for each
`(whole, base, boost, spent)` period. Period 0 starts with carry-in `0`; subsequent periods clamp
positive carry against `n * whole`, never `n * base` or `n * (base + boost)`. -/
def rollBoostedStates (n : Int) : Int → Bool → List (Int × Int × Int × Int) → List (Int × Int × Int)
  | _, _, [] => []
  | carry, isFirst, (whole, base, boost, spent) :: rest =>
    let cin := if isFirst then 0 else carriedIn n whole carry
    let eff := base + boost + cin
    let cout := leftBoosted base boost spent cin
    (cin, eff, cout) :: rollBoostedStates n cout false rest

/-- The end of the last period with one-period boosts. -/
def rollBoosted (n : Int) (start : Int) (periods : List (Int × Int × Int × Int)) : Int :=
  periods.foldl (fun carry p => leftBoosted p.2.1 p.2.2.1 p.2.2.2 (carriedIn n p.1 carry)) start

/-- **A one-period boost changes effective cap by exact `delta` and never moves the carry-in cap.** -/
theorem effectiveBoosted_add_delta (n whole base boost delta carry : Int) :
    effectiveBoosted n whole base (boost + delta) carry = effectiveBoosted n whole base boost carry + delta := by
  unfold effectiveBoosted; omega

/-- **A period that is cut short loses nothing that was carried into it**: only its own plan is less. -/
theorem effectiveBoosted_cut (n whole base cut boost carry : Int) :
    effectiveBoosted n whole cut boost carry = effectiveBoosted n whole base boost carry - (base - cut) := by
  unfold effectiveBoosted; omega

/-- **Adjusting this period on a capped rollover budget saves the exact previewed cap, and Undo
restores the exact prior cap.** -/
theorem adjustThisPeriod_capped_exact (n whole base boost carry h : Int) :
    let before := effectiveBoosted n whole base boost carry
    let after := adjusted before h
    let delta := after - before
    effectiveBoosted n whole base (boost + delta) carry = after ∧
    effectiveBoosted n whole base ((boost + delta) - delta) carry = before := by
  unfold effectiveBoosted
  dsimp only
  omega

/-- **Rolling in two steps is the same as rolling in one.** -/
theorem roll_append (n start : Int) (a b : List (Int × Int)) :
    roll n start (a ++ b) = roll n (roll n start a) b := by simp [roll, List.foldl_append]

/-- **Rolling with boosts in two steps is the same as rolling in one.** -/
theorem rollBoosted_append (n start : Int) (a b : List (Int × Int × Int × Int)) :
    rollBoosted n start (a ++ b) = rollBoosted n (rollBoosted n start a) b := by
  simp [rollBoosted, List.foldl_append]

/-- Rolling with a limit of its own in each period `(n, base, spent)`: the household can change it. -/
def rollEach (start : Int) (periods : List (Int × Int × Int)) : Int :=
  periods.foldl (fun carry p => left p.2.1 p.2.2 (carriedIn p.1 p.2.1 carry)) start

/-- **With the same limit in each period it is the rolling with that limit.** -/
theorem rollEach_same (n start : Int) (periods : List (Int × Int)) :
    rollEach start (periods.map fun p => (n, p.1, p.2)) = roll n start periods := by
  simp [rollEach, roll, List.foldl_map]

/-- **Another limit from a period on leaves the periods before as they were**: what comes after begins with what they left
under the old one, `m`. -/
theorem rollEach_change (m n start : Int) (before after : List (Int × Int)) :
    rollEach start ((before.map fun p => (m, p.1, p.2)) ++ after.map fun p => (n, p.1, p.2)) =
      roll n (roll m start before) after := by
  rw [← rollEach_same, ← rollEach_same]
  simp [rollEach, List.foldl_append]

/-- **Period by period is the same as the whole range at once**: all plans less all spending. -/
theorem roll_total (start : Int) (periods : List (Int × Int)) :
    roll 0 start periods = start + (periods.map Prod.fst).sum - (periods.map Prod.snd).sum := by
  induction periods generalizing start with
  | nil => simp [roll]
  | cons p rest ih =>
    have : roll 0 start (p :: rest) = roll 0 (left p.1 p.2 start) rest := by simp [roll, carriedIn]
    rw [this, ih]
    simp only [left, List.map_cons, List.sum_cons]
    omega

/-- **Period by period with boosts (uncapped) equals start + all plans + all boosts - all spending.** -/
theorem rollBoosted_total (start : Int) (periods : List (Int × Int × Int × Int)) :
    rollBoosted 0 start periods =
      start + (periods.map fun p => p.2.1).sum + (periods.map fun p => p.2.2.1).sum -
        (periods.map fun p => p.2.2.2).sum := by
  induction periods generalizing start with
  | nil => simp [rollBoosted]
  | cons p rest ih =>
    have : rollBoosted 0 start (p :: rest) = rollBoosted 0 (leftBoosted p.2.1 p.2.2.1 p.2.2.2 start) rest := by
      simp [rollBoosted, carriedIn]
    rw [this, ih]
    simp only [leftBoosted, List.map_cons, List.sum_cons]
    omega

/-- **Overspending is never forgiven**, and a limit on carrying never adds money. -/
theorem carriedIn_bounds (n base carry : Int) :
    carriedIn n base carry ≤ carry ∧ (carry ≤ 0 → carriedIn n base carry = carry) := by
  unfold carriedIn
  constructor
  · split <;> omega
  · intro h; rw [ite_eq_right (by omega)]

/-! ### Setting money aside for a bill that comes once in many months -/

/-- What is set aside at a point in time: the amount for every whole cycle, and for the current one
its part, `x` of `w` equal steps. A period sets aside the difference between its two ends. -/
def saved (amount cycle x w : Nat) : Nat := amount * cycle + roundNat (amount * x) w

/-- **A cycle puts aside exactly the bill**, wherever it starts. -/
theorem saved_cycle (amount cycle x w : Nat) :
    saved amount (cycle + 1) x w = saved amount cycle x w + amount := by
  unfold saved; rw [Nat.mul_add]; omega

/-- Going through a cycle ends where the next one starts, so nothing is lost in between. -/
theorem saved_end (amount cycle w : Nat) (h : 0 < w) :
    saved amount cycle w w = saved amount (cycle + 1) 0 w := by
  have full : roundNat (amount * w) w = amount := by
    unfold roundNat
    rw [show 2 * (amount * w) + w = w + amount * (2 * w) by
      rw [Nat.mul_left_comm]; omega, Nat.add_mul_div_right _ _ (by omega), Nat.div_eq_of_lt (by omega)]
    omega
  have none : roundNat (amount * 0) w = 0 := by
    unfold roundNat; exact Nat.div_eq_of_lt (by omega)
  unfold saved; rw [full, none, Nat.mul_add]; omega

/-- Time never takes back what is set aside. -/
theorem saved_mono (amount cycle x y w : Nat) (h : x ≤ y) :
    saved amount cycle x w ≤ saved amount cycle y w := by
  have : amount * x ≤ amount * y := Nat.mul_le_mul_left amount h
  have : roundNat (amount * x) w ≤ roundNat (amount * y) w := Nat.div_le_div_right (by omega)
  unfold saved; omega

/-- **Every month sets aside nearly the same**: less than a unit from the exact part. -/
theorem saved_even (amount cycle x w : Nat) (h : 0 < w) :
    let part := saved amount cycle (x + 1) w - saved amount cycle x w
    w * part ≤ amount + w ∧ amount ≤ w * part + w := by
  have mono := saved_mono amount cycle x (x + 1) w (by omega)
  obtain ⟨a, b⟩ := roundNat_bounds (amount * x) w h
  obtain ⟨c, d⟩ := roundNat_bounds (amount * (x + 1)) w h
  simp only [saved] at mono ⊢
  rw [Nat.mul_add, Nat.mul_one] at c d
  rw [Nat.mul_add, Nat.mul_one] at mono ⊢
  have e : amount * cycle + roundNat (amount * x + amount) w - (amount * cycle + roundNat (amount * x) w)
      = roundNat (amount * x + amount) w - roundNat (amount * x) w := by omega
  rw [e, Nat.mul_sub]
  rw [Nat.mul_assoc] at a b c d
  have : w * roundNat (amount * x) w ≤ w * roundNat (amount * x + amount) w := Nat.mul_le_mul_left w (by omega)
  constructor <;> omega

/-! ### What a budget usually needs -/

/-- The highest of the amounts. -/
def most : List Nat → Nat
  | [] => 0
  | a :: l => max a (most l)

/-- What was spent in a usual period: the average, from three periods on without the highest one. -/
def usual (l : List Nat) : Nat :=
  if 3 ≤ l.length then roundNat (l.sum - most l) (l.length - 1)
  else if 1 ≤ l.length then roundNat l.sum l.length
  else 0

/-- **A spike does not count**: with two other periods or more, the highest one can be anything. -/
theorem usual_spike (a : Nat) (l : List Nat) (enough : 2 ≤ l.length) (highest : most l ≤ a) :
    usual (a :: l) = roundNat l.sum l.length := by
  have h : max a (most l) = a := Nat.max_eq_left highest
  unfold usual
  rw [List.length_cons, ite_eq_left (by omega), List.sum_cons]
  simp only [most, h]
  rw [show a + l.sum - a = l.sum by omega, show l.length + 1 - 1 = l.length by omega]

theorem sum_le_most (l : List Nat) : l.sum ≤ l.length * most l := by
  induction l with
  | nil => simp
  | cons a l ih =>
    have m : l.length * most l ≤ l.length * max a (most l) := Nat.mul_le_mul_left _ (Nat.le_max_right ..)
    have : a ≤ max a (most l) := Nat.le_max_left ..
    rw [List.sum_cons, List.length_cons]
    simp only [most]
    rw [Nat.add_mul, Nat.one_mul]
    omega

theorem roundNat_le (n d m : Nat) (hd : 0 < d) (h : n ≤ d * m) : roundNat n d ≤ m := by
  unfold roundNat
  have : (2 * n + d) / (2 * d) < m + 1 := by
    rw [Nat.div_lt_iff_lt_mul (by omega), Nat.add_mul, Nat.one_mul]
    have : m * (2 * d) = 2 * (d * m) := by rw [Nat.mul_left_comm, Nat.mul_comm m d]
    omega
  omega

/-- **The usual amount is never more than was spent in some period.** -/
theorem usual_le_most (l : List Nat) : usual l ≤ most l := by
  have total := sum_le_most l
  unfold usual
  split
  · refine roundNat_le _ _ _ (by omega) ?_
    rw [Nat.sub_mul, Nat.one_mul]
    omega
  · split
    · exact roundNat_le _ _ _ (by omega) total
    · exact Nat.zero_le _

/-! ### Giving the rest away -/

/-- What is left of what may be given out once the other amounts of a plan have theirs. -/
def rest (may others : Int) : Int := max (may - others) 0

/-- **Nothing stays without a job**: with the rest the plan gives out exactly what it may. -/
theorem rest_total (may others : Int) (room : others ≤ may) : others + rest may others = may := by
  unfold rest; omega

/-- A plan that gives out too much already leaves nothing, and never takes anything away. -/
theorem rest_none (may others : Int) (over : may ≤ others) : rest may others = 0 := by
  unfold rest; omega

theorem rest_nonneg (may others : Int) : 0 ≤ rest may others := by
  unfold rest; omega

/-! ### Making a plan fit -/

/-- What the amounts of a plan shrink to when it may give out `free` units and those that cannot be
hit to the unit (another period or currency) use `used` of them already. -/
def fit (free used : Nat) (weights : List Nat) : List Nat :=
  Allocation.allocate (min (free - used) weights.sum) weights

/-- **A plan that has to shrink gives out exactly what it may**, to the last unit. -/
theorem fit_total (free used : Nat) (weights : List Nat) (h : 0 < weights.sum)
    (room : used ≤ free) (shrink : free ≤ used + weights.sum) :
    used + (fit free used weights).sum = free := by
  unfold fit; rw [Allocation.allocate_total _ _ h]; omega

/-- It never gives out more. -/
theorem fit_within (free used : Nat) (weights : List Nat) (h : 0 < weights.sum) (room : used ≤ free) :
    used + (fit free used weights).sum ≤ free := by
  unfold fit; rw [Allocation.allocate_total _ _ h]; omega

/-- Amounts that stay below the parts of an allocation leave room for the rest. -/
theorem used_within (parts : List Nat) : ∀ used : List Nat, used.length ≤ parts.length →
    (∀ (i a b : Nat), used[i]? = some a → parts[i]? = some b → a ≤ b) → used.sum ≤ parts.sum := by
  induction parts with
  | nil => intro used h _; cases used with
    | nil => simp
    | cons a u => simp at h
  | cons b parts ih =>
    intro used h le
    cases used with
    | nil => simp
    | cons a used =>
      have first := le 0 a b rfl rfl
      have rest := ih used (by simpa using h) fun i x y hx hy => le (i + 1) x y (by simpa using hx) (by simpa using hy)
      simp only [List.sum_cons]; omega

/-- **Nobody gets more than before** when a plan shrinks. -/
theorem fit_shrinks (free used : Nat) (weights : List Nat) (i w : Nat) (h : weights[i]? = some w) :
    ∃ part, (fit free used weights)[i]? = some part ∧ part ≤ w := by
  have less : min (free - used) weights.sum ≤ weights.sum := Nat.min_le_right ..
  unfold fit Allocation.allocate
  generalize min (free - used) weights.sum = amount at less
  have start : (Allocation.floors amount weights.sum weights)[i]? =
      some (amount * w / weights.sum, amount * w % weights.sum) := by
    simp [Allocation.floors, h]
  obtain ⟨after, ha, fair⟩ := Allocation.awards_fair
    (amount - Allocation.total (Allocation.floors amount weights.sum weights)) _ i _ start
  have most : amount * w ≤ weights.sum * w := Nat.mul_le_mul_right w less
  refine ⟨after.1, by simp [ha], ?_⟩
  rcases fair with rfl | ⟨pos, rfl⟩
  · exact Nat.div_le_of_le_mul most
  · simp only at pos ⊢
    have split := Nat.div_add_mod (amount * w) weights.sum
    apply Nat.succ_le_of_lt
    apply Nat.lt_of_mul_lt_mul_left (a := weights.sum)
    omega

/-! ### Money held back for bills, including those paid by transfer -/

/-- What is left of `remaining` once bills settled by outgoing transfers are deducted. -/
def afterTransfer (remaining : Int) (paidByTransfer : Nat) : Int :=
  remaining - (paidByTransfer : Int)

/-- The part of `remaining` held back on the meter for unpaid bills `required`, after deducting
bills settled by outgoing transfers (`paidByTransfer`). When `remaining - paidByTransfer ≤ 0`,
nothing is left on the meter to hold back. -/
def committedHeld (remaining : Int) (required paidByTransfer : Nat) : Int :=
  if afterTransfer remaining paidByTransfer ≤ 0 then 0
  else min (required : Int) (afterTransfer remaining paidByTransfer)

/-- What is free to spend on the meter after unpaid bills and transfer-paid bills. -/
def freeMeter (remaining : Int) (required paidByTransfer : Nat) : Int :=
  afterTransfer remaining paidByTransfer - committedHeld remaining required paidByTransfer

/-- Signed free money after all known obligations (unpaid bills and transfer-paid bills).
Negative values show a shortfall. -/
def freeSigned (remaining : Int) (required paidByTransfer : Nat) : Int :=
  remaining - (paidByTransfer : Int) - (required : Int)

/-- **Conservation of remaining money (meter)**: committed, transfer-paid bills, and free
always add up to `remaining`, whether the budget is under, tight, or over. -/
theorem committed_conserves (remaining : Int) (required paidByTransfer : Nat) :
    committedHeld remaining required paidByTransfer + (paidByTransfer : Int)
      + freeMeter remaining required paidByTransfer = remaining := by
  unfold freeMeter afterTransfer
  omega

/-- **Conservation of remaining money (signed)**: required bills, transfer-paid bills, and
signed free always add up to `remaining`. -/
theorem freeSigned_conserves (remaining : Int) (required paidByTransfer : Nat) :
    (required : Int) + (paidByTransfer : Int)
      + freeSigned remaining required paidByTransfer = remaining := by
  unfold freeSigned
  omega

/-- **Conservation of the budget**: spending, committed, transfer-paid bills, and free
always add up to the limit. -/
theorem budget_conserves (limit spent : Int) (required paidByTransfer : Nat) :
    spent + committedHeld (limit - spent) required paidByTransfer + (paidByTransfer : Int)
      + freeMeter (limit - spent) required paidByTransfer = limit := by
  have h := committed_conserves (limit - spent) required paidByTransfer
  omega

/-- **Paying a bill by transfer matches paying it as an expense**, to the cent, on both the
meter and the signed free figure. -/
theorem transfer_matches_expense (limit spent : Int) (bill required : Nat) :
    committedHeld (limit - spent) required bill = committedHeld (limit - (spent + (bill : Int))) required 0
      ∧ freeMeter (limit - spent) required bill = freeMeter (limit - (spent + (bill : Int))) required 0
      ∧ freeSigned (limit - spent) required bill = freeSigned (limit - (spent + (bill : Int))) required 0 := by
  have h : afterTransfer (limit - spent) bill = afterTransfer (limit - (spent + (bill : Int))) 0 := by
    unfold afterTransfer
    omega
  refine ⟨?_, ?_, ?_⟩
  · unfold committedHeld; rw [h]
  · unfold freeMeter committedHeld; rw [h]
  · unfold freeSigned; omega

/-- **Paying a bill by transfer never increases Free** (when the transfer is at least the bill):
both the meter `freeMeter` and the signed `freeSigned` stay the same or drop. -/
theorem transfer_paid_never_increases_free (remaining : Int) (required paidByTransfer bill paid : Nat)
    (hbill : bill ≤ required) (hpaid : bill ≤ paid) :
    freeMeter remaining (required - bill) (paidByTransfer + paid) ≤ freeMeter remaining required paidByTransfer
      ∧ freeSigned remaining (required - bill) (paidByTransfer + paid) ≤ freeSigned remaining required paidByTransfer := by
  unfold freeMeter committedHeld freeSigned afterTransfer
  constructor
  · split <;> split <;> omega
  · omega

/-- **Settling a bill by an exact transfer preserves Free**: the obligation moves from `required`
to `paidByTransfer` without freeing money that was already spoken for. -/
theorem transfer_paid_exact_preserves_free (remaining : Int) (required paidByTransfer bill : Nat)
    (hbill : bill ≤ required) :
    freeSigned remaining (required - bill) (paidByTransfer + bill) = freeSigned remaining required paidByTransfer
      ∧ ((paidByTransfer + bill : Int) ≤ remaining →
          freeMeter remaining (required - bill) (paidByTransfer + bill) = freeMeter remaining required paidByTransfer) := by
  constructor
  · unfold freeSigned; omega
  · intro hcover
    unfold freeMeter committedHeld afterTransfer
    split <;> split <;> omega

/-- Bounds on the meter split: committed is non-negative and never exceeds `required`, and
when `remaining - paidByTransfer ≥ 0`, free is non-negative. -/
theorem committed_bounds (remaining : Int) (required paidByTransfer : Nat) :
    0 ≤ committedHeld remaining required paidByTransfer
      ∧ committedHeld remaining required paidByTransfer ≤ (required : Int)
      ∧ (0 ≤ afterTransfer remaining paidByTransfer →
          0 ≤ freeMeter remaining required paidByTransfer) := by
  refine ⟨?_, ?_, ?_⟩
  · unfold committedHeld afterTransfer; split <;> omega
  · unfold committedHeld afterTransfer; split <;> omega
  · intro h
    unfold afterTransfer at h
    unfold freeMeter committedHeld afterTransfer
    split <;> omega

/-- Movable room in a source budget (`budgeting.CoverSourceFunds`), keeping at least one minor
unit on the source cap and deducting bills already settled by outgoing transfers. -/
def coverMovable (limit remaining : Int) (paidByTransfer : Nat) : Int :=
  if limit ≤ 1 then 0 else max 0 (min (afterTransfer remaining paidByTransfer) (limit - 1))

/-- The part of `coverMovable` held back for still-unpaid bills. -/
def coverKept (limit remaining : Int) (required paidByTransfer : Nat) : Int :=
  min (required : Int) (coverMovable limit remaining paidByTransfer)

/-- What a source budget can give freely to cover another budget without underfunding bills. -/
def coverFree (limit remaining : Int) (required paidByTransfer : Nat) : Int :=
  coverMovable limit remaining paidByTransfer - coverKept limit remaining required paidByTransfer

/-- **Cover source funds reconcile**: kept plus free equals movable, all parts are non-negative,
and movable never leaves a non-positive limit. -/
theorem coverFunds_conserves (limit remaining : Int) (required paidByTransfer : Nat) :
    coverKept limit remaining required paidByTransfer + coverFree limit remaining required paidByTransfer
      = coverMovable limit remaining paidByTransfer
    ∧ 0 ≤ coverMovable limit remaining paidByTransfer
    ∧ 0 ≤ coverKept limit remaining required paidByTransfer
    ∧ 0 ≤ coverFree limit remaining required paidByTransfer
    ∧ (1 ≤ limit → coverMovable limit remaining paidByTransfer ≤ limit - 1) := by
  refine ⟨?_, ?_, ?_, ?_, ?_⟩
  · unfold coverFree; omega
  · unfold coverMovable afterTransfer; split <;> omega
  · unfold coverKept coverMovable afterTransfer; split <;> omega
  · unfold coverFree coverKept; omega
  · intro h; unfold coverMovable afterTransfer; split <;> omega

/-- **Cover source funds treat transfer-paid bills identically to expense-paid bills.** -/
theorem coverFunds_transfer_matches_expense (limit spent : Int) (bill required : Nat) :
    coverMovable limit (limit - spent) bill = coverMovable limit (limit - (spent + (bill : Int))) 0
      ∧ coverKept limit (limit - spent) required bill = coverKept limit (limit - (spent + (bill : Int))) required 0
      ∧ coverFree limit (limit - spent) required bill = coverFree limit (limit - (spent + (bill : Int))) required 0 := by
  have h : afterTransfer (limit - spent) bill = afterTransfer (limit - (spent + (bill : Int))) 0 := by
    unfold afterTransfer
    omega
  have hm : coverMovable limit (limit - spent) bill = coverMovable limit (limit - (spent + (bill : Int))) 0 := by
    unfold coverMovable
    rw [h]
  refine ⟨hm, ?_, ?_⟩
  · unfold coverKept; rw [hm]
  · unfold coverFree coverKept; rw [hm]

theorem coverMovable_le (limit remaining : Int) (paidByTransfer : Nat) :
    coverMovable limit remaining paidByTransfer ≤ max 0 (afterTransfer remaining paidByTransfer) := by
  unfold coverMovable afterTransfer
  split <;> omega

/-- Cover source free room never exceeds the budget's non-negative meter free money. -/
theorem coverFree_le_max_freeMeter (limit remaining : Int) (required paidByTransfer : Nat) :
    coverFree limit remaining required paidByTransfer
      ≤ max 0 (freeMeter remaining required paidByTransfer) := by
  have hm := coverMovable_le limit remaining paidByTransfer
  unfold coverFree coverKept freeMeter committedHeld
  split <;> omega

/-- **Paying a bill by transfer never lets CoverSourceFunds offer more than Free before the
payment**, so already-paid bill money can never be moved to another budget. -/
theorem coverFunds_transfer_bounded_by_free (limit remaining : Int) (required paidByTransfer bill paid : Nat)
    (hbill : bill ≤ required) (hpaid : bill ≤ paid) :
    coverFree limit remaining (required - bill) (paidByTransfer + paid)
      ≤ max 0 (freeMeter remaining required paidByTransfer) := by
  have h1 := coverFree_le_max_freeMeter limit remaining (required - bill) (paidByTransfer + paid)
  have h2 := (transfer_paid_never_increases_free remaining required paidByTransfer bill paid hbill hpaid).1
  omega

/-- Once remaining money is already below the one-cent cap, paying a bill by transfer never
increases `coverFree`. -/
theorem coverFunds_transfer_never_increases_free (limit remaining : Int) (required paidByTransfer bill paid : Nat)
    (hbill : bill ≤ required) (hpaid : bill ≤ paid)
    (hcap : afterTransfer remaining paidByTransfer ≤ limit - 1) :
    coverFree limit remaining (required - bill) (paidByTransfer + paid)
      ≤ coverFree limit remaining required paidByTransfer := by
  unfold afterTransfer at hcap
  by_cases hl : limit ≤ 1
  · have hm1 : coverMovable limit remaining (paidByTransfer + paid) = 0 := by
      unfold coverMovable
      rw [ite_eq_left hl]
    have hm2 : coverMovable limit remaining paidByTransfer = 0 := by
      unfold coverMovable
      rw [ite_eq_left hl]
    unfold coverFree coverKept
    rw [hm1, hm2]
    omega
  · have hm1 : coverMovable limit remaining (paidByTransfer + paid) =
        max 0 (afterTransfer remaining (paidByTransfer + paid)) := by
      unfold coverMovable afterTransfer
      rw [ite_eq_right hl]
      omega
    have hm2 : coverMovable limit remaining paidByTransfer =
        max 0 (afterTransfer remaining paidByTransfer) := by
      unfold coverMovable afterTransfer
      rw [ite_eq_right hl]
      omega
    unfold coverFree coverKept
    rw [hm1, hm2]
    unfold afterTransfer
    omega

/-- What a period truly left: its remaining amount less bills of that period paid by transfer.
Mirrors `budgeting.PeriodLeft`. -/
def periodLeft (remaining : Int) (paidByTransfer : Nat) : Int :=
  afterTransfer remaining paidByTransfer

/-- Positive leftover from a period: never negative and never more than what was truly left. -/
def periodLeftover (remaining : Int) (paidByTransfer : Nat) : Int :=
  max 0 (periodLeft remaining paidByTransfer)

/-- **Leftover is never more than what was really left** (and never more than plain remaining). -/
theorem periodLeftover_bounds (remaining : Int) (paidByTransfer : Nat) :
    0 ≤ periodLeftover remaining paidByTransfer
      ∧ periodLeftover remaining paidByTransfer ≤ max 0 (periodLeft remaining paidByTransfer)
      ∧ periodLeftover remaining paidByTransfer ≤ max 0 remaining
      ∧ (remaining ≤ (paidByTransfer : Int) → periodLeftover remaining paidByTransfer = 0) := by
  unfold periodLeftover periodLeft afterTransfer
  omega

/-- **Period leftover treats a bill paid by transfer identically to an expense**, including
when carried into the next period. -/
theorem periodLeft_transfer_matches_expense (limit spent : Int) (bill : Nat) :
    periodLeft (limit - spent) bill = periodLeft (limit - (spent + (bill : Int))) 0
      ∧ periodLeft (left limit spent 0) bill = left limit (spent + (bill : Int)) 0 := by
  unfold periodLeft afterTransfer left
  omega

end CashFlux.Budgets
