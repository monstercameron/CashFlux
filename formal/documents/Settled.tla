---- MODULE Settled ----
(***************************************************************************)
(* A payment that is pending and gets another amount, such as one with a   *)
(* tip (internal/kernel/documents: court.replaced, court.settles,          *)
(* outcome.giveBack, outcome.bequeath).                                    *)
(*                                                                         *)
(* Three files of a bank come one after the other. Each has the payment    *)
(* with the amount that it had by then, and the amount can change with     *)
(* each. Or the later amount belongs to another payment, and the one that  *)
(* was pending never went through. Nobody but the person knows which. They *)
(* can add the files in any order and take them back in any order, and can *)
(* have typed in the payment before.                                       *)
(*                                                                         *)
(* A payment is in the books once, with the amount that the newest of its  *)
(* files says, whatever the order. What a person typed in has the amount   *)
(* that they typed again when no file has it any more.                     *)
(*                                                                         *)
(* Each guard is a constant:                                               *)
(*   Asks       a line with another amount may be the payment that is      *)
(*              there, and a person says so                                *)
(*   Unasked    never without the person: the review does not decide it    *)
(*   Newest     an older file does not change the amount                   *)
(*   GivesBack  a file that goes takes its amount along                    *)
(*   Passes     the newest file that is left is then the one that gave it, *)
(*              and knows what was there before                            *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS Asks, Unasked, Newest, GivesBack, Passes

F == 1..3 \* the files, the oldest first
Amounts == 1..3
None == 0

VARIABLES
    says,   \* file -> the amount it has
    same,   \* whether all amounts are those of one payment
    typed,  \* the amount that a person had typed in, or None
    has,    \* file -> the payment that its line is, or None. A payment is named by its first amount.
    amount, \* payment -> its amount in the books, or None
    note,   \* file -> the amount that a payment had before the file gave it its own, or None
    owner,  \* payment -> the file whose import it is in, or None
    gone    \* the files that were taken back: they do not come again

vars == <<says, same, typed, has, amount, note, owner, gone>>

\* Without a payment that was typed in the first file books it. With one, a person has the oldest amount.
Init ==
    /\ says \in {s \in [F -> Amounts] : s[1] = 1 /\ \A f \in 1..2 : s[f + 1] \in {s[f], s[f] + 1}}
    /\ same \in BOOLEAN
    /\ typed \in {None, 1}
    /\ has = [f \in F |-> None]
    /\ amount = [p \in Amounts |-> IF p = typed THEN p ELSE None]
    /\ note = [f \in F |-> None]
    /\ owner = [p \in Amounts |-> None]
    /\ gone = {}

With(p) == {f \in F : has[f] = p}
Last(files) == CHOOSE f \in files : \A g \in files : g <= f
There == {p \in Amounts : amount[p] # None}

\* The payment that the line is without a question: another file has it with the same amount, or it is typed in so.
Known(f) == {p \in There : amount[p] = says[f] \/ \E g \in With(p) : says[g] = says[f]}

Here(f, p, new) ==
    /\ has' = [has EXCEPT ![f] = p]
    /\ amount' = [amount EXCEPT ![p] = new]
    /\ note' = [note EXCEPT ![f] = IF new = amount[p] THEN None ELSE amount[p]]
    /\ UNCHANGED owner

Book(f) ==
    /\ has' = [has EXCEPT ![f] = says[f]]
    /\ amount' = [amount EXCEPT ![says[f]] = says[f]]
    /\ owner' = [owner EXCEPT ![says[f]] = f]
    /\ UNCHANGED note

\* Only what another file has can be asked about. A payment that was typed in is not, when no file has it.
Asked == {p \in There : Asks /\ With(p) # {}}

Add(f) ==
    /\ has[f] = None /\ f \notin gone
    /\ IF Known(f) # {}
       THEN \E p \in Known(f) : Here(f, p, amount[p])
       ELSE IF Asked # {} /\ (same \/ ~Unasked)
       THEN \E p \in Asked :
            Here(f, p, IF Newest /\ \E g \in With(p) : g > f THEN amount[p] ELSE says[f])
       ELSE Book(f)
    /\ UNCHANGED <<says, same, typed, gone>>

\* A payment that the file booked passes to one of the others that have it, or goes.
TakeBack(f) ==
    LET p == has[f]
        others == With(p) \ {f}
        gave == note[f] # None \/ owner[p] = f
        takes == GivesBack /\ gave /\ amount[p] = says[f]
        next == Last(others)
        noted == [g \in F |->
            IF g = f THEN None
            ELSE IF Passes /\ takes /\ others # {} /\ g = next /\ owner[p] # g /\ note[g] = None
            THEN IF note[f] # None THEN note[f] ELSE says[g]
            ELSE IF Passes /\ g \in others /\ note[f] # None /\ note[g] = says[f] THEN note[f]
            ELSE note[g]]
    IN
    /\ p # None
    /\ has' = [has EXCEPT ![f] = None]
    /\ gone' = gone \cup {f}
    /\ amount' = [amount EXCEPT ![p] =
        IF others = {} /\ owner[p] = f THEN None
        ELSE IF ~takes THEN @
        ELSE IF others # {} THEN says[next]
        ELSE note[f]]
    /\ IF owner[p] = f /\ others # {}
       THEN \E heir \in others : owner' = [owner EXCEPT ![p] = heir] /\ note' = [noted EXCEPT ![heir] = None]
       ELSE owner' = [owner EXCEPT ![p] = IF @ = f THEN None ELSE @] /\ note' = noted
    /\ UNCHANGED <<says, same, typed>>

Next == \E f \in F : Add(f) \/ TakeBack(f)
Spec == Init /\ [][Next]_vars

----
Added == {f \in F : has[f] # None}

\* One payment is in the books once.
\* A payment that was typed in, and that no file has under its amount, is for Duplicates.
Once == same /\ typed = None => Cardinality(There) <= 1

\* Two payments are never made one.
Apart == ~same => \A f, g \in Added : has[f] = has[g] => says[f] = says[g]

\* The newest file that is there has the last word.
LastWord == \A p \in There : With(p) # {} => amount[p] = says[Last(With(p))]

\* What a person typed in is there again as it was.
AsTyped == typed # None /\ With(typed) = {} => amount[typed] = typed
====
