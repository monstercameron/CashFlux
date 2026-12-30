/-
SPDX-License-Identifier: MIT

The balance that one account is expected to have at the end of each of the next days: what its page draws, and what decides
how much of it is spare.
Go: dues.Book.AccountForecast and dues.Forecast.play in internal/kernelread/dues/forecast.go.

`CashFlux.Coming` has the days themselves and the lowest of them.
-/
import CashFlux.Accounts
import CashFlux.Coming

namespace CashFlux.AccountCourse

open CashFlux.Accounts CashFlux.Coming

/-- Something that is due. `day` counts from today, and is below zero for what is overdue. `mine` says that it moves this
account. An entry that is made for a later day is stored like every entry of the account, so on a debt that is stored above
zero its sign is the other way round; a bill says below zero what is paid. `rated` says that its currency has a rate. -/
structure Due where
  day : Int
  amount : Int
  mine : Bool
  entered : Bool
  rated : Bool
  deriving Repr

/-- What it moves the balance by that a person reads. -/
def Due.value (owed : Bool) (d : Due) : Int := if d.entered then flip owed d.amount else d.amount

/-- Income that did not come on its day is not waited for. -/
def Due.lateIncome (d : Due) : Bool := !d.entered && decide (d.day < 0) && decide (0 < d.amount)

def Due.counts (d : Due) : Bool := d.mine && d.rated && !d.lateIncome

/-- What is overdue is expected today. -/
def onDay (owed : Bool) (dues : List Due) (day : Nat) : List Int :=
  (dues.filter fun d => d.counts && decide (d.day.toNat = day)).map (Due.value owed)

/-- The balances at the end of `n` days, the first of them today. `stored` is the balance of today as it is stored. -/
def course (owed : Bool) (stored : Int) (dues : List Due) (n : Nat) : List Int :=
  playDays (flip owed stored) ((List.range n).map (onDay owed dues))

/-- What moves the account up to the end of a day. -/
def through (owed : Bool) (dues : List Due) (day : Nat) : Int :=
  ((dues.filter fun d => d.counts && decide (d.day.toNat ≤ day)).map (Due.value owed)).sum

theorem through_zero (owed : Bool) (dues : List Due) : through owed dues 0 = (onDay owed dues 0).sum := by
  simp [through, onDay]

theorem through_succ (owed : Bool) (dues : List Due) (day : Nat) :
    through owed dues (day + 1) = through owed dues day + (onDay owed dues (day + 1)).sum := by
  unfold through onDay
  induction dues with
  | nil => simp
  | cons d rest ih =>
    simp only [List.filter_cons]
    cases hc : d.counts
    · simpa [hc] using ih
    · simp only [Bool.true_and, decide_eq_true_eq]
      by_cases h1 : d.day.toNat ≤ day
      · have h2 : d.day.toNat ≤ day + 1 := by omega
        have h3 : ¬ d.day.toNat = day + 1 := by omega
        simp only [h1, h2, h3, ite_true, ite_false, List.map_cons, List.sum_cons]
        omega
      · by_cases h2 : d.day.toNat = day + 1
        · have h3 : d.day.toNat ≤ day + 1 := by omega
          rw [ite_eq_right h1, ite_eq_left h3, ite_eq_left h2, List.map_cons, List.sum_cons, List.map_cons, List.sum_cons]
          omega
        · have h3 : ¬ d.day.toNat ≤ day + 1 := by omega
          simp only [h1, h2, h3, ite_false]
          exact ih

theorem play_from (owed : Bool) (dues : List Due) (n : Nat) :
    ∀ (b start : Int) (s : Nat), b + (onDay owed dues s).sum = start + through owed dues s →
      ∀ k, k < n → (playDays b ((List.range' s n).map (onDay owed dues)))[k]? = some (start + through owed dues (s + k)) := by
  induction n with
  | zero => intro _ _ _ _ k hk; omega
  | succ n ih =>
    intro b start s h k hk
    rw [List.range'_succ, List.map_cons]
    simp only [playDays]
    cases k with
    | zero => simp [h]
    | succ k =>
      rw [List.getElem?_cons_succ, ih _ start (s + 1) _ k (by omega)]
      · congr 2; congr 1; omega
      · rw [h, through_succ]; omega

/-- **At the end of each day the account holds what it holds today and everything that is due by then, each once.** -/
theorem course_day (owed : Bool) (stored : Int) (dues : List Due) (n k : Nat) (h : k < n) :
    (course owed stored dues n)[k]? = some (flip owed stored + through owed dues k) := by
  unfold course
  rw [List.range_eq_range', play_from owed dues n _ (flip owed stored) 0 (by rw [through_zero]) k h]
  simp

/-- **What moves another account, has no rate, or is income that did not come on its day moves nothing here.** The page names
the currencies without a rate. -/
theorem others_move_nothing (owed : Bool) (stored : Int) (dues : List Due) (d : Due) (n : Nat) (h : d.counts = false) :
    course owed stored (d :: dues) n = course owed stored dues n := by
  have : onDay owed (d :: dues) = onDay owed dues := by
    funext day; simp [onDay, h]
  unfold course; rw [this]

theorem late_income_moves_nothing (owed : Bool) (stored : Int) (dues : List Due) (d : Due) (n : Nat) (h : d.lateIncome = true) :
    course owed stored (d :: dues) n = course owed stored dues n :=
  others_move_nothing owed stored dues d n (by simp [Due.counts, h])

theorem flip_sum (owed : Bool) (amounts : List Int) : (amounts.map (flip owed)).sum = flip owed amounts.sum := by
  induction amounts with
  | nil => cases owed <;> simp [Accounts.flip]
  | cons a rest ih => rw [List.map_cons, List.sum_cons, List.sum_cons, ih, flip_add]

/-- **When only entries are ahead, a day is expected to hold just what the books will say on it**, on a debt as well as on an
account that holds money: the balance that is stored today and the entries up to that day, read the way of the account. -/
theorem entries_come_as_booked (owed : Bool) (stored : Int) (dues : List Due) (n k : Nat) (h : k < n)
    (entries : ∀ d ∈ dues, d.entered = true) :
    (course owed stored dues n)[k]?
      = some (flip owed (stored + ((dues.filter fun d => d.counts && decide (d.day.toNat ≤ k)).map Due.amount).sum)) := by
  rw [course_day owed stored dues n k h, flip_add, ← flip_sum, List.map_map]
  congr 2
  unfold through
  congr 1
  apply List.map_congr_left
  intro d hd
  simp [Due.value, entries d (List.mem_filter.mp hd).1]

theorem course_length (owed : Bool) (stored : Int) (dues : List Due) (n : Nat) : (course owed stored dues n).length = n := by
  simp [course, playDays_length]

end CashFlux.AccountCourse
