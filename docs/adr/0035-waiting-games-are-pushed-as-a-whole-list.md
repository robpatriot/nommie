# 35. The server pushes each person's waiting games as a whole list

Status: accepted, on 2026-12-13

## Context
A person playing several games needs to know which are waiting on them,
on every page and in every tab. In the version this one replaced the
server said only that something had changed and left the browser to work
out the answer. That took about 420 lines of code in the page and was
still wrong: a failed fetch froze the button until a reload, other tabs
never learned that a turn had ended, and leaving or deleting a game told
nobody.

## Decision
- Each seat's row records whether the game is waiting on its human and
  since when, written as the engine states it with every change.
- The user stream sends the person's whole list of waiting games, in
  order, when it opens and whenever it changes. The page holds that list
  and replaces it whole.
- A list is named by a token made from its content, carried in the
  heartbeat, so a missed update corrects itself.
- A game that has not started waits on nobody.

## Alternatives rejected
- **The page working the list out** from notices that something changed.
  This is what was wrong before.
- **A stored count of changes for each user,** to name a list. It would
  add a write to every move, where a token made from the content costs
  nothing to keep.
- **Counting a game waiting for a ready mark or for its host to start.**
  Decided first and reversed: the list is for games in play.

## Consequences
- Every tab and device of a person agrees, and learns of a change
  without asking.
- Every change to a game writes its seats' waiting marks.
- A change wakes only the streams of the people the game was waiting on
  before it or is waiting on after it.
