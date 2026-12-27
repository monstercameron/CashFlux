/-
SPDX-License-Identifier: MIT

Payday goal-funding waterfall: cascading income across priority-ordered goal quotas while
enforcing per-account free-balance ceilings (XC7) across shared funding accounts.
Go: waterfall.Compute in internal/waterfall/waterfall.go.
-/
namespace CashFlux.Waterfall

/-- One goal's position in the funding waterfall (`waterfall.GoalQuota`).
`acctId = 0` models an empty `AccountID` (no linked funding account). -/
structure GoalQuota where
  goalId : Nat
  quota : Int
  alreadyFunded : Int
  acctId : Nat
  deriving DecidableEq, Repr

/-- One funded line emitted by the waterfall (`waterfall.PlanLine`). -/
structure PlanLine where
  goalId : Nat
  acctId : Nat
  amount : Int
  deriving DecidableEq, Repr

/-- Internal state threaded through the priority cascade. -/
structure State where
  linesRev : List PlanLine
  remaining : Int
  funded : Int
  free : Nat → Int

/-- Public outcome of `Compute` (`waterfall.Plan`) plus final account free balances for proofs. -/
structure Plan where
  lines : List PlanLine
  remainder : Int
  funded : Int
  finalFree : Nat → Int

/-- Update a single account's free balance map. -/
def setFree (free : Nat → Int) (acct : Nat) (val : Int) : Nat → Int :=
  fun a => if a = acct then val else free a

/-- Total amount earmarked against a specific account across a list of plan lines. -/
def earmarkedIn (acct : Nat) (lines : List PlanLine) : Int :=
  ((lines.filter (fun l => l.acctId == acct)).map PlanLine.amount).sum

/-- Total amount across all plan lines. -/
def linesTotal (lines : List PlanLine) : Int :=
  (lines.map PlanLine.amount).sum

/-- Step one goal in priority order, mirroring the loop body of `waterfall.Compute`. -/
def step (st : State) (g : GoalQuota) : State :=
  if st.remaining ≤ 0 then st
  else if g.acctId = 0 ∨ g.quota ≤ 0 then st
  else
    let outstanding := g.quota - g.alreadyFunded
    if outstanding ≤ 0 then st
    else
      let af := st.free g.acctId
      if af ≤ 0 then st
      else
        let give := min outstanding (min st.remaining af)
        if give ≤ 0 then st
        else
          { linesRev := ⟨g.goalId, g.acctId, give⟩ :: st.linesRev
            remaining := st.remaining - give
            funded := st.funded + give
            free := setFree st.free g.acctId (af - give) }

/-- Run the waterfall loop over a priority-ordered list of goals. -/
def run (goals : List GoalQuota) (init : State) : State :=
  goals.foldl step init

/-- Compute the payday funding plan. Mirrors `waterfall.Compute` in `internal/waterfall/waterfall.go`. -/
def compute (income : Int) (goals : List GoalQuota) (free : Nat → Int) : Plan :=
  if income ≤ 0 then
    ⟨[], income, 0, free⟩
  else
    let fin := run goals ⟨[], income, 0, free⟩
    ⟨fin.linesRev.reverse, fin.remaining, fin.funded, fin.free⟩

private theorem linesTotal_reverse (l : List PlanLine) :
    linesTotal l.reverse = linesTotal l := by
  induction l with
  | nil => rfl
  | cons x xs ih =>
    unfold linesTotal at ih ⊢
    rw [List.reverse_cons, List.map_append, List.sum_append, List.map_cons, List.map_nil,
      List.sum_cons, List.sum_nil, List.map_cons, List.sum_cons]
    omega

private theorem earmarkedIn_reverse (acct : Nat) (l : List PlanLine) :
    earmarkedIn acct l.reverse = earmarkedIn acct l := by
  induction l with
  | nil => rfl
  | cons x xs ih =>
    unfold earmarkedIn at ih ⊢
    rw [List.reverse_cons, List.filter_append, List.map_append, List.sum_append,
      List.filter_cons, List.filter_cons, List.filter_nil]
    cases hx : (x.acctId == acct) <;> simp <;> omega

private theorem step_invariants (st : State) (g : GoalQuota)
    (hrem : 0 ≤ st.remaining)
    (hfun : st.funded = linesTotal st.linesRev)
    (hpos : ∀ l ∈ st.linesRev, 0 < l.amount ∧ l.acctId ≠ 0) :
    let st' := step st g
    0 ≤ st'.remaining ∧
    st'.funded + st'.remaining = st.funded + st.remaining ∧
    st'.funded = linesTotal st'.linesRev ∧
    st.funded ≤ st'.funded ∧
    (∀ a, earmarkedIn a st'.linesRev + st'.free a = earmarkedIn a st.linesRev + st.free a) ∧
    (∀ a, (0 ≤ st.free a → 0 ≤ st'.free a) ∧ (st.free a ≤ 0 → st'.free a = st.free a)) ∧
    (∀ a, earmarkedIn a st.linesRev ≤ earmarkedIn a st'.linesRev) ∧
    (∀ l ∈ st'.linesRev, 0 < l.amount ∧ l.acctId ≠ 0) := by
  unfold step
  by_cases hr : st.remaining ≤ 0
  · rw [ite_eq_left hr]
    exact ⟨hrem, rfl, hfun, Int.le_refl _, fun _ => rfl, fun _ => ⟨id, fun _ => rfl⟩,
      fun _ => Int.le_refl _, hpos⟩
  · rw [ite_eq_right hr]
    by_cases hskip : g.acctId = 0 ∨ g.quota ≤ 0
    · rw [ite_eq_left hskip]
      exact ⟨hrem, rfl, hfun, Int.le_refl _, fun _ => rfl, fun _ => ⟨id, fun _ => rfl⟩,
        fun _ => Int.le_refl _, hpos⟩
    · rw [ite_eq_right hskip]
      dsimp only
      by_cases hout : g.quota - g.alreadyFunded ≤ 0
      · rw [ite_eq_left hout]
        exact ⟨hrem, rfl, hfun, Int.le_refl _, fun _ => rfl, fun _ => ⟨id, fun _ => rfl⟩,
          fun _ => Int.le_refl _, hpos⟩
      · rw [ite_eq_right hout]
        by_cases haf : st.free g.acctId ≤ 0
        · rw [ite_eq_left haf]
          exact ⟨hrem, rfl, hfun, Int.le_refl _, fun _ => rfl, fun _ => ⟨id, fun _ => rfl⟩,
            fun _ => Int.le_refl _, hpos⟩
        · rw [ite_eq_right haf]
          have hgivePos : ¬(min (g.quota - g.alreadyFunded) (min st.remaining (st.free g.acctId)) ≤ 0) := by
            omega
          rw [ite_eq_right hgivePos]
          dsimp only
          refine ⟨by omega, by omega, ?_, by omega, ?_, ?_, ?_, ?_⟩
          · unfold linesTotal at hfun ⊢
            simp only [List.map_cons, List.sum_cons]
            omega
          · intro a
            unfold earmarkedIn setFree
            simp only [List.filter_cons]
            by_cases ha : a = g.acctId
            · subst ha
              simp only [beq_self_eq_true, ↓reduceIte, List.map_cons, List.sum_cons]
              omega
            · have hne : (g.acctId == a) = false := beq_false_of_ne (Ne.symm ha)
              rw [hne, ite_eq_right ha]
              rfl
          · intro a
            unfold setFree
            by_cases ha : a = g.acctId
            · subst ha; rw [ite_eq_left rfl]; constructor <;> omega
            · rw [ite_eq_right ha]; exact ⟨id, fun _ => rfl⟩
          · intro a
            unfold earmarkedIn
            simp only [List.filter_cons]
            by_cases ha : (g.acctId == a) = true
            · rw [ite_eq_left ha]; simp only [List.map_cons, List.sum_cons]; omega
            · rw [ite_eq_right ha]; exact Int.le_refl _
          · intro l hl
            rcases List.mem_cons.mp hl with rfl | hmem
            · dsimp only; exact ⟨by omega, by omega⟩
            · exact hpos l hmem

private theorem run_cons (g : GoalQuota) (rest : List GoalQuota) (init : State) :
    run (g :: rest) init = run rest (step init g) := rfl

private theorem run_invariants (goals : List GoalQuota) (init : State)
    (hrem : 0 ≤ init.remaining)
    (hfun : init.funded = linesTotal init.linesRev)
    (hpos : ∀ l ∈ init.linesRev, 0 < l.amount ∧ l.acctId ≠ 0) :
    let fin := run goals init
    0 ≤ fin.remaining ∧
    fin.funded + fin.remaining = init.funded + init.remaining ∧
    fin.funded = linesTotal fin.linesRev ∧
    init.funded ≤ fin.funded ∧
    (∀ a, earmarkedIn a fin.linesRev + fin.free a = earmarkedIn a init.linesRev + init.free a) ∧
    (∀ a, (0 ≤ init.free a → 0 ≤ fin.free a) ∧ (init.free a ≤ 0 → fin.free a = init.free a)) ∧
    (∀ a, earmarkedIn a init.linesRev ≤ earmarkedIn a fin.linesRev) ∧
    (∀ l ∈ fin.linesRev, 0 < l.amount ∧ l.acctId ≠ 0) := by
  induction goals generalizing init with
  | nil =>
    exact ⟨hrem, rfl, hfun, Int.le_refl _, fun _ => rfl, fun _ => ⟨id, fun _ => rfl⟩,
      fun _ => Int.le_refl _, hpos⟩
  | cons g rest ih =>
    dsimp only
    rw [run_cons]
    obtain ⟨hr1, hsum1, hfun1, hle1, hacc1, hfree1, hear1, hpos1⟩ :=
      step_invariants init g hrem hfun hpos
    obtain ⟨hr2, hsum2, hfun2, hle2, hacc2, hfree2, hear2, hpos2⟩ :=
      ih (step init g) hr1 hfun1 hpos1
    refine ⟨hr2, by omega, hfun2, by omega, ?_, ?_, ?_, hpos2⟩
    · intro a; have ha1 := hacc1 a; have ha2 := hacc2 a; omega
    · intro a
      have hf1 := hfree1 a
      have hf2 := hfree2 a
      refine ⟨fun h0 => hf2.1 (hf1.1 h0), fun h0 => ?_⟩
      rw [hf2.2 (by rw [hf1.2 h0]; exact h0), hf1.2 h0]
    · intro a; exact Int.le_trans (hear1 a) (hear2 a)

/-- **Income conservation.** For EVERY income (positive, zero, or negative), the money put to
goals plus the remainder equals the income to the cent:
`plan.funded = sum(plan.lines)`, `plan.funded + plan.remainder = income`, and `0 ≤ plan.funded`.
When `0 ≤ income`, also `0 ≤ plan.remainder` and `plan.funded ≤ income`. -/
theorem compute_conserves_income (income : Int) (goals : List GoalQuota) (free : Nat → Int) :
    let p := compute income goals free
    p.funded = linesTotal p.lines ∧
    p.funded + p.remainder = income ∧
    0 ≤ p.funded ∧
    (0 ≤ income → 0 ≤ p.remainder ∧ p.funded ≤ income) := by
  unfold compute
  by_cases hle : income ≤ 0
  · rw [ite_eq_left hle]
    dsimp only
    exact ⟨rfl, by omega, Int.le_refl 0, fun h => ⟨by omega, by omega⟩⟩
  · rw [ite_eq_right hle]
    dsimp only
    obtain ⟨hrem, hsum, hfun, hge, _, _, _, _⟩ :=
      run_invariants goals ⟨[], income, 0, free⟩ (by dsimp only; omega) rfl (fun _ h => by simp at h)
    dsimp only at hsum hge
    refine ⟨?_, by omega, hge, fun _ => ⟨hrem, by omega⟩⟩
    rw [linesTotal_reverse, hfun]

/-- **Per-account free-balance ceiling (XC7).** For EVERY account `a`:
1. `earmarkedIn a plan.lines + plan.finalFree a = free a` (exact account conservation);
2. `0 ≤ earmarkedIn a plan.lines`;
3. `earmarkedIn a plan.lines ≤ max 0 (free a)` — what is earmarked in an account NEVER exceeds
   what is free in it, even when many goals share the account;
4. If `free a ≤ 0`, nothing is earmarked in `a`. -/
theorem compute_respects_account_free (income : Int) (goals : List GoalQuota)
    (free : Nat → Int) (a : Nat) :
    let p := compute income goals free
    earmarkedIn a p.lines + p.finalFree a = free a ∧
    0 ≤ earmarkedIn a p.lines ∧
    earmarkedIn a p.lines ≤ max 0 (free a) ∧
    (free a ≤ 0 → earmarkedIn a p.lines = 0) := by
  unfold compute
  by_cases hle : income ≤ 0
  · rw [ite_eq_left hle]
    dsimp only
    simp only [earmarkedIn, List.filter_nil, List.map_nil, List.sum_nil]
    exact ⟨by omega, Int.le_refl 0, by omega, fun _ => trivial⟩
  · rw [ite_eq_right hle]
    dsimp only
    obtain ⟨_, _, _, _, hacc, hfree, hear, _⟩ :=
      run_invariants goals ⟨[], income, 0, free⟩ (by dsimp only; omega) rfl (fun _ h => by simp at h)
    have ha := hacc a
    have hf := hfree a
    have he := hear a
    dsimp only at ha hf he
    have hnil : earmarkedIn a [] = 0 := rfl
    rw [hnil] at ha he
    rw [earmarkedIn_reverse]
    refine ⟨by omega, he, ?_, fun h0 => ?_⟩
    · by_cases hpos : 0 ≤ free a
      · have := hf.1 hpos; omega
      · have := hf.2 (by omega); omega
    · have := hf.2 h0; omega

/-- **Line positivity and account presence.** Every emitted line gives a strictly positive amount
to a non-empty funding account (`acctId ≠ 0`). -/
theorem compute_lines_positive (income : Int) (goals : List GoalQuota) (free : Nat → Int) :
    ∀ l ∈ (compute income goals free).lines, 0 < l.amount ∧ l.acctId ≠ 0 := by
  unfold compute
  by_cases hle : income ≤ 0
  · rw [ite_eq_left hle]; intro _ h; simp at h
  · rw [ite_eq_right hle]
    dsimp only
    obtain ⟨_, _, _, _, _, _, _, hpos⟩ :=
      run_invariants goals ⟨[], income, 0, free⟩ (by dsimp only; omega) rfl (fun _ h => by simp at h)
    intro l hl
    exact hpos l (List.mem_reverse.mp hl)

/-- **Non-positive income produces an empty plan** and leaves `remainder = income`. -/
theorem compute_nonpos_income (income : Int) (goals : List GoalQuota) (free : Nat → Int)
    (h : income ≤ 0) :
    let p := compute income goals free
    p.lines = [] ∧ p.funded = 0 ∧ p.remainder = income := by
  unfold compute
  rw [ite_eq_left h]
  exact ⟨rfl, rfl, rfl⟩

/-- Helper: running with extra income starting from identical free balances never funds less. -/
private theorem run_mono_remaining (goals : List GoalQuota) (st1 st2 : State)
    (hfree : st1.free = st2.free)
    (hrem1 : 0 ≤ st1.remaining)
    (hremLe : st1.remaining ≤ st2.remaining)
    (hfun1 : st1.funded = linesTotal st1.linesRev)
    (hpos1 : ∀ l ∈ st1.linesRev, 0 < l.amount ∧ l.acctId ≠ 0)
    (hfun2 : st2.funded = linesTotal st2.linesRev)
    (hpos2 : ∀ l ∈ st2.linesRev, 0 < l.amount ∧ l.acctId ≠ 0)
    (hfLe : st1.funded ≤ st2.funded) :
    (run goals st1).funded ≤ (run goals st2).funded := by
  induction goals generalizing st1 st2 with
  | nil => exact hfLe
  | cons g rest ih =>
    obtain ⟨hr1, _, hfn1, _, _, _, _, hp1⟩ := step_invariants st1 g hrem1 hfun1 hpos1
    obtain ⟨hr2, _, hfn2, _, _, _, _, hp2⟩ := step_invariants st2 g (by omega) hfun2 hpos2
    by_cases h1 : st1.remaining ≤ 0
    · -- st1 is already out of income; st1.funded stays fixed while st2 can only grow.
      have hst1 : step st1 g = st1 := by unfold step; rw [ite_eq_left h1]
      have hfix1 : (run (g :: rest) st1).funded = st1.funded := by
        obtain ⟨hremFin, hsumFin, _, hgeFin, _, _, _, _⟩ :=
          run_invariants (g :: rest) st1 hrem1 hfun1 hpos1
        omega
      obtain ⟨_, _, _, hge2, _, _, _, _⟩ :=
        run_invariants (g :: rest) st2 (by omega) hfun2 hpos2
      rw [hfix1]; omega
    · have h2 : ¬(st2.remaining ≤ 0) := by omega
      by_cases hskip : g.acctId = 0 ∨ g.quota ≤ 0
      · have hs1 : step st1 g = st1 := by unfold step; rw [ite_eq_right h1, ite_eq_left hskip]
        have hs2 : step st2 g = st2 := by unfold step; rw [ite_eq_right h2, ite_eq_left hskip]
        change (run rest (step st1 g)).funded ≤ (run rest (step st2 g)).funded
        rw [hs1, hs2]
        exact ih st1 st2 hfree hrem1 hremLe hfun1 hpos1 hfun2 hpos2 hfLe
      · by_cases hout : g.quota - g.alreadyFunded ≤ 0
        · have hs1 : step st1 g = st1 := by
            unfold step; rw [ite_eq_right h1, ite_eq_right hskip]; dsimp only; rw [ite_eq_left hout]
          have hs2 : step st2 g = st2 := by
            unfold step; rw [ite_eq_right h2, ite_eq_right hskip]; dsimp only; rw [ite_eq_left hout]
          change (run rest (step st1 g)).funded ≤ (run rest (step st2 g)).funded
          rw [hs1, hs2]
          exact ih st1 st2 hfree hrem1 hremLe hfun1 hpos1 hfun2 hpos2 hfLe
        · by_cases haf : st1.free g.acctId ≤ 0
          · have haf2 : st2.free g.acctId ≤ 0 := by rw [← hfree]; exact haf
            have hs1 : step st1 g = st1 := by
              unfold step; rw [ite_eq_right h1, ite_eq_right hskip]
              rw [ite_eq_right hout, ite_eq_left haf]
            have hs2 : step st2 g = st2 := by
              unfold step; rw [ite_eq_right h2, ite_eq_right hskip]
              rw [ite_eq_right hout, ite_eq_left haf2]
            change (run rest (step st1 g)).funded ≤ (run rest (step st2 g)).funded
            rw [hs1, hs2]
            exact ih st1 st2 hfree hrem1 hremLe hfun1 hpos1 hfun2 hpos2 hfLe
          · have haf2 : ¬(st2.free g.acctId ≤ 0) := by rw [← hfree]; exact haf
            by_cases hbind : st1.remaining < min (g.quota - g.alreadyFunded) (st1.free g.acctId)
            · -- st1 exhausts ALL its remaining income on g; st2 gives at least as much on g!
              have hgive1 : min (g.quota - g.alreadyFunded) (min st1.remaining (st1.free g.acctId)) =
                  st1.remaining := by omega
              have hgive2Ge : st1.remaining ≤
                  min (g.quota - g.alreadyFunded) (min st2.remaining (st2.free g.acctId)) := by
                rw [← hfree]; omega
              have hst1f : (step st1 g).funded = st1.funded + st1.remaining ∧
                  (step st1 g).remaining = 0 := by
                unfold step; rw [ite_eq_right h1, ite_eq_right hskip]
                rw [ite_eq_right hout, ite_eq_right haf]
                dsimp only
                rw [hgive1, ite_eq_right (by omega)]; dsimp only; exact ⟨rfl, by omega⟩
              have hst2f : st2.funded + st1.remaining ≤ (step st2 g).funded := by
                unfold step; rw [ite_eq_right h2, ite_eq_right hskip]
                rw [ite_eq_right hout, ite_eq_right haf2]
                dsimp only
                rw [ite_eq_right (by omega)]; dsimp only; omega
              obtain ⟨hremFin1, hsumFin1, _, hgeFin1, _, _, _, _⟩ :=
                run_invariants rest (step st1 g) hr1 hfn1 hp1
              obtain ⟨_, _, _, hgeFin2, _, _, _, _⟩ :=
                run_invariants rest (step st2 g) hr2 hfn2 hp2
              change (run rest (step st1 g)).funded ≤ (run rest (step st2 g)).funded
              omega
            · -- Neither run is bound by remaining on g; both give the exact same amount!
              have heqGive :
                  min (g.quota - g.alreadyFunded) (min st1.remaining (st1.free g.acctId)) =
                  min (g.quota - g.alreadyFunded) (min st2.remaining (st2.free g.acctId)) := by
                rw [← hfree]; omega
              have hstepFree : (step st1 g).free = (step st2 g).free := by
                unfold step
                rw [ite_eq_right h1, ite_eq_right h2, ite_eq_right hskip, ite_eq_right hskip]
                rw [ite_eq_right hout, ite_eq_right hout]
                rw [ite_eq_right haf, ite_eq_right haf2]
                dsimp only
                rw [ite_eq_right (by omega), ite_eq_right (by rw [← heqGive]; omega)]
                dsimp only
                rw [heqGive, hfree]
              have hstepRem : (step st1 g).remaining ≤ (step st2 g).remaining := by
                unfold step
                rw [ite_eq_right h1, ite_eq_right h2, ite_eq_right hskip, ite_eq_right hskip]
                rw [ite_eq_right hout, ite_eq_right hout]
                rw [ite_eq_right haf, ite_eq_right haf2]
                dsimp only
                rw [ite_eq_right (by omega), ite_eq_right (by rw [← heqGive]; omega)]
                dsimp only
                omega
              have hstepFun : (step st1 g).funded ≤ (step st2 g).funded := by
                unfold step
                rw [ite_eq_right h1, ite_eq_right h2, ite_eq_right hskip, ite_eq_right hskip]
                rw [ite_eq_right hout, ite_eq_right hout]
                rw [ite_eq_right haf, ite_eq_right haf2]
                dsimp only
                rw [ite_eq_right (by omega), ite_eq_right (by rw [← heqGive]; omega)]
                dsimp only
                omega
              change (run rest (step st1 g)).funded ≤ (run rest (step st2 g)).funded
              exact ih (step st1 g) (step st2 g) hstepFree hr1 hstepRem hfn1 hp1 hfn2 hp2 hstepFun

/-- **Monotonicity in income.** More paycheck income never reduces total money funded to goals. -/
theorem compute_mono_income {i1 i2 : Int} (goals : List GoalQuota) (free : Nat → Int)
    (h : i1 ≤ i2) :
    (compute i1 goals free).funded ≤ (compute i2 goals free).funded := by
  by_cases h1 : i1 ≤ 0
  · have h0 := (compute_nonpos_income i1 goals free h1).2.1
    have hge := (compute_conserves_income i2 goals free).2.2.1
    omega
  · have h2 : ¬(i2 ≤ 0) := by omega
    unfold compute
    rw [ite_eq_right h1, ite_eq_right h2]
    dsimp only
    exact run_mono_remaining goals ⟨[], i1, 0, free⟩ ⟨[], i2, 0, free⟩
      rfl (by dsimp only; omega) h rfl (fun _ m => by simp at m) rfl (fun _ m => by simp at m) (Int.le_refl 0)

end CashFlux.Waterfall
