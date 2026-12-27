/-
SPDX-License-Identifier: MIT

What the Goals page does before and after the formula for a month's part: which entries count for
this month, what a goal had when the month began, what a purchase out of it does, what it had in the
past, and in how many months it got its part.

Growth, debts and other currencies are left out here; `Goals`, `GoalAsk`, `DebtGoal` and `GoalSharing`
have them. A day is a month (0 is this month, -1 the one before) and a day in it.

Go: internal/goalplan/goalplan.go (`Of`, `since`, `part`, `later`, `MonthsLeft`),
internal/kernel/goals/history.go (`flows`, `before`, `past`, `monthsMet`), page.go (`percent`,
`expected`, `month`).
-/
namespace CashFlux.GoalPages

/-- How an amount came to a goal or left it. `old` is a month of entries that were added up. -/
inductive Kind where
  | aside | opening | out | spent | back | old
  deriving DecidableEq, Repr

structure Move where
  month : Int
  day : Int
  amount : Int
  kind : Kind
  deriving Repr, DecidableEq

/-- What a move did to the money of the goal. -/
def Move.net (m : Move) : Int :=
  match m.kind with
  | .aside | .opening | .back | .old => m.amount
  | .out | .spent => -m.amount

/-- What a person set aside or took back out. -/
def Move.byHand (m : Move) : Int :=
  match m.kind with
  | .aside | .old => m.amount
  | .out => -m.amount
  | .opening | .spent | .back => 0

/-- What a purchase took, below zero for what came back. -/
def Move.bought (m : Move) : Int :=
  match m.kind with
  | .spent => m.amount
  | .back => -m.amount
  | .aside | .opening | .out | .old => 0

structure Pause where
  fromMonth : Int
  fromDay : Int
  toMonth : Int
  toDay : Int
  deriving Repr, DecidableEq

structure Goal where
  have_ : Int
  target : Int
  /-- The amount a month a person set, or 0. -/
  set : Int
  due : Option (Int × Int)
  created : Option (Int × Int)
  moves : List Move
  pauses : List Pause
  deriving Repr

def addUp (f : Move → Int) (p : Move → Bool) (moves : List Move) : Int :=
  (moves.map fun m => if p m then f m else 0).sum

theorem addUp_cons (f : Move → Int) (p : Move → Bool) (m : Move) (moves : List Move) :
    addUp f p (m :: moves) = (if p m then f m else 0) + addUp f p moves := by simp [addUp]

/-! ### 1. This month -/

def lacking (want has : Int) : Int := max (want - has) 0

/-- How many months are left, this one counted. A day on the first of a month leaves the month before
it as the last one. Never less than one, and never more than a hundred years and a month. -/
def monthsLeft (from_ : Int) (due : Int × Int) : Int :=
  min (max ((if due.2 = 1 then due.1 - 1 else due.1) - from_ + 1) 1) 1201

/-- The smallest whole amount that brings `missing` together in so many months. -/
def least (missing months : Int) : Int := (missing + months - 1) / months

theorem least_enough (missing months : Int) (hm : 0 < months) : missing ≤ least missing months * months := by
  unfold least
  have h := Int.lt_mul_ediv_self_add (x := missing + months - 1) hm
  rw [Int.mul_comm] at h
  omega

/-- One less would not do. -/
theorem least_smallest (missing months : Int) (hm : 0 < months) :
    (least missing months - 1) * months < missing := by
  unfold least
  have h := Int.ediv_mul_le (missing + months - 1) (Int.ne_of_gt hm)
  rw [Int.sub_mul]
  omega

def byDay (g : Goal) (from_ missing : Int) : Option Int :=
  g.due.map fun d => least missing (monthsLeft from_ d)

/-- The part of a month that begins with `missing` to go: what a person set, or what the day asks. -/
def part (g : Goal) (from_ missing : Int) : Option Int :=
  if 0 < g.set then some (min g.set missing) else byDay g from_ missing

def thisMonth (m : Move) : Bool := decide (0 ≤ m.month)

def aside (g : Goal) : Int := addUp Move.byHand thisMonth g.moves
def used (g : Goal) : Int := addUp Move.bought thisMonth g.moves

/-- What the goal had when the month began: what was set aside since is taken off, and what purchases
took is put back. -/
def start (g : Goal) : Int := g.have_ - aside g + used g

def monthly (g : Goal) : Option Int := part g 0 (lacking g.target (start g))

/-- What is still to be set aside this month. -/
def needs (g : Goal) : Int :=
  match monthly g with
  | none => 0
  | some p => if g.target ≤ g.have_ then 0 else min (lacking p (aside g)) (lacking g.target g.have_)

/-- What the part becomes with the next month when purchases changed the goal in this one. -/
def later (g : Goal) : Option Int :=
  match g.due with
  | none => none
  | some d =>
    if g.target ≤ g.have_ ∨ 0 < g.set ∨ used g = 0 then none
    else
      let amount := least (lacking g.target (g.have_ + needs g)) (monthsLeft 1 d)
      if amount = 0 then none else some amount

/-- The goal after a person set an amount aside today, and after a purchase out of it. -/
def setAside (g : Goal) (day amount : Int) : Goal :=
  { g with have_ := g.have_ + amount, moves := ⟨0, day, amount, .aside⟩ :: g.moves }
def buy (g : Goal) (day amount : Int) : Goal :=
  { g with have_ := g.have_ - amount, moves := ⟨0, day, amount, .spent⟩ :: g.moves }

theorem setAside_aside (g : Goal) (day amount : Int) : aside (setAside g day amount) = aside g + amount := by
  simp [aside, setAside, addUp_cons, thisMonth, Move.byHand]; omega

theorem setAside_used (g : Goal) (day amount : Int) : used (setAside g day amount) = used g := by
  simp [used, setAside, addUp_cons, thisMonth, Move.bought]

/-- **Setting money aside does not change this month's part**: the month began with what it began. -/
theorem setAside_keeps_the_part (g : Goal) (day amount : Int) :
    monthly (setAside g day amount) = monthly g := by
  have h : start (setAside g day amount) = start g := by
    unfold start; rw [setAside_aside, setAside_used]; simp [setAside]; omega
  unfold monthly; rw [h]; rfl

/-- **What was set aside is not asked for again**: with every cent of what is needed the goal asks for one
cent less, until nothing is left to set aside. -/
theorem setAside_is_not_asked_again (g : Goal) (day amount : Int) (h0 : 0 ≤ amount) (h : amount ≤ needs g) :
    needs (setAside g day amount) = needs g - amount := by
  unfold needs at h ⊢
  rw [setAside_keeps_the_part, setAside_aside]
  cases hp : monthly g with
  | none => rw [hp] at h; simp at h ⊢; omega
  | some p =>
    rw [hp] at h
    simp only [setAside] at h ⊢
    unfold lacking at h ⊢
    split at h <;> split <;> omega

/-- **A purchase out of the goal does not change this month's part.** What it took is spread over the
months after this one. -/
theorem buy_keeps_the_part (g : Goal) (day amount : Int) : monthly (buy g day amount) = monthly g := by
  have h : start (buy g day amount) = start g := by
    simp [start, aside, used, buy, addUp_cons, thisMonth, Move.byHand, Move.bought]; omega
  unfold monthly; rw [h]; rfl

/-- **With what is needed now and the part in every month after it, the target is there by its day.** -/
theorem part_reaches_by_the_day (g : Goal) (d : Int × Int) (p : Int) (hd : g.due = some d) (hs : g.set ≤ 0)
    (hu : used g = 0) (hp : monthly g = some p) :
    g.target ≤ g.have_ + needs g + p * (monthsLeft 0 d - 1) := by
  have hm : 1 ≤ monthsLeft 0 d := by unfold monthsLeft; omega
  have hpart : p = least (lacking g.target (start g)) (monthsLeft 0 d) := by
    unfold monthly part byDay at hp
    rw [ite_eq_right (by omega), hd] at hp
    simpa using hp.symm
  have he := least_enough (lacking g.target (start g)) (monthsLeft 0 d) (by omega)
  rw [← hpart] at he
  have hp0 : 0 ≤ p := by
    rw [hpart]; unfold least; exact Int.ediv_nonneg (by unfold lacking; omega) (by omega)
  have hrest : 0 ≤ p * (monthsLeft 0 d - 1) := Int.mul_nonneg hp0 (by omega)
  unfold needs
  rw [hp]
  dsimp only
  split
  · omega
  · rw [Int.mul_sub, Int.mul_one] at hrest ⊢
    unfold start lacking at he
    unfold lacking
    rw [hu] at he
    omega

/-- **After a purchase the later part still reaches the target by its day.** -/
theorem later_reaches_by_the_day (g : Goal) (d : Int × Int) (p : Int) (hd : g.due = some d)
    (hp : later g = some p) :
    g.target ≤ g.have_ + needs g + p * monthsLeft 1 d := by
  have hm : 0 < monthsLeft 1 d := by unfold monthsLeft; omega
  unfold later at hp
  rw [hd] at hp
  dsimp only at hp
  split at hp
  · cases hp
  · split at hp
    · cases hp
    · have hq := Option.some.inj hp
      have he := least_enough (lacking g.target (g.have_ + needs g)) (monthsLeft 1 d) hm
      rw [hq] at he
      unfold lacking at he
      omega

/-! ### 2. The past -/

/-- What a goal had at the end of a month: what it has less all that came after. -/
def hadAfter (g : Goal) (month : Int) : Int :=
  max (g.have_ - addUp Move.net (fun m => decide (month < m.month)) g.moves) 0

/-- **When every move was written down, what a goal had at the end of a month is what had come together
by then**: nothing that happened later is in it. -/
theorem past_is_what_came_before (g : Goal) (month : Int)
    (h : g.have_ = addUp Move.net (fun _ => true) g.moves) :
    hadAfter g month = max (addUp Move.net (fun m => decide (m.month ≤ month)) g.moves) 0 := by
  unfold hadAfter
  rw [h]
  suffices hs : addUp Move.net (fun _ => true) g.moves
      = addUp Move.net (fun m => decide (month < m.month)) g.moves
        + addUp Move.net (fun m => decide (m.month ≤ month)) g.moves by omega
  generalize g.moves = l
  induction l with
  | nil => simp [addUp]
  | cons m rest ih =>
    simp only [addUp_cons, ih]
    by_cases hm : month < m.month
    · have : ¬ m.month ≤ month := by omega
      simp [hm, this]; omega
    · have : m.month ≤ month := by omega
      simp [hm, this]; omega

/-- **The line moves in a month by what happened in it**, where nothing is missing from the record. -/
theorem past_moves_by_the_month (g : Goal) (month : Int)
    (h : 0 ≤ g.have_ - addUp Move.net (fun m => decide (month < m.month)) g.moves)
    (h' : 0 ≤ g.have_ - addUp Move.net (fun m => decide (month - 1 < m.month)) g.moves) :
    hadAfter g month - hadAfter g (month - 1)
      = addUp Move.net (fun m => decide (m.month = month)) g.moves := by
  have hs : addUp Move.net (fun m => decide (month - 1 < m.month)) g.moves
      = addUp Move.net (fun m => decide (month < m.month)) g.moves
        + addUp Move.net (fun m => decide (m.month = month)) g.moves := by
    generalize g.moves = l
    induction l with
    | nil => simp [addUp]
    | cons m rest ih =>
      simp only [addUp_cons, ih]
      by_cases h1 : month < m.month
      · have h2 : month - 1 < m.month := by omega
        have h3 : ¬ m.month = month := by omega
        simp [h1, h2, h3]; omega
      · by_cases h3 : m.month = month
        · have h2 : month - 1 < m.month := by omega
          simp [h1, h2, h3]; omega
        · have h2 : ¬ month - 1 < m.month := by omega
          simp only [h1, h2, h3, decide_false, Bool.false_eq_true, ite_false]; omega
  unfold hadAfter
  omega

/-- The months of the line: from the first move, 24 at most, up to the last month that is over. -/
def pastMonths (g : Goal) : List Int :=
  match g.moves with
  | [] => []
  | m :: rest =>
    let first := max (rest.foldl (fun a x => min a x.month) m.month) (-24)
    (List.range (0 - first).toNat).map fun (i : Nat) => first + (i : Int)

/-! ### 3. In how many months it got its part -/

/-- The day a goal was added: the one that was written down, or that of its first entry. An old month
stands for its first day. -/
def before (a b : Int × Int) : Bool := decide (a.1 < b.1 ∨ a.1 = b.1 ∧ a.2 < b.2)

def added (g : Goal) : Option (Int × Int) :=
  match g.created with
  | some d => some d
  | none => (g.moves.filterMap fun m => match m.kind with
      | .aside | .opening => some (m.month, m.day)
      | .old => some (m.month, 1)
      | .out | .spent | .back => none).foldl (fun best d => match best with
        | none => some d
        | some b => if before d b then some d else some b) none

def pausedIn (g : Goal) (month : Int) : Bool :=
  g.pauses.any fun p => before (p.fromMonth, p.fromDay) (month + 1, 1) && before (month, 1) (p.toMonth, p.toDay)

/-- What a month says: nothing when the goal was paused or asked for nothing, or whether it got its
part. The part is the one it had then, from what it had when that month began. -/
def judge (g : Goal) (month : Int) : Option Bool :=
  if pausedIn g month then none
  else match part g month (lacking g.target (hadAfter g (month - 1))) with
    | none => none
    | some p =>
      if p = 0 then none
      else some (decide (p ≤ addUp Move.byHand (fun m => decide (m.month = month)) g.moves))

/-- The months that are looked at: the last six that are over and began after the goal was added. -/
def judged (g : Goal) : List Int :=
  match added g with
  | none => []
  | some d => ([-1, -2, -3, -4, -5, -6] : List Int).takeWhile fun month => !before (month, 1) d

def monthsMet (g : Goal) : Nat × Nat :=
  let said := (judged g).filterMap (judge g)
  ((said.filter id).length, said.length)

/-- Never more months than were looked at, and never more than six. -/
theorem monthsMet_bounds (g : Goal) : (monthsMet g).1 ≤ (monthsMet g).2 ∧ (monthsMet g).2 ≤ 6 := by
  refine ⟨List.length_filter_le _ _, ?_⟩
  unfold monthsMet
  dsimp only
  refine Nat.le_trans (List.length_filterMap_le _ _) ?_
  unfold judged
  split
  · simp
  · exact Nat.le_trans (List.takeWhile_sublist _).length_le (Nat.le_refl 6)

/-- **What is set aside this month never changes what is said about the months before it.** -/
theorem this_month_leaves_the_past (g : Goal) (day amount month : Int) (hm : month < 0) :
    judge (setAside g day amount) month = judge g month := by
  have h1 : hadAfter (setAside g day amount) (month - 1) = hadAfter g (month - 1) := by
    unfold hadAfter setAside
    simp only [addUp_cons, Move.net]
    have : month - 1 < 0 := by omega
    simp [this]; omega
  have h2 : addUp Move.byHand (fun m => decide (m.month = month)) (setAside g day amount).moves
      = addUp Move.byHand (fun m => decide (m.month = month)) g.moves := by
    have : ¬ (0 : Int) = month := by omega
    simp [setAside, addUp_cons, this]
  unfold judge
  rw [h1, h2]
  rfl

/-! ### 4. Percentages and the answer of the page -/

def percent (has target : Int) : Int :=
  if target ≤ 0 ∨ target ≤ has then 100 else max has 0 * 100 / target

/-- **A page says 100% only when all of it is there.** -/
theorem percent_full_iff (has target : Int) (ht : 0 < target) : percent has target = 100 ↔ target ≤ has := by
  unfold percent
  split
  · rename_i h; constructor
    · intro; omega
    · intro; rfl
  · rename_i h
    have hlt : max has 0 * 100 / target < 100 := Int.ediv_lt_of_lt_mul ht (by omega)
    constructor <;> intro <;> omega

/-- Where equal steps would be, `gone` of `whole` days after the goal was added. -/
def expected (gone whole : Int) : Int :=
  if whole ≤ 0 then 100 else min (max ((gone * 100).tdiv whole) 1) 100

theorem expected_bounds (gone whole : Int) : 1 ≤ expected gone whole ∧ expected gone whole ≤ 100 := by
  unfold expected; split <;> omega

/-- A day later is never expected to have less. -/
theorem expected_grows (a b whole : Int) (h : a ≤ b) (h0 : 0 ≤ a) : expected a whole ≤ expected b whole := by
  unfold expected
  split
  · omega
  · have : (a * 100).tdiv whole ≤ (b * 100).tdiv whole := by
      rw [Int.tdiv_eq_ediv_of_nonneg (by omega), Int.tdiv_eq_ediv_of_nonneg (by omega)]
      exact Int.ediv_le_ediv (by omega) (by omega)
    omega

inductive Case where
  | done | lacking | open_ | partly
  deriving Repr, DecidableEq

/-- What the page answers about this month, and the amount it names. -/
def answer (need asideSoFar free : Int) : Case × Int :=
  if need = 0 then (.done, asideSoFar)
  else if free < need then (.lacking, need - free)
  else if asideSoFar ≤ 0 then (.open_, need)
  else (.partly, need)

/-- **What is lacking and what is free are what is needed**, and something is lacking exactly when the
free money does not reach. -/
theorem answer_lacking (need asideSoFar free : Int) (hn : 0 < need) :
    ((answer need asideSoFar free).1 = .lacking ↔ free < need)
      ∧ (free < need → (answer need asideSoFar free).2 + free = need) := by
  unfold answer
  have : need ≠ 0 := by omega
  by_cases h : free < need
  · simp [this, h]
  · by_cases h2 : asideSoFar ≤ 0 <;> simp [this, h, h2]

end CashFlux.GoalPages
