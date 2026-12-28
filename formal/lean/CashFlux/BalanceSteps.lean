/-
SPDX-License-Identifier: MIT

What the balances beside the lines of a bank's file say about which way the money went, when nothing else does:
- in a file without gaps each line after the first one that was booked gets its true direction;
- a file that lists the newest line first is read just as well, as long as one order fits better than the other;
- the balances say nothing about the first line that was booked: both directions agree with all of them, so without
  the balance before it a person has to be asked.

When both orders fit equally well, the balances do not say which line came first. That case is not part of this.
Neither are fees, and what words and signs say.

Go: internal/statement/proving.go (follow, stepOf, steps).
-/
namespace CashFlux.BalanceSteps

/-- A line: the size of its amount, which is not zero, and the balance after it. -/
structure Line where
  size : Nat
  balance : Int
  deriving DecidableEq, Repr

/-- Money in is 1 and money out is -1. -/
def Direction (d : Int) : Prop := d = 1 ∨ d = -1

/-- What a line does to a balance: the balance of a debt that is shown as what is owed goes the other way. -/
def moves (owed : Bool) (d : Int) (size : Nat) : Int := if owed then -(d * size) else d * size

/-- The direction that a change of the balance gives an amount (`stepOf`). -/
def way (size : Nat) (change : Int) : Option Int :=
  if change = size then some 1 else if change = -size then some (-1) else none

/-- The directions of lines in the order in which they were booked, from the balance before them when it is known
(`follow`). -/
def follow (owed : Bool) : Option Int → List Line → List (Option Int)
  | _, [] => []
  | before, l :: rest =>
    (before.bind fun b => way l.size (if owed then b - l.balance else l.balance - b)) :: follow owed (some l.balance) rest

/-- How many lines do not follow from the one before. The first one does not count. -/
def missed (ds : List (Option Int)) : Nat := ds.tail.countP Option.isNone

/-- The lines were booked in this order, with these directions, from a balance on. -/
def Booked (owed : Bool) : Int → List Int → List Line → Prop
  | _, [], [] => True
  | b, d :: ds, l :: rest => Direction d ∧ 0 < l.size ∧ l.balance = b + moves owed d l.size ∧ Booked owed l.balance ds rest
  | _, _, _ => False

inductive Verdict where
  /-- Most balances do not follow, so they say nothing. -/
  | nothing
  /-- Both orders fit equally well. -/
  | either
  | ways (ds : List (Option Int))
  deriving DecidableEq, Repr

/-- The directions of the lines of a file, which has the oldest or the newest first (`steps`). `start` is the balance
that the file states for its begin. -/
def steps (owed : Bool) (start : Option Int) (lines : List Line) : Verdict :=
  let forward := follow owed start lines
  let back := follow owed start lines.reverse
  if lines.length < 2 ∨ lines.length - 1 ≤ 2 * min (missed forward) (missed back) then .nothing
  else if missed forward < missed back then .ways forward
  else if missed back < missed forward then .ways back.reverse
  else .either

/-- `steps` for an account. The balances of a debt can be what is owed, above zero, or what it holds, below zero; when
there are both, they are not read. `opening` is money in the account, also for a debt. -/
def read (debt : Bool) (opening : Option Int) (lines : List Line) : Verdict :=
  let above := lines.any (0 < ·.balance)
  let below := lines.any (·.balance < 0)
  if debt && above == below then .nothing
  else if debt && above then steps true (opening.map (-·)) lines
  else steps false opening lines

theorem way_true {owed : Bool} {b d : Int} {l : Line} (hd : Direction d) (hs : 0 < l.size)
    (h : l.balance = b + moves owed d l.size) :
    way l.size (if owed then b - l.balance else l.balance - b) = some d := by
  have e : (if owed then b - l.balance else l.balance - b) = d * l.size := by
    rw [h]; unfold moves; cases owed <;> simp <;> omega
  rw [e]
  unfold way
  rcases hd with hd | hd
  · subst hd; simp
  · subst hd
    rw [ite_eq_right (by omega), ite_eq_left (by omega)]

/-- **With the balance before them known, all lines get their true direction.** -/
theorem follow_true {owed : Bool} : ∀ {lines : List Line} {ds : List Int} {b : Int},
    Booked owed b ds lines → follow owed (some b) lines = ds.map some
  | [], [], _, _ => rfl
  | [], _ :: _, _, h => h.elim
  | _ :: _, [], _, h => h.elim
  | l :: rest, d :: ds, b, ⟨hd, hs, hb, more⟩ => by
    rw [follow, follow_true more, Option.bind_some, way_true hd hs hb]
    rfl

/-- **Without it, all but the first one do**, and the first one gets none. -/
theorem follow_true_after {owed : Bool} {l : Line} {rest : List Line} {d : Int} {ds : List Int} {b : Int}
    (h : Booked owed b (d :: ds) (l :: rest)) : follow owed none (l :: rest) = none :: ds.map some := by
  rw [follow, follow_true h.2.2.2]
  rfl

/-- What a file states for its begin is the balance before the first line that was booked, or nothing. -/
def States (start : Option Int) (b : Int) : Prop := start = none ∨ start = some b

/-- A direction that is given is the true one. -/
def AllTrue (found : List (Option Int)) (ds : List Int) : Prop :=
  found.length = ds.length ∧ ∀ (i : Nat) (d : Int), found[i]? = some (some d) → ds[i]? = some d

theorem follow_sound {owed : Bool} {lines : List Line} {ds : List Int} {b : Int} {start : Option Int}
    (h : Booked owed b ds lines) (s : States start b) :
    AllTrue (follow owed start lines) ds ∧ missed (follow owed start lines) = 0 := by
  have all : ∀ l : List Int, (l.map some).countP Option.isNone = 0 := by
    intro l; rw [List.countP_eq_zero]; simp
  rcases s with s | s
  · subst s
    cases lines with
    | nil => cases ds with
      | nil => exact ⟨⟨rfl, by simp [follow]⟩, rfl⟩
      | cons => exact h.elim
    | cons l rest => cases ds with
      | nil => exact h.elim
      | cons d ds =>
        rw [follow_true_after h]
        refine ⟨⟨by simp, fun i x hx => ?_⟩, all ds⟩
        cases i with
        | zero => simp at hx
        | succ i => simpa using hx
  · subst s
    rw [follow_true h]
    refine ⟨⟨by simp, fun i x hx => by simpa using hx⟩, ?_⟩
    unfold missed
    rw [← List.map_tail]
    exact all _

theorem true_reverse {found : List (Option Int)} {ds : List Int} (h : AllTrue found ds) : AllTrue found.reverse ds.reverse := by
  obtain ⟨e, h⟩ := h
  refine ⟨by simp [e], fun i d hi => ?_⟩
  have lt : i < found.length := by
    have := (List.getElem?_eq_some_iff.1 hi).1
    simpa using this
  rw [List.getElem?_reverse lt] at hi
  rw [List.getElem?_reverse (by omega), ← e]
  exact h _ _ hi

/-- **No line gets a wrong direction**, whether the file has the oldest line first or the newest: `ds` are the true
directions in the order of the file. -/
theorem steps_true {owed : Bool} {start : Option Int} {lines : List Line} {ds : List Int} {b : Int} {found : List (Option Int)}
    (h : steps owed start lines = .ways found) (s : States start b)
    (booked : Booked owed b ds lines ∨ Booked owed b ds.reverse lines.reverse) : AllTrue found ds := by
  unfold steps at h
  dsimp only at h
  split at h
  · simp at h
  · rcases booked with booked | booked
    · obtain ⟨t, z⟩ := follow_sound booked s
      split at h
      · exact Verdict.ways.inj h ▸ t
      · split at h
        · omega
        · simp at h
    · obtain ⟨t, z⟩ := follow_sound booked s
      split at h
      · omega
      · split at h
        · have := true_reverse t
          rw [List.reverse_reverse] at this
          exact Verdict.ways.inj h ▸ this
        · simp at h

/-- **Every line but the first one that was booked gets a direction**, so a person is asked about one line at most. -/
theorem steps_all {owed : Bool} {start : Option Int} {l : Line} {rest : List Line} {d : Int} {ds : List Int} {b : Int}
    (booked : Booked owed b (d :: ds) (l :: rest)) (s : States start b) :
    ∃ first, follow owed start (l :: rest) = first :: ds.map some ∧ (start = some b → first = some d) := by
  rcases s with s | s
  · subst s; exact ⟨none, follow_true_after booked, by simp⟩
  · subst s; exact ⟨some d, follow_true booked, fun _ => rfl⟩

/-- **The balances say nothing about the first line that was booked.** Whatever way it went, there is a balance before
it with which the whole file is right. -/
theorem first_unknown {owed : Bool} {l : Line} {rest : List Line} {d : Int} {ds : List Int} {b : Int}
    (booked : Booked owed b (d :: ds) (l :: rest)) (d' : Int) (h : Direction d') :
    ∃ b', Booked owed b' (d' :: ds) (l :: rest) :=
  ⟨l.balance - moves owed d' l.size, h, booked.2.1, by omega, booked.2.2.2⟩

end CashFlux.BalanceSteps
