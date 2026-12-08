import { toApiError, type ApiError } from "../api/apiError";
import type { Api } from "../api/client";
import { newTraceId } from "../api/traceId";
import type { User } from "../gen/nommie/v1/user_pb";
import { Backoff, isTransient } from "../live/backoff";
import type { LiveDeps } from "../live/liveStream";
import { pause } from "../live/pause";

export type SessionState =
  | { readonly status: "loading" }
  | { readonly status: "signedIn"; readonly user: User }
  | { readonly status: "signedOut" }
  /** The user could not be read, for a reason other than being signed out. */
  | { readonly status: "failed"; readonly error: ApiError };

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
   * as it lasts.
   */
  readonly load: () => Promise<void>;
  /** Records that nobody is signed in. */
  readonly signedOut: () => void;
}

export function createSession(api: Api, deps: LiveDeps): Session {
  let state: SessionState = { status: "loading" };
  const listeners = new Set<() => void>();

  const set = (next: SessionState) => {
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
      set({ status: "loading" });
      const source = deps.connectivity.source();
      const backoff = new Backoff(deps.random);
      const never = new AbortController().signal;
      try {
        for (;;) {
          try {
            const user = await readUser(api);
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
              set({ status: "failed", error });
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
  };
}

async function readUser(api: Api): Promise<User> {
  const response = await api.user.getMe({});
  if (!response.user) {
    throw new Error("GetMe answered without a user");
  }
  return response.user;
}
