# Household: what the page does today

Routes `/household` (three tabs), `/members` (the list of people with the figures by person below it) and `/split` (the Split tab alone). Code in `internal/screens`: `household.go`, `household_prepared.go`, `members.go`, `members_lane5.go`, `memberaddform.go`, `split_screen.go`, and the edit and PIN forms in `dataedit_forms.go:40-227`. Logic: `householdview`, `splitview`, `split`, `settle`, `memberimpact`, `memberrole`, and in `appstate` `settle.go`, `memberpin_js.go`, `readonly.go` and `appstate.go:843-1056`. Nothing is in the kernel yet.

## What it is for

Three things: who belongs to the household and what they may do; what each person has, spent and received; and which costs were split and who still owes whom.

## What decides the figures

- **Period** of the top bar, for spending and income. Net worth has no date (see Defects). "Viewing as" changes no figure; it only fills in "Who paid?" (`split_screen.go:49-51`).
- **Net worth by person**: every account that counts in net worth, in the household's currency, goes to its owner. With shared ownership in percent it is divided exactly (`ledger.go:248-304`). Accounts of the household are "Group (shared)".
- **Spending by person**: expenses in the period, without transfers and transactions left out of reports. Several people on one transaction share it equally (`reports/members.go:31-71`). Without a person it is "Group (shared)".
- **Income by person**: not who earned it. All income of the period divided equally by the number of people (`allocate/membersplit.go:40`).
- **Running balance**: all saved costs and payments, converted into the household's currency at today's rates (`settle.go:63-90`). Paid minus own shares, plus payments made, minus payments received.
- **Payments to settle up**: the largest debtor pays the largest creditor, until all are at zero. At most one payment less than there are people (`settle.go:97-145`).

## `/household`, from top to bottom

1. **Headline** (`household.go:97-152`): people, currency and period; household net worth; chips for people, spending, income (only above zero) and the shared net worth (only when not zero); one or two sentences on who holds the most and who spent the most.
2. **Tabs**: Members, Split, By person. Not in the address; each visit starts at Members.

**Members** (`members.go:67-233`)

- A sentence, then "How roles & ownership work", closed at first: what Owner, Admin and Viewer may do, and what an account's owner, a transaction's person and a personal budget mean.
- One row for each person, in the order they are stored: coloured initial, name, role, "Default", "PIN set"; net worth; "spent … this period"; a bar with a percentage; the household's own fields. **Edit**, and a menu: Transactions (sets the filter to the person and opens `/transactions`), Make default, Set, Change or Remove PIN, Delete member.
- **Add member**.
- "What changes when a member leaves?": pick a person and see the names of their accounts, shared accounts, budgets and goals, and the number of their transactions. Changes nothing.
- A note that roles are labels on this device and not logins.

**Split** (`split_screen.go`)

- Amount, what it was for, who paid; a switch "Split by weight"; one switch for each person, with a weight and the share; "Select all" and "Clear"; a sentence with the amount for each.
- When amount, people and payer are there: "Marcus owes Priya" with amounts, the same as a diagram, **Save split**, **Download CSV** (`settle-up.csv`: From, To, Amount, of this split only).
- **Running balance**: who owes or is owed how much, then "Simplest way to square up" with one button for each payment, "Record: Marcus pays Priya $32.00".

**By person** (`household.go:278-321`): net worth, spending and income, each a list of people with bars and amounts, and a row "Group (shared)" for the first two. Spending without a person is listed only above zero.

## Actions

| Action | Rules |
| --- | --- |
| Add a person | Name needed; colour, role (Admin at first), own fields. The form says what the role may do |
| Edit a person | The same, and a personal date style and default account, both "inherit" at first. An empty name keeps the old one without saying so |
| Make default | Exactly one. New entries without a person get it, else the first person (`appstate.go:911`) |
| Set, change, remove a PIN | At least 4 characters and not too simple. Kept on this device as a hash, not with the household's data. Asked for when somebody switches to that person in the top bar |
| Delete a person | At once when nothing is theirs. Otherwise choose who takes over, the household or another person: accounts, shares, budgets, goals and transactions move, then the person goes. To the household, transactions lose their person |
| Save a split | Needs an amount above zero, a payer and at least one person. The payer need not take part. Dated now. Always in the household's currency. Books no transaction |
| Record a payment | The whole suggested amount, at the first press, dated now. Books no transaction |

**Rights** (`memberrole.go:80-97`): Owner: everything. Admin: everything but adding, changing and deleting people; choosing the default is allowed. Viewer: nothing. A person without a saved role is Owner when they are the default, else Admin. Buttons are not hidden; a refusal shows the technical message.

## Leftover cents

The recorded results for #410, all from the code and its tests:

| What | Input | Result |
| --- | --- | --- |
| Equal split, one cent each to the first in the order of the list | $10.00 for 3 | 3.34, 3.33, 3.33 |
| | $20.00 for 3 | 6.67, 6.67, 6.66 |
| By weight, leftover cents to the largest remainders, ties to the first in the list; an empty weight is 1, 0 is allowed | $100.00 by 1, 1, 1 | 33.34, 33.33, 33.33 |
| | $100.00 by 2, 1 | 66.67, 33.33 |
| Several people on a transaction | $10.01 for 2 | 5.01, 5.00 |
| Shared accounts and income | | the same, but ties go by the person's id |
| Settle up: Ana paid $90 for Ana, Ben and Cy | | Ben pays Ana $30, Cy pays Ana $30 |
| Then Ben paid $30 for Ben and Cy | | Ana is owed $60, Ben owes $15, Cy owes $45: Cy pays Ana $45, Ben pays Ana $15 |

Members and shared add up to the household's total, parts to the cost, and balances to zero, as long as every amount is in one currency.

## States

- **No people**: "No members yet." with "Add your first member"; Split says to add people first; By person the same. `/members` leaves the figures out.
- **One person**: works; no "Select all". A split with oneself can be saved nowhere, because the button is part of "This split".
- **Nothing split**: "Add a shared expense to see who owes whom." **All even**: "All settled up — nobody owes anybody."
- **Input that cannot be read**: "Check the amount and weights before saving.", while typing.
- **No payer yet**: "Pick who paid to see who owes whom."
- **Figures unavailable**, for a missing rate or a failed read: "unavailable" and the technical message. Each figure fails alone.
- **Loading**: none of its own.

## Links, memory, keys

From here: `/transactions` for one person, `/members` from an empty Split. To here: Settings (people), Help, the search for commands, the menu, where Split has its own entry "Split a bill". Nothing is remembered. No keyboard shortcuts.

## Defects

Filed: **#611** (a missing rate hides all debts; settled ones come back when a rate changes; a deleted person's debt has no name; the sentence about leftover cents is wrong; costs and payments can be neither found nor corrected), **#612** (deleting gives a shared account to the wrong owner, can stop half way, leaves records behind, and may remove the last owner), **#613** (percentages that are not shares, sentences that claim too much, future transactions, lines of split transactions and refunds, order, last day of the period).

Confusing, for the new page:

- Three places for the same people and figures: the list, By person, and `/members`.
- "Shared" means two things: accounts of the household, and spending nobody was chosen for.
- "Income split" looks like a fact about people and is a division.
- The notes on roles contradict each other: one says what a Viewer cannot do, the other that there are no permissions.
- A saved split is not a transaction and does not say so. The budget does not know of it.
- Texts of Split, among them the sentence and "Record: …", exist only in English.
