# The AI simulator

The simulator plays whole games between AI players in memory and records how
they ended. It is how a change to a player is judged;
`docs/open-work-ai.md` says by which line-ups and limits. The code is in
`internal/simulator`, whose comments say how it works, and
`cmd/simulator` is the program: `-h` on it, or on one of its commands, lists
the flags.

## Running it

```
just simulate -games 240 -o ~/runs/reckoner-v-random.jsonl reckoner random random random
```

- **Four players are named.** A player is any personality's label
  (`ai.Personalities`), or `reckoner` with settings that differ from the
  defaults: `reckoner:SideLength=0.6,RuffVoid=0.5`. A setting is named by its
  field in `reckoner.Settings`, spelled exactly.
- **A player may have a label** before an `=`, as in `a=reckoner`. It changes
  nothing in how the player plays. Two players are the same player only when
  kind, settings and label all match, so a label is how one configuration is
  seated against itself.
- **Keep records outside the checkout.** A new file in the checkout marks the
  next build as modified, and an untracked file blocks the cleanup of a
  worktree.
- Without `-seed` a seed is drawn at random. The last line of the output
  shows it, and the record holds it.
- Run it with `just simulate`: a program started with `go run` does not know
  its commit, so its record cannot be tied to any code.

**A game replays identically only under the same commit, Go version and
processor type.** Go may give a different last digit for the same arithmetic
on another processor type, which can change a choice between two nearly
equal options. `compare`, `bids` and `worth` therefore refuse a record from
another build: play it again under the present one.

## Measuring a change cheaply

Playing games and keeping records cost nothing to a reader; only what is
printed and read back does. **Never play fewer games or fewer runs to
shorten the output.** Shorten what is read instead.

- Keep every record, so that detail can be asked for later without playing
  or reading anything twice.
- Read one line for each comparison: the changed player's row from
  `compare`, the row marked `*`. Read more only when that row surprises.
- Ask for a bid table only when a decision depends on it, and then with
  one cut and one player.
- Never read a record file. It is read by `compare`, `bids` and `worth`.
- When filtering output with a shell tool, check the filter on one run
  before using it on many: a filter that picks the wrong line loses the
  figures of every run it was used on.

## Reading a result

- **The margin** is the 95% margin of error. If the interval, the mean plus
  or minus the margin, contains zero, the run has not shown a difference.
  About one comparison in twenty will look real by chance, so every result,
  not only a surprising one, is confirmed on a new seed before it is kept.
- **How many games:** the deviation of a score difference gives the number
  a wanted margin needs, `n = (1.96 × deviation / margin)²`. Four times the
  games halve the margin.
- **Score is sensitive and the share of wins is the goal.** A disagreement
  between them is a finding.
- **The share of wins is for each seat held,** so the column adds up to 100%
  only when every player holds one seat.
- **A change to a player's code is compared only behind a setting** in
  `reckoner.Settings`: two commits are never compared, so the old and the
  new play must both be reachable from one build.
- A run in which any player made a faulty move is marked, and is not valid
  for comparison.
- Decision times are wall time and grow with the games played at once: judge
  a limit on a run with `-workers 1`.

## Comparing two runs

```
just simulate -games 2400 -seed 1 -o ~/runs/base.jsonl a=reckoner reckoner reckoner reckoner
just simulate -games 2400 -seed 1 -o ~/runs/side-length.jsonl a=reckoner:SideLength=0.6 reckoner reckoner reckoner
just simulate compare ~/runs/base.jsonl ~/runs/side-length.jsonl
```

Two runs on one seed, alike but for one player, are the same games with one
thing changed: the same cards, seats and opponents. That takes out the luck
of the cards, which is most of a game's spread, so a paired difference needs
far fewer games for the same margin than the difference between two players
within one run. The baseline is played once and compared with as many
candidates as wanted.

**Give the player under test a label**, as above. Without one,
`reckoner reckoner reckoner reckoner` is one player in four seats, and
changing one seat changes the order of the seatings, which `compare`
refuses.

The first file is the baseline: a positive difference favours the change.
Scores are not zero-sum, so the opponents' rows show whether the changed
player gained by its own play or at the others' cost.

## Bids against tricks

```
just simulate bids -by hand,chose -player a=reckoner ~/runs/base.jsonl
```

`bids` plays a record's games again and sets every bid against the tricks
the bidder then won. The table shows where to look; the paired difference in
score decides. `mean tricks` overstates what a hand is worth, because a
player past its bid takes every trick it can. A calibration made against
copies moves again once every seat has changed, so it is repeated until it
settles. No margin is given, since the samples of one game are not
independent.

## The valuation against tricks

```
just simulate worth -hands 10-13 -by chose,suit,rank,length -player a=reckoner ~/runs/base.jsonl
```

`worth` sets the chance Reckoner gave each card at the deal
(`reckoner.Player.DealWorth`) against how often the card then won a trick.
It is a diagnostic: how often a card won includes what the player chose to
do with it, so it shows where the valuation is wrong and never decides what
is kept.

`-player` names a player by the label it was played under, so the record
must have been played with that label. `rank` counts the higher cards of the
suit that are not in the same hand: with the ace and queen in one hand, the
queen is `second`.

## The control checks

```
just simulate control -runs 200 -games 240 -seed 1 a=reckoner b=reckoner c=reckoner d=reckoner
```

`control` checks the simulator itself. It plays many runs and counts where
each pair's interval lay, with no verdict:

- one player under several labels should contain zero in about 95 runs of
  100;
- a strong player against a weak one should lie above zero every time.

It is not run in CI: its counts change whenever a player's play changes, and
tests do not judge play.
