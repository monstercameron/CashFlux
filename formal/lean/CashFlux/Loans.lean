/-
SPDX-License-Identifier: MIT

What a loan costs when more is paid on it, and the interest that is booked with a payment.
Go: internal/repay.
-/
import CashFlux.Amortize

namespace CashFlux.Loans
open CashFlux.Amortize

/-- What a payment leaves of a balance: nothing when it covers everything or settles the loan. -/
def rest (p q want b : Nat) (last : Bool) : Nat := b - part want (interest p q b) b last

theorem rest_le (p q : Nat) {want want' b b' : Nat} (last : Bool) (hw : want ≤ want') (hb : b' ≤ b)
    (h : interest p q b < want) : rest p q want' b' last ≤ rest p q want b last := by
  have hi := interest_mono p q hb
  unfold rest part
  cases last
  · simp only [Bool.false_or, decide_eq_true_eq]
    split <;> split <;> omega
  · simp

theorem interest_zero (p q : Nat) : ∀ n want settle, ((pay p q want settle n 0).map Row.interest).sum = 0
  | 0, _, _ => by simp [pay]
  | _ + 1, _, _ => by simp [pay]

/-- **Paying more never costs more interest, and never takes longer.** The same holds for owing less. -/
theorem more_never_costs_more (p q : Nat) (settle : Bool) (n : Nat) :
    ∀ want want' b b', want ≤ want' → b' ≤ b → interest p q b < want →
      ((pay p q want' settle n b').map Row.interest).sum ≤ ((pay p q want settle n b).map Row.interest).sum ∧
      (pay p q want' settle n b').length ≤ (pay p q want settle n b).length := by
  induction n with
  | zero => intro _ _ _ _ _ _ _; simp [pay]
  | succ n ih =>
    intro want want' b b' hw hb h
    by_cases h0' : b' = 0
    · subst h0'; simp [pay]
    · have h0 : b ≠ 0 := by omega
      have hr := rest_le p q (settle && n == 0) hw hb h
      have hi := interest_mono p q hb
      have hs : interest p q (rest p q want b (settle && n == 0)) < want :=
        Nat.lt_of_le_of_lt (interest_mono p q (Nat.sub_le _ _)) h
      have := ih want want' _ _ hw hr hs
      unfold rest at this
      unfold pay
      simp only [h0, h0', ite_false, List.map_cons, List.sum_cons, List.length_cons]
      omega

/-- Interest that is booked with a payment: that of the whole months since the payment before. -/
def since (p q months balance : Nat) : Nat := roundNat (balance * p * months) q

/-- One month is what a schedule charges, so the balance on record follows the schedule. -/
theorem since_one (p q balance : Nat) : since p q 1 balance = interest p q balance := by
  simp [since, interest]

/-- **Booking the interest takes nothing off the payment.** What is owed afterwards is what was owed
and the interest, less the whole payment; so the loan went down by the payment less the interest. -/
theorem booked (owed interest payment : Int) :
    (-owed - interest + payment) = -(owed + interest - payment) ∧
      owed - (owed + interest - payment) = payment - interest := by omega

/-- **The balance on record is the balance of the schedule**: a payment and its interest leave what
the schedule leaves. -/
theorem follows_schedule (p q want b : Nat) (h : interest p q b < want) (hb : want < b + interest p q b) :
    b + since p q 1 b - want = rest p q want b false := by
  rw [since_one]
  unfold rest part
  simp only [Bool.false_or, decide_eq_true_eq]
  split <;> omega

/-- **More owed or more months elapsed never lowers the interest.** -/
theorem since_mono (p q : Nat) {m1 m2 b1 b2 : Nat} (hm : m1 ≤ m2) (hb : b1 ≤ b2) :
    since p q m1 b1 ≤ since p q m2 b2 := by
  have h1 : b1 * p ≤ b2 * p := Nat.mul_le_mul_right p hb
  have h2 : b1 * p * m1 ≤ b2 * p * m1 := Nat.mul_le_mul_right m1 h1
  have h3 : b2 * p * m1 ≤ b2 * p * m2 := Nat.mul_le_mul_left (b2 * p) hm
  exact Nat.div_le_div_right (by omega)

/-- One month in which payments were made on a loan: the calendar month number and the total paid
in that month. -/
structure PaymentMonth where
  month : Nat
  paid : Nat
  deriving DecidableEq, Repr

/-- The whole calendar months elapsed since the previous payment month, and at least one. -/
def gap (prev : Option Nat) (month : Nat) : Nat :=
  match prev with
  | none => 1
  | some p => if month > p then month - p else 1

/-- A month's booked interest and the owed balance left after the month's interest and payments. -/
structure BookedMonth where
  month : Nat
  interest : Nat
  balance : Nat
  deriving DecidableEq, Repr

/-- Recalculates booked interest forward in chronological order from an opening balance and an
optional prior payment month. Each month's interest is worked out from the balance left by earlier
months and the gap since the previous payment month. -/
def recalc (p q : Nat) : Nat → Option Nat → List PaymentMonth → List BookedMonth
  | _, _, [] => []
  | owed, prev, e :: rest =>
    ⟨e.month, since p q (gap prev e.month) owed, owed + since p q (gap prev e.month) owed - e.paid⟩ ::
      recalc p q (owed + since p q (gap prev e.month) owed - e.paid) (some e.month) rest

/-- The owed balance left after a recalculated sequence, starting from `owed`. -/
def endBalance (owed : Nat) : List BookedMonth → Nat
  | [] => owed
  | r :: rest => endBalance r.balance rest

/-- The latest payment month in a sequence, or `prev` when empty. -/
def lastMonth (prev : Option Nat) : List PaymentMonth → Option Nat
  | [] => prev
  | e :: rest => lastMonth (some e.month) rest

/-- **Prefix stability and suffix recalculation.** Recalculating the whole history is the same as
keeping the prefix before an edit and recalculating only from the first affected month forward. -/
theorem recalc_append (p q : Nat) :
    ∀ (pre suf : List PaymentMonth) (owed : Nat) (prev : Option Nat),
      recalc p q owed prev (pre ++ suf) =
        recalc p q owed prev pre ++
          recalc p q (endBalance owed (recalc p q owed prev pre)) (lastMonth prev pre) suf
  | [], suf, owed, prev => by simp [recalc, endBalance, lastMonth]
  | e :: pre, suf, owed, prev => by
    simp only [List.cons_append, recalc, endBalance, lastMonth]
    exact congrArg (List.cons _) (recalc_append p q pre suf _ (some e.month))

/-- **One entry per payment month.** Recalculating produces one interest entry for each month in the
sequence. -/
theorem recalc_length (p q : Nat) :
    ∀ (entries : List PaymentMonth) (owed : Nat) (prev : Option Nat),
      (recalc p q owed prev entries).length = entries.length
  | [], _, _ => by simp [recalc]
  | e :: rest, owed, prev => by
    simp only [recalc, List.length_cons]
    exact congrArg Nat.succ (recalc_length p q rest _ (some e.month))

/-- No payment in the sequence exceeds what is owed with its month's interest. -/
def noOverpay (p q : Nat) : Nat → Option Nat → List PaymentMonth → Prop
  | _, _, [] => True
  | owed, prev, e :: rest =>
    e.paid ≤ owed + since p q (gap prev e.month) owed ∧
      noOverpay p q (owed + since p q (gap prev e.month) owed - e.paid) (some e.month) rest

/-- **The recalculated books tie out.** Opening balance plus every recalculated month's interest
equals every month's payments plus the closing balance. -/
theorem recalc_ties_out (p q : Nat) :
    ∀ (entries : List PaymentMonth) (owed : Nat) (prev : Option Nat),
      noOverpay p q owed prev entries →
      endBalance owed (recalc p q owed prev entries) + (entries.map PaymentMonth.paid).sum =
        owed + ((recalc p q owed prev entries).map BookedMonth.interest).sum
  | [], owed, _, _ => by simp [recalc, endBalance]
  | e :: rest, owed, prev, ⟨hle, hrest⟩ => by
    have ih := recalc_ties_out p q rest (owed + since p q (gap prev e.month) owed - e.paid) (some e.month) hrest
    simp only [recalc, endBalance, List.map_cons, List.sum_cons]
    omega

/-- **Out-of-order entry converges to chronological order.** On the $16,200 car loan at 7.4%
($620/month), April, May and June book $99.90, $96.69 and $93.47 of interest, whether May was
entered in order or after June. -/
theorem car_loan_three_months :
    (recalc 740 120000 1620000 none [⟨4, 62000⟩, ⟨5, 62000⟩, ⟨6, 62000⟩]).map BookedMonth.interest =
      [9990, 9669, 9347] := by decide

/-- **Removing May recalculates June.** When the May payment is removed from the $16,200 car loan at
7.4%, June spans two months on $15,679.90 and its interest is $193.39, not the stale $93.47. -/
theorem car_loan_may_removed :
    (recalc 740 120000 1620000 none [⟨4, 62000⟩, ⟨6, 62000⟩]).map BookedMonth.interest =
      [9990, 19339] := by decide

/-- One month in which payments were made on a loan, with the yearly rate numerator in effect on
its payment day (over the common denominator `q`) and an optional person-corrected interest amount. -/
structure RatedMonth where
  month : Nat
  paid : Nat
  rate : Nat
  corrected : Option Nat := none
  deriving DecidableEq, Repr

/-- The interest booked for one month: the person's corrected amount when set, otherwise the
estimated interest on `owed` at `e.rate / q` over the elapsed months. -/
def monthInterest (q owed : Nat) (prev : Option Nat) (e : RatedMonth) : Nat :=
  match e.corrected with
  | some c => c
  | none => since e.rate q (gap prev e.month) owed

/-- Recalculates booked interest forward when each month carries its own rate (for dated rate
changes) and an optional person-corrected amount (which is never overwritten). -/
def recalcRated (q : Nat) : Nat → Option Nat → List RatedMonth → List BookedMonth
  | _, _, [] => []
  | owed, prev, e :: rest =>
    let i := monthInterest q owed prev e
    ⟨e.month, i, owed + i - e.paid⟩ :: recalcRated q (owed + i - e.paid) (some e.month) rest

/-- The latest payment month in a rated sequence, or `prev` when empty. -/
def lastRatedMonth (prev : Option Nat) : List RatedMonth → Option Nat
  | [] => prev
  | e :: rest => lastRatedMonth (some e.month) rest

/-- **Uniform rate without corrections agrees with `recalc`.** -/
theorem recalcRated_uniform (p q : Nat) :
    ∀ (entries : List PaymentMonth) (owed : Nat) (prev : Option Nat),
      recalcRated q owed prev (entries.map fun e => ⟨e.month, e.paid, p, none⟩) =
        recalc p q owed prev entries
  | [], _, _ => by simp [recalcRated, recalc]
  | e :: rest, owed, prev => by
    simp only [List.map_cons, recalcRated, monthInterest, recalc]
    exact congrArg (List.cons _) (recalcRated_uniform p q rest _ (some e.month))

/-- **History stays under dated rate changes.** Changing rates or payments in a suffix `suf`
leaves every booked month in the prefix `pre` untouched and starts `suf` from the balance left
after `pre`. -/
theorem recalcRated_append (q : Nat) :
    ∀ (pre suf : List RatedMonth) (owed : Nat) (prev : Option Nat),
      recalcRated q owed prev (pre ++ suf) =
        recalcRated q owed prev pre ++
          recalcRated q (endBalance owed (recalcRated q owed prev pre)) (lastRatedMonth prev pre) suf
  | [], suf, owed, prev => by simp [recalcRated, endBalance, lastRatedMonth]
  | e :: pre, suf, owed, prev => by
    simp only [List.cons_append, recalcRated, endBalance, lastRatedMonth]
    exact congrArg (List.cons _) (recalcRated_append q pre suf _ (some e.month))

/-- **A person's corrected interest is never overwritten**, regardless of the running balance,
elapsed months or current rate. -/
theorem recalcRated_corrected_stays (q owed : Nat) (prev : Option Nat) (m paid r c : Nat)
    (rest : List RatedMonth) :
    (recalcRated q owed prev (⟨m, paid, r, some c⟩ :: rest)).head?.map BookedMonth.interest = some c := by
  simp [recalcRated, monthInterest]

/-- **One entry per payment month.** -/
theorem recalcRated_length (q : Nat) :
    ∀ (entries : List RatedMonth) (owed : Nat) (prev : Option Nat),
      (recalcRated q owed prev entries).length = entries.length
  | [], _, _ => by simp [recalcRated]
  | e :: rest, owed, prev => by
    simp only [recalcRated, List.length_cons]
    exact congrArg Nat.succ (recalcRated_length q rest _ (some e.month))

/-- No payment in a rated sequence exceeds what is owed with its month's interest. -/
def noOverpayRated (q : Nat) : Nat → Option Nat → List RatedMonth → Prop
  | _, _, [] => True
  | owed, prev, e :: rest =>
    let i := monthInterest q owed prev e
    e.paid ≤ owed + i ∧ noOverpayRated q (owed + i - e.paid) (some e.month) rest

/-- **The rated and corrected books tie out.** Opening balance plus every month's interest
(estimated at that month's rate or corrected by a person) equals every month's payments plus the
closing balance. -/
theorem recalcRated_ties_out (q : Nat) :
    ∀ (entries : List RatedMonth) (owed : Nat) (prev : Option Nat),
      noOverpayRated q owed prev entries →
      endBalance owed (recalcRated q owed prev entries) + (entries.map RatedMonth.paid).sum =
        owed + ((recalcRated q owed prev entries).map BookedMonth.interest).sum
  | [], owed, _, _ => by simp [recalcRated, endBalance]
  | e :: rest, owed, prev, ⟨hle, hrest⟩ => by
    have ih := recalcRated_ties_out q rest (owed + monthInterest q owed prev e - e.paid) (some e.month) hrest
    simp only [recalcRated, endBalance, List.map_cons, List.sum_cons]
    omega

/-- **Corrected May feeds June.** On the $16,200 car loan at 7.4% ($620/month), correcting May to
$98.00 keeps May at $98.00 and leaves June on $15,678.00, booking $96.68. -/
theorem car_loan_corrected_may_feeds_june :
    (recalcRated 120000 1620000 none [⟨5, 62000, 740, some 9800⟩, ⟨6, 62000, 740, none⟩]).map BookedMonth.interest =
      [9800, 9668] := by decide

/-- **A rate rise in December leaves January to November untouched.** On a $300,000 loan at 6%
with $1,800 paid January to November, raising the rate to 7% from December keeps balance after
November at $296,616.25 and books $1,730.26 in December, avoiding the $2,817.41 jump ($299,433.66)
that rewriting all eleven months at 7% would cause. -/
theorem home_loan_rate_rise_december :
    let janToNov (r : Nat) : List RatedMonth :=
      [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11].map fun m => ⟨m, 180000, r, none⟩
    let atSix := recalcRated 120000 30000000 none (janToNov 600)
    let withRise := recalcRated 120000 30000000 none (janToNov 600 ++ [⟨12, 180000, 700, none⟩])
    let rewritten := recalcRated 120000 30000000 none (janToNov 700)
    withRise.take 11 = atSix ∧
      endBalance 30000000 atSix = 29661625 ∧
      endBalance 30000000 rewritten - endBalance 30000000 atSix = 281741 ∧
      (withRise.drop 11).map BookedMonth.interest = [173026] := by decide

/-- Half a payment, rounded up, so that two halves are never less than the payment. -/
def half (payment : Nat) : Nat := (payment + 1) / 2

/-- What 26 halves a year are more than twelve payments. -/
def moreAYear (payment : Nat) : Nat := 26 * half payment - 12 * payment

/-- **Half every two weeks is one payment more each year**, and at most 13 minor units on top because
half a unit cannot be paid. -/
theorem two_weeks (payment : Nat) : payment ≤ moreAYear payment ∧ moreAYear payment ≤ payment + 13 := by
  unfold moreAYear half; omega

/-- That amount for each month, to the nearest minor unit. -/
def weeksExtra (payment : Nat) : Nat := roundNat (moreAYear payment) 12

end CashFlux.Loans
