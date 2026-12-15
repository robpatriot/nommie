# 40. The API carries an AI personality as text, and the server says which are offered

Status: accepted, on 2026-12-14

## Context
The API named each AI personality as a value of the enum `AiPersonality`.
Adding a personality then meant writing its name in about a dozen places:
the enum, both converters in `internal/api`, the setup page's menu, the line
under a seat and five message files, beside the AI package's own tables.
Several personalities are to be added, one unit each.

The enum guarded nothing the server does not already check: the game
service refuses a personality and difficulty that the AI package does not
offer, and the page already shows a seat whose player it cannot name.

## Decision
- `AiPlayer`, `AddAIRequest` and `ChangeAIRequest` carry the personality as
  its stored label, a string such as `reckoner`. `AiPlayer` also carries the
  personality's name as people read it, empty for a label that is no longer
  a personality.
- Every pregame snapshot carries `offered_ai`: each personality a host may
  choose, with its label, its name and its difficulties, strongest first, in
  the order to offer them. Every viewer gets the same list.
- The first entry, at its first difficulty, is the default. The page adds
  it for "Add AI player"; the server seats it for a human who leaves.
- The page shows what it is sent. It holds a personality's name only where
  a translation of it is wanted, as the message `setup.ai.names.<label>`,
  and shows the server's name where there is none.
- Difficulty stays an enum: its three values are fixed.
- Record 37 named the API's value `AI_PERSONALITY_RECKONER`, which no
  longer exists. The rest of record 37 stands.

## Alternatives rejected
- **Keeping the enum and generating the rest from it.** The page would
  still need a name for each value, and the AI package's table would be a
  second list to keep in step with the definitions.
- **A separate call that lists the players.** One more request and one
  more thing for the page to hold, for a list a pregame snapshot carries in
  a few bytes.
- **Sending the list to the host alone.** A second shape of pregame for no
  secrecy gained: everything in a pregame is public.
- **An empty label in `AddAI` meaning the default.** It would make the zero
  value a real request.
- **The name alone as the identity.** The stored label and the simulator's
  kind are lower case and stay so, and the menu needs the label to send a
  change.
- **The label alone, with the page looking the name up.** Outside a
  pregame there is no list to look in.
- **A new field beside the old one, with the old number reserved,** to pass
  Buf's comparison with `main`. It leaves an awkward name and reserved
  fields for good, to protect pages that were never deployed. The
  comparison is off until go-live instead.

## Consequences
- A personality is added by its package under `internal/ai` and one entry
  in the table in `internal/ai/player.go`. The API, the page and the
  simulator learn of it from there.
- The type of a request's personality no longer stops the page asking for
  one that does not exist. The game service refuses it, for the field
  `personality`.
- A name that is a word of the language needs a message in all five
  message files to be translated; a proper name needs none.
- Changing a field's type in place broke the comparison of the definitions
  with `main`. It is restored at go-live, after which such a change needs a
  new field.
