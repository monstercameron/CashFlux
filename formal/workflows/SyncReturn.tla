------------------------------ MODULE SyncReturn ------------------------------
(* What Combine both makes of records, paid marks and Activity when commands   *)
(* come back, are undone or were dropped by the choice of another device       *)
(* (internal/syncengine: buildWholePlan and keepLists).                        *)
(*                                                                             *)
(* SyncMerge.tla has one scenario for each older rule. Here nothing says what  *)
(* the result is: a phone and a laptop each do any short series of commands,   *)
(* the merge is worked out as the code does it, and the rules at the end are   *)
(* checked on what comes out.                                                  *)
(*                                                                             *)
(* A record is the series of commands that made it what it is: a command puts  *)
(* itself on top of every record it touches and its undo takes it off. So      *)
(* <<>> is a payment that is not there, or an account that was not removed.    *)
(* The phone starts with commands that another choice dropped from the server  *)
(* while the phone still has them ("stale" in the code). Then it works         *)
(* offline, the laptop's work is on the server, and the phone combines. The    *)
(* phone's side is preferred, as in the app.                                   *)
(*                                                                             *)
(* Not here: the same command on both devices and transfers (SyncMerge.tla),  *)
(* new commands whose values were cleared (rule 10 there), and what a person   *)
(* is told. TestSyncReturnFollowsTheSpecification plays the same histories     *)
(* through the real merge and checks these rules, the names too.               *)
(*                                                                             *)
(* Each guard has a *.broken.cfg that names the rule which breaks without it:  *)
(*   StaysAwayWithoutMarks    unrestorable                                     *)
(*   LosersLeaveTheBefore     rollbackLosingCommandLists, takeBackFromBefore   *)
(*   PutBackListIsTheServers  keepLists                                        *)
(*   HistoryTakesMarksOff     takeOffRemoved                                   *)
(*   ReturnsWithItsAccount    returningWithAccounts                            *)
(*   RemovalUndoGoesAlong     dropForcedAccountDeletions                       *)
(*   TakenAwayStaysAway       releaseTakenAway                                 *)
(*   RepairsGiveWay           resolveComponentChoices, keepRepairsWithRecords  *)
(*   StaleBudgetIsTheServers  applyDescriptivePlan                             *)
(*   NoClearingWhileWaiting   ageFilter.notSince                               *)
(*   WaitingUndoTakesMarksOff takeOffRemoved from the server's lists, with a   *)
(*                            list of changes                                  *)
(*   TheirUndoTakesMarksOff   takeOffRemoved from the phone's lists, the same  *)
(*   OldMoneyStaysTogether    tieOldBudgetMoney                                *)
EXTENDS Naturals, Sequences, FiniteSets

CONSTANTS
    StaysAwayWithoutMarks, LosersLeaveTheBefore,
    PutBackListIsTheServers, HistoryTakesMarksOff, ReturnsWithItsAccount,
    RemovalUndoGoesAlong, TakenAwayStaysAway, RepairsGiveWay, StaleBudgetIsTheServers,
    NoClearingWhileWaiting, WaitingUndoTakesMarksOff, TheirUndoTakesMarksOff, OldMoneyStaysTogether,
    MaxPhone, MaxLaptop

Bills == {"rent", "gas", "water"}
OnAccount == {"water", "second", "used"}       \* payments on the spare account
Keys == Bills \cup OnAccount \cup {"account", "coffee", "budget1", "budget2", "budget3"}

OldCommands == {"old rent", "old water", "old move"}
PhoneCommands == {"rent", "second", "remove", "rename", "repair"}
LaptopCommands == {"laptop rent", "laptop bills", "laptop remove", "laptop uses", "laptop coffee", "laptop move"}

KeysOf(c) ==
    CASE c \in {"rent", "old rent", "laptop rent"} -> {"rent"}
      [] c = "laptop bills" -> {"rent", "gas"}
      [] c = "old water" -> {"water"}
      [] c = "old move" -> {"budget1", "budget2"}
      [] c = "laptop move" -> {"budget1", "budget3"}
      [] c = "second" -> {"second"}
      [] c = "laptop uses" -> {"used"}
      [] c \in {"remove", "laptop remove"} -> {"account"}
      [] c \in {"repair", "laptop coffee"} -> {"coffee"}
      [] c = "rename" -> {}                    \* a new name does not touch the money of budget1

MarksOf(c) == KeysOf(c) \cap Bills

VARIABLES
    old, phone, laptop,                       \* what was done, in order
    shared, known, listed, sentAgain, longAway, cameBack, forgotten,
    stage, winner, result, kept               \* the merge, step by step
work == <<old, phone, laptop, shared, known, listed, sentAgain, longAway, cameBack, forgotten>>
vars == <<work, stage, winner, result, kept>>

-----------------------------------------------------------------------------
Nothing == [k \in Keys |-> <<>>]
Last(s) == s[Len(s)]
Pop(s, c) == IF s /= <<>> /\ Last(s) = c THEN SubSeq(s, 1, Len(s) - 1) ELSE s

Step(v, e) == [k \in Keys |->
    IF k \notin KeysOf(e.c) THEN v[k]
    ELSE IF e.undo THEN Pop(v[k], e.c) ELSE Append(v[k], e.c)]

RECURSIVE Replay(_, _)
Replay(v, s) == IF s = <<>> THEN v ELSE Replay(Step(v, Head(s)), Tail(s))

Marks(v) == {b \in Bills : v[b] /= <<>>}

Can(v, c) ==
    /\ \A k \in KeysOf(c) \cap (Bills \cup OnAccount) : v[k] = <<>>
    /\ KeysOf(c) \cap OnAccount /= {} => v["account"] = <<>>
    /\ "account" \in KeysOf(c) => v["account"] = <<>> /\ \A k \in OnAccount : v[k] = <<>>

Do(c) == [c |-> c, undo |-> FALSE]
Undo(c) == [c |-> c, undo |-> TRUE]
Done(s, c) == \E i \in DOMAIN s : s[i].c = c
Live(s, c) == \E i \in DOMAIN s : s[i] = Do(c) /\ \A j \in DOMAIN s : s[j].c = c => j <= i

\* The next steps of a device with these records: a new command, an undo of what is on top, or the
\* undo of the undo that it did last.
NextSteps(v, all, own) ==
    {Do(c) : c \in {d \in own : ~Done(all, d) /\ Can(v, d)}}
    \cup {Undo(c) : c \in {d \in OldCommands \cup own : KeysOf(d) /= {} /\ d /= "repair" /\ Live(all, d) /\ \A k \in KeysOf(d) : Last(v[k]) = d}}
    \cup {Do(c) : c \in {d \in OldCommands \cup own : all /= <<>> /\ Last(all) = Undo(d) /\ Can(v, d)}}

Init ==
    /\ old \in {<<>>} \cup {<<Do(c)>> : c \in OldCommands}
    /\ phone = <<>> /\ laptop = <<>>
    /\ shared \in BOOLEAN      \* the laptop has the old command too; if not, another choice dropped it
    /\ known \in BOOLEAN       \* the values of the old commands were not cleared
    /\ listed \in BOOLEAN      \* the phone still has the list of its waiting changes
    /\ sentAgain \in BOOLEAN   \* the waiting paid list was sent again and starts from the server's
    /\ longAway \in BOOLEAN    \* more than a year passed; what waits is as old as the laptop's work
    /\ cameBack \in BOOLEAN    \* the server had lost the old command when the waiting changes were sent again
    /\ forgotten \in BOOLEAN   \* the old move is too old for the history of either device
    /\ cameBack => old /= <<>> /\ shared /\ listed
    /\ forgotten => old = <<Do("old move")>> /\ known /\ ~shared /\ ~listed
    /\ old = <<>> => known /\ ~shared
    /\ shared => known
    /\ sentAgain => old = <<>> /\ listed
    /\ longAway => listed /\ old = <<>> /\ ~sentAgain
    /\ stage = "working" /\ winner = <<>> /\ result = <<>> /\ kept = {}

Common == IF shared THEN old ELSE <<>>

PhoneWorks == /\ stage = "working" /\ Len(phone) < MaxPhone
    /\ \E e \in {n \in NextSteps(Replay(Nothing, old \o phone), old \o phone, PhoneCommands) : ~(forgotten /\ n.c = "old move")} : phone' = Append(phone, e)
    /\ UNCHANGED <<old, laptop, shared, known, listed, sentAgain, longAway, cameBack, forgotten, stage, winner, result, kept>>

LaptopWorks == /\ stage = "working" /\ Len(laptop) < MaxLaptop
    /\ \E e \in NextSteps(Replay(Nothing, Common \o laptop), Common \o laptop, LaptopCommands) : laptop' = Append(laptop, e)
    /\ UNCHANGED <<old, phone, shared, known, listed, sentAgain, longAway, cameBack, forgotten, stage, winner, result, kept>>

-----------------------------------------------------------------------------
\* The merge. A step is <<side, number>>; side "o" is old, "p" is waiting on the phone, "l" the laptop.
\* Without a list of changes nobody can tell old from waiting, and everything on the phone counts as new.
Old == IF listed /\ ~shared THEN old ELSE <<>>
Waiting == IF listed \/ shared \/ forgotten THEN phone ELSE old \o phone
SeqOf(side) == CASE side = "o" -> Old [] side = "p" -> Waiting [] side = "l" -> laptop
StepsOf(side) == {<<side, i>> : i \in DOMAIN SeqOf(side)}
At(x) == SeqOf(x[1])[x[2]]
KeysAt(x) == KeysOf(At(x).c)

Base == Replay(Nothing, Common \o Old)
Mine == Replay(IF forgotten THEN Replay(Base, old) ELSE Base, Waiting)
Theirs == Replay(Nothing, Common \o laptop)

IsRepair(x) == At(x).c = "repair"
IsRename(x) == At(x).c = "rename"
OwnWork == {x \in StepsOf("p") : ~IsRename(x) /\ (IsRepair(x) => ~RepairsGiveWay)}
\* The laptop's work, without what looks as if the phone had cleared it from its history.
TheirWork == IF longAway /\ ~NoClearingWhileWaiting THEN {} ELSE StepsOf("l")
AllSteps == OwnWork \cup TheirWork \cup StepsOf("o") \cup {x \in StepsOf("p") : IsRepair(x)}

\* Budgets whose money differs and no command says why.
Tied == IF forgotten /\ OldMoneyStaysTogether THEN {"budget1", "budget2"} ELSE {}

RECURSIVE Grow(_)
Grow(ks) ==
    LET more == ks \cup (IF ks \cap Tied = {} THEN {} ELSE Tied) \cup UNION {KeysAt(x) : x \in {y \in AllSteps : KeysAt(y) \cap ks /= {}}}
    IN IF more = ks THEN ks ELSE Grow(more)
StepsOn(ks) == {x \in AllSteps : KeysAt(x) \cap ks /= {}}

\* An old command whose marks nobody knows any more.
LostForGood(x) == StaysAwayWithoutMarks /\ x[1] = "o" /\ ~known /\ MarksOf(At(x).c) /= {}

\* An account that one device removed and the other used stays, with its payments.
KeptAccount ==
    CASE Theirs["account"] /= <<>> /\ Mine["account"] = <<>> /\ (\E k \in OnAccount : Mine[k] /= Base[k]) -> "mine"
      [] Mine["account"] /= <<>> /\ Theirs["account"] = <<>> /\ (\E k \in OnAccount : Theirs[k] /= <<>>) -> "theirs"
      [] OTHER -> "nobody"
KeptPayments == IF KeptAccount = "nobody" \/ ~listed THEN {} ELSE
    {k \in OnAccount : (Mine[k] /= <<>> \/ Theirs[k] /= <<>>)
        /\ ~(KeptAccount = "mine" /\ \E x \in StepsOf("o") : k \in KeysAt(x) /\ LostForGood(x))
        \* The app removes no account that has payments, so they were taken away before by commands of
        \* their own. These say where the payments go.
        /\ ~(TakenAwayStaysAway /\ \E x \in StepsOf(IF KeptAccount = "mine" THEN "l" ELSE "p") : k \in KeysAt(x))}
Returning == IF ~ReturnsWithItsAccount \/ KeptAccount /= "mine" THEN {} ELSE
    {k \in KeptPayments : \E x \in StepsOf("o") : k \in KeysAt(x)}

ChooseWinner(k) ==
    LET ks == Grow({k})
        on == StepsOn(ks)
        own == on \cap OwnWork /= {} \/ ks \cap Returning /= {}
        away == \E x \in on : LostForGood(x)
        other == on \cap TheirWork /= {}
    IN CASE own /\ away -> "theirs"
         [] own -> "mine"
         [] other -> "theirs"
         [] \E x \in on : IsRepair(x) -> "mine"
         [] OTHER -> "undecided"

PaymentSide(k) == IF k \in KeptPayments THEN KeptAccount ELSE winner[k]
StaysHere(k) == IF PaymentSide(k) = "mine" THEN Mine[k] ELSE Theirs[k]
\* An account that only one device still has stays when any payment that is left uses it.
AccountSide ==
    IF (Mine["account"] = <<>>) /= (Theirs["account"] = <<>>) /\ \E k \in OnAccount : StaysHere(k) /= <<>>
    THEN IF Mine["account"] = <<>> THEN "mine" ELSE "theirs"
    ELSE IF KeptAccount /= "nobody" /\ listed THEN KeptAccount ELSE winner["account"]

BudgetSide ==
    IF forgotten /\ winner["budget1"] = "undecided" THEN "mine"
    ELSE IF winner["budget1"] /= "undecided" \/ ~\E x \in StepsOf("p") : IsRename(x) THEN winner["budget1"]
    ELSE IF StaleBudgetIsTheServers /\ \E x \in StepsOf("o") : "budget1" \in KeysAt(x) THEN "theirs" ELSE "mine"

SideOf(k) == CASE k \in OnAccount -> PaymentSide(k)
               [] k = "account" -> AccountSide
               [] k = "budget1" -> BudgetSide
               [] k = "budget2" /\ forgotten /\ winner[k] = "undecided" -> "mine"
               [] OTHER -> winner[k]
BuildResult == [k \in Keys |-> IF SideOf(k) = "mine" THEN Mine[k] ELSE Theirs[k]]

\* The side a command goes with. The removal of an account that stays leaves with all its undos.
StepSide(x) ==
    LET k == CHOOSE q \in KeysAt(x) : TRUE
        removal == KeysAt(x) = {"account"} /\ AccountSide \in {"mine", "theirs"}
                   /\ (IF x[1] = "l" THEN Theirs ELSE Mine)["account"] /= result["account"]
    IN CASE KeysAt(x) = {} -> "mine"
         [] removal /\ (RemovalUndoGoesAlong \/ ~At(x).undo) -> AccountSide
         [] IsRepair(x) -> SideOf(k)
         [] OTHER -> winner[k]
Stays(x) == CASE x[1] = "l" -> x \notin TheirWork \/ StepSide(x) /= "mine"
             [] x[1] = "p" -> StepSide(x) /= "theirs"
             [] x[1] = "o" -> StepSide(x) = "mine"

Decide == /\ stage = "working" /\ (listed => phone /= <<>>) /\ laptop /= <<>>
    /\ stage' = "decided" /\ winner' = [k \in Keys |-> ChooseWinner(k)]
    /\ UNCHANGED <<work, result, kept>>
Build == /\ stage = "decided" /\ stage' = "built" /\ result' = BuildResult /\ UNCHANGED <<work, winner, kept>>
Finish == /\ stage = "built" /\ stage' = "combined"
    /\ kept' = {x \in StepsOf("o") \cup StepsOf("p") \cup StepsOf("l") : Stays(x)}
    /\ UNCHANGED <<work, winner, result>>

Next == PhoneWorks \/ LaptopWorks \/ Decide \/ Build \/ Finish
Spec == Init /\ [][Next]_vars

KeptOf(side) == LET s == SeqOf(side)
                    from[i \in 0..Len(s)] == IF i = 0 THEN <<>>
                        ELSE IF <<side, i>> \in kept THEN Append(from[i - 1], s[i]) ELSE from[i - 1]
                IN from[Len(s)]
Activity == Common \o KeptOf("o") \o KeptOf("l") \o KeptOf("p")

-----------------------------------------------------------------------------
\* The paid marks. They are one value that both devices write, and are merged mark by mark.
RECURSIVE TakeBack(_, _, _)       \* takes the steps of one side that do not stay out of a list
TakeBack(m, side, i) ==
    IF i = 0 THEN m ELSE
    LET e == SeqOf(side)[i]
        back == IF <<side, i>> \in kept THEN m ELSE IF e.undo THEN m \cup MarksOf(e.c) ELSE m \ MarksOf(e.c)
    IN TakeBack(back, side, i - 1)

ReturnedMarks == IF ~known THEN {} ELSE UNION {MarksOf(At(x).c) : x \in {y \in StepsOf("o") : y \in kept}}
Join(before, mine, theirs) ==     \* what one device took off goes, what one device added comes
    {b \in Bills : IF b \in before THEN b \in mine /\ b \in theirs ELSE b \in mine \/ b \in theirs}

\* A list that waits and is sent again starts from the list on the server, with the laptop's marks. When
\* the old command was away then, it starts without the marks of that.
ListBase == IF cameBack THEN Nothing ELSE Base
Before == IF sentAgain THEN Marks(Theirs) ELSE Marks(ListBase)
ListChanged == \E b \in Bills : Mine[b] /= ListBase[b]

MineLeft == TakeBack(Marks(Mine), "p", Len(Waiting))
TheirsLeft == TakeBack(Marks(Theirs), "l", Len(laptop)) \cup ReturnedMarks
BeforeLeft == IF LosersLeaveTheBefore THEN TakeBack(Before, "l", Len(laptop)) ELSE Before

\* Marks that the commands of one side took off and that are not there again.
TakenOff(side, left) == IF ~HistoryTakesMarksOff THEN {} ELSE
    UNION {MarksOf(At(x).c) : x \in {y \in StepsOf(side) : y \in kept /\ At(y).undo}} \ left

ResultMarks ==
    IF ~listed THEN (MineLeft \ TakenOff("l", TheirsLeft)) \cup (TheirsLeft \ TakenOff("p", MineLeft))
    ELSE LET theirs == IF WaitingUndoTakesMarksOff THEN TheirsLeft \ TakenOff("p", MineLeft) ELSE TheirsLeft
             mine == IF TheirUndoTakesMarksOff THEN MineLeft \ TakenOff("l", TheirsLeft) ELSE MineLeft
         IN IF ~ListChanged THEN (IF PutBackListIsTheServers THEN theirs ELSE mine)
            ELSE Join(BeforeLeft, mine, theirs)

-----------------------------------------------------------------------------
Steps == [c : OldCommands \cup PhoneCommands \cup LaptopCommands, undo : BOOLEAN]
TypeOK ==
    /\ old \in Seq(Steps) /\ phone \in Seq(Steps) /\ laptop \in Seq(Steps)
    /\ Len(phone) <= MaxPhone /\ Len(laptop) <= MaxLaptop
    /\ shared \in BOOLEAN /\ known \in BOOLEAN /\ listed \in BOOLEAN /\ sentAgain \in BOOLEAN /\ longAway \in BOOLEAN
    /\ cameBack \in BOOLEAN /\ forgotten \in BOOLEAN
    /\ stage \in {"working", "decided", "built", "combined"}

Combined == stage = "combined"

\* A bill is marked as paid exactly when its payment is there.
MarksMatchPayments == Combined => ResultMarks = Marks(result)

\* The records are what the commands in Activity make of them. No command is there in part.
ActivityExplainsRecords == Combined =>
    \/ Replay(Nothing, Activity) = result
    \* A move that is too old for Activity is there as a whole or not at all.
    \/ forgotten /\ Replay(Replay(Nothing, old), Activity) = result

\* Activity has no undo of something that is not in it.
NoUndoOfNothing == Combined =>
    \A i \in DOMAIN Activity : Activity[i].undo => \E j \in 1..(i - 1) : Activity[j] = Do(Activity[i].c)

\* A payment is on an account that is there.
PaymentsHaveAccounts == Combined => ((\E k \in OnAccount : result[k] /= <<>>) => result["account"] = <<>>)

\* What somebody did is never dropped for something that a sync put right.
NobodyLosesToARepair == Combined =>
    \A x \in StepsOf("l") : x \notin kept =>
        \E y \in StepsOf("p") \cup StepsOf("o") : ~IsRepair(y) /\ ~IsRename(y)
            /\ (Grow(KeysAt(x)) \cap KeysAt(y) /= {} \/ (KeysAt(x) = {"account"} /\ KeysAt(y) \cap OnAccount /= {}))
=============================================================================
