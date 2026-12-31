---- MODULE OverflowPool ----
(***************************************************************************)
(* Budget rollover modes & shared overflow pool across two devices         *)
(* (Wave 1-H3: internal/kernel/budgets).                                   *)
(*                                                                         *)
(* Two devices ({1, 2}) share:                                             *)
(*   - Two destination spending budgets: G ("groceries") and F ("fuel")    *)
(*   - One pool-mode contributor P in ended month 0:                       *)
(*       PoolLimit0 = 6, PoolSpent0 = 1, PoolPaidByTransfer0 = 1,          *)
(*       PoolSetAside0 = 1  -> standalone pool surplus = 3                 *)
(*   - One reset-mode budget O in ended month 0 that overspent:            *)
(*       OtherLimit0 = 1, OtherSpent0 = 2 -> net = -1                      *)
(*     Combined funded month-0 contribution settling on day 1 = 2.         *)
(*     Each month's pool contribution is floored at 0 (matching Go).       *)
(*   - An explicit day \in {1, 2} advanced by AdvanceDay: on day 2,        *)
(*     FutureContrib (+2) settles, offsetting any day-1 shortfall from     *)
(*     late historical edits. On day 1 it MUST NOT fund draws.             *)
(*   - A late historical month-0 spending edit (LateSpendEdit) that raises *)
(*     month-0 spending by 3, flooring month-0 contribution from 2 to 0    *)
(*     (so a prior draw of 2 drops PoolBalance to -2, a genuine shortfall).*)
(*   - A composite pool stamp                                              *)
(*     PoolStamp(d) == <<poolRev[d], lateSpent, day>>,                     *)
(*     so ledger writes, late historical edits, and day advances           *)
(*     invalidate stale offers without LateSpendEdit mutating poolRev.     *)
(*   - A shared synchronized pool record (poolDraws, poolRev,              *)
(*     srvPoolDraws, srvPoolRev, basePoolRev) where every draw carries a   *)
(*     unique draw ID from ops so equal-sized concurrent draws on Device 1 *)
(*     and Device 2 are distinct.                                          *)
(*                                                                         *)
(* Eight boolean guard constants toggle each guard off one at a time in    *)
(* the corresponding OverflowPool.*.broken.cfg files:                      *)
(*   CheckSharedPoolRecord, CheckOverspendNetting, CheckBillSetAside,      *)
(*   CheckShortfallBlock, CheckPoolStamp, CheckUndoPoolGuard,              *)
(*   CheckBalancedPoolDraw, CheckFutureGuard.                              *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS
    MaxOps,
    CheckSharedPoolRecord,
    CheckOverspendNetting,
    CheckBillSetAside,
    CheckShortfallBlock,
    CheckPoolStamp,
    CheckUndoPoolGuard,
    CheckBalancedPoolDraw,
    CheckFutureGuard

Devices == {1, 2}
G == "g"
F == "f"
POOL == "pool"
Dests == {G, F}
Keys == {G, F, POOL}
Choices == {"here", "server", "combine_local", "combine_server"}

PoolLimit0          == 6
PoolSpent0          == 1
PoolPaidByTransfer0 == 1
PoolSetAside0       == 1
OtherLimit0         == 1
OtherSpent0         == 2
FutureContrib       == 2
LateEditAmt         == 3

OtherNet0 == OtherLimit0 - OtherSpent0

ZeroDests == [dst \in Dests |-> 0]
NoReceipt == [has |-> FALSE, drawId |-> 0, dst |-> G, amt |-> 0, afterDstRev |-> 0, afterPoolRev |-> 0]

Min(x, y) == IF x <= y THEN x ELSE y
Max(x, y) == IF x >= y THEN x ELSE y

\* Sum of amounts in a finite set of draw records [id |-> ..., dst |-> ..., amt |-> ...].
RECURSIVE DrawSum(_)
DrawSum(S) ==
    IF S = {} THEN 0
    ELSE LET x == CHOOSE y \in S : TRUE
         IN x.amt + DrawSum(S \ {x})

\* Month-0 contribution with exact guards enabled, floored at 0 (matching Go).
TruePoolContrib(late) ==
    Max(0, (PoolLimit0 - PoolSpent0 - PoolPaidByTransfer0 - PoolSetAside0 - late) + OtherNet0)

\* Month-0 contribution as computed under the active guard flags (floored at 0 before any
\* leaked future contribution).
ModelDay1Contrib(late) ==
    LET setAside == IF CheckBillSetAside THEN PoolSetAside0 ELSE 0
        otherNet == IF CheckOverspendNetting THEN OtherNet0 ELSE 0
        future   == IF CheckFutureGuard THEN 0 ELSE FutureContrib
    IN Max(0, (PoolLimit0 - PoolSpent0 - PoolPaidByTransfer0 - setAside - late) + otherNet) + future

VARIABLES
    destMove,          \* device -> dest -> net credit added from pool draws
    rev,               \* device -> dest -> revision stamp of last write
    shownDstRev,       \* device -> dest -> revision stamp last seen on screen
    poolDraws,         \* device -> set of draw records [id, dst, amt]
    poolRev,           \* device -> revision stamp of shared pool record
    shownPoolStamp,    \* device -> composite pool stamp <<poolRev, lateSpent, day>> last seen on screen
    receipt,           \* device -> last pool draw receipt for Undo
    pending,           \* device -> subset of Keys modified locally since last sync
    conflict,          \* device -> whether paused in a sync conflict awaiting Resolve
    srvMove,           \* server -> dest -> net credit added from pool draws
    srvRev,            \* server -> dest -> revision stamp of last write
    srvPoolDraws,      \* server -> set of draw records [id, dst, amt]
    srvPoolRev,        \* server -> revision stamp of shared pool record
    baseRev,           \* device -> server's srvRev as of device's last sync
    basePoolRev,       \* device -> server's srvPoolRev as of device's last sync
    lateSpent,         \* synced late historical month-0 spending edit (0 or LateEditAmt)
    day,               \* explicit settlement day in {1, 2}; FutureContrib settles on day 2
    ops,               \* global monotonic write counter (bounds state space and gives unique draw IDs)
    missedPoolConflict,\* ghost: SyncClean merged destinations despite concurrent pool draw edits
    ignoredOverspend,  \* ghost: draw exceeded true balance because reset-mode overspend was ignored
    ignoredSetAside,   \* ghost: draw exceeded true balance because bill set-aside was ignored
    usedFutureContrib, \* ghost: draw exceeded day-1 balance using future day-2 contribution
    drewInShortfall,   \* ghost: draw executed while signed pool balance was already negative
    stalePoolDraw,     \* ghost: draw executed against a stale composite pool stamp
    clobberedPoolUndo  \* ghost: undo executed after destination or pool revision changed

vars == <<destMove, rev, shownDstRev, poolDraws, poolRev, shownPoolStamp, receipt, pending, conflict,
          srvMove, srvRev, srvPoolDraws, srvPoolRev, baseRev, basePoolRev, lateSpent, day, ops,
          missedPoolConflict, ignoredOverspend, ignoredSetAside, usedFutureContrib,
          drewInShortfall, stalePoolDraw, clobberedPoolUndo>>

\* Composite pool stamp derived from ledger revision, contribution edits, and current settlement day.
PoolStamp(d) == <<poolRev[d], lateSpent, day>>

\* True settled contributions as of the current day (FutureContrib settles on day 2).
TotalContrib(d) == TruePoolContrib(lateSpent) + (IF day = 2 THEN FutureContrib ELSE 0)

PoolBalance(d) == TotalContrib(d) - DrawSum(poolDraws[d])

\* Settled contributions as computed under the active guard flags (without double-counting
\* FutureContrib on day 2 when CheckFutureGuard = FALSE).
ModelTotalContrib(late) ==
    ModelDay1Contrib(late) + (IF day = 2 /\ CheckFutureGuard THEN FutureContrib ELSE 0)

\* Chronologically safe draw headroom available to device d under active guards.
ModelAvail(d) == Max(0, ModelTotalContrib(lateSpent) - DrawSum(poolDraws[d]))

\* Possible draw amounts on device d. When CheckShortfallBlock is FALSE and the pool is in
\* shortfall, a single unit draw of 1 is allowed to exercise the missing guard.
DrawAmounts(d) ==
    IF PoolBalance(d) < 0
    THEN IF CheckShortfallBlock THEN {} ELSE {1}
    ELSE 1..ModelAvail(d)

SrvChanged(d) ==
    {dst \in Dests : srvRev[dst] # baseRev[d][dst]}
    \cup (IF srvPoolRev # basePoolRev[d] THEN {POOL} ELSE {})

Init ==
    /\ destMove = [d \in Devices |-> ZeroDests]
    /\ rev = [d \in Devices |-> ZeroDests]
    /\ shownDstRev = [d \in Devices |-> ZeroDests]
    /\ poolDraws = [d \in Devices |-> {}]
    /\ poolRev = [d \in Devices |-> 0]
    /\ shownPoolStamp = [d \in Devices |-> <<0, 0, 1>>]
    /\ receipt = [d \in Devices |-> NoReceipt]
    /\ pending = [d \in Devices |-> {}]
    /\ conflict = [d \in Devices |-> FALSE]
    /\ srvMove = ZeroDests
    /\ srvRev = ZeroDests
    /\ srvPoolDraws = {}
    /\ srvPoolRev = 0
    /\ baseRev = [d \in Devices |-> ZeroDests]
    /\ basePoolRev = [d \in Devices |-> 0]
    /\ lateSpent = 0
    /\ day = 1
    /\ ops = 0
    /\ missedPoolConflict = FALSE
    /\ ignoredOverspend = FALSE
    /\ ignoredSetAside = FALSE
    /\ usedFutureContrib = FALSE
    /\ drewInShortfall = FALSE
    /\ stalePoolDraw = FALSE
    /\ clobberedPoolUndo = FALSE

\* Device d refreshes both its shown budget stamps and its shown composite pool stamp.
Look(d) ==
    /\ ~conflict[d]
    /\ (shownDstRev[d] # rev[d] \/ shownPoolStamp[d] # PoolStamp(d))
    /\ shownDstRev' = [shownDstRev EXCEPT ![d] = rev[d]]
    /\ shownPoolStamp' = [shownPoolStamp EXCEPT ![d] = PoolStamp(d)]
    /\ UNCHANGED <<destMove, rev, poolDraws, poolRev, receipt, pending, conflict,
                   srvMove, srvRev, srvPoolDraws, srvPoolRev, baseRev, basePoolRev, lateSpent, day, ops,
                   missedPoolConflict, ignoredOverspend, ignoredSetAside, usedFutureContrib,
                   drewInShortfall, stalePoolDraw, clobberedPoolUndo>>

\* Day 2 arrives: FutureContrib settles, offsetting any day-1 shortfall from late edits.
AdvanceDay ==
    /\ day = 1
    /\ day' = 2
    /\ UNCHANGED <<destMove, rev, shownDstRev, poolDraws, poolRev, shownPoolStamp, receipt,
                   pending, conflict, srvMove, srvRev, srvPoolDraws, srvPoolRev,
                   baseRev, basePoolRev, lateSpent, ops,
                   missedPoolConflict, ignoredOverspend, ignoredSetAside, usedFutureContrib,
                   drewInShortfall, stalePoolDraw, clobberedPoolUndo>>

\* Device d draws amt from the shared overflow pool into destination budget dst.
DrawFromPool(d, dst, amt) ==
    /\ ~conflict[d]
    /\ ops < MaxOps
    /\ amt \in DrawAmounts(d)
    /\ LET stale == shownPoolStamp[d] # PoolStamp(d)
           inShortfall == PoolBalance(d) < 0
           nextOp == ops + 1
           rec == [id |-> nextOp, dst |-> dst, amt |-> amt]
           nextDraws == IF CheckBalancedPoolDraw THEN poolDraws[d] \cup {rec} ELSE poolDraws[d]
           nextPoolRev == IF CheckBalancedPoolDraw THEN nextOp ELSE poolRev[d]
           touched == IF CheckSharedPoolRecord THEN {dst, POOL} ELSE {dst}
           trueRem == TotalContrib(d) - DrawSum(poolDraws[d])
           badOverspend == ~inShortfall /\ ~CheckOverspendNetting /\ amt > trueRem
           badSetAside  == ~inShortfall /\ ~CheckBillSetAside /\ amt > trueRem
           badFuture    == ~inShortfall /\ ~CheckFutureGuard /\ day = 1 /\ amt > trueRem
       IN /\ CheckPoolStamp => ~stale
          /\ ops' = nextOp
          /\ destMove' = [destMove EXCEPT ![d][dst] = @ + amt]
          /\ rev' = [rev EXCEPT ![d][dst] = nextOp]
          /\ poolDraws' = [poolDraws EXCEPT ![d] = nextDraws]
          /\ poolRev' = [poolRev EXCEPT ![d] = nextPoolRev]
          /\ pending' = [pending EXCEPT ![d] = @ \cup touched]
          /\ receipt' = [receipt EXCEPT ![d] =
               [has |-> TRUE, drawId |-> nextOp, dst |-> dst, amt |-> amt,
                afterDstRev |-> nextOp, afterPoolRev |-> nextPoolRev]]
          /\ ignoredOverspend' = (ignoredOverspend \/ badOverspend)
          /\ ignoredSetAside' = (ignoredSetAside \/ badSetAside)
          /\ usedFutureContrib' = (usedFutureContrib \/ badFuture)
          /\ drewInShortfall' = (drewInShortfall \/ inShortfall)
          /\ stalePoolDraw' = (stalePoolDraw \/ stale)
          /\ UNCHANGED <<shownDstRev, shownPoolStamp, conflict, srvMove, srvRev, srvPoolDraws,
                         srvPoolRev, baseRev, basePoolRev, lateSpent, day,
                         missedPoolConflict, clobberedPoolUndo>>

\* A late historical month-0 transaction arrives (synced across devices), increasing month-0
\* spending by LateEditAmt and flooring month-0 contribution at 0. It does not mutate poolRev
\* directly; PoolStamp(d) = <<poolRev[d], lateSpent, day>> invalidates stale offers automatically.
LateSpendEdit ==
    /\ ops < MaxOps
    /\ lateSpent = 0
    /\ LET nextOp == ops + 1
       IN /\ ops' = nextOp
          /\ lateSpent' = LateEditAmt
          /\ UNCHANGED <<destMove, rev, shownDstRev, poolDraws, poolRev, shownPoolStamp, receipt,
                         pending, conflict, srvMove, srvRev, srvPoolDraws, srvPoolRev,
                         baseRev, basePoolRev, day,
                         missedPoolConflict, ignoredOverspend, ignoredSetAside, usedFutureContrib,
                         drewInShortfall, stalePoolDraw, clobberedPoolUndo>>

\* Device d undoes its last pool draw receipt. Undo refuses if either the destination budget
\* revision or the shared pool revision changed since the receipt was issued.
UndoDraw(d) ==
    /\ ~conflict[d]
    /\ ops < MaxOps
    /\ receipt[d].has
    /\ LET r == receipt[d]
           changed == rev[d][r.dst] # r.afterDstRev \/ poolRev[d] # r.afterPoolRev
           nextOp == ops + 1
           nextDraws == {x \in poolDraws[d] : x.id # r.drawId}
           removed == nextDraws # poolDraws[d]
       IN /\ CheckUndoPoolGuard => ~changed
          /\ ops' = nextOp
          /\ destMove' = [destMove EXCEPT ![d][r.dst] = IF removed THEN @ - r.amt ELSE @]
          /\ rev' = [rev EXCEPT ![d][r.dst] = nextOp]
          /\ poolDraws' = [poolDraws EXCEPT ![d] = nextDraws]
          /\ poolRev' = [poolRev EXCEPT ![d] = nextOp]
          /\ pending' = [pending EXCEPT ![d] = @ \cup (IF CheckSharedPoolRecord THEN {r.dst, POOL} ELSE {r.dst})]
          /\ receipt' = [receipt EXCEPT ![d] = NoReceipt]
          /\ clobberedPoolUndo' = (clobberedPoolUndo \/ changed)
          /\ UNCHANGED <<shownDstRev, shownPoolStamp, conflict, srvMove, srvRev, srvPoolDraws,
                         srvPoolRev, baseRev, basePoolRev, lateSpent, day,
                         missedPoolConflict, ignoredOverspend, ignoredSetAside, usedFutureContrib,
                         drewInShortfall, stalePoolDraw>>

\* Device d syncs cleanly when pending keys and server-changed keys are disjoint.
\* When CheckSharedPoolRecord = FALSE, local pool draws are not tracked in pending[d], so
\* concurrent draws on disjoint destinations (G vs F) silently bypass conflict detection.
SyncClean(d) ==
    /\ ~conflict[d]
    /\ LET locChanged == pending[d]
           srvCh == SrvChanged(d)
           mergedMove == [dst \in Dests |-> IF dst \in locChanged THEN destMove[d][dst] ELSE srvMove[dst]]
           mergedRev  == [dst \in Dests |-> IF dst \in locChanged THEN rev[d][dst] ELSE srvRev[dst]]
           takeLocalPool ==
               IF CheckSharedPoolRecord
               THEN POOL \in locChanged
               ELSE (poolDraws[d] # {} /\ srvPoolDraws = {})
           poolOverlap ==
               ((poolDraws[d] # {}) /\ (srvPoolRev # basePoolRev[d]))
               \/ ((poolRev[d] # basePoolRev[d]) /\ ~takeLocalPool)
           mergedPoolDraws == IF takeLocalPool THEN poolDraws[d] ELSE srvPoolDraws
           mergedPoolRev   == IF takeLocalPool
                              THEN IF poolRev[d] > srvPoolRev THEN poolRev[d] ELSE srvPoolRev + 1
                              ELSE srvPoolRev
       IN /\ locChanged \cap srvCh = {}
          /\ (locChanged # {} \/ srvCh # {})
          /\ destMove' = [destMove EXCEPT ![d] = mergedMove]
          /\ rev' = [rev EXCEPT ![d] = mergedRev]
          /\ poolDraws' = [poolDraws EXCEPT ![d] = mergedPoolDraws]
          /\ poolRev' = [poolRev EXCEPT ![d] = mergedPoolRev]
          /\ pending' = [pending EXCEPT ![d] = {}]
          /\ srvMove' = mergedMove
          /\ srvRev' = mergedRev
          /\ srvPoolDraws' = mergedPoolDraws
          /\ srvPoolRev' = mergedPoolRev
          /\ baseRev' = [baseRev EXCEPT ![d] = mergedRev]
          /\ basePoolRev' = [basePoolRev EXCEPT ![d] = mergedPoolRev]
          /\ missedPoolConflict' = (missedPoolConflict \/ (~CheckSharedPoolRecord /\ poolOverlap))
          /\ UNCHANGED <<shownDstRev, shownPoolStamp, receipt, conflict, lateSpent, day, ops,
                         ignoredOverspend, ignoredSetAside, usedFutureContrib,
                         drewInShortfall, stalePoolDraw, clobberedPoolUndo>>

\* Device d detects overlapping local and server edits (including on the shared pool record)
\* and pauses in conflict awaiting Resolve.
SyncConflict(d) ==
    /\ ~conflict[d]
    /\ pending[d] \cap SrvChanged(d) # {}
    /\ conflict' = [conflict EXCEPT ![d] = TRUE]
    /\ UNCHANGED <<destMove, rev, shownDstRev, poolDraws, poolRev, shownPoolStamp, receipt, pending,
                   srvMove, srvRev, srvPoolDraws, srvPoolRev, baseRev, basePoolRev, lateSpent, day, ops,
                   missedPoolConflict, ignoredOverspend, ignoredSetAside, usedFutureContrib,
                   drewInShortfall, stalePoolDraw, clobberedPoolUndo>>

\* User resolves device d's conflict. Coupled pool+destination batches are kept whole from the
\* chosen side so draw records and destination credits never drift apart.
Resolve(d, choice) ==
    /\ conflict[d]
    /\ choice \in Choices
    /\ LET takeLocal == choice \in {"here", "combine_local"}
           mergedMove == IF takeLocal THEN destMove[d] ELSE srvMove
           mergedRev  == IF takeLocal THEN rev[d] ELSE srvRev
           mergedPoolDraws == IF takeLocal THEN poolDraws[d] ELSE srvPoolDraws
           mergedPoolRev   == IF takeLocal
                              THEN IF poolRev[d] > srvPoolRev THEN poolRev[d] ELSE srvPoolRev + 1
                              ELSE srvPoolRev
           publishes == choice # "server"
       IN /\ destMove' = [destMove EXCEPT ![d] = mergedMove]
          /\ rev' = [rev EXCEPT ![d] = mergedRev]
          /\ poolDraws' = [poolDraws EXCEPT ![d] = mergedPoolDraws]
          /\ poolRev' = [poolRev EXCEPT ![d] = mergedPoolRev]
          /\ pending' = [pending EXCEPT ![d] = {}]
          /\ conflict' = [conflict EXCEPT ![d] = FALSE]
          /\ srvMove' = IF publishes THEN mergedMove ELSE srvMove
          /\ srvRev' = IF publishes THEN mergedRev ELSE srvRev
          /\ srvPoolDraws' = IF publishes THEN mergedPoolDraws ELSE srvPoolDraws
          /\ srvPoolRev' = IF publishes THEN mergedPoolRev ELSE srvPoolRev
          /\ baseRev' = [baseRev EXCEPT ![d] = mergedRev]
          /\ basePoolRev' = [basePoolRev EXCEPT ![d] = mergedPoolRev]
          /\ UNCHANGED <<shownDstRev, shownPoolStamp, receipt, lateSpent, day, ops,
                         missedPoolConflict, ignoredOverspend, ignoredSetAside, usedFutureContrib,
                         drewInShortfall, stalePoolDraw, clobberedPoolUndo>>

Next ==
    \/ LateSpendEdit
    \/ AdvanceDay
    \/ \E d \in Devices :
        \/ Look(d)
        \/ UndoDraw(d)
        \/ \E dst \in Dests : \E amt \in DrawAmounts(d) : DrawFromPool(d, dst, amt)
        \/ SyncClean(d)
        \/ SyncConflict(d)
        \/ \E c \in Choices : Resolve(d, c)

Spec == Init /\ [][Next]_vars

----
\* Concurrent draws on the shared pool record never bypass conflict detection.
SharedPoolSynced == ~missedPoolConflict

\* Reset-mode overspending is netted against pool-mode surplus before allowing draws.
OverspendNetted == ~ignoredOverspend

\* Bill set-aside amounts reduce what enters the shared overflow pool.
BillSetAsideRespected == ~ignoredSetAside

\* Future day-2 contributions cannot fund earlier day-1 draws.
FutureContribIsolated == ~usedFutureContrib

\* A negative signed pool balance blocks further draws.
ShortfallBlocksDraw == ~drewInShortfall

\* Draws never execute against a stale composite pool stamp.
PoolStampFresh == ~stalePoolDraw

\* Undoing a draw never clobbers a newer destination or pool revision.
UndoNoPoolClobber == ~clobberedPoolUndo

\* Every pool draw is balanced: sum of draw records equals total destination credits on every
\* device and on the server.
BalancedPoolDraw ==
    /\ \A d \in Devices : DrawSum(poolDraws[d]) = destMove[d][G] + destMove[d][F]
    /\ DrawSum(srvPoolDraws) = srvMove[G] + srvMove[F]

\* Equal-sized concurrent draws remain distinct by unique draw ID.
PoolDrawsDistinct ==
    /\ \A d \in Devices : \A a, b \in poolDraws[d] : a.id = b.id => a = b
    /\ \A a, b \in srvPoolDraws : a.id = b.id => a = b

\* Without a late historical spend edit, signed pool balance never drops below zero.
NoOverdrawWithoutLateEdit ==
    lateSpent = 0 => \A d \in Devices : PoolBalance(d) >= 0

\* Destination credits from pool draws are never negative.
NonNegDestMoves ==
    \A d \in Devices : \A dst \in Dests : destMove[d][dst] >= 0

\* After AdvanceDay transitions day from 1 to 2, FutureContrib settles and offsets any
\* day-1 shortfall caused by LateSpendEdit whenever draws stayed within TruePoolContrib(0).
PoolShortfallOffset ==
    \A d \in Devices :
        (day = 2 /\ lateSpent = LateEditAmt /\ DrawSum(poolDraws[d]) <= TruePoolContrib(0))
        => PoolBalance(d) >= 0
====
