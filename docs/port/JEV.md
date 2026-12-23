# Jev: which category a payment belongs to

Jev is the decision model of TypeSafe. It does not write text. It picks one of the answers it is given and says
how likely each one is. CashFlux uses it to suggest categories, in imports and for transactions that wait for
one. The code is in `internal/jev`, and the switch is in Settings, AI.

## What is sent

- What the bank wrote about a payment, and the names of the household's categories.
- No amounts, no days, no accounts and no names of people.
- No text twice: the answers are kept with the household (`cashflux:smart-categories`).

TypeSafe refuses requests from web pages, so they go through the CashFlux server (`internal/airelay`), with the
person's own key. The server keeps and logs neither the key nor what is sent.

## When a suggestion is used

Jev gets two questions about each text: which category it is, and whether the text says at all what was paid
for. A suggestion is used only when the first answer is at least 90% likely and the second at least 50%. "CHECK
1043" fails the second one, however sure Jev is of the first. Rules of the household and its own past come
before Jev, and a person still has to accept what it suggests.

## Measurements

Made on December 23, 2026 with `jev-1.16.0`. All lines were made up. The limits were chosen on the first set,
and the second one was written afterwards. "Right when it must answer" ignores the limits.

| | First set, 192 lines | Second set, 96 lines |
|---|---|---|
| Right when it must answer | 95.9% | 98.8% |
| Filled at the limits | 80.6% | 86.9% |
| Wrong among those filled | 1 | 0 |
| Texts that nobody can sort, filled all the same | 0 | 0 |

The suggestions that the app finds without a service filled 46.4% of the second set, with 3 wrong.

One request with one line takes about 0.1 seconds. All 192 lines took about 0.9 seconds in requests of 50. A line
costs about 370 tokens with 34 categories, which is 1.6 thousandths of a cent at $0.042 for a million tokens.

These are small sets of American bank lines. Texts in other languages, and real statements, were not measured.
ChatGPT was not measured on them, so nothing here says which of the two is better.

Measure again before `jev.Model` is changed, because the limits belong to this version.

## Sources

- <https://docs.typesafe.ai/introduction/quickstart>
- <https://docs.typesafe.ai/models.md>
- <https://docs.typesafe.ai/primitives/choice.md>
- <https://docs.typesafe.ai/api/errors.md>
