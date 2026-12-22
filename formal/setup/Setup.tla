---- MODULE Setup ----
(***************************************************************************)
(* The setup of a household (internal/kernel/setup).                       *)
(*                                                                         *)
(* A person answers or passes over the questions in any order, enters and  *)
(* deletes amounts anywhere in the app, looks around in the sample         *)
(* household, and starts with their own. A page can be older than the      *)
(* data: what it told the person about their own entries in the sample is  *)
(* kept in told, and another device may have entered something since.      *)
(*                                                                         *)
(* Every action is one kernel command, so it is atomic; KernelCommit shows *)
(* that for all commands.                                                  *)
(*                                                                         *)
(* CheckFixed, CheckEmpty, CheckTold and NeedAccount switch the guards off *)
(* one at a time.                                                          *)
(***************************************************************************)
EXTENDS Integers, FiniteSets, Sequences

CONSTANTS Records, CheckFixed, CheckEmpty, CheckTold, NeedAccount

\* The questions in their order, without People: it is asked like Bills.
Steps == <<"currency", "accounts", "pay", "bills">>
Money == {"home", "other"}

VARIABLES
    currency,   \* the one of the household
    confirmed,  \* somebody has chosen it
    entries,    \* the person's records -> the currency they were entered in, or "none"
    kind,       \* the person's records -> the question they answer
    examples,   \* the records of the sample household are there
    sample,     \* the household says that it is the sample one
    skipped,    \* the questions passed over
    told,       \* what the page says is the person's own in the sample
    lost        \* ghost: an entry went that the person was not told about

vars == <<currency, confirmed, entries, kind, examples, sample, skipped, told, lost>>

Own == {r \in Records : entries[r] # "none"}
Fixed == Own # {} \/ examples
Done(s) ==
    CASE s = "currency" -> confirmed \/ Fixed
      [] s = "accounts" -> examples \/ \E r \in Own : kind[r] = "accounts"
      [] OTHER -> examples \/ \E r \in Own : kind[r] = s
Asked(s) == ~Done(s) /\ (s \notin skipped \/ (NeedAccount /\ s = "accounts"))

\* Page.Next: the first question that is still to ask, or "none".
Next1 ==
    IF \A i \in 1..Len(Steps) : ~Asked(Steps[i]) THEN "none"
    ELSE Steps[CHOOSE i \in 1..Len(Steps) : Asked(Steps[i]) /\ \A j \in 1..(i - 1) : ~Asked(Steps[j])]

Init ==
    /\ currency = "home"
    /\ confirmed = FALSE
    /\ entries = [r \in Records |-> "none"]
    /\ kind = [r \in Records |-> "accounts"]
    /\ examples = FALSE
    /\ sample = FALSE
    /\ skipped = {}
    /\ told = {}
    /\ lost = FALSE

SetCurrency(c) ==
    /\ CheckFixed /\ Fixed => c = currency
    /\ currency' = c
    /\ confirmed' = TRUE
    /\ UNCHANGED <<entries, kind, examples, sample, skipped, told, lost>>

Skip(s) ==
    /\ ~Done(s)
    /\ skipped' = skipped \cup {s}
    /\ UNCHANGED <<currency, confirmed, entries, kind, examples, sample, told, lost>>

Enter(r, k) ==
    /\ entries[r] = "none"
    /\ entries' = [entries EXCEPT ![r] = currency]
    /\ kind' = [kind EXCEPT ![r] = k]
    /\ UNCHANGED <<currency, confirmed, examples, sample, skipped, told, lost>>

Remove(r) ==
    /\ entries[r] # "none"
    /\ entries' = [entries EXCEPT ![r] = "none"]
    /\ UNCHANGED <<currency, confirmed, kind, examples, sample, skipped, told, lost>>

Look ==
    /\ told' = IF sample THEN Own ELSE {}
    /\ UNCHANGED <<currency, confirmed, entries, kind, examples, sample, skipped, lost>>

\* The sample household takes the place of the one that is there.
LoadSample ==
    /\ CheckEmpty => Own = {} /\ ~examples
    /\ examples' = TRUE
    /\ sample' = TRUE
    /\ currency' = "home"
    /\ confirmed' = FALSE
    /\ entries' = [r \in Records |-> "none"]
    /\ skipped' = {}
    /\ told' = {}
    /\ lost' = (lost \/ Own # {})
    /\ UNCHANGED kind

StartOwn ==
    /\ sample
    /\ CheckTold => told = Own
    /\ examples' = FALSE
    /\ sample' = FALSE
    /\ currency' = "home"
    /\ confirmed' = FALSE
    /\ entries' = [r \in Records |-> "none"]
    /\ skipped' = {}
    /\ told' = {}
    /\ lost' = (lost \/ ~(Own \subseteq told))
    /\ UNCHANGED kind

Next ==
    \/ \E c \in Money : SetCurrency(c)
    \/ \E i \in 1..Len(Steps) : Skip(Steps[i])
    \/ \E r \in Records, i \in 2..Len(Steps) : Enter(r, Steps[i])
    \/ \E r \in Records : Remove(r)
    \/ Look
    \/ LoadSample
    \/ StartOwn

Spec == Init /\ [][Next]_vars

----
\* An amount never comes to mean another currency than the one it was entered in.
AmountsKeepTheirCurrency == \A r \in Own : entries[r] = currency

\* No entry goes without the person having been told.
NothingLostUntold == ~lost

\* A household without the mark of the sample has none of its records, and never the other way round.
SampleIsMarked == sample = examples

\* While nobody has entered an account, the setup does not go past it.
HomeHasSomethingToSay == ~Done("accounts") => Next1 \in {"currency", "accounts"}

\* What is asked next is open.
NextIsOpen == Next1 # "none" => ~Done(Next1)
====
