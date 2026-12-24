/-
SPDX-License-Identifier: MIT

What a plan comes to, and when a purchase fits.
Go: planning.ProjectChecked, planning.Daily, internal/afford and internal/inflation.
-/
import CashFlux.Conversion
import CashFlux.Retirement
import CashFlux.SavingGrowth

namespace CashFlux.Planning

/-- The decimals of a month's growth. -/
def unit : Nat := 10 ^ 30

/-- What a balance earns in a month, while there is some: `num / den` is what a year brings, with what
the months before have earned. `SavingGrowth.twelve_months` says how close twelve months come to it. -/
def earned (num : Int) (den : Nat) (balance : Int) : Int :=
  if 0 < balance then convert ((SavingGrowth.monthly unit (den + num).toNat den : Nat) - (unit : Int)) unit balance else 0

/-- **Without a return nothing is earned.** -/
theorem no_return (den : Nat) (hd : 0 < den) (balance : Int) : earned 0 den balance = 0 := by
  unfold earned
  rw [show ((den : Int) + 0).toNat = den by omega, SavingGrowth.monthly_zero unit den hd, Int.sub_self]
  have none : convert 0 unit balance = 0 := by
    have := convert_zero 0 unit (Nat.pow_pos (by decide))
    simpa [convert] using this
  rw [none, ite_self]

/-- **A debt does not shrink by itself.** -/
theorem debt_earns_nothing (num : Int) (den : Nat) (balance : Int) (h : balance ≤ 0) :
    earned num den balance = 0 := by
  unfold earned
  rw [ite_eq_right (by omega)]

/-- A monthly amount after whole years of growing by `num / den`. It is worked out from the first
amount, so that rounding does not add up. -/
def grown (num den : Nat) (amount : Int) (years : Nat) : Int := convert (num ^ years : Nat) (den ^ years) amount

/-- **Without growth the amount stays the same to the cent.** -/
theorem grown_flat (den : Nat) (hd : 0 < den) (amount : Int) (years : Nat) : grown den den amount years = amount :=
  convert_one amount (den ^ years) (Nat.pow_pos hd)

/-- The balance at the end of each month, given what moves in each. The return comes first. -/
def run (earn : Int → Int) : Int → List Int → List Int
  | _, [] => []
  | b, moved :: later => (b + earn b + moved) :: run earn (b + earn b + moved) later

/-- What a balance earns in all of the months together. -/
def earnings (earn : Int → Int) : Int → List Int → Int
  | _, [] => 0
  | b, moved :: later => earn b + earnings earn (b + earn b + moved) later

/-- **Nothing appears or disappears.** A plan ends with its start, what it earned and everything that
moved. -/
theorem run_ties_out (earn : Int → Int) (months : List Int) :
    ∀ start, (run earn start months).getLastD start = start + earnings earn start months + months.sum := by
  induction months with
  | nil => intro b; simp [run, earnings]
  | cons moved later ih =>
    intro b
    have step := ih (b + earn b + moved)
    simp only [run, earnings, List.sum_cons, List.getLastD_cons]
    rw [step]
    omega

/-- Every month has its balance. -/
theorem run_length (earn : Int → Int) (months : List Int) : ∀ start, (run earn start months).length = months.length := by
  induction months with
  | nil => intro b; simp [run]
  | cons moved later ih => intro b; simp [run, ih]

/-- **Without a return a plan ends with its start and everything that moved**, whatever the order. -/
theorem flat_plan_ends (months : List Int) (start : Int) :
    (run (fun _ => 0) start months).getLastD start = start + months.sum := by
  have none : ∀ (l : List Int) (b : Int), earnings (fun _ => 0) b l = 0 := by
    intro l
    induction l with
    | nil => intro b; rfl
    | cons moved later ih => intro b; simp only [earnings, ih]; rfl
  rw [run_ties_out, none]
  omega

/-- **Changing the household by an amount moves the end by that amount in every month**: a plan to
keep `more` each month ends `months × more` above the usual pace, and never below it. -/
theorem more_each_month (usual more start : Int) (n : Nat) :
    (run (fun _ => 0) start (List.replicate n (usual + more))).getLastD start =
      (run (fun _ => 0) start (List.replicate n usual)).getLastD start + n * more := by
  rw [flat_plan_ends, flat_plan_ends]
  have sum : ∀ x : Int, (List.replicate n x).sum = n * x := by
    intro x
    induction n with
    | zero => simp
    | succ k ih => rw [List.replicate_succ, List.sum_cons, ih]; push_cast; rw [Int.add_mul]; omega
  rw [sum, sum, Int.mul_add]
  omega

/-- What there is to spend after some months: what there is now, the usual months until then, less what
goals ask for until then and the amount to keep. -/
def free (now usual keep : Int) (goals : Nat → Int) (months : Nat) : Int :=
  now + months * usual - goals months - keep

/-- The first month in which a price fits, within `fuel` months. -/
def fits (have' : Nat → Int) (price : Int) (fuel : Nat) : Option Nat := Retirement.reach have' (fun _ => price) fuel 0

/-- **The month that is named is the first one in which it fits.** -/
theorem fits_first (have' : Nat → Int) (price : Int) (fuel month : Nat) (h : fits have' price fuel = some month) :
    price ≤ have' month ∧ ∀ earlier, earlier < month → have' earlier < price := by
  obtain ⟨a, _, c⟩ := Retirement.reach_first have' (fun _ => price) fuel 0 month h
  exact ⟨a, fun e he => c e (by omega) he⟩

/-- The first month in which a price fits from a month on. -/
def fitsFrom (have' : Nat → Int) (price : Int) (start fuel : Nat) : Option Nat :=
  (fits (fun m => have' (start + m)) price fuel).map (start + ·)

/-- **Looking from a month on finds the first month since then**, also when it fitted before it. -/
theorem fits_from_first (have' : Nat → Int) (price : Int) (start fuel month : Nat)
    (h : fitsFrom have' price start fuel = some month) :
    start ≤ month ∧ price ≤ have' month ∧ ∀ m, start ≤ m → m < month → have' m < price := by
  unfold fitsFrom at h
  rw [Option.map_eq_some_iff] at h
  obtain ⟨later, found, rfl⟩ := h
  obtain ⟨a, b⟩ := fits_first _ price fuel later found
  refine ⟨by omega, a, fun m lo hi => ?_⟩
  have := b (m - start) (by omega)
  simpa [show start + (m - start) = m by omega] using this

/-- **A larger purchase is never easier to afford.** If it fits in a month, a smaller one fits then or
earlier. -/
theorem larger_never_earlier (have' : Nat → Int) (small large : Int) (h : small ≤ large) (fuel month : Nat)
    (fit : fits have' large fuel = some month) : ∃ earlier, earlier ≤ month ∧ fits have' small fuel = some earlier := by
  obtain ⟨there, _⟩ := fits_first have' large fuel month fit
  have within : month < fuel := by
    have bound : ∀ (fuel start y : Nat), Retirement.reach have' (fun _ => large) fuel start = some y → y < start + fuel := by
      intro fuel
      induction fuel with
      | zero => intro s y e; simp [Retirement.reach] at e
      | succ n ih =>
        intro s y e
        unfold Retirement.reach at e
        split at e
        · cases e; omega
        · have := ih _ _ e; omega
    have := bound fuel 0 month fit
    omega
  match e : fits have' small fuel with
  | none =>
    have := Retirement.reach_none have' (fun _ => small) fuel 0 e month (by omega) (by omega)
    omega
  | some earlier =>
    refine ⟨earlier, ?_, rfl⟩
    obtain ⟨_, before⟩ := fits_first have' small fuel earlier e
    rcases Nat.lt_or_ge month earlier with l | g
    · have := before month l; omega
    · exact g

/-- **Who keeps nothing each month never gets there** by waiting. -/
theorem waiting_does_not_help (now usual keep price : Int) (goals : Nat → Int) (hu : usual ≤ 0)
    (hg : ∀ m, goals 0 ≤ goals m) (short : free now usual keep goals 0 < price) (m : Nat) :
    free now usual keep goals m < price := by
  have a := hg m
  have b : (m : Int) * usual ≤ 0 := Int.mul_nonpos_of_nonneg_of_nonpos (by omega) hu
  unfold free at *
  omega

/-- **To another year's money and back is the same amount**, give or take what rounding to a whole unit
of that year's money can hide: when prices rise, at most one unit. -/
theorem there_and_back (num den : Nat) (hd : 0 < den) (rise : den ≤ num) (amount : Int) :
    convert den num (convert num den amount) - amount ≤ 1 ∧ -1 ≤ convert den num (convert num den amount) - amount := by
  have hn : 0 < num := by omega
  obtain ⟨u1, l1⟩ := round_accurate (amount * num) den hd
  obtain ⟨u2, l2⟩ := round_accurate (convert num den amount * den) num hn
  unfold convert at *
  generalize round (amount * num) den = there at *
  generalize round (there * den) num = back at *
  -- Twice the error times `num` is at most `den + num`, and `den` is at most `num`.
  have split : 2 * ((back - amount) * (num : Int)) = 2 * (back * num - there * den) + 2 * (there * den - amount * num) := by
    rw [Int.sub_mul]; omega
  have hi : (back - amount) * (num : Int) ≤ 1 * num := by omega
  have lo : (-1) * (num : Int) ≤ (back - amount) * num := by omega
  exact ⟨Int.le_of_mul_le_mul_right hi (by omega), Int.le_of_mul_le_mul_right lo (by omega)⟩

/-- On how many days money was spent at the end of a day, when spending goes on for `days` days. -/
def spent (days day : Nat) : Int := (min (day + 1) days : Nat)

/-- The least value of `f` from 0 to `last`. -/
def least (f : Nat → Int) : Nat → Int
  | 0 => f 0
  | last + 1 => min (least f last) (f (last + 1))

theorem least_le (f : Nat → Int) (last i : Nat) (h : i ≤ last) : least f last ≤ f i := by
  induction last with
  | zero => obtain rfl : i = 0 := by omega
            exact Int.le_refl _
  | succ n ih =>
    unfold least
    rcases Nat.lt_or_ge n i with l | g
    · obtain rfl : i = n + 1 := by omega
      omega
    · have := ih g; omega

theorem least_there (f : Nat → Int) (last : Nat) : ∃ i, i ≤ last ∧ f i = least f last := by
  induction last with
  | zero => exact ⟨0, by omega, rfl⟩
  | succ n ih =>
    obtain ⟨i, hi, e⟩ := ih
    unfold least
    by_cases c : least f n ≤ f (n + 1)
    · exact ⟨i, by omega, by omega⟩
    · exact ⟨n + 1, by omega, by omega⟩

/-- What can be spent on each of the first `days` days, when `free` is what each day up to `last` has
above the amount to keep. It is rounded down and never below zero. -/
def daily (free : Nat → Int) (days last : Nat) : Int := max 0 (least (fun i => free i / spent days i) last)

theorem spent_pos (days day : Nat) (h : 0 < days) : 0 < spent days day := by unfold spent; omega

/-- **No day falls below the amount to keep** when that is spent every day, unless one was short
without it. -/
theorem daily_keeps (free : Nat → Int) (days last : Nat) (h : 0 < days) (enough : ∀ i, i ≤ last → 0 ≤ free i)
    (i : Nat) (hi : i ≤ last) : 0 ≤ free i - daily free days last * spent days i := by
  have pos := spent_pos days i h
  have low : daily free days last ≤ free i / spent days i := by
    have a := least_le (fun i => free i / spent days i) last i hi
    have b := Int.ediv_nonneg (enough i hi) (Int.le_of_lt pos)
    unfold daily
    omega
  have := Int.mul_le_mul_of_nonneg_right low (Int.le_of_lt pos)
  have := Int.ediv_mul_le (free i) (Int.ne_of_gt pos)
  omega

/-- **It is the most**: one cent more a day is too much for some day. -/
theorem daily_most (free : Nat → Int) (days last : Nat) (h : 0 < days) :
    ∃ i, i ≤ last ∧ free i < (daily free days last + 1) * spent days i := by
  obtain ⟨i, hi, e⟩ := least_there (fun i => free i / spent days i) last
  refine ⟨i, hi, ?_⟩
  have pos := spent_pos days i h
  have more : free i / spent days i + 1 ≤ daily free days last + 1 := by unfold daily; omega
  have := Int.mul_le_mul_of_nonneg_right more (Int.le_of_lt pos)
  have := Int.lt_ediv_add_one_mul_self (free i) pos
  omega

/-- **Nothing extra** when a day is short already. -/
theorem daily_short (free : Nat → Int) (days last i : Nat) (h : 0 < days) (hi : i ≤ last) (short : free i < 0) :
    daily free days last = 0 := by
  have a := least_le (fun i => free i / spent days i) last i hi
  have b := Int.ediv_neg_of_neg_of_pos short (spent_pos days i h)
  unfold daily
  omega

/-- What a usual month comes to in some days: twelve months are 365 days, whatever the month. -/
def share (month : Int) (days : Nat) : Int := convert (12 * days : Nat) 365 month

/-- **A year of days is twelve months**, to the cent. -/
theorem share_year (month : Int) : share month 365 = 12 * month := by
  have := round_exact (month * 12) 365 (by omega)
  unfold share convert
  rw [show month * ((12 * 365 : Nat) : Int) = month * 12 * ((365 : Nat) : Int) by omega, this]
  omega

/-- **No days cost nothing.** -/
theorem share_none (month : Int) : share month 0 = 0 := by
  have := round_exact 0 365 (by omega)
  simpa [share, convert] using this

end CashFlux.Planning
