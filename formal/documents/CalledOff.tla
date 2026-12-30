---- MODULE CalledOff ----
(***************************************************************************)
(* Lines that the bank itself calls off (internal/kernel/documents:        *)
(* court.calledOff, imported.keys, trace), and the payments behind them    *)
(* that are in the books (court.takenBack, tookBack.leave).                *)
(*                                                                         *)
(* A card is declined, and the same payment goes through a minute later.   *)
(* Or a payment is booked while it is pending, and the next file says that *)
(* the bank took it back. Two files overlap, and their lines differ in     *)
(* nothing but the word of the bank. A person can add either file first,   *)
(* and can type in or delete a payment that looks the same at any time.    *)
(*                                                                         *)
(* What went through is booked once. What was declined is booked only when *)
(* a person says so. What was taken back is named when it is certain which *)
(* payment it is, and leaves the books only when a person says so. When    *)
(* the newer file came first, the older one does not book what the newer   *)
(* one calls off, unless a person says so.                                 *)
(*                                                                         *)
(* Each guard is a constant:                                               *)
(*   LeaveOut   a line that was called off starts out as left out          *)
(*   OwnName    it has a name of its own, so that what became of it says   *)
(*              nothing about the payment that looks the same              *)
(*   Says       the review says when a payment behind such a line is there *)
(*   OnlyOne    it names one only when no other can be meant               *)
(*   NotTaken   what is another line of the file is not meant              *)
(*   NotLater   nor is what came with or after the first file that had the *)
(*              called off line: that went through when it was tried again *)
(*   Unticked   the payment stays unless a person says that it goes        *)
(*   LookAgain  and that holds for the payment that was named              *)
(*   AskOlder   a payment that another file calls off is asked about       *)
(*              (court.isDenied), unless this file calls it off as well    *)
(***************************************************************************)
EXTENDS Integers, Sequences, FiniteSets

CONSTANTS LeaveOut, OwnName, Says, OnlyOne, NotTaken, NotLater, Unticked, LookAgain, AskOlder

F == {"older", "newer"}

\* A line is about the payment that was declined or about the one that was tried again. That one is booked, and
\* taken back later or not.
Declined == [of |-> "declined", off |-> TRUE]
Booked == [of |-> "paid", off |-> FALSE]
Back == [of |-> "paid", off |-> TRUE]
Contents ==
    {<<l>> : l \in {Declined, Booked, Back}} \cup {<<Declined, l>> : l \in {Booked, Back}}
        \cup {<<l, Declined>> : l \in {Booked, Back}}

Has(file, l) == \E i \in DOMAIN file : file[i] = l

\* A bank does not book again what it took back. Two pairs of files are left out, because nothing in them tells a
\* payment that was declined before from the same one that was taken back. In the first a payment is named that went
\* through, and in the second none, and a person has to know better.
Stories == {has \in [F -> Contents] :
    /\ ~(Has(has["older"], Back) /\ Has(has["newer"], Booked))
    /\ ~(has["older"] = <<Booked>> /\ has["newer"] = <<Declined>>)
    /\ ~(Has(has["older"], Declined) /\ Has(has["older"], Booked) /\ has["newer"] = <<Back>>)}

\* When the newer file comes first, it has the lines of the older one too, with what the bank says about them by then.
\* Else nothing tells a payment that was tried again from one that was taken back.
Covers(has) == \A i \in DOMAIN has["older"] : \E j \in DOMAIN has["newer"] : has["newer"][j].of = has["older"][i].of

VARIABLES
    has,      \* file -> its lines
    order,    \* which file a person adds first
    answered, \* file -> the numbers of its lines that a person wants although another file calls them off
    state,    \* file -> "new", "open" or "added"
    line,     \* file -> number of a line -> what it becomes
    known,    \* name of a line -> the entry it became, or None, and the names of those that were left out
    ledger,   \* what is booked: an entry is a payment and the file it came with
    came,     \* entry -> which file brought it: 1, 2 or 0 for none
    first,    \* name of a line that was called off -> which file had it first: 1, 2 or 0 for none
    yes,      \* file -> number of a line -> the entry that a person said goes, or None
    asked,    \* a person wanted the declined one all the same
    out,      \* what left the books with a file
    deleted,  \* the entries that a person deleted
    untold    \* a file called a payment off that was in the books, and the review did not say so

vars == <<has, order, answered, state, line, known, ledger, came, first, yes, asked, out, deleted, untold>>

None == <<"none", "none">>
ByHand == <<"typed", "hand">>
Entries == ({"declined", "paid"} \X F) \cup {ByHand}
Number(f) == IF f = order THEN 1 ELSE 2

\* Equal lines of one file are counted: the second one has another name.
Name(f, i) ==
    IF OwnName THEN <<has[f][i].off, Cardinality({j \in 1..i : has[f][j].off = has[f][i].off})>> ELSE <<FALSE, i>>
Names == BOOLEAN \X (1..2)

Judge(f, i) ==
    IF known.is[Name(f, i)] # None THEN "here"
    ELSE IF LeaveOut /\ has[f][i].off THEN "left out"
    ELSE IF Name(f, i) \in known.left THEN "left out"
    ELSE "add"

IsOff(f, i) == line[f][i] = "left out" /\ has[f][i].off

Init ==
    /\ has \in Stories
    /\ order \in {f \in F : f = "newer" => Covers(has)}
    /\ answered = [f \in F |-> {}]
    /\ state = [f \in F |-> "new"]
    /\ line = [f \in F |-> <<>>]
    /\ known = [is |-> [n \in Names |-> None], left |-> {}]
    /\ ledger = {}
    /\ came = [e \in Entries |-> 0]
    /\ first = [n \in Names |-> 0]
    /\ yes = [f \in F |-> [i \in DOMAIN has[f] |-> None]]
    /\ asked = FALSE
    /\ out = {}
    /\ deleted = {}
    /\ untold = FALSE

Read(f) ==
    /\ state[f] = "new"
    /\ state' = [state EXCEPT ![f] = "open"]
    /\ line' = [line EXCEPT ![f] = [i \in DOMAIN has[f] |-> Judge(f, i)]]
    /\ UNCHANGED <<has, order, answered, known, ledger, came, first, yes, asked, out, deleted, untold>>

\* The other file was added since.
Compare(f) ==
    /\ state[f] = "open"
    /\ \E i \in DOMAIN has[f] : line[f][i] # "here" /\ Judge(f, i) = "here"
    /\ line' = [line EXCEPT ![f] = [i \in DOMAIN has[f] |-> Judge(f, i)]]
    /\ UNCHANGED <<has, order, answered, state, known, ledger, came, first, yes, asked, out, deleted, untold>>

\* The entries that are another line of the file.
Taken(f) == {known.is[Name(f, i)] : i \in {j \in DOMAIN has[f] : line[f][j] = "here"}}

\* The entries that a line which was called off may have been. No entry is offered to two lines.
MayBe(f, i, offered) ==
    {e \in ledger \ offered :
        /\ NotTaken => e \notin Taken(f)
        /\ NotLater => (first[Name(f, i)] = 0 \/ came[e] < first[Name(f, i)])}
Fitting(f, i, offered) == IF IsOff(f, i) THEN MayBe(f, i, offered) ELSE {}

\* The reviews there can be: what each line names. The lines are looked at one after the other.
Reviews(f) == {r \in [DOMAIN has[f] -> Entries \cup {None}] : \A i \in DOMAIN r :
    LET fit == Fitting(f, i, {r[j] : j \in 1..(i-1)}) IN
    IF ~Says \/ fit = {} \/ (OnlyOne /\ Cardinality(fit) > 1) THEN r[i] = None ELSE r[i] \in fit}

\* "Take it out".
SayYes(f, i) ==
    /\ state[f] = "open"
    /\ \E r \in Reviews(f) :
        /\ r[i] \notin {None, yes[f][i]}
        /\ yes' = [yes EXCEPT ![f][i] = r[i]]
    /\ UNCHANGED <<has, order, answered, state, line, known, ledger, came, first, asked, out, deleted, untold>>

\* "Add it anyway". A line that can be a payment in the books is found to be that one instead.
Anyway(f, i) ==
    /\ state[f] = "open"
    /\ has[f][i] = Declined
    /\ line[f][i] = "left out"
    /\ MayBe(f, i, {}) = {}
    /\ line' = [line EXCEPT ![f][i] = "add"]
    /\ asked' = TRUE
    /\ UNCHANGED <<has, order, answered, state, known, ledger, came, first, yes, out, deleted, untold>>

\* A bank that says a payment is done does not take it back, so such a line is not asked about. Booked stands for one
\* of which the file says less, such as that it is pending.
\* The lines of a file that would be booked although the other file, added before it, calls the payment off. Each line
\* that was called off there is about one of them, and none of those that this file calls off as well.
Denied(f) ==
    LET mine == {Name(f, i) : i \in {j \in DOMAIN has[f] : has[f][j].off}}
        theirs == {n \in Names : first[n] # 0 /\ n \notin mine}
        new == {i \in DOMAIN has[f] : line[f][i] = "add" /\ ~has[f][i].off}
    IN {i \in new : Cardinality({j \in new : j <= i}) <= Cardinality(theirs)}

\* "Add it anyway", for a payment that another file calls off.
Insist(f, i) ==
    /\ state[f] = "open"
    /\ i \in Denied(f) \ answered[f]
    /\ answered' = [answered EXCEPT ![f] = @ \cup {i}]
    /\ UNCHANGED <<has, order, state, line, known, ledger, came, first, yes, asked, out, deleted, untold>>

\* "Leave it out" for the same.
LeaveIt(f, i) ==
    /\ state[f] = "open"
    /\ i \in Denied(f) \ answered[f]
    /\ line' = [line EXCEPT ![f][i] = "refused"]
    /\ UNCHANGED <<has, order, answered, state, known, ledger, came, first, yes, asked, out, deleted, untold>>

TypeIn ==
    /\ ByHand \notin ledger \cup deleted \cup {o.entry : o \in out}
    /\ ledger' = ledger \cup {ByHand}
    /\ UNCHANGED <<has, order, answered, state, line, known, came, first, yes, asked, out, deleted, untold>>

Delete ==
    /\ deleted = {}
    /\ \E e \in ledger : ledger' = ledger \ {e} /\ deleted' = {e}
    /\ UNCHANGED <<has, order, answered, state, line, known, came, first, yes, asked, out, untold>>

\* What goes with the file: it was named, and a person said yes to it.
Goes(f, r) == {i \in DOMAIN r : r[i] # None /\ (Unticked => yes[f][i] # None /\ (LookAgain => yes[f][i] = r[i]))}

\* Whether the review has a word about a payment that was called off, also when it names none.
Speaks(f, r) == Says /\ \E i \in DOMAIN r : Fitting(f, i, {r[j] : j \in 1..(i-1)}) # {}

Add(f) ==
    LET becomes(what) == {i \in DOMAIN has[f] : line[f][i] = what}
        new == {<<has[f][i].of, f>> : i \in becomes("add")}
        offs == {i \in DOMAIN has[f] : IsOff(f, i)}
        \* The payments in the books that the file calls off. Which of two equal lines says so does not matter.
        behind == {e \in ledger \ Taken(f) : \E i \in DOMAIN has[f] : has[f][i].off /\ e[1] = has[f][i].of}
        \* What this file books although the other one says that the bank took it back. Once a person has added one
        \* of two equal lines anyway, only they can tell which one that was.
        early == {i \in becomes("add") : ~has[f][i].off /\ \E g \in F \ {f} :
            state[g] = "added" /\ Has(has[g], [of |-> has[f][i].of, off |-> TRUE])}
        right(e) == e \in behind \/ (e = ByHand /\ Cardinality(offs) > Cardinality(behind))
    IN
    /\ state[f] = "open"
    /\ f # order => state[order] = "added"
    /\ AskOlder => Denied(f) \subseteq answered[f]
    \* Else it is compared again, and found to be what is there.
    /\ \A i \in DOMAIN has[f] : line[f][i] = "here" \/ known.is[Name(f, i)] = None
    /\ \A i \in becomes("add") : has[f][i].off => MayBe(f, i, {}) = {}
    /\ state' = [state EXCEPT ![f] = "added"]
    /\ known' = [is |-> [n \in Names |-> IF \E i \in becomes("add") : Name(f, i) = n
                            THEN <<has[f][CHOOSE i \in becomes("add") : Name(f, i) = n].of, f>> ELSE known.is[n]],
                 left |-> known.left \cup {Name(f, i) : i \in becomes("left out")}]
    /\ \E r \in Reviews(f) :
        /\ ledger' = (ledger \ {r[i] : i \in Goes(f, r)}) \cup new
        /\ out' = out \cup {[entry |-> r[i], agreed |-> yes[f][i], right |-> right(r[i])] : i \in Goes(f, r)}
        /\ untold' = (untold \/ (behind # {} /\ Has(has[f], Back) /\ ~Speaks(f, r)) \/ (~asked /\ early \ answered[f] # {}))
    /\ came' = [e \in Entries |-> IF e \in new THEN Number(f) ELSE came[e]]
    /\ first' = [n \in Names |-> IF first[n] = 0 /\ n \in {Name(f, i) : i \in offs} THEN Number(f) ELSE first[n]]
    /\ UNCHANGED <<has, order, answered, line, yes, asked, deleted>>

Next ==
    \/ TypeIn \/ Delete
    \/ \E f \in F : Read(f) \/ Compare(f) \/ Add(f) \/ \E i \in DOMAIN has[f] : Anyway(f, i) \/ SayYes(f, i) \/ Insist(f, i) \/ LeaveIt(f, i)

Spec == Init /\ [][Next]_vars

----
Of(payment) == {e \in ledger : e[1] = payment}
Gone == deleted \cup {o.entry : o \in out}

\* What was booked is there as soon as a file with it was added, and once, unless a person had it removed.
NeverMissing ==
    (\E f \in F : state[f] = "added" /\ \E i \in DOMAIN has[f] : has[f][i] = Booked /\ line[f][i] # "refused")
        => Of("paid") # {} \/ \E e \in Gone : e[1] = "paid"

NeverTwice == Cardinality(Of("paid")) <= 1

\* What the bank called off is booked only when a person says so.
OnlyWhenAsked == Of("declined") # {} => asked

\* What leaves the books is what a person said yes to.
OnlyWhenAgreed == \A o \in out : o.agreed = o.entry

\* It is a payment that the bank called off. It can be one that was typed in only when the file calls off more than
\* the books have from files. Once a person has added such a line anyway, only they can tell which of two equal ones
\* is in the books.
OnlyTheRightOne == asked \/ \A o \in out : o.right

\* Nobody is left to find out alone that the bank took a payment back, whichever file came first.
NeverUntold == ~untold
====
