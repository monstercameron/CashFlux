/-
SPDX-License-Identifier: MIT

Which loan or card a bill pays, and which debts then need no line of their own.
Go: DebtPaidBy in internal/txnclassify/recurring_payment.go, PayersOf, Covers, EachMonth and Merge in internal/bills/payers.go.
Amounts are in the smallest unit of their currency. A bill may be in another currency than its debt; the two are
only compared by the exchange rate.
-/
namespace CashFlux.BillDebt

/-- A debt with its minimum payment. `usable` is false for one that is closed, or that is no debt. -/
structure Debt where
  id : Nat
  least : Nat
  usable : Bool

/-- A bill: its amount, how often it comes in a year, and what somebody said that it pays. `fits` are the
debts that its amount and its name suggest. `foreign` means that it is in another currency than the debts. -/
structure Bill where
  amount : Nat
  foreign : Bool := false
  times : Nat
  link : Option Nat
  paysNone : Bool
  fits : List Nat

def usable (debts : List Debt) (id : Nat) : Bool := debts.any fun d => d.id == id && d.usable

/-- The debt that a bill pays: the link decides, then somebody's word that it pays none, and only then a
guess, when there is one debt to guess. -/
def paidBy (debts : List Debt) (b : Bill) : Option Nat :=
  if b.paysNone then none
  else match b.link with
    | some id => if usable debts id then some id else none
    | none => match b.fits with
      | [id] => some id
      | _ => none

/-- **With a link the amount does not matter**, nor what else the bill looks like. -/
theorem link_decides (debts : List Debt) (b : Bill) (id amount : Nat) (fits : List Nat)
    (hl : b.link = some id) :
    paidBy debts { b with amount := amount, fits := fits } = paidBy debts b := by
  unfold paidBy; simp [hl]

/-- **Between two debts that fit alike nobody guesses.** -/
theorem never_of_two (debts : List Debt) (b : Bill) (x y : Nat) (more : List Nat)
    (hl : b.link = none) (hf : b.fits = x :: y :: more) : paidBy debts b = none := by
  unfold paidBy; simp [hl, hf]

/-- **What is paid is a debt in use**, when somebody chose it. -/
theorem linked_is_usable (debts : List Debt) (b : Bill) (id to : Nat) (hl : b.link = some to)
    (h : paidBy debts b = some id) : id = to ∧ usable debts id = true := by
  unfold paidBy at h
  rw [hl] at h
  split at h
  · cases h
  · dsimp only at h
    split at h
    · rename_i hu; cases h; exact ⟨rfl, hu⟩
    · cases h

/-- Whether a bill counts towards the payment of a debt: it is linked to it and comes at least once a month. -/
def towards (debts : List Debt) (id : Nat) (b : Bill) : Bool :=
  b.link.isSome && paidBy debts b == some id && decide (12 ≤ b.times)

/-- An exchange rate: this many units of the currency of the debts, for that many of the other one. -/
structure Rate where
  num : Nat
  den : Nat

/-- What a bill is worth in the currency of the debts, rounded to the nearest unit, or nothing without a rate. -/
def worth (rate : Option Rate) (b : Bill) : Option Nat :=
  if b.foreign then rate.map fun r => (2 * b.amount * r.num + r.den) / (2 * r.den) else some b.amount

/-- What the bills of a debt come to in a year, in the currency of the debt. -/
def yearly (rate : Option Rate) (debts : List Debt) (bills : List Bill) (id : Nat) : Nat :=
  ((bills.filter (towards debts id)).map fun b => (worth rate b).getD 0 * b.times).sum

/-- Whether one of the bills of a debt has no exchange rate. -/
def unknown (rate : Option Rate) (debts : List Debt) (bills : List Bill) (id : Nat) : Bool :=
  (bills.filter (towards debts id)).any fun b => (worth rate b).isNone

/-- Whether an amount is meant to be a payment: it is as much, or less by under one percent, as when somebody rounded
it (`bills.Covers`, for a debt of which nobody knows how many payments are left). -/
def covers (paid payment : Nat) : Bool := decide (payment ≤ paid ∨ (payment - paid) * 100 < payment)

/-- **Paying more covers what less did.** -/
theorem covers_mono {a b : Nat} (payment : Nat) (h : a ≤ b) (hc : covers a payment = true) :
    covers b payment = true := by
  unfold covers at *
  simp only [decide_eq_true_eq] at *
  rcases hc with hc | hc
  · exact Or.inl (Nat.le_trans hc h)
  · exact Or.inr (Nat.lt_of_le_of_lt (Nat.mul_le_mul_right _ (Nat.sub_le_sub_left h _)) hc)

/-- The bills of a debt cover its payment when there are some and they come to its minimum, or to a little less. One
without an exchange rate is taken to: nobody would link it otherwise. -/
def covered (rate : Option Rate) (debts : List Debt) (bills : List Bill) (d : Debt) : Bool :=
  !(bills.filter (towards debts d.id)).isEmpty &&
    (unknown rate debts bills d.id || covers (yearly rate debts bills d.id) (d.least * 12))

/-- Bills stand for the payment of a debt when they cover it now, or did at the exchange rate and with the payment of
the day on which they were saved. A payment that more than doubled since says that they are something else by now. -/
def stands (now saved : Option Rate) (debts : List Debt) (bills : List Bill) (d : Debt) (leastThen : Nat) : Bool :=
  covered now debts bills d ||
    (!unknown saved debts bills d.id && covered saved debts bills { d with least := leastThen } &&
      decide (d.least ≤ 2 * leastThen))

/-- **No exchange rate makes something extra of a bill that was the payment when it was saved**, however far it moves,
and neither does losing the rate. -/
theorem no_rate_makes_it_extra (now saved : Option Rate) (debts : List Debt) (bills : List Bill) (d : Debt)
    (hk : unknown saved debts bills d.id = false) (h : covered saved debts bills d = true) :
    stands now saved debts bills d d.least = true := by
  have h' : covered saved debts bills { d with least := d.least } = true := h
  unfold stands
  simp only [hk, h', Bool.not_false, Bool.true_and, Bool.or_eq_true, decide_eq_true_eq]
  exact Or.inr (by omega)

/-- **Nor does a payment that goes up**, as long as it does not more than double. -/
theorem no_raise_makes_it_extra (now saved : Option Rate) (debts : List Debt) (bills : List Bill) (d : Debt) (more : Nat)
    (hk : unknown saved debts bills d.id = false) (h : covered saved debts bills d = true) (hm : more ≤ d.least) :
    stands now saved debts bills { d with least := d.least + more } d.least = true := by
  have h' : covered saved debts bills { ({ d with least := d.least + more } : Debt) with least := d.least } = true := h
  unfold stands
  simp only [hk, h', Bool.not_false, Bool.true_and, Bool.or_eq_true, decide_eq_true_eq]
  exact Or.inr (by omega)

/-- What a debt asks for in a month by itself. -/
def own (rate : Option Rate) (debts : List Debt) (bills : List Bill) (d : Debt) : Nat :=
  if covered rate debts bills d then 0 else d.least

/-- What a month asks for: every bill that comes in it, and every debt that has a line of its own. All bills
come once a month here. -/
def month (rate : Option Rate) (debts : List Debt) (bills : List Bill) : Nat :=
  (bills.map fun b => (worth rate b).getD 0).sum + (debts.map (own rate debts bills)).sum

/-- What the bills that stand for the payment of a debt come to in a month. -/
def eachMonth (rate : Option Rate) (debts : List Debt) (bills : List Bill) (id : Nat) : Nat :=
  yearly rate debts bills id / 12

/-- **A bill never takes the place of a debt that it does not pay**: without a bill that is linked to it, a
debt asks for its minimum, whatever the others are. -/
theorem others_change_nothing (rate : Option Rate) (debts : List Debt) (bills : List Bill) (d : Debt)
    (h : ∀ b ∈ bills, towards debts d.id b = false) : own rate debts bills d = d.least := by
  have : bills.filter (towards debts d.id) = [] := by
    apply List.filter_eq_nil_iff.mpr
    intro b hb; simp [h b hb]
  unfold own covered
  simp [this]

/-- **A debt that its bills stand for is counted once**: with one loan and one bill for it that covers the minimum, also
when it is a little short of it, the month asks for the bill, and not for the minimum on top, whatever the bill is in. -/
theorem counted_once (rate : Option Rate) (d : Debt) (b : Bill) (w : Nat) (hu : d.usable = true)
    (hn : b.paysNone = false) (hl : b.link = some d.id) (ht : b.times = 12) (hw : worth rate b = some w)
    (ha : covers (w * 12) (d.least * 12) = true) : month rate [d] [b] = w := by
  have hp : paidBy [d] b = some d.id := by unfold paidBy usable; simp [hn, hl, hu]
  have ht' : towards [d] d.id b = true := by unfold towards; simp [hl, hp, ht]
  have hc : covered rate [d] [b] d = true := by
    unfold covered yearly
    simp [ht', ht, hw, ha]
  unfold month own
  simp [hc, hw]

private theorem worth_raise (rate : Option Rate) (b : Bill) (more : Nat) :
    (worth rate b).getD 0 ≤ (worth rate { b with amount := b.amount + more }).getD 0 ∧
    (worth rate { b with amount := b.amount + more }).isNone = (worth rate b).isNone := by
  unfold worth
  cases b.foreign with
  | false => simp
  | true =>
    cases rate with
    | none => simp
    | some r =>
      simp only [ite_true, Option.map_some, Option.getD_some, Option.isNone_some, and_true]
      apply Nat.div_le_div_right
      have : 2 * b.amount * r.num ≤ 2 * (b.amount + more) * r.num := Nat.mul_le_mul_right _ (by omega)
      omega

private theorem yearly_raise (rate : Option Rate) (debts : List Debt) (before after : List Bill) (b : Bill)
    (more id : Nat) (hl : b.link.isSome = true) :
    yearly rate debts (before ++ b :: after) id ≤
      yearly rate debts (before ++ { b with amount := b.amount + more } :: after) id := by
  obtain ⟨to, hto⟩ := Option.isSome_iff_exists.mp hl
  have same : towards debts id { b with amount := b.amount + more } = towards debts id b := by
    have := link_decides debts b to (b.amount + more) b.fits hto
    unfold towards; simp only [this]
  unfold yearly
  simp only [List.filter_append, List.filter_cons, List.map_append, List.sum_append, same]
  split
  · simp only [List.map_cons, List.sum_cons]
    have := Nat.mul_le_mul_right b.times (worth_raise rate b more).1
    omega
  · exact Nat.le_refl _

/-- **Paying more never brings the minimum back**: when the bills of a debt stand for its payment, they still
do after one of them that has a link costs more, in whatever currency. -/
theorem more_still_covers (rate : Option Rate) (debts : List Debt) (before after : List Bill) (b : Bill)
    (more : Nat) (d : Debt) (hl : b.link.isSome = true)
    (h : covered rate debts (before ++ b :: after) d = true) :
    covered rate debts (before ++ { b with amount := b.amount + more } :: after) d = true := by
  obtain ⟨to, hto⟩ := Option.isSome_iff_exists.mp hl
  have same : towards debts d.id { b with amount := b.amount + more } = towards debts d.id b := by
    have := link_decides debts b to (b.amount + more) b.fits hto
    unfold towards; simp only [this]
  have raise := yearly_raise rate debts before after b more d.id hl
  have rated : unknown rate debts (before ++ { b with amount := b.amount + more } :: after) d.id =
      unknown rate debts (before ++ b :: after) d.id := by
    unfold unknown
    simp only [List.filter_append, List.filter_cons, same]
    cases towards debts d.id b <;> simp [(worth_raise rate b more).2]
  unfold covered at h ⊢
  rw [rated]
  simp only [Bool.and_eq_true, Bool.or_eq_true, Bool.not_eq_true'] at h ⊢
  refine ⟨?_, h.2.imp id fun hr => covers_mono _ raise hr⟩
  have h1 := h.1
  simp only [List.filter_append, List.filter_cons, same] at h1 ⊢
  cases ht : towards debts d.id b <;> simp_all

/-- **Nothing is left out**: the bills that cover a debt come to 99 % of its minimum at least, by the exchange rate,
unless one of them has none. -/
theorem covered_reaches (rate : Option Rate) (debts : List Debt) (bills : List Bill) (d : Debt)
    (h : covered rate debts bills d = true) (hr : unknown rate debts bills d.id = false) :
    d.least * 12 * 99 ≤ yearly rate debts bills d.id * 100 := by
  unfold covered covers at h
  simp only [hr, Bool.false_or, Bool.and_eq_true, decide_eq_true_eq] at h
  have := h.2
  omega

/-- **What Health counts is never clearly less than the minimum**: the bills that cover a debt come to 99 % of it each
month, to the unit. -/
theorem eachMonth_reaches (rate : Option Rate) (debts : List Debt) (bills : List Bill) (d : Debt)
    (h : covered rate debts bills d = true) (hr : unknown rate debts bills d.id = false) :
    d.least * 99 ≤ eachMonth rate debts bills d.id * 100 + 91 := by
  have := covered_reaches rate debts bills d h hr
  unfold eachMonth
  omega

/-- A bill in the currency of the debts that is worth as much. -/
def exchanged (rate : Option Rate) (b : Bill) : Bill :=
  { b with amount := (worth rate b).getD 0, foreign := false }

/-- **Two currencies are only compared by the rate**: a bill in another one does exactly what a bill in the
currency of the debt does that is worth as much. The number of its units says nothing by itself. -/
theorem only_worth_counts (r : Rate) (debts : List Debt) (bills : List Bill) (d : Debt)
    (hl : ∀ b ∈ bills, b.link.isSome = true) :
    covered (some r) debts bills d = covered (some r) debts (bills.map (exchanged (some r))) d := by
  have same : ∀ b ∈ bills, towards debts d.id (exchanged (some r) b) = towards debts d.id b := by
    intro b hb
    obtain ⟨to, hto⟩ := Option.isSome_iff_exists.mp (hl b hb)
    unfold towards paidBy exchanged
    simp [hto]
  have known : ∀ b : Bill, (worth (some r) b).isNone = false := by
    intro b; unfold worth; cases b.foreign <;> simp
  have fixed : ∀ b : Bill, worth (some r) (exchanged (some r) b) = some ((worth (some r) b).getD 0) := by
    intro b; simp [worth, exchanged]
  have filtered : (bills.map (exchanged (some r))).filter (towards debts d.id) =
      (bills.filter (towards debts d.id)).map (exchanged (some r)) := by
    rw [List.filter_map]
    congr 1
  unfold covered unknown yearly
  rw [filtered]
  have u1 : ((bills.filter (towards debts d.id)).any fun b => (worth (some r) b).isNone) = false := by
    simp [known]
  have u2 : (((bills.filter (towards debts d.id)).map (exchanged (some r))).any fun b => (worth (some r) b).isNone) = false := by
    simp [known]
  rw [u1, u2, List.map_map]
  have : ((fun b => (worth (some r) b).getD 0 * b.times) ∘ exchanged (some r)) =
      fun b => (worth (some r) b).getD 0 * b.times := by
    funext b; simp [fixed]; simp [exchanged]
  rw [this]
  simp

/-- At $1.25 for a euro, a bill of €100.00 does not stand for a payment of $620.00. One of €500.00 does, although it has
fewer units. -/
example :
    covered (some ⟨5, 4⟩) [⟨1, 62000, true⟩] [⟨10000, true, 12, some 1, false, []⟩] ⟨1, 62000, true⟩ = false ∧
    covered (some ⟨5, 4⟩) [⟨1, 62000, true⟩] [⟨50000, true, 12, some 1, false, []⟩] ⟨1, 62000, true⟩ = true := by
  decide

/-- A bill of $500.31 is the payment of $500.32, and one of $50.00 beside $500.00 is something extra. -/
example :
    covered none [⟨1, 50032, true⟩] [⟨50031, false, 12, some 1, false, []⟩] ⟨1, 50032, true⟩ = true ∧
    covered none [⟨1, 50000, true⟩] [⟨5000, false, 12, some 1, false, []⟩] ⟨1, 50000, true⟩ = false := by
  decide

end CashFlux.BillDebt
