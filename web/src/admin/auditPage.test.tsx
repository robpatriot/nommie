// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { AuditAction, type AuditEntry } from "../gen/nommie/v1/admin_pb";
import { Phase } from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  emptyLobby,
  type UserStreams,
} from "../test/drivenStreams";
import { anAuditEntry } from "../test/admin";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer } from "../test/fakeServer";
import { noFinishedGames } from "../test/finishedGames";
import { renderApp, t } from "../test/renderApp";

const ADA = aUser({ id: 1n, displayName: "Ada", admin: true });
const KIM = aUser({ id: 2n, displayName: "Kim", admin: true });

/** The audit page, with `older` as the page after `entries` if it is given. */
function setup(entries: AuditEntry[], older?: AuditEntry[]) {
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: {
      getMe: () => ({
        user: aUser({ id: 1n, displayName: "Ada", admin: true }),
      }),
      watchUser: users.handler,
    },
    lobby: { watchLobby: emptyLobby, listFinishedGames: noFinishedGames },
    admin: {
      listAuditLog: ({ pageToken }) =>
        pageToken === "p2"
          ? { entries: older }
          : { entries, nextPageToken: older ? "p2" : "" },
      searchUsers: () => ({ users: [] }),
    },
  });
  const app = renderApp({ server, path: "/admin/audit" });
  return {
    ...app,
    server,
    async load() {
      await screen.findByRole("button", {
        name: t("header.account.menu", { name: "Ada" }),
      });
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
      await act(async () => {
        users.send({
          message: {
            case: "waitingGames",
            value: { gameIds: [], token: "w" },
          },
        });
        await settle();
      });
    },
  };
}

const entry = (id: bigint, fields: Parameters<typeof anAuditEntry>[0] = {}) =>
  anAuditEntry({ id, ...fields });
const items = () => screen.queryAllByRole("listitem");
const sentences = () =>
  items().map((item) => item.querySelector("p")?.textContent);
const showMore = () => screen.queryByRole("button", { name: "Show more" });

const AT = Date.UTC(2026, 5, 1, 18, 30);

describe("the log", () => {
  it("shows each entry in the order sent: its sentence, its people, its time and a deleted game", async () => {
    const s = setup([
      entry(5n, {
        action: AuditAction.GRANT_ADMIN,
        actor: ADA,
        target: KIM,
        atMs: AT,
      }),
      entry(4n, {
        action: AuditAction.REVOKE_ADMIN,
        actor: ADA,
        target: KIM,
      }),
      entry(3n, {
        action: AuditAction.DELETE_GAME,
        actor: ADA,
        target: null,
        gameId: 7n,
        gameName: "Friday",
        gamePhase: Phase.PLAYING,
      }),
      entry(2n, {
        action: AuditAction.BOOTSTRAP_ADMIN,
        actor: null,
        target: KIM,
      }),
      entry(1n, { action: AuditAction.UNSPECIFIED }),
    ]);
    await s.load();
    await screen.findAllByRole("listitem");
    expect(sentences()).toEqual([
      t("admin.audit.granted", { actor: "Ada", target: "Kim" }),
      t("admin.audit.revoked", { actor: "Ada", target: "Kim" }),
      t("admin.audit.deleted", { actor: "Ada", game: "Friday" }),
      t("admin.audit.bootstrapped", { target: "Kim" }),
      t("admin.audit.unknown"),
    ]);
    const [grant, , deletion] = items();
    const granted = within(grant as HTMLElement);
    for (const person of [
      { name: "Ada", id: "1" },
      { name: "Kim", id: "2" },
    ]) {
      expect(granted.getByText(t("admin.audit.person", person))).toBeTruthy();
    }
    expect(grant?.querySelector("time")?.getAttribute("datetime")).toBe(
      new Date(AT).toISOString(),
    );
    const deleted = within(deletion as HTMLElement);
    expect(deleted.getByText(t("lobby.card.game", { id: "7" }))).toBeTruthy();
    expect(deleted.getByText(t("admin.audit.phase.inProgress"))).toBeTruthy();
  });

  it("adds the next page below on Show more", async () => {
    const s = setup(
      [entry(2n, { action: AuditAction.GRANT_ADMIN, actor: ADA, target: KIM })],
      [
        entry(1n, {
          action: AuditAction.REVOKE_ADMIN,
          actor: ADA,
          target: KIM,
        }),
      ],
    );
    await s.load();
    await screen.findAllByRole("listitem");
    await act(async () => {
      fireEvent.click(showMore() as HTMLElement);
      await settle();
    });
    expect(sentences()).toEqual([
      t("admin.audit.granted", { actor: "Ada", target: "Kim" }),
      t("admin.audit.revoked", { actor: "Ada", target: "Kim" }),
    ]);
    expect(showMore()).toBeNull();
  });

  it("says nothing has been recorded when answered with no entries", async () => {
    const s = setup([]);
    await s.load();
    expect(await screen.findByText(t("admin.audit.empty"))).toBeTruthy();
    expect(items()).toEqual([]);
    expect(showMore()).toBeNull();
  });
});
