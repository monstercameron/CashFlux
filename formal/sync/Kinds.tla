---- MODULE Kinds ----
(***************************************************************************)
(* The kind of a category that several devices use without having met       *)
(* (categories.KeepKinds, syncengine.repairKinds).                         *)
(*                                                                         *)
(* A category is for spending or for income, and what is in it is of the   *)
(* same kind. A form refuses to turn a category when what names it needs   *)
(* the kind that it has, but it only knows its own device. Each device can *)
(* turn the category, put a new one into it, spend from one of them, and   *)
(* count the category as income. When a device meets the server, each      *)
(* record comes from the side that changed it. Then the repair looks at    *)
(* the category, if its kind was not the same on both sides:               *)
(*  - everything that names it or what is in it fits its kind: it stays;   *)
(*  - everything fits the other kind: it goes back, with what is in it;    *)
(*  - both are needed: nobody can say which one is right, and it stays.    *)
(* After that a new category goes with its place, or gets one of its own   *)
(* when somebody spent from it and the place stays for income.             *)
(*                                                                         *)
(* GiveBack, LookFirst, Along and OwnPlace switch the guards off one at a  *)
(* time.                                                                   *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, TLC

CONSTANTS Devices,
          GiveBack,  \* the category goes back when that fits what names it
          LookFirst, \* but only when its present kind does not
          Along,     \* what is in it gets its kind
          OwnPlace   \* or a place of its own, when somebody spent from it

Main == 0      \* the category itself; the one that device d puts into it is d
Nowhere == -1
None == [kind |-> "none", inside |-> FALSE]
Other(kind) == IF kind = "spending" THEN "income" ELSE "spending"

VARIABLES
    server, \* the household as the devices have sent it: the kind, whether it counts as income, the new categories and what was spent
    own,    \* device -> the household on it
    base,   \* device -> the household when it last met the server
    went,   \* ghost: the new ones that became one for income while nothing was spent from them
    turned, \* ghost: the devices that made the category one for income
    back    \* ghost: somebody made it one for spending again

vars == <<server, own, base, went, turned, back>>

Begin == [kind |-> "spending", counts |-> FALSE, new |-> [d \in Devices |-> None], spent |-> [d \in Devices |-> Nowhere]]
Init ==
    /\ server = Begin /\ own = [d \in Devices |-> Begin] /\ base = own
    /\ went = {} /\ turned = {} /\ back = FALSE

Inside(h) == {Main} \cup {e \in Devices : h.new[e].inside}
KindOf(h, c) == IF c = Main THEN h.kind ELSE h.new[c].kind
Spent(h, all) == \E d \in Devices : h.spent[d] \in all
\* Everything that names the category or what is in it goes together with the kind.
Fits(h, kind) == IF kind = "spending" THEN ~h.counts ELSE ~Spent(h, Inside(h))
All(h, kind) == [h EXCEPT !.kind = kind,
    !.new = [e \in Devices |-> IF h.new[e].inside THEN [kind |-> kind, inside |-> TRUE] ELSE h.new[e]]]
\* The new categories that became one for income between h and now, with nothing in them.
Became(h, now) == {e \in Devices : h.new[e].kind = "spending" /\ now.new[e].kind = "income" /\ ~Spent(now, {e})}

Turn(d) ==
    LET kind == Other(own[d].kind)
        now == All(own[d], kind)
    IN /\ Fits(own[d], kind)
       /\ own' = [own EXCEPT ![d] = now]
       /\ went' = went \cup Became(own[d], now)
       /\ turned' = (IF kind = "income" THEN turned \cup {d} ELSE turned)
       /\ back' = (back \/ kind = "spending")
       /\ UNCHANGED <<server, base>>
Add(d) ==
    /\ own[d].new[d] = None
    /\ own' = [own EXCEPT ![d].new[d] = [kind |-> own[d].kind, inside |-> TRUE]]
    /\ UNCHANGED <<server, base, went, turned, back>>
Spend(d, c) ==
    /\ own[d].spent[d] = Nowhere /\ KindOf(own[d], c) = "spending"
    /\ own' = [own EXCEPT ![d].spent[d] = c]
    /\ UNCHANGED <<server, base, went, turned, back>>
Count(d) ==
    /\ own[d].kind = "income" /\ ~own[d].counts
    /\ own' = [own EXCEPT ![d].counts = TRUE]
    /\ UNCHANGED <<server, base, went, turned, back>>

\* Each record comes from the side that changed it since they last met. A kind has only two values, so when both sides
\* changed it, they agree.
Pick(mine, was, theirs) == IF mine # was THEN mine ELSE theirs
Merged(d) ==
    [kind   |-> Pick(own[d].kind, base[d].kind, server.kind),
     counts |-> Pick(own[d].counts, base[d].counts, server.counts),
     new    |-> [e \in Devices |-> Pick(own[d].new[e], base[d].new[e], server.new[e])],
     spent  |-> [e \in Devices |-> Pick(own[d].spent[e], base[d].spent[e], server.spent[e])]]

Back(d, h) ==
    IF GiveBack /\ own[d].kind # server.kind /\ Fits(h, Other(h.kind)) /\ (LookFirst => ~Fits(h, h.kind))
    THEN All(h, Other(h.kind)) ELSE h
Settled(h) == [h EXCEPT !.new = [e \in Devices |->
    LET now == h.new[e] IN
    IF ~Along \/ ~now.inside \/ now.kind = h.kind THEN now
    ELSE IF OwnPlace /\ h.kind = "income" /\ Spent(h, {e}) THEN [now EXCEPT !.inside = FALSE]
    ELSE [now EXCEPT !.kind = h.kind]]]

Meet(d) ==
    LET h == Settled(Back(d, Merged(d))) IN
    /\ (own[d] # base[d] \/ server # base[d])
    /\ server' = h /\ own' = [own EXCEPT ![d] = h] /\ base' = [base EXCEPT ![d] = h]
    /\ went' = went \cup Became(Merged(d), h)
    /\ UNCHANGED <<turned, back>>

Next == \E d \in Devices :
    \/ Turn(d) \/ Add(d) \/ Count(d) \/ Meet(d)
    \/ \E c \in {Main} \cup {e \in Devices : own[d].new[e] # None} : Spend(d, c)
Spec == Init /\ [][Next]_vars

Books == {server} \cup {own[d] : d \in Devices}

\* A category and what is in it are of one kind, on every device and at any time.
OneKind == \A h \in Books, e \in Devices : h.new[e].inside => h.new[e].kind = h.kind
\* Nothing is spent from a category for income, unless the household counts it as income as well.
SpendingFits == \A h \in Books, d \in Devices :
    h.spent[d] # Nowhere /\ KindOf(h, h.spent[d]) = "income" => h.counts /\ h.spent[d] \in {Main} \cup went
\* What counts as income is for income, unless somebody spent from it.
IncomeFits == \A h \in Books : h.counts /\ h.kind = "spending" => Spent(h, Inside(h))
\* A new category stays in its place, unless the place and what was spent need different kinds.
InItsPlace == \A h \in Books, e \in Devices :
    h.new[e] # None /\ ~h.new[e].inside => h.counts /\ Spent(h, {e})
\* A category that somebody turned stays so when nobody spent from it and nobody turned it again.
StaysTurned == \A d \in turned : ~back /\ own[d].kind = "spending" => \E e \in Devices : own[d].spent[e] # Nowhere
====
