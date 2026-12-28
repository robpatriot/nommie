import {
  createClient,
  type Client,
  type StreamResponse,
  type Transport,
} from "@connectrpc/connect";
import { createConnectTransport } from "@connectrpc/connect-web";
import type { DescMessage, MessageShape } from "@bufbuild/protobuf";
import { AdminService } from "../gen/nommie/v1/admin_pb";
import { GameService } from "../gen/nommie/v1/game_service_pb";
import { LobbyService } from "../gen/nommie/v1/lobby_pb";
import { StatsService } from "../gen/nommie/v1/stats_pb";
import { UserService } from "../gen/nommie/v1/user_pb";
import { COMPATIBILITY } from "../gen/compatibility";
import { browserClock, type Clock } from "../live/clock";
import { ApiError, toApiError } from "./apiError";
import { BUILD_HEADER } from "./build";
import { COMPATIBILITY_HEADER } from "./compatibility";
import { limited } from "./limited";
import { newTraceId, TRACE_ID_HEADER } from "./traceId";

/** The clients of the API's services. Every call goes through these. */
export interface Api {
  readonly user: Client<typeof UserService>;
  readonly game: Client<typeof GameService>;
  readonly lobby: Client<typeof LobbyService>;
  readonly admin: Client<typeof AdminService>;
  readonly stats: Client<typeof StatsService>;
}

export interface ApiOptions {
  /** How calls reach the server: the network's, or a test's fake. */
  readonly transport: Transport;
  /** The page's build id, sent with every call; `""` for none, as in development. */
  readonly build: string;
  /** The time the limit on a call runs on: the browser's unless a test gives a fake. */
  readonly clock?: Clock;
  /** Called whenever the server says nobody is signed in. */
  readonly onSignedOut: () => void;
  /** Called whenever the server says this page is too old to be served. */
  readonly onTooOld: () => void;
}

/**
 * The transport of the real server. Calls use Connect's JSON encoding, which
 * can be read in the browser's network tab; binary is a change of one option.
 */
export function networkTransport(): Transport {
  return createConnectTransport({ baseUrl: "/api", useBinaryFormat: false });
}

/**
 * Builds the clients over `transport`. Each call is sent with a trace id of
 * its own, the page's compatibility number and its build id, and fails only with an
 * ApiError. A call unanswered for too long fails as TIMEOUT; a stream has
 * limits of its own (`live/liveStream.ts`). The reactions to "signed out" and
 * "too old" are here and nowhere else.
 */
export function createApi({
  transport,
  build,
  clock = browserClock,
  onSignedOut,
  onTooOld,
}: ApiOptions): Api {
  const fail = (reason: unknown, traceId: string): ApiError => {
    const error = toApiError(reason, traceId);
    if (error.code === "UNAUTHENTICATED") {
      onSignedOut();
    } else if (error.code === "CLIENT_TOO_OLD") {
      onTooOld();
    }
    return error;
  };

  const traced: Transport = {
    async unary(method, signal, timeoutMs, header, input, contextValues) {
      const traceId = newTraceId();
      try {
        return await limited(
          clock,
          (limit) =>
            transport.unary(
              method,
              limit,
              timeoutMs,
              withHeaders(header, traceId, build),
              input,
              contextValues,
            ),
          signal,
        );
      } catch (reason) {
        throw fail(reason, traceId);
      }
    },

    async stream(method, signal, timeoutMs, header, input, contextValues) {
      const traceId = newTraceId();
      let response;
      try {
        response = await transport.stream(
          method,
          signal,
          timeoutMs,
          withHeaders(header, traceId, build),
          input,
          contextValues,
        );
      } catch (reason) {
        throw fail(reason, traceId);
      }
      return { ...response, message: failing(response, traceId, fail) };
    },
  };

  return {
    user: createClient(UserService, traced),
    game: createClient(GameService, traced),
    lobby: createClient(LobbyService, traced),
    admin: createClient(AdminService, traced),
    stats: createClient(StatsService, traced),
  };
}

/** The headers of a call: its trace id, the page's compatibility number and its build id. */
function withHeaders(
  header: HeadersInit | undefined,
  traceId: string,
  build: string,
) {
  const headers = new Headers(header);
  headers.set(TRACE_ID_HEADER, traceId);
  headers.set(COMPATIBILITY_HEADER, String(COMPATIBILITY));
  if (build !== "") {
    headers.set(BUILD_HEADER, build);
  }
  return headers;
}

/** A stream's messages, ending with an ApiError when the stream fails. */
async function* failing<I extends DescMessage, O extends DescMessage>(
  response: StreamResponse<I, O>,
  traceId: string,
  fail: (reason: unknown, traceId: string) => ApiError,
): AsyncGenerator<MessageShape<O>> {
  try {
    yield* response.message;
  } catch (reason) {
    throw fail(reason, traceId);
  }
}
