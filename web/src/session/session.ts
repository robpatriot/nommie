import { ApiError, toApiError } from "../api/apiError";
import type { Api } from "../api/client";
import { newTraceId } from "../api/traceId";
import type { User } from "../gen/nommie/v1/user_pb";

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
  /** Reads the user from the server. */
  readonly load: () => Promise<void>;
  /** Records that nobody is signed in. */
  readonly signedOut: () => void;
}

export function createSession(api: Api): Session {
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
      try {
        const user = await readUser(api);
        set({ status: "signedIn", user });
      } catch (reason) {
        if (reason instanceof ApiError && reason.code === "UNAUTHENTICATED") {
          set({ status: "signedOut" });
          return;
        }
        // An error that is not an ApiError arose in the browser, with no
        // call of its own; it gets an id so that it can still be reported.
        set({ status: "failed", error: toApiError(reason, newTraceId()) });
      }
    },
    signedOut() {
      set({ status: "signedOut" });
    },
  };
}

/** A read that failed to reach the server is tried once more. */
async function readUser(api: Api): Promise<User> {
  let response;
  try {
    response = await api.user.getMe({});
  } catch (reason) {
    if (!(reason instanceof ApiError && reason.code === "NETWORK_ERROR")) {
      throw reason;
    }
    response = await api.user.getMe({});
  }
  if (!response.user) {
    throw new Error("GetMe answered without a user");
  }
  return response.user;
}
