import type { ApiError } from "../api/apiError";

/**
 * A message about a one-off event. An error toast stays until it is
 * dismissed, and shows the trace id of the failure.
 */
export interface Toast {
  readonly id: number;
  readonly kind: "error";
  readonly error: ApiError;
}

/** The toasts on screen, created outside React like the session. */
export interface Toasts {
  readonly list: () => readonly Toast[];
  readonly subscribe: (listener: () => void) => () => void;
  readonly showError: (error: ApiError) => void;
  readonly dismiss: (id: number) => void;
}

export function createToasts(): Toasts {
  let toasts: readonly Toast[] = [];
  let nextId = 1;
  const listeners = new Set<() => void>();

  const set = (next: readonly Toast[]) => {
    toasts = next;
    for (const listener of listeners) {
      listener();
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
    dismiss(id) {
      set(toasts.filter((toast) => toast.id !== id));
    },
  };
}
