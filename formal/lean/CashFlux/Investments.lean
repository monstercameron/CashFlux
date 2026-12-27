/-
SPDX-License-Identifier: MIT

Shares: what they are worth, and what a sale takes out of the purchases behind them.
Go: internal/holdings, internal/quantity.
-/
import CashFlux.Rounding
import CashFlux.Allocation

namespace CashFlux.Investments

/-- What shares are worth. Numbers of shares and prices are counted in hundred-millionths, and the
currency has `decimals` places. -/
def value (shares price decimals : Nat) : Nat := roundNat (shares * price * 10 ^ decimals) (10 ^ 16)

/-- **Accuracy.** What shares are worth is at most half a minor unit from the exact product. -/
theorem value_accurate (shares price decimals : Nat) :
    2 * 10 ^ 16 * value shares price decimals ≤ 2 * (shares * price * 10 ^ decimals) + 10 ^ 16 ∧
      2 * (shares * price * 10 ^ decimals) < 2 * 10 ^ 16 * value shares price decimals + 10 ^ 16 :=
  roundNat_bounds _ _ (by decide)

theorem roundNat_mono {a b : Nat} (d : Nat) (h : a ≤ b) : roundNat a d ≤ roundNat b d :=
  Nat.div_le_div_right (by omega)

theorem roundNat_whole (q d : Nat) (hd : 0 < d) : roundNat (q * d) d = q := by
  have h := round_exact q d hd
  unfold round at h
  have e : ((q : Int) * (d : Int)).natAbs = q * d := by
    rw [Int.natAbs_mul]; rfl
  rw [e] at h
  split at h
  · rename_i neg
    have : (0 : Int) ≤ (q : Int) * d := Int.mul_nonneg (by omega) (by omega)
    omega
  · omega

/-- Shares bought at one time. `term` is 0 when nobody knows the day, 1 for more than a year before
the sale and 2 for less. -/
structure Lot where
  term : Nat
  shares : Nat
  cost : Nat
deriving Repr, DecidableEq

/-- The cost that `n` of the shares take along. -/
def costOf (l : Lot) (n : Nat) : Nat := roundNat (l.cost * n) l.shares

def used (l : Lot) (n : Nat) : Lot := { l with shares := n, cost := costOf l n }
def left (l : Lot) (n : Nat) : Lot := { l with shares := l.shares - n, cost := l.cost - costOf l n }

theorem costOf_le (l : Lot) (n : Nat) (h : n ≤ l.shares) : costOf l n ≤ l.cost := by
  unfold costOf
  by_cases hs : l.shares = 0
  · simp [hs, roundNat]
  · calc roundNat (l.cost * n) l.shares
        ≤ roundNat (l.cost * l.shares) l.shares := roundNat_mono _ (Nat.mul_le_mul_left _ h)
      _ = l.cost := roundNat_whole _ _ (by omega)

/-- **Selling all takes the whole cost**, so nothing stays behind without shares. -/
theorem costOf_all (l : Lot) (h : 0 < l.shares) : costOf l l.shares = l.cost :=
  roundNat_whole _ _ h

/-- The lots in the order they are used, each with what is taken of it. -/
def takes : Nat → List Lot → List (Lot × Nat)
  | _, [] => []
  | n, l :: rest => (l, min n l.shares) :: takes (n - min n l.shares) rest

def sold (n : Nat) (lots : List Lot) : List Lot := (takes n lots).map fun t => used t.1 t.2
def kept (n : Nat) (lots : List Lot) : List Lot := (takes n lots).map fun t => left t.1 t.2

def shares (l : List Lot) : Nat := (l.map Lot.shares).sum
def cost (l : List Lot) : Nat := (l.map Lot.cost).sum

/-- **The sale is about as many shares as were sold.** -/
theorem sold_shares (n : Nat) (lots : List Lot) (h : n ≤ shares lots) : shares (sold n lots) = n := by
  induction lots generalizing n with
  | nil => simp [shares, sold, takes] at *; omega
  | cons l rest ih =>
    simp only [shares, List.map_cons, List.sum_cons] at h
    have := ih (n - min n l.shares) (by simp only [shares]; omega)
    simp only [shares, sold, takes, List.map_cons, List.sum_cons, used] at *
    omega

/-- **No share is lost.** -/
theorem shares_kept (n : Nat) (lots : List Lot) :
    shares (sold n lots) + shares (kept n lots) = shares lots := by
  induction lots generalizing n with
  | nil => rfl
  | cons l rest ih =>
    have := ih (n - min n l.shares)
    simp only [shares, sold, kept, takes, List.map_cons, List.sum_cons, used, left] at *
    omega

/-- **No cent of the cost is lost**, however often the shares are sold from. -/
theorem cost_kept (n : Nat) (lots : List Lot) :
    cost (sold n lots) + cost (kept n lots) = cost lots := by
  induction lots generalizing n with
  | nil => rfl
  | cons l rest ih =>
    have := ih (n - min n l.shares)
    have := costOf_le l (min n l.shares) (by omega)
    simp only [cost, sold, kept, takes, List.map_cons, List.sum_cons, used, left] at *
    omega

def together (a b : Lot) : Lot := { a with shares := a.shares + b.shares, cost := a.cost + b.cost }

/-- **Taking a sale back** leaves every purchase as it was. -/
theorem taken_back (n : Nat) (lots : List Lot) :
    List.zipWith together (kept n lots) (sold n lots) = lots := by
  induction lots generalizing n with
  | nil => rfl
  | cons l rest ih =>
    have := ih (n - min n l.shares)
    have := costOf_le l (min n l.shares) (by omega)
    simp only [sold, kept, takes, List.map_cons, List.zipWith_cons_cons, List.cons.injEq] at *
    refine ⟨?_, by assumption⟩
    cases l
    simp only [together, used, left, Lot.mk.injEq, true_and] at *
    omega

/-- What was received for each part, and what it brought. -/
def proceeds (received : Nat) (parts : List Lot) : List Nat :=
  Allocation.allocate received (parts.map Lot.shares)

def gains : List Nat → List Lot → List (Nat × Int)
  | p :: ps, l :: ls => (l.term, (p : Int) - l.cost) :: gains ps ls
  | _, _ => []

def gain (g : List (Nat × Int)) : Int := (g.map Prod.snd).sum
def gainOf (term : Nat) (g : List (Nat × Int)) : Int :=
  (g.map fun x => if x.1 = term then x.2 else 0).sum

theorem gain_total (ps : List Nat) (ls : List Lot) (h : ps.length = ls.length) :
    gain (gains ps ls) = (ps.sum : Int) - cost ls := by
  induction ps generalizing ls with
  | nil => cases ls with
    | nil => rfl
    | cons l ls => simp at h
  | cons p ps ih => cases ls with
    | nil => simp at h
    | cons l ls =>
      have := ih ls (by simpa using h)
      simp only [gain, gains, cost, List.map_cons, List.sum_cons] at *
      omega

theorem awards_length (n : Nat) : ∀ l, (Allocation.awards n l).length = l.length := by
  have one : ∀ l, (Allocation.award l).length = l.length := by
    intro l
    induction l with
    | nil => rfl
    | cons p rest ih => unfold Allocation.award; split <;> simp [ih]
  induction n with
  | zero => intro l; rfl
  | succ n ih => intro l; simp only [Allocation.awards]; rw [ih, one]

/-- **The gain is what was received minus what the shares cost**, to the last cent. -/
theorem sale_gain (received n : Nat) (lots : List Lot) (h : n ≤ shares lots) (pos : 0 < n) :
    gain (gains (proceeds received (sold n lots)) (sold n lots))
      = (received : Int) - cost (sold n lots) := by
  have total : (proceeds received (sold n lots)).sum = received := by
    apply Allocation.allocate_total
    have := sold_shares n lots h
    simp only [shares] at this
    omega
  rw [gain_total, total]
  simp [proceeds, Allocation.allocate, awards_length, Allocation.floors]

/-- **The three terms add up to the gain.** -/
theorem terms_total (g : List (Nat × Int)) (h : ∀ x ∈ g, x.1 < 3) :
    gainOf 0 g + gainOf 1 g + gainOf 2 g = gain g := by
  induction g with
  | nil => rfl
  | cons x rest ih =>
    have := ih fun y hy => h y (List.mem_cons_of_mem _ hy)
    have hx := h x List.mem_cons_self
    simp only [gain, gainOf, List.map_cons, List.sum_cons] at *
    have : x.1 = 0 ∨ x.1 = 1 ∨ x.1 = 2 := by omega
    rcases this with e | e | e <;> simp only [e] <;> simp <;> omega

/-! ### Money in an index

A sum of fractions `payment / value of the index that day`, multiplied by its value now and rounded
once. -/

/-- A sum of fractions over the product of the divisors. -/
def fraction : List (Int × Nat) → Int × Nat
  | [] => (0, 1)
  | (a, d) :: rest => let r := fraction rest; (a * r.2 + r.1 * d, d * r.2)

def scaled (parts : List (Int × Nat)) (factor : Nat) : Int :=
  round ((fraction parts).1 * factor) (fraction parts).2

theorem fraction_pos (l : List (Int × Nat)) (h : ∀ p ∈ l, 0 < p.2) : 0 < (fraction l).2 := by
  induction l with
  | nil => simp [fraction]
  | cons p rest ih =>
    exact Nat.mul_pos (h p List.mem_cons_self) (ih fun q hq => h q (List.mem_cons_of_mem _ hq))

theorem fraction_same (l : List (Int × Nat)) (d : Nat) (h : ∀ p ∈ l, p.2 = d) :
    (fraction l).1 * d = (l.map Prod.fst).sum * (fraction l).2 := by
  induction l with
  | nil => simp [fraction]
  | cons p rest ih =>
    have e := ih fun q hq => h q (List.mem_cons_of_mem _ hq)
    have hp := h p List.mem_cons_self
    simp only [fraction, List.map_cons, List.sum_cons, hp, Int.natCast_mul]
    generalize (fraction rest).1 = x at *
    generalize (fraction rest).2 = y at *
    generalize (List.map Prod.fst rest).sum = z at *
    rw [Int.add_mul, Int.add_mul, e]
    simp only [Int.mul_comm, Int.mul_left_comm]

/-- **Paying in is not a gain.** In an index that stands still, the money is worth exactly what was
paid in, whenever that was. -/
theorem index_still (paid : List (Int × Nat)) (d : Nat) (hd : 0 < d) (h : ∀ p ∈ paid, p.2 = d) :
    scaled paid d = (paid.map Prod.fst).sum := by
  unfold scaled
  rw [fraction_same paid d h]
  exact round_exact _ _ (fraction_pos paid fun p hp => by rw [h p hp]; exact hd)

/-- **Accuracy.** Rounding happens once, so the result is at most half a unit from the exact one. -/
theorem scaled_accurate (parts : List (Int × Nat)) (factor : Nat) (h : ∀ p ∈ parts, 0 < p.2) :
    2 * (scaled parts factor * (fraction parts).2 - (fraction parts).1 * factor) ≤ (fraction parts).2 ∧
      -((fraction parts).2 : Int) ≤
        2 * (scaled parts factor * (fraction parts).2 - (fraction parts).1 * factor) :=
  round_accurate _ _ (fraction_pos parts h)

/-! ### The mix -/

def percents (values : List Nat) : List Nat := Allocation.allocate 100 values

/-- What has to be moved out of each part to reach its target, negative for in. -/
def moves (values targets : List Nat) : List Int :=
  List.zipWith (fun (have_ want : Nat) => (have_ : Int) - want) values (Allocation.allocate values.sum targets)

/-- **The percentages add up to 100.** -/
theorem percents_total (values : List Nat) (h : 0 < values.sum) : (percents values).sum = 100 :=
  Allocation.allocate_total 100 values h

theorem zipWith_sub_sum (a b : List Nat) (h : a.length = b.length) :
    (List.zipWith (fun (x y : Nat) => (x : Int) - y) a b).sum = (a.sum : Int) - b.sum := by
  induction a generalizing b with
  | nil => cases b with
    | nil => rfl
    | cons y b => simp at h
  | cons x a ih => cases b with
    | nil => simp at h
    | cons y b =>
      have := ih b (by simpa using h)
      simp only [List.zipWith_cons_cons, List.sum_cons] at *
      omega

/-- **What is moved out of some parts is what is moved into the others.** -/
theorem moves_total (values targets : List Nat) (h : 0 < targets.sum)
    (same : targets.length = values.length) : (moves values targets).sum = 0 := by
  unfold moves
  rw [zipWith_sub_sum, Allocation.allocate_total _ _ h]
  · omega
  · simp [Allocation.allocate, awards_length, Allocation.floors, same]

/-- How many percentage points each part is above its target, negative below, worked out from the
exact values and rounded once. -/
def offs (values targets : List Nat) : List Int :=
  let whole := values.sum
  let targetSum := targets.sum
  List.zipWith (fun (v t : Nat) =>
    round (100 * ((v : Int) * targetSum - (t : Int) * whole)) (whole * targetSum)) values targets

theorem getElem?_zipWith_some {α β γ : Type} (f : α → β → γ) (as : List α) (bs : List β)
    (i : Nat) (a : α) (b : β) (ha : as[i]? = some a) (hb : bs[i]? = some b) :
    (List.zipWith f as bs)[i]? = some (f a b) := by
  induction as generalizing bs i with
  | nil => simp at ha
  | cons x xs ih =>
    cases bs with
    | nil => simp at hb
    | cons y ys =>
      cases i with
      | zero => simp at ha hb; subst ha hb; rfl
      | succ i => exact ih ys i (by simpa using ha) (by simpa using hb)

/-- **Accuracy of distance from target.** Rounding happens once from exact values, so `off` is
never more than half a percentage point from the exact distance. -/
theorem off_accurate (values targets : List Nat) (hw : 0 < values.sum) (ht : 0 < targets.sum)
    (i v t : Nat) (hv : values[i]? = some v) (ht_i : targets[i]? = some t) :
    ∃ o, (offs values targets)[i]? = some o ∧
      let d : Int := (values.sum * targets.sum : Nat)
      let exact : Int := 100 * ((v : Int) * targets.sum - (t : Int) * values.sum)
      2 * (o * d - exact) ≤ d ∧ -d ≤ 2 * (o * d - exact) := by
  refine ⟨_, getElem?_zipWith_some _ values targets i v t hv ht_i, ?_⟩
  exact round_accurate _ _ (Nat.mul_pos hw ht)

/-- **Distance and amount agree in direction.** A part is never called more than its target when
money must move into it, nor less when money must move out. -/
theorem off_move_same_direction (values targets : List Nat) (hw : 0 < values.sum)
    (ht : 0 < targets.sum) (i v t : Nat) (hv : values[i]? = some v) (ht_i : targets[i]? = some t) :
    ∃ o m, (offs values targets)[i]? = some o ∧ (moves values targets)[i]? = some m ∧ 0 ≤ o * m := by
  obtain ⟨want, hwant, hfair, _⟩ := Allocation.allocate_fair values.sum targets i t ht_i
  refine ⟨_, _, getElem?_zipWith_some _ values targets i v t hv ht_i,
    getElem?_zipWith_some _ values _ i v want hv hwant, ?_⟩
  let W := values.sum
  let T := targets.sum
  change want = W * t / T ∨ want = W * t / T + 1 at hfair
  let num : Int := 100 * ((v : Int) * T - (t : Int) * W)
  have hd : 0 < W * T := Nat.mul_pos hw ht
  have hzero : round 0 (W * T) = 0 := by simpa using round_exact 0 (W * T) hd
  change 0 ≤ round num (W * T) * ((v : Int) - want)
  rcases Int.lt_trichotomy num 0 with hlt | heq | hgt
  · have ho : round num (W * T) ≤ 0 := by
      calc round num (W * T) ≤ round 0 (W * T) := round_mono (W * T) (by omega)
        _ = 0 := hzero
    have hvt : v * T ≤ W * t := by
      have : ((v * T : Nat) : Int) < ((t * W : Nat) : Int) := by
        rw [Int.natCast_mul, Int.natCast_mul]; omega
      have hnat : v * T < t * W := Int.ofNat_lt.mp this
      rw [Nat.mul_comm t W] at hnat
      omega
    have hvle : v ≤ W * t / T := by
      have hdiv := Nat.div_le_div_right (c := T) hvt
      rwa [Nat.mul_div_cancel v ht] at hdiv
    have hm : (v : Int) - want ≤ 0 := by
      rcases hfair with h | h <;> omega
    exact Int.mul_nonneg_of_nonpos_of_nonpos ho hm
  · rw [heq, hzero, Int.zero_mul]
    exact Int.le_refl 0
  · have ho : 0 ≤ round num (W * T) := by
      calc (0 : Int) = round 0 (W * T) := hzero.symm
        _ ≤ round num (W * T) := round_mono (W * T) (by omega)
    have htv : W * t < v * T := by
      have : ((t * W : Nat) : Int) < ((v * T : Nat) : Int) := by
        rw [Int.natCast_mul, Int.natCast_mul]; omega
      have hnat : t * W < v * T := Int.ofNat_lt.mp this
      rwa [Nat.mul_comm] at hnat
    have hltv : W * t / T < v := by
      have hle : W * t / T * T ≤ W * t := Nat.div_mul_le_self (W * t) T
      exact Nat.lt_of_mul_lt_mul_right (by omega : W * t / T * T < v * T)
    have hm : 0 ≤ (v : Int) - want := by
      rcases hfair with h | h <;> omega
    exact Int.mul_nonneg ho hm

/-! ### Category.InvestmentReturn accounting and classification
Go: internal/holdings (ClassifyEntry, SummarizeReturns) and internal/kernel/investments (history.go). -/

/-- How an entry in an investment account is classified for return accounting. -/
inductive EntryKind where
  | deposit
  | withdrawal
  | returnGain
  | returnLoss
  | fee
deriving Repr, DecidableEq

/-- A transaction in an investment account with the attributes that determine its bucket. -/
structure AccountEntry where
  amount : Int
  stated : Bool
  internalTransfer : Bool
  externalTransfer : Bool
  hasHolding : Bool
  investmentReturn : Bool
  uncategorized : Bool
  isCharge : Bool
deriving Repr, DecidableEq

/-- Classifies a transaction in an investment account.
Entries in a `Category.InvestmentReturn` category (as well as stated balance adjustments, internal
transfers, and holding income) always classify as `returnGain` or `returnLoss`, never as a
`deposit`, `withdrawal`, or `fee`. -/
def classifyEntry (e : AccountEntry) : EntryKind :=
  if e.stated = true ∨ e.internalTransfer = true then
    if e.amount < 0 then .returnLoss else .returnGain
  else if e.externalTransfer = true then
    if e.amount < 0 then .withdrawal else .deposit
  else if e.hasHolding = true then
    if e.amount < 0 then .returnLoss else .returnGain
  else if e.investmentReturn = true then
    if e.amount < 0 then .returnLoss else .returnGain
  else if e.amount < 0 then
    if e.uncategorized = true ∨ e.isCharge = true then .fee else .withdrawal
  else
    .deposit

def entryPaidIn (e : AccountEntry) : Int :=
  match classifyEntry e with
  | .deposit => e.amount
  | _ => 0

def entryTakenOut (e : AccountEntry) : Int :=
  match classifyEntry e with
  | .withdrawal => -e.amount
  | _ => 0

def entryGain (e : AccountEntry) : Int :=
  match classifyEntry e with
  | .returnGain => e.amount
  | _ => 0

def entryLoss (e : AccountEntry) : Int :=
  match classifyEntry e with
  | .returnLoss => -e.amount
  | _ => 0

def entryFee (e : AccountEntry) : Int :=
  match classifyEntry e with
  | .fee => -e.amount
  | _ => 0

def totalPaidIn (entries : List AccountEntry) : Int := (entries.map entryPaidIn).sum
def totalTakenOut (entries : List AccountEntry) : Int := (entries.map entryTakenOut).sum
def totalGains (entries : List AccountEntry) : Int := (entries.map entryGain).sum
def totalLosses (entries : List AccountEntry) : Int := (entries.map entryLoss).sum
def totalFees (entries : List AccountEntry) : Int := (entries.map entryFee).sum

/-- Ending balance after applying all entries to `starting`. -/
def endingBalance (starting : Int) (entries : List AccountEntry) : Int :=
  starting + (entries.map AccountEntry.amount).sum

theorem entry_accounting (e : AccountEntry) :
    entryPaidIn e - entryTakenOut e + entryGain e - entryLoss e - entryFee e = e.amount := by
  unfold entryPaidIn entryTakenOut entryGain entryLoss entryFee
  cases classifyEntry e <;> dsimp <;> omega

theorem entry_parts_nonneg (e : AccountEntry) :
    0 ≤ entryPaidIn e ∧ 0 ≤ entryTakenOut e ∧ 0 ≤ entryGain e ∧
    0 ≤ entryLoss e ∧ 0 ≤ entryFee e := by
  unfold entryPaidIn entryTakenOut entryGain entryLoss entryFee
  have hkind :
      (e.amount < 0 ∧ (classifyEntry e = .returnLoss ∨ classifyEntry e = .withdrawal ∨ classifyEntry e = .fee)) ∨
      (0 ≤ e.amount ∧ (classifyEntry e = .returnGain ∨ classifyEntry e = .deposit)) := by
    unfold classifyEntry
    by_cases hneg : e.amount < 0
    · left; refine ⟨hneg, ?_⟩
      repeat' split
      all_goals first | exact Or.inl rfl | exact Or.inr (Or.inl rfl) | exact Or.inr (Or.inr rfl) | omega
    · right; refine ⟨by omega, ?_⟩
      repeat' split
      all_goals first | exact Or.inl rfl | exact Or.inr rfl | omega
  rcases hkind with ⟨hneg, h | h | h⟩ | ⟨hpos, h | h⟩ <;> rw [h] <;> dsimp <;> omega

/-- Every accounting bucket (paid in, taken out, gains, losses, fees) is non-negative. -/
theorem totals_nonneg (entries : List AccountEntry) :
    0 ≤ totalPaidIn entries ∧ 0 ≤ totalTakenOut entries ∧ 0 ≤ totalGains entries ∧
    0 ≤ totalLosses entries ∧ 0 ≤ totalFees entries := by
  induction entries with
  | nil => simp [totalPaidIn, totalTakenOut, totalGains, totalLosses, totalFees]
  | cons e rest ih =>
    have he := entry_parts_nonneg e
    simp only [totalPaidIn, totalTakenOut, totalGains, totalLosses, totalFees,
      List.map_cons, List.sum_cons] at *
    omega

/-- **Investment return accounting identity.**
`ending = starting + paidIn - takenOut + gains - losses - fees`, exact to the cent. -/
theorem investment_accounting_identity (starting : Int) (entries : List AccountEntry) :
    endingBalance starting entries =
      starting + totalPaidIn entries - totalTakenOut entries +
        totalGains entries - totalLosses entries - totalFees entries := by
  induction entries with
  | nil =>
    simp [endingBalance, totalPaidIn, totalTakenOut, totalGains, totalLosses, totalFees]
  | cons e rest ih =>
    have he := entry_accounting e
    simp only [endingBalance, totalPaidIn, totalTakenOut, totalGains, totalLosses, totalFees,
      List.map_cons, List.sum_cons] at *
    omega

/-- **Earned return.** The net change beyond cash paid in and taken out equals
`gains - losses - fees`. -/
theorem earned_eq_net_return_less_fees (starting : Int) (entries : List AccountEntry) :
    endingBalance starting entries - (starting + totalPaidIn entries - totalTakenOut entries) =
      totalGains entries - totalLosses entries - totalFees entries := by
  have h := investment_accounting_identity starting entries
  omega

/-- **Non-misclassification of investment gains.**
A non-negative non-transfer transaction in a `Category.InvestmentReturn` category is classified as
`returnGain` — never as a `deposit`, `withdrawal`, or `fee`. -/
theorem investmentReturn_gain_not_deposit_or_fee (e : AccountEntry)
    (hret : e.investmentReturn = true) (hnt : e.externalTransfer = false) (hpos : 0 ≤ e.amount) :
    classifyEntry e = .returnGain ∧
    entryPaidIn e = 0 ∧ entryTakenOut e = 0 ∧ entryFee e = 0 ∧ entryGain e = e.amount := by
  have hnotneg : ¬ e.amount < 0 := by omega
  have hkind : classifyEntry e = .returnGain := by
    unfold classifyEntry
    simp [hret, hnt, hnotneg]
  exact ⟨hkind,
    by simp [entryPaidIn, hkind],
    by simp [entryTakenOut, hkind],
    by simp [entryFee, hkind],
    by simp [entryGain, hkind]⟩

/-- **Non-misclassification of investment losses.**
A negative non-transfer transaction in a `Category.InvestmentReturn` category is classified as
`returnLoss` — never as a `fee`, `deposit`, or `withdrawal` — even when `isCharge` is true. -/
theorem investmentReturn_loss_not_deposit_or_fee (e : AccountEntry)
    (hret : e.investmentReturn = true) (hnt : e.externalTransfer = false) (hneg : e.amount < 0) :
    classifyEntry e = .returnLoss ∧
    entryPaidIn e = 0 ∧ entryTakenOut e = 0 ∧ entryFee e = 0 ∧ entryLoss e = -e.amount := by
  have hkind : classifyEntry e = .returnLoss := by
    unfold classifyEntry
    simp [hret, hnt, hneg]
  exact ⟨hkind,
    by simp [entryPaidIn, hkind],
    by simp [entryTakenOut, hkind],
    by simp [entryFee, hkind],
    by simp [entryLoss, hkind]⟩

end CashFlux.Investments
