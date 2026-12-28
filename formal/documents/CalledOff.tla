---- MODULE CalledOff ----
(***************************************************************************)
(* Lines that the bank itself calls off, such as a declined payment        *)
(* (internal/kernel/documents: court.calledOff, imported.keys, trace).     *)
(*                                                                         *)
(* A card is declined, and the same payment goes through a minute later.   *)
(* Two files of the bank overlap: each has one of the two lines or both,   *)
(* in any order, and the lines differ in nothing but the word of the bank. *)
(* The payment that went through is booked once. The other one is booked   *)
(* only when a person says so.                                             *)
(*                                                                         *)
(* Each guard is a constant:                                               *)
(*   LeaveOut   a line that was called off starts out as left out          *)
(*   OwnName    it has a name of its own, so that what became of it says   *)
(*              nothing about the payment that looks the same              *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS LeaveOut, OwnName

Files == {"first", "second"}
Contents == {<<"declined">>, <<"done">>, <<"declined", "done">>, <<"done", "declined">>}

VARIABLES
    has,      \* file -> its lines
    state,    \* file -> "new", "open" or "added"
    line,     \* file -> number of a line -> what it becomes
    known,    \* the names of lines that were booked, and of those that were left out
    ledger,   \* what is booked, by the word of the bank
    asked     \* a person wanted the declined one all the same

vars == <<has, state, line, known, ledger, asked>>

\* Equal lines of one file are counted: the second one has another name.
Name(f, i) ==
    IF OwnName THEN <<has[f][i], 1>> ELSE <<"line", i>>

Judge(f, i) ==
    IF Name(f, i) \in known.booked THEN "here"
    ELSE IF LeaveOut /\ has[f][i] = "declined" THEN "left out"
    ELSE IF Name(f, i) \in known.left THEN "left out"
    ELSE "add"

Init ==
    /\ has \in [Files -> Contents]
    /\ state = [f \in Files |-> "new"]
    /\ line = [f \in Files |-> <<>>]
    /\ known = [booked |-> {}, left |-> {}]
    /\ ledger = [w \in {"declined", "done"} |-> 0]
    /\ asked = FALSE

Read(f) ==
    /\ state[f] = "new"
    /\ state' = [state EXCEPT ![f] = "open"]
    /\ line' = [line EXCEPT ![f] = [i \in DOMAIN has[f] |-> Judge(f, i)]]
    /\ UNCHANGED <<has, known, ledger, asked>>

\* The other file was added since.
Compare(f) ==
    /\ state[f] = "open"
    /\ \E i \in DOMAIN has[f] : line[f][i] = "add" /\ Judge(f, i) = "here"
    /\ line' = [line EXCEPT ![f] = [i \in DOMAIN has[f] |-> Judge(f, i)]]
    /\ UNCHANGED <<has, state, known, ledger, asked>>

\* "Add it anyway".
Anyway(f, i) ==
    /\ state[f] = "open"
    /\ has[f][i] = "declined"
    /\ line[f][i] = "left out"
    /\ line' = [line EXCEPT ![f][i] = "add"]
    /\ asked' = TRUE
    /\ UNCHANGED <<has, state, known, ledger>>

Add(f) ==
    LET becomes(what) == {i \in DOMAIN has[f] : line[f][i] = what} IN
    /\ state[f] = "open"
    /\ \A i \in becomes("add") : Name(f, i) \notin known.booked \* else it is compared again
    /\ state' = [state EXCEPT ![f] = "added"]
    /\ known' = [booked |-> known.booked \cup {Name(f, i) : i \in becomes("add") \cup becomes("here")},
                 left |-> known.left \cup {Name(f, i) : i \in becomes("left out")}]
    /\ ledger' = [w \in DOMAIN ledger |-> ledger[w] + Cardinality({i \in becomes("add") : has[f][i] = w})]
    /\ UNCHANGED <<has, line, asked>>

Next == \E f \in Files : Read(f) \/ Compare(f) \/ Add(f) \/ \E i \in DOMAIN has[f] : Anyway(f, i)

Spec == Init /\ [][Next]_vars

----
\* What went through is there as soon as a file with it was added, and once.
NeverMissing ==
    (\E f \in Files : state[f] = "added" /\ \E i \in DOMAIN has[f] : has[f][i] = "done") => ledger["done"] >= 1

NeverTwice == ledger["done"] <= 1

\* What the bank called off is booked only when a person says so.
OnlyWhenAsked == ledger["declined"] > 0 => asked
====
