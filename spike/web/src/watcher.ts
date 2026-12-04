// A minimal version of the liveness rules in D-19. The clock and the stream
// opener are arguments, so the real implementation can be tested with fakes.

export type Message = { kind: "snapshot" | "heartbeat"; version: bigint; sentUnixMs: number };

export type WatcherEvent =
  | { type: "connecting"; attempt: number; lastVersion: bigint }
  | { type: "message"; kind: Message["kind"]; version: bigint; lagMs: number; first: boolean }
  | { type: "stale-ignored"; version: bigint }
  | { type: "silent"; quietMs: number }
  | { type: "ended" }
  | { type: "error"; message: string }
  | { type: "retry-in"; delayMs: number };

export type OpenStream = (lastVersion: bigint, signal: AbortSignal) => AsyncIterable<Message>;

export interface WatcherOptions {
  open: OpenStream;
  onEvent: (e: WatcherEvent) => void;
  /** Tear the stream down when nothing has arrived for this long. */
  silenceMs: number;
  backoffMinMs: number;
  backoffMaxMs: number;
}

export class Watcher {
  version = 0n;
  private stopped = false;
  private wake: (() => void) | undefined;

  constructor(private readonly opts: WatcherOptions) {}

  start(): void {
    void this.run();
  }

  stop(): void {
    this.stopped = true;
    this.wake?.();
  }

  /** Skip the current backoff wait, as focus and online events should. */
  retryNow(): void {
    this.wake?.();
  }

  private async run(): Promise<void> {
    let attempt = 0;
    while (!this.stopped) {
      attempt++;
      this.opts.onEvent({ type: "connecting", attempt, lastVersion: this.version });
      const gotMessage = await this.runOnce();
      if (this.stopped) return;
      // A connection that delivered something was healthy: retry at once.
      if (gotMessage) attempt = 0;
      const ceiling = Math.min(this.opts.backoffMaxMs, this.opts.backoffMinMs * 2 ** Math.max(0, attempt - 1));
      const delayMs = attempt === 0 ? 0 : Math.round(ceiling / 2 + Math.random() * (ceiling / 2));
      this.opts.onEvent({ type: "retry-in", delayMs });
      await new Promise<void>((resolve) => {
        const timer = setTimeout(resolve, delayMs);
        this.wake = () => {
          clearTimeout(timer);
          resolve();
        };
      });
      this.wake = undefined;
    }
  }

  /** Runs one connection to its end. Reports whether any message arrived. */
  private async runOnce(): Promise<boolean> {
    const abort = new AbortController();
    let gotMessage = false;
    let lastHeard = Date.now();
    let silent = false;
    // The client owns liveness: whatever the browser reports, a quiet stream
    // is torn down.
    const watchdog = setInterval(() => {
      const quietMs = Date.now() - lastHeard;
      if (quietMs > this.opts.silenceMs) {
        silent = true;
        this.opts.onEvent({ type: "silent", quietMs });
        abort.abort();
      }
    }, Math.max(50, this.opts.silenceMs / 10));

    try {
      for await (const msg of this.opts.open(this.version, abort.signal)) {
        lastHeard = Date.now();
        const first = !gotMessage;
        gotMessage = true;
        if (msg.version < this.version) {
          this.opts.onEvent({ type: "stale-ignored", version: msg.version });
          continue;
        }
        this.version = msg.version;
        this.opts.onEvent({
          type: "message",
          kind: msg.kind,
          version: msg.version,
          lagMs: Date.now() - msg.sentUnixMs,
          first,
        });
      }
      this.opts.onEvent({ type: "ended" });
    } catch (err) {
      if (!silent && !this.stopped) {
        this.opts.onEvent({ type: "error", message: err instanceof Error ? err.message : String(err) });
      }
    } finally {
      clearInterval(watchdog);
      abort.abort();
    }
    return gotMessage;
  }
}
