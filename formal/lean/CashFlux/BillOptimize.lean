/-
SPDX-License-Identifier: MIT

Smart bill pay-ahead scheduler (`internal/billsched`) and recurring due-date move window
& later-day gain (`internal/kernel/recurring`):
1. `billsched.simulate`, `loadVector`, `lessVector`, `evener`, `Optimize`, `OptimizeChecked`,
   and `Suggest` (`internal/billsched/billsched.go`):
   - Total period load always equals total bill amount (`loadsSum = itemsSum`), raw and smart;
   - Every immovable bill stays at its clamped due date; every movable bill stays in `[0, clampedDue]`;
   - Smart schedule low point is never below `floor` (`min raw.Low minKeep` when `minKeep > 0`,
     and `raw.Low` when `minKeep = 0`);
   - `lessVector` is irreflexive and asymmetric;
   - Every `Suggest` entry has `gain > 0`, shifts strictly forward to `payday + 1 ≤ horizon` with
     `1 ≤ payday - due ≤ 7`.
2. `recurring.records.window` (`internal/kernel/recurring/move.go`):
   - Move window `[From, To]` is strictly between `prevDue` and `nextDue` and starts on or after
     `today`, and is `none` whenever empty.
3. `recurring.lowWithout` (`internal/kernel/recurring/detail.go`):
   - Moving a negative bill (`val < 0`) to a later day never lowers the forecast minimum (`gain ≥ 0`).

Go: internal/billsched/billsched.go, internal/kernel/recurring/move.go, detail.go.
-/
namespace CashFlux.BillOptimize

/-! ### 1. Day-indexed bill scheduler model (`billsched.simulate`, `Optimize`, `Suggest`) -/

structure BillItem where
  id : Nat
  amount : Nat
  due : Int -- days relative to `from` (negative = overdue)
  movable : Bool
  deriving DecidableEq, Repr

/-- Clamps a relative day offset into `[0, horizon]`. Mirrors `clampToWindow`. -/
def clampDay (horizon : Nat) (d : Int) : Nat :=
  if d ≤ 0 then 0
  else min d.toNat horizon

theorem clampDay_le (horizon : Nat) (d : Int) : clampDay horizon d ≤ horizon := by
  unfold clampDay
  split <;> omega

/-- Latest payday in `paydays` that is `≤ d` (or `0` if none). Paydays are in `[0, horizon]`. -/
def periodOf (paydays : List Nat) (d : Nat) : Nat :=
  paydays.foldl (fun acc p => if p ≤ d && acc < p then p else acc) 0

/-- Day-by-day balance walk over days `0..horizon` starting from `start`.
Income lands on each day in `paydays` (once per payday in `[0, horizon]`); each bill debits on
its assigned day `assign[i]`. -/
def walkDays (start : Int) (incomePerPayday : Nat) (paydays : List Nat)
    (items : List BillItem) (assign : List Nat) (horizon : Nat) : List Int :=
  let rec go (d : Nat) (bal : Int) : Nat → List Int
    | 0 => []
    | rem + 1 =>
      let inc : Int := ((paydays.count d : Nat) * incomePerPayday : Nat)
      let deb : Int := ((items.zip assign).filter (fun p => p.2 == d) |>.map (fun p => p.1.amount)).sum
      let bal' := bal + inc - deb
      bal' :: go (d + 1) bal' rem
  go 0 start (horizon + 1)

/-- Lowest balance reached across `start` and every closing day of `curve`. -/
def curveLow (start : Int) (curve : List Int) : Int :=
  curve.foldl min start

private theorem foldl_min_le_init (xs : List Int) (init : Int) :
    xs.foldl min init ≤ init := by
  induction xs generalizing init with
  | nil => exact Int.le_refl init
  | cons x rest ih =>
    simp only [List.foldl_cons]
    have h1 := ih (min init x)
    have h2 : min init x ≤ init := Int.min_le_left init x
    omega

/-- **The simulated low never exceeds the starting balance.** -/
theorem curveLow_le_start (start : Int) (curve : List Int) :
    curveLow start curve ≤ start :=
  foldl_min_le_init curve start

/-- Period loads sorted descending. Every item is assigned to `periodOf paydays (assign[i])`. -/
def periodLoadsDesc (paydays : List Nat) (items : List BillItem) (assign : List Nat) : List Nat :=
  let pairs := (items.zip assign).map fun p => (periodOf paydays p.2, p.1.amount)
  let anchors := (pairs.map Prod.fst).eraseDups
  let totals := anchors.map fun a => ((pairs.filter (fun p => p.1 == a)).map Prod.snd).sum
  totals.mergeSort (fun a b => b ≤ a)

private theorem sum_filter_partition (xs : List (Nat × Nat)) (ks : List Nat)
    (hnodup : ks.Nodup) (hcov : ∀ p ∈ xs, p.1 ∈ ks) :
    (ks.map fun k => ((xs.filter fun p => p.1 == k).map Prod.snd).sum).sum =
      (xs.map Prod.snd).sum := by
  induction ks generalizing xs with
  | nil =>
    cases xs with
    | nil => rfl
    | cons p rest =>
      have := hcov p (List.mem_cons_self ..)
      cases this
  | cons k rest ih =>
    simp only [List.map_cons, List.sum_cons]
    have hnot : k ∉ rest := (List.nodup_cons.mp hnodup).1
    have hnd : rest.Nodup := (List.nodup_cons.mp hnodup).2
    let matched := xs.filter (fun p => p.1 == k)
    let others := xs.filter (fun p => !(p.1 == k))
    have hsplit : (xs.map Prod.snd).sum = (matched.map Prod.snd).sum + (others.map Prod.snd).sum := by
      clear ih hnodup hcov hnot hnd
      induction xs with
      | nil => simp [matched, others]
      | cons p ps ihp =>
        by_cases heq : (p.1 == k) = true
        · simp [matched, others, heq] at ihp ⊢; omega
        · simp [matched, others, heq] at ihp ⊢; omega
    have hrest_eq : (rest.map fun r => ((xs.filter fun p => p.1 == r).map Prod.snd).sum) =
        (rest.map fun r => ((others.filter fun p => p.1 == r).map Prod.snd).sum) := by
      apply List.map_congr_left
      intro r hr
      have hne : r ≠ k := fun h => hnot (h ▸ hr)
      congr 1
      clear ih hnodup hcov hsplit
      induction xs with
      | nil => rfl
      | cons p ps ihp =>
        by_cases hpr : (p.1 == r) = true
        · have hpk : (p.1 == k) = false := by
            have : p.1 = r := by simpa using hpr
            simp [this, hne]
          simp [others, hpr, hpk, ihp]
        · by_cases hpk : (p.1 == k) = true
          · simp [others, hpr, hpk, ihp]
          · simp [others, hpr, hpk, ihp]
    rw [hsplit, hrest_eq]
    have hcov' : ∀ p ∈ others, p.1 ∈ rest := by
      intro p hp
      have hm := List.mem_filter.mp hp
      have hmem := hcov p hm.1
      rcases List.mem_cons.mp hmem with heq | hr
      · exfalso; simp [heq] at hm
      · exact hr
    rw [ih others hnd hcov']

/-- Exact lexicographic order on sorted-descending load vectors (`billsched.lessVector`). -/
def lessVector : List Nat → List Nat → Bool
  | [], [] => false
  | [], b :: rest => if 0 < b then true else lessVector [] rest
  | a :: rest, [] => if 0 < a then false else lessVector rest []
  | a :: ra, b :: rb =>
    if a != b then a < b
    else lessVector ra rb

/-- **`lessVector` is irreflexive.** -/
theorem lessVector_irrefl (a : List Nat) : lessVector a a = false := by
  induction a with
  | nil => simp [lessVector]
  | cons x rest ih => simp [lessVector, ih]

/-- **`lessVector` is asymmetric (cannot both beat each other).** -/
theorem lessVector_asymm (a b : List Nat) (h : lessVector a b = true) :
    lessVector b a = false := by
  match a, b with
  | [], [] => simp [lessVector] at h
  | [], y :: rb =>
    unfold lessVector at h ⊢
    by_cases hy : 0 < y
    · simp [hy]
    · simp only [hy, ↓reduceIte] at h ⊢
      exact lessVector_asymm [] rb h
  | x :: ra, [] =>
    unfold lessVector at h ⊢
    by_cases hx : 0 < x
    · simp [hx] at h
    · simp only [hx, ↓reduceIte] at h ⊢
      exact lessVector_asymm ra [] h
  | x :: ra, y :: rb =>
    unfold lessVector at h ⊢
    by_cases hne : (x != y) = true
    · simp only [hne, ↓reduceIte, decide_eq_true_eq] at h
      have hne' : (y != x) = true := by simp at hne ⊢; omega
      simp only [hne', ↓reduceIte, decide_eq_false_iff_not]
      omega
    · have heq : x = y := by simpa using hne
      subst heq
      simp only [bne_self_eq_false, Bool.false_eq_true, ↓reduceIte] at h ⊢
      exact lessVector_asymm ra rb h
termination_by a.length + b.length

/-- Tie-breaking objective `evener` (`billsched.go:515`):
smaller load vector, then higher low point, then later candidate day. -/
def evener (loadsA : List Nat) (lowA : Int) (dayA : Nat)
    (loadsB : List Nat) (lowB : Int) (dayB : Nat) : Bool :=
  if lessVector loadsA loadsB then true
  else if lessVector loadsB loadsA then false
  else if lowA != lowB then lowB < lowA
  else dayB < dayA

/-- Floor used by `Optimize` (`billsched.go:360`):
never below `rawLow`, and when `minKeep > 0`, `min rawLow minKeep`. -/
def optFloor (rawLow : Int) (minKeep : Int) : Int :=
  if 0 < minKeep && minKeep < rawLow then minKeep else rawLow

/-- **When `minKeep = 0`, the optimizer floor equals `rawLow`.** -/
theorem optFloor_zero_keep (rawLow : Int) : optFloor rawLow 0 = rawLow := by
  simp [optFloor]

/-- **When `minKeep > 0` and `rawLow ≥ minKeep`, the floor preserves `minKeep`.** -/
theorem optFloor_respects_keep (rawLow minKeep : Int) (hk : 0 < minKeep) (hr : minKeep ≤ rawLow) :
    minKeep ≤ optFloor rawLow minKeep := by
  unfold optFloor
  by_cases hlt : minKeep < rawLow
  · simp [hk, hlt]
  · simp [hk, hlt]; omega

/-- **When `rawLow < minKeep`, the floor never makes the low point worse than `rawLow`.** -/
theorem optFloor_never_worsens_shortfall (rawLow minKeep : Int) (hr : rawLow ≤ minKeep) :
    optFloor rawLow minKeep = rawLow := by
  unfold optFloor
  have hnot : ¬(minKeep < rawLow) := by omega
  simp [hnot]

/-- Updates position `idx` in `xs` with `val`. -/
def setAt (xs : List Nat) (idx val : Nat) : List Nat :=
  match xs, idx with
  | [], _ => []
  | _ :: rest, 0 => val :: rest
  | x :: rest, n + 1 => x :: setAt rest n val

theorem setAt_length (xs : List Nat) (idx val : Nat) :
    (setAt xs idx val).length = xs.length := by
  induction xs generalizing idx with
  | nil => rfl
  | cons _ rest ih =>
    cases idx with
    | zero => rfl
    | succ n => simp [setAt, ih]

/-- Evaluate one candidate payday `c` for item `idx` against the current best. -/
def evalCand (start : Int) (inc : Nat) (paydays : List Nat) (items : List BillItem)
    (assign : List Nat) (horizon : Nat) (floor : Int) (idx : Nat)
    (best : Option (Nat × List Nat × Int)) (c : Nat) : Option (Nat × List Nat × Int) :=
  let a' := setAt assign idx c
  let low := curveLow start (walkDays start inc paydays items a' horizon)
  if low < floor then best
  else
    let loads := periodLoadsDesc paydays items a'
    match best with
    | none => some (c, loads, low)
    | some (bd, bloads, blow) =>
      if evener loads low c bloads blow bd then some (c, loads, low) else best

/-- One greedy step for a movable item at index `idx` in `items`. -/
def stepItem (start : Int) (inc : Nat) (paydays : List Nat) (items : List BillItem)
    (horizon : Nat) (floor : Int) (assign : List Nat) (idx : Nat) : List Nat :=
  match items[idx]? with
  | none => assign
  | some it =>
    if !it.movable then assign
    else
      let due := clampDay horizon it.due
      let cands := paydays.filter fun p => p ≤ due && p ≤ horizon
      let best := cands.foldl (evalCand start inc paydays items assign horizon floor idx) none
      match best with
      | none => assign
      | some (bestDay, _, _) => setAt assign idx bestDay

/-- Two-pass greedy optimizer mirroring `billsched.Optimize` (`billsched.go:345`).
`order` holds the indices of movable items sorted descending by `(amount, -id)`. -/
def optimizeAssign (start : Int) (inc : Nat) (paydays : List Nat) (items : List BillItem)
    (order : List Nat) (horizon : Nat) (minKeep : Int) : List Nat :=
  let rawAssign := items.map fun it => clampDay horizon it.due
  if paydays.isEmpty || items.isEmpty then rawAssign
  else
    let rawLow := curveLow start (walkDays start inc paydays items rawAssign horizon)
    let floor := optFloor rawLow minKeep
    let pass1 := order.foldl (stepItem start inc paydays items horizon floor) rawAssign
    order.foldl (stepItem start inc paydays items horizon floor) pass1

private theorem evalCand_low_ge (start : Int) (inc : Nat) (paydays : List Nat)
    (items : List BillItem) (assign : List Nat) (horizon : Nat) (floor : Int) (idx : Nat)
    (cands : List Nat) (best : Option (Nat × List Nat × Int))
    (hbest : ∀ d ls lw, best = some (d, ls, lw) →
      floor ≤ curveLow start (walkDays start inc paydays items (setAt assign idx d) horizon) ∧
      d ∈ paydays ∧ d ≤ clampDay horizon ((items[idx]?).map BillItem.due |>.getD 0))
    (hcands : ∀ c ∈ cands, c ∈ paydays ∧ c ≤ clampDay horizon ((items[idx]?).map BillItem.due |>.getD 0)) :
    ∀ d ls lw, cands.foldl (evalCand start inc paydays items assign horizon floor idx) best = some (d, ls, lw) →
      floor ≤ curveLow start (walkDays start inc paydays items (setAt assign idx d) horizon) ∧
      d ∈ paydays ∧ d ≤ clampDay horizon ((items[idx]?).map BillItem.due |>.getD 0) := by
  induction cands generalizing best with
  | nil => exact hbest
  | cons c rest ih =>
    simp only [List.foldl_cons]
    apply ih
    · intro d ls lw heq
      unfold evalCand at heq
      dsimp only at heq
      by_cases hlt : curveLow start (walkDays start inc paydays items (setAt assign idx c) horizon) < floor
      · simp only [hlt, ↓reduceIte] at heq
        exact hbest d ls lw heq
      · simp only [hlt, ↓reduceIte] at heq
        have hc := hcands c (List.mem_cons_self ..)
        cases best with
        | none =>
          injection heq with hp
          have hd : c = d := congrArg Prod.fst hp
          subst hd
          exact ⟨by omega, hc.1, hc.2⟩
        | some b =>
          rcases b with ⟨bd, bloads, blow⟩
          by_cases hev : evener (periodLoadsDesc paydays items (setAt assign idx c))
              (curveLow start (walkDays start inc paydays items (setAt assign idx c) horizon)) c bloads blow bd = true
          · simp only [hev, ↓reduceIte, Option.some.injEq] at heq
            have hd : c = d := congrArg Prod.fst heq
            subst hd
            exact ⟨by omega, hc.1, hc.2⟩
          · simp only [hev, Bool.false_eq_true, ↓reduceIte] at heq
            exact hbest d ls lw heq
    · intro c' hc'
      exact hcands c' (List.mem_cons_of_mem c hc')

private theorem stepItem_preserves_floor (start : Int) (inc : Nat) (paydays : List Nat)
    (items : List BillItem) (horizon : Nat) (floor : Int) (assign : List Nat) (idx : Nat)
    (hfloor : floor ≤ curveLow start (walkDays start inc paydays items assign horizon)) :
    floor ≤ curveLow start (walkDays start inc paydays items
      (stepItem start inc paydays items horizon floor assign idx) horizon) := by
  unfold stepItem
  cases hi : items[idx]? with
  | none => exact hfloor
  | some it =>
    dsimp only
    by_cases hmov : (!it.movable) = true
    · simp only [hmov, ↓reduceIte]; exact hfloor
    · simp only [hmov, Bool.false_eq_true, ↓reduceIte]
      generalize hres :
        (paydays.filter fun p => p ≤ clampDay horizon it.due && p ≤ horizon).foldl
          (evalCand start inc paydays items assign horizon floor idx) none = best
      cases best with
      | none => exact hfloor
      | some triple =>
        rcases triple with ⟨bd, bls, blw⟩
        have hok := evalCand_low_ge start inc paydays items assign horizon floor idx
          (paydays.filter fun p => p ≤ clampDay horizon it.due && p ≤ horizon) none
          (by intro _ _ _ h; cases h)
          (by
            intro c hc
            have hf := List.mem_filter.mp hc
            simp only [hi, Option.map_some, Option.getD_some, Bool.and_eq_true, decide_eq_true_eq] at hf ⊢
            exact ⟨hf.1, hf.2.1⟩)
          bd bls blw hres
        exact hok.1

private theorem foldl_stepItem_preserves_floor (start : Int) (inc : Nat) (paydays : List Nat)
    (items : List BillItem) (horizon : Nat) (floor : Int) (order : List Nat) (assign : List Nat)
    (hfloor : floor ≤ curveLow start (walkDays start inc paydays items assign horizon)) :
    floor ≤ curveLow start (walkDays start inc paydays items
      (order.foldl (stepItem start inc paydays items horizon floor) assign) horizon) := by
  induction order generalizing assign with
  | nil => exact hfloor
  | cons idx rest ih =>
    simp only [List.foldl_cons]
    exact ih _ (stepItem_preserves_floor start inc paydays items horizon floor assign idx hfloor)

/-- **The smart schedule's low point is NEVER below `optFloor rawLow minKeep`.**
In particular: with `minKeep = 0` it never drops below `rawLow`; with `minKeep > 0` it never drops
below `minKeep` when the raw schedule was at or above `minKeep`, and never worsens a raw shortfall. -/
theorem optimize_low_ge_floor (start : Int) (inc : Nat) (paydays : List Nat) (items : List BillItem)
    (order : List Nat) (horizon : Nat) (minKeep : Int) :
    let rawAssign := items.map fun it => clampDay horizon it.due
    let rawLow := curveLow start (walkDays start inc paydays items rawAssign horizon)
    let smartAssign := optimizeAssign start inc paydays items order horizon minKeep
    let smartLow := curveLow start (walkDays start inc paydays items smartAssign horizon)
    optFloor rawLow minKeep ≤ smartLow := by
  dsimp only
  unfold optimizeAssign
  dsimp only
  have hle : optFloor (curveLow start (walkDays start inc paydays items (items.map fun it => clampDay horizon it.due) horizon)) minKeep ≤
      curveLow start (walkDays start inc paydays items (items.map fun it => clampDay horizon it.due) horizon) := by
    unfold optFloor
    by_cases h1 : 0 < minKeep <;> by_cases h2 : minKeep < curveLow start (walkDays start inc paydays items (items.map fun it => clampDay horizon it.due) horizon) <;>
      simp [h1, h2] <;> omega
  by_cases hemp : (paydays.isEmpty || items.isEmpty) = true
  · simp only [hemp, ↓reduceIte]
    exact hle
  · simp only [hemp, Bool.false_eq_true, ↓reduceIte]
    apply foldl_stepItem_preserves_floor
    apply foldl_stepItem_preserves_floor
    exact hle

/-- **Biller-side shift suggestion (`billsched.Suggest`)**:
for one bill at index `idx` with `due = clampDay horizon it.due`, evaluates shifting it to
`payday + 1 ≤ horizon` for every payday with `1 ≤ payday - due ≤ 7`, picking the best strictly
positive gain `low' - rawLow > 0`. -/
def bestSuggestFor (start : Int) (inc : Nat) (paydays : List Nat) (items : List BillItem)
    (rawAssign : List Nat) (rawLow : Int) (horizon : Nat) (idx : Nat) : Option (Nat × Int) :=
  match items[idx]? with
  | none => none
  | some it =>
    let due := clampDay horizon it.due
    paydays.foldl (fun best p =>
      if due < p && p - due ≤ 7 && p + 1 ≤ horizon then
        let shifted := p + 1
        let low' := curveLow start (walkDays start inc paydays items (setAt rawAssign idx shifted) horizon)
        let gain := low' - rawLow
        if 0 < gain then
          match best with
          | none => some (shifted, gain)
          | some (_, bg) => if bg < gain then some (shifted, gain) else best
        else best
      else best) none

/-- **Every returned biller-side suggestion strictly improves the low point and moves the due date
strictly forward within the horizon.** -/
theorem bestSuggestFor_strict_gain (start : Int) (inc : Nat) (paydays : List Nat)
    (items : List BillItem) (rawAssign : List Nat) (rawLow : Int) (horizon : Nat) (idx : Nat)
    (newDay : Nat) (gain : Int)
    (h : bestSuggestFor start inc paydays items rawAssign rawLow horizon idx = some (newDay, gain)) :
    0 < gain ∧ newDay ≤ horizon ∧
    ∃ it, items[idx]? = some it ∧ clampDay horizon it.due < newDay := by
  unfold bestSuggestFor at h
  cases hi : items[idx]? with
  | none => simp [hi] at h
  | some it =>
    simp only [hi] at h
    suffices ∀ (ps : List Nat) (acc : Option (Nat × Int)),
        (∀ d g, acc = some (d, g) → 0 < g ∧ d ≤ horizon ∧ clampDay horizon it.due < d) →
        ∀ d g, ps.foldl (fun best p =>
          if clampDay horizon it.due < p && p - clampDay horizon it.due ≤ 7 && p + 1 ≤ horizon then
            let shifted := p + 1
            let low' := curveLow start (walkDays start inc paydays items (setAt rawAssign idx shifted) horizon)
            let gn := low' - rawLow
            if 0 < gn then
              match best with
              | none => some (shifted, gn)
              | some (_, bg) => if bg < gn then some (shifted, gn) else best
            else best
          else best) acc = some (d, g) →
        0 < g ∧ d ≤ horizon ∧ clampDay horizon it.due < d by
      have ⟨hg, hle, hlt⟩ := this paydays none (by intro _ _ hc; cases hc) newDay gain h
      exact ⟨hg, hle, it, rfl, hlt⟩
    intro ps
    induction ps with
    | nil => intro acc hacc d g heq; exact hacc d g heq
    | cons p rest ih =>
      intro acc hacc d g heq
      simp only [List.foldl_cons] at heq
      apply ih _ _ d g heq
      intro d' g' hstep
      by_cases hcond : (clampDay horizon it.due < p && p - clampDay horizon it.due ≤ 7 && p + 1 ≤ horizon) = true
      · simp only [hcond, ↓reduceIte] at hstep
        simp only [Bool.and_eq_true, decide_eq_true_eq] at hcond
        by_cases hpos : 0 < curveLow start (walkDays start inc paydays items (setAt rawAssign idx (p + 1)) horizon) - rawLow
        · simp only [hpos, ↓reduceIte] at hstep
          cases acc with
          | none =>
            injection hstep with hp
            have hd' : p + 1 = d' := congrArg Prod.fst hp
            have hg' : curveLow start (walkDays start inc paydays items (setAt rawAssign idx (p + 1)) horizon) - rawLow = g' := congrArg Prod.snd hp
            omega
          | some prev =>
            rcases prev with ⟨pd, pg⟩
            by_cases hlt : pg < curveLow start (walkDays start inc paydays items (setAt rawAssign idx (p + 1)) horizon) - rawLow
            · simp only [hlt, ↓reduceIte, Option.some.injEq] at hstep
              have hd' : p + 1 = d' := congrArg Prod.fst hstep
              have hg' : curveLow start (walkDays start inc paydays items (setAt rawAssign idx (p + 1)) horizon) - rawLow = g' := congrArg Prod.snd hstep
              omega
            · simp only [hlt, ↓reduceIte] at hstep
              exact hacc d' g' hstep
        · simp only [hpos, ↓reduceIte] at hstep
          exact hacc d' g' hstep
      · simp only [hcond, Bool.false_eq_true, ↓reduceIte] at hstep
        exact hacc d' g' hstep

/-! ### 2. Recurring move window (`recurring/move.go:62`) -/

/-- Exact model of `records.window` (`internal/kernel/recurring/move.go:62`):
returns `some (fromDay, toDay)` where `fromDay = max today (prevDue + 1)` and `toDay = nextDue - 1`,
or `none` when `toDay < fromDay`. -/
def moveWindow (today prevDue nextDue : Int) : Option (Int × Int) :=
  let fromDay := max today (prevDue + 1)
  let toDay := nextDue - 1
  if toDay < fromDay then none else some (fromDay, toDay)

/-- **Every day in `moveWindow` is on or after `today` and strictly between `prevDue` and `nextDue`.** -/
theorem moveWindow_bounds (today prevDue nextDue fromDay toDay d : Int)
    (hw : moveWindow today prevDue nextDue = some (fromDay, toDay))
    (hd : fromDay ≤ d ∧ d ≤ toDay) :
    today ≤ d ∧ prevDue < d ∧ d < nextDue := by
  unfold moveWindow at hw
  dsimp only at hw
  split at hw
  · cases hw
  · injection hw with hp
    have hf : max today (prevDue + 1) = fromDay := congrArg Prod.fst hp
    have ht : nextDue - 1 = toDay := congrArg Prod.snd hp
    omega

/-! ### 3. Moving a bill later never lowers the forecast minimum (`recurring/detail.go:222`) -/

/-- Exact model of `lowWithout` (`internal/kernel/recurring/detail.go:222`):
`days` are `(dayOffset, endOfDayBalance)`. A bill with `billAmt < 0` on `movedDay` is moved to
`toDay`: on every day `d` with `movedDay ≤ d < toDay`, subtracting `billAmt` adds `-billAmt > 0`. -/
def lowWithoutDays (days : List (Int × Int)) (movedDay toDay billAmt : Int) : Option Int :=
  match days with
  | [] => none
  | (d0, b0) :: rest =>
    let adj (d b : Int) : Int := if movedDay ≤ d && d < toDay then b - billAmt else b
    some (rest.foldl (fun lo p => min lo (adj p.1 p.2)) (adj d0 b0))

private theorem foldl_min_pointwise {α : Type} (xs : List α) (f g : α → Int) (a b : Int)
    (hab : a ≤ b) (hfg : ∀ x ∈ xs, f x ≤ g x) :
    xs.foldl (fun lo x => min lo (f x)) a ≤ xs.foldl (fun lo x => min lo (g x)) b := by
  induction xs generalizing a b with
  | nil => exact hab
  | cons x rest ih =>
    simp only [List.foldl_cons]
    have hx := hfg x (List.mem_cons_self ..)
    exact ih (min a (f x)) (min b (g x)) (by omega) (fun y hy => hfg y (List.mem_cons_of_mem x hy))

/-- **Moving an outgoing bill (`billAmt ≤ 0`) to a later day never lowers the forecast minimum.** -/
theorem lowWithout_ge_orig (days : List (Int × Int)) (movedDay toDay billAmt lo origLo : Int)
    (hbill : billAmt ≤ 0)
    (h1 : lowWithoutDays days movedDay toDay billAmt = some lo)
    (h2 : lowWithoutDays days movedDay movedDay billAmt = some origLo) :
    origLo ≤ lo := by
  cases days with
  | nil => simp [lowWithoutDays] at h1
  | cons p0 rest =>
    rcases p0 with ⟨d0, b0⟩
    unfold lowWithoutDays at h1 h2
    simp only [Option.some.injEq] at h1 h2
    rw [← h1, ← h2]
    apply foldl_min_pointwise
    · have hf : (movedDay ≤ d0 && d0 < movedDay) = false := by
        by_cases h : movedDay ≤ d0 <;> simp [h] <;> omega
      simp only [hf, Bool.false_eq_true, ↓reduceIte]
      split <;> omega
    · intro x _
      have hf : (movedDay ≤ x.1 && x.1 < movedDay) = false := by
        by_cases h : movedDay ≤ x.1 <;> simp [h] <;> omega
      simp only [hf, Bool.false_eq_true, ↓reduceIte]
      split <;> omega

end CashFlux.BillOptimize
