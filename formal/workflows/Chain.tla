-------------------------------- MODULE Chain --------------------------------
(* Workflows that start each other while an import is added, taken back and    *)
(* shared: internal/kernel/workflows, start, goWithPurchases and Begin.        *)
(*                                                                             *)
(* "sort" waits for a new purchase, puts it in a category and leaves a to-do   *)
(* and an errand. That pushes a budget over its limit, for which "flag" waits. *)
(* "flag" leaves a to-do and moves money, which adds transactions again.       *)
(*                                                                             *)
(* Two devices add the same file, take it back and bring their copies together *)
(* now and then. A command is saved as a whole (formal/kernel/KernelCommit),   *)
(* so while one runs on a device nothing else happens there, and an app that   *)
(* stops in the middle has done nothing. Two windows of one device are not     *)
(* here: their commands come one after the other.                              *)
EXTENDS Naturals, FiniteSets

CONSTANTS
    Devices,
    LastStep,
    OnePass,      \* a command looks at each occasion once, whatever workflows do about it
    FollowingIds, \* a run is named after its occasion, not by the device
    GoesWithIt,   \* what "sort" did goes with the purchase
    AsksRun       \* an errand is only taken on while its run is there

VARIABLES
    step,    \* how often a copy of the import was added or taken back
    sorted,  \* whether the purchase has what "sort" gives it
    runs,    \* the recorded runs, as <<workflow, who named it, number>>
    todos,   \* the open to-dos, named after the run that made them
    coming,  \* the occasions that the running command has not looked at yet
    starts,  \* how often the running or last command started each workflow
    errand,  \* whether the app has read the errand of "sort" and not begun it
    strays   \* whether an errand was begun for a purchase that is gone

vars == <<step, sorted, runs, todos, coming, starts, errand, strays>>

Workflows == {"sort", "flag"}
Names == Devices \cup {"shared"}

Init ==
    /\ step = [d \in Devices |-> 0]
    /\ sorted = [d \in Devices |-> FALSE]
    /\ runs = [d \in Devices |-> {}]
    /\ todos = [d \in Devices |-> {}]
    /\ coming = [d \in Devices |-> {}]
    /\ starts = [d \in Devices |-> [w \in Workflows |-> 0]]
    /\ errand = [d \in Devices |-> FALSE]
    /\ strays = FALSE

Here(d) == step[d] % 2 = 1
Idle(d) == coming[d] = {}
Of(w, records) == {r \in records : r[1] = w}

Add(d) ==
    /\ Idle(d) /\ ~Here(d) /\ step[d] < LastStep
    /\ step' = [step EXCEPT ![d] = @ + 1]
    /\ sorted' = [sorted EXCEPT ![d] = FALSE]
    /\ coming' = [coming EXCEPT ![d] = {"added"}]
    /\ starts' = [starts EXCEPT ![d] = [w \in Workflows |-> 0]]
    /\ UNCHANGED <<runs, todos, errand, strays>>

(* A purchase has one run of "sort", so one that is recorded is not repeated. *)
(* In a second round it is about what the first one added.                     *)
Sort(d) ==
    LET run == <<"sort", "shared", 1>> IN
    /\ "added" \in coming[d]
    /\ starts[d]["sort"] < 2
    /\ IF run \in runs[d] /\ starts[d]["sort"] = 0
       THEN /\ coming' = [coming EXCEPT ![d] = @ \ {"added"}]
            /\ UNCHANGED <<sorted, runs, todos, starts>>
       ELSE /\ coming' = [coming EXCEPT ![d] = (@ \ {"added"}) \cup {"over"}]
            /\ sorted' = [sorted EXCEPT ![d] = TRUE]
            /\ runs' = [runs EXCEPT ![d] = @ \cup {run}]
            /\ todos' = [todos EXCEPT ![d] = @ \cup {run}]
            /\ starts' = [starts EXCEPT ![d]["sort"] = @ + 1]
    /\ UNCHANGED <<step, errand, strays>>

(* A budget can go over its limit again, so its runs are counted. While a      *)
(* to-do for it is open there is no second one.                                *)
Flag(d) ==
    LET name == IF FollowingIds THEN "shared" ELSE d
        free == {n \in 1..(2 * LastStep + 2) : <<"flag", name, n>> \notin runs[d]}
        run == <<"flag", name, CHOOSE n \in free : \A m \in free : n <= m>> IN
    /\ "over" \in coming[d] /\ "added" \notin coming[d]
    /\ starts[d]["flag"] < 2
    /\ coming' = [coming EXCEPT ![d] = IF OnePass THEN {} ELSE {"added"}]
    /\ runs' = [runs EXCEPT ![d] = @ \cup {run}]
    /\ todos' = [todos EXCEPT ![d] = IF Of("flag", @) = {} THEN @ \cup {run} ELSE @]
    /\ starts' = [starts EXCEPT ![d]["flag"] = @ + 1]
    /\ UNCHANGED <<step, sorted, errand, strays>>

TakeBack(d) ==
    /\ Idle(d) /\ Here(d) /\ step[d] < LastStep
    /\ step' = [step EXCEPT ![d] = @ + 1]
    /\ sorted' = [sorted EXCEPT ![d] = FALSE]
    /\ runs' = [runs EXCEPT ![d] = IF GoesWithIt THEN Of("flag", @) ELSE @]
    /\ todos' = [todos EXCEPT ![d] = IF GoesWithIt THEN Of("flag", @) ELSE @]
    /\ UNCHANGED <<coming, starts, errand, strays>>

(* The app reads which errands wait and takes them on a moment later. *)
ReadErrand(d) ==
    /\ Idle(d) /\ ~errand[d] /\ Of("sort", runs[d]) /= {}
    /\ errand' = [errand EXCEPT ![d] = TRUE]
    /\ UNCHANGED <<step, sorted, runs, todos, coming, starts, strays>>

BeginErrand(d) ==
    /\ Idle(d) /\ errand[d]
    /\ errand' = [errand EXCEPT ![d] = FALSE]
    /\ strays' = (strays \/ (~Here(d) /\ (AsksRun => Of("sort", runs[d]) /= {})))
    /\ UNCHANGED <<step, sorted, runs, todos, coming, starts>>

(* The later copy of the import counts, with what belongs to it. What only one *)
(* device has about the budget is kept.                                         *)
Share(from, to) ==
    LET merged(mine, other) == Of("flag", mine \cup other) \cup
            (IF step[from] = step[to] THEN Of("sort", mine \cup other) ELSE Of("sort", other)) IN
    /\ from /= to /\ Idle(from) /\ Idle(to)
    /\ step[from] >= step[to]
    /\ step' = [step EXCEPT ![to] = step[from]]
    /\ sorted' = [sorted EXCEPT ![to] = IF step[from] = step[to] THEN @ \/ sorted[from] ELSE sorted[from]]
    /\ runs' = [runs EXCEPT ![to] = merged(@, runs[from])]
    /\ todos' = [todos EXCEPT ![to] = merged(@, todos[from])]
    /\ UNCHANGED <<coming, starts, errand, strays>>

Next ==
    \E d \in Devices :
        \/ Add(d) \/ Sort(d) \/ Flag(d) \/ TakeBack(d) \/ ReadErrand(d) \/ BeginErrand(d)
        \/ \E other \in Devices : Share(d, other)

Spec == Init /\ [][Next]_vars

-----------------------------------------------------------------------------
Records == Workflows \X Names \X (1..(2 * LastStep + 2))

TypeOK ==
    /\ step \in [Devices -> 0..LastStep]
    /\ sorted \in [Devices -> BOOLEAN]
    /\ runs \in [Devices -> SUBSET Records]
    /\ todos \in [Devices -> SUBSET Records]
    /\ coming \in [Devices -> SUBSET {"added", "over"}]
    /\ starts \in [Devices -> [Workflows -> 0..2]]
    /\ errand \in [Devices -> BOOLEAN]
    /\ strays \in BOOLEAN

(* A command ends: it starts each workflow at most once. *)
StartsOnce == \A d \in Devices, w \in Workflows : starts[d][w] <= 1

(* However the devices take turns, one occasion leaves one to-do. *)
OneToDo == \A d \in Devices, w \in Workflows : Cardinality(Of(w, todos[d])) <= 1

(* Taking an import back takes back what it started. *)
NothingLeft == \A d \in Devices : Idle(d) /\ ~Here(d) => Of("sort", runs[d] \cup todos[d]) = {}

(* An import that is there has been through its workflows, also the second time. *)
AlwaysSorted == \A d \in Devices : Idle(d) /\ Here(d) => sorted[d]

NoErrandForWhatIsGone == ~strays
=============================================================================
