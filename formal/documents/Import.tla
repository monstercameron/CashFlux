---- MODULE Import ----
(***************************************************************************)
(* Importing files and taking an import back                               *)
(* (internal/kernel/documents).                                            *)
(*                                                                         *)
(* Files of a bank overlap: the same payment is a line in two of them.     *)
(* Reading compares every line with what is there. A person answers what   *)
(* the comparison leaves open, and adding books the lines that are new in  *)
(* one commit. Between any two steps somebody types a payment in by hand,  *)
(* gives an entry another name, changes its day or amount, or deletes it,  *)
(* and another file is added or taken back. An import can also be undone   *)
(* on the page Activity, at once or long after. Then its review is open    *)
(* again, and what another file has stays all the same.                    *)
(*                                                                         *)
(* What a file's line became is remembered: the entry it was booked as, or *)
(* was found to be. So a changed or deleted entry is still recognized.     *)
(* The two files are in different formats, which name a line differently.  *)
(* So when two devices each add one of them before they hear of each       *)
(* other, a payment of both files is there twice, until a person joins the *)
(* two in Duplicates.                                                      *)
(*                                                                         *)
(* Each guard is a constant:                                               *)
(*   Remember    lines are looked up in what earlier imports made of them  *)
(*   AnyFormat   and in those of files in another format as well           *)
(*   KeepFound   taking back forgets only entries it removes               *)
(*   SameIDs     the id of an entry follows from its line, so two devices  *)
(*               that add the same review book the same entries             *)
(*   CheckNeed   adding is refused while a line needs an answer            *)
(*   CheckSeen   adding is refused when a line would be decided otherwise  *)
(*   HandOver    an entry that another import also has passes to it        *)
(*   JoinedToo   also when the other import had booked it itself, and the  *)
(*               two entries were joined                                   *)
(*   GoneAgain   an Undo deletes an entry again that a person had deleted  *)
(*               before the import brought it, whatever file has it        *)
(*   OnlyOwn     taking back removes the entries of that import, instead   *)
(*               of putting back a copy of everything                      *)
(***************************************************************************)
EXTENDS Integers, FiniteSets

CONSTANTS Remember, AnyFormat, KeepFound, SameIDs, CheckNeed, CheckSeen, HandOver, JoinedToo, GoneAgain, OnlyOwn

Files == {"June", "summer"}
Payments == {"rent", "coffee"}
Lines(f) == IF f = "June" THEN Payments ELSE {"coffee"}

Nothing == <<"none", "none">>
Booked(p) == <<"file", p>>
Second(p) == <<"file again", p>>
Typed(p) == <<"hand", p>>

VARIABLES
    ledger,    \* entries: the id, the payment it stands for, and how much of it still looks like that
    state,     \* file -> "new", "open", "done" or "back"
    line,      \* file -> payment -> what the line becomes, and the entry it is
    known,     \* file -> payment -> the ids that its line became
    copy,      \* file -> the ledger before it was added, for a model without OnlyOwn
    apart,     \* ghost: payments that two devices booked from two files, and nobody joined
    deleted,   \* ghost: payments whose entry a person deleted
    last,      \* ghost: the file that was just added, and the ledger before that
    hurt       \* ghost: taking back removed something else, or an Undo at once did not bring back what was there

vars == <<ledger, state, line, known, copy, apart, deleted, last, hurt>>

Never == [file |-> "none", ledger |-> {}]

Is(what, id) == [what |-> what, id |-> id]
Entry(id) == {e \in ledger : e.id = id}
There(id) == Entry(id) # {}

\* What earlier files say about a payment. A file always knows its own format.
KnownTo(f, p) == IF AnyFormat THEN UNION {known[g][p] : g \in Files} ELSE known[f][p]

\* What a comparison makes of a line. What is there comes before what was deleted: somebody may have
\* deleted the entry of the file and typed the payment in again. Two entries for one payment are only there
\* until somebody joins them, and either of them is right then.
Judge(f, p) ==
    LET mine == {id \in KnownTo(f, p) : There(id)}
        same == {e \in ledger : e.payment = p /\ e.looks = "same"}
        near == {e \in ledger : e.payment = p /\ e.looks = "renamed"}
    IN IF Remember /\ mine # {} THEN Is("here", CHOOSE id \in mine : TRUE)
       ELSE IF same # {} THEN Is("here", (CHOOSE e \in same : TRUE).id)
       ELSE IF near # {} THEN Is("same?", (CHOOSE e \in near : TRUE).id)
       ELSE IF Remember /\ KnownTo(f, p) # {} THEN Is("deleted?", Nothing)
       ELSE Is("add", Nothing)

Open(l) == l.what \in {"same?", "deleted?"}

\* Whether what was decided still follows from what is there.
Current(f, p, l) ==
    CASE l.what = "add"       -> Judge(f, p).what = "add"
      [] l.what = "add again" -> Judge(f, p).what = "deleted?"
      [] l.what = "here"      -> There(l.id)
      [] l.what = "left out"  -> TRUE
      [] OTHER                -> Judge(f, p) = l

Init ==
    /\ ledger = {}
    /\ state = [f \in Files |-> "new"]
    /\ line = [f \in Files |-> [p \in Lines(f) |-> Is("add", Nothing)]]
    /\ known = [f \in Files |-> [p \in Payments |-> {}]]
    /\ copy = [f \in Files |-> {}]
    /\ apart = {}
    /\ deleted = {}
    /\ last = Never
    /\ hurt = FALSE

Read(f) ==
    /\ state[f] \in {"new", "back"}
    /\ state' = [state EXCEPT ![f] = "open"]
    /\ line' = [line EXCEPT ![f] = [p \in Lines(f) |-> Judge(f, p)]]
    /\ UNCHANGED <<ledger, known, copy, apart, deleted, last, hurt>>

\* The lines are compared again after something changed. Answers that still hold stay.
Compare(f) ==
    /\ state[f] = "open"
    /\ \E p \in Lines(f) : ~Current(f, p, line[f][p])
    /\ line' = [line EXCEPT ![f] = [p \in Lines(f) |-> IF Current(f, p, @[p]) THEN @[p] ELSE Judge(f, p)]]
    /\ UNCHANGED <<ledger, state, known, copy, apart, deleted, last, hurt>>

\* A person answers, and knows what is true.
Answer(f, p) ==
    /\ state[f] = "open"
    /\ \/ /\ line[f][p].what = "same?"
          /\ There(line[f][p].id)
          /\ line' = [line EXCEPT ![f][p] = Is("here", @.id)]
       \/ /\ line[f][p].what = "deleted?"
          /\ \E what \in {"left out", "add again"} : line' = [line EXCEPT ![f][p] = Is(what, Nothing)]
    /\ UNCHANGED <<ledger, state, known, copy, apart, deleted, last, hurt>>

\* Without the check, a line that needs an answer is added all the same, as it used to be.
Adds(l) == l.what \in {"add", "add again"} \/ Open(l)

\* devices is 2 when two devices add the same review before they hear of each other.
Add(f, devices) ==
    LET new == {p \in Lines(f) : Adds(line[f][p])}
        ids(p) == IF devices = 2 /\ ~SameIDs THEN {Booked(p), Second(p)} ELSE {Booked(p)}
        entries == {[id |-> id, payment |-> p, looks |-> "same"] : id \in UNION {ids(q) : q \in new}, p \in new}
    IN
    /\ state[f] = "open"
    /\ CheckNeed => \A p \in Lines(f) : ~Open(line[f][p])
    /\ CheckSeen => \A p \in Lines(f) : Current(f, p, line[f][p])
    /\ ledger' = {e \in ledger : e.id \notin UNION {ids(p) : p \in new}} \cup {e \in entries : e.id[2] = e.payment}
    /\ state' = [state EXCEPT ![f] = "done"]
    /\ line' = [line EXCEPT ![f] = [p \in Lines(f) |-> 
         IF p \in new THEN Is(IF @[p].what = "add again" THEN "add again" ELSE "add", Booked(p)) ELSE @[p]]]
    /\ known' = [known EXCEPT ![f] = [p \in Payments |->
         IF p \in new THEN @[p] \cup {Booked(p)}
         ELSE IF p \in Lines(f) /\ line[f][p].what = "here" THEN @[p] \cup {line[f][p].id}
         ELSE @[p]]]
    /\ copy' = IF OnlyOwn THEN copy ELSE [copy EXCEPT ![f] = ledger]
    /\ deleted' = deleted \ new
    /\ last' = [file |-> f, ledger |-> ledger]
    /\ UNCHANGED <<apart, hurt>>

\* Two devices each add one of the files. Neither has heard of the other, and both book what the files share.
AddApart ==
    LET shared == Lines("June") \cap Lines("summer")
        id(f, p) == IF f = "summer" THEN Second(p) ELSE Booked(p)
    IN
    /\ \A f \in Files : state[f] = "open" /\ \A p \in Lines(f) : line[f][p].what = "add" /\ Current(f, p, line[f][p])
    /\ ledger' = ledger \cup UNION {{[id |-> id(f, p), payment |-> p, looks |-> "same"] : p \in Lines(f)} : f \in Files}
    /\ state' = [f \in Files |-> "done"]
    /\ line' = [f \in Files |-> [p \in Lines(f) |-> Is("add", id(f, p))]]
    /\ known' = [f \in Files |-> [p \in Payments |-> known[f][p] \cup (IF p \in Lines(f) THEN {id(f, p)} ELSE {})]]
    /\ copy' = IF OnlyOwn THEN copy ELSE [f \in Files |-> ledger]
    /\ apart' = apart \cup shared
    /\ deleted' = deleted \ UNION {Lines(f) : f \in Files}
    /\ last' = Never
    /\ UNCHANGED hurt

\* A person joins the two entries of a payment. What pointed at the one that goes points at the other one.
Join(p) ==
    \E stays, goes \in {e \in ledger : e.payment = p} :
        LET now(id) == IF id = goes.id THEN stays.id ELSE id IN
        /\ stays # goes
        /\ ledger' = ledger \ {goes}
        /\ line' = [f \in Files |-> [q \in Lines(f) |-> [line[f][q] EXCEPT !.id = now(@)]]]
        /\ known' = [f \in Files |-> [q \in Payments |-> {now(id) : id \in known[f][q]}]]
        /\ apart' = apart \ {p}
        /\ last' = Never
        /\ UNCHANGED <<state, copy, deleted, hurt>>

\* What ends with an import. passed are the payments whose entry another import has as well, and stay are those
\* that a person wants to keep.
Others(f, p) == {g \in Files \ {f} : /\ state[g] = "done" /\ p \in Lines(g) /\ line[g][p].id = line[f][p].id
                                     /\ (JoinedToo \/ line[g][p].what = "here")}
Own(f) == {p \in Lines(f) : line[f][p].what \in {"add", "add again"} /\ There(line[f][p].id)}

Leaves(f, passed, stay, undo) ==
    LET id(p) == line[f][p].id
        gone == Own(f) \ (passed \cup stay)
        heir(p) == CHOOSE g \in Others(f, p) : TRUE
    IN
    /\ state[f] = "done"
    /\ ledger' = IF OnlyOwn THEN {e \in ledger : e.id \notin {id(p) : p \in gone}} ELSE copy[f]
    /\ line' = [g \in Files |-> [p \in Lines(g) |->
         IF p \in passed /\ heir(p) = g THEN Is("add", id(p)) ELSE line[g][p]]]
    /\ known' = [g \in Files |-> [p \in Payments |->
         IF undo /\ p \in gone /\ line[f][p].what = "add again" THEN known[g][p] \* it is a deleted one again
         ELSE IF p \in gone THEN known[g][p] \ {id(p)}
         ELSE IF ~KeepFound /\ p \in Lines(f) THEN {}
         ELSE known[g][p]]]
    \* What a person had deleted before this import brought it back is deleted again.
    /\ deleted' = deleted \cup {p \in gone : line[f][p].what = "add again"}
    /\ hurt' = (hurt \/ (\E e \in ledger \ ledger' : e.id \notin {id(p) : p \in Own(f)})
                    \/ (undo /\ last.file = f /\ ledger' # last.ledger))
    /\ last' = Never
    /\ UNCHANGED <<copy, apart>>

Changed(f) == {p \in Own(f) : \E e \in Entry(line[f][p].id) : e.looks # "same"}

\* The entries that were changed since can be kept.
TakeBack(f, keepChanged) ==
    /\ Leaves(f, IF HandOver THEN {p \in Own(f) : Others(f, p) # {}} ELSE {}, IF keepChanged THEN Changed(f) ELSE {}, FALSE)
    /\ state' = [state EXCEPT ![f] = "back"]

\* The Undo of Activity. What another import had passed on and a person changed since stays as well.
Undo(f) ==
    /\ \E keepChanged \in BOOLEAN :
         Leaves(f, IF HandOver THEN {p \in Own(f) : Others(f, p) # {} /\ (GoneAgain => line[f][p].what # "add again")} ELSE {},
                IF keepChanged THEN Changed(f) ELSE {}, TRUE)
    /\ state' = [state EXCEPT ![f] = "open"]

\* Somebody types in what they do not see. They may call it something else than the bank does.
Type(p, looks) ==
    /\ \A e \in ledger : e.payment # p
    /\ ledger' = ledger \cup {[id |-> Typed(p), payment |-> p, looks |-> looks]}
    /\ deleted' = deleted \ {p}
    /\ last' = Never
    /\ UNCHANGED <<state, line, known, copy, apart, hurt>>

\* An entry gets another name or, once a file has confirmed it, another day or amount.
Change(e, looks) ==
    /\ e.looks # looks
    /\ looks = "changed" => \E f \in Files : e.id \in known[f][e.payment]
    /\ ledger' = (ledger \ {e}) \cup {[e EXCEPT !.looks = looks]}
    /\ last' = Never
    /\ UNCHANGED <<state, line, known, copy, apart, deleted, hurt>>

Delete(e) ==
    /\ ledger' = ledger \ {e}
    /\ deleted' = deleted \cup {e.payment}
    /\ last' = Never
    /\ UNCHANGED <<state, line, known, copy, apart, hurt>>

Next ==
    \/ \E f \in Files :
         \/ Read(f) \/ Compare(f)
         \/ \E p \in Lines(f) : Answer(f, p)
         \/ \E devices \in {1, 2} : Add(f, devices)
         \/ Undo(f)
         \/ \E keepChanged \in BOOLEAN : TakeBack(f, keepChanged)
    \/ AddApart
    \/ \E p \in Payments : Join(p)
    \/ \E p \in Payments, looks \in {"same", "renamed"} : Type(p, looks)
    \/ \E e \in ledger : Delete(e) \/ \E looks \in {"renamed", "changed"} : Change(e, looks)

Spec == Init /\ [][Next]_vars

----
\* No payment is there twice, unless two devices booked it and Duplicates still asks.
NeverTwice == \A p \in Payments : Cardinality({e \in ledger : e.payment = p}) <= IF p \in apart THEN 2 ELSE 1

\* A line of an added file is there, or a person left it out or deleted it.
NeverSilent == \A f \in Files : state[f] = "done" => \A p \in Lines(f) :
    \/ line[f][p].what = "left out"
    \/ p \in deleted
    \/ \E e \in ledger : e.payment = p

\* Taking an import back removes nothing else, and an Undo at once brings back what was there.
OneStepBack == ~hurt
====
