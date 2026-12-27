/-
SPDX-License-Identifier: MIT

Where the money went that was kept. Go: internal/kernel/reports, parts.

Everything that came in or went out is booked on an account of one of four places, and a transfer takes
one value from one place to another. When a transfer crosses currencies (or its two sides have different
converted values at today's rates, or one side lacks a rate or does not count), one side is chosen and
the same base-currency amount leaves the source place and enters the destination place. The four places
are added up one by one. They come to what was kept, whatever the transfers are worth, also when only
one side of one is known or a rate is missing.
-/
import CashFlux.Conversion

namespace CashFlux.Kept

/-- The kinds of accounts that Reports tells apart. -/
inductive Place
  | accounts
  | debts
  | savings
  | things
  deriving DecidableEq, Repr

/-- What an amount booked in `q` adds to `p`. -/
def share (p q : Place) (v : Int) : Int := if p = q then v else 0

/-- What came in less what went out in a place. -/
def booked (p : Place) : List (Place × Int) → Int
  | [] => 0
  | (q, v) :: rest => share p q v + booked p rest

/-- What transfers brought to a place, less what they took from it. -/
def moved (p : Place) : List (Place × Place × Int) → Int
  | [] => 0
  | (src, dst, v) :: rest => share p dst v - share p src v + moved p rest

/-- What was kept: all that came in less all that went out. -/
def kept : List (Place × Int) → Int
  | [] => 0
  | (_, v) :: rest => v + kept rest

def part (p : Place) (entries : List (Place × Int)) (moves : List (Place × Place × Int)) : Int :=
  booked p entries + moved p moves

theorem share_all (q : Place) (v : Int) :
    share .accounts q v + share .debts q v + share .savings q v + share .things q v = v := by
  cases q <;> simp [share]

theorem booked_all (entries : List (Place × Int)) :
    booked .accounts entries + booked .debts entries + booked .savings entries + booked .things entries
      = kept entries := by
  induction entries with
  | nil => simp [booked, kept]
  | cons e rest ih =>
    obtain ⟨q, v⟩ := e
    have := share_all q v
    simp only [booked, kept]
    omega

theorem moved_all (moves : List (Place × Place × Int)) :
    moved .accounts moves + moved .debts moves + moved .savings moves + moved .things moves = 0 := by
  induction moves with
  | nil => simp [moved]
  | cons m rest ih =>
    obtain ⟨src, dst, v⟩ := m
    have := share_all src v
    have := share_all dst v
    simp only [moved]
    omega

/-- **The parts are what was kept**, to the cent. -/
theorem parts_are_kept (entries : List (Place × Int)) (moves : List (Place × Place × Int)) :
    part .accounts entries moves + part .debts entries moves + part .savings entries moves
      + part .things entries moves = kept entries := by
  have := booked_all entries
  have := moved_all moves
  unfold part
  omega

/-- **A transfer that comes back** is as if it had never been. -/
theorem there_and_back (p src dst : Place) (v : Int) (rest : List (Place × Place × Int)) :
    moved p ((src, dst, v) :: (dst, src, v) :: rest) = moved p rest := by
  simp only [moved]
  omega

/-- **A card that is paid in full** has paid off nothing: what was bought with it and what was paid for it
cancel out. -/
theorem card_paid_in_full (v : Int) :
    part .debts [(.debts, -v)] [(.accounts, .debts, v)] = 0 := by
  simp [part, booked, moved, share]
  try omega

/-! ### Multi-currency entries and transfers (`report.move`, `report.parts`, `Parts.divides`) -/

/-- A booked income/expense entry, possibly in a foreign currency with an optional conversion rate
`num / den` (`none` means no exchange rate; Go `lookback.Entry.NoRate`). -/
structure BookEntry where
  place : Place
  amount : Int
  rate : Option (Nat × Nat)
  deriving DecidableEq, Repr

/-- Convert an entry to the base currency if a positive-denominator rate is present. -/
def resolveEntry (e : BookEntry) : Option (Place × Int) :=
  match e.rate with
  | some (num, den) => if 0 < den then some (e.place, convert (num : Int) den e.amount) else none
  | none => none

/-- A transfer between two places, possibly in different currencies. Each side carries its own
absolute minor-unit amount (`t.Amount.AbsChecked()`), an optional conversion rate `num / den` to
the base currency (`none` when the rate is missing), and whether that side is present and counts in
reports (`t.CountsInReports() && !t.IsBalanceCheckpoint()`). -/
structure Transfer where
  fromPlace : Place
  toPlace : Place
  fromAmount : Nat
  fromRate : Option (Nat × Nat)
  fromCounts : Bool
  toAmount : Nat
  toRate : Option (Nat × Nat)
  toCounts : Bool
  deriving DecidableEq, Repr

/-- Convert one side of a transfer if it counts and has a positive-denominator rate. -/
def convertSide (amount : Nat) (rate : Option (Nat × Nat)) (counts : Bool) : Option Int :=
  if !counts then none
  else match rate with
    | some (num, den) => if 0 < den then some (convert (num : Int) den (amount : Int)) else none
    | none => none

/-- Resolve a transfer to a single base-currency move `(fromPlace, toPlace, value)`, matching
`report.move`:
- Same-place transfers produce no move (`none`).
- When moving out of `.accounts` into a non-`.accounts` place, the destination side is preferred
  first (so a debt, savings, or asset account defines the base value even if FX moved between legs).
- Otherwise the source side is preferred first (stable sort keeps `pair.From` before `pair.To`).
- If the preferred side does not count or lacks an exchange rate, the other side is used.
- If neither counting side has a rate, `none` is returned and the transfer is flagged as missing. -/
def resolveTransfer (t : Transfer) : Option (Place × Place × Int) :=
  if t.fromPlace = t.toPlace then none
  else
    let fromVal := convertSide t.fromAmount t.fromRate t.fromCounts
    let toVal := convertSide t.toAmount t.toRate t.toCounts
    let chosen := if t.fromPlace = .accounts then toVal.or fromVal else fromVal.or toVal
    chosen.map fun v => (t.fromPlace, t.toPlace, v)

/-- Whether a transfer contributes a missing-rate warning (different places, at least one side counts,
but neither counting side has an exchange rate). -/
def transferMissing (t : Transfer) : Bool :=
  t.fromPlace != t.toPlace && (t.fromCounts || t.toCounts) && (resolveTransfer t).isNone

/-- All resolved entries that have an exchange rate. -/
def resolvedEntries (es : List BookEntry) : List (Place × Int) := es.filterMap resolveEntry

/-- All resolved transfers that move between different places with at least one known rate. -/
def resolvedMoves (ts : List Transfer) : List (Place × Place × Int) := ts.filterMap resolveTransfer

/-- One place's part of what was kept, over multi-currency entries and transfers. -/
def partMC (p : Place) (es : List BookEntry) (ts : List Transfer) : Int :=
  part p (resolvedEntries es) (resolvedMoves ts)

/-- Total kept across all multi-currency entries with known rates. -/
def keptMC (es : List BookEntry) : Int :=
  kept (resolvedEntries es)

/-- Whether the kept amount splits into separate flow lines (`Parts.divides`): no part is negative,
and more than one part is strictly positive. -/
def divides (a d s th : Int) : Bool :=
  decide (0 ≤ a ∧ 0 ≤ d ∧ 0 ≤ s ∧ 0 ≤ th) &&
  decide (1 < (if 0 < a then 1 else 0) + (if 0 < d then 1 else 0) +
              (if 0 < s then 1 else 0) + (if 0 < th then 1 else 0))

/-- **Multi-currency conservation.** Even when transfers cross currencies whose two legs convert to
different base amounts at today's rates, or have one side excluded/missing a rate, the four parts
add up to `keptMC` to the cent. -/
theorem partsMC_are_kept (es : List BookEntry) (ts : List Transfer) :
    partMC .accounts es ts + partMC .debts es ts + partMC .savings es ts + partMC .things es ts =
      keptMC es :=
  parts_are_kept (resolvedEntries es) (resolvedMoves ts)

/-- **Same-place transfers never move money or report missing rates.** -/
theorem resolveTransfer_same_place (t : Transfer) (h : t.fromPlace = t.toPlace) :
    resolveTransfer t = none ∧ transferMissing t = false := by
  simp [resolveTransfer, transferMissing, h]

/-- **Destination preference out of everyday accounts.** A transfer from `.accounts` to a non-`.accounts`
place uses the destination leg's converted value when that leg counts and has a rate, regardless of
what the `.accounts` leg says. -/
theorem resolveTransfer_prefers_dest_from_accounts (t : Transfer)
    (hfrom : t.fromPlace = .accounts) (hto : t.toPlace ≠ .accounts)
    (num den : Nat) (hden : 0 < den) (hrate : t.toRate = some (num, den)) (hcnt : t.toCounts = true) :
    resolveTransfer t = some (.accounts, t.toPlace, convert (num : Int) den (t.toAmount : Int)) := by
  have hne : Place.accounts ≠ t.toPlace := hto.symm
  simp [resolveTransfer, convertSide, hfrom, hne, hrate, hcnt, hden]

/-- **Fallback to the other currency's leg.** When a transfer from `.accounts` has a destination leg
without an exchange rate, the `.accounts` leg supplies the single move value. -/
theorem resolveTransfer_fallback_to_source (t : Transfer)
    (hfrom : t.fromPlace = .accounts) (hto : t.toPlace ≠ .accounts)
    (htono : t.toRate = none)
    (num den : Nat) (hden : 0 < den) (hrate : t.fromRate = some (num, den)) (hcnt : t.fromCounts = true) :
    resolveTransfer t = some (.accounts, t.toPlace, convert (num : Int) den (t.fromAmount : Int)) := by
  have hne : Place.accounts ≠ t.toPlace := hto.symm
  simp [resolveTransfer, convertSide, hfrom, hne, htono, hrate, hcnt, hden]

/-- **A resolved transfer amount is always non-negative** (it carries the magnitude; direction is
encoded by `fromPlace` and `toPlace`). -/
theorem convertSide_nonneg (amount : Nat) (rate : Option (Nat × Nat)) (counts : Bool) (v : Int)
    (h : convertSide amount rate counts = some v) : 0 ≤ v := by
  unfold convertSide at h
  cases counts
  · simp at h
  · cases rate with
    | none => simp at h
    | some p =>
      obtain ⟨num, den⟩ := p
      simp only [Bool.not_true, Bool.false_eq_true, ↓reduceIte] at h
      split at h
      · simp only [Option.some.injEq] at h
        subst h
        unfold convert round
        have hmul : ¬((amount : Int) * (num : Int) < 0) := by
          have := Int.mul_nonneg (Int.natCast_nonneg amount) (Int.natCast_nonneg num)
          omega
        rw [ite_eq_right hmul]
        exact Int.natCast_nonneg _
      · simp at h

theorem resolveTransfer_nonneg (t : Transfer) (src dst : Place) (v : Int)
    (h : resolveTransfer t = some (src, dst, v)) : 0 ≤ v := by
  unfold resolveTransfer at h
  split at h
  · simp at h
  · simp only [Option.map_eq_some_iff, Prod.mk.injEq] at h
    obtain ⟨w, hw, _, _, rfl⟩ := h
    split at hw
    · cases hto : convertSide t.toAmount t.toRate t.toCounts with
      | some x =>
        rw [hto, Option.some_or] at hw
        cases hw
        exact convertSide_nonneg _ _ _ _ hto
      | none =>
        rw [hto, Option.none_or] at hw
        exact convertSide_nonneg _ _ _ _ hw
    · cases hfr : convertSide t.fromAmount t.fromRate t.fromCounts with
      | some x =>
        rw [hfr, Option.some_or] at hw
        cases hw
        exact convertSide_nonneg _ _ _ _ hfr
      | none =>
        rw [hfr, Option.none_or] at hw
        exact convertSide_nonneg _ _ _ _ hw

/-- **Splitting into flow ends implies positive kept money.** Whenever `divides` returns true, the
sum of the four parts is strictly positive (at least 2 minor units). -/
theorem divides_implies_sum_pos (a d s th : Int) (h : divides a d s th = true) :
    2 ≤ a + d + s + th := by
  unfold divides at h
  simp only [Bool.and_eq_true, decide_eq_true_eq] at h
  obtain ⟨⟨ha, hd, hs, hth⟩, hcnt⟩ := h
  split at hcnt <;> split at hcnt <;> split at hcnt <;> split at hcnt <;> omega

end CashFlux.Kept
