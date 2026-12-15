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
import { UserService } from "../gen/nommie/v1/user_pb";
import { ApiError, toApiError } from "./apiError";
import { newTraceId, TRACE_ID_HEADER } from "./traceId";

/** The clients of the API's services. Every call goes through these. */
export interface Api {
  readonly user: Client<typeof UserService>;
  readonly game: Client<typeof GameService>;
  readonly lobby: Client<typeof LobbyService>;
  readonly admin: Client<typeof AdminService>;
}

export interface ApiOptions {
  /** How calls reach the server: the network's, or a test's fake. */
  readonly transport: Transport;
  /** Called whenever the server says nobody is signed in. */
  readonly onSignedOut: () => void;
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
 * its own, and fails only with an ApiError. The reaction to "signed out" is
 * here and nowhere else.
 */
export function createApi({ transport, onSignedOut }: ApiOptions): Api {
  const fail = (reason: unknown, traceId: string): ApiError => {
    const error = toApiError(reason, traceId);
    if (error.code === "UNAUTHENTICATED") {
      onSignedOut();
    }
    return error;
  };

  const traced: Transport = {
    async unary(method, signal, timeoutMs, header, input, contextValues) {
      const traceId = newTraceId();
      try {
        return await transport.unary(
          method,
          signal,
          timeoutMs,
          withTraceId(header, traceId),
          input,
          contextValues,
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
          withTraceId(header, traceId),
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
  };
}

function withTraceId(header: HeadersInit | undefined, traceId: string) {
  const headers = new Headers(header);
  headers.set(TRACE_ID_HEADER, traceId);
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
