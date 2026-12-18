import type { Wake } from "./wake";

/**
 * Whether a page other than this one has been published, so that a reload
 * is worth offering. The page never reloads itself: the person may put the
 * offer off.
 */
export interface Update {
  /** Whether the offer to reload shows. */
  readonly get: () => boolean;
  readonly subscribe: (listener: () => void) => () => void;
  /** Puts the offer off until a page other than the one offered is published. */
  readonly later: () => void;
  /**
   * Reads the published page's id, unless a read is already under way.
   * Called on a wake-up and whenever a stream reconnects; nothing else
   * checks.
   */
  readonly check: () => void;
}

export interface UpdateOptions {
  /** This page's build id; `""` for none, which never checks. */
  readonly own: string;
  /** The published page's build id, or null when it carries none. */
  readonly read: () => Promise<string | null>;
  readonly wake: Wake;
  /** False while the page may not call the server: it is outdated. */
  readonly active: () => boolean;
}

/**
 * Offers a reload once a read finds that the published page differs from
 * this one. Differs, not "is newer": after a rollback, pages of the
 * withdrawn build are offered one too. A read that fails, or finds no id,
 * changes nothing and is retried by the next check; nothing the person is
 * doing depends on it.
 */
export function createUpdate({
  own,
  read,
  wake,
  active,
}: UpdateOptions): Update {
  // The latest id a read found, and the one last put off. Only in memory:
  // a reload loads the page that was offered anyway.
  let published: string | null = null;
  let dismissed: string | null = null;
  // Changed while a read is awaited, so a field: the linter would read a
  // plain variable as never changing.
  const reading = { now: false };
  const listeners = new Set<() => void>();

  const shows = () =>
    published !== null && published !== own && published !== dismissed;

  const change = (apply: () => void) => {
    const before = shows();
    apply();
    if (shows() !== before) {
      for (const listener of listeners) {
        listener();
      }
    }
  };

  const check = () => {
    if (own === "" || !active() || reading.now) return;
    reading.now = true;
    void (async () => {
      try {
        const id = await read();
        if (id !== null) {
          change(() => {
            published = id;
          });
        }
      } catch {
        // Silent: the next wake-up or reconnect reads again.
      } finally {
        reading.now = false;
      }
    })();
  };

  wake.subscribe(check);

  return {
    get: shows,
    subscribe(listener) {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    later() {
      change(() => {
        dismissed = published;
      });
    },
    check,
  };
}
