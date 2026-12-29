import { describe, expect, it } from "vitest";
import { ApiError } from "../api/apiError";
import type { Api } from "../api/client";
import { ErrorCode } from "../gen/nommie/v1/error_pb";
import {
  Locale,
  Theme,
  type SetSettingRequest,
  type Settings,
} from "../gen/nommie/v1/user_pb";
import { createFakeClock, settle } from "../test/fakeClock";
import { serverError, someSettings } from "../test/fakeServer";
import { createToasts, type Toast } from "../toast/toasts";
import { createSettings, type Change } from "./settings";

interface Call {
  readonly setting: SetSettingRequest["setting"];
  readonly answer: (settings?: Settings) => void;
  readonly fail: (error: unknown) => void;
}

/** The settings store on a real toast list, with calls answered by the test. */
function storeSetup() {
  const toasts = createToasts(createFakeClock());
  const calls: Call[] = [];
  const api = {
    user: {
      setSetting: (request: SetSettingRequest) =>
        new Promise<{ settings: Settings | undefined }>((resolve, reject) => {
          calls.push({
            setting: request.setting,
            answer: (settings) => {
              resolve({ settings });
            },
            fail: reject,
          });
        }),
    },
  } as unknown as Api;
  const store = createSettings(api, toasts, null);
  return {
    toasts,
    calls,
    change: (change: Change) => {
      store.change(change);
    },
    failures: () => store.failures(),
    reset: () => {
      store.reset();
    },
    /** What the server says, by GetMe or an account message. */
    receive: (settings: Settings | undefined) => {
      store.receive(settings);
    },
    /** Answers the call at `index` successfully and lets the store react. */
    async answer(index: number, settings?: Settings) {
      calls[index]?.answer(settings);
      await settle();
    },
    async fail(index: number, code: ErrorCode = ErrorCode.INTERNAL) {
      calls[index]?.fail(serverError(code));
      await settle();
    },
  };
}

/** What each toast is about, oldest first. */
const shown = (list: readonly Toast[]) =>
  list.map((toast) =>
    toast.kind === "error"
      ? "error"
      : toast.notice.key === "saved"
        ? `saved:${toast.notice.setting}`
        : `notice:${toast.notice.key}`,
  );

describe("a setting stored", () => {
  it("raises a notice naming the setting, only once answered", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await settle();
    expect(shown(s.toasts.list())).toEqual([]);
    await s.answer(0);
    expect(shown(s.toasts.list())).toEqual(["saved:theme"]);
  });
});

describe("a newer value waiting", () => {
  it("raises no toast for the first answer, and one for the newest value's", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    await s.answer(0);
    expect(s.calls).toHaveLength(2);
    expect(shown(s.toasts.list())).toEqual([]);
    await s.answer(1);
    expect(shown(s.toasts.list())).toEqual(["saved:theme"]);
  });

  it("raises the toast at the first answer when the waiting value equals it", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(0);
    expect(s.calls).toHaveLength(1);
    expect(shown(s.toasts.list())).toEqual(["saved:theme"]);
  });
});

describe("a failed call", () => {
  it("raises no toast and is kept by the store under its setting", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.fail(0);
    expect(shown(s.toasts.list())).toEqual([]);
    const failures = s.failures();
    expect(Object.keys(failures)).toEqual(["theme"]);
    expect(failures.theme).toBeInstanceOf(ApiError);
    expect(failures.theme?.code).toBe("INTERNAL");
  });

  it("removes that setting's saved notice, and no other", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.answer(0);
    s.change({ case: "locale", value: Locale.FR_FR });
    await s.answer(1);
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    await s.fail(2);
    expect(shown(s.toasts.list())).toEqual(["saved:locale"]);
  });
});

describe("a kept failure", () => {
  it("goes when the setting is changed to a different value", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    await s.fail(0);
    s.change({ case: "theme", value: Theme.HIGH_ROLLER });
    expect(s.failures()).toEqual({});
  });

  it("goes for a setting whose server value moved, and stays for one that did not", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    s.change({ case: "pauseMs", value: 4000 });
    await s.fail(0);
    await s.fail(1);
    s.receive(someSettings({ pauseMs: 4000 }));
    expect(Object.keys(s.failures())).toEqual(["theme"]);
  });

  it("goes with every other on reset", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    s.change({ case: "pauseMs", value: 4000 });
    await s.fail(0);
    await s.fail(1);
    expect(Object.keys(s.failures())).toHaveLength(2);
    s.reset();
    expect(s.failures()).toEqual({});
  });
});

describe("a failed call whose value the server already holds", () => {
  it("keeps no failure and raises the saved notice", async () => {
    const s = storeSetup();
    s.change({ case: "theme", value: Theme.OLDTIME });
    s.receive(someSettings({ theme: Theme.OLDTIME }));
    await s.fail(0);
    expect(s.failures()).toEqual({});
    expect(shown(s.toasts.list())).toEqual(["saved:theme"]);
  });
});
