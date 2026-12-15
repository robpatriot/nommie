import { describe, expect, it } from "vitest";
import { AuditAction } from "../gen/nommie/v1/admin_pb";
import { Phase } from "../gen/nommie/v1/game_pb";
import { anAuditEntry } from "../test/admin";
import { aUser } from "../test/fakeServer";
import { auditView } from "./auditModel";

const ADA = aUser({ id: 1n, displayName: "Ada", admin: true });
const KIM = aUser({ id: 2n, displayName: "Kim" });
const UNKNOWN = { kind: "unknown" };

describe("the sentence", () => {
  it("names the actor and the target of a grant", () => {
    const view = auditView(
      anAuditEntry({
        action: AuditAction.GRANT_ADMIN,
        actor: ADA,
        target: KIM,
      }),
    );
    expect(view.sentence).toEqual({
      kind: "granted",
      actor: "Ada",
      target: "Kim",
    });
  });

  it("names the actor and the target of a revoke", () => {
    const view = auditView(
      anAuditEntry({
        action: AuditAction.REVOKE_ADMIN,
        actor: ADA,
        target: KIM,
      }),
    );
    expect(view.sentence).toEqual({
      kind: "revoked",
      actor: "Ada",
      target: "Kim",
    });
  });

  it("names the actor and the game of a deletion", () => {
    const view = auditView(
      anAuditEntry({
        action: AuditAction.DELETE_GAME,
        actor: ADA,
        target: null,
        gameId: 7n,
        gameName: "Friday",
      }),
    );
    expect(view.sentence).toEqual({
      kind: "deleted",
      actor: "Ada",
      game: "Friday",
    });
  });

  it("names the target of a bootstrap", () => {
    const view = auditView(
      anAuditEntry({
        action: AuditAction.BOOTSTRAP_ADMIN,
        actor: null,
        target: KIM,
      }),
    );
    expect(view.sentence).toEqual({ kind: "bootstrapped", target: "Kim" });
  });

  it.each([
    ["an action this page does not know", { action: AuditAction.UNSPECIFIED }],
    [
      "a grant sent without a target",
      { action: AuditAction.GRANT_ADMIN, target: null },
    ],
    [
      "a grant sent without an actor",
      { action: AuditAction.GRANT_ADMIN, actor: null },
    ],
    [
      "a revoke sent without a target",
      { action: AuditAction.REVOKE_ADMIN, target: null },
    ],
    [
      "a revoke sent without an actor",
      { action: AuditAction.REVOKE_ADMIN, actor: null },
    ],
    [
      "a deletion sent without an actor",
      {
        action: AuditAction.DELETE_GAME,
        actor: null,
        target: null,
        gameName: "Friday",
      },
    ],
    [
      "a deletion sent with an empty game name",
      {
        action: AuditAction.DELETE_GAME,
        target: null,
        gameName: "",
      },
    ],
    [
      "a bootstrap sent without a target",
      { action: AuditAction.BOOTSTRAP_ADMIN, actor: null, target: null },
    ],
  ] as const)("is the unknown sentence for %s", (_what, fields) => {
    expect(auditView(anAuditEntry(fields)).sentence).toEqual(UNKNOWN);
  });
});

describe("the facts", () => {
  it("lists the actor first and then the target", () => {
    const view = auditView(
      anAuditEntry({
        action: AuditAction.GRANT_ADMIN,
        actor: ADA,
        target: KIM,
      }),
    );
    expect(view.people).toEqual([
      { name: "Ada", id: "1" },
      { name: "Kim", id: "2" },
    ]);
  });

  it("lists only the people the entry was sent with", () => {
    expect(
      auditView(anAuditEntry({ actor: null, target: KIM })).people,
    ).toEqual([{ name: "Kim", id: "2" }]);
    expect(
      auditView(anAuditEntry({ actor: ADA, target: null })).people,
    ).toEqual([{ name: "Ada", id: "1" }]);
    expect(
      auditView(anAuditEntry({ actor: null, target: null })).people,
    ).toEqual([]);
  });

  it("lists the people of an entry whose sentence is the unknown one", () => {
    const view = auditView(
      anAuditEntry({
        action: AuditAction.UNSPECIFIED,
        actor: ADA,
        target: KIM,
      }),
    );
    expect(view.sentence).toEqual(UNKNOWN);
    expect(view.people).toHaveLength(2);
  });

  it("gives no game for an action that is not a deletion", () => {
    for (const action of [
      AuditAction.GRANT_ADMIN,
      AuditAction.REVOKE_ADMIN,
      AuditAction.BOOTSTRAP_ADMIN,
      AuditAction.UNSPECIFIED,
    ]) {
      expect(
        auditView(
          anAuditEntry({ action, gameId: 9n, gamePhase: Phase.FINISHED }),
        ).game,
      ).toBeNull();
    }
  });

  it.each([
    [Phase.PREGAME, "notStarted"],
    [Phase.BIDDING, "inProgress"],
    [Phase.TRUMP_SELECTION, "inProgress"],
    [Phase.PLAYING, "inProgress"],
    [Phase.FINISHED, "finished"],
    [Phase.ABANDONED, "abandoned"],
    [Phase.UNSPECIFIED, null],
  ] as const)(
    "gives the state of a deleted game in phase %s as %s",
    (gamePhase, phase) => {
      const view = auditView(
        anAuditEntry({
          action: AuditAction.DELETE_GAME,
          target: null,
          gameId: 12n,
          gameName: "Friday",
          gamePhase,
        }),
      );
      expect(view.game).toEqual({ id: "12", phase });
    },
  );

  it("gives the game of a deletion whose sentence is the unknown one", () => {
    const view = auditView(
      anAuditEntry({
        action: AuditAction.DELETE_GAME,
        target: null,
        gameId: 12n,
        gameName: "",
        gamePhase: Phase.ABANDONED,
      }),
    );
    expect(view.sentence).toEqual(UNKNOWN);
    expect(view.game).toEqual({ id: "12", phase: "abandoned" });
  });
});
