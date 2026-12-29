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
const savedNotices = () =>
  within(
    screen.getByRole("region", { name: t("toast.region") }),
  ).queryAllByText(t("notice.saved.displayName"));
const invalidMessage = () =>
  screen.queryByText(t("settings.displayName.invalid"));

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
  it("disables Save and sends nothing on Enter for text that tidies to the current name", async () => {
    const s = setup();
    await s.load();
    s.type("  Ada  ");
    expect(saveButton().disabled).toBe(true);
    await s.enter();
    expect(s.calls).toHaveLength(0);
    expect(field().value).toBe("  Ada  ");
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
    expect(field().readOnly).toBe(false);
    expect(saveButton().disabled).toBe(true);
    expect(savedNotices()).toHaveLength(1);

    fireEvent.click(button);
    await s.flush();
    expect(screen.getByText("Grace Hopper")).toBeTruthy();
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
});

describe("a failure after the server announced the typed name", () => {
  const alerts = () => screen.queryAllByRole("alert");

  it("shows the saved notice, no error, and the server's name in the field", async () => {
    const s = setup();
    await s.load();
    s.type("  Grace   Hopper ");
    await s.save();
    await s.account("Grace Hopper");
    expect(savedNotices()).toHaveLength(0);
    s.calls[0]?.fail(serverError(ErrorCode.INTERNAL, {}, TRACE));
    await s.flush();
    expect(savedNotices()).toHaveLength(1);
    expect(alerts()).toHaveLength(0);
    expect(field().value).toBe("Grace Hopper");
    expect(saveButton().disabled).toBe(true);
    expect(field().readOnly).toBe(false);
    await s.account("Margaret");
    expect(field().value).toBe("Margaret");
  });
});
