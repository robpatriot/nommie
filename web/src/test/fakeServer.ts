import { create } from "@bufbuild/protobuf";
import {
  Code,
  ConnectError,
  createRouterTransport,
  type Interceptor,
  type ServiceImpl,
  type Transport,
} from "@connectrpc/connect";
import { TRACE_ID_HEADER } from "../api/traceId";
import { ErrorCode, ErrorDetailSchema } from "../gen/nommie/v1/error_pb";
import { GameService } from "../gen/nommie/v1/game_service_pb";
import { UserSchema, UserService, type User } from "../gen/nommie/v1/user_pb";

/**
 * The fake server's answers: handlers of the generated services, written by
 * each test. A method with no handler answers "unimplemented".
 */
export interface FakeHandlers {
  readonly user?: Partial<ServiceImpl<typeof UserService>>;
  readonly game?: Partial<ServiceImpl<typeof GameService>>;
}

/** A call as the server received it. */
export interface ReceivedCall {
  /** `<package>.<Service>/<Method>`, such as `nommie.v1.UserService/GetMe`. */
  readonly procedure: string;
  readonly traceId: string | null;
  /** The request message of a unary call; a stream's is not kept. */
  readonly message: unknown;
}

export interface FakeServer {
  /** The transport to hand the app in place of the network's. */
  readonly transport: Transport;
  /** Every call the server received, oldest first. */
  readonly received: readonly ReceivedCall[];
  /**
   * While true, no call reaches the server: each fails as the browser's
   * fetch does when no answer arrives at all.
   */
  offline: boolean;
}

/**
 * A server for tests that speaks the real protocol, over Connect's
 * in-memory transport: the app's own client encodes every request and
 * decodes every answer and error, as it does over the network.
 */
export function createFakeServer(handlers: FakeHandlers = {}): FakeServer {
  const received: ReceivedCall[] = [];

  const record: Interceptor = (next) => (request) => {
    received.push({
      procedure: `${request.service.typeName}/${request.method.name}`,
      traceId: request.header.get(TRACE_ID_HEADER),
      message: request.stream ? undefined : request.message,
    });
    return next(request);
  };

  const inMemory = createRouterTransport(
    (router) => {
      router.service(UserService, handlers.user ?? {});
      router.service(GameService, handlers.game ?? {});
    },
    { router: { interceptors: [record] } },
  );

  const server: FakeServer = {
    received,
    offline: false,
    transport: {
      unary(...args) {
        return server.offline ? noAnswer() : inMemory.unary(...args);
      },
      stream(...args) {
        return server.offline ? noAnswer() : inMemory.stream(...args);
      },
    },
  };
  return server;
}

function noAnswer(): Promise<never> {
  return Promise.reject(ConnectError.from(new TypeError("Failed to fetch")));
}

/** The Connect code the real server answers each of its codes with. */
const CONNECT_CODES: Partial<Record<ErrorCode, Code>> = {
  [ErrorCode.UNAUTHENTICATED]: Code.Unauthenticated,
  [ErrorCode.RATE_LIMITED]: Code.ResourceExhausted,
  [ErrorCode.SERVICE_UNAVAILABLE]: Code.Unavailable,
  [ErrorCode.TIMEOUT]: Code.DeadlineExceeded,
  [ErrorCode.INTERNAL]: Code.Internal,
  [ErrorCode.VALIDATION_ERROR]: Code.InvalidArgument,
  [ErrorCode.GAME_NOT_FOUND]: Code.NotFound,
  [ErrorCode.VERSION_CONFLICT]: Code.Aborted,
  [ErrorCode.NOT_HOST]: Code.PermissionDenied,
  [ErrorCode.NOT_SEATED]: Code.PermissionDenied,
};

/**
 * An error as the server's code answers it, with its ErrorDetail. A handler
 * throws it. Codes of the rules are `failed_precondition`, as on the server.
 */
export function serverError(
  code: ErrorCode,
  params: Record<string, string> = {},
  traceId = "0123456789abcdef0123456789abcdef",
): ConnectError {
  return new ConnectError(
    `ERROR_CODE_${ErrorCode[code]}`,
    CONNECT_CODES[code] ?? Code.FailedPrecondition,
    undefined,
    [{ desc: ErrorDetailSchema, value: { code, params, traceId } }],
  );
}

/** A user, with whatever a test does not say filled in. */
export function aUser(
  fields: Partial<Pick<User, "id" | "displayName" | "admin">> = {},
): User {
  return create(UserSchema, {
    id: 1n,
    displayName: "Ada",
    admin: false,
    ...fields,
  });
}
