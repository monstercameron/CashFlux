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

/-- One month in which payments were made on a loan, with an optional person-corrected interest amount. -/
structure RatedMonth where
  month : Nat
  paid : Nat
  corrected : Option Nat := none
  deriving DecidableEq, Repr

/-- The yearly rates of the months that a payment is charged for, added up: that of its own month and of each one before
it since the previous payment. `rateIn` is the rate of a month as a numerator over the common denominator `q`: that of
the payment's day, or of the due date in a month in which nothing was paid (`repay.Book.charge`). -/
def ratesSince (rateIn : Nat → Nat) (prev : Option Nat) (month : Nat) : Nat :=
  ((List.range (gap prev month)).map fun back => rateIn (month - back)).sum

/-- The interest booked for one month: the person's corrected amount when set, otherwise the
estimated interest on `owed` for the elapsed months, each at its own rate, rounded once. -/
def monthInterest (q : Nat) (rateIn : Nat → Nat) (owed : Nat) (prev : Option Nat) (e : RatedMonth) : Nat :=
  match e.corrected with
  | some c => c
  | none => since (ratesSince rateIn prev e.month) q 1 owed

/-- **Months at one rate cost what so many months at it do.** -/
theorem ratesSince_uniform (p : Nat) (prev : Option Nat) (month : Nat) :
    ratesSince (fun _ => p) prev month = p * gap prev month := by
  unfold ratesSince
  generalize gap prev month = n
  induction n with
  | zero => simp
  | succ n ih => rw [List.range_succ, List.map_append, List.sum_append, ih]; simp [Nat.mul_succ]

/-- **Only rates up to the month of a payment count for it.** -/
theorem ratesSince_agree {f g : Nat → Nat} (prev : Option Nat) (month : Nat) (h : ∀ k ≤ month, f k = g k) :
    ratesSince f prev month = ratesSince g prev month := by
  unfold ratesSince
  exact congrArg List.sum (List.map_congr_left fun back _ => h _ (Nat.sub_le month back))

/-- Recalculates booked interest forward when each month has its own rate (for dated rate
changes) and an optional person-corrected amount (which is never overwritten). -/
def recalcRated (q : Nat) (r : Nat → Nat) : Nat → Option Nat → List RatedMonth → List BookedMonth
  | _, _, [] => []
  | owed, prev, e :: rest =>
    let i := monthInterest q r owed prev e
    ⟨e.month, i, owed + i - e.paid⟩ :: recalcRated q r (owed + i - e.paid) (some e.month) rest

/-- The latest payment month in a rated sequence, or `prev` when empty. -/
def lastRatedMonth (prev : Option Nat) : List RatedMonth → Option Nat
  | [] => prev
  | e :: rest => lastRatedMonth (some e.month) rest

/-- **Uniform rate without corrections agrees with `recalc`.** -/
theorem recalcRated_uniform (p q : Nat) :
    ∀ (entries : List PaymentMonth) (owed : Nat) (prev : Option Nat),
      recalcRated q (fun _ => p) owed prev (entries.map fun e => ⟨e.month, e.paid, none⟩) =
        recalc p q owed prev entries
  | [], _, _ => by simp [recalcRated, recalc]
  | e :: rest, owed, prev => by
    have hone : since (p * gap prev e.month) q 1 owed = since p q (gap prev e.month) owed := by
      simp [since, Nat.mul_assoc]
    simp only [List.map_cons, recalcRated, monthInterest, recalc, ratesSince_uniform, hone]
    exact congrArg (List.cons _) (recalcRated_uniform p q rest _ (some e.month))

/-- **History stays under dated rate changes.** Rates that differ only after a month leave what is booked up to it as it
is, also when a payment after it covers months before the change. -/
theorem recalcRated_history (q : Nat) {f g : Nat → Nat} (last : Nat) (h : ∀ k ≤ last, f k = g k) :
    ∀ (entries : List RatedMonth) (owed : Nat) (prev : Option Nat), (∀ e ∈ entries, e.month ≤ last) →
      recalcRated q f owed prev entries = recalcRated q g owed prev entries
  | [], _, _, _ => by simp [recalcRated]
  | e :: rest, owed, prev, hm => by
    have he : e.month ≤ last := hm e (by simp)
    have hi : monthInterest q f owed prev e = monthInterest q g owed prev e := by
      unfold monthInterest
      rw [ratesSince_agree prev e.month fun k hk => h k (Nat.le_trans hk he)]
    simp only [recalcRated, hi]
    exact congrArg (List.cons _) (recalcRated_history q last h rest _ _ fun x hx => hm x (by simp [hx]))

/-- Changing payments in a suffix `suf` leaves every booked month in the prefix `pre` untouched and starts `suf` from
the balance left after `pre`. -/
theorem recalcRated_append (q : Nat) (r : Nat → Nat) :
    ∀ (pre suf : List RatedMonth) (owed : Nat) (prev : Option Nat),
      recalcRated q r owed prev (pre ++ suf) =
        recalcRated q r owed prev pre ++
          recalcRated q r (endBalance owed (recalcRated q r owed prev pre)) (lastRatedMonth prev pre) suf
  | [], suf, owed, prev => by simp [recalcRated, endBalance, lastRatedMonth]
  | e :: pre, suf, owed, prev => by
    simp only [List.cons_append, recalcRated, endBalance, lastRatedMonth]
    exact congrArg (List.cons _) (recalcRated_append q r pre suf _ (some e.month))

/-- **A person's corrected interest is never overwritten**, regardless of the running balance,
elapsed months or current rate. -/
theorem recalcRated_corrected_stays (q : Nat) (r : Nat → Nat) (owed : Nat) (prev : Option Nat) (m paid c : Nat)
    (rest : List RatedMonth) :
    (recalcRated q r owed prev (⟨m, paid, some c⟩ :: rest)).head?.map BookedMonth.interest = some c := by
  simp [recalcRated, monthInterest]

/-- **One entry per payment month.** -/
theorem recalcRated_length (q : Nat) (r : Nat → Nat) :
    ∀ (entries : List RatedMonth) (owed : Nat) (prev : Option Nat),
      (recalcRated q r owed prev entries).length = entries.length
  | [], _, _ => by simp [recalcRated]
  | e :: rest, owed, prev => by
    simp only [recalcRated, List.length_cons]
    exact congrArg Nat.succ (recalcRated_length q r rest _ (some e.month))

/-- No payment in a rated sequence exceeds what is owed with its month's interest. -/
def noOverpayRated (q : Nat) (r : Nat → Nat) : Nat → Option Nat → List RatedMonth → Prop
  | _, _, [] => True
  | owed, prev, e :: rest =>
    let i := monthInterest q r owed prev e
    e.paid ≤ owed + i ∧ noOverpayRated q r (owed + i - e.paid) (some e.month) rest

/-- **The rated and corrected books tie out.** Opening balance plus every month's interest
(estimated at that month's rate or corrected by a person) equals every month's payments plus the
closing balance. -/
theorem recalcRated_ties_out (q : Nat) (r : Nat → Nat) :
    ∀ (entries : List RatedMonth) (owed : Nat) (prev : Option Nat),
      noOverpayRated q r owed prev entries →
      endBalance owed (recalcRated q r owed prev entries) + (entries.map RatedMonth.paid).sum =
        owed + ((recalcRated q r owed prev entries).map BookedMonth.interest).sum
  | [], owed, _, _ => by simp [recalcRated, endBalance]
  | e :: rest, owed, prev, ⟨hle, hrest⟩ => by
    have ih := recalcRated_ties_out q r rest (owed + monthInterest q r owed prev e - e.paid) (some e.month) hrest
    simp only [recalcRated, endBalance, List.map_cons, List.sum_cons]
    omega

/-- **Corrected May feeds June.** On the $16,200 car loan at 7.4% ($620/month), correcting May to
$98.00 keeps May at $98.00 and leaves June on $15,678.00, booking $96.68. -/
theorem car_loan_corrected_may_feeds_june :
    (recalcRated 120000 (fun _ => 740) 1620000 none [⟨5, 62000, some 9800⟩, ⟨6, 62000, none⟩]).map BookedMonth.interest =
      [9800, 9668] := by decide

/-- **A rate rise in December leaves January to November untouched.** On a $300,000 loan at 6%
with $1,800 paid January to November, raising the rate to 7% from December keeps balance after
November at $296,616.25 and books $1,730.26 in December, avoiding the $2,817.41 jump ($299,433.66)
that rewriting all eleven months at 7% would cause. -/
theorem home_loan_rate_rise_december :
    let janToNov : List RatedMonth :=
      [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11].map fun m => ⟨m, 180000, none⟩
    let atSix := recalcRated 120000 (fun _ => 600) 30000000 none janToNov
    let withRise := recalcRated 120000 (fun m => if m < 12 then 600 else 700) 30000000 none (janToNov ++ [⟨12, 180000, none⟩])
    let rewritten := recalcRated 120000 (fun _ => 700) 30000000 none janToNov
    withRise.take 11 = atSix ∧
      endBalance 30000000 atSix = 29661625 ∧
      endBalance 30000000 rewritten - endBalance 30000000 atSix = 281741 ∧
      (withRise.drop 11).map BookedMonth.interest = [173026] := by decide

/-- **A missed month costs its own rate.** A loan is at 0% until March and at 6% from April. With $9,000 owed after
February and nothing paid in March, April books $45.00, and not the $90.00 of two months at 6%. -/
theorem missed_month_at_its_own_rate :
    (recalcRated 120000 (fun m => if m < 4 then 0 else 600) 940000 none [⟨2, 40000, none⟩, ⟨4, 40000, none⟩]).map
      BookedMonth.interest = [0, 4500] := by decide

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

/-! ### Dated interest-rate history (`domain.Account.WithRateChange` / `RateAPROn`) -/

/-- One entry in an account's rate history: `fromDay = none` is the initial rate before the first
dated change; `fromDay = some d` takes effect on calendar day `d`. `apr` is in hundredths of a
percent (basis points, e.g. 700 = 7.00%). -/
structure RateEntry where
  fromDay : Option Nat
  apr : Nat
  deriving DecidableEq, Repr

/-- The rate fields of an account: `current` (`InterestRateAPR`) and dated `history` (`RateHistory`). -/
structure RateAccount where
  current : Option Nat
  history : List RateEntry
  deriving DecidableEq, Repr

/-- Order on optional start days: `none` (initial rate) precedes every dated change `some d`. -/
def fromLe : Option Nat → Option Nat → Bool
  | none, _ => true
  | some _, none => false
  | some a, some b => decide (a ≤ b)

/-- Inserts an entry into a rate history in ascending `fromDay` order (stable on ties). -/
def insertRateEntry (x : RateEntry) : List RateEntry → List RateEntry
  | [] => [x]
  | y :: ys => if fromLe y.fromDay x.fromDay then y :: insertRateEntry x ys else x :: y :: ys

/-- Models `domain.Account.RateAPROn(day)`: picks the latest entry whose start day is `none` or
`≤ day`. When `history` is non-empty and no entry applies on or before `day`, returns `none`
(never falling back to `current`). -/
def rateAPROn (a : RateAccount) (day : Nat) : Option Nat :=
  match a.history with
  | [] => a.current
  | _ :: _ =>
    match a.current with
    | none => none
    | some _ =>
      let best := a.history.foldl (fun (acc : Option (Option Nat × Nat)) rc =>
        match rc.fromDay with
        | none =>
          match acc with
          | none => some (none, rc.apr)
          | some (none, _) => some (none, rc.apr)
          | some (some _, _) => acc
        | some f =>
          if f ≤ day then
            match acc with
            | none => some (some f, rc.apr)
            | some (none, _) => some (some f, rc.apr)
            | some (some bf, _) => if bf ≤ f then some (some f, rc.apr) else acc
          else acc) none
      best.map Prod.snd

/-- Models `domain.Account.WithRateChange(apr, fromDay)`: keeps prior entries strictly before
`fromDay` (or seeds the initial `none` entry when `history` was empty and `current = some r`),
inserts `(some fromDay, apr)`, and sets `current := some apr`. When `current = none`, days before
`fromDay` stay unrated. -/
def withRateChange (a : RateAccount) (apr : Nat) (fromDay : Nat) : RateAccount :=
  let kept : List RateEntry :=
    match a.current with
    | none => []
    | some r =>
      match a.history with
      | [] => [⟨none, r⟩]
      | _ :: _ => a.history.filter fun rc =>
          match rc.fromDay with
          | none => true
          | some f => decide (f < fromDay)
  ⟨some apr, insertRateEntry ⟨some fromDay, apr⟩ kept⟩

/-- Models `domain.Account.WithCorrectedRate(apr)`: replaces the rate everywhere and clears
history. -/
def withCorrectedRate (apr : Option Nat) : RateAccount := ⟨apr, []⟩

/-- Single step of the `rateAPROn` fold over `history`. -/
def rateStep (day : Nat) (acc : Option (Option Nat × Nat)) (rc : RateEntry) :
    Option (Option Nat × Nat) :=
  match rc.fromDay with
  | none =>
    match acc with
    | none => some (none, rc.apr)
    | some (none, _) => some (none, rc.apr)
    | some (some _, _) => acc
  | some f =>
    if f ≤ day then
      match acc with
      | none => some (some f, rc.apr)
      | some (none, _) => some (some f, rc.apr)
      | some (some bf, _) => if bf ≤ f then some (some f, rc.apr) else acc
    else acc

private theorem rateAPROn_nonempty (r : Nat) (h : RateEntry) (t : List RateEntry) (day : Nat) :
    rateAPROn ⟨some r, h :: t⟩ day = ((h :: t).foldl (rateStep day) none).map Prod.snd := rfl

private theorem foldl_rateStep_insert_gt (day fromDay apr : Nat) (hlt : day < fromDay) :
    ∀ (xs : List RateEntry) (acc : Option (Option Nat × Nat)),
      (insertRateEntry ⟨some fromDay, apr⟩ xs).foldl (rateStep day) acc =
        xs.foldl (rateStep day) acc
  | [], acc => by
    simp only [insertRateEntry, List.foldl_cons, List.foldl_nil]
    have hnot : ¬(fromDay ≤ day) := by omega
    simp [rateStep, hnot]
  | y :: ys, acc => by
    unfold insertRateEntry
    split
    · simp only [List.foldl_cons]
      exact foldl_rateStep_insert_gt day fromDay apr hlt ys (rateStep day acc y)
    · simp only [List.foldl_cons]
      have hnot : ¬(fromDay ≤ day) := by omega
      have hskip : rateStep day acc ⟨some fromDay, apr⟩ = acc := by simp [rateStep, hnot]
      rw [hskip]

private theorem foldl_rateStep_filter_lt (day fromDay : Nat) (hlt : day < fromDay) :
    ∀ (xs : List RateEntry) (acc : Option (Option Nat × Nat)),
      (xs.filter fun rc => match rc.fromDay with | none => true | some f => decide (f < fromDay)).foldl
          (rateStep day) acc =
        xs.foldl (rateStep day) acc
  | [], acc => rfl
  | y :: ys, acc => by
    cases hy : y.fromDay with
    | none =>
      simp only [List.filter_cons, hy, ↓reduceIte, List.foldl_cons]
      exact foldl_rateStep_filter_lt day fromDay hlt ys (rateStep day acc y)
    | some f =>
      by_cases hltf : f < fromDay
      · simp only [List.filter_cons, hy, decide_eq_true hltf, ↓reduceIte, List.foldl_cons]
        exact foldl_rateStep_filter_lt day fromDay hlt ys (rateStep day acc y)
      · have hnot : ¬(f ≤ day) := by omega
        simp only [List.filter_cons, hy, decide_eq_false hltf, Bool.false_eq_true, ↓reduceIte,
          List.foldl_cons, rateStep, hnot]
        exact foldl_rateStep_filter_lt day fromDay hlt ys acc

/-- **A loan without a rate whose rate changed on `fromDay` has NO rate before `fromDay`.** -/
theorem withRateChange_nil_before_is_none (hist : List RateEntry) (apr fromDay day : Nat)
    (hlt : day < fromDay) :
    rateAPROn (withRateChange ⟨none, hist⟩ apr fromDay) day = none := by
  have hnot : ¬(fromDay ≤ day) := by omega
  simp [withRateChange, insertRateEntry, rateAPROn, hnot]

/-- **A dated rate change never alters the effective rate on any day strictly before `fromDay`**,
whether the account previously had no rate, a single rate, or an existing rate history. -/
theorem withRateChange_preserves_before (a : RateAccount) (apr fromDay day : Nat)
    (hlt : day < fromDay) :
    rateAPROn (withRateChange a apr fromDay) day = rateAPROn a day := by
  cases a with
  | mk cur hist =>
    cases cur with
    | none =>
      cases hist with
      | nil =>
        simpa [rateAPROn] using withRateChange_nil_before_is_none [] apr fromDay day hlt
      | cons h t =>
        simpa [rateAPROn] using withRateChange_nil_before_is_none (h :: t) apr fromDay day hlt
    | some r =>
      cases hist with
      | nil =>
        have hnot : ¬(fromDay ≤ day) := by omega
        simp [withRateChange, insertRateEntry, fromLe, rateAPROn, hnot]
      | cons h t =>
        unfold withRateChange
        dsimp only
        cases hkeep : ((h :: t).filter fun rc =>
            match rc.fromDay with | none => true | some f => decide (f < fromDay)) with
        | nil =>
          have hfl := foldl_rateStep_filter_lt day fromDay hlt (h :: t) none
          rw [hkeep] at hfl
          have hnot : ¬(fromDay ≤ day) := by omega
          change ((insertRateEntry ⟨some fromDay, apr⟩ []).foldl (rateStep day) none).map Prod.snd =
            ((h :: t).foldl (rateStep day) none).map Prod.snd
          rw [← hfl]
          simp [insertRateEntry, rateStep, hnot]
        | cons k ks =>
          have hfl := foldl_rateStep_filter_lt day fromDay hlt (h :: t) none
          rw [hkeep] at hfl
          have hins := foldl_rateStep_insert_gt day fromDay apr hlt (k :: ks) none
          have hne : insertRateEntry ⟨some fromDay, apr⟩ (k :: ks) ≠ [] := by
            unfold insertRateEntry; split <;> simp
          cases hres : insertRateEntry ⟨some fromDay, apr⟩ (k :: ks) with
          | nil => exact absurd hres hne
          | cons x xs =>
            rw [rateAPROn_nonempty, rateAPROn_nonempty, ← hres, hins, hfl]

private def accBefore (fromDay : Nat) : Option (Option Nat × Nat) → Prop
  | none => True
  | some (none, _) => True
  | some (some bf, _) => bf < fromDay

private theorem rateStep_preserves_accBefore (day fromDay : Nat) (acc : Option (Option Nat × Nat))
    (y : RateEntry) (hacc : accBefore fromDay acc)
    (hy : match y.fromDay with | none => True | some f => f < fromDay) :
    accBefore fromDay (rateStep day acc y) := by
  cases y with
  | mk fd apr =>
    cases fd with
    | none =>
      cases acc with
      | none => trivial
      | some p =>
        cases p with
        | mk pfd papr =>
          cases pfd with
          | none => trivial
          | some bf => simpa [rateStep, accBefore] using hacc
    | some f =>
      dsimp only at hy
      by_cases hfd : f ≤ day
      · cases acc with
        | none => simpa [rateStep, hfd, accBefore] using hy
        | some p =>
          cases p with
          | mk pfd papr =>
            cases pfd with
            | none => simpa [rateStep, hfd, accBefore] using hy
            | some bf =>
              by_cases hbf : bf ≤ f
              · simpa [rateStep, hfd, hbf, accBefore] using hy
              · simpa [rateStep, hfd, hbf, accBefore] using hacc
      · simpa [rateStep, hfd] using hacc

private theorem foldl_rateStep_at_least (day fromDay apr : Nat) (hle : fromDay ≤ day) :
    ∀ (xs : List RateEntry) (acc : Option (Option Nat × Nat)),
      (∀ rc ∈ xs, match rc.fromDay with | none => True | some f => f < fromDay) →
      accBefore fromDay acc →
      (insertRateEntry ⟨some fromDay, apr⟩ xs).foldl (rateStep day) acc = some (some fromDay, apr)
  | [], acc, _, hacc => by
    simp only [insertRateEntry, List.foldl_cons, List.foldl_nil, rateStep, hle, ↓reduceIte]
    cases acc with
    | none => rfl
    | some p =>
      cases p with
      | mk pfd papr =>
        cases pfd with
        | none => rfl
        | some bf =>
          dsimp only [accBefore] at hacc
          have hbf : bf ≤ fromDay := by omega
          simp [hbf]
  | y :: ys, acc, hxs, hacc => by
    have hy : match y.fromDay with | none => True | some f => f < fromDay := hxs y (by simp)
    have hleY : fromLe y.fromDay (some fromDay) = true := by
      cases h : y.fromDay with
      | none => rfl
      | some f => rw [h] at hy; simp [fromLe]; omega
    have hacc' := rateStep_preserves_accBefore day fromDay acc y hacc hy
    simp only [insertRateEntry, hleY, ↓reduceIte, List.foldl_cons]
    exact foldl_rateStep_at_least day fromDay apr hle ys (rateStep day acc y)
      (fun rc hrc => hxs rc (by simp [hrc])) hacc'

/-- **On or after `fromDay`, a dated rate change takes effect immediately.** -/
theorem withRateChange_at_or_after (a : RateAccount) (apr fromDay day : Nat)
    (hle : fromDay ≤ day) :
    rateAPROn (withRateChange a apr fromDay) day = some apr := by
  have hkeep : ∀ (kept : List RateEntry),
      (∀ rc ∈ kept, match rc.fromDay with | none => True | some f => f < fromDay) →
      rateAPROn ⟨some apr, insertRateEntry ⟨some fromDay, apr⟩ kept⟩ day = some apr := by
    intro kept hkept
    have hne : insertRateEntry ⟨some fromDay, apr⟩ kept ≠ [] := by
      cases kept with
      | nil => simp [insertRateEntry]
      | cons y ys => unfold insertRateEntry; split <;> simp
    cases hres : insertRateEntry ⟨some fromDay, apr⟩ kept with
    | nil => exact absurd hres hne
    | cons x xs =>
      rw [rateAPROn_nonempty, ← hres, foldl_rateStep_at_least day fromDay apr hle kept none hkept trivial]
      rfl
  unfold withRateChange
  cases hc : a.current with
  | none =>
    exact hkeep [] (fun _ h => nomatch h)
  | some r =>
    cases hh : a.history with
    | nil =>
      exact hkeep [⟨none, r⟩] (fun rc hrc => by simp at hrc; rw [hrc]; trivial)
    | cons h t =>
      apply hkeep
      intro rc hrc
      have hp := (List.mem_filter.mp hrc).2
      cases hf : rc.fromDay with
      | none => trivial
      | some f => rw [hf] at hp; exact of_decide_eq_true hp

/-- Interest booked for a payment on `day` on `a`: zero when `rateAPROn a day = none`, otherwise
`since apr 120000 months owed`. -/
def interestOn (a : RateAccount) (day months owed : Nat) : Nat :=
  match rateAPROn a day with
  | none => 0
  | some apr => since apr 120000 months owed

/-- **No interest is booked before `fromDay` when an unrated loan gains a rate on `fromDay`.** -/
theorem withRateChange_nil_no_interest_before (hist : List RateEntry) (apr fromDay day months owed : Nat)
    (hlt : day < fromDay) :
    interestOn (withRateChange ⟨none, hist⟩ apr fromDay) day months owed = 0 := by
  simp [interestOn, withRateChange_nil_before_is_none hist apr fromDay day hlt]

/-- Concrete check of Finding 1: an unrated $10,000 loan whose rate changes to 7% on June 1
(day 151 of 2026) has no rate on March 10 (day 68) and books $0 interest on April 10 (day 99),
then books 7% on June 10 (day 160). -/
theorem unrated_loan_june_rate_change_example :
    let a := withRateChange ⟨none, []⟩ 700 151
    rateAPROn a 68 = none ∧
      interestOn a 99 1 914000 = 0 ∧
      rateAPROn a 151 = some 700 ∧
      rateAPROn a 160 = some 700 := by decide

/-! ### Due-date interest (`repay.Book.chargeAnchor`, `internal/repay/interest_due.go`) -/

/-- A payment assigned to a due date (`Payments.allocate`). `due` is the due-date index, `paidDay` is
the calendar day on which it was made, `paid` is what arrives on the debt, and `corrected` is an
optional person-corrected interest amount. -/
structure DuePayment where
  due : Nat
  paidDay : Nat
  paid : Nat
  corrected : Option Nat := none
  deriving DecidableEq, Repr

/-- Projection from a due-date payment to its due-date interest input: `paidDay` plays no role. -/
def DuePayment.toRated (p : DuePayment) : RatedMonth := ⟨p.due, p.paid, p.corrected⟩

/-- Recalculates booked interest by due date (`repay.Book.chargeAnchor`): every due date costs one
month of interest at the rate that counts on that due date (`rateOnDue`), carried by the first
payment for that due date (plus any uncharged earlier due dates). -/
def recalcByDue (q : Nat) (rateOnDue : Nat → Nat) (owed : Nat) (prev : Option Nat)
    (ps : List DuePayment) : List BookedMonth :=
  recalcRated q rateOnDue owed prev (ps.map DuePayment.toRated)

/-- **Paying early or late for the same due dates books the exact same interest and balances.**
Interest follows the due dates, never the calendar months of the payment days. -/
theorem recalcByDue_independent_of_paidDay (q : Nat) (rateOnDue : Nat → Nat) (owed : Nat)
    (prev : Option Nat) (ps1 ps2 : List DuePayment)
    (h : ps1.map DuePayment.toRated = ps2.map DuePayment.toRated) :
    recalcByDue q rateOnDue owed prev ps1 = recalcByDue q rateOnDue owed prev ps2 := by
  simp [recalcByDue, h]

/-- **Consecutive due dates always cost one month of interest each**, regardless of which calendar
months the payments fell in. -/
theorem gap_consecutive_due (d : Nat) : gap (some d) (d + 1) = 1 := by
  unfold gap; simp

/-- **The due-date interest books tie out**: opening balance plus total booked interest equals total
payments plus closing balance. -/
theorem recalcByDue_ties_out (q : Nat) (rateOnDue : Nat → Nat) (owed : Nat) (prev : Option Nat)
    (ps : List DuePayment) (h : noOverpayRated q rateOnDue owed prev (ps.map DuePayment.toRated)) :
    endBalance owed (recalcByDue q rateOnDue owed prev ps) + (ps.map DuePayment.paid).sum =
      owed + ((recalcByDue q rateOnDue owed prev ps).map BookedMonth.interest).sum := by
  have hpaid : ((ps.map DuePayment.toRated).map RatedMonth.paid) = ps.map DuePayment.paid := by
    simp [DuePayment.toRated]
  have ht := recalcRated_ties_out q rateOnDue (ps.map DuePayment.toRated) owed prev h
  rw [hpaid] at ht
  exact ht

/-- **Owing less or paying more on the same due dates never costs more interest and never leaves a
higher balance.** -/
theorem recalcByDue_more_never_costs_more (q : Nat) (rateOnDue : Nat → Nat) :
    ∀ (ps ps' : List DuePayment) (owed owed' : Nat) (prev : Option Nat),
      owed' ≤ owed →
      ps.length = ps'.length →
      (∀ i (h1 : i < ps.length) (h2 : i < ps'.length),
        ps[i].due = ps'[i].due ∧ ps[i].paid ≤ ps'[i].paid ∧
        ps[i].corrected = none ∧ ps'[i].corrected = none) →
      ((recalcByDue q rateOnDue owed' prev ps').map BookedMonth.interest).sum ≤
        ((recalcByDue q rateOnDue owed prev ps).map BookedMonth.interest).sum ∧
      endBalance owed' (recalcByDue q rateOnDue owed' prev ps') ≤
        endBalance owed (recalcByDue q rateOnDue owed prev ps)
  | [], [], owed, owed', _, ho, _, _ => by
    simp [recalcByDue, recalcRated, endBalance, ho]
  | _ :: _, [], _, _, _, _, hlen, _ => by simp at hlen
  | [], _ :: _, _, _, _, _, hlen, _ => by simp at hlen
  | e :: rest, e' :: rest', owed, owed', prev, ho, hlen, hall => by
    have h0 := hall 0 (by simp) (by simp)
    simp only [List.getElem_cons_zero] at h0
    obtain ⟨hdue, hpaid, hc, hc'⟩ := h0
    have hi : monthInterest q rateOnDue owed' prev e'.toRated ≤
        monthInterest q rateOnDue owed prev e.toRated := by
      simp only [monthInterest, DuePayment.toRated, hc, hc', hdue]
      exact since_mono (ratesSince rateOnDue prev e'.due) q (Nat.le_refl 1) ho
    have hb : owed' + monthInterest q rateOnDue owed' prev e'.toRated - e'.paid ≤
        owed + monthInterest q rateOnDue owed prev e.toRated - e.paid := by omega
    have hrest : ∀ i (h1 : i < rest.length) (h2 : i < rest'.length),
        rest[i].due = rest'[i].due ∧ rest[i].paid ≤ rest'[i].paid ∧
        rest[i].corrected = none ∧ rest'[i].corrected = none := by
      intro i h1 h2
      have := hall (i + 1) (Nat.succ_lt_succ h1) (Nat.succ_lt_succ h2)
      simpa using this
    have ih := recalcByDue_more_never_costs_more q rateOnDue rest rest'
      (owed + monthInterest q rateOnDue owed prev e.toRated - e.paid)
      (owed' + monthInterest q rateOnDue owed' prev e'.toRated - e'.paid)
      (some e.due) hb (by simpa using hlen) hrest
    simp only [recalcByDue, List.map_cons, recalcRated, endBalance, List.sum_cons,
      DuePayment.toRated, hdue] at hi ih ⊢
    omega

/-- **The $200,000 mortgage at 6% ($1,500/mo, due day 10) paid early on December 29 for January 10
and on February 10 books $1,000.00 and $997.50 — identical to paying on January 10 and February 10 —
avoiding the $997.50 phantom second month ($1,995.00) of calendar-month counting.** -/
theorem mortgage_dec29_jan10_feb10 :
    let early := recalcByDue 120000 (fun _ => 600) 20000000 none
      [⟨1, 363, 150000, none⟩, ⟨2, 406, 150000, none⟩]
    let onTime := recalcByDue 120000 (fun _ => 600) 20000000 none
      [⟨1, 375, 150000, none⟩, ⟨2, 406, 150000, none⟩]
    let calendarBug := recalc 600 120000 20000000 none [⟨0, 150000⟩, ⟨2, 150000⟩]
    early = onTime ∧
      early.map BookedMonth.interest = [100000, 99750] ∧
      endBalance 20000000 early = 19899750 ∧
      calendarBug.map BookedMonth.interest = [100000, 199500] := by decide

/-- **A rate change follows the due date, not the payment day.** On $9,000 at 6% until April 14 and
9% from April 15: March 15 paid late on April 14 costs March 15's 6% ($45.00), while April 15 paid
early on April 14 (after March 15 was paid) costs April 15's 9% ($64.84 on $8,645.00). -/
theorem due_date_rate_change_example :
    let rateOnDue := fun d => if d < 4 then 600 else 900
    (recalcByDue 120000 rateOnDue 900000 none [⟨3, 104, 40000, none⟩]).map BookedMonth.interest = [4500] ∧
      (recalcByDue 120000 rateOnDue 900000 none
        [⟨3, 74, 40000, none⟩, ⟨4, 104, 40000, none⟩]).map BookedMonth.interest = [4500, 6484] := by decide

/-! ### Post-confirmation promotion of pre-confirmation part payments (`7a9d33b9d`) -/

/-- One payment, in full or in part, assigned to due date `due`, made on calendar day `paidDay`. -/
structure DuePaymentPart where
  due : Nat
  paidDay : Nat
  paid : Nat
  deriving DecidableEq, Repr

/-- Sum of `rateOnDue` over every due date in `[start, target]` not already in `charged`. -/
def unchargedRates (rateOnDue : Nat → Nat) (charged : List Nat) (start target : Nat) : Nat :=
  if target < start then 0
  else ((List.range (target + 1 - start)).map fun k =>
    let d := start + k
    if d ∈ charged then 0 else rateOnDue d).sum

/-- Due dates in `[start, target]` added to `charged`. -/
def markRange (charged : List Nat) (start target : Nat) : List Nat :=
  if target < start then charged
  else ((List.range (target + 1 - start)).map (start + ·)) ++ charged

/-- Recalculates booked post-confirmation interest over a chronological sequence of (full or
part) payments when the balance was confirmed on `confDay` and the first due date strictly after
confirmation is `firstDueAfter`:
- Payments strictly before `confDay` lower `owed` without booking interest and do NOT mark a
  post-confirmation due date (`due ≥ firstDueAfter`) as charged (`promotePostConfirmAnchors`).
- The first payment on or after `confDay` assigned to an uncharged due date `due ≥ firstDueAfter`
  carries one month of interest for every uncharged due date in `[firstDueAfter, due]` at
  `rateOnDue`, on the balance remaining before that payment. -/
def recalcByDueConfirmedAux (q : Nat) (rateOnDue : Nat → Nat) (confDay firstDueAfter : Nat) :
    Nat → List Nat → List DuePaymentPart → List BookedMonth × Nat
  | owed, _, [] => ([], owed)
  | owed, charged, p :: rest =>
    if p.paidDay < confDay then
      recalcByDueConfirmedAux q rateOnDue confDay firstDueAfter (owed - p.paid) charged rest
    else if p.due < firstDueAfter || p.due ∈ charged then
      recalcByDueConfirmedAux q rateOnDue confDay firstDueAfter (owed - p.paid) charged rest
    else
      let r := unchargedRates rateOnDue charged firstDueAfter p.due
      let i := since r q 1 owed
      let owed' := owed + i - p.paid
      let charged' := markRange charged firstDueAfter p.due
      let (more, finalOwed) := recalcByDueConfirmedAux q rateOnDue confDay firstDueAfter owed' charged' rest
      (⟨p.due, i, owed'⟩ :: more, finalOwed)

/-- Booked post-confirmation interest entries and final owed balance under `recalcByDueConfirmedAux`. -/
def recalcByDueConfirmed (q : Nat) (rateOnDue : Nat → Nat) (owed confDay firstDueAfter : Nat)
    (parts : List DuePaymentPart) : List BookedMonth × Nat :=
  recalcByDueConfirmedAux q rateOnDue confDay firstDueAfter owed [] parts

/-- No payment in the part sequence exceeds the balance owed at that step. -/
def noOverpayConfirmed (q : Nat) (rateOnDue : Nat → Nat) (confDay firstDueAfter : Nat) :
    Nat → List Nat → List DuePaymentPart → Prop
  | _, _, [] => True
  | owed, charged, p :: rest =>
    if p.paidDay < confDay then
      p.paid ≤ owed ∧ noOverpayConfirmed q rateOnDue confDay firstDueAfter (owed - p.paid) charged rest
    else if p.due < firstDueAfter || p.due ∈ charged then
      p.paid ≤ owed ∧ noOverpayConfirmed q rateOnDue confDay firstDueAfter (owed - p.paid) charged rest
    else
      let i := since (unchargedRates rateOnDue charged firstDueAfter p.due) q 1 owed
      p.paid ≤ owed + i ∧
        noOverpayConfirmed q rateOnDue confDay firstDueAfter (owed + i - p.paid)
          (markRange charged firstDueAfter p.due) rest

/-- **Confirmed due-date recalculation with part payments ties out.** Opening balance plus total
booked post-confirmation interest equals total payments plus closing balance. -/
theorem recalcByDueConfirmedAux_ties_out (q : Nat) (rateOnDue : Nat → Nat) (confDay firstDueAfter : Nat) :
    ∀ (parts : List DuePaymentPart) (owed : Nat) (charged : List Nat),
      noOverpayConfirmed q rateOnDue confDay firstDueAfter owed charged parts →
      let res := recalcByDueConfirmedAux q rateOnDue confDay firstDueAfter owed charged parts
      res.2 + (parts.map DuePaymentPart.paid).sum =
        owed + (res.1.map BookedMonth.interest).sum
  | [], owed, _, _ => by simp [recalcByDueConfirmedAux]
  | p :: rest, owed, charged, h => by
    unfold recalcByDueConfirmedAux
    unfold noOverpayConfirmed at h
    by_cases hpre : p.paidDay < confDay
    · simp only [hpre, ↓reduceIte] at h ⊢
      have ih := recalcByDueConfirmedAux_ties_out q rateOnDue confDay firstDueAfter rest (owed - p.paid) charged h.2
      simp only [List.map_cons, List.sum_cons]
      omega
    · simp only [hpre, ↓reduceIte] at h ⊢
      by_cases hskip : (p.due < firstDueAfter || p.due ∈ charged) = true
      · simp only [hskip, ↓reduceIte] at h ⊢
        have ih := recalcByDueConfirmedAux_ties_out q rateOnDue confDay firstDueAfter rest (owed - p.paid) charged h.2
        simp only [List.map_cons, List.sum_cons]
        omega
      · simp only [hskip, Bool.false_eq_true, ↓reduceIte] at h ⊢
        have ih := recalcByDueConfirmedAux_ties_out q rateOnDue confDay firstDueAfter rest
          (owed + since (unchargedRates rateOnDue charged firstDueAfter p.due) q 1 owed - p.paid)
          (markRange charged firstDueAfter p.due) h.2
        simp only [List.map_cons, List.sum_cons]
        omega

/-- **A part payment before confirmation completed after confirmation still carries interest**
(`7a9d33b9d`): when `p1` (paid before `confDay`) and `p2` (paid on or after `confDay`) both belong
to `d = firstDueAfter`, `p2` carries one month of interest on `owed - p1.paid`. -/
theorem pre_confirm_partial_completed_after_carries_interest
    (q : Nat) (rateOnDue : Nat → Nat) (owed confDay d d1 d2 pay1 pay2 : Nat)
    (h1 : d1 < confDay) (h2 : ¬(d2 < confDay)) :
    (recalcByDueConfirmed q rateOnDue owed confDay d [⟨d, d1, pay1⟩, ⟨d, d2, pay2⟩]).1 =
      [⟨d, since (rateOnDue d) q 1 (owed - pay1),
        (owed - pay1) + since (rateOnDue d) q 1 (owed - pay1) - pay2⟩] := by
  have hun : unchargedRates rateOnDue [] d d = rateOnDue d := by
    simp [unchargedRates]
  simp [recalcByDueConfirmed, recalcByDueConfirmedAux, h1, h2, hun]

/-- Concrete check of `7a9d33b9d` (`TestPartialPreConfirmationPaymentCompletingAfterConfirmationCarriesInterest`):
$5,000.00 @ 6%, confirmed June 20 (day 20), $149.99 paid June 18 (day 18) and $0.01 paid July 5
(day 35) for July 5 (due 7) books $24.25 of interest on $4,850.01 and leaves $4,874.25 owed. -/
theorem partial_pre_confirm_completed_after_example :
    let res := recalcByDueConfirmed 120000 (fun _ => 600) 500000 20 7
      [⟨7, 18, 14999⟩, ⟨7, 35, 1⟩]
    res.1.map BookedMonth.interest = [2425] ∧ res.2 = 487425 := by decide

/-! ### Due-date taxes and insurance alongside due-date interest (`repay.Book.paidDues`) -/

/-- One payment in a due date's window: `due` is the due date of its window and `paid` the amount
arriving on the loan. -/
structure WindowPayment where
  due : Nat
  paid : Nat
  deriving DecidableEq, Repr

/-- What one payment books: the due date it targeted, its booked interest, its booked taxes &
insurance, and the balance left owed. -/
structure WindowBooked where
  due : Nat
  interest : Nat
  taxes : Nat
  balance : Nat
  deriving DecidableEq, Repr

/-- Books due-date interest (first payment in a due date's window, carrying any uncharged earlier
due dates from `firstDue`) and taxes & insurance (once per due date, on the payment that completes
`minPay`), leaving any extra payment in an already-paid due date's window with 0 interest and 0
taxes (`repay.Book.paidDues` + `repay.Book.chargeAt`). -/
def bookDueWindowAux (q minPay escrow firstDue : Nat) (rateOnDue : Nat → Nat) :
    Nat → List Nat → List Nat → (Nat → Nat) → List WindowPayment → List WindowBooked × Nat
  | owed, _, _, _, [] => ([], owed)
  | owed, intCharged, taxBooked, got, p :: rest =>
    let i :=
      if p.due < firstDue || p.due ∈ intCharged then 0
      else since (unchargedRates rateOnDue intCharged firstDue p.due) q 1 owed
    let intCharged' :=
      if p.due < firstDue || p.due ∈ intCharged then intCharged
      else markRange intCharged firstDue p.due
    let prevGot := got p.due
    let newGot := prevGot + p.paid
    let tax := if p.due ∉ taxBooked && newGot ≥ minPay then escrow else 0
    let taxBooked' := if p.due ∉ taxBooked && newGot ≥ minPay then p.due :: taxBooked else taxBooked
    let got' := fun d => if d = p.due then newGot else got d
    let owed' := owed + i + tax - p.paid
    let (more, finalOwed) := bookDueWindowAux q minPay escrow firstDue rateOnDue owed' intCharged' taxBooked' got' rest
    (⟨p.due, i, tax, owed'⟩ :: more, finalOwed)

def bookDueWindow (q minPay escrow firstDue : Nat) (rateOnDue : Nat → Nat) (owed : Nat)
    (ps : List WindowPayment) : List WindowBooked × Nat :=
  bookDueWindowAux q minPay escrow firstDue rateOnDue owed [] [] (fun _ => 0) ps

/-- No payment exceeds the balance owed plus its booked interest and taxes. -/
def noOverpayWindow (q minPay escrow firstDue : Nat) (rateOnDue : Nat → Nat) :
    Nat → List Nat → List Nat → (Nat → Nat) → List WindowPayment → Prop
  | _, _, _, _, [] => True
  | owed, intCharged, taxBooked, got, p :: rest =>
    let i :=
      if p.due < firstDue || p.due ∈ intCharged then 0
      else since (unchargedRates rateOnDue intCharged firstDue p.due) q 1 owed
    let intCharged' :=
      if p.due < firstDue || p.due ∈ intCharged then intCharged
      else markRange intCharged firstDue p.due
    let newGot := got p.due + p.paid
    let tax := if p.due ∉ taxBooked && newGot ≥ minPay then escrow else 0
    let taxBooked' := if p.due ∉ taxBooked && newGot ≥ minPay then p.due :: taxBooked else taxBooked
    let got' := fun d => if d = p.due then newGot else got d
    p.paid ≤ owed + i + tax ∧
      noOverpayWindow q minPay escrow firstDue rateOnDue (owed + i + tax - p.paid) intCharged' taxBooked' got' rest

/-- **Unified due-date interest and taxes tie out**: opening balance plus all booked interest and
taxes equals all payments plus closing balance. -/
theorem bookDueWindowAux_ties_out (q minPay escrow firstDue : Nat) (rateOnDue : Nat → Nat) :
    ∀ (ps : List WindowPayment) (owed : Nat) (intCharged taxBooked : List Nat) (got : Nat → Nat),
      noOverpayWindow q minPay escrow firstDue rateOnDue owed intCharged taxBooked got ps →
      let res := bookDueWindowAux q minPay escrow firstDue rateOnDue owed intCharged taxBooked got ps
      res.2 + (ps.map WindowPayment.paid).sum =
        owed + (res.1.map WindowBooked.interest).sum + (res.1.map WindowBooked.taxes).sum
  | [], owed, _, _, _, _ => by simp [bookDueWindowAux]
  | p :: rest, owed, intCharged, taxBooked, got, h => by
    unfold bookDueWindowAux
    unfold noOverpayWindow at h
    dsimp only at h ⊢
    have ih := bookDueWindowAux_ties_out q minPay escrow firstDue rateOnDue rest _ _ _ _ h.2
    simp only [List.map_cons, List.sum_cons]
    omega

/-- **No due date ever receives taxes & insurance more than once** (`S/accounts-7/for-numbers.md`). -/
theorem bookDueWindowAux_tax_at_most_once (q minPay escrow firstDue : Nat) (rateOnDue : Nat → Nat) :
    ∀ (ps : List WindowPayment) (owed : Nat) (intCharged taxBooked : List Nat) (got : Nat → Nat) (d : Nat),
      d ∈ taxBooked →
      ∀ b ∈ (bookDueWindowAux q minPay escrow firstDue rateOnDue owed intCharged taxBooked got ps).1,
        b.due = d → b.taxes = 0
  | [], _, _, _, _, _, _, b, hb, _ => by simp [bookDueWindowAux] at hb
  | p :: rest, owed, intCharged, taxBooked, got, d, hd, b, hb, hbd => by
    unfold bookDueWindowAux at hb
    dsimp only at hb
    simp only [List.mem_cons] at hb
    rcases hb with rfl | hrest
    · dsimp only at hbd
      subst hbd
      simp [hd]
    · apply bookDueWindowAux_tax_at_most_once q minPay escrow firstDue rateOnDue rest _ _ _ _ d _ b hrest hbd
      split
      · exact List.mem_cons_of_mem _ hd
      · exact hd

/-- **The Dec 29 + Jan 15 mortgage from `S/accounts-7/for-numbers.md`**: $200,000 at 6%, $1,400/mo,
$200 taxes & insurance. Dec 29 (Jan 15's window) books $1,000 interest + $200 taxes ($199,800 owed);
a second $1,400 on Jan 15 (still Jan 15's window) books $0 interest and $0 taxes ($198,400 owed).
Continuing on Feb 15 books $992 interest + $200 taxes ($198,192 owed); skipping Feb 15 and paying
Mar 15 books 2 months of interest ($1,984) + $200 taxes ($199,184 owed). -/
theorem mortgage_dec29_jan15_no_double_tax :
    let withFeb := bookDueWindow 120000 140000 20000 1 (fun _ => 600) 20000000
      [⟨1, 140000⟩, ⟨1, 140000⟩, ⟨2, 140000⟩]
    let skipFeb := bookDueWindow 120000 140000 20000 1 (fun _ => 600) 20000000
      [⟨1, 140000⟩, ⟨1, 140000⟩, ⟨3, 140000⟩]
    withFeb.1.map WindowBooked.interest = [100000, 0, 99200] ∧
      withFeb.1.map WindowBooked.taxes = [20000, 0, 20000] ∧
      withFeb.2 = 19819200 ∧
      skipFeb.1.map WindowBooked.interest = [100000, 0, 198400] ∧
      skipFeb.1.map WindowBooked.taxes = [20000, 0, 20000] ∧
      skipFeb.2 = 19918400 := by decide

end CashFlux.Loans
