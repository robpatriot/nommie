import type { MessageInitShape } from "@bufbuild/protobuf";
import type { ConnectError, HandlerContext } from "@connectrpc/connect";
import type {
  WatchGameRequest,
  WatchGameResponseSchema,
} from "../gen/nommie/v1/game_service_pb";
import type {
  WatchLobbyRequest,
  WatchLobbyResponseSchema,
} from "../gen/nommie/v1/lobby_pb";
import type {
  WatchUserRequest,
  WatchUserResponseSchema,
} from "../gen/nommie/v1/user_pb";

/**
 * A server stream that a test drives: each one opened waits until the test
 * sends it a message, fails it, or ends it. Until then it is silent but
 * open, as a dead connection is.
 */
export interface DrivenStreams<Req, Res> {
  /** The fake server's handler of the method. */
  readonly handler: (
    request: Req,
    context: HandlerContext,
  ) => AsyncIterable<Res>;
  /** The request of every stream opened, oldest first. */
  readonly requests: readonly Req[];
  /** How many are open now. */
  readonly open: () => number;
  /** Sends a message on the stream opened last. */
  readonly send: (message: Res) => void;
  /** Ends the stream opened last with an error, as the server's code does. */
  readonly fail: (error: ConnectError) => void;
  /** Ends the stream opened last cleanly, as a stopping server does. */
  readonly end: () => void;
}

type Event<Res> =
  | { readonly kind: "message"; readonly message: Res }
  | { readonly kind: "fail"; readonly error: ConnectError }
  | { readonly kind: "end" };

interface Open<Res> {
  readonly events: Event<Res>[];
  wake: () => void;
}

export function driveStreams<Req, Res>(): DrivenStreams<Req, Res> {
  const requests: Req[] = [];
  const open: Open<Res>[] = [];

  const push = (event: Event<Res>) => {
    const stream = open.at(-1);
    if (!stream) {
      throw new Error("no stream is open");
    }
    stream.events.push(event);
    stream.wake();
  };

  return {
    requests,
    open: () => open.length,
    send: (message) => {
      push({ kind: "message", message });
    },
    fail: (error) => {
      push({ kind: "fail", error });
    },
    end: () => {
      push({ kind: "end" });
    },
    async *handler(request, context) {
      requests.push(request);
      const stream: Open<Res> = { events: [], wake: () => undefined };
      open.push(stream);
      try {
        for (;;) {
          let event = stream.events.shift();
          while (!event) {
            if (context.signal.aborted) {
              return;
            }
            await new Promise<void>((resolve) => {
              stream.wake = resolve;
              context.signal.addEventListener("abort", () => {
                resolve();
              });
            });
            event = stream.events.shift();
          }
          if (event.kind === "fail") {
            throw event.error;
          }
          if (event.kind === "end") {
            return;
          }
          yield event.message;
        }
      } finally {
        open.splice(open.indexOf(stream), 1);
      }
    },
  };
}

export type GameStreams = DrivenStreams<
  WatchGameRequest,
  MessageInitShape<typeof WatchGameResponseSchema>
>;
export type UserStreams = DrivenStreams<
  WatchUserRequest,
  MessageInitShape<typeof WatchUserResponseSchema>
>;
export type LobbyStreams = DrivenStreams<
  WatchLobbyRequest,
  MessageInitShape<typeof WatchLobbyResponseSchema>
>;

/**
 * A `WatchLobby` handler that sends three empty lists at once and then stays
 * open, for a test that opens the lobby and does not look at it. Without
 * one, the lobby's stream is refused and retried, and the reconnecting
 * indicator shows.
 */
export async function* emptyLobby(
  _request: WatchLobbyRequest,
  context: HandlerContext,
): AsyncIterable<MessageInitShape<typeof WatchLobbyResponseSchema>> {
  yield { message: { case: "lists", value: { token: "empty" } } };
  await new Promise<void>((resolve) => {
    context.signal.addEventListener("abort", () => {
      resolve();
    });
  });
}
