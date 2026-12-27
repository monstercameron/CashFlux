/-
SPDX-License-Identifier: MIT

What a person is shown before a debt is turned to the one sign, and what the report says afterwards: the balance
each answer leads to, how many entries change and which months count differently. `CashFlux.DebtSign` has how the
amounts change; this is which entries are read how, from what is saved about them.

Go: internal/kernel/accounts/debts.go (`DebtRepairs`, `RepairDebt`, `questionOf`, `changedMonths`,
`beforeConversion`) and internal/debtsign/read.go (`bookingOf`, `decide`). Not in the model: payments that were
typed as an expense, statements with an adjustment, entries of a day on which the balance was set, and records
that come from another device after the conversion.
-/
import CashFlux.DebtSign

namespace CashFlux.DebtRepairs

open CashFlux.DebtSign

inductive Source where
  | transfer  -- money moved from or to another account
  | scanned   -- read from a statement
  | typed     -- by hand, or a bill that was due
  | matched   -- by hand, and on a statement that agreed
  | unclear   -- nothing says where it came from
  | set       -- a correction to a balance somebody checked
  deriving DecidableEq, Repr

structure Entry where
  month : Nat
  source : Source
  amount : Int
  deriving DecidableEq, Repr

def isSet (e : Entry) : Bool := e.source == .set

/-- Money typed as coming in on a debt can be a refund, or a charge typed so because it made the balance right. -/
def doubtful (e : Entry) : Bool :=
  match e.source with
  | .unclear => true
  | .typed => decide (0 < e.amount)
  | _ => false

/-- How an entry is read. `asShown` is the answer of the person, for what a later correction does not settle. -/
def booking (asShown later : Bool) (e : Entry) : Booking :=
  match e.source with
  | .transfer | .scanned | .matched => .asStored
  | .set => .correction
  | .typed | .unclear => if doubtful e && !later && asShown then .asStored else .asFlow

/-- The entries, the oldest first, as `CashFlux.DebtSign` has them. -/
def rows (asShown : Bool) : List Entry → List Row
  | [] => []
  | e :: rest => ⟨booking asShown (rest.any isSet) e, e.amount⟩ :: rows asShown rest

/-- The entries a person is asked about. -/
def asked : List Entry → List Entry
  | [] => []
  | e :: rest => if doubtful e && !rest.any isSet then e :: asked rest else asked rest

def before (opening : Int) (entries : List Entry) : Int := shown ⟨true, opening, rows true entries⟩

/-- The balance an answer leads to. -/
def after (opening : Int) (asShown : Bool) (entries : List Entry) : Int :=
  shown (convert ⟨true, opening, rows asShown entries⟩)

theorem rows_agree (entries : List Entry) (h : asked entries = []) : rows true entries = rows false entries := by
  induction entries with
  | nil => rfl
  | cons e rest ih =>
    simp only [asked] at h
    by_cases hd : (doubtful e && !rest.any isSet) = true
    · rw [ite_eq_left hd] at h; cases h
    · rw [ite_eq_right hd] at h
      simp only [rows, ih h]
      congr 2
      unfold booking
      cases hs : e.source <;> simp_all

/-- **Without an entry to ask about, there is nothing to ask**: both answers lead to the same. -/
theorem no_question_without_doubt (opening : Int) (entries : List Entry) (h : asked entries = []) :
    after opening true entries = after opening false entries := by
  unfold after; rw [rows_agree entries h]

/-- The new amount of an entry that no correction follows. -/
def value (asShown : Bool) (e : Entry) : Int := if booking asShown false e = .asStored then -e.amount else e.amount

theorem value_differs (e : Entry) :
    value false e - value true e = if doubtful e then 2 * e.amount else 0 := by
  unfold value booking
  cases hs : e.source
  case typed | unclear => by_cases hd : doubtful e = true <;> simp [hd] <;> omega
  all_goals simp [doubtful, hs]

theorem go_free (entries : List Entry) (asShown : Bool) (h : entries.any isSet = false) : ∀ was now,
    (go was now (rows asShown entries)).sum =
      (entries.map (value asShown)).sum := by
  induction entries with
  | nil => intro was now; rfl
  | cons e rest ih =>
    intro was now
    rw [List.any_cons, Bool.or_eq_false_iff] at h
    simp only [rows, go, List.map_cons, List.sum_cons]
    rw [ih h.2, h.2]
    congr 1
    unfold rebook value
    have hc : booking asShown false e ≠ .correction := by
      have hs := h.1
      unfold isSet at hs
      unfold booking
      cases hk : e.source <;> simp_all <;> split <;> simp
    cases hb : booking asShown false e <;> simp_all

/-- **The two answers are twice the entries in question apart**, so that a person sees what hangs on them. -/
theorem answers_differ_by_twice (opening : Int) (entries : List Entry) (h : entries.any isSet = false) :
    after opening false entries - after opening true entries = 2 * ((asked entries).map Entry.amount).sum := by
  simp only [after, convert, shown, ite_true, Bool.false_eq_true, ite_false, sum_withAmounts, go_free _ _ h]
  induction entries with
  | nil => simp [asked]
  | cons e rest ih =>
    rw [List.any_cons, Bool.or_eq_false_iff] at h
    have hr := ih h.2
    have hv := value_differs e
    simp only [List.map_cons, List.sum_cons, asked, h.2, Bool.not_false, Bool.and_true]
    by_cases hd : doubtful e = true
    · simp only [hd, ite_true, List.map_cons, List.sum_cons] at hv ⊢
      omega
    · simp only [hd, Bool.false_eq_true, ite_false] at hv ⊢
      omega

/-! ### The months -/

/-- Moved money and corrections are neither spending nor income. -/
def counts (e : Entry) : Bool := match e.source with | .transfer | .set => false | _ => true

/-- What came in and what was spent in a month, from the entries with an amount each. -/
def month (m : Nat) (all : List (Entry × Int)) : Int × Int :=
  let own := (all.filter fun a => counts a.1 && a.1.month == m).map Prod.snd
  ((own.map fun a => max a 0).sum, (own.map fun a => max (-a) 0).sum)

def old (entries : List Entry) : List (Entry × Int) := entries.map fun e => (e, e.amount)

def new (opening : Int) (asShown : Bool) (entries : List Entry) : List (Entry × Int) :=
  entries.zip (go (-opening) (-opening) (rows asShown entries))

/-- How many entries have another amount than before. -/
def changed (all : List (Entry × Int)) : Nat := (all.filter fun a => a.1.amount != a.2).length

/-- **What a month counts stays, only the side changes**: as much as is no income any more is spending now, or the
other way around. -/
theorem what_counts_stays (m : Nat) (all : List (Entry × Int))
    (h : ∀ a ∈ all, counts a.1 = true → a.2 = a.1.amount ∨ a.2 = -a.1.amount) :
    (month m all).1 + (month m all).2 =
      (month m (old (all.map Prod.fst))).1 + (month m (old (all.map Prod.fst))).2 := by
  induction all with
  | nil => rfl
  | cons a rest ih =>
    have hr := ih fun x hx => h x (List.mem_cons_of_mem _ hx)
    unfold month old at hr ⊢
    simp only [List.map_cons, List.filter_cons]
    by_cases hc : (counts a.1 && a.1.month == m) = true
    · have ha := h a List.mem_cons_self (by simp only [Bool.and_eq_true] at hc; exact hc.1)
      simp only [hc, ite_true, List.map_cons, List.sum_cons]
      simp only at hr
      omega
    · simp only [hc, Bool.false_eq_true, ite_false]
      exact hr

theorem new_is_either (asShown : Bool) (entries : List Entry) : ∀ was now,
    ∀ a ∈ entries.zip (go was now (rows asShown entries)), counts a.1 = true →
      a.2 = a.1.amount ∨ a.2 = -a.1.amount := by
  induction entries with
  | nil => intro _ _ a ha; simp at ha
  | cons e rest ih =>
    intro was now a ha hc
    simp only [rows, go, List.zip_cons_cons, List.mem_cons] at ha
    rcases ha with rfl | ha
    · have hb : booking asShown (rest.any isSet) e ≠ .correction := by
        intro hb
        unfold booking at hb
        unfold counts at hc
        cases hs : e.source <;> simp_all <;> split at hb <;> simp_all
      unfold rebook
      cases hk : booking asShown (rest.any isSet) e <;> simp_all
    · exact ih _ _ a ha hc

/-- **No answer makes a month count more or less than it did**: income and spending together stay the same. -/
theorem a_conversion_invents_nothing (m : Nat) (opening : Int) (asShown : Bool) (entries : List Entry) :
    let now := new opening asShown entries
    (month m now).1 + (month m now).2 =
      (month m (old (now.map Prod.fst))).1 + (month m (old (now.map Prod.fst))).2 :=
  what_counts_stays m _ (new_is_either asShown entries _ _)

/-- **A month in which no amount changes is not in the report.** -/
theorem same_amounts_same_month (m : Nat) (all : List (Entry × Int)) (h : changed all = 0) :
    month m all = month m (old (all.map Prod.fst)) := by
  have e : all = old (all.map Prod.fst) := by
    unfold changed at h
    rw [List.length_eq_zero_iff, List.filter_eq_nil_iff] at h
    unfold old
    rw [List.map_map]
    conv => lhs; rw [← List.map_id all]
    apply List.map_congr_left
    intro a ha
    have := h a ha
    simp at this
    simp [Function.comp, this]
  rw [← e]

end CashFlux.DebtRepairs
