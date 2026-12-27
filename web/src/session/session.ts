import { toApiError, type ApiError } from "../api/apiError";
import type { Api } from "../api/client";
import { newTraceId } from "../api/traceId";
import type { Settings, User } from "../gen/nommie/v1/user_pb";
import { Backoff, isTransient } from "../live/backoff";
import type { LiveDeps } from "../live/liveStream";
import { pause } from "../live/pause";

export type SessionState =
  | { readonly status: "loading" }
  | { readonly status: "signedIn"; readonly user: User }
  | { readonly status: "signedOut" }
  /** The user could not be read, for a reason other than being signed out. */
  | {
      readonly status: "failed";
      readonly error: ApiError;
      /** The user is being read again; the last error stands until it ends. */
      readonly retrying: boolean;
    }
  /** The server refused this page as too old. Final: only a reload ends it. */
  | { readonly status: "outdated" };

/**
 * Who is signed in. It is created outside React, which reads it through
 * `useSession`, so that the client of the API can report "signed out" to it
 * from any call.
 */
export interface Session {
  readonly get: () => SessionState;
  readonly subscribe: (listener: () => void) => () => void;
  /**
   * Reads the user from the server. A failure that waiting may cure is
   * retried by the back-off, with the "reconnecting" indicator, for as long
   * as it lasts. After a failure that waiting does not cure, reading again
   * keeps the state "failed" until it ends, so that the page saying so stays.
   */
  readonly load: () => Promise<void>;
  /** Records that nobody is signed in. */
  readonly signedOut: () => void;
  /** Records that the server refused this page as too old. */
  readonly outdated: () => void;
  /** Replaces the signed-in user, as the user stream says; else nothing. */
  readonly setUser: (user: User) => void;
}

/**
 * `onSettings` is handed the user's settings as `GetMe` gives them, before
 * the session says that the user is signed in, so that the first page is
 * drawn with them.
 */
export function createSession(
  api: Api,
  deps: LiveDeps,
  onSettings: (settings: Settings | undefined) => void,
): Session {
  let state: SessionState = { status: "loading" };
  const listeners = new Set<() => void>();

  // Once the page is outdated nothing else is recorded: a call already in
  // flight may still end, and `load` reacts to its own failure after the
  // client has reported it.
  const set = (next: SessionState) => {
    if (state.status === "outdated") return;
    state = next;
    for (const listener of listeners) {
      listener();
    }
  };

  return {
    get: () => state,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    async load() {
      set(
        state.status === "failed"
          ? { ...state, retrying: true }
          : { status: "loading" },
      );
      const source = deps.connectivity.source();
      const backoff = new Backoff(deps.random);
      const never = new AbortController().signal;
      try {
        for (;;) {
          try {
            const { user, settings } = await readMe(api);
            onSettings(settings);
            set({ status: "signedIn", user });
            return;
          } catch (reason) {
            // An error that is not an ApiError arose in the browser, with no
            // call of its own; it gets an id so that it can still be reported.
            const error = toApiError(reason, newTraceId());
            if (error.code === "UNAUTHENTICATED") {
              set({ status: "signedOut" });
              return;
            }
            if (!isTransient(error)) {
              set({ status: "failed", error, retrying: false });
              return;
            }
            source.down(error);
            const wait = backoff.after(error);
            await pause(deps.clock, deps.wake, wait.ms, never, wait.floor);
          }
        }
      } finally {
        source.close();
      }
    },
    signedOut() {
      set({ status: "signedOut" });
    },
    outdated() {
      set({ status: "outdated" });
    },
    setUser(user) {
      if (state.status === "signedIn") {
        set({ status: "signedIn", user });
      }
    },
  };
}

async function readMe(
  api: Api,
): Promise<{ user: User; settings: Settings | undefined }> {
  const response = await api.user.getMe({});
  if (!response.user) {
    throw new Error("GetMe answered without a user");
  }
  return { user: response.user, settings: response.settings };
}
