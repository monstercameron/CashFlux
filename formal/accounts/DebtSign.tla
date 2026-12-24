---- MODULE DebtSign ----
(***************************************************************************)
(* Converting a debt that stores what is owed as a positive number         *)
(* (internal/debtsign, and debts.go in internal/kernel/accounts).          *)
(*                                                                         *)
(* Two devices hold the same debt. Until it is converted, a transfer is    *)
(* booked as the account stores it, a typed charge as money out, and a     *)
(* correction makes the balance right. Afterwards every charge is          *)
(* negative. Entries are made on either device before and after it         *)
(* converts, and the devices exchange records in any order. Records merge  *)
(* one by one: where both have changed one, either copy can win. The app   *)
(* can stop between any two steps and goes on from what is saved.          *)
(*                                                                         *)
(* CheckCopy keeps a device from converting before the original is stored. *)
(* UseMarks reads on every record whether it was converted. MarkNew marks  *)
(* what is written on a converted debt. MakeUpLater lets a correction also *)
(* make up for an entry that arrives after it was converted. OneCommit     *)
(* writes the account and its entries together.                            *)
(***************************************************************************)
EXTENDS Integers

CONSTANTS Devices, CheckCopy, UseMarks, MarkNew, MakeUpLater, OneCommit

Old == {"transfer", "typed", "correction"}
New == {"later"}
Entries == Old \cup New

\* What each entry of a charge of 1 looks like when it is made. The correction is any amount.
Made == [transfer |-> 1, typed |-> -1, correction |-> 3, later |-> -1]
Absent == [amount |-> 0, mark |-> "absent", covers |-> FALSE]

VARIABLES
    account,   \* device -> "old" while the debt is stored as positive, then "new"
    entry,     \* device -> entry -> record
    copy,      \* device -> the original household is stored
    settled,   \* device -> nothing came in since it converted
    written,   \* the entries that were made, each on one device
    unsafe,    \* ghost: a device converted without a copy
    half       \* ghost: a device could stop with a debt that is converted in part

vars == <<account, entry, copy, settled, written, unsafe, half>>

Init ==
    /\ account = [d \in Devices |-> "old"]
    /\ entry = [d \in Devices |-> [e \in Entries |-> Absent]]
    /\ copy = [d \in Devices |-> FALSE]
    /\ settled = [d \in Devices |-> FALSE]
    /\ written = {}
    /\ unsafe = FALSE
    /\ half = FALSE

Has(d, e) == entry[d][e].mark /= "absent"

Write(d, e) ==
    /\ e \notin written
    /\ account[d] = IF e \in Old THEN "old" ELSE "new"
    /\ written' = written \cup {e}
    /\ entry' = [entry EXCEPT ![d][e] =
        [amount |-> Made[e], mark |-> IF e \in New /\ MarkNew THEN "new" ELSE "none", covers |-> FALSE]]
    /\ UNCHANGED <<account, copy, settled, unsafe, half>>

SaveCopy(d) ==
    /\ ~copy[d]
    /\ copy' = [copy EXCEPT ![d] = TRUE]
    /\ UNCHANGED <<account, entry, settled, written, unsafe, half>>

Unread(d, e) == Has(d, e) /\ (~UseMarks \/ entry[d][e].mark = "none")

Turn(d, e) == IF Unread(d, e) THEN [entry[d][e] EXCEPT !.amount = -@, !.mark = "turned"] ELSE entry[d][e]
Keep(d, e) == IF Unread(d, e) THEN [entry[d][e] EXCEPT !.mark = "kept"] ELSE entry[d][e]

\* The correction absorbs what the typed charge before it had wrong: twice its amount.
Correct(d) ==
    LET c == Turn(d, "correction") IN
    IF Has(d, "correction") /\ Has(d, "typed") /\ ~c.covers /\ (MakeUpLater \/ Unread(d, "correction"))
    THEN [c EXCEPT !.amount = @ - 2 * entry[d]["typed"].amount, !.covers = TRUE]
    ELSE c

Rewritten(d) == [e \in Entries |->
    CASE e = "typed" -> Keep(d, e)
      [] e = "correction" -> Correct(d)
      [] OTHER -> Turn(d, e)]

Convert(d) ==
    /\ CheckCopy => copy[d]
    /\ OneCommit \/ account[d] = "new"
    /\ account' = [account EXCEPT ![d] = "new"]
    /\ entry' = [entry EXCEPT ![d] = Rewritten(d)]
    /\ settled' = [settled EXCEPT ![d] = TRUE]
    /\ unsafe' = (unsafe \/ ~copy[d])
    /\ UNCHANGED <<copy, written, half>>

\* Without OneCommit the account is saved first, and its entries with the next step.
ConvertAccount(d) ==
    /\ ~OneCommit
    /\ CheckCopy => copy[d]
    /\ account[d] = "old"
    /\ account' = [account EXCEPT ![d] = "new"]
    /\ half' = (half \/ \E e \in Entries : Unread(d, e))
    /\ UNCHANGED <<entry, copy, settled, written, unsafe>>

Sync(d, from) ==
    /\ d /= from
    /\ \E won \in SUBSET Entries, accountWon \in BOOLEAN :
        /\ account' = [account EXCEPT ![d] = IF accountWon THEN account[from] ELSE @]
        /\ entry' = [entry EXCEPT ![d] = [e \in Entries |->
            IF Has(from, e) /\ (e \in won \/ ~Has(d, e)) THEN entry[from][e] ELSE entry[d][e]]]
    /\ settled' = [settled EXCEPT ![d] = FALSE]
    /\ UNCHANGED <<copy, written, unsafe, half>>

Next == \E d \in Devices :
    \/ \E e \in Entries : Write(d, e)
    \/ SaveCopy(d) \/ Convert(d) \/ ConvertAccount(d)
    \/ \E from \in Devices : Sync(d, from)

Spec == Init /\ [][Next]_vars

----
Right(d, e) == IF e = "correction" THEN -Made[e] + (IF Has(d, "typed") THEN 2 ELSE 0) ELSE -1

\* However often and in whatever order: a device that converted last has what one conversion gives.
SameAsOnce == \A d \in Devices : settled[d] =>
    account[d] = "new" /\ \A e \in Entries : Has(d, e) => entry[d][e].amount = Right(d, e)

CopyFirst == ~unsafe

AllOrNothing == ~half
====
