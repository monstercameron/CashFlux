/-
SPDX-License-Identifier: MIT

Which bill of a debt a transfer pays, and what a budget holds back for the bill.
Go: internal/budgeting/debt_payments.go (`debtBill.paidTo`, `billPaid.open`) and debt_interest.go (`debtInterest`).

Several bills can pay one debt, and one bill can be paid in parts. Every transfer to the debt pays exactly one
bill, whole. A bill is `(size, missing)`: one payment of it, and what is still missing for it in a period. They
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

/-- What of the payments to a card counts for its bill: the rest is for what was bought with the card. -/
def toCard (owed paid : Int) : Int := min paid owed

/-- **A card gets no more than its bill, and a part of it counts as a part.** -/
theorem card (owed paid : Int) (h : 0 ≤ paid) (ho : 0 ≤ owed) :
    0 ≤ toCard owed paid ∧ toCard owed paid ≤ owed ∧ (paid ≤ owed → toCard owed paid = paid) := by
  unfold toCard; omega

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

end CashFlux.BillParts
