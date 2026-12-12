# 3. The audit log records changes only, in the transaction of the change

Status: accepted, on 2026-12-12

## Context
The admin role can grant and revoke the role itself and delete any game.
The site needs a record of what was done with it, and of how the first
admin came to be one, since sign-in makes that admin from configuration.
A record that can disagree with the data it describes is worse than none.

## Decision
`admin_audit` holds one row for each change the admin role made: a grant,
a revoke, a game deleted as only an admin could delete it, and the
bootstrap admin made at sign-in. Each row is written in the transaction
of the change it records, so either both are stored or neither is. A
request that changed nothing, and a request that was refused, add no row.
A row holds no free-text reason and no email. Constraints on the table
hold each action to its own columns.

## Alternatives rejected
- **Recording every attempt with its result, refusals included.** A
  refused attempt rolls back its transaction, so its row would need a
  second transaction to outlive the rollback, and the log and the data
  could then disagree. What it would show is the probing of someone
  already trusted with the role.
- **A free-text reason on each entry.** No page sent one, and it would be
  text a person writes that the log then keeps for ever.
- **Leaving the bootstrap admin to the server log.** The audit log would
  then not say how the first admin came to be one.

## Consequences
- The log and the data cannot disagree, and a failed write of the log
  fails the change.
- The log does not show who tried something and was refused. The server
  log has a line for each refused call, with its procedure, code and trace
  id.
- A request that sets what is already set records nothing, as a game's
  version does not move for a change that changes nothing.
- A deleted game's row keeps its id, name and phase, with no reference to
  the game, which is gone.
