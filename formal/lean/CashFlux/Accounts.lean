/-
SPDX-License-Identifier: MIT

Correcting the balance of an account. Go: reconcile.Correction, reconcile.Stated.
Moving money between two accounts. Go: transfer.Leaving, transfer.Arriving.
Moving what an account holds beyond what it should keep. Go: sweep.Excess.
Rounding expenses up. Go: savings.RoundUpDelta, sweep.RoundUps.

An account that is a debt may store what is owed as a positive number (`owed = true`). People always
read and type money owed as a negative number.
-/
import CashFlux.Conversion

namespace CashFlux.Accounts

/-- A stored balance as a person reads it, and back: the same function does both. -/
def flip (owed : Bool) (amount : Int) : Int := if owed then -amount else amount

/-- The amount to book so that the balance becomes what the person says it is. -/
def correction (owed : Bool) (booked stated : Int) : Int := flip owed stated - booked

/-- Turning a balance around twice gives it back. -/
theorem flip_flip (owed : Bool) (amount : Int) : flip owed (flip owed amount) = amount := by
  cases owed <;> simp [flip]

/-- **After the correction the account shows what the person typed**, however it stores a debt. -/
theorem correction_reaches (owed : Bool) (booked stated : Int) :
    flip owed (booked + correction owed booked stated) = stated := by
  have : booked + correction owed booked stated = flip owed stated := by
    unfold correction; omega
  rw [this, flip_flip]

/-- Nothing is booked when the balance is already right. -/
theorem correction_none (owed : Bool) (booked stated : Int) (h : flip owed booked = stated) :
    correction owed booked stated = 0 := by
  subst h
  simp [correction, flip_flip]

/-- **A second correction replaces the first.** Working it out from the balance without the first
one gives the same end result as booking the second on top of it. -/
theorem correction_replaces (owed : Bool) (booked first second : Int) :
    correction owed booked second =
      correction owed booked first +
        correction owed (booked + correction owed booked first) second := by
  unfold correction; omega

/-- What to book on the account that money leaves. -/
def leaving (owed : Bool) (amount : Int) : Int := -flip owed amount

/-- What to book on the account that money arrives in. -/
def arriving (owed : Bool) (amount : Int) : Int := flip owed amount

/-- Booking a sum shows as the sum of what each part shows. -/
theorem flip_add (owed : Bool) (a b : Int) : flip owed (a + b) = flip owed a + flip owed b := by
  cases owed <;> simp [flip] <;> omega

/-- The account that money leaves shows that much less, whatever kind of account it is. -/
theorem leaving_shows (owed : Bool) (amount : Int) : flip owed (leaving owed amount) = -amount := by
  cases owed <;> simp [flip, leaving]

/-- The account that money arrives in shows that much more. A debt shrinks. -/
theorem arriving_shows (owed : Bool) (amount : Int) : flip owed (arriving owed amount) = amount := by
  simp [arriving, flip_flip]

/-- **Moving money makes nobody richer or poorer.** Only the fee is gone. -/
theorem transfer_keeps_worth (fromOwed toOwed : Bool) (fromBooked toBooked amount fee : Int) :
    flip fromOwed (fromBooked + leaving fromOwed amount + leaving fromOwed fee)
        + flip toOwed (toBooked + arriving toOwed amount)
      = flip fromOwed fromBooked + flip toOwed toBooked - fee := by
  rw [flip_add, flip_add, flip_add, leaving_shows, leaving_shows, arriving_shows]
  omega

/-- What arrives in the receiving currency when `amount` is converted at the exact rate
`num / den` (half away from zero). -/
def convertedArriving (num : Int) (den : Nat) (amount : Int) : Int :=
  convert num den amount

/-- What to book on the receiving account for a rate-converted cross-currency transfer. -/
def arrivingFX (toOwed : Bool) (num : Int) (den : Nat) (amount : Int) : Int :=
  arriving toOwed (convertedArriving num den amount)

/-- The exact exchange-rate difference, in `den`-scaled destination minor units, between what
arrived (`received`) and the exact converted principal (`amount * num / den`). Zero when the
conversion is exact. -/
def fxDrift (num : Int) (den : Nat) (amount received : Int) : Int :=
  received * (den : Int) - amount * num

/-- The receiving account shows the converted amount arriving, whatever kind of account it is. -/
theorem arrivingFX_shows (toOwed : Bool) (num : Int) (den : Nat) (amount : Int) :
    flip toOwed (arrivingFX toOwed num den amount) = convertedArriving num den amount := by
  simp [arrivingFX, arriving_shows]

/-- **Cross-currency balance conservation (explicit or rate-converted).**
Measured in common `den`-scaled destination minor units where `1` source minor unit equals
`num / den` destination minor units, moving `amount` with `fee` and `received` changes combined
worth by exactly the fee (`- fee * num`) plus the explicit exchange difference (`fxDrift`). -/
theorem transfer_fx_keeps_worth (fromOwed toOwed : Bool)
    (fromBooked toBooked amount fee received num : Int) (den : Nat) :
    flip fromOwed (fromBooked + leaving fromOwed amount + leaving fromOwed fee) * num
        + flip toOwed (toBooked + arriving toOwed received) * (den : Int)
      = flip fromOwed fromBooked * num + flip toOwed toBooked * (den : Int)
        - fee * num + fxDrift num den amount received := by
  simp only [flip_add, leaving_shows, arriving_shows, fxDrift, Int.add_mul, Int.neg_mul]
  omega

/-- **Rate-converted transfers lose or gain at most half a destination minor unit to rounding.** -/
theorem transfer_fx_rate_drift_bounded (num : Int) (den : Nat) (h : 0 < den) (amount : Int) :
    2 * fxDrift num den amount (convertedArriving num den amount) ≤ (den : Int) ∧
    -(den : Int) ≤ 2 * fxDrift num den amount (convertedArriving num den amount) := by
  unfold fxDrift convertedArriving convert
  exact round_accurate (amount * num) den h

/-- **A rate-converted transfer with fee conserves worth up to half a destination minor unit.**
Any change beyond `- fee * num` is bounded by half a minor unit of the receiving currency. -/
theorem transfer_fx_keeps_worth_bounded (fromOwed toOwed : Bool)
    (fromBooked toBooked amount fee num : Int) (den : Nat) (h : 0 < den) :
    let after := flip fromOwed (fromBooked + leaving fromOwed amount + leaving fromOwed fee) * num
      + flip toOwed (toBooked + arrivingFX toOwed num den amount) * (den : Int)
    let expected := flip fromOwed fromBooked * num + flip toOwed toBooked * (den : Int) - fee * num
    2 * (after - expected) ≤ (den : Int) ∧ -(den : Int) ≤ 2 * (after - expected) := by
  dsimp only
  unfold arrivingFX
  rw [transfer_fx_keeps_worth fromOwed toOwed fromBooked toBooked amount fee (convertedArriving num den amount) num den]
  obtain ⟨hi, lo⟩ := transfer_fx_rate_drift_bounded num den h amount
  constructor <;> omega

/-- At a 1:1 rate (`num = den`), a rate-converted transfer has zero exchange drift. -/
theorem transfer_fx_unit_rate_exact (den : Nat) (h : 0 < den) (amount : Int) :
    fxDrift den den amount (convertedArriving den den amount) = 0 := by
  unfold fxDrift convertedArriving
  rw [convert_one amount den h]
  exact Int.sub_self _

/-- **The fee is never hidden in the transfer legs.** Increasing the fee by `extra` reduces the
source account's stated balance by `extra` and leaves the receiving account untouched. -/
theorem transfer_fee_never_hidden (fromOwed toOwed : Bool)
    (fromBooked toBooked amount fee extra received : Int) :
    flip fromOwed (fromBooked + leaving fromOwed amount + leaving fromOwed (fee + extra))
      = flip fromOwed (fromBooked + leaving fromOwed amount + leaving fromOwed fee) - extra
    ∧ flip toOwed (toBooked + arriving toOwed received)
      = flip toOwed toBooked + received := by
  constructor
  · simp only [flip_add, leaving_shows]; omega
  · rw [flip_add, arriving_shows]

/-- **Positive conversion threshold.** A positive source amount at a positive rate `num / den`
converts to a strictly positive destination amount if and only if `den ≤ 2 * (amount * num)`.
Below this threshold the rounded destination amount is zero and a transfer must be refused. -/
theorem convertedArriving_pos_iff (num : Int) (den : Nat) (hden : 0 < den)
    (amount : Int) (ha : 0 < amount) (hn : 0 < num) :
    0 < convertedArriving num den amount ↔ (den : Int) ≤ 2 * (amount * num) := by
  have hprod : 0 < amount * num := Int.mul_pos ha hn
  have hnat : ((amount * num).natAbs : Int) = amount * num := by omega
  obtain ⟨h1, h2⟩ := roundNat_bounds (amount * num).natAbs den hden
  unfold convertedArriving convert round
  split
  · exfalso
    omega
  · constructor
    · intro hpos
      have hge : 1 ≤ roundNat (amount * num).natAbs den := by omega
      have hmul : 2 * den ≤ 2 * den * roundNat (amount * num).natAbs den := by
        simpa using Nat.mul_le_mul_left (2 * den) hge
      have hdenle : den ≤ 2 * (amount * num).natAbs := by omega
      omega
    · intro hge
      by_cases hr : roundNat (amount * num).natAbs den = 0
      · rw [hr, Nat.mul_zero, Nat.zero_add] at h2
        omega
      · omega

/-- The lowest of `balance` and what an account is expected to hold on each day ahead. -/
def lowest (balance : Int) : List Int → Int
  | [] => balance
  | day :: days => lowest (min balance day) days

/-- What stays for what is still to come. `leaves` goes out until the end of the month and `decided` is the
part of it that has no day yet; `low` is the lowest day ahead. Go: sweep.Coming. -/
def coming (balance leaves decided low : Int) : Int :=
  max (max 0 leaves) (max 0 (balance - low) + decided)

/-- What has to stay in an account: the amount to keep, what is reserved and what is still to come. -/
def floor (keep reserved coming : Int) : Int := keep + max 0 reserved + max 0 coming

/-- What can leave an account. -/
def excess (balance keep reserved coming : Int) : Int :=
  if balance ≤ floor keep reserved coming then 0 else balance - floor keep reserved coming

theorem excess_nonneg (balance keep reserved coming : Int) : 0 ≤ excess balance keep reserved coming := by
  unfold excess; split <;> omega

/-- **A sweep never touches the amount to keep, the reserved money or what is still to come.** -/
theorem excess_leaves_floor (balance keep reserved coming amount : Int)
    (some : 0 < amount) (within : amount ≤ excess balance keep reserved coming) :
    floor keep reserved coming ≤ balance - amount := by
  unfold excess at within; split at within <;> omega

/-- It moves everything else, so a second sweep right after it finds nothing. -/
theorem excess_once (balance keep reserved coming : Int) :
    excess (balance - excess balance keep reserved coming) keep reserved coming = 0 := by
  unfold excess; repeat' split
  all_goals omega

theorem lowest_le_balance (balance : Int) (days : List Int) : lowest balance days ≤ balance := by
  induction days generalizing balance with
  | nil => exact Int.le_refl _
  | cons day days ih => unfold lowest; have := ih (min balance day); omega

theorem lowest_le (balance : Int) (days : List Int) : ∀ day ∈ days, lowest balance days ≤ day := by
  induction days generalizing balance with
  | nil => simp
  | cons first days ih =>
    intro day h
    unfold lowest
    rcases List.mem_cons.mp h with rfl | h
    · have := lowest_le_balance (min balance day) days; omega
    · exact ih _ _ h

/-- **After a sweep the account still holds the amount to keep and the reserved money on every day ahead**, so
it runs short on none of them, also when the decided transfers are made meanwhile. -/
theorem sweep_never_runs_short (balance keep reserved leaves decided amount : Int) (days : List Int)
    (some : 0 < amount)
    (within : amount ≤ excess balance keep reserved (coming balance leaves decided (lowest balance days))) :
    ∀ day ∈ days, keep + max 0 reserved ≤ day - decided - amount := by
  intro day h
  have low := lowest_le balance days day h
  unfold excess at within
  split at within
  · omega
  · unfold floor coming at within; omega

/-- **It never moves more than Goals calls free**, which is the balance less what is reserved and less what
leaves until the end of the month. -/
theorem sweep_within_free (balance keep reserved leaves decided low amount : Int) (some : 0 < amount)
    (within : amount ≤ excess balance keep reserved (coming balance leaves decided low)) :
    keep + amount ≤ balance - max 0 reserved - leaves := by
  unfold excess at within
  split at within
  · omega
  · unfold floor coming at within; omega

/-- What rounding an amount up to a multiple of `step` adds. -/
def roundUp (spent step : Nat) : Nat := if spent % step = 0 then 0 else step - spent % step

/-- **The rounded amount is a multiple of the step.** -/
theorem roundUp_reaches (spent step : Nat) (positive : 0 < step) :
    (spent + roundUp spent step) % step = 0 := by
  unfold roundUp
  split
  · simpa
  · have small := Nat.mod_lt spent positive
    have whole : spent + (step - spent % step) = step * (spent / step + 1) := by
      have := Nat.div_add_mod spent step
      rw [Nat.mul_add, Nat.mul_one]; omega
    rw [whole, Nat.mul_mod_right]

/-- It is the nearest one: less than a whole step is added. -/
theorem roundUp_lt (spent step : Nat) (positive : 0 < step) : roundUp spent step < step := by
  unfold roundUp; split <;> omega

end CashFlux.Accounts
