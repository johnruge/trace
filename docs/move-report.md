<!-- Written by "make report". Don't edit by hand. -->
# How well do the rules explain price moves?

11 invented price moves, each with a reason decided in advance. They were
picked to cover different situations, including ones the rules can't handle, so
the totals are not a measure of how often the rules would be right on real moves.

"Rules" picks filings by the time the SEC accepted them. "Same date" is the
obvious shortcut, for comparison: pick filings dated the day of the move.

| Result | Rules | Same date |
|---|---|---|
| right | 7 | 3 |
| right, plus others | 1 | 0 |
| can't say: no time | 1 | 0 |
| wrong: missed it | 1 | 6 |
| wrong: blamed a filing | 1 | 2 |

| Price move | Change | Rules | Same date |
|---|---|---|---|
| Results the evening before | -8% | right | wrong: missed it |
| Results that evening, after the price had already fallen | -6% | right | wrong: blamed a filing |
| News before the open | +12% | right | right |
| News during trading | -6% | right | right |
| News on Friday evening, price moves on Monday | -10% | right | wrong: missed it |
| News after the early close on the day after Thanksgiving | +10% | right | wrong: missed it |
| News that was never in a filing | -10% | right | right |
| The reason was saved without a time | -10% | can't say: no time | wrong: missed it |
| Results and a routine report on the same evening | +10% | right, plus others | wrong: missed it |
| The whole market fell, and the only filing was routine | -5% | wrong: blamed a filing | wrong: blamed a filing |
| The filing came three days after the news | -20% | wrong: missed it | wrong: missed it |

The rules check timing only. They can't tell an important filing from a routine
one, and they miss a filing that arrives after the move it explains.

The questions are in `internal/stockpack/moves/testdata/questions.json`.
