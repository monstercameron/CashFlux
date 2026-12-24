/-
SPDX-License-Identifier: MIT

Correcting the balance of an account. Go: reconcile.Correction, reconcile.Stated.
Moving money between two accounts. Go: transfer.Leaving, transfer.Arriving.
Moving what an account holds beyond what it should keep. Go: sweep.Excess.
Rounding expenses up. Go: savings.RoundUpDelta, sweep.RoundUps.

An account that is a debt may store what is owed as a positive number (`owed = true`). People always
read and type money owed as a negative number.
-/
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

/-- What has to stay in an account: the amount to keep and what is reserved. -/
def floor (keep reserved : Int) : Int := keep + max 0 reserved

/-- What can leave an account. -/
def excess (balance keep reserved : Int) : Int :=
  if balance ≤ floor keep reserved then 0 else balance - floor keep reserved

theorem excess_nonneg (balance keep reserved : Int) : 0 ≤ excess balance keep reserved := by
  unfold excess; split <;> omega

/-- **A sweep never touches the amount to keep or the reserved money.** -/
theorem excess_leaves_floor (balance keep reserved amount : Int)
    (some : 0 < amount) (within : amount ≤ excess balance keep reserved) :
    floor keep reserved ≤ balance - amount := by
  unfold excess at within; split at within <;> omega

/-- It moves everything else, so a second sweep right after it finds nothing. -/
theorem excess_once (balance keep reserved : Int) :
    excess (balance - excess balance keep reserved) keep reserved = 0 := by
  unfold excess; repeat' split
  all_goals omega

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
