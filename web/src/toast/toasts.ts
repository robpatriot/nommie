import type { ApiError } from "../api/apiError";
import type { Clock } from "../live/clock";
import { NOTICE_MS } from "../live/timings";
import type { Change } from "../settings/settings";

/** A setting the settings page saves: one of the settings, or the display name. */
export type Setting = Change["case"] | "displayName";

/** Something that happened, said in a message of the `notice` group. */
export type Notice =
  | { readonly key: "linkCopied" }
  | { readonly key: "linkNotCopied" }
  | { readonly key: "codeNotCopied"; readonly code: string }
  | { readonly key: "gameDeleted"; readonly name: string }
  | { readonly key: "notJoinable"; readonly name: string }
  | { readonly key: "saved"; readonly setting: Setting };

/**
 * A message about a one-off event. An error toast stays until it is
 * dismissed, and shows the trace id of the failure. A notice goes by itself
 * after NOTICE_MS, or sooner when dismissed. A setting has at most one
 * "saved" notice: a new one replaces the one showing.
 */
export type Toast =
  | { readonly id: number; readonly kind: "error"; readonly error: ApiError }
  | { readonly id: number; readonly kind: "notice"; readonly notice: Notice };

/** The toasts on screen, created outside React like the session. */
export interface Toasts {
  readonly list: () => readonly Toast[];
  readonly subscribe: (listener: () => void) => () => void;
  readonly showError: (error: ApiError) => void;
  readonly showNotice: (notice: Notice) => void;
  /** Removes the setting's "saved" notice, if one is showing. */
  readonly clearSaved: (setting: Setting) => void;
  readonly dismiss: (id: number) => void;
}

export function createToasts(clock: Clock): Toasts {
  let toasts: readonly Toast[] = [];
  let nextId = 1;
  const listeners = new Set<() => void>();

  const set = (next: readonly Toast[]) => {
    toasts = next;
    for (const listener of listeners) {
      listener();
    }
  };
  const dismiss = (id: number) => {
    if (toasts.some((toast) => toast.id === id)) {
      set(toasts.filter((toast) => toast.id !== id));
    }
  };

  return {
    list: () => toasts,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    showError(error) {
      set([...toasts, { id: nextId++, kind: "error", error }]);
    },
    showNotice(notice) {
      const id = nextId++;
      const kept =
        notice.key === "saved" ? without(toasts, notice.setting) : toasts;
      set([...kept, { id, kind: "notice", notice }]);
      clock.setTimeout(() => {
        dismiss(id);
      }, NOTICE_MS);
    },
    clearSaved(setting) {
      const kept = without(toasts, setting);
      if (kept.length !== toasts.length) set(kept);
    },
    dismiss,
  };
}

/** The toasts but the setting's "saved" notice. */
function without(toasts: readonly Toast[], setting: Setting): readonly Toast[] {
  return toasts.filter(
    (toast) =>
      !(
        toast.kind === "notice" &&
        toast.notice.key === "saved" &&
        toast.notice.setting === setting
      ),
  );
}
