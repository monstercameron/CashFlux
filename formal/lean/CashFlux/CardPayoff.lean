/-
SPDX-License-Identifier: MIT

What a usual month pays to a card beyond what was bought with it.
Go: internal/cashflow/cards.go (`BeyondBought`, `PaidOffCards`).

What was bought is spending on the day it was bought. Paying for it later is none, so it adds nothing. The
rest pays off what was owed before, and counts as something that a month takes out of the accounts.
-/
namespace CashFlux.CardPayoff

/-- The two largest payments, the largest first. A payment is what was paid on one day. -/
def top : List Nat → Nat × Nat
  | [] => (0, 0)
  | p :: rest =>
    let t := top rest
    if p > t.1 then (p, t.1) else if p > t.2 then (t.1, p) else t

/-- What a single payoff has more than the next largest payment: one that is more than twice as large as
every other payment is no pace. -/
def once (payments : List Nat) : Nat :=
  let t := top payments
  if t.1 - t.2 > t.2 then t.1 - t.2 else 0

/-- What goes on: what was paid, less what was bought, or less the single payoff when that is more, and no
more than what was owed before. -/
def beyond (owed paid bought : Int) (payments : List Nat) : Int :=
  max (min (paid - max bought (once payments)) owed) 0

/-- **It is never below zero.** -/
theorem beyond_nonneg (owed paid bought : Int) (ps : List Nat) : 0 ≤ beyond owed paid bought ps := by
  unfold beyond; omega

/-- **A card that is paid in full adds nothing**: what was bought is spending already. -/
theorem paid_in_full (owed paid bought : Int) (ps : List Nat) (h : paid ≤ bought) :
    beyond owed paid bought ps = 0 := by
  unfold beyond; omega

/-- **No money counts twice**: what was bought and what goes on are together no more than what was paid,
when more was paid than bought. -/
theorem counts_once (owed paid bought : Int) (ps : List Nat) (h : bought ≤ paid) :
    bought + beyond owed paid bought ps ≤ paid := by
  unfold beyond; omega

/-- **What is overpaid does not count**, because it pays for what will be bought and counts then. -/
theorem at_most_owed (owed paid bought : Int) (ps : List Nat) (h : 0 ≤ owed) :
    beyond owed paid bought ps ≤ owed := by
  unfold beyond; omega

/-- **A single payment is no pace**, however large. -/
theorem one_payment (owed bought : Int) (p : Nat) :
    beyond owed p bought [p] = 0 := by
  have ho : once [p] = p := by
    unfold once top top
    by_cases hp : p > 0
    · simp [hp]
    · simp [show p = 0 by omega]
  unfold beyond
  rw [ho]
  omega

/-- The two largest of equal payments are that payment. -/
theorem top_same (p n : Nat) : top (List.replicate (n + 2) p) = (p, p) := by
  induction n with
  | zero =>
    show top [p, p] = (p, p)
    unfold top top top
    by_cases hp : p > 0
    · simp [hp]
    · simp [show p = 0 by omega]
  | succ k ih =>
    rw [show k + 1 + 2 = (k + 2) + 1 by omega, List.replicate_succ]
    unfold top
    rw [ih]
    simp

/-- **The same payment every month counts in full** on a card with which nothing is bought, while that much
is owed. -/
theorem same_payments (owed : Int) (p n : Nat) (h : ((n + 2) * p : Nat) ≤ owed) :
    beyond owed ((n + 2) * p : Nat) 0 (List.replicate (n + 2) p) = ((n + 2) * p : Nat) := by
  have ho : once (List.replicate (n + 2) p) = 0 := by
    unfold once
    rw [top_same]
    simp
  unfold beyond
  rw [ho]
  omega

/-- **More purchases never make a month cost more here**: they are in the spending. -/
theorem less_when_more_bought (owed paid bought more : Int) (ps : List Nat) (h : 0 ≤ more) :
    beyond owed paid (bought + more) ps ≤ beyond owed paid bought ps := by
  unfold beyond; omega

/-- All of the payments, less what was bought, and no more than what was owed before. -/
def whole (owed paid bought : Int) : Int := beyond owed paid bought []

/-- What goes on when so much of the payments paid bills, or what the card asks for itself. Both come every month, so what paid them
goes on, however large the payment was: three bills at once are no single payoff. Go: `withBills`. -/
def withBills (owed paid bought : Int) (payments : List Nat) (bills : Int) : Int :=
  max (beyond owed paid bought payments) (min (whole owed paid bought) bills)

/-- Leaving a single payoff out never adds anything. -/
theorem beyond_le_whole (owed paid bought : Int) (ps : List Nat) :
    beyond owed paid bought ps ≤ whole owed paid bought := by
  have : once [] = 0 := by simp [once, top]
  unfold whole beyond
  rw [this]
  omega

/-- **Bills never make a month cost less**, and nothing counts that was not paid beyond what was bought. -/
theorem bills_between (owed paid bought : Int) (ps : List Nat) (bills : Int) :
    beyond owed paid bought ps ≤ withBills owed paid bought ps bills ∧
      withBills owed paid bought ps bills ≤ whole owed paid bought := by
  have := beyond_le_whole owed paid bought ps
  unfold withBills
  omega

/-- **Every bill counts, in one payment or in several**, on a card with which nothing is bought, while that much is owed. -/
theorem bills_count_whole (owed bills : Int) (ps : List Nat) (h : 0 ≤ bills) (ho : bills ≤ owed) :
    withBills owed bills 0 ps bills = bills := by
  have e : once [] = 0 := by simp [once, top]
  have : whole owed bills 0 = bills := by
    unfold whole beyond
    rw [e]
    omega
  have := beyond_le_whole owed bills 0 ps
  unfold withBills
  omega

/-- **Without bills nothing changes.** -/
theorem no_bills (owed paid bought : Int) (ps : List Nat) :
    withBills owed paid bought ps 0 = beyond owed paid bought ps := by
  have := beyond_nonneg owed paid bought ps
  unfold withBills
  omega

/-- What the spending of some months has of a card, and its payments may be for: what was bought `before` is in the month before
the first of them, `last` in the last one, and `between` in the others. Many pay for a month in the next one, so it is the larger
of what was bought in these months and in those that began one month earlier. The interest and fees that are `charged` are a part of
the payment of their own month, so nobody looks for them a month earlier. -/
def spent (before between last charged : Int) : Int := max (between + last) (before + between) + charged

/-- What goes on of the payments of some months. Go: `PaidOffCards`. -/
def usual (owed paid before between last charged : Int) (payments : List Nat) (bills : Int) : Int :=
  withBills owed paid (spent before between last charged) payments bills

/-- **A month costs what the cash paid**, however uneven the interest is: what was bought and charged is spending, and what goes on of
the payments is the rest of them. This holds when what was paid beyond that was for bills and was owed, and no more was bought a
month earlier. -/
theorem costs_what_is_paid (owed paid before between last charged bills : Int) (ps : List Nat) (hl : before ≤ last)
    (hs : 0 ≤ between + last + charged) (h : between + last + charged ≤ paid) (ho : paid - (between + last + charged) ≤ owed)
    (hb : paid - (between + last + charged) ≤ bills) :
    between + last + charged + usual owed paid before between last charged ps bills = paid := by
  have e : once [] = 0 := by simp [once, top]
  have hw : whole owed paid (spent before between last charged) = paid - (between + last + charged) := by
    unfold whole beyond spent
    rw [e]
    omega
  have := beyond_le_whole owed paid (spent before between last charged) ps
  unfold usual withBills
  omega

/-- **Who pays for a month in the next one pays off nothing**, also with the interest of these months beside it. -/
theorem paid_a_month_later (owed before between last charged bills : Int) (ps : List Nat)
    (hs : 0 ≤ max (between + last) (before + between) + charged) :
    usual owed (before + between + charged) before between last charged ps bills = 0 := by
  have := bills_between owed (before + between + charged) (spent before between last charged) ps bills
  have := beyond_nonneg owed (before + between + charged) (spent before between last charged) ps
  have e : once [] = 0 := by simp [once, top]
  have : whole owed (before + between + charged) (spent before between last charged) = 0 := by
    unfold whole beyond spent
    rw [e]
    omega
  unfold usual
  omega

/-- $25.00 of interest in January and $245.00 paid in each month from February to April: all of the $735.00 goes on. -/
example : usual 600000 73500 0 0 0 0 [24500, 24500, 24500] 73500 = 73500 := by decide

end CashFlux.CardPayoff
