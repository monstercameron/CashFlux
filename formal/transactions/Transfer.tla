---- MODULE Transfer ----
(***************************************************************************)
(* The two sides of a transfer (transfer.go, save.go and remove.go in      *)
(* internal/kernel/transactions).                                          *)
(*                                                                         *)
(* A transfer is two transactions that name each other. People look at     *)
(* transactions on several pages at once, and later join two of them, end  *)
(* the transfer, change its amount or delete it, from either side. What    *)
(* they looked at may have changed in between.                             *)
(*                                                                         *)
(* CheckSeen refuses a command on a transaction that is not as it was      *)
(* shown. CheckFree joins only transactions that are in no transfer.       *)
(* BothSides applies a change of one side to the other in the same commit. *)
(***************************************************************************)
EXTENDS Integers

CONSTANTS Transactions, Pages, None, CheckSeen, CheckFree, BothSides

Amounts == {1, 2}

VARIABLES
    book,    \* transaction -> its record, with version 0 when it is deleted
    page,    \* page -> transaction -> the version it shows, or 0
    changes, \* how often anything was saved, to end the search
    blind    \* ghost: a command changed something that nobody had been shown

vars == <<book, page, changes, blind>>

Init ==
    /\ book = [t \in Transactions |-> [other |-> None, size |-> 1, version |-> 1]]
    /\ page = [p \in Pages |-> [t \in Transactions |-> 0]]
    /\ changes = 0
    /\ blind = FALSE

There(t) == book[t].version > 0
Paired(t) == book[t].other /= None

Look(p) ==
    /\ page' = [page EXCEPT ![p] = [t \in Transactions |-> book[t].version]]
    /\ UNCHANGED <<book, changes, blind>>

\* The command of a page on what it shows of t.
May(p, t) == page[p][t] > 0 /\ There(t) /\ (CheckSeen => page[p][t] = book[t].version)

Save(p, asked, next) ==
    /\ book' = [t \in Transactions |->
        IF next[t] = book[t] THEN book[t]
        ELSE [next[t] EXCEPT !.version = IF @ = 0 THEN 0 ELSE changes + 2]]
    /\ changes' = changes + 1
    /\ blind' = (blind \/ \E t \in asked : page[p][t] /= book[t].version)
    /\ UNCHANGED page

Join(p, t, u) ==
    /\ t /= u /\ May(p, t) /\ May(p, u)
    /\ CheckFree => ~Paired(t) /\ ~Paired(u)
    /\ book[t].size = book[u].size
    /\ Save(p, {t, u}, [book EXCEPT ![t].other = u, ![u].other = t])

\* What a change of t is applied to.
Sides(t) == {t} \cup (IF BothSides /\ Paired(t) THEN {book[t].other} ELSE {})

End(p, t) ==
    /\ May(p, t) /\ Paired(t)
    /\ Save(p, {t}, [s \in Transactions |-> IF s \in Sides(t) THEN [book[s] EXCEPT !.other = None] ELSE book[s]])

Edit(p, t, size) ==
    /\ May(p, t) /\ size /= book[t].size
    /\ Save(p, {t}, [s \in Transactions |-> IF s \in Sides(t) THEN [book[s] EXCEPT !.size = size] ELSE book[s]])

Remove(p, t) ==
    /\ May(p, t)
    /\ Save(p, {t}, [s \in Transactions |-> IF s \in Sides(t) THEN [other |-> None, size |-> 1, version |-> 0] ELSE book[s]])

Next ==
    \/ \E p \in Pages : Look(p)
    \/ /\ changes < 5
       /\ \E p \in Pages, t \in Transactions :
            \/ \E u \in Transactions : Join(p, t, u)
            \/ \E size \in Amounts : Edit(p, t, size)
            \/ End(p, t) \/ Remove(p, t)

Spec == Init /\ [][Next]_vars

----
\* Money that leaves one account arrives at the other: each side names the other, with the same amount.
Balanced == \A t \in Transactions : There(t) /\ Paired(t) =>
    LET u == book[t].other IN There(u) /\ book[u].other = t /\ book[u].size = book[t].size

\* Nobody changes what they have not seen.
Seen == ~blind
====
