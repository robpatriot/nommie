// @vitest-environment jsdom
import { act, fireEvent, screen, within } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import type { User } from "../gen/nommie/v1/user_pb";
import { driveStreams, type UserStreams } from "../test/drivenStreams";
import { settle } from "../test/fakeClock";
import {
  aUser,
  createFakeServer,
  serverError,
  someSettings,
} from "../test/fakeServer";
import { renderApp, t } from "../test/renderApp";

interface Call {
  readonly displayName: string;
  readonly answer: (user: User) => void;
  readonly answerWithoutUser: () => void;
  readonly fail: (error: unknown) => void;
}

const TRACE = "fedcba9876543210fedcba9876543210";

function setup() {
  const users: UserStreams = driveStreams();
  const calls: Call[] = [];
  const server = createFakeServer({
    user: {
      getMe: () => ({ user: aUser(), settings: someSettings() }),
      watchUser: users.handler,
      setDisplayName: (request) =>
        new Promise<{ user?: User }>((resolve, reject) => {
          calls.push({
            displayName: request.displayName,
            answer: (user) => {
              resolve({ user });
            },
            answerWithoutUser: () => {
              resolve({});
            },
            fail: reject,
          });
        }),
    },
  });
  const app = renderApp({ server, path: "/settings" });
  const flush = () =>
    act(async () => {
      await settle();
    });
  return {
    ...app,
    users,
    calls,
    flush,
    async load() {
      await screen.findByRole("heading", { level: 1 });
      await vi.waitFor(() => {
        expect(users.open()).toBe(1);
      });
    },
    type(text: string) {
      fireEvent.change(field(), { target: { value: text } });
    },
    /** Enter in the field: the form's submit, as the browser makes it. */
    async enter() {
      fireEvent.submit(form());
      await flush();
    },
    async save() {
      fireEvent.click(saveButton());
      await flush();
    },
    async account(name: string) {
      await act(async () => {
        users.send({
          message: {
            case: "account",
            value: { user: aUser({ displayName: name }) },
          },
        });
        await settle();
      });
    },
  };
}

const field = () =>
  screen.getByLabelText<HTMLInputElement>(t("settings.displayName.label"));
const form = () => {
  const found = field().closest("form");
  if (!found) throw new Error("the field is in no form");
  return found;
};
const saveButton = () => {
  const found = form().querySelector<HTMLButtonElement>(
    'button[type="submit"]',
  );
  if (!found) throw new Error("no submit button");
  return found;
};
const accountButton = (name: string) =>
  screen.getByRole("button", {
    name: t("header.account.menu", { name }),
  });
const invalidMessage = () =>
  screen.queryByText(t("settings.displayName.invalid"));

describe("the display name card", () => {
  it("is the page's first card, above the colour scheme card, with a labelled field and a Save button", async () => {
    const s = setup();
    await s.load();
    expect(
      screen
        .getAllByRole("heading", { level: 2 })
        .map((each) => each.textContent)
        .slice(0, 2),
    ).toEqual([
      t("settings.displayName.title"),
      t("settings.colourScheme.title"),
    ]);
    const card = field().closest("section");
    expect(card).toBe(
      screen
        .getByRole("heading", { name: t("settings.displayName.title") })
        .closest("section"),
    );
    expect(field().type).toBe("text");
    expect(
      within(card as HTMLElement).getByRole("button", {
        name: t("settings.displayName.save"),
      }),
    ).toBe(saveButton());
  });

  it("shows the current name when nothing is typed", async () => {
    const s = setup();
    await s.load();
    expect(field().value).toBe("Ada");
  });
});

describe("following the user stream", () => {
  it("shows a different name from an account message while nothing is typed", async () => {
    const s = setup();
    await s.load();
    await s.account("Grace");
    expect(field().value).toBe("Grace");
  });

  it("leaves typed text as it is when an account message brings a different name", async () => {
    const s = setup();
    await s.load();
    s.type("Hopper");
    await s.account("Grace");
    expect(field().value).toBe("Hopper");
  });
});

describe("when Save is available", () => {
  it.each(["Ada", "  Ada  ", "Ada\t"])(
    "disables Save and sends nothing on Enter for %j, which tidies to the current name, and keeps the text",
    async (text) => {
      const s = setup();
      await s.load();
      s.type(text);
      expect(saveButton().disabled).toBe(true);
      await s.enter();
      expect(s.calls).toHaveLength(0);
      expect(field().value).toBe(text);
    },
  );

  it("disables Save with nothing typed", async () => {
    const s = setup();
    await s.load();
    expect(saveButton().disabled).toBe(true);
  });

  it("enables Save when the tidied text differs from the current name", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    expect(saveButton().disabled).toBe(false);
  });

  it("disables Save and makes the field read-only, keeping its focus, while a call is unanswered", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    field().focus();
    await s.save();
    expect(s.calls).toHaveLength(1);
    expect(saveButton().disabled).toBe(true);
    expect(field().readOnly).toBe(true);
    expect(field().disabled).toBe(false);
    expect(document.activeElement).toBe(field());
    expect(field().value).toBe("Grace");
  });

  it("makes the field editable again once the call is answered", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    await s.save();
    s.calls[0]?.answer(aUser({ displayName: "Grace" }));
    await s.flush();
    expect(field().readOnly).toBe(false);
  });
});

describe("sending", () => {
  it("sends the text as typed, untidied, when Save is pressed", async () => {
    const s = setup();
    await s.load();
    s.type("  Grace   Hopper ");
    await s.save();
    expect(s.calls.map((call) => call.displayName)).toEqual([
      "  Grace   Hopper ",
    ]);
  });

  it("sends the text as typed on Enter", async () => {
    const s = setup();
    await s.load();
    s.type("  Grace   Hopper ");
    await s.enter();
    expect(s.calls.map((call) => call.displayName)).toEqual([
      "  Grace   Hopper ",
    ]);
  });

  it("sends nothing on leaving the field", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    fireEvent.blur(field());
    await s.flush();
    expect(s.calls).toHaveLength(0);
  });

  it.each([
    ["1 character", "G"],
    ["20 characters", "a".repeat(20)],
    ["20 emoji (40 UTF-16 units)", "😀".repeat(20)],
    [
      "20 characters after tidying",
      "  " + "a".repeat(9) + "   " + "b".repeat(10),
    ],
  ])("sends %s", async (_what, text) => {
    const s = setup();
    await s.load();
    s.type(text);
    await s.save();
    expect(s.calls.map((call) => call.displayName)).toEqual([text]);
    expect(field().getAttribute("aria-invalid")).toBeNull();
  });

  it("sends nothing more for a second press of Save or Enter while a call is unanswered", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    await s.save();
    await s.save();
    await s.enter();
    fireEvent.submit(form());
    fireEvent.submit(form());
    await s.flush();
    expect(s.calls).toHaveLength(1);
  });
});

describe("a name the page refuses", () => {
  it.each([
    ["only spaces", "     "],
    ["21 characters", "a".repeat(21)],
    ["21 emoji", "😀".repeat(21)],
    ["21 characters after tidying", "a".repeat(10) + "  " + "b".repeat(10)],
  ])(
    "%s: sends nothing on Save, flags the field and says why",
    async (_w, text) => {
      const s = setup();
      await s.load();
      s.type(text);
      await s.save();
      expect(s.calls).toHaveLength(0);
      expect(field().value).toBe(text);
      expect(field().getAttribute("aria-invalid")).toBe("true");
      const message = invalidMessage();
      expect(message).not.toBeNull();
      expect(message?.id).not.toBe("");
      expect(
        (field().getAttribute("aria-describedby") ?? "").split(" "),
      ).toContain(message?.id);
    },
  );

  it("does the same on Enter", async () => {
    const s = setup();
    await s.load();
    s.type("a".repeat(21));
    await s.enter();
    expect(s.calls).toHaveLength(0);
    expect(field().value).toBe("a".repeat(21));
    expect(field().getAttribute("aria-invalid")).toBe("true");
    expect(invalidMessage()).not.toBeNull();
  });

  it("is not flagged before Save or Enter", async () => {
    const s = setup();
    await s.load();
    s.type("a".repeat(21));
    expect(field().getAttribute("aria-invalid")).toBeNull();
    expect(invalidMessage()).toBeNull();
  });

  it("loses the flag and the message at the next edit, and keeps the text", async () => {
    const s = setup();
    await s.load();
    s.type("a".repeat(21));
    await s.save();
    expect(field().getAttribute("aria-invalid")).toBe("true");
    s.type("a".repeat(22));
    expect(field().getAttribute("aria-invalid")).toBeNull();
    expect(invalidMessage()).toBeNull();
    expect(field().value).toBe("a".repeat(22));
  });
});

describe("an answer", () => {
  it("changes the header and the field to the answered name, and holds no typed text", async () => {
    const s = setup();
    await s.load();
    s.type("  Grace   Hopper ");
    await s.save();
    // Not shown before the server has answered.
    expect(accountButton("Ada")).toBeTruthy();

    s.calls[0]?.answer(aUser({ displayName: "Grace Hopper" }));
    await s.flush();

    const button = accountButton("Grace Hopper");
    expect(button.textContent).toBe("GH");
    expect(field().value).toBe("Grace Hopper");
    expect(saveButton().disabled).toBe(true);

    fireEvent.click(button);
    await s.flush();
    expect(screen.getByText("Grace Hopper")).toBeTruthy();
  });

  it("lets the field follow the user stream again afterwards", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    await s.save();
    s.calls[0]?.answer(aUser({ displayName: "Grace" }));
    await s.flush();
    await s.account("Hopper");
    expect(field().value).toBe("Hopper");
  });
});

describe("a failure", () => {
  const alerts = () => screen.queryAllByRole("alert");

  it("is shown under the field with its message and trace id, keeps the text and raises no toast", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    await s.save();
    s.calls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();

    const shown = alerts();
    expect(shown).toHaveLength(1);
    const alert = shown[0] as HTMLElement;
    expect(form().contains(alert)).toBe(true);
    expect(within(alert).getByText(t("errors.INTERNAL"))).toBeTruthy();
    expect(within(alert).getByText(TRACE)).toBeTruthy();
    expect(
      within(
        screen.getByRole("region", { name: t("toast.region") }),
      ).queryAllByRole("alert"),
    ).toHaveLength(0);
    expect(field().value).toBe("Grace");
    expect(field().readOnly).toBe(false);
    expect(accountButton("Ada")).toBeTruthy();
  });

  it("is shown for a refusal of the server's own rules, such as a validation error", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    await s.save();
    s.calls[0]?.fail(serverError(ErrorCode.VALIDATION_ERROR, {}, TRACE));
    await s.flush();
    expect(alerts()).toHaveLength(1);
    expect(form().contains(alerts()[0] ?? null)).toBe(true);
    expect(field().value).toBe("Grace");
  });

  it("is shown for an answer that carries no user, and leaves the session's user as it was", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    await s.save();
    s.calls[0]?.answerWithoutUser();
    await s.flush();
    expect(alerts()).toHaveLength(1);
    expect(form().contains(alerts()[0] ?? null)).toBe(true);
    expect(accountButton("Ada")).toBeTruthy();
    expect(field().value).toBe("Grace");
  });

  it("is removed by editing the field", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    await s.save();
    s.calls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    expect(alerts()).toHaveLength(1);
    s.type("Graces");
    expect(alerts()).toHaveLength(0);
    expect(field().value).toBe("Graces");
  });

  it("is removed by pressing Save again", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    await s.save();
    s.calls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    expect(alerts()).toHaveLength(1);
    await s.save();
    expect(s.calls).toHaveLength(2);
    expect(alerts()).toHaveLength(0);
  });

  it("shows nothing under the field for UNAUTHENTICATED, which signs the person out", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    await s.save();
    s.calls[0]?.fail(serverError(ErrorCode.UNAUTHENTICATED, {}, TRACE));
    await s.flush();
    await screen.findByText(t("signIn.prompt"));
    expect(alerts()).toHaveLength(0);
    expect(screen.queryByLabelText(t("settings.displayName.label"))).toBeNull();
  });
});

describe("a failure after the server announced the typed name", () => {
  const alerts = () => screen.queryAllByRole("alert");
  const savedNotices = () =>
    within(
      screen.getByRole("region", { name: t("toast.region") }),
    ).queryAllByText(t("notice.saved.displayName"));

  it.each([
    ["an internal failure", ErrorCode.INTERNAL],
    ["a validation error", ErrorCode.VALIDATION_ERROR],
  ])(
    "after %s, shows the saved notice, no error, and the server's name in the field",
    async (_what, code) => {
      const s = setup();
      await s.load();
      s.type("  Grace   Hopper ");
      await s.save();
      await s.account("Grace Hopper");
      expect(savedNotices()).toHaveLength(0);
      s.calls[0]?.fail(serverError(code, {}, TRACE));
      await s.flush();
      expect(savedNotices()).toHaveLength(1);
      expect(alerts()).toHaveLength(0);
      expect(field().value).toBe("Grace Hopper");
      expect(saveButton().disabled).toBe(true);
      expect(field().readOnly).toBe(false);
      await s.account("Margaret");
      expect(field().value).toBe("Margaret");
    },
  );

  it("replaces an earlier saved notice rather than adding a second", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    await s.save();
    s.calls[0]?.answer(aUser({ displayName: "Grace" }));
    await s.flush();
    s.type("Hopper");
    await s.save();
    await s.account("Hopper");
    s.calls[1]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    expect(savedNotices()).toHaveLength(1);
    expect(alerts()).toHaveLength(0);
  });

  it("shows the error and removes the saved notice when the name in force differs", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    await s.save();
    s.calls[0]?.answer(aUser({ displayName: "Grace" }));
    await s.flush();
    expect(savedNotices()).toHaveLength(1);
    s.type("Hopper");
    await s.save();
    await s.account("Margaret");
    s.calls[1]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    expect(savedNotices()).toHaveLength(0);
    expect(alerts()).toHaveLength(1);
    expect(form().contains(alerts()[0] ?? null)).toBe(true);
    expect(field().value).toBe("Hopper");
  });
});

describe("a failure whose save the server stored after all", () => {
  const alerts = () => screen.queryAllByRole("alert");

  it.each([
    ["an internal failure", ErrorCode.INTERNAL],
    ["a validation error", ErrorCode.VALIDATION_ERROR],
  ])(
    "after %s, an account message with the tidied typed name removes the failure, shows the name, follows later account messages and leaves Save disabled",
    async (_what, code) => {
      const s = setup();
      await s.load();
      s.type("  Grace   Hopper ");
      await s.save();
      s.calls[0]?.fail(serverError(code, {}, TRACE));
      await s.flush();
      expect(alerts()).toHaveLength(1);

      await s.account("Grace Hopper");
      expect(alerts()).toHaveLength(0);
      expect(field().value).toBe("Grace Hopper");
      expect(saveButton().disabled).toBe(true);
      expect(field().readOnly).toBe(false);

      await s.account("Margaret");
      expect(field().value).toBe("Margaret");
      expect(alerts()).toHaveLength(0);
    },
  );

  it("after a failure, an account message with a different name leaves the failure and the typed text as they are", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    await s.save();
    s.calls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    expect(alerts()).toHaveLength(1);

    await s.account("Hopper");
    expect(alerts()).toHaveLength(1);
    expect(within(alerts()[0] as HTMLElement).getByText(TRACE)).toBeTruthy();
    expect(field().value).toBe("Grace");
    expect(saveButton().disabled).toBe(false);
  });

  it("after a failure with no user in the answer, an account message with the typed name removes the failure too", async () => {
    const s = setup();
    await s.load();
    s.type("Grace");
    await s.save();
    s.calls[0]?.answerWithoutUser();
    await s.flush();
    expect(alerts()).toHaveLength(1);

    await s.account("Grace");
    expect(alerts()).toHaveLength(0);
    expect(field().value).toBe("Grace");
    expect(saveButton().disabled).toBe(true);
  });
});
