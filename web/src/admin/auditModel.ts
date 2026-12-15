import { AuditAction, type AuditEntry } from "../gen/nommie/v1/admin_pb";
import { Phase } from "../gen/nommie/v1/game_pb";
import type { User } from "../gen/nommie/v1/user_pb";

/** The sentence an entry begins with, by its message and the names it needs. */
export type AuditSentence =
  | {
      readonly kind: "granted";
      readonly actor: string;
      readonly target: string;
    }
  | {
      readonly kind: "revoked";
      readonly actor: string;
      readonly target: string;
    }
  | { readonly kind: "deleted"; readonly actor: string; readonly game: string }
  | { readonly kind: "bootstrapped"; readonly target: string }
  | { readonly kind: "unknown" };

/** The message of a deleted game's state. */
export type AuditPhase = "notStarted" | "inProgress" | "finished" | "abandoned";

export interface AuditPerson {
  readonly name: string;
  readonly id: string;
}

export interface AuditView {
  readonly sentence: AuditSentence;
  /** Each person the entry was sent with, the actor first. */
  readonly people: readonly AuditPerson[];
  /** For a deleted game, whichever sentence shows: its id and state. */
  readonly game: {
    readonly id: string;
    readonly phase: AuditPhase | null;
  } | null;
}

/**
 * What a row of the audit log shows of an entry. An entry of a kind this
 * page does not know, or one sent without what its sentence needs, gets a
 * sentence that says so; its facts still show.
 */
export function auditView(entry: AuditEntry): AuditView {
  const { actor, target } = entry;
  const people = [actor, target]
    .filter((person): person is User => person !== undefined)
    .map((person) => ({ name: person.displayName, id: String(person.id) }));
  const game =
    entry.action === AuditAction.DELETE_GAME
      ? { id: String(entry.gameId), phase: phaseOf(entry.gamePhase) }
      : null;
  return { sentence: sentenceOf(entry), people, game };
}

function sentenceOf(entry: AuditEntry): AuditSentence {
  const { actor, target } = entry;
  switch (entry.action) {
    case AuditAction.GRANT_ADMIN:
      if (actor && target) {
        return {
          kind: "granted",
          actor: actor.displayName,
          target: target.displayName,
        };
      }
      break;
    case AuditAction.REVOKE_ADMIN:
      if (actor && target) {
        return {
          kind: "revoked",
          actor: actor.displayName,
          target: target.displayName,
        };
      }
      break;
    case AuditAction.DELETE_GAME:
      if (actor && entry.gameName !== "") {
        return {
          kind: "deleted",
          actor: actor.displayName,
          game: entry.gameName,
        };
      }
      break;
    case AuditAction.BOOTSTRAP_ADMIN:
      if (target) return { kind: "bootstrapped", target: target.displayName };
      break;
    default:
      break;
  }
  return { kind: "unknown" };
}

function phaseOf(phase: Phase): AuditPhase | null {
  switch (phase) {
    case Phase.PREGAME:
      return "notStarted";
    case Phase.BIDDING:
    case Phase.TRUMP_SELECTION:
    case Phase.PLAYING:
      return "inProgress";
    case Phase.FINISHED:
      return "finished";
    case Phase.ABANDONED:
      return "abandoned";
    default:
      return null;
  }
}
