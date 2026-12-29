/-
SPDX-License-Identifier: MIT

Which bill of a debt a transfer pays, and what a budget holds back for the bill.
Go: internal/budgeting/debt_payments.go (`debtBill.paidTo`, `billPaid.open`), debt_interest.go (`debtInterest`),
debt_waiting.go (`billCounter.waiting`) and internal/repay/given.go (`Household.Given`, `Payments.fill`).

Several bills can pay one debt, and one bill can be paid in parts. Which due dates a transfer pays is said by `settle`. The
rule before it is for transfers of which nobody knows that (`payer`): each pays exactly one bill, whole. A bill is `(size, missing)`: one payment of it, and what is still missing for it in a period. They
are in order, the largest first.
-/
namespace CashFlux.BillParts

/-- A payment fits a bill when it is off by no more than a hundredth, and at least by one cent. -/
def slack (size : Nat) : Int := max (size / 100 : Nat) 1

abbrev Bill := Nat × Int

def fits (pay : Nat) (b : Bill) : Bool :=
  decide (0 < b.2) && decide ((b.1 : Int) ≤ b.2) && decide ((pay : Int) - b.1 ≤ slack b.1) && decide ((b.1 : Int) - pay ≤ slack b.1)

/-- The bill that a payment is for: the first that it fits and that is not paid, else the first for which
something is missing, else the first. -/
def payer (pay : Nat) (bills : List Bill) : Nat :=
  match bills.findIdx? (fits pay) with
  | some i => i
  | none => (bills.findIdx? (fun b => decide (0 < b.2))).getD 0

def take (pay : Nat) : Nat → List Bill → List Bill
  | _, [] => []
  | 0, b :: rest => (b.1, b.2 - pay) :: rest
  | i + 1, b :: rest => b :: take pay i rest

/-- What is missing for each bill after some payments. Below zero, more was paid than it asks for. -/
def after : List Nat → List Bill → List Bill
  | [], bills => bills
  | pay :: rest, bills => after rest (take pay (payer pay bills) bills)

def missing (bills : List Bill) : Int := (bills.map Prod.snd).sum
def sumOf (pays : List Nat) : Int := (pays.map (fun (p : Nat) => (p : Int))).sum

theorem findIdx_lt (p : Bill → Bool) (bills : List Bill) (i : Nat) (h : bills.findIdx? p = some i) : i < bills.length := by
  rw [List.findIdx?_eq_some_iff_getElem] at h
  exact h.1

theorem payer_lt (pay : Nat) (bills : List Bill) (h : bills ≠ []) : payer pay bills < bills.length := by
  have pos : 0 < bills.length := List.length_pos_iff.mpr h
  unfold payer
  split
  · rename_i i hi; exact findIdx_lt _ _ _ hi
  · cases hj : bills.findIdx? (fun b => decide (0 < b.2)) with
    | none => simpa using pos
    | some j => simpa using findIdx_lt _ _ _ hj

theorem take_missing (pay i : Nat) (bills : List Bill) (h : i < bills.length) :
    missing (take pay i bills) = missing bills - pay := by
  induction bills generalizing i with
  | nil => simp at h
  | cons b rest ih =>
    cases i with
    | zero => simp [take, missing]; omega
    | succ i =>
      have := ih i (by simpa using h)
      simp only [take, missing, List.map_cons, List.sum_cons] at this ⊢
      omega

theorem take_ne_nil (pay i : Nat) (bills : List Bill) (h : bills ≠ []) : take pay i bills ≠ [] := by
  cases bills with
  | nil => exact absurd rfl h
  | cons b rest => cases i <;> simp [take]

/-- **Every cent of every payment counts once**, for one of the bills: none is lost and none counts twice. -/
theorem counts_once (pays : List Nat) (bills : List Bill) (h : bills ≠ []) :
    missing (after pays bills) = missing bills - sumOf pays := by
  induction pays generalizing bills with
  | nil => simp [after, sumOf]
  | cons pay rest ih =>
    simp only [after]
    rw [ih _ (take_ne_nil _ _ _ h), take_missing _ _ _ (payer_lt _ _ h)]
    simp only [sumOf, List.map_cons, List.sum_cons]
    omega

/-- **A bill paid in parts is paid like one that is paid at once.** -/
theorem parts (size a b : Nat) (owed : Int) :
    after [a, b] [(size, owed)] = after [a + b] [(size, owed)] := by
  have one (pay : Nat) (m : Int) : take pay (payer pay [(size, m)]) [(size, m)] = [(size, m - pay)] := by
    have : payer pay [(size, m)] = 0 := by
      have := payer_lt pay [(size, m)] (by simp)
      simpa using this
    rw [this]; rfl
  simp only [after, one, Int.natCast_add]
  congr 2; omega

/-- What a budget still holds back for a bill of which so much is missing. -/
def held (owed paid : Int) : Int := max (owed - paid) 0

/-- **A part of a payment frees nothing**: what is paid and what is held back are still the bill. -/
theorem part_frees_nothing (owed paid : Int) (h : paid ≤ owed) : paid + held owed paid = owed := by
  unfold held; omega

/-- **What a budget has free never grows because of a payment.** -/
theorem free_never_grows (left owed paid more : Int) (h : 0 ≤ more) :
    left - (paid + more) - held owed (paid + more) ≤ left - paid - held owed paid := by
  unfold held; omega

/-- What a period has left when it is over does not depend on how its bills were paid. -/
theorem left_over (left owed a b : Int) (h : a + b = owed) : left - a - b = left - owed := by omega

/-- What of the payments to a card counts for its bill when nobody knows its due dates outside of a period: the rest is for what was bought with the card. -/
def toCard (owed paid : Int) : Int := min paid owed

/-- **A card gets no more than its bill, and a part of it counts as a part.** -/
theorem card (owed paid : Int) (h : 0 ≤ paid) (ho : 0 ≤ owed) :
    0 ≤ toCard owed paid ∧ toCard owed paid ≤ owed ∧ (paid ≤ owed → toCard owed paid = paid) := by
  unfold toCard; omega

/-- A payment on a card, with what its bills lack, the oldest first: what they lack then, and what is left of the payment for
purchases (`repay.Household.Given`). -/
def settle : Nat → List Nat → List Nat × Nat
  | pay, [] => ([], pay)
  | pay, bill :: rest =>
    let after := settle (pay - min pay bill) rest
    ((bill - min pay bill) :: after.1, after.2)

/-- What a payment pays of the bills is what the budget of its period counts. -/
def forBills (pay : Nat) (bills : List Nat) : Nat := pay - (settle pay bills).2

theorem settle_keeps (pay : Nat) (bills : List Nat) :
    (settle pay bills).1.sum + pay = bills.sum + (settle pay bills).2 ∧ (settle pay bills).2 ≤ pay := by
  induction bills generalizing pay with
  | nil => simp [settle]
  | cons b rest ih =>
    have := ih (pay - min pay b)
    simp only [settle, List.sum_cons]
    omega

/-- **Nothing of a payment is for purchases while a bill is open**, however old it is. -/
theorem bills_come_first (pay : Nat) (bills : List Nat) (h : 0 < (settle pay bills).2) : (settle pay bills).1.sum = 0 := by
  induction bills generalizing pay with
  | nil => simp [settle]
  | cons b rest ih =>
    simp only [settle, List.sum_cons] at h ⊢
    have := ih _ h
    have := settle_keeps (pay - min pay b) rest
    omega

/-- **Every cent that is paid on a loan is for one of its bills**: what is beyond the due dates is more for the largest one
(`Household.inflows`). -/
theorem loan_counts_all (pay : Nat) (bills : List Nat) : forBills pay bills + (settle pay bills).2 = pay := by
  have := settle_keeps pay bills
  unfold forBills; omega

/-- What happens on a card, in the order of the days: a bill of so much comes, or so much is paid. -/
inductive CardDay where
  | bill (amount : Nat)
  | paid (amount : Nat)

/-- What the budget counts of some days, whatever its periods are, and which bills are open after them. -/
def cardDays : List Nat → List CardDay → Nat × List Nat
  | bills, [] => (0, bills)
  | bills, .bill amount :: rest => cardDays (bills ++ [amount]) rest
  | bills, .paid amount :: rest =>
    let after := cardDays (settle amount bills).1 rest
    (forBills amount bills + after.1, after.2)

def billed : List CardDay → Nat
  | [] => 0
  | .bill amount :: rest => amount + billed rest
  | .paid _ :: rest => billed rest

/-- **Every bill of a card counts once.** What the payments count and what is still open are together what was asked for, so that
no bill counts twice and none is lost, whether it is paid late, ahead of another one, in parts or with others at once. -/
theorem card_once (bills : List Nat) (days : List CardDay) :
    (cardDays bills days).1 + (cardDays bills days).2.sum = bills.sum + billed days := by
  induction days generalizing bills with
  | nil => simp [cardDays, billed]
  | cons day rest ih =>
    cases day with
    | bill amount =>
      have := ih (bills ++ [amount])
      simp only [cardDays, billed, List.sum_append, List.sum_cons, List.sum_nil] at this ⊢
      omega
    | paid amount =>
      have := ih (settle amount bills).1
      have := settle_keeps amount bills
      simp only [cardDays, billed, forBills] at this ⊢
      omega

/-- $800.00 pay the late bill of last month and that of this one, and nothing is left for purchases. -/
example : cardDays [] [.bill 40000, .bill 40000, .paid 80000] = (80000, [0, 0]) := by decide

/-- What is asked for on a card, in the order of the days: a bill (`true`), or the payment of the card itself when the bills beside it
are extra (`false`, `paidMonth.itself`). -/
abbrev CardAsk := Bool × Nat

/-- A payment on such a card: what is still asked for, what it paid of the bills, and what is left for purchases. -/
def settleAsks : Nat → List CardAsk → List CardAsk × Nat × Nat
  | pay, [] => ([], 0, pay)
  | pay, (isBill, amount) :: rest =>
    let after := settleAsks (pay - min pay amount) rest
    ((isBill, amount - min pay amount) :: after.1, (if isBill then min pay amount else 0) + after.2.1, after.2.2)

/-- What is asked for by bills. -/
def openBills : List CardAsk → Nat
  | [] => 0
  | (isBill, amount) :: rest => (if isBill then amount else 0) + openBills rest

/-- **An extra bill counts once beside the payment of the card itself**: what the budget counts as paid and what it still holds
back are together the bill, whatever was paid for the card. -/
theorem extra_once (pay : Nat) (asks : List CardAsk) :
    (settleAsks pay asks).2.1 + openBills (settleAsks pay asks).1 = openBills asks := by
  induction asks generalizing pay with
  | nil => simp [settleAsks, openBills]
  | cons ask rest ih =>
    obtain ⟨isBill, amount⟩ := ask
    have := ih (pay - min pay amount)
    cases isBill <;> simp only [settleAsks, openBills, ite_true, ite_false, Bool.false_eq_true] at this ⊢ <;> omega

/-- **What only pays the card itself pays no bill** that is due after it. -/
theorem itself_is_no_bill (pay itself : Nat) (rest : List CardAsk) (h : pay ≤ itself) :
    (settleAsks pay ((false, itself) :: rest)).2.1 = 0 := by
  have nothing (asks : List CardAsk) : (settleAsks 0 asks).2.1 = 0 := by
    induction asks with
    | nil => rfl
    | cons ask rest ih => obtain ⟨isBill, amount⟩ := ask; cases isBill <;> simp [settleAsks, ih]
  have : pay - min pay itself = 0 := by omega
  simp [settleAsks, this, nothing]

/-- The card asks for $400.00 on the 5th, and a bill for $100.00 on the 20th. $400.00 leave the bill open, and $500.00 pay both. -/
example : settleAsks 40000 [(false, 40000), (true, 10000)] = ([(false, 0), (true, 10000)], 0, 0) ∧
    (settleAsks 50000 [(false, 40000), (true, 10000)]).2 = (10000, 0) := by decide

/-- What happens on two cards when the second one has bills of its own (`Household.Given`): a bill comes on one of them, one gets
money of the household, or the first is paid with the second. -/
inductive TwoCards where
  | bill (onSecond : Bool) (amount : Nat)
  | paid (second : Bool) (amount : Nat)
  | moved (amount : Nat)

/-- What the budgets count of some days, and what is open then of the bills of the first card, of those of the second, and of those
that the second paid for the first. A payment between the cards counts as nothing: its bill is one of the second card then, after
that card's own. -/
def twoCards : List Nat → List Nat → List Nat → List TwoCards → Nat × Nat
  | one, own, others, [] => (0, one.sum + own.sum + others.sum)
  | one, own, others, .bill false amount :: rest => twoCards (one ++ [amount]) own others rest
  | one, own, others, .bill true amount :: rest => twoCards one (own ++ [amount]) others rest
  | one, own, others, .paid false amount :: rest =>
    let after := twoCards (settle amount one).1 own others rest
    (forBills amount one + after.1, after.2)
  | one, own, others, .paid true amount :: rest =>
    let first := settle amount own
    let after := twoCards one first.1 (settle first.2 others).1 rest
    (forBills amount own + forBills first.2 others + after.1, after.2)
  | one, own, others, .moved amount :: rest =>
    twoCards (settle amount one).1 own (others ++ [forBills amount one]) rest

def asked : List TwoCards → Nat
  | [] => 0
  | .bill _ amount :: rest => amount + asked rest
  | .paid _ _ :: rest => asked rest
  | .moved _ :: rest => asked rest

/-- **A bill that another card pays counts once**: with the payment of that card, and not before. -/
theorem two_cards_once (one own others : List Nat) (days : List TwoCards) :
    (twoCards one own others days).1 + (twoCards one own others days).2 = one.sum + own.sum + others.sum + asked days := by
  induction days generalizing one own others with
  | nil => simp [twoCards, asked]
  | cons day rest ih =>
    cases day with
    | bill onSecond amount =>
      cases onSecond
      · have := ih (one ++ [amount]) own others
        simp only [twoCards, asked, List.sum_append, List.sum_cons, List.sum_nil] at this ⊢; omega
      · have := ih one (own ++ [amount]) others
        simp only [twoCards, asked, List.sum_append, List.sum_cons, List.sum_nil] at this ⊢; omega
    | paid second amount =>
      cases second
      · have := ih (settle amount one).1 own others
        have := settle_keeps amount one
        simp only [twoCards, asked, forBills] at this ⊢; omega
      · have := ih one (settle amount own).1 (settle (settle amount own).2 others).1
        have := settle_keeps amount own
        have := settle_keeps (settle amount own).2 others
        simp only [twoCards, asked, forBills] at this ⊢; omega
    | moved amount =>
      have := ih (settle amount one).1 own (others ++ [forBills amount one])
      have sum : (others ++ [forBills amount one]).sum = others.sum + forBills amount one := by simp
      have pays : forBills amount one = amount - (settle amount one).2 := rfl
      have := settle_keeps amount one
      simp only [twoCards, asked]; omega

/-- $400.00 of the first card are paid with the second, whose own bill is $200.00: $600.00 on the second card pay both. -/
example : twoCards [] [] [] [.bill false 40000, .moved 40000, .bill true 20000, .paid true 60000] = (60000, 0) := by decide

/-- Interest that a budget has in what was spent already comes off what the bills of that debt count, one after the other:
first what was paid for them, then what is still open (`debtInterest`). -/
def withInterest : Int → List Int → List Int
  | _, [] => []
  | interest, bill :: rest => (bill - min interest bill) :: withInterest (interest - min interest bill) rest

theorem sum_nonneg (bills : List Int) (h : ∀ b ∈ bills, 0 ≤ b) : 0 ≤ bills.sum := by
  induction bills with
  | nil => simp
  | cons b rest ih =>
    have := h b (by simp)
    have := ih (fun x hx => h x (by simp [hx]))
    simp only [List.sum_cons]; omega

/-- **Interest leaves a budget once.** What was spent on it and what its bills count are together the bills, or the interest
alone when that is more. So it makes no difference which bill, paid or open, gives it back. -/
theorem interest_once (interest : Int) (bills : List Int) (h : 0 ≤ interest) (hb : ∀ b ∈ bills, 0 ≤ b) :
    interest + (withInterest interest bills).sum = max interest bills.sum := by
  induction bills generalizing interest with
  | nil => simp [withInterest]; omega
  | cons b rest ih =>
    have hb0 := hb b (by simp)
    have := ih (interest - min interest b) (by omega) (fun x hx => hb x (by simp [hx]))
    have hs : 0 ≤ rest.sum := sum_nonneg rest (fun x hx => hb x (by simp [hx]))
    simp only [withInterest, List.sum_cons]
    omega

/-- No bill counts less than nothing. -/
theorem withInterest_nonneg (interest : Int) (bills : List Int) : ∀ b ∈ withInterest interest bills, 0 ≤ b := by
  induction bills generalizing interest with
  | nil => simp [withInterest]
  | cons b rest ih =>
    intro x hx
    simp only [withInterest, List.mem_cons] at hx
    rcases hx with rfl | hx
    · omega
    · exact ih _ x hx

/-- What the bills of a debt have to cover of its interest, when the debt asks for a payment itself beside them
(`billCounter.interestToCover`). That payment covers the interest first. -/
def interestForBills (interest asks : Int) : Int := max (interest - asks) 0

/-- **Interest leaves once also beside the payment of the debt itself.** What was spent on it, what the bills count, and what the
payment of the debt itself lowers the debt by are together that payment and the bills, or the interest alone when that is more. -/
theorem interest_once_beside (interest asks : Int) (bills : List Int) (hb : ∀ b ∈ bills, 0 ≤ b) :
    interest + (withInterest (interestForBills interest asks) bills).sum + max (asks - interest) 0 = max interest (asks + bills.sum) := by
  have once := interest_once (interestForBills interest asks) bills (by unfold interestForBills; omega) hb
  have hs := sum_nonneg bills hb
  unfold interestForBills at once ⊢
  omega

/-- A bill beside a payment that covers the interest counts in full. -/
theorem extra_counts_in_full (interest asks : Int) (bills : List Int) (hi : interest ≤ asks) (hb : ∀ b ∈ bills, 0 ≤ b) :
    (withInterest (interestForBills interest asks) bills).sum = bills.sum := by
  have := interest_once_beside interest asks bills hb
  have hs := sum_nonneg bills hb
  omega

/-- The card asks for $400.00 itself, $120.00 of it interest, and a bill of $100.00 comes on top: the budget has $220.00. -/
example : 12000 + (withInterest (interestForBills 12000 40000) [10000]).sum = 22000 := by decide

/-- The interest of a part of a month that the bills have to cover, when so much was charged in the month before that part
(`billCounter.beyondAsks`). -/
def interestOfPart (before now asks : Int) : Int := interestForBills (before + now) asks - interestForBills before asks

/-- **It makes no difference where a month is cut into periods**: the parts have as much for the bills to cover as the whole. -/
theorem cut_anywhere (before one two asks : Int) :
    interestOfPart before one asks + interestOfPart (before + one) two asks = interestOfPart before (one + two) asks := by
  unfold interestOfPart
  rw [show before + one + two = before + (one + two) by omega]
  omega

/-- And the first part of a month that is the whole month has all of it. -/
theorem whole_month (interest asks : Int) (h : 0 ≤ asks) : interestOfPart 0 interest asks = interestForBills interest asks := by
  unfold interestOfPart interestForBills; omega

/-- What a budget counts for the bills of a loan, the paid ones first. Everything that is paid on a loan counts there, so beside the
bills `beyond` was paid for the loan itself, or on top: that gives back first the interest that the loan covers itself
(`openInterest.cover`), and then, with the bills, the interest that is more than that. -/
def loanCounts (interest asks beyond : Int) (bills : List Int) : List Int :=
  let covered := min (min interest asks) beyond
  withInterest (interestForBills interest asks) ((beyond - covered) :: bills)

theorem loan_adds_up (interest asks beyond : Int) (bills : List Int) (hb : ∀ b ∈ bills, 0 ≤ b) :
    interest + (loanCounts interest asks beyond bills).sum
      = min interest asks + max (interestForBills interest asks) (beyond - min (min interest asks) beyond + bills.sum) := by
  have := interest_once (interestForBills interest asks) ((beyond - min (min interest asks) beyond) :: bills)
    (by unfold interestForBills; omega) (by
      intro b h
      rcases List.mem_cons.mp h with h | h
      · omega
      · exact hb b h)
  simp only [List.sum_cons] at this
  show interest + (withInterest (interestForBills interest asks) ((beyond - min (min interest asks) beyond) :: bills)).sum = _
  unfold interestForBills at this ⊢
  omega

/-- **What a loan charges leaves the budget once**, as soon as the loan got what it asks for itself, or only the interest: the budget
has the larger of what was charged and what was paid and is still due. Interest, fees, taxes and insurance are all in it. -/
theorem loan_once (interest asks beyond : Int) (bills : List Int)
    (hb : ∀ b ∈ bills, 0 ≤ b) (h : min interest asks ≤ beyond) :
    interest + (loanCounts interest asks beyond bills).sum = max interest (beyond + bills.sum) := by
  have := loan_adds_up interest asks beyond bills hb
  have := sum_nonneg bills hb
  unfold interestForBills at *
  omega

/-- **Nothing that was paid on a loan is hidden**, whatever is still to be paid for the loan itself. -/
theorem loan_hides_nothing (interest asks beyond : Int) (bills : List Int)
    (hb : ∀ b ∈ bills, 0 ≤ b) : beyond + bills.sum ≤ interest + (loanCounts interest asks beyond bills).sum := by
  have := loan_adds_up interest asks beyond bills hb
  unfold interestForBills at *
  omega

/-- **Paying more never frees anything**, and takes no more than what is paid. -/
theorem loan_never_frees (interest asks beyond more : Int) (bills : List Int) (hm : 0 ≤ more)
    (hb : ∀ b ∈ bills, 0 ≤ b) :
    (loanCounts interest asks beyond bills).sum ≤ (loanCounts interest asks (beyond + more) bills).sum ∧
      (loanCounts interest asks (beyond + more) bills).sum ≤ (loanCounts interest asks beyond bills).sum + more := by
  have := loan_adds_up interest asks beyond bills hb
  have := loan_adds_up interest asks (beyond + more) bills hb
  unfold interestForBills at *
  omega

/-- $120.00 of interest and taxes are in the $400.00 for the loan itself, and $100.00 come on top: $500.00 left, and the budget has them. -/
example : 12000 + (loanCounts 12000 40000 40000 [10000]).sum = 50000 ∧ 12000 + (loanCounts 12000 40000 0 [10000]).sum = 22000 := by decide

/-- Interest that still waits for a bill after some periods, each with what was charged and what was paid for the bills
(`billCounter.waiting`). A budget by the week can have the interest in one week and the bill in a later one. What is paid
beyond all bills (`beyondBills`) is one bill more: it covers the interest that was more than them, and the rest is for purchases. -/
def waiting : Int → List (Int × Int) → Int
  | waits, [] => waits
  | waits, (charged, bill) :: rest => waiting (waits + charged - min (waits + charged) bill) rest

/-- What all these periods count: the interest in the one in which it was charged, and each bill less what waited for it. -/
def counted : Int → List (Int × Int) → Int
  | _, [] => 0
  | waits, (charged, bill) :: rest =>
    charged + (bill - min (waits + charged) bill) + counted (waits + charged - min (waits + charged) bill) rest

def paidIn (periods : List (Int × Int)) : Int := (periods.map Prod.snd).sum

/-- **Interest leaves the budget once, also when its bill is paid in a later period.** All periods together count the bills
and the interest that still waits for one. -/
theorem periods_once (waits : Int) (periods : List (Int × Int)) :
    waits + counted waits periods = paidIn periods + waiting waits periods := by
  induction periods generalizing waits with
  | nil => simp [counted, waiting, paidIn]
  | cons p rest ih =>
    have := ih (waits + p.1 - min (waits + p.1) p.2)
    simp only [counted, waiting, paidIn, List.map_cons, List.sum_cons] at this ⊢
    omega

theorem waiting_nonneg (waits : Int) (periods : List (Int × Int)) (h : 0 ≤ waits) (hc : ∀ p ∈ periods, 0 ≤ p.1) :
    0 ≤ waiting waits periods := by
  induction periods generalizing waits with
  | nil => simpa [waiting] using h
  | cons p rest ih =>
    have := hc p (by simp)
    exact ih _ (by omega) (fun q hq => hc q (by simp [hq]))

/-- **Nothing is hidden**: the periods never count less than what was paid. -/
theorem periods_hide_nothing (periods : List (Int × Int)) (hc : ∀ p ∈ periods, 0 ≤ p.1) :
    paidIn periods ≤ counted 0 periods := by
  have := periods_once 0 periods
  have := waiting_nonneg 0 periods (by omega) hc
  omega

theorem waiting_mono (a b : Int) (periods : List (Int × Int)) (h : a ≤ b) : waiting a periods ≤ waiting b periods := by
  induction periods generalizing a b with
  | nil => simpa [waiting] using h
  | cons p rest ih => exact ih _ _ (by omega)

theorem waiting_append (waits : Int) (early late : List (Int × Int)) :
    waiting waits (early ++ late) = waiting (waiting waits early) late := by
  induction early generalizing waits with
  | nil => rfl
  | cons p rest ih => exact ih _

/-- **Looking back over fewer periods finds no more interest**, so a bill then gives back less, and never too much. -/
theorem short_memory (early late : List (Int × Int)) (hc : ∀ p ∈ early, 0 ≤ p.1) :
    waiting 0 late ≤ waiting 0 (early ++ late) := by
  rw [waiting_append]
  exact waiting_mono _ _ _ (waiting_nonneg 0 early (by omega) hc)

/-- $10.00 of interest in the first week and a bill of $400.00 in the fourth: together $400.00, and $390.00 in the fourth. -/
example : counted 0 [(1000, 0), (0, 0), (0, 0), (0, 40000)] = 40000 ∧ counted 1000 [(0, 40000)] = 39000 := by decide

end CashFlux.BillParts
