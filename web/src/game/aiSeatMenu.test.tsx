// @vitest-environment jsdom
import { create } from "@bufbuild/protobuf";
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  AiDifficulty,
  AiPersonality,
  OccupantSchema,
  Seat,
  type GameSnapshot,
  type Occupant,
} from "../gen/nommie/v1/game_pb";
import {
  driveStreams,
  type GameStreams,
  type UserStreams,
} from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import { aUser, createFakeServer, serverError } from "../test/fakeServer";
import { ai, human, pregameGame } from "../test/gameSnapshots";
import { renderApp, t } from "../test/renderApp";

interface Answer {
  readonly version: bigint;
}

/** An answer that the test gives, or refuses, when it chooses. */
function gate() {
  let release: (version: bigint) => void = () => undefined;
  let refuse: (error: unknown) => void = () => undefined;
  const promise = new Promise<Answer>((resolve, reject) => {
    release = (version) => {
      resolve({ version });
    };
    refuse = reject;
  });
  return { respond: () => promise, release, refuse };
}

function setup(
  respond: () => Answer | Promise<Answer> = () => ({ version: 0n }),
) {
  const games: GameStreams = driveStreams();
  const users: UserStreams = driveStreams();
  const server = createFakeServer({
    user: { getMe: () => ({ user: aUser() }), watchUser: users.handler },
    game: {
      watchGame: games.handler,
      addAI: () => respond(),
      changeAI: () => respond(),
      removeAI: () => respond(),
      setReady: () => respond(),
    },
  });
  const app = renderApp({ server, path: "/games/7" });
  let version = 0n;
  return {
    ...app,
    server,
    async show(game: GameSnapshot, at?: bigint) {
      await vi.waitFor(() => {
        expect(games.open()).toBe(1);
      });
      version = at ?? version + 1n;
      game.version = version;
      await act(async () => {
        games.send({ message: { case: "snapshot", value: game } });
        await settle();
      });
    },
    requests: (procedure: string) =>
      server.received
        .filter((call) => call.procedure.endsWith(`/${procedure}`))
        .map((call) => call.message),
    async settled() {
      await act(async () => {
        await settle();
      });
    },
  };
}

function aiOf(personality: AiPersonality): Occupant {
  return create(OccupantSchema, {
    kind: {
      case: "ai",
      value: { personality, difficulty: AiDifficulty.STRONG },
    },
  });
}

const SAM = human(1, "Sam");
const KIM = human(2, "Kim");

/** Sam hosts; seat 2 is a Random player, seat 3 a Reckoner, seat 4 unspecified. */
const HOST = () =>
  pregameGame({
    seats: [
      SAM,
      aiOf(AiPersonality.RANDOM),
      aiOf(AiPersonality.RECKONER),
      aiOf(AiPersonality.UNSPECIFIED),
    ],
    viewer: Seat.SEAT_1,
  });

const select = (n: number) =>
  screen.getByRole<HTMLSelectElement>("combobox", {
    name: t("setup.ai.player.label", { n }),
  });

/** The words of the option the select shows. */
function shown(el: HTMLSelectElement): string {
  return el.selectedOptions[0]?.textContent ?? "";
}

function choose(el: HTMLSelectElement, words: string) {
  const option = [...el.options].find((each) => each.textContent === words);
  if (!option) throw new Error(`no option ${words}`);
  fireEvent.change(el, { target: { value: option.value } });
}

const RECKONER = () => t("setup.ai.player.reckoner");
const RANDOM = () => t("setup.ai.player.random");

describe("the select on an AI seat's row", () => {
  it("is one combobox on each AI row, named for its seat, with Reckoner then Random", async () => {
    const room = setup();
    await room.show(HOST());
    await screen.findByText(t("setup.ai.title"));

    expect(screen.getAllByRole("combobox")).toHaveLength(3);
    for (const n of [2, 3, 4]) {
      const el = select(n);
      expect([...el.options].map((o) => o.textContent)).toEqual([
        RECKONER(),
        RANDOM(),
      ]);
    }
  });

  it("follows the snapshot: Random for RANDOM, Reckoner for RECKONER and UNSPECIFIED", async () => {
    const room = setup();
    await room.show(HOST());
    await screen.findByText(t("setup.ai.title"));

    expect(shown(select(2))).toBe(RANDOM());
    expect(shown(select(3))).toBe(RECKONER());
    expect(shown(select(4))).toBe(RECKONER());

    await room.show(
      pregameGame({
        seats: [
          SAM,
          aiOf(AiPersonality.RECKONER),
          aiOf(AiPersonality.RANDOM),
          null,
        ],
        viewer: Seat.SEAT_1,
      }),
    );
    expect(shown(select(2))).toBe(RECKONER());
    expect(shown(select(3))).toBe(RANDOM());
  });

  it.each([
    { seat: 2, to: () => RECKONER(), personality: AiPersonality.RECKONER },
    { seat: 3, to: () => RANDOM(), personality: AiPersonality.RANDOM },
    { seat: 4, to: () => RANDOM(), personality: AiPersonality.RANDOM },
  ])(
    "calls ChangeAI once for seat $seat with the latest version and strong",
    async ({ seat, to, personality }) => {
      const room = setup();
      await room.show(HOST(), 3n);
      await room.show(HOST(), 4n);
      await screen.findByText(t("setup.ai.title"));

      choose(select(seat), to());
      await room.settled();

      const calls = room.requests("ChangeAI");
      expect(calls).toHaveLength(1);
      expect(calls[0]).toMatchObject({
        gameId: 7n,
        version: 4n,
        seat: Seat[`SEAT_${String(seat)}` as keyof typeof Seat],
        personality,
        difficulty: AiDifficulty.STRONG,
      });
    },
  );

  it("is disabled, with every other room button, while any action is in hand", async () => {
    const answer = gate();
    const room = setup(answer.respond);
    await room.show(HOST());
    await screen.findByText(t("setup.ai.title"));
    for (const n of [2, 3, 4]) expect(select(n).disabled).toBe(false);

    fireEvent.click(
      screen.getByRole("button", { name: t("setup.ready.mark") }),
    );
    await room.settled();
    for (const n of [2, 3, 4]) expect(select(n).disabled).toBe(true);
    expect(
      screen.getByRole<HTMLButtonElement>("button", {
        name: t("setup.ai.remove", { n: 2 }),
      }).disabled,
    ).toBe(true);
  });

  it("is disabled while its own ChangeAI is out", async () => {
    const answer = gate();
    const room = setup(answer.respond);
    await room.show(HOST());
    await screen.findByText(t("setup.ai.title"));

    choose(select(3), RANDOM());
    await room.settled();
    for (const n of [2, 3, 4]) expect(select(n).disabled).toBe(true);
    expect(room.requests("ChangeAI")).toHaveLength(1);
  });

  it("shows the error toast when ChangeAI fails, and returns to the snapshot's value", async () => {
    const answer = gate();
    const room = setup(answer.respond);
    await room.show(HOST());
    await screen.findByText(t("setup.ai.title"));

    choose(select(3), RANDOM());
    await room.settled();
    await act(async () => {
      answer.refuse(serverError(ErrorCode.VERSION_CONFLICT));
      await settle();
    });

    expect(screen.getByRole("alert").textContent).toContain(
      t("errors.VERSION_CONFLICT"),
    );
    expect(shown(select(3))).toBe(RECKONER());
    expect(select(3).disabled).toBe(false);
  });

  it.each([
    [
      "a seated guest",
      () =>
        pregameGame({
          seats: [SAM, KIM, ai(), null],
          hostUserId: 2,
          viewer: Seat.SEAT_1,
        }),
    ],
    [
      "a viewer with no seat",
      () => pregameGame({ seats: [SAM, ai(), null, null], hostUserId: 1 }),
    ],
  ])("is not shown to %s", async (_n, game) => {
    const room = setup();
    await room.show(game());
    await screen.findByText(t("setup.ai.notHost"));
    expect(screen.queryAllByRole("combobox")).toHaveLength(0);
  });

  it("is the only control of an AI player: no difficulty control anywhere", async () => {
    const room = setup();
    await room.show(HOST());
    await screen.findByText(t("setup.ai.title"));

    expect(screen.getAllByRole("combobox")).toHaveLength(3);
    for (const role of ["listbox", "menu", "slider", "radio", "spinbutton"]) {
      expect(screen.queryAllByRole(role), role).toHaveLength(0);
    }
    for (const word of ["Strong", "Medium", "Weak"]) {
      expect(screen.queryAllByText(new RegExp(word, "i")), word).toHaveLength(
        0,
      );
    }
    expect(within(document.body).queryAllByRole("combobox")).toHaveLength(3);
  });
});
