/-
SPDX-License-Identifier: MIT

What linked refunds do to the cost of an event. A refund is taken off its purchase, whether or not the
event has the refund too, from the day on which both have come.
Go: internal/txnlinks (Refunds, NetAdjustmentsAsOf), internal/counted (NewAsOf, Count), internal/kernelread and
internal/kernel/events (books.go, view.go).
-/
import CashFlux.Events
import CashFlux.Splits
import CashFlux.Counted

namespace CashFlux.Events

open CashFlux.Splits CashFlux.Counted

/-- A refund and its purchase, by their ids. `amount` is what a person typed, and 0 stands for none, as in
`Splits.refundNet`. -/
structure Link where
  purchase : Nat
  refund : Nat
  amount : Int
  deriving DecidableEq, Repr

def entryOf (books : List Entry) (id : Nat) : Option Entry := books.find? (·.id == id)

/-- Whether a link takes effect at all: one currency, and neither side is left out of reports or a
correction. `refundNet` asks for the directions. -/
def pairs (p r : Entry) : Bool :=
  p.currency == r.currency && !p.leftOut && !p.correction && !r.leftOut && !r.correction

/-- What a link gives back, when `used` is what the links before it gave to each entry: never more than is
left of the purchase or of the refund. It does not ask for the day. One that has not come yet keeps its
part of the purchase, so that what the others give back does not change on its day. -/
def takes (books : List Entry) (used : Nat → Int) (l : Link) : Int :=
  match entryOf books l.purchase, entryOf books l.refund with
  | some p, some r =>
    if pairs p r then
      max 0 (min (refundNet p.own r.own l.amount)
        (min ((p.own.natAbs : Int) - used l.purchase) ((r.own.natAbs : Int) - used l.refund)))
    else 0
  | _, _ => 0

def spend (used : Nat → Int) (l : Link) (n : Int) : Nat → Int :=
  fun i => if i = l.purchase ∨ i = l.refund then used i + n else used i

/-- What all links before the next one gave to each entry. -/
def usedAfter (books : List Entry) (used : Nat → Int) : List Link → Nat → Int
  | [] => used
  | l :: rest => usedAfter books (spend used l (takes books used l)) rest

/-- Whether the day of both sides has come. -/
def arrived (today : Int) (books : List Entry) (l : Link) : Bool :=
  match entryOf books l.purchase, entryOf books l.refund with
  | some p, some r => decide (p.day ≤ today) && decide (r.day ≤ today)
  | _, _ => false

/-- What a link that gives `n` adds to the entry `id`: the purchase gets it, and the refund has it no more. -/
def part (id : Nat) (l : Link) (n : Int) : Int :=
  (if l.purchase = id then n else 0) - (if l.refund = id then n else 0)

def backFrom (today : Int) (books : List Entry) (id : Nat) (used : Nat → Int) : List Link → Int
  | [] => 0
  | l :: rest =>
    (if arrived today books l then part id l (takes books used l) else 0) +
      backFrom today books id (spend used l (takes books used l)) rest

/-- What the links add to an entry today, in the order in which they were made. -/
def back (today : Int) (books : List Entry) (links : List Link) (id : Nat) : Int :=
  backFrom today books id (fun _ => 0) links

/-- The entry with its amount after the links. -/
def Entry.after (today : Int) (books : List Entry) (links : List Link) (e : Entry) : Entry :=
  { e with own := e.own + back today books links e.id }

/-- The books after the links, still in their own currencies. -/
def settled (today : Int) (books : List Entry) (links : List Link) : List Entry :=
  books.map (Entry.after today books links)

/-- What the links before the last one leave for it. -/
def gives (books : List Entry) (links : List Link) (l : Link) : Int :=
  takes books (usedAfter books (fun _ => 0) links) l

/-- The books as one event sees them: `taken` as `has` says. -/
def retag (has : Nat → Bool) (books : List Entry) : List Entry :=
  books.map fun e => { e with taken := has e.id }

/-- The transactions that an event has, out of the tags (event, transaction) of all events. -/
def has (tags : List (Nat × Nat)) (event : Nat) : Nat → Bool := fun id => tags.contains (event, id)

/-! ### What a link gives -/

theorem takes_nonneg (books : List Entry) (used : Nat → Int) (l : Link) : 0 ≤ takes books used l := by
  unfold takes
  split
  · split <;> omega
  · omega

/-- Never more than is left of the purchase, and nothing for one that is no spending. -/
theorem takes_purchase (books : List Entry) (used : Nat → Int) (l : Link) (e : Entry)
    (h : entryOf books l.purchase = some e) :
    (used l.purchase ≤ e.own.natAbs → takes books used l ≤ (e.own.natAbs : Int) - used l.purchase) ∧
    (0 ≤ e.own → takes books used l = 0) := by
  unfold takes
  rw [h]
  cases hr : entryOf books l.refund with
  | none => exact ⟨fun hu => by simp only; omega, fun _ => rfl⟩
  | some r =>
    simp only
    obtain ⟨_, _, _, hz⟩ := refundNet_bounds e.own r.own l.amount
    split
    · refine ⟨fun _ => by omega, fun h0 => ?_⟩
      have := hz (Or.inl h0)
      omega
    · constructor <;> intros <;> omega

/-- Never more than is left of the refund, and nothing for one that brought nothing in. -/
theorem takes_refund (books : List Entry) (used : Nat → Int) (l : Link) (e : Entry)
    (h : entryOf books l.refund = some e) :
    (used l.refund ≤ e.own.natAbs → takes books used l ≤ (e.own.natAbs : Int) - used l.refund) ∧
    (e.own ≤ 0 → takes books used l = 0) := by
  unfold takes
  rw [h]
  cases hp : entryOf books l.purchase with
  | none => exact ⟨fun hu => by simp only; omega, fun _ => rfl⟩
  | some p =>
    simp only
    obtain ⟨_, _, _, hz⟩ := refundNet_bounds p.own e.own l.amount
    split
    · refine ⟨fun _ => by omega, fun h0 => ?_⟩
      have := hz (Or.inr h0)
      omega
    · constructor <;> intros <;> omega

theorem backFrom_bounds (today : Int) (books : List Entry) (e : Entry)
    (h : entryOf books e.id = some e) (links : List Link) :
    ∀ used : Nat → Int, used e.id ≤ e.own.natAbs →
      (e.own ≤ 0 → 0 ≤ backFrom today books e.id used links ∧
        backFrom today books e.id used links ≤ (e.own.natAbs : Int) - used e.id) ∧
      (0 ≤ e.own → backFrom today books e.id used links ≤ 0 ∧
        -((e.own.natAbs : Int) - used e.id) ≤ backFrom today books e.id used links) := by
  induction links with
  | nil => intro used hu; simp only [backFrom]; omega
  | cons l rest ih =>
    intro used hu
    have h0 := takes_nonneg books used l
    have hP := takes_purchase books used l e
    have hR := takes_refund books used l e
    simp only [backFrom]
    by_cases hp : l.purchase = e.id <;> by_cases hr : l.refund = e.id
    · obtain ⟨p1, p2⟩ := hP (by rw [hp]; exact h)
      obtain ⟨r1, r2⟩ := hR (by rw [hr]; exact h)
      have hz : takes books used l = 0 := by
        rcases Int.le_total e.own 0 with s | s
        · exact r2 s
        · exact p2 s
      have hs : spend used l (takes books used l) e.id = used e.id := by simp [spend, hz]
      have := ih (spend used l (takes books used l)) (by rw [hs]; exact hu)
      rw [hs] at this
      simp only [part, hp, hr, hz] at this ⊢
      split <;> omega
    · obtain ⟨p1, p2⟩ := hP (by rw [hp]; exact h)
      rw [hp] at p1
      have hs : spend used l (takes books used l) e.id = used e.id + takes books used l := by
        simp [spend, hp]
      have := ih (spend used l (takes books used l)) (by rw [hs]; have := p1 hu; omega)
      rw [hs] at this
      have a := p1 hu
      simp only [part, hp, hr, ite_true, ite_false]
      split <;> refine ⟨fun s => ?_, fun s => ?_⟩ <;> first
        | (have := this.1 s; omega)
        | (have b := p2 s; have := this.2 s; omega)
    · obtain ⟨r1, r2⟩ := hR (by rw [hr]; exact h)
      rw [hr] at r1
      have hs : spend used l (takes books used l) e.id = used e.id + takes books used l := by
        simp [spend, hr]
      have := ih (spend used l (takes books used l)) (by rw [hs]; have := r1 hu; omega)
      rw [hs] at this
      have a := r1 hu
      simp only [part, hp, hr, ite_true, ite_false]
      split <;> refine ⟨fun s => ?_, fun s => ?_⟩ <;> first
        | (have b := r2 s; have := this.1 s; omega)
        | (have := this.2 s; omega)
    · have hs : spend used l (takes books used l) e.id = used e.id := by
        have a : ¬ e.id = l.purchase := fun x => hp x.symm
        have b : ¬ e.id = l.refund := fun x => hr x.symm
        simp [spend, a, b]
      have := ih (spend used l (takes books used l)) (by rw [hs]; exact hu)
      rw [hs] at this
      simp only [part, hp, hr, ite_false]
      split <;> omega

/-- **Refunds never turn a purchase into a gain, nor a refund into spending**, however many links there
are. -/
theorem after_keeps_direction (today : Int) (books : List Entry) (links : List Link) (e : Entry)
    (h : entryOf books e.id = some e) :
    (e.own ≤ 0 → e.own ≤ (e.after today books links).own ∧ (e.after today books links).own ≤ 0) ∧
    (0 ≤ e.own → 0 ≤ (e.after today books links).own ∧ (e.after today books links).own ≤ e.own) := by
  have := backFrom_bounds today books e h links (fun _ => 0) (by omega)
  simp only [Entry.after, back]
  constructor
  · intro s; have := this.1 s; omega
  · intro s; have := this.2 s; omega

/-- What a link's refund brought in. -/
def refundOwn (books : List Entry) (l : Link) : Int :=
  match entryOf books l.refund with
  | some r => r.own
  | none => 0

theorem backFrom_one_purchase (today : Int) (books : List Entry) (p : Entry)
    (hp : entryOf books p.id = some p) (hpo : p.own < 0) (links : List Link) :
    ∀ used : Nat → Int, (links.map (·.refund)).Nodup → (∀ l ∈ links, used l.refund = 0) →
      (∀ l ∈ links, l.purchase = p.id ∧ l.refund ≠ p.id ∧ arrived today books l = true ∧
        ∃ r, entryOf books l.refund = some r ∧ pairs p r = true) →
      used p.id + backFrom today books p.id used links =
        refundedFrom p.own (used p.id) (links.map fun l => (refundOwn books l, l.amount)) := by
  induction links with
  | nil => intro used _ _ _; simp [backFrom, refundedFrom]
  | cons l rest ih =>
    intro used hn hu hl
    simp only [List.map_cons, List.nodup_cons, List.mem_map, not_exists, not_and] at hn
    obtain ⟨h1, h2, h3, r, hr, hpr⟩ := hl l List.mem_cons_self
    have hu0 := hu l List.mem_cons_self
    obtain ⟨b0, _, b2, b3⟩ := refundNet_bounds p.own r.own l.amount
    have ht : takes books used l =
        min (refundNet p.own r.own l.amount) (max (-p.own - used p.id) 0) := by
      simp only [takes, h1, hp, hr, hpr, hu0, ite_true]
      rcases Int.lt_or_le 0 r.own with s | s
      · have := b2 s; omega
      · have := b3 (Or.inr s); omega
    have hs : spend used l (takes books used l) p.id = used p.id + takes books used l := by
      simp [spend, h1]
    have := ih (spend used l (takes books used l)) hn.2
      (fun x hx => by
        have a : ¬ x.refund = l.refund := hn.1 x hx
        have b : ¬ x.refund = l.purchase := by
          rw [h1]; exact (hl x (List.mem_cons_of_mem _ hx)).2.1
        simp [spend, a, b, hu x (List.mem_cons_of_mem _ hx)])
      (fun x hx => hl x (List.mem_cons_of_mem _ hx))
    rw [hs, ht] at this
    simp only [backFrom, h3, ite_true, part, h1, ite_eq_right h2, List.map_cons, refundedFrom]
    rw [show refundOwn books l = r.own by simp [refundOwn, hr], ← this, ht]
    omega

/-- **One purchase with refunds of its own**: they give back what `Splits.totalRefunded` says, so all that
is proved there holds here. -/
theorem back_is_totalRefunded (today : Int) (books : List Entry) (p : Entry) (links : List Link)
    (hp : entryOf books p.id = some p) (hpo : p.own < 0) (hn : (links.map (·.refund)).Nodup)
    (hl : ∀ l ∈ links, l.purchase = p.id ∧ l.refund ≠ p.id ∧ arrived today books l = true ∧
      ∃ r, entryOf books l.refund = some r ∧ pairs p r = true) :
    back today books links p.id =
      totalRefunded p.own (links.map fun l => (refundOwn books l, l.amount)) := by
  have := backFrom_one_purchase today books p hp hpo links (fun _ => 0) hn (fun _ _ => rfl) hl
  simp only [Int.zero_add] at this
  exact this

/-! ### Links that change nothing -/

theorem spend_nothing (used : Nat → Int) (l : Link) : spend used l 0 = used := by
  funext i
  unfold spend
  split <;> omega

theorem backFrom_append (today : Int) (books : List Entry) (id : Nat) (a b : List Link) :
    ∀ used, backFrom today books id used (a ++ b) =
      backFrom today books id used a + backFrom today books id (usedAfter books used a) b := by
  induction a with
  | nil => intro used; simp [backFrom, usedAfter]
  | cons l rest ih => intro used; simp only [List.cons_append, backFrom, usedAfter, ih]; omega

/-- **A link that gives nothing changes nothing**, wherever it stands among the others. -/
theorem idle_link (today : Int) (books : List Entry) (a b : List Link) (l : Link)
    (h : ∀ used, takes books used l = 0) :
    settled today books (a ++ l :: b) = settled today books (a ++ b) := by
  have hb : ∀ id, back today books (a ++ l :: b) id = back today books (a ++ b) id := by
    intro id
    unfold back
    rw [backFrom_append, backFrom_append]
    simp [backFrom, h, spend_nothing, part]
  simp [settled, Entry.after, hb]

theorem takes_unpaired (books : List Entry) (l : Link) (p r : Entry)
    (hp : entryOf books l.purchase = some p) (hr : entryOf books l.refund = some r)
    (h : pairs p r = false) (used : Nat → Int) : takes books used l = 0 := by
  simp [takes, hp, hr, h]

/-- **A link between two currencies changes nothing.** -/
theorem other_currency_link (today : Int) (books : List Entry) (a b : List Link) (l : Link) (p r : Entry)
    (hp : entryOf books l.purchase = some p) (hr : entryOf books l.refund = some r)
    (h : p.currency ≠ r.currency) :
    settled today books (a ++ l :: b) = settled today books (a ++ b) :=
  idle_link today books a b l (takes_unpaired books l p r hp hr (by simp [pairs, h]))

/-- **A refund or a purchase that is left out of reports, or only corrects a balance, changes nothing on
the other side.** -/
theorem hidden_link (today : Int) (books : List Entry) (a b : List Link) (l : Link) (p r : Entry)
    (hp : entryOf books l.purchase = some p) (hr : entryOf books l.refund = some r)
    (h : p.leftOut = true ∨ p.correction = true ∨ r.leftOut = true ∨ r.correction = true) :
    settled today books (a ++ l :: b) = settled today books (a ++ b) :=
  idle_link today books a b l (takes_unpaired books l p r hp hr (by
    rcases h with h | h | h | h <;> simp [pairs, h]))

/-- What the last link adds to an entry. -/
theorem back_last (today : Int) (books : List Entry) (links : List Link) (l : Link) (id : Nat) :
    back today books (links ++ [l]) id = back today books links id +
      (if arrived today books l then part id l (gives books links l) else 0) := by
  unfold back gives
  rw [backFrom_append]
  simp [backFrom]

/-- **A refund waits for its day**: until then every entry stays as it is without the newest link. This
does not hold for an older link: see `older_refund_reserves`. -/
theorem future_refund_waits (today : Int) (books : List Entry) (links : List Link) (l : Link)
    (h : arrived today books l = false) :
    settled today books (links ++ [l]) = settled today books links := by
  simp [settled, Entry.after, back_last, h]

/-- **What a link gives back does not depend on the day**: the refund that comes first in time does not take
the part of one that was linked before it. $100.00 with two refunds of $60.00, of which the first link is
for one that comes tomorrow: today $40.00 are back and not $60.00, and tomorrow all $100.00. -/
theorem older_refund_reserves :
    let buy : Entry := ⟨0, -10000, 0, some (1, 1), 0, true, false, false, false⟩
    let soon : Entry := ⟨1, 6000, 0, some (1, 1), 1, false, false, false, false⟩
    let here : Entry := ⟨2, 6000, 0, some (1, 1), 0, false, false, false, false⟩
    let books := [buy, soon, here]
    cost 0 (settled 0 books [⟨0, 1, 0⟩, ⟨0, 2, 0⟩]) = 6000 ∧
    cost 0 (settled 0 books [⟨0, 2, 0⟩]) = 4000 ∧
    cost 1 (settled 1 books [⟨0, 1, 0⟩, ⟨0, 2, 0⟩]) = 0 := by decide

/-! ### What a refund does to the cost -/

theorem entryOf_mem (books : List Entry) (hn : (books.map (·.id)).Nodup) (e : Entry) (he : e ∈ books) :
    entryOf books e.id = some e := by
  unfold entryOf
  induction books with
  | nil => simp at he
  | cons x rest ih =>
    simp only [List.map_cons, List.nodup_cons, List.mem_map, not_exists, not_and] at hn
    rcases List.mem_cons.mp he with h | h
    · subst h; simp
    · have hx : (x.id == e.id) = false := by
        simp only [beq_eq_false_iff_ne]
        intro heq
        exact hn.1 e h heq.symm
      rw [List.find?_cons_of_neg (by simp [hx])]
      exact ih hn.2 h

/-- Sums that differ in one entry only. -/
theorem sum_change (books : List Entry) (hn : (books.map (·.id)).Nodup) (x : Entry) (hx : x ∈ books)
    (f g : Entry → Int) (h : ∀ e ∈ books, e.id ≠ x.id → g e = f e) :
    (books.map g).sum = (books.map f).sum + (g x - f x) := by
  induction books with
  | nil => simp at hx
  | cons y rest ih =>
    simp only [List.map_cons, List.nodup_cons, List.mem_map, not_exists, not_and] at hn
    simp only [List.map_cons, List.sum_cons]
    rcases List.mem_cons.mp hx with hy | hy
    · subst hy
      have hr : rest.map g = rest.map f := List.map_congr_left fun e he =>
        h e (List.mem_cons_of_mem _ he) fun heq => hn.1 e he heq
      rw [hr]; omega
    · have hne : y.id ≠ x.id := fun heq => hn.1 x hy heq.symm
      rw [h y List.mem_cons_self hne, ih hn.2 hy fun e he => h e (List.mem_cons_of_mem _ he)]
      omega

theorem after_counts (today : Int) (books : List Entry) (links : List Link) (e : Entry) :
    (e.after today books links).counts today = e.counts today := rfl

theorem net_settled (today : Int) (books : List Entry) (links : List Link) :
    net today (settled today books links) =
      (books.map fun e => (e.after today books links).counted today).sum := by
  simp [net, settled, List.map_map, Function.comp_def]

/-- An entry that the last link does not name stays as it is. -/
theorem after_other (today : Int) (books : List Entry) (links : List Link) (l : Link) (e : Entry)
    (hp : e.id ≠ l.purchase) (hr : e.id ≠ l.refund) :
    e.after today books (links ++ [l]) = e.after today books links := by
  simp only [Entry.after, back_last, part, Ne.symm hp, Ne.symm hr, ite_false]
  split <;> simp

/-- The purchase has what the last link gives. -/
theorem after_purchase (today : Int) (books : List Entry) (links : List Link) (l : Link) (e : Entry)
    (hp : e.id = l.purchase) (hr : e.id ≠ l.refund) (ha : arrived today books l = true) :
    (e.after today books (links ++ [l])).own = (e.after today books links).own + gives books links l := by
  simp only [Entry.after, back_last, part, hp, ha, ite_true]
  rw [ite_eq_right (by rw [← hp]; exact Ne.symm hr)]
  omega

/-- The refund has it no more. -/
theorem after_refund (today : Int) (books : List Entry) (links : List Link) (l : Link) (e : Entry)
    (hp : e.id ≠ l.purchase) (hr : e.id = l.refund) (ha : arrived today books l = true) :
    (e.after today books (links ++ [l])).own = (e.after today books links).own - gives books links l := by
  simp only [Entry.after, back_last, part, hr, ha, ite_true]
  rw [ite_eq_right (by rw [← hr]; exact Ne.symm hp)]
  omega

/-- In the household's own currency an amount is worth itself. -/
theorem value_own (e : Entry) (h : e.rate = some (1, 1)) : e.value = e.own := by
  simp only [Entry.value, h]
  exact convert_one e.own 1 (by omega)

theorem value_mono (a b : Entry) (hr : a.rate = b.rate) (h : a.own ≤ b.own) : a.value ≤ b.value := by
  unfold Entry.value
  rw [← hr]
  split
  · exact convert_mono _ _ h
  · omega

/-- **A refund lowers the cost also when the event does not have it**, on the day on which both have
come: never the other way, and in the household's own currency by just what it gives back. -/
theorem refund_lowers_untagged (today : Int) (books : List Entry) (links : List Link) (l : Link) (p : Entry)
    (hn : (books.map (·.id)).Nodup) (hp : p ∈ books) (hid : p.id = l.purchase) (hne : p.id ≠ l.refund)
    (hu : ∀ e ∈ books, e.id = l.refund → e.taken = false) (ha : arrived today books l = true) :
    cost today (settled today books (links ++ [l])) ≤ cost today (settled today books links) ∧
    (p.counts today = true → p.rate = some (1, 1) →
      cost today (settled today books (links ++ [l])) =
        cost today (settled today books links) - gives books links l) := by
  have hs := sum_change books hn p hp
    (fun e => (e.after today books links).counted today)
    (fun e => (e.after today books (links ++ [l])).counted today) (by
      intro e he hx
      by_cases hr : e.id = l.refund
      · have hc : e.counts today = false := by simp [Entry.counts, Entry.listed, hu e he hr]
        simp [Entry.counted, after_counts, hc]
      · simp only [after_other today books links l e (fun h => hx (h.trans hid.symm)) hr])
  have ho := after_purchase today books links l p hid hne ha
  have hg := takes_nonneg books (usedAfter books (fun _ => 0) links) l
  simp only [cost, net_settled]
  rw [hs]
  simp only [Entry.counted, after_counts]
  constructor
  · by_cases hc : p.counts today = true
    · have := value_mono (p.after today books links) (p.after today books (links ++ [l])) rfl
        (by rw [ho]; unfold gives; omega)
      simp only [hc, ite_true]; omega
    · simp [hc]
  · intro hc hrate
    simp only [hc, ite_true]
    rw [value_own _ (show (p.after today books links).rate = _ from hrate),
      value_own _ (show (p.after today books (links ++ [l])).rate = _ from hrate), ho]
    omega

/-- **A refund that the event has counts once.** When it has both sides, in the household's own currency,
the link moves the money from the day of the refund to the purchase and leaves the cost. -/
theorem link_of_two_tagged (today : Int) (books : List Entry) (links : List Link) (l : Link) (p r : Entry)
    (hn : (books.map (·.id)).Nodup) (hp : p ∈ books) (hr : r ∈ books)
    (hid : p.id = l.purchase) (hrid : r.id = l.refund) (hne : p.id ≠ r.id)
    (hpc : p.counts today = true) (hrc : r.counts today = true)
    (hpr : p.rate = some (1, 1)) (hrr : r.rate = some (1, 1)) (ha : arrived today books l = true) :
    cost today (settled today books (links ++ [l])) = cost today (settled today books links) := by
  let f := fun e : Entry => (e.after today books links).counted today
  let g := fun e : Entry => (e.after today books (links ++ [l])).counted today
  let h := fun e : Entry => if e.id = p.id then g e else f e
  have h1 : (books.map h).sum = (books.map f).sum + (h p - f p) :=
    sum_change books hn p hp f h fun e _ hx => by simp [h, hx]
  have h2 : (books.map g).sum = (books.map h).sum + (g r - h r) :=
    sum_change books hn r hr h g fun e _ hx => by
      by_cases hxp : e.id = p.id
      · simp [h, hxp]
      · simp only [h, hxp, ite_false, f, g]
        rw [after_other today books links l e (fun x => hxp (x.trans hid.symm)) fun x => hx (x.trans hrid.symm)]
  have hop := after_purchase today books links l p hid (by rw [← hrid]; exact hne) ha
  have hor := after_refund today books links l r (by rw [← hid]; exact Ne.symm hne) hrid ha
  have e1 : h p = (p.after today books links).own + gives books links l := by
    simp only [h, g, ite_true, Entry.counted, after_counts, hpc]
    rw [value_own _ (show (p.after today books (links ++ [l])).rate = _ from hpr), hop]
  have e2 : f p = (p.after today books links).own := by
    simp only [f, Entry.counted, after_counts, hpc, ite_true]
    exact value_own _ hpr
  have e3 : h r = (r.after today books links).own := by
    simp only [h, f, Ne.symm hne, ite_false, Entry.counted, after_counts, hrc, ite_true]
    exact value_own _ hrr
  have e4 : g r = (r.after today books links).own - gives books links l := by
    simp only [g, Entry.counted, after_counts, hrc, ite_true]
    rw [value_own _ (show (r.after today books (links ++ [l])).rate = _ from hrr), hor]
  simp only [cost, net_settled]
  show -(books.map g).sum = -(books.map f).sum
  omega

/-- What the first link gives: all of the refund, as far as the purchase has it. -/
theorem first_gives (books : List Entry) (l : Link) (p r : Entry)
    (hp : entryOf books l.purchase = some p) (hr : entryOf books l.refund = some r)
    (h : pairs p r = true) (hpo : p.own < 0) (hro : 0 < r.own) :
    gives books [] l = refundNet p.own r.own l.amount := by
  obtain ⟨h0, h1, h2, _⟩ := refundNet_bounds p.own r.own l.amount
  have a := h1 hpo
  have b := h2 hro
  simp only [gives, usedAfter, takes, hp, hr, h, ite_true]
  omega

/-- **One refund for one purchase.** Up to the purchase nothing of the refund is left; of a larger one the
purchase is paid back in full and the rest stays with the refund. -/
theorem one_refund (today : Int) (books : List Entry) (l : Link) (p r : Entry)
    (hp : entryOf books l.purchase = some p) (hr : entryOf books l.refund = some r)
    (hpid : p.id = l.purchase) (hrid : r.id = l.refund) (h : pairs p r = true)
    (hpo : p.own < 0) (hro : 0 < r.own) (hl : l.amount = 0) (ha : arrived today books l = true) :
    (r.own ≤ -p.own → (r.after today books [l]).own = 0 ∧
      (p.after today books [l]).own = p.own + r.own) ∧
    (-p.own ≤ r.own → (p.after today books [l]).own = 0 ∧
      (r.after today books [l]).own = p.own + r.own) := by
  have hne : p.id ≠ r.id := by
    intro heq
    rw [hpid, hrid] at heq
    rw [heq, hr] at hp
    have : r = p := Option.some.inj hp
    subst this
    omega
  have hg := first_gives books l p r hp hr h hpo hro
  rw [hl, refundNet_worked_out p.own r.own hpo hro] at hg
  have h1 := after_purchase today books [] l p hpid (by rw [← hrid]; exact hne) ha
  have h2 := after_refund today books [] l r (by rw [← hpid]; exact Ne.symm hne) hrid ha
  have b1 : (p.after today books []).own = p.own := by simp [Entry.after, back, backFrom]
  have b2 : (r.after today books []).own = r.own := by simp [Entry.after, back, backFrom]
  simp only [List.nil_append] at h1 h2
  omega

/-! ### Which event has what -/

theorem entryOf_retag (f : Nat → Bool) (books : List Entry) (id : Nat) :
    entryOf (retag f books) id = (entryOf books id).map fun e => { e with taken := f e.id } := by
  simp [entryOf, retag, List.find?_map, Function.comp_def]

theorem takes_retag (f : Nat → Bool) (books : List Entry) (used : Nat → Int) (l : Link) :
    takes (retag f books) used l = takes books used l := by
  unfold takes
  rw [entryOf_retag, entryOf_retag]
  cases entryOf books l.purchase <;> cases entryOf books l.refund <;> rfl

theorem arrived_retag (today : Int) (f : Nat → Bool) (books : List Entry) (l : Link) :
    arrived today (retag f books) l = arrived today books l := by
  unfold arrived
  rw [entryOf_retag, entryOf_retag]
  cases entryOf books l.purchase <;> cases entryOf books l.refund <;> rfl

theorem back_retag (today : Int) (f : Nat → Bool) (books : List Entry) (links : List Link) (id : Nat) :
    back today (retag f books) links id = back today books links id := by
  unfold back
  generalize (fun _ : Nat => (0 : Int)) = used
  induction links generalizing used with
  | nil => rfl
  | cons l rest ih => simp only [backFrom, takes_retag, arrived_retag, ih]

/-- **What a refund gives back is the same for every event**, whichever has the purchase or the refund. -/
theorem settled_retag (today : Int) (f : Nat → Bool) (books : List Entry) (links : List Link) :
    settled today (retag f books) links = retag f (settled today books links) := by
  simp only [settled, retag, List.map_map]
  apply List.map_congr_left
  intro e _
  simp only [Function.comp_def, Entry.after]
  congr 2
  exact back_retag today f books links e.id

/-- **Events stand apart**: a tag of another event changes nothing in this one. -/
theorem events_apart (today : Int) (books : List Entry) (links : List Link) (tags : List (Nat × Nat))
    (event other id : Nat) (h : other ≠ event) :
    settled today (retag (has ((other, id) :: tags) event) books) links =
      settled today (retag (has tags event) books) links := by
  have : has ((other, id) :: tags) event = has tags event := by
    funext i
    simp [has, Ne.symm h]
  rw [this]

theorem nothing_counts_nothing (e : Entry) (today : Int) (h : e.own = 0) :
    e.counted today = 0 ∧ e.missingRate today = false := by
  constructor
  · unfold Entry.counted Entry.value
    rw [h]
    split
    · split
      · exact convert_nothing _ _
      · rfl
    · rfl
  · simp [Entry.missingRate, h]

/-- **It makes no difference whether the event has the refund too** when all of it is taken off the
purchase: see `one_refund` for when that is. What is beyond the purchase stays with the refund, so it
counts, as a gain, only when the event has the refund (`more_back_is_a_gain`). -/
theorem tagged_same (today : Int) (entries : List Entry) (f g : Nat → Bool) (id : Nat)
    (h0 : ∀ e ∈ entries, e.id = id → e.own = 0) (h : ∀ i, i ≠ id → f i = g i) :
    net today (retag f entries) = net today (retag g entries) ∧
    cost today (retag f entries) = cost today (retag g entries) ∧
    incomplete today (retag f entries) = incomplete today (retag g entries) := by
  have key : net today (retag f entries) = net today (retag g entries) ∧
      incomplete today (retag f entries) = incomplete today (retag g entries) := by
    induction entries with
    | nil => exact ⟨rfl, rfl⟩
    | cons e rest ih =>
      obtain ⟨i1, i2⟩ := ih fun x hx => h0 x (List.mem_cons_of_mem _ hx)
      have c : ∀ k : Nat → Bool, retag k (e :: rest) = { e with taken := k e.id } :: retag k rest :=
        fun _ => rfl
      have n : ∀ x xs, incomplete today (x :: xs) = (x.missingRate today || incomplete today xs) := by
        intro x xs; simp [incomplete]
      rw [c, c, net_cons, net_cons, n, n, i1, i2]
      by_cases hid : e.id = id
      · have z := h0 e List.mem_cons_self hid
        have a := nothing_counts_nothing { e with taken := f e.id } today z
        have b := nothing_counts_nothing { e with taken := g e.id } today z
        rw [a.1, a.2, b.1, b.2]
        exact ⟨rfl, rfl⟩
      · rw [h e.id hid]
        exact ⟨rfl, rfl⟩
  exact ⟨key.1, by unfold cost; rw [key.1], key.2⟩

/-- **More back than was paid is a gain only for an event that has the refund.** $100.00 with $130.00 back:
0 with the purchase alone, a gain of $30.00 with both. -/
theorem more_back_is_a_gain (today : Int) (books : List Entry) (l : Link) (p r : Entry)
    (hp : entryOf books l.purchase = some p) (hr : entryOf books l.refund = some r)
    (hpid : p.id = l.purchase) (hrid : r.id = l.refund) (h : pairs p r = true)
    (hpo : p.own < 0) (hro : -p.own < r.own) (hl : l.amount = 0) (ha : arrived today books l = true)
    (hrate : r.rate = some (1, 1)) :
    (p.after today books [l]).counted today = 0 ∧
    (r.after today books [l]).counted today = if r.counts today then p.own + r.own else 0 := by
  obtain ⟨_, k⟩ := one_refund today books l p r hp hr hpid hrid h hpo (by omega) hl ha
  obtain ⟨k1, k2⟩ := k (by omega)
  refine ⟨(nothing_counts_nothing _ today k1).1, ?_⟩
  rw [Entry.counted, after_counts, value_own _ (show (r.after today books [l]).rate = _ from hrate), k2]

/-! ### The same as elsewhere -/

/-- An entry as `internal/counted` reads it. -/
def asCounted (moneyBack : Nat → Bool) (backAdj : Int) (e : Entry) : TxnInput :=
  ⟨e.own, e.transfer, e.leftOut, e.correction, moneyBack e.id, backAdj⟩

/-- What Transactions adds up for an entry whose day has come: spending and income after the links. -/
def inTransactions (today : Int) (moneyBack : Nat → Bool) (books : List Entry) (links : List Link)
    (e : Entry) : Int :=
  let t := asCounted moneyBack (back today books links e.id) e
  if e.day ≤ today ∧ (kindOf t = .spent ∨ kindOf t = .income) then
    match e.rate with
    | some (num, den) => convert num den (effectiveOwn t)
    | none => 0
  else 0

theorem kindOf_adds (t : TxnInput) :
    (kindOf t = .spent ∨ kindOf t = .income) ↔
      (t.excludeFromReports || t.isCheckpoint) = false ∧ t.isTransfer = false := by
  unfold kindOf
  by_cases h1 : t.amount < 0 <;> by_cases h2 : (t.isMoneyBack && !(decide (t.backAdj < 0))) = true <;>
    cases t.excludeFromReports <;> cases t.isCheckpoint <;> cases t.isTransfer <;> simp only [h1, h2] <;> decide

/-- **An event costs what Transactions says its entries cost**, whether money back is marked as that or
not. -/
theorem same_as_transactions (today : Int) (moneyBack : Nat → Bool) (books : List Entry) (links : List Link) :
    net today (settled today books links) =
      ((books.filter (·.taken)).map (inTransactions today moneyBack books links)).sum := by
  have one : ∀ e : Entry, (e.after today books links).counted today =
      if e.taken then inTransactions today moneyBack books links e else 0 := by
    intro e
    simp only [Entry.counted, after_counts, inTransactions, kindOf_adds]
    simp only [Entry.counts, Entry.listed, asCounted, effectiveOwn, Entry.value, Entry.after]
    by_cases a : e.taken = true <;> by_cases b : e.transfer = true <;> by_cases c : e.leftOut = true <;>
      by_cases d : e.correction = true <;>
      by_cases hd : e.day ≤ today <;> simp [a, b, c, d, hd] <;>
      cases e.rate <;> rfl
  rw [net_settled]
  generalize inTransactions today moneyBack books links = v at one
  simp only [one]
  clear one
  induction books with
  | nil => rfl
  | cons e rest ih => cases h : e.taken <;> simp [h, ih]

end CashFlux.Events
