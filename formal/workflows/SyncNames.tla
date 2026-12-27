------------------------------- MODULE SyncNames -------------------------------
(* What becomes of a name when one device removes a record while another, which *)
(* has not heard of it, adds something that names it (internal/syncengine:     *)
(* repairGone and keepUsedAccounts; internal/kernel/household: HeirOf, Forget). *)
(*                                                                             *)
(* Two devices work and sync in any order. Ben and Cleo can be removed, and    *)
(* what is theirs goes to somebody else or to the household ("home"). Each     *)
(* device can add one goal for anybody it knows, book one bill to a spare      *)
(* account, and remove that account while nothing is booked there.             *)
(*                                                                             *)
(* People stand for every record that has a successor, such as a category that *)
(* was merged. The account stands for a record that others live in. All other  *)
(* names are only taken out, which is the case of an heir who is "home".       *)
(*                                                                             *)
(* Not here: which records name which (TestEveryNameIsTriedWithSync and        *)
(* TestNoNameLeadsNowhereAfterSync go through all of them), and what a person  *)
(* is asked. When both devices removed the same person, one of the two         *)
(* commands gives way as a whole and is named (SyncMerge.tla), together with a *)
(* goal that its device had added for that person; here the goal stays.        *)
(* TestSyncNamesFollowsTheSpecification plays these histories through the real *)
(* commands and the real merge.                                                *)
(*                                                                             *)
(* Each guard has a *.broken.cfg that names the rule which breaks without it:  *)
(*   MergeRepairs      repairGone after a merge                                *)
(*   HeirIsKept        the removal writes down who the heir is                 *)
(*   FollowsHeirs      HeirOf goes on when the heir has left as well           *)
(*   RepairsAreSent    the repair is a change like any other                   *)
(*   UsedAccountStays  keepUsedAccounts                                        *)
EXTENDS Naturals, FiniteSets

CONSTANTS MergeRepairs, HeirIsKept, FollowsHeirs, RepairsAreSent, UsedAccountStays

Devices == {"phone", "laptop"}
People == {"ana", "ben", "cleo"}
Leavers == {"ben", "cleo"}
Owners == People \cup {"home"}
Nobody == "nobody"

VARIABLES
    books,       \* what every device has
    server,      \* what the server has
    base,        \* what every device last had in common with the server
    named,       \* who every goal was added for
    chosen       \* the heirs that were chosen, as pairs, whatever the devices keep of it
vars == <<books, server, base, named, chosen>>

Books == [gone : SUBSET Leavers,
          heir : [Leavers -> Owners \cup {Nobody}],
          owner : [Devices -> Owners \cup {Nobody}],   \* of the goal that a device added
          account : BOOLEAN,
          bill : [Devices -> BOOLEAN]]

Start == [gone |-> {}, heir |-> [p \in Leavers |-> Nobody], owner |-> [d \in Devices |-> Nobody],
          account |-> TRUE, bill |-> [d \in Devices |-> FALSE]]

Init == /\ books = [d \in Devices |-> Start] /\ server = Start /\ base = [d \in Devices |-> Start]
        /\ named = [d \in Devices |-> Nobody] /\ chosen = {}

-----------------------------------------------------------------------------
Pass(b, p, to) == [b EXCEPT !.owner = [d \in Devices |-> IF b.owner[d] = p THEN to ELSE b.owner[d]]]

RemovePerson(d, p, to) ==
    /\ p \notin books[d].gone /\ to /= p /\ to \notin books[d].gone
    /\ books' = [books EXCEPT ![d] = [Pass(@, p, to) EXCEPT !.gone = @ \cup {p},
                                                            !.heir[p] = IF HeirIsKept THEN to ELSE "home"]]
    /\ chosen' = chosen \cup {<<p, to>>}
    /\ UNCHANGED <<server, base, named>>

AddGoal(d, p) ==
    /\ named[d] = Nobody /\ p \notin books[d].gone
    /\ books' = [books EXCEPT ![d].owner[d] = p]
    /\ named' = [named EXCEPT ![d] = p]
    /\ UNCHANGED <<server, base, chosen>>

AddBill(d) ==
    /\ books[d].account /\ ~books[d].bill[d]
    /\ books' = [books EXCEPT ![d].bill[d] = TRUE]
    /\ UNCHANGED <<server, base, named, chosen>>

RemoveAccount(d) ==
    /\ books[d].account /\ \A e \in Devices : ~books[d].bill[e]
    /\ books' = [books EXCEPT ![d].account = FALSE]
    /\ UNCHANGED <<server, base, named, chosen>>

-----------------------------------------------------------------------------
\* Who has the things of p now: the heir, or the heir of the heir. Two who are each other's heirs pass
\* on to the household.
RECURSIVE Walk(_, _, _)
Walk(b, p, seen) ==
    LET to == IF b.heir[p] = Nobody THEN "home" ELSE b.heir[p] IN
    IF to \notin b.gone \/ ~FollowsHeirs THEN to
    ELSE IF to \in seen THEN "home" ELSE Walk(b, to, seen \cup {to})

Repair(b) == [b EXCEPT !.owner = [d \in Devices |->
    IF b.owner[d] \in b.gone THEN Walk(b, b.owner[d], {b.owner[d]}) ELSE b.owner[d]]]

\* What changed here since the last sync counts, and all else is the server's.
Pick(mine, was, theirs) == IF mine /= was THEN mine ELSE theirs

Merge(mine, was, theirs) ==
    LET bill == [d \in Devices |-> mine.bill[d] \/ theirs.bill[d]] IN
    [gone |-> mine.gone \cup theirs.gone,
     heir |-> [p \in Leavers |-> Pick(mine.heir[p], was.heir[p], theirs.heir[p])],
     owner |-> [d \in Devices |-> Pick(mine.owner[d], was.owner[d], theirs.owner[d])],
     account |-> (mine.account /\ theirs.account) \/ (UsedAccountStays /\ \E d \in Devices : bill[d]),
     bill |-> bill]

Sync(d) ==
    LET waits == books[d] /= base[d]
        news == server /= base[d]
        merged == Merge(books[d], base[d], server)
        repaired == IF waits /\ news /\ MergeRepairs THEN Repair(merged) ELSE merged IN
    /\ waits \/ news
    /\ books' = [books EXCEPT ![d] = repaired]
    /\ server' = IF RepairsAreSent THEN repaired ELSE merged
    /\ base' = [base EXCEPT ![d] = repaired]
    /\ UNCHANGED <<named, chosen>>

Next == \E d \in Devices :
    \/ \E p \in Leavers, to \in Owners : RemovePerson(d, p, to)
    \/ \E p \in People : AddGoal(d, p)
    \/ AddBill(d) \/ RemoveAccount(d) \/ Sync(d)

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
\* Everybody whom the chosen heirs lead to from p.
RECURSIVE Reach(_)
Reach(s) == LET more == s \cup {c[2] : c \in {x \in chosen : x[1] \in s}} IN IF more = s THEN s ELSE Reach(more)
Circle(p) == \E c \in chosen : c[1] \in Reach({p}) /\ c[1] \in Reach({c[2]})

TypeOK == /\ books \in [Devices -> Books] /\ server \in Books /\ base \in [Devices -> Books]
          /\ named \in [Devices -> People \cup {Nobody}] /\ chosen \subseteq (Leavers \X Owners)

\* Before a sync, after it, and on every device.
NoNameLeadsNowhere == \A d \in Devices : \A e \in Devices :
    /\ books[d].owner[e] \notin books[d].gone
    /\ books[d].bill[e] => books[d].account

\* A goal belongs to who it was added for, or to who the removals named, and to the household only when
\* one of them said so.
GoesToTheHeir == \A d \in Devices : \A e \in Devices :
    LET o == books[d].owner[e] IN
    o /= Nobody => o \in Reach({named[e]}) \/ (o = "home" /\ Circle(named[e]))

\* What a device added is not lost, and an account with a bill stays.
NothingIsLost == \A d \in Devices : books[d].owner[d] = Nobody <=> named[d] = Nobody
=============================================================================
